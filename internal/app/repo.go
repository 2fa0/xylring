package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/2fa0/xylring/internal/crashlog"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) post(fn func()) {
	publish := func() {
		// A dispatch may run on another goroutine: publishing the view's
		// state there would remake elements off the window's thread, so it
		// goes to the window's own loop when there is one.
		if c := a.viewContext; c != nil {
			c.Post(a.updateWindowPage)
			return
		}
		a.updateWindowPage()
	}
	run := func() {
		fn()
		publish()
	}
	if a.dispatch != nil {
		a.dispatch(run)
		return
	}
	if a.win != nil {
		a.win.Update(run)
	} else if a.viewContext != nil {
		a.viewContext.Post(run)
	} else {
		run()
	}
}

func (a *app) setBanner(msg, path string) {
	a.banner = msg
	a.bannerPath = path
	a.bannerCallID = 0
}

func (a *app) setBannerErr(prefix string, err error, path string) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if prefix != "" {
		msg = prefix + msg
	}
	a.banner = msg
	a.bannerPath = path
	a.bannerCallID = gitCallID(err)
}

// bannerWithoutLocation 去掉消息尾部的位置：调用方已经把仓库路径单列一行，
// 再在文案里说一遍就是同一事实占了两行。
func bannerWithoutLocation(msg, path string) string {
	for _, loc := range []string{repoLocation(path), path} {
		if loc == "" {
			continue
		}
		for _, sep := range []string{"：", ": "} {
			if trimmed := strings.TrimSuffix(msg, sep+loc); trimmed != msg {
				return trimmed
			}
		}
	}
	return msg
}

// gitLogBannerButton 打开命令日志：优先定位到当前横幅对应的调用 ID，
// 否则退回到该仓库最近一条失败。它只在这次会话真的有过可定位的记录时出现。
func (a *app) gitLogBannerButton() {
	dir := ""
	if a.bannerPath != "" {
		dir = a.bannerPath
	}
	targetID := a.bannerCallID
	if targetID != 0 {
		if call, ok := gitLog.Entry(targetID); ok {
			if dir == "" {
				dir = call.Dir
			}
			ui.Button(tr("查看 Git 日志")).Key("banner-git-log").OnClick(func() {
				a.openGitLogCall(dir, targetID)
			})
			return
		}
	}
	if _, ok := gitLog.LastFailure(dir); !ok {
		return
	}
	ui.Button(tr("查看 Git 日志")).Key("banner-git-log").OnClick(func() {
		a.openGitLog(dir, true)
	})
}

func (a *app) notifySuccess(tab *repoTab, msg string) {
	if tab != nil {
		tab.notice = msg
	}
	a.pendingToast = msg
}

func (a *app) bannerOnRecent() bool {
	if a.banner == "" || a.bannerPath == "" {
		return false
	}
	return slices.Contains(a.recent, a.bannerPath)
}

func (a *app) activeTab() *repoTab {
	if a.active < 0 || a.active >= len(a.tabs) {
		return nil
	}
	return a.tabs[a.active]
}

func (a *app) remember(path string) {
	defer func() {
		if a.recentVersion != nil {
			a.recentVersion.Set(a.recentVersion.Peek() + 1)
		}
	}()
	out := []string{path}
	for _, p := range a.recent {
		if p != path && len(out) < 12 {
			out = append(out, p)
		}
	}
	a.setRecent(out)
}

func (a *app) forget(path string) {
	defer func() {
		if a.recentVersion != nil {
			a.recentVersion.Set(a.recentVersion.Peek() + 1)
		}
	}()
	out := make([]string, 0, len(a.recent))
	for _, p := range a.recent {
		if p != path {
			out = append(out, p)
		}
	}
	if len(out) == len(a.recent) {
		return
	}
	if a.bannerPath == path {
		a.setBanner("", "")
	}
	a.setRecent(out)
}

func (a *app) setRecent(out []string) {
	a.recent = out
	if !a.persist {
		return
	}
	if a.recentWrites == nil {
		p, err := configFile("recent.json")
		if err != nil {
			a.post(func() {
				if !a.closed {
					a.setBanner("保存最近仓库失败："+err.Error(), "")
				}
			})
			return
		}
		a.recentWrites = make(chan []string, 1)
		done := make(chan struct{})
		a.recentDone = done
		writes := a.recentWrites
		go func() {
			defer close(done)
			for paths := range writes {
				if err := writeJSON(p, paths); err != nil && !a.closing.Load() {
					a.post(func() {
						if !a.closed {
							a.setBanner("保存最近仓库失败："+err.Error(), "")
						}
					})
				}
			}
		}()
	}
	select {
	case <-a.recentWrites:
	default:
	}
	a.recentWrites <- out
}

func (a *app) pickRepo() {
	if a.picking || a.win == nil {
		return
	}
	a.picking = true
	win := a.win
	go func() {
		paths, err := openRepoDialog(win)
		a.post(func() {
			a.picking = false
			if err != nil {
				a.setBanner(trimMsg(err.Error()), "")
				return
			}
			if len(paths) == 0 {
				return
			}
			a.openPath(paths[0])
		})
	}()
}

