package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var worktreeHash = [20]byte{
	0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
	0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
}

func (t *repoTab) hasWorktreeRow() bool {
	return t.worktreeCount > 0 && t.query.term == "" && t.query.filePath == ""
}

func (t *repoTab) worktreeOffset() int {
	if t.hasWorktreeRow() {
		return 1
	}
	return 0
}

func (t *repoTab) rowIndex(h [20]byte) int {
	if h == worktreeHash {
		if t.hasWorktreeRow() {
			return 0
		}
		return -1
	}
	i := t.indexOf(h)
	if i < 0 {
		return -1
	}
	return i + t.worktreeOffset()
}

func (t *repoTab) worktreeHead() *commit {
	if t.head == zeroHash {
		return nil
	}
	i := t.indexOf(t.head)
	if i < 0 {
		return nil
	}
	return &t.commits[i]
}

func (t *repoTab) worktreeLane() (col, color int, connected bool) {
	if h := t.worktreeHead(); h != nil {
		return h.nodeCol, h.nodeColor, true
	}
	return 0, 0, false
}

func (t *repoTab) worktreeConnectsFromTop(row int) bool {
	return t.hasWorktreeRow() && t.rowIndex(t.head) == row
}

func (t *repoTab) worktreeThrough(row int) bool {
	headRow := t.rowIndex(t.head)
	return t.hasWorktreeRow() && headRow > 1 && row > 0 && row < headRow
}

func (t *repoTab) syncWorktreeCommit() {
	col, color, connected := t.worktreeLane()
	t.worktreeRow = commit{
		hash:      worktreeHash,
		subject:   "未提交改动",
		nodeCol:   col,
		nodeColor: color,
	}
	if connected {
		t.worktreeRow.segs = []seg{{a: col, b: col, bot: true, color: color}}
	}
}

func worktreeBadges(files []fileChange) []string {
	var staged, unstaged, untracked, conflict int
	for _, f := range files {
		switch f.extra {
		case "未跟踪":
			untracked++
		case "冲突":
			conflict++
		default:
			if f.hasStaged() {
				staged++
			}
			if f.hasUnstaged() {
				unstaged++
			}
		}
	}
	var out []string
	if conflict > 0 {
		out = append(out, fmt.Sprintf(tr("冲突 %d"), conflict))
	}
	if staged > 0 {
		out = append(out, fmt.Sprintf(tr("已暂存 %d"), staged))
	}
	if unstaged > 0 {
		out = append(out, fmt.Sprintf(tr("未暂存 %d"), unstaged))
	}
	if untracked > 0 {
		out = append(out, fmt.Sprintf(tr("未跟踪 %d"), untracked))
	}
	return out
}

func (a *app) applyWorktree(t *repoTab, files []fileChange) {
	hadRow := t.hasWorktreeRow()
	count := len(files)
	same := slices.Equal(t.worktreeFiles, files)
	t.worktreeCount = count
	t.publishCommitRows()
	if !same && t.reviewCtx == "worktree" && len(t.reviewed) != 0 {
		// Both sides depend on the index, including diffs not currently open.
		versions := make(map[string]string, len(files))
		for _, f := range files {
			versions[f.path] = f.indexVersion
		}
		for _, old := range t.worktreeFiles {
			if v, ok := versions[old.path]; ok && v == old.indexVersion {
				continue
			}
			for _, side := range []fileSide{sideStaged, sideUnstaged} {
				old.side = side
				if key := old.rowKey(); t.fileViewed(key) {
					t.toggleFileReviewed(key)
				}
			}
		}
	}
	prevWorktree := t.worktreeFiles
	t.worktreeFiles = files
	if !same {
		a.onSourceWorktreeChanged(t, prevWorktree, files)
	}
	a.summaryMu.Lock()
	if a.repoSummaries != nil {
		summary := a.repoSummaries[t.path]
		summary.branch, summary.dirty, summary.checked = t.branch, count > 0, time.Now()
		summary.ahead, summary.behind = t.ahead, t.behind
		summary.upstream, summary.hasUpstream = t.upstream, t.hasUpstream
		a.repoSummaries[t.path] = summary
	}
	a.summaryMu.Unlock()
	hasRow := t.hasWorktreeRow()
	a.shiftSelectionForWorktreeRow(t, hadRow, hasRow)
	if !t.worktree {
		return
	}
	if count == 0 {
		a.closeWorktree(t)
		if a.isReviewMode(t) {
			a.syncReviewWorktreeAfterRefresh(t, expandWorktreeRows(prevWorktree), nil)
		}
		t.notice = "工作区已没有未提交的改动"
		return
	}
	if hasRow && t.selected != 0 {
		t.selected = 0
		t.selection.Clear()
		t.selection.Add(worktreeHash)
	}
	if same && !t.compareLoading && t.compareErr == "" {
		return
	}
	if t.restoreFile == "" && t.fileSel >= 0 && t.fileSel < len(t.compareFiles) {
		t.restoreFile = t.compareFiles[t.fileSel].rowKey()
	}
	a.fillWorktree(t, files)
	if a.isReviewMode(t) {
		a.syncReviewWorktreeAfterRefresh(t, expandWorktreeRows(prevWorktree), expandWorktreeRows(files))
	}
}

