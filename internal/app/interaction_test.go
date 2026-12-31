package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDragAndDropOpenRepo(t *testing.T) {
	dir := t.TempDir()
	initBareAndWorktree(t, dir)

	updates := make(chan func(), 64)
	a := &app{
		dispatch: func(fn func()) {
			updates <- fn
		},
		recentWrites: make(chan []string, 4),
	}

	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	// Copy now lives in the drag overlay, which shows only while dragging;
	// the empty state relies on the import button alone.
	if !tt.HasText("导入仓库") {
		t.Fatal("empty state missing import button")
	}

	// Simulate dropping the repository directory into the window
	taken := tt.DropFiles(ui.Point{X: 200, Y: 200}, dir)
	if !taken {
		t.Fatal("DropFiles was not accepted by the window")
	}

	// Drain background scan updates
	waitUpdates(t, updates, func() bool {
		return a.activeTab() != nil && a.activeTab().loaded
	})

	tab := a.activeTab()
	if tab == nil || tab.path != dir {
		t.Fatalf("expected active repo %q, got %+v", dir, tab)
	}
	if a.showHome {
		t.Fatal("expected showHome to be false after dropping folder")
	}
	retireTester(tt)
}

func TestSidebarRepoContextMenu(t *testing.T) {
	dir1 := filepath.Join(t.TempDir(), "repo-one")
	dir2 := filepath.Join(t.TempDir(), "repo-two")
	_ = os.MkdirAll(dir1, 0o755)
	_ = os.MkdirAll(dir2, 0o755)

	tab1 := newTab(1, dir1)
	tab1.loaded = true
	tab1.title = "repo-one"
	tab1.branch = "main"

	tab2 := newTab(2, dir2)
	tab2.loaded = true
	tab2.title = "repo-two"
	tab2.branch = "dev"

	a := &app{
		tabs:     []*repoTab{tab1, tab2},
		active:   0,
		dispatch: func(fn func()) {},
	}

	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	// 1. Right click on repo-two in sidebar
	if err := tt.RightClick("repo-two"); err != nil {
		t.Fatalf("RightClick failed: %v", err)
	}

	revealName := "在访达中显示"
	if runtime.GOOS == "windows" {
		revealName = "在资源管理器中显示"
	} else if runtime.GOOS != "darwin" {
		revealName = "在文件管理器中显示"
	}

	for _, want := range []string{revealName, "在终端中打开", "复制路径", "关闭仓库"} {
		if !tt.HasText(want) {
			t.Fatalf("missing menu item %q in %v", want, tt.Texts())
		}
	}

	// 跨行移动时，新行应立即接管高亮，上一行也应在同一帧恢复。
	tt.Advance(time.Second)
	terminal, _ := tt.Find("在终端中打开")
	copyPath, _ := tt.Find("复制路径")
	tt.MoveTo(terminal.Center())
	tt.Advance(time.Second)
	// 取文字左侧内边距，避开字形。
	x := int(terminal.X) + 5
	terminalY := int(terminal.Center().Y)
	copyY := int(copyPath.Center().Y)
	before := tt.Image()
	highlight := before.RGBAAt(x, terminalY)
	normal := before.RGBAAt(x, copyY)
	if highlight == normal {
		t.Fatal("悬停菜单项没有高亮")
	}
	// 高亮菜单项的文字色必须与背景保持高对比度，避免蓝底黑字。
	bgCol := s.RGB(highlight.R, highlight.G, highlight.B)
	var maxContrast float64
	for py := int(terminal.Y); py < int(terminal.Y+terminal.H); py++ {
		for px := int(terminal.X); px < int(terminal.X+terminal.W); px++ {
			c := before.RGBAAt(px, py)
			if r := contrastRatio(s.RGB(c.R, c.G, c.B), bgCol); r > maxContrast {
				maxContrast = r
			}
		}
	}
	if maxContrast < 4.5 {
		t.Fatalf("高亮菜单项文字与背景对比度不足：%.2f（背景 %v）", maxContrast, highlight)
	}
	tt.MoveTo(copyPath.Center())
	after := tt.Image()
	if after.RGBAAt(x, terminalY) != normal || after.RGBAAt(x, copyY) != highlight {
		t.Fatalf("菜单高亮未在同一帧切换：%v / %v，预期 %v / %v", after.RGBAAt(x, terminalY), after.RGBAAt(x, copyY), normal, highlight)
	}
	tt.Key(0, ui.KeyEnd)
	if !tt.Focused("关闭仓库") || tt.Image().RGBAAt(x, copyY) != normal {
		t.Fatal("键盘切换焦点后鼠标所在项仍然高亮")
	}

	// 2. Test 复制路径
	if err := tt.Click("复制路径"); err != nil {
		t.Fatalf("Click(复制路径) failed: %v", err)
	}
	tt.Frame()
	if tt.Clipboard() != dir2 {
		t.Fatalf("expected clipboard %q, got %q", dir2, tt.Clipboard())
	}

	// 3. Right click again and choose 关闭仓库
	if err := tt.RightClick("repo-two"); err != nil {
		t.Fatalf("RightClick failed: %v", err)
	}
	if err := tt.Click("关闭仓库"); err != nil {
		t.Fatalf("Click(关闭仓库) failed: %v", err)
	}
	tt.Frame()

	if len(a.tabs) != 1 || a.tabs[0].path != dir1 {
		t.Fatalf("expected only repo-one remaining, got tabs=%+v", a.tabs)
	}
	retireTester(tt)
}