func (a *app) pickWSLRepo() {
	if a.picking || a.win == nil {
		return
	}
	a.picking = true
	win := a.win
	go func() {
		defaultPath := defaultWSLRepoRoot()
		paths, err := openWSLRepoDialog(win, defaultPath)
		a.post(func() {
			a.picking = false
			if err != nil {
				a.setBanner(trimMsg(err.Error()), "")
				return
			}
			if len(paths) == 0 {
				return
			}
			a.openPath(paths[0])
		})
	}()
}

func (a *app) openRepo(path string) {
	a.openRepoWithOptions(path, "", true)
}

func (a *app) openWorktreeRepo(parentRepo string, wt repoWorktree) {
	a.openRepoWithOptions(wt.path, parentRepo, false)
}

func (a *app) openRepoWithOptions(path, worktreeParent string, scan bool) {
	if isDockerRepoPath(path) {
		go func() {
			// 容器仓库的恢复要多花几条 docker 命令：容器检查、端点核对、Git 探测。
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			root, err := repoRoot(ctx, path)
			a.post(func() {
				if err != nil {
					log.Printf("openRepo failed repo=%q err=%q", repoLocation(path), err)
					a.setBanner(trimMsg(err.Error()), path)
					return
				}
				a.openRoot(root)
				if worktreeParent != "" {
					if t := a.tabByPath(root); t != nil {
						t.worktreeParent = worktreeParent
					}
				}
			})
		}()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		root, err := repoRoot(ctx, path)
		if _, statErr := os.Stat(path); statErr == nil && !isGitWorkTree(path) {
			err = errRepoUnavailable
		}
		var parentWorktrees []repoWorktree
		var parentChecked bool
		var parentCheckedAt time.Time
		if err != nil && worktreeParent != "" && (isRepoUnavailable(err) || errors.Is(err, errRepoMissing)) {
			parentCheckedAt = time.Now()
			if linked, werr := listWorktrees(ctx, worktreeParent); werr == nil {
				parentWorktrees = linked
				parentChecked = true
			}
		}
		a.post(func() {
			if err != nil {
				if parentChecked {
					if a.applyParentWorktreeListAt(worktreeParent, parentWorktrees, parentCheckedAt) {
						if freshWt, ok := findWorktreeInList(parentWorktrees, path); ok {
							if freshWt.prunable != "" {
								a.openWorktreeRemoveModal(worktreeParent, freshWt)
								return
							}
						} else if !isGitWorkTree(path) {
							a.cleanupRemovedWorktreeState(worktreeParent, path, true)
							return
						}
					}
				}
				log.Printf("openRepo failed path=%q err=%q", path, err)
				a.setBanner(trimMsg(err.Error()), path)
				return
			}
			a.openRoot(root)
			if worktreeParent != "" {
				if t := a.tabByPath(root); t != nil {
					t.worktreeParent = worktreeParent
				}
			}
			if scan {
				// 导入目录会扫描它下面的仓库；最近仓库只留了一个路径，打开后补扫一次，
				// 仓库里嵌套的仓库照旧列在左侧。
				a.scanRepos(root, false)
			} else if worktreeParent != "" {
				// 从侧栏打开 worktree 时仍要发现其内部嵌套仓库，但不把 worktree 本身写入 found 或覆盖 foundFrom。
				a.scanWorktreeNestedRepos(root)
			}
		})
	}()
}

func (a *app) openPath(path string) {
	if isDockerRepoPath(path) {
		a.openRepo(path)
		return
	}
	crashlog.Breadcrumb("打开路径 " + repoLocation(path))
	a.scanRepos(path, true)
}

func (a *app) refresh(t *repoTab) {
	if t != nil {
		t.fsWatchDirty = false
		t.fsWatchGitMeta = false
		t.nextRepoCheck = time.Time{}
	}
	a.reload(t)
	a.rescanFound()
}

func (a *app) rescanFound() {
	from := a.foundFrom
	if from == "" {
		if tab := a.activeTab(); tab != nil {
			from = tab.path
		}
	}
	if from != "" {
		a.scanRepos(from, false)
	}
}

func (a *app) scanRepos(path string, open bool) {
	if a.closed || isDockerRepoPath(path) {
		// 容器仓库没有可递归扫描的本机目录，也不允许把容器键当主机路径用。
		return
	}
	// Repeated refreshes share the in-flight scan; a new import supersedes it.
	if !open && a.scanPath == path && a.scanCancel != nil {
		return
	}
	if a.scanCancel != nil {
		a.scanCancel()
	}
	a.foundGen++
	gen := a.foundGen
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	a.scanCancel, a.scanPath = cancel, path
	previous := a.scanCache
	go func() {
		defer cancel()
		from := workspaceDir(path)
		statInfo, statErr := os.Stat(path)
		isDir := statErr == nil && statInfo.IsDir()
		isRepoDir := isGitWorkTree(from)
		roots, cache, err := scanGitRepos(ctx, path, previous)
		a.post(func() {
			if a.closed || a.foundGen != gen {
				return
			}
			a.scanCancel, a.scanPath = nil, ""
			if err != nil {
				log.Printf("scanRepos failed path=%q open=%v err=%q", path, open, err)
				if open {
					if err.Error() == "没有找到 Git 仓库" && isDir {
						a.setBanner("", "")
						a.openFolderImportInit(from)
						return
					}
					a.setBanner(trimMsg(err.Error()), path)
				}
				return
			}
			a.setBanner("", "")
			a.scanCache = cache
			if open && len(roots) > 1 && !isRepoDir {
				a.openFolderImportRepos(from, roots)
				return
			}
			a.setFound(from, roots)
			if open && len(roots) > 0 {
				a.openRoot(roots[0])
			}
		})
	}()
}

