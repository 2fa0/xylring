package app

import (
	"fmt"
	"testing"
)

func testHashByte(b byte) [20]byte {
	var h [20]byte
	for i := range h {
		h[i] = b
	}
	return h
}

func TestReviewNavigationTimelineDrilldownBackForwardAndEsc(t *testing.T) {
	hashA := testHashByte(0xaa)
	hashB := testHashByte(0xbb)
	hashC := testHashByte(0xcc)

	nav := newReviewNavState("/tmp/demo-app")
	rpA := timelineReturnPoint{
		valid:            true,
		query:            historyQuery{term: "cache"},
		selectedHash:     hashA,
		topHash:          hashA,
		scrollY:          240,
		inspectorOpen:    true,
		inspectorFileKey: "src/cache.go",
		focus:            reviewFocusTimeline,
	}
	nav.updateTimeline(rpA, false)

	srcA := reviewSource{kind: reviewSourceCommit, to: hashA}
	file1 := reviewFileTarget{path: "src/a.go", view: reviewViewDiff}
	file2 := reviewFileTarget{path: "src/b.go", view: reviewViewDiff}
	file3 := reviewFileTarget{path: "src/cache.go", view: reviewViewBlame}

	// Enter A on file1, read file2, read file3 (same source -> in-place update).
	nav.pushReview(srcA, file1, reviewReadingPos{line: 10}, &rpA)
	nav.updateReviewInPlace(file2, reviewReadingPos{line: 20}, true)
	nav.updateReviewInPlace(file3, reviewReadingPos{line: 120, pixelOffset: 48}, true)

	// Drill from file3 Blame to commit B.
	srcB := reviewSource{kind: reviewSourceCommit, to: hashB}
	fileB := reviewFileTarget{path: "src/store.go", view: reviewViewDiff}
	nav.pushReview(srcB, fileB, reviewReadingPos{line: 55}, nil)

	// Stack must be: [Timeline(A), Review(A, file3), Review(B, store.go)]
	if len(nav.entries) != 3 || nav.cursor != 2 {
		t.Fatalf("expected stack len=3 cursor=2, got len=%d cursor=%d", len(nav.entries), nav.cursor)
	}
	if nav.entries[1].target.path != "src/cache.go" || nav.entries[2].target.path != "src/store.go" {
		t.Fatalf("unexpected stack targets: %+v", nav.entries)
	}
	// Drilling into B must not overwrite the timeline return point captured at A.
	if nav.entries[2].returnPoint.selectedHash != hashA || nav.entries[2].returnPoint.scrollY != 240 {
		t.Fatalf("expected B return point to stay at A, got %+v", nav.entries[2].returnPoint)
	}

	// Back -> A's cache.go at line 120.
	backEntry, ok := nav.goBack(&reviewReadingPos{line: 60})
	if !ok || backEntry.target.path != "src/cache.go" || backEntry.pos.line != 120 {
		t.Fatalf("expected back to A cache.go:120, got ok=%v entry=%+v", ok, backEntry)
	}

	// Forward -> B's store.go at line 60.
	fwdEntry, ok := nav.goForward(&reviewReadingPos{line: 120})
	if !ok || fwdEntry.target.path != "src/store.go" || fwdEntry.pos.line != 60 {
		t.Fatalf("expected forward to B store.go:60, got ok=%v entry=%+v", ok, fwdEntry)
	}

	// Esc -> restores timeline return point A and appends timeline entry so Back reopens B.
	rp, ok := nav.exitReviewToTimeline()
	if !ok || rp.selectedHash != hashA || rp.scrollY != 240 || rp.query.term != "cache" {
		t.Fatalf("expected Esc to restore A return point, got ok=%v rp=%+v", ok, rp)
	}
	if nav.mode != workspaceModeTimeline || len(nav.entries) != 4 || nav.cursor != 3 {
		t.Fatalf("expected timeline mode len=4 cursor=3, got mode=%d len=%d cursor=%d", nav.mode, len(nav.entries), nav.cursor)
	}
	reopenB, ok := nav.goBack(nil)
	if !ok || reopenB.mode != workspaceModeReview || reopenB.target.path != "src/store.go" {
		t.Fatalf("expected Back after Esc to reopen B, got ok=%v entry=%+v", ok, reopenB)
	}

	// Branching: from A back to timeline, then open C -> forward must be disabled.
	nav2 := newReviewNavState("/tmp/demo-app")
	nav2.updateTimeline(rpA, false)
	nav2.pushReview(srcA, file1, reviewReadingPos{line: 1}, &rpA)
	if _, ok := nav2.goBack(nil); !ok || nav2.mode != workspaceModeTimeline {
		t.Fatalf("expected back to timeline")
	}
	if !nav2.canGoForward() {
		t.Fatalf("expected forward available before opening C")
	}
	srcC := reviewSource{kind: reviewSourceCommit, to: hashC}
	nav2.pushReview(srcC, reviewFileTarget{path: "src/c.go"}, reviewReadingPos{line: 1}, &rpA)
	if nav2.canGoForward() {
		t.Fatalf("expected forward disabled after opening C")
	}
}