func TestRecentRepoContextMenu(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-recent-project")
	_ = os.MkdirAll(dir, 0o755)

	a := &app{
		recent:   []string{dir},
		showHome: true,
		dispatch: func(fn func()) {},
	}

	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	if err := tt.RightClick("my-recent-project"); err != nil {
		t.Fatalf("RightClick on recent repo failed: %v", err)
	}

	if !tt.HasText("复制路径") {
		t.Fatalf("expected context menu for recent repo item, texts=%v", tt.Texts())
	}

	if err := tt.Click("复制路径"); err != nil {
		t.Fatalf("Click(复制路径) failed: %v", err)
	}
	tt.Frame()
	if tt.Clipboard() != dir {
		t.Fatalf("expected clipboard %q, got %q", dir, tt.Clipboard())
	}

	// Right click again and choose remove
	if err := tt.RightClick("my-recent-project"); err != nil {
		t.Fatalf("RightClick failed: %v", err)
	}
	if err := tt.Click("从最近列表中移除"); err != nil {
		t.Fatalf("Click(从最近列表中移除) failed: %v", err)
	}
	tt.Frame()
	if len(a.recent) != 0 {
		t.Fatalf("expected recent list to be empty, got %v", a.recent)
	}
	retireTester(tt)
}

func TestGlobalAlertBannerDismissAndCopy(t *testing.T) {
	tab := newTab(1, "/tmp/sample-repo")
	tab.loaded = true
	tab.branch = "main"

	errMsg := "Fetch 失败：无法解析远程主机 github.com"
	a := &app{
		tabs:       []*repoTab{tab},
		banner:     errMsg,
		bannerPath: tab.path,
		dispatch:   func(fn func()) {},
	}

	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	if !tt.HasText(errMsg) {
		t.Fatalf("expected global alert banner with message %q, but texts are %q", errMsg, tt.Texts())
	}

	// Test copy button
	if err := tt.Click("复制错误信息"); err != nil {
		t.Fatalf("clicking banner-copy-err failed: %v", err)
	}
	if tt.Clipboard() != errMsg {
		t.Fatalf("expected clipboard %q, got %q", errMsg, tt.Clipboard())
	}

	// Test close button
	if err := tt.Click("关闭提示"); err != nil {
		t.Fatalf("clicking banner-close failed: %v", err)
	}
	tt.Frame()
	if a.banner != "" {
		t.Fatalf("expected banner cleared, got %q", a.banner)
	}
	if tt.HasText(errMsg) {
		t.Fatal("banner still visible after closing")
	}
	retireTester(tt)
}

// 看板这类没有仓库上下文的页面，报错必须说清是哪个仓库。
func TestGlobalAlertBannerNamesRepoWithoutTab(t *testing.T) {
	withTempBoardConfig(t)
	missing := "/tmp/gone/legacy-project"
	errMsg := "找不到这个仓库：" + missing
	a := &app{
		showBoard:  true,
		banner:     errMsg,
		bannerPath: missing,
		dispatch:   func(fn func()) {},
	}

	tt := ui.NewTester(a.view, 1200, 760)
	defer retireTester(tt)
	tt.Frame()

	if !tt.HasText(missing) {
		t.Fatalf("expected the failure to name its repository, texts are %q", tt.Texts())
	}
	if err := tt.Click("复制错误信息"); err != nil {
		t.Fatalf("clicking banner-copy-err failed: %v", err)
	}
	if tt.Clipboard() != errMsg {
		t.Fatalf("expected clipboard %q, got %q", errMsg, tt.Clipboard())
	}
}