// scanWorktreeNestedRepos runs independently of explicit folder imports so opening a
// linked worktree cannot cancel an in-flight import or resurrect deleted nested paths.
func (a *app) scanWorktreeNestedRepos(path string) {
	if a.closed || isDockerRepoPath(path) {
		return
	}
	if a.nestedScanGen == nil {
		a.nestedScanGen = make(map[string]int)
	}
	key := evalPathPrefix(path)
	a.nextNestedScan++
	gen := a.nextNestedScan
	a.nestedScanGen[key] = gen
	previous := a.scanCache
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		from := workspaceDir(path)
		roots, cache, err := scanGitRepos(ctx, path, previous)
		a.post(func() {
			if a.closed || a.nestedScanGen[key] != gen {
				return
			}
			delete(a.nestedScanGen, key)
			if err != nil || a.tabByPathMatching(from) == nil || !isGitWorkTree(from) {
				return
			}
			a.scanCache = cache
			nested := make([]string, 0, len(roots))
			for _, r := range roots {
				if r != from && repoContains(from, r) {
					nested = append(nested, r)
				}
			}
			a.mergeFoundNested(from, nested)
		})
	}()
}

type folderImportKind int

const (
	folderImportInit folderImportKind = iota
	folderImportRepos
)

type folderImportDialog struct {
	open     bool
	kind     folderImportKind
	dir      string
	repos    []string
	selected []bool
	// checks are the boxes the user ticks, one per repository: the
	// dialog reads the count and the confirm button from them as they
	// change, rather than from selected, which they write back.
	checks []*ui.Signal[bool]
	all    *ui.Signal[bool]
	busy   bool
	err    string
	gen    int
}

// selectedRepos are the repositories ticked in the dialog.
func (d *folderImportDialog) selectedRepos() []string {
	if len(d.checks) == 0 {
		var repos []string
		for i, repo := range d.repos {
			if i < len(d.selected) && d.selected[i] {
				repos = append(repos, repo)
			}
		}
		return repos
	}
	var repos []string
	for i, repo := range d.repos {
		if i < len(d.checks) && d.checks[i].Peek() {
			repos = append(repos, repo)
		}
	}
	return repos
}

func (a *app) openFolderImportInit(dir string) {
	a.folderImport = folderImportDialog{
		open: true,
		kind: folderImportInit,
		dir:  dir,
		gen:  a.folderImport.gen + 1,
	}
}

func (a *app) openFolderImportRepos(dir string, repos []string) {
	selected := make([]bool, len(repos))
	for i := range selected {
		selected[i] = true
	}
	checks := make([]*ui.Signal[bool], len(repos))
	for i := range checks {
		checks[i] = ui.NewSignal(true)
	}
	a.folderImport = folderImportDialog{
		open: true, kind: folderImportRepos, dir: dir,
		repos:    slices.Clone(repos),
		selected: selected,
		checks:   checks,
		all:      ui.NewSignal(true),
		gen:      a.folderImport.gen + 1,
	}
}

func (a *app) confirmFolderImport() {
	d := &a.folderImport
	if !d.open || d.kind != folderImportRepos {
		return
	}
	selected := d.selectedRepos()
	if len(selected) == 0 {
		return
	}
	dir := d.dir
	d.open = false
	a.setFound(dir, selected)
	a.openRoot(selected[0])
}

func (a *app) runFolderImportInit() {
	d := &a.folderImport
	if !d.open || d.kind != folderImportInit || d.busy || d.dir == "" {
		return
	}
	d.busy = true
	d.err = ""
	dir := d.dir
	gen := d.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, err := runGitExtra(ctx, dir, 1<<20, []string{"GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true"}, "init")
		a.post(func() {
			if a.closed || a.folderImport.gen != gen {
				return
			}
			a.folderImport.busy = false
			if err != nil {
				a.folderImport.err = trimMsg(err.Error())
				return
			}
			a.folderImport.open = false
			a.openRoot(dir)
		})
	}()
}

func folderImportRepoLabel(rootDir, repoPath string) string {
	if rel, err := filepath.Rel(rootDir, repoPath); err == nil && rel != "" && rel != "." {
		return rel
	}
	if base := filepath.Base(repoPath); base != "" && base != "." {
		return base
	}
	return repoPath
}

