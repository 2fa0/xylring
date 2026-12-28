package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initTestGitRepo(t *testing.T) (string, func(args ...string) string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	run("config", "user.name", "Alice")
	run("config", "user.email", "alice@example.com")
	return dir, run
}

func TestAnnualShareCardRedactionAndDedup(t *testing.T) {
	sharedHash := hashN(1)
	uniqueHash := hashN(2)
	at := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	d := annualData{
		emails: map[string]bool{"alice@example.com": true},
		commits: []annualCommit{
			{hash: sharedHash, path: "/home/alice/secret-repo-a", email: "alice@example.com", subject: "SECRET_MSG", at: at},
			{hash: sharedHash, path: "/home/alice/secret-repo-b", email: "alice@example.com", subject: "SECRET_MSG", at: at},
			{hash: uniqueHash, path: "/home/alice/secret-repo-b", email: "alice@example.com", subject: "ANOTHER_SECRET", at: at.Add(24 * time.Hour)},
		},
	}
	card := buildAnnualShareCard(d, "", false, 2026, 0)
	if card.TotalCommits != 2 {
		t.Fatalf("expected 2 deduplicated commits, got %d", card.TotalCommits)
	}
	if card.UnknownCount != 2 || card.HumanCount != 0 {
		t.Fatalf("missing provenance must remain unknown, got %+v", card)
	}
	name := annualShareFileName(card)
	if name != "xylring-annual-2026.png" {
		t.Fatalf("unexpected share filename: %q", name)
	}
	pngBytes, err := renderAnnualSharePNG(card)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pngBytes, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("output is not a valid PNG")
	}
	for _, secret := range []string{"secret-repo", "SECRET_MSG", "ANOTHER_SECRET", "alice@example.com", "/home/alice"} {
		if bytes.Contains(pngBytes, []byte(secret)) {
			t.Fatalf("sensitive string %q leaked into PNG bytes", secret)
		}
	}
}

