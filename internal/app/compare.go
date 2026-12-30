package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/2fa0/xylring/internal/uikit"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type commitComparison struct {
	from, to           [20]byte
	fromLabel, toLabel string
	threeDot           bool
}

func parseCompareRange(from, to string) (string, string, bool, error) {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	input := to
	if to == "" {
		input = from
	}
	i := strings.Index(input, "...")
	three := i >= 0
	if !three {
		i = strings.Index(input, "..")
	}
	if i >= 0 {
		size := 2
		if three {
			size = 3
		}
		left, right := strings.TrimSpace(input[:i]), strings.TrimSpace(input[i+size:])
		if left == "" || right == "" || three && strings.HasPrefix(right, ".") {
			if three {
				return "", "", false, errors.New("请输入两个 ref，例如 main...feature")
			}
			return "", "", false, errors.New("请输入两个 ref，例如 main..feature")
		}
		return left, right, three, nil
	}
	if from == "" || to == "" {
		return "", "", false, errors.New("请输入起点和终点，分支、标签或哈希都可以")
	}
	return from, to, false, nil
}

func (t *repoTab) refLabel(h [20]byte) string {
	if h == t.head && t.head != zeroHash {
		if t.branch != "" && !strings.HasPrefix(t.branch, "分离头指针") && t.branch != "尚无提交" {
			return t.branch
		}
		return "HEAD"
	}
	if refs := t.refs[h]; len(refs) > 0 {
		return refs[0].name
	}
	return shortHash(h)
}

func selectedPair(t *repoTab) (from, to [20]byte, ok bool) {
	hashes := t.selection.PeekKeys()
	if len(hashes) != 2 || hashes[0] == worktreeHash || hashes[1] == worktreeHash {
		return
	}
	if item := t.rowData(t.selected); item != nil && item.hash == hashes[0] {
		return hashes[1], hashes[0], true
	}
	return hashes[0], hashes[1], true
}

func selectedOne(t *repoTab) ([20]byte, bool) {
	if t.selection.PeekLen() != 1 {
		return zeroHash, false
	}
	return t.selection.PeekKeys()[0], true
}

func (t *repoTab) refSuggestions() []string {
	if t == nil {
		return []string{"HEAD"}
	}
	var locals, remotes, tags []string
	seen := make(map[string]bool)
	for _, refs := range t.refs {
		for _, ref := range refs {
			if seen[ref.name] {
				continue
			}
			seen[ref.name] = true
			switch ref.kind {
			case refBranch:
				locals = append(locals, ref.name)
			case refRemote:
				remotes = append(remotes, ref.name)
			case refTag:
				tags = append(tags, ref.name)
			}
		}
	}
	sort.Strings(locals)
	sort.Strings(remotes)
	sort.Strings(tags)

	var list []string
	if t.branch != "" && !strings.HasPrefix(t.branch, "分离头指针") && t.branch != "尚无提交" {
		list = append(list, t.branch)
	}
	list = append(list, "HEAD")
	for _, b := range locals {
		if b != t.branch {
			list = append(list, b)
		}
	}
	list = append(list, remotes...)
	list = append(list, tags...)

	commitLimit := 100
	if len(t.commits) < commitLimit {
		commitLimit = len(t.commits)
	}
	for i := 0; i < commitLimit; i++ {
		h := t.commits[i].hash
		if h == zeroHash || h == worktreeHash {
			continue
		}
		sh := shortHash(h)
		if !seen[sh] {
			seen[sh] = true
			list = append(list, sh)
		}
	}

	return list
}

func (a *app) openCompareModalWith(t *repoTab, from, to string) {
	defer func() {
		if a.compareModalOpen != nil {
			a.compareModalError.Set("")
			a.compareModalBusy.Set(false)
			a.compareModalOpen.Set(true)
		}
	}()
	if t == nil {
		a.showCompare, a.compareErr = true, ""
		a.compareFrom, a.compareTo = "HEAD", ""
		return
	}
	a.showCompare, a.compareErr = true, ""
	if from == "" {
		from = "HEAD"
		if t.branch != "" && !strings.HasPrefix(t.branch, "分离头指针") && t.branch != "尚无提交" {
			from = t.branch
		}
	}
	a.compareFrom = from
	a.compareTo = to
}

func (a *app) openCompareModal(t *repoTab) {
	defer func() {
		if a.compareModalOpen != nil {
			a.compareModalError.Set("")
			a.compareModalBusy.Set(false)
			a.compareModalOpen.Set(true)
		}
	}()
	if t == nil {
		a.showCompare, a.compareErr = true, ""
		a.compareFrom, a.compareTo = "HEAD", ""
		return
	}
	a.showCompare, a.compareErr = true, ""
	if from, to, ok := selectedPair(t); ok {
		a.compareFrom, a.compareTo = t.refLabel(from), t.refLabel(to)
		return
	}
	base := "HEAD"
	if t.branch != "" && !strings.HasPrefix(t.branch, "分离头指针") && t.branch != "尚无提交" {
		base = t.branch
	}
	a.compareFrom = base
	a.compareTo = ""
	if item := t.rowData(t.selected); item != nil && item.hash != worktreeHash {
		a.compareTo = hashHex(item.hash)
	}
}

func (a *app) comparisonModal() {
	if a.compareModalOpen == nil {
		a.compareModalOpen = ui.NewSignal(a.showCompare)
		a.compareModalBusy = ui.NewSignal(false)
		a.compareModalError = ui.NewSignal(a.compareErr)
	}
	open := a.compareModalOpen
	from, to := ui.NewSignal(""), ui.NewSignal("")
	three := ui.NewSignal(a.compareThree)
	ui.Watch(open.Get, func(isOpen, _ bool) {
		if isOpen {
			from.Set(a.compareFrom)
			to.Set(a.compareTo)
			three.Set(a.compareThree)
			return
		}
		a.showCompare = false
		if t := a.activeTab(); t != nil && t.compareLoading && t.comparison == nil {
			if t.compareCancel != nil {
				t.compareCancel()
				t.compareCancel = nil
			}
			t.compareLoading = false
		}
		a.compareModalBusy.Set(false)
	})
	busy := func() bool { return a.activeTab() == nil || a.compareModalBusy.Get() }
	submit := func() {
		if busy() {
			return
		}
		t := a.activeTab()
		a.compareFrom, a.compareTo, a.compareThree = from.Peek(), to.Peek(), three.Peek()
		left, right, rangeThree, err := parseCompareRange(a.compareFrom, a.compareTo)
		if err != nil {
			a.setCompareError(err.Error())
			return
		}
		a.compareRefs(t, left, right, rangeThree || a.compareThree)
	}
	uikit.Modal("compare-modal", open, tr("比较"), 480, 0, func() bool { return false }, func() {
		suggestions := a.activeTab().refSuggestions()
		ui.Row().Style(style.Gap(8), style.Align(style.End)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
				ui.Text(tr("从")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Autocomplete(from, suggestions).Placeholder("HEAD").OnSubmit(submit).Key("compare-from").Style(style.Width(style.Fill))
			})
			ui.Button("⇄").Key("compare-swap").Label(tr("交换")).Style(style.NoShrink(true)).OnClick(func() {
				left, right := a.compareFrom, a.compareTo
				from.Set(right)
				to.Set(left)
				a.compareFrom, a.compareTo = right, left
			})
			ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
				ui.Text(tr("到")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Autocomplete(to, suggestions).Placeholder(tr("分支、标签或哈希")).OnSubmit(submit).Key("compare-to").Style(style.Width(style.Fill))
			})
		})
		ui.Checkbox(three, tr("从分叉点起")).Key("compare-three")
		ui.Show(func() bool { return a.compareModalError.Get() != "" }, func() {
			ui.Text(func() string { return trMessage(a.compareModalError.Get()) }).
				Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		})
	}, func() {
		ui.Button(tr("取消")).Key("compare-cancel").OnClick(func() { open.Set(false) })
		ui.PrimaryButton(tr("开始比较")).Key("compare-apply").Disabled(busy).OnClick(submit)
	})
}

func (a *app) setCompareError(err string) {
	a.compareErr = err
	if a.compareModalError != nil {
		a.compareModalError.Set(err)
	}
}

func (a *app) closeCompareModal() {
	a.showCompare = false
	if a.compareModalOpen != nil {
		a.compareModalOpen.Set(false)
	}
}

