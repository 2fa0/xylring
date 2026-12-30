package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const reviewHistoryPageSize = 50

type reviewHistoryItem struct {
	key              string
	kind             string // "worktree", "index", "commit"
	hash             [20]byte
	parents          [][20]byte
	path             string
	oldPath          string
	status           string
	subject          string
	author           string
	when             string
	statsLoaded      bool
	statsUnavailable bool
	additions        int
	deletions        int
}

func (it reviewHistoryItem) versionRef() reviewVersionRef {
	switch it.kind {
	case "worktree":
		return reviewVersionRef{kind: "worktree", path: it.path, label: tr("工作区")}
	case "index":
		return reviewVersionRef{kind: "index", path: it.path, label: tr("暂存区")}
	default:
		return reviewVersionRef{kind: "commit", hash: it.hash, path: it.path, label: shortHash(it.hash)}
	}
}

type reviewHistoryState struct {
	fileKey       string
	startHash     [20]byte
	startPath     string
	sourceKind    reviewSourceKind
	items         []reviewHistoryItem
	seen          map[string]bool
	commitCount   int
	loading       bool
	hasMore       bool
	errText       string
	gen           uint64
	cancel        context.CancelFunc
	selectedKey   string
	compareOrder  []string
	statsRevision uint64
	statsInFlight map[string]bool
	scroll        *ui.ScrollState
}

func (h *reviewHistoryState) cancelLoad() {
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
}

func (h *reviewHistoryState) findItem(key string) (reviewHistoryItem, bool) {
	for _, it := range h.items {
		if it.key == key {
			return it, true
		}
	}
	return reviewHistoryItem{}, false
}

func (h *reviewHistoryState) compareIndex(key string) int {
	return slices.Index(h.compareOrder, key)
}

func (h *reviewHistoryState) isPickingCompare() bool {
	return len(h.compareOrder) > 0
}

func (a *app) reviewHistoryKeyFor(tab *repoTab, src reviewSource, target reviewFileTarget) (key string, startHash [20]byte, startPath string) {
	ver := resolveReviewSourceVersion(target)
	startPath = ver.path
	if startPath == "" {
		startPath = target.path
	}
	switch src.kind {
	case reviewSourceWorktree, reviewSourceRepoTree:
		startHash = tab.head
		if src.to != zeroHash {
			startHash = src.to
		}
	case reviewSourceCommit:
		startHash = src.to
		if target.status == "D" && src.from != zeroHash {
			startHash = src.from
		}
	case reviewSourceCompare:
		startHash = src.to
		if target.status == "D" && src.from != zeroHash {
			startHash = src.from
		}
	}
	return fmt.Sprintf("%d|%s|%s", src.kind, hashHex(startHash), startPath), startHash, startPath
}

func reviewHistoryVersionKey(ref reviewVersionRef) string {
	if ref.kind == "commit" {
		return "commit:" + hashHex(ref.hash)
	}
	return ref.kind
}

func (a *app) loadReviewFileHistory(tab *repoTab, reset bool) {
	a.requestReviewHistory(tab, reset, false)
}

