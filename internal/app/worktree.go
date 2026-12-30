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

type worktreeBadgeCounts struct {
	conflict  int
	staged    int
	unstaged  int
	untracked int
}

func worktreeBadgeCountsOf(files []fileChange) worktreeBadgeCounts {
	var counts worktreeBadgeCounts
	for _, f := range files {
		switch f.extra {
		case "未跟踪":
			counts.untracked++
		case "冲突":
			counts.conflict++
		default:
			if f.hasStaged() {
				counts.staged++
			}
			if f.hasUnstaged() {
				counts.unstaged++
			}
		}
	}
	return counts
}

func (c worktreeBadgeCounts) labels() []string {
	var out []string
	if c.conflict > 0 {
		out = append(out, fmt.Sprintf(tr("冲突 %d"), c.conflict))
	}
	if c.staged > 0 {
		out = append(out, fmt.Sprintf(tr("已暂存 %d"), c.staged))
	}
	if c.unstaged > 0 {
		out = append(out, fmt.Sprintf(tr("未暂存 %d"), c.unstaged))
	}
	if c.untracked > 0 {
		out = append(out, fmt.Sprintf(tr("未跟踪 %d"), c.untracked))
	}
	return out
}

func worktreeBadges(files []fileChange) []string {
	return worktreeBadgeCountsOf(files).labels()
}