func (a *app) folderImportModal() {
	d := &a.folderImport
	if !d.open {
		return
	}
	wasOpen := d.open

	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch d.kind {
	case folderImportInit:
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		a.keyedModal("folder-import-init-modal", &d.open, tr("当前目录不是 Git 仓库"), 460, d.busy, func() {
			ui.Text(d.dir).Style(s.FontSize(12), s.Font(currentMonoFont()), s.TextColor(s.Palette.TextMuted))
			if d.err != "" {
				ui.Text(trMessage(d.err)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}
			if d.busy {
				busyRow("folder-import-init-busy", tr("正在初始化 Git 仓库…"), "")
			}
		}, func() {
			// TODO(mygo 1.0): this handler changes d.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(tr("取消")).Key("folder-import-init-cancel").Disabled(d.busy).OnClick(func() {
				d.open = false
			})
			ui.PrimaryButton(tr("初始化 Git 仓库")).Key("folder-import-init-confirm").Disabled(d.busy).OnClick(func() {
				a.runFolderImportInit()
			})
		})
		if wasOpen && !d.open && d.busy {
			d.open = true
		}
	case folderImportRepos:
		check := func(i int) *ui.Signal[bool] {
			if i < len(d.checks) {
				return d.checks[i]
			}
			sig := ui.NewSignal(i < len(d.selected) && d.selected[i])
			d.checks = append(d.checks, sig)
			return sig
		}
		selectedCount := func() int {
			n := 0
			for i := range d.repos {
				if check(i).Get() {
					n++
				}
			}
			return n
		}
		dirName := filepath.Base(d.dir)
		if dirName == "" || dirName == "." || dirName == string(filepath.Separator) {
			dirName = d.dir
		}
		a.keyedModal("folder-import-repos-modal", &d.open, tr("导入 Git 仓库"), 520, false, func() {
			ui.Row().Key("folder-import-header").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Textf(tr("在「%s」下发现 %d 个 Git 仓库"), dirName, len(d.repos)).
					Style(s.FontSize(13), s.Grow(1), s.MinWidth(0))
				ui.Checkbox(d.all, tr("全选")).Key("folder-import-all").OnChange(func() {
					on := d.all.Peek()
					for i := range d.repos {
						check(i).Set(on)
					}
					for i := range d.selected {
						d.selected[i] = on
					}
				})
			})
			ui.Column().Key("folder-import-list").Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for i, repo := range d.repos {
					if i >= len(d.selected) {
						break
					}
					label := folderImportRepoLabel(d.dir, repo)
					ui.Checkbox(check(i), label).Key(fmt.Sprintf("folder-import-repo-%d", i)).OnChange(func() {
						if i < len(d.selected) {
							d.selected[i] = check(i).Peek()
						}
					})
				}
			})
		}, func() {
			ui.Button(tr("取消")).Key("folder-import-repos-cancel").OnClick(func() {
				d.open = false
			})
			ui.PrimaryButton(func() string { return fmt.Sprintf(tr("导入 (%d)"), selectedCount()) }).
				Key("folder-import-repos-confirm").
				Disabled(func() bool { return selectedCount() == 0 }).
				OnClick(func() {
					a.confirmFolderImport()
				})
		})
	}
}

func (a *app) setFound(from string, roots []string) {
	a.foundFrom = from
	// A scan replaces its own subtree, not repositories imported elsewhere.
	found := slices.Clone(roots)
	for _, path := range a.found {
		if path != from && !repoContains(from, path) && !slices.Contains(found, path) {
			found = append(found, path)
		}
	}
	if len(found) > 1 || len(a.found) > 0 {
		a.found = found
		a.refreshRepoSummaries()
		return
	}
	a.found = nil
}

func (a *app) mergeFoundNested(from string, nested []string) {
	found := make([]string, 0, len(a.found)+len(nested))
	for _, path := range a.found {
		if !repoContains(from, path) && !slices.Contains(found, path) {
			found = append(found, path)
		}
	}
	for _, path := range nested {
		if !slices.Contains(found, path) {
			found = append(found, path)
		}
	}
	if len(nested) == 0 && len(a.found) == 0 {
		return
	}
	if a.foundFrom == "" && len(nested) > 0 {
		a.foundFrom = from
	}
	a.found = found
	if len(a.found) == 0 {
		a.found = nil
		return
	}
	a.refreshRepoSummaries()
}

