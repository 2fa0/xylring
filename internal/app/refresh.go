package app

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

func (m repoMeta) key() string {
	parts := []string{m.branch, hashHex(m.head), m.operation}
	for h, refs := range m.refs {
		for _, ref := range refs {
			parts = append(parts, hashHex(h)+refPrefix(ref.kind)+ref.name)
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "\x00")
}

func refPrefix(kind refKind) string {
	switch kind {
	case refBranch:
		return "refs/heads/"
	case refRemote:
		return "refs/remotes/"
	default:
		return "refs/tags/"
	}
}

// 只检查活动仓库的引用，不扫描工作区或后台仓库。所有模型读写仍在界面线程。
func (a *app) startAutoRefresh() {
	ctx, cancel := context.WithCancel(context.Background())
	a.watchCancel = cancel
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		var tickCount int
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tickCount++
				refreshSummaries := tickCount%5 == 0
				a.onMain(func() {
					a.recheckGit()
					if a.win == nil || a.win.IsFocused() && !a.win.IsMinimized() {
						a.syncActiveWatcher()
						if t := a.activeTab(); t != nil && a.shouldCheckActiveRepo(t, time.Now()) {
							a.checkActiveRepo()
						}
						a.maybeAutoFetch()
						if a.showBoard || refreshSummaries {
							a.pollBoardFile()
						}
						if refreshSummaries && a.showRepoSidebar() {
							a.refreshRepoSummaries()
						}
					}
				})
			}
		}
	}()
}

func (t *repoTab) stopFSWatcher() {
	if t == nil {
		return
	}
	t.fsWatchGen++
	t.fsWatchInit = false
	if t.fsWatcher == nil {
		return
	}
	w := t.fsWatcher
	t.fsWatcher = nil
	w.close()
}

func (a *app) syncActiveWatcher() {
	active := a.activeTab()
	for _, t := range a.tabs {
		if t != active || t.closed || t.unavailable || a.closed {
			t.stopFSWatcher()
		}
	}
	if a.closed || active == nil || active.closed || active.unavailable || active.fsWatchDisabled {
		return
	}
	if active.fsWatcher != nil {
		if active.fsWatcher.active() {
			return
		}
		active.stopFSWatcher()
		active.fsWatchDisabled = true
		active.nextRepoCheck = time.Time{}
		return
	}
	if active.fsWatchInit {
		return
	}
	if isDockerRepoPath(active.path) {
		active.fsWatchDisabled = true
		return
	}
	if _, _, isWSL := parseWSLUNCPath(active.path); isWSL {
		active.fsWatchDisabled = true
		return
	}
	t := active
	t.fsWatchInit = true
	t.fsWatchGen++
	gen, path := t.fsWatchGen, t.path
	go func() {
		w, err := newLocalRepoWatcher(path, fsWatchDebounce, func(gitMetaChanged bool) {
			a.onMain(func() {
				if a.closed || t.closed || a.activeTab() != t || t.fsWatchGen != gen {
					return
				}
				t.fsWatchDirty = true
				if gitMetaChanged {
					t.fsWatchGitMeta = true
					t.refsChecked = time.Time{}
				}
				t.nextRepoCheck = time.Time{}
				t.repoCheckDelay = 2 * time.Second
				if a.win == nil || (a.win.IsFocused() && !a.win.IsMinimized()) {
					a.checkActiveRepo()
				}
			})
		})
		a.onMain(func() {
			if a.closed || t.closed || t.unavailable || a.activeTab() != t || t.fsWatchGen != gen || t.path != path {
				if w != nil {
					w.close()
				}
				return
			}
			t.fsWatchInit = false
			if err != nil || w == nil {
				t.fsWatchDisabled = true
				return
			}
			t.fsWatcher = w
		})
	}()
}

