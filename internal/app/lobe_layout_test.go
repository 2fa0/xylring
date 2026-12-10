package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func saveLobePreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("LOBE_UI_PNG_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestLobeModalLayouts(t *testing.T) {
	cases := []struct {
		name, title, action string
		prepare             func(*app)
		view                func(*app)
	}{
		{"write", "新建分支", "创建", func(a *app) { a.showWrite = true; a.write.kind = writeBranch; a.write.name = "feature/example" }, (*app).commitWriteModal},
		{"fetch", "获取远程", "获取", func(a *app) { a.showFetch = true; a.fetch.remotes = []string{"origin"} }, (*app).fetchModal},
		{"compare", "比较", "开始比较", func(a *app) { a.showCompare = true; a.compareFrom = "main"; a.compareTo = "feature/example" }, (*app).comparisonModal},
		{"operation", "设置身份", "执行", func(a *app) {
			a.showOperation = true
			a.op.action = "设置身份"
			a.op.repo = "/work/example"
			a.op.ready = true
			a.op.output = strings.Repeat("user.name=Example\n", 40)
		}, (*app).operationModal},
		{"ring", "本仓库年轮记录", "关闭", func(a *app) { a.tabs[0].ring.open = true; a.tabs[0].ring.status = "未开启" }, (*app).ringModal},
		{"discard", "确定丢弃文件修改？", "确定丢弃", func(a *app) { a.promptDiscardWorktreeFile(a.tabs[0], fileChange{path: "src/example.go"}) }, (*app).discardModal},
		{"push", "推送当前分支？", "推送", func(a *app) {
			a.showPush = true
			a.push = pushDialog{path: a.tabs[0].path, branch: "main", upstream: "origin/main"}
		}, (*app).pushModal},
		{"folder-import-init", "当前目录不是 Git 仓库", "初始化 Git 仓库", func(a *app) {
			a.openFolderImportInit("/work/empty-dir")
		}, (*app).folderImportModal},
		{"folder-import-repos", "导入 Git 仓库", "导入 (2)", func(a *app) {
			a.openFolderImportRepos("/work/projects", []string{"/work/projects/alpha", "/work/projects/beta"})
		}, (*app).folderImportModal},
	}
	for _, tc := range cases {
		for _, size := range [][2]int{{420, 320}, {1100, 720}} {
			for _, dark := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/dark=%t", tc.name, size[0], dark), func(t *testing.T) {
					tab := graphTabForWrite()
					a := &app{tabs: []*repoTab{tab}}
					tc.prepare(a)
					tt := ui.NewTester(func() { tc.view(a) }, float32(size[0]), float32(size[1]))
					defer retireTester(tt)
					tt.SetDark(dark)
					tt.Frame()
					tt.Frame()
					dialog, ok := tt.AccessByRole(ui.RoleDialog, tc.title)
					if !ok {
						t.Fatalf("missing dialog %q: %v", tc.title, tt.Texts())
					}
					if dialog.Bounds.X < 0 || dialog.Bounds.Y < 0 || dialog.Bounds.X+dialog.Bounds.W > float32(size[0]) || dialog.Bounds.Y+dialog.Bounds.H > float32(size[1]) {
						t.Fatalf("dialog outside window: %+v", dialog.Bounds)
					}
					for _, name := range []string{"关闭对话框", tc.action} {
						btn, ok := tt.AccessByRole(ui.RoleButton, name)
						if !ok || btn.Bounds.H <= 0 || btn.Bounds.Y < dialog.Bounds.Y || btn.Bounds.Y+btn.Bounds.H > dialog.Bounds.Y+dialog.Bounds.H+1 {
							t.Fatalf("action %q clipped: %+v dialog=%+v", name, btn.Bounds, dialog.Bounds)
						}
					}
					saveLobePreview(t, tt, fmt.Sprintf("%s-%d-dark-%t", tc.name, size[0], dark))
					tt.Key(0, ui.KeyEscape)
					tt.Frame()
					if _, ok := tt.AccessByRole(ui.RoleDialog, tc.title); ok {
						t.Fatal("Escape did not dismiss idle dialog")
					}
				})
			}
		}
	}
}

