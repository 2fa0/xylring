package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/2fa0/xylring/internal/uikit"
	"github.com/egoist/mygo/ui"
)

func TestFileRowStageClickDoesNotOpenDiffAndRightClickTargetsExactRowKey(t *testing.T) {
	dir, git := initTestRepo(t)
	bothPath := filepath.Join(dir, "both.txt")
	otherPath := filepath.Join(dir, "other.txt")
	os.WriteFile(bothPath, []byte("base\n"), 0o600)
	os.WriteFile(otherPath, []byte("other-base\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "base")

	// Create both staged and unstaged changes for both.txt, plus unstaged other.txt.
	os.WriteFile(bothPath, []byte("staged\n"), 0o600)
	git("add", "both.txt")
	os.WriteFile(bothPath, []byte("staged\nunstaged\n"), 0o600)
	os.WriteFile(otherPath, []byte("other-edit\n"), 0o600)

	for _, fileView := range []int{0, 1} {
		for _, size := range [][2]int{{1200, 800}, {860, 560}} {
			name := fmt.Sprintf("view%d-%dx%d", fileView, size[0], size[1])
			t.Run(name, func(t *testing.T) {
				tab := newTab(1, dir)
				updates := make(chan func(), 64)
				a := &app{tabs: []*repoTab{tab}, fileView: fileView, dispatch: func(fn func()) { updates <- fn }}
				defer tab.cancel()
				a.reload(tab)
				waitUpdates(t, updates, func() bool { return !tab.loading })
				a.showWorktree(tab)
				waitUpdates(t, updates, func() bool { return !tab.compareLoading })

				// Select staged both.txt first, without opening Diff.
				stagedIdx := -1
				unstagedIdx := -1
				for i, f := range tab.compareFiles {
					if f.path == "both.txt" && f.side == sideStaged {
						stagedIdx = i
					}
					if f.path == "both.txt" && f.side == sideUnstaged {
						unstagedIdx = i
					}
				}
				if stagedIdx < 0 || unstagedIdx < 0 {
					t.Fatalf("expected both staged and unstaged rows for both.txt: %+v", tab.compareFiles)
				}
				tab.fileSel = stagedIdx
				tab.diffOpen = false

				tt := ui.NewTester(a.view, float32(size[0]), float32(size[1]))
				defer retireTester(tt)
				tt.Frame()

				// Right-click unstaged both.txt while staged both.txt is selected:
				// menu must correspond to the unstaged row ("暂存文件"), not staged ("取消暂存").
				unstagedLabel := tab.compareFiles[unstagedIdx].rowLabel()
				if err := tt.RightClick(unstagedLabel); err != nil {
					t.Fatalf("right click unstaged row %q failed: %v", unstagedLabel, err)
				}
				menu := tt.Menu()
				if !slices.Contains(menu, "暂存文件") || slices.Contains(menu, "取消暂存") {
					t.Fatalf("right click on unstaged row showed wrong menu: %v", menu)
				}

				// Simulate a background refresh removing the unstaged row while the menu is open:
				// choosing "暂存文件" must cancel cleanly without starting a write on another file.
				savedFiles := append([]fileChange(nil), tab.compareFiles...)
				tab.setCompareFiles(slices.Delete(append([]fileChange(nil), savedFiles...), unstagedIdx, unstagedIdx+1))
				if err := tt.ChooseMenuItem("暂存文件"); err != nil {
					t.Fatalf("choose stale menu item failed: %v", err)
				}
				if tab.commitBusy {
					t.Fatal("stale context menu item should cancel cleanly after target row disappeared")
				}
				tab.setCompareFiles(savedFiles)
				tt.Frame()

				// Clicking the stage checkbox on unstaged both.txt must NOT open Diff.
				beforeDiffOpen := tab.diffOpen
				if err := tt.Click("暂存文件"); err != nil {
					t.Fatalf("click stage checkbox failed: %v", err)
				}
				tt.Frame()
				if tab.diffOpen != beforeDiffOpen {
					t.Fatalf("clicking stage checkbox unexpectedly toggled diffOpen: %v -> %v", beforeDiffOpen, tab.diffOpen)
				}
				// Wait for the stage operation to finish and restore repo state for next subtest.
				waitUpdates(t, updates, func() bool { return !tab.commitBusy && !a.repoStageQueueBusy(tab) && !tab.compareLoading })
				git("reset", "HEAD", "--", "both.txt")
				os.WriteFile(bothPath, []byte("staged\n"), 0o600)
				git("add", "both.txt")
				os.WriteFile(bothPath, []byte("staged\nunstaged\n"), 0o600)
			})
		}
	}
}

func TestNarrowDiffHeaderKeepsActionButtonsInsideWindow(t *testing.T) {
	tab := newTab(1, "/repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{{hash: hashN(1), author: "Ada", subject: "test", when: 1700000000}}
	tab.graph.add(&tab.commits[0])
	tab.inspecting = hashN(1)
	tab.compareFiles = []fileChange{{
		status: "M",
		path:   "very/deeply/nested/directory/structure/with_an_extremely_long_filename_that_should_truncate_cleanly.go",
	}}
	tab.fileSel = 0
	tab.nav.pushReview(
		reviewSource{kind: reviewSourceCommit, to: hashN(1)},
		reviewFileTarget{path: tab.compareFiles[0].path, view: reviewViewDiff},
		reviewReadingPos{},
		nil,
	)
	tab.reader.view = reviewViewDiff
	tab.reader.diff, tab.reader.simpleDiff = prepareDiff([]byte("a\n"), []byte("b\n"), tab.compareFiles[0].path)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

	tt := ui.NewTester(a.view, 860, 560)
	defer retireTester(tt)
	tt.Frame()

	for _, label := range []string{"后退", "前进", "Diff", "源码", "Blame"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing toolbar button %q", label)
		}
		if r.X < 0 || r.X+r.W > 861 || r.Y < 0 || r.Y+r.H > 561 {
			t.Fatalf("toolbar button %q pushed outside 860x560 window: %+v", label, r)
		}
	}
}

func TestCommitEligibilityAndShortcutUnified(t *testing.T) {
	tab := newTab(1, "/repo")
	tab.loaded = true
	tab.branch = "main"
	tab.head = hashN(1)
	tab.worktree = true
	tab.worktreeFiles = []fileChange{{status: "M", indexStatus: 'M', path: "a.go", side: sideStaged}}
	tab.commitMsg = "feat: polish"
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

	findCmd := func(id string) *appCommand {
		for _, c := range a.appCommands() {
			if c.id == id {
				cp := c
				return &cp
			}
		}
		return nil
	}

	commitCmd := findCmd("commit-worktree")
	if commitCmd == nil {
		t.Fatal("missing commit-worktree command")
	}
	if !a.canCommitWorktree(tab) || !commitCmd.enabled(a) {
		t.Fatal("expected commit-worktree enabled with staged file and message")
	}

	// Empty message disables commit.
	tab.commitMsg = "   "
	if a.canCommitWorktree(tab) || commitCmd.enabled(a) {
		t.Fatal("expected commit-worktree disabled with blank message")
	}
	tab.commitMsg = "feat: polish"

	// No staged files without amend disables commit.
	tab.worktreeFiles = []fileChange{{status: "M", workStatus: 'M', path: "a.go", side: sideUnstaged}}
	if a.canCommitWorktree(tab) || commitCmd.enabled(a) {
		t.Fatal("expected commit-worktree disabled without staged files")
	}
	tab.worktreeFiles = []fileChange{{status: "M", indexStatus: 'M', path: "a.go", side: sideStaged}}

	// Non-worktree contexts (non-worktree review source, source mode, inspecting commit, modal open) disable commit shortcut.
	tab.nav.pushReview(reviewSource{kind: reviewSourceCommit, to: hashN(1)}, reviewFileTarget{path: "a.go", view: reviewViewDiff}, reviewReadingPos{}, nil)
	if a.canCommitWorktree(tab) || commitCmd.enabled(a) {
		t.Fatal("expected commit-worktree disabled inside non-worktree review")
	}
	tab.nav = newReviewNavState(tab.path)
	tab.sourceMode = true
	if a.canCommitWorktree(tab) || commitCmd.enabled(a) {
		t.Fatal("expected commit-worktree disabled in source mode")
	}
	tab.sourceMode = false
	tab.inspecting = hashN(1)
	if a.canCommitWorktree(tab) || commitCmd.enabled(a) {
		t.Fatal("expected commit-worktree disabled while inspecting a commit")
	}
	tab.inspecting = zeroHash
	a.settings.open = true
	if a.canCommitWorktree(tab) || commitCmd.enabled(a) {
		t.Fatal("expected commit-worktree disabled while modal is open")
	}
	a.handleCommitShortcut()
	if tab.commitBusy {
		t.Fatal("handleCommitShortcut should not start commit while modal is open")
	}
}

func TestShortcutsAcrossHomeAndModals(t *testing.T) {
	tab := newTab(1, "/repo")
	tab.loaded = true
	tab.branch = "main"
	a := &app{tabs: []*repoTab{tab}, showHome: true, dispatch: func(func()) {}}

	// On home page, shortcutRepo is nil so repo commands are disabled and Cmd+P does nothing.
	if a.shortcutRepo() != nil {
		t.Fatal("expected shortcutRepo nil on home page")
	}
	for _, cmd := range a.appCommands() {
		if cmd.id == "refresh" || cmd.id == "quick-open" || cmd.id == "commit-worktree" {
			if cmd.enabled != nil && cmd.enabled(a) {
				t.Fatalf("expected repo command %q disabled on home page", cmd.id)
			}
		}
	}
	a.handleFindShortcut(ui.KeyP)
	if a.quickOpenState != nil && a.quickOpenState.open.Peek() {
		t.Fatal("Cmd+P should not open quick-open on home page")
	}
	// Cmd+K still opens command palette on home page.
	a.handleFindShortcut(ui.KeyK)
	if !a.ensureCommandPalette().open.Peek() {
		t.Fatal("expected Cmd+K to open command palette on home page")
	}
	a.ensureCommandPalette().open.Set(false)

	// Modal blocks Cmd+F / Cmd+R.
	a.showHome = false
	a.settings.open = true
	a.handleFindShortcut(ui.KeyF)
	if tab.searchSuggestOpen {
		t.Fatal("Cmd+F should be blocked while settings modal is open")
	}
}

func TestRepeatedCmdFRefocusesAndSelectsBlameFind(t *testing.T) {
	tab := newTab(1, "/repo")
	tab.loaded = true
	tab.branch = "main"
	b := newBlameTabState("/repo", "", "a.go", 1)
	b.lines.Set([]blameLine{{line: 1, text: "hello needle world"}})
	tab.nav.pushReview(
		reviewSource{kind: reviewSourceWorktree},
		reviewFileTarget{path: "a.go", view: reviewViewBlame},
		reviewReadingPos{line: 1},
		nil,
	)
	tab.reader.view = reviewViewBlame
	tab.reader.blame = b
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

	tt := ui.NewTester(a.view, 1200, 800)
	defer retireTester(tt)
	tt.Frame()

	// First Cmd+F opens blame find.
	a.handleFindShortcut(ui.KeyF)
	tt.Frame()
	if !b.findOpen.Peek() {
		t.Fatal("expected blame find bar open after first Cmd+F")
	}
	b.findQuery.Set("needle")
	tt.Frame()

	// Second Cmd+F keeps it open and selects the existing query instead of closing.
	a.handleFindShortcut(ui.KeyF)
	tt.Frame()
	if !b.findOpen.Peek() {
		t.Fatal("repeated Cmd+F should keep blame find bar open")
	}
	start, end := b.findInput.TextSelection()
	if start != 0 || end != len("needle") {
		t.Fatalf("expected repeated Cmd+F to select query [0,%d), got [%d,%d)", len("needle"), start, end)
	}
}

func TestCommandPaletteKeyboardNavSkipsDisabledAndPreservesFocus(t *testing.T) {
	tab := newTab(1, "/repo")
	tab.loaded = true
	tab.branch = "main"
	a := &app{tabs: []*repoTab{tab}, showHome: true, dispatch: func(func()) {}}

	tt := ui.NewTester(a.view, 1200, 800)
	defer retireTester(tt)
	tt.Frame()

	// Open command palette on Home screen where repo commands are disabled.
	a.openCommandPalette()
	tt.Frame()

	p := a.ensureCommandPalette()
	if !p.open.Peek() {
		t.Fatal("expected command palette open")
	}
	if p.input == nil || !p.input.Focused() {
		t.Fatal("expected command palette input focused on open")
	}
	cmdByID := func(id string) *appCommand {
		for _, c := range a.appCommands() {
			if c.id == id {
				cp := c
				return &cp
			}
		}
		return nil
	}
	first := p.selected.Peek()
	if first == "" {
		t.Fatal("expected first enabled command highlighted")
	}
	if c := cmdByID(first); c == nil || (c.enabled != nil && !c.enabled(a)) {
		t.Fatalf("initial selection %q is not an enabled command", first)
	}

	// Step down several times: must skip all disabled commands and keep focus in input.
	seen := []string{first}
	for range 5 {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		cur := p.selected.Peek()
		c := cmdByID(cur)
		if c == nil || (c.enabled != nil && !c.enabled(a)) {
			t.Fatalf("Down landed on disabled or missing command %q", cur)
		}
		if !p.input.Focused() {
			t.Fatal("Down arrow stole focus from command palette input")
		}
		seen = append(seen, cur)
	}
	if seen[0] == seen[len(seen)-1] {
		t.Fatalf("expected Down arrow to advance selection across enabled commands, got %v", seen)
	}

	// Step back up to first.
	for range 5 {
		tt.Key(0, ui.KeyUp)
		tt.Frame()
	}
	if p.selected.Peek() != first {
		t.Fatalf("expected Up arrow to return to %q, got %q", first, p.selected.Peek())
	}

	// Esc closes command palette cleanly.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if p.open.Peek() {
		t.Fatal("expected Esc to close command palette")
	}
}

func TestQuickOpenKeyboardFlowAsyncPreserveAndFindEscLayers(t *testing.T) {
	dir, git := initTestRepo(t)
	os.WriteFile(filepath.Join(dir, "alpha.go"), []byte("package demo\n// alpha\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "beta.go"), []byte("package demo\n// beta target\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "gamma.go"), []byte("package demo\n// gamma\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "init files")

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })

	tt := ui.NewTester(a.view, 1200, 800)
	defer retireTester(tt)
	tt.Frame()

	// Cmd+P opens quick open.
	tt.Key(commandModifier(), ui.KeyP)
	tt.Frame()
	p := a.ensureQuickOpen()
	waitUpdates(t, updates, func() bool { return !p.busy.Peek() })
	tt.Frame()

	if p.selected.Peek() != "alpha.go" {
		t.Fatalf("expected alpha.go auto-selected, got %q", p.selected.Peek())
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if p.selected.Peek() != "beta.go" {
		t.Fatalf("expected beta.go selected after Down, got %q", p.selected.Peek())
	}
	if p.input == nil || !p.input.Focused() {
		t.Fatal("expected quick open input to keep focus after Down")
	}

	// Async list update prepending a new file preserves selection by file path ("beta.go").
	p.files.Set([]string{"aaa.go", "alpha.go", "beta.go", "gamma.go"})
	tt.Frame()
	if p.selected.Peek() != "beta.go" {
		t.Fatalf("async list update should preserve selected path beta.go, got %q", p.selected.Peek())
	}

	// Enter opens beta.go in Review Mode Source view.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if p.open.Peek() {
		t.Fatal("expected quick open to close on Enter")
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || tab.nav.mode != workspaceModeReview || cur.target.path != "beta.go" || cur.target.view != reviewViewSource {
		t.Fatalf("expected beta.go opened in review source mode, mode=%v cur=%+v", tab.nav.mode, cur)
	}
	waitUpdates(t, updates, func() bool { return tab.reader.sourceState.Buffer != nil })
	tt.Frame()

	// Cmd+F opens file find bar -> first Esc closes find bar -> second Esc returns to timeline.
	tt.Key(commandModifier(), ui.KeyF)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.nav.mode != workspaceModeReview {
		t.Fatalf("first Esc should only close find bar, got mode=%v", tab.nav.mode)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.nav.mode != workspaceModeTimeline {
		t.Fatalf("second Esc should return to timeline, got mode=%v", tab.nav.mode)
	}
}

func TestWorktreeStageAdvancesSelectionInSectionAndGuardsDoubleClick(t *testing.T) {
	files := []fileChange{
		{status: "M", path: "s1.txt", side: sideStaged},
		{status: "M", path: "u1.txt", side: sideUnstaged},
		{status: "M", path: "u2.txt", side: sideUnstaged},
		{status: "M", path: "u3.txt", side: sideUnstaged},
	}
	if got := nextWorktreeRestoreKey(files, files[1].rowKey()); got != files[2].rowKey() {
		t.Fatalf("mid-section stage next = %q, want %q", got, files[2].rowKey())
	}
	if got := nextWorktreeRestoreKey(files, files[3].rowKey()); got != files[2].rowKey() {
		t.Fatalf("end-of-section stage next = %q, want %q", got, files[2].rowKey())
	}
	soloUnstaged := []fileChange{
		{status: "M", path: "s1.txt", side: sideStaged},
		{status: "M", path: "u1.txt", side: sideUnstaged},
	}
	if got := nextWorktreeRestoreKey(soloUnstaged, soloUnstaged[1].rowKey()); got != soloUnstaged[0].rowKey() {
		t.Fatalf("emptying unstaged section should move to staged review %q, got %q", soloUnstaged[0].rowKey(), got)
	}

	dir, git := initTestRepo(t)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		os.WriteFile(filepath.Join(dir, name), []byte("base "+name+"\n"), 0o600)
	}
	git("add", ".")
	git("commit", "-m", "base")
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		os.WriteFile(filepath.Join(dir, name), []byte("edited "+name+"\n"), 0o600)
	}

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.showWorktree(tab)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading })
	a.openInspectFile(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.diffLoading })

	if tab.compareFiles[tab.fileSel].path != "a.txt" {
		t.Fatalf("expected a.txt selected initially, got %+v", tab.compareFiles[tab.fileSel])
	}
	// Stage a.txt: selection advances to b.txt in the unstaged section.
	a.stageWorktreeFile(tab, "a.txt")
	// With serialized per-index stage queueing, another file can enqueue while a.txt is in flight,
	// while exclusive writes (commitBusy) still block stage clicks.
	if !a.allowStageButtonClick(tab, tab.compareFiles[1].rowKey()) {
		t.Fatal("expected serialized stage queue to accept click on another file while a.txt is in flight")
	}
	waitUpdates(t, updates, func() bool {
		return !tab.commitBusy && !a.repoStageQueueBusy(tab) && !tab.compareLoading && !tab.diffLoading
	})
	if tab.fileSel < 0 || tab.compareFiles[tab.fileSel].path != "b.txt" || tab.compareFiles[tab.fileSel].side != sideUnstaged {
		t.Fatalf("after staging a.txt expected unstaged b.txt, got sel=%d files=%+v", tab.fileSel, tab.compareFiles)
	}

	// Double-click and mismatched pointer-press target must be rejected.
	tab.stagePointerDown = true
	tab.stageBlockDoubleClick = true
	tab.stagePressKey = ""
	if a.allowStageButtonClick(tab, tab.compareFiles[tab.fileSel].rowKey()) {
		t.Fatal("expected double-click guard to reject second click")
	}
	tab.stagePointerDown = true
	tab.stageBlockDoubleClick = false
	tab.stagePressKey = "unstaged\x00a.txt"
	if a.allowStageButtonClick(tab, tab.compareFiles[tab.fileSel].rowKey()) {
		t.Fatal("expected mismatched press target to be rejected")
	}
}