func (a *app) shouldCheckActiveRepo(t *repoTab, now time.Time) bool {
	if t.fsWatcher != nil && t.fsWatcher.active() {
		if t.unavailable || t.fsWatchDirty || t.fsWatchGitMeta {
			return true
		}
		if t.fsWatcher.hasSkippedTrackedFiles() && !now.Before(t.nextRepoCheck) {
			return true
		}
		if t.refsChecked.IsZero() || now.Sub(t.refsChecked) >= fullCheckInterval {
			return true
		}
		if t.worktreeCache == nil || now.Sub(t.worktreeCache.checked) >= worktreeFullCheckInterval {
			return true
		}
		return false
	}
	return !now.Before(t.nextRepoCheck)
}

func (a *app) checkActiveRepo() {
	t := a.activeTab()
	if a.closed || t == nil || t.closed || t.loading || t.checking || !t.loaded || a.showCompare || a.write.busy || t.commitBusy || t.pullBusy {
		return
	}
	// 缺 Git 时不再每两秒白跑一次 Git，也不必反复改写同一条错误。
	// 容器仓库用的是容器里的 Git，本机缺 Git 不影响它。
	if !a.gitReady() && !isDockerRepoPath(t.path) {
		return
	}
	fsGitMeta := t.fsWatchGitMeta
	t.fsWatchDirty = false
	t.fsWatchGitMeta = false
	t.checking = true
	t.worktreeRefreshGen++
	gen, path := t.generation, t.path
	watch, lastCheck := t.refWatch, t.refsChecked
	unavailable := t.unavailable
	cachedStatus := t.worktreeCache
	fullInterval := fullCheckInterval
	if isDockerRepoPath(path) {
		fullInterval = dockerFullCheckTime
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		full := unavailable || fsGitMeta || watch.changed(ctx) || time.Since(lastCheck) >= fullInterval
		var meta repoMeta
		var err error
		var key string
		replaced := false
		if full {
			next := newRefWatch(ctx, path)
			replaced = watch.replaced(path, next)
			watch = next
			meta, err = loadMeta(ctx, path)
			key = meta.key()
		}
		var dirty []fileChange
		if err == nil {
			dirty, cachedStatus, err = pollWorktreeStatus(ctx, path, cachedStatus)
		}
		a.onMain(func() {
			changed := false
			defer func() {
				if changed && a.win != nil {
					a.win.Invalidate()
				}
			}()
			t.checking = false
			if a.closed || t.closed || t.generation != gen || a.activeTab() != t {
				return
			}
			if err != nil {
				a.probeDockerReplacement(t)
			}
			if isRepoUnavailable(err) {
				a.markRepoUnavailable(t)
				changed = true
				return
			}
			if err != nil {
				a.noteGitUnavailable(err)
				msg := "检查仓库更新失败：" + err.Error()
				changed, t.err = t.err != msg, msg
				if isDockerRepoPath(t.path) {
					// 容器离线时不要每两秒重连一次；退避到最长间隔，等用户手动重试。
					t.repoCheckDelay = min(16*time.Second, max(2*time.Second, 2*t.repoCheckDelay))
					t.nextRepoCheck = time.Now().Add(t.repoCheckDelay)
				}
				return
			}
			if unavailable || replaced {
				a.resetRepoHistory(t)
				a.reload(t)
				changed = true
				return
			}
			dirtyChanged := !slices.Equal(t.worktreeFiles, dirty)
			if dirtyChanged {
				t.repoCheckDelay = 2 * time.Second
			} else {
				t.repoCheckDelay = min(16*time.Second, max(2*time.Second, 2*t.repoCheckDelay))
			}
			t.nextRepoCheck = time.Now().Add(t.repoCheckDelay)
			t.worktreeCache = cachedStatus
			if strings.HasPrefix(t.err, "检查仓库更新失败：") {
				t.err = ""
				changed = true
			}
			if full {
				t.refWatch, t.refsChecked = watch, time.Now()
			}
			if full && key != t.metaKey {
				a.reload(t)
				changed = true
				return
			}
			if full && meta.worktrees != nil && (t.worktreesChecked.IsZero() || !meta.worktreesChecked.Before(t.worktreesChecked)) {
				t.worktreesChecked = meta.worktreesChecked
				if !slices.Equal(t.worktrees, meta.worktrees) {
					prevWorktrees := t.worktrees
					t.worktrees = meta.worktrees
					summaryChanged := false
					a.summaryMu.Lock()
					if a.repoSummaries != nil {
						if summary, ok := a.repoSummaries[t.path]; ok {
							old := summary
							if len(prevWorktrees) == 0 {
								prevWorktrees = summary.worktrees
							}
							summary.worktrees, summary.worktreesChecked = meta.worktrees, meta.worktreesChecked
							a.repoSummaries[t.path] = summary
							summaryChanged = !repoSummaryEqual(old, summary)
						}
					}
					a.summaryMu.Unlock()
					if summaryChanged {
						a.bumpRepoSummaryRev()
					}
					a.reconcileRemovedWorktrees(t.path, prevWorktrees, meta.worktrees)
					changed = true
				}
			}
			if dirtyChanged {
				a.applyWorktree(t, dirty)
				changed = true
			}
			// Events arriving while a refresh was in flight trigger one final coalesced re-check.
			if t.fsWatchDirty || t.fsWatchGitMeta {
				a.checkActiveRepo()
			}
		})
	}()
}

