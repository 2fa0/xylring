package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyPathAndLineFormat(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "demo-app")
	f := fileChange{status: "R", oldPath: "old/a.go", path: "new/b.go"}

	if got := formatDiffLocation(repo, f, diffPathOld, 12, false); got != "old/a.go:12" {
		t.Fatalf("old rel = %q, want old/a.go:12", got)
	}
	if got := formatDiffLocation(repo, f, diffPathNew, 34, false); got != "new/b.go:34" {
		t.Fatalf("new rel = %q, want new/b.go:34", got)
	}
	wantAbs := filepath.Join(repo, filepath.FromSlash("old/a.go")) + ":12"
	if got := formatDiffLocation(repo, f, diffPathOld, 12, true); got != wantAbs {
		t.Fatalf("old abs = %q, want %q", got, wantAbs)
	}
	p, line := parseFileJumpTarget("src/main.go:42")
	if p != "src/main.go" || line != 42 {
		t.Fatalf("parseFileJumpTarget = (%q, %d), want (src/main.go, 42)", p, line)
	}
	p, line = parseFileJumpTarget("src/main.go")
	if p != "src/main.go" || line != 0 {
		t.Fatalf("parseFileJumpTarget plain = (%q, %d), want (src/main.go, 0)", p, line)
	}
}

func TestReflogRecoveryBranchPreservesWorktree(t *testing.T) {
	ctx := context.Background()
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
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("app.txt", "v1\n")
	run("add", "app.txt")
	run("commit", "-m", "first")
	first := run("rev-parse", "HEAD")

	write("app.txt", "v2\n")
	run("add", "app.txt")
	run("commit", "-m", "second")
	second := run("rev-parse", "HEAD")

	// Reset back to first commit; second is now only reachable via reflog.
	run("reset", "--hard", first)
	// Add staged and unstaged changes that must remain untouched.
	write("staged.txt", "keep-staged\n")
	run("add", "staged.txt")
	write("dirty.txt", "keep-dirty\n")

	entries, err := listReflog(ctx, dir, 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if e.hash == second {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("lost commit %s not found in reflog: %+v", second, entries)
	}
	if err := createRecoveryBranchFromReflog(ctx, dir, "recover/second", second); err != nil {
		t.Fatalf("createRecoveryBranchFromReflog failed: %v", err)
	}
	if got := run("rev-parse", "recover/second"); got != second {
		t.Fatalf("recover/second = %s, want %s", got, second)
	}
	if got := run("rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Fatalf("HEAD branch changed to %s", got)
	}
	if got := run("rev-parse", "HEAD"); got != first {
		t.Fatalf("HEAD commit changed to %s", got)
	}
	if got := run("show", ":staged.txt"); got != "keep-staged" {
		t.Fatalf("index changed: %q", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, "dirty.txt"))
	if err != nil || string(b) != "keep-dirty\n" {
		t.Fatalf("dirty file changed: %q err=%v", string(b), err)
	}
}

func TestInlineBlameIgnoreWhitespaceAndRenames(t *testing.T) {
	ctx := context.Background()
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
	if err := os.WriteFile(filepath.Join(dir, "old.go"), []byte("package main\nfunc hello() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "old.go")
	run("commit", "-m", "add old.go")
	origHash := run("rev-parse", "HEAD")

	// Rename old.go -> new.go and adjust whitespace only on line 2.
	run("mv", "old.go", "new.go")
	run("commit", "-m", "rename to new.go")
	run("config", "user.name", "Bob")
	run("config", "user.email", "bob@example.com")
	if err := os.WriteFile(filepath.Join(dir, "new.go"), []byte("package main\nfunc  hello()  {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "new.go")
	run("commit", "-m", "whitespace tweak")
	wsHash := run("rev-parse", "HEAD")

	// Without -w: line 2 points to whitespace commit.
	lines, err := queryInlineBlame(ctx, dir, "HEAD", "new.go", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[1].hash != wsHash {
		t.Fatalf("without -w expected %s on line 2, got %+v", wsHash, lines)
	}

	// With -w and rename tracking: line 2 traces back to origHash in old.go.
	linesWS, err := queryInlineBlame(ctx, dir, "HEAD", "new.go", true, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(linesWS) != 2 || linesWS[1].hash != origHash || linesWS[1].origPath != "old.go" {
		t.Fatalf("with -w -M -C expected %s (old.go) on line 2, got %+v", origHash, linesWS)
	}
}
