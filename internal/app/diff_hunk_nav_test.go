package app

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/editor"
)

// preparedDiff returns a diff whose texts change two lines, so it has two
// hunks, as fileDiffContent renders one.
func preparedDiff(a *app) *editor.DiffState {
	var oldLines, newLines []string
	for i := 1; i <= 20; i++ {
		line := "line " + strings.Repeat("x", i)
		oldLines = append(oldLines, line)
		if i == 4 || i == 16 {
			line = "changed " + line
		}
		newLines = append(newLines, line)
	}
	d := &editor.DiffState{
		Old: editor.NewBuffer(strings.Join(oldLines, "\n") + "\n"),
		New: editor.NewBuffer(strings.Join(newLines, "\n") + "\n"),
	}
	a.prepareDiffState(d)
	return d
}

func TestPrepareDiffStateSharesOptionsAndHunkKeys(t *testing.T) {
	a := &app{diffLayout: 1, diffWrap: true}
	d := preparedDiff(a)
	if !d.Wrap {
		t.Fatal("折行没进 DiffState")
	}
	if d.Layout != editor.DiffUnified {
		t.Fatal("排版没进 DiffState")
	}
	plain := func(key ui.Key) editor.Command {
		for _, b := range d.Bindings {
			if b.Mods == 0 && b.ThenKey == 0 && b.Key == key {
				return b.Command
			}
		}
		return editor.NoCommand
	}
	if plain(ui.KeyJ) != editor.NextHunk || plain(ui.KeyK) != editor.PreviousHunk {
		t.Fatalf("J / K 没绑到改动块导航: J=%v K=%v", plain(ui.KeyJ), plain(ui.KeyK))
	}
	// 默认的改动块快捷键随平台走：macOS 是 ⌘F8，其他平台是 Alt+F5。
	wantMods, wantKey := ui.Cmd, ui.KeyF8
	if runtime.GOOS != "darwin" {
		wantMods, wantKey = ui.Alt, ui.KeyF5
	}
	if !slices.ContainsFunc(d.Bindings, func(b editor.Binding) bool {
		return b.Mods == wantMods && b.Key == wantKey && b.Command == editor.NextHunk
	}) {
		t.Fatalf("默认的改动块绑定 %v+%v 被顶掉了", wantMods, wantKey)
	}
}

// TestDiffHunkNavUsesTheCursorsLine 验证第 2 步的前置问题：mygo 的 gotoHunk
// 按光标所在行找下一个改动块（gitdiff.go），而 diff 在被点过之前光标就落第 0 行，
// 所以 J 从第一个改动块开始，不需要我们自己维护改动块游标。
func TestDiffHunkNavUsesTheCursorsLine(t *testing.T) {
	a := &app{}
	d := preparedDiff(a)
	tt := ui.NewTester(func() {
		editor.DiffView(d).Key("diff")
	}, 900, 500)
	defer retireTester(tt)
	tt.Frame()
	hunks := d.Hunks()
	if len(hunks) != 2 {
		t.Fatalf("应有 2 个改动块，得到 %d 个", len(hunks))
	}
	if line := d.CursorPos().Line; line != 0 {
		t.Fatalf("没点过的 diff 光标应在第 0 行，实为第 %d 行", line)
	}
	if !d.Run(editor.NextHunk) {
		t.Fatal("J 没有跳转")
	}
	if line := d.CursorPos().Line; line != hunks[0].NewStart {
		t.Fatalf("J 应停在第 %d 行（第一个改动块），停在 %d", hunks[0].NewStart, line)
	}
	d.Run(editor.NextHunk)
	if line := d.CursorPos().Line; line != hunks[1].NewStart {
		t.Fatalf("J 应停在第 %d 行（第二个改动块），停在 %d", hunks[1].NewStart, line)
	}
	d.Run(editor.PreviousHunk)
	if line := d.CursorPos().Line; line != hunks[0].NewStart {
		t.Fatalf("K 应回到第 %d 行，停在 %d", hunks[0].NewStart, line)
	}
}