func (a *app) shiftSelectionForWorktreeRow(t *repoTab, had, has bool) {
	switch {
	case !had && has && t.selected >= 0:
		t.selected++
	case had && !has && t.selected == 0:
		t.selected = -1
		t.selection.Delete(worktreeHash)
	case had && !has && t.selected > 0:
		t.selected--
	}
}

func (a *app) showWorktree(t *repoTab) {
	if t.query.term != "" || t.query.filePath != "" {
		return
	}
	already := t.worktree && t.comparison == nil && t.inspecting == zeroHash
	t.worktree = true
	t.comparison = nil
	t.inspecting = zeroHash
	if t.hasWorktreeRow() {
		t.selected = 0
		t.selection.Clear()
		t.selection.Add(worktreeHash)
	}
	if already {
		return
	}
	t.diffOpen = false
	t.diffMaximized = false
	t.diffSidebarPinned = false
	a.clearDetails(t)
	t.compareLoading = true
	a.loadWorktreeStatus(t, true)
}

func (a *app) fillWorktree(t *repoTab, files []fileChange) {
	t.worktreeFiles = files
	t.worktreeCount = len(files)
	t.publishCommitRows()
	// 列表按侧拆成两行：同一文件两侧都有改动时各占一行，各自看自己那半段 diff。
	rows := expandWorktreeRows(files)
	a.startDiff(t, t.head, zeroHash, func(context.Context, string) ([]fileChange, error) {
		return rows, nil
	})
}

func (a *app) loadWorktreeStatus(t *repoTab, open bool) {
	t.worktreeRefreshGen++
	gen, path := t.generation, t.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		files, err := worktreeStatus(ctx, path)
		a.post(func() {
			if t.closed || t.generation != gen {
				return
			}
			t.stageInFlightKey = ""
			if err != nil {
				if open {
					t.compareErr = err.Error()
					t.compareLoading = false
				}
				return
			}
			if open {
				t.worktree = true
			}
			a.applyWorktree(t, files)
		})
	}()
}

func (a *app) closeWorktree(t *repoTab) {
	if !t.worktree {
		return
	}
	t.worktree = false
	if t.comparison != nil || t.inspecting != zeroHash {
		return
	}
	t.diffOpen = false
	t.diffMaximized = false
	t.diffSidebarPinned = false
	t.selected = -1
	t.selection.Clear()
	a.clearDiff(t)
}

func stageFile(ctx context.Context, dir, path string) error {
	_, err := runGit(ctx, dir, "--literal-pathspecs", "add", "-A", "--", path)
	return err
}

// unstageFile 把路径退出暂存区，工作区内容不动。带路径的 reset 在两种状态下都成立：
// 有 HEAD 时把索引还原成 HEAD，还没有第一次提交时按空树重置（索引里不再有这个文件），
// 文件都留在工作区。它只看仓库此刻的状态，不依赖界面缓存的 head，也就没有后台线程读
// 界面字段的竞争，终端在别处切了分支也不会挑错命令。
func unstageFile(ctx context.Context, dir string, paths ...string) error {
	_, err := runGit(ctx, dir, append([]string{"--literal-pathspecs", "reset", "--"}, paths...)...)
	return err
}

func stageAll(ctx context.Context, dir string) error {
	_, err := runGit(ctx, dir, "add", "-A")
	return err
}

// unstageAll 是 unstageFile 的整份版本：同样一条路径级 reset，空仓库也不会失败。
func unstageAll(ctx context.Context, dir string) error {
	_, err := runGit(ctx, dir, "reset", "--", ".")
	return err
}

func discardFile(ctx context.Context, dir string, f fileChange) error {
	plan, err := prepareDiscardPlan(ctx, dir, f)
	if err != nil {
		return err
	}
	return executeDiscardPlan(ctx, dir, plan)
}

func commitWorktree(ctx context.Context, dir, msg string, amend bool) error {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return errors.New("请输入提交说明")
	}
	args := []string{"commit", "-m", msg}
	if amend {
		args = []string{"commit", "--amend", "-m", msg}
	}
	_, err := runGitExtra(ctx, dir, 16<<20, []string{"XYLRING_GUI=1"}, args...)
	return err
}

func (a *app) refreshWorktree(t *repoTab) {
	if t == nil {
		return
	}
	a.loadWorktreeStatus(t, t.worktree)
}

func nextWorktreeRestoreKey(files []fileChange, actedKey string) string {
	actedIdx := -1
	for i, f := range files {
		if f.rowKey() == actedKey {
			actedIdx = i
			break
		}
	}
	if actedIdx < 0 {
		return ""
	}
	acted := files[actedIdx]
	var sameSection []int
	actedPos := -1
	for i, f := range files {
		if f.side == acted.side {
			if i == actedIdx {
				actedPos = len(sameSection)
			}
			sameSection = append(sameSection, i)
		}
	}
	if actedPos >= 0 {
		if actedPos+1 < len(sameSection) {
			return files[sameSection[actedPos+1]].rowKey()
		}
		if actedPos-1 >= 0 {
			return files[sameSection[actedPos-1]].rowKey()
		}
	}
	targetSide := sideStaged
	if acted.side == sideStaged {
		targetSide = sideUnstaged
	}
	for _, f := range files {
		if f.side == targetSide {
			return f.rowKey()
		}
	}
	moved := acted
	moved.side = targetSide
	return moved.rowKey()
}