func (a *app) compareRefs(t *repoTab, from, to string, threeDot bool) {
	if t.compareCancel != nil {
		t.compareCancel()
	}
	t.compareGen++
	navGen, path := t.compareGen, t.path
	wasModal := a.showCompare
	a.setCompareError("")
	t.compareLoading = true
	if a.compareModalBusy != nil {
		a.compareModalBusy.Set(true)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.compareCancel = cancel
	go func() {
		defer cancel()
		left, err := resolveCommit(ctx, path, from)
		var right [20]byte
		if err == nil {
			right, err = resolveCommit(ctx, path, to)
		}
		a.post(func() {
			if t.closed || t.compareGen != navGen {
				return
			}
			if wasModal && !a.showCompare {
				return
			}
			t.compareLoading = false
			if a.compareModalBusy != nil {
				a.compareModalBusy.Set(false)
			}
			if err != nil {
				if wasModal {
					a.setCompareError(err.Error())
				} else {
					t.compareErr = err.Error()
				}
				return
			}
			a.closeCompareModal()
			a.showComparison(t, left, right, from, to, threeDot)
		})
	}()
}

func (a *app) showComparison(t *repoTab, from, to [20]byte, fromLabel, toLabel string, threeDot bool) {
	if a.sidebarHidden {
		a.sidebarHidden = false
	}
	t.worktree = false
	a.clearDetails(t)
	t.inspecting = zeroHash
	t.diffOpen = true
	t.comparison = &commitComparison{from: from, to: to, fromLabel: fromLabel, toLabel: toLabel, threeDot: threeDot}
	t.selected = -1
	t.selection.Clear()
	fromIdx, toIdx := t.indexOf(from), t.indexOf(to)
	if fromIdx >= 0 && toIdx >= 0 {
		t.selection.Add(from)
		t.selection.Add(to)
		t.selected = t.rowIndex(to)
	}
	a.loadComparisonDiff(t)
}

func (a *app) loadComparisonDiff(t *repoTab) {
	cmp := t.comparison
	if cmp == nil {
		return
	}
	if !cmp.threeDot {
		a.startDiff(t, cmp.from, cmp.to, func(ctx context.Context, path string) ([]fileChange, error) {
			return compareFiles(ctx, path, hashHex(cmp.from), hashHex(cmp.to))
		})
		return
	}
	if t.compareCancel != nil {
		t.compareCancel()
	}
	t.compareGen++
	gen, path := t.compareGen, t.path
	from, to := cmp.from, cmp.to
	t.compareLoading, t.compareErr = true, ""
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.compareCancel = cancel
	go func() {
		defer cancel()
		base, err := mergeBase(ctx, path, from, to)
		a.post(func() {
			if t.closed || t.compareGen != gen || t.comparison != cmp {
				return
			}
			if err != nil {
				t.compareLoading = false
				t.compareErr = err.Error()
				return
			}
			a.startDiff(t, base, to, func(ctx context.Context, p string) ([]fileChange, error) {
				return compareFiles(ctx, p, hashHex(base), hashHex(to))
			})
		})
	}()
}

func (a *app) showInspection(t *repoTab, item *commit) {
	if item == nil {
		return
	}
	if t.inspecting == item.hash && t.comparison == nil && !t.worktree {
		return
	}
	t.worktree = false
	a.clearDetails(t)
	t.comparison = nil
	t.inspecting = item.hash
	t.inspectParent = 0
	t.diffOpen = false
	t.diffMaximized = false
	t.diffSidebarPinned = false
	a.ensureDetails(t)
	a.startCommitDiff(t, item, 0)
}

func (a *app) exitInspectDiff(t *repoTab) {
	if t == nil {
		return
	}
	t.rightInspectorClickFile = ""
	t.focusFileList = false
	if t.comparison != nil {
		a.endComparison(t)
		return
	}
	t.diffOpen = false
	t.diffMaximized = false
	t.diffSidebarPinned = false
	t.fileSel = -1
}

func (a *app) openCommitDiff(t *repoTab, i int) {
	if t == nil {
		return
	}
	a.selectCommit(t, i)
	if !a.hasInspectBottom(t) {
		return
	}
	if t.compareLoading {
		t.pendingReviewGen = t.compareGen
		return
	}
	a.openSelectedReviewFile(t)
}

func (a *app) openSelectedReviewFile(t *repoTab) {
	if len(t.compareFiles) == 0 {
		return
	}
	idx := t.fileSel
	if key := t.nav.lastFileForSource(a.buildReviewSource(t)); key != "" {
		if i, _, ok := t.findCompareFileByKey(key); ok {
			idx = i
		}
	}
	if idx < 0 || idx >= len(t.compareFiles) {
		idx = 0
	}
	a.openInspectFile(t, idx)
}

func (a *app) openInspectFile(t *repoTab, idx int) {
	a.openReviewFromInspectFile(t, idx)
}

func (a *app) visibleFileOrder(t *repoTab) []int {
	if t == nil || len(t.compareFiles) == 0 {
		return nil
	}
	if a.fileView == 1 {
		tree := t.prepareFileTree()
		order := make([]int, 0, len(t.compareFiles))
		var walk func(keys []string)
		walk = func(keys []string) {
			for _, key := range keys {
				n := tree.nodes[key]
				if !n.dir && n.section == sideNone && n.file >= 0 && n.file < len(t.compareFiles) {
					order = append(order, n.file)
				}
				if kids := tree.children(key); len(kids) > 0 && t.fileOutline.Open.Has(key) {
					walk(kids)
				}
			}
		}
		walk(tree.roots)
		return order
	}
	rows := t.flatFileRows()
	order := make([]int, 0, len(rows))
	for _, row := range rows {
		if row.file >= 0 && row.file < len(t.compareFiles) {
			order = append(order, row.file)
		}
	}
	return order
}

func (a *app) stepInspectFile(t *repoTab, delta int) bool {
	if t == nil || delta == 0 {
		return false
	}
	order := a.visibleFileOrder(t)
	if len(order) == 0 {
		return false
	}
	pos := slices.Index(order, t.fileSel)
	var next int
	if pos < 0 {
		if delta > 0 {
			next = 0
		} else {
			next = len(order) - 1
		}
	} else {
		next = pos + delta
		if next < 0 {
			next = 0
		} else if next >= len(order) {
			next = len(order) - 1
		}
		if next == pos {
			return false
		}
	}
	a.openInspectFile(t, order[next])
	if a.fileView != 1 {
		if row := t.fileRowIndex(order[next]); row >= 0 {
			t.fileList.ScrollIntoView(row)
		}
	}
	return true
}

func (a *app) switchInspectParent(t *repoTab, item *commit, parentIdx int) {
	defer a.updateWindowPage()
	if t == nil || item == nil || parentIdx < 0 || parentIdx >= len(item.parents) || parentIdx == t.inspectParent {
		return
	}
	if t.diffOpen && t.restoreFile == "" {
		t.restoreFile = t.currentFileRowKey()
	}
	a.startCommitDiff(t, item, parentIdx)
}

func (a *app) startCommitDiff(t *repoTab, item *commit, parentIdx int) {
	if item == nil {
		return
	}
	if parentIdx < 0 || parentIdx >= len(item.parents) {
		parentIdx = 0
	}
	t.inspectParent = parentIdx
	hash := item.hash
	file := item.file
	parents := append([][20]byte(nil), item.parents...)
	var from [20]byte
	if len(parents) > 0 {
		from = parents[parentIdx]
	}
	a.startDiff(t, from, hash, func(ctx context.Context, path string) ([]fileChange, error) {
		if parentIdx == 0 {
			if file != nil {
				return []fileChange{*file}, nil
			}
			return commitFiles(ctx, path, hash, parents)
		}
		files, err := compareFiles(ctx, path, hashHex(from), hashHex(hash))
		if err != nil || file == nil {
			return files, err
		}
		for _, change := range files {
			if change.path == file.path || (file.status == "D" && change.status == "R" && change.oldPath == file.path) {
				return []fileChange{change}, nil
			}
		}
		return nil, nil
	})
}

func (a *app) compareCommitPair(t *repoTab, aHash, bHash [20]byte) {
	if t == nil || aHash == zeroHash || bHash == zeroHash || aHash == bHash {
		return
	}
	from, to := aHash, bHash
	if iA, iB := t.indexOf(aHash), t.indexOf(bHash); iA >= 0 && iB >= 0 && iA < iB {
		// iA < iB means aHash is newer than bHash; compare older (bHash) -> newer (aHash).
		from, to = bHash, aHash
	}
	a.showComparison(t, from, to, t.refLabel(from), t.refLabel(to), false)
}

func (a *app) closeBottomPane(t *repoTab) {
	if t == nil {
		return
	}
	t.diffOpen = false
	t.diffMaximized = false
	t.diffSidebarPinned = false
	if t.comparison != nil {
		a.endComparison(t)
		return
	}
	t.selected = -1
	t.selection.Clear()
	if t.worktree {
		a.closeWorktree(t)
	}
	if t.inspecting != zeroHash {
		a.closeInspection(t)
	}
}

func (a *app) startDiff(t *repoTab, from, to [20]byte, list func(context.Context, string) ([]fileChange, error)) {
	if t.compareCancel != nil {
		t.compareCancel()
	}
	t.compareGen++
	gen := t.compareGen
	t.diffFrom, t.diffTo = from, to
	// 已读和行级笔记按来源隔离：切走时保存当前来源已读，返回原来源时恢复。
	if reviewCtx := diffReviewContext(t, from, to); reviewCtx != t.reviewCtx {
		if t.reviewCtx != "" && len(t.reviewed) > 0 {
			if t.reviewedByCtx == nil {
				t.reviewedByCtx = map[string]map[string]fileReview{}
			}
			t.reviewedByCtx[t.reviewCtx] = t.reviewed
		}
		t.reviewCtx = reviewCtx
		if saved, ok := t.reviewedByCtx[reviewCtx]; ok && len(saved) > 0 {
			t.reviewed = saved
		} else {
			t.reviewed = nil
		}
		t.fileReviewCounts = fileReviewCounts{}
		t.diffNotes = nil
		t.noteEdit = nil
		if t.reviewRev != nil {
			t.reviewRev.Set(t.reviewRev.Peek() + 1)
		}
	}
	t.setCompareFiles(nil)
	t.compareErr = ""
	t.compareLoading = true
	t.diff, t.simpleDiff, t.imageDiff, t.diffSource = nil, nil, nil, nil
	t.diffNote = ""
	t.diffLoading = false
	t.fileSel = -1
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	t.fileList = fileListState{}
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
	t.fileListScroll = nil
	t.resetFileTree()
	if t.fileSplit <= 100 {
		t.fileSplit = a.defaultFileSplit()
	}
	path := t.path
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.compareCancel = cancel
	go func() {
		defer cancel()
		files, err := list(ctx, path)
		a.post(func() {
			if t.closed || t.compareGen != gen {
				return
			}
			t.compareLoading = false
			if err != nil {
				t.compareErr = err.Error()
				return
			}
			t.setCompareFiles(files)
			if t.pendingReviewGen == gen && gen != 0 && t.inspecting == to && t.nav.mode == workspaceModeTimeline {
				t.pendingReviewGen = 0
				if len(files) > 0 {
					a.openSelectedReviewFile(t)
					return
				}
			}
			if len(files) == 0 {
				t.restoreDiff, t.restoreFile = nil, ""
				t.diffNote = "没有文件变化"
				if cur, ok := t.nav.currentEntry(); ok && cur.mode == workspaceModeReview && cur.source.kind == reviewSourceCommit && cur.source.to == to &&
					(cur.source.from != from || cur.source.parentIdx != t.inspectParent) {
					cur.source = a.buildReviewSource(t)
					cur.target = reviewFileTarget{leftPane: cur.target.leftPane, view: cur.target.view}
					t.reader.cancelLoad()
					t.reader.clearContent()
					t.reader.note = "这两个版本没有文件差异"
					a.updateWindowPage()
				}
				return
			}
			if cur, ok := t.nav.currentEntry(); ok && cur.mode == workspaceModeReview && cur.source.kind == reviewSourceCommit && cur.source.to == to {
				parentChanged := cur.source.from != from || cur.source.parentIdx != t.inspectParent
				t.fileSel = restoreFileIndex(files, cur.target.fileIdentityKey())
				if parentChanged && t.fileSel < 0 {
					t.fileSel = 0
				}
				if t.fileSel >= 0 && t.fileList.selected != nil {
					t.fileList.selected.Set(files[t.fileSel].rowKey())
				}
				t.resetFileTree()
				if parentChanged && t.fileSel >= 0 && t.fileSel < len(files) {
					source := a.buildReviewSource(t)
					target := a.buildReviewTargetForChange(t, source, files[t.fileSel])
					target.leftPane = cur.target.leftPane
					if target.allowsView(cur.target.view) {
						target.view = cur.target.view
					}
					cur.source = source
					pos, _ := t.nav.readingPosFor(source, target)
					t.nav.updateReviewInPlace(target, pos, false)
					a.loadReviewTarget(t)
				}
				return
			}
			autoLoad := t.diffOpen || t.comparison != nil || t.restoreDiff != nil || t.restoreFile != ""
			if !autoLoad {
				t.fileSel = -1
				t.resetFileTree()
				return
			}
			t.fileSel = 0
			if t.restoreFile != "" {
				if i := restoreFileIndex(files, t.restoreFile); i >= 0 {
					t.fileSel = i
				}
				t.restoreFile = ""
			}
			if row := t.fileRowIndex(t.fileSel); row >= 0 {
				t.fileList.ScrollIntoView(row)
			}
			t.resetFileTree()
			a.loadFileDiff(t, t.fileSel)
		})
	}()
}

// restoreFileIndex 找回刷新前选中的那一行。行换了组（暂存或取消暂存之后）
// 就停在同一个文件上，别跳回列表顶端。
func restoreFileIndex(files []fileChange, want string) int {
	if want == "" {
		return -1
	}
	for i, f := range files {
		if f.rowKey() == want {
			return i
		}
	}
	path := want
	if _, rest, ok := strings.Cut(want, "\x00"); ok {
		path = rest
	}
	for i, f := range files {
		if f.path == path {
			return i
		}
	}
	return -1
}

func (a *app) closeComparison(t *repoTab) {
	t.comparison = nil
	if t.inspecting == zeroHash && !t.worktree {
		t.diffOpen = false
		t.diffMaximized = false
		a.clearDiff(t)
	}
}

func (a *app) endComparison(t *repoTab) {
	t.selected = -1
	t.selection.Clear()
	a.closeComparison(t)
	a.closeInspection(t)
}

func (a *app) closeInspection(t *repoTab) {
	a.clearDetails(t)
	t.inspecting = zeroHash
	if t.comparison != nil {
		return
	}
	t.diffOpen = false
	t.diffMaximized = false
	t.diffSidebarPinned = false
	a.clearDiff(t)
}

func (a *app) clearDiff(t *repoTab) {
	if t.compareCancel != nil {
		t.compareCancel()
		t.compareCancel = nil
	}
	t.compareGen++
	t.setCompareFiles(nil)
	t.compareLoading = false
	t.compareErr = ""
	t.diff, t.simpleDiff, t.imageDiff, t.diffSource = nil, nil, nil, nil
	t.diffNote = ""
	t.diffLoading = false
	t.rightInspectorClickFile = ""
	t.fileSel = -1
	t.setFileFilter("")
	t.fileUnreadSavedKey = ""
	t.setFileUnreadOnly(false)
	t.diffFrom, t.diffTo = zeroHash, zeroHash
}

// Keep the original bytes even when the displayed patch omits whitespace changes.
type fileDiffSource struct {
	old, new []byte
	note     string
}

func readFileDiffSource(ctx context.Context, dir, fromRev, toRev string, f fileChange, worktree bool) (*fileDiffSource, error) {
	oldPath, newPath := f.path, f.path
	if f.oldPath != "" {
		oldPath = f.oldPath
	}
	if f.status == "A" {
		oldPath = ""
	}
	if f.status == "D" {
		newPath = ""
	}
	// 冲突文件的索引里没有 stage 0，两侧基准都拿不到内容，仍按 HEAD→工作区看整份。
	if worktree && f.side != sideNone && f.extra != "冲突" {
		return readWorktreeSideSource(ctx, dir, fromRev, f.side, oldPath, newPath)
	}
	s := &fileDiffSource{}
	var err error
	s.old, s.note, err = readBlob(ctx, dir, fromRev, oldPath)
	if err != nil {
		return nil, err
	}
	var note string
	if worktree {
		s.new, note, err = readWorktreeFile(ctx, dir, newPath)
	} else {
		s.new, note, err = readBlob(ctx, dir, toRev, newPath)
	}
	if err != nil {
		return nil, err
	}
	if note != "" {
		s.note = note
	}
	return s, ctx.Err()
}

// readWorktreeSideSource 按行所属的一侧选基准：
// 已暂存是 HEAD→索引，未暂存是索引→工作区。拆开之后，暂存过的改动不会
// 再和暂存后新改的内容混在同一份 diff 里。
func readWorktreeSideSource(ctx context.Context, dir, fromRev string, side fileSide, oldPath, newPath string) (*fileDiffSource, error) {
	s := &fileDiffSource{}
	var err error
	if side == sideStaged {
		s.old, s.note, err = readBlob(ctx, dir, fromRev, oldPath)
		if err != nil {
			return nil, err
		}
		var note string
		s.new, note, err = readIndexBlob(ctx, dir, newPath)
		if note != "" {
			s.note = note
		}
		return s, err
	}
	s.old, s.note, err = readIndexBlob(ctx, dir, oldPath)
	if err != nil {
		return nil, err
	}
	var note string
	s.new, note, err = readWorktreeFile(ctx, dir, newPath)
	if note != "" {
		s.note = note
	}
	return s, err
}

type diffPayload struct {
	oldBuf, newBuf *editor.Buffer
	simple         bool
	maybeLargeHunk bool
	patch          *editor.FilePatch
	imgDiff        *imageDiff
	note           string
}

func (p diffPayload) materialize() (*editor.DiffState, *simpleDiff, *imageDiff, string) {
	if p.note != "" || p.imgDiff != nil {
		return nil, nil, p.imgDiff, p.note
	}
	if p.patch != nil {
		d := &editor.DiffState{}
		d.SetPatch(*p.patch)
		return d, nil, nil, ""
	}
	if p.oldBuf == nil && p.newBuf == nil {
		return nil, nil, nil, ""
	}
	d := &editor.DiffState{Old: p.oldBuf, New: p.newBuf}
	if p.simple {
		return d, &simpleDiff{
			old: editor.State{Buffer: p.oldBuf, ReadOnly: true, Label: "原版本"},
			new: editor.State{Buffer: p.newBuf, ReadOnly: true, Label: "新版本"},
		}, nil, ""
	}
	if p.maybeLargeHunk {
		for _, h := range d.Hunks() {
			if h.OldEnd-h.OldStart > 2000 || h.NewEnd-h.NewStart > 2000 {
				d.Inline = editor.DiffInlineNone
				break
			}
		}
	}
	return d, nil, nil, ""
}

// prepareData builds diff inputs without touching reactive UI state (DiffState).
// Callers must run materialize on the UI thread after checking cancellation/staleness.
func (s *fileDiffSource) prepareData(ctx context.Context, path string, ignoreWhitespace bool) (diffPayload, error) {
	if s.note != "" {
		return diffPayload{note: s.note}, nil
	}
	if isImageFile(path) {
		var oldInfo, newInfo *imageInfo
		var oldErr, newErr error
		if len(s.old) > 0 {
			oldInfo, oldErr = decodeImageInfo(s.old, path)
		}
		if len(s.new) > 0 {
			newInfo, newErr = decodeImageInfo(s.new, path)
		}
		if oldErr != nil && len(s.old) > 0 && newErr != nil && len(s.new) > 0 {
			return diffPayload{note: fmt.Sprintf("图片解码失败：%v", newErr)}, nil
		}
		if oldErr != nil && len(s.old) > 0 {
			return diffPayload{note: fmt.Sprintf("历史图片解码失败：%v", oldErr)}, nil
		}
		if newErr != nil && len(s.new) > 0 {
			return diffPayload{note: fmt.Sprintf("新图片解码失败：%v", newErr)}, nil
		}
		if oldInfo == nil && newInfo == nil {
			return diffPayload{note: "图片文件为空"}, nil
		}
		return diffPayload{imgDiff: &imageDiff{old: oldInfo, new: newInfo}}, nil
	}
	if !ignoreWhitespace {
		return prepareDiffData(s.old, s.new, path), ctx.Err()
	}
	dir, err := os.MkdirTemp("", "xylring-diff-")
	if err != nil {
		return diffPayload{}, err
	}
	defer os.RemoveAll(dir)
	for name, data := range map[string][]byte{"old": s.old, "new": s.new} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return diffPayload{}, err
		}
	}
	out, err := runGitLimit(ctx, dir, 16<<20, "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", "-w", "-p", "--", "old", "new")
	if err != nil {
		return diffPayload{}, err
	}
	patches, err := editor.ParsePatch(string(out))
	if err != nil {
		return diffPayload{}, err
	}
	if len(patches) > 0 && patches[0].Binary {
		return diffPayload{note: "二进制文件，已忽略差异"}, nil
	}
	if len(patches) == 0 || len(patches[0].Hunks) == 0 {
		return diffPayload{note: "无改动（空白字符改动已忽略）"}, nil
	}
	p := patches[0]
	return diffPayload{patch: &p}, nil
}

