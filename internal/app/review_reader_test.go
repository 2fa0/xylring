package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/editor"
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

	loop := newTestMainLoop()
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	tab := newTab(1, dir)
	defer tab.cancel()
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
	fetcher.ignoreCancel = true
	loop := newTestMainLoop()

	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewAfterFn = clock.After
	a.reviewFetchFn = fetcher.Fetch
	a.reviewPrefetchDisabled = true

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

func TestReviewDelayedLoadingIndicatorAndCancellation(t *testing.T) {
	clock := newFakeReviewClock()
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()

	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewAfterFn = clock.After
	a.reviewFetchFn = fetcher.Fetch
	a.reviewPrefetchDisabled = true

	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.compareFiles = []fileChange{
		{path: "fast.go", status: "M", side: sideUnstaged},
		{path: "slow.go", status: "M", side: sideUnstaged},
		{path: "err.go", status: "M", side: sideUnstaged},
		{path: "close.go", status: "M", side: sideUnstaged},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0

	// 1) 30ms fast load: showLoading stays false.
	a.openReviewFromInspectFile(tab, 0)
	reqFast := fetcher.WaitNext(t)
	clock.Advance(30 * time.Millisecond)
	if tab.reader.showLoading {
		t.Fatalf("30ms load must not show loading indicator")
	}
	reqFast.Complete("old\n", "new\n")
	loop.WaitAndDrain(t)
	clock.Advance(200 * time.Millisecond)
	if tab.reader.showLoading || tab.reader.loading || tab.reader.diff == nil {
		t.Fatalf("fast load completed state wrong: loading=%v show=%v diffNil=%v", tab.reader.loading, tab.reader.showLoading, tab.reader.diff == nil)
	}

	// 2) Switch to slow.go: old content cleared immediately; 119ms -> hidden; 121ms -> shown once.
	a.openReviewFromInspectFile(tab, 1)
	if tab.reader.diff != nil {
		t.Fatalf("switching to uncached slow.go must clear previous diff immediately")
	}
	reqSlow := fetcher.WaitNext(t)
	clock.Advance(119 * time.Millisecond)
	if tab.reader.showLoading {
		t.Fatalf("119ms must still keep loading indicator hidden")
	}
	clock.Advance(2 * time.Millisecond)
	if !tab.reader.showLoading {
		t.Fatalf("121ms must reveal loading indicator")
	}
	reqSlow.Complete("oldSlow\n", "newSlow\n")
	loop.WaitAndDrain(t)
	if tab.reader.showLoading || tab.reader.loading {
		t.Fatalf("slow load completion must clear loading and showLoading")
	}

	// 3) Error before 120ms: cancels timer, shows error, never flips showLoading.
	a.openReviewFromInspectFile(tab, 2)
	reqErr := fetcher.WaitNext(t)
	clock.Advance(50 * time.Millisecond)
	reqErr.CompleteError("read failed")
	loop.WaitAndDrain(t)
	clock.Advance(200 * time.Millisecond)
	if tab.reader.showLoading || tab.reader.errText != "read failed" {
		t.Fatalf("error path wrong: show=%v err=%q", tab.reader.showLoading, tab.reader.errText)
	}

	// 4) Closing tab before 120ms: timer ignored.
	a.openReviewFromInspectFile(tab, 3)
	_ = fetcher.WaitNext(t)
	tab.closed = true
	clock.Advance(200 * time.Millisecond)
	if tab.reader.showLoading {
		t.Fatalf("closed tab must ignore delayed loading timer")
	}
}

func TestReviewCacheHitAcrossRealNavigationAndWorktreeDataRevInvalidation(t *testing.T) {
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()

	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = fetcher.Fetch
	a.reviewPrefetchDisabled = true

	// 1) Fixed commit: A -> B -> A must hit cache (0 extra fetches for second A).
	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = false
	tab.inspecting = reviewTestHash(2)
	tab.diffFrom = reviewTestHash(1)
	tab.compareFiles = []fileChange{
		{path: "a.go", status: "M"},
		{path: "b.go", status: "M"},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0

	a.openReviewFromInspectFile(tab, 0)
	reqA := fetcher.WaitNext(t)
	reqA.Complete("oldA\n", "newA\n")
	loop.WaitAndDrain(t)

	a.openReviewFromInspectFile(tab, 1)
	reqB := fetcher.WaitNext(t)
	reqB.Complete("oldB\n", "newB\n")
	loop.WaitAndDrain(t)

	fetchesBefore := fetcher.CallCount()
	a.openReviewFromInspectFile(tab, 0)
	if fetcher.CallCount() != fetchesBefore {
		t.Fatalf("fixed commit A->B->A should hit cache without refetch: before=%d after=%d", fetchesBefore, fetcher.CallCount())
	}
	if tab.reader.loading || tab.reader.diff == nil {
		t.Fatalf("cache hit must apply synchronously: loading=%v diffNil=%v", tab.reader.loading, tab.reader.diff == nil)
	}

	// 2) Live worktree: A -> B -> A hits cache while dataRev unchanged; bumping dataRev misses cache.
	wt := newTab(2, "/tmp/demo-wt")
	wt.loaded = true
	wt.worktree = true
	wt.compareFiles = []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged},
		{path: "b.go", status: "M", side: sideUnstaged},
	}
	a.tabs = []*repoTab{wt}
	a.active = 0

	a.openReviewFromInspectFile(wt, 0)
	reqWtA := fetcher.WaitNext(t)
	reqWtA.Complete("oldA\n", "newA1\n")
	loop.WaitAndDrain(t)

	a.openReviewFromInspectFile(wt, 1)
	reqWtB := fetcher.WaitNext(t)
	reqWtB.Complete("oldB\n", "newB1\n")
	loop.WaitAndDrain(t)

	beforeReturn := fetcher.CallCount()
	a.openReviewFromInspectFile(wt, 0)
	if fetcher.CallCount() != beforeReturn {
		t.Fatalf("unchanged worktree A->B->A should hit cache: before=%d after=%d", beforeReturn, fetcher.CallCount())
	}

	// External worktree edit bumps dataRev -> re-opening A must refetch.
	wt.nav.bumpDataRev()
	a.loadReviewTarget(wt)
	reqWtA2 := fetcher.WaitNext(t)
	reqWtA2.Complete("oldA\n", "newA2\n")
	loop.WaitAndDrain(t)
	if fetcher.CallCount() != beforeReturn+1 {
		t.Fatalf("worktree dataRev bump must miss cache and refetch")
	}
}