func (a *app) stageWorktreeFile(t *repoTab, path string) {
	if a.write.busy || (t != nil && (t.commitBusy || t.pullBusy || t.stageInFlightKey != "")) {
		return
	}
	if t == nil || path == "" || (a.isReviewMode(t) && !a.canWriteInReview(t)) {
		return
	}
	actedKey := fileChange{path: path, side: sideUnstaged}.rowKey()
	t.commitBusy = true
	t.stageInFlightKey = actedKey
	rec, ok := a.beginRepoWrite(t, "暂存文件")
	if !ok {
		t.commitBusy = false
		t.stageInFlightKey = ""
		return
	}
	w := a.startGitWrite("正在暂存文件")
	repoPath := t.path
	go func() {
		ctx, cancel := writeContext(repoPath, 10*time.Second)
		defer cancel()
		err := stageFile(ctx, repoPath, path)
		if err != nil {
			a.post(func() {
				a.finishDockerWrite(rec, err)
				a.finishGitWrite(w)
				t.commitBusy = false
				t.stageInFlightKey = ""
				a.setBannerErr("暂存失败: ", err, repoPath)
			})
			return
		}
		a.post(func() {
			a.finishDockerWrite(rec, nil)
			a.finishGitWrite(w)
			t.commitBusy = false
			if t.worktree && (t.fileSel < 0 || (t.fileSel < len(t.compareFiles) && t.compareFiles[t.fileSel].rowKey() == actedKey)) {
				if next := nextWorktreeRestoreKey(t.compareFiles, actedKey); next != "" {
					t.restoreFile = next
				}
			}
			a.refreshWorktree(t)
			if t.worktree {
				a.showWorktree(t)
			}
		})
	}()
}

func (a *app) unstageWorktreeFile(t *repoTab, f fileChange) {
	if a.write.busy || (t != nil && (t.commitBusy || t.pullBusy || t.stageInFlightKey != "")) {
		return
	}
	if t == nil || f.path == "" || (a.isReviewMode(t) && !a.canWriteInReview(t)) {
		return
	}
	paths := []string{f.path}
	if f.status == "R" && f.oldPath != "" {
		paths = append(paths, f.oldPath)
	}
	actedKey := fileChange{path: f.path, side: sideStaged}.rowKey()
	t.commitBusy = true
	t.stageInFlightKey = actedKey
	rec, ok := a.beginRepoWrite(t, "取消暂存")
	if !ok {
		t.commitBusy = false
		t.stageInFlightKey = ""
		return
	}
	w := a.startGitWrite("正在取消暂存")
	repoPath := t.path
	go func() {
		ctx, cancel := writeContext(repoPath, 10*time.Second)
		defer cancel()
		err := unstageFile(ctx, repoPath, paths...)
		if err != nil {
			a.post(func() {
				a.finishDockerWrite(rec, err)
				a.finishGitWrite(w)
				t.commitBusy = false
				t.stageInFlightKey = ""
				a.setBannerErr("取消暂存失败: ", err, repoPath)
			})
			return
		}
		a.post(func() {
			a.finishDockerWrite(rec, nil)
			a.finishGitWrite(w)
			t.commitBusy = false
			if t.worktree && (t.fileSel < 0 || (t.fileSel < len(t.compareFiles) && t.compareFiles[t.fileSel].rowKey() == actedKey)) {
				if next := nextWorktreeRestoreKey(t.compareFiles, actedKey); next != "" {
					t.restoreFile = next
				}
			}
			a.refreshWorktree(t)
			if t.worktree {
				a.showWorktree(t)
			}
		})
	}()
}

func (a *app) stageAllWorktree(t *repoTab) {
	if a.write.busy || (t != nil && (t.commitBusy || t.pullBusy)) {
		return
	}
	if t == nil || (a.isReviewMode(t) && !a.canWriteInReview(t)) {
		return
	}
	t.commitBusy = true
	rec, ok := a.beginRepoWrite(t, "全部暂存")
	if !ok {
		return
	}
	w := a.startGitWrite("正在暂存文件")
	repoPath := t.path
	go func() {
		ctx, cancel := writeContext(repoPath, 15*time.Second)
		defer cancel()
		err := stageAll(ctx, repoPath)
		if err != nil {
			a.post(func() {
				a.finishDockerWrite(rec, err)
				a.finishGitWrite(w)
				t.commitBusy = false
				a.setBanner("全部暂存失败: "+err.Error(), "")
			})
			return
		}
		a.post(func() {
			a.finishDockerWrite(rec, nil)
			a.finishGitWrite(w)
			t.commitBusy = false
			a.refreshWorktree(t)
			if t.worktree {
				a.showWorktree(t)
			}
		})
	}()
}