func TestReviewNavigationScrollPreservesForwardActiveSwitchTruncates(t *testing.T) {
	hashA := testHashByte(0x11)
	hashB := testHashByte(0x22)
	nav := newReviewNavState("/tmp/demo-app")
	rp := timelineReturnPoint{valid: true, selectedHash: hashA}
	nav.updateTimeline(rp, false)

	srcA := reviewSource{kind: reviewSourceCommit, to: hashA}
	srcB := reviewSource{kind: reviewSourceCommit, to: hashB}
	targetA1 := reviewFileTarget{path: "a.go", view: reviewViewDiff}
	targetA2 := reviewFileTarget{path: "a2.go", view: reviewViewDiff}

	nav.pushReview(srcA, targetA1, reviewReadingPos{line: 10}, &rp)
	nav.pushReview(srcB, reviewFileTarget{path: "b.go", view: reviewViewDiff}, reviewReadingPos{line: 20}, nil)

	// Go back to A. Forward to B is enabled.
	if _, ok := nav.goBack(nil); !ok || !nav.canGoForward() {
		t.Fatalf("expected back to A with forward enabled")
	}

	// Pure scroll (activeChange=false) must NOT truncate forward and must NOT bump contentRev.
	revBefore := nav.contentRev
	nav.updateReviewInPlace(targetA1, reviewReadingPos{line: 42, pixelOffset: 120}, false)
	if !nav.canGoForward() {
		t.Fatalf("scroll must not truncate forward history")
	}
	if nav.contentRev != revBefore {
		t.Fatalf("pure scroll must not bump contentRev (%d -> %d)", revBefore, nav.contentRev)
	}

	// Active file switch after Back MUST truncate forward history.
	nav.updateReviewInPlace(targetA2, reviewReadingPos{line: 5}, true)
	if nav.canGoForward() {
		t.Fatalf("active file switch after Back must truncate forward history")
	}
}

func TestReviewNavigationCapacityLimits(t *testing.T) {
	nav := newReviewNavState("/tmp/demo-app")
	for i := 0; i < 150; i++ {
		h := testHashByte(byte(i % 251))
		h[0] = byte(i)
		src := reviewSource{kind: reviewSourceCommit, to: h}
		tgt := reviewFileTarget{path: fmt.Sprintf("file_%03d.go", i), view: reviewViewDiff}
		nav.pushReview(src, tgt, reviewReadingPos{line: i + 1}, nil)
	}
	if len(nav.entries) != maxReviewNavEntries {
		t.Fatalf("expected nav entries capped at %d, got %d", maxReviewNavEntries, len(nav.entries))
	}
	if nav.cursor != maxReviewNavEntries-1 {
		t.Fatalf("expected cursor at end %d, got %d", maxReviewNavEntries-1, nav.cursor)
	}
	if len(nav.recent) != maxReviewRecentFiles {
		t.Fatalf("expected recent files capped at %d, got %d", maxReviewRecentFiles, len(nav.recent))
	}
	if nav.recent[0].path != "file_149.go" {
		t.Fatalf("expected most recent file first, got %q", nav.recent[0].path)
	}
}

