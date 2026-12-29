package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestListSourceTreeFilesWorktreeAndHistoricalRev(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	mustGit := func(args ...string) string {
		t.Helper()
		out, err := runGit(ctx, dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}

	mustGit("init", "-b", "main")
	mustGit("config", "user.name", "Tester")
	mustGit("config", "user.email", "tester@example.com")
	mustGit("config", "commit.gpgsign", "false")

	if err := os.MkdirAll(filepath.Join(dir, "pkg", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "core", "legacy.go"), []byte("package core\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", ".")
	mustGit("commit", "-m", "initial")
	firstRev := mustGit("rev-parse", "HEAD")

	// Delete legacy.go and add new.go in second commit.
	mustGit("rm", "pkg/core/legacy.go")
	if err := os.MkdirAll(filepath.Join(dir, "pkg", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "core", "new.go"), []byte("package core\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", ".")
	mustGit("commit", "-m", "replace legacy")

	wtFiles, err := listSourceTreeFiles(ctx, dir, "")
	if err != nil {
		t.Fatalf("listSourceTreeFiles worktree: %v", err)
	}
	if !slices.Contains(wtFiles, "pkg/core/new.go") || slices.Contains(wtFiles, "pkg/core/legacy.go") {
		t.Fatalf("unexpected worktree files: %v", wtFiles)
	}

	histFiles, err := listSourceTreeFiles(ctx, dir, firstRev)
	if err != nil {
		t.Fatalf("listSourceTreeFiles historical rev: %v", err)
	}
	if !slices.Contains(histFiles, "pkg/core/legacy.go") || slices.Contains(histFiles, "pkg/core/new.go") {
		t.Fatalf("unexpected historical files for %s: %v", firstRev, histFiles)
	}
}

func TestSourceViewStateStickyModeAndEscapeUnwind(t *testing.T) {
	a := &app{}
	tab := &repoTab{
		id:         1,
		path:       t.TempDir(),
		sourceMode: true,
		source:     newSourceViewState(),
	}
	sv := tab.source
	sv.files = []string{"a/b/main.go", "a/b/util.go", "README.md"}
	sv.filesLoaded = true

	// Prepare tree and verify filter expands matching dirs.
	sv.setFilter("util")
	tree := sv.prepareTree()
	if len(tree.roots) == 0 {
		t.Fatalf("expected non-empty filtered tree")
	}

	// Open blame find bar and verify Esc unwinds step by step:
	// 1) closes blame find bar, 2) clears filter, 3) exits source mode.
	sv.subMode = sourceSubBlame
	sv.blame = newBlameTabState(tab.path, "", "a/b/util.go", 1)
	sv.blame.findOpen.Set(true)

	a.handleSourceEscape(tab)
	if sv.blame.findOpen.Peek() {
		t.Fatalf("first Esc should close blame find bar")
	}
	if sv.filter != "util" || !tab.sourceMode {
		t.Fatalf("first Esc should keep filter and sourceMode")
	}

	a.handleSourceEscape(tab)
	if sv.filter != "" {
		t.Fatalf("second Esc should clear filter")
	}
	if !tab.sourceMode {
		t.Fatalf("second Esc should keep sourceMode")
	}

	a.handleSourceEscape(tab)
	if tab.sourceMode {
		t.Fatalf("third Esc should leave sourceMode")
	}
}

func TestToggleSourceViewCommandRegistered(t *testing.T) {
	a := &app{}
	cmd, ok := a.commandByID("toggle-source-view")
	if !ok {
		t.Fatalf("expected toggle-source-view command to be registered")
	}
	if cmd.shortcut != "CmdOrCtrl+Shift+E" {
		t.Fatalf("unexpected shortcut: got %q, want %q", cmd.shortcut, "CmdOrCtrl+Shift+E")
	}
}

func TestSourceViewUIRenderAndShortcutToggle(t *testing.T) {
	dir, git := initTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "init main")

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()

	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 44, Left: 72, Right: 12})
	tt.Frame()

	// Cmd/Ctrl+Shift+E enters Review Mode with RepoTree source.
	tt.Key(commandModifier()|ui.Shift, ui.KeyE)
	tt.Frame()
	cur, ok := tab.nav.currentEntry()
	if !ok || tab.nav.mode != workspaceModeReview || cur.source.kind != reviewSourceRepoTree {
		t.Fatalf("expected Cmd/Ctrl+Shift+E to enter review repo tree, mode=%v cur=%+v", tab.nav.mode, cur)
	}

	// Open main.go in Review Source view and verify Source -> Blame -> History render cleanly.
	a.openQuickOpenFileInReview(tab, "main.go", 1)
	waitUpdates(t, updates, func() bool { return !tab.reader.loading })
	tt.Frame()
	if !tt.HasText("main.go") || !tt.HasText("源码") || !tt.HasText("行追溯") || !tt.HasText("历史") {
		t.Fatalf("review mode missing expected file or view labels: %v", tt.Texts())
	}

	a.reviewSetView(tab, reviewViewBlame)
	waitUpdates(t, updates, func() bool { return !tab.reader.loading && tab.reader.blame != nil })
	tt.Frame()

	a.reviewSetLeftPane(tab, reviewLeftHistory)
	waitUpdates(t, updates, func() bool { return !tab.history.loading })
	tt.Frame()
	if len(tab.history.items) == 0 {
		t.Fatalf("expected at least 1 commit in file history")
	}

	// Dark mode frame check.
	tt.SetDark(true)
	tt.Frame()

	// Cmd/Ctrl+Shift+E leaves Review RepoTree back to Timeline.
	tt.Key(commandModifier()|ui.Shift, ui.KeyE)
	tt.Frame()
	if tab.nav.mode != workspaceModeTimeline {
		t.Fatalf("expected second Cmd/Ctrl+Shift+E to leave review repo tree, got mode=%v", tab.nav.mode)
	}
}