func (a *app) requestReviewHistory(tab *repoTab, reset, more bool) {
	if tab == nil {
		return
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return
	}
	target := cur.target
	if target.leftPane == reviewLeftHistory && cur.historyOrigin.path != "" {
		target = cur.historyOrigin
	}
	key, startHash, startPath := a.reviewHistoryKeyFor(tab, cur.source, target)
	if more && (tab.history.fileKey != key || !tab.history.hasMore) {
		return
	}
	if startPath == "" {
		return
	}
	if !reset && tab.history.fileKey == key && (tab.history.loading || (!more && len(tab.history.items) > 0)) {
		return
	}

	tab.history.cancelLoad()
	tab.history.gen++
	tab.history.statsInFlight = map[string]bool{}
	gen := tab.history.gen

	if reset || tab.history.fileKey != key {
		tab.history.fileKey = key
		tab.history.startHash = startHash
		tab.history.startPath = startPath
		tab.history.sourceKind = cur.source.kind
		tab.history.items = nil
		tab.history.seen = map[string]bool{}
		tab.history.commitCount = 0
		tab.history.hasMore = false
		tab.history.errText = ""
		tab.history.selectedKey = ""
		tab.history.compareOrder = nil

		// Worktree source prepends distinct uncommitted versions (Worktree / Index).
		if cur.source.kind == reviewSourceWorktree {
			hasUnstaged := false
			hasStaged := false
			for _, f := range tab.compareFiles {
				if f.path != startPath && f.oldPath != startPath {
					continue
				}
				if f.side == sideUnstaged || f.side == sideUntracked {
					hasUnstaged = true
				} else if f.side == sideStaged {
					hasStaged = true
				}
			}
			if hasUnstaged {
				item := reviewHistoryItem{
					key:     "worktree",
					kind:    "worktree",
					path:    startPath,
					subject: tr("工作区未暂存改动"),
					when:    tr("现在"),
				}
				tab.history.items = append(tab.history.items, item)
				tab.history.seen[item.key] = true
			}
			if hasStaged {
				item := reviewHistoryItem{
					key:     "index",
					kind:    "index",
					path:    startPath,
					subject: tr("暂存区改动"),
					when:    tr("暂存"),
				}
				tab.history.items = append(tab.history.items, item)
				tab.history.seen[item.key] = true
			}
		}
	}

	if startHash == zeroHash {
		tab.history.loading = false
		tab.history.hasMore = false
		a.updateWindowPage()
		return
	}

	tab.history.errText = ""
	tab.history.loading = true
	skip := tab.history.commitCount
	repoPath := tab.path
	q := historyQuery{
		filePath: startPath,
		fileAt:   startHash,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	tab.history.cancel = cancel

	go func() {
		defer cancel()
		var batch []commit
		err := streamFileHistory(ctx, repoPath, q, skip, reviewHistoryPageSize+1, func(c commit) error {
			batch = append(batch, c)
			return nil
		})
		a.post(func() {
			if tab.closed || tab.history.gen != gen {
				return
			}
			tab.history.loading = false
			if err != nil {
				tab.history.errText = err.Error()
				a.updateWindowPage()
				return
			}
			hasMore := len(batch) > reviewHistoryPageSize
			if hasMore {
				batch = batch[:reviewHistoryPageSize]
			}
			tab.history.hasMore = hasMore
			for _, c := range batch {
				k := "commit:" + hashHex(c.hash)
				if tab.history.seen[k] {
					continue
				}
				tab.history.seen[k] = true
				p := startPath
				oldP := ""
				status := "M"
				if c.file != nil {
					if c.file.path != "" {
						p = c.file.path
					}
					oldP = c.file.oldPath
					if c.file.status != "" {
						status = c.file.status
					}
				}
				tab.history.items = append(tab.history.items, reviewHistoryItem{
					key:     k,
					kind:    "commit",
					hash:    c.hash,
					parents: slices.Clone(c.parents),
					path:    p,
					oldPath: oldP,
					status:  status,
					subject: c.subject,
					author:  c.author,
					when:    c.whenText(),
				})
				tab.history.commitCount++
			}
			a.updateWindowPage()
		})
	}()
}

func (a *app) loadReviewHistoryRowStat(tab *repoTab, item reviewHistoryItem) {
	if tab == nil || item.statsLoaded || item.statsUnavailable || item.kind != "commit" {
		return
	}
	if tab.history.statsInFlight == nil {
		tab.history.statsInFlight = map[string]bool{}
	}
	if tab.history.statsInFlight[item.key] {
		return
	}
	tab.history.statsInFlight[item.key] = true
	gen := tab.history.gen
	repoPath := tab.path
	hashStr := hashHex(item.hash)
	filePath := item.path
	itemKey := item.key

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := runGitLimit(ctx, repoPath, 64<<10, "diff-tree", "--no-commit-id", "-r", "--numstat", "--root", "-M", hashStr, "--", ":(literal)"+filePath)
		add, del, ok := parseNumstatSingle(string(out))
		a.post(func() {
			if tab.closed || tab.history.gen != gen {
				return
			}
			delete(tab.history.statsInFlight, itemKey)
			for i := range tab.history.items {
				if tab.history.items[i].key == itemKey {
					if err != nil || !ok {
						tab.history.items[i].statsUnavailable = true
						return
					}
					tab.history.statsRevision++
					tab.history.items[i].statsLoaded = true
					tab.history.items[i].additions = add
					tab.history.items[i].deletions = del
					break
				}
			}
			a.updateWindowPage()
		})
	}()
}