func TestReviewInboxPinsRoundEndAndDetectsRewrite(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("f.txt", "A\n")
	run("add", "f.txt")
	run("commit", "-m", "commit A")
	commitA := run("rev-parse", "HEAD")

	cursors := map[string]reviewCursor{}
	_ = advanceReviewCursor(cursors, dir, "main", commitA)

	write("f.txt", "B\n")
	run("add", "f.txt")
	run("commit", "-m", "commit B")
	commitB := run("rev-parse", "HEAD")

	snap1, err := inspectReviewInbox(ctx, dir, "main", cursors)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap1.Commits) != 1 || snap1.RoundEnd != commitB {
		t.Fatalf("expected 1 commit ending at B, got %+v", snap1)
	}

	// Commit C arrives while reviewer is still reviewing round 1 (ending at B).
	write("f.txt", "C\n")
	run("add", "f.txt")
	run("commit", "-m", "commit C")

	if err := advanceReviewCursor(cursors, dir, "main", snap1.RoundEnd); err != nil {
		t.Fatal(err)
	}
	cursorPath := filepath.Join(t.TempDir(), "inbox.json")
	if err := saveReviewCursors(cursorPath, cursors); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadReviewCursors(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	snap2, err := inspectReviewInbox(ctx, dir, "main", reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap2.Commits) != 1 || snap2.Commits[0].subject != "commit C" {
		t.Fatalf("expected only commit C in next round, got %+v", snap2.Commits)
	}

	// Rewrite history so saved base (commitB) is no longer an ancestor.
	run("reset", "--hard", commitA)
	write("f.txt", "rewritten\n")
	run("add", "f.txt")
	run("commit", "-m", "rewritten commit")
	snap3, err := inspectReviewInbox(ctx, dir, "main", reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if !snap3.Rewritten || snap3.Base != commitB {
		t.Fatalf("expected rewritten warning preserving base %s, got %+v", commitB, snap3)
	}
}

func TestAgentFeedbackSelectiveReReview(t *testing.T) {
	items := []feedbackItem{
		{ID: "1", Path: "a.go", Line: 10, Commit: "abcdef123456", Comment: "fix nil check", Context: "SECRET_CONTEXT", Status: feedbackPending},
		{ID: "2", Path: "b.go", Line: 20, Commit: "abcdef123456", Comment: "rename var", Status: feedbackPending},
	}
	md := formatAgentFeedbackMarkdown(items, "main..feat", false)
	if strings.Contains(md, "SECRET_CONTEXT") {
		t.Fatalf("context must be omitted by default:\n%s", md)
	}
	if !strings.Contains(md, "`a.go:10`") || !strings.Contains(md, "`b.go:20`") {
		t.Fatalf("expected relative path:line in markdown:\n%s", md)
	}
	updated := markFeedbackForChangedFiles(items, []string{"a.go"})
	if updated[0].Status != feedbackReReview || updated[1].Status != feedbackPending {
		t.Fatalf("unexpected statuses after touching a.go only: %+v", updated)
	}
	resolved := confirmFeedbackResolved(updated, "1")
	if resolved[0].Status != feedbackResolved || resolved[1].Status != feedbackPending {
		t.Fatalf("unexpected statuses after confirming item 1: %+v", resolved)
	}
}

func TestWorktreeOverviewIsolationAndOverlap(t *testing.T) {
	ctx := context.Background()
	dir1, run1 := initTestGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir1, "shared.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run1("add", "shared.txt")
	run1("commit", "-m", "base")

	wt2 := filepath.Join(t.TempDir(), "wt2")
	run1("worktree", "add", "-b", "feat/wt2", wt2)
	if err := os.WriteFile(filepath.Join(dir1, "shared.txt"), []byte("edit-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt2, "shared.txt"), []byte("edit-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "offline-repo")
	entries, overlaps := collectWorktreeOverview(ctx, []string{dir1, missing, wt2})
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	if !entries[1].Unavailable || entries[0].Unavailable || entries[2].Unavailable {
		t.Fatalf("expected only missing repo unavailable: %+v", entries)
	}
	if len(overlaps) != 1 || overlaps[0].File != "shared.txt" || len(overlaps[0].Worktrees) != 2 {
		t.Fatalf("expected overlap on shared.txt, got %+v", overlaps)
	}
}

func TestWorktreeFinishAndIgnoredAggregation(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("f.txt", "base\n")
	run("add", "f.txt")
	run("commit", "-m", "base")
	run("checkout", "-b", "feat/clean")
	write("clean.txt", "ok\n")
	run("add", "clean.txt")
	run("commit", "-m", "clean change")
	run("checkout", "main")

	res, err := finishWorktree(ctx, dir, "feat/clean", "main")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Merged || !res.Integrated || !res.Removable {
		t.Fatalf("expected clean removable merge, got %+v", res)
	}

	// Conflict scenario: keep worktree and report Conflict=true.
	run("checkout", "-b", "feat/conflict")
	write("f.txt", "feat-side\n")
	run("add", "f.txt")
	run("commit", "-m", "feat edit")
	run("checkout", "main")
	write("f.txt", "main-side\n")
	run("add", "f.txt")
	run("commit", "-m", "main edit")

	resConflict, err := finishWorktree(ctx, dir, "feat/conflict", "main")
	if err != nil {
		t.Fatal(err)
	}
	if !resConflict.Conflict || resConflict.Removable {
		t.Fatalf("expected conflict keeping worktree, got %+v", resConflict)
	}
	run("merge", "--abort")

	agg := aggregateIgnoredByTopDir([]string{"node_modules/a/b.js", "node_modules/c.js", "dist/app.js", ".env"})
	if len(agg) != 3 || agg[0].Dir != "node_modules" || agg[0].Count != 2 {
		t.Fatalf("unexpected ignored aggregation: %+v", agg)
	}
}

func TestConflictResolveSemanticsAndMarkers(t *testing.T) {
	ours, theirs := conflictSideLabels("rebase")
	if !strings.Contains(ours, "Rebase") || !strings.Contains(theirs, "重放") {
		t.Fatalf("unexpected rebase labels: %q / %q", ours, theirs)
	}
	raw := []byte("top\n<<<<<<< HEAD\nleft\n=======\nright\n>>>>>>> feat\nbottom\n")
	doc, err := parseConflictDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 1 {
		t.Fatalf("expected 1 conflict block, got %d", len(doc.Blocks))
	}
	out, rem := renderResolvedConflict(doc)
	if rem != 1 || !hasConflictMarkers(out) {
		t.Fatalf("expected unresolved marker warning, rem=%d out=%q", rem, out)
	}
	doc.Blocks[0].Choice = conflictBoth
	resolved, rem := renderResolvedConflict(doc)
	if rem != 0 || hasConflictMarkers(resolved) || !strings.Contains(resolved, "left\nright\n") {
		t.Fatalf("unexpected resolved content: rem=%d %q", rem, resolved)
	}
	if _, err := parseConflictDocument([]byte{0x00, 0x01}); err == nil {
		t.Fatal("expected binary conflict rejection")
	}
}

func TestSquashCreatesBackupAndPreservesTree(t *testing.T) {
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
	run("commit", "-m", "step 1")

	write("b.txt", "3\n")
	run("add", "b.txt")
	run("commit", "-m", "step 2")
	origHead := run("rev-parse", "HEAD")

	res, err := squashCommits(ctx, dir, base, "squashed feature")
	if err != nil {
		t.Fatal(err)
	}
	if !res.TreeMatch || res.OrigHead != origHead || res.BackupRef == "" {
		t.Fatalf("unexpected squash result: %+v", res)
	}
	if got := run("rev-parse", res.BackupRef); got != origHead {
		t.Fatalf("backup ref %s = %s, want %s", res.BackupRef, got, origHead)
	}
	if count := run("rev-list", "--count", base+"..HEAD"); count != "1" {
		t.Fatalf("expected 1 commit after squash, got %s", count)
	}
}

func TestAuditRegressionFixes(t *testing.T) {
	ctx := context.Background()

	// 1. Intermediate published commit in (base..origHead] must be detected.
	dir, run := initTestGitRepo(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("f.txt", "A\n")
	run("add", "f.txt")
	run("commit", "-m", "A")
	base := run("rev-parse", "HEAD")

	write("f.txt", "B\n")
	run("add", "f.txt")
	run("commit", "-m", "B")
	mid := run("rev-parse", "HEAD")
	// Simulate remote branch pointing at intermediate commit B (not HEAD C).
	run("update-ref", "refs/remotes/origin/main", mid)

	write("f.txt", "C\n")
	run("add", "f.txt")
	run("commit", "-m", "C")
	head := run("rev-parse", "HEAD")
	pub, err := isRangePublished(ctx, dir, base, head)
	if err != nil || !pub {
		t.Fatalf("expected isRangePublished=(true, nil) when intermediate commit B is on origin/main, got (%v, %v)", pub, err)
	}

	// 2. git grep zero matches returns empty slice with nil error.
	matches, err := searchRepoContent(ctx, dir, "DEFINITELY_NOT_FOUND_TOKEN", "", 20)
	if err != nil || len(matches) != 0 {
		t.Fatalf("zero-match grep = (%v, %v), want (nil, nil)", matches, err)
	}

	// 3. Code lines starting with "<<<<<<<foo" (no space) must not open conflict blocks.
	doc, err := parseConflictDocument([]byte("<<<<<<<foo\nnormal line\n"))
	if err != nil || len(doc.Blocks) != 0 {
		t.Fatalf("false-positive conflict block: blocks=%d err=%v", len(doc.Blocks), err)
	}

	// 4. Blame porcelain author-time converts to YYYY-MM-DD.
	parsed := parseBlameLinePorcelain("1234567890abcdef 1 1 1\nauthor Alice\nauthor-time 1704067200\nfilename a.go\n\tpackage main\n")
	if len(parsed) != 1 || parsed[0].date != "2024-01-01" {
		t.Fatalf("unexpected blame date: %+v", parsed)
	}
}

func TestRepoSearchAndHistoricalMarkdown(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, "docs", "img"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "img", "pic.png"), []byte("OLD-PNG-BYTES"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("# Old Title\n![pic](img/pic.png)\nneedle-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "v1 docs")
	v1 := run("rev-parse", "HEAD")

	// Overwrite both files in worktree; historical preview must still return v1 contents.
	if err := os.WriteFile(filepath.Join(dir, "docs", "img", "pic.png"), []byte("NEW-PNG-BYTES"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("# New Title\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	doc, assets, err := readHistoricalMarkdown(ctx, dir, v1, "docs/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, "# Old Title") {
		t.Fatalf("historical markdown leaked worktree content: %q", doc)
	}
	if string(assets["img/pic.png"]) != "OLD-PNG-BYTES" {
		t.Fatalf("historical asset leaked worktree content: %q", string(assets["img/pic.png"]))
	}

	matches, err := searchRepoContent(ctx, dir, "needle-token", v1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].Path != "docs/guide.md" || matches[0].Line != 3 {
		t.Fatalf("unexpected grep matches: %+v", matches)
	}
}

func TestCommandRegistryDisablesUnavailableActions(t *testing.T) {
	a := &app{} // no open repository
	if a.runCommandByID("quick-open") {
		t.Fatal("disabled quick-open must not run when no repo is open")
	}
	if a.runCommandByID("refresh") {
		t.Fatal("disabled refresh must not run when no repo is open")
	}
	if formatShortcutDisplay("CmdOrCtrl+K") == "" {
		t.Fatal("shortcut display must be non-empty")
	}
}
