// Xylring：导入一个 Git 仓库，画出它的提交图谱。
//
//	go test
//	go tool mygo dev
package app

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/2fa0/xylring/internal/crashlog"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	laneGap     = 18
	lanePad     = 10
	graphStroke = 2.5
	// 年轮环不能越出泳道：左右各只有 laneGap/2 的位置。
	maxRingRadius = 8.2
	// 表格单元格会 Clip，并把内容垫进 Space(1.5)/Space(2.5)。
	// 图谱要画进这块内边距，线才能接到下一行的格线上。
	graphCellPadY   = 1.5
	graphCellPadX   = 2.5
	chromeMinHeight = 44
	chromePad       = 12
)

// 默认泳道色。明快高饱和的年轻化配色，兼顾浅色与深色背景辨识度。
const graphColorDefault = "#3B82F6,#10B981,#F59E0B,#8B5CF6,#EC4899,#06B6D4,#F97316,#6366F1"

var laneColors []s.Color

func init() {
	laneColors, _ = parsePalette(graphColorDefault)
}

// TODO(mygo 1.0): ui.Element is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type app struct {
	recentProvenance []provenance
	ringSkipNotice   bool

	settings         settingsState
	restoreDisabled  bool
	autoFetch        string
	gitExecutable    string
	gitPathDraft     string
	externalEditor   string
	editorPathDraft  string
	editorProbe      editorProbeState
	externalTerminal string
	terminalProbe    editorProbeState
	cliAgent         string
	cliAgentDraft    string
	cliAgentProbe    editorProbeState
	git              gitState
	gitCheckGen      uint64
	repoAutoFetch    map[string]string
	themeMode        string
	lightTheme       string
	darkTheme        string
	language         string
	uiFont           string
	monoFont         string
	win              *mygo.Window
	menu             *mygo.Menu
	dispatch         func(func())

	tabs                   []*repoTab
	active                 int
	nextID                 int
	recent                 []string
	recentSearch           string
	recentFilter           *ui.Signal[string]
	recentVersion          *ui.Signal[uint64]
	recentSearchInput      ui.Element
	persist                bool
	picking                bool
	banner                 string
	bannerPath             string
	bannerCallID           uint64
	cmdPaletteState        *commandPaletteState
	quickOpenState         *quickOpenState
	reflogState            *reflogState
	reviewInboxState       *reviewInboxState
	wtOverviewState        *worktreeOverviewState
	annualShareState       *annualShareState
	squashState            *squashState
	repoSearchState        *repoSearchState
	pendingToast           string
	recoveredDrafts        []savedRepo
	draftRecoveryIndex     int
	found                  []string
	foundFrom              string
	foundGen               int
	nestedScanGen          map[string]int
	nextNestedScan         int
	closed                 bool
	watchCancel            context.CancelFunc
	scanCancel             context.CancelFunc
	scanPath               string
	scanCache              map[string]scannedDir
	recentWrites           chan []string
	recentDone             chan struct{}
	repoListState          sidebarListState
	repoSel                int
	repoOrder              []string
	repoChildOrder         map[string][]string
	repoColors             map[string]string
	repoColorFilter        string
	repoGroupByColor       bool
	sidebarRepoSearch      string
	sidebarRepoFilter      *ui.Signal[string]
	sidebarRepoSearchInput ui.Element
	repoSplit              float32
	inspectorWidth         float32
	reviewFilePaneWidth    float32
	sidebarHidden          bool
	lastWinWidth           float32
	showHome               bool
	windowPage             *ui.Signal[windowPage]
	viewContext            *ui.Context
	// enterStack、enterSeen 让进入动画只在东西真的新出现时播一次：数据变化会重做
	// 整块视图，不带这层判断就会每次都淡一遍（internal/app/enter.go）。
	enterStack []enterFrame
	enterSeen  map[string]map[string]bool
	// lastGraphTabID / lastGraphWasDiff / exitingDiffTabID 识别从 Diff 退回浏览态
	// 的那一帧，让右侧浮动文件面板原地静止，避免与左侧图谱动画叠加抖动。
	lastGraphTabID          int
	lastGraphWasDiff        bool
	exitingDiffTabID        int
	settingsNavFocus        bool
	windowDialogs           *ui.Signal[windowDialogs]
	windowDrawer            *ui.Signal[windowDrawer]
	workspaceView           *ui.Signal[workspaceView]
	repoOrderRev            *ui.Signal[uint64]
	repoColorsRev           *ui.Signal[uint64]
	repoSummaryRev          *ui.Signal[uint64]
	repoFilterRev           *ui.Signal[uint64]
	syncContext             *ui.Context
	syncCancel              func()
	rev                     *ui.Signal[uint64]
	reviewFetchFn           func(ctx context.Context, repoPath string, target reviewFileTarget, key reviewCacheKey, ignoreWS bool, diffLayout int) *reviewCacheEntry
	reviewAfterFn           func(d time.Duration, fn func()) (stop func())
	reviewBuildCounters     *reviewBuildMetrics
	reviewPrefetchDisabled  bool
	chromeHostsReviewTopBar bool
	stageQueues             map[string]*worktreeStageQueue
	stageExecFn             func(ctx context.Context, repoPath string, kind stageOpKind, paths []string) error
	summaryMu               sync.Mutex
	repoSummaries           map[string]repoSummary
	summaryRunning          map[string]bool
	summaryCancel           context.CancelFunc

	showCompare             bool
	compareModalOpen        *ui.Signal[bool]
	compareModalBusy        *ui.Signal[bool]
	compareModalError       *ui.Signal[string]
	compareFrom             string
	compareTo               string
	compareErr              string
	compareThree            bool
	fileView                int // 0 list, 1 tree
	diffLayout              int // 0 split, 1 unified
	refsInline              bool
	commitColVisibility     map[string]bool
	repoCommitColVisibility map[string]map[string]bool
	diffIgnoreWhitespace    bool
	diffWrap                bool
	diffConnectors          bool
	imageBackdrop           *ui.Signal[int]

	showWrite bool
	write     commitWrite

	showFetch    bool
	fetch        fetchDialog
	folderImport folderImportDialog

	sessionLoaded          bool
	sessionReady           bool
	sessionRecoveryName    string
	sessionLoadKind        sessionLoadKind
	sessionLoadErr         error
	closing                atomic.Bool
	sessionDone            chan struct{}
	sessionWrites          chan savedSession
	restoreCancel          context.CancelFunc
	restoreDone            chan struct{}
	lastSession            *savedSession
	sessionDirty           bool
	sessionResults         chan error
	preservedRepos         []savedRepo
	preservedActive        string
	preservedFound         []string
	preservedFoundFrom     string
	showOperation          bool
	op                     repoOperation
	opCancel               context.CancelFunc
	showDiscard            bool
	showCheckoutGuard      bool
	checkoutGuard          checkoutGuardDialog
	undo                   undoToastState
	discardMu              sync.Mutex
	discard                discardDialog
	showWorktreeRemove     bool
	wtRemove               worktreeDialog
	wtProbing              map[string]bool
	wtProbedAt             map[string]time.Time
	showPush               bool
	push                   pushDialog
	annual                 annualView
	showBoard              bool
	board                  boardState
	quitGuard              closeGuardState
	docker                 dockerDialogState
	dockerWrites           dockerWriteState
	writes                 map[int]string // 正在跑的 Git 写操作，见 startGitWrite
	writeSeq               int
	closeTabKeyRepeat      bool
	blockCloseRepoOnRepeat bool
	stageKeyRepeat         bool
	windowCloseRequested   int
}

type discardDialog struct {
	repo    string
	open    bool
	file    fileChange
	plan    *discardPlan
	loading bool
	loadErr string
	gen     uint64
}

// pushDialog 记着确认推送时那颗按钮指向的仓库和分支：弹窗开着的时候用户可能换了标签页。
type pushDialog struct {
	path     string
	branch   string
	upstream string
}

func normalizeThemeMode(mode string) string {
	if mode != "light" && mode != "dark" {
		return ""
	}
	return mode
}