// TestDiffHunkNavKeyReachesTheDiff 确认 J / K 走的是 DiffState.Bindings：
// 点进 diff 后按 J 跳到下一个改动块，K 回到上一个。
func TestDiffHunkNavKeyReachesTheDiff(t *testing.T) {
	tab := diffWrapTestTab()
	tab.reader.diff = preparedDiff(&app{})
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
	defer tab.cancel()
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()
	hunks := tab.reader.diff.Hunks()
	// The new side's text, the rightmost diff text field (excluding the file filter input).
	var newSide ui.AccessInfo
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleTextField && n.Name != "过滤文件" && n.Name != "搜索提交、代码、分支、作者或路径" && n.Bounds.W > 100 && n.Bounds.X > newSide.Bounds.X {
			newSide = n
		}
	}
	if newSide.Bounds.W == 0 {
		t.Fatal("找不到 diff 文本")
	}
	tt.ClickAt(ui.Point{X: newSide.Bounds.X + newSide.Bounds.W/2, Y: newSide.Bounds.Y + 8})
	tt.Frame()
	if tab.reader.diff.Cursor() == 0 {
		t.Fatal("点进 diff 没有产生光标")
	}
	before := tab.reader.diff.CursorPos().Line
	want := hunks[0].NewStart
	for _, h := range hunks {
		if h.NewStart > before {
			want = h.NewStart
			break
		}
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if got := tab.reader.diff.CursorPos().Line; got != want {
		t.Fatalf("J 应从第 %d 行跳到第 %d 行，停在 %d", before, want, got)
	}
	next := hunks[0].NewStart
	for _, h := range hunks {
		if h.NewStart > want {
			next = h.NewStart
			break
		}
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if got := tab.reader.diff.CursorPos().Line; got != next {
		t.Fatalf("第二个 J 应跳到第 %d 行，停在 %d", next, got)
	}
	tt.Key(0, ui.KeyK)
	tt.Frame()
	if got := tab.reader.diff.CursorPos().Line; got != want {
		t.Fatalf("K 应回到第 %d 行，停在 %d", want, got)
	}
}

func TestDiffToolbarEnhancements(t *testing.T) {
	a := &app{diffLayout: 0, diffConnectors: true}
	d := preparedDiff(a)
	if !d.Connectors {
		t.Fatal("prepareDiffState 应透传 diffConnectors")
	}

	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			ui.Row().Children(func() {
				diffStatsSummary(d)
				diffHunkNavControls(d)
				diffExpandToggle(d)
				a.diffDisplayOptionsMenu(nil, a.diffLayout)
			})
			editor.DiffView(d).Key("diff")
		})
	}, 900, 500)
	defer retireTester(tt)
	tt.Frame()

	hunks := d.Hunks()
	if len(hunks) != 2 {
		t.Fatalf("应有 2 个差异块，得到 %d 个", len(hunks))
	}

	// 点击“下一个差异块”从起点跳到第 1 块，再跳到第 2 块，再点不越界。
	if err := tt.Click("下一个差异块"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := d.CursorPos().Line; got != hunks[0].NewStart {
		t.Fatalf("首次点下一个应停在第 %d 行，实为 %d", hunks[0].NewStart, got)
	}
	if err := tt.Click("下一个差异块"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := d.CursorPos().Line; got != hunks[1].NewStart {
		t.Fatalf("第二次点下一个应停在第 %d 行，实为 %d", hunks[1].NewStart, got)
	}
	if err := tt.Click("下一个差异块"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := d.CursorPos().Line; got != hunks[1].NewStart {
		t.Fatalf("末块再点下一个应停在第 %d 行，实为 %d", hunks[1].NewStart, got)
	}
	if err := tt.Click("上一个差异块"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := d.CursorPos().Line; got != hunks[0].NewStart {
		t.Fatalf("点上一个应回到第 %d 行，实为 %d", hunks[0].NewStart, got)
	}

	// 展开/收起全部上下文。
	if d.Expanded() {
		t.Fatal("初始应折叠未修改上下文")
	}
	if err := tt.Click("展开全部上下文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !d.Expanded() {
		t.Fatal("点击展开后 Expanded() 应为 true")
	}
	if err := tt.Click("折叠未修改上下文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.Expanded() {
		t.Fatal("点击折叠后 Expanded() 应为 false")
	}

	// 切换连接带开关。
	if err := tt.Click("显示选项"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("连接带"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.diffConnectors {
		t.Fatal("点击连接带后应关闭")
	}
}

func TestSettingsDiffConnectorsRowVisibleAndToggleable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := newApp()
	if a.diffConnectors {
		t.Fatal("newApp 默认应关闭连接带")
	}
	if a.preferences().Connectors {
		t.Fatal("默认状态下 Connectors 应为 false")
	}
	a.settings = settingsState{open: true, page: settingsPageDiff}
	tt := ui.NewTester(a.view, 900, 760)
	defer retireTester(tt)
	tt.Frame()
	el, ok := tt.AccessByRole(ui.RoleSwitch, "并排差异显示连接带")
	if !ok {
		t.Fatal("设置页缺少「并排差异显示连接带」开关")
	}
	if el.Bounds.W <= 0 || el.Bounds.H <= 0 || el.Bounds.Y+el.Bounds.H > 760 {
		t.Fatalf("开关尺寸或位置异常: %+v", el.Bounds)
	}
	if err := tt.Click("并排差异显示连接带"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.diffConnectors {
		t.Fatal("点击开关后 diffConnectors 应为 true")
	}
	if !a.preferences().Connectors {
		t.Fatal("开启后 preferences().Connectors 应为 true")
	}
	if err := tt.Click("并排差异显示连接带"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.diffConnectors || a.preferences().Connectors {
		t.Fatal("再次点击开关后应重新关闭连接带")
	}
}
