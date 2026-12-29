package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestReviewRejectedNeighborStopsAndTimelineInvalidates(t *testing.T) {
	loop := newTestMainLoop()
	fetch := newDelayedReviewFetcher()
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = fetch.Fetch
	tab := newTab(1, t.TempDir())
	defer tab.cancel()
	tab.loaded, tab.worktree = true, true
	tab.compareFiles = []fileChange{{path: "a.go", side: sideUnstaged, status: "M"}, {path: "b.go", side: sideUnstaged, status: "M"}}
	a.tabs = []*repoTab{tab}
	a.active = 0
	a.openReviewFromInspectFile(tab, 0)
	fetch.WaitNext(t).Complete("old", "first")
	loop.WaitAndDrain(t)
	fetch.WaitNext(t).CompleteError("failed")
	loop.WaitAndDrain(t)
	if tab.reader.prefetchInFlight != nil {
		t.Fatal("failed neighbor retried")
	}
	a.exitReviewMode(tab)
	tab.worktree = false
	raw := fileChange{path: "a.go", workStatus: 'M', worktreeVersion: "first"}
	tab.worktreeFiles = []fileChange{raw}
	key := fileChange{path: "a.go", side: sideUnstaged}.rowKey()
	tab.reviewCtx = "other"
	tab.reviewedByCtx = map[string]map[string]fileReview{"worktree": {key: {viewed: true, stamp: "first"}}}
	raw.worktreeVersion = "next"
	a.applyWorktree(tab, []fileChange{raw})
	if tab.reviewedByCtx["worktree"][key].viewed || len(tab.reader.cache.entries) != 0 {
		t.Fatal("inactive worktree retained old content or progress")
	}
}

func TestReviewSourceAndDiffShareStamp(t *testing.T) {
	dir, git := initTestRepo(t)
	path := filepath.Join(dir, "a.go")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "a.go")
	if err := os.WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	tab := newTab(1, dir)
	defer tab.cancel()
	target := a.buildReviewTargetForChange(tab, reviewSource{kind: reviewSourceWorktree}, fileChange{path: "a.go", status: "M", side: sideUnstaged})
	read := func(view reviewViewKind) string {
		target.view = view
		return a.fetchReviewCacheEntry(context.Background(), dir, target, reviewCacheKey{}, false, 0).stamp
	}
	if stamp := read(reviewViewDiff); stamp == "" || stamp != read(reviewViewSource) {
		t.Fatal("view change invalidated unchanged diff")
	}
}

func TestReviewOverlappingStampChecks(t *testing.T) {
	dir, git := initTestRepo(t)
	ctx := context.Background()
	for _, name := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("base"), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", name)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("edit"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := worktreeStatus(ctx, dir)
	if err != nil || len(raw) != 2 {
		t.Fatalf("status %v %v", raw, err)
	}
	tab := newTab(1, dir)
	defer tab.cancel()
	tab.reviewCtx = "worktree"
	tab.setCompareFiles(expandWorktreeRows(raw))
	updates := make(chan func(), 2)
	a := newApp()
	a.dispatch = func(fn func()) { updates <- fn }
	for _, row := range tab.compareFiles {
		if row.side != sideUnstaged {
			continue
		}
		tab.applyFileStamp(row.rowKey(), fileContentStamp(&fileDiffSource{old: []byte("base"), new: []byte("edit")}))
		tab.toggleFileReviewed(row.rowKey())
	}
	// Force two independent rechecks with identical bytes. Hold both callbacks.
	for i := range raw {
		next := append([]fileChange(nil), raw...)
		next[i].worktreeVersion += "changed"
		a.reverifyReviewedWorktreeChanges(tab, raw, next)
		raw = next
	}
	if n, _ := tab.reviewedCount(); n != 0 {
		t.Fatalf("pending rows counted as viewed: %d", n)
	}
	waitUpdates(t, updates, func() bool { n, _ := tab.reviewedCount(); return n == 2 })
	if n, _ := tab.reviewedCount(); n != 2 {
		t.Fatalf("lost independent recheck: %d", n)
	}
}
