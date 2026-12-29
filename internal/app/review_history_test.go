package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestReviewHistoryPreHistoryRestoreAndDualCompareSwap(t *testing.T) {
	loop := newTestMainLoop()
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	tab := newTab(1, "/tmp/demo-app")
	defer tab.cancel()
	tab.loaded = true
	tab.worktree = true
	tab.head = reviewTestHash(10)
	tab.commits = []commit{{hash: reviewTestHash(10), subject: "head"}}
	tab.compareFiles = []fileChange{{path: "main.go", status: "M", side: sideUnstaged}}
	a.tabs = []*repoTab{tab}
	a.active = 0

	a.openReviewFromInspectFile(tab, 0)
	origEntry, _ := tab.nav.currentEntry()
	origKey := origEntry.target.key()

	// Switch to History pane -> saves preHistoryTarget, does not mutate timeline query.
	tab.query.term = "keep-timeline-query"
	a.reviewSetLeftPane(tab, reviewLeftHistory)
	if tab.query.term != "keep-timeline-query" {
		t.Fatalf("opening review history must not mutate timeline query")
	}

	// Populate history items (including a rename).
	tab.history.items = []reviewHistoryItem{
		{key: "worktree", kind: "worktree", path: "main.go", subject: "工作区未暂存改动"},
		{key: "commit:c2", kind: "commit", hash: reviewTestHash(2), parents: [][20]byte{reviewTestHash(1)}, path: "main.go", oldPath: "old_main.go", status: "R", subject: "rename to main.go"},
		{key: "commit:c1", kind: "commit", hash: reviewTestHash(1), path: "old_main.go", status: "A", subject: "init old_main.go"},
	}

	// Single-click snapshot previews right reader only without pushing a new nav entry.
	beforeLen := len(tab.nav.entries)
	a.previewReviewHistoryItem(tab, tab.history.items[1])
	if len(tab.nav.entries) != beforeLen {
		t.Fatalf("single-click history preview must not push new nav entry")
	}
	cur, _ := tab.nav.currentEntry()
	if cur.target.historySnapshot != reviewTestHash(2) {
		t.Fatalf("expected preview snapshot c2, got %x", cur.target.historySnapshot)
	}

	// Dual compare: 1st = base, 2nd = target, 3rd disabled, locks Diff, Swap reverses in-place.
	a.toggleReviewHistoryCompare(tab, "commit:c1")
	a.toggleReviewHistoryCompare(tab, "commit:c2")
	// 3rd selection ignored.
	a.toggleReviewHistoryCompare(tab, "worktree")
	if len(tab.history.compareOrder) != 2 {
		t.Fatalf("3rd version must be ignored while 2 are selected, got %v", tab.history.compareOrder)
	}
	cur, _ = tab.nav.currentEntry()
	if !cur.target.compareActive || cur.target.view != reviewViewDiff {
		t.Fatalf("dual compare must be active and locked to Diff")
	}
	if cur.target.compareBase.path != "old_main.go" || cur.target.compareTarget.path != "main.go" {
		t.Fatalf("dual compare must preserve historical rename paths: base=%+v target=%+v", cur.target.compareBase, cur.target.compareTarget)
	}
	// Attempting to switch view to Source during dual compare is blocked.
	a.reviewSetView(tab, reviewViewSource)
	cur, _ = tab.nav.currentEntry()
	if cur.target.view != reviewViewDiff {
		t.Fatalf("view must stay locked to Diff during dual compare")
	}
	// Swap direction reverses endpoints in-place.
	cmpLen := len(tab.nav.entries)
	a.swapReviewHistoryCompare(tab)
	if len(tab.nav.entries) != cmpLen {
		t.Fatalf("swap must update in-place")
	}
	cur, _ = tab.nav.currentEntry()
	if cur.target.compareBase.path != "main.go" || cur.target.compareTarget.path != "old_main.go" {
		t.Fatalf("swap did not reverse endpoints: base=%+v target=%+v", cur.target.compareBase, cur.target.compareTarget)
	}

	// Switching back to 改动文件 restores pre-history target and clears compare.
	a.reviewSetLeftPane(tab, reviewLeftFiles)
	cur, _ = tab.nav.currentEntry()
	if cur.target.compareActive || len(tab.history.compareOrder) != 0 {
		t.Fatalf("switching back to 改动文件 must exit dual compare")
	}
	if cur.target.key() != origKey {
		t.Fatalf("switching back to 改动文件 must restore pre-history target: got %s want %s", cur.target.key(), origKey)
	}
}