func parseNumstatSingle(raw string) (add, del int, ok bool) {
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 3 {
			continue
		}
		if fields[0] == "-" || fields[1] == "-" {
			return 0, 0, false
		}
		a, errA := strconv.Atoi(fields[0])
		d, errD := strconv.Atoi(fields[1])
		if errA != nil || errD != nil {
			continue
		}
		return a, d, true
	}
	return 0, 0, false
}

// previewReviewHistoryItem updates only the right reader for the clicked history snapshot
// without pushing a new source. Switching back to 改动文件 restores the original file.
func (a *app) previewReviewHistoryItem(tab *repoTab, item reviewHistoryItem) {
	defer a.updateWindowPage()
	if tab == nil {
		return
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return
	}
	if cur.target.compareActive {
		tab.history.compareOrder = nil
	}
	a.checkpointReview(tab)
	tab.history.selectedKey = item.key
	next := cur.target
	next.compareActive = false
	next.compareBase = reviewVersionRef{}
	next.compareTarget = reviewVersionRef{}
	next.leftPane = reviewLeftHistory
	next.path = item.path
	if item.oldPath != "" {
		next.oldPath = item.oldPath
	} else {
		next.oldPath = item.path
	}
	next.status = item.status
	next.currentSide = reviewSideAuto
	if item.status == "D" {
		next.currentSide = reviewSideOld
	}
	next.historySnapshotKind = item.kind
	next.historySnapshot = item.hash

	switch item.kind {
	case "worktree":
		next.baseRev = reviewVersionRef{kind: "index", path: item.path, label: tr("暂存区")}
		next.targetRev = reviewVersionRef{kind: "worktree", path: item.path, label: tr("工作区")}
	case "index":
		next.baseRev = reviewVersionRef{kind: "commit", hash: tab.head, path: item.path, label: "HEAD"}
		next.targetRev = reviewVersionRef{kind: "index", path: item.path, label: tr("暂存区")}
	default:
		if len(item.parents) > 0 {
			oldP := item.oldPath
			if oldP == "" {
				oldP = item.path
			}
			next.baseRev = reviewVersionRef{kind: "commit", hash: item.parents[0], path: oldP, label: shortHash(item.parents[0])}
		} else {
			next.baseRev = reviewVersionRef{kind: "empty", path: item.path}
		}
		next.targetRev = reviewVersionRef{kind: "commit", hash: item.hash, path: item.path, label: shortHash(item.hash)}
	}
	if !next.allowsView(next.view) {
		next.view = reviewViewSource
	}
	tab.nav.updateReviewInPlace(next, cur.pos, true)
	a.loadReviewTarget(tab)
}

// reviewOpenHistoryCommit explicitly drills down into the chosen commit as a new review source.
func (a *app) reviewOpenHistoryCommit(tab *repoTab, hash [20]byte, filePath string, line int) {
	defer a.updateWindowPage()
	if tab == nil || hash == zeroHash {
		return
	}
	var parentHash [20]byte
	if idx := tab.indexOf(hash); idx >= 0 {
		if len(tab.commits[idx].parents) > 0 {
			parentHash = tab.commits[idx].parents[0]
		}
	} else {
		// Commit not yet loaded in timeline commits: resolve parent synchronously via git if local.
		if parents := a.lookupCommitParents(tab.path, hash); len(parents) > 0 {
			parentHash = parents[0]
		}
	}
	src := reviewSource{
		kind: reviewSourceCommit,
		from: parentHash,
		to:   hash,
	}
	target := reviewFileTarget{
		path:      filePath,
		oldPath:   filePath,
		status:    "M",
		view:      reviewViewDiff,
		leftPane:  reviewLeftFiles,
		targetRev: reviewVersionRef{kind: "commit", hash: hash, path: filePath, label: shortHash(hash)},
	}
	if parentHash != zeroHash {
		target.baseRev = reviewVersionRef{kind: "commit", hash: parentHash, path: filePath, label: shortHash(parentHash)}
	} else {
		target.baseRev = reviewVersionRef{kind: "empty", path: filePath}
	}
	tab.history.compareOrder = nil
	a.checkpointReview(tab)
	tab.nav.pushReview(src, target, reviewReadingPos{line: line}, nil)
	a.syncReviewCommit(tab, src)
	a.loadReviewTarget(tab)
}