func workspaceDir(path string) string {
	if isDockerRepoPath(path) {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	info, err := os.Stat(abs)
	if err == nil && !info.IsDir() {
		return filepath.Dir(abs)
	}
	return abs
}

func (a *app) openRoot(root string) {
	crashlog.Breadcrumb("打开仓库 " + repoLocation(root))
	if a.closed {
		return
	}
	a.leaveBoard()
	a.leaveAnnual()
	a.showHome = false
	for i, t := range a.tabs {
		if t.path == root || sameWorktreePath(t.path, root) {
			if saved, ok := a.consumePreservedRepoForOpen(root); ok {
				mergeSavedRepoIntoTab(t, saved)
			}
			a.activate(i)
			a.checkActiveRepo()
			a.remember(t.path)
			return
		}
	}
	a.nextID++
	tab := newTab(a.nextID, root)
	if saved, ok := a.consumePreservedRepoForOpen(root); ok {
		mergeSavedRepoIntoTab(tab, saved)
	}
	a.tabs = append(a.tabs, tab)
	a.activate(len(a.tabs) - 1)
	a.setBanner("", "")
	a.remember(root)
	if !tab.loading {
		a.reload(tab)
	}
}

func (a *app) activate(i int) {
	defer a.updateWindowPage()
	if a.active != i {
		if old := a.activeTab(); old != nil {
			old.stopFSWatcher()
			old.stopHistory()
			old.generation++
			old.loading = false
		}
	}
	a.active = i
	if t := a.activeTab(); t != nil {
		t.usedAt = time.Now()
	}
	a.trimInactiveHistory()
	if t := a.activeTab(); t != nil && !t.loaded && !t.loading {
		a.reload(t)
	}
}

func (a *app) closeTab(i int) {
	defer a.updateWindowPage()
	if i < 0 || i >= len(a.tabs) {
		return
	}
	if a.tabs[i].restorePending {
		a.consumePreservedRepo(a.tabs[i].path)
	}
	a.tabs[i].clearAllConflictSessions()
	a.tabs[i].closed = true
	a.tabs[i].stopFSWatcher()
	a.tabs[i].cancel()
	a.tabs = slices.Delete(a.tabs, i, i+1)
	if a.active > i || a.active >= len(a.tabs) {
		a.active--
	}
	if a.active < 0 {
		a.active = 0
	}
	if len(a.tabs) == 0 {
		a.setRecentFilter("")
		if len(a.found) == 0 {
			a.setSidebarRepoFilter("")
		}
	}
	if t := a.activeTab(); !a.closed && t != nil {
		if !t.loaded && !t.loading {
			a.reload(t)
		} else {
			a.checkActiveRepo()
		}
	}
}

// closeRepoTree 关掉一个仓库和它下面嵌套的仓库。侧栏的父子只是按路径算出来的缩进，
// 列表里它们仍是平级条目，所以清理父级要自己把子树捞干净，否则子行会原地退回顶层。
func (a *app) closeRepoTree(path string) {
	for _, t := range a.tabs {
		if (t.path == path || repoContains(path, t.path)) && t.hasUnsavedConflictDrafts() {
			a.quitGuard = closeGuardState{open: true, repo: path}
			a.updateWindowPage()
			return
		}
	}
	a.closeRepoTreeConfirmed(path)
}

func (a *app) closeRepoTreeConfirmed(path string) {
	var closing []int
	for i, t := range a.tabs {
		if t.path == path || repoContains(path, t.path) {
			closing = append(closing, i)
		}
	}
	for i := len(closing) - 1; i >= 0; i-- {
		a.closeTab(closing[i])
	}
	prevFound := len(a.found)
	a.found = slices.DeleteFunc(a.found, func(p string) bool {
		return p == path || repoContains(path, p)
	})
	if len(a.tabs) == 0 && len(a.found) == 0 {
		a.setSidebarRepoFilter("")
	}
	if (len(closing) > 0 || len(a.found) != prevFound) && a.repoOrderRev != nil {
		a.repoOrderRev.Set(a.repoOrderRev.Peek() + 1)
	}
	a.updateWindowPage()
}

func (a *app) goHome() {
	if a.scanCancel != nil {
		a.scanCancel()
		a.scanCancel, a.scanPath = nil, ""
	}
	a.setBanner("", "")
	a.setRecentFilter("")
	a.closeCompareModal()
	a.showWrite = false
	a.stopFetch()
	a.leaveBoard()
	a.leaveAnnual()
	a.showHome = true
	a.updateWindowPage()
}

func (a *app) reload(t *repoTab) {
	if a.closed || t.closed || t.restorePending {
		return
	}
	t.stopHistory()
	t.generation++
	t.locateGen++
	gen, worktreeGen := t.generation, t.worktreeRefreshGen
	firstLoad := !t.loaded && t.restore == nil
	t.worktreeCache = nil
	t.nextRepoCheck, t.repoCheckDelay = time.Time{}, 0
	t.wtParentCheckedAt = time.Time{}
	t.loading = true
	t.historyStarted = time.Now()
	t.err, t.locateErr, t.notice = "", "", ""
	t.locateHash = zeroHash
	path, query := t.path, t.query
	previousWatch := t.refWatch
	query.provs = &t.provenance
	query.deferStats = true
	n := max(pageFirst, len(t.commits))
	budget := max(int64(historyMemoryStep), t.historyBudget)
	location := t.location()
	streamCtx, streamCancel := context.WithCancel(context.Background())
	t.pagerCancel = streamCancel
	ctx, cancel := context.WithTimeout(streamCtx, 90*time.Second)
	t.historyCancel = cancel
	go func() {
		defer cancel()
		watch := newRefWatch(ctx, path)
		meta, err := loadMeta(ctx, path)
		if err == nil && previousWatch.replaced(path, watch) {
			a.post(func() {
				if t.generation == gen && !t.closed {
					a.resetRepoHistory(t)
					a.reload(t)
				}
			})
			return
		}
		if err == nil {
			meta.ringStatus = ringHookStatus(ctx, path)
			meta.stamp, _ = readStamp(ctx, path)
		}
		var tips []string
		var dirty []fileChange
		if err == nil {
			tips, err = queryTips(ctx, path, meta, query)
		}
		var p *historyPager
		var prepared preparedHistory
		more := false
		if err == nil {
			p = newHistoryPager(streamCtx, path, query, tips, 0)
			var commits []commit
			commits, more, err = p.next(ctx, n, budget)
			// New commits can push the old anchor just beyond the loaded range. Probe
			// one extra batch, never exhaust the repository looking for a vanished hash.
			var readBytes int64
			for i := range commits {
				readBytes += commitBytes(&commits[i])
			}
			if err == nil && more && readBytes < budget && !containsLocation(commits, location) {
				var extra []commit
				extra, more, err = p.next(ctx, pageFirst, budget-readBytes)
				commits = append(commits, extra...)
			}
			if err == nil {
				prepared, err = prepareHistory(ctx, commits, graph{}, nil, query.filePath == "", query.filtered())
			}
		}
		if err == nil && len(prepared.commits) == 0 {
			dirty, _ = worktreeStatus(ctx, path)
		}
		key := meta.key()
		a.post(func() {
			if t.generation != gen || t.closed {
				if p != nil {
					p.close()
				}
				return
			}
			t.loading, t.loaded = false, true
			if err != nil {
				log.Printf("reload failed repo=%q err=%q", path, err)
				a.probeDockerReplacement(t)
				if p != nil {
					p.close()
				}
				a.noteGitUnavailable(err)
				if errors.Is(err, errRepoUnavailable) {
					a.markRepoUnavailable(t)
				} else {
					t.err = "读取提交历史失败：" + err.Error()
				}
				return
			}
			t.unavailable = false
			t.historyTips, t.metaKey, t.pager = tips, key, p
			t.refWatch, t.refsChecked = watch, time.Now()
			if a.activeTab() != t || !more {
				p.close()
				t.pager = nil
			}
			t.hasMore = more
			liveScrolled := location.scrolled
			liveTop := location.top
			liveTopIdx := location.topIdx
			var liveScrollY, liveRowH float32
			if t.list.rows != nil && t.list.rows.Valid() && t.list.scroll != nil {
				liveScrollY = t.list.scroll.Y()
				liveScrolled = liveScrollY > 0.5
				liveTop = zeroHash
				liveTopIdx = -1
				if first, _ := t.list.Visible(); first >= 0 {
					liveTopIdx = first
					if item := t.rowData(first); item != nil && item.hash != worktreeHash {
						liveTop = item.hash
					}
				}
				if n := t.rows(); n > 0 && t.list.rows.ContentHeight() > 0 {
					liveRowH = t.list.rows.ContentHeight() / float32(n)
				}
			}
			a.installHistory(t, meta, prepared)
			a.refreshSourceView(t)
			// Preserve the exact sub-row scroll position of the latest visible
			// anchor commit (including any scrolling performed while reload was
			// in flight). When at the top, let newly arrived commits appear at
			// the top.
			if liveScrolled && liveTop != zeroHash {
				if newIdx := t.rowIndex(liveTop); newIdx >= 0 {
					if liveRowH > 0 && liveTopIdx >= 0 && t.list.scroll != nil {
						if delta := newIdx - liveTopIdx; delta != 0 {
							targetY := max(float32(0), liveScrollY+float32(delta)*liveRowH)
							t.list.scroll.ScrollTo(0, targetY)
						}
						t.anchorTop = zeroHash
						t.anchorTopIdx = -1
					} else {
						t.anchorTop = liveTop
						t.anchorTopIdx = liveTopIdx
					}
				} else if liveTopIdx >= 0 && t.rows() > 0 {
					t.anchorTop = zeroHash
					t.anchorTopIdx = -1
					t.list.ScrollTo(min(liveTopIdx, t.rows()-1), s.Start)
				}
			} else {
				t.anchorTop = zeroHash
				t.anchorTopIdx = -1
			}
			if len(prepared.commits) == 0 {
				a.applyWorktree(t, dirty)
			}
			if t.pendingSession != nil && a.activeTab() == t {
				r := t.pendingSession
				t.pendingSession = nil
				t.restoreFile = r.File
				if h, e := parseHash(r.Commit); e == nil {
					a.jumpToHash(t, h)
				}
			}
		})
		if err != nil || len(prepared.commits) == 0 {
			return
		}
		worktreeCtx, cancelWorktree := context.WithTimeout(ctx, 10*time.Second)
		defer cancelWorktree()
		// 用新变量接结果：这里的 err 还被上面那个 post 回调读着，后台线程不能再写它。
		files, cache, worktreeErr := pollWorktreeStatus(worktreeCtx, path, nil)
		if worktreeErr == nil {
			a.post(func() {
				if !t.closed && t.generation == gen && t.worktreeRefreshGen == worktreeGen {
					// 列表会按提交哈希保持滚动锚点，首次加载时要让新插入的工作区行露出来。
					first, _ := t.list.Visible()
					revealWorktree := firstLoad && first <= 0 && t.selected < 0 &&
						t.locateHash == zeroHash && !t.hasWorktreeRow()
					t.worktreeCache = cache
					a.applyWorktree(t, files)
					if revealWorktree && t.hasWorktreeRow() {
						t.list.ScrollTo(0, s.Start)
					}
				}
			})
		}
	}()
}

func containsLocation(commits []commit, location *historyLocation) bool {
	foundHash, foundTop := location.hash == zeroHash, location.top == zeroHash
	for _, c := range commits {
		foundHash = foundHash || c.hash == location.hash
		foundTop = foundTop || c.hash == location.top
	}
	return foundHash && foundTop
}

func (a *app) loadMore(t *repoTab) {
	if t.loading || !t.hasMore || t.closed {
		return
	}
	if !t.canLoadHistory() {
		t.notice = "历史已达到本轮内存预算，可点击继续加载"
		return
	}
	t.loading = true
	t.historyStarted = time.Now()
	t.err = ""
	gen, query := t.generation, t.query
	query.provs = &t.provenance
	query.deferStats = true
	if t.pager == nil {
		streamCtx, cancel := context.WithCancel(context.Background())
		t.pagerCancel = cancel
		t.pager = newHistoryPager(streamCtx, t.path, query, t.historyTips, len(t.commits))
	}
	p := t.pager
	baseLen, authors, g := len(t.commits), t.authors, t.graph.clone()
	n := min(4096, max(pageMore, baseLen/2))
	remaining := t.historyBudget - t.historyBytes
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.historyCancel = cancel
	go func() {
		defer cancel()
		commits, more, err := p.next(ctx, n, remaining)
		var prepared preparedHistory
		if err == nil {
			prepared, err = prepareHistory(ctx, commits, g, authors, query.filePath == "", query.filtered())
		}
		a.post(func() {
			if t.generation != gen || t.closed {
				p.close()
				return
			}
			t.loading = false
			if err != nil {
				p.close()
				t.pager = nil
				t.err, t.locateHash = "加载更多提交失败："+err.Error(), zeroHash
				return
			}
			if !more || a.activeTab() != t {
				p.close()
				t.pager = nil
			}
			t.hasMore = more
			// Only the accepted page mutates UI-owned history and its index.
			if t.commitIndex == nil {
				t.commitIndex = make(map[[20]byte]int, baseLen+len(prepared.commits))
				for i, c := range t.commits {
					t.commitIndex[c.hash] = i
				}
			}
			for h, i := range prepared.index {
				t.commitIndex[h] = baseLen + i
			}
			prepared.commits = append(t.commits, prepared.commits...)
			prepared.index = t.commitIndex
			prepared.bytes += t.historyBytes
			a.installHistoryPageMode(t, prepared, true)
		})
	}()
}

func (t *repoTab) canLoadHistory() bool {
	if t.historyBudget == 0 {
		t.historyBudget = historyMemoryStep
	}
	return t.historyBytes < t.historyBudget
}

func (a *app) installHistory(t *repoTab, meta repoMeta, p preparedHistory) {
	t.branch, t.head, t.refs = meta.branch, meta.head, meta.refs
	t.operation = meta.operation
	if meta.ringStatus != "" {
		t.ring.status = meta.ringStatus
		t.ring.stamp = meta.stamp
		t.ring.checked = time.Now()
	}
	t.ahead, t.behind, t.upstream, t.hasUpstream = meta.ahead, meta.behind, meta.upstream, meta.hasUpstream
	// 分页重建或查询失败的 meta 不带工作树（nil），只有成功读取整仓才覆盖列表。
	var prevWorktrees []repoWorktree
	applyWorktrees := meta.worktrees != nil && (t.worktreesChecked.IsZero() || meta.worktreesChecked.IsZero() || !meta.worktreesChecked.Before(t.worktreesChecked))
	if applyWorktrees {
		prevWorktrees = t.worktrees
		t.worktrees = meta.worktrees
		if !meta.worktreesChecked.IsZero() {
			t.worktreesChecked = meta.worktreesChecked
		} else {
			t.worktreesChecked = time.Now()
		}
	}
	if meta.worktreeParent != "" {
		t.worktreeParent = meta.worktreeParent
	}
	if meta.worktreeAdminDir != "" {
		t.worktreeAdminDir = meta.worktreeAdminDir
		t.worktreeAdminID = meta.worktreeAdminID
	}
	t.incoming, t.outgoing = hashSet(meta.incoming), hashSet(meta.outgoing)
	summaryChanged := false
	a.summaryMu.Lock()
	if a.repoSummaries != nil {
		old, existed := a.repoSummaries[t.path]
		summary := old
		if applyWorktrees && len(prevWorktrees) == 0 {
			prevWorktrees = summary.worktrees
		}
		summary.branch, summary.dirty, summary.checked = t.branch, t.worktreeCount > 0, time.Now()
		summary.ahead, summary.behind = t.ahead, t.behind
		summary.upstream, summary.hasUpstream = t.upstream, t.hasUpstream
		if applyWorktrees {
			summary.worktrees, summary.worktreesChecked = meta.worktrees, t.worktreesChecked
		}
		a.repoSummaries[t.path] = summary
		summaryChanged = !existed || !repoSummaryEqual(old, summary)
	}
	a.summaryMu.Unlock()
	if summaryChanged {
		a.bumpRepoSummaryRev()
	}
	if applyWorktrees {
		a.reconcileRemovedWorktrees(t.path, prevWorktrees, meta.worktrees)
	}
	a.installHistoryPage(t, p)
}

func (a *app) installHistoryPage(t *repoTab, p preparedHistory) {
	a.installHistoryPageMode(t, p, false)
}

func (a *app) installHistoryPageMode(t *repoTab, p preparedHistory, preserveSelection bool) {
	selected := zeroHash
	if item := t.rowData(t.selected); item != nil {
		selected = item.hash
	}
	t.graph, t.authors, t.commitIndex, t.historyBytes = p.graph, p.authors, p.index, p.bytes
	t.commits = p.commits
	t.selected = t.rowIndex(selected)
	if !preserveSelection {
		for _, hash := range t.selection.PeekKeys() {
			if t.rowIndex(hash) < 0 {
				t.selection.Delete(hash)
			}
		}
	}
	t.publishCommitRows()
	t.bumpCommitDataRev()
	if t.inspecting != zeroHash && t.indexOf(t.inspecting) < 0 {
		a.closeInspection(t)
		t.notice = "原提交已不在当前范围内"
	}
	t.holdAuto = true
	a.continueRestore(t)
	a.continueLocate(t)
	a.trimInactiveHistory()
}

func (a *app) locateRef(t *repoTab, ref string) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = "HEAD"
	}
	t.locateErr = ""
	t.locateGen++
	gen, repoGen := t.locateGen, t.generation
	path := t.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		hash, err := resolveCommit(ctx, path, ref)
		a.post(func() {
			if t.generation != repoGen || t.locateGen != gen {
				return
			}
			if err != nil {
				t.locateErr = err.Error()
				return
			}
			a.jumpToHash(t, hash)
		})
	}()
}