func TestReviewAdjacentPrefetchDirectionReuseAndIsolation(t *testing.T) {
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()

	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewFetchFn = fetcher.Fetch
	a.reviewPrefetchDisabled = false

	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	tab.worktree = true
	tab.compareFiles = []fileChange{
		{path: "a.go", status: "M", side: sideUnstaged},
		{path: "b.go", status: "M", side: sideUnstaged},
		{path: "logo.png", status: "M", side: sideUnstaged},
		{path: "c.go", status: "M", side: sideUnstaged},
		{path: "d.go", status: "M", side: sideUnstaged},
	}
	a.tabs = []*repoTab{tab}
	a.active = 0

	// Open a.go (idx 0): foreground fetches a.go, then background prefetches b.go (idx 1).
	a.openReviewFromInspectFile(tab, 0)
	reqA := fetcher.WaitNext(t)
	reqA.Complete("oldA\n", "newA\n")
	loop.WaitAndDrain(t)

	// Prefetch for b.go starts automatically in background.
	pfB := fetcher.WaitNext(t)
	if pfB.target.path != "b.go" {
		t.Fatalf("expected directional prefetch for b.go, got %s", pfB.target.path)
	}
	pfB.Complete("oldB\n", "newB\n")
	loop.WaitAndDrain(t)

	// Prefetch must not touch read state or recent list.
	if tab.fileViewed(tab.compareFiles[1].rowKey()) {
		t.Fatalf("prefetch must never mark file as viewed")
	}
	if len(tab.nav.recent) != 1 || tab.nav.recent[0].path != "a.go" {
		t.Fatalf("prefetch must not mutate recent list, got %+v", tab.nav.recent)
	}

	// Step forward (+1) to b.go: synchronous prefetch hit!
	a.stepReviewList(tab, 1)
	if tab.reader.loading {
		t.Fatalf("stepping to prefetched b.go should hit cache synchronously")
	}
	if tab.reader.ensureCache().metrics.hits < 1 {
		t.Fatalf("expected prefetch hit recorded, got %+v", tab.reader.ensureCache().metrics)
	}

	// Jump to c.go (idx 3) and test in-flight prefetch reuse for d.go (idx 4).
	a.openReviewFromInspectFile(tab, 3)
	reqC := fetcher.WaitNext(t)
	if reqC.target.path != "c.go" {
		t.Fatalf("expected fetch for c.go, got %s", reqC.target.path)
	}
	reqC.Complete("oldC\n", "newC\n")
	// c.go 的取数可能是上一步方向 prefetch 已经发出的那一个，前台复用它，完成回调要
	// 等 prefetch 协程醒来之后才回到主循环，所以按加载状态等，而不是只 drain 一次。
	waitReviewLoadSettled(t, tab, loop)

	pfD := fetcher.WaitNext(t)
	if pfD.target.path != "d.go" {
		t.Fatalf("expected prefetch for d.go, got %s", pfD.target.path)
	}
	// Step to d.go while pfD is still in-flight -> must reuse in-flight fetch without issuing another fetch!
	fetchesBeforeD := fetcher.CallCount()
	a.stepReviewList(tab, 1)
	if fetcher.CallCount() != fetchesBeforeD {
		t.Fatalf("foreground should reuse in-flight prefetch for d.go instead of issuing duplicate fetch (before=%d after=%d)", fetchesBeforeD, fetcher.CallCount())
	}
	pfD.Complete("oldD\n", "newD\n")
	waitReviewLoadSettled(t, tab, loop)
	if tab.reader.loading || tab.reader.diff == nil {
		t.Fatalf("reused in-flight prefetch should populate d.go")
	}
	if tab.reader.ensureCache().metrics.reusedInFlight < 1 {
		t.Fatalf("expected reusedInFlight >= 1, got %+v", tab.reader.ensureCache().metrics)
	}
}

