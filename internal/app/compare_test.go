package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestParseCompareRange(t *testing.T) {
	from, to, three, err := parseCompareRange("main", "feature")
	if err != nil || from != "main" || to != "feature" || three {
		t.Fatalf("two fields: %q %q three=%v %v", from, to, three, err)
	}
	from, to, three, err = parseCompareRange("HEAD", "abc..def")
	if err != nil || from != "abc" || to != "def" || three {
		t.Fatalf("two-dot: %q %q three=%v %v", from, to, three, err)
	}
	from, to, three, err = parseCompareRange("HEAD", "abc...def")
	if err != nil || from != "abc" || to != "def" || !three {
		t.Fatalf("three-dot: %q %q three=%v %v", from, to, three, err)
	}
	if _, _, _, err = parseCompareRange("", ""); err == nil {
		t.Fatal("empty accepted")
	}
	if _, _, _, err = parseCompareRange("", "main..."); err == nil {
		t.Fatal("empty three-dot accepted")
	}
}

func TestParseNameStatusZ(t *testing.T) {
	files := parseNameStatusZ([]byte("R050\x00说明.txt\x00文档.txt\x00A\x00sub/a.go\x00"))
	if len(files) != 2 || files[0].status != "R" || files[0].oldPath != "说明.txt" || files[0].path != "文档.txt" {
		t.Fatalf("name-status %+v", files)
	}
	if files[1].status != "A" || files[1].path != "sub/a.go" {
		t.Fatalf("add %+v", files[1])
	}
}

func TestParseNumStatZ(t *testing.T) {
	stats := parseNumStatZ([]byte("381\t545\tDisperse.md\x001\t0\tb c.txt\x00-\t-\tbin.dat\x000\t0\t\x00旧.txt\x00新.txt\x00"))
	if len(stats) != 4 {
		t.Fatalf("stats %+v", stats)
	}
	if stats[0].path != "Disperse.md" || stats[0].added != 381 || stats[0].deleted != 545 || stats[0].binary {
		t.Fatalf("text %+v", stats[0])
	}
	if stats[1].path != "b c.txt" || stats[1].added != 1 || stats[1].deleted != 0 {
		t.Fatalf("space %+v", stats[1])
	}
	if stats[2].path != "bin.dat" || !stats[2].binary {
		t.Fatalf("binary %+v", stats[2])
	}
	if stats[3].oldPath != "旧.txt" || stats[3].path != "新.txt" || stats[3].added != 0 || stats[3].deleted != 0 {
		t.Fatalf("rename %+v", stats[3])
	}
	files := []fileChange{
		{status: "M", path: "Disperse.md"},
		{status: "A", path: "b c.txt"},
		{status: "A", path: "bin.dat"},
		{status: "R", path: "新.txt", oldPath: "旧.txt"},
	}
	applyNumStat(files, stats)
	if !files[0].hasStat || files[0].added != 381 || files[0].deleted != 545 {
		t.Fatalf("apply text %+v", files[0])
	}
	if !files[2].hasStat || !files[2].binary {
		t.Fatalf("apply binary %+v", files[2])
	}
	if !files[3].hasStat || files[3].path != "新.txt" {
		t.Fatalf("apply rename %+v", files[3])
	}
}
func TestCompareFilesAcrossBranches(t *testing.T) {
	dir, git := initTestRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o600)
	git("add", "a.txt")
	git("commit", "-m", "base")
	git("checkout", "-b", "feature")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("new\n"), 0o600)
	git("add", "-A")
	git("commit", "-m", "change")

	ctx := context.Background()
	mainHash, err := resolveCommit(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	featHash, err := resolveCommit(ctx, dir, "feature")
	if err != nil {
		t.Fatal(err)
	}
	files, err := compareFiles(ctx, dir, hashHex(mainHash), hashHex(featHash))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files %+v", files)
	}
	got := map[string]string{}
	for _, f := range files {
		got[f.path] = f.status
	}
	if got["a.txt"] != "M" || got["b.txt"] != "A" {
		t.Fatalf("status %+v", files)
	}
	byPath := map[string]fileChange{}
	for _, f := range files {
		byPath[f.path] = f
	}
	if !byPath["a.txt"].hasStat || byPath["a.txt"].added != 1 || byPath["a.txt"].deleted != 1 {
		t.Fatalf("a.txt stats %+v", byPath["a.txt"])
	}
	if !byPath["b.txt"].hasStat || byPath["b.txt"].added != 1 || byPath["b.txt"].deleted != 0 {
		t.Fatalf("b.txt stats %+v", byPath["b.txt"])
	}
	oldb, note, err := readBlob(ctx, dir, hashHex(mainHash), "a.txt")
	if err != nil || note != "" || string(oldb) != "one\n" {
		t.Fatalf("old blob %q note %q err %v", oldb, note, err)
	}
}