func (a *app) jumpToHash(t *repoTab, hash [20]byte) {
	if i := t.rowIndex(hash); i >= 0 {
		t.locateHash = zeroHash
		a.selectCommit(t, i)
		return
	}
	if t.loading {
		t.locateHash = hash
		return
	}
	if !t.hasMore {
		t.locateHash = zeroHash
		t.locateErr = "图谱里没有这个提交"
		if t.query.term != "" || t.query.filePath != "" || t.query.ref != "" || t.query.hideRemote {
			t.locateErr = "当前范围内没有这个提交"
		}
		return
	}
	t.locateHash = hash
	a.loadMore(t)
}

func (a *app) continueLocate(t *repoTab) {
	if t.locateHash == zeroHash {
		return
	}
	a.jumpToHash(t, t.locateHash)
}

func (a *app) selectCommit(t *repoTab, i int) {
	item := t.rowData(i)
	if item == nil {
		return
	}
	if a.sidebarHidden {
		a.sidebarHidden = false
	}
	if item.hash == worktreeHash {
		a.showWorktree(t)
		t.list.ScrollIntoView(i)
		return
	}
	t.worktree = false
	if t.comparison != nil {
		a.closeComparison(t)
	}
	t.selected = i
	t.selection.Clear()
	t.selection.Add(item.hash)
	t.list.setLead(item.hash)
	t.list.ScrollIntoView(i)
	a.showInspection(t, item)
}