func themeSourceForMode(mode string) mygo.ThemeSource {
	switch normalizeThemeMode(mode) {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

var setNativeThemeSource = mygo.Theme.SetSource

func (a *app) syncNativeTheme() {
	setNativeThemeSource(themeSourceForMode(a.themeMode))
}

func (a *app) setThemeMode(mode string) {
	a.themeMode = normalizeThemeMode(mode)
	a.applyViewTheme()
	if a.win != nil {
		a.syncNativeTheme()
	}
	a.updateWindowPage()
}

func (a *app) setLightTheme(id string) {
	a.lightTheme = normalizeLightThemeID(id)
	a.applyViewTheme()
	a.updateWindowPage()
}

func (a *app) setDarkTheme(id string) {
	a.darkTheme = normalizeDarkThemeID(id)
	a.applyViewTheme()
	a.updateWindowPage()
}

func (a *app) applyViewTheme() {
	c := a.viewContext
	if c == nil {
		return
	}
	light := applyThemePalette(ui.LightTheme(), lightThemePalette(a.lightTheme))
	dark := applyThemePalette(ui.DarkTheme(), darkThemePalette(a.darkTheme))
	light.Scrollbar = s.RGBA(15, 23, 42, 0.14)
	light.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 10,
		ThumbWidth: 4,
		MinLength:  28,
		Hover:      s.RGBA(15, 23, 42, 0.28),
		Active:     s.RGBA(15, 23, 42, 0.42),
	}
	dark.Scrollbar = s.RGBA(255, 255, 255, 0.16)
	dark.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 10,
		ThumbWidth: 4,
		MinLength:  28,
		Hover:      s.RGBA(255, 255, 255, 0.30),
		Active:     s.RGBA(255, 255, 255, 0.45),
	}
	if font := a.effectiveUIFont(); font != "" {
		light.Font, dark.Font = font, font
	}
	switch a.themeMode {
	case "light":
		c.SetTheme(light)
	case "dark":
		c.SetTheme(dark)
	default:
		c.SetTheme(nil)
		c.SetThemes(light, dark)
	}
}

func newApp() *app {
	session, loadKind, loadErr, name := sessionForStartup()
	mode := normalizeThemeMode(session.ThemeMode)
	a := &app{
		themeMode:           mode,
		lightTheme:          normalizeLightThemeID(session.LightTheme),
		darkTheme:           normalizeDarkThemeID(session.DarkTheme),
		recent:              loadRecent(),
		persist:             true,
		refsInline:          true,
		sessionRecoveryName: name,
		sessionLoadKind:     loadKind,
		sessionLoadErr:      loadErr,
		repoSummaries:       make(map[string]repoSummary),
		summaryRunning:      make(map[string]bool),
	}
	if p := session.Preferences; p != nil {
		if validLanguage(p.Language) {
			a.language = p.Language
		}
		a.restoreDisabled, a.fileView, a.diffLayout = p.RestoreDisabled, p.FileView, p.DiffLayout
		a.refsInline = !p.RefsSeparate
		a.diffIgnoreWhitespace = p.IgnoreWhitespace
		a.diffWrap = p.Wrap
		a.diffConnectors = p.Connectors
		if validAutoFetch(p.AutoFetch) {
			a.autoFetch = p.AutoFetch
		}
		a.gitExecutable = strings.TrimSpace(p.GitExecutable)
		a.externalEditor = strings.TrimSpace(p.ExternalEditor)
		a.externalTerminal = strings.TrimSpace(p.ExternalTerminal)
		a.cliAgent = strings.TrimSpace(p.CLIAgent)
		a.uiFont = normalizeFontName(p.UIFont)
		a.monoFont = normalizeFontName(p.MonoFont)
		if a.fileView != 1 {
			a.fileView = 0
		}
		if a.diffLayout != 1 {
			a.diffLayout = 0
		}
	}
	a.repoAutoFetch = session.RepoAutoFetch
	a.repoColors = session.RepoColors
	a.repoGroupByColor = session.RepoGroupByColor
	if session.SidebarWidth > 0 {
		a.repoSplit = session.SidebarWidth
	}
	if session.InspectorWidth > 0 {
		a.inspectorWidth = session.InspectorWidth
	}
	if session.ReviewFilePaneWidth > 0 {
		a.reviewFilePaneWidth = max(reviewMinFilePaneW, min(session.ReviewFilePaneWidth, reviewMaxFilePaneW))
	}
	a.commitColVisibility = sanitizeCommitColumnVisibility(session.CommitColumns)
	a.repoCommitColVisibility = sanitizeRepoCommitColumnVisibility(session.RepoCommitColumns)
	a.gitExecutable = setGitExecutablePath(a.gitExecutable)
	a.gitPathDraft = a.gitExecutable
	for path, value := range a.repoAutoFetch {
		if !validAutoFetch(value) {
			delete(a.repoAutoFetch, path)
		}
	}
	for path, id := range a.repoColors {
		if !validRepoColor(id) {
			delete(a.repoColors, path)
		}
	}
	a.syncMonoFont()
	a.initDockerWrites()
	a.ensureViewSignals()
	return a
}

// ensureViewSignals makes the signals the view publishes its state through,
// once for the app: a view body may run again (a language change remakes it),
// and signals made there would belong to the run that made them.
func (a *app) ensureViewSignals() {
	if a.windowPage != nil {
		return
	}
	a.windowPage = ui.NewSignal(a.currentWindowPage())
	a.windowDialogs = ui.NewSignal(a.dialogsSnapshot())
	a.windowDrawer = ui.NewSignal(a.currentWindowDrawer())
	a.workspaceView = ui.NewSignal(a.workspaceSnapshot())
	a.rev = ui.NewSignal(uint64(0))
	a.repoOrderRev = ui.NewSignal(uint64(0))
	a.repoColorsRev = ui.NewSignal(uint64(0))
	a.repoSummaryRev = ui.NewSignal(uint64(0))
	a.repoFilterRev = ui.NewSignal(uint64(0))
	if a.board.screen == nil {
		a.board.screen = ui.NewSignal(a.boardScreenSnapshot())
	}
	if a.annual.screen == nil {
		a.annual.screen = ui.NewSignal(a.annualScreenSnapshot())
	}
}