func TestCompareThreeDot(t *testing.T) {
	dir, git := initTestRepo(t)
	os.WriteFile(filepath.Join(dir, "shared.txt"), []byte("base\n"), 0o600)
	git("add", "shared.txt")
	git("commit", "-m", "base")
	git("checkout", "-b", "feature")
	os.WriteFile(filepath.Join(dir, "feat.txt"), []byte("feat\n"), 0o600)
	git("add", "feat.txt")
	git("commit", "-m", "feature change")
	git("checkout", "main")
	os.WriteFile(filepath.Join(dir, "main.txt"), []byte("main\n"), 0o600)
	git("add", "main.txt")
	git("commit", "-m", "main change")

	ctx := context.Background()
	mainHash, err := resolveCommit(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	featHash, err := resolveCommit(ctx, dir, "feature")
	if err != nil {
		t.Fatal(err)
	}
	base, err := mergeBase(ctx, dir, mainHash, featHash)
	if err != nil {
		t.Fatal(err)
	}
	two, err := compareFiles(ctx, dir, hashHex(mainHash), hashHex(featHash))
	if err != nil {
		t.Fatal(err)
	}
	three, err := compareFiles(ctx, dir, hashHex(base), hashHex(featHash))
	if err != nil {
		t.Fatal(err)
	}
	twoGot := map[string]string{}
	for _, f := range two {
		twoGot[f.path] = f.status
	}
	threeGot := map[string]string{}
	for _, f := range three {
		threeGot[f.path] = f.status
	}
	if twoGot["feat.txt"] != "A" || twoGot["main.txt"] != "D" {
		t.Fatalf("two-dot %+v", two)
	}
	if threeGot["feat.txt"] != "A" || threeGot["main.txt"] != "" {
		t.Fatalf("three-dot %+v", three)
	}
}

func TestCompareModal(t *testing.T) {
	tab := newTab(1, "/tmp/prototype-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "画出提交图谱", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if err := tt.Click("比较"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("开始比较") || !tt.HasText("从分叉点起") {
		t.Fatalf("对话框文本：%q", tt.Texts())
	}
	if !tt.HasText("比较") || !tt.HasText("从") || !tt.HasText("到") {
		t.Fatalf("缺少核心字段：texts=%q", tt.Texts())
	}
	a.compareFrom, a.compareTo = "main", "feature"
	tt.Frame()
	if err := tt.Click("交换"); err != nil {
		t.Fatal(err)
	}
	if a.compareFrom != "feature" || a.compareTo != "main" {
		t.Fatalf("交换失败：from=%q to=%q", a.compareFrom, a.compareTo)
	}
}

func TestComparisonView(t *testing.T) {
	tab := newTab(1, "/tmp/prototype-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "画出提交图谱", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	tab.comparison = &commitComparison{from: hashN(2), to: hashN(1), fromLabel: "main", toLabel: "feature", threeDot: true}
	tab.compareFiles = []fileChange{
		{status: "M", path: "a.txt"},
		{status: "A", path: "b.txt"},
	}
	tab.fileSel = 0
	tab.fileSplit = 28
	tab.diffNote = "没有载入内容"
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	for _, text := range []string{"main", "...", "feature", "M  a.txt", "A  b.txt", "返回", "关闭详情"} {
		if !tt.HasText(text) {
			t.Fatalf("缺少 %q，当前文本：%q", text, tt.Texts())
		}
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	if tab.comparison != nil || !tt.HasText("画出提交图谱") || !tt.HasText("图谱") {
		t.Fatalf("返回后图谱丢了：comp=%v texts=%q", tab.comparison != nil, tt.Texts())
	}
}

func TestRefSuggestions(t *testing.T) {
	tab := newTab(1, "/tmp/repo")
	tab.branch = "feature"
	tab.refs = map[[20]byte][]refInfo{
		hashN(1): {
			{name: "main", kind: refBranch},
			{name: "v1.0.0", kind: refTag},
		},
		hashN(2): {
			{name: "origin/main", kind: refRemote},
			{name: "feature", kind: refBranch},
		},
	}
	tab.commits = []commit{
		{hash: hashN(3), subject: "commit three"},
	}
	sugs := tab.refSuggestions()
	has := func(list []string, item string) bool {
		for _, s := range list {
			if s == item {
				return true
			}
		}
		return false
	}
	if !has(sugs, "feature") || !has(sugs, "main") || !has(sugs, "HEAD") || !has(sugs, "origin/main") || !has(sugs, "v1.0.0") {
		t.Fatalf("suggestions missing refs: %v", sugs)
	}
	if !has(sugs, shortHash(hashN(3))) {
		t.Fatalf("suggestions missing commit hash: %v", sugs)
	}
}

func TestInspectPaneKeepsGraph(t *testing.T) {
	tab := newTab(1, "/tmp/prototype-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), parents: [][20]byte{hashN(2)}, author: "Ada", subject: "画出提交图谱", when: 1700000000},
		{hash: hashN(2), author: "Ada", subject: "初始提交", when: 1700000000},
	}
	for i := range tab.commits {
		tab.graph.add(&tab.commits[i])
	}
	tab.head = tab.commits[0].hash
	tab.inspecting = tab.commits[0].hash
	tab.compareFiles = []fileChange{{status: "M", path: "graph.go"}}
	tab.fileSel = 0
	tab.fileSplit = 28
	tab.diffNote = "没有载入内容"
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	for _, text := range []string{"画出提交图谱", "图谱", "M  graph.go", "Ada", "搜索"} {
		if !tt.HasText(text) {
			t.Fatalf("缺少 %q，当前文本：%q", text, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	if tab.inspecting != zeroHash || tt.HasText("M  graph.go") {
		t.Fatalf("Esc 后仍停在详情：inspect=%v texts=%q", tab.inspecting != zeroHash, tt.Texts())
	}
}

func TestJumpToHashMissing(t *testing.T) {
	tab := newTab(1, "/tmp/prototype-repo")
	tab.commits = []commit{{hash: hashN(1), subject: "one"}}
	a := &app{tabs: []*repoTab{tab}}
	a.jumpToHash(tab, hashN(2))
	if tab.locateErr == "" || tab.selected != -1 {
		t.Fatalf("locateErr=%q selected=%d", tab.locateErr, tab.selected)
	}
}

func TestInspectAndLocateCommit(t *testing.T) {
	dir, git := initTestRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o600)
	git("add", "a.txt")
	git("commit", "-m", "初始提交")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o600)
	git("add", "a.txt")
	git("commit", "-m", "画出提交图谱")

	tab := newTab(1, dir)
	ctx := context.Background()
	meta, err := loadMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	var commits []commit
	if err := streamAllCommits(ctx, dir, pageFirst, func(c commit) error {
		commits = append(commits, c)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	updates := make(chan func(), 32)
	a := &app{
		persist:  false,
		tabs:     []*repoTab{tab},
		dispatch: func(fn func()) { updates <- fn },
	}
	installHistoryForTest(a, tab, meta, commits, pageFirst)
	tab.loaded = true
	defer tab.cancel()

	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if err := tt.Click("画出提交图谱"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, updates, "M  a.txt")
	if tab.inspecting == zeroHash || !tt.HasText("图谱") {
		t.Fatalf("单击后没有留在图谱：inspect=%v texts=%q", tab.inspecting != zeroHash, tt.Texts())
	}

	tab.selected = -1
	tab.selection.Clear()
	a.closeInspection(tab)
	tt.Frame()
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, updates, "M  a.txt")
	if tab.selected != 0 || tab.commits[tab.selected].hash != tab.head {
		t.Fatalf("定位 HEAD 落在 %d hash=%x head=%x", tab.selected, tab.commits[max(tab.selected, 0)].hash, tab.head)
	}
}

func waitText(t *testing.T, tt *ui.Tester, updates <-chan func(), want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainUpdates(updates)
		tt.Frame()
		if tt.HasText(want) {
			return
		}
		// Wait for the next worker callback instead of sleeping blindly.
		select {
		case fn := <-updates:
			fn()
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatalf("缺少 %q，当前文本：%q", want, tt.Texts())
}

func TestFileLineStats(t *testing.T) {
	tab := newTab(1, "/tmp/prototype-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "画出提交图谱", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	tab.inspecting = hashN(1)
	tab.compareFiles = []fileChange{
		{status: "M", path: "docs/a.md", added: 381, deleted: 545, hasStat: true},
		{status: "A", path: "bin.dat", binary: true, hasStat: true},
	}
	tab.fileSel = 0
	tab.fileSplit = 28
	tab.diffNote = "没有载入内容"
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	for _, text := range []string{"+381", "-545", "a.md", "bin.dat"} {
		if !tt.HasText(text) {
			t.Fatalf("列表缺少 %q，当前文本：%q", text, tt.Texts())
		}
	}
	if tt.HasText("+0") || tt.HasText("-0") {
		t.Fatalf("二进制文件不该显示行数：%q", tt.Texts())
	}
	if err := tt.Click("树"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("+381") || !tt.HasText("-545") {
		t.Fatalf("树状缺少行数：%q", tt.Texts())
	}
	r, ok := tt.Find("a.md")
	if !ok {
		t.Fatal("missing a.md")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	if tt.HasText("+381") || tt.HasText("-545") {
		t.Fatalf("树状悬停后行数还露在菜单外：%q", tt.Texts())
	}
}

func TestTakeScrollMove(t *testing.T) {
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
	scroll := ui.NewScrollState()
	tt := ui.NewTester(func() {
		ui.ScrollView().TrackScroll(scroll).Style(s.Width(200), s.Height(100)).Children(func() {
			ui.Box().Style(s.Height(300), s.NoShrink(true))
		})
	}, 200, 100)
	defer tt.Close()
	tt.Frame()
	var last float32
	if takeScrollMove(scroll, &last) {
		t.Fatal("zero should not count as scrolling")
	}
	scroll.ScrollTo(0, 24)
	tt.Frame()
	if !takeScrollMove(scroll, &last) {
		t.Fatal("Y change should count as scrolling")
	}
	if takeScrollMove(scroll, &last) {
		t.Fatal("unchanged Y should not count as scrolling")
	}
	if filePathTip("a.go", true) != "" {
		t.Fatal("scrolling should hide the path tip")
	}
	if filePathTip("a.go", false) != "a.go" {
		t.Fatal("resting should keep the path tip")
	}
}

func TestFilePathTooltipHidesWhileScrolling(t *testing.T) {
	tab := newTab(1, "/tmp/prototype-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "画出提交图谱", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	tab.inspecting = hashN(1)
	files := make([]fileChange, 40)
	for i := range files {
		files[i] = fileChange{status: "M", path: fmt.Sprintf("pkg/file-%02d.go", i), added: i + 1, hasStat: true}
	}
	tab.compareFiles = files
	tab.fileSel = 0
	tab.fileSplit = 28
	tab.diffNote = "没有载入内容"
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 1100, 720)
	check := func(view string) {
		t.Helper()
		tt.Frame()
		r, ok := tt.Find("file-00.go")
		if !ok {
			t.Fatalf("%s missing file-00.go: %q", view, tt.Texts())
		}
		tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		tt.Advance(time.Second)
		if _, ok := tt.Find("pkg/file-00.go"); !ok {
			t.Fatalf("%s 悬停后没有路径提示：%q", view, tt.Texts())
		}
		tt.Wheel(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 80, false, 0)
		tt.Advance(50 * time.Millisecond)
		if _, ok := tt.Find("pkg/file-00.go"); ok {
			t.Fatalf("%s 滚动时路径提示还在：%q", view, tt.Texts())
		}
		tt.MoveTo(ui.Point{X: 8, Y: 8})
		tt.Advance(time.Second)
	}
	check("列表")
	if err := tt.Click("树"); err != nil {
		t.Fatal(err)
	}
	check("树状")
}

func TestComparisonBannerAndStability(t *testing.T) {
	tab := newTab(1, "/tmp/compare-repo")
	tab.loaded = true
	tab.branch = "main"
	h1 := hashN(1)
	h2 := hashN(2)
	h3 := hashN(3)
	tab.commits = []commit{
		{hash: h1, author: "Ada", subject: "commit 1", when: 1700000000},
		{hash: h2, author: "Bob", subject: "commit 2", when: 1700000100},
		{hash: h3, author: "Charlie", subject: "commit 3", when: 1700000200},
	}
	tab.refs[h1] = []refInfo{{name: "main", kind: refBranch}}
	tab.refs[h2] = []refInfo{{name: "feature", kind: refBranch}}
	for i := range tab.commits {
		tab.graph.add(&tab.commits[i])
	}
	tab.comparison = &commitComparison{
		from:      h2,
		to:        h1,
		fromLabel: "feature",
		toLabel:   "main",
	}
	tab.compareFiles = []fileChange{{status: "M", path: "a.txt"}}
	tab.fileSel = 0
	tab.fileSplit = 28
	tab.diffNote = "没有载入内容"
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()

	// 1. Verify top comparison banner contents
	for _, text := range []string{"对比模式", "退出对比", "Esc", "⇄"} {
		if !tt.HasText(text) {
			t.Fatalf("横幅缺少 %q，当前文本：%q", text, tt.Texts())
		}
	}
	// Check that formatted refs are present in banner
	h2Short := shortHash(h2)
	h1Short := shortHash(h1)
	wantFrom := fmt.Sprintf("%s (feature)", h2Short)
	wantTo := fmt.Sprintf("%s (main)", h1Short)
	if !tt.HasText(wantFrom) || !tt.HasText(wantTo) {
		t.Fatalf("横幅缺少对比分支格式：%q 或 %q，当前文本：%q", wantFrom, wantTo, tt.Texts())
	}

	// 2. Multi-selection stability: selecting 3 items does NOT exit comparison mode
	tab.selection.Add(h1)
	tab.selection.Add(h2)
	tab.selection.Add(h3)
	tt.Frame()
	if tab.comparison == nil {
		t.Fatal("选中第 3 个提交后比较模式被意外退出")
	}

	// 3. Selection stability: empty selection does NOT exit comparison mode
	tab.selection.Clear()
	tt.Frame()
	if tab.comparison == nil {
		t.Fatal("清空选择或点击空白后比较模式被意外退出")
	}

	// 4. Test clicking "退出对比" exits comparison mode
	if err := tt.Click("退出对比"); err != nil {
		t.Fatalf("点击退出对比失败: %v", err)
	}
	tt.Frame()
	if tab.comparison != nil {
		t.Fatal("点击退出对比后仍处于比较模式")
	}

	// 5. Test Esc shortcut exits comparison mode
	tab.comparison = &commitComparison{
		from:      h2,
		to:        h1,
		fromLabel: "feature",
		toLabel:   "main",
	}
	tt.Frame()
	if !tt.HasText("退出对比") {
		t.Fatal("重新进入比较模式后未显示退出对比")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.comparison != nil {
		t.Fatal("按 Esc 后仍处于比较模式")
	}
}

func TestMergeCommitParentSwitch(t *testing.T) {
	dir, git := initTestRepo(t)
	os.WriteFile(filepath.Join(dir, "base.txt"), []byte("base\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "base")

	git("checkout", "-b", "feature")
	os.WriteFile(filepath.Join(dir, "feature.txt"), []byte("from feature\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "feature commit")

	git("checkout", "main")
	os.WriteFile(filepath.Join(dir, "main.txt"), []byte("from main\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "main commit")

	git("merge", "--no-ff", "feature", "-m", "merge feature")

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.selectCommit(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })

	mergeIdx := tab.indexOf(tab.inspecting)
	if mergeIdx < 0 || len(tab.commits[mergeIdx].parents) != 2 {
		t.Fatalf("expected merge commit with 2 parents, idx=%d", mergeIdx)
	}
	mergeItem := &tab.commits[mergeIdx]
	p1, p2 := mergeItem.parents[0], mergeItem.parents[1]
	label1 := tab.refLabel(p1)
	label2 := tab.refLabel(p2)
	if label2 != "feature" {
		t.Fatalf("expected parent 2 label to be feature, got %q", label2)
	}

	tt := ui.NewTester(a.view, 1200, 720)
	tt.Frame()

	for _, want := range []string{"对比", label1, label2, "→", shortHash(mergeItem.hash)} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in merge parent bar, texts=%q", want, tt.Texts())
		}
	}
	if tt.HasText("父提交 1") {
		t.Fatalf("old parent label should not be rendered: %q", tt.Texts())
	}
	if tab.inspectParent != 0 || tab.diffFrom != p1 {
		t.Fatalf("initial inspectParent=%d diffFrom=%x want 0/%x", tab.inspectParent, tab.diffFrom, p1)
	}
	if len(tab.compareFiles) != 1 || tab.compareFiles[0].path != "feature.txt" {
		t.Fatalf("initial files relative to parent 1=%+v", tab.compareFiles)
	}

	// Open diff for feature.txt and switch to parent 2.
	a.openInspectFile(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.diffLoading })
	tt.Frame()

	seg2, ok := tt.AccessByRole(ui.RoleRadio, label2)
	if !ok {
		t.Fatalf("missing radio segment for %q", label2)
	}
	tt.ClickAt(ui.Point{X: seg2.Bounds.X + seg2.Bounds.W/2, Y: seg2.Bounds.Y + seg2.Bounds.H/2})
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	tt.Frame()

	if tab.inspectParent != 1 || tab.diffFrom != p2 {
		t.Fatalf("after clicking parent 2: inspectParent=%d diffFrom=%x want 1/%x", tab.inspectParent, tab.diffFrom, p2)
	}
	if len(tab.compareFiles) != 1 || tab.compareFiles[0].path != "main.txt" {
		t.Fatalf("files relative to parent 2=%+v", tab.compareFiles)
	}

	// Switch back to parent 1.
	seg1, ok := tt.AccessByRole(ui.RoleRadio, label1)
	if !ok {
		t.Fatalf("missing radio segment for %q", label1)
	}
	tt.ClickAt(ui.Point{X: seg1.Bounds.X + seg1.Bounds.W/2, Y: seg1.Bounds.Y + seg1.Bounds.H/2})
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	tt.Frame()

	if tab.inspectParent != 0 || tab.diffFrom != p1 {
		t.Fatalf("after switching back to parent 1: inspectParent=%d diffFrom=%x want 0/%x", tab.inspectParent, tab.diffFrom, p1)
	}
	if len(tab.compareFiles) != 1 || tab.compareFiles[0].path != "feature.txt" {
		t.Fatalf("files after switching back to parent 1=%+v", tab.compareFiles)
	}

	mergeHash := mergeItem.hash
	// File history in Review opens its own pane. Return to the timeline before testing the history query.
	a.exitReviewMode(tab)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	a.openFileHistoryAt(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	historyIdx := tab.indexOf(mergeHash)
	if tab.query.filePath != "feature.txt" || historyIdx < 0 {
		t.Fatalf("expected merge in the history of feature.txt, got %q at %d", tab.query.filePath, historyIdx)
	}
	a.selectCommit(tab, historyIdx)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	historyItem := &tab.commits[historyIdx]
	if files := tab.compareFiles; len(files) != 1 || files[0].path != "feature.txt" || files[0].status != "A" {
		t.Fatalf("file history relative to parent 1 = %+v", files)
	}
	a.switchInspectParent(tab, historyItem, 1)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	if tab.diffFrom != p2 || tab.compareErr != "" || len(tab.compareFiles) != 0 {
		t.Fatalf("parent 2 already contains feature.txt: from=%x files=%+v error=%q", tab.diffFrom, tab.compareFiles, tab.compareErr)
	}
	a.switchInspectParent(tab, historyItem, 0)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	if files := tab.compareFiles; tab.diffFrom != p1 || len(files) != 1 || files[0].path != "feature.txt" || files[0].status != "A" {
		t.Fatalf("file history after switching back to parent 1: from=%x files=%+v", tab.diffFrom, files)
	}
}

func TestMergeParentBarWrapsInNarrowInspector(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "base")
	labels := []string{"branch/long-parent-name-alpha", "branch/long-parent-name-beta", "branch/long-parent-name-gamma"}
	for i, label := range labels {
		git("checkout", "-b", label, "main")
		name := fmt.Sprintf("file-%d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(label+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", name)
		git("commit", "-m", name)
	}
	git("checkout", "-b", "integration", labels[0])
	git("merge", "--no-ff", "-m", "merge branches", labels[1], labels[2])

	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.selectCommit(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })

	const inspectorWidth = 240
	tt := ui.NewTester(func() { a.mergeParentBar(tab) }, float32(inspectorWidth), 160)
	tt.Frame()
	for i, label := range labels {
		option, ok := tt.AccessByRole(ui.RoleRadio, label)
		bounds := option.Bounds
		if !ok || bounds.W <= 0 || bounds.H <= 0 || bounds.X < 0 || bounds.X+bounds.W > inspectorWidth {
			t.Fatalf("parent %q is outside the inspector: %+v", label, bounds)
		}
		tt.ClickAt(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
		waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
		if tab.inspectParent != i || tab.compareErr != "" {
			t.Fatalf("clicked %q: selected parent %d, error %q", label, tab.inspectParent, tab.compareErr)
		}
	}
	tt.Key(0, ui.KeyLeft)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	if tab.inspectParent != 1 {
		t.Fatalf("left arrow selected parent %d, want 1", tab.inspectParent)
	}
}

func TestSwitchFromWorktreeToCommitInspectsSeamlessly(t *testing.T) {
	tab := newTab(1, "/tmp/test-repo")
	tab.loaded = true
	tab.branch = "main"
	tab.worktree = true
	tab.worktreeCount = 1
	c1 := commit{hash: hashN(1), author: "Ada", subject: "第一个提交", when: 1700000000}
	tab.commits = []commit{c1}
	tab.graph.add(&tab.commits[0])
	tab.selection.Clear()
	tab.selection.Add(c1.hash)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
	defer tab.cancel()

	a.maybeInspectOrCompare(tab)
	if tab.worktree {
		t.Fatal("expected worktree mode to exit when selecting a commit")
	}
	if tab.inspecting != c1.hash {
		t.Fatalf("expected inspecting %x, got %x", c1.hash, tab.inspecting)
	}
	if !tab.selection.Has(c1.hash) {
		t.Fatal("expected commit selection to stay intact")
	}
}
