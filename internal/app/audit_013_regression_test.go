package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestDiscardUntrackedDirPreservesIgnoredAndNestedRepo(t *testing.T) {
	dir, git := initTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".gitignore")
	git("commit", "-m", "init")

	targetDir := filepath.Join(dir, "scratch")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "demo.txt"), []byte("drop me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "keep.local"), []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(targetDir, "nested-repo")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	runCmd := func(work string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = work
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runCmd(nested, "init")
	if err := os.WriteFile(filepath.Join(nested, "inside.txt"), []byte("nested\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := discardFile(context.Background(), dir, fileChange{path: "scratch/", extra: "未跟踪"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "demo.txt")); !os.IsNotExist(err) {
		t.Fatalf("demo.txt should have been removed: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(targetDir, "keep.local")); err != nil || string(b) != "keep me\n" {
		t.Fatalf("ignored file damaged: %q err=%v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(nested, "inside.txt")); err != nil || string(b) != "nested\n" {
		t.Fatalf("nested repo damaged: %q err=%v", b, err)
	}
}

func TestDiscardPlanRejectsChangedTargets(t *testing.T) {
	t.Run("tracked replaced by directory", func(t *testing.T) {
		dir, git := initTestRepo(t)
		p := filepath.Join(dir, "app.txt")
		os.WriteFile(p, []byte("base\n"), 0o600)
		git("add", "app.txt")
		git("commit", "-m", "base")
		os.WriteFile(p, []byte("dirty\n"), 0o600)

		plan, err := prepareDiscardPlan(context.Background(), dir, fileChange{path: "app.txt"})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(p, filepath.Join(dir, "app.txt.bak")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "new.txt"), []byte("precious\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := executeDiscardPlan(context.Background(), dir, plan); !errors.Is(err, errDiscardTargetChanged) {
			t.Fatalf("expected target changed error, got %v", err)
		}
		if b, err := os.ReadFile(filepath.Join(p, "new.txt")); err != nil || string(b) != "precious\n" {
			t.Fatalf("new directory contents lost: %q err=%v", b, err)
		}
	})

	t.Run("tracked content modified", func(t *testing.T) {
		dir, git := initTestRepo(t)
		p := filepath.Join(dir, "app.txt")
		os.WriteFile(p, []byte("base\n"), 0o600)
		git("add", "app.txt")
		git("commit", "-m", "base")
		os.WriteFile(p, []byte("v1\n"), 0o600)

		plan, err := prepareDiscardPlan(context.Background(), dir, fileChange{path: "app.txt"})
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(p, []byte("v2\n"), 0o600)
		if err := executeDiscardPlan(context.Background(), dir, plan); !errors.Is(err, errDiscardTargetChanged) {
			t.Fatalf("expected target changed error, got %v", err)
		}
	})

	t.Run("tracked staged after prompt", func(t *testing.T) {
		dir, git := initTestRepo(t)
		p := filepath.Join(dir, "app.txt")
		os.WriteFile(p, []byte("base\n"), 0o600)
		git("add", "app.txt")
		git("commit", "-m", "base")
		os.WriteFile(p, []byte("dirty\n"), 0o600)

		plan, err := prepareDiscardPlan(context.Background(), dir, fileChange{path: "app.txt"})
		if err != nil {
			t.Fatal(err)
		}
		git("add", "app.txt")
		if err := executeDiscardPlan(context.Background(), dir, plan); !errors.Is(err, errDiscardTargetChanged) {
			t.Fatalf("expected target changed error, got %v", err)
		}
	})

	t.Run("untracked dir gains new file", func(t *testing.T) {
		dir, git := initTestRepo(t)
		git("commit", "--allow-empty", "-m", "base")
		sub := filepath.Join(dir, "sub")
		os.MkdirAll(sub, 0o755)
		os.WriteFile(filepath.Join(sub, "a.txt"), []byte("a\n"), 0o600)

		plan, err := prepareDiscardPlan(context.Background(), dir, fileChange{path: "sub/", extra: "未跟踪"})
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(sub, "b.txt"), []byte("b\n"), 0o600)
		if err := executeDiscardPlan(context.Background(), dir, plan); !errors.Is(err, errDiscardTargetChanged) {
			t.Fatalf("expected target changed error, got %v", err)
		}
		if _, err := os.Stat(filepath.Join(sub, "b.txt")); err != nil {
			t.Fatalf("new file deleted: %v", err)
		}
	})
}

func TestWorktreeStatusDetectsStagedOnlyChange(t *testing.T) {
	dir, git := initTestRepo(t)
	p := filepath.Join(dir, "file.txt")
	os.WriteFile(p, []byte("base\n"), 0o600)
	git("add", "file.txt")
	git("commit", "-m", "base")

	os.WriteFile(p, []byte("first\n"), 0o600)
	git("add", "file.txt")
	os.WriteFile(p, []byte("working\n"), 0o600)
	before, cache, err := pollWorktreeStatus(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(p, []byte("other\n"), 0o600)
	git("add", "file.txt")
	os.WriteFile(p, []byte("working\n"), 0o600)
	after, _, err := pollWorktreeStatus(context.Background(), dir, cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 1 || len(after) != 1 {
		t.Fatalf("unexpected file counts: %d %d", len(before), len(after))
	}
	if before[0].indexVersion == after[0].indexVersion {
		t.Fatalf("indexVersion did not change on staged replacement: %q", before[0].indexVersion)
	}
	tab := newTab(1, dir)
	tab.reviewCtx = "worktree"
	tab.worktreeFiles = before
	rows := expandWorktreeRows(before)
	if len(rows) != 2 {
		t.Fatal("expected both sides")
	}
	tab.setCompareFiles(rows)
	for _, row := range rows {
		tab.toggleFileReviewed(row.rowKey())
	}
	tab.toggleFileReviewed("unrelated")
	(&app{}).applyWorktree(tab, after)
	for _, row := range rows {
		if tab.fileViewed(row.rowKey()) {
			t.Fatal("stale review", row.rowKey())
		}
	}
	if !tab.fileViewed("unrelated") {
		t.Fatal("cleared unrelated review")
	}
}

func TestBoardDraftSurvivesFailureAndStaysScoped(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XYLRING_BOARD_DIR", filepath.Join(dir, "board"))
	oldConfig := userConfigDir
	userConfigDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { userConfigDir = oldConfig })

	updates := make(chan func(), 16)
	a := &app{
		persist:  true,
		dispatch: func(fn func()) { updates <- fn },
	}
	drain := func() {
		if a.board.jobTail != nil {
			<-a.board.jobTail
		}
		for {
			select {
			case fn := <-updates:
				fn()
			default:
				return
			}
		}
	}
	a.board.file = boardFile{
		Version:    1,
		NextSeq:    2,
		InstanceID: "board-alpha",
		Tasks:      []boardTask{{ID: "T-1", Title: "before", Description: "old desc", Status: boardTodo}},
	}
	a.board.loaded = true
	a.selectBoardTask("T-1")
	a.board.titleDraft = "new draft"
	a.board.descDraft = "new desc"

	// Corrupt the board file on disk so saving fails.
	boardPath, err := boardConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(boardPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boardPath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.closeBoardDrawer()
	drain()
	if !a.hasFailedBoardDrafts() {
		t.Fatal("failed draft was not retained")
	}
	if a.quitBusy() == "" {
		t.Fatal("close guard did not report unsaved board draft")
	}

	// Reopening the same task restores the unsaved draft.
	a.selectBoardTask("T-1")
	if a.board.titleDraft != "new draft" || a.board.descDraft != "new desc" {
		t.Fatalf("draft lost after reopen: %q / %q", a.board.titleDraft, a.board.descDraft)
	}

	// A broken recovery file must not prevent saving the next draft.
	recovery, err := configFile("board-drafts-recovery.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recovery, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.restoreBoardDrafts(); err == nil {
		t.Fatal("expected corrupt recovery error")
	}
	// Simulate a final save with a stopped window loop. No callback is drained.
	a.win = &mygo.Window{}
	a.board.titleDraft = "latest"
	a.commitBoardDrafts()
	a.closed = true
	a.finishBoardWrites()
	restarted := &app{persist: true}
	if err := restarted.restoreBoardDrafts(); err != nil {
		t.Fatal(err)
	}
	restarted.board.file = a.board.file
	restarted.board.loaded = true
	restarted.selectBoardTask("T-1")
	if restarted.board.titleDraft != "latest" || restarted.board.descDraft != "new desc" {
		t.Fatal("lost final draft after restart")
	}
	if err := writeJSON(boardPath, restarted.board.file); err != nil {
		t.Fatal(err)
	}
	if result := restarted.commitBoardDrafts(); result == nil || *result != nil {
		t.Fatalf("retry failed: %v", restarted.banner)
	}
	if restarted.hasFailedBoardDrafts() {
		t.Fatal("successful retry retained failed draft")
	}
	if b, err := os.ReadFile(recovery); err != nil || string(b) != "{broken" {
		t.Fatal("corrupt board backup changed")
	}
	again := &app{}
	if err := again.restoreBoardDrafts(); err == nil || again.hasFailedBoardDrafts() {
		t.Fatal("stale recovery after retry", err)
	}

	// Switching to a different board with the same task ID must not leak the draft.
	a.board.file.InstanceID = "board-beta"
	a.selectBoardTask("T-1")
	if a.board.titleDraft != "before" {
		t.Fatalf("draft leaked to another board instance: %q", a.board.titleDraft)
	}
}

func TestSessionLoadFailurePreservesOriginalFile(t *testing.T) {
	dir := t.TempDir()
	oldConfig := userConfigDir
	userConfigDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { userConfigDir = oldConfig })

	sessionPath, err := configFile("session.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o755); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"Repos":[{"Path":"~/projects/demo-app","Draft":"precious draft"}`)
	if err := os.WriteFile(sessionPath, original, 0o600); err != nil {
		t.Fatal(err)
	}

	a := &app{persist: true, restoreDisabled: true}
	a.restoreSessionWithRepos(false)
	if a.sessionLoadKind != sessionDecodeError {
		t.Fatalf("loadKind = %v, want decode error", a.sessionLoadKind)
	}
	a.tabs = append(a.tabs, newTab(1, "/home/alice/projects/demo-app"))
	a.tabs[0].commitMsg = "new input"
	a.sessionDirty = true
	a.flushSessionOnClose()
	if a.sessionDone != nil {
		<-a.sessionDone
	}

	got, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("corrupt session.json was overwritten: %q", got)
	}
	recoveryPath, err := configFile("session-recovery.json")
	if err != nil {
		t.Fatal(err)
	}
	recBytes, err := os.ReadFile(recoveryPath)
	if err != nil || !strings.Contains(string(recBytes), "new input") {
		t.Fatalf("recovery file missing new input: %q err=%v", recBytes, err)
	}

	restarted := &app{persist: true, restoreDisabled: true}
	restarted.restoreSessionWithRepos(false)
	if len(restarted.preservedRepos) != 1 || restarted.preservedRepos[0].Draft != "new input" {
		t.Fatal("missing draft on restart")
	}
	restarted.flushSessionOnClose()
	if restarted.sessionDone != nil {
		<-restarted.sessionDone
	}
	if got, err := os.ReadFile(sessionPath); err != nil || !bytes.Equal(got, original) {
		t.Fatal("original changed on second exit")
	}
	if err := os.WriteFile(recoveryPath, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	next := &app{persist: true}
	next.restoreSessionWithRepos(false)
	next.tabs = append(next.tabs, newTab(1, "/home/alice/projects/demo-app"))
	next.tabs[0].commitMsg = "third input"
	next.flushSessionOnClose()
	if next.sessionDone != nil {
		<-next.sessionDone
	}
	if s := loadSession(); len(s.Repos) != 1 || s.Repos[0].Draft != "third input" {
		t.Fatal("second recovery not restored")
	}
	if b, _ := os.ReadFile(recoveryPath); string(b) != "{broken" {
		t.Fatal("damaged backup overwritten")
	}

	// Missing session (first launch) is still allowed to create session.json.
	dir2 := t.TempDir()
	userConfigDir = func() (string, error) { return dir2, nil }
	_, kind, err := loadSessionDetailed()
	if kind != sessionMissing || err != nil {
		t.Fatalf("missing session got kind=%v err=%v", kind, err)
	}
}

func TestCreateBranchCheckoutConflictKeepsBranchUnchanged(t *testing.T) {
	dir, git := initTestRepo(t)
	p := filepath.Join(dir, "f.txt")
	os.WriteFile(p, []byte("one\n"), 0o600)
	git("add", "f.txt")
	git("commit", "-m", "first")
	firstHex := strings.TrimSpace(string(git("rev-parse", "HEAD")))
	var first [20]byte
	if _, err := parseHexHash(firstHex, &first); err != nil {
		t.Fatal(err)
	}

	os.WriteFile(p, []byte("two\n"), 0o600)
	git("add", "f.txt")
	git("commit", "-m", "second")
	secondHex := strings.TrimSpace(string(git("rev-parse", "HEAD")))
	git("branch", "feature", secondHex)
	git("checkout", "-B", "main", secondHex)

	// Dirty worktree conflicts with checking out first commit.
	os.WriteFile(p, []byte("local edit\n"), 0o600)
	if err := createBranch(context.Background(), dir, "feature", first, true, true, ""); err == nil {
		t.Fatal("expected checkout conflict error")
	}
	gotFeature := strings.TrimSpace(string(git("rev-parse", "feature")))
	if gotFeature != secondHex {
		t.Fatalf("feature branch moved on failed checkout: got %s, want %s", gotFeature, secondHex)
	}
	gotHead := strings.TrimSpace(string(git("rev-parse", "HEAD")))
	if gotHead != secondHex {
		t.Fatalf("HEAD moved on failed checkout: got %s, want %s", gotHead, secondHex)
	}
}

func parseHexHash(s string, dst *[20]byte) (bool, error) {
	b, err := hexDecode(s)
	if err != nil {
		return false, err
	}
	copy(dst[:], b)
	return true, nil
}

func hexDecode(s string) ([]byte, error) {
	if len(s) != 40 {
		return nil, errors.New("bad hash")
	}
	out := make([]byte, 20)
	for i := 0; i < 20; i++ {
		hi := fromHex(s[i*2])
		lo := fromHex(s[i*2+1])
		if hi > 15 || lo > 15 {
			return nil, errors.New("bad hex")
		}
		out[i] = hi<<4 | lo
	}
	return out, nil
}

func fromHex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	default:
		return 255
	}
}

func TestCLIInstallUninstallAndExitCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix launcher test")
	}
	home := t.TempDir()
	bin1 := filepath.Join(home, ".local", "bin")
	bin2 := filepath.Join(home, "bin")
	cfg := filepath.Join(home, "cfg")
	os.MkdirAll(bin1, 0o755)
	os.MkdirAll(bin2, 0o755)
	origPath := os.Getenv("PATH")
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin1+string(os.PathListSeparator)+bin2)
	oldConfig := userConfigDir
	userConfigDir = func() (string, error) { return cfg, nil }
	t.Cleanup(func() { userConfigDir = oldConfig })

	// Pre-existing custom script must not be overwritten.
	customPath := filepath.Join(bin1, "xylring")
	customContent := "#!/bin/sh\necho Xylring custom\n"
	if err := os.WriteFile(customPath, []byte(customContent), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := installCLITool(); err == nil {
		t.Fatal("installCLITool overwrote custom file")
	}
	if b, _ := os.ReadFile(customPath); string(b) != customContent {
		t.Fatalf("custom file changed: %q", b)
	}

	// Uninstall must keep custom script that only mentions "Xylring".
	if _, err := uninstallCLITool(); err == nil {
		t.Fatal("uninstallCLITool should refuse custom script")
	}
	if _, err := os.Stat(customPath); err != nil {
		t.Fatalf("custom script was deleted: %v", err)
	}

	// A directory at the record path forces the atomic rename to fail.
	os.Remove(customPath)
	record, err := configFile("cli-install.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(record, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := installCLITool(); err == nil {
		t.Fatal("ignored record failure")
	}
	if _, err := os.Stat(customPath); !os.IsNotExist(err) {
		t.Fatal("orphaned launcher")
	}
	legacy := []byte(generateCLIScriptContent("demo.app", "demo"))
	if err := os.WriteFile(customPath, legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := installCLITool(); err == nil {
		t.Fatal("ignored update record failure")
	}
	if got, err := os.ReadFile(customPath); err != nil || !bytes.Equal(got, legacy) {
		t.Fatal("original launcher changed")
	}
	if info, err := os.Stat(customPath); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("permissions changed")
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(customPath); err != nil {
		t.Fatal(err)
	}

	// Fresh install + repeat install + clean uninstall.
	installed, err := installCLITool()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := installCLITool(); err != nil {
		t.Fatalf("repeat install failed: %v", err)
	}
	// Modifying installed launcher blocks uninstall.
	orig, _ := os.ReadFile(installed)
	os.WriteFile(installed, append(orig, []byte("\n# user edit\n")...), 0o755)
	if _, err := uninstallCLITool(); err == nil {
		t.Fatal("uninstallCLITool deleted user-modified launcher")
	}
	// Restore original launcher and uninstall cleanly.
	os.WriteFile(installed, orig, 0o755)
	if _, err := uninstallCLITool(); err != nil {
		t.Fatalf("uninstall failed: %v", err)
	}
	if _, err := os.Stat(installed); !os.IsNotExist(err) {
		t.Fatalf("launcher still exists: %v", err)
	}

	// N-08: macOS launcher propagates open exit code for both empty and path args.
	if runtime.GOOS == "darwin" {
		fakeDir := t.TempDir()
		appDir := filepath.Join(fakeDir, "Xylring.app")
		os.MkdirAll(appDir, 0o755)
		os.WriteFile(filepath.Join(fakeDir, "open"), []byte("#!/bin/sh\nexit 17\n"), 0o755)
		script := filepath.Join(fakeDir, "launcher")
		os.WriteFile(script, []byte(generateCLIScriptContent(appDir, filepath.Join(appDir, "Contents", "MacOS", "Xylring"))), 0o755)
		for _, args := range [][]string{nil, {fakeDir}} {
			cmd := exec.Command(script, args...)
			cmd.Env = append(os.Environ(), "PATH="+fakeDir+string(os.PathListSeparator)+origPath)
			out, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 17 {
				t.Fatalf("launcher args=%v exit code = %v, want 17; out=%s", args, err, out)
			}
		}
	}
}

func TestCLIHelpDistinguishesHumanAndAIStamp(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	printCLIHelp()
	w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	text := string(out)
	if !strings.Contains(text, "--agent human") || !strings.Contains(text, "--agent NAME --model NAME") {
		t.Fatalf("help output missing separate human/AI stamp forms:\n%s", text)
	}
}

func TestAnnualRepoLabelsUniqueSuffix(t *testing.T) {
	labels := annualRepoLabels([]string{"/root/a/demo/web-app", "/root/b/demo/web-app"})
	if labels[1] == labels[2] {
		t.Fatalf("duplicate labels generated: %v", labels)
	}
	if labels[1] != "a/demo/web-app" || labels[2] != "b/demo/web-app" {
		t.Fatalf("unexpected labels: %v", labels)
	}
}

func TestAgentProvenanceSearchMatchesAliasesAndCanonical(t *testing.T) {
	q := historyQuery{kind: "Agent", term: "GitHub Copilot"}
	if !q.matchesProvenance(provenance{Agent: "copilot"}) {
		t.Fatal("alias copilot did not match GitHub Copilot")
	}
	if !q.matchesProvenance(provenance{Agent: "GitHub Copilot"}) {
		t.Fatal("canonical GitHub Copilot did not match")
	}
	if q.matchesProvenance(provenance{Agent: "Codex"}) {
		t.Fatal("unrelated agent matched")
	}
}

func TestFileTreeKeepsBackslashAndSlashSeparate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("backslash is separator on windows")
	}
	files := []fileChange{
		{path: "demo/a", status: "A"},
		{path: `demo\a`, status: "A"},
	}
	tree := buildFilteredFileTree(files, []int{0, 1}, true)
	var leafCount int
	for _, n := range tree.nodes {
		if !n.dir {
			leafCount++
		}
	}
	if leafCount != 2 {
		t.Fatalf("tree leaf count = %d, want 2", leafCount)
	}
	list := buildFilteredFileTree(files, []int{0, 1}, false)
	if len(list.roots) != 2 {
		t.Fatalf("list root count = %d, want 2", len(list.roots))
	}
}

func TestOpenWorktreeFileAllowsDoubleDotPrefix(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "..demo")
	if err := os.WriteFile(p, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, _, _, err := openWorktreeFile(dir, "..demo")
	if err != nil || f == nil {
		t.Fatalf("..demo rejected: f=%v err=%v", f, err)
	}
	f.Close()
	if _, _, _, err := openWorktreeFile(dir, "../escape"); err == nil {
		t.Fatal("outside path was accepted")
	}
}