func (a *app) view() {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	ui.Watch(func() float32 { return c.Size().Get().Width }, func(width, _ float32) {
		a.lastWinWidth = width
	})
	a.viewContext = c
	a.chromeHostsReviewTopBar = true
	a.applyViewTheme()
	a.syncMonoFont()
	defer a.queueSession()
	if !a.settings.open {
		a.handleShortcuts()
	}
	a.syncMenu()
	if a.pendingToast != "" {
		c.Toast(trMessage(a.pendingToast))
		a.pendingToast = ""
	}
	t := c.Theme()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))
	a.observeModelChanges(root, a.observeKeyRepeat)
	fileDragOver := ui.NewSignal(false)
	dataDragOver := ui.NewSignal(false)
	openDroppedFiles := func(files []string) {
		if len(files) > 0 {
			a.openPath(files[0])
		}
	}
	root.OnFileDrop(openDroppedFiles).OnFileDragOver(fileDragOver.Set)
	root.OnDataDrop(transfer.DropOptions{
		Formats:    []transfer.Format{transfer.FileList, transfer.URIList},
		Operations: transfer.Copy | transfer.Move,
	}, func(drop transfer.Drop) {
		if files, err := drop.Data.Files(); err == nil {
			openDroppedFiles(files)
		}
	}).OnDataDragOver(func(_ transfer.Offer, over bool) {
		dataDragOver.Set(over)
	})
	a.ensureViewSignals()
	a.startModelSync(c)
	root.Children(func() {
		// The drawer is an overlay over the board: it comes before the page
		// in the tree so its rows win over the cards behind it, and its
		// z-index paints it above them.
		// Keep the drawer shell mounted while switching tasks or editing fields
		// so only open/close runs the slide transition.
		ui.Show(func() bool { return a.windowDrawer.Get().id != "" }, func() {
			a.boardDetailDrawer()
		})
		// 窗口的两层各建各的：外面那圈（标题栏和工具条）跟着它显示的数据重建，
		// 里面那一页只在换页时重建。
		frame := func() windowFrame {
			a.live()
			_ = a.workspaceView.Get()
			p := a.windowPage.Get()
			w := c.Size().Get().Width
			k := windowFrame{page: p, bar: c.TitleBar().Get(), dark: c.Theme().Dark, themeID: paletteForTheme(c.Theme()).id,
				sidebarHidden: a.sidebarHidden, split: a.repoSplit, found: len(a.found), tabs: len(a.tabs), recent: len(a.recent)}
			if p.annual {
				k.annual = a.annualContentState()
			}
			_, _, _, _, _, _, right := a.chromeMetrics()
			if p.board {
				st := a.board.screen.Get()
				k.rev = st.filter
				k.archived = st.archived
				k.small = right < 620
			}
			if tab := p.tab; tab != nil && !p.board && !p.annual && !p.home {
				k.mode = tab.nav.mode
				k.sidebar = a.repoSidebarVisible(w, tab)
				k.source = tab.sourceMode
				if tab.source != nil {
					k.rev = tab.source.rev
				}

				k.compact = right < 720
				k.searchWide = right > 1100
				k.query = tab.query
				k.branch, k.ahead, k.behind = tab.branch, tab.ahead, tab.behind
				k.loading, k.unavailable, k.fetch = tab.loading, tab.unavailable, tab.manualFetchBusy
				k.busy = a.write.busy || tab.commitBusy || tab.remoteBusy()
				if a.isReviewMode(tab) {
					k.small = right < 620
					k.medium = right < 820
					k.narrow = a.reviewLayoutFor(w, tab).narrow
				}
			}
			return k
		}
		ui.DynamicOn(frame, func(windowFrame) {
			a.enterRegion("chrome", func() {
				a.chrome()
			})
		})
		type draftKey struct {
			index, count int
			theme        string
		}
		ui.DynamicOn(func() draftKey {
			a.live()
			return draftKey{a.draftRecoveryIndex, len(a.recoveredDrafts), paletteForTheme(c.Theme()).id}
		}, func(draftKey) { a.recoveredDraftBanner() })
		ui.DynamicOn(a.currentShellKey, func(sk shellKey) {
			if sk.home {
				ui.DynamicOn(a.currentPageKey, func(pageKey) {
					a.enterRegion("page", func() {
						ui.Column().Key("page-home").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), a.enterIn("page-home")).Children(a.emptyState)
					})
				})
				return
			}
			// Keep the sidebar split mounted across graph, board, and annual so
			// clicking sidebar nav rows never destroys the pressed button or
			// jolts the divider.
			right := func() {
				ui.DynamicOn(a.currentPageKey, func(k pageKey) {
					switch {
					case k.page.board:
						ui.Column().Key("page-board").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(a.boardScreen)
					case k.page.annual:
						ui.Column().Key("page-annual").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(a.annualScreen)
					default:
						ui.Column().Key("page-graph").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(a.mountWorkspace)
					}
				})
			}
			if a.repoSplit <= 0 {
				a.repoSplit = defaultSidebarWidth
			}
			sidebarCollapsed := func() bool {
				p := a.windowPage.Get()
				_ = a.workspaceView.Get()
				return !a.repoSidebarVisible(c.Size().Get().Width, p.tab)
			}
			repoSplitSig := draftSignal(&a.repoSplit)
			ui.Watch(repoSplitSig.Get, func(value, previous float32) {
				if value != previous && value > 0 {
					a.queueSession()
				}
			})
			ui.Split(repoSplitSig, func() {
				a.repoList()
			}, right).Reset(defaultSidebarWidth).Collapsed(sidebarCollapsed).Key("app-repo-split").Style(s.Grow(1), s.MinHeight(0))
		})

		ui.Show(func() bool { return fileDragOver.Get() || dataDragOver.Get() }, func() {
			// TODO(mygo 1.0): .Background(s.Palette.Background.Alpha(0.92)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key("drop-overlay").Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.
				Background.Alpha(0.92)), s.BorderWidth(2), s.BorderColor(s.Palette.
				Accent), s.Radius(t.Radius)).
				Style(fadeEnter()).
				Children(func() {
					ui.Column().Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
						// TODO(mygo 1.0): .Background(s.Palette.Accent.Alpha(0.15)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(s.Width(56), s.Height(56), s.Radius(28), s.Background(s.Palette.Accent.Alpha(0.15)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Icon(iconFolderPlus).Style(s.Width(28), s.Height(28), s.TextColor(s.Palette.Accent))
						})
						ui.Text(tr("释放以打开仓库")).Style(s.FontSize(18), s.FontWeight(600), s.TextColor(s.Palette.Text))
						ui.Text(tr("拖拽 Git 仓库文件夹直接在此窗口打开")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
				})
		})
	})
	a.comparisonModal()
	a.gitLogModal()
	a.reflogModal()
	a.commandPaletteModal()
	a.shortcutsSheetModal()
	a.quickOpenModal()
	a.reviewInboxModal()
	a.worktreeOverviewModal()
	a.annualShareModal()
	a.squashModal()
	a.repoSearchModal()
	a.mountDialogs()
	a.undoToastOverlay()
}

type windowPage struct {
	board, annual, home bool
	tab                 *repoTab
}

// pageKey says what remakes the window's page: 换页，和主页、看板自己读的普通状态。
// 仓库页的数据由 mountWorkspace 自己跟进，所以选中提交这类操作不再重建整页，
// 页面上的进入动画也只在换页时播一次。
type pageKey struct {
	page               windowPage
	dark               bool
	themeID            string
	banner, bannerPath string
	found              int
	recent             string
	git                string
}

// shellKey controls whether the window shows the home page or the main shell.
// Switching between graph, board, annual, and code-reading views keeps the split
// and workspace mounted while collapsing/expanding the sidebar in place.
type shellKey struct {
	home    bool
	dark    bool
	themeID string
}

func (a *app) currentShellKey() shellKey {
	p := a.windowPage.Get()
	home := p.home && !p.board && !p.annual
	th := a.viewContext.Theme()
	return shellKey{
		home:    home,
		dark:    th.Dark,
		themeID: paletteForTheme(th).id,
	}
}

func (a *app) currentPageKey() pageKey {
	// 侧栏和提交列表在构建时派生局部主题，外观变化时需要重新取色。
	th := a.viewContext.Theme()
	k := pageKey{page: a.windowPage.Get(), dark: th.Dark, themeID: paletteForTheme(th).id}
	if k.page.home && !k.page.board && !k.page.annual {
		// 主页仍是在构建时读普通字段的：最近仓库、横幅和 Git 检测的结果变了就要重做。
		k.banner = a.workspaceView.Get().banner
		k.bannerPath = a.bannerPath
		k.found = len(a.found)
		k.recent = strings.Join(a.recent, "\x00")
		k.git = a.gitSignature()
	}
	return k
}

// gitSignature 是 Git 检测的状态，判断“能不能用”的那几个字段。
func (a *app) gitSignature() string {
	return fmt.Sprintf("%t|%t|%s", a.git.checking, a.git.checked, a.git.err)
}

// windowFrame is what remakes the chrome and the page around it: the
// window's page and workspace state, and the size and title bar the
// chrome lays itself out from.
type windowFrame struct {
	page                                                windowPage
	sidebarHidden, sidebar, source, compact, searchWide bool
	loading, unavailable, fetch, busy                   bool
	split                                               float32
	small, medium, narrow, archived                     bool
	mode                                                workspaceMode
	query                                               historyQuery
	rev, branch                                         string
	found, tabs, recent, ahead, behind                  int
	annual                                              annualScreenState
	bar                                                 ui.TitleBar
	dark                                                bool
	themeID                                             string
}

// repoOrderRevision follows manual repository reordering in the sidebar.
func (a *app) repoOrderRevision() uint64 {
	if a.repoOrderRev == nil {
		return 0
	}
	return a.repoOrderRev.Get()
}

// repoSummaryRevision follows the background repository summaries the
// sidebar shows for repositories that are not open.
func (a *app) repoSummaryRevision() uint64 {
	if a.repoSummaryRev == nil {
		return 0
	}
	return a.repoSummaryRev.Get()
}