func (a *app) applyWorktree(t *repoTab, files []fileChange) {
	hadRow := t.hasWorktreeRow()
	count := len(files)
	// A staged diff depends on HEAD even if porcelain and the index are identical.
	headChanged := t.reviewWorktreeHead != t.head
	defer func() { t.reviewWorktreeHead = t.head }()
	same := slices.Equal(t.worktreeFiles, files) && !headChanged
	prevWorktree := t.worktreeFiles
	t.worktreeFiles = files
	t.worktreeCount = count
	t.publishCommitRows()
	t.pruneResolvedConflictSessions(files)
	if !same {
		cur, ok := t.nav.currentEntry()
		if !t.worktree || !a.isReviewMode(t) || !ok || cur.source.kind != reviewSourceWorktree {
			t.reader.cancelPrefetch()
			t.reader.ensureCache().invalidateLiveEntries(t.nav.repoKey, nil)
			t.nav.bumpDataRev()
		}
		a.reverifyReviewedWorktreeChanges(t, prevWorktree, files)
		a.onSourceWorktreeChanged(t, prevWorktree, files)
	}
	summaryChanged := false
	a.summaryMu.Lock()
	if a.repoSummaries != nil {
		old, existed := a.repoSummaries[t.path]
		summary := old
		summary.branch, summary.dirty, summary.checked = t.branch, count > 0, time.Now()
		summary.ahead, summary.behind = t.ahead, t.behind
		summary.upstream, summary.hasUpstream = t.upstream, t.hasUpstream
		a.repoSummaries[t.path] = summary
		summaryChanged = !existed || !repoSummaryEqual(old, summary)
	}
	a.summaryMu.Unlock()
	if summaryChanged {
		a.bumpRepoSummaryRev()
	}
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
	// Review owns its reader and selection. Avoid clearing both panes and
	// dispatching an asynchronous diff request for rows already in memory.
	if cur, ok := t.nav.currentEntry(); ok && a.isReviewMode(t) && cur.source.kind == reviewSourceWorktree &&
		t.reviewCtx == "worktree" && !t.compareLoading && t.compareErr == "" && !headChanged && t.restoreFile == "" && t.restoreDiff == nil {
		rows := expandWorktreeRows(files)
		t.setCompareFiles(rows)
		a.syncReviewWorktreeAfterRefresh(t, expandWorktreeRows(prevWorktree), rows)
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
			if !a.repoStageQueueRunning(t) {
				t.stageInFlightKey = ""
				if len(t.pendingStageOps) > 0 {
					clear(t.pendingStageOps)
					t.bumpPendingStageRev()
				}
			}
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

func requireMergedIndex(ctx context.Context, dir string) error {
	hasUnmerged, err := hasUnmergedEntries(ctx, dir)
	if err != nil {
		return fmt.Errorf("检查工作区冲突失败：%w", err)
	}
	if hasUnmerged {
		return errWorktreeHasConflicts
	}
	return nil
}

func stageAll(ctx context.Context, dir string) error {
	if err := requireMergedIndex(ctx, dir); err != nil {
		return err
	}
	_, err := runGit(ctx, dir, "add", "-A")
	return err
}

// unstageAll 是 unstageFile 的整份版本：同样一条路径级 reset，空仓库也不会失败。
func unstageAll(ctx context.Context, dir string) error {
	if err := requireMergedIndex(ctx, dir); err != nil {
		return err
	}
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

type stageOpKind uint8

const (
	stageOpNone stageOpKind = iota
	stageOpStage
	stageOpUnstage
)

type worktreeStageOp struct {
	tab           *repoTab
	tabGen        int
	repoPath      string
	indexKey      string
	kind          stageOpKind
	rowKey        string
	path          string
	paths         []string
	stamp         reviewWriteStamp
	worktreeVer   string
	hasCompareRow bool
	afterSamePath bool
	expectedIndex string
	oldPath       string
}

type worktreeStageQueue struct {
	indexKey    string
	running     bool
	active      *worktreeStageOp
	pending     []*worktreeStageOp
	writeID     int
	refreshTabs map[*repoTab]bool
}

func (t *repoTab) isStagePending(rowKey string) (stageOpKind, bool) {
	if t == nil || len(t.pendingStageOps) == 0 {
		return stageOpNone, false
	}
	k, ok := t.pendingStageOps[rowKey]
	return k, ok && k != stageOpNone
}

func (t *repoTab) hasPendingStageOps() bool {
	return t != nil && (len(t.pendingStageOps) > 0 || t.stageInFlightKey != "")
}

func (t *repoTab) bumpPendingStageRev() {
	if t != nil && t.pendingStageRev != nil {
		t.pendingStageRev.Set(t.pendingStageRev.Peek() + 1)
	}
}

func (a *app) repoStageQueueRunning(t *repoTab) bool {
	if t == nil || a.stageQueues == nil {
		return false
	}
	q := a.stageQueues[canonicalWorktreeKey(t.path)]
	return q != nil && (q.running || len(q.pending) > 0)
}

func (a *app) repoStageQueueBusy(t *repoTab) bool {
	if t == nil {
		return false
	}
	return t.hasPendingStageOps() || a.repoStageQueueRunning(t)
}

func (a *app) enqueueWorktreeStage(t *repoTab, f fileChange, kind stageOpKind, rowKey string) bool {
	if a.write.busy || t == nil || t.closed || t.unavailable || t.commitBusy || t.pullBusy || f.path == "" {
		return false
	}
	if a.isReviewMode(t) && !a.canWriteInReview(t) {
		return false
	}
	if rowKey == "" {
		side := sideUnstaged
		if kind == stageOpUnstage {
			side = sideStaged
		} else {
			altKey := fileChange{path: f.path, side: sideUntracked}.rowKey()
			if _, _, ok := t.findCompareFileByKey(fileChange{path: f.path, side: sideUnstaged}.rowKey()); !ok {
				if _, _, ok := t.findCompareFileByKey(altKey); ok {
					side = sideUntracked
				}
			}
		}
		rowKey = fileChange{path: f.path, side: side}.rowKey()
	}
	_, curRow, hasRow := t.findCompareFileByKey(rowKey)
	base := f
	if !hasRow {
		for _, row := range expandWorktreeRows(t.worktreeFiles) {
			if row.rowKey() == rowKey {
				base = row
				break
			}
		}
	}
	if hasRow {
		base = curRow
	}
	paths := []string{base.path}
	if kind == stageOpUnstage && base.status == "R" && base.oldPath != "" {
		paths = append(paths, base.oldPath)
	}
	indexKey := canonicalWorktreeKey(t.path)
	op := &worktreeStageOp{
		tab:           t,
		tabGen:        t.generation,
		repoPath:      t.path,
		indexKey:      indexKey,
		kind:          kind,
		rowKey:        rowKey,
		path:          base.path,
		paths:         paths,
		stamp:         captureReviewWriteStamp(t, base),
		worktreeVer:   base.worktreeVersion,
		hasCompareRow: hasRow,
		oldPath:       base.oldPath,
	}
	if a.stageQueues == nil {
		a.stageQueues = make(map[string]*worktreeStageQueue)
	}
	q := a.stageQueues[indexKey]
	if q == nil {
		q = &worktreeStageQueue{indexKey: indexKey}
		a.stageQueues[indexKey] = q
	}
	if t.pendingStageOps == nil {
		t.pendingStageOps = make(map[string]stageOpKind)
	}

	// 1) Coalesce against unstarted queued ops targeting the same path and base.
	for i, p := range q.pending {
		if p.tab != t || p.path != op.path {
			continue
		}
		if p.rowKey != op.rowKey || p.stamp != op.stamp || p.worktreeVer != op.worktreeVer {
			return false
		}
		if p.kind == op.kind {
			return true
		}
		if p.kind != op.kind && p.stamp.head == op.stamp.head && p.stamp.indexVersion == op.stamp.indexVersion {
			q.pending = slices.Delete(q.pending, i, i+1)
			if q.active != nil && q.active.tab == t && q.active.path == op.path {
				t.pendingStageOps[q.active.rowKey] = q.active.kind
			} else {
				delete(t.pendingStageOps, p.rowKey)
				delete(t.pendingStageOps, op.rowKey)
			}
			t.bumpPendingStageRev()
			return true
		}
	}

	// 2) Handle overlap with currently in-flight op on the same path.
	if q.active != nil && q.active.tab == t && q.active.path == op.path {
		if q.active.kind == op.kind && q.active.rowKey == op.rowKey {
			return true
		}
		if q.active.kind != op.kind {
			// Reversing a whole-file write cannot restore a partial index.
			if q.active.rowKey != rowKey || q.active.stamp != op.stamp || q.active.worktreeVer != op.worktreeVer {
				return false
			}
			for _, other := range t.compareFiles {
				if other.path == op.path && other.side != base.side {
					return false
				}
			}
			op.afterSamePath = true
			q.pending = append(q.pending, op)
			t.pendingStageOps[op.rowKey] = op.kind
			t.bumpPendingStageRev()
			return true
		}
	}

	q.pending = append(q.pending, op)
	t.pendingStageOps[op.rowKey] = op.kind
	t.bumpPendingStageRev()
	if !q.running {
		a.drainWorktreeStageQueue(q)
	}
	return true
}

// Check disk immediately before running a queued command. The UI may not
// have received the filesystem event yet.
func (op *worktreeStageOp) validateDisk(ctx context.Context) error {
	stale := errors.New(tr("文件状态已变化，已自动刷新"))
	head, err := resolveCommit(ctx, op.repoPath, "HEAD")
	if head != op.stamp.head {
		return stale
	}
	if err != nil {
		// Only accept a genuinely unborn branch when HEAD cannot resolve.
		ref, refErr := runGit(ctx, op.repoPath, "symbolic-ref", "-q", "HEAD")
		if refErr != nil {
			return stale
		}
		refs, refErr := runGit(ctx, op.repoPath, "for-each-ref", "--format=%(refname)", strings.TrimSpace(string(ref)))
		if refErr != nil || len(refs) > 0 {
			return stale
		}
	}
	if !op.hasCompareRow && op.worktreeVer == "" && op.stamp.indexVersion == "" {
		return stale
	}
	var files []fileChange
	if isDockerRepoPath(op.repoPath) {
		files, err = worktreeStatus(ctx, op.repoPath)
		if err != nil {
			return err
		}
	} else {
		// Preserve rename detection but fingerprint only the requested path.
		raw, readErr := rawWorktreeStatus(ctx, op.repoPath)
		if readErr != nil {
			return readErr
		}
		for _, f := range parsePorcelainZ(raw) {
			if f.path != op.path {
				continue
			}
			paths := []string{f.path}
			if f.oldPath != "" && f.oldPath != f.path {
				paths = append(paths, f.oldPath)
			}
			versions := worktreeIndexVersions(ctx, op.repoPath, paths)
			f.indexVersion = versions[f.path]
			if len(paths) > 1 {
				f.indexVersion += "\x00" + versions[f.oldPath]
			}
			if op.kind == stageOpStage {
				f.worktreeVersion, _, _, _ = fingerprintWorktreeFile(op.repoPath, f.path, make([]byte, 64<<10), false)
			}
			files = append(files, f)
		}
	}
	for _, row := range expandWorktreeRows(files) {
		if row.path != op.path || row.extra == "冲突" {
			continue
		}
		if op.afterSamePath {
			if (row.side == sideStaged) != (op.kind == stageOpUnstage) || row.indexVersion != op.expectedIndex {
				continue
			}
		} else if row.rowKey() != op.rowKey || row.status != op.stamp.status || row.oldPath != op.oldPath || row.indexVersion != op.stamp.indexVersion {
			continue
		}
		if op.kind == stageOpStage && row.worktreeVersion != op.worktreeVer {
			return stale
		}
		return nil
	}
	return stale
}

func (a *app) drainWorktreeStageQueue(q *worktreeStageQueue) {
	for len(q.pending) > 0 {
		op := q.pending[0]
		q.pending = q.pending[1:]
		t := op.tab
		if t == nil || t.closed || t.generation != op.tabGen || canonicalWorktreeKey(t.path) != op.indexKey || t.head != op.stamp.head {
			if t != nil {
				delete(t.pendingStageOps, op.rowKey)
				t.bumpPendingStageRev()
			}
			continue
		}
		if !op.afterSamePath && op.hasCompareRow {
			_, cur, found := t.findCompareFileByKey(op.rowKey)
			stale := !found || cur.status != op.stamp.status || cur.indexVersion != op.stamp.indexVersion
			if !stale && op.kind == stageOpStage && cur.worktreeVersion != op.worktreeVer {
				stale = true
			}
			if stale {
				delete(t.pendingStageOps, op.rowKey)
				t.bumpPendingStageRev()
				t.notice = tr("文件状态已变化，已自动刷新")
				a.pendingToast = t.notice
				if q.refreshTabs == nil {
					q.refreshTabs = make(map[*repoTab]bool)
				}
				q.refreshTabs[t] = true
				continue
			}
		}
		actionName := "暂存文件"
		writeLabel := "正在暂存文件"
		errPrefix := "暂存失败: "
		if op.kind == stageOpUnstage {
			actionName = "取消暂存"
			writeLabel = "正在取消暂存"
			errPrefix = "取消暂存失败: "
		}
		rec, ok := a.beginRepoWrite(t, actionName)
		if !ok {
			delete(t.pendingStageOps, op.rowKey)
			t.bumpPendingStageRev()
			continue
		}

		q.running = true
		q.active = op
		t.stageInFlightKey = op.rowKey
		if q.writeID == 0 {
			q.writeID = a.startGitWrite(writeLabel)
		}
		repoPath := op.repoPath
		kind := op.kind
		path := op.path
		paths := append([]string(nil), op.paths...)
		execFn := a.stageExecFn
		go func() {
			ctx, cancel := writeContext(repoPath, 10*time.Second)
			defer cancel()
			err := op.validateDisk(ctx)
			if err == nil {
				if execFn != nil {
					err = execFn(ctx, repoPath, kind, paths)
				} else if kind == stageOpUnstage {
					err = unstageFile(ctx, repoPath, paths...)
				} else {
					err = stageFile(ctx, repoPath, path)
				}
			}
			var postIndex string
			if err == nil {
				versions := worktreeIndexVersions(ctx, repoPath, paths)
				postIndex = versions[path]
				if len(paths) > 1 {
					postIndex += "\x00" + versions[paths[1]]
				}
			}
			a.post(func() {
				a.finishDockerWrite(rec, err)
				q.active = nil
				for _, pending := range q.pending {
					if pending.afterSamePath && pending.path == op.path && pending.tab == t {
						pending.expectedIndex = postIndex
					}
				}
				if q.refreshTabs == nil {
					q.refreshTabs = make(map[*repoTab]bool)
				}
				if err != nil {
					clear(t.pendingStageOps)
					t.stageInFlightKey = ""
					t.bumpPendingStageRev()
					// Drop remaining queued ops for this tab on failure and resync real index state.
					kept := q.pending[:0]
					for _, rem := range q.pending {
						if rem.tab != t {
							kept = append(kept, rem)
						}
					}
					q.pending = kept
					q.refreshTabs[t] = true
					a.setBannerErr(errPrefix, err, repoPath)
					a.drainWorktreeStageQueue(q)
					return
				}
				if !t.closed && t.generation == op.tabGen && t.worktree {
					if t.fileSel < 0 || (t.fileSel < len(t.compareFiles) && t.compareFiles[t.fileSel].rowKey() == op.rowKey) {
						if next := nextWorktreeRestoreKey(t.compareFiles, op.rowKey); next != "" {
							t.restoreFile = next
						}
					}
				}
				q.refreshTabs[t] = true
				a.drainWorktreeStageQueue(q)
			})
		}()
		return
	}

	// Queue drained.
	q.running = false
	q.active = nil
	if q.writeID != 0 {
		a.finishGitWrite(q.writeID)
		q.writeID = 0
	}
	tabs := q.refreshTabs
	q.refreshTabs = nil
	for t := range tabs {
		if t == nil {
			continue
		}
		if t.closed {
			t.stageInFlightKey = ""
			clear(t.pendingStageOps)
			continue
		}
		a.refreshWorktree(t)
		if t.worktree {
			a.showWorktree(t)
		}
	}
}

func (a *app) stageWorktreeFile(t *repoTab, path string) {
	if t == nil || path == "" {
		return
	}
	actedKey := fileChange{path: path, side: sideUnstaged}.rowKey()
	f := fileChange{path: path, side: sideUnstaged}
	if _, cur, ok := t.findCompareFileByKey(actedKey); ok {
		f = cur
	} else {
		altKey := fileChange{path: path, side: sideUntracked}.rowKey()
		if _, cur, ok := t.findCompareFileByKey(altKey); ok {
			actedKey = altKey
			f = cur
		}
	}
	a.enqueueWorktreeStage(t, f, stageOpStage, actedKey)
}

func (a *app) unstageWorktreeFile(t *repoTab, f fileChange) {
	if t == nil || f.path == "" {
		return
	}
	actedKey := fileChange{path: f.path, side: sideStaged}.rowKey()
	a.enqueueWorktreeStage(t, f, stageOpUnstage, actedKey)
}

func (a *app) markConflictFileResolved(t *repoTab, filePath string) {
	if a.write.busy || t == nil || t.closed || t.unavailable || t.commitBusy || t.pullBusy || a.repoStageQueueBusy(t) || filePath == "" {
		return
	}
	if cs := t.getConflictSession(filePath); cs != nil && cs.hasUnsavedWork() {
		a.setBanner(tr("请先保存或撤销冲突解决草稿"), t.path)
		return
	}
	if isDockerRepoPath(t.path) {
		a.setBanner(tr("容器仓库暂不支持这个操作"), t.path)
		return
	}
	if a.isReviewMode(t) && !a.canWriteInReview(t) {
		return
	}
	t.commitBusy = true
	rec, ok := a.beginRepoWrite(t, "标记已解决")
	if !ok {
		t.commitBusy = false
		return
	}
	w := a.startGitWrite("正在标记已解决")
	repoPath := t.path
	go func() {
		ctx, cancel := writeContext(repoPath, 15*time.Second)
		defer cancel()
		snap, err := captureConflictSnapshot(ctx, repoPath, filePath)
		if err == nil {
			err = markConflictResolved(ctx, snap, snap.SHA256, true)
		}
		a.post(func() {
			a.finishDockerWrite(rec, err)
			a.finishGitWrite(w)
			t.commitBusy = false
			if err != nil {
				a.setBannerErr("标记已解决失败: ", err, repoPath)
				return
			}
			t.clearConflictSession(filePath)
			a.pendingToast = tr("已标记为已解决")
			a.refreshWorktree(t)
			if t.worktree {
				a.showWorktree(t)
			}
		})
	}()
}

func (a *app) stageAllWorktree(t *repoTab) {
	if a.write.busy || (t != nil && (t.commitBusy || t.pullBusy || a.repoStageQueueBusy(t))) {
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
	if a.write.busy || (t != nil && (t.commitBusy || t.pullBusy || a.repoStageQueueBusy(t))) {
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
	if a.write.busy || t.commitBusy || t.pullBusy || a.repoStageQueueBusy(t) {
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
	if a.write.busy || t.commitBusy || t.pullBusy || a.repoStageQueueBusy(t) || (t.commitAmend && t.pushBusy) {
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
	if a.write.busy || t.commitBusy || t.pullBusy || a.repoStageQueueBusy(t) || (t.commitAmend && t.pushBusy) {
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
	rowKey := f.rowKey()
	staged := f.side == sideStaged
	label := "暂存文件"
	if staged {
		label = "取消暂存"
	}
	pendingState := func() (stageOpKind, bool) {
		if t.pendingStageRev != nil {
			_ = t.pendingStageRev.Get()
		}
		return t.isStagePending(rowKey)
	}
	effectiveChecked := func() bool {
		if k, ok := pendingState(); ok {
			return k == stageOpStage
		}
		return staged
	}
	btn := ui.ButtonBase().Key(key).
		Style(s.Width(14), s.Height(14), s.Radius(3), s.Cursor(s.CursorPointer), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).
		Label(tr(label)).
		Tooltip(func() string {
			if k, ok := pendingState(); ok {
				if k == stageOpStage {
					return tr("正在暂存 (点击撤销)")
				}
				return tr("正在取消暂存 (点击撤销)")
			}
			if staged {
				return trMessage("已暂存 (点击取消暂存)")
			}
			return trMessage("未暂存 (点击暂存)")
		}).
		Style(colorMotion()).
		Style(
			s.Opacity(func() float32 {
				if _, ok := pendingState(); ok {
					return 0.6
				}
				return 1
			}),
			s.Background(func() s.Color {
				if effectiveChecked() {
					return s.Palette.Accent
				}
				return s.RGBA(0, 0, 0, 0)
			}),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color {
				if effectiveChecked() {
					return s.Palette.Accent
				}
				if f.extra == "未跟踪" {
					return s.Palette.Accent.Alpha(0.6)
				}
				return s.Palette.TextMuted.Alpha(0.55)
			}),
			s.When(effectiveChecked, s.Hover(s.Background(s.Palette.AccentHover), s.BorderColor(s.Palette.AccentHover))),
			s.When(func() bool { return !effectiveChecked() }, s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.TextMuted))),
		)
	btn.Children(func() {
		ui.Show(effectiveChecked, func() {
			ui.Icon(iconCheck).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.AccentText))
		})
	})
	a.bindStageButtonPointer(btn, t, rowKey)
	btn.OnClick(func() {
		if !a.allowStageButtonClick(t, rowKey) {
			return
		}
		_, cur, ok := t.findCompareFileByKey(rowKey)
		if !ok {
			return
		}
		if pendKind, isPending := t.isStagePending(rowKey); isPending {
			if pendKind == stageOpStage {
				a.enqueueWorktreeStage(t, cur, stageOpUnstage, rowKey)
			} else {
				a.enqueueWorktreeStage(t, cur, stageOpStage, rowKey)
			}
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
	if t.commitBusy || t.pullBusy || a.write.busy {
		return false
	}
	return true
}

func (t *repoTab) worktreeConflictCount() int {
	if t == nil {
		return 0
	}
	files := t.worktreeFiles
	if len(files) == 0 && t.worktree {
		files = t.compareFiles
	}
	n := 0
	for _, f := range files {
		if f.extra == "冲突" || f.side == sideConflict {
			n++
		}
	}
	return n
}

func (t *repoTab) hasWorktreeConflicts() bool {
	return t.worktreeConflictCount() > 0
}

func (a *app) worktreeStageHoverButtons(t *repoTab, f fileChange) {
	if f.extra == "冲突" || f.side == sideConflict {
		return
	}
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
	resolve := func() (int, fileChange, bool) {
		return t.findCompareFileByKey(rowKey)
	}
	// 容器仓库仍只开放整文件操作。
	container := isDockerRepoPath(t.path)
	if f.side == sideStaged {
		// 已暂存的行只能往后退：屏幕上的 diff 就是 HEAD→索引，块序号对得上。
		if container {
			m.Item(tr("取消暂存")).OnClick(func() {
				if _, cur, ok := resolve(); ok {
					a.unstageWorktreeFile(t, cur)
				}
			})
			return
		}
		m.Item(tr("审阅并取消暂存…")).OnClick(func() {
			if _, cur, ok := resolve(); ok {
				a.openOperation("审阅并取消暂存", "", cur.path)
			}
		})
		m.Separator()
		m.Item(tr("取消暂存")).OnClick(func() {
			if _, cur, ok := resolve(); ok {
				a.unstageWorktreeFile(t, cur)
			}
		})
		return
	}
	if f.extra == "冲突" || f.side == sideConflict {
		m.Item(tr("在审查中解决")).OnClick(func() {
			if curIdx, _, ok := resolve(); ok {
				a.openReviewFromInspectFile(t, curIdx)
				a.reviewSetView(t, reviewViewConflict)
			}
		})
		if !container {
			m.Item(tr("使用外部合并工具解决…")).OnClick(func() {
				if _, cur, ok := resolve(); ok {
					a.openOperation("外部合并工具", "", cur.path)
				}
			})
			m.Item(tr("标记已解决")).OnClick(func() {
				if _, cur, ok := resolve(); ok {
					a.markConflictFileResolved(t, cur.path)
				}
			})
		}
		return
	}
	if !container {
		m.Item(tr("审阅并暂存…")).OnClick(func() {
			if _, cur, ok := resolve(); ok {
				a.openOperation("审阅并暂存", "", cur.path)
			}
		})
		if f.extra != "未跟踪" {
			m.Item(tr("审阅并丢弃块…")).OnClick(func() {
				if _, cur, ok := resolve(); ok {
					a.openOperation("审阅并丢弃块", "", cur.path)
				}
			})
		}
	}
	m.Separator()
	m.Item(tr("暂存文件")).OnClick(func() {
		if _, cur, ok := resolve(); ok {
			a.stageWorktreeFile(t, cur.path)
		}
	})
	m.Item(tr("丢弃改动")).OnClick(func() {
		if _, cur, ok := resolve(); ok {
			a.requestDiscardWorktreeFile(t, cur)
		}
	})
}

func operationContinueLabel(op string) string {
	switch op {
	case "merge":
		return "继续合并"
	case "rebase":
		return "继续变基"
	case "cherry-pick":
		return "继续拣选"
	case "revert":
		return "继续撤销"
	default:
		return "继续操作"
	}
}

func operationSupportsSkip(op string) bool {
	return op == "rebase" || op == "cherry-pick" || op == "revert"
}

func (a *app) operationBanner(tab *repoTab) {
	c := ui.Current()
	if tab == nil {
		return
	}
	hasConflicts := tab.hasWorktreeConflicts()
	if tab.operation == "" && !hasConflicts {
		return
	}
	theme := c.Theme()
	bg := s.Palette.Warning.Alpha(0.12)
	border := s.Palette.Warning.Alpha(0.28)
	if tab.operation != "" && !hasConflicts {
		bg = s.Palette.Success.Alpha(0.10)
		border = s.Palette.Success.Alpha(0.28)
	}
	ui.Row().Key("operation-banner").Style(
		s.Width(s.Fill), s.Padding(8, 14), s.Gap(10), s.Align(s.Center),
		s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
		s.Radius(theme.Radius), s.NoShrink(true),
	).Children(func() {
		if tab.operation == "" {
			ui.Text(tr("工作区存在冲突")).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Warning), s.Grow(1), s.MinWidth(0))
			return
		}
		headline := fmt.Sprintf(tr("正在进行%s"), tr(operationDisplayName(tab.operation)))
		if !hasConflicts {
			headline = fmt.Sprintf(tr("%s冲突已全部解决，可继续操作"), tr(operationDisplayName(tab.operation)))
		}
		ui.Text(headline).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0))
		busy := tab.commitBusy || a.write.busy
		if operationSupportsSkip(tab.operation) {
			ui.Button(tr("跳过")).Key("banner-跳过操作").Disabled(busy).OnClick(func() {
				a.openOperation("跳过操作", "", "")
			})
		}
		ui.Button(tr("中止")).Key("banner-中止操作").Disabled(busy).OnClick(func() {
			a.openOperation("中止操作", "", "")
		})
		contLabel := tr(operationContinueLabel(tab.operation))
		if hasConflicts {
			ui.Button(contLabel).Key("banner-继续操作").Disabled(true).Tooltip(tr("请先解决所有冲突文件"))
		} else {
			ui.PrimaryButton(contLabel).Key("banner-继续操作").Disabled(busy).OnClick(func() {
				a.openOperation("继续操作", "", "")
			})
		}
	})
}