func TestCommitFailurePreservesDraftAndSuccessPreservesOtherReposAndTabs(t *testing.T) {
	dir, git := initTestRepo(t)
	os.WriteFile(filepath.Join(dir, "work.txt"), []byte("v1\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "init")
	os.WriteFile(filepath.Join(dir, "work.txt"), []byte("v2\n"), 0o600)
	git("add", "work.txt")

	// Install a rejecting pre-commit hook to simulate a rejected commit.
	hooksDir := filepath.Join(dir, ".git", "hooks")
	git("config", "core.hooksPath", hooksDir)
	hookPath := filepath.Join(hooksDir, "pre-commit")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho 'hook rejected' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	tab1 := newTab(1, dir)
	tab2 := newTab(2, "/other-repo")
	tab2.commitMsg = "other repo draft"
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab1, tab2}, dispatch: func(fn func()) { updates <- fn }}
	defer tab1.cancel()
	a.reload(tab1)
	waitUpdates(t, updates, func() bool { return !tab1.loading })
	a.showWorktree(tab1)
	waitUpdates(t, updates, func() bool { return !tab1.compareLoading })

	tab1.commitMsg = "feat: retryable commit"
	a.showUndoAsync("已丢弃改动: temp.txt", "撤销", "git:"+dir, 16, func(done func(bool)) { done(true) })
	a.runCommitWorktree(tab1)
	waitUpdates(t, updates, func() bool { return !tab1.commitBusy && !tab1.compareLoading })

	if tab1.commitErr == "" {
		t.Fatal("expected commit error when pre-commit hook rejects")
	}
	if tab1.commitMsg != "feat: retryable commit" {
		t.Fatalf("rejected commit must preserve draft, got %q", tab1.commitMsg)
	}
	if tab2.commitMsg != "other repo draft" {
		t.Fatalf("other repo draft was altered: %q", tab2.commitMsg)
	}

	// Fix hook and retry commit: must succeed, clear draft, preserve other repo draft.
	if err := os.Remove(hookPath); err != nil {
		t.Fatal(err)
	}
	a.runCommitWorktree(tab1)
	waitUpdates(t, updates, func() bool { return !tab1.commitBusy && !tab1.loading })

	if tab1.commitErr != "" {
		t.Fatalf("unexpected commit error on retry: %q", tab1.commitErr)
	}
	if tab1.commitMsg != "" {
		t.Fatalf("expected draft cleared after commit, got %q", tab1.commitMsg)
	}
	if tab2.commitMsg != "other repo draft" {
		t.Fatalf("expected other repo draft preserved after commit, got %q", tab2.commitMsg)
	}
	if a.ensureUndoSignal().Peek().valid {
		t.Fatal("expected git repo undo toast invalidated after commit succeeds")
	}
}

