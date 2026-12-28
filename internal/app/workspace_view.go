package app

import "github.com/egoist/mygo/ui"

// workspaceView captures the choices that mount different workspace panes.
// Collections and editors keep their own signals for changes within a pane.
type workspaceView struct {
	tab               *repoTab
	sourceMode        bool
	sourceRev         string
	fileView          int
	diffLayout        int
	diffWrap          bool
	refsInline        bool
	diffIgnoreSpace   bool
	sidebarHidden     bool
	historyReady      bool
	historyLoading    bool
	historyPaging     bool
	historyErr        string
	repoUnavailable   bool
	inspecting        [20]byte
	worktree          bool
	diffOpen          bool
	diffMaximized     bool
	diffSidebarPinned bool
	diffLoading       bool
	// 改动列表的读取状态也在快照里：文件是后台读来的，读完之后视图要自己换下来，
	// 不能等别的变化顺手重做才显示（compareLoading 挂着就是“正在读取改动…”。
	compareLoading bool
	compareErr     string
	compareFiles   int
	// Git 检测的结果也是后台来的：检测完成时提示和按钮要跟着变。
	git              string
	searchSuggest    bool
	locateErr        string
	review           uint64
	diffGen          int
	comparison       *commitComparison
	detailsOpen      bool
	detailsLoading   bool
	note             *diffNote
	err, notice      string
	colorFilter      string
	groupRepos       bool
	columnVisibility [6]uint8
	hasProvenance    bool
	historyQuery     historyQuery
	banner           string

	reviewMode          workspaceMode
	reviewSourceKey     string
	reviewTargetKey     string
	reviewContentRev    uint64
	reviewCanBack       bool
	reviewCanForward    bool
	reviewLeftFolded    bool
	reviewFileDrawer    bool
	reviewSideDrawer    bool
	reviewReaderLoading bool
	reviewReaderVer     uint64
	reviewImageMode     int
	reviewImageActual   bool
	reviewHistStats     uint64
	reviewHistLoading   bool
	reviewHistCount     int
	reviewHistSel       string
	reviewHistCmpCount  int
	reviewHistCmpFirst  string
}

func (a *app) workspaceSnapshot() workspaceView {
	state := workspaceView{
		tab: a.activeTab(), fileView: a.fileView, diffLayout: a.diffLayout,
		diffWrap: a.diffWrap, refsInline: a.refsInline, diffIgnoreSpace: a.diffIgnoreWhitespace, sidebarHidden: a.sidebarHidden,
		colorFilter: a.repoColorFilter, groupRepos: a.repoGroupByColor, banner: a.banner,
	}
	tab := state.tab
	if tab == nil {
		return state
	}
	for i, id := range [...]string{"refs", "graph", "provenance", "date", "author", "hash"} {
		if visible, explicitlySet := a.commitColumnOverrideFor(tab, id); explicitlySet {
			state.columnVisibility[i] = 1
			if visible {
				state.columnVisibility[i] = 2
			}
		}
	}
	state.hasProvenance = tab.hasCommitProvenance()
	state.historyQuery = tab.query

	state.sourceMode = tab.sourceMode
	if tab.source != nil {
		state.sourceRev = tab.source.rev
	}
	state.historyReady, state.historyLoading = tab.loaded, tab.loading && len(tab.commits) == 0
	state.historyPaging = tab.loading && len(tab.commits) > 0
	state.historyErr = tab.err
	state.repoUnavailable, state.err, state.notice = tab.unavailable, tab.err, tab.notice
	state.inspecting, state.worktree = tab.inspecting, tab.worktree
	state.diffOpen, state.diffMaximized, state.diffSidebarPinned, state.diffLoading = tab.diffOpen, tab.diffMaximized, tab.diffSidebarPinned, tab.diffLoading
	state.compareLoading, state.compareErr, state.compareFiles = tab.compareLoading, tab.compareErr, len(tab.compareFiles)
	state.git = a.gitSignature()
	state.searchSuggest = tab.searchSuggestOpen
	state.locateErr = tab.locateErr
	state.review = tab.reviewRevision()
	state.comparison, state.diffGen = tab.comparison, tab.compareGen
	state.detailsLoading = tab.detailsLoading
	state.note = tab.noteEdit

	state.reviewMode = tab.nav.mode
	state.reviewSourceKey = tab.nav.currentSourceKey()
	state.reviewTargetKey = tab.nav.currentTargetKey()
	state.reviewContentRev = tab.nav.contentRev
	state.reviewCanBack = tab.nav.canGoBack()
	state.reviewCanForward = tab.nav.canGoForward()
	state.reviewLeftFolded = tab.nav.leftPaneCollapsed
	state.reviewFileDrawer = tab.nav.fileDrawerOpen
	state.reviewSideDrawer = tab.nav.sidebarDrawerOpen
	state.reviewReaderLoading = tab.reader.loading
	state.reviewReaderVer = tab.reader.contentVer
	state.reviewImageMode = tab.reader.imageMode
	state.reviewImageActual = tab.reader.imageActual
	state.reviewHistStats = tab.history.statsRevision
	state.reviewHistLoading = tab.history.loading
	state.reviewHistCount = len(tab.history.items)
	state.reviewHistSel = tab.history.selectedKey
	state.reviewHistCmpCount = len(tab.history.compareOrder)
	if len(tab.history.compareOrder) > 0 {
		state.reviewHistCmpFirst = tab.history.compareOrder[0]
	}
	return state
}

// workspaceKey 是重做工作区所依据的东西：这一页自己的状态，加上侧栏画仓库用的
// 颜色和摘要。它们一变就整块重做，选中提交只改这份状态，所以页面本身和它的进入
// 动画不受影响。
type workspaceKey struct {
	view    workspaceView
	colors  uint64
	summary uint64
	found   int
	tabs    int
}

func (a *app) currentWorkspaceKey() workspaceKey {
	return workspaceKey{
		view: a.workspaceView.Get(), colors: a.repoColorsRevision(),
		summary: a.repoSummaryRevision(), found: len(a.found), tabs: len(a.tabs),
	}
}

func (a *app) mountWorkspace() {
	ui.DynamicOn(a.currentWorkspaceKey, func(workspaceKey) {
		a.enterRegion("workspace", func() { a.graphScreen() })
	})
}