func (a *app) unstageAllWorktree(t *repoTab) {
	if a.write.busy || (t != nil && (t.commitBusy || t.pullBusy)) {
		return
	}
	if t == nil || (a.isReviewMode(t) && !a.canWriteInReview(t)) {
		return
	}
	t.commitBusy = true
	rec, ok := a.beginRepoWrite(t, "全部取消暂存")
	if !ok {
		return
	}
	w := a.startGitWrite("正在取消暂存")
	repoPath := t.path
	go func() {
		ctx, cancel := writeContext(repoPath, 15*time.Second)
		defer cancel()
		err := unstageAll(ctx, repoPath)
		if err != nil {
			a.post(func() {
				a.finishDockerWrite(rec, err)
				a.finishGitWrite(w)
				t.commitBusy = false
				a.setBanner("全部取消暂存失败: "+err.Error(), "")
			})
			return
		}
		a.post(func() {
			a.finishDockerWrite(rec, nil)
			a.finishGitWrite(w)
			t.commitBusy = false
			a.refreshWorktree(t)
			if t.worktree {
				a.showWorktree(t)
			}
		})
	}()
}

func (a *app) promptDiscardWorktreeFile(t *repoTab, f fileChange) {
	if t == nil || t.unavailable {
		return
	}
	a.discardMu.Lock()
	a.discard.gen++
	gen := a.discard.gen
	repoPath := t.path
	a.discard = discardDialog{
		open:    true,
		repo:    repoPath,
		file:    f,
		loading: true,
		gen:     gen,
	}
	a.discardMu.Unlock()
	a.showDiscard = true
	if a.win == nil && a.dispatch == nil && a.viewContext == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		plan, err := prepareDiscardPlan(ctx, repoPath, f)
		a.discardMu.Lock()
		a.discard.loading = false
		if err != nil {
			a.discard.loadErr = err.Error()
		} else {
			a.discard.plan = plan
			a.discard.loadErr = ""
		}
		a.discardMu.Unlock()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		plan, err := prepareDiscardPlan(ctx, repoPath, f)
		a.post(func() {
			a.discardMu.Lock()
			defer a.discardMu.Unlock()
			if a.closed || !a.showDiscard || a.discard.gen != gen || a.discard.repo != repoPath {
				return
			}
			a.discard.loading = false
			if err != nil {
				a.discard.loadErr = err.Error()
				return
			}
			a.discard.plan = plan
			a.discard.loadErr = ""
		})
	}()
}

func (a *app) runDiscardWorktreeFile(t *repoTab, f fileChange) {
	if t == nil || t.unavailable || (a.isReviewMode(t) && !a.canWriteInReview(t)) {
		return
	}
	if a.write.busy || t.commitBusy || t.pullBusy {
		return
	}
	a.discardMu.Lock()
	plan := a.discard.plan
	a.discardMu.Unlock()
	if plan == nil || plan.repo != t.path || plan.file.path != f.path {
		return
	}
	rec, ok := a.beginRepoWrite(t, "丢弃改动")
	if !ok {
		return
	}
	a.showDiscard = false
	a.discard.open = false
	t.commitBusy = true
	w := a.startGitWrite("正在放弃改动")
	repoPath := t.path
	go func() {
		ctx, cancel := writeContext(repoPath, 10*time.Second)
		defer cancel()
		if err := executeDiscardPlan(ctx, repoPath, plan); err != nil {
			a.post(func() {
				a.finishDockerWrite(rec, err)
				a.finishGitWrite(w)
				t.commitBusy = false
				a.setBannerErr("丢弃失败: ", err, repoPath)
				if errors.Is(err, errDiscardTargetChanged) {
					a.refreshWorktree(t)
					a.promptDiscardWorktreeFile(t, f)
				}
			})
			return
		}
		a.post(func() {
			a.finishDockerWrite(rec, nil)
			a.finishGitWrite(w)
			t.commitBusy = false
			a.pendingToast = "已丢弃改动: " + filepath.Base(f.path)
			a.refreshWorktree(t)
			if t.worktree {
				a.showWorktree(t)
			}
		})
	}()
}

