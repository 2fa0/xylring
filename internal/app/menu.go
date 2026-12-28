package app

import (
	"runtime"

	"github.com/egoist/mygo"
)

func (a *app) installMenu() {
	settingsItem := &mygo.MenuItem{ID: "settings", Label: tr("设置…"), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings() }}
	file := []*mygo.MenuItem{
		{ID: "import", Label: tr("导入仓库…"), Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.pickRepo()
		}},
	}
	if runtime.GOOS == "windows" {
		file = append(file, &mygo.MenuItem{ID: "import-wsl", Label: tr("导入 WSL 仓库…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.pickWSLRepo()
		}})
	} else {
		file = append(file, &mygo.MenuItem{ID: "import-docker", Label: tr("打开容器仓库…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.openDockerRepoDialog()
		}})
	}
	file = append(file,
		mygo.Separator(),
		&mygo.MenuItem{ID: "install-cli", Label: tr("在 PATH 中安装 'xylring' 命令行工具…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.installCLIMenu()
		}},
		&mygo.MenuItem{ID: "uninstall-cli", Label: tr("从 PATH 中卸载 'xylring' 命令行工具"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.uninstallCLIMenu()
		}},
		mygo.Separator(),
		&mygo.MenuItem{ID: "close-tab", Label: tr("关闭当前标签页或仓库"), Accelerator: "CmdOrCtrl+W", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.handleCloseTabShortcut()
		}},
	)
	if runtime.GOOS != "darwin" {
		if item := updatesMenuItem(); item != nil {
			file = append(file, item)
		}
		file = append(file, settingsItem, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleQuit})
	}
	operations := []*mygo.MenuItem{
		{Label: tr("新建仓库"), Submenu: []*mygo.MenuItem{
			{Label: tr("克隆仓库…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openOperation("克隆仓库", "", "") }},
			{Label: tr("初始化仓库…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openOperation("初始化仓库", "", "") }},
		}},
		{ID: "commit-worktree", Label: tr("提交改动"), Accelerator: "CmdOrCtrl+Enter", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.handleCommitShortcut()
		}},
		{Label: "Stash…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openOperation("Stash", "", "") }},
		{Label: tr("Reflog 找回…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			if tab := a.activeTab(); tab != nil {
				a.openReflog(tab)
			}
		}},
		{Label: tr("远程…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openOperation("远程", "", "") }},
		{Label: tr("设置身份…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openOperation("设置身份", "", "") }},
	}
	items := []*mygo.MenuItem{
		{Label: tr("仓库"), Submenu: operations},
		{Label: tr("文件"), Submenu: file},
		{Role: mygo.RoleEditMenu},
		{Label: tr("显示"), Submenu: []*mygo.MenuItem{
			{ID: "toggle-sidebar", Label: tr("切换侧边栏"), Accelerator: "CmdOrCtrl+B", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
				a.toggleSidebar()
			}},
			{ID: "toggle-source-view", Label: tr("切换源码视图"), Accelerator: "CmdOrCtrl+Shift+E", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
				a.runCommandByID("toggle-source-view")
			}},
			mygo.Separator(),
			{ID: "fetch", Label: tr("获取远程…"), Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
				if tab := a.activeTab(); tab != nil {
					a.openFetch(tab)
				}
			}},
			{ID: "refresh", Label: tr("刷新"), Accelerator: "CmdOrCtrl+R", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
				a.handleRefreshShortcut()
			}},
			{ID: "compare", Label: tr("比较…"), Accelerator: "CmdOrCtrl+D", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
				if tab := a.activeTab(); tab != nil {
					a.openCompareModal(tab)
				}
			}},
			{ID: "git-command-log", Label: tr("Git 日志…"), Click: func(*mygo.MenuItem, *mygo.Window) {
				a.openGitLog("", false)
			}},
			mygo.Separator(),
			{ID: "quick-open", Label: tr("快速打开文件…"), Accelerator: "CmdOrCtrl+P", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
				a.runCommandByID("quick-open")
			}},
			{ID: "command-palette", Label: tr("命令面板…"), Accelerator: "CmdOrCtrl+K", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.runCommandByID("command-palette")
			}},
			{ID: "repo-search", Label: tr("搜索仓库内容…"), Accelerator: "CmdOrCtrl+Shift+F", Disabled: true, Click: func(*mygo.MenuItem, *mygo.Window) {
				a.runCommandByID("repo-search")
			}},
			{ID: "shortcuts-sheet", Label: tr("快捷键速查…"), Click: func(*mygo.MenuItem, *mygo.Window) {
				a.runCommandByID("shortcuts-sheet")
			}},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	}
	if runtime.GOOS == "darwin" {
		appMenu := []*mygo.MenuItem{{Role: mygo.RoleAbout}}
		if item := updatesMenuItem(); item != nil {
			appMenu = append(appMenu, item)
		}
		appMenu = append(appMenu, mygo.Separator(), settingsItem, mygo.Separator(),
			&mygo.MenuItem{Role: mygo.RoleServices}, mygo.Separator(),
			&mygo.MenuItem{Role: mygo.RoleHide}, &mygo.MenuItem{Role: mygo.RoleHideOthers}, &mygo.MenuItem{Role: mygo.RoleUnhide},
			mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleQuit})
		items = append([]*mygo.MenuItem{{Role: mygo.RoleAppMenu, Submenu: appMenu}}, items...)
	}
	var refreshAfterClick func([]*mygo.MenuItem)
	refreshAfterClick = func(items []*mygo.MenuItem) {
		for _, item := range items {
			if action := item.Click; action != nil {
				item.Click = func(item *mygo.MenuItem, window *mygo.Window) {
					action(item, window)
					a.updateWindowPage()
				}
			}
			refreshAfterClick(item.Submenu)
		}
	}
	refreshAfterClick(items)
	a.menu = mygo.NewMenu(items)
	mygo.App.SetMenu(a.menu)
}