// Git 自己报的错（如 fetch 失败）不带路径，横幅要补上位置。
func TestGlobalAlertBannerAddsMissingRepoLocation(t *testing.T) {
	withTempBoardConfig(t)
	dir := "/tmp/work/alpha"
	errMsg := "无法解析远程主机 github.com"
	a := &app{
		showBoard:  true,
		banner:     errMsg,
		bannerPath: dir,
		dispatch:   func(fn func()) {},
	}

	tt := ui.NewTester(a.view, 1200, 760)
	defer retireTester(tt)
	tt.Frame()

	if !tt.HasText(errMsg) || !tt.HasText(dir) {
		t.Fatalf("expected error and its repository, texts are %q", tt.Texts())
	}
	if err := tt.Click("复制错误信息"); err != nil {
		t.Fatalf("clicking banner-copy-err failed: %v", err)
	}
	if want := errMsg + "\n" + dir; tt.Clipboard() != want {
		t.Fatalf("expected clipboard %q, got %q", want, tt.Clipboard())
	}
}

func TestNotifySuccessDeliversToastAndNotice(t *testing.T) {
	tab := newTab(1, "/tmp/sample-repo")
	tab.loaded = true
	a := &app{
		tabs:     []*repoTab{tab},
		dispatch: func(fn func()) {},
	}

	a.notifySuccess(tab, "已切换到分支 dev")
	if tab.notice != "已切换到分支 dev" {
		t.Fatalf("expected tab.notice '已切换到分支 dev', got %q", tab.notice)
	}
	if a.pendingToast != "已切换到分支 dev" {
		t.Fatalf("expected pendingToast '已切换到分支 dev', got %q", a.pendingToast)
	}

	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	if a.pendingToast != "" {
		t.Fatalf("expected pendingToast consumed, got %q", a.pendingToast)
	}
	retireTester(tt)
}

func TestFolderImportModalInteraction(t *testing.T) {
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	_ = os.MkdirAll(alpha, 0o755)
	_ = os.MkdirAll(beta, 0o755)
	initBareAndWorktree(t, alpha)
	initBareAndWorktree(t, beta)

	updates := make(chan func(), 64)
	a := &app{
		persist:      false,
		showHome:     true,
		dispatch:     func(fn func()) { updates <- fn },
		recentWrites: make(chan []string, 4),
	}

	tt := ui.NewTester(a.view, 1000, 700)
	defer retireTester(tt)

	a.openFolderImportRepos(root, []string{alpha, beta})
	tt.Frame()

	// Cancel keeps showHome intact and imports nothing.
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("missing cancel button: %v", err)
	}
	tt.Frame()
	if a.folderImport.open || !a.showHome || len(a.tabs) != 0 || len(a.found) != 0 {
		t.Fatalf("cancel modified state: open=%v showHome=%v tabs=%d found=%v", a.folderImport.open, a.showHome, len(a.tabs), a.found)
	}

	// Re-open, toggle Select All off, pick only beta, and import.
	a.openFolderImportRepos(root, []string{alpha, beta})
	tt.Frame()
	if err := tt.Click("全选"); err != nil {
		t.Fatalf("missing select-all checkbox: %v", err)
	}
	tt.Frame()
	if !tt.HasText("导入 (0)") {
		t.Fatalf("expected 导入 (0) after unchecking all, texts=%v", tt.Texts())
	}
	if err := tt.Click("beta"); err != nil {
		t.Fatalf("missing beta checkbox: %v", err)
	}
	tt.Frame()
	if !tt.HasText("导入 (1)") {
		t.Fatalf("expected 导入 (1) after selecting beta, texts=%v", tt.Texts())
	}
	if err := tt.Click("导入 (1)"); err != nil {
		t.Fatalf("failed to click import button: %v", err)
	}
	tt.Frame()

	if a.folderImport.open {
		t.Fatal("expected dialog closed after import")
	}
	if a.showHome {
		t.Fatal("expected showHome false after import")
	}
	if len(a.tabs) != 1 || a.tabs[0].path != beta {
		t.Fatalf("expected only beta opened, got tabs=%+v", a.tabs)
	}
	if len(a.found) != 0 {
		t.Fatalf("expected no sidebar multi-repo list when importing single selected repo, got found=%v", a.found)
	}
	for _, tab := range a.tabs {
		tab.cancel()
	}
}

