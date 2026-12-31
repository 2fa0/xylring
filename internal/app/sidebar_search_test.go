package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func makeSidebarSearchTestRepos(count int) ([]string, map[string]repoSummary) {
	paths := make([]string, 0, count)
	summaries := make(map[string]repoSummary, count)
	for i := 1; i <= count; i++ {
		group := "demo-group"
		if i > count/2 {
			group = "web-apps"
		}
		p := fmt.Sprintf("/home/alice/projects/%s/service-%02d", group, i)
		paths = append(paths, p)
		summaries[p] = repoSummary{branch: "main", checked: time.Now()}
	}
	return paths, summaries
}

func TestSidebarRepoSearchThresholdAndFiltering(t *testing.T) {
	// 1. Hidden when <= 8 repos
	eightPaths, eightSummaries := makeSidebarSearchTestRepos(8)
	tab8 := newTab(1, eightPaths[0])
	defer tab8.cancel()
	tab8.loaded = true
	tab8.branch = "main"
	a8 := &app{
		tabs:          []*repoTab{tab8},
		found:         eightPaths,
		foundFrom:     "/home/alice/projects",
		repoSummaries: eightSummaries,
		repoSplit:     240,
	}
	tt8 := ui.NewTester(a8.view, 1000, 720)
	defer retireTester(tt8)
	tt8.Frame()
	if tt8.HasText("查找仓库") {
		t.Fatalf("search field should stay hidden for 8 repos, texts=%q", tt8.Texts())
	}

	// 2. Shown when > 8 repos, filters by name & path without losing focus or rebuilding workspace
	paths, summaries := makeSidebarSearchTestRepos(10)
	tab := newTab(1, paths[0])
	defer tab.cancel()
	tab.commits = []commit{{hash: hashN(1), subject: "base"}}
	tab.head = tab.commits[0].hash
	tab.loaded = true
	tab.branch = "main"
	a := &app{
		tabs:                []*repoTab{tab},
		found:               paths,
		foundFrom:           "/home/alice/projects",
		repoSummaries:       summaries,
		repoSplit:           240,
		reviewBuildCounters: &reviewBuildMetrics{},
		dispatch:            func(fn func()) {},
	}
	tt := ui.NewTester(a.view, 1000, 720)
	defer retireTester(tt)
	tt.Frame()
	if !tt.HasText("查找仓库") {
		t.Fatalf("search field should appear when repos > 8, texts=%q", tt.Texts())
	}
	beforeWS := a.reviewBuildCounters.workspace

	if err := tt.Click("查找仓库"); err != nil {
		t.Fatalf("Click(查找仓库) failed: %v", err)
	}
	tt.Type("service-09")
	tt.Frame()
	if !tt.Focused("查找仓库") {
		t.Fatal("search field lost focus while typing")
	}
	if a.repoListState.Reorder != nil {
		t.Fatal("drag reorder should be disabled while searching")
	}
	if !tt.HasText("web-apps/service-09") || tt.HasText("service-01") {
		t.Fatalf("unexpected filtered repos: texts=%q", tt.Texts())
	}
	if afterWS := a.reviewBuildCounters.workspace; afterWS != beforeWS {
		t.Fatalf("sidebar search rebuilt workspace: before=%d after=%d", beforeWS, afterWS)
	}

	// 3. Space-separated multi-token path search (case-insensitive)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.sidebarRepoSearch != "" {
		t.Fatalf("Escape should clear active sidebar search, got %q", a.sidebarRepoSearch)
	}
	if err := tt.Click("查找仓库"); err != nil {
		t.Fatalf("re-focus search failed: %v", err)
	}
	tt.Type("WEB 08")
	tt.Frame()
	if !tt.HasText("web-apps/service-08") || tt.HasText("service-02") {
		t.Fatalf("multi-token search failed: texts=%q", tt.Texts())
	}

	// 4. Empty result state & clear button
	a.setSidebarRepoFilter("no-such-repo-xyz")
	tt.Frame()
	if !tt.HasText("未找到匹配的仓库") {
		t.Fatalf("expected empty search hint, texts=%q", tt.Texts())
	}
	if err := tt.Click("清空搜索"); err != nil {
		t.Fatalf("Click(清空搜索) failed: %v", err)
	}
	tt.Frame()
	if a.sidebarRepoSearch != "" {
		t.Fatalf("clear button did not reset search: %q", a.sidebarRepoSearch)
	}
	if a.repoListState.Reorder == nil {
		t.Fatal("drag reorder should be re-enabled after clearing search")
	}
	if !tt.HasText("service-01") {
		t.Fatalf("expected repos restored after clearing search, texts=%q", tt.Texts())
	}

	// 5. Keep search field visible if repo count drops to <= 8 while query is active
	a.setSidebarRepoFilter("service-02")
	a.found = slices.Clone(paths[:5])
	a.bumpRepoFilterRev()
	tt.Frame()
	if !tt.HasText("查找仓库") {
		t.Fatal("search field must remain visible while query is active even if repos <= 8")
	}
	a.setSidebarRepoFilter("")
	tt.Frame()
	if tt.HasText("查找仓库") {
		t.Fatal("search field should hide once query is cleared and repos <= 8")
	}

	// 6. Closing the last repo clears active sidebar search so newly opened repos are not hidden
	a.setSidebarRepoFilter("service-02")
	a.found = []string{paths[0]}
	a.tabs = []*repoTab{tab}
	a.closeRepoTreeConfirmed(paths[0])
	if a.sidebarRepoSearch != "" || a.sidebarRepoFilter.Peek() != "" {
		t.Fatalf("closing last repo should clear sidebar search, got %q / %q", a.sidebarRepoSearch, a.sidebarRepoFilter.Peek())
	}
}