func (a *app) focusRepo() {
	if t := a.activeTab(); t != nil {
		t.refsChecked = time.Time{}
		t.nextRepoCheck, t.repoCheckDelay = time.Time{}, 0
	}
	a.checkActiveRepo()
	a.maybeAutoFetch()
	if a.showRepoSidebar() {
		a.refreshRepoSummaries()
	}
}

// Unlike Window.Update, a no-op check must not schedule another UI frame.
func (a *app) onMain(fn func()) {
	if a.dispatch != nil {
		a.dispatch(fn)
	} else if a.win == nil {
		// Without a window the test's loop is the window's: posting keeps
		// the work off a worker goroutine that a frame may be laying out.
		if a.viewContext != nil {
			a.viewContext.Post(fn)
			return
		}
		fn()
	} else {
		mygo.RunOnMain(fn)
	}
}

// Discard repository-derived state, keeping the path and the user's draft message.
func (a *app) resetRepoHistory(t *repoTab) {
	t.stopFSWatcher()
	t.fsWatchDisabled, t.fsWatchDirty, t.fsWatchGitMeta = false, false, false
	t.reviewed = nil
	t.reviewedByCtx = nil
	t.reviewStampCheckGen++
	t.evictHistory()
	t.history.cancelLoad()
	t.history = reviewHistoryState{gen: t.history.gen + 1}
	t.reader.cancelLoad()
	t.reader.clearContent()
	t.reader.loading = false
	t.reader.targetKey = ""
	t.reader.cache = nil
	t.nav = newReviewNavState(t.path)
	t.refWatch = nil
	if t.source != nil {
		t.source.cancel()
		t.source = nil
	}
	t.restore, t.restoreDiff, t.historyBack, t.fileBack, t.pendingSession = nil, nil, nil, nil, nil
	t.query = historyQuery{hideRemote: t.query.hideRemote}
	t.searchText, t.locate, t.branchFilter = "", "", ""
	t.searchSuggestOpen = false
	t.branch, t.operation, t.upstream = "", "", ""
	t.head, t.diffFrom, t.diffTo = zeroHash, zeroHash, zeroHash
	t.ahead, t.behind, t.hasUpstream = 0, 0, false
	t.hasMore, t.commitAmend = false, false
	t.ring = ringUI{}
	t.err, t.locateErr, t.notice = "", "", ""
	t.lastFetch = time.Time{}
	t.fetchFailCount = 0
	t.nextAutoFetch = time.Time{}
	t.unavailable = false
	t.wtParentCheckedAt = time.Time{}
}

func (a *app) markRepoUnavailable(t *repoTab) {
	if !t.unavailable {
		a.resetRepoHistory(t)
	}
	t.loaded, t.unavailable = true, true
	t.branch = "仓库不可用"
	t.err = errRepoUnavailable.Error()
	a.probeRemovedWorktreeForTab(t)
}
