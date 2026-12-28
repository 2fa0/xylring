package app

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSquashRejectsExtraStagedChanges(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "1\n")
	run("add", "a.txt")
	run("commit", "-m", "base")
	base := run("rev-parse", "HEAD")

	write("a.txt", "2\n")
	run("add", "a.txt")
	run("commit", "-m", "c1")

	write("a.txt", "3\n")
	run("add", "a.txt")
	run("commit", "-m", "c2")
	origHead := run("rev-parse", "HEAD")

	// Stage an extra uncommitted change before squashing.
	write("extra.txt", "staged-not-committed\n")
	run("add", "extra.txt")

	if _, err := squashCommits(ctx, dir, base, "squashed"); err == nil {
		t.Fatal("expected squashCommits to reject extra staged changes")
	}
	if got := run("rev-parse", "HEAD"); got != origHead {
		t.Fatalf("HEAD changed after rejected squash: got %s, want %s", got, origHead)
	}
}

func TestSquashEnforcesPublishedAndBindingOptions(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("f.txt", "1\n")
	run("add", "f.txt")
	run("commit", "-m", "base")
	base := run("rev-parse", "HEAD")

	write("f.txt", "2\n")
	run("add", "f.txt")
	run("commit", "-m", "c1")
	mid := run("rev-parse", "HEAD")
	run("update-ref", "refs/remotes/origin/main", mid)

	write("f.txt", "3\n")
	run("add", "f.txt")
	run("commit", "-m", "c2")
	head := run("rev-parse", "HEAD")

	// Empty range must return an error instead of false/nil.
	if _, err := isRangePublished(ctx, dir, "", head); err == nil {
		t.Fatal("expected error for empty baseHash in isRangePublished")
	}

	// Unconfirmed published range must be rejected by backend.
	if _, err := squashCommitsWithOptions(ctx, dir, base, "squashed", squashOptions{
		ExpectedHead:     head,
		ExpectedBranch:   "refs/heads/main",
		CheckBranch:      true,
		ExpectedBaseHash: base,
		AllowPublished:   false,
	}); err == nil {
		t.Fatal("expected rejection when published range is not confirmed")
	}

	// Mismatched expected HEAD / branch / base must be rejected.
	if _, err := squashCommitsWithOptions(ctx, dir, base, "squashed", squashOptions{
		ExpectedHead:   mid,
		AllowPublished: true,
	}); err == nil {
		t.Fatal("expected rejection when ExpectedHead does not match current HEAD")
	}
	if _, err := squashCommitsWithOptions(ctx, dir, base, "squashed", squashOptions{
		ExpectedBranch: "refs/heads/other",
		CheckBranch:    true,
		AllowPublished: true,
	}); err == nil {
		t.Fatal("expected rejection when ExpectedBranch does not match current branch")
	}
	if _, err := squashCommitsWithOptions(ctx, dir, base, "squashed", squashOptions{
		ExpectedBaseHash: mid,
		AllowPublished:   true,
	}); err == nil {
		t.Fatal("expected rejection when ExpectedBaseHash does not match resolved base")
	}
}

func TestSquashPreservesCommitHooksAndRecoversHeadOnFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell hook test")
	}
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "1\n")
	run("add", "a.txt")
	run("commit", "-m", "base")
	base := run("rev-parse", "HEAD")

	write("a.txt", "2\n")
	run("add", "a.txt")
	run("commit", "-m", "c1")

	write("a.txt", "3\n")
	run("add", "a.txt")
	run("commit", "-m", "c2")
	origHead := run("rev-parse", "HEAD")

	// Install a failing pre-commit hook in the temporary test repo only.
	hookPath := filepath.Join(dir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	res, err := squashCommits(ctx, dir, base, "squashed")
	if err == nil {
		t.Fatal("expected squashCommits to fail when pre-commit hook rejects commit")
	}
	if !res.Recovered || res.BackupRef == "" {
		t.Fatalf("expected HEAD recovery with backup ref, got res=%+v err=%v", res, err)
	}
	if !strings.Contains(err.Error(), res.BackupRef) {
		t.Fatalf("expected error message to mention backup ref %q, got %q", res.BackupRef, err.Error())
	}
	if got := run("rev-parse", "HEAD"); got != origHead {
		t.Fatalf("HEAD not restored after hook failure: got %s, want %s", got, origHead)
	}
}

