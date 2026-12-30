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
	diffConnectors    bool
	refsInline        bool
	diffIgnoreSpace   bool
	sidebarHidden     bool
	historyReady      bool
	historyLoading    bool
	historyPaging     bool
	historyPaused     bool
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
	columnVisibility [6]uint8
	hasProvenance    bool
	historyQuery     historyQuery
	banner           string

	reviewMode       workspaceMode
	reviewSourceKey  string
	reviewLeftFolded bool
	reviewSideDrawer bool
}

func (a *app) workspaceSnapshot() workspaceView {
	state := workspaceView{
		tab: a.activeTab(), fileView: a.fileView, diffLayout: a.diffLayout,
		diffWrap: a.diffWrap, diffConnectors: a.diffConnectors, refsInline: a.refsInline, diffIgnoreSpace: a.diffIgnoreWhitespace, sidebarHidden: a.sidebarHidden,
		banner: a.banner,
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
	state.historyPaused = tab.historyBudgetPaused()
	state.repoUnavailable, state.err, state.notice = tab.unavailable, tab.err, tab.notice
	state.inspecting, state.worktree = tab.inspecting, tab.worktree
	state.diffOpen, state.diffMaximized, state.diffSidebarPinned, state.diffLoading = tab.diffOpen, tab.diffMaximized, tab.diffSidebarPinned, tab.diffLoading
	state.compareLoading, state.compareErr, state.compareFiles = tab.compareLoading, tab.compareErr, len(tab.compareFiles)
	state.git = a.gitSignature()
	state.searchSuggest = tab.searchSuggestOpen
	state.locateErr = tab.locateErr
	if tab.nav.mode != workspaceModeReview {
		state.review = tab.reviewRevision()
	}
	state.comparison, state.diffGen = tab.comparison, tab.compareGen
	state.detailsLoading = tab.detailsLoading
	state.note = tab.noteEdit

	state.reviewMode = tab.nav.mode
	state.reviewSourceKey = tab.nav.currentSourceKey()
	state.reviewLeftFolded = tab.nav.leftPaneCollapsed
	state.reviewSideDrawer = tab.nav.sidebarDrawerOpen
	return state
}

// workspaceKey 是重做工作区所依据的东西：仅包含这一页自己的状态。
// 侧栏的颜色筛选、仓库颜色和后台摘要只影响侧栏，不重建右侧提交表与 Diff 编辑器。
type workspaceKey struct {
	view  workspaceView
	found int
	tabs  int
}

func (a *app) currentWorkspaceKey() workspaceKey {
	view := a.workspaceView.Get()
	// The popover follows its own visibility without recreating the search field.
	view.searchSuggest = false
	return workspaceKey{view: view, found: len(a.found), tabs: len(a.tabs)}
}

type reviewBuildMetrics struct {
	workspace int
	topBar    int
	leftPane  int
	reader    int
}

func (a *app) mountWorkspace() {
	ui.DynamicOn(a.currentWorkspaceKey, func(workspaceKey) {
		if a.reviewBuildCounters != nil {
			a.reviewBuildCounters.workspace++
		}
		a.enterRegion("workspace", func() { a.graphScreen() })
	})
}
