package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func reviewTestHash(b byte) [20]byte {
	var h [20]byte
	h[0] = b
	return h
}

func TestComputeReviewLayoutBreakpoints(t *testing.T) {
	t.Run("wide screen defaults to 240px file pane and hidden sidebar", func(t *testing.T) {
		plan := computeReviewLayout(1280, 260, 0, false, false, false, 0)
		if !plan.wide || !plan.filePaneInline || plan.filePaneOverlay {
			t.Fatalf("unexpected wide plan: %+v", plan)
		}
		if plan.filePaneWidth != 240 {
			t.Fatalf("filePaneWidth = %v, want 240", plan.filePaneWidth)
		}
		if plan.sidebarInline || plan.sidebarOverlay {
			t.Fatalf("sidebar should be hidden by default in review: %+v", plan)
		}
		if plan.effectiveDiffLayout != 0 {
			t.Fatalf("effectiveDiffLayout = %d, want 0 (split)", plan.effectiveDiffLayout)
		}
	})

	t.Run("wide screen expanding sidebar keeps inline when code >= 680", func(t *testing.T) {
		plan := computeReviewLayout(1280, 260, 240, false, true, false, 0)
		if !plan.sidebarInline || plan.sidebarOverlay {
			t.Fatalf("expected inline sidebar on 1280px: %+v", plan)
		}
		if plan.codeWidth != 780 {
			t.Fatalf("codeWidth = %v, want 780", plan.codeWidth)
		}
		if plan.effectiveDiffLayout != 0 {
			t.Fatalf("expected split diff when codeWidth=780")
		}
	})

	t.Run("wide screen demotes sidebar to overlay when code < 680", func(t *testing.T) {
		plan := computeReviewLayout(1100, 260, 240, false, true, false, 0)
		if plan.sidebarInline || !plan.sidebarOverlay {
			t.Fatalf("expected sidebar demoted to overlay at 1100px: %+v", plan)
		}
		if plan.codeWidth != 860 {
			t.Fatalf("codeWidth = %v, want 860", plan.codeWidth)
		}
	})

	t.Run("medium screen 960-1099 uses 200px file pane and overlay sidebar", func(t *testing.T) {
		plan := computeReviewLayout(1024, 260, 0, false, true, false, 0)
		if !plan.medium || !plan.filePaneInline || plan.filePaneWidth != 200 {
			t.Fatalf("unexpected medium plan: %+v", plan)
		}
		if plan.sidebarInline || !plan.sidebarOverlay {
			t.Fatalf("sidebar should be overlay on medium width: %+v", plan)
		}
	})

	t.Run("narrow screen <960 uses overlay drawers with mutual exclusion and unified diff fallback", func(t *testing.T) {
		plan := computeReviewLayout(640, 260, 0, false, false, true, 0)
		if !plan.narrow || plan.filePaneInline || !plan.filePaneOverlay {
			t.Fatalf("expected file drawer overlay on narrow width: %+v", plan)
		}
		if plan.effectiveDiffLayout != 1 {
			t.Fatalf("expected temporary unified diff when codeWidth=%v < 680", plan.codeWidth)
		}
		both := computeReviewLayout(640, 260, 0, false, true, true, 0)
		if both.sidebarOverlay && both.filePaneOverlay {
			t.Fatalf("sidebar and file drawers must be mutually exclusive: %+v", both)
		}
	})
}

func TestReviewModeSidebarPreservesGlobalSetting(t *testing.T) {
	loop := newTestMainLoop()
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	a.sidebarHidden = false
	tab := newTab(1, "/tmp/demo-app")
	defer tab.cancel()
	tab.loaded = true
	tab.inspecting = reviewTestHash(1)
	tab.commits = []commit{{hash: reviewTestHash(1), subject: "feat: init"}}
	tab.compareFiles = []fileChange{{path: "main.go", status: "M"}}
	a.tabs = []*repoTab{tab}
	a.active = 0
	a.lastWinWidth = 1280

	if !a.repoSidebarVisible(1280, tab) {
		t.Fatalf("expected sidebar visible in timeline")
	}

	a.openReviewFromInspectFile(tab, 0)
	if !a.isReviewMode(tab) {
		t.Fatalf("expected review mode active")
	}
	if a.sidebarHidden {
		t.Fatalf("entering review must not mutate a.sidebarHidden")
	}
	if a.repoSidebarVisible(1280, tab) {
		t.Fatalf("sidebar should be hidden by default upon entering review")
	}

	a.toggleSidebar()
	if !tab.nav.sidebarDrawerOpen {
		t.Fatalf("expected temporary review sidebar open")
	}
	if a.sidebarHidden {
		t.Fatalf("toggling sidebar in review must not mutate a.sidebarHidden")
	}
	if !a.repoSidebarVisible(1280, tab) {
		t.Fatalf("expected temporary sidebar visible on 1280px")
	}

	a.exitReviewMode(tab)
	if a.isReviewMode(tab) {
		t.Fatalf("expected timeline mode after exit")
	}
	if a.sidebarHidden {
		t.Fatalf("a.sidebarHidden should remain false")
	}
	if !a.repoSidebarVisible(1280, tab) {
		t.Fatalf("expected global sidebar restored on timeline")
	}
}

