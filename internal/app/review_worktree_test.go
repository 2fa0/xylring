package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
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
	loop := newTestMainLoop()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	tab := newTab(1, "/tmp/demo-app")
	defer tab.cancel()
	tab.loaded = true
	tab.worktree = true
	tab.head = reviewTestHash(1)
	fc := fileChange{path: "main.go", status: "M", side: sideUnstaged, indexVersion: "v1", worktreeVersion: "wt1"}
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

	// Mutate worktreeVersion on unstaged file (external edit) -> stale stamp must be rejected.
	tab.compareFiles[0].worktreeVersion = "wt2"
	if a.verifyReviewWriteStamp(tab, stamp) {
		t.Fatalf("stale worktreeVersion must be rejected")
	}
	tab.compareFiles[0].worktreeVersion = "wt1"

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

func TestWorktreeStageQueueSixRapidClicksAndCloseGuard(t *testing.T) {
	dir, git := initTestRepo(t)
	files := []string{"f1.go", "f2.go", "f3.go", "f4.go", "f5.go", "f6.go"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("package demo\n// base "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-m", "base")
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("package demo\n// edited "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	updates := make(chan func(), 128)
	a := newApp()
	a.dispatch = func(fn func()) { updates <- fn }
	a.reviewPrefetchDisabled = true
	tab := newTab(1, dir)
	a.tabs = []*repoTab{tab}
	a.active = 0
	defer tab.cancel()

	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.showWorktree(tab)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading })

	tab.commitMsg = "feat: batch"
	refreshBefore := tab.worktreeRefreshGen

	// Rapidly stage all 6 files without waiting for intermediate git commands.
	for _, name := range files {
		a.stageWorktreeFile(tab, name)
	}

	// Immediately after clicking: all 6 rows have pending state, exclusive commit is blocked, close guard is active.
	for _, name := range files {
		rowKey := fileChange{path: name, side: sideUnstaged}.rowKey()
		if k, ok := tab.isStagePending(rowKey); !ok || k != stageOpStage {
			t.Fatalf("expected immediate pending stage on %s, got ok=%v kind=%v", name, ok, k)
		}
	}
	if a.canCommitWorktree(tab) {
		t.Fatalf("canCommitWorktree must be blocked while stage queue is non-empty")
	}
	if a.quitBusy() == "" {
		t.Fatalf("quitBusy must be non-empty while stage queue is active so close guard protects writes")
	}

	waitUpdates(t, updates, func() bool {
		return !a.repoStageQueueBusy(tab) && !tab.compareLoading && tab.worktreeRefreshGen > refreshBefore
	})

	if a.quitBusy() != "" {
		t.Fatalf("quitBusy should clear after stage queue drains, got %q", a.quitBusy())
	}
	if tab.worktreeRefreshGen-refreshBefore > 2 {
		t.Fatalf("expected coalesced worktree refresh for 6 rapid clicks, got %d refreshes", tab.worktreeRefreshGen-refreshBefore)
	}

	// Verify real git index matches: all 6 files staged, 0 unstaged.
	got, err := worktreeStatus(context.Background(), dir)
	if err != nil {
		t.Fatalf("worktreeStatus: %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("expected 6 worktree files, got %d", len(got))
	}
	for _, fc := range got {
		if !fc.hasStaged() || fc.hasUnstaged() {
			t.Fatalf("expected %s fully staged, got index=%q work=%q", fc.path, fc.indexStatus, fc.workStatus)
		}
	}
}

func TestWorktreeStageQueueReverseToggleAndUnstartedCoalesce(t *testing.T) {
	dir, git := initTestRepo(t)
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("base "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-m", "base")
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("edit "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	updates := make(chan func(), 128)
	a := newApp()
	a.dispatch = func(fn func()) { updates <- fn }
	a.reviewPrefetchDisabled = true

	firstStarted := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	var mu sync.Mutex
	var executed []string
	firstBlocked := false
	a.stageExecFn = func(ctx context.Context, repoPath string, kind stageOpKind, paths []string) error {
		mu.Lock()
		executed = append(executed, fmt.Sprintf("%d:%s", kind, paths[0]))
		block := !firstBlocked && paths[0] == "a.go"
		if block {
			firstBlocked = true
		}
		mu.Unlock()
		if block {
			firstStarted <- struct{}{}
			<-releaseFirst
		}
		if kind == stageOpUnstage {
			return unstageFile(ctx, repoPath, paths...)
		}
		return stageFile(ctx, repoPath, paths[0])
	}

	tab := newTab(1, dir)
	a.tabs = []*repoTab{tab}
	a.active = 0
	defer tab.cancel()

	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.showWorktree(tab)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading })

	rowKeyA := fileChange{path: "a.go", side: sideUnstaged}.rowKey()
	rowKeyB := fileChange{path: "b.go", side: sideUnstaged}.rowKey()
	_, fcA, _ := tab.findCompareFileByKey(rowKeyA)
	_, fcB, _ := tab.findCompareFileByKey(rowKeyB)

	// 1) Start staging a.go and wait until it is in-flight.
	a.stageWorktreeFile(tab, "a.go")
	<-firstStarted

	// 2) Reverse-toggle a.go while in-flight -> queued behind active op.
	a.enqueueWorktreeStage(tab, fcA, stageOpUnstage, rowKeyA)
	// 3) Enqueue b.go stage then immediately reverse-toggle b.go before it starts -> cancelled out.
	a.enqueueWorktreeStage(tab, fcB, stageOpStage, rowKeyB)
	a.enqueueWorktreeStage(tab, fcB, stageOpUnstage, rowKeyB)
	if _, pendingB := tab.isStagePending(rowKeyB); pendingB {
		t.Fatalf("unstarted opposite toggle on b.go should cancel out pending state")
	}
	// 4) Enqueue c.go stage -> runs after a.go's pair.
	a.stageWorktreeFile(tab, "c.go")

	close(releaseFirst)
	refreshBefore := tab.worktreeRefreshGen
	waitUpdates(t, updates, func() bool {
		return !a.repoStageQueueBusy(tab) && !tab.compareLoading && tab.worktreeRefreshGen > refreshBefore
	})

	mu.Lock()
	gotExec := append([]string(nil), executed...)
	mu.Unlock()
	// b.go must never have executed git at all; a.go staged then unstaged; c.go staged.
	wantExec := []string{"1:a.go", "2:a.go", "1:c.go"}
	if fmt.Sprint(gotExec) != fmt.Sprint(wantExec) {
		t.Fatalf("executed ops = %v, want %v", gotExec, wantExec)
	}

	// Verify real git status: only c.go is staged; a.go and b.go are unstaged.
	got, err := worktreeStatus(context.Background(), dir)
	if err != nil {
		t.Fatalf("worktreeStatus: %v", err)
	}
	for _, fc := range got {
		switch fc.path {
		case "c.go":
			if !fc.hasStaged() || fc.hasUnstaged() {
				t.Fatalf("expected c.go staged, got index=%q work=%q", fc.indexStatus, fc.workStatus)
			}
		case "a.go", "b.go":
			if fc.hasStaged() || !fc.hasUnstaged() {
				t.Fatalf("expected %s unstaged, got index=%q work=%q", fc.path, fc.indexStatus, fc.workStatus)
			}
		}
	}
}

func TestWorktreeStageQueueIndexLockRollbackAndExternalEditAbort(t *testing.T) {
	dir, git := initTestRepo(t)
	for _, name := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("base "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-m", "base")
	for _, name := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("edit "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	updates := make(chan func(), 128)
	a := newApp()
	a.dispatch = func(fn func()) { updates <- fn }
	a.reviewPrefetchDisabled = true
	tab := newTab(1, dir)
	a.tabs = []*repoTab{tab}
	a.active = 0
	defer tab.cancel()

	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.showWorktree(tab)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading })

	// 1) Simulate real .git/index.lock failure: must rollback pending state and show banner.
	lockPath := filepath.Join(dir, ".git", "index.lock")
	if err := os.WriteFile(lockPath, []byte("locked"), 0o600); err != nil {
		t.Fatal(err)
	}
	refreshBefore := tab.worktreeRefreshGen
	a.stageWorktreeFile(tab, "a.go")
	a.stageWorktreeFile(tab, "b.go")
	waitUpdates(t, updates, func() bool {
		return !a.repoStageQueueBusy(tab) && !tab.compareLoading && tab.worktreeRefreshGen > refreshBefore
	})
	if a.banner == "" {
		t.Fatalf("expected error banner on index.lock failure")
	}
	if tab.hasPendingStageOps() {
		t.Fatalf("pending stage ops must be rolled back on index.lock failure")
	}

	// 2) Remove index.lock and verify recovery + external edit staleness check.
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	a.banner = ""
	firstStarted := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	a.stageExecFn = func(ctx context.Context, repoPath string, kind stageOpKind, paths []string) error {
		if paths[0] == "a.go" {
			firstStarted <- struct{}{}
			<-releaseFirst
		}
		return stageFile(ctx, repoPath, paths[0])
	}
	refreshBefore = tab.worktreeRefreshGen
	a.stageWorktreeFile(tab, "a.go")
	<-firstStarted
	a.stageWorktreeFile(tab, "b.go")
	// Change disk only, before any watcher has updated the UI.
	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("external edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	close(releaseFirst)
	waitUpdates(t, updates, func() bool {
		return !a.repoStageQueueBusy(tab) && !tab.compareLoading && tab.worktreeRefreshGen > refreshBefore
	})

	// a.go recovered and staged; stale b.go was aborted and remains unstaged.
	got, err := worktreeStatus(context.Background(), dir)
	if err != nil {
		t.Fatalf("worktreeStatus: %v", err)
	}
	for _, fc := range got {
		switch fc.path {
		case "a.go":
			if !fc.hasStaged() {
				t.Fatalf("expected a.go staged after lock removal")
			}
		case "b.go":
			if fc.hasStaged() {
				t.Fatalf("externally edited stale b.go must not be staged")
			}
		}
	}
}