func (a *app) bumpRepoSummaryRev() {
	if a.repoSummaryRev != nil {
		a.repoSummaryRev.Set(a.repoSummaryRev.Peek() + 1)
	}
}

func (a *app) repoFilterRevision() uint64 {
	if a.repoFilterRev == nil {
		return 0
	}
	return a.repoFilterRev.Get()
}

func (a *app) bumpRepoFilterRev() {
	if a.repoFilterRev != nil {
		a.repoFilterRev.Set(a.repoFilterRev.Peek() + 1)
	}
}

// repoColorsRevision follows the repository color tags the sidebar shows.
func (a *app) repoColorsRevision() uint64 {
	if a.repoColorsRev == nil {
		return 0
	}
	return a.repoColorsRev.Get()
}

func (a *app) currentWindowPage() windowPage {
	return windowPage{board: a.showBoard, annual: a.annual.open, home: a.isHomeScreen(), tab: a.activeTab()}
}

// windowDrawer is the open board drawer: the task, and the board data it
// shows, so a change to the tasks remakes it.
type windowDrawer struct {
	id      string
	gen     int
	editing string
	editGap string
}

func (a *app) currentWindowDrawer() windowDrawer {
	if a.showBoard {
		return windowDrawer{id: a.board.selectedID, gen: a.board.drawerGen,
			editing: a.board.editingNoteID, editGap: a.board.editTaskID}
	}
	return windowDrawer{}
}

// live reads the model revision, so a binding or a Show made from the
// app's plain state follows it each tick, as a view before 1.0 read it
// every frame.
func (a *app) live() {
	if a.rev != nil {
		a.rev.Get()
	}
}

// startModelSync hands the app's plain state to the view's signals on
// every tick. The 1.0 view runs once, so state that lives in plain fields
// (dialogs, pages, the board snapshot) is published here instead of being
// read while the view is made; writing an unchanged value changes nothing.
func (a *app) startModelSync(c *ui.Context) {
	if c == nil {
		return
	}
	// The chain belongs to the window, not to the run that armed it: a
	// language change makes the view anew, and the tick must go on.
	if a.syncContext == c && a.syncCancel != nil {
		return
	}
	if a.syncCancel != nil {
		a.syncCancel()
		a.syncCancel = nil
	}
	a.syncContext = c
	var tick func()
	tick = func() {
		if a.closed {
			return
		}
		a.updateWindowPage()
		a.refreshVisibleSummaryRange()
		if a.rev != nil {
			a.rev.Update(func(v uint64) uint64 { return v + 1 })
		}
		a.syncCancel = c.After(modelSyncInterval, tick)
	}
	a.syncCancel = c.After(modelSyncInterval, tick)
}

// stopModelSync ends the tick that publishes the app state to the view.
func (a *app) stopModelSync() {
	if a.syncCancel != nil {
		a.syncCancel()
		a.syncCancel = nil
	}
	a.syncContext = nil
}

// modelSyncInterval is the tick that publishes the app state to the view.
const modelSyncInterval = 16 * time.Millisecond

func (a *app) updateWindowPage() {
	gitLogView.syncEntries()
	// A confirmation about a repository that went away must not outlive it.
	if a.showDiscard && a.tabByPath(a.discard.repo) == nil {
		a.showDiscard, a.discard.open = false, false
	}
	if a.showCheckoutGuard && a.tabByPath(a.checkoutGuard.repo) == nil {
		a.showCheckoutGuard = false
		a.checkoutGuard = checkoutGuardDialog{}
	}
	if a.board.screen != nil {
		a.board.screen.Set(a.boardScreenSnapshot())
	}
	if a.annual.screen != nil {
		a.annual.screen.Set(a.annualScreenSnapshot())
	}

	if a.windowPage != nil {
		a.windowPage.Set(a.currentWindowPage())
		a.windowDrawer.Set(a.currentWindowDrawer())
		a.workspaceView.Set(a.workspaceSnapshot())
		a.syncReviewSignals(a.activeTab())
		a.windowDialogs.Set(a.dialogsSnapshot())
		a.syncMenu()
		if a.pendingToast != "" && a.viewContext != nil {
			a.viewContext.Toast(trMessage(a.pendingToast))
			a.pendingToast = ""
		}
	}
}

func (a *app) observeKeyRepeat(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputKeyDown:
		if ev.Key == ui.KeyW && ev.Mods == commandModifier() {
			a.closeTabKeyRepeat = ev.Repeat
			if !ev.Repeat {
				a.blockCloseRepoOnRepeat = false
			}
		} else if !ev.Repeat {
			a.closeTabKeyRepeat = false
		}
		if ev.Key == ui.KeyS && ev.Mods == 0 {
			a.stageKeyRepeat = ev.Repeat
		} else if !ev.Repeat {
			a.stageKeyRepeat = false
		}
	case ui.InputKeyUp:
		if ev.Key == ui.KeyW || ev.Mods&commandModifier() == 0 {
			a.closeTabKeyRepeat = false
			a.blockCloseRepoOnRepeat = false
		}
		if ev.Key == ui.KeyS {
			a.stageKeyRepeat = false
		}
	}
}

func (a *app) hasBlockingModalOpen() bool {
	if a.showCompare || a.settings.open || a.showWrite || a.showFetch || a.showPush ||
		a.showDiscard || a.showWorktreeRemove || a.showOperation || a.showCheckoutGuard ||
		a.folderImport.open || a.docker.open || a.dockerWrites.recovery.open || a.quitGuard.open {
		return true
	}
	if a.showBoard && a.boardModalOpen() {
		return true
	}
	if tab := a.activeTab(); tab != nil && tab.ring.open {
		return true
	}
	if a.cmdPaletteState != nil && (a.cmdPaletteState.open.Peek() || a.cmdPaletteState.sheetOpen.Peek()) {
		return true
	}
	if a.quickOpenState != nil && a.quickOpenState.open.Peek() {
		return true
	}
	if a.reflogState != nil && a.reflogState.open.Peek() {
		return true
	}
	if a.reviewInboxState != nil && a.reviewInboxState.open.Peek() {
		return true
	}
	if a.wtOverviewState != nil && a.wtOverviewState.open.Peek() {
		return true
	}
	if a.squashState != nil && a.squashState.open.Peek() {
		return true
	}
	if a.repoSearchState != nil && a.repoSearchState.open.Peek() {
		return true
	}
	if gitLogView != nil && gitLogView.open.Peek() {
		return true
	}
	return false
}

func (a *app) handleRefreshShortcut() {
	if a.hasBlockingModalOpen() {
		return
	}
	if a.annual.open {
		if !a.annual.busy && len(a.annual.paths) > 0 {
			a.loadAnnual(a.annual.year)
		}
		return
	}
	if tab := a.activeTab(); tab != nil && !a.showBoard && !a.isHomeScreen() {
		a.refresh(tab)
	}
}