type repoColorTag struct {
	id    string
	label string
	color s.Color
}

const repoColorFilterUntagged = "__untagged__"

var repoColorTags = []repoColorTag{
	{id: "red", label: "玫瑰粉", color: s.Hex("#E56B8A")},
	{id: "orange", label: "橙色", color: s.Hex("#FF9500")},
	{id: "yellow", label: "黄色", color: s.Hex("#FFCC00")},
	{id: "green", label: "绿色", color: s.Hex("#34C759")},
	{id: "blue", label: "蓝色", color: s.Hex("#007AFF")},
	{id: "purple", label: "紫色", color: s.Hex("#AF52DE")},
	{id: "gray", label: "灰色", color: s.Hex("#8E8E93")},
}

func repoColorTagByID(id string) (repoColorTag, bool) {
	for _, tag := range repoColorTags {
		if tag.id == id {
			return tag, true
		}
	}
	return repoColorTag{}, false
}

func repoColorIndex(id string) int {
	for i, tag := range repoColorTags {
		if tag.id == id {
			return i
		}
	}
	return len(repoColorTags)
}

func validRepoColor(id string) bool {
	_, ok := repoColorTagByID(id)
	return ok
}

func (a *app) repoColor(path string) (repoColorTag, bool) {
	if len(a.repoColors) == 0 {
		return repoColorTag{}, false
	}
	return repoColorTagByID(a.repoColors[path])
}

