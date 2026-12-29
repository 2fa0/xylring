package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/editor"
)

func TestSelectNextReviewWorktreeFilePriority(t *testing.T) {
	stagedA := fileChange{path: "a.go", status: "M", side: sideStaged}
	stagedB := fileChange{path: "b.go", status: "M", side: sideStaged}
	unstagedA := fileChange{path: "a.go", status: "M", side: sideUnstaged}
	unstagedC := fileChange{path: "c.go", status: "M", side: sideUnstaged}

	prev := []fileChange{stagedA, stagedB, unstagedA, unstagedC}

	// 1. Original key still present.
	if got := selectNextReviewWorktreeFile(prev, prev, stagedA.rowKey()); got != 0 {
		t.Fatalf("priority 1 (original key): got %d, want 0", got)
	}
	// 2. Next item in the same group.
	nextAfterUnstageA := []fileChange{stagedB, unstagedA, unstagedC}
	if got := selectNextReviewWorktreeFile(prev, nextAfterUnstageA, stagedA.rowKey()); got != 0 {
		t.Fatalf("priority 2 (next in same group): got %d (%+v), want 0 (stagedB)", got, nextAfterUnstageA[got])
	}
	// 3. Previous item in the same group (when last item in group disappears).
	nextAfterUnstageB := []fileChange{stagedA, unstagedA, unstagedC}
	if got := selectNextReviewWorktreeFile(prev, nextAfterUnstageB, stagedB.rowKey()); got != 0 {
		t.Fatalf("priority 3 (prev in same group): got %d, want 0 (stagedA)", got)
	}
	// 4. Same path in the other group (when entire group emptied).
	onlyUnstaged := []fileChange{unstagedC, unstagedA}
	if got := selectNextReviewWorktreeFile(prev, onlyUnstaged, stagedA.rowKey()); got != 1 {
		t.Fatalf("priority 4 (same path other group): got %d, want 1 (unstagedA)", got)
	}
	// 5. First item in other non-empty group.
	onlyUnstagedC := []fileChange{unstagedC}
	if got := selectNextReviewWorktreeFile(prev, onlyUnstagedC, stagedB.rowKey()); got != 0 {
		t.Fatalf("priority 5 (first in other group): got %d, want 0 (unstagedC)", got)
	}
	// 6. All cleared -> -1 (return to timeline).
	if got := selectNextReviewWorktreeFile(prev, nil, stagedA.rowKey()); got != -1 {
		t.Fatalf("priority 6 (all cleared): got %d, want -1", got)
	}
}

func TestReviewWriteGuardAndStaleStampRejection(t *testing.T) {
	a := newApp()
	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.head = reviewTestHash(1)
	fc := fileChange{path: "main.go", status: "M", side: sideUnstaged, indexVersion: "v1"}
	tab.compareFiles = []fileChange{fc}
	tab.worktreeFiles = []fileChange{fc}
	a.tabs = []*repoTab{tab}
	a.active = 0

	a.openReviewFromInspectFile(tab, 0)
	if !a.canWriteInReview(tab) {
		t.Fatalf("expected writable worktree review")
	}

	stamp := captureReviewWriteStamp(tab, fc)
	if !a.verifyReviewWriteStamp(tab, stamp) {
		t.Fatalf("matching stamp should verify")
	}

	// Mutate indexVersion (external edit) -> stale stamp must be rejected.
	tab.compareFiles[0].indexVersion = "v2"
	if a.verifyReviewWriteStamp(tab, stamp) {
		t.Fatalf("stale indexVersion must be rejected")
	}

	// Dual compare disables writes.
	tab.nav.enterDualCompare(
		reviewVersionRef{kind: "commit", hash: reviewTestHash(1), path: "main.go"},
		reviewVersionRef{kind: "commit", hash: reviewTestHash(2), path: "main.go"},
		reviewReadingPos{},
	)
	if a.canWriteInReview(tab) {
		t.Fatalf("dual compare must disable workspace writes")
	}

	// Clearing all worktree files exits Review back to Timeline.
	tab.nav.goBack(nil)
	a.applyWorktree(tab, nil)
	if a.isReviewMode(tab) {
		t.Fatalf("clearing all worktree files must exit Review to Timeline")
	}
}