func (s *fileDiffSource) prepare(ctx context.Context, path string, ignoreWhitespace bool) (*editor.DiffState, *simpleDiff, *imageDiff, string, error) {
	data, err := s.prepareData(ctx, path, ignoreWhitespace)
	if err != nil {
		return nil, nil, nil, "", err
	}
	diff, simple, imgDiff, note := data.materialize()
	return diff, simple, imgDiff, note, nil
}

func (a *app) loadFileDiff(t *repoTab, i int) {
	if i < 0 || i >= len(t.compareFiles) {
		t.diff, t.simpleDiff, t.imageDiff, t.diffSource, t.diffNote, t.diffLoading = nil, nil, nil, nil, "", false
		return
	}
	if t.compareCancel != nil {
		t.compareCancel()
	}
	t.compareGen++
	gen := t.compareGen
	f := t.compareFiles[i]
	if t.noteEdit != nil && t.noteEdit.noteKey() != f.rowKey() {
		t.noteEdit = nil
	}
	if saved := t.restoreDiff; saved != nil {
		t.restoreDiff = nil
		if saved.from == t.diffFrom && saved.to == t.diffTo && saved.file == f.rowKey() && (saved.diff != nil || saved.imageDiff != nil || saved.note != "") {
			t.diff, t.simpleDiff, t.imageDiff, t.diffSource, t.diffNote, t.diffLoading = saved.diff, saved.simpleDiff, saved.imageDiff, saved.source, saved.note, false
			return
		}
	}
	t.diffLoading, t.diff, t.simpleDiff, t.imageDiff, t.diffSource, t.diffNote = true, nil, nil, nil, nil, ""
	fromRev, toRev := "", ""
	if t.diffFrom != zeroHash {
		fromRev = hashHex(t.diffFrom)
	}
	if t.diffTo != zeroHash {
		toRev = hashHex(t.diffTo)
	}
	path, worktree, ignoreWhitespace := t.path, t.worktree, a.diffIgnoreWhitespace
	// 忽略空白依赖本机临时目录里的 git diff --no-index；本机缺 Git 时容器仓库仍可看差异。
	if ignoreWhitespace && isDockerRepoPath(path) && !a.gitReady() {
		ignoreWhitespace = false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.compareCancel = cancel
	go func() {
		defer cancel()
		var prepared diffPayload
		source, err := readFileDiffSource(ctx, path, fromRev, toRev, f, worktree)
		stamp := ""
		if err == nil {
			stamp = fileContentStamp(source)
			prepared, err = source.prepareData(ctx, f.path, ignoreWhitespace && f.status != "A" && f.status != "D")
		}
		if err == nil {
			err = ctx.Err()
		}
		a.post(func() {
			if t.closed || t.compareGen != gen || t.fileSel < 0 || t.fileSel >= len(t.compareFiles) || t.compareFiles[t.fileSel].rowKey() != f.rowKey() {
				return
			}
			t.diffLoading = false
			t.diffSource = source
			t.applyFileStamp(f.rowKey(), stamp)
			if err != nil {
				t.diffNote = err.Error()
				return
			}
			diff, simple, imgDiff, note := prepared.materialize()
			if note != "" {
				t.diffNote = note
				return
			}
			t.diff, t.simpleDiff, t.imageDiff = diff, simple, imgDiff
			a.trimInactiveHistory()
		})
	}()
}

func (a *app) maybeInspectOrCompare(t *repoTab) {
	if t.selection.Len() == 2 {
		a.maybeCompareSelection(t)
		return
	}
	if t.comparison != nil {
		return
	}
	h, ok := selectedOne(t)
	if !ok {
		if t.worktree {
			a.closeWorktree(t)
		}
		return
	}
	if h == worktreeHash {
		if !t.worktree {
			a.showWorktree(t)
		}
		return
	}
	a.maybeInspectSelection(t)
	if t.worktree {
		a.closeWorktree(t)
	}
}

func (a *app) maybeInspectSelection(t *repoTab) {
	h, ok := selectedOne(t)
	if !ok {
		return
	}
	if t.inspecting == h {
		return
	}
	i := t.indexOf(h)
	if i < 0 {
		return
	}
	a.showInspection(t, &t.commits[i])
}

func (a *app) maybeCompareSelection(t *repoTab) {
	from, to, ok := selectedPair(t)
	if !ok {
		return
	}
	if t.comparison != nil && t.comparison.from == from && t.comparison.to == to && !t.worktree {
		return
	}
	a.showComparison(t, from, to, t.refLabel(from), t.refLabel(to), false)
}

func copyPathTip() string {
	c := ui.Current()
	alt := "Alt"
	if runtime.GOOS == "darwin" {
		alt = "⌥"
	}
	if c.Modifiers()&ui.Alt != 0 {
		return tr("复制绝对路径")
	}
	return tr("复制相对路径\n") + alt + tr(" 复制绝对路径")
}

func repoFilePath(repo, rel string, abs bool) string {
	if !abs {
		return rel
	}
	if t, ok := parseDockerRepoKey(repo); ok {
		// 容器内的绝对路径就是用户能拿去用的路径，不映射成本机路径。
		return path.Join(t.path, rel)
	}
	p := filepath.Join(repo, filepath.FromSlash(rel))
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func absolutePathMenuLabel(repo string) string {
	if isDockerRepoPath(repo) {
		return tr("复制容器内路径")
	}
	return tr("复制绝对路径")
}

func copyFilePath(repo, rel string, mods ui.Modifiers) {
	c := ui.Current()
	abs := mods&ui.Alt != 0
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	c.WriteClipboard(repoFilePath(repo, rel, abs))
	switch {
	case abs && isDockerRepoPath(repo):
		c.Toast(tr("已复制容器内路径"))
	case abs:
		c.Toast(tr("已复制绝对路径"))
	default:
		c.Toast(tr("已复制相对路径"))
	}
}

func (t *repoTab) findCompareFileByKey(rowKey string) (int, fileChange, bool) {
	if t == nil || rowKey == "" {
		return -1, fileChange{}, false
	}
	for i, f := range t.compareFiles {
		if f.rowKey() == rowKey {
			return i, f, true
		}
	}
	return -1, fileChange{}, false
}

func (a *app) fileHoverActions(t *repoTab, rowKey string, hovered bool) {
	if !hovered {
		return
	}
	_, f, ok := t.findCompareFileByKey(rowKey)
	if !ok {
		return
	}
	suppress := func(btn ui.Element) ui.Element {
		btn.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress {
				t.suppressFileRowOpen = true
				t.rightInspectorClickFile = ""
			}
		})
		return btn
	}
	ui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Label(tr("文件操作")).Children(func() {
		if t.worktree {
			a.worktreeStageHoverButtons(t, f)
		}
		if !t.worktree || a.isReviewMode(t) {
			ui.DynamicOn(t.reviewRev.Get, func(uint64) { fileReviewButton(t, f) })
		}
		copy := suppress(fileIconButton("copy-file-path-"+rowKey, "复制路径", iconCopy).Tooltip(copyPathTip()))
		copy.OnClick(func() {
			t.suppressFileRowOpen = true
			t.rightInspectorClickFile = ""
			if _, cur, ok := t.findCompareFileByKey(rowKey); ok {
				copyFilePath(t.path, cur.path, ui.Current().Modifiers())
			}
		})
		if !a.isReviewMode(t) {
			open := suppress(fileIconButton("open-review-file-"+rowKey, "在审查模式打开", iconOpenTab).Disabled(t.compareLoading || t.diffLoading))
			open.OnClick(func() {
				t.suppressFileRowOpen = true
				t.rightInspectorClickFile = ""
				if curIdx, _, ok := t.findCompareFileByKey(rowKey); ok {
					a.openReviewFromInspectFile(t, curIdx)
				}
			})
		}
		if t.query.filePath == "" || a.isReviewMode(t) {
			suppress(fileIconButton("file-history-"+rowKey, "文件历史", iconHistory)).OnClick(func() {
				t.suppressFileRowOpen = true
				t.rightInspectorClickFile = ""
				if curIdx, _, ok := t.findCompareFileByKey(rowKey); ok {
					a.openFileHistoryAt(t, curIdx)
				}
			})
		}
	})
}