func TestSquashRecoversWhenTreeMismatches(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell hook test")
	}
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "1\n")
	run("add", "a.txt")
	run("commit", "-m", "base")
	base := run("rev-parse", "HEAD")

	write("a.txt", "2\n")
	run("add", "a.txt")
	run("commit", "-m", "c1")

	write("a.txt", "3\n")
	run("add", "a.txt")
	run("commit", "-m", "c2")
	origHead := run("rev-parse", "HEAD")

	// Hook mutates the index during commit so final tree diverges from origTree.
	hookPath := filepath.Join(dir, ".git", "hooks", "pre-commit")
	hookBody := "#!/bin/sh\necho mutated > a.txt\ngit add a.txt\n"
	if err := os.WriteFile(hookPath, []byte(hookBody), 0o700); err != nil {
		t.Fatal(err)
	}

	res, err := squashCommits(ctx, dir, base, "squashed")
	if err == nil {
		t.Fatal("expected tree mismatch error")
	}
	if !res.Recovered || res.BackupRef == "" {
		t.Fatalf("expected recovery on tree mismatch, got res=%+v err=%v", res, err)
	}
	if got := run("rev-parse", "HEAD"); got != origHead {
		t.Fatalf("HEAD not restored on tree mismatch: got %s, want %s", got, origHead)
	}
}