func TestReviewExternalRefreshIsolatesBEditAndProtectsActiveSelection(t *testing.T) {
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()

	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = fetcher.Fetch
	a.reviewPrefetchDisabled = true

	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.head = reviewTestHash(1)
	prev := []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged, indexVersion: "idxA", worktreeVersion: "wtA1"},
		{path: "b.go", status: "M", side: sideUnstaged, indexVersion: "idxB", worktreeVersion: "wtB1"},
	}
	tab.compareFiles = append([]fileChange(nil), prev...)
	tab.worktreeFiles = append([]fileChange(nil), prev...)
	a.tabs = []*repoTab{tab}
	a.active = 0

	// Open B first to populate cache, then return to A.
	a.openReviewFromInspectFile(tab, 1)
	reqB := fetcher.WaitNext(t)
	reqB.Complete("oldB\n", "newB1\n")
	loop.WaitAndDrain(t)

	a.openReviewFromInspectFile(tab, 0)
	reqA := fetcher.WaitNext(t)
	reqA.Complete("oldA\n", "newA1\n")
	loop.WaitAndDrain(t)

	diffA := tab.reader.diff
	verA := tab.reader.contentVer
	fetchesBeforeBEdit := fetcher.CallCount()

	// 1) External edit touches ONLY B: A's editor & contentVer stay untouched, B is evicted from cache.
	nextBEdit := []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged, indexVersion: "idxA", worktreeVersion: "wtA1"},
		{path: "b.go", status: "M", side: sideUnstaged, indexVersion: "idxB", worktreeVersion: "wtB2"},
	}
	tab.compareFiles = append([]fileChange(nil), nextBEdit...)
	a.syncReviewWorktreeAfterRefresh(tab, prev, nextBEdit)
	if tab.reader.diff != diffA || tab.reader.contentVer != verA || fetcher.CallCount() != fetchesBeforeBEdit {
		t.Fatalf("B-only edit must not reload A: sameDiff=%v ver=%d->%d fetches=%d->%d",
			tab.reader.diff == diffA, verA, tab.reader.contentVer, fetchesBeforeBEdit, fetcher.CallCount())
	}
	if !a.canWriteInReview(tab) {
		t.Fatalf("B-only edit must keep A writable")
	}

	// Switching to B must miss cache and refetch fresh B.
	a.openReviewFromInspectFile(tab, 1)
	reqB2 := fetcher.WaitNext(t)
	reqB2.Complete("oldB\n", "newB2\n")
	loop.WaitAndDrain(t)
	if fetcher.CallCount() != fetchesBeforeBEdit+1 {
		t.Fatalf("edited B should have been evicted from cache and refetched")
	}

	// Switch back to A (still cached -> sync hit), create an active selection, then edit A externally.
	a.openReviewFromInspectFile(tab, 0)
	if tab.reader.diff == nil {
		t.Fatalf("expected A cached")
	}
	tab.reader.diff.SetSelectedLines(editor.DiffLineRange{Side: editor.DiffNew, Start: 0, End: 1}, true)
	nextAEdit := []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged, indexVersion: "idxA", worktreeVersion: "wtA2"},
		{path: "b.go", status: "M", side: sideUnstaged, indexVersion: "idxB", worktreeVersion: "wtB2"},
	}
	tab.compareFiles = append([]fileChange(nil), nextAEdit...)
	a.syncReviewWorktreeAfterRefresh(tab, nextBEdit, nextAEdit)
	if !tab.reader.staleSelectionLocked {
		t.Fatalf("editing A while user holds selection must lock stale read-only view")
	}
	if a.canWriteInReview(tab) {
		t.Fatalf("stale selection view must block workspace writes until reloaded")
	}

	// Snapshot isolation: fixed compare must not be dismissed when worktree clears.
	tab.nav.enterDualCompare(
		reviewVersionRef{kind: "commit", hash: reviewTestHash(1), path: "a.go"},
		reviewVersionRef{kind: "commit", hash: reviewTestHash(2), path: "a.go"},
		reviewReadingPos{},
	)
	a.syncReviewWorktreeAfterRefresh(tab, nextAEdit, nil)
	if !a.isReviewMode(tab) {
		t.Fatalf("clearing worktree must not dismiss an active dual-version compare")
	}
}

