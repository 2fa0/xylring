package app

import (
	"runtime"
	"strings"
)

// appCommand is the single shared action definition used by menus,
// the command palette (Cmd/Ctrl+K), and the keyboard shortcuts cheatsheet.
type appCommand struct {
	id       string
	label    string
	shortcut string // portable accelerator token, e.g. "CmdOrCtrl+K"
	group    string
	enabled  func(*app) bool
	run      func(*app)
}

func formatShortcutDisplay(accel string) string {
	if accel == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		s := strings.ReplaceAll(accel, "CmdOrCtrl+", "⌘")
		s = strings.ReplaceAll(s, "Shift+", "⇧")
		s = strings.ReplaceAll(s, "Alt+", "⌥")
		return s
	}
	return strings.ReplaceAll(accel, "CmdOrCtrl+", "Ctrl+")
}

func (a *app) hasActiveRepo() bool {
	return a.shortcutRepo() != nil
}

func (a *app) appCommands() []appCommand {
	hasRepo := func(a *app) bool {
		return a.shortcutRepo() != nil
	}
	gitReady := func(a *app) bool { return a.gitReady() }
	canRefresh := func(a *app) bool {
		t := a.shortcutRepo()
		return a.gitReady() && t != nil && !t.loading
	}
	canFetch := func(a *app) bool {
		t := a.shortcutRepo()
		return a.gitReady() && t != nil && !isDockerRepoPath(t.path) && !t.remoteBusy() && !a.fetch.busy
	}
	canCompare := func(a *app) bool {
		t := a.shortcutRepo()
		return a.gitReady() && t != nil && !t.loading
	}
	canToggleSidebar := func(a *app) bool {
		return a.activeTab() != nil || len(a.found) > 1
	}
	canCloseTab := func(a *app) bool { return a.shortcutRepo() != nil }

	return []appCommand{
		{
			id:       "quick-open",
			label:    "快速打开文件…",
			shortcut: "CmdOrCtrl+P",
			group:    "导航",
			enabled:  func(a *app) bool { return hasRepo(a) && (gitReady(a) || isDockerRepoPath(a.activeTab().path)) },
			run: func(a *app) {
				a.openQuickOpen(a.activeTab())
			},
		},
		{
			id:       "command-palette",
			label:    "命令面板…",
			shortcut: "CmdOrCtrl+K",
			group:    "导航",
			enabled:  func(*app) bool { return true },
			run: func(a *app) {
				a.openCommandPalette()
			},
		},
		{
			id:       "search-history",
			label:    "搜索提交历史",
			shortcut: "CmdOrCtrl+F",
			group:    "导航",
			enabled:  hasRepo,
			run: func(a *app) {
				if t := a.activeTab(); t != nil {
					if t.contentTab > 0 {
						t.contentTab = 0
					}
					if a.hasInspectDiff(t) {
						a.exitInspectDiff(t)
					}
					if t.query.filePath != "" {
						a.leaveFileHistory(t)
					}
					t.searchSuggestOpen = true
					t.focusSearch = true
					t.searchInput.Focus()
				}
			},
		},
		{
			id:       "repo-search",
			label:    "搜索仓库内容…",
			shortcut: "CmdOrCtrl+Shift+F",
			group:    "导航",
			enabled:  func(a *app) bool { return hasRepo(a) && (gitReady(a) || isDockerRepoPath(a.activeTab().path)) },
			run: func(a *app) {
				a.openRepoSearch(a.activeTab())
			},
		},
		{
			id:       "toggle-source-view",
			label:    "切换源码视图",
			shortcut: "CmdOrCtrl+Shift+E",
			group:    "导航",
			enabled:  func(a *app) bool { return hasRepo(a) && (gitReady(a) || isDockerRepoPath(a.activeTab().path)) },
			run: func(a *app) {
				a.toggleReviewSourceTree(a.activeTab())
			},
		},
		{
			id:       "review-nav-back",
			label:    "后退",
			shortcut: "CmdOrCtrl+[",
			group:    "导航",
			enabled:  func(a *app) bool { return hasRepo(a) && a.activeTab().nav.canGoBack() },
			run: func(a *app) {
				a.reviewGoBack(a.activeTab())
			},
		},
		{
			id:       "review-nav-forward",
			label:    "前进",
			shortcut: "CmdOrCtrl+]",
			group:    "导航",
			enabled:  func(a *app) bool { return hasRepo(a) && a.activeTab().nav.canGoForward() },
			run: func(a *app) {
				a.reviewGoForward(a.activeTab())
			},
		},
		{
			id:       "review-swap-recent",
			label:    "切换最近两个文件",
			shortcut: "Ctrl+Tab",
			group:    "导航",
			enabled:  func(a *app) bool { return hasRepo(a) && len(a.activeTab().nav.recent) >= 2 },
			run: func(a *app) {
				a.reviewSwapRecentFile(a.activeTab())
			},
		},
		{
			id:       "shortcuts-sheet",
			label:    "快捷键速查…",
			shortcut: "",
			group:    "导航",
			enabled:  func(*app) bool { return true },
			run: func(a *app) {
				a.openShortcutsSheet()
			},
		},
		{
			id:       "toggle-sidebar",
			label:    "切换侧边栏",
			shortcut: "CmdOrCtrl+B",
			group:    "显示",
			enabled:  canToggleSidebar,
			run: func(a *app) {
				a.toggleSidebar()
			},
		},
		{
			id:       "refresh",
			label:    "刷新",
			shortcut: "CmdOrCtrl+R",
			group:    "仓库",
			enabled:  canRefresh,
			run: func(a *app) {
				if t := a.activeTab(); t != nil {
					a.refresh(t)
				}
			},
		},
		{
			id:       "commit-worktree",
			label:    "提交改动",
			shortcut: "CmdOrCtrl+Enter",
			group:    "仓库",
			enabled: func(a *app) bool {
				t := a.shortcutRepo()
				return t != nil && t.noteEdit == nil && a.canCommitWorktree(t)
			},
			run: func(a *app) {
				a.handleCommitShortcut()
			},
		},
		{
			id:       "fetch",
			label:    "获取远程…",
			shortcut: "",
			group:    "仓库",
			enabled:  canFetch,
			run: func(a *app) {
				if t := a.activeTab(); t != nil {
					a.openFetch(t)
				}
			},
		},
		{
			id:       "compare",
			label:    "比较…",
			shortcut: "CmdOrCtrl+D",
			group:    "仓库",
			enabled:  canCompare,
			run: func(a *app) {
				if t := a.activeTab(); t != nil {
					a.openCompareModal(t)
				}
			},
		},
		{
			id:       "reflog",
			label:    "Reflog 找回…",
			shortcut: "",
			group:    "仓库",
			enabled:  canCompare,
			run: func(a *app) {
				if t := a.activeTab(); t != nil {
					a.openReflog(t)
				}
			},
		},
		{
			id:       "git-command-log",
			label:    "Git 日志…",
			shortcut: "",
			group:    "显示",
			enabled:  func(*app) bool { return true },
			run: func(a *app) {
				a.openGitLog("", false)
			},
		},
		{
			id:       "import-repo",
			label:    "导入仓库…",
			shortcut: "CmdOrCtrl+O",
			group:    "文件",
			enabled:  func(*app) bool { return true },
			run: func(a *app) {
				a.pickRepo()
			},
		},
		{
			id:       "close-tab",
			label:    "关闭当前标签页或仓库",
			shortcut: "CmdOrCtrl+W",
			group:    "文件",
			enabled:  canCloseTab,
			run: func(a *app) {
				a.closeCurrentTab()
			},
		},
		{
			id:       "settings",
			label:    "设置…",
			shortcut: "CmdOrCtrl+,",
			group:    "应用",
			enabled:  func(*app) bool { return true },
			run: func(a *app) {
				a.openSettings()
			},
		},
		{
			id:       "stash",
			label:    "Stash…",
			shortcut: "",
			group:    "仓库",
			enabled:  canCompare,
			run: func(a *app) {
				a.openOperation("Stash", "", "")
			},
		},
		{
			id:       "review-inbox",
			label:    "审阅收件箱…",
			shortcut: "",
			group:    "审阅",
			enabled:  canCompare,
			run: func(a *app) {
				a.openReviewInbox(a.activeTab())
			},
		},
		{
			id:       "worktree-status",
			label:    "工作树总览…",
			shortcut: "",
			group:    "审阅",
			enabled:  func(*app) bool { return true },
			run: func(a *app) {
				a.openWorktreeOverview()
			},
		},
		{
			id:       "squash-commits",
			label:    "合并连续提交…",
			shortcut: "",
			group:    "仓库",
			enabled:  canCompare,
			run: func(a *app) {
				a.openSquashModal(a.activeTab())
			},
		},
	}
}

func (a *app) commandByID(id string) (appCommand, bool) {
	for _, cmd := range a.appCommands() {
		if cmd.id == id {
			return cmd, true
		}
	}
	return appCommand{}, false
}

// runCommandByID executes the named command only when its enabled predicate holds.
func (a *app) runCommandByID(id string) bool {
	cmd, ok := a.commandByID(id)
	if !ok {
		return false
	}
	if cmd.enabled != nil && !cmd.enabled(a) {
		return false
	}
	cmd.run(a)
	return true
}

func filterCommands(cmds []appCommand, query string) []appCommand {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return cmds
	}
	var out []appCommand
	for _, cmd := range cmds {
		hay := strings.ToLower(tr(cmd.label) + " " + cmd.label + " " + tr(cmd.group) + " " + cmd.id)
		if strings.Contains(hay, q) {
			out = append(out, cmd)
		}
	}
	return out
}