func TestSidebarRepoSearchWorktreesColorAndSubmit(t *testing.T) {
	paths, summaries := makeSidebarSearchTestRepos(9)
	parent := paths[0]
	wtPath := "/home/alice/projects/demo-group/service-01-wt-login"
	wt := repoWorktree{path: wtPath, branch: "feat/login", head: worktreeHash}
	summaries[wtPath] = repoSummary{branch: "feat/login", checked: time.Now()}

	tab := newTab(1, parent)
	defer tab.cancel()
	tab.loaded = true
	tab.branch = "main"
	tab.worktrees = []repoWorktree{wt}

	colors := map[string]string{
		paths[0]: "blue",
		paths[1]: "red",
	}
	a := &app{
		tabs:          []*repoTab{tab},
		found:         paths,
		foundFrom:     "/home/alice/projects",
		repoColors:    colors,
		repoSummaries: summaries,
		repoSplit:     240,
		dispatch:      func(fn func()) {},
	}
	tt := ui.NewTester(a.view, 1000, 720)
	defer retireTester(tt)
	tt.Frame()

	// Matching worktree branch keeps parent context row and matching worktree only
	a.setSidebarRepoFilter("feat/login")
	tt.Frame()
	plan := a.buildSidebarRepoPlan(false)
	if len(plan.rows) != 2 || plan.rows[0].path != parent || plan.rows[1].path != wtPath {
		t.Fatalf("expected parent + matching worktree, got %+v", plan.rows)
	}
	if tt.HasText("service-02") || !tt.HasText("feat/login") {
		t.Fatalf("unexpected rows when searching worktree: texts=%q", tt.Texts())
	}

	// Pressing Enter when only worktree matches selects that worktree
	target, idx, ok := a.sidebarRepoSearchTarget(plan)
	if !ok || idx != 1 || target.path != wtPath || target.worktree == nil {
		t.Fatalf("expected submit target to be matching worktree %q at idx 1, got ok=%v idx=%d target=%+v", wtPath, ok, idx, target)
	}
	// When parent matches directly, prefer opening the parent repo
	a.setSidebarRepoFilter("service-01")
	parentPlan := a.buildSidebarRepoPlan(false)
	target, idx, ok = a.sidebarRepoSearchTarget(parentPlan)
	if !ok || idx != 0 || target.path != parent || target.worktree != nil {
		t.Fatalf("expected submit target to be matching parent %q at idx 0, got ok=%v idx=%d target=%+v", parent, ok, idx, target)
	}

	// Composes with color filter (blue repo matches parent, red filter hides it)
	a.setSidebarRepoFilter("service-01")
	a.repoColorFilter = "red"
	a.bumpRepoFilterRev()
	tt.Frame()
	if plan := a.buildSidebarRepoPlan(false); len(plan.rows) != 0 {
		t.Fatalf("expected 0 rows when color filter and search disagree, got %+v", plan.rows)
	}
	if !tt.HasText("未找到匹配的仓库") {
		t.Fatalf("expected empty hint when color filter and search disagree, texts=%q", tt.Texts())
	}

	// No color tags still filters properly
	a.repoColors = nil
	a.repoColorFilter = ""
	a.setSidebarRepoFilter("service-05")
	plan = a.buildSidebarRepoPlan(false)
	if len(plan.rows) != 1 || plan.rows[0].path != paths[4] {
		t.Fatalf("expected search to work without color tags, got %+v", plan.rows)
	}
}