func statusColor(theme *ui.Theme, st string) style.Color {
	switch statusLetter(st) {
	case "A", "C", "R":
		return theme.Success
	case "D", "U":
		return theme.Danger
	case "M", "T":
		return theme.Warning
	default:
		return theme.TextMuted
	}
}

func statusTip(f fileChange) string {
	if f.extra != "" {
		return f.extra
	}
	return statusWord(f.status)
}

func fileStatusMark(f fileChange) {
	c := ui.Current()
	theme := c.Theme()
	if f.extra == "未跟踪" {
		ui.Text("U").Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Accent), style.TextAlign(style.End), style.MinWidth(16), style.NoShrink(true)).Tooltip(tr(statusTip(f)))
		return
	}
	mark := statusLetter(f.status)
	if mark == "" || mark == "?" {
		return
	}
	// TODO(mygo 1.0): .TextColor(statusColor(theme, f.status)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(mark).Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontWeight(600), style.TextColor(statusColor(theme, f.status)), style.TextAlign(style.End), style.MinWidth(16), style.NoShrink(true)).Tooltip(tr(statusTip(f)))
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
func takeScrollMove(s *ui.ScrollState, last *float32) bool {
	y := s.Y()
	moved := y != *last
	*last = y
	return moved
}

func filePathTip(path string, scrolling bool) string {
	if scrolling {
		return ""
	}
	return path
}

func (t *repoTab) fileRowMeta(index int, original fileChange) {
	ui.DynamicOn(func() fileChange {
		if t.fileStatsRevision != nil {
			_ = t.fileStatsRevision.Get()
		}
		if index < len(t.compareFiles) && t.compareFiles[index].rowKey() == original.rowKey() {
			return t.compareFiles[index]
		}
		return original
	}, func(f fileChange) { fileTrailingMeta(f, false) })
}