func (a *app) runCommitWorktree(t *repoTab) {
	if t == nil || t.unavailable || (a.isReviewMode(t) && !a.canWriteInReview(t)) {
		return
	}
	if a.write.busy || t.commitBusy || t.pullBusy || (t.commitAmend && t.pushBusy) {
		return
	}
	msg := strings.TrimSpace(t.commitMsg)
	if msg == "" {
		t.commitErr = "请输入提交说明"
		return
	}
	if t.stagedFileCount() == 0 && !t.commitAmend {
		t.commitErr = "请先暂存要提交的改动"
		return
	}
	repoPath := t.path
	amend := t.commitAmend
	if amend && isDockerRepoPath(repoPath) {
		t.commitErr = "容器仓库暂不支持修改上次提交"
		return
	}
	if reason := a.dockerWriteBlockReason(repoPath); reason != "" {
		t.commitErr = "上次操作结果未确认，请先核对容器状态"
		return
	}
	t.commitBusy = true
	rec, ok := a.beginRepoWrite(t, "提交")
	if !ok {
		return
	}
	w := a.startGitWrite("正在提交")
	t.commitErr = ""
	submittedRaw := t.commitMsg
	prov := t.commitProv
	provEdited := t.commitProvEdited
	go func() {
		ctx, cancel := writeContext(repoPath, 30*time.Second)
		defer cancel()
		var err error
		if !provEdited && prov.Agent == "" && prov.Model == "" {
			prov, err = messageProvenance(ctx, repoPath, msg)
		}
		var finalMsg string
		if err == nil {
			finalMsg, err = applyProvenanceTrailers(ctx, repoPath, msg, prov)
		}
		sent := false
		if err == nil {
			sent = true
			err = commitWorktree(ctx, repoPath, finalMsg, amend)
		}
		a.post(func() {
			// 写操作记录和界面状态一样只在界面线程改。
			if sent {
				a.finishDockerWrite(rec, err)
			} else {
				// 归因合成失败时提交命令根本没发出去，不能把记录留成「结果未知」。
				a.clearDockerWriteRecord(rec)
			}
			a.finishGitWrite(w)
			t.commitBusy = false
			if err != nil {
				t.commitErr = err.Error()
				a.setBanner("提交失败: "+err.Error(), "")
				a.refreshWorktree(t)
			} else {
				a.rememberProvenance(prov)
				t.commitProv = provenance{}
				t.commitProvEdited = false
				if t.commitMsg == submittedRaw {
					t.commitMsg = ""
					if t.commitMsgSig != nil {
						t.commitMsgSig.Set("")
					}
				}
				t.commitAmend = false
				t.commitErr = ""
				a.invalidateUndoScope("git:" + repoPath)
				a.pendingToast = "提交成功"
				a.refresh(t)
			}
		})
	}()
}

func commitPinTip(pinned, expanded bool) string {
	if pinned {
		return tr("取消固定（随鼠标移开自动折叠）")
	}
	if expanded {
		return tr("固定展开提交面板")
	}
	return tr("展开提交面板")
}

func (t *repoTab) stagedFileCount() int {
	if !sameFileList(t.stagedCountInput, t.worktreeFiles) {
		t.stagedCountInput = t.worktreeFiles
		t.stagedCount = 0
		for _, f := range t.worktreeFiles {
			if f.hasStaged() {
				t.stagedCount++
			}
		}
	}
	return t.stagedCount
}

func (a *app) canCommitWorktree(t *repoTab) bool {
	if t == nil || t.unavailable || a.hasBlockingModalOpen() {
		return false
	}
	if a.isReviewMode(t) && !a.canWriteInReview(t) {
		return false
	}
	if t.sourceMode || !t.worktree || t.comparison != nil || t.inspecting != zeroHash {
		return false
	}
	if a.write.busy || t.commitBusy || t.pullBusy || (t.commitAmend && t.pushBusy) {
		return false
	}
	if strings.TrimSpace(t.commitMsg) == "" {
		return false
	}
	if t.stagedFileCount() == 0 && !t.commitAmend {
		return false
	}
	if t.commitAmend && isDockerRepoPath(t.path) {
		return false
	}
	if a.dockerWriteBlockReason(t.path) != "" {
		return false
	}
	return true
}

func (a *app) handleCommitShortcut() {
	t := a.shortcutRepo()
	if a.isReviewMode(t) && !a.canWriteInReview(t) {
		return
	}
	if !a.canCommitWorktree(t) {
		return
	}
	a.runCommitWorktree(t)
}

