package app

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestFileFilterFlatAndTree(t *testing.T) {
	tab := newTab(1, "/tmp/test-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "初始提交", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	tab.inspecting = hashN(1)
	tab.compareFiles = []fileChange{
		{status: "M", path: "cmd/xylring-main/main.go"},
		{status: "M", path: "cmd/xylring-main/compare.go"},
		{status: "A", path: "docs/readme.md"},
		{status: "M", path: "README.md"},
	}
	tab.fileSel = 0
	tab.fileSplit = 28
	tab.diffNote = "测试内容"
	a := &app{tabs: []*repoTab{tab}, fileView: 0, dispatch: func(func()) {}}

	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()

	// Initial view has all files and filter input
	if !tt.HasText("main.go") || !tt.HasText("compare.go") || !tt.HasText("README.md") {
		t.Fatalf("初始列表缺少文件: %v", tt.Texts())
	}

	// Filter by "compare" in flat view
	tab.setFileFilter("compare")
	tt.Frame()
	if !tt.HasText("compare.go") || tt.HasText("README.md") {
		t.Fatalf("过滤后应只显示 compare.go 且不显示 README.md: %v", tt.Texts())
	}
	if !tt.HasText("1/4") {
		t.Fatalf("应显示过滤计数 1/4: %v", tt.Texts())
	}

	// Clear filter via clear button
	if err := tt.Click("清除过滤"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tab.fileFilter != "" || !tt.HasText("main.go") {
		t.Fatalf("清除过滤失败: filter=%q", tab.fileFilter)
	}

	// Test Esc key clears filter
	tab.setFileFilter("readme")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.fileFilter != "" {
		t.Fatalf("Esc 应该清除过滤: filter=%q", tab.fileFilter)
	}

	// Switch to Tree view
	a.fileView = 1
	tab.setFileFilter("docs")
	tt.Frame()
	if !tt.HasText("readme.md") || tt.HasText("compare.go") {
		t.Fatalf("树状视图过滤 docs 应该只显示 readme.md: %v", tt.Texts())
	}

	// Clear filter in tree view
	tab.setFileFilter("")
	tt.Frame()
	if !tt.HasText("compare.go") {
		t.Fatalf("清除过滤后树状视图应恢复: %v", tt.Texts())
	}
}

func TestDiffLayoutAndIgnoreWhitespaceToggle(t *testing.T) {
	dir, git := initTestRepo(t)
	// Create initial file
	os.WriteFile(filepath.Join(dir, "code.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "初始提交")

	// Make whitespace-only changes
	os.WriteFile(filepath.Join(dir, "code.go"), []byte("package main\n\nfunc main() {\n        println(\"hello\")   \n}\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "仅改动空白字符")

	ctx := context.Background()
	hash, err := resolveCommit(ctx, dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	parentHash, err := resolveCommit(ctx, dir, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}

	// Test readDiffWithWhitespaceIgnored
	diffWs, note, err := readDiffWithWhitespaceIgnored(ctx, dir, hashHex(parentHash), hashHex(hash), "code.go", "code.go", false)
	if err != nil {
		t.Fatalf("readDiffWithWhitespaceIgnored error: %v", err)
	}
	if diffWs != nil || !strings.Contains(note, "空白字符改动已忽略") {
		t.Fatalf("仅空白改动时应提示已忽略，得到 diff=%v note=%q", diffWs, note)
	}

	// Now test UI controls for diff layout and whitespace
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.openCommitDiff(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })

	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()

	// Check layout toggle buttons
	if !tt.HasText("并排") || !tt.HasText("内联") || !tt.HasText("忽略空白") {
		t.Fatalf("缺少排版或忽略空白按钮: %v", tt.Texts())
	}
	rLayout, okLayout := tt.Find("差异排版")
	rIgnore, okIgnore := tt.Find("忽略空白")
	if !okLayout || !okIgnore {
		t.Fatalf("未能找到差异排版或忽略空白控件")
	}
	if rLayout.H != rIgnore.H {
		t.Fatalf("差异排版高度(%v)与忽略空白高度(%v)不一致", rLayout.H, rIgnore.H)
	}
	if rLayout.Y != rIgnore.Y {
		t.Fatalf("差异排版Y坐标(%v)与忽略空白Y坐标(%v)不一致", rLayout.Y, rIgnore.Y)
	}

	// Toggle layout to Unified (内联)
	if err := tt.Click("内联"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.currentDiffLayout() != editor.DiffUnified {
		t.Fatalf("应切换为 DiffUnified")
	}

	// Toggle layout to Split (并排)
	if err := tt.Click("并排"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.currentDiffLayout() != editor.DiffSplit {
		t.Fatalf("应切换为 DiffSplit")
	}

	// Toggle ignore whitespace
	if err := tt.Click("忽略空白"); err != nil {
		t.Fatal(err)
	}
	if !a.diffIgnoreWhitespace {
		t.Fatal("diffIgnoreWhitespace 应为 true")
	}
	waitUpdates(t, updates, func() bool { return !tab.diffLoading })
	tt.Frame()
	if !tt.HasText("空白字符改动已忽略") {
		t.Fatalf("忽略空白后应提示无改动: %v", tt.Texts())
	}
}

func TestCommitDetailsInlineCard(t *testing.T) {
	dir, git := initTestRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o600)
	git("add", ".")
	git("commit", "--author=TestAuthor <author@example.com>", "-m", "第一行说明", "-m", "详细描述第二行\n详细描述第三行")

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.selectCommit(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })

	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()

	if !tt.HasText("完整信息") {
		t.Fatalf("未找到完整信息按钮: %v", tt.Texts())
	}

	// Click 完整信息 to open inline
	if err := tt.Click("完整信息"); err != nil {
		t.Fatal(err)
	}
	waitUpdates(t, updates, func() bool { return !tab.detailsLoading })
	tt.Frame()

	if !tt.HasText("完整提交信息") || !tt.HasText("复制完整信息") || !tt.HasText("收起信息") {
		t.Fatalf("缺少内联完整信息内容: %v", tt.Texts())
	}
	saveLobePreview(t, tt, "commit-details")

	// Click 收起信息 to collapse: the card shrinks away instead of vanishing.
	if err := tt.Click("收起信息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tab.detailsOpen {
		t.Fatal("收起后状态未更新")
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if tab.detailsShown || tt.HasText("完整提交信息") {
		t.Fatalf("收起后不应显示完整提交信息")
	}
}

func TestWhitespaceDiffDistinguishesBinaryHeadersFromText(t *testing.T) {
	for _, body := range []string{"Binary files are handled here\n", "GIT binary patch\n", "binary\x00content"} {
		t.Run(body, func(t *testing.T) {
			dir, git := initTestRepo(t)
			path := filepath.Join(dir, "a.txt")
			os.WriteFile(path, []byte("one\n"), 0o600)
			git("add", ".")
			git("commit", "-m", "base")
			before := mustResolve(t, dir, "HEAD")
			os.WriteFile(path, []byte(body), 0o600)
			git("commit", "-am", "change")
			after := mustResolve(t, dir, "HEAD")
			diff, note, err := readDiffWithWhitespaceIgnored(context.Background(), dir, hashHex(before), hashHex(after), "a.txt", "a.txt", false)
			if err != nil {
				t.Fatal(err)
			}
			if strings.ContainsRune(body, 0) {
				if diff != nil || !strings.Contains(note, "二进制") {
					t.Fatalf("binary not recognized: diff=%v note=%q", diff != nil, note)
				}
			} else if diff == nil || note != "" || !strings.Contains(diff.New.String(), strings.TrimSpace(body)) {
				t.Fatalf("text diff suppressed: diff=%v note=%q", diff != nil, note)
			}
		})
	}
}

func readDiffWithWhitespaceIgnored(ctx context.Context, dir, fromRev, toRev, oldPath, newPath string, worktree bool) (*editor.DiffState, string, error) {
	f := fileChange{path: newPath, oldPath: oldPath}
	if oldPath == "" {
		f.status = "A"
	}
	if newPath == "" {
		f.path, f.status = oldPath, "D"
	}
	s, err := readFileDiffSource(ctx, dir, fromRev, toRev, f, worktree)
	if err != nil {
		return nil, "", err
	}
	d, _, _, note, err := s.prepare(ctx, f.path, true)
	return d, note, err
}

func TestRightInspectorToDiffReviewFlow(t *testing.T) {
	tab := newTab(1, "/tmp/prototype-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "画出提交图谱", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	tab.inspecting = hashN(1)
	tab.compareFiles = []fileChange{
		{status: "M", path: "main.go"},
	}
	tab.fileSel = -1
	tab.diffNote = "测试差异内容"
	a := newApp()
	a.tabs = []*repoTab{tab}
	a.dispatch = func(func()) {}

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	// 1. Browse mode: graph stays visible on the left, inspector is docked on the right without diff.
	if !tt.HasText("图谱") || tt.HasText("并排") || tt.HasText("测试差异内容") {
		t.Fatalf("browse mode should show graph and right inspector without diff: %v", tt.Texts())
	}
	graphHeader, okGraph := tt.Find("图谱")
	fileRect, okFile := tt.Find("main.go")
	if !okGraph || !okFile {
		t.Fatalf("graph or file list missing: graph=%v file=%v", okGraph, okFile)
	}
	if fileRect.X <= graphHeader.X {
		t.Fatalf("right inspector should sit to the right of graph: file.X=%v graph.X=%v", fileRect.X, graphHeader.X)
	}

	// 2. Clicking a file enters review mode: left file tree + right diff, replacing the graph.
	if err := tt.Click("M  main.go"); err != nil {
		t.Fatalf("failed to click file in right inspector: %v", err)
	}
	tt.Frame()
	if !tab.diffOpen || tab.fileSel != 0 {
		t.Fatalf("clicking file should open diff review: diffOpen=%v fileSel=%d", tab.diffOpen, tab.fileSel)
	}
	if _, hasGraphCol := tt.AccessByRole(ui.RoleColumnHeader, "图谱"); hasGraphCol || !tt.HasText("关闭详情") || !tt.HasText("并排") {
		t.Fatalf("review mode should show diff controls and close button without graph table: %v", tt.Texts())
	}
	reviewFileRect, ok := tt.Find("main.go")
	if !ok || reviewFileRect.X >= fileRect.X {
		t.Fatalf("in review mode, file list should move to left of diff: review.X=%v browse.X=%v", reviewFileRect.X, fileRect.X)
	}

	// 3. First Esc steps back to browse mode (right inspector stays open, graph returns).
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.diffOpen || tab.inspecting == zeroHash || !tt.HasText("图谱") || !tt.HasText("main.go") {
		t.Fatalf("first Esc should step back to right inspector: diffOpen=%v inspecting=%x", tab.diffOpen, tab.inspecting)
	}

	// 4. Second Esc closes the right inspector completely.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.inspecting != zeroHash || tt.HasText("main.go") {
		t.Fatalf("second Esc should close right inspector: inspecting=%x", tab.inspecting)
	}
}

func TestInspectFilesPaneStaysRightAnchoredInDiff(t *testing.T) {
	tab := newTab(1, "/tmp/test-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "初始提交", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	tab.inspecting = hashN(1)
	tab.worktree = true
	tab.diffOpen = false
	tab.compareFiles = []fileChange{
		{status: "M", path: "main.go"},
		{status: "M", path: "other.go"},
	}
	tab.diffNote = "测试差异内容"
	a := newApp()
	a.tabs = []*repoTab{tab}
	a.dispatch = func(func()) {}

	tt := ui.NewTester(a.view, 1400, 800)
	defer retireTester(tt)
	tt.Frame()

	listFilter, ok := tt.AccessByRole(ui.RoleTextField, "过滤文件")
	if !ok {
		t.Fatal("missing file filter in right inspector")
	}

	// Entering Diff keeps the file tree anchored on the right at the same position and width
	// once the workspace-main sidebar collapse transition settles.
	if err := tt.Click(tab.compareFiles[0].label()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tab.diffOpen {
		t.Fatal("clicking file did not open diff")
	}

	diffFilter, ok := tt.AccessByRole(ui.RoleTextField, "过滤文件")
	if !ok {
		t.Fatal("missing file filter in diff mode")
	}
	closeBtn, ok := tt.AccessByRole(ui.RoleButton, "关闭详情")
	if !ok {
		t.Fatal("missing close-diff button in diff mode")
	}
	if diffFilter.Bounds.X <= closeBtn.Bounds.X {
		t.Fatalf("expected file tree to stay on the right of diff: diffX=%v fileTreeX=%v", closeBtn.Bounds.X, diffFilter.Bounds.X)
	}
	if dx, dw := diffFilter.Bounds.X-listFilter.Bounds.X, diffFilter.Bounds.W-listFilter.Bounds.W; dx < -2 || dx > 2 || dw < -2 || dw > 2 {
		t.Fatalf("file tree shifted when entering diff: before=(x=%v w=%v) after=(x=%v w=%v)",
			listFilter.Bounds.X, listFilter.Bounds.W, diffFilter.Bounds.X, diffFilter.Bounds.W)
	}
}

func TestDiffBracketShortcutsAndEscapeReturn(t *testing.T) {
	for _, view := range []struct {
		name     string
		fileView int
	}{
		{"list", 0},
		{"tree", 1},
	} {
		t.Run(view.name, func(t *testing.T) {
			tab := diffWrapTestTab()
			tab.diff = preparedDiff(&app{})
			tab.compareFiles = []fileChange{
				{status: "M", path: "a.go"},
				{status: "M", path: "b.go"},
				{status: "M", path: "c.go"},
			}
			tab.fileSel = 0
			a := &app{tabs: []*repoTab{tab}, fileView: view.fileView, dispatch: func(func()) {}}
			defer tab.cancel()

			tt := ui.NewTester(a.view, 1280, 720)
			defer retireTester(tt)
			tt.Frame()

			// Click into the diff editor so focus is no longer on the file list.
			var diffField ui.AccessInfo
			for _, n := range tt.AccessAll() {
				if n.Role == ui.RoleTextField && n.Name != "过滤文件" && n.Name != "搜索提交、代码、分支、作者或路径" && n.Bounds.W > 100 {
					diffField = n
					break
				}
			}
			if diffField.Bounds.W == 0 {
				t.Fatal("missing diff editor field")
			}
			tt.ClickAt(ui.Point{X: diffField.Bounds.X + diffField.Bounds.W/2, Y: diffField.Bounds.Y + 8})
			tt.Frame()

			// ] steps forward, [ steps backward even while focus is inside the diff editor.
			tt.Key(0, ui.KeyBracketRight)
			tt.Frame()
			if tab.fileSel != 1 {
				t.Fatalf("] should advance to file 1, got %d", tab.fileSel)
			}
			tt.Key(0, ui.KeyBracketRight)
			tt.Frame()
			if tab.fileSel != 2 {
				t.Fatalf("second ] should advance to file 2, got %d", tab.fileSel)
			}
			tt.Key(0, ui.KeyBracketLeft)
			tt.Frame()
			if tab.fileSel != 1 {
				t.Fatalf("[ should move back to file 1, got %d", tab.fileSel)
			}

			// Focusing a text input (过滤文件) should NOT trigger [ / ] file stepping.
			if err := tt.Click("过滤文件"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Key(0, ui.KeyBracketRight)
			tt.Frame()
			if tab.fileSel != 1 {
				t.Fatalf("] should not switch files while typing in filter input, got %d", tab.fileSel)
			}

			// Escape returns to the commit graph.
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if tab.diffOpen || tab.fileSel != -1 {
				t.Fatalf("Esc did not return to commit graph: diffOpen=%v fileSel=%d", tab.diffOpen, tab.fileSel)
			}
		})
	}
}

func TestNarrowDiffAutoCollapsesAndRestoresRepoSidebar(t *testing.T) {
	tab := graphTabForWrite()
	tab.inspecting = tab.head
	tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
	tab.fileSel = -1
	tab.diffOpen = false
	tab.diffNote = "测试内容"
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

	tt := ui.NewTester(a.view, 1000, 720)
	defer retireTester(tt)
	tt.Frame()

	// In graph mode, repo sidebar is visible.
	if !a.repoSidebarVisible(1000, tab) {
		t.Fatal("expected repo sidebar visible in graph mode")
	}

	// Entering Diff on a narrow window auto-collapses the repo sidebar.
	if err := tt.Click(tab.compareFiles[0].label()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tab.diffOpen {
		t.Fatal("expected diff to open")
	}
	if a.repoSidebarVisible(1000, tab) {
		t.Fatal("expected repo sidebar auto-collapsed in narrow diff mode")
	}

	// Entering Diff on a wide window also auto-collapses the repo sidebar.
	if a.repoSidebarVisible(1400, tab) {
		t.Fatal("expected repo sidebar auto-collapsed in wide diff mode")
	}

	// One click on toggle-sidebar (or Cmd+B) expands it immediately.
	a.toggleSidebar()
	tt.Frame()
	if !a.repoSidebarVisible(1000, tab) {
		t.Fatal("expected one-click toggleSidebar to expand sidebar in narrow diff mode")
	}

	// Clicking toggle-sidebar again collapses it without hiding sidebar globally.
	a.toggleSidebar()
	tt.Frame()
	if a.repoSidebarVisible(1000, tab) {
		t.Fatal("expected second toggleSidebar to collapse sidebar in narrow diff mode")
	}
	if a.sidebarHidden {
		t.Fatal("narrow diff sidebar toggle should not permanently set sidebarHidden")
	}

	// Exiting Diff automatically restores the repo sidebar.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.diffOpen {
		t.Fatal("expected Esc to exit diff")
	}
	if !a.repoSidebarVisible(1000, tab) {
		t.Fatal("expected repo sidebar restored after exiting narrow diff")
	}
}

func TestCodeReadingViewsKeepSidebarCollapsedAndStepBackWithEscape(t *testing.T) {
	tab := graphTabForWrite()
	tab.inspecting = tab.head
	tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
	tab.fileSel = -1
	tab.diffOpen = false
	tab.diffNote = "测试内容"
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

	tt := ui.NewTester(a.view, 1280, 760)
	defer retireTester(tt)
	tt.Frame()

	// 1. Browse mode shows repo sidebar.
	if !a.repoSidebarVisible(1280, tab) {
		t.Fatal("expected repo sidebar visible in graph mode")
	}

	// 2. Entering Diff auto-collapses repo sidebar.
	a.openInspectFile(tab, 0)
	tt.Frame()
	if a.repoSidebarVisible(1280, tab) {
		t.Fatal("expected repo sidebar collapsed in diff mode")
	}

	// 3. Opening Blame (行追溯) from Diff keeps sidebar collapsed and updates back button semantics.
	blameState := newBlameTabState(tab.path, hashHex(tab.head), "a.go", 1)
	blameTab := &fileDiffTab{
		id:        1,
		file:      fileChange{path: "a.go"},
		blameView: true,
		blame:     blameState,
	}
	tab.fileTabs = []*fileDiffTab{blameTab}
	tab.contentTab = 1
	a.updateWindowPage()
	tt.Frame()
	if a.repoSidebarVisible(1280, tab) {
		t.Fatal("expected repo sidebar to stay collapsed when opening blame from diff")
	}
	if a.fileTabBackLabel(tab) != tr("返回 Diff") {
		t.Fatalf("expected back label 返回 Diff while diff is open, got %q", a.fileTabBackLabel(tab))
	}

	// 4. First Esc closes Blame find bar if open, without leaving Blame.
	blameState.findOpen.Set(true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if blameState.findOpen.Peek() {
		t.Fatal("expected Esc to close blame find bar first")
	}
	if tab.contentTab != 1 {
		t.Fatalf("expected Esc to stay on blame tab after closing find bar, got contentTab=%d", tab.contentTab)
	}

	// 5. Next Esc steps back to Diff while preserving the Blame tab and keeping sidebar collapsed.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.contentTab != 0 || !tab.diffOpen || len(tab.fileTabs) != 1 {
		t.Fatalf("expected Esc to return to diff and preserve blame tab: contentTab=%d diffOpen=%v tabs=%d", tab.contentTab, tab.diffOpen, len(tab.fileTabs))
	}
	if a.repoSidebarVisible(1280, tab) {
		t.Fatal("expected repo sidebar to remain collapsed after returning to diff")
	}

	// 6. Toggling sidebar inside Blame pins it temporarily without setting global sidebarHidden.
	tab.contentTab = 1
	a.updateWindowPage()
	a.toggleSidebar()
	tt.Frame()
	if !a.repoSidebarVisible(1280, tab) {
		t.Fatal("expected toggleSidebar inside blame to expand sidebar")
	}
	if a.sidebarHidden {
		t.Fatal("toggling sidebar inside blame should not mutate global sidebarHidden")
	}
	// Returning to Diff preserves the pinned sidebar during the same reading session.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.repoSidebarVisible(1280, tab) {
		t.Fatal("expected pinned sidebar to stay visible when stepping back from blame to diff")
	}

	// 7. Exiting Diff back to Graph restores sidebar and resets temporary pin.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.diffOpen || !a.repoSidebarVisible(1280, tab) {
		t.Fatalf("expected Esc to exit diff and restore sidebar: diffOpen=%v visible=%v", tab.diffOpen, a.repoSidebarVisible(1280, tab))
	}
	if tab.diffSidebarPinned {
		t.Fatal("expected diffSidebarPinned to reset after exiting code reading mode")
	}
	if a.fileTabBackLabel(tab) != tr("返回提交历史") {
		t.Fatalf("expected back label 返回提交历史 when diff is closed, got %q", a.fileTabBackLabel(tab))
	}
}

func TestDiffFindInView(t *testing.T) {
	tab := newTab(1, "/tmp/test-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "初始提交", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	tab.inspecting = hashN(1)
	tab.diffOpen = true
	tab.compareFiles = []fileChange{
		{status: "M", path: "cmd/main.go"},
	}
	tab.fileSel = 0
	tab.diff = &editor.DiffState{
		Old: editor.NewBuffer("hello world\nline two\n"),
		New: editor.NewBuffer("hello xylring\nline two modified\n"),
	}
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

	tt := ui.NewTester(a.view, 1100, 720)
	// A view is made once: the panes below are remade when their data
	// changes under them.
	defer func() { retireTester(tt) }()
	remount := func() {
		tt.Close()
		tt = ui.NewTester(a.view, 1100, 720)
		tt.Frame()
	}
	tt.Frame()

	// 1. Verify "在 Diff 中查找" button is visible and click it
	if !tt.HasText("在 Diff 中查找") {
		t.Fatalf("缺少在 Diff 中查找按钮: %v", tt.Texts())
	}
	if err := tt.Click("在 Diff 中查找"); err != nil {
		t.Fatalf("点击在 Diff 中查找失败: %v", err)
	}
	tt.Frame()

	// 2. Type query in find bar
	assertFindBarVisible(t, tt)
	tt.Type("xylring")
	tt.Advance(findQueryDelay)
	tt.Frame()
	if tab.diff.Cursor() != len("hello xylring") || !tt.HasText("1 of 1") {
		t.Fatalf("查找未选中匹配: cursor=%d, texts=%v", tab.diff.Cursor(), tt.Texts())
	}
	if path := os.Getenv("XYLRING_FIND_PNG"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("关闭查找"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("查找内容") {
		t.Fatal("关闭后查找框仍然显示")
	}

	// 3. Test Cmd+F shortcut focuses/reopens find when inspecting diff
	tt.Key(commandModifier(), ui.KeyF)
	tt.Frame()
	assertFindBarVisible(t, tt)

	// 4. Test file tab find button
	fileTab := &fileDiffTab{
		id: 1,
		diff: &editor.DiffState{
			Old: editor.NewBuffer("tab old\n"),
			New: editor.NewBuffer("tab new\n"),
		},
	}
	tab.fileTabs = []*fileDiffTab{fileTab}
	tab.contentTab = 1
	remount()

	if !tt.HasText("在 Diff 中查找") {
		t.Fatalf("文件标签页缺少在 Diff 中查找按钮: %v", tt.Texts())
	}
	if err := tt.Click("在 Diff 中查找"); err != nil {
		t.Fatalf("点击标签页在 Diff 中查找失败: %v", err)
	}
	tt.Frame()
	assertFindBarVisible(t, tt)

	// Large-file fallback uses the same bar in its independent editors.
	fileTab.diff = nil
	fileTab.simple = &simpleDiff{
		old: editor.State{Buffer: editor.NewBuffer("old\n"), ReadOnly: true},
		new: editor.State{Buffer: editor.NewBuffer("new\n"), ReadOnly: true},
	}
	remount()
	if err := tt.Click("在 Diff 中查找"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	assertFindBarVisible(t, tt)

	// 5. Test full file tab find button
	fullTab := &fileDiffTab{
		id:       2,
		fullFile: true,
		fullContent: editor.State{
			Buffer: editor.NewBuffer("full file content\n"),
		},
	}
	tab.fileTabs = append(tab.fileTabs, fullTab)
	tab.contentTab = 2
	remount()

	if !tt.HasText("在文件中查找") {
		t.Fatalf("全量文件标签页缺少在文件中查找按钮: %v", tt.Texts())
	}
	if err := tt.Click("在文件中查找"); err != nil {
		t.Fatalf("点击在文件中查找失败: %v", err)
	}
	tt.Frame()
	assertFindBarVisible(t, tt)

	retireTester(tt)
}

func assertFindBarVisible(t *testing.T, tt *ui.Tester) {
	t.Helper()
	field, ok := tt.Find("查找内容")
	if !ok || field.W < 60 || field.H < 20 || !tt.Focused("查找内容") {
		t.Fatalf("查找输入框未完整显示或未获得焦点: %+v", field)
	}
	for _, name := range []string{"区分大小写", "全字匹配", "正则表达式", "在选区中查找", "上一个匹配", "下一个匹配", "关闭查找"} {
		r, ok := tt.Find(name)
		if !ok || r.W < 12 || r.H < 12 || r.X < field.X-8 || r.X+r.W > field.X+field.W+8 {
			t.Fatalf("查找控件 %s 被裁剪: %+v", name, r)
		}
	}
}

func TestDiffFindAboveCollapsedLines(t *testing.T) {
	for _, layout := range []editor.DiffLayout{editor.DiffSplit, editor.DiffUnified} {
		t.Run(fmt.Sprint(layout), func(t *testing.T) {
			common := strings.Repeat("unchanged line\n", 92)
			diff := &editor.DiffState{
				Old:           editor.NewBuffer(common + "old\n" + common),
				New:           editor.NewBuffer(common + "new\n" + common),
				Layout:        layout,
				RenderFindBar: renderFindBar,
			}
			tt := ui.NewTester(func() {
				editor.DiffView(diff).Style(s.Width(s.Fill), s.Height(s.Fill))
			}, 1000, 500)
			defer retireTester(tt)
			tt.Frame()
			diff.Run(editor.Find)
			tt.Frame()
			if !tt.HasText("89 unmodified lines") {
				t.Fatal("缺少顶部折叠条")
			}
			field, ok := tt.Find("查找内容")
			if !ok {
				t.Fatal("缺少查找输入框")
			}
			img := tt.Image()
			x := int(field.X + field.W - 40)
			if img.RGBAAt(x, int(field.Y+6)) != img.RGBAAt(x, int(field.Y+field.H-6)) {
				t.Fatal("查找输入框上半部被折叠条绘制覆盖")
			}
			// The first collapsed-line separator crosses the top of the input.
			tt.ClickAt(ui.Point{X: field.X + 20, Y: field.Y + 2})
			tt.Frame()
			if !tt.HasText("89 unmodified lines") {
				t.Fatal("点击查找框却展开了顶部折叠条")
			}
			if !tt.Focused("查找内容") {
				t.Fatal("折叠条遮挡查找框，点击被折叠条接收")
			}
			tt.Key(commandModifier(), ui.KeyA)
			tt.Type("new")
			tt.Advance(findQueryDelay)
			tt.Frame()
			if !tt.HasText("1 of 1") {
				t.Fatalf("查找未匹配新内容: %v", tt.Texts())
			}
			if path := os.Getenv("XYLRING_FIND_PNG"); path != "" {
				f, err := os.Create(fmt.Sprintf("%s-%d.png", path, layout))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestDiffFindTypingSettles(t *testing.T) {
	for _, layout := range []editor.DiffLayout{editor.DiffSplit, editor.DiffUnified} {
		t.Run(fmt.Sprint(layout), func(t *testing.T) {
			common := strings.Repeat("unchanged line\n", 300)
			diff := &editor.DiffState{
				Old:           editor.NewBuffer(common + "old\n"),
				New:           editor.NewBuffer(common + "if needle\nif next\n"),
				Layout:        layout,
				RenderFindBar: renderFindBar,
			}
			tt := ui.NewTester(func() {
				editor.DiffView(diff).Style(s.Width(s.Fill), s.Height(s.Fill))
			}, 1100, 500)
			defer retireTester(tt)
			tt.Frame()
			diff.Run(editor.Find)
			tt.Frame()
			panel, _ := tt.Find("文件内查找")
			// The status row keeps its room with an empty query, so the panel
			// does not grow as the first character arrives.
			tt.Key(commandModifier(), ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			tt.Frame()
			if empty, _ := tt.Find("文件内查找"); empty != panel {
				t.Fatalf("清空后面板伸缩: %+v, 期望 %+v", empty, panel)
			}
			cursor, scroll := diff.Cursor(), diff.ScrollY()
			for _, char := range []string{"i", "f"} {
				tt.Type(char)
				tt.Advance(100 * time.Millisecond)
				if diff.Cursor() != cursor || diff.ScrollY() != scroll {
					t.Fatal("输入未结束时正文发生了定位跳动")
				}
				if typing, _ := tt.Find("文件内查找"); typing != panel {
					t.Fatalf("输入中面板伸缩: %+v, 期望 %+v", typing, panel)
				}
			}
			tt.Advance(findQueryDelay)
			if !tt.HasText("1 of 2") || diff.Cursor() != len(common+"if") {
				t.Fatalf("输入停顿后未定位匹配: cursor=%d texts=%v", diff.Cursor(), tt.Texts())
			}
			if after, _ := tt.Find("文件内查找"); after != panel {
				t.Fatalf("结果更新导致面板伸缩: before=%+v after=%+v", panel, after)
			}
			for range 3 {
				scroll := diff.ScrollY()
				tt.Frame()
				if tt.FrameRequested() || diff.ScrollY() != scroll || !tt.Focused("查找内容") {
					t.Fatal("匹配后视图没有稳定或输入框丢失焦点")
				}
			}
			// Enter searches the latest input without waiting for the delay.
			tt.Type(" needle")
			tt.Key(0, ui.KeyEnter)
			if !tt.HasText("1 of 1") || diff.Cursor() != len(common+"if needle") {
				t.Fatalf("回车没有立即查询最新输入: %v", tt.Texts())
			}
			// Clearing the query removes matches immediately.
			tt.Key(commandModifier(), ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			if tt.HasText("1 of 1") || tt.HasText("No results") {
				t.Fatal("清空后仍显示旧结果")
			}
		})
	}
}

func TestDiffFindUsesOneBarAcrossBothSides(t *testing.T) {
	diff := &editor.DiffState{
		Old:           editor.NewBuffer("needle on old side\nold text\n"),
		New:           editor.NewBuffer("needle on new side\nnew text\n"),
		Layout:        editor.DiffSplit,
		RenderFindBar: renderFindBar,
	}
	tt := ui.NewTester(func() {
		editor.DiffView(diff).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 1100, 500)
	defer retireTester(tt)
	tt.Frame()
	fields := func() int {
		count := 0
		for _, info := range tt.AccessAll() {
			if info.Name == "查找内容" {
				count++
			}
		}
		return count
	}
	for _, side := range []string{"Old text", "New text"} {
		if err := tt.Click(side); err != nil {
			t.Fatal(err)
		}
		diff.Run(editor.Find)
		tt.Frame()
		if got := fields(); got != 1 || !tt.Focused("查找内容") {
			t.Fatalf("从 %s 打开查找后有 %d 个输入框，焦点应在唯一的输入框上", side, got)
		}
		tt.Key(commandModifier(), ui.KeyA)
		tt.Type("needle")
		tt.Advance(findQueryDelay)
		first := "1 of 2"
		second := "2 of 2"
		if tt.HasText(second) {
			first, second = second, first
		}
		if !tt.HasText(first) {
			t.Fatalf("应找到左右两侧的匹配项: %v", tt.Texts())
		}
		if err := tt.Click("下一个匹配"); err != nil {
			t.Fatal(err)
		}
		if !tt.HasText(second) {
			t.Fatalf("下一项应跳到另一侧: %v", tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if got := fields(); got != 0 {
			t.Fatalf("关闭查找后仍有 %d 个输入框", got)
		}
	}
}
