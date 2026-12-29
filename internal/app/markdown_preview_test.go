package app

import (
	"context"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestIsMarkdownFile(t *testing.T) {
	yes := []string{
		"README.md", "docs/GUIDE.MD", "notes.markdown", "page.mdown", "doc.mkd",
	}
	for _, p := range yes {
		if !isMarkdownFile(p) {
			t.Errorf("isMarkdownFile(%q) = false, want true", p)
		}
	}
	no := []string{
		"main.go", "image.png", "vector.svg", "data.json", "notes.txt", "",
	}
	for _, p := range no {
		if isMarkdownFile(p) {
			t.Errorf("isMarkdownFile(%q) = true, want false", p)
		}
	}
}

func TestResolveMarkdownAssetPath(t *testing.T) {
	cases := []struct {
		doc  string
		ref  string
		want string
		ok   bool
	}{
		{"docs/guide.md", "img/pic.png", "docs/img/pic.png", true},
		{"docs/guide.md", "./img/pic.png", "docs/img/pic.png", true},
		{"docs/sub/guide.md", "../img/my%20pic.png#v1", "docs/img/my pic.png", true},
		{"README.md", "assets/logo.svg?raw=1", "assets/logo.svg", true},
		{"docs/guide.md", "<img/pic.png>", "docs/img/pic.png", true},
		{"docs/guide.md", "<img/my pic.png>", "docs/img/my pic.png", true},
		{"docs/guide.md", "<https://example.com/a.png>", "", false},
		{"docs/guide.md", "https://example.com/a.png", "", false},
		{"docs/guide.md", "data:image/png;base64,abc", "", false},
		{"docs/guide.md", "mailto:user@example.com", "", false},
		{"docs/guide.md", "javascript:alert(1)", "", false},
		{"docs/guide.md", "file:/etc/passwd", "", false},
		{"docs/guide.md", `C:\foo\bar.png`, "", false},
		{"docs/guide.md", "C:/foo/bar.png", "", false},
		{"docs/guide.md", "#section", "", false},
		{"docs/guide.md", "/abs/a.png", "", false},
		{"docs/guide.md", "../../outside.png", "", false},
	}
	for _, tc := range cases {
		got, ok := resolveMarkdownAssetPath(tc.doc, tc.ref)
		if ok != tc.ok || got != tc.want {
			t.Errorf("resolveMarkdownAssetPath(%q, %q) = (%q, %v), want (%q, %v)", tc.doc, tc.ref, got, ok, tc.want, tc.ok)
		}
	}
}

func TestExtractMarkdownImageRefsSpacesAndSingleQuotes(t *testing.T) {
	doc := "![a](<img/my pic.png> 'title')\n![b](img/plain.png \"t\")\n"
	refs := extractMarkdownImageRefs(doc)
	if len(refs) != 2 || refs[0] != "img/my pic.png" || refs[1] != "img/plain.png" {
		t.Fatalf("extractMarkdownImageRefs = %v, want [img/my pic.png img/plain.png]", refs)
	}
}

func TestReadMarkdownAssetsStrictRevisionAndImgTag(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, "docs", "img"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldPNG := makeTestPNG(16, 12)
	newPNG := makeTestPNG(40, 30)
	if err := os.WriteFile(filepath.Join(dir, "docs", "img", "pic.png"), oldPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	md := "# V1\n\n![alt](./img/pic.png)\n<img src=\"img/pic.png\" width=\"16\">\n"
	if err := os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "v1")
	v1 := run("rev-parse", "HEAD")

	// Overwrite worktree asset; historical read must keep oldPNG bytes.
	if err := os.WriteFile(filepath.Join(dir, "docs", "img", "pic.png"), newPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	assets := readMarkdownAssets(ctx, dir, reviewVersionRef{kind: "commit", rev: v1, path: "docs/guide.md"}, []byte(md))
	if len(assets["./img/pic.png"]) != len(oldPNG) {
		t.Fatalf("expected oldPNG for ./img/pic.png, got %d bytes (want %d)", len(assets["./img/pic.png"]), len(oldPNG))
	}
	if len(assets["img/pic.png"]) != len(oldPNG) {
		t.Fatalf("expected oldPNG for img/pic.png, got %d bytes (want %d)", len(assets["img/pic.png"]), len(oldPNG))
	}

	opts := sourceMarkdownOptions("docs/guide.md", assets, nil)
	src, err := opts.LoadImage("./img/pic.png")
	if err != nil || src == nil {
		t.Fatalf("expected LoadImage to decode asset: src=%v err=%v", src, err)
	}
}

func TestMarkdownLoadImageRejectsOversizedDimensions(t *testing.T) {
	// Build a minimal valid PNG header claiming 4096x4096 pixels (> maxPreviewPixels).
	ihdr := make([]byte, 4+13)
	copy(ihdr[:4], "IHDR")
	binary.BigEndian.PutUint32(ihdr[4:8], 4096)
	binary.BigEndian.PutUint32(ihdr[8:12], 4096)
	ihdr[12] = 8 // bit depth
	ihdr[13] = 2 // RGB
	pngHeader := make([]byte, 0, 8+4+len(ihdr)+4)
	pngHeader = append(pngHeader, 0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n')
	pngHeader = binary.BigEndian.AppendUint32(pngHeader, 13)
	pngHeader = append(pngHeader, ihdr...)
	pngHeader = binary.BigEndian.AppendUint32(pngHeader, crc32.ChecksumIEEE(ihdr))

	opts := sourceMarkdownOptions("docs/guide.md", map[string][]byte{"bomb.png": pngHeader}, nil)
	if src, err := opts.LoadImage("bomb.png"); err == nil || src != nil {
		t.Fatalf("expected oversized PNG to be rejected, got src=%v err=%v", src, err)
	}
}

func TestSourceViewMarkdownPreviewToggleAndFind(t *testing.T) {
	dir, git := initTestRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	mdBody := "# 文档标题\n\n这是**加粗**和 `code` 正文。\n\n[下一步](next.md)\n"
	if err := os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte(mdBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "next.md"), []byte("# 下一页\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "add markdown docs")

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

	// Defaults to rendered preview.
	a.selectSourceFile(tab, "docs/guide.md", 0)
	waitUpdates(t, updates, func() bool { return !tab.source.codeLoading })
	tt.Frame()
	if !tab.source.codeMarkdown || tab.source.mdShowSource {
		t.Fatalf("expected markdown preview by default: isMd=%v showSource=%v", tab.source.codeMarkdown, tab.source.mdShowSource)
	}
	if !tt.HasText("文档标题") || !tt.HasText("预览") || !tt.HasText("原文") {
		t.Fatalf("expected rendered heading and 预览/原文 switch, texts=%q", tt.Texts())
	}

	// currentLine returns 0 while in preview so refreshing won't flip to source.
	if got := tab.source.currentLine(); got != 0 {
		t.Fatalf("expected currentLine() = 0 in markdown preview, got %d", got)
	}

	// Relative link opens docs/next.md.
	if !a.openMarkdownLinkInSourceView(tab, tab.source, "docs/guide.md", "next.md") {
		t.Fatal("expected relative markdown link to open next.md")
	}
	waitUpdates(t, updates, func() bool { return !tab.source.codeLoading })
	tt.Frame()
	if tab.source.selectedPath != "docs/next.md" || !tt.HasText("下一页") {
		t.Fatalf("expected docs/next.md preview, path=%q texts=%q", tab.source.selectedPath, tt.Texts())
	}

	// Jumping to a specific line switches to raw source automatically.
	a.selectSourceFile(tab, "docs/guide.md", 3)
	waitUpdates(t, updates, func() bool { return !tab.source.codeLoading })
	tt.Frame()
	if !tab.source.mdShowSource || !tt.HasText("预览") {
		t.Fatalf("expected line jump to show source and 预览 toggle button, showSource=%v texts=%q", tab.source.mdShowSource, tt.Texts())
	}

	// HandleSourceFind also flips preview to source.
	tab.source.mdShowSource = false
	tab.source.bumpDetail()
	a.handleSourceFind(tab)
	tt.Frame()
	if !tab.source.mdShowSource {
		t.Fatal("expected handleSourceFind to switch markdown preview to source")
	}
}

func TestReviewSourceMarkdownPreviewAndReadingPos(t *testing.T) {
	dir, git := initTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# 项目简介\n\n第一段说明文字。\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.md"), []byte("# 另一篇文档\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "add readme")

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }, reviewPrefetchDisabled: true}
	defer tab.cancel()

	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 44, Left: 72, Right: 12})
	defer tt.Close()

	if !a.openQuickOpenFileInReview(tab, "README.md", 0) {
		t.Fatal("openQuickOpenFileInReview failed")
	}
	waitUpdates(t, updates, func() bool { return !tab.reader.loading })
	tt.Frame()
	if !tab.reader.mdIsMarkdown || tab.reader.mdShowSource {
		t.Fatalf("expected review source markdown preview by default: isMd=%v showSource=%v", tab.reader.mdIsMarkdown, tab.reader.mdShowSource)
	}
	if !tt.HasText("项目简介") || !tt.HasText("预览") || !tt.HasText("原文") {
		t.Fatalf("expected rendered markdown heading and 预览/原文 switch, texts=%q", tt.Texts())
	}

	// Capturing reading pos while in preview must not persist fake line 1.
	pos := a.captureReviewReadingPos(tab)
	if pos.line != 0 {
		t.Fatalf("expected captured pos.line = 0 in markdown preview, got %d", pos.line)
	}

	// Toggle to raw source and back via segmented switch.
	if err := tt.Click("原文"); err != nil {
		t.Fatalf("click 原文 failed: %v", err)
	}
	tt.Frame()
	if !tab.reader.mdShowSource || !tt.HasText("预览") {
		t.Fatalf("expected raw source mode after clicking 原文, showSource=%v texts=%q", tab.reader.mdShowSource, tt.Texts())
	}
	if !strings.Contains(tab.reader.sourceState.Buffer.String(), "# 项目简介") {
		t.Fatal("expected raw markdown source buffer")
	}

	if err := tt.Click("预览"); err != nil {
		t.Fatalf("click 预览 failed: %v", err)
	}
	tt.Frame()
	if tab.reader.mdShowSource || !tt.HasText("项目简介") {
		t.Fatalf("expected preview mode after clicking 预览, showSource=%v texts=%q", tab.reader.mdShowSource, tt.Texts())
	}

	// Switching to raw then opening another markdown file resets back to preview mode.
	if err := tt.Click("原文"); err != nil {
		t.Fatalf("click 原文 before switch failed: %v", err)
	}
	tt.Frame()
	if !tab.reader.mdShowSource {
		t.Fatal("expected raw mode before switching files")
	}
	if !a.openQuickOpenFileInReview(tab, "other.md", 0) {
		t.Fatal("openQuickOpenFileInReview(other.md) failed")
	}
	waitUpdates(t, updates, func() bool { return !tab.reader.loading })
	tt.Frame()
	if tab.reader.mdShowSource || !tt.HasText("另一篇文档") {
		t.Fatalf("expected other.md to open in preview mode, showSource=%v texts=%q", tab.reader.mdShowSource, tt.Texts())
	}

	// Find flips preview back to source.
	a.handleReviewFind(tab)
	tt.Frame()
	if !tab.reader.mdShowSource {
		t.Fatal("expected handleReviewFind to switch markdown preview to source")
	}
}