func TestConflictSaveChecksConflictExternalEditAndMode(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	target := filepath.Join(dir, "script.sh")
	write := func(text string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(target, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(target, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("echo base\n", 0o755)
	run("add", "script.sh")
	run("commit", "-m", "base")

	run("checkout", "-b", "feat")
	write("echo feat\n", 0o755)
	run("add", "script.sh")
	run("commit", "-m", "feat")

	run("checkout", "main")
	write("echo main\n", 0o755)
	run("add", "script.sh")
	run("commit", "-m", "main")

	// Trigger a real merge conflict (exit code 1 expected).
	cmd := runGit
	if _, err := cmd(ctx, dir, "merge", "feat"); err == nil {
		t.Fatal("expected merge conflict")
	}

	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(target)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)

	// External modification mismatch must be rejected.
	wrongDigest := sha256.Sum256([]byte("other-content"))
	if err := saveResolvedConflict(ctx, dir, "script.sh", wrongDigest, info.Mode().Perm(), "echo resolved\n"); err == nil {
		t.Fatal("expected saveResolvedConflict to reject mismatched file digest")
	}

	// Valid save must succeed and preserve executable mode.
	if err := saveResolvedConflict(ctx, dir, "script.sh", digest, info.Mode().Perm(), "echo resolved\n"); err != nil {
		t.Fatalf("saveResolvedConflict failed: %v", err)
	}
	afterInfo, err := os.Lstat(target)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && afterInfo.Mode().Perm()&0o111 == 0 {
		t.Fatalf("expected executable permission preserved, got %o", afterInfo.Mode().Perm())
	}
	afterBytes, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterBytes) != "echo resolved\n" {
		t.Fatalf("unexpected saved content: %q", string(afterBytes))
	}

	// Once staged (no longer conflicted), saving again must be rejected.
	run("add", "script.sh")
	newDigest := sha256.Sum256(afterBytes)
	if err := saveResolvedConflict(ctx, dir, "script.sh", newDigest, afterInfo.Mode().Perm(), "echo second\n"); err == nil {
		t.Fatal("expected saveResolvedConflict to reject non-conflicted file")
	}
}

func TestReviewCursorSerializationAndCorruptFileProtection(t *testing.T) {
	corruptPath := filepath.Join(t.TempDir(), "corrupt.json")
	if err := os.WriteFile(corruptPath, []byte("{not-valid-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := updateReviewCursorFile(corruptPath, "/tmp/repo-a", "main", "abc123"); err == nil {
		t.Fatal("expected updateReviewCursorFile to refuse overwriting corrupt cursor file")
	}
	gotRaw, err := os.ReadFile(corruptPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotRaw) != "{not-valid-json" {
		t.Fatalf("corrupt file was overwritten: %q", string(gotRaw))
	}

	// Concurrent updates to distinct branches must not lose entries.
	cursorPath := filepath.Join(t.TempDir(), "cursors.json")
	branches := []string{"main", "feat/a", "feat/b", "feat/c", "feat/d"}
	var wg sync.WaitGroup
	errs := make(chan error, len(branches))
	for i, br := range branches {
		wg.Add(1)
		go func(idx int, branch string) {
			defer wg.Done()
			errs <- updateReviewCursorFile(cursorPath, "/tmp/repo-a", branch, hashHex(hashN(byte(idx+1))))
		}(i, br)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent updateReviewCursorFile failed: %v", err)
		}
	}
	loaded, err := loadReviewCursors(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != len(branches) {
		t.Fatalf("expected %d saved cursors, got %d: %+v", len(branches), len(loaded), loaded)
	}
}

func TestWorktreeOverviewCommonDirAndCanceledContext(t *testing.T) {
	ctx := context.Background()
	repoA, runA := initTestGitRepo(t)
	repoB, runB := initTestGitRepo(t)

	if err := os.WriteFile(filepath.Join(repoA, "README.md"), []byte("a1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runA("add", "README.md")
	runA("commit", "-m", "a")
	if err := os.WriteFile(filepath.Join(repoA, "README.md"), []byte("a2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(repoB, "README.md"), []byte("b1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runB("add", "README.md")
	runB("commit", "-m", "b")
	if err := os.WriteFile(filepath.Join(repoB, "README.md"), []byte("b2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	entries, overlaps := collectWorktreeOverview(ctx, []string{repoA, repoB})
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if len(overlaps) != 0 {
		t.Fatalf("unrelated repos with same filename must not overlap, got %+v", overlaps)
	}

	// Pre-canceled context must preserve all entries without dropping any.
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	canceledEntries, _ := collectWorktreeOverview(canceled, []string{repoA, repoB})
	if len(canceledEntries) != 2 {
		t.Fatalf("canceled collectWorktreeOverview dropped entries: got %d, want 2", len(canceledEntries))
	}
	for i, e := range canceledEntries {
		if !e.Unavailable {
			t.Fatalf("entry %d should be marked Unavailable on canceled ctx: %+v", i, e)
		}
	}
}

func TestFSWatchRetainsPollingForTrackedSkippedDirs(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, "build"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "build", "tracked.txt"), []byte("v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "build/tracked.txt")
	run("commit", "-m", "track file inside build")

	if !hasTrackedFilesInDirs(ctx, dir, []string{"build"}) {
		t.Fatal("expected hasTrackedFilesInDirs to detect tracked file under build/")
	}
	w, err := newLocalRepoWatcher(dir, 50*time.Millisecond, func(bool) {})
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	if !w.hasSkippedTrackedFiles() {
		t.Fatal("expected watcher to flag skipped tracked directories")
	}
	a := &app{}
	tab := &repoTab{
		path:          dir,
		fsWatcher:     w,
		nextRepoCheck: time.Now().Add(-10 * time.Second),
		refsChecked:   time.Now(),
		worktreeCache: &worktreeStatusCache{checked: time.Now()},
	}
	if !a.shouldCheckActiveRepo(tab, time.Now()) {
		t.Fatal("expected lightweight polling to remain active when skipped dirs contain tracked files")
	}
}

func TestBlameTabReusesOrCreatesPerFileAndTarget(t *testing.T) {
	a := &app{dispatch: func(func()) {}}
	repo := &repoTab{id: 1, path: "/tmp/repo-a"}
	a.openBlameTab(repo, "HEAD", "old.go", 3)
	if len(repo.fileTabs) != 1 || !repo.fileTabs[0].blameView {
		t.Fatalf("expected 1 blame tab created, got %d", len(repo.fileTabs))
	}
	repo.fileTabs[0].blame.lines.Set([]blameLine{{line: 1, hash: "abcdef12", text: "old"}})
	repo.fileTabs[0].blame.origin.Set(blameOrigin{repo: "/tmp/repo-a", filePath: "old.go", line: 1})

	// Switching to a different file creates a fresh blame tab with clean state.
	a.openBlameTab(repo, "HEAD", "new.go", 5)
	if len(repo.fileTabs) != 2 || repo.contentTab != 2 {
		t.Fatalf("expected second blame tab active, got len=%d contentTab=%d", len(repo.fileTabs), repo.contentTab)
	}
	if len(repo.fileTabs[1].blame.lines.Peek()) != 0 {
		t.Fatalf("expected empty lines on new blame tab, got %d", len(repo.fileTabs[1].blame.lines.Peek()))
	}
	if repo.fileTabs[1].blame.origin.Peek().filePath != "" {
		t.Fatalf("expected empty origin on new blame tab, got %+v", repo.fileTabs[1].blame.origin.Peek())
	}

	// Re-opening an already-open blame tab reuses it instead of duplicating.
	a.openBlameTab(repo, "HEAD", "old.go", 2)
	if len(repo.fileTabs) != 2 || repo.contentTab != 1 {
		t.Fatalf("expected reuse of first blame tab, got len=%d contentTab=%d", len(repo.fileTabs), repo.contentTab)
	}
}

func TestReflogUsesEventTimeAndSequentialSelector(t *testing.T) {
	selector, when := parseReflogSelectorAndTime("HEAD@{1700000000}", 2, "1600000000")
	if selector != "HEAD@{2}" {
		t.Fatalf("selector = %q, want HEAD@{2}", selector)
	}
	if when.Unix() != 1700000000 {
		t.Fatalf("when.Unix() = %d, want 1700000000", when.Unix())
	}

	// Fallback to commit time when reflog timestamp is absent.
	sel2, when2 := parseReflogSelectorAndTime("HEAD@{0}", 0, "1650000000")
	if sel2 != "HEAD@{0}" || when2.Unix() != 1650000000 {
		t.Fatalf("unexpected fallback: sel=%q unix=%d", sel2, when2.Unix())
	}
}

func TestAnnualShareExportExclusiveFileCreation(t *testing.T) {
	dir := t.TempDir()
	card := annualShareCard{Year: 2026, TotalCommits: 3}
	p1, err := exportAnnualSharePNG(dir, card)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := exportAnnualSharePNG(dir, card)
	if err != nil {
		t.Fatal(err)
	}
	if p1 == p2 {
		t.Fatalf("second export overwrote first file: %s", p1)
	}
	if !strings.HasSuffix(p2, "-2.png") {
		t.Fatalf("expected suffixed filename for duplicate export, got %q", p2)
	}
}

func TestRepoSearchClearsStaleResultsAndTracksSearchedState(t *testing.T) {
	a := &app{dispatch: func(func()) {}}
	p := a.ensureRepoSearch()
	p.matches.Set([]repoSearchMatch{{Path: "old.go", Line: 1, Text: "old"}})
	p.searched.Set(true)
	p.errText.Set("previous error")

	tab := &repoTab{path: "/tmp/repo-a"}
	a.openRepoSearch(tab)
	if len(p.matches.Peek()) != 0 || p.searched.Peek() || p.errText.Peek() != "" {
		t.Fatalf("openRepoSearch did not reset stale state: matches=%d searched=%v err=%q",
			len(p.matches.Peek()), p.searched.Peek(), p.errText.Peek())
	}

	// Empty query clears state and remains unsearched.
	p.query.Set("")
	a.runRepoSearch()
	if p.searched.Peek() || p.busy.Peek() {
		t.Fatalf("empty query should stay unsearched and idle: searched=%v busy=%v", p.searched.Peek(), p.busy.Peek())
	}
}

func TestFileTabPreservesPendingLineUntilBufferReady(t *testing.T) {
	queue := make(chan func(), 1)
	a := &app{dispatch: func(fn func()) { queue <- fn }}
	backing, err := writeFileTabSnapshot(fileTabSnapshot{Full: "line1\nline2\nline3\nline4\n"})
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(backing)
	tab := &fileDiffTab{
		id:       1,
		file:     fileChange{path: "main.go"},
		fullFile: true,
		fullRev:  "worktree",
		evicted:  true,
		backing:  backing,
	}
	rt := &repoTab{
		path:     "/tmp/repo-a",
		fileTabs: []*fileDiffTab{tab},
	}

	// Calling openFullFileTabAtLine on an evicted tab must retain pendingLine.
	a.openFullFileTabAtLine(rt, "main.go", "worktree", "worktree", 3)
	if tab.pendingLine != 3 {
		t.Fatalf("expected pendingLine=3 preserved while evicted, got %d", tab.pendingLine)
	}

	// Once buffer is restored, applyPendingLine jumps and clears pendingLine.
	select {
	case fn := <-queue:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("snapshot restore timed out")
	}
	if tab.pendingLine != 0 || tab.fullContent.Buffer == nil || tab.fullContent.CursorPos().Line != 2 {
		t.Fatal("restored snapshot did not jump to line 3")
	}
}

func TestReviewInboxOpenClearsStaleSnapshot(t *testing.T) {
	a := &app{dispatch: func(func()) {}}
	p := a.ensureReviewInbox()
	p.base.Set("oldbase")
	p.roundEnd.Set("oldend")
	p.rewritten.Set(true)
	p.errText.Set("old err")
	p.commits.Set([]commit{{subject: "stale"}})

	tab := &repoTab{path: t.TempDir(), branch: "main"}
	a.openReviewInbox(tab)
	if p.base.Peek() != "" || p.roundEnd.Peek() != "" || p.rewritten.Peek() || p.errText.Peek() != "" || len(p.commits.Peek()) != 0 {
		t.Fatalf("openReviewInbox did not clear stale snapshot: base=%q end=%q rewritten=%v err=%q commits=%d",
			p.base.Peek(), p.roundEnd.Peek(), p.rewritten.Peek(), p.errText.Peek(), len(p.commits.Peek()))
	}
}