func initBareAndWorktree(t *testing.T, dir string) {
	t.Helper()
	ctx := context.Background()
	_, _ = runGit(ctx, dir, "init", "-b", "main")
	_, _ = runGit(ctx, dir, "config", "user.name", "Tester")
	_, _ = runGit(ctx, dir, "config", "user.email", "tester@example.com")
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Hello"), 0o644)
	_, _ = runGit(ctx, dir, "add", ".")
	_, _ = runGit(ctx, dir, "commit", "-m", "init commit")
}

func TestSidebarRepoColorTagsAndFilter(t *testing.T) {
	dir1 := filepath.Join(t.TempDir(), "repo-one")
	dir2 := filepath.Join(t.TempDir(), "repo-two")
	dir3 := filepath.Join(t.TempDir(), "repo-three")
	wtDir := filepath.Join(t.TempDir(), "repo-wt")
	for _, d := range []string{dir1, dir2, dir3, wtDir} {
		_ = os.MkdirAll(d, 0o755)
	}

	tab1 := newTab(1, dir1)
	tab1.loaded = true
	tab1.title = "repo-one"
	tab1.branch = "main"
	tab1.worktrees = []repoWorktree{{path: wtDir, branch: "feat-wt"}}

	tab2 := newTab(2, dir2)
	tab2.loaded = true
	tab2.title = "repo-two"
	tab2.branch = "dev"

	tab3 := newTab(3, dir3)
	tab3.loaded = true
	tab3.title = "repo-three"
	tab3.branch = "topic"

	a := &app{
		tabs:     []*repoTab{tab1, tab2, tab3},
		active:   0,
		dispatch: func(fn func()) {},
	}
	tt := ui.NewTester(a.view, 1200, 760)
	defer retireTester(tt)
	tt.Frame()

	if err := tt.RightClick("repo-two"); err != nil {
		t.Fatalf("RightClick failed: %v", err)
	}
	if err := tt.Click("蓝色"); err != nil {
		t.Fatalf("Click(蓝色) failed: %v", err)
	}
	tt.Frame()
	if got := a.repoColors[dir2]; got != "blue" {
		t.Fatalf("expected repo-two color blue, got %q", got)
	}

	// Clicking the already-selected color dot clears the tag directly
	if err := tt.RightClick("repo-two"); err != nil {
		t.Fatalf("RightClick failed: %v", err)
	}
	blueDot, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "蓝色")
	if !ok {
		t.Fatal("expected 蓝色 radio dot in top-level context menu")
	}
	tt.ClickAt(ui.Point{X: blueDot.Bounds.X + blueDot.Bounds.W/2, Y: blueDot.Bounds.Y + blueDot.Bounds.H/2})
	tt.Frame()
	if _, ok := a.repoColors[dir2]; ok {
		t.Fatalf("expected repo-two color cleared, got %+v", a.repoColors)
	}

	// Worktree sub-row should not show inline color tags
	if err := tt.RightClick("feat-wt"); err != nil {
		t.Fatalf("RightClick on worktree failed: %v", err)
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "蓝色"); ok {
		t.Fatal("worktree row should not have inline color tag dots")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 2. Color filter bar (including untagged) & group by color toggle
	a.setRepoColor(dir1, "blue")
	a.setRepoColor(dir2, "red")
	tt.Frame()

	if !tt.HasText("全部") {
		t.Fatalf("expected color filter bar with 全部, texts=%v", tt.Texts())
	}
	if err := tt.Click("玫瑰粉"); err != nil {
		t.Fatalf("Click(玫瑰粉) filter failed: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleToggleButton, "按颜色分组"); ok {
		t.Fatal("group toggle should be hidden when filtering by color")
	}
	if a.repoColorFilter != "red" {
		t.Fatalf("expected repoColorFilter=red, got %q", a.repoColorFilter)
	}
	if tt.HasText("repo-one") || !tt.HasText("repo-two") || tt.HasText("repo-three") {
		t.Fatalf("expected only rose repo-two visible when filtered, texts=%v", tt.Texts())
	}

	if err := tt.Click("无标签"); err != nil {
		t.Fatalf("Click(无标签) filter failed: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleToggleButton, "按颜色分组"); ok {
		t.Fatal("group toggle should be hidden when filtering untagged repos")
	}
	if a.repoColorFilter != repoColorFilterUntagged {
		t.Fatalf("expected repoColorFilter=%q, got %q", repoColorFilterUntagged, a.repoColorFilter)
	}
	if tt.HasText("repo-one") || tt.HasText("repo-two") || !tt.HasText("repo-three") {
		t.Fatalf("expected only untagged repo-three visible when filtered, texts=%v", tt.Texts())
	}

	if err := tt.Click("全部"); err != nil {
		t.Fatalf("Click(全部) filter failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("repo-one") || !tt.HasText("repo-two") || !tt.HasText("repo-three") {
		t.Fatalf("expected all repos visible after clearing filter, texts=%v", tt.Texts())
	}

	origOrder := slices.Clone(a.repoOrder)
	if err := tt.Click("按颜色分组"); err != nil {
		t.Fatalf("Click(按颜色分组) failed: %v", err)
	}
	tt.Frame()
	if !a.repoGroupByColor {
		t.Fatal("expected repoGroupByColor=true after toggle")
	}
	wantGrouped := []string{dir2, dir1, dir3}
	if got := a.visibleRepoItems(); !slices.Equal(got, wantGrouped) {
		t.Fatalf("expected grouped visibleRepoItems %v, got %v", wantGrouped, got)
	}
	if !slices.Equal(a.repoOrder, origOrder) {
		t.Fatalf("expected grouping not to overwrite repoOrder %v, got %v", origOrder, a.repoOrder)
	}

	if err := tt.Click("按颜色分组"); err != nil {
		t.Fatalf("Click(按颜色分组) off failed: %v", err)
	}
	tt.Frame()
	if a.repoGroupByColor {
		t.Fatal("expected repoGroupByColor=false after second toggle")
	}
	wantRestored := []string{dir1, dir2, dir3}
	if got := a.visibleRepoItems(); !slices.Equal(got, wantRestored) {
		t.Fatalf("expected original order restored %v, got %v", wantRestored, got)
	}
}

func TestRecentRepoColorTag(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-recent-project")
	_ = os.MkdirAll(dir, 0o755)

	a := &app{
		showHome: true,
		recent:   []string{dir},
		dispatch: func(fn func()) {},
	}
	tt := ui.NewTester(a.view, 1000, 700)
	defer retireTester(tt)
	tt.Frame()

	if err := tt.RightClick("my-recent-project"); err != nil {
		t.Fatalf("RightClick on recent repo failed: %v", err)
	}
	if err := tt.Click("绿色"); err != nil {
		t.Fatalf("Click(绿色) failed: %v", err)
	}
	tt.Frame()
	if got := a.repoColors[dir]; got != "green" {
		t.Fatalf("expected recent repo color green, got %q", got)
	}
}

func TestRepoColorMenuKeyboard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "repo-keyboard")
	a := &app{showHome: true, recent: []string{path}, dispatch: func(fn func()) {}}
	tt := ui.NewTester(a.view, 1000, 700)
	defer retireTester(tt)
	tt.Frame()

	if err := tt.RightClick("repo-keyboard"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := a.repoColors[path]; got != "orange" {
		t.Fatalf("expected keyboard to select orange, got %q", got)
	}
}

func TestNestedRepoColorGroupFilterAndSort(t *testing.T) {
	base := t.TempDir()
	waf := filepath.Join(base, "demo-group")
	child1 := filepath.Join(waf, "service-api")
	child2 := filepath.Join(waf, "web-app")
	other := filepath.Join(base, "xylring")
	for _, p := range []string{waf, child1, child2, other} {
		_ = os.MkdirAll(p, 0o755)
	}

	tabWaf := newTab(1, waf)
	tabWaf.loaded = true
	tabWaf.title = "demo-group"
	tabWaf.branch = "main"

	a := &app{
		tabs:      []*repoTab{tabWaf},
		active:    0,
		foundFrom: base,
		found:     []string{waf, child1, child2, other},
		repoColors: map[string]string{
			waf:    "blue",
			child1: "green", // stale color on nested child should be ignored
			other:  "red",
		},
		dispatch: func(fn func()) {},
	}

	// repoColorStats only considers top-level group roots
	items := a.repoItems()
	topLevel, _, _ := a.sidebarWorktreeOwnership(items)
	used, hasUntagged := a.repoColorStats(items, topLevel, buildRepoGroups(items))
	if len(used) != 2 || used[0].id != "red" || used[1].id != "blue" || hasUntagged {
		t.Fatalf("expected used colors [red, blue] without untagged, got %+v untagged=%v", used, hasUntagged)
	}

	tt := ui.NewTester(a.view, 1200, 760)
	defer retireTester(tt)
	tt.Frame()

	// Nested child repo should not show inline color tags in context menu
	if err := tt.RightClick("service-api"); err != nil {
		t.Fatalf("RightClick on nested repo failed: %v", err)
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "蓝色"); ok {
		t.Fatal("nested child repo should not have inline color tag dots")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Filtering by parent's blue tag should include parent + all nested children
	if err := tt.Click("蓝色"); err != nil {
		t.Fatalf("Click(蓝色) filter failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("demo-group") || !tt.HasText("service-api") || !tt.HasText("web-app") || tt.HasText("xylring") {
		t.Fatalf("expected WAF group (parent + children) visible and xylring hidden, texts=%v", tt.Texts())
	}

	// Clearing filter restores all repos
	if err := tt.Click("全部"); err != nil {
		t.Fatalf("Click(全部) filter failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("xylring") {
		t.Fatalf("expected xylring visible after clearing filter, texts=%v", tt.Texts())
	}

	// Grouping by color orders group roots only (rose before blue) and keeps children attached without mutating repoOrder
	a.repoGroupByColor = true
	wantItems := []string{other, waf, child1, child2}
	if got := a.visibleRepoItems(); !slices.Equal(got, wantItems) {
		t.Fatalf("expected grouped visibleRepoItems %v, got %v", wantItems, got)
	}
	if len(a.repoOrder) != 0 {
		t.Fatalf("expected repoOrder untouched, got %v", a.repoOrder)
	}
}

func TestRepoColorGroupEdgeCasesAndPersistence(t *testing.T) {
	base := t.TempDir()
	var dirs []string
	var tabs []*repoTab
	colors := make(map[string]string)
	for i, tag := range repoColorTags {
		d := filepath.Join(base, "repo-"+tag.id)
		_ = os.MkdirAll(d, 0o755)
		tab := newTab(i+1, d)
		tab.loaded = true
		tab.title = filepath.Base(d)
		tab.branch = "main"
		dirs = append(dirs, d)
		tabs = append(tabs, tab)
		colors[d] = tag.id
	}
	untagged := filepath.Join(base, "repo-untagged")
	_ = os.MkdirAll(untagged, 0o755)
	untaggedTab := newTab(99, untagged)
	untaggedTab.loaded = true
	untaggedTab.title = "repo-untagged"
	untaggedTab.branch = "main"
	dirs = append(dirs, untagged)
	tabs = append(tabs, untaggedTab)

	a := &app{
		tabs:       tabs,
		active:     0,
		repoOrder:  slices.Clone(dirs),
		repoColors: colors,
		repoSplit:  208,
		dispatch:   func(fn func()) {},
	}
	tt := ui.NewTester(a.view, 1000, 720)
	defer retireTester(tt)
	tt.Frame()

	// 1. Narrow sidebar (208px) with all 7 colors + untagged must keep group toggle clickable
	//    and expose toggle accessibility role/checked state.
	if err := tt.Click("按颜色分组"); err != nil {
		t.Fatalf("Click(按颜色分组) in 208px sidebar failed: %v", err)
	}
	tt.Frame()
	if !a.repoGroupByColor {
		t.Fatal("expected repoGroupByColor=true in narrow sidebar")
	}
	if a.repoListState.Reorder == nil {
		t.Fatal("expected Reorder enabled within color groups while grouped")
	}
	if node, ok := tt.AccessByRole(ui.RoleToggleButton, "按颜色分组"); !ok || !node.Checked {
		t.Fatalf("expected RoleToggleButton checked for 按颜色分组, ok=%v node=%+v", ok, node)
	}
	repoRows := 0
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleListItem && node.Bounds.X < a.repoSplit {
			if node.Name == "" {
				t.Fatal("color group spacing appeared as an unnamed sidebar item")
			}
			repoRows++
		}
	}
	if repoRows != len(dirs) {
		t.Fatalf("expected %d accessible sidebar rows, got %d", len(dirs), repoRows)
	}
	firstRepo, hasFirst := tt.Find("repo-red")
	secondRepo, hasSecond := tt.Find("repo-orange")
	if !hasFirst || !hasSecond {
		t.Fatal("expected rose and orange repositories in the sidebar")
	}
	tt.ClickAt(ui.Point{X: secondRepo.X + 4, Y: (firstRepo.Y + firstRepo.H/2 + secondRepo.Y + secondRepo.H/2) / 2})
	if a.active != 0 {
		t.Fatal("clicking the gap between color groups switched the active repository")
	}
	if err := tt.Click("无标签"); err != nil {
		t.Fatalf("Click(无标签) failed: %v", err)
	}
	tt.Frame()
	if node, ok := tt.AccessByRole(ui.RoleToggleButton, "无标签"); !ok || !node.Checked {
		t.Fatalf("expected RoleToggleButton checked for 无标签, ok=%v node=%+v", ok, node)
	}
	if err := tt.Click("全部"); err != nil {
		t.Fatalf("Click(全部) failed: %v", err)
	}
	tt.Frame()

	// 1b. A shorter window puts the end of the grouped list below the viewport.
	tt.Resize(1000, 300)
	a.repoListState.ScrollTo(0, s.Start)
	tt.Frame()
	before, _ := a.repoListState.Visible()
	a.repoListState.ScrollToEnd()
	tt.Frame()
	first, last := a.repoListState.Visible()
	if first <= before || last < first || last >= len(dirs) {
		t.Fatalf("expected the first visible row to advance from %d, got [%d, %d]", before, first, last)
	}
	wantVisible := dirs[first : last+1]
	if gotVisible := a.visibleRepoPaths(); !slices.Equal(gotVisible, wantVisible) {
		t.Fatalf("visibleRepoPaths mismatch after scrolling grouped list: got %v, want %v", gotVisible, wantVisible)
	}

	// 2. Removing the last color tag restores drag reorder while keeping user's grouping preference.
	for _, d := range dirs {
		a.setRepoColor(d, "")
	}
	tt.Frame()
	if !a.repoGroupByColor {
		t.Fatal("expected repoGroupByColor preference preserved after clearing tags")
	}
	if a.repoListState.Reorder == nil {
		t.Fatal("expected Reorder re-enabled when no color tags remain")
	}

	// 3. Session persistence round-trip preserves RepoGroupByColor and manual RepoOrder
	//    using isolated userConfigDir (safe across macOS/Linux/Windows).
	configDir := t.TempDir()
	oldConfigDir := userConfigDir
	userConfigDir = func() (string, error) { return configDir, nil }
	defer func() { userConfigDir = oldConfigDir }()
	a.setRepoColor(dirs[1], "red")
	a.setRepoColor(dirs[0], "blue")
	a.persist = true
	a.sessionReady = true
	a.sessionLoaded = true
	a.queueSession()
	a.flushSessionOnClose()
	if a.sessionDone != nil {
		<-a.sessionDone
	}

	loaded := loadSession()
	if !loaded.RepoGroupByColor {
		t.Fatal("expected RepoGroupByColor=true in saved session")
	}
	if !slices.Equal(loaded.RepoOrder, dirs) {
		t.Fatalf("expected saved RepoOrder %v, got %v", dirs, loaded.RepoOrder)
	}
	restored := newApp()
	if !restored.repoGroupByColor {
		t.Fatal("expected restored app to keep repoGroupByColor=true")
	}
}

func TestColorFilterDoesNotRebuildWorkspace(t *testing.T) {
	dir1 := "/home/alice/projects/alpha"
	dir2 := "/home/alice/projects/beta"
	dir3 := "/home/alice/projects/gamma"
	tab := newTab(1, dir1)
	defer tab.cancel()
	tab.commits = []commit{{hash: hashN(1), subject: "base"}}
	tab.head = tab.commits[0].hash
	tab.loaded = true
	a := &app{
		tabs:                []*repoTab{tab},
		found:               []string{dir1, dir2, dir3},
		repoColors:          map[string]string{dir1: "blue", dir2: "red", dir3: "yellow"},
		repoSummaries:       map[string]repoSummary{dir1: {branch: "main"}, dir2: {branch: "main"}, dir3: {branch: "main"}},
		reviewBuildCounters: &reviewBuildMetrics{},
	}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()
	beforeWS := a.reviewBuildCounters.workspace

	for range 5 {
		for _, label := range []string{"玫瑰粉", "蓝色", "黄色", "全部"} {
			if err := tt.Click(label); err != nil {
				t.Fatalf("Click(%q) failed: %v", label, err)
			}
			tt.Frame()
		}
	}
	if afterWS := a.reviewBuildCounters.workspace; afterWS != beforeWS {
		t.Fatalf("color filter rebuilt workspace: before=%d after=%d", beforeWS, afterWS)
	}
	a.bumpRepoSummaryRev()
	tt.Frame()
	if afterWS := a.reviewBuildCounters.workspace; afterWS != beforeWS {
		t.Fatalf("repoSummaryRev rebuilt workspace: before=%d after=%d", beforeWS, afterWS)
	}
}

func TestSidebarUpdatesWorktreeColorOptions(t *testing.T) {
	parent, child := "/home/alice/projects/demo-app", "/home/alice/projects/service-api"
	tab := newTab(1, parent)
	defer tab.cancel()
	a := &app{tabs: []*repoTab{tab}, found: []string{parent, child}, repoColors: map[string]string{parent: "blue", child: "red"}, repoSummaries: make(map[string]repoSummary)}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()
	if err := tt.Click("玫瑰粉"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.repoColorFilter != "red" {
		t.Fatal("missing initial filter")
	}
	a.installRepoSummary(parent, repoSummary{branch: "main", worktrees: []repoWorktree{{path: child}}, worktreesChecked: time.Now()})
	tt.Frame()
	if a.repoColorFilter != "" {
		t.Fatal("filter survived loss of its last root")
	}
	if _, ok := tt.Find("玫瑰粉"); ok {
		t.Fatal("stale worktree color filter")
	}
	list := a.repoListState.view
	a.installRepoSummary(parent, repoSummary{branch: "release"})
	tt.Frame()
	if list != a.repoListState.view || !tt.HasText("release") {
		t.Fatalf("branch change should update one row: %v", tt.Texts())
	}
}

func TestRefreshKeepsMountedFileRows(t *testing.T) {
	for _, tree := range []bool{false, true} {
		tab := newTab(1, "/home/alice/projects/demo-app")
		defer tab.cancel()
		f := fileChange{path: "main.go", status: "M", hasStat: true, added: 12}
		tab.setCompareFiles([]fileChange{f})
		a := &app{tabs: []*repoTab{tab}}
		tt := ui.NewTester(func() {
			if tree {
				a.fileTreeList(tab)
			} else {
				a.fileFlatList(tab)
			}
		}, 900, 620)
		defer retireTester(tt)
		tt.Frame()
		list, outline := tab.fileList.view, tab.fileOutline.view
		if !tt.HasText("+12") {
			t.Fatalf("initial counts missing: %v", tt.Texts())
		}
		f.added = 27
		tab.setCompareFiles([]fileChange{f})
		tt.Frame()
		if !tt.HasText("+27") || tt.HasText("+12") || list != tab.fileList.view || outline != tab.fileOutline.view {
			t.Fatalf("tree=%v failed to update in place: %v", tree, tt.Texts())
		}
	}
}

func TestBoardDrawerTracksSelectedTaskOnly(t *testing.T) {
	tasks := boardWallFixture(2)
	a := &app{showBoard: true, board: boardState{loaded: true, selectedID: tasks[0].ID, file: boardFile{Tasks: tasks}}}
	a.syncBoardDrafts(tasks[0])
	before := a.currentWindowDrawer()
	next := slices.Clone(tasks)
	next[1].Title = "other"
	a.applyBoardFile(boardFile{Tasks: next})
	if a.currentWindowDrawer() != before {
		t.Fatal("unrelated change invalidated drawer")
	}
	next = slices.Clone(next)
	next[0].Title = "selected"
	a.applyBoardFile(boardFile{Tasks: next})
	if a.currentWindowDrawer() == before {
		t.Fatal("drawer missed selected task change")
	}
}

func TestAnnualExpansionKeepsPage(t *testing.T) {
	a := &app{}
	a.ensureViewSignals()
	v := &a.annual
	counts := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7}
	builds := 0
	tt := ui.NewTester(func() {
		ui.DynamicOn(a.annualContentState, func(annualScreenState) {
			builds++
			ui.DynamicOn(func() bool { return v.screen.Get().expandAgents }, func(bool) {
				v.rankCard("agents", tr("Agent 分布"), counts, s.Palette.Accent, &v.expandAgents)
			})
		})
	}, 720, 650)
	defer retireTester(tt)
	tt.Frame()
	if err := tt.Click("展开全部 (7)"); err != nil {
		t.Fatal(err)
	}
	a.updateWindowPage()
	tt.Frame()
	if builds != 1 || !tt.HasText("收起") {
		t.Fatalf("builds=%d texts=%v", builds, tt.Texts())
	}
}