func (a *app) handleShortcuts() {
	c := ui.Current()
	command := commandModifier()
	if a.menu == nil {
		ui.Shortcut(command, ui.KeyComma, a.openSettings)
		ui.Shortcut(command, ui.KeyO, func() {
			if !a.hasBlockingModalOpen() {
				a.pickRepo()
			}
		})
		ui.Shortcut(command, ui.KeyB, func() {
			if !a.hasBlockingModalOpen() && (!a.isHomeScreen() || a.showBoard || a.annual.open) {
				a.toggleSidebar()
			}
		})
		ui.Shortcut(command, ui.KeyW, func() { a.handleReviewCloseWindowShortcut() })
		ui.Shortcut(command, ui.KeyR, a.handleRefreshShortcut)
		ui.Shortcut(command, ui.KeyEnter, a.handleCommitShortcut)
		ui.Shortcut(command, ui.KeyD, func() {
			if tab := a.shortcutRepo(); tab != nil && !tab.loading && !a.hasBlockingModalOpen() {
				a.openCompareModal(tab)
			}
		})
		ui.Shortcut(command|ui.Shift, ui.KeyE, func() {
			if a.showBoard || a.annual.open || a.hasBlockingModalOpen() {
				return
			}
			a.runCommandByID("toggle-source-view")
		})
		ui.Shortcut(command, ui.KeyP, func() { a.handleFindShortcut(ui.KeyP) })
		ui.Shortcut(command, ui.KeyK, func() { a.handleFindShortcut(ui.KeyK) })
		ui.Shortcut(command|ui.Shift, ui.KeyF, func() {
			if a.showBoard || a.annual.open || a.hasBlockingModalOpen() || c.FocusTakesText() {
				return
			}
			a.runCommandByID("repo-search")
		})
	}
	ui.Shortcut(command, ui.KeyF, func() { a.handleFindShortcut(ui.KeyF) })
	ui.Shortcut(command, ui.KeyS, func() {
		if tab := a.shortcutRepo(); tab != nil && !a.hasBlockingModalOpen() && a.isReviewMode(tab) {
			if cs := a.activeConflictSession(tab); cs != nil {
				a.saveConflictSession(tab, cs, false)
			}
		}
	})
	ui.Shortcut(command, ui.KeyBracketLeft, func() {
		if tab := a.shortcutRepo(); tab != nil && !a.hasBlockingModalOpen() {
			a.reviewGoBack(tab)
		}
	})
	ui.Shortcut(command, ui.KeyBracketRight, func() {
		if tab := a.shortcutRepo(); tab != nil && !a.hasBlockingModalOpen() {
			a.reviewGoForward(tab)
		}
	})
	ui.Shortcut(ui.Ctrl, ui.KeyTab, func() {
		if tab := a.shortcutRepo(); tab != nil && !a.hasBlockingModalOpen() {
			a.reviewSwapRecentFile(tab)
		}
	})
	reviewSingleKeyTab := func() *repoTab {
		tab := a.shortcutRepo()
		if tab == nil || a.hasBlockingModalOpen() || c.FocusTakesText() || !a.isReviewMode(tab) {
			return nil
		}
		return tab
	}
	for key, view := range map[ui.Key]reviewViewKind{ui.Key0: reviewViewConflict, ui.Key1: reviewViewDiff, ui.Key2: reviewViewSource, ui.Key3: reviewViewBlame} {
		k, v := key, view
		ui.Shortcut(0, k, func() {
			if tab := reviewSingleKeyTab(); tab != nil {
				a.reviewSetView(tab, v)
			}
		})
	}
	for key, step := range map[ui.Key]int{ui.KeyN: 1, ui.KeyP: -1} {
		k, st := key, step
		ui.Shortcut(0, k, func() {
			if tab := reviewSingleKeyTab(); tab != nil {
				if cs := a.activeConflictSession(tab); cs != nil {
					cs.stepBlock(st)
				}
			}
		})
	}
	ui.Shortcut(0, ui.KeyH, func() {
		if tab := reviewSingleKeyTab(); tab != nil {
			a.reviewToggleHistoryPane(tab)
		}
	})
	ui.Shortcut(0, ui.KeyV, func() {
		if tab := reviewSingleKeyTab(); tab != nil {
			a.reviewMarkViewedAndNextUnread(tab)
		}
	})
	ui.Shortcut(0, ui.KeyS, func() {
		if tab := reviewSingleKeyTab(); tab != nil {
			a.reviewToggleStageCurrentFile(tab)
		}
	})
	for key, step := range map[ui.Key]int{ui.KeyJ: 1, ui.KeyK: -1} {
		k, st := key, step
		ui.Shortcut(0, k, func() {
			if tab := reviewSingleKeyTab(); tab != nil {
				a.handleReviewJK(tab, st)
			}
		})
	}
	for key, step := range map[ui.Key]int{ui.KeyBracketLeft: -1, ui.KeyBracketRight: 1} {
		k, st := key, step
		ui.Shortcut(0, k, func() {
			tab := a.shortcutRepo()
			if tab == nil || a.hasBlockingModalOpen() || a.annual.open || c.FocusTakesText() {
				return
			}
			if a.isReviewMode(tab) {
				a.stepReviewFile(tab, st)
				return
			}
			if a.hasInspectDiff(tab) {
				a.stepInspectFile(tab, st)
			}
		})
	}
	ui.Shortcut(0, ui.KeyEscape, a.handleEscapeShortcut)
}

func (a *app) isHomeScreen() bool {
	// With no repository open there is nothing to draw over the sidebar:
	// the home screen is what the window shows, whatever was found.
	return a.showHome || a.activeTab() == nil
}

func (a *app) shortcutRepo() *repoTab {
	tab := a.activeTab()
	if tab == nil || tab.unavailable || a.showBoard || a.annual.open || a.isHomeScreen() {
		return nil
	}
	return tab
}

func (a *app) handleFindShortcut(key ui.Key) {
	if a.hasBlockingModalOpen() {
		return
	}
	if key == ui.KeyK {
		a.runCommandByID("command-palette")
		return
	}
	if key == ui.KeyP {
		if a.shortcutRepo() != nil {
			a.runCommandByID("quick-open")
		}
		return
	}
	if a.showBoard {
		if !a.boardModalOpen() {
			a.board.searchInput.Focus()
		}
		return
	}
	if a.annual.open {
		return
	}
	if a.isHomeScreen() {
		if len(a.recent) > 8 || a.recentSearch != "" {
			a.recentSearchInput.Focus()
		}
		return
	}
	tab := a.shortcutRepo()
	if tab == nil {
		return
	}
	if key == ui.KeyF {
		if a.isReviewMode(tab) {
			a.handleReviewFind(tab)
			return
		}
		if tab.sourceMode {
			a.handleSourceFind(tab)
			return
		}
		if a.hasInspectDiff(tab) && (tab.diff != nil || tab.simpleDiff != nil) {
			a.openDiffFind(tab)
			return
		}
	}
	if a.hasInspectDiff(tab) {
		a.exitInspectDiff(tab)
	}
	if tab.query.filePath != "" {
		a.leaveFileHistory(tab)
	}
	tab.searchSuggestOpen = true
	tab.focusSearch = true
	tab.searchInput.Focus()
}

func (a *app) handleEscapeShortcut() {
	if a.hasBlockingModalOpen() {
		return
	}
	if a.sidebarRepoSearchInput.Focused() && a.sidebarRepoSearch != "" {
		a.setSidebarRepoFilter("")
		return
	}
	if a.showBoard {
		if !a.boardModalOpen() {
			if a.board.searchInput.Focused() && a.board.search != "" {
				a.board.search = ""
				a.updateWindowPage()
			} else if a.board.selectedID != "" {
				if a.board.editingNoteID != "" {
					a.board.editingNoteID = ""
					a.board.editingNoteText = ""
					a.updateWindowPage()
				} else {
					a.closeBoardDrawer()
				}
			} else if a.board.search != "" {
				a.board.search = ""
				a.updateWindowPage()
			}
		}
		return
	}
	if a.annual.open {
		if a.annual.month != 0 {
			a.annual.filter(0)
			a.updateWindowPage()
		} else if len(a.tabs) > 0 || len(a.found) > 0 {
			a.leaveAnnual()
		} else {
			a.goHome()
		}
		return
	}
	tab := a.activeTab()
	if a.isHomeScreen() {
		if a.recentSearch != "" {
			a.setRecentFilter("")
		} else if a.showHome && (tab != nil || len(a.found) > 1) {
			a.showHome = false
			a.updateWindowPage()
		}
		return
	}
	if tab == nil || tab.unavailable {
		return
	}
	if a.isReviewMode(tab) {
		a.handleReviewEscape(tab)
		return
	}
	if tab.sourceMode {
		a.handleSourceEscape(tab)
		return
	}
	if tab.searchSuggestOpen {
		tab.searchSuggestOpen = false
		return
	}
	if tab.locateErr != "" {
		tab.locateErr = ""
		return
	}
	if tab.fileFilter != "" {
		tab.setFileFilter("")
		return
	}
	if tab.detailsOpen {
		tab.detailsOpen = false
		return
	}
	if tab.noteEdit != nil {
		tab.noteEdit = nil
		return
	}
	if a.hasInspectDiff(tab) {
		if tab.diff != nil && tab.diff.BarOpen() {
			tab.diff.Run(editor.Cancel)
			return
		}
		if tab.simpleDiff != nil && (tab.simpleDiff.new.Run(editor.Cancel) || tab.simpleDiff.old.Run(editor.Cancel)) {
			return
		}
	}
	if tab.diffMaximized {
		tab.diffMaximized = false
		return
	}
	if tab.diffOpen && tab.comparison == nil {
		a.exitInspectDiff(tab)
		return
	}
	if tab.comparison != nil {
		a.endComparison(tab)
	} else if tab.worktree {
		tab.selected = -1
		tab.selection.Clear()
		a.closeWorktree(tab)
	} else if tab.inspecting != zeroHash {
		tab.selected = -1
		tab.selection.Clear()
		a.closeInspection(tab)
	} else if tab.query.filePath != "" {
		a.leaveFileHistory(tab)
	} else if tab.query.term != "" {
		a.leaveSearch(tab)
	}
}