func fileTrailingMeta(f fileChange, hovered bool) {
	if hovered {
		return
	}
	fileLineStats(f)
	fileStatusMark(f)
}

func fileLineStats(f fileChange) {
	if !f.hasStat || f.binary {
		return
	}

	muted := style.Palette.TextMuted
	ui.Row().Style(style.Gap(4), style.NoShrink(true), style.Align(style.Center)).Tooltip(fmt.Sprintf(tr("新增 %d 行，删除 %d 行"), f.added, f.deleted)).Children(func() {
		ui.Text("(").Style(style.FontSize(12), style.TextColor(muted), style.NoShrink(true))
		ui.Textf("+%d", f.added).Style(style.Font(currentMonoFont()), style.FontSize(12), style.TextColor(style.Palette.Success), style.NoShrink(true))
		ui.Text("|").Style(style.FontSize(12), style.TextColor(muted), style.NoShrink(true))
		ui.Textf("-%d", f.deleted).Style(style.Font(currentMonoFont()), style.FontSize(12), style.TextColor(style.Palette.Danger), style.NoShrink(true))
		ui.Text(")").Style(style.FontSize(12), style.TextColor(muted), style.NoShrink(true))
	})
}

// fileListRow 是文件列表里的一行：分组标题，或一个文件。
// 未提交改动的暂存和未暂存各自成组，同一文件两侧都有改动时出现两次。
type fileListRow struct {
	file    int // compareFiles 下标，-1 表示分组标题
	section fileSide
}

func (r fileListRow) key(files []fileChange) string {
	if r.file < 0 || r.file >= len(files) {
		return sectionKey(r.section)
	}
	return files[r.file].rowKey()
}

// fileListRows 在文件行前面插分组标题。两侧都有改动时才分组；只剩一侧时标题一带而过、
// 又占一行，不如直接列出文件。没有分侧的列表（提交之间的对比）也不加标题。
// 分组看的是仓库状态（files 是整份列表），筛选只是不出这一侧的行，不改变分组本身。
func fileListRows(files []fileChange, indices []int) []fileListRow {
	rows := make([]fileListRow, 0, len(indices)+2)
	grouped := groupFileSides(files)
	last := sideNone
	for _, idx := range indices {
		if idx < 0 || idx >= len(files) {
			continue
		}
		if side := files[idx].side; grouped && side != sideNone && side != last {
			rows = append(rows, fileListRow{file: -1, section: side})
			last = side
		}
		rows = append(rows, fileListRow{file: idx})
	}
	return rows
}

// groupedFileSides 是这份列表是否带分组标题。
func (t *repoTab) groupedFileSides() bool {
	return groupFileSides(t.compareFiles)
}

// soloFileSide 说仓库是否只剩一侧：只剩一侧时列表不分组，这一侧的批量操作
// 要另找地方放，不能跟着分组标题一起消失。
func (t *repoTab) soloFileSide() fileSide {
	if groupFileSides(t.compareFiles) {
		return sideNone
	}
	side := sideNone
	for _, f := range t.compareFiles {
		if f.side != sideNone {
			side = f.side
		}
	}
	return side
}

func (t *repoTab) setCompareFiles(files []fileChange) {
	if slices.Equal(t.compareFiles, files) {
		return
	}
	// Preserve mounted rows when only line counts or content stamps change.
	sameRows := t.fileStatsRevision != nil && slices.EqualFunc(t.compareFiles, files, func(x, y fileChange) bool {
		return x.path == y.path && x.oldPath == y.oldPath && x.side == y.side && x.status == y.status && x.extra == y.extra
	})
	t.compareFiles = files
	if sameRows {
		t.fileStatsRevision.Set(t.fileStatsRevision.Peek() + 1)
		return
	}
	t.fileRows = fileRowsCache{}
	t.fileReviewCounts = fileReviewCounts{}
	t.invalidateFileList()
}

func (t *repoTab) setFileFilter(filter string) {
	if t.fileFilter == filter {
		return
	}
	t.fileFilter = filter
	if t.fileFilterText != nil {
		t.fileFilterText.Set(filter)
	}
	t.invalidateFileList()
}

func (t *repoTab) setFileUnreadOnly(unreadOnly bool) {
	if t.fileUnreadOnly == unreadOnly {
		return
	}
	if unreadOnly && t.fileUnreadSavedKey == "" {
		t.fileUnreadSavedKey = t.currentFileRowKey()
	}
	t.fileUnreadOnly = unreadOnly
	if t.fileUnreadOnlySig != nil {
		t.fileUnreadOnlySig.Set(unreadOnly)
	}
	t.invalidateFileList()
}

func (a *app) toggleFileUnreadFilter(t *repoTab) {
	if t == nil {
		return
	}
	if !t.fileUnreadOnly {
		t.fileUnreadSavedKey = t.currentFileRowKey()
		t.setFileUnreadOnly(true)
		a.updateWindowPage()
		return
	}
	saved := t.fileUnreadSavedKey
	t.fileUnreadSavedKey = ""
	t.setFileUnreadOnly(false)
	if saved != "" {
		if idx, _, ok := t.findCompareFileByKey(saved); ok {
			if a.isReviewMode(t) {
				a.openReviewFromInspectFile(t, idx)
			} else {
				t.fileSel = idx
				if t.fileList.selected != nil {
					t.fileList.selected.Set(saved)
				}
			}
		}
	}
	a.updateWindowPage()
}

func (t *repoTab) invalidateFileList() {
	if t.fileListRevision != nil {
		t.fileListRevision.Set(t.fileListRevision.Peek() + 1)
	}
}

func (t *repoTab) flatFileRows() []fileListRow {
	indices := t.filteredFileIndices()
	c := &t.fileRows
	if c.rows == nil && len(indices) != 0 {
		c.rows = fileListRows(t.compareFiles, indices)
		c.rowByFile = make([]int, len(t.compareFiles))
		for i, row := range c.rows {
			if row.file >= 0 {
				c.rowByFile[row.file] = i + 1
			}
		}
	}
	return c.rows
}

func (t *repoTab) fileRowIndex(file int) int {
	t.flatFileRows()
	if file < 0 || file >= len(t.fileRows.rowByFile) {
		return -1
	}
	return t.fileRows.rowByFile[file] - 1
}

func fileSideDotColor(side fileSide) style.Color {
	switch side {
	case sideConflict:
		return style.Palette.Danger
	case sideStaged:
		return style.Palette.Success
	case sideUnstaged:
		return style.Palette.Warning
	case sideUntracked:
		return style.Palette.Accent
	default:
		return style.Palette.TextMuted
	}
}

func treeSectionForKey(key string) fileSide {
	for _, side := range []fileSide{sideConflict, sideStaged, sideUnstaged, sideUntracked} {
		prefix := sectionKey(side)
		if key == prefix || key == prefix+"/" || strings.HasPrefix(key, prefix+"/") {
			return side
		}
	}
	return sideNone
}

// fileSectionRow 是分组标题：标题点名这一组是什么，右边是这一组的批量操作。
// 计数只留在图谱里的未提交改动徽章，这里不再重复一遍。
func (a *app) fileSectionRow(t *repoTab, side fileSide) {
	dot := fileSideDotColor(side)
	ui.Row().Style(style.Width(style.Fill), style.MinHeight(26), style.Padding(3, 6), style.Gap(6), style.Align(style.Center), style.Radius(4), style.Background(style.Palette.Surface)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
		ui.Text(fileSideTitle(side)).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text.Alpha(0.85)), style.SingleLine(true), style.NoShrink(true))
		ui.Box().Style(style.Grow(1), style.MinWidth(0))
		a.bulkStageButton(t, side)
	})
}

// bulkStageButton 是整份列表的批量操作，出现在分组标题右侧，或（只有一侧时）列表行尾。
// 它作用于整个仓库，筛选只是不出某些行，所以 tooltip 把范围说出来。
func (a *app) bulkStageButton(t *repoTab, side fileSide) {
	switch side {
	case sideConflict:
		// 冲突分组不提供「全部暂存」，避免绕过冲突解决流程。
		return
	case sideStaged:
		hasConflicts := t.hasWorktreeConflicts()
		tip := tr("全部取消暂存（整个仓库）")
		if hasConflicts {
			tip = tr("请先解决工作区冲突")
		}
		paneIconButton(fmt.Sprintf("staged-unstage-all-%d", t.id), tip, iconMinus).Disabled(hasConflicts).OnClick(func() {
			a.unstageAllWorktree(t)
		})
	case sideUnstaged:
		hasConflicts := t.hasWorktreeConflicts()
		tip := tr("全部暂存（整个仓库）")
		if hasConflicts {
			tip = tr("请先解决工作区冲突")
		}
		paneIconButton(fmt.Sprintf("unstaged-stage-all-%d", t.id), tip, iconPlus).Disabled(hasConflicts).OnClick(func() {
			a.stageAllWorktree(t)
		})
	case sideUntracked:
		for _, idx := range t.filteredFileIndices() {
			if t.compareFiles[idx].side == sideUnstaged {
				// 已有「未暂存」分组时不再重复显示第二个「全部暂存」按钮。
				return
			}
		}
		hasConflicts := t.hasWorktreeConflicts()
		tip := tr("全部暂存（整个仓库）")
		if hasConflicts {
			tip = tr("请先解决工作区冲突")
		}
		paneIconButton(fmt.Sprintf("untracked-stage-all-%d", t.id), tip, iconPlus).Disabled(hasConflicts).OnClick(func() {
			a.stageAllWorktree(t)
		})
	}
}

func (a *app) fileFlatList(t *repoTab) {
	ui.Dynamic(func() {
		if t.fileListRevision != nil {
			_ = t.fileListRevision.Get()
		}
		a.mountFileFlatList(t)
	})
}

