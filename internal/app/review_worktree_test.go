package app

import "testing"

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
	a.reviewModeV2 = true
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
