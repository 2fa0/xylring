package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLineStageUnstageAndHunkDiscard(t *testing.T) {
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
		return string(out)
	}
	run("init", "-b", "main")
	run("config", "user.name", "Alice")
	run("config", "user.email", "alice@example.com")

	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	var baseLines []string
	for i := 1; i <= 20; i++ {
		baseLines = append(baseLines, "line"+string(rune('A'+i-1)))
	}
	write("a.txt", strings.Join(baseLines, "\n")+"\n")
	run("add", "a.txt")
	run("commit", "-m", "initial")

	// Pre-stage one unrelated change (line 1) AND create two unstaged hunks (near line 3 and line 18).
	stagedLines := append([]string{}, baseLines...)
	stagedLines[0] = "staged-header"
	write("a.txt", strings.Join(stagedLines, "\n")+"\n")
	run("add", "a.txt")

	workLines := append([]string{}, stagedLines...)
	workLines[2] = "edit-one"
	workLines[3] = "edit-two"
	workLines[17] = "hunk-two-edit"
	workContent := strings.Join(workLines, "\n") + "\n"
	write("a.txt", workContent)

	// 1. Stage ONLY the first changed line pair in hunk 0 ("edit-one"), leaving "edit-two" unstaged.
	patch, err := readIndexPatch(ctx, dir, "a.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	hunks, err := splitPatch(patch)
	if err != nil {
		t.Fatal(err)
	}
	if len(hunks) != 2 {
		t.Fatalf("got %d hunks, want 2:\n%s", len(hunks), patch)
	}
	lines0 := parseHunkLines(hunks[0])
	selected := map[int]bool{}
	for _, l := range lines0 {
		if l.kind == '-' && l.text == "lineC" || l.kind == '+' && l.text == "edit-one" {
			selected[l.index] = true
		}
	}
	if err := applyIndexLines(ctx, dir, "a.txt", patch, false, 0, selected); err != nil {
		t.Fatalf("stage selected lines failed: %v", err)
	}
	indexContent := run("show", ":a.txt")
	if !strings.Contains(indexContent, "staged-header") {
		t.Fatalf("pre-staged line lost:\n%s", indexContent)
	}
	if !strings.Contains(indexContent, "edit-one") || strings.Contains(indexContent, "edit-two") {
		t.Fatalf("line-stage produced wrong index:\n%s", indexContent)
	}
	if read("a.txt") != workContent {
		t.Fatalf("worktree changed unexpectedly after line stage")
	}

	// 2. Unstage ONLY "edit-one" (keeping "staged-header" staged and worktree intact).
	cachedPatch, err := readIndexPatch(ctx, dir, "a.txt", true)
	if err != nil {
		t.Fatal(err)
	}
	cachedHunks, err := splitPatch(cachedPatch)
	if err != nil {
		t.Fatal(err)
	}
	unstageSel := map[int]bool{}
	for _, l := range parseHunkLines(cachedHunks[0]) {
		if l.kind == '-' && l.text == "lineC" || l.kind == '+' && l.text == "edit-one" {
			unstageSel[l.index] = true
		}
	}
	if err := applyIndexLines(ctx, dir, "a.txt", cachedPatch, true, 0, unstageSel); err != nil {
		t.Fatalf("unstage selected lines failed: %v", err)
	}
	indexAfterUnstage := run("show", ":a.txt")
	if !strings.Contains(indexAfterUnstage, "staged-header") || strings.Contains(indexAfterUnstage, "edit-one") || !strings.Contains(indexAfterUnstage, "lineC") {
		t.Fatalf("line-unstage produced wrong index:\n%s", indexAfterUnstage)
	}
	if read("a.txt") != workContent {
		t.Fatalf("worktree changed unexpectedly after line unstage")
	}

	// 3. Discard hunk 1 ONLY; verify hunk 0 and index stay untouched.
	patchBeforeDiscard, err := readIndexPatch(ctx, dir, "a.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyWorktreeHunkDiscard(ctx, dir, "a.txt", patchBeforeDiscard, 1, nil); err != nil {
		t.Fatalf("hunk discard failed: %v", err)
	}
	afterDiscard := read("a.txt")
	if strings.Contains(afterDiscard, "hunk-two-edit") || !strings.Contains(afterDiscard, "edit-one") || !strings.Contains(afterDiscard, "edit-two") {
		t.Fatalf("hunk discard produced wrong worktree:\n%s", afterDiscard)
	}
	if run("show", ":a.txt") != indexAfterUnstage {
		t.Fatalf("hunk discard modified the index")
	}

	// 4. Concurrent modification guard: file modified after preview -> abort discard.
	stalePatch, err := readIndexPatch(ctx, dir, "a.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	write("a.txt", afterDiscard+"concurrent-edit\n")
	err = applyWorktreeHunkDiscard(ctx, dir, "a.txt", stalePatch, 0, nil)
	if !errors.Is(err, errDiscardTargetChanged) {
		t.Fatalf("expected errDiscardTargetChanged, got %v", err)
	}
	if !strings.Contains(read("a.txt"), "concurrent-edit") {
		t.Fatalf("concurrent edit was lost")
	}
}

func TestSplitPatchOnDemandAndSpecialCases(t *testing.T) {
	// Single hunk reuses original string without copying.
	single := "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1,1 +1,1 @@\n-old\n\\ No newline at end of file\n+new\n\\ No newline at end of file\n"
	hunks, err := splitPatch(single)
	if err != nil || len(hunks) != 1 {
		t.Fatalf("single hunk: len=%d err=%v", len(hunks), err)
	}
	if hunks[0].patch != single || hunks[0].fullPatch() != single {
		t.Fatalf("single hunk should reuse original patch")
	}
	built, err := buildLinePatch(hunks[0], nil, false)
	if err != nil || built != single {
		t.Fatalf("single hunk buildLinePatch: %q %v", built, err)
	}

	// Multiple hunks do not eagerly materialize h.patch, and fullPatch preserves no-newline marker.
	header := "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n"
	body1 := "@@ -1,1 +1,1 @@\n-a\n+b\n"
	body2 := "@@ -10,1 +10,1 @@\n-old\n\\ No newline at end of file\n+new\n\\ No newline at end of file\n"
	multi := header + body1 + body2
	hunks, err = splitPatch(multi)
	if err != nil || len(hunks) != 2 {
		t.Fatalf("multi hunk: len=%d err=%v", len(hunks), err)
	}
	for i, h := range hunks {
		if h.patch != "" {
			t.Fatalf("hunk %d unexpectedly prebuilt full patch", i)
		}
	}
	if hunks[0].fullPatch() != header+body1 {
		t.Fatalf("hunk 0 fullPatch mismatch: %q", hunks[0].fullPatch())
	}
	if hunks[1].fullPatch() != header+body2 {
		t.Fatalf("hunk 1 fullPatch mismatch: %q", hunks[1].fullPatch())
	}
	// Selecting only the '+' line in hunk 1 keeps its trailing no-newline marker and turns '-' into context.
	lines1 := parseHunkLines(hunks[1])
	sel := map[int]bool{}
	for _, l := range lines1 {
		if l.kind == '+' {
			sel[l.index] = true
		}
	}
	partial, err := buildLinePatch(hunks[1], sel, false)
	if err != nil {
		t.Fatalf("partial buildLinePatch failed: %v", err)
	}
	if !strings.Contains(partial, " old\n\\ No newline at end of file\n+new\n\\ No newline at end of file\n") {
		t.Fatalf("unexpected partial patch: %q", partial)
	}

	// Binary, rename, new/deleted file, and mode changes remain rejected.
	for name, meta := range map[string]string{
		"binary":  "GIT binary patch\n",
		"rename":  "rename from old.txt\nrename to new.txt\n",
		"new":     "new file mode 100644\n",
		"deleted": "deleted file mode 100644\n",
		"mode":    "old mode 100644\nnew mode 100755\n",
	} {
		if _, err := splitPatch("diff --git a/a b/a\n" + meta + "@@ -1 +1 @@\n+x\n"); err == nil {
			t.Fatalf("%s patch should be rejected", name)
		}
	}
}

func TestOperationReleasePatch(t *testing.T) {
	d := repoOperation{
		action:        "审阅并暂存",
		patch:         "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n+x\n",
		hunkChoice:    "@@ -1 +1 @@",
		output:        "preview",
		selectedLines: map[int]bool{0: true},
	}
	var err error
	d.hunks, err = splitPatch(d.patch)
	if err != nil {
		t.Fatal(err)
	}
	d.releasePatch()
	if d.patch != "" || d.hunks != nil || d.selectedLines != nil || d.hunkChoice != "" || d.output != "" {
		t.Fatalf("releasePatch left references behind: %+v", d)
	}

	other := repoOperation{action: "设置身份", output: "keep"}
	other.releasePatch()
	if other.output != "keep" {
		t.Fatalf("releasePatch cleared non-review output: %q", other.output)
	}
}

func makePatchWithHunks(hunkCount, totalLines int) string {
	var b strings.Builder
	b.WriteString("diff --git a/a b/a\n--- a/a\n+++ b/a\n")
	perHunk := max(1, totalLines/hunkCount)
	rem := totalLines - perHunk*hunkCount
	lineNo := 1
	for h := range hunkCount {
		n := perHunk
		if h == hunkCount-1 {
			n += rem
		}
		fmt.Fprintf(&b, "@@ -1,0 +%d,%d @@\n", lineNo, n)
		b.WriteString(strings.Repeat("+abcdefghijklmnop\n", n))
		lineNo += n + 10
	}
	return b.String()
}

func BenchmarkSplitPatchByHunkCount(b *testing.B) {
	for _, hunks := range []int{1, 10, 100} {
		patch := makePatchWithHunks(hunks, 20000)
		b.Run(fmt.Sprintf("hunks=%d", hunks), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(patch)))
			b.ResetTimer()
			for range b.N {
				if _, err := splitPatch(patch); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkBuildSelectedHunkPatch(b *testing.B) {
	for _, hunkCount := range []int{1, 10, 100} {
		patch := makePatchWithHunks(hunkCount, 20000)
		hunks, err := splitPatch(patch)
		if err != nil {
			b.Fatal(err)
		}
		target := hunks[len(hunks)/2]
		b.Run(fmt.Sprintf("hunks=%d", hunkCount), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(target.header) + len(target.body)))
			b.ResetTimer()
			for range b.N {
				if _, err := buildLinePatch(target, nil, false); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