func (a *app) mountFileFlatList(t *repoTab) {
	rows := t.flatFileRows()
	files := t.compareFiles
	if len(rows) == 0 && len(files) > 0 {
		if t.fileUnreadOnly && strings.TrimSpace(t.fileFilter) == "" {
			allFilesReviewedEmpty(func() { a.toggleFileUnreadFilter(t) })
		} else {
			noMatchingFiles(func() {
				t.setFileFilter("")
				if t.fileUnreadOnly {
					a.toggleFileUnreadFilter(t)
				}
			})
		}
		return
	}
	if t.fileListScroll == nil {
		t.fileListScroll = ui.NewScrollState()
	}
	selection := ui.NewSignal(t.currentFileRowKey())
	list := ui.List(rows, func(r fileListRow) string { return r.key(files) }, func(r fileListRow, item ui.ListRow) {
		if r.file < 0 {
			a.fileSectionRow(t, r.section)
			return
		}
		f := files[r.file]
		rowKey := f.rowKey()
		dir := filepath.Dir(f.path)
		if dir == "." {
			dir = tr("仓库根目录")
		}
		row := ui.Column().Style(style.Width(style.Fill), style.MinHeight(48), style.Padding(6, 10), style.Gap(4))
		hovered := ui.NewSignal(false)
		item.Element().OnHover(hovered.Set)
		showActions := func() bool {
			return hovered.Get() || (item.Selected() && (item.Element().FocusWithin() || (t.fileList.view != nil && t.fileList.view.FocusWithin())))
		}
		a.bindFileRow(t, item.Element(), rowKey, f.fullPath(), t.fileListScroll)
		row.Children(func() {
			ui.Row().Style(style.Gap(6), style.MinWidth(0), style.Height(20), style.Align(style.Center)).Children(func() {
				if t.worktree {
					a.worktreeStageCheckbox(t, f, "wt-stage-list")
				}
				if t.reviewRev == nil {
					t.reviewRev = ui.NewSignal(uint64(0))
				}
				viewed := func() bool {
					_ = t.reviewRev.Get()
					return t.fileViewed(rowKey)
				}
				ui.Text(filepath.Base(f.path)).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.MinWidth(0),
					style.When(viewed, style.TextColor(style.Palette.TextMuted)))
				ui.Show(func() bool { return !showActions() }, func() { t.fileRowMeta(r.file, f) })
				ui.Show(showActions, func() { a.fileHoverActions(t, rowKey, true) })
			})
			ui.Text(dir).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true),
				style.Grow(1), style.MinWidth(0), style.When(item.Selected, style.TextColor(style.Palette.Text.Alpha(0.75))))
		})
	}).Header(func(r fileListRow) bool { return r.file < 0 }).
		RowLabel(func(r fileListRow) string {
			if r.file < 0 {
				return fileSideTitle(r.section)
			}
			return files[r.file].rowLabel()
		}).Select(selection).
		OnActivate(func(r fileListRow) {
			if r.file >= 0 {
				t.rightInspectorClickFile = ""
				if curIdx, _, ok := t.findCompareFileByKey(files[r.file].rowKey()); ok {
					a.openReviewFromInspectFile(t, curIdx)
				}
			}
		})
	t.fileList.view, t.fileList.selected = list, selection
	list.Key(fmt.Sprintf("compare-files-%d", t.id)).
		Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 8), style.Gap(2)).
		TrackScroll(t.fileListScroll).
		OnChange(func() {
			if t.suppressFileRowOpen {
				t.suppressFileRowOpen = false
				if cur := t.currentFileRowKey(); cur != selection.Peek() {
					selection.Set(cur)
				}
				return
			}
			if idx := restoreFileIndex(t.compareFiles, selection.Peek()); idx >= 0 {
				a.openInspectFile(t, idx)
			}
		})
	if t.focusFileList && a.isReviewMode(t) {
		t.focusFileList = false
		list.Focus()
	}
	if t.fileList.pendingRow != nil {
		list.ScrollTo(*t.fileList.pendingRow, style.Alignment(0))
		t.fileList.pendingRow = nil
	}
}

func (a *app) bindFileRow(t *repoTab, row ui.Element, rowKey string, path string, scroll *ui.ScrollState) {
	row.Tooltip(func() string { return filePathTip(path, scroll.Scrolling()) })
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Mods == 0 &&
			ev.Clicks == 1 && !a.hasInspectDiff(t) && !t.suppressFileRowOpen {
			if _, _, ok := t.findCompareFileByKey(rowKey); ok {
				t.rightInspectorClickFile = rowKey
				t.rightInspectorClickRect = row.Bounds()
			}
		}
	})
	row.OnClick(func() {
		if t.suppressFileRowOpen {
			t.suppressFileRowOpen = false
			return
		}
		if idx, _, ok := t.findCompareFileByKey(rowKey); ok && (t.fileSel != idx || !a.hasInspectDiff(t)) {
			a.openInspectFile(t, idx)
		}
	})
	row.ContextMenu(func(m *ui.Menu) { a.fileRowMenu(m, t, rowKey) })
}

func (a *app) fileTreeList(t *repoTab) {
	ui.Dynamic(func() {
		if t.fileListRevision != nil {
			_ = t.fileListRevision.Get()
		}
		a.mountFileTreeList(t)
	})
}

func (a *app) mountFileTreeList(t *repoTab) {
	tree := t.prepareFileTree()
	if len(tree.roots) == 0 && len(t.compareFiles) > 0 {
		if t.fileUnreadOnly && strings.TrimSpace(t.fileFilter) == "" {
			allFilesReviewedEmpty(func() { a.toggleFileUnreadFilter(t) })
		} else {
			noMatchingFiles(func() {
				t.setFileFilter("")
				if t.fileUnreadOnly {
					a.toggleFileUnreadFilter(t)
				}
			})
		}
		return
	}
	if t.fileTreeScroll == nil {
		t.fileTreeScroll = ui.NewScrollState()
	}
	t.syncFileOutlineSelDeferred(tree, ui.Current())
	selection := t.fileOutline.selected
	grouped := t.groupedFileSides()
	activeStickySide := func() fileSide {
		if !grouped || t.fileTreeScroll == nil || t.fileTreeScroll.Y() <= 4 || t.fileOutline.view == nil || !t.fileOutline.view.Valid() {
			return sideNone
		}
		first, _ := t.fileOutline.view.Visible()
		if first < 0 {
			return sideNone
		}
		firstKey := t.fileOutline.Item(first)
		if n, ok := tree.nodes[firstKey]; ok && n.section != sideNone {
			return sideNone
		}
		return treeSectionForKey(firstKey)
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		ui.Dynamic(func() {
			side := activeStickySide()
			if side == sideNone {
				return
			}
			ui.Box().Key(fmt.Sprintf("tree-sticky-header-%d", t.id)).
				Style(style.Width(style.Fill), style.Padding(2, 6), style.NoShrink(true),
					style.Background(style.Palette.Background),
					style.BorderColor(style.Palette.Border.Alpha(0.6)), style.BorderWidth(0, 0, 1, 0)).
				Children(func() {
					a.fileSectionRow(t, side)
				})
		})
		outline := ui.Tree(tree.roots, func(key string) string { return key }, tree.children, func(key string, item ui.TreeRow) {
			n := tree.nodes[key]
			if n.section != sideNone {
				a.fileSectionRow(t, n.section)
				return
			}
			file := n.file >= 0 && n.file < len(t.compareFiles)
			row := ui.Row().Style(style.Gap(5), style.MinWidth(0), style.Grow(1), style.Height(20), style.Padding(1, 0), style.Align(style.Center))
			hovered := ui.NewSignal(false)
			item.Element().OnHover(hovered.Set)
			showActions := func() bool {
				return hovered.Get() || (item.Selected() && (item.Element().FocusWithin() || (t.fileOutline.view != nil && t.fileOutline.view.FocusWithin())))
			}
			var rowKey string
			if file {
				rowKey = t.compareFiles[n.file].rowKey()
				a.bindFileRow(t, item.Element(), rowKey, t.compareFiles[n.file].fullPath(), t.fileTreeScroll)
			} else {
				row.Tooltip(key)
			}
			row.Children(func() {
				if t.worktree && file {
					a.worktreeStageCheckbox(t, t.compareFiles[n.file], "wt-stage-tree")
				}
				name := ui.Text(n.name).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				if file {
					f := t.compareFiles[n.file]
					if t.reviewRev == nil {
						t.reviewRev = ui.NewSignal(uint64(0))
					}
					viewed := func() bool {
						_ = t.reviewRev.Get()
						return t.fileViewed(rowKey)
					}
					name.Style(style.When(viewed, style.TextColor(style.Palette.TextMuted)))
					ui.Show(func() bool { return !showActions() }, func() { t.fileRowMeta(n.file, f) })
					ui.Show(showActions, func() { a.fileHoverActions(t, rowKey, true) })
				}
			})
		}).Expanded(t.fileOutline.Open).Indent(ui.Current().Theme().Space(1.5)).
			RowLabel(func(key string) string {
				n := tree.nodes[key]
				if n.section != sideNone {
					return fileSideTitle(n.section)
				}
				if n.dir || n.file < 0 || n.file >= len(t.compareFiles) {
					return n.name
				}
				return t.compareFiles[n.file].rowLabel()
			}).Select(selection).
			OnActivate(func(key string) {
				n := tree.nodes[key]
				if !n.dir && n.file >= 0 && n.file < len(t.compareFiles) {
					t.rightInspectorClickFile = ""
					if curIdx, _, ok := t.findCompareFileByKey(t.compareFiles[n.file].rowKey()); ok {
						a.openReviewFromInspectFile(t, curIdx)
					}
				}
			})
		t.fileOutline.view = outline
		t.fileOutline.tree = tree
		outline.Key(fmt.Sprintf("compare-tree-%d", t.id)).
			Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 6), style.Gap(1)).
			TrackScroll(t.fileTreeScroll).
			OnChange(func() {
				if t.suppressFileRowOpen {
					t.suppressFileRowOpen = false
					t.syncFileOutlineSel(tree)
					return
				}
				key := selection.Peek()
				t.fileOutlineSel = tree.rowOf(key, t.fileOutline.Open)
				n, ok := tree.nodes[key]
				if ok && !n.dir && n.file >= 0 {
					a.openInspectFile(t, n.file)
				}
			})
		if t.focusFileList && a.isReviewMode(t) {
			t.focusFileList = false
			outline.Focus()
		}
	})
}