func TestFilterSidebarRowsByQueryNestedChild(t *testing.T) {
	from := "/home/alice/projects"
	root := "/home/alice/projects/demo-group"
	child := "/home/alice/projects/demo-group/sub-api"
	items := []string{root, child}
	rows := []sidebarRow{
		{repo: 0, path: root, parentRepo: root},
		{repo: 1, path: child, parentRepo: child},
	}
	filteredItems, filteredRows := filterSidebarRowsByQuery(from, items, rows, "sub-api")
	if !slices.Equal(filteredItems, []string{child}) {
		t.Fatalf("filteredItems=%v, want [%s]", filteredItems, child)
	}
	if len(filteredRows) != 1 || filteredRows[0].repo != 0 || filteredRows[0].path != child {
		t.Fatalf("filteredRows=%+v, want single row pointing to index 0", filteredRows)
	}
	if lvl := repoNestLevel(filteredItems, child); lvl != 0 {
		t.Fatalf("nested child without parent should have nest level 0, got %d", lvl)
	}
	if lbl := repoListLabel(from, filteredItems, child); lbl != "demo-group/sub-api" {
		t.Fatalf("label=%q, want demo-group/sub-api", lbl)
	}
}

func TestSidebarSearchNestedChildDisallowsColorTag(t *testing.T) {
	paths, summaries := makeSidebarSearchTestRepos(9)
	parent := paths[0]
	child := parent + "/sub-api"
	allPaths := append(slices.Clone(paths), child)
	summaries[child] = repoSummary{branch: "main", checked: time.Now()}

	tab := newTab(1, parent)
	defer tab.cancel()
	tab.loaded = true
	tab.branch = "main"
	a := &app{
		tabs:          []*repoTab{tab},
		found:         allPaths,
		foundFrom:     "/home/alice/projects",
		repoSummaries: summaries,
		repoSplit:     240,
		dispatch:      func(fn func()) {},
	}
	tt := ui.NewTester(a.view, 1000, 720)
	defer retireTester(tt)
	tt.Frame()

	a.setSidebarRepoFilter("sub-api")
	tt.Frame()
	if !tt.HasText("demo-group/service-01/sub-api") {
		t.Fatalf("expected flattened nested child label in search results, texts=%q", tt.Texts())
	}
	var childBox ui.Rect
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleListItem && node.Bounds.X < a.repoSplit {
			childBox = node.Bounds
			break
		}
	}
	if childBox.W <= 0 {
		t.Fatalf("nested child row not found in sidebar")
	}
	tt.RightClickAt(childBox.Center())
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "玫瑰粉"); ok {
		t.Fatal("nested child repo must not expose top-level color tags during search")
	}
}

func TestSearchBoxVisualPreview(t *testing.T) {
	paths, summaries := makeSidebarSearchTestRepos(10)
	// Home screen preview (idle & focused, light & dark)
	for _, dark := range []bool{false, true} {
		recentApp := &app{
			recent:     paths,
			repoColors: map[string]string{paths[0]: "blue", paths[1]: "blue", paths[2]: "green"},
		}
		homeTT := ui.NewTester(recentApp.view, 900, 560)
		homeTT.SetDark(dark)
		homeTT.Frame()
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		saveLobePreview(t, homeTT, "home-search-idle-"+suffix)
		if err := homeTT.Click("查找最近仓库"); err != nil {
			retireTester(homeTT)
			t.Fatal(err)
		}
		homeTT.Frame()
		saveLobePreview(t, homeTT, "home-search-focused-"+suffix)
		retireTester(homeTT)
	}

	// Sidebar preview (idle & focused, light & dark)
	for _, dark := range []bool{false, true} {
		tab := newTab(1, paths[0])
		tab.loaded = true
		tab.branch = "main"
		sidebarApp := &app{
			tabs:          []*repoTab{tab},
			found:         paths,
			foundFrom:     "/home/alice/projects",
			repoColors:    map[string]string{paths[0]: "blue", paths[1]: "orange", paths[2]: "green"},
			repoSummaries: summaries,
			repoSplit:     240,
		}
		sideTT := ui.NewTester(sidebarApp.view, 900, 560)
		sideTT.SetDark(dark)
		sideTT.Frame()
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		saveLobePreview(t, sideTT, "sidebar-search-idle-"+suffix)
		if err := sideTT.Click("查找仓库"); err != nil {
			retireTester(sideTT)
			tab.cancel()
			t.Fatal(err)
		}
		sideTT.Frame()
		saveLobePreview(t, sideTT, "sidebar-search-focused-"+suffix)
		retireTester(sideTT)
		tab.cancel()
	}
}