func TestSourceViewRefreshJumpAndMissingRevFile(t *testing.T) {
	dir, git := initTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "base.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "first")
	firstRev := strings.TrimSpace(string(git("rev-parse", "HEAD")))

	if err := os.WriteFile(filepath.Join(dir, "later.go"), []byte("line1\nline2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "add later")

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()

	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.enterSourceMode(tab)
	waitUpdates(t, updates, func() bool { return tab.source.filesLoaded })

	// 1. Open later.go, edit it on disk, and verify refreshSourceView reloads new contents.
	a.selectSourceFile(tab, "later.go", 1)
	waitUpdates(t, updates, func() bool { return !tab.source.codeLoading })
	if tab.source.codeState.Buffer == nil || !strings.Contains(tab.source.codeState.Buffer.String(), "line2") {
		t.Fatalf("expected initial later.go contents")
	}
	if err := os.WriteFile(filepath.Join(dir, "later.go"), []byte("line1\nline2-updated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.refreshSourceView(tab)
	waitUpdates(t, updates, func() bool { return tab.source.filesLoaded && !tab.source.codeLoading })
	if tab.source.codeState.Buffer == nil || !strings.Contains(tab.source.codeState.Buffer.String(), "line2-updated") {
		t.Fatalf("refreshSourceView did not reload edited file")
	}

	// 2. Switch version anchor to firstRev where later.go did not exist: expect clean localized note.
	a.setSourceRev(tab, firstRev, firstRev[:7])
	waitUpdates(t, updates, func() bool { return tab.source.filesLoaded && !tab.source.codeLoading })
	if tab.source.codeNote != "该版本中不存在此文件" {
		t.Fatalf("expected missing-in-rev note, got %q", tab.source.codeNote)
	}

	// 3. Switch to History sub-mode on historical rev, then jumpToSourceFile with line > 0 & requireWorktree:
	// should reset anchor to worktree and switch to sourceSubCode.
	tab.source.subMode = sourceSubHistory
	a.jumpToSourceFile(tab, "later.go", 2, true)
	waitUpdates(t, updates, func() bool { return tab.source.filesLoaded && !tab.source.codeLoading })
	if tab.source.rev != "" {
		t.Fatalf("expected jumpToSourceFile to reset rev to worktree, got %q", tab.source.rev)
	}
	if tab.source.subMode != sourceSubCode {
		t.Fatalf("expected jumpToSourceFile with line > 0 to switch from history to code, got %v", tab.source.subMode)
	}
	if tab.source.codeState.Buffer == nil || !strings.Contains(tab.source.codeState.Buffer.String(), "line2-updated") {
		t.Fatalf("expected jumped file to load worktree contents")
	}
}

func TestSourceViewImageSVGAndWebPPreview(t *testing.T) {
	dir, git := initTestRepo(t)

	// Minimal valid 1x1 lossless WebP (VP8L) image.
	webpData := []byte{
		'R', 'I', 'F', 'F', 0x1a, 0x00, 0x00, 0x00,
		'W', 'E', 'B', 'P',
		'V', 'P', '8', 'L', 0x0d, 0x00, 0x00, 0x00,
		0x2f, 0x00, 0x00, 0x00, 0x10, 0x07, 0x10, 0x11, 0x11, 0x88, 0x88, 0xfe, 0x07,
		0x00,
	}
	pngData := makeTestPNG(32, 24)
	svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="48" height="32" viewBox="0 0 48 32">
  <rect width="48" height="32" fill="#2563eb"/>
</svg>
`)

	if err := os.WriteFile(filepath.Join(dir, "photo.webp"), webpData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "logo.png"), pngData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vector.svg"), svgData, 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "add images")

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()

	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.enterSourceMode(tab)
	waitUpdates(t, updates, func() bool { return tab.source.filesLoaded })

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 44, Left: 72, Right: 12})
	defer tt.Close()

	// 1. WebP preview + binary blame guard.
	a.selectSourceFile(tab, "photo.webp", 0)
	waitUpdates(t, updates, func() bool { return !tab.source.codeLoading })
	tt.Frame()
	if tab.source.codeImage == nil || tab.source.codeImage.format != "WEBP" {
		t.Fatalf("expected decoded WEBP image, got %+v (note=%q)", tab.source.codeImage, tab.source.codeNote)
	}
	if !tt.HasText("WEBP") || !tt.HasText("自适应") {
		t.Fatalf("expected WEBP preview badge and fit button, texts=%q", tt.Texts())
	}

	a.setSourceSubMode(tab, sourceSubBlame)
	tt.Frame()
	if tab.source.blame != nil {
		t.Fatalf("binary image should not start git blame")
	}
	if !tt.HasText("二进制图片不支持行追溯") {
		t.Fatalf("expected binary image blame empty hint, texts=%q", tt.Texts())
	}

	// 2. PNG preview.
	a.setSourceSubMode(tab, sourceSubCode)
	a.selectSourceFile(tab, "logo.png", 0)
	waitUpdates(t, updates, func() bool { return !tab.source.codeLoading })
	tt.Frame()
	if tab.source.codeImage == nil || tab.source.codeImage.width != 32 || tab.source.codeImage.height != 24 {
		t.Fatalf("expected 32x24 PNG image, got %+v (note=%q)", tab.source.codeImage, tab.source.codeNote)
	}

	// 3. SVG defaults to image preview, can toggle to XML source, and supports Blame.
	a.selectSourceFile(tab, "vector.svg", 0)
	waitUpdates(t, updates, func() bool { return !tab.source.codeLoading })
	tt.Frame()
	if tab.source.codeImage == nil || tab.source.codeImage.format != "SVG" {
		t.Fatalf("expected decoded SVG image, got %+v (note=%q)", tab.source.codeImage, tab.source.codeNote)
	}
	if tab.source.codeState.Buffer == nil {
		t.Fatalf("expected SVG to also populate source buffer")
	}
	if tab.source.imageShowSource {
		t.Fatalf("expected SVG to default to image preview")
	}
	if !tt.HasText("SVG") || !tt.HasText("自适应") {
		t.Fatalf("expected SVG preview UI, texts=%q", tt.Texts())
	}

	// Jumping to a specific line in SVG automatically switches to source view.
	a.selectSourceFile(tab, "vector.svg", 2)
	tt.Frame()
	if !tab.source.imageShowSource {
		t.Fatalf("expected jumping to line > 0 in SVG to switch to source view")
	}
	if !tt.HasText("预览") {
		t.Fatalf("expected SVG source view to show 预览 toggle button, texts=%q", tt.Texts())
	}

	// SVG supports Blame because it is text.
	a.setSourceSubMode(tab, sourceSubBlame)
	waitUpdates(t, updates, func() bool { return tab.source.blame != nil && !tab.source.blame.busy.Peek() })
	tt.Frame()
	if len(tab.source.blame.lines.Peek()) == 0 {
		t.Fatalf("expected SVG blame to return lines")
	}
}

func TestSourceTreeFolderClickToggles(t *testing.T) {
	a := &app{}
	tab := newTab(1, t.TempDir())
	defer tab.cancel()

	sv := tab.ensureSourceView()
	sv.files = []string{"pkg/core/app.go", "README.md"}
	sv.filesLoaded = true

	tt := ui.NewTester(func() {
		a.sourceTreePane(tab, sv)
	}, 420, 600)
	defer tt.Close()
	tt.Frame()

	outline := sv.outline.view
	tab.worktreeFiles = []fileChange{{path: "README.md", status: "M"}}
	sv.bumpTree()
	tt.Frame()
	if outline != sv.outline.view || !tt.HasExactText("M") {
		t.Fatalf("missing live source status: %v", tt.Texts())
	}
	tab.worktreeFiles = nil
	sv.bumpTree()
	tt.Frame()
	if outline != sv.outline.view || tt.HasExactText("M") {
		t.Fatalf("stale source status: %v", tt.Texts())
	}

	// Root directory "pkg" starts expanded by prepareTree().
	if !tt.HasText("app.go") {
		t.Fatalf("expected pkg to start expanded and show app.go, texts=%v", tt.Texts())
	}

	// Clicking the folder row collapses it.
	if err := tt.Click("pkg/core"); err != nil {
		t.Fatalf("click folder row to collapse: %v", err)
	}
	tt.Frame()
	if tt.HasText("app.go") {
		t.Fatalf("expected clicking folder row to collapse pkg/core, texts=%v", tt.Texts())
	}

	// Clicking the folder row again expands it.
	if err := tt.Click("pkg/core"); err != nil {
		t.Fatalf("click folder row to expand: %v", err)
	}
	tt.Frame()
	if !tt.HasText("app.go") {
		t.Fatalf("expected clicking folder row again to expand pkg/core, texts=%v", tt.Texts())
	}
}