func (a *app) fileRowMenu(m *ui.Menu, t *repoTab, rowKey string) {
	c := ui.Current()
	_, f, ok := t.findCompareFileByKey(rowKey)
	if !ok {
		return
	}
	resolve := func() (int, fileChange, bool) {
		return t.findCompareFileByKey(rowKey)
	}
	if !a.isReviewMode(t) {
		m.Item(tr("在审查模式打开")).OnClick(func() {
			if curIdx, _, ok := resolve(); ok {
				a.openReviewFromInspectFile(t, curIdx)
			}
		})
	}
	if t.worktree {
		a.worktreeFileMenu(m, t, f)
	}
	if !t.worktree {
		m.Item(tr("行追溯")).OnClick(func() {
			if curIdx, cur, ok := resolve(); ok {
				if a.isReviewMode(t) {
					a.openReviewFromInspectFile(t, curIdx)
					if entry, hasCur := t.nav.currentEntry(); hasCur && entry.target.allowsView(reviewViewBlame) {
						a.reviewSetView(t, reviewViewBlame)
						return
					}
				}
				a.openReviewBlame(t, hashHex(t.diffTo), cur.path, 0)
			}
		})
		// 容器仓库只读历史，不提供恢复文件到工作区。
		if !isDockerRepoPath(t.path) {
			m.Item(tr("恢复历史文件") + "…").OnClick(func() {
				if _, cur, ok := resolve(); ok {
					a.openOperation("恢复历史文件", hashHex(t.diffTo), cur.path)
				}
			})
		}
	} else if t.worktree && f.extra != "未跟踪" {
		m.Item(tr("行追溯")).OnClick(func() {
			if curIdx, cur, ok := resolve(); ok {
				if a.isReviewMode(t) {
					a.openReviewFromInspectFile(t, curIdx)
					if entry, hasCur := t.nav.currentEntry(); hasCur && entry.target.allowsView(reviewViewBlame) {
						a.reviewSetView(t, reviewViewBlame)
						return
					}
				}
				a.openReviewBlame(t, "", cur.path, 0)
			}
		})
	}
	m.Item(tr("查看此版本完整文件")).OnClick(func() {
		if curIdx, cur, ok := resolve(); ok {
			if a.isReviewMode(t) {
				a.openReviewFromInspectFile(t, curIdx)
				a.reviewSetView(t, reviewViewSource)
				return
			}
			rev := hashHex(t.diffTo)
			revLabel := shortHash(t.diffTo)
			if t.worktree {
				rev = "worktree"
				revLabel = "工作区"
			}
			a.openReviewFileAtLine(t, cur.path, rev, revLabel, 0)
		}
	})
	if t.query.filePath == "" || a.isReviewMode(t) {
		m.Item(tr("查看文件历史")).OnClick(func() {
			if curIdx, _, ok := resolve(); ok {
				a.openFileHistoryAt(t, curIdx)
			}
		})
	}
	m.Separator()
	if f.oldPath != "" && f.oldPath != f.path {
		m.Item(tr("复制旧路径")).OnClick(func() {
			if _, cur, ok := resolve(); ok {
				c.WriteClipboard(formatDiffLocation(t.path, cur, diffPathOld, 0, false))
			}
		})
	}
	m.Item(tr("复制相对路径")).OnClick(func() {
		if _, cur, ok := resolve(); ok {
			copyFilePath(t.path, cur.path, 0)
		}
	})
	m.Item(absolutePathMenuLabel(t.path)).OnClick(func() {
		if _, cur, ok := resolve(); ok {
			copyFilePath(t.path, cur.path, ui.Alt)
		}
	})
	// 容器里的文件没有本机外部编辑器或访达位置；只保留复制容器内路径。
	if isDockerRepoPath(t.path) {
		return
	}
	m.Separator()
	m.Item(a.openEditorMenuLabelForContext(t.worktree)).OnClick(func() {
		if _, cur, ok := resolve(); ok {
			fullPath := repoFilePath(t.path, cur.path, true)
			if _, err := os.Stat(fullPath); err != nil {
				c.Toast(tr("工作区中不存在此文件"))
			} else if err := a.openInEditor(fullPath); err != nil {
				c.Toast(trMessage("打开失败: " + err.Error()))
			}
		}
	})
	revealName := "在访达中显示"
	if runtime.GOOS != "darwin" {
		revealName = "在文件管理器中显示"
	}
	m.Item(tr(revealName)).OnClick(func() {
		if _, cur, ok := resolve(); ok {
			fullPath := repoFilePath(t.path, cur.path, true)
			if _, err := os.Stat(fullPath); err != nil {
				c.Toast(tr("工作区中不存在此文件"))
			} else if err := revealInFileManager(fullPath); err != nil {
				c.Toast(trMessage("定位失败: " + err.Error()))
			}
		}
	})
	return
}

func (a *app) fileDiffContent(diff *editor.DiffState, simple *simpleDiff, imgDiff *imageDiff, note string, loading bool, viewMode int, fitActual bool) {
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case loading:
		busyBlock("diff-file-loading", tr("正在读取文件…"), "").Style(style.Grow(1))
	case imgDiff != nil:
		a.imageDiffView(imgDiff, viewMode, fitActual)
	case note != "":
		ui.Column().Style(style.Grow(1), style.Padding(16)).Children(func() {
			ui.Text(trMessage(note)).Style(style.TextColor(style.Palette.TextMuted))
		})
	case simple != nil:
		mono := a.effectiveMonoFont()
		simple.old.Font.Family = mono
		simple.new.Font.Family = mono
		simple.old.Label = tr("原版本")
		simple.new.Label = tr("新版本")
		simple.old.RenderFindBar = renderFindBar
		simple.new.RenderFindBar = renderFindBar
		simple.old.Bindings = []editor.Binding{{Key: ui.KeyEscape, Command: editor.NoCommand}}
		simple.new.Bindings = []editor.Binding{{Key: ui.KeyEscape, Command: editor.NoCommand}}
		ui.Row().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			editor.View(&simple.old).Key("large-diff-old").Style(style.Grow(1), style.Basis(0), style.Height(style.Fill), style.MinWidth(0))
			editor.View(&simple.new).Key("large-diff-new").Style(style.Grow(1), style.Basis(0), style.Height(style.Fill), style.MinWidth(0))
		})
	case diff != nil:
		a.prepareDiffState(diff)
		diff.RenderFindBar = renderFindBar
		editor.DiffView(diff).Key("file-diff").Style(style.Grow(1), style.MinHeight(0))
	}
}

func renderFindBar(anchor ui.Element, f *editor.FindBar) {
	// 查找栏建在编辑器内部，跟随编辑器布局。并排差异由 MyGo 负责用同一栏查找两侧。
	anchor.Style(style.Width(360), style.MaxWidth(style.Percent(100)), style.Cursor(style.CursorDefault)).
		Role(ui.RoleToolbar).Label(tr("文件内查找"))
	// 内容随查找栏开关重新挂载，避免复用的锚点累积旧控件。
	renderFindBarContent(ui.Column().Style(style.Width(style.Fill)), f)
}

// findQueryDelay keeps fast typing from scrolling and repainting after every letter.
const findQueryDelay = 150 * time.Millisecond

func renderFindBarContent(bar ui.Element, f *editor.FindBar) {
	c := ui.Current()
	query := ui.NewSignal(f.Query().Peek())
	var cancel func()
	cancelPending := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.OnCleanup(cancelPending)
	ui.Watch(f.Query().Get, func(text, _ string) {
		cancelPending()
		query.Set(text)
	})
	commit := func() {
		cancelPending()
		f.Query().Set(query.Peek())
	}

	radius := func() float32 { return c.Theme().Radius }
	bar.Style(style.Padding(6), style.Gap(4), style.Background(style.Palette.Surface),
		style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(radius))
	bar.Children(func() {
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			input := ui.TextInput(query).Placeholder(tr("查找"))
			input.Key("query").Label(tr("查找内容")).Style(style.Grow(1), style.MinWidth(0))
			input.OnChange(func() {
				cancelPending()
				if query.Peek() == "" {
					commit()
					return
				}
				cancel = c.After(findQueryDelay, commit)
			}).OnSubmit(commit).OnShortcut(0, ui.KeyEnter, commit)
			f.QueryInput(input)
		})
		ui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
			toggle := func(value *ui.Signal[bool], label, tip string) {
				b := ui.ToggleBase(value).Key(tip).Label(tr(tip)).Tooltip(tr(tip)).
					Style(style.Padding(2, 4), style.NoShrink(true), style.Radius(radius),
						style.When(value.Get, style.Background(style.Palette.Accent.Alpha(0.16)), style.TextColor(style.Palette.Accent)),
					).KeepFocus()
				b.Children(func() { ui.Text(tr(label)).Style(style.FontSize(12), style.SingleLine(true)) })
			}
			toggle(f.CaseSensitive(), "Aa", "区分大小写")
			toggle(f.WholeWord(), "ab", "全字匹配")
			toggle(f.Regexp(), ".*", "正则表达式")
			toggle(f.InSelection(), "[ ]", "在选区中查找")
			ui.Box().Style(style.Grow(1))
			button := func(label, tip string, action func()) {
				b := ui.ButtonBase().Key(tip).Label(tr(tip)).Tooltip(tr(tip)).
					Style(style.Padding(2, 4), style.NoShrink(true), style.Radius(radius)).KeepFocus().OnClick(action)
				b.Children(func() { ui.Text(tr(label)).Style(style.FontSize(12), style.SingleLine(true)) })
			}
			button("↑", "上一个匹配", func() { commit(); f.Previous() })
			button("↓", "下一个匹配", func() { commit(); f.Next() })
			button("✕", "关闭查找", f.Close)
		})
		ui.Text(func() string {
			status := f.Status().Get()
			if status == "" || query.Get() != f.Query().Get() {
				return " "
			}
			return status
		}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)).Role(ui.RoleStatus)
	})
}