func TestRapidFileSwitchingNeverPairsStaleDiffAndMotionInterruptsCleanly(t *testing.T) {
	if uikit.MotionColor != 120*time.Millisecond || uikit.MotionPane != 180*time.Millisecond {
		t.Fatalf("unexpected motion durations: color=%v pane=%v", uikit.MotionColor, uikit.MotionPane)
	}

	dir, git := initTestRepo(t)
	for _, name := range []string{"one.txt", "two.txt", "three.txt"} {
		os.WriteFile(filepath.Join(dir, name), []byte("base-"+name+"\n"), 0o600)
	}
	git("add", ".")
	git("commit", "-m", "base")
	os.WriteFile(filepath.Join(dir, "one.txt"), []byte("updated-one\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "two.txt"), []byte("updated-two\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "three.txt"), []byte("updated-three\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "update three files")

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.openCommitDiff(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })

	// Rapidly step across files without waiting for intermediate diffs to finish.
	a.stepInspectFile(tab, 1)
	a.stepInspectFile(tab, 1)
	lastFile := tab.compareFiles[tab.fileSel].path
	if !tab.reader.loading || tab.reader.diff != nil {
		t.Fatalf("while loading %q, must not pair new filename with stale diff: loading=%v diff=%v", lastFile, tab.reader.loading, tab.reader.diff != nil)
	}
	waitUpdates(t, updates, func() bool { return !tab.reader.loading })
	if tab.reader.diff == nil || !strings.Contains(tab.reader.diff.New.String(), strings.TrimSuffix(lastFile, ".txt")) {
		t.Fatalf("final diff did not match last selected file %q: got %v", lastFile, tab.reader.diff)
	}

	// Mid-flight sidebar collapse/expand reversal must settle cleanly without panicking.
	tt := ui.NewTester(a.view, 1200, 800)
	defer retireTester(tt)
	tt.Frame()
	a.sidebarHidden = true
	tt.Frame()
	a.sidebarHidden = false
	tt.Frame()
	if tab.fileSel < 0 || tab.compareFiles[tab.fileSel].path != lastFile {
		t.Fatalf("selection lost after rapid sidebar toggle: sel=%d", tab.fileSel)
	}
}