func (a *app) worktreeCommitCard(t *repoTab) {
	c := ui.Current()
	if t == nil {
		return
	}
	theme := c.Theme()
	ui.Column().Key(fmt.Sprintf("worktree-commit-wrap-%d", t.id)).Style(s.Width(s.Fill), s.Padding(6, 8, 8, 8), s.NoShrink(true)).Children(func() {
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		card := ui.Column().Key(fmt.Sprintf("worktree-commit-card-%d", t.id)).
			Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(10)).
			Style(colorMotion())
		if theme.Dark {
			// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			card.Style(s.Background(s.RGBA(255, 255, 255, 0.045))).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.7))).
				Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.06), Inset: true}))
		} else {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			card.Style(s.Background(s.RGBA(255, 255, 255, 0.85))).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.8))).
				Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(15, 23, 42, 0.05)}))
		}

		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if t.commitMsgSig == nil {
			t.commitMsgSig = draftSignal(&t.commitMsg)
		} else if t.commitMsgSig.Peek() != t.commitMsg {
			t.commitMsgSig.Set(t.commitMsg)
		}
		msgSig := t.commitMsgSig
		expanded := ui.NewSignal(t.commitPinned || strings.TrimSpace(t.commitMsg) != "" ||
			t.commitAmend || t.commitBusy || t.commitErr != "")
		ui.Watch(func() string { return strings.TrimSpace(msgSig.Get()) }, func(msg, _ string) {
			if msg != "" {
				expanded.Set(true)
				return
			}
			expanded.Set(t.commitPinned || t.commitAmend || t.commitBusy || t.commitErr != "" || card.FocusWithin())
		})
		card.OnHover(func(in bool) {
			expanded.Set(in || card.FocusWithin() || t.commitPinned || strings.TrimSpace(t.commitMsg) != "" ||
				t.commitAmend || t.commitBusy || t.commitErr != "")
		})

		acc := ui.AccordionBase()

		acc.Root.Key(fmt.Sprintf("worktree-commit-acc-%d", t.id))
		accItem := acc.Item(expanded)

		card.Children(func() {
			header := ui.Row().Key(fmt.Sprintf("commit-header-%d", t.id)).
				Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Cursor(s.CursorPointer)).
				Tooltip(func() string { return commitPinTip(t.commitPinned, expanded.Get()) })
			header.Children(func() {
				ui.Text(tr("提交改动")).Style(s.FontWeight(600), s.FontSize(12), s.NoShrink(true))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if t.operation != "" {
					ui.Text(tr(operationDisplayName(t.operation))+tr(" 进行中")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning), s.NoShrink(true))
				}
				ui.Box().Style(s.Grow(1))
				ui.Icon(func() *ui.SVG {
					if expanded.Get() {
						return iconCollapseAll
					}
					return iconExpandAll
				}).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
			// TODO(mygo 1.0): this handler changes t.commitPinned, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			header.OnClick(func() {
				t.commitPinned = !t.commitPinned
				expanded.Set(t.commitPinned || strings.TrimSpace(t.commitMsg) != "")
			})

			accItem.Panel(func(_ ui.Element) {
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 0, 0, 0), s.Gap(6)).Children(func() {
					a.commitRingControl(t)
					msgBox := ui.Column().Key(fmt.Sprintf("commit-msg-box-%d", t.id)).
						Style(s.Width(s.Fill), s.Padding(7, 9), s.Radius(8)).Style(colorMotion())
					msgBox.Children(func() {
						ui.TextAreaBase(msgSig).
							Placeholder(tr("写提交说明…")).Key(fmt.Sprintf("commit-msg-%d", t.id)).
							Label(tr("写提交说明…")).
							Style(s.Height(54), s.Width(s.Fill), s.FontSize(12.5), s.LineHeight(1.38)).FocusRing(false).
							Disabled(t.commitBusy)
					})
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					msgBox.Style(
						s.Background(s.Palette.Background.Alpha(0.7)),
						s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.75)),
						s.Hover(s.Background(s.Palette.Background.Alpha(0.85)), s.BorderColor(s.Palette.Border)),
						s.FocusWithin(s.Background(s.Palette.Background), focusRingAttr()),
					)
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
						// 普通提交卡在容器仓库里不显示 amend 控件：修改提交说明不在第一版范围。
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if t.head != zeroHash && !isDockerRepoPath(t.path) {
							// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep t.commitAmend in a *ui.Signal and pass it
							// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
							ui.Checkbox(draftSignal(&t.commitAmend), tr("修改上次提交")).Key(fmt.Sprintf("commit-amend-%d", t.id)).
								Disabled(t.commitBusy).OnChange(func() {
								t.amendGen++
								if t.commitAmend {
									a.loadAmendMessage(t)
								} else {
									t.commitProv = provenance{}
								}
							})
						}
						ui.Box().Style(s.Grow(1))
						shortcut := "Ctrl+↩"
						if runtime.GOOS == "darwin" {
							shortcut = "⌘↩"
						}
						kbdHint(fmt.Sprintf("commit-submit-key-%d", t.id), shortcut)
						canCommit := a.canCommitWorktree(t)
						commitBtn := ui.PrimaryButton(tr("提交")).Key(fmt.Sprintf("commit-submit-%d", t.id)).
							Style(s.Padding(2, 10), s.FontSize(12)).
							Disabled(!canCommit)
						commitBtn.OnClick(func() {
							a.runCommitWorktree(t)
						})
					})
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if t.commitErr != "" {
						ui.Text(trMessage(t.commitErr)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					}
				})
			})
		})
	})
}