func (a *app) lookupCommitParents(repoPath string, hash [20]byte) [][20]byte {
	if repoPath == "" || hash == zeroHash {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := runGitLimit(ctx, repoPath, 4096, "rev-list", "--parents", "-n", "1", hashHex(hash))
	if err != nil {
		return nil
	}
	fields := strings.Fields(strings.TrimSpace(string(out)))
	if len(fields) <= 1 {
		return nil
	}
	parents := make([][20]byte, 0, len(fields)-1)
	for _, f := range fields[1:] {
		if h, ok := parseHashHex(f); ok {
			parents = append(parents, h)
		}
	}
	return parents
}

func parseHashHex(hexStr string) ([20]byte, bool) {
	var h [20]byte
	if len(hexStr) != 40 {
		return h, false
	}
	for i := 0; i < 20; i++ {
		hi := hexNibble(hexStr[i*2])
		lo := hexNibble(hexStr[i*2+1])
		if hi > 15 || lo > 15 {
			return h, false
		}
		h[i] = (hi << 4) | lo
	}
	return h, true
}

func hexNibble(b byte) byte {
	switch {
	case b >= '0' && b <= '9':
		return b - '0'
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10
	default:
		return 255
	}
}

// toggleReviewHistoryCompare manages the 2-version compare picker:
// 1st checked = base, 2nd checked = target, 3rd disabled until one is unchecked.
func (a *app) toggleReviewHistoryCompare(tab *repoTab, itemKey string) {
	defer a.updateWindowPage()
	if tab == nil {
		return
	}
	if idx := tab.history.compareIndex(itemKey); idx >= 0 {
		tab.history.compareOrder = slices.Delete(tab.history.compareOrder, idx, idx+1)
		if len(tab.history.compareOrder) < 2 {
			// Leave dual compare if active.
			if cur, ok := tab.nav.currentEntry(); ok && cur.mode == workspaceModeReview && cur.target.compareActive {
				next := cur.target
				next.compareActive = false
				next.compareBase = reviewVersionRef{}
				next.compareTarget = reviewVersionRef{}
				tab.nav.updateReviewInPlace(next, cur.pos, true)
				a.loadReviewTarget(tab)
			}
		}
		return
	}
	if len(tab.history.compareOrder) >= 2 {
		// 3rd selection is disabled.
		return
	}
	tab.history.compareOrder = append(tab.history.compareOrder, itemKey)
	if len(tab.history.compareOrder) == 2 {
		baseItem, ok1 := tab.history.findItem(tab.history.compareOrder[0])
		targetItem, ok2 := tab.history.findItem(tab.history.compareOrder[1])
		if ok1 && ok2 {
			pos := a.captureReviewReadingPos(tab)
			tab.nav.enterDualCompare(baseItem.versionRef(), targetItem.versionRef(), pos)
			a.loadReviewTarget(tab)
		}
	}
}

func (a *app) swapReviewHistoryCompare(tab *repoTab) {
	defer a.updateWindowPage()
	if tab == nil || len(tab.history.compareOrder) != 2 {
		return
	}
	tab.history.compareOrder[0], tab.history.compareOrder[1] = tab.history.compareOrder[1], tab.history.compareOrder[0]
	if tab.nav.swapDualCompare() {
		a.loadReviewTarget(tab)
	}
}

func (a *app) clearReviewHistoryCompare(tab *repoTab) {
	defer a.updateWindowPage()
	if tab == nil {
		return
	}
	tab.history.compareOrder = nil
	if cur, ok := tab.nav.currentEntry(); ok && cur.mode == workspaceModeReview && cur.target.compareActive {
		next := cur.target
		next.compareActive = false
		next.compareBase = reviewVersionRef{}
		next.compareTarget = reviewVersionRef{}
		tab.nav.updateReviewInPlace(next, cur.pos, true)
		a.loadReviewTarget(tab)
	}
}

// reviewBlameTraceParent traces one version earlier from a blamed commit in Review mode.
// Root commits or commits without the file in the chosen parent stay put and explain why.
func (a *app) reviewBlameTraceParent(tab *repoTab, commitHex, filePath string, line, parentIdx int) bool {
	defer a.updateWindowPage()
	if tab == nil || commitHex == "" {
		return false
	}
	h, ok := parseHashHex(commitHex)
	if !ok {
		return false
	}
	var parents [][20]byte
	if idx := tab.indexOf(h); idx >= 0 {
		parents = tab.commits[idx].parents
	} else {
		parents = a.lookupCommitParents(tab.path, h)
	}
	if len(parents) == 0 {
		tab.notice = tr("已是初始提交，没有上一版")
		a.pendingToast = tab.notice
		return false
	}
	if parentIdx < 0 || parentIdx >= len(parents) {
		parentIdx = 0
	}
	parentHash := parents[parentIdx]
	// Verify file exists in the parent commit (check oldPath or filePath).
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := runGit(ctx, tab.path, "cat-file", "-e", hashHex(parentHash)+":"+filePath); err != nil {
		tab.notice = tr("该文件在上一版中尚不存在")
		a.pendingToast = tab.notice
		return false
	}
	src := reviewSource{
		kind: reviewSourceCommit,
		to:   parentHash,
	}
	if pParents := a.lookupCommitParents(tab.path, parentHash); len(pParents) > 0 {
		src.from = pParents[0]
	}
	target := reviewFileTarget{
		path:      filePath,
		oldPath:   filePath,
		status:    "M",
		view:      reviewViewBlame,
		leftPane:  reviewLeftFiles,
		targetRev: reviewVersionRef{kind: "commit", hash: parentHash, path: filePath, label: shortHash(parentHash)},
	}
	if src.from != zeroHash {
		target.baseRev = reviewVersionRef{kind: "commit", hash: src.from, path: filePath, label: shortHash(src.from)}
	}
	a.checkpointReview(tab)
	tab.nav.pushReview(src, target, reviewReadingPos{line: line}, nil)
	a.syncReviewCommit(tab, src)
	a.loadReviewTarget(tab)
	return true
}

func (a *app) renderReviewHistoryPane(tab *repoTab) {
	if tab == nil {
		return
	}
	// Dual-version compare status bar when 1 or 2 versions are checked.
	if len(tab.history.compareOrder) > 0 {
		a.renderReviewHistoryCompareBar(tab)
	}

	if tab.history.loading && len(tab.history.items) == 0 {
		busyBlock("review-history-loading", tr("正在读取文件历史…"), "").Style(style.Grow(1))
		return
	}
	if tab.history.errText != "" && len(tab.history.items) == 0 {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(12), style.Gap(8)).Children(func() {
			ui.Text(trMessage(tab.history.errText)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			ui.Button(tr("重试")).Key("review-history-retry").OnClick(func() {
				a.loadReviewFileHistory(tab, true)
			})
		})
		return
	}
	if len(tab.history.items) == 0 {
		emptyHint("review-history-empty", emptyHintProps{
			Icon:  iconHistory,
			Title: tr("没有找到文件历史"),
		}).Style(style.Grow(1))
		return
	}

	if tab.history.scroll == nil {
		tab.history.scroll = ui.NewScrollState()
	}
	ui.ScrollView().Key(fmt.Sprintf("review-history-list-%d", tab.id)).TrackScroll(tab.history.scroll).
		Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 6)).Children(func() {
		for _, it := range tab.history.items {
			item := it
			a.loadReviewHistoryRowStat(tab, item)
			a.renderReviewHistoryRow(tab, item)
		}
		if tab.history.hasMore {
			ui.Row().Style(style.Width(style.Fill), style.Padding(8, 0), style.Justify(style.Center)).Children(func() {
				ui.Button(tr("加载更多")).Key("review-history-load-more").Disabled(tab.history.loading).OnClick(func() {
					a.requestReviewHistory(tab, false, true)
				})
			})
		}
	})
}