func TestReviewNavigationDualComparePushAndSwap(t *testing.T) {
	hashA := testHashByte(0xa1)
	hashB := testHashByte(0xb2)
	nav := newReviewNavState("/tmp/demo-app")
	src := reviewSource{kind: reviewSourceCommit, to: hashA}
	nav.pushReview(src, reviewFileTarget{path: "cache.go", view: reviewViewSource}, reviewReadingPos{line: 12}, nil)
	beforeLen := len(nav.entries)

	baseRef := reviewVersionRef{kind: "commit", hash: hashB, path: "old/cache.go"}
	targetRef := reviewVersionRef{kind: "commit", hash: hashA, path: "cache.go"}
	nav.enterDualCompare(baseRef, targetRef, reviewReadingPos{line: 1})
	if len(nav.entries) != beforeLen+1 {
		t.Fatalf("entering dual compare should push once, got len %d -> %d", beforeLen, len(nav.entries))
	}
	cur, _ := nav.currentEntry()
	if cur.target.view != reviewViewDiff || !cur.target.compareActive {
		t.Fatalf("dual compare must lock view to diff, got %+v", cur.target)
	}

	// Swapping direction updates in-place without pushing another entry.
	if !nav.swapDualCompare() {
		t.Fatalf("expected swapDualCompare to succeed")
	}
	if len(nav.entries) != beforeLen+1 {
		t.Fatalf("swapping dual compare must not push, got len=%d", len(nav.entries))
	}
	cur, _ = nav.currentEntry()
	if cur.target.compareBase != targetRef || cur.target.compareTarget != baseRef {
		t.Fatalf("expected swapped compare refs, got base=%+v target=%+v", cur.target.compareBase, cur.target.compareTarget)
	}
}

func TestReviewNavigationCtrlTabRecentSwapAndWorktreeIsolation(t *testing.T) {
	// Two worktrees of the same repo have distinct repoTab + reviewNavState instances.
	wt1 := newTab(1, "/tmp/demo-app")
	wt2 := newTab(2, "/tmp/demo-app-wt2")
	if wt1.nav.repoKey == wt2.nav.repoKey {
		t.Fatalf("distinct worktree roots must have distinct repo keys")
	}

	src1 := reviewSource{kind: reviewSourceWorktree}
	t1 := reviewFileTarget{side: sideStaged, path: "a.go", view: reviewViewDiff}
	t2 := reviewFileTarget{side: sideUnstaged, path: "b.go", view: reviewViewSource}

	// With <= 1 file, Ctrl+Tab is a no-op.
	wt1.nav.pushReview(src1, t1, reviewReadingPos{line: 15}, nil)
	if _, ok := wt1.nav.swapRecentFile(nil); ok {
		t.Fatalf("swapRecentFile with 1 file must be a no-op")
	}

	// Open second file with different view and line.
	wt1.nav.updateReviewInPlace(t2, reviewReadingPos{line: 88}, true)
	if len(wt1.nav.recent) != 2 {
		t.Fatalf("expected 2 recent files, got %d", len(wt1.nav.recent))
	}
	if len(wt2.nav.recent) != 0 {
		t.Fatalf("wt2 must remain isolated from wt1 recent files")
	}

	// Ctrl+Tab back to a.go (restores Diff view and line 15).
	swapped, ok := wt1.nav.swapRecentFile(&reviewReadingPos{line: 90})
	if !ok || swapped.path != "a.go" || swapped.target.view != reviewViewDiff {
		t.Fatalf("expected swap to a.go Diff, got ok=%v swapped=%+v", ok, swapped)
	}
	cur, _ := wt1.nav.currentEntry()
	if cur.target.path != "a.go" || cur.pos.line != 15 {
		t.Fatalf("expected restored line 15 on a.go, got %+v", cur)
	}

	// Ctrl+Tab again returns to b.go at updated line 90.
	swapped2, ok := wt1.nav.swapRecentFile(&reviewReadingPos{line: 15})
	if !ok || swapped2.path != "b.go" || swapped2.target.view != reviewViewSource {
		t.Fatalf("expected swap back to b.go Source, got ok=%v swapped=%+v", ok, swapped2)
	}
	cur, _ = wt1.nav.currentEntry()
	if cur.target.path != "b.go" || cur.pos.line != 90 {
		t.Fatalf("expected restored line 90 on b.go, got %+v", cur)
	}
}