func (a *app) chromeMetrics() (h, padL, padR float32, empty, sidebarOpen bool, rightPadL, rightW float32) {
	c := ui.Current()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar().Peek()
	h = max(bar.Height, chromeMinHeight)
	padL, padR = bar.Left, bar.Right
	if bar.Left > 0 {
		padL = bar.Left + 8
	} else if padL < chromePad {
		padL = chromePad
	}
	if padR < chromePad {
		padR = chromePad
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	winW := c.Size().Peek().Width
	tab := a.activeTab()
	empty = !a.showBoard && !a.annual.open && (a.showHome || (tab == nil && len(a.found) <= 1))
	if !empty && a.showRepoSidebar() && a.repoSplit <= 0 {
		a.repoSplit = defaultSidebarWidth
	}
	sidebarOpen = !empty && a.repoSidebarVisible(winW, tab) && a.repoSplit > 0
	rightPadL = padL
	if sidebarOpen {
		rightPadL = max(padL, a.repoSplit+10)
	} else if !empty {
		rightPadL = padL + 124
	} else {
		rightPadL = padL + 64
	}
	rightW = winW - rightPadL - padR
	return h, padL, padR, empty, sidebarOpen, rightPadL, rightW
}

func (a *app) unifiedTopToolbar(tab *repoTab) bool {
	if tab == nil || tab.unavailable || tab.sourceMode || tab.query.filePath != "" || a.isReviewMode(tab) {
		return false
	}
	_, _, _, empty, _, _, rightW := a.chromeMetrics()
	return !empty && rightW >= 720
}

func (a *app) chromeBranchButton(tab *repoTab, sidebarOpen, unified bool) {
	c := ui.Current()
	th := c.Theme()
	label := a.dockerTabLabel(tab)
	branchText := displayBranch(tab.branch)
	if tab.branch != "" {
		if sidebarOpen {
			label = branchText
		} else {
			label += " · " + branchText
		}
		if sync := syncBadge(tab.ahead, tab.behind); sync != "" {
			label += " " + sync
		}
	}
	tip := repoLocationTooltip(tab.path)
	if tab.branch != "" {
		tip += "\n" + branchText
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	btn := ui.ButtonBase().Key("topbar-branch").Style(s.Height(28), s.Padding(0, 10), s.Gap(5), s.Radius(8), s.Align(s.Center), s.Cursor(s.CursorPointer), s.MinWidth(0), s.Shrink(1)).Tooltip(tip).Label(label).Style(colorMotion())
	if unified {
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		btn.Style(s.MaxWidth(210))
	} else {
		// TODO(mygo 1.0): .MaxWidthPercent is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		btn.Style(s.MaxWidth(s.Percent(55)))
	}
	defaultBg := s.RGBA(15, 23, 42, 0.035)
	if th.Dark {
		defaultBg = s.RGBA(255, 255, 255, 0.04)
	}
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	btn.Style(s.Background(defaultBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.5)), s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.7))), s.Pressed(s.Background(s.Palette.SurfacePressed), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.75))))
	btn.Children(func() {
		ui.Icon(iconGitBranch).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true), s.MinWidth(0))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !tab.unavailable {
			ui.Icon(iconChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
	})
	if tab.unavailable {
		return
	}
	disabled := tab.loading || a.write.busy || tab.anySyncBusy() || tab.commitBusy
	btn.Menu(func(m *ui.Menu) {
		branches := make([]string, 0, len(tab.refs))
		for name := range localBranchNames(tab.refs) {
			branches = append(branches, name)
		}
		slices.Sort(branches)
		for _, name := range branches {
			branchName := name
			m.Item(branchName).Checked(branchName == tab.branch).Disabled(disabled || branchName == tab.branch).OnClick(func() {
				a.requestCheckoutBranch(tab, branchName)
			})
		}
		if len(branches) > 0 {
			m.Separator()
		}
		m.Item(tr("新建分支…")).Disabled(disabled || tab.head == zeroHash || isDockerRepoPath(tab.path)).OnClick(func() {
			a.openCommitWrite(tab, writeBranch, commit{hash: tab.head})
		})
		if tab.branch != "" && !strings.HasPrefix(tab.branch, "分离头指针") && tab.branch != "尚无提交" {
			m.Item(tr("复制分支名")).OnClick(func() {
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				c.WriteClipboard(tab.branch)
				c.Toast(tr("已复制分支名"))
			})
		}
	})
}