func (a *app) renderReviewHistoryCompareBar(tab *repoTab) {
	ui.Row().Key("review-history-compare-bar").Style(
		style.Width(style.Fill), style.Padding(6, 8), style.Gap(6), style.Align(style.Center), style.NoShrink(true),
		style.Background(style.Palette.Accent.Alpha(0.08)),
		style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border),
	).Children(func() {
		if len(tab.history.compareOrder) == 1 {
			baseItem, _ := tab.history.findItem(tab.history.compareOrder[0])
			label := baseItem.versionRef().label
			ui.Text(label+" → ?").Style(style.FontSize(11.5), style.Font(currentMonoFont()), style.TextColor(style.Palette.Accent), style.Grow(1), style.SingleLine(true))
		} else {
			baseItem, _ := tab.history.findItem(tab.history.compareOrder[0])
			targetItem, _ := tab.history.findItem(tab.history.compareOrder[1])
			dirLabel := baseItem.versionRef().label + " → " + targetItem.versionRef().label
			ui.Text(dirLabel).Key("review-compare-direction").Style(style.FontSize(11.5), style.Font(currentMonoFont()), style.FontWeight(600), style.TextColor(style.Palette.Accent), style.Grow(1), style.SingleLine(true))
			paneIconButton("review-compare-swap", tr("交换对比方向"), iconArrowUpDown).OnClick(func() {
				a.swapReviewHistoryCompare(tab)
			})
		}
		closeIconButton("review-compare-clear", tr("退出版本对比")).OnClick(func() {
			a.clearReviewHistoryCompare(tab)
		})
	})
}