func TestReviewDualModeReturnEndToEndWithEscLayersAndFilterPreserved(t *testing.T) {
	hashA := testHashByte(0xa1)
	hashB := testHashByte(0xb2)

	loop := newTestMainLoop()
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	a.lastWinWidth = 800 // narrow so file drawer overlay is active for Esc layer test

	tab := newTab(1, "/tmp/demo-app")
	defer tab.cancel()
	tab.loaded = true
	tab.commits = []commit{
		{hash: hashB, subject: "feat: B"},
		{hash: hashA, subject: "feat: A"},
	}
	tab.query = historyQuery{term: "feat"}
	tab.inspecting = hashA
	tab.compareFiles = []fileChange{
		{path: "one.go", status: "M"},
		{path: "two.go", status: "M"},
		{path: "three.go", status: "M"},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0

	// Timeline selects A -> enter Review -> switch 3 files (must NOT add 3 history entries).
	a.openReviewFromInspectFile(tab, 0)
	a.openReviewFromInspectFile(tab, 1)
	a.openReviewFromInspectFile(tab, 2)
	if len(tab.nav.entries) != 2 {
		t.Fatalf("switching 3 files in same commit must keep 2 nav entries (timeline + review), got %d", len(tab.nav.entries))
	}

	// Drill from Blame into commit B.
	a.openReviewBlame(tab, hashHex(hashB), "deep.go", 42)
	if len(tab.nav.entries) != 3 {
		t.Fatalf("drilling into B should push 3rd entry, got %d", len(tab.nav.entries))
	}

	// Back -> returns to A's 3rd file (three.go).
	if !a.reviewGoBack(tab) {
		t.Fatalf("expected Back to succeed")
	}
	cur, _ := tab.nav.currentEntry()
	if cur.target.path != "three.go" || cur.source.to != hashA {
		t.Fatalf("expected Back to A's three.go, got %+v", cur)
	}

	// Forward -> returns to B's deep.go.
	if !a.reviewGoForward(tab) {
		t.Fatalf("expected Forward to succeed")
	}
	cur, _ = tab.nav.currentEntry()
	if cur.target.path != "deep.go" || cur.source.to != hashB {
		t.Fatalf("expected Forward to B's deep.go, got %+v", cur)
	}

	// Open narrow file drawer overlay -> first Esc closes drawer only, second Esc exits to original Timeline A.
	tab.nav.fileDrawerOpen = true
	if !a.handleReviewEscape(tab) || tab.nav.fileDrawerOpen || !a.isReviewMode(tab) {
		t.Fatalf("first Esc must close file drawer without exiting review")
	}
	if !a.handleReviewEscape(tab) || a.isReviewMode(tab) {
		t.Fatalf("second Esc must exit review to timeline")
	}
	if tab.inspecting != hashA || tab.query.term != "feat" {
		t.Fatalf("Esc must restore original timeline commit A and filter, got hash=%x query=%+v", tab.inspecting[:2], tab.query)
	}
}
