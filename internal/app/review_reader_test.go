package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReviewDefaultViewRulesAndDeletedOldSide(t *testing.T) {
	if got := defaultReviewViewForChange(fileChange{path: "a.go", status: "M", side: sideUnstaged}, reviewSourceWorktree); got != reviewViewDiff {
		t.Fatalf("modified worktree file: got %v, want Diff", got)
	}
	if got := defaultReviewViewForChange(fileChange{path: "new.go", status: "A", side: sideStaged}, reviewSourceWorktree); got != reviewViewSource {
		t.Fatalf("added file: got %v, want Source", got)
	}
	if got := defaultReviewViewForChange(fileChange{path: "untracked.txt", status: "?", side: sideUnstaged}, reviewSourceWorktree); got != reviewViewSource {
		t.Fatalf("untracked file: got %v, want Source", got)
	}
	if got := defaultReviewViewForChange(fileChange{path: "gone.go", status: "D"}, reviewSourceCommit); got != reviewViewDiff {
		t.Fatalf("deleted file: got %v, want Diff", got)
	}

	// Deleted file resolves Source/Blame to the old side (baseRev).
	a := newApp()
	tab := newTab(1, "/tmp/demo-app")
	src := reviewSource{kind: reviewSourceCommit, from: reviewTestHash(1), to: reviewTestHash(2)}
	target := a.buildReviewTargetForChange(tab, src, fileChange{path: "gone.go", oldPath: "gone.go", status: "D"})
	ver := resolveReviewSourceVersion(target)
	if ver.kind != "commit" || ver.hash != reviewTestHash(1) || ver.path != "gone.go" {
		t.Fatalf("deleted file source version should point to old side, got %+v", ver)
	}
}

func TestReviewContentCacheLRUEvictionAndIsolation(t *testing.T) {
	cache := newReviewContentCache(2, 1024)
	k1 := reviewCacheKey{repoKey: "/repoA", targetKey: "file:a@c1"}
	k2 := reviewCacheKey{repoKey: "/repoA", targetKey: "file:a@c2"}
	k3 := reviewCacheKey{repoKey: "/repoB", targetKey: "file:a@c1"}

	cache.put(&reviewCacheEntry{key: k1, sourceData: []byte("v1"), sizeBytes: 100})
	cache.put(&reviewCacheEntry{key: k2, sourceData: []byte("v2"), sizeBytes: 100})
	// Touch k1 so k2 becomes LRU.
	if got, ok := cache.get(k1); !ok || string(got.sourceData) != "v1" {
		t.Fatalf("expected k1 hit")
	}
	cache.put(&reviewCacheEntry{key: k3, sourceData: []byte("v3"), sizeBytes: 100})
	if _, ok := cache.get(k2); ok {
		t.Fatalf("expected k2 evicted as LRU")
	}
	if _, ok := cache.get(k1); !ok {
		t.Fatalf("expected k1 retained")
	}
	if _, ok := cache.get(k3); !ok {
		t.Fatalf("expected k3 retained")
	}

	// Repo invalidation does not touch other worktrees.
	cache.invalidateRepo("/repoA")
	if _, ok := cache.get(k1); ok {
		t.Fatalf("expected /repoA entry invalidated")
	}
	if _, ok := cache.get(k3); !ok {
		t.Fatalf("expected /repoB entry preserved")
	}
}

func TestReviewAsyncStaleResponseAndErrorIgnored(t *testing.T) {
	nav := newReviewNavState("/tmp/demo-app")
	reqA1 := nav.beginLoad(1, "A", 1, false, 0)
	reqB := nav.beginLoad(1, "B", 2, false, 0)
	reqA2 := nav.beginLoad(1, "A", 3, false, 0)

	// A -> B -> A: late response or error from first A or B must never match activeLoad.
	if nav.matchesLoad(reqA1) {
		t.Fatalf("first A request must be stale after A->B->A")
	}
	if nav.matchesLoad(reqB) {
		t.Fatalf("B request must be stale after switching back to A")
	}
	if !nav.matchesLoad(reqA2) {
		t.Fatalf("latest A request must match activeLoad")
	}
}

