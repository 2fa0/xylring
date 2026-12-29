package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestReviewEscapeConsumesOneLayerAtATime(t *testing.T) {
	a := newApp()
	loop := newTestMainLoop()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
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
	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	a.tabs = []*repoTab{tab}
	a.active = 0

	// First Cmd+W requests closing window, does NOT close repo tab.
	a.closeTabKeyRepeat = false
	a.handleReviewCloseWindowShortcut()
	if a.windowCloseRequested != 1 {
		t.Fatalf("expected windowCloseRequested=1, got %d", a.windowCloseRequested)
	}
	if len(a.tabs) != 1 {
		t.Fatalf("Cmd+W must not close repo tab, got %d tabs", len(a.tabs))
	}

	// Key repeat Cmd+W is ignored so holding Cmd+W never closes multiple windows.
	a.closeTabKeyRepeat = true
	a.handleReviewCloseWindowShortcut()
	if a.windowCloseRequested != 1 {
		t.Fatalf("key repeat Cmd+W must be ignored, got windowCloseRequested=%d", a.windowCloseRequested)
	}
}

func TestReviewJKStepsFilesAndHistory(t *testing.T) {
	a := newApp()
	loop := newTestMainLoop()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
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

func TestReviewSingleKeyViewsHistoryAndBrackets(t *testing.T) {
	a := newApp()
	loop := newTestMainLoop()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	a.reviewFetchFn = func(_ context.Context, _ string, target reviewFileTarget, key reviewCacheKey, _ bool, _ int) *reviewCacheEntry {
		return &reviewCacheEntry{
			key:        key,
			fileKey:    target.fileIdentityKey(),
			oldData:    []byte("line1\n"),
			newData:    []byte("line1\nline2\n"),
			sourceData: []byte("line1\nline2\n"),
			stamp:      "stamp-" + target.path,
		}
	}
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
	loop.WaitAndDrain(t)

	// 2 -> Source, 3 -> Blame, 1 -> Diff
	a.reviewSetView(tab, reviewViewSource)
	loop.WaitAndDrain(t)
	cur, _ := tab.nav.currentEntry()
	if cur.target.view != reviewViewSource {
		t.Fatalf("key 2 should switch to Source, got %v", cur.target.view)
	}
	a.reviewSetView(tab, reviewViewBlame)
	loop.WaitAndDrain(t)
	cur, _ = tab.nav.currentEntry()
	if cur.target.view != reviewViewBlame {
		t.Fatalf("key 3 should switch to Blame, got %v", cur.target.view)
	}
	a.reviewSetView(tab, reviewViewDiff)
	cur, _ = tab.nav.currentEntry()
	if cur.target.view != reviewViewDiff {
		t.Fatalf("key 1 should switch to Diff, got %v", cur.target.view)
	}

	// h toggles files <-> history
	if !a.reviewToggleHistoryPane(tab) {
		t.Fatalf("h should open history pane")
	}
	cur, _ = tab.nav.currentEntry()
	if cur.target.leftPane != reviewLeftHistory {
		t.Fatalf("expected reviewLeftHistory, got %v", cur.target.leftPane)
	}

	// [ / ] strictly step file list even while history pane is open, stopping at bounds.
	if a.stepReviewFile(tab, -1) {
		t.Fatalf("[ at index 0 should stop at lower bound")
	}
	if !a.stepReviewFile(tab, 1) || tab.fileSel != 1 {
		t.Fatalf("] should step file list to 1 even in history pane, got %d", tab.fileSel)
	}
	loop.WaitAndDrain(t)
	if !a.stepReviewFile(tab, 1) || tab.fileSel != 2 {
		t.Fatalf("] should step file list to 2, got %d", tab.fileSel)
	}
	loop.WaitAndDrain(t)
	if a.stepReviewFile(tab, 1) {
		t.Fatalf("] at last index should stop at upper bound")
	}

	// h again closes history back to files
	if !a.reviewToggleHistoryPane(tab) {
		t.Fatalf("h should close history pane")
	}
	cur, _ = tab.nav.currentEntry()
	if cur.target.leftPane != reviewLeftFiles {
		t.Fatalf("expected reviewLeftFiles after second h, got %v", cur.target.leftPane)
	}
	loop.Drain()
}

func TestReviewMarkViewedAndNextUnreadAndUnreadFilter(t *testing.T) {
	a := newApp()
	a.reviewPrefetchDisabled = true
	loop := newTestMainLoop()
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = func(_ context.Context, _ string, target reviewFileTarget, key reviewCacheKey, _ bool, _ int) *reviewCacheEntry {
		return &reviewCacheEntry{
			key:        key,
			fileKey:    target.fileIdentityKey(),
			oldData:    []byte("a\n"),
			newData:    []byte("b\n"),
			sourceData: []byte("b\n"),
			stamp:      "stamp-" + target.path,
		}
	}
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
	loop.WaitAndDrain(t)

	// Guard: loading / error / staleSelectionLocked block 'v'.
	tab.reader.loading = true
	if a.reviewMarkViewedAndNextUnread(tab) {
		t.Fatalf("v must be disabled while loading")
	}
	tab.reader.loading = false
	tab.reader.errText = "boom"
	if a.reviewMarkViewedAndNextUnread(tab) {
		t.Fatalf("v must be disabled on error")
	}
	tab.reader.errText = ""
	tab.reader.staleSelectionLocked = true
	if a.reviewMarkViewedAndNextUnread(tab) {
		t.Fatalf("v must be disabled on staleSelectionLocked")
	}
	tab.reader.staleSelectionLocked = false

	// Enable unread-only filter BEFORE pressing v on file 0:
	// order must be captured before marking viewed so it jumps to file 1 (not skipping it).
	a.toggleFileUnreadFilter(tab)
	if !tab.fileUnreadOnly {
		t.Fatalf("expected fileUnreadOnly=true")
	}
	if !a.reviewMarkViewedAndNextUnread(tab) {
		t.Fatalf("v should succeed on loaded file 0")
	}
	loop.WaitAndDrain(t)
	if !tab.fileViewed(tab.compareFiles[0].rowKey()) {
		t.Fatalf("file 0 should be marked viewed")
	}
	if tab.fileSel != 1 {
		t.Fatalf("v under unread filter should jump to neighbor file 1, got %d", tab.fileSel)
	}

	// Mark file 1 viewed -> jumps to file 2.
	if !a.reviewMarkViewedAndNextUnread(tab) || tab.fileSel != 2 {
		t.Fatalf("v on file 1 should jump to file 2, got %d", tab.fileSel)
	}
	loop.WaitAndDrain(t)

	// Mark file 2 viewed -> all files reviewed, unread list becomes empty, stops cleanly.
	if !a.reviewMarkViewedAndNextUnread(tab) {
		t.Fatalf("v on last unread file should still mark it viewed")
	}
	if viewed, total := tab.reviewedCount(); viewed != 3 || total != 3 {
		t.Fatalf("expected 3/3 reviewed, got %d/%d", viewed, total)
	}
	if got := len(tab.filteredFileIndices()); got != 0 {
		t.Fatalf("expected 0 visible files under unread filter when all read, got %d", got)
	}

	// Disabling unread filter restores original saved file (file 0).
	a.toggleFileUnreadFilter(tab)
	if tab.fileUnreadOnly {
		t.Fatalf("expected fileUnreadOnly=false")
	}
	if tab.fileSel != 0 {
		t.Fatalf("disabling unread filter should restore saved file 0, got %d", tab.fileSel)
	}

	// Wrap-around test: unmark file 0 and file 2, open file 2, press v -> wraps to file 0.
	tab.toggleFileReviewed(tab.compareFiles[0].rowKey())
	tab.toggleFileReviewed(tab.compareFiles[2].rowKey())
	a.openReviewFromInspectFile(tab, 2)
	if !a.reviewMarkViewedAndNextUnread(tab) || tab.fileSel != 0 {
		t.Fatalf("v at end should wrap once to unread file 0, got %d", tab.fileSel)
	}
}

func TestReviewStageShortcutGuards(t *testing.T) {
	a := newApp()
	a.reviewPrefetchDisabled = true
	loop := newTestMainLoop()
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = func(_ context.Context, _ string, target reviewFileTarget, key reviewCacheKey, _ bool, _ int) *reviewCacheEntry {
		return &reviewCacheEntry{
			key:     key,
			fileKey: target.fileIdentityKey(),
			oldData: []byte("a\n"),
			newData: []byte("b\n"),
			stamp:   "stamp-" + target.path,
		}
	}
	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.compareFiles = []fileChange{
		{path: "conflict.go", status: "U", extra: "冲突", side: sideUnstaged, indexVersion: "v1"},
		{path: "a.go", status: "M", side: sideUnstaged, indexVersion: "v1"},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0

	// Conflict file: 's' must be blocked.
	a.openReviewFromInspectFile(tab, 0)
	loop.WaitAndDrain(t)
	if a.reviewToggleStageCurrentFile(tab) {
		t.Fatalf("s must be disabled on conflicted file")
	}

	// Key repeat: 's' must be blocked.
	a.openReviewFromInspectFile(tab, 1)
	loop.WaitAndDrain(t)
	a.stageKeyRepeat = true
	if a.reviewToggleStageCurrentFile(tab) {
		t.Fatalf("s must be disabled on key repeat")
	}
	a.stageKeyRepeat = false

	// In-flight stage or pullBusy: 's' must be blocked.
	tab.stageInFlightKey = tab.compareFiles[1].rowKey()
	if a.reviewToggleStageCurrentFile(tab) {
		t.Fatalf("s must be disabled while stageInFlightKey is set")
	}
	tab.stageInFlightKey = ""
	tab.pullBusy = true
	if a.reviewToggleStageCurrentFile(tab) {
		t.Fatalf("s must be disabled while pullBusy is true")
	}
	tab.pullBusy = false
}

func TestReviewJKFocusAwareAndTextInputGuard(t *testing.T) {
	a := newApp()
	a.reviewPrefetchDisabled = true
	loop := newTestMainLoop()
	a.dispatch = loop.Dispatch
	multiHunkOld := "a1\na2\na3\na4\na5\na6\na7\na8\na9\na10\na11\na12\na13\na14\na15\n"
	multiHunkNew := "a1-mod\na2\na3\na4\na5\na6\na7\na8\na9\na10\na11\na12\na13\na14\na15-mod\n"
	a.reviewFetchFn = func(_ context.Context, _ string, target reviewFileTarget, key reviewCacheKey, _ bool, _ int) *reviewCacheEntry {
		return &reviewCacheEntry{
			key:        key,
			fileKey:    target.fileIdentityKey(),
			oldData:    []byte(multiHunkOld),
			newData:    []byte(multiHunkNew),
			sourceData: []byte(multiHunkNew),
			stamp:      "stamp-" + target.path,
		}
	}

	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.compareFiles = []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged},
		{path: "b.go", status: "M", side: sideUnstaged},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0
	a.openReviewFromInspectFile(tab, 0)
	loop.WaitAndDrain(t)

	var ctx *ui.Context
	tester := ui.NewTester(func() {
		ctx = ui.Current()
		a.reviewScreen(tab)
	}, 1280, 800)
	defer retireTester(tester)
	tester.Frame()

	// Focus reader pane in Diff view: j/k moves between hunks instead of stepping files,
	// and read-only diff does NOT report FocusTakesText()=true.
	var zero ui.Element
	if tab.reader.readerPaneEl == zero {
		t.Fatalf("expected readerPaneEl ref to be bound")
	}
	tab.reader.readerPaneEl.Focus()
	tester.Frame()
	if !tab.reader.readerPaneEl.FocusWithin() {
		t.Fatalf("expected readerPaneEl.FocusWithin() after focusing reader pane")
	}
	if ctx != nil && ctx.FocusTakesText() {
		t.Fatalf("read-only diff view must NOT report FocusTakesText()=true")
	}
	if !a.handleReviewJK(tab, 1) {
		t.Fatalf("j in focused Diff view should consume hunk navigation")
	}
	if tab.fileSel != 0 {
		t.Fatalf("j in focused Diff view must NOT step file, got fileSel=%d", tab.fileSel)
	}

	// Switch to Source view with reader focused: handleReviewJK returns false and does not step file.
	a.reviewSetView(tab, reviewViewSource)
	loop.WaitAndDrain(t)
	tester.Frame()
	tab.reader.readerPaneEl.Focus()
	tester.Frame()
	if a.handleReviewJK(tab, 1) {
		t.Fatalf("j in focused Source view should return false")
	}
	if tab.fileSel != 0 {
		t.Fatalf("j in focused Source view must NOT step file, got fileSel=%d", tab.fileSel)
	}

	// Focus file list: j steps file.
	if tab.fileList.view != nil {
		tab.fileList.view.Focus()
		tester.Frame()
		if !a.handleReviewJK(tab, 1) || tab.fileSel != 1 {
			t.Fatalf("j with file list focused should step to file 1, got %d", tab.fileSel)
		}
	}
}

func TestReviewShortcutsSyncWithAppCommands(t *testing.T) {
	a := newApp()
	want := map[string]string{
		"review-view-diff":        "1",
		"review-view-source":      "2",
		"review-view-blame":       "3",
		"review-toggle-history":   "H",
		"review-prev-file":        "[",
		"review-next-file":        "]",
		"review-next-item":        "J",
		"review-prev-item":        "K",
		"review-mark-viewed-next": "V",
		"review-toggle-stage":     "S",
	}
	got := map[string]string{}
	for _, cmd := range a.appCommands() {
		got[cmd.id] = cmd.shortcut
	}
	for id, shortcut := range want {
		if got[id] != shortcut {
			t.Fatalf("command %q expected shortcut %q, got %q", id, shortcut, got[id])
		}
	}
}