func (a *app) setRepoColor(path, colorID string) {
	defer func() {
		if a.repoColorsRev != nil {
			a.repoColorsRev.Set(a.repoColorsRev.Peek() + 1)
		}
	}()
	if colorID == "" || !validRepoColor(colorID) {
		if len(a.repoColors) == 0 {
			return
		}
		if _, ok := a.repoColors[path]; !ok {
			return
		}
		delete(a.repoColors, path)
		a.queueSession()
		return
	}
	if a.repoColors == nil {
		a.repoColors = make(map[string]string)
	}
	if a.repoColors[path] == colorID {
		return
	}
	a.repoColors[path] = colorID
	a.queueSession()
}

func (a *app) repoColorStats(items []string, topLevel map[string]bool, groups []repoGroup) ([]repoColorTag, bool) {
	if len(a.repoColors) == 0 || len(items) == 0 {
		return nil, false
	}
	used := make(map[string]bool)
	hasUntagged := false
	for _, g := range groups {
		if !topLevel[g.root] {
			continue
		}
		if tag, ok := a.repoColor(g.root); ok {
			used[tag.id] = true
		} else {
			hasUntagged = true
		}
	}
	if len(used) == 0 {
		return nil, false
	}
	out := make([]repoColorTag, 0, len(used))
	for _, tag := range repoColorTags {
		if used[tag.id] {
			out = append(out, tag)
		}
	}
	return out, hasUntagged
}

func (a *app) repoGroupColorKey(root string, ownerOf map[string]string) int {
	if owner := ownerOf[root]; owner != "" {
		return repoColorIndex(a.repoColors[owner])
	}
	return repoColorIndex(a.repoColors[root])
}

func (a *app) groupReposByColorWith(items []string, ownerOf map[string]string, groups []repoGroup) []string {
	if len(groups) <= 1 {
		return items
	}
	ordered := slices.Clone(groups)
	sort.SliceStable(ordered, func(i, j int) bool {
		return a.repoGroupColorKey(ordered[i].root, ownerOf) < a.repoGroupColorKey(ordered[j].root, ownerOf)
	})
	out := make([]string, 0, len(items))
	for _, g := range ordered {
		out = append(out, g.root)
		out = append(out, g.children...)
	}
	return out
}