func TestReviewPrefetchToggleMetricsComparison(t *testing.T) {
	runScenario := func(prefetchEnabled bool, pattern []int) (fgWaits int, totalFetches int, m reviewPrefetchMetrics) {
		fetcher := newDelayedReviewFetcher()
		loop := newTestMainLoop()

		a := newApp()
		a.dispatch = loop.Dispatch
		a.reviewFetchFn = fetcher.Fetch
		a.reviewPrefetchDisabled = !prefetchEnabled

		tab := newTab(1, "/tmp/demo-app")
		tab.loaded = true
		tab.worktree = true
		tab.reader.cache = newReviewContentCache(8, 1<<20)
		tab.compareFiles = make([]fileChange, 12)
		for i := range tab.compareFiles {
			tab.compareFiles[i] = fileChange{
				path:   filepath.Join("pkg", "f"+string(rune('a'+i))+".go"),
				status: "M",
				side:   sideUnstaged,
			}
		}
		a.tabs = []*repoTab{tab}
		a.active = 0

		drainFetches := func() {
			for {
				select {
				case req := <-fetcher.arrived:
					req.Complete("old\n", "new\n")
					loop.WaitAndDrain(t)
				case <-time.After(15 * time.Millisecond):
					return
				}
			}
		}

		for _, idx := range pattern {
			prevSel := tab.fileSel
			if idx > prevSel {
				tab.reader.lastStepDir = 1
			} else if idx < prevSel {
				tab.reader.lastStepDir = -1
			}
			a.openReviewFromInspectFile(tab, idx)
			if tab.reader.loading {
				fgWaits++
			}
			drainFetches()
		}
		return fgWaits, fetcher.CallCount(), tab.reader.ensureCache().metrics
	}

	seq := []int{0, 1, 2, 3, 4, 5, 6, 7}
	offWaits, _, _ := runScenario(false, seq)
	onWaits, _, onSeqMetrics := runScenario(true, seq)
	if onWaits >= offWaits {
		t.Fatalf("sequential browse with prefetch ON should reduce foreground waits: off=%d on=%d metrics=%+v", offWaits, onWaits, onSeqMetrics)
	}
	if onSeqMetrics.hits == 0 || onSeqMetrics.peakBytes == 0 {
		t.Fatalf("expected prefetch hits and peakBytes tracked on sequential browse: %+v", onSeqMetrics)
	}

	backAndForth := []int{0, 1, 0, 1, 0, 1}
	bfOff, _, _ := runScenario(false, backAndForth)
	bfOn, _, _ := runScenario(true, backAndForth)
	if bfOff > 2 || bfOn > 2 {
		t.Fatalf("back-and-forth should stay cached after first 2 files: off=%d on=%d", bfOff, bfOn)
	}

	randomJump := []int{0, 9, 2, 11, 4, 8, 1, 10, 6}
	_, _, randMetrics := runScenario(true, randomJump)
	if randMetrics.peakBytes == 0 {
		t.Fatalf("expected peakBytes > 0 on random jump: %+v", randMetrics)
	}
	t.Logf("E1 prefetch comparison: seq waits off=%d on=%d (hits=%d peak=%dB) | random evictedUnused=%dB peak=%dB",
		offWaits, onWaits, onSeqMetrics.hits, onSeqMetrics.peakBytes, randMetrics.evictedUnusedBytes, randMetrics.peakBytes)
}