func TestLobeModalBusyDismissAndCancel(t *testing.T) {
	open, busy, cancelled := true, true, false
	view := func() {
		appModal(&open, "执行任务", 500, func() bool { return busy }, func() { ui.Text("正在执行") }, func() {
			ui.Button("取消执行").OnClick(func() {
				cancelled = true
				busy = false
			})
		})
	}
	tt := ui.NewTester(view, 420, 320)
	defer func() { retireTester(tt) }()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !open {
		t.Fatal("Escape dismissed running job")
	}
	tt.ClickAt(ui.Point{X: 1, Y: 1})
	tt.Frame()
	if !open {
		t.Fatal("backdrop dismissed running job")
	}
	if err := tt.Click("取消执行"); err != nil {
		t.Fatal(err)
	}
	if !cancelled {
		t.Fatal("cancel action unavailable")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if open {
		t.Fatal("idle dialog did not close")
	}
	open = true
	// A dialog closed for good opens again as a view is made anew.
	tt.Close()
	tt = ui.NewTester(view, 420, 320)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("关闭对话框"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if open {
		t.Fatal("header close did not work after reopening")
	}
}

func TestLobeSearchClearFocusAndLoading(t *testing.T) {
	tab := newTab(1, "/work/example")
	tab.query = historyQuery{term: "existing", kind: "说明"}
	tab.searchText = "author:Alice"
	tab.locate = tab.searchText
	submissions := 0
	view := func() {
		ui.Row().Style(s.Width(360)).Children(func() {
			omniSearchField(tab, func() { submissions++ })
		})
	}
	tt := ui.NewTester(view, 420, 100)
	defer func() { retireTester(tt) }()
	remount := func() {
		tt.Close()
		tt = ui.NewTester(view, 420, 100)
		tt.Frame()
	}
	tt.Frame()
	if err := tt.Click("清空搜索输入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("path:README")
	tt.Frame()
	if tab.searchText != "path:README" || tab.query.term != "existing" || submissions != 0 {
		t.Fatalf("clear lost focus or changed filter: text=%q query=%+v submits=%d", tab.searchText, tab.query, submissions)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if submissions != 1 {
		t.Fatalf("Enter submissions=%d", submissions)
	}
	tab.loading = true
	tab.query.term = tab.searchText
	tab.query.kind = tab.searchKind
	// The field reads the search as it is made: mount it again while the
	// search runs.
	remount()
	if _, ok := tt.Find("正在搜索"); !ok {
		t.Fatal("loading indicator missing")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if submissions != 1 {
		t.Fatal("loading search submitted twice")
	}
	tab.loading = false
	remount()
	if _, ok := tt.AccessByRole(ui.RoleButton, "搜索"); !ok {
		t.Fatal("search action did not return")
	}
}

func TestLobeFileTabsIndicatorAndClose(t *testing.T) {
	tab := newTab(1, "/work/example")
	tab.fileTabs = []*fileDiffTab{{id: 1, file: fileChange{path: "src/first.go"}}, {id: 2, file: fileChange{path: "src/second.go"}}}
	tab.contentTab = 1
	a := &app{tabs: []*repoTab{tab}}
	view := func() { a.fileTabBar(tab) }
	tt := ui.NewTester(view, 420, 100)
	defer func() { retireTester(tt) }()
	tt.Frame()
	if err := tt.Click("second.go · " + shortHash(tab.fileTabs[1].to)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if tab.contentTab != 2 {
		t.Fatal("tab switch failed")
	}
	saveLobePreview(t, tt, "file-tabs")
	a.closeFileTab(tab, 0)
	tt.Frame()
	tt.Frame()
	if tab.contentTab != 1 || len(tab.fileTabs) != 1 {
		t.Fatal("closing earlier tab lost selection")
	}
	a.closeAllFileTabs(tab)
	tt.Frame()
	tt.Frame()
	tab.fileTabs = []*fileDiffTab{{id: 3, file: fileChange{path: "third.go"}}}
	tab.contentTab = 1
	// The bar reads the tabs as it is made: mount it again with the new ones.
	tt.Close()
	tt = ui.NewTester(view, 420, 100)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("third.go") {
		t.Fatal("tabs did not return after removal")
	}
}

func TestLobeMainLayout(t *testing.T) {
	for _, size := range [][2]int{{860, 560}, {1200, 760}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/dark=%t", size[0], dark), func(t *testing.T) {
				tab := graphTabForWrite()
				a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
				tt := ui.NewTester(a.view, float32(size[0]), float32(size[1]))
				defer retireTester(tt)
				tt.SetDark(dark)
				tt.Frame()
				tt.Advance(200 * time.Millisecond)
				tt.Frame()
				field, ok := tt.AccessByRole(ui.RoleTextField, "搜索提交、代码、分支、作者或路径")
				if !ok || field.Bounds.W < 80 || field.Bounds.X < 0 || field.Bounds.X+field.Bounds.W > float32(size[0]) {
					t.Fatalf("search clipped: %+v", field.Bounds)
				}
				tt.Key(commandModifier(), ui.KeyP)
				tt.Type("author:Alice")
				tt.Frame()
				if tab.searchText != "author:Alice" {
					t.Fatal("search shortcut lost focus")
				}
				if err := tt.Click("清空搜索输入"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if tab.searchText != "" || tab.locate != "" {
					t.Fatal("clear restored old query")
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				saveLobePreview(t, tt, fmt.Sprintf("main-%d-dark-%t", size[0], dark))
			})
		}
	}
}

func TestLobeEmptyStates(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			tab := newTab(1, "/work/example")
			tab.loaded = true
			tab.query.term = "needle"
			a := &app{tabs: []*repoTab{tab}}
			tt := ui.NewTester(a.view, 860, 560)
			defer retireTester(tt)
			tt.SetDark(dark)
			tt.Frame()
			if !tt.HasText("没有匹配的提交") || !tt.HasText("退出筛选") {
				t.Fatalf("search empty state missing: %q", tt.Texts())
			}
			yellow := tt.Image()
			if yellow == nil {
				t.Fatal("no image")
			}
			saveLobePreview(t, tt, fmt.Sprintf("empty-commits-dark-%t", dark))
		})
	}
}

func TestLobePathHeader(t *testing.T) {
	path := "/work/xylring/cmd/xylring-main/compare.go"
	for _, dark := range []bool{false, true} {
		for _, width := range []int{860, 420} {
			t.Run(fmt.Sprintf("%d/dark=%t", width, dark), func(t *testing.T) {
				tt := ui.NewTester(func() {
					ui.Row().Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
						paneIconButton("back", "返回提交历史", iconBack)
						pathBreadcrumb("path", path)
						ui.Text("1 / 3").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						paneIconButton("copy", "复制路径", iconCopy)
						paneIconButton("open", "在新标签页打开", iconOpenTab)
					})
				}, float32(width), 44)
				defer retireTester(tt)
				tt.SetDark(dark)
				tt.Frame()
				r, ok := tt.Find("…/xylring-main/compare.go")
				if !ok || r.X+r.W > float32(width) {
					t.Fatalf("路径头溢出: %+v", r)
				}
				saveLobePreview(t, tt, fmt.Sprintf("path-header-%d-dark-%t", width, dark))
			})
		}
	}
}