// Only a worker touches these buffers and caches until ownership is handed to UI.
type simpleDiff struct{ old, new editor.State }

func diffSpanExceeds(oldb, newb []byte, limit int) bool {
	if len(oldb) == 0 && len(newb) == 0 {
		return false
	}
	oldLines := strings.Split(string(oldb), "\n")
	newLines := strings.Split(string(newb), "\n")
	if len(oldLines) <= limit && len(newLines) <= limit {
		return false
	}
	start := 0
	for start < len(oldLines) && start < len(newLines) && oldLines[start] == newLines[start] {
		start++
	}
	oldEnd, newEnd := len(oldLines), len(newLines)
	for oldEnd > start && newEnd > start && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}
	return oldEnd-start > limit || newEnd-start > limit
}

func prepareDiffData(oldb, newb []byte, path string) diffPayload {
	oldBuf, newBuf := editor.NewBuffer(string(oldb)), editor.NewBuffer(string(newb))
	if oldBuf.LineCount() > 100000 || newBuf.LineCount() > 100000 {
		return diffPayload{oldBuf: oldBuf, newBuf: newBuf, simple: true}
	}
	lang := editor.LanguageFor(path)
	oldBuf.SetLanguage(lang)
	newBuf.SetLanguage(lang)
	return diffPayload{
		oldBuf:         oldBuf,
		newBuf:         newBuf,
		maybeLargeHunk: diffSpanExceeds(oldb, newb, 2000),
	}
}

func prepareDiff(oldb, newb []byte, path string) (*editor.DiffState, *simpleDiff) {
	d, simple, _, _ := prepareDiffData(oldb, newb, path).materialize()
	return d, simple
}

// diffReviewContext 说出这批 diff 的来源，作为已读和笔记的生命周期键。
func diffReviewContext(t *repoTab, from, to [20]byte) string {
	if t.worktree {
		return "worktree"
	}
	return hashHex(from) + ":" + hashHex(to)
}

// fileContentStamp 是两侧内容的指纹。判定失效不能看 status：M 还是 M，
// 内容可能已经变了。
func fileContentStamp(s *fileDiffSource) string {
	if s == nil || (len(s.old) == 0 && len(s.new) == 0) {
		return ""
	}
	sum := sha256.New()
	sum.Write(s.old)
	sum.Write([]byte{'\n'})
	sum.Write(s.new)
	return hex.EncodeToString(sum.Sum(nil))
}

// applyFileStamp 记下这一行内容现在的指纹，内容变了就把已读作废。
func (t *repoTab) applyFileStamp(key, stamp string) {
	if stamp == "" {
		return
	}
	if t.reviewed == nil {
		t.reviewed = map[string]fileReview{}
	}
	rec := t.reviewed[key]
	if rec.stamp == stamp {
		return
	}
	if rec.pendingCheck != 0 {
		rec.viewed = rec.previousStamp == stamp
		rec.previousStamp, rec.pendingCheck = "", 0
		if rec.viewed {
			counts := t.reviewCounts()
			counts.viewed += counts.byKey[key]
		}
	}
	if rec.stamp != "" && rec.viewed {
		counts := t.reviewCounts()
		counts.viewed -= counts.byKey[key]
		rec.viewed = false
	}
	rec.stamp = stamp
	t.reviewed[key] = rec
	if t.reviewRev == nil {
		t.reviewRev = ui.NewSignal(uint64(0))
	}
	t.reviewRev.Set(t.reviewRev.Peek() + 1)
	if t.fileUnreadOnly {
		t.invalidateFileList()
	}
}

// reviewRevision is what the file list follows as files are marked read.
func (t *repoTab) reviewRevision() uint64 {
	if t.reviewRev == nil {
		return 0
	}
	return t.reviewRev.Peek()
}

// fileViewed 说这一行是否已标记为已读。
func (t *repoTab) fileViewed(key string) bool { return t.reviewed[key].viewed }

// fileStampKnown reports whether this row has a verified content stamp.
func (t *repoTab) fileStampKnown(key string) bool { return t.reviewed[key].stamp != "" }

// toggleFileReviewed 在已读和未读之间切换一个文件。
func (t *repoTab) toggleFileReviewed(key string) {
	if t.reviewed == nil {
		t.reviewed = map[string]fileReview{}
	}
	rec := t.reviewed[key]
	counts := t.reviewCounts()
	rec.viewed = !rec.viewed
	if rec.viewed {
		counts.viewed += counts.byKey[key]
	} else {
		counts.viewed -= counts.byKey[key]
	}
	t.reviewed[key] = rec
	if t.reviewRev == nil {
		t.reviewRev = ui.NewSignal(uint64(0))
	}
	t.reviewRev.Set(t.reviewRev.Peek() + 1)
	if t.fileUnreadOnly {
		t.invalidateFileList()
	}
}

type fileReviewCounts struct {
	files  []fileChange
	byKey  map[string]int
	viewed int
}

func (t *repoTab) reviewCounts() *fileReviewCounts {
	c := &t.fileReviewCounts
	if c.byKey != nil && sameFileList(c.files, t.compareFiles) {
		return c
	}
	*c = fileReviewCounts{files: t.compareFiles, byKey: make(map[string]int, len(t.compareFiles))}
	for _, f := range t.compareFiles {
		key := f.rowKey()
		c.byKey[key]++
		if t.fileViewed(key) {
			c.viewed++
		}
	}
	return c
}

func (t *repoTab) reviewedCount() (viewed, total int) {
	if len(t.reviewed) == 0 {
		return 0, len(t.compareFiles)
	}
	return t.reviewCounts().viewed, len(t.compareFiles)
}

// currentFileRowKey 是详情面板正在看的那一行的身份。
func (t *repoTab) currentFileRowKey() string {
	if t.fileSel >= 0 && t.fileSel < len(t.compareFiles) {
		return t.compareFiles[t.fileSel].rowKey()
	}
	return ""
}

// currentFilePath 是详情面板正在看的文件。
func (t *repoTab) currentFilePath() string {
	if t.fileSel >= 0 && t.fileSel < len(t.compareFiles) {
		return t.compareFiles[t.fileSel].path
	}
	return ""
}

// notesFor 是这一行上的笔记。键是行的身份，同名文件的两侧各算各的。
func (t *repoTab) notesFor(key string) []diffNote {
	if key == "" {
		return nil
	}
	var out []diffNote
	for _, n := range t.diffNotes {
		if n.noteKey() == key {
			out = append(out, n)
		}
	}
	return out
}

// copyDiffNotes 把这次对比里的笔记写成 Markdown 复制到剪贴板。
func (a *app) copyDiffNotes(t *repoTab) {
	c := ui.Current()
	if len(t.diffNotes) == 0 {
		return
	}
	seen := map[string]bool{}
	keys := make([]string, 0, len(t.diffNotes))
	pathOf := map[string]string{}
	for _, n := range t.diffNotes {
		key := n.noteKey()
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
			pathOf[key] = n.noteLabel()
		}
	}
	sort.Strings(keys)
	current := t.currentFileRowKey()
	var b strings.Builder
	for _, key := range keys {
		var d *editor.DiffState
		if key == current {
			d = t.diff // 只有当前装载的文件拿得到代码上下文。
		}
		b.WriteString(renderNotesMarkdown(d, t.notesFor(key), pathOf[key]))
	}
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	c.WriteClipboard(b.String())
	c.Toast(tr("已复制审阅笔记"))
}

// noteContextLines 是导出时每条笔记带的上下文行数。
const noteContextLines = 3

// renderNotesMarkdown 把笔记写成 Markdown：路径、行号、前后各 3 行代码和正文。
// d 是这条路径当前装载的 diff，为 nil 时只有路径、行号和正文。
func renderNotesMarkdown(d *editor.DiffState, notes []diffNote, path string) string {
	if len(notes) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n", path)
	for _, n := range notes {
		// 导出的是文档，不是界面文案：这里不套 tr。
		side := "新"
		if n.Side == "old" {
			side = "旧"
		}
		fmt.Fprintf(&b, "\n### L%d (%s)\n", n.Line, side)
		if snippet := noteSnippet(d, n); snippet != "" {
			fmt.Fprintf(&b, "\n```diff\n%s```\n", snippet)
		}
		b.WriteString("\n")
		for _, line := range strings.Split(n.Text, "\n") {
			fmt.Fprintf(&b, "> %s\n", line)
		}
	}
	return b.String()
}

// noteSnippet 取笔记行前后各 3 行，改动的行照 diff 的样子打上 + 或 -。
func noteSnippet(d *editor.DiffState, n diffNote) string {
	if d == nil {
		return ""
	}
	buf := d.New
	if n.Side == "old" {
		buf = d.Old
	}
	if buf == nil || buf.Len() == 0 {
		return ""
	}
	start := max(n.Line-noteContextLines, 1)
	end := min(n.Line+noteContextLines, buf.LineCount())
	if start > end {
		return ""
	}
	var b strings.Builder
	for line := start; line <= end; line++ {
		mark := " "
		if noteLineChanged(d, n.Side, line) {
			mark = "+"
			if n.Side == "old" {
				mark = "-"
			}
		}
		b.WriteString(mark + buf.Line(line-1) + "\n")
	}
	return b.String()
}

// noteLineChanged 说这一行是否在改动块里：行号从 1 起，diff 的从 0 起。
func noteLineChanged(d *editor.DiffState, side string, line int) bool {
	i := line - 1
	for _, h := range d.Hunks() {
		if side == "old" {
			if i >= h.OldStart && i < h.OldEnd {
				return true
			}
		} else if i >= h.NewStart && i < h.NewEnd {
			return true
		}
	}
	return false
}