func (a *app) chrome() {
	c := ui.Current()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar().Peek()
	h, padL, padR, empty, sidebarOpen, rightPadL, rightW := a.chromeMetrics()
	tab := a.activeTab()
	unified := a.unifiedTopToolbar(tab)
	// TODO(mygo 1.0): .Height(h) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(h), s.NoShrink(true)).DragWindow().Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if sidebarOpen {
			// TODO(mygo 1.0): .Left(a.repoSplit - 1) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Position(s.Absolute), s.Left(a.repoSplit-1), s.Top(0), s.Bottom(0), s.Width(1), s.Background(s.Palette.Border))
		}
		btnY := (h - 26) / 2
		if runtime.GOOS == "darwin" && bar.Left > 0 && h >= 48 {
			btnY = 13
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if sidebarOpen {
			sidebarW := a.repoSplit - padL - 6
			if sidebarW > 0 {
				// TODO(mygo 1.0): .Left(padL) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Top(btnY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Width(sidebarW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Key("sidebar-chrome-header").
					Style(s.Position(s.Absolute), s.Left(padL), s.Top(btnY), s.Width(sidebarW), s.Height(26), s.Gap(4), s.Align(s.Center)).Children(func() {
					chromeIconButton("toggle-sidebar", "切换侧边栏", iconPanelLeft).
						Tooltip(sidebarToggleTip(sidebarOpen)).OnClick(func() {
						a.toggleSidebar()
					})
					homeBtn := chromeIconButton("sidebar-home-btn", "返回首页", iconHome).
						Tooltip(tr("返回首页（右键查看最近仓库）"))
					if len(a.recent) > 0 {
						homeBtn.ContextMenu(func(m *ui.Menu) {
							for _, rp := range a.recent {
								repoPath := rp
								m.Item(repoTitle(repoPath) + " (" + homePath(repoPath) + ")").OnClick(func() {
									a.openRepo(repoPath)
								})
							}
						})
					}
					homeBtn.OnClick(func() {
						a.goHome()
					})
					ui.Box().Style(s.Grow(1))
					importBtn := chromeIconButton("sidebar-import-btn", "导入仓库", iconFolderPlus).
						Tooltip(tr("导入本地仓库 (⌘O)"))
					if dockerReposSupported() {
						importBtn.ContextMenu(func(m *ui.Menu) {
							m.Item(tr("导入本地仓库…")).OnClick(func() {
								a.pickRepo()
							})
							m.Item(tr("打开容器仓库…")).OnClick(func() {
								a.openDockerRepoDialog()
							})
						})
					}
					importBtn.OnClick(func() {
						a.pickRepo()
					})
					chromeIconButton("open-settings", "设置", iconRingSettings).OnClick(func() {
						a.openSettings()
					})
				})
			}
		} else if !empty && (len(a.found) > 0 || len(a.tabs) > 0) {
			btn := chromeIconButton("toggle-sidebar", "切换侧边栏", iconPanelLeft).
				Style(s.Position(s.Absolute)).Style(s.Left(padL)).Style(s.Top(btnY)).
				Tooltip(sidebarToggleTip(sidebarOpen))
			btn.OnClick(func() {
				a.toggleSidebar()
			})
		}
		if !sidebarOpen {
			x := padL
			if !empty && (len(a.found) > 0 || len(a.tabs) > 0) {
				x += 30
			}
			if a.showBoard && len(a.found) == 0 && len(a.tabs) == 0 {
				chromeIconButton("chrome-home-btn", "返回首页", iconHome).Style(s.Position(s.Absolute)).Style(s.Left(x)).Style(s.Top(btnY)).OnClick(func() {
					a.goHome()
				})
				x += 30
			}
			boardTip := tr("看板")
			if a.showBoard {
				boardTip = tr("返回仓库")
			}
			boardBtn := chromeIconButton("open-board", "看板", iconKanban).
				Style(s.Position(s.Absolute)).Style(s.Left(x)).Style(s.Top(btnY)).Tooltip(boardTip)
			if a.showBoard {
				boardBtn.Style(
					s.Background(s.Palette.Accent.Alpha(0.14)),
					s.Hover(s.Background(s.Palette.Accent.Alpha(0.18))),
					s.Pressed(s.Background(s.Palette.Accent.Alpha(0.22))),
				)
			}
			boardBtn.OnClick(func() {
				if a.showBoard && (len(a.tabs) > 0 || len(a.found) > 0) {
					a.leaveBoard()
				} else if a.showBoard {
					a.goHome()
				} else {
					a.openBoard()
				}
			})
			x += 30
			annualTip := tr("我的编程年轮")
			if a.annual.open {
				annualTip = tr("返回仓库")
			}
			annualBtn := chromeIconButton("open-annual", "我的编程年轮", iconTreeRings).
				Style(s.Position(s.Absolute)).Style(s.Left(x)).Style(s.Top(btnY)).Tooltip(annualTip)
			if a.annual.open {
				wood := woodColor(c.Theme())
				annualBtn.Style(
					s.Background(wood.Alpha(0.14)),
					s.Hover(s.Background(wood.Alpha(0.18))),
					s.Pressed(s.Background(wood.Alpha(0.22))),
				)
			}
			annualBtn.OnClick(func() {
				if a.annual.open && (len(a.tabs) > 0 || len(a.found) > 0) {
					a.leaveAnnual()
				} else if a.annual.open {
					a.goHome()
				} else {
					a.openAnnual()
				}
			})
			x += 30
			chromeIconButton("open-settings", "设置", iconRingSettings).Style(s.Position(s.Absolute)).Style(s.Left(x)).Style(s.Top(btnY)).OnClick(func() {
				a.openSettings()
			})
		}
		if empty {
			return
		}
		if a.showBoard {
			a.boardChromeToolbar(padR, rightPadL, rightW)
			return
		}
		if a.annual.open {
			a.annualChromeToolbar(padR, rightPadL, rightW)
			return
		}
		if tab == nil {
			return
		}
		if a.isReviewMode(tab) {
			a.reviewChromeToolbar(tab, padR, rightPadL, rightW, sidebarOpen)
			return
		}
		// TODO(mygo 1.0): .Padding(padR) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, padR, 0, rightPadL), s.Gap(6), s.Align(s.Center)).Children(func() {
			a.chromeBranchButton(tab, sidebarOpen, unified)
			a.chromeWorkspaceModeSwitch(tab)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if unified {
				a.historyScopeControls(tab)
				var searchMax float32
				if rightW > 1100 {
					searchMax = 560
				}
				a.historySearchControls(tab, searchMax)
				if searchMax > 0 && tab.query.term == "" {
					ui.Box().Style(s.Grow(1), s.MinWidth(8))
				}
				chromeIconButton("compare", "比较", iconGitCompare).
					Disabled(tab.loading).OnClick(func() {
					a.openCompareModal(tab)
				})
			} else {
				if tab.sourceMode {
					a.sourceRevSelector(tab)
				}
				ui.Box().Style(s.Grow(1), s.MinWidth(8))
			}
			container := isDockerRepoPath(tab.path)
			remoteBusy := tab.remoteBusy()
			remoteDisabled := container || tab.unavailable || tab.loading || a.write.busy || tab.commitBusy || remoteBusy
			pullButtonDisabled := container || tab.unavailable || tab.loading || (!tab.manualFetchBusy && (a.write.busy || tab.commitBusy || remoteBusy))
			pullTip := tr("拉取或获取远程更新")
			pushTip := tr("推送当前分支")
			if container {
				pullTip = tr("容器仓库暂不支持远程同步")
				pushTip = tr("容器仓库暂不支持远程同步")
			}
			// 拉取会改本地代码，藏在菜单里点两下不亏；推送最常用，一颗按钮一步到位（再一次确认）。
			chromeSyncButton("topbar-pull", "拉取或获取远程更新", pullTip, iconDownload, tab.behind, pullButtonDisabled).
				Menu(func(m *ui.Menu) {
					// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
					if tab.manualFetchBusy {
						m.Item(tr("取消获取远程")).OnClick(func() {
							a.cancelManualFetch(tab)
						})
					} else {
						m.Item(tr("获取远程更新")).Disabled(remoteDisabled).
							Tooltip(tr("git fetch --all：更新远程分支信息，不修改本地代码")).
							OnClick(func() { a.quickFetch(tab) })
					}
					pullLabel := tr("拉取到当前分支")
					if tab.behind > 0 {
						pullLabel += fmt.Sprintf(tr("（落后 %d 个提交）"), tab.behind)
					}
					m.Item(pullLabel).Disabled(remoteDisabled).
						Tooltip(tr("git pull：获取并整合远程更新，会修改本地代码")).OnClick(func() {
						a.quickPull(tab)
					})
					m.Separator()
					m.Item(tr("获取选项…")).Disabled(remoteDisabled).OnClick(func() {
						a.openFetch(tab)
					})
				})
			chromeSyncButton("topbar-push", "推送当前分支", pushTip, iconUpload, tab.ahead, remoteDisabled).OnClick(func() {
				a.requestPush(tab)
			})
		})
	})
}

func chromeSyncButton(key, name, tip string, icon *ui.SVG, count int, disabled bool) ui.Element {
	if count > 0 && !disabled {
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		b := ui.ButtonBase().Key(key).Label(tr(name)).Tooltip(tip).
			Style(s.Height(28), s.Padding(0, 8), s.Gap(4), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer)).Style(colorMotion())
		b.Style(s.Background(s.Palette.Accent.Alpha(0.12)),
			s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.38)),
			s.Hover(s.Background(s.Palette.Accent.Alpha(0.18))),
			s.Pressed(s.Background(s.Palette.Accent.Alpha(0.22))),
		)
		b.Children(func() {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
			ui.Textf("%d", count).Style(s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(s.Palette.
				Accent), s.SingleLine(true), s.NoShrink(true))
		})
		return b
	}
	return chromeIconButton(key, name, icon).Tooltip(tip).Disabled(disabled)
}

