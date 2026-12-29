package app

import (
	"bytes"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type repoSummary struct {
	branch           string
	dirty            bool
	checked          time.Time
	ahead            int
	behind           int
	upstream         string
	hasUpstream      bool
	worktrees        []repoWorktree
	worktreesChecked time.Time
}

func repoSummaryEqual(a, b repoSummary) bool {
	return a.branch == b.branch &&
		a.dirty == b.dirty &&
		a.ahead == b.ahead &&
		a.behind == b.behind &&
		a.upstream == b.upstream &&
		a.hasUpstream == b.hasUpstream &&
		slices.Equal(a.worktrees, b.worktrees)
}

func queryRepoSummaryWithWorktrees(ctx context.Context, dir string, includeWorktrees bool) repoSummary {
	var s repoSummary
	s.checked = time.Now()
	if dir == "" {
		return s
	}
	if !isGitWorkTree(dir) {
		s.branch = "仓库不可用"
		return s
	}
	out, err := runGit(ctx, dir, "--no-optional-locks", "status", "--porcelain=v2", "--branch", "--ahead-behind", "-z", "--untracked-files=normal")
	if err != nil {
		s.branch = "仓库不可用"
		return s
	}
	s = parseRepoSummary(out)
	s.checked = time.Now()
	if includeWorktrees && !isDockerRepoPath(dir) {
		checkedAt := time.Now()
		if linked, err := listWorktrees(ctx, dir); err == nil {
			s.worktrees = linked
			s.worktreesChecked = checkedAt
		}
	}
	return s
}

func parseRepoSummary(out []byte) repoSummary {
	var s repoSummary
	var oid string
	for len(out) > 0 {
		record, rest, _ := bytes.Cut(out, []byte{0})
		out = rest
		if len(record) == 0 {
			continue
		}
		if !bytes.HasPrefix(record, []byte("# ")) {
			// The rest consists of paths, including a separate old path for renames.
			s.dirty = true
			break
		}
		name, value, _ := strings.Cut(string(record[2:]), " ")
		switch name {
		case "branch.oid":
			oid = value
		case "branch.head":
			s.branch = value
		case "branch.upstream":
			s.upstream = value
		case "branch.ab":
			ahead, behind, ok := strings.Cut(value, " -")
			if ok && strings.HasPrefix(ahead, "+") {
				s.ahead, _ = strconv.Atoi(ahead[1:])
				s.behind, _ = strconv.Atoi(behind)
				s.hasUpstream = true
			}
		}
	}
	if !s.hasUpstream {
		s.upstream = ""
	}
	switch {
	case oid == "(initial)":
		s.branch = "尚无提交"
	case s.branch == "(detached)" && len(oid) >= 7:
		s.branch = "分离头指针 " + oid[:7]
	}
	return s
}

// sidebarBranchName 是侧栏显示的分支名，不带状态标记：分支名可以被截断，
// 状态另外画，长分支名不会把状态挤掉。
func sidebarBranchName(branch string) string {
	if branch == "" {
		return ""
	}
	if strings.HasPrefix(branch, "分离头指针 ") {
		return "(" + strings.TrimPrefix(branch, "分离头指针 ") + ")"
	}
	if branch == "尚无提交" {
		return "(" + tr("尚无提交") + ")"
	}
	return branch
}

// sidebarBranchStatus 是分支名后面的状态标记：工作区有改动是 *，领先 / 落后
// 提交数是 ↑n ↓n。它单独成一个文本，分支名再长也截不掉它。
func sidebarBranchStatus(dirty bool, ahead, behind int) string {
	parts := make([]string, 0, 2)
	if dirty {
		parts = append(parts, "*")
	}
	if sync := syncBadge(ahead, behind); sync != "" {
		parts = append(parts, sync)
	}
	return strings.Join(parts, " ")
}

func (a *app) repoStatus(path string) (branch string, dirty bool, ahead, behind int) {
	if tab := a.activeTab(); tab != nil && tab.path == path && tab.loaded {
		return tab.branch, tab.worktreeCount > 0, tab.ahead, tab.behind
	}
	a.summaryMu.Lock()
	s, ok := a.repoSummaries[path]
	a.summaryMu.Unlock()
	if ok {
		return s.branch, s.dirty, s.ahead, s.behind
	}
	for _, tab := range a.tabs {
		if tab.path == path && tab.loaded {
			return tab.branch, tab.worktreeCount > 0, tab.ahead, tab.behind
		}
	}

	return "", false, 0, 0
}

const (
	repoSummaryInterval          = 30 * time.Second
	repoSummaryWorktreesInterval = 2 * time.Minute
	maxSummaryWorkers            = 2 // Keep at least half of gitSlots (4) free for active repo & foreground calls.
)

func (a *app) isRepoSummaryFresh(path string) bool {
	a.summaryMu.Lock()
	defer a.summaryMu.Unlock()
	s, ok := a.repoSummaries[path]
	return ok && time.Since(s.checked) < repoSummaryInterval
}

func (a *app) ensureRepoSummary(path string) {
	if !a.isRepoSummaryFresh(path) {
		a.refreshRepoSummary(path)
	}
}

// Only visible rows need periodic status.
func (a *app) visibleRepoPaths() []string {
	rows := a.sidebarRenderedRows()
	first, last := a.repoListState.Visible()
	if first < 0 || last < first {
		first, last = 0, min(32, len(rows))-1
	}
	// 列表里还有工作树子行，按实际渲染行号取路径。
	paths := make([]string, 0, last-first+1)
	for _, row := range rows[min(first, len(rows)):min(last+1, len(rows))] {
		paths = append(paths, row.path)
	}
	return paths
}

// Read the range after layout, outside view construction. Keep the latest
// range pending while workers are busy so scrolling never loses a refresh.
func (a *app) refreshVisibleSummaryRange() {
	s := &a.repoListState
	if (a.watchCancel == nil && len(a.found) == 0) || !a.showRepoSidebar() || a.isHomeScreen() && !a.showBoard && !a.annual.open {
		return
	}
	first, last := s.Visible()
	if first < 0 || last < first {
		return
	}
	if !s.pending && first == s.first && last == s.last {
		return
	}
	a.summaryMu.Lock()
	busy := len(a.summaryRunning) > 0
	a.summaryMu.Unlock()
	if busy {
		return
	}
	s.first, s.last, s.pending = first, last, false
	a.refreshRepoSummaries()
}

func (a *app) refreshRepoSummaries() { a.refreshSummaryBatch(a.visibleRepoPaths()) }

func (a *app) refreshRepoSummary(path string) {
	paths := append([]string{path}, a.visibleRepoPaths()...)
	a.refreshSummaryBatch(paths)
}

func (a *app) refreshSummaryBatch(paths []string) {
	if a.closed {
		return
	}
	topLevelPaths := make(map[string]bool)
	for _, row := range a.sidebarRows(a.visibleRepoItems()) {
		if row.worktree == nil {
			topLevelPaths[row.path] = true
		}
	}
	a.summaryMu.Lock()
	if len(a.summaryRunning) != 0 {
		a.summaryMu.Unlock()
		return
	}
	type request struct {
		path      string
		worktrees bool
	}
	pending := make(map[string]bool)
	jobs := make(chan request, len(paths))
	for _, path := range paths {
		if path == "" || pending[path] {
			continue
		}
		if tab := a.activeTab(); tab != nil && tab.path == path && tab.loaded {
			continue
		}
		s := a.repoSummaries[path]
		if time.Since(s.checked) < repoSummaryInterval {
			continue
		}
		pending[path] = true
		jobs <- request{path, topLevelPaths[path] && time.Since(s.worktreesChecked) >= repoSummaryWorktreesInterval}
	}
	close(jobs)
	if len(pending) == 0 {
		a.summaryMu.Unlock()
		return
	}
	a.summaryRunning = pending
	batchCtx, batchCancel := context.WithTimeout(context.Background(), 15*time.Second)
	a.summaryCancel = batchCancel
	a.summaryMu.Unlock()
	go func() {
		defer batchCancel()
		type result struct {
			path    string
			summary repoSummary
		}
		results := make(chan result)
		var workers sync.WaitGroup
		for range min(maxSummaryWorkers, len(pending)) {
			workers.Go(func() {
				for req := range jobs {
					if batchCtx.Err() != nil {
						return
					}
					ctx, cancel := context.WithTimeout(batchCtx, 5*time.Second)
					summary := queryRepoSummaryWithWorktrees(ctx, req.path, req.worktrees)
					cancel()
					if batchCtx.Err() == nil {
						results <- result{req.path, summary}
					}
				}
			})
		}
		go func() {
			workers.Wait()
			close(results)
		}()
		for r := range results {
			a.onMain(func() { a.installRepoSummary(r.path, r.summary) })
		}
		a.onMain(func() {
			a.summaryMu.Lock()
			a.summaryRunning = nil
			a.summaryCancel = nil
			a.summaryMu.Unlock()
		})
	}()
}

func (a *app) installRepoSummary(path string, result repoSummary) {
	if a.closed {
		return
	}
	if tab := a.activeTab(); tab != nil && tab.path == path && tab.loaded {
		return
	}
	a.summaryMu.Lock()
	if a.repoSummaries == nil {
		a.repoSummaries = make(map[string]repoSummary)
	}
	old, ok := a.repoSummaries[path]
	tab := a.tabByPath(path)
	prevWorktrees := old.worktrees
	worktreesQueried := !result.worktreesChecked.IsZero()
	if worktreesQueried {
		newerCutoff := old.worktreesChecked
		if tab != nil && tab.loaded && tab.worktreesChecked.After(newerCutoff) {
			newerCutoff = tab.worktreesChecked
		}
		if !newerCutoff.IsZero() && result.worktreesChecked.Before(newerCutoff) {
			worktreesQueried = false
		}
	}
	tabChanged := false
	if !worktreesQueried {
		result.worktrees, result.worktreesChecked = old.worktrees, old.worktreesChecked
	} else if tab != nil && tab.loaded {
		prevWorktrees = tab.worktrees
		tab.worktreesChecked = result.worktreesChecked
		if !slices.Equal(tab.worktrees, result.worktrees) {
			tab.worktrees = result.worktrees
			tabChanged = true
		}
	}
	a.repoSummaries[path] = result
	a.summaryMu.Unlock()
	if worktreesQueried {
		a.reconcileRemovedWorktrees(path, prevWorktrees, result.worktrees)
	}
	if result.branch == "仓库不可用" {
		if parentRepo := a.findWorktreeParent(path); parentRepo != "" {
			a.probeRemovedWorktreePath(parentRepo, path)
		}
	}
	if tabChanged || !ok || !repoSummaryEqual(old, result) {
		a.bumpRepoSummaryRev()
		if a.win != nil {
			a.win.Invalidate()
		}
	}
}

func displayBranch(branch string) string {
	if strings.HasPrefix(branch, "分离头指针 ") {
		return tr("分离头指针 ") + strings.TrimPrefix(branch, "分离头指针 ")
	}
	if branch == "尚无提交" || branch == "仓库不可用" {
		return tr(branch)
	}
	return branch
}