func TestReviewReadInvalidation17Of20DualGroupAndMtimeOnly(t *testing.T) {
	dir := buildReviewBenchmarkRepo(t)
	ctx := context.Background()
	rawBefore, err := worktreeStatus(ctx, dir)
	if err != nil {
		t.Fatalf("worktreeStatus before: %v", err)
	}
	head, _ := resolveCommit(ctx, dir, "HEAD")
	rowsBefore := expandWorktreeRows(rawBefore)

	loop := newTestMainLoop()
	a := newApp()
	a.dispatch = loop.Dispatch
	tab := newTab(1, dir)
	tab.loaded = true
	tab.worktree = true
	tab.head = head
	tab.reviewCtx = "worktree"
	tab.worktreeFiles = rawBefore
	tab.compareFiles = rowsBefore
	a.tabs = []*repoTab{tab}
	a.active = 0

	// Stamp and mark all 20 text files + both staged/unstaged rows of dual.go as read.
	for _, row := range rowsBefore {
		src, err := readFileDiffSource(ctx, dir, hashHex(head), "", row, true)
		if err != nil {
			t.Fatalf("readFileDiffSource %s: %v", row.path, err)
		}
		stamp := fileContentStamp(src)
		tab.applyFileStamp(row.rowKey(), stamp)
		tab.toggleFileReviewed(row.rowKey())
	}

	// 1) Edit 3 of the 20 text files on disk (status stays M).
	for _, i := range []int{2, 7, 15} {
		name := fmt.Sprintf("file_%02d.go", i)
		content := fmt.Sprintf("package demo\n\nfunc File%02d() int {\n\treturn %d\n}\n", i, i+999)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 2) Mtime-only touch on file_01.go (identical content, newer mtime).
	future := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(filepath.Join(dir, "file_01.go"), future, future); err != nil {
		t.Fatal(err)
	}
	// 3) Edit dual.go in worktree only (unstaged changes, staged index untouched).
	if err := os.WriteFile(filepath.Join(dir, "dual.go"), []byte("package demo\n\nconst Dual = 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rawAfter, err := worktreeStatus(ctx, dir)
	if err != nil {
		t.Fatalf("worktreeStatus after: %v", err)
	}
	a.reverifyReviewedWorktreeChanges(tab, rawBefore, rawAfter)
	loop.WaitAndDrain(t)

	// Verify 17/20 text files remain viewed, and specifically files 2, 7, 15 became unread.
	viewedText := 0
	for i := 1; i <= 20; i++ {
		key := fileChange{path: fmt.Sprintf("file_%02d.go", i), side: sideUnstaged}.rowKey()
		v := tab.fileViewed(key)
		if v {
			viewedText++
		}
		wantUnread := i == 2 || i == 7 || i == 15
		if wantUnread && v {
			t.Fatalf("edited file_%02d.go must be invalidated to unread", i)
		}
		if !wantUnread && !v {
			t.Fatalf("unchanged/mtime-only file_%02d.go must stay read", i)
		}
	}
	if viewedText != 17 {
		t.Fatalf("expected 17/20 text files viewed after 3 external edits, got %d/20", viewedText)
	}

	// Verify dual-group independence: dual.go unstaged is unread, dual.go staged stays read.
	dualStagedKey := fileChange{path: "dual.go", side: sideStaged}.rowKey()
	dualUnstagedKey := fileChange{path: "dual.go", side: sideUnstaged}.rowKey()
	if !tab.fileViewed(dualStagedKey) {
		t.Fatalf("dual.go staged row must stay read when only worktree changed")
	}
	if tab.fileViewed(dualUnstagedKey) {
		t.Fatalf("dual.go unstaged row must become unread after worktree edit")
	}

	// Verify source isolation and restoration when switching away to a commit and back to worktree.
	emptyList := func(context.Context, string) ([]fileChange, error) { return nil, nil }
	tab.worktree = false
	a.startDiff(tab, hashN(1), hashN(2), emptyList)
	defer tab.cancel()
	if tab.fileViewed(dualStagedKey) {
		t.Fatalf("commit context must be isolated from worktree read state")
	}
	tab.worktree = true
	a.startDiff(tab, head, zeroHash, emptyList)
	if !tab.fileViewed(dualStagedKey) {
		t.Fatalf("returning to worktree context must restore saved worktree read state")
	}
}
