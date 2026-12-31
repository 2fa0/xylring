package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func readQuery(t *testing.T, dir string, q historyQuery, skip, n int) []commit {
	t.Helper()
	ctx := context.Background()
	meta, err := loadMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	tips, err := queryTips(ctx, dir, meta, q)
	if err != nil {
		t.Fatal(err)
	}
	var out []commit
	if err := streamHistory(ctx, dir, q, tips, skip, n, func(c commit) error {
		out = append(out, c)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSearchEntireHistory(t *testing.T) {
	dir, git := initTestRepo(t)
	os.Mkdir(filepath.Join(dir, "src"), 0o700)
	os.WriteFile(filepath.Join(dir, "src", "说明[1].txt"), []byte("one"), 0o600)
	git("add", ".")
	git("-c", "user.name=Ada", "commit", "-m", "initial", "-m", "修复 NEEDLE.*，不是正则")
	tree := strings.TrimSpace(string(git("rev-parse", "HEAD^{tree}")))
	parent := strings.TrimSpace(string(git("rev-parse", "HEAD")))
	for i := 0; i < pageFirst+2; i++ {
		parent = strings.TrimSpace(string(git("commit-tree", tree, "-p", parent, "-m", fmt.Sprintf("later %d", i))))
	}
	git("update-ref", "refs/heads/main", parent)
	for _, q := range []historyQuery{
		{term: "needle.*", kind: "说明"},
		{term: "ada", kind: "作者"},
		{term: "说明[1]", kind: "文件路径"},
		{term: "src/说明", kind: "文件路径"},
		{term: "SRC", kind: "文件路径"},
	} {
		got := readQuery(t, dir, q, 0, pageFirst)
		if len(got) != 1 || got[0].subject != "initial" {
			t.Fatalf("query %+v: %+v", q, got)
		}
	}
	if got := readQuery(t, dir, historyQuery{term: "不存在", kind: "说明"}, 0, pageFirst); len(got) != 0 {
		t.Fatalf("unexpected matches: %+v", got)
	}
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.loadMore(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	selectTimelineFileForTest(t, a, tab, len(tab.commits)-1, updates)
	originalHash, originalDiff := tab.inspecting, tab.diff
	tab.searchText = "later 0"
	a.searchHistory(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	if len(tab.commits) != 1 {
		t.Fatalf("unexpected search results: %d", len(tab.commits))
	}
	a.leaveSearch(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading && !tab.compareLoading && !tab.diffLoading })
	if tab.inspecting != originalHash || tab.selected < pageFirst || tab.diff != originalDiff || tab.compareFiles[tab.fileSel].path != "src/说明[1].txt" {
		t.Fatal("return from search lost a selection beyond the first page")
	}
}

func TestBranchScopesAndPinnedPagination(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "base")
	git("checkout", "-b", "feature")
	git("commit", "--allow-empty", "-m", "feature")
	git("checkout", "main")
	tree := strings.TrimSpace(string(git("rev-parse", "HEAD^{tree}")))
	remote := strings.TrimSpace(string(git("commit-tree", tree, "-m", "remote only")))
	git("update-ref", "refs/remotes/origin/lost", remote)
	for _, tc := range []struct {
		q historyQuery
		n int
	}{{historyQuery{}, 3}, {historyQuery{ref: "HEAD"}, 1}, {historyQuery{ref: "refs/heads/feature"}, 2}, {historyQuery{hideRemote: true}, 2}} {
		if got := readQuery(t, dir, tc.q, 0, 100); len(got) != tc.n {
			t.Fatalf("scope %+v: %d commits, want %d", tc.q, len(got), tc.n)
		}
	}
	ctx := context.Background()
	meta, _ := loadMeta(ctx, dir)
	tips, _ := queryTips(ctx, dir, meta, historyQuery{ref: "refs/heads/feature"})
	git("checkout", "feature")
	git("commit", "--allow-empty", "-m", "new after page one")
	var page []commit
	err := streamHistory(ctx, dir, historyQuery{}, tips, 1, 10, func(c commit) error { page = append(page, c); return nil })
	if err != nil || len(page) != 1 || page[0].subject != "base" {
		t.Fatalf("pagination moved after new commit: %+v %v", page, err)
	}
}

func waitUpdates(t *testing.T, updates <-chan func(), done func() bool) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !done() {
		select {
		case fn := <-updates:
			fn()
		case <-deadline:
			t.Fatal("等待后台读取超时")
		}
	}
}

// drainUpdates 在测试 goroutine 上执行已排队的后台回调：生产环境由窗口循环串行化，
// 这样才能避免回调与渲染争用 repoTab，同时不阻塞等待尚未完成的读取。
func drainUpdates(updates <-chan func()) {
	for {
		select {
		case fn := <-updates:
			fn()
		default:
			return
		}
	}
}

// Set up the timeline Inspector with an existing cached diff. Activating a
// commit instead would navigate away from the timeline into full-width review.
func selectTimelineFileForTest(t *testing.T, a *app, tab *repoTab, row int, updates <-chan func()) {
	t.Helper()
	a.selectCommit(tab, row)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading })
	if len(tab.compareFiles) == 0 {
		t.Fatalf("expected changed files for row %d: %s", row, tab.compareErr)
	}
	tab.fileSel = 0
	a.loadFileDiff(tab, 0)
	waitUpdates(t, updates, func() bool { return !tab.diffLoading })
	if tab.nav.mode != workspaceModeTimeline {
		t.Fatal("unexpected review activation")
	}
}