func TestQuickOpenRecentFirstAndDeletedPathNotSubstituted(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "main.go")
	if err := os.WriteFile(existing, []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newApp()
	tab := newTab(1, dir)
	tab.loaded = true
	a.tabs = []*repoTab{tab}
	a.active = 0

	src := reviewSource{kind: reviewSourceWorktree}
	tab.nav.recordRecentFile(src, reviewFileTarget{path: "z_recent.go"}, reviewReadingPos{})
	tab.nav.recordRecentFile(src, reviewFileTarget{path: "main.go"}, reviewReadingPos{})

	matches := quickOpenMatchesForTab(tab, []string{"a.go", "main.go", "z_recent.go"}, "", 10)
	if len(matches) < 3 || matches[0] != "main.go" || matches[1] != "z_recent.go" || matches[2] != "a.go" {
		t.Fatalf("expected recent files first on empty query, got %v", matches)
	}

	// Opening a deleted path must fail cleanly without silently substituting another file.
	if ok := a.openQuickOpenFileInReview(tab, "deleted.go", 1); ok {
		t.Fatalf("opening deleted path must not succeed")
	}
	if a.isReviewMode(tab) {
		t.Fatalf("opening deleted path must not enter review with a substitute file")
	}
	if tab.notice == "" {
		t.Fatalf("expected clear notice for deleted file")
	}

	// Opening an existing file enters Review Source mode at the requested line.
	if ok := a.openQuickOpenFileInReview(tab, "main.go", 2); !ok {
		t.Fatalf("expected existing file to open")
	}
	if !a.isReviewMode(tab) {
		t.Fatalf("expected review mode active")
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.target.view != reviewViewSource || cur.target.path != "main.go" || cur.pos.line != 2 {
		t.Fatalf("unexpected quick open target: %+v", cur)
	}
}

func TestReviewBaselineTargetSwitchAndStaleWriteback(t *testing.T) {
	clock := newFakeReviewClock()
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()

	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewAfterFn = clock.After
	a.reviewFetchFn = fetcher.Fetch

	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.compareFiles = []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged},
		{path: "b.go", status: "M", side: sideUnstaged},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0

	// A -> B -> A where first A returns last (and fails with error).
	a.openReviewFromInspectFile(tab, 0)
	reqA1 := fetcher.WaitNext(t)

	a.openReviewFromInspectFile(tab, 1)
	reqB := fetcher.WaitNext(t)

	a.openReviewFromInspectFile(tab, 0)
	reqA2 := fetcher.WaitNext(t)

	// Complete second A first (the active request).
	reqA2.Complete("oldA\n", "newA\n")
	loop.WaitAndDrain(t)
	if tab.reader.loading {
		t.Fatalf("expected active A2 load to finish")
	}
	if tab.reader.errText != "" {
		t.Fatalf("unexpected error after A2 completion: %q", tab.reader.errText)
	}
	if tab.reader.diff == nil {
		t.Fatalf("expected diff state materialized for A2")
	}
	verAfterA2 := tab.reader.contentVer

	// Late B and late A1 (with error) must be ignored.
	reqB.Complete("oldB\n", "newB\n")
	loop.WaitAndDrain(t)
	reqA1.CompleteError("late stale error")
	loop.WaitAndDrain(t)

	if tab.reader.errText != "" {
		t.Fatalf("stale A1 error overwrote active reader: %q", tab.reader.errText)
	}
	if tab.reader.contentVer != verAfterA2 {
		t.Fatalf("stale responses mutated contentVer: got %d, want %d", tab.reader.contentVer, verAfterA2)
	}
}

func TestReviewBenchmarkRepoFixture(t *testing.T) {
	dir := buildReviewBenchmarkRepo(t)
	rawFiles, err := worktreeStatus(t.Context(), dir)
	if err != nil {
		t.Fatalf("worktreeStatus failed: %v", err)
	}
	files := expandWorktreeRows(rawFiles)
	var textCount, stagedDual, unstagedDual int
	var hasImage, hasDeleted, hasLarge bool
	for _, fc := range files {
		switch {
		case fc.path == "assets/logo.png":
			hasImage = true
		case fc.path == "obsolete.go" && fc.status == "D":
			hasDeleted = true
		case fc.path == "large_data.txt":
			hasLarge = true
		case fc.path == "dual.go" && fc.side == sideStaged:
			stagedDual++
		case fc.path == "dual.go" && fc.side == sideUnstaged:
			unstagedDual++
		case filepath.Ext(fc.path) == ".go":
			textCount++
		}
	}
	if textCount != 20 || !hasImage || !hasDeleted || !hasLarge || stagedDual != 1 || unstagedDual != 1 {
		t.Fatalf("fixture mismatch: text=%d img=%v del=%v large=%v dual=(%d,%d)",
			textCount, hasImage, hasDeleted, hasLarge, stagedDual, unstagedDual)
	}
}