func TestReviewBlameTraceParentAndRootGuard(t *testing.T) {
	dir := initTempGitRepo(t)
	writeRepoFile(t, dir, "app.go", "package main\n// v1\n")
	c1Hex := gitCommitAll(t, dir, "root commit")
	writeRepoFile(t, dir, "app.go", "package main\n// v2\n")
	c2Hex := gitCommitAll(t, dir, "second commit")

	c1, ok1 := parseHashHex(c1Hex)
	c2, ok2 := parseHashHex(c2Hex)
	if !ok1 || !ok2 {
		t.Fatalf("failed to parse commit hashes: %q %q", c1Hex, c2Hex)
	}

	loop := newTestMainLoop()
	a := newApp()
	a.dispatch = loop.Dispatch
	a.reviewPrefetchDisabled = true
	tab := newTab(1, dir)
	defer tab.cancel()
	tab.loaded = true
	tab.head = c2
	tab.inspecting = c2
	tab.commits = []commit{
		{hash: c2, parents: [][20]byte{c1}, subject: "second commit"},
		{hash: c1, subject: "root commit"},
	}
	tab.compareFiles = []fileChange{{path: "app.go", status: "M"}}
	a.tabs = []*repoTab{tab}
	a.active = 0

	a.openReviewFromInspectFile(tab, 0)
	// Trace parent from c2 -> pushes c1 Blame.
	if !a.reviewBlameTraceParent(tab, c2Hex, "app.go", 2, 0) {
		t.Fatalf("expected trace parent from c2 to c1 to succeed")
	}
	cur, _ := tab.nav.currentEntry()
	if cur.source.to != c1 || cur.target.view != reviewViewBlame {
		t.Fatalf("expected c1 Blame after trace parent, got %+v", cur)
	}

	// Trace parent from root commit c1 -> stays put with clear reason.
	beforeCursor := tab.nav.cursor
	if a.reviewBlameTraceParent(tab, c1Hex, "app.go", 2, 0) {
		t.Fatalf("root commit must not trace parent")
	}
	if tab.nav.cursor != beforeCursor {
		t.Fatalf("root commit trace failure must stay put")
	}
	if tab.notice == "" {
		t.Fatalf("root commit trace failure must explain reason")
	}

	// Back returns to c2.
	if !a.reviewGoBack(tab) {
		t.Fatalf("expected Back to return to c2")
	}
	cur, _ = tab.nav.currentEntry()
	if cur.source.to != c2 {
		t.Fatalf("expected c2 after Back, got %x", cur.source.to)
	}
}

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Demo User"},
		{"config", "user.email", "demo@example.com"},
	} {
		if _, err := runGitLimit(ctx, dir, 64<<10, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir
}

func writeRepoFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitCommitAll(t *testing.T, dir, msg string) string {
	t.Helper()
	ctx := context.Background()
	if _, err := runGitLimit(ctx, dir, 64<<10, "add", "-A"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := runGitLimit(ctx, dir, 64<<10, "commit", "-m", msg); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	out, err := runGitLimit(ctx, dir, 4096, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("git rev-parse HEAD: %v", err)
	}
	return string(out[:40])
}

func TestReviewHistoryNextPageKeepsOriginalPath(t *testing.T) {
	dir := initTempGitRepo(t)
	writeRepoFile(t, dir, "main.go", "package main\n")
	hash, _ := parseHashHex(gitCommitAll(t, dir, "init"))
	tab := newTab(1, dir)
	a := newApp()
	updates := make(chan func(), 16)
	a.dispatch = func(fn func()) { updates <- fn }
	a.tabs = []*repoTab{tab}
	src := reviewSource{kind: reviewSourceCommit, to: hash}
	orig := a.buildReviewTargetForChange(tab, src, fileChange{path: "main.go"})
	preview := orig
	preview.leftPane = reviewLeftHistory
	preview.path, preview.targetRev.path = "old.go", "old.go"
	tab.nav.pushReview(src, preview, reviewReadingPos{}, nil)
	cur, _ := tab.nav.currentEntry()
	cur.historyOrigin = orig
	key, _, _ := a.reviewHistoryKeyFor(tab, src, orig)
	tab.history = reviewHistoryState{fileKey: key, hasMore: true, seen: map[string]bool{}, items: []reviewHistoryItem{{key: "worktree"}}}
	a.requestReviewHistory(tab, false, true)
	if !tab.history.loading {
		t.Fatal("existing rows blocked next page")
	}
	waitUpdates(t, updates, func() bool { return !tab.history.loading })
	if len(tab.history.items) != 2 || tab.history.items[1].hash != hash || tab.history.hasMore {
		t.Fatalf("history = %+v", tab.history)
	}
}

func TestReviewTreeSwitchRetainsPositionAndSource(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	tab := newTab(1, dir)
	a.tabs = []*repoTab{tab}
	updates := make(chan func(), 16)
	a.dispatch = func(fn func()) { updates <- fn }
	for _, name := range []string{"a.go", "b.go"} {
		writeRepoFile(t, dir, name, "one\ntwo\nthree\n")
	}
	tab.compareFiles = []fileChange{{path: "unrelated.go"}}
	sv := tab.ensureSourceView()
	sv.filesLoaded = true
	sv.files = []string{"a.go", "b.go"}
	if !a.openQuickOpenFileInReview(tab, "a.go", 3) {
		t.Fatal("open failed")
	}
	waitUpdates(t, updates, func() bool { return !tab.reader.loading })
	a.applyReviewReadingPos(tab, reviewReadingPos{line: 2})
	n := len(tab.nav.entries)
	for _, step := range []int{1, -1} {
		if !a.stepReviewList(tab, step) {
			t.Fatalf("step %d failed", step)
		}
		waitUpdates(t, updates, func() bool { return !tab.reader.loading })
	}
	cur, _ := tab.nav.currentEntry()
	if cur.target.path != "a.go" || cur.pos.line != 2 || len(tab.nav.entries) != n || cur.target.allowsView(reviewViewDiff) {
		t.Fatalf("unexpected destination %+v", cur)
	}
}

func TestReviewHistoricalWorktreeIsReadOnly(t *testing.T) {
	a := newApp()
	tab := newTab(1, t.TempDir())
	tab.worktree = true
	src := reviewSource{kind: reviewSourceWorktree}
	for _, kind := range []string{"index", "worktree", "commit"} {
		target := reviewFileTarget{path: "a.go", leftPane: reviewLeftHistory, historySnapshotKind: kind, targetRev: reviewVersionRef{kind: kind}}
		tab.nav.pushReview(src, target, reviewReadingPos{}, nil)
		if a.canWriteInReview(tab) {
			t.Fatalf("writable %s snapshot", kind)
		}
		if kind == "index" && target.allowsView(reviewViewBlame) {
			t.Fatal("index cannot use disk blame")
		}
		a.syncReviewWorktreeAfterRefresh(tab, nil, nil)
		if !a.isReviewMode(tab) {
			t.Fatal("clean worktree closed snapshot")
		}
	}
}

func TestReviewCommitActivationWaitsForFilesAndRestoresSource(t *testing.T) {
	dir := initTempGitRepo(t)
	writeRepoFile(t, dir, "a.go", "one\n")
	first, _ := parseHashHex(gitCommitAll(t, dir, "first"))
	writeRepoFile(t, dir, "b.go", "two\n")
	second, _ := parseHashHex(gitCommitAll(t, dir, "second"))
	tab := newTab(1, dir)
	tab.loaded = true
	tab.head = second
	tab.commits = []commit{{hash: second, parents: [][20]byte{first}}}
	a := newApp()
	updates := make(chan func(), 64)
	a.dispatch = func(fn func()) { updates <- fn }
	a.tabs = []*repoTab{tab}
	a.active = 0
	a.openCommitDiff(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.reader.loading })
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview || cur.target.path != "b.go" {
		t.Fatalf("activation did not open b.go: %+v", cur)
	}
	// The first commit is outside the loaded timeline page.
	a.reviewOpenHistoryCommit(tab, first, "a.go", 1)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.reader.loading })
	if tab.inspecting != first || tab.fileSel != 0 || tab.compareFiles[0].path != "a.go" {
		t.Fatal("commit list did not follow the reader")
	}
	a.exitReviewMode(tab)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading })
	if tab.inspecting != second || len(tab.compareFiles) != 1 || tab.compareFiles[0].path != "b.go" {
		t.Fatal("timeline retained the drilled-down commit")
	}
}