func TestReviewEntryDedupAndEmptyCommitGuard(t *testing.T) {
	loop := newTestMainLoop()
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	tab := newTab(1, "/tmp/demo-app")
	defer tab.cancel()
	tab.loaded = true
	tab.inspecting = reviewTestHash(1)
	tab.commits = []commit{{hash: reviewTestHash(1), subject: "empty commit"}}
	a.tabs = []*repoTab{tab}
	a.active = 0

	a.openInspectFile(tab, 0)
	if a.isReviewMode(tab) {
		t.Fatalf("empty commit must not enter review mode")
	}

	tab.compareFiles = []fileChange{{path: "README.md", status: "M"}}
	a.openInspectFile(tab, 0)
	a.openInspectFile(tab, 0)
	if !a.isReviewMode(tab) {
		t.Fatalf("expected review mode")
	}
	if len(tab.nav.entries) != 2 {
		t.Fatalf("expected 2 nav entries (timeline + 1 review), got %d", len(tab.nav.entries))
	}
}

func TestReviewScreenMountsTopBarAndResponsiveLayout(t *testing.T) {
	loop := newTestMainLoop()
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	tab := newTab(1, "/tmp/demo-app")
	defer tab.cancel()
	tab.loaded = true
	tab.worktree = true
	tab.commits = []commit{{hash: reviewTestHash(1), subject: "init"}}
	tab.compareFiles = []fileChange{
		{path: "internal/app/review_ui.go", status: "M", side: sideUnstaged},
		{path: "README.md", status: "M", side: sideStaged},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0
	a.openReviewFromInspectFile(tab, 0)

	tester := ui.NewTester(func() { a.reviewScreen(tab) }, 1280, 800)
	defer retireTester(tester)
	tester.Frame()
	if _, ok := tester.Find(tr("后退")); !ok {
		t.Fatalf("expected back button in review top bar")
	}
	if _, ok := tester.Find(tr("前进")); !ok {
		t.Fatalf("expected forward button in review top bar")
	}
	if _, ok := tester.Find(tr("源码")); !ok {
		t.Fatalf("expected Diff/Source/Blame switch in review top bar")
	}
	if _, ok := tester.Find(tr("改动文件")); !ok {
		t.Fatalf("expected left pane mode switch mounted inline on 1280px")
	}
	if _, ok := tester.Find(tr("提交")); ok {
		t.Fatalf("narrow commit button should not appear on 1280px")
	}

	narrowTester := ui.NewTester(func() { a.reviewScreen(tab) }, 800, 700)
	defer retireTester(narrowTester)
	narrowTester.Frame()
	if _, ok := narrowTester.Find(tr("提交")); !ok {
		t.Fatalf("expected narrow commit button on 800px worktree review")
	}
	if _, ok := narrowTester.Find(tr("改动文件")); ok {
		t.Fatalf("file pane should be hidden by default on 800px")
	}
}

func TestReviewBaselineBuildCountsAndFocusObservation(t *testing.T) {
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()
	counters := &reviewBuildMetrics{}
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = fetcher.Fetch
	a.reviewBuildCounters = counters
	a.reviewPrefetchDisabled = true

	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.commits = []commit{{hash: reviewTestHash(1), subject: "init"}}
	tab.compareFiles = make([]fileChange, 20)
	for i := range tab.compareFiles {
		tab.compareFiles[i] = fileChange{
			path:   filepath.Join("pkg", "file_"+string(rune('a'+i))+".go"),
			status: "M",
			side:   sideUnstaged,
		}
	}
	a.tabs = []*repoTab{tab}
	a.active = 0
	a.openReviewFromInspectFile(tab, 10)
	req1 := fetcher.WaitNext(t)

	tester := ui.NewTester(func() { a.mountWorkspace() }, 1280, 800)
	defer retireTester(tester)
	tester.Frame()
	if counters.workspace == 0 || counters.topBar == 0 || counters.leftPane == 0 || counters.reader == 0 {
		t.Fatalf("expected initial build counts > 0, got %+v", *counters)
	}
	req1.Complete("old10\n", "new10\n")
	loop.WaitAndDrain(t)
	tester.Frame()
	if tab.fileSel != 10 {
		t.Fatalf("expected fileSel=10, got %d", tab.fileSel)
	}
}

func TestReviewNarrowRedrawScopePreservesFocusAndScroll(t *testing.T) {
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()
	counters := &reviewBuildMetrics{}
	a := newApp()
	a.fileView = 0
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = fetcher.Fetch
	a.reviewBuildCounters = counters
	a.reviewPrefetchDisabled = true
	a.lastWinWidth = 1280

	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.commits = []commit{{hash: reviewTestHash(1), subject: "init"}}
	tab.compareFiles = make([]fileChange, 20)
	for i := range tab.compareFiles {
		tab.compareFiles[i] = fileChange{
			path:   filepath.Join("pkg", "file_"+string(rune('a'+i))+".go"),
			status: "M",
			side:   sideUnstaged,
		}
	}
	a.tabs = []*repoTab{tab}
	a.active = 0
	a.openReviewFromInspectFile(tab, 10)
	reqInit := fetcher.WaitNext(t)

	tester := ui.NewTester(func() { a.mountWorkspace() }, 1280, 600)
	defer retireTester(tester)
	tester.Frame()
	reqInit.Complete("old10\n", "new10\n")
	loop.WaitAndDrain(t)
	tester.Frame()

	if tab.fileList.view == nil || tab.fileListScroll == nil {
		t.Fatalf("expected file list view and scroll state mounted")
	}
	tab.fileList.view.Focus()
	tab.fileListScroll.ScrollTo(0, 120)
	tester.Frame()
	scrollBefore := tab.fileListScroll.Y()
	wsBefore := counters.workspace
	leftBefore := counters.leftPane

	for i := 0; i < 20; i++ {
		idx := (10 + i + 1) % 20
		a.openReviewFromInspectFile(tab, idx)
		if tab.reader.loading {
			req := fetcher.WaitNext(t)
			tester.Frame()
			req.Complete("old\n", "new\n")
			loop.WaitAndDrain(t)
		}
		tester.Frame()
		tab.toggleFileReviewed(tab.compareFiles[idx].rowKey())
		a.updateWindowPage()
		tester.Frame()
	}

	if counters.workspace != wsBefore {
		t.Fatalf("expected 0 outer workspace rebuilds across 20 file switches + async loads, got %d", counters.workspace-wsBefore)
	}
	if counters.leftPane != leftBefore {
		t.Fatalf("expected 0 leftPane rebuilds across 20 file switches, got %d", counters.leftPane-leftBefore)
	}
	if !tab.fileList.view.FocusWithin() {
		t.Fatalf("expected focus to remain within file list after 20 async switches")
	}
	if scrollBefore > 0 && tab.fileListScroll.Y() == 0 {
		t.Fatalf("expected scroll position preserved (was %v, now 0)", scrollBefore)
	}

	selBefore := tab.fileSel
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if tab.fileSel != selBefore+1 {
		t.Fatalf("expected KeyDown to move fileSel from %d to %d, got %d", selBefore, selBefore+1, tab.fileSel)
	}
}

func TestReviewNarrowDrawerDoesNotRebuildWorkspaceAndRestoresFocus(t *testing.T) {
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()
	counters := &reviewBuildMetrics{}
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = fetcher.Fetch
	a.reviewBuildCounters = counters
	a.reviewPrefetchDisabled = true
	a.lastWinWidth = 800

	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.commits = []commit{{hash: reviewTestHash(1), subject: "init"}}
	tab.compareFiles = []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged},
		{path: "b.go", status: "M", side: sideUnstaged},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0
	a.openReviewFromInspectFile(tab, 0)
	req := fetcher.WaitNext(t)

	tester := ui.NewTester(func() { a.mountWorkspace() }, 800, 700)
	defer retireTester(tester)
	tester.Frame()
	req.Complete("old\n", "new\n")
	loop.WaitAndDrain(t)
	tester.Frame()

	wsBefore := counters.workspace
	var zero ui.Element
	if tab.nav.fileToggleBtn == zero {
		t.Fatalf("expected file toggle button ref captured")
	}
	tab.nav.fileToggleBtn.Focus()
	tester.Frame()

	a.reviewToggleFilePane(tab)
	tester.Frame()
	if !tab.nav.fileDrawerOpen {
		t.Fatalf("expected narrow file drawer open")
	}
	if counters.workspace != wsBefore {
		t.Fatalf("opening narrow file drawer must not rebuild workspace (delta=%d)", counters.workspace-wsBefore)
	}

	a.closeReviewFileDrawer(tab)
	tester.Frame()
	if tab.nav.fileDrawerOpen {
		t.Fatalf("expected narrow file drawer closed")
	}
	if counters.workspace != wsBefore {
		t.Fatalf("closing narrow file drawer must not rebuild workspace (delta=%d)", counters.workspace-wsBefore)
	}
	if !tab.nav.fileToggleBtn.Focused() {
		t.Fatalf("expected focus restored to file toggle button after closing narrow drawer")
	}
}