func (a *app) renderReviewHistoryRow(tab *repoTab, item reviewHistoryItem) {
	selected := tab.history.selectedKey == item.key
	cmpIdx := tab.history.compareIndex(item.key)
	checked := cmpIdx >= 0
	checkDisabled := !checked && len(tab.history.compareOrder) >= 2

	row := ui.Row().Key("review-hist-"+item.key).Style(
		style.Width(style.Fill), style.Padding(6, 8), style.Gap(6), style.Radius(6),
		style.Align(style.Center), style.Cursor(style.CursorPointer),
	)
	if selected {
		row.Style(style.Background(style.Palette.SurfacePressed))
	} else {
		row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	row.OnClick(func() {
		a.previewReviewHistoryItem(tab, item)
	})
	row.Children(func() {
		// Dual-compare checkbox (1st = base, 2nd = target, 3rd disabled).
		chkLabel := tr("选择版本对比")
		if cmpIdx == 0 {
			chkLabel = tr("基准版本")
		} else if cmpIdx == 1 {
			chkLabel = tr("目标版本")
		}
		chk := ui.ButtonBase().Key("review-hist-cmp-"+item.key).
			Role(ui.RoleCheckBox).Checked(checked).Disabled(checkDisabled).
			Label(chkLabel).Tooltip(chkLabel).
			Style(
				style.Width(16), style.Height(16), style.Radius(4), style.NoShrink(true),
				style.Align(style.Center), style.Justify(style.Center),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border),
				style.Cursor(style.CursorPointer),
			).OnClick(func() {
			a.toggleReviewHistoryCompare(tab, item.key)
		})
		if checked {
			chk.Style(style.Background(style.Palette.Accent), style.BorderColor(style.Palette.Accent))
		}
		chk.Children(func() {
			if checked {
				tag := "1"
				if cmpIdx == 1 {
					tag = "2"
				}
				ui.Text(tag).Style(style.FontSize(10), style.FontWeight(700), style.TextColor(style.Hex("#FFFFFF")))
			}
		})

		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(item.subject).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true), style.MinWidth(0))
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(item.versionRef().label).Style(style.Font(currentMonoFont()), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				if item.when != "" {
					ui.Text(item.when).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				}
				// Stats: blank when unknown (statsLoaded == false), never 0!
				if item.statsLoaded {
					ui.Textf("+%d", item.additions).Style(style.Font(currentMonoFont()), style.FontSize(11), style.TextColor(style.Palette.Success), style.NoShrink(true))
					ui.Textf("-%d", item.deletions).Style(style.Font(currentMonoFont()), style.FontSize(11), style.TextColor(style.Palette.Danger), style.NoShrink(true))
				}
			})
		})

		if item.kind == "commit" {
			paneIconButton("review-hist-open-"+item.key, tr("查看此提交"), iconChevronRight).OnClick(func() {
				a.reviewOpenHistoryCommit(tab, item.hash, item.path, 0)
			})
		}
	})
}
