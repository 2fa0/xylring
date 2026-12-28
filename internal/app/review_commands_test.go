package app

import "testing"

func TestReviewEscapeConsumesOneLayerAtATime(t *testing.T) {
	a := newApp()
	a.reviewModeV2 = true
	a.lastWinWidth = 800 // narrow screen so drawers are overlays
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
	// Open overlay file drawer + dual compare.
	tab.nav.fileDrawerOpen = true
	tab.nav.enterDualCompare(
		reviewVersionRef{kind: "commit", hash: reviewTestHash(1), path: "a.go"},
		reviewVersionRef{kind: "worktree", path: "a.go"},
		reviewReadingPos{},
	)

	// Esc 1: closes overlay file drawer only.
	a.handleEscapeShortcut()
	if tab.nav.fileDrawerOpen {
		t.Fatalf("Esc 1 should close file drawer")
	}
	cur, _ := tab.nav.currentEntry()
	if !cur.target.compareActive || !a.isReviewMode(tab) {
		t.Fatalf("Esc 1 must not exit compare or review")
	}

	// Esc 2: exits dual compare only.
	a.handleEscapeShortcut()
	cur, _ = tab.nav.currentEntry()
	if cur.target.compareActive || !a.isReviewMode(tab) {
		t.Fatalf("Esc 2 should exit dual compare while staying in review")
	}

	// Esc 3: exits review to timeline.
	a.handleEscapeShortcut()
	if a.isReviewMode(tab) {
		t.Fatalf("Esc 3 should exit review to timeline")
	}

	// Esc 4 on timeline: never closes repo!
	a.handleEscapeShortcut()
	if len(a.tabs) != 1 {
		t.Fatalf("Esc on timeline must never close the repo, got %d tabs", len(a.tabs))
	}
}

func TestReviewCmdWRequestsWindowCloseAndIgnoresRepeat(t *testing.T) {
	a := newApp()
	a.reviewModeV2 = true
	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	a.tabs = []*repoTab{tab}
	a.active = 0

	// First Cmd+W requests closing window, does NOT close repo tab.
	a.closeTabKeyRepeat = false
	a.handleCloseTabShortcut()
	if a.windowCloseRequested != 1 {
		t.Fatalf("expected windowCloseRequested=1, got %d", a.windowCloseRequested)
	}
	if len(a.tabs) != 1 {
		t.Fatalf("Cmd+W must not close repo tab, got %d tabs", len(a.tabs))
	}

	// Key repeat Cmd+W is ignored so holding Cmd+W never closes multiple windows.
	a.closeTabKeyRepeat = true
	a.handleCloseTabShortcut()
	if a.windowCloseRequested != 1 {
		t.Fatalf("key repeat Cmd+W must be ignored, got windowCloseRequested=%d", a.windowCloseRequested)
	}
}

func TestReviewJKStepsFilesAndHistory(t *testing.T) {
	a := newApp()
	a.reviewModeV2 = true
	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.compareFiles = []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged},
		{path: "b.go", status: "M", side: sideUnstaged},
		{path: "c.go", status: "M", side: sideUnstaged},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0

	a.openReviewFromInspectFile(tab, 0)
	if !a.stepReviewList(tab, 1) || tab.fileSel != 1 {
		t.Fatalf("j should step to file 1, got %d", tab.fileSel)
	}
	if !a.stepReviewList(tab, -1) || tab.fileSel != 0 {
		t.Fatalf("k should step back to file 0, got %d", tab.fileSel)
	}

	// Switch to history mode and step history items.
	a.reviewSetLeftPane(tab, reviewLeftHistory)
	tab.history.items = []reviewHistoryItem{
		{key: "worktree", kind: "worktree", path: "a.go"},
		{key: "commit:1", kind: "commit", hash: reviewTestHash(1), path: "a.go"},
	}
	if !a.stepReviewList(tab, 1) || tab.history.selectedKey != "worktree" {
		t.Fatalf("j in history should select first item, got %q", tab.history.selectedKey)
	}
	if !a.stepReviewList(tab, 1) || tab.history.selectedKey != "commit:1" {
		t.Fatalf("j in history should step to second item, got %q", tab.history.selectedKey)
	}
}