func (a *app) discardModal() {
	if !a.showDiscard {
		return
	}
	tab := a.tabByPath(a.discard.repo)
	if tab == nil {
		a.showDiscard = false
		return
	}

	a.discardMu.Lock()
	f := a.discard.file
	plan := a.discard.plan
	loading := a.discard.loading
	loadErr := a.discard.loadErr
	a.discardMu.Unlock()
	a.keyedModal("discard-confirm-modal", &a.showDiscard, tr("确定丢弃文件修改？"), 420, false, func() {
		ui.Text(f.path).Style(s.FontSize(12), s.Font(currentMonoFont()), s.TextColor(s.Palette.TextMuted))
		if loadErr != "" {
			ui.Text(trMessage(loadErr)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		} else if f.extra == "未跟踪" {
			if plan != nil && plan.isDir {
				msg := fmt.Sprintf(tr("将永久删除目录内 %d 个未跟踪文件，忽略文件和嵌套仓库会保留。"), len(plan.targets))
				if plan.skippedCount == 0 {
					msg = fmt.Sprintf(tr("将永久删除目录内 %d 个未跟踪文件，无法恢复。"), len(plan.targets))
				}
				ui.Text(msg).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			} else {
				ui.Text(tr("此文件为未跟踪文件，丢弃将永久删除该文件，无法恢复。")).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}
		} else {
			ui.Text(tr("工作区的修改将被撤销并恢复，无法恢复。")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	}, func() {
		ui.Button(tr("取消")).Key("discard-cancel").OnClick(func() {
			a.showDiscard = false
			a.discard.open = false
		})
		dangerButton("discard-confirm", tr("确定丢弃")).Disabled(loading || loadErr != "" || plan == nil).OnClick(func() {
			a.runDiscardWorktreeFile(tab, f)
		})
	})
}

func (a *app) loadAmendMessage(t *repoTab) {
	head, path := t.head, t.path
	t.amendGen++
	gen := t.amendGen
	initialProv := t.commitProv
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		message, err := readCommitMessage(ctx, path, head)
		var prov provenance
		if err == nil {
			prov, err = messageProvenance(ctx, path, message)
		}
		a.post(func() {
			if t.closed || t.amendGen != gen || t.head != head || !t.commitAmend || t.commitBusy {
				return
			}
			if err != nil {
				t.commitErr = "读取提交说明失败：" + err.Error()
				return
			}
			if strings.TrimSpace(t.commitMsg) == "" {
				t.commitMsg = message
			}
			if !t.commitProvEdited && t.commitProv == initialProv {
				t.commitProv = prov
			}
		})
	}()
}

func (a *app) worktreeStageCheckbox(t *repoTab, f fileChange, keyPrefix string) {
	key := fmt.Sprintf("%s-%d-%s", keyPrefix, t.id, f.rowKey())
	if f.extra == "冲突" {
		// TODO(mygo 1.0): .Background(s.Palette.Danger.Alpha(0.15)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(s.Palette.Danger.Alpha(0.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Key(key).
			Style(s.Width(14), s.Height(14), s.Radius(3), s.Background(s.Palette.
				Danger.Alpha(0.15)), s.BorderWidth(1), s.BorderColor(s.Palette.
				Danger.Alpha(0.5)), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Tooltip(tr("存在合并冲突")).Children(func() {
			ui.Text("!").Style(s.Font(currentMonoFont()), s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Danger))
		})
		return
	}
	// 一行只属于一侧：已暂存的行勾上，未暂存的行空着，点一下就是那一侧的操作。
	staged := f.side == sideStaged
	label, tip := "暂存文件", "未暂存 (点击暂存)"
	if staged {
		label, tip = "取消暂存", "已暂存 (点击取消暂存)"
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	btn := ui.ButtonBase().Key(key).
		Style(s.Width(14), s.Height(14), s.Radius(3), s.Cursor(s.CursorPointer), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Label(tr(label)).Tooltip(trMessage(tip)).
		Style(colorMotion())
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if staged {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Style(s.Background(s.Palette.Accent.Alpha(0.18))).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.6)))
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Style(s.BorderWidth(1), s.BorderColor(s.Palette.TextMuted.Alpha(0.55)),
			s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.TextMuted)))
	}
	btn.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if staged {
			ui.Icon(iconCheck).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.Accent))
		}
	})
	rowKey := f.rowKey()
	a.bindStageButtonPointer(btn, t, rowKey)
	btn.OnClick(func() {
		if !a.allowStageButtonClick(t, rowKey) {
			return
		}
		_, cur, ok := t.findCompareFileByKey(rowKey)
		if !ok {
			return
		}
		if cur.side == sideStaged {
			a.unstageWorktreeFile(t, cur)
		} else {
			a.stageWorktreeFile(t, cur.path)
		}
	})
}

func (a *app) bindStageButtonPointer(btn ui.Element, t *repoTab, rowKey string) {
	btn.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			t.suppressFileRowOpen = true
			t.rightInspectorClickFile = ""
			if ev.Button != 0 {
				return
			}
			t.stagePointerDown = true
			if ev.Clicks >= 2 {
				t.stagePressKey = ""
				t.stageBlockDoubleClick = true
			} else {
				t.stagePressKey = rowKey
				t.stageBlockDoubleClick = false
			}
		case ui.PointerCancel:
			t.stagePointerDown = false
			t.stagePressKey = ""
			t.stageBlockDoubleClick = false
		}
	})
}

func (a *app) allowStageButtonClick(t *repoTab, rowKey string) bool {
	t.suppressFileRowOpen = true
	t.rightInspectorClickFile = ""
	if t.stagePointerDown {
		t.stagePointerDown = false
		if t.stageBlockDoubleClick || t.stagePressKey != rowKey {
			t.stageBlockDoubleClick = false
			t.stagePressKey = ""
			return false
		}
	}
	t.stageBlockDoubleClick = false
	t.stagePressKey = ""
	if t.stageInFlightKey != "" || t.commitBusy || t.pullBusy || a.write.busy {
		return false
	}
	return true
}