func (a *app) globalAlertBanner(tab *repoTab) {
	c := ui.Current()
	if a.banner == "" {
		return
	}
	if tab != nil && a.bannerPath != "" && a.bannerPath != tab.path && a.hasTabPath(a.bannerPath) {
		return
	}
	// 横幅也会出现在没有仓库上下文的页面（看板、主页）：那里只报错误不报位置，
	// 用户无法判断说的是哪个仓库。当前标签页就是出事仓库、或消息里已经带了位置时，
	// 同一屏不再重复。
	location := ""
	if a.bannerPath != "" && (tab == nil || tab.path != a.bannerPath) && !strings.Contains(a.banner, repoLocation(a.bannerPath)) {
		location = repoLocation(a.bannerPath)
	}
	t := c.Theme()
	// TODO(mygo 1.0): .Background(s.Palette.Danger.Alpha(0.1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.Palette.Danger.Alpha(0.28)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	ui.Row().Key("global-alert-banner").Style(s.Width(s.Fill), s.Padding(8, 14), s.Gap(10), s.Align(s.Center), s.Background(s.Palette.
		Danger.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(s.Palette.
		Danger.Alpha(0.28)), s.Radius(t.Radius), s.NoShrink(true)).Style(a.enterIn("global-alert-banner")).Children(func() {
		ui.Icon(iconAlertCircle).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Danger), s.NoShrink(true))
		rawBanner := redactGitText(trMessage(a.banner))
		if location != "" {
			rawBanner = rawBanner + "\n" + location
		}
		bannerOut := summarizeGitOutput([]byte(rawBanner), gitLogTextLimit)
		displayText := bannerOut.Text
		if displayText == "" {
			displayText = redactGitText(trMessage(a.banner))
		}
		displayHeadline := displayText
		if location != "" {
			displayHeadline = strings.TrimSuffix(displayText, "\n"+location)
		}
		ui.Column().Key("global-alert-text").Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(displayHeadline).Style(s.FontSize(13), s.TextColor(s.Palette.Danger), s.MinWidth(0))
			if location != "" {
				// TODO(mygo 1.0): .TextColor(s.Palette.Danger.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(location).Style(s.FontSize(12), s.Font(currentMonoFont()), s.TextColor(s.Palette.Danger.Alpha(0.75)), s.SingleLine(true), s.MinWidth(0)).Tooltip(repoLocationTooltip(a.bannerPath))
			}
		})
		a.gitLogBannerButton()
		copyIconButton("banner-copy-err", tr("复制错误信息"), displayText)
		closeIconButton("banner-close", tr("关闭提示")).OnClick(func() { a.setBanner("", "") })
	})
}

func (a *app) recoveredDraftBanner() {
	c := ui.Current()
	if len(a.recoveredDrafts) == 0 {
		return
	}
	index := a.draftRecoveryIndex % len(a.recoveredDrafts)
	draft := a.recoveredDrafts[index]
	subject, _, _ := strings.Cut(strings.TrimSpace(draft.Draft), "\n")
	// TODO(mygo 1.0): .Radius(c.Theme().Radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key("recovered-draft-banner").Style(s.Width(s.Fill), s.Padding(6, 14), s.Gap(10), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(s.Palette.
		Border), s.Radius(c.Theme().Radius), s.NoShrink(true)).Children(func() {
		ui.Text(subject).Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).
			Tooltip(subject + "\n" + repoLocationTooltip(draft.Path))
		ui.Button(tr("复制草稿")).Key("banner-copy-draft").OnClick(func() {
			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			c.WriteClipboard(draft.Draft)
			c.Toast(tr("已复制草稿"))
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(a.recoveredDrafts) > 1 {
			ui.Button(tr("下一份草稿")).Key("next-recovered-draft").OnClick(func() {
				a.draftRecoveryIndex = (index + 1) % len(a.recoveredDrafts)
			})
		}
	})
}

// defaultSidebarWidth 是仓库侧栏的初始宽度，defaultInspectorWidth 是右侧改动文件栏的默认宽度。
const (
	defaultSidebarWidth   float32 = 320
	defaultInspectorWidth float32 = 340
)

func (a *app) defaultFileSplit() float32 {
	if a.repoSplit > 0 {
		return a.repoSplit
	}
	return defaultSidebarWidth
}

func (a *app) inspectBottomPane(tab *repoTab) {
	c := ui.Current()
	if tab == nil {
		return
	}
	ui.Column().Key("inspect-bottom").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		if tab.diffMaximized {
			a.fileDiffPane(tab)
			return
		}
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		winW := c.Size().Peek().Width
		mainW := winW
		if a.repoSidebarVisible(winW, tab) {
			split := a.repoSplit
			if split <= 0 {
				split = defaultSidebarWidth
			}
			mainW -= split
		}
		rightW := a.inspectFilesPaneWidth(tab, mainW)
		leftW := float32(600)
		if mainW > 0 {
			leftW = max(float32(280), mainW-rightW)
		}
		left := ui.NewSignal(leftW)
		// TODO(mygo 1.0): ui.Split takes a signal in 1.0, not a pointer: keep leftW in a *ui.Signal and pass it
		// TODO(mygo 1.0): SplitReset is a split's .Reset in 1.0, called before Style
		ui.Split(left, func() {
			a.fileDiffPane(tab)
		}, func() {
			a.inspectFilesPane(tab)
		}).Reset(max(float32(280), mainW-defaultInspectorWidth)).
			Key(fmt.Sprintf("inspect-h-split-%d", tab.id)).Style(s.Grow(1), s.MinHeight(0))
		ui.Watch(left.Get, func(value, previous float32) {
			if mainW > 0 && value != previous && value != leftW {
				maxRight := max(float32(240), mainW-280)
				next := max(float32(240), min(mainW-value, maxRight))
				tab.inspectSplit = next
				a.inspectorWidth = next
				a.queueSession()
			}
		})
	})
}

// Assets holds embedded static assets passed from the main entry package.
type Assets struct {
	UpdateIcon []byte
}

func Run(assets Assets) {
	updateIcon = assets.UpdateIcon
	if handleCLIArgs(os.Args[1:]) {
		return
	}
	// 保证单实例运行：若已有正在运行的实例，将命令行参数与工作目录转发并立即退出
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	startLogging()
	// 更新插件必须在 App.Run 之前注册；启动 10 秒后它自己查一次，请求不占主线程。
	useUpdater()
	a := newApp()

	// 监听后续实例发送的命令行唤醒（如终端中输入 xylring .）
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		a.post(func() {
			if a.win != nil {
				a.win.Focus()
			}
			mygo.App.Focus()
			paths := normalizePaths(args, workingDir)
			for _, p := range paths {
				a.openPath(p)
			}
		})
	})

	// 监听系统级文件/目录打开事件（如 macOS open -a Xylring <path> 或访达拖拽）
	mygo.App.OnOpenFile(func(path string) {
		a.post(func() {
			if a.win != nil {
				a.win.Focus()
			}
			mygo.App.Focus()
			if path != "" {
				a.openPath(path)
			}
		})
	})

	mygo.App.WhenReady(func() {
		a.configureLanguages()
		a.syncNativeTheme()
		a.installMenu()
		a.watchUpdates()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:          "Xylring",
			Width:          1200,
			Height:         800,
			MinWidth:       860,
			MinHeight:      560,
			StateKey:       "main",
			TitleBarStyle:  mygo.TitleBarHiddenInset,
			TitleBarHeight: chromeMinHeight,
			Content:        ui.View(a.view),
		})
		configureWindowRendering(a.win)
		paths := normalizePaths(os.Args[1:], "")
		a.restoreSessionWithRepos(len(paths) == 0)
		if err := a.restoreBoardDrafts(); err != nil {
			a.setBanner(err.Error(), "")
		}
		// 先把 Git 探明白，缺 Git 时首页直接说清楚原因。
		a.checkGit(false)
		for _, path := range paths {
			a.openPath(path)
		}
		a.startAutoRefresh()
		a.win.OnFocus(a.focusRepo)
		a.win.OnClose(a.closeGuardHook)
		a.win.OnClosed(func() {
			a.closing.Store(true)
			a.commitBoardDrafts()
			a.flushSessionOnClose()
			a.closed = true
			a.annual.close()
			a.stopModelSync()
			if a.scanCancel != nil {
				a.scanCancel()
			}
			if a.restoreCancel != nil {
				a.restoreCancel()
			}
			if a.recentWrites != nil {
				close(a.recentWrites)
				a.recentWrites = nil
			}
			if a.summaryCancel != nil {
				a.summaryCancel()
			}
			if a.watchCancel != nil {
				a.watchCancel()
			}
			for _, tab := range a.tabs {
				tab.closed = true
				tab.stopFSWatcher()
				tab.cancel()
			}
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	a.closing.Store(true)
	a.flushSessionOnClose()
	if a.recentWrites != nil {
		close(a.recentWrites)
		a.recentWrites = nil
	}
	if a.sessionDone != nil {
		<-a.sessionDone
	}
	if a.recentDone != nil {
		<-a.recentDone
	}
	a.finishBoardWrites()
	waitDockerNamesSave()
	log.Print("stopped")
	crashlog.MarkClean()
}

func commandModifier() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Cmd
	}
	return ui.Ctrl
}