func (a *app) syncMenu() {
	if a.menu == nil {
		return
	}
	tab := a.activeTab()
	has := tab != nil
	busy := has && tab.loading
	empty := tab == nil && len(a.found) <= 1
	gitReady := a.gitReady()
	blocked := a.hasBlockingModalOpen()
	onRepoPage := has && !a.showBoard && !a.annual.open && !a.isHomeScreen()
	a.setMenuEnabled("commit-worktree", !blocked && onRepoPage && tab.noteEdit == nil && a.canCommitWorktree(tab))
	a.setMenuEnabled("toggle-sidebar", !blocked && !empty)
	a.setMenuEnabled("toggle-source-view", !blocked && onRepoPage && !tab.unavailable)
	a.setMenuEnabled("fetch", !blocked && gitReady && onRepoPage && !tab.unavailable && !isDockerRepoPath(tab.path) && !tab.remoteBusy() && !a.fetch.busy)
	a.setMenuEnabled("refresh", !blocked && ((a.annual.open && !a.annual.busy && len(a.annual.paths) > 0) || (gitReady && onRepoPage && !busy)))
	a.setMenuEnabled("compare", !blocked && gitReady && onRepoPage && !tab.unavailable && !busy)
	a.setMenuEnabled("quick-open", !blocked && onRepoPage && !tab.unavailable && (gitReady || isDockerRepoPath(tab.path)))
	a.setMenuEnabled("repo-search", !blocked && onRepoPage && !tab.unavailable && (gitReady || isDockerRepoPath(tab.path)))
	a.setMenuEnabled("close-tab", !blocked && onRepoPage)
}

func (a *app) setMenuEnabled(id string, on bool) {
	item := a.menu.ItemByID(id)
	if item == nil || item.IsEnabled() == on {
		return
	}
	item.SetEnabled(on)
}