func (a *app) worktreeStageHoverButtons(t *repoTab, f fileChange) {
	rowKey := f.rowKey()
	key := func(prefix string) string { return prefix + rowKey }
	suppress := func(btn ui.Element) ui.Element {
		a.bindStageButtonPointer(btn, t, rowKey)
		return btn
	}
	if f.side == sideStaged {
		suppress(fileIconButton(key("inspect-unstage-"), "取消暂存", iconMinus)).Tooltip(tr("取消暂存")).OnClick(func() {
			if !a.allowStageButtonClick(t, rowKey) {
				return
			}
			if _, cur, ok := t.findCompareFileByKey(rowKey); ok && cur.side == sideStaged {
				a.unstageWorktreeFile(t, cur)
			}
		})
		return
	}
	suppress(fileIconButton(key("inspect-stage-"), "暂存文件", iconPlus)).Tooltip(tr("暂存文件")).OnClick(func() {
		if !a.allowStageButtonClick(t, rowKey) {
			return
		}
		if _, cur, ok := t.findCompareFileByKey(rowKey); ok && cur.side != sideStaged {
			a.stageWorktreeFile(t, cur.path)
		}
	})
	suppress(fileIconButton(key("inspect-discard-"), "丢弃改动", iconTrash2)).Tooltip(tr("丢弃改动")).OnClick(func() {
		if !a.allowStageButtonClick(t, rowKey) {
			return
		}
		if _, cur, ok := t.findCompareFileByKey(rowKey); ok && cur.side != sideStaged {
			a.requestDiscardWorktreeFile(t, cur)
		}
	})
}

func (a *app) worktreeFileMenu(m *ui.Menu, t *repoTab, f fileChange) {
	rowKey := f.rowKey()
	resolve := func() (fileChange, bool) {
		_, cur, ok := t.findCompareFileByKey(rowKey)
		return cur, ok
	}
	// 容器仓库仍只开放整文件操作。
	container := isDockerRepoPath(t.path)
	if f.side == sideStaged {
		// 已暂存的行只能往后退：屏幕上的 diff 就是 HEAD→索引，块序号对得上。
		if container {
			m.Item(tr("取消暂存")).OnClick(func() {
				if cur, ok := resolve(); ok {
					a.unstageWorktreeFile(t, cur)
				}
			})
			return
		}
		m.Item(tr("审阅并取消暂存…")).OnClick(func() {
			if cur, ok := resolve(); ok {
				a.openOperation("审阅并取消暂存", "", cur.path)
			}
		})
		m.Separator()
		m.Item(tr("取消暂存")).OnClick(func() {
			if cur, ok := resolve(); ok {
				a.unstageWorktreeFile(t, cur)
			}
		})
		return
	}
	if f.extra == "冲突" {
		if !container {
			m.Item(tr("应用内解决冲突…")).OnClick(func() {
				if cur, ok := resolve(); ok {
					a.openConflictResolve(t, cur.path)
				}
			})
			m.Item(tr("使用外部合并工具解决…")).OnClick(func() {
				if cur, ok := resolve(); ok {
					a.openOperation("外部合并工具", "", cur.path)
				}
			})
		}
		m.Item(tr("标记已解决")).OnClick(func() {
			if cur, ok := resolve(); ok {
				a.stageWorktreeFile(t, cur.path)
			}
		})
		return
	}
	if !container {
		m.Item(tr("审阅并暂存…")).OnClick(func() {
			if cur, ok := resolve(); ok {
				a.openOperation("审阅并暂存", "", cur.path)
			}
		})
		if f.extra != "未跟踪" {
			m.Item(tr("审阅并丢弃块…")).OnClick(func() {
				if cur, ok := resolve(); ok {
					a.openOperation("审阅并丢弃块", "", cur.path)
				}
			})
		}
	}
	m.Separator()
	m.Item(tr("暂存文件")).OnClick(func() {
		if cur, ok := resolve(); ok {
			a.stageWorktreeFile(t, cur.path)
		}
	})
	m.Item(tr("丢弃改动")).OnClick(func() {
		if cur, ok := resolve(); ok {
			a.requestDiscardWorktreeFile(t, cur)
		}
	})
}

func (a *app) operationBanner(tab *repoTab) {
	c := ui.Current()
	if tab == nil || tab.operation == "" {
		return
	}
	theme := c.Theme()
	// TODO(mygo 1.0): .Background(s.Palette.Warning.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.Palette.Warning.Alpha(0.28)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key("operation-banner").Style(s.Width(s.Fill), s.Padding(8, 14), s.Gap(10), s.Align(s.Center), s.Background(s.Palette.
		Warning.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(s.Palette.
		Warning.Alpha(0.28)), s.Radius(theme.Radius), s.NoShrink(true)).Children(func() {
		ui.Text(tr("正在进行")+tr(operationDisplayName(tab.operation))).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0))
		for _, action := range []string{"继续操作", "中止操作"} {
			act := action
			ui.Button(act).Key("banner-" + act).Disabled(tab.commitBusy || a.write.busy).OnClick(func() {
				a.openOperation(act, "", "")
			})
		}
	})
}
