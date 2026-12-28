package app

import (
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
	a := newApp()
	a.reviewModeV2 = true
	a.sidebarHidden = false
	tab := newTab(1, "/tmp/demo-app")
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
	a := newApp()
	a.reviewModeV2 = true
	tab := newTab(1, "/tmp/demo-app")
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
	a.openFileTabAt(tab, 0)
	if !a.isReviewMode(tab) {
		t.Fatalf("expected review mode")
	}
	if len(tab.fileTabs) != 0 {
		t.Fatalf("reviewModeV2 must not create legacy fileTabs, got %d", len(tab.fileTabs))
	}
	if len(tab.nav.entries) != 2 {
		t.Fatalf("expected 2 nav entries (timeline + 1 review), got %d", len(tab.nav.entries))
	}
}

func TestReviewScreenMountsTopBarAndResponsiveLayout(t *testing.T) {
	a := newApp()
	a.reviewModeV2 = true
	tab := newTab(1, "/tmp/demo-app")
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