func TestReviewCrossViewLineMappingAndHighlightFadeOut(t *testing.T) {
	// 1) Pure hunk mapping across insertions, deletions, replacements, and empty files.
	hunks := []editor.DiffHunk{
		{OldStart: 2, OldEnd: 2, NewStart: 2, NewEnd: 5},     // 3 lines inserted at line 3
		{OldStart: 6, OldEnd: 9, NewStart: 9, NewEnd: 9},     // 3 lines deleted at old lines 7..9
		{OldStart: 12, OldEnd: 14, NewStart: 12, NewEnd: 15}, // 2->3 replacement
	}
	// Context before insertion stays identical.
	if got, del := mapDiffLineAcrossHunks(hunks, true, 2, 20, 21); got != 2 || del {
		t.Fatalf("context before hunk: got (%d,%v), want (2,false)", got, del)
	}
	// Context after 3-line insertion shifts +3.
	if got, del := mapDiffLineAcrossHunks(hunks, true, 5, 20, 21); got != 8 || del {
		t.Fatalf("context after +3 insertion: got (%d,%v), want (8,false)", got, del)
	}
	// Pure deleted line (old line 8, 0-based 7) maps to nearest context on new side and flags deleted=true.
	if got, del := mapDiffLineAcrossHunks(hunks, true, 8, 20, 21); got != 10 || !del {
		t.Fatalf("pure deleted line: got (%d,%v), want (10,true)", got, del)
	}
	// Context after insertion (+3) and deletion (-3) cancels out (offset=0).
	if got, del := mapDiffLineAcrossHunks(hunks, true, 11, 20, 21); got != 11 || del {
		t.Fatalf("context after +3/-3: got (%d,%v), want (11,false)", got, del)
	}
	// Empty destination returns 0 cleanly without panic.
	if got, del := mapDiffLineAcrossHunks(hunks, true, 3, 5, 0); got != 0 || !del {
		t.Fatalf("empty destination: got (%d,%v), want (0,true)", got, del)
	}

	// 2) Active view switch Diff -> Source maps line, highlights for 800ms, and clears on expiry or file switch.
	clock := newFakeReviewClock()
	fetcher := newDelayedReviewFetcher()
	loop := newTestMainLoop()

	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewAfterFn = clock.After
	a.reviewFetchFn = fetcher.Fetch
	a.reviewPrefetchDisabled = true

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
	reqDiff := fetcher.WaitNext(t)
	reqDiff.Complete("l1\nl2\nl3\nl4\nl5\n", "l1\ninsA\ninsB\nl2\nl3\nl4\nl5\n")
	loop.WaitAndDrain(t)

	// Select old line 4 ("l4", 0-based 3) -> maps to new line 6 in Source.
	tab.reader.diff.SetSelectedLines(editor.DiffLineRange{Side: editor.DiffOld, Start: 3, End: 3}, true)
	a.reviewSetView(tab, reviewViewSource)
	reqSrc := fetcher.WaitNext(t)
	reqSrc.Complete("l1\nl2\nl3\nl4\nl5\n", "l1\ninsA\ninsB\nl2\nl3\nl4\nl5\n")
	loop.WaitAndDrain(t)

	if tab.reader.lastLine != 6 {
		t.Fatalf("expected mapped line 6 in Source, got %d", tab.reader.lastLine)
	}
	if tab.reader.highlightLine != 6 {
		t.Fatalf("expected 800ms highlight active on line 6, got %d", tab.reader.highlightLine)
	}
	clock.Advance(799 * time.Millisecond)
	if tab.reader.highlightLine != 6 {
		t.Fatalf("highlight should remain active at 799ms")
	}
	clock.Advance(2 * time.Millisecond)
	if tab.reader.highlightLine != 0 {
		t.Fatalf("highlight should clear after 800ms, got %d", tab.reader.highlightLine)
	}

	// Switching file before 800ms cancels highlight immediately.
	a.reviewSetView(tab, reviewViewDiff)
	if tab.reader.highlightLine == 0 {
		t.Fatalf("expected highlight active after switching back to Diff (cache hit)")
	}
	a.openReviewFromInspectFile(tab, 1)
	if tab.reader.highlightLine != 0 {
		t.Fatalf("switching file must cancel active highlight immediately")
	}
}