func hoverSelectedFile(t *testing.T, tt *ui.Tester, tab *repoTab) {
	t.Helper()
	if tab.fileSel < 0 || tab.fileSel >= len(tab.compareFiles) {
		t.Fatal("没有选中的文件")
	}
	name := filepath.Base(tab.compareFiles[tab.fileSel].path)
	var r ui.Rect
	found := false
	// Diff 头部和右侧文件列表都会显示文件名；文件列表在右侧，取最右匹配。
	for _, n := range tt.AccessAll() {
		if n.Name == name && n.Bounds.W > 0 && n.Bounds.H > 0 && (!found || n.Bounds.X > r.X) {
			r = n.Bounds
			found = true
		}
	}
	if !found {
		r, found = tt.Find(name)
	}
	if !found || r.W <= 0 || r.H <= 0 {
		t.Fatalf("选中的文件不在画面上: %q", name)
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
}

func clickFileAction(t *testing.T, tt *ui.Tester, tab *repoTab, action string) {
	t.Helper()
	hoverSelectedFile(t, tt, tab)
	if err := tt.Click(action); err != nil {
		t.Fatal(err)
	}
}

func retireTester(tt *ui.Tester) {
	for i := 0; i < 32; i++ {
		tt.Frame()
	}
}

func TestSearchKeyboardAndScopeMenu(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "first needle")
	git("checkout", "-b", "feature")
	git("commit", "--allow-empty", "-m", "second")
	git("checkout", "main")
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	tt.Key(commandModifier(), ui.KeyF)
	tt.Type("needle")
	tt.Key(0, ui.KeyEnter)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt.Frame()
	if len(tab.commits) != 1 || tab.query.term != "needle" || !tt.HasText("图谱") {
		t.Fatalf("search failed: %+v, %q", tab.query, tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt.Frame()
	if err := tt.Click("筛选分支"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("当前分支"); err != nil {
		t.Fatal(err)
	}
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt.Frame()
	if tab.query.ref != "HEAD" || len(tab.commits) != 1 || !tt.HasText("图谱") {
		t.Fatalf("scope not applied: %+v, %q", tab.query, tt.Texts())
	}
}

func TestBranchVisibilityControl(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "base")
	git("checkout", "-b", "feature")
	git("commit", "--allow-empty", "-m", "local feature")
	git("checkout", "main")
	tree := strings.TrimSpace(string(git("rev-parse", "HEAD^{tree}")))
	remote := strings.TrimSpace(string(git("commit-tree", tree, "-m", "remote only")))
	git("update-ref", "refs/remotes/origin/remote-only", remote)
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if tab.query.hideRemote || len(tab.commits) != 3 || !tt.HasText("remote only") {
		t.Fatalf("default scope hid remote history: %+v, %q", tab.query, tt.Texts())
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		waitUpdates(t, updates, func() bool { return !tab.loading })
		tt.Frame()
		tt.Frame()
	}
	clickScope := func(label string) {
		t.Helper()
		if err := tt.Click("筛选分支"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		waitUpdates(t, updates, func() bool { return !tab.loading })
		tt.Frame()
		tt.Frame()
	}
	clickScope("本地分支")
	if !tab.query.hideRemote || len(tab.commits) != 2 || tt.HasText("remote only") {
		t.Fatalf("local scope includes remote history: %+v, %q", tab.query, tt.Texts())
	}
	clickScope("全部分支")
	if tab.query.hideRemote || len(tab.commits) != 3 || !tt.HasText("remote only") {
		t.Fatalf("all branches did not include remote history: %+v, %q", tab.query, tt.Texts())
	}
	click("筛选分支")
	if err := tt.Click("远程 · origin/remote-only"); err != nil {
		t.Fatal(err)
	}
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt.Frame()
	if tab.query.ref != "refs/remotes/origin/remote-only" || len(tab.commits) != 1 {
		t.Fatalf("remote branch filter not applied: %+v", tab.query)
	}
	clickScope("本地分支")
	if !tab.query.hideRemote || tab.query.ref != "" || len(tab.commits) != 2 || tt.HasText("remote only") {
		t.Fatalf("local scope retained remote filter: %+v, %q", tab.query, tt.Texts())
	}
	click("筛选分支")
	if err := tt.Focus("本地分支"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt.Frame()
	if tab.query.hideRemote || len(tab.commits) != 3 {
		t.Fatalf("keyboard did not switch scope: %+v", tab.query)
	}
	tab.searchText = "only"
	a.searchHistory(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt.Frame()
	clickScope("本地分支")
	if len(tab.commits) != 0 || tab.query.term != "only" {
		t.Fatalf("switching scope lost search: %+v", tab.query)
	}
	click("返回")
	if !tab.query.hideRemote || tab.query.term != "" || len(tab.commits) != 2 {
		t.Fatalf("leaving search lost local scope: %+v", tab.query)
	}
}

func TestBranchFilterSearchInput(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "base")
	git("checkout", "-b", "feature")
	git("commit", "--allow-empty", "-m", "local feature")
	git("checkout", "main")
	tree := strings.TrimSpace(string(git("rev-parse", "HEAD^{tree}")))
	remote := strings.TrimSpace(string(git("commit-tree", tree, "-m", "remote only")))
	git("update-ref", "refs/remotes/origin/remote-only", remote)
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if err := tt.Click("筛选分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tab.selected = 0
	if err := tt.Click("范围内全部分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tab.selected != 0 || tab.loading {
		t.Fatalf("clicking already-selected branch reset state or reloaded: selected=%d loading=%v", tab.selected, tab.loading)
	}
	if tt.HasText("搜索分支…") {
		t.Fatalf("expected popover closed after clicking already-selected branch")
	}

	if err := tt.Click("筛选分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("搜索分支…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyM)
	if !tt.Focused("搜索分支…") {
		t.Fatalf("typing key stole focus from branch search input")
	}
	tt.Type("remote")
	tt.Frame()
	if !tt.HasText("远程 · origin/remote-only") {
		t.Fatalf("expected matching remote branch after filtering, got %q", tt.Texts())
	}
	if tt.HasText("本地 · feature") || tt.HasText("范围内全部分支") {
		t.Fatalf("expected non-matching branches hidden after filtering, got %q", tt.Texts())
	}
	if tab.branchFilter != "remote" {
		t.Fatalf("branchFilter not synced: %q", tab.branchFilter)
	}
	tt.Type("zzzz")
	tt.Frame()
	if !tt.HasText("无匹配分支") {
		t.Fatalf("expected empty match hint, got %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText("范围内全部分支") || !tt.HasText("本地 · feature") {
		t.Fatalf("expected clearing search to restore branches, got %q", tt.Texts())
	}
	tt.Type("remote")
	tt.Frame()
	if err := tt.Click("远程 · origin/remote-only"); err != nil {
		t.Fatal(err)
	}
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt.Frame()
	if tab.query.ref != "refs/remotes/origin/remote-only" {
		t.Fatalf("expected remote branch filter applied, got %+v", tab.query)
	}
}

func TestLocateRefShowsErrorNearInput(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "base")
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tab.locate = "111111111111111111111111"
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	waitUpdates(t, updates, func() bool { return tab.locateErr != "" })
	tt.Frame()
	if !tt.HasText("找不到") || tt.HasText("fatal") {
		t.Fatalf("texts=%q err=%q", tt.Texts(), tab.locateErr)
	}
	jump, ok := tt.Find("搜索")
	msg, found := tt.Find(tab.locateErr)
	if !ok || !found {
		t.Fatalf("missing search or error: jump=%v msg=%v texts=%q", ok, found, tt.Texts())
	}
	if msg.Y < jump.Y || msg.Y > jump.Y+80 {
		t.Fatalf("error not under toolbar: jump=%+v msg=%+v", jump, msg)
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, "搜索提交、代码、分支、作者或路径"); ok {
		r := field.Bounds
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	} else {
		t.Fatal("missing search input")
	}
	tt.Type("x")
	tt.Frame()
	if tab.locateErr != "" || tt.HasText("找不到") {
		t.Fatalf("error survived edit: %q %q", tab.locateErr, tt.Texts())
	}
}
