package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBuildRepoGroups(t *testing.T) {
	// 1. Empty items
	if groups := buildRepoGroups(nil); len(groups) != 0 {
		t.Fatalf("expected 0 groups, got %d", len(groups))
	}

	// 2. Multiple standalone repositories
	flat := []string{"/work/xylring", "/work/snapover", "/work/api"}
	flatGroups := buildRepoGroups(flat)
	if len(flatGroups) != 3 {
		t.Fatalf("expected 3 flat groups, got %d", len(flatGroups))
	}
	for i, p := range flat {
		if flatGroups[i].root != p || len(flatGroups[i].children) != 0 {
			t.Fatalf("unexpected group[%d]: %+v", i, flatGroups[i])
		}
	}

	// 3. Hierarchical / nested repositories
	items := []string{
		"/work/SRC",
		"/work/SRC/bapi",
		"/work/SRC/fapi",
		"/work/网关",
		"/work/网关/step2",
		"/work/xylring",
		"/work/snapover",
	}
	groups := buildRepoGroups(items)
	if len(groups) != 4 {
		t.Fatalf("expected 4 groups, got %d", len(groups))
	}

	// Check Group 0: SRC + 2 children
	if groups[0].root != "/work/SRC" || !slices.Equal(groups[0].children, []string{"/work/SRC/bapi", "/work/SRC/fapi"}) {
		t.Fatalf("group 0 mismatch: %+v", groups[0])
	}
	// Check Group 1: 网关 + 1 child
	if groups[1].root != "/work/网关" || !slices.Equal(groups[1].children, []string{"/work/网关/step2"}) {
		t.Fatalf("group 1 mismatch: %+v", groups[1])
	}
	// Check Group 2: xylring (standalone)
	if groups[2].root != "/work/xylring" || len(groups[2].children) != 0 {
		t.Fatalf("group 2 mismatch: %+v", groups[2])
	}
	// Check Group 3: snapover (standalone)
	if groups[3].root != "/work/snapover" || len(groups[3].children) != 0 {
		t.Fatalf("group 3 mismatch: %+v", groups[3])
	}
}

func TestOrderRepoItems(t *testing.T) {
	a := newApp()
	items := []string{
		"/work/SRC",
		"/work/SRC/bapi",
		"/work/SRC/fapi",
		"/work/网关",
		"/work/网关/step2",
		"/work/xylring",
		"/work/snapover",
	}

	// 1. Without custom order: preserves original layout
	ordered := a.orderRepoItems(items)
	if !slices.Equal(ordered, items) {
		t.Fatalf("expected unchanged order, got:\nwant: %v\ngot:  %v", items, ordered)
	}

	// 2. With custom order: moves entire groups (with children intact)
	a.repoOrder = []string{"/work/snapover", "/work/网关", "/work/SRC", "/work/xylring"}
	wantOrdered := []string{
		"/work/snapover",
		"/work/网关",
		"/work/网关/step2",
		"/work/SRC",
		"/work/SRC/bapi",
		"/work/SRC/fapi",
		"/work/xylring",
	}
	ordered = a.orderRepoItems(items)
	if !slices.Equal(ordered, wantOrdered) {
		t.Fatalf("expected custom reordered items, got:\nwant: %v\ngot:  %v", wantOrdered, ordered)
	}

	// 3. New repository not in repoOrder appears at end
	itemsWithNew := append(items, "/work/brand-new")
	ordered = a.orderRepoItems(itemsWithNew)
	wantWithNew := append(wantOrdered, "/work/brand-new")
	if !slices.Equal(ordered, wantWithNew) {
		t.Fatalf("expected new repository at end, got:\nwant: %v\ngot:  %v", wantWithNew, ordered)
	}
}

func TestReorderRepos(t *testing.T) {
	a := newApp()
	items := []string{
		"/work/SRC",
		"/work/SRC/bapi",
		"/work/SRC/fapi",
		"/work/网关",
		"/work/网关/step2",
		"/work/xylring",
		"/work/snapover",
	}

	// 1. Dragging a child repo (nestLevel > 0) is ignored
	a.reorderRepos(items, []int{1}, 0) // items[1] == "/work/SRC/bapi"
	if len(a.repoOrder) != 0 {
		t.Fatalf("dragging child repo should not change repoOrder: %v", a.repoOrder)
	}

	// 2. Dragging last top-level item (/work/snapover, row 6) to the top (to=0)
	a.reorderRepos(items, []int{6}, 0)
	wantOrder := []string{"/work/snapover", "/work/SRC", "/work/网关", "/work/xylring"}
	if !slices.Equal(a.repoOrder, wantOrder) {
		t.Fatalf("expected snapover at top, got: %v", a.repoOrder)
	}

	// Items should reflect the new order
	orderedItems := a.orderRepoItems(items)
	wantItems := []string{
		"/work/snapover",
		"/work/SRC",
		"/work/SRC/bapi",
		"/work/SRC/fapi",
		"/work/网关",
		"/work/网关/step2",
		"/work/xylring",
	}
	if !slices.Equal(orderedItems, wantItems) {
		t.Fatalf("orderRepoItems mismatch:\nwant: %v\ngot:  %v", wantItems, orderedItems)
	}

	// 3. Dragging top-level item (/work/SRC, which has 2 children) to the end
	// In orderedItems: snapover is at 0, SRC is at 1 (starts at row 1).
	a.reorderRepos(orderedItems, []int{1}, len(orderedItems))
	wantOrderAfterEnd := []string{"/work/snapover", "/work/网关", "/work/xylring", "/work/SRC"}
	if !slices.Equal(a.repoOrder, wantOrderAfterEnd) {
		t.Fatalf("expected SRC at end, got: %v", a.repoOrder)
	}
	orderedItems = a.orderRepoItems(items)
	wantItemsAfterEnd := []string{
		"/work/snapover",
		"/work/网关",
		"/work/网关/step2",
		"/work/xylring",
		"/work/SRC",
		"/work/SRC/bapi",
		"/work/SRC/fapi",
	}
	if !slices.Equal(orderedItems, wantItemsAfterEnd) {
		t.Fatalf("orderRepoItems after end drag mismatch:\nwant: %v\ngot:  %v", wantItemsAfterEnd, orderedItems)
	}

	// 4. Dropping inside another group snaps cleanly to group boundary
	// Reset to original items
	a.repoOrder = nil
	// Drag snapover (row 6) and drop into SRC's children (to=1, inside SRC [0..2])
	a.reorderRepos(items, []int{6}, 1)
	// to=1 <= mid(1), snaps before SRC (toGroup=0)
	if a.repoOrder[0] != "/work/snapover" {
		t.Fatalf("expected snapover snapped before SRC, got: %v", a.repoOrder)
	}
}

func TestRepoSidebarDragReorderUI(t *testing.T) {
	tab := newTab(1, "/tmp/work/alpha")
	tab.loaded = true
	a := &app{
		tabs:      []*repoTab{tab},
		found:     []string{"/tmp/work/alpha", "/tmp/work/alpha/child", "/tmp/work/beta"},
		foundFrom: "/tmp/work",
	}

	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()

	// Initially alpha is first, beta is second
	if !tt.HasText("alpha") || !tt.HasText("child") || !tt.HasText("beta") {
		t.Fatalf("missing text in sidebar: %q", tt.Texts())
	}
	items := a.repoItems()
	if !slices.Equal(items, []string{"/tmp/work/alpha", "/tmp/work/alpha/child", "/tmp/work/beta"}) {
		t.Fatalf("initial items unexpected: %v", items)
	}

	// Verify Reorder callback exists on repoListState
	if a.repoListState.Reorder == nil {
		t.Fatal("expected repoListState.Reorder to be registered")
	}

	// Simulate dragging beta (row 2) to before alpha (to 0)
	a.repoListState.Reorder([]int{2}, 0)
	tt.Frame()

	// New items should have beta first, followed by alpha and its child
	newItems := a.repoItems()
	want := []string{"/tmp/work/beta", "/tmp/work/alpha", "/tmp/work/alpha/child"}
	if !slices.Equal(newItems, want) {
		t.Fatalf("reordered items mismatch:\nwant: %v\ngot:  %v", want, newItems)
	}
}

func TestRepoSidebarPointerDragReorderAndClick(t *testing.T) {
	alpha := newTab(1, "/home/alice/projects/demo-group/alpha")
	alpha.loaded = true
	beta := newTab(2, "/home/alice/projects/demo-group/beta")
	beta.loaded = true
	gamma := newTab(3, "/home/alice/projects/demo-group/gamma")
	gamma.loaded = true
	a := &app{
		tabs:      []*repoTab{alpha, beta, gamma},
		active:    0,
		found:     []string{alpha.path, beta.path, gamma.path},
		foundFrom: "/home/alice/projects/demo-group",
		repoSplit: 260,
		dispatch:  func(fn func()) {},
	}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()

	rowBox := func(name string) ui.Rect {
		t.Helper()
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleListItem && node.Bounds.X < a.repoSplit {
				if len(node.Name) >= len(name) && node.Name[:len(name)] == name {
					return node.Bounds
				}
			}
		}
		t.Fatalf("sidebar row %q not found", name)
		return ui.Rect{}
	}

	// 1. Drag active repo (alpha) down past beta updates both repoOrder and rendered row order.
	boxA, boxB := rowBox("alpha"), rowBox("beta")
	tt.Drag(boxA.Center(), ui.Point{X: boxB.Center().X, Y: boxB.Y + boxB.H - 2})
	tt.Frame()
	want1 := []string{beta.path, alpha.path, gamma.path}
	if !slices.Equal(a.repoOrder, want1) {
		t.Fatalf("after dragging alpha down, repoOrder=%v, want %v", a.repoOrder, want1)
	}
	if rowBox("alpha").Y <= rowBox("beta").Y {
		t.Fatalf("UI row order did not update after dragging alpha down: alpha.Y=%.1f beta.Y=%.1f", rowBox("alpha").Y, rowBox("beta").Y)
	}

	// 2. Drag inactive repo (gamma) up above beta reorders without switching the active tab.
	boxB, boxG := rowBox("beta"), rowBox("gamma")
	tt.Drag(boxG.Center(), ui.Point{X: boxB.Center().X, Y: boxB.Y + 2})
	tt.Frame()
	if a.activeTab() != alpha {
		t.Fatalf("dragging inactive repo switched active tab to %v", a.activeTab())
	}
	want2 := []string{gamma.path, beta.path, alpha.path}
	if !slices.Equal(a.repoOrder, want2) {
		t.Fatalf("after dragging gamma up, repoOrder=%v, want %v", a.repoOrder, want2)
	}
	if !(rowBox("gamma").Y < rowBox("beta").Y && rowBox("beta").Y < rowBox("alpha").Y) {
		t.Fatalf("UI row order mismatch after dragging gamma up: gamma.Y=%.1f beta.Y=%.1f alpha.Y=%.1f",
			rowBox("gamma").Y, rowBox("beta").Y, rowBox("alpha").Y)
	}

	// 3. Plain click on inactive repo still switches the active tab.
	tt.ClickAt(rowBox("beta").Center())
	tt.Frame()
	if a.activeTab() != beta {
		t.Fatalf("clicking beta did not switch active tab: got %v", a.activeTab())
	}

	// 4. Clicking close button on an inactive row closes it without switching active tab.
	if err := tt.Click("关闭 gamma"); err != nil {
		t.Fatalf("Click(关闭 gamma) failed: %v", err)
	}
	tt.Frame()
	if a.activeTab() != beta {
		t.Fatalf("closing inactive repo switched active tab to %v", a.activeTab())
	}
	if a.tabIndex(gamma.path) >= 0 {
		t.Fatalf("expected gamma tab closed")
	}
}

func TestOrderRepoItemsSingleNestedGroupParentBeforeChild(t *testing.T) {
	a := &app{}
	items := []string{"/tmp/work/parent/child", "/tmp/work/parent"}
	got := a.orderRepoItems(items)
	want := []string{"/tmp/work/parent", "/tmp/work/parent/child"}
	if !slices.Equal(got, want) {
		t.Fatalf("single nested group order mismatch:\nwant: %v\ngot:  %v", want, got)
	}
}

func TestAttachedWorktreeDoesNotParticipateInTopLevelColorFiltering(t *testing.T) {
	mainPath := "/tmp/work/main"
	wtPath := "/tmp/work/wt-feature"
	otherPath := "/tmp/work/other"

	a := &app{
		tabs: []*repoTab{
			{id: 1, path: mainPath, loaded: true, worktrees: []repoWorktree{{path: wtPath, branch: "feature"}}},
			{id: 2, path: wtPath, loaded: true},
			{id: 3, path: otherPath, loaded: true},
		},
		repoColors: map[string]string{
			wtPath:    "red",
			otherPath: "blue",
		},
	}

	items := a.repoItems()
	topLevel, _, _ := a.sidebarWorktreeOwnership(items)
	used, _ := a.repoColorStats(items, topLevel, buildRepoGroups(items))
	if len(used) != 1 || used[0].id != "blue" {
		t.Fatalf("attached worktree color should not appear in repoColorStats: got %+v", used)
	}

	// Filtering by the attached worktree's stale color must not hide main or promote wtPath.
	a.repoColorFilter = "red"
	visible := a.visibleRepoItems()
	if !slices.Equal(visible, items) {
		t.Fatalf("filtering by stale attached worktree color should not filter out main: got %v, want %v", visible, items)
	}

	// Filtering by blue shows only otherPath.
	a.repoColorFilter = "blue"
	visible = a.visibleRepoItems()
	wantBlue := []string{otherPath}
	if !slices.Equal(visible, wantBlue) {
		t.Fatalf("blue filter mismatch: got %v, want %v", visible, wantBlue)
	}
}

func TestSidebarColorFilterDoesNotPromoteNestedWorktreeOfFilteredOwner(t *testing.T) {
	base := t.TempDir()
	repoA := filepath.Join(base, "repo-a")
	repoB := filepath.Join(base, "repo-b")
	// wtB is a linked worktree of repoB physically located inside repoA's directory tree.
	wtB := filepath.Join(repoA, "nested-wt-of-b")

	a := &app{
		tabs: []*repoTab{
			{id: 1, path: repoA, loaded: true, branch: "main"},
			{id: 2, path: repoB, loaded: true, branch: "main", worktrees: []repoWorktree{{path: wtB, branch: "feat/b"}}},
			{id: 3, path: wtB, loaded: true, branch: "feat/b"},
		},
		repoColors: map[string]string{
			repoA: "red",
			repoB: "blue",
		},
		repoColorFilter: "red",
	}

	visible := a.visibleRepoItems()
	if !slices.Equal(visible, []string{repoA}) {
		t.Fatalf("nested worktree of filtered-out owner should not leak into visibleRepoItems: got %v", visible)
	}
	rows := a.sidebarRows(visible)
	if len(rows) != 1 || rows[0].path != repoA {
		t.Fatalf("expected only repoA row after filtering out repoB, got %+v", rows)
	}
}

func TestReorderNestedChildRepos(t *testing.T) {
	parent := "/home/alice/projects/demo-group"
	c1 := parent + "/service-a"
	c2 := parent + "/service-b"
	c3 := parent + "/service-c"
	sub1 := c3 + "/sub-one"
	sub2 := c3 + "/sub-two"
	other := "/home/alice/projects/other-app"

	a := newApp()
	items := []string{parent, c1, c2, c3, sub1, sub2, other}

	// 1. Reorder direct child repos upward: move service-c (with its grandchildren) before service-a.
	a.reorderRepos(items, []int{3}, 1)
	if len(a.repoOrder) != 0 {
		t.Fatalf("dragging child repo must not modify top-level repoOrder: %v", a.repoOrder)
	}
	wantChild := []string{c3, c1, c2}
	if !slices.Equal(a.repoChildOrder[parent], wantChild) {
		t.Fatalf("repoChildOrder[parent]=%v, want %v", a.repoChildOrder[parent], wantChild)
	}
	items = a.orderRepoItems(items)
	wantItems := []string{parent, c3, sub1, sub2, c1, c2, other}
	if !slices.Equal(items, wantItems) {
		t.Fatalf("orderRepoItems mismatch:\ngot:  %v\nwant: %v", items, wantItems)
	}

	// 2. Dragging a child past the next top-level repo clamps to the end of its own sibling range.
	a.reorderRepos(items, []int{1}, len(items))
	wantItems = []string{parent, c1, c2, c3, sub1, sub2, other}
	items = a.orderRepoItems(items)
	if !slices.Equal(items, wantItems) {
		t.Fatalf("child drag past group boundary should clamp:\ngot:  %v\nwant: %v", items, wantItems)
	}

	// 3. Dragging a child above its parent (to=0) clamps to the first child position.
	a.reorderRepos(items, []int{2}, 0)
	items = a.orderRepoItems(items)
	wantItems = []string{parent, c2, c1, c3, sub1, sub2, other}
	if !slices.Equal(items, wantItems) {
		t.Fatalf("child drag above parent should clamp:\ngot:  %v\nwant: %v", items, wantItems)
	}

	// 4. Multi-level grandchild reordering only moves within its immediate parent.
	a.reorderRepos(items, []int{5}, 4) // sub2 above sub1
	wantSub := []string{sub2, sub1}
	if !slices.Equal(a.repoChildOrder[c3], wantSub) {
		t.Fatalf("repoChildOrder[c3]=%v, want %v", a.repoChildOrder[c3], wantSub)
	}
	items = a.orderRepoItems(items)
	wantItems = []string{parent, c2, c1, c3, sub2, sub1, other}
	if !slices.Equal(items, wantItems) {
		t.Fatalf("grandchild reorder mismatch:\ngot:  %v\nwant: %v", items, wantItems)
	}

	// 5. Reordering top-level groups keeps child & grandchild order intact.
	a.reorderRepos(items, []int{6}, 0) // other above demo-group
	items = a.orderRepoItems(items)
	wantItems = []string{other, parent, c2, c1, c3, sub2, sub1}
	if !slices.Equal(items, wantItems) {
		t.Fatalf("top-level reorder lost nested child order:\ngot:  %v\nwant: %v", items, wantItems)
	}

	// 6. Works even when there is only one top-level parent repo.
	single := newApp()
	singleItems := []string{parent, c1, c2, c3}
	single.reorderRepos(singleItems, []int{3}, 1)
	if !slices.Equal(single.orderRepoItems(singleItems), []string{parent, c3, c1, c2}) {
		t.Fatalf("single-parent child reorder failed: %v", single.orderRepoItems(singleItems))
	}

	// 7. Session persistence round-trip preserves RepoChildOrder.
	configDir := t.TempDir()
	oldConfigDir := userConfigDir
	userConfigDir = func() (string, error) { return configDir, nil }
	defer func() { userConfigDir = oldConfigDir }()
	a.persist = true
	a.sessionReady = true
	a.sessionLoaded = true
	a.queueSession()
	a.flushSessionOnClose()
	if a.sessionDone != nil {
		<-a.sessionDone
	}
	loaded := loadSession()
	if !repoChildOrderEqual(loaded.RepoChildOrder, a.repoChildOrder) {
		t.Fatalf("saved RepoChildOrder=%v, want %v", loaded.RepoChildOrder, a.repoChildOrder)
	}
	restored := newApp()
	restored.applySharedSessionState(loaded)
	if !repoChildOrderEqual(restored.repoChildOrder, a.repoChildOrder) {
		t.Fatalf("restored repoChildOrder=%v, want %v", restored.repoChildOrder, a.repoChildOrder)
	}
}

func TestNestedRepoPointerDragReorderUI(t *testing.T) {
	parent := "/home/alice/projects/demo-group"
	c1 := parent + "/service-a"
	c2 := parent + "/service-b"
	c3 := parent + "/service-c"

	tabParent := newTab(1, parent)
	tabParent.loaded = true
	tabC1 := newTab(2, c1)
	tabC1.loaded = true
	tabC2 := newTab(3, c2)
	tabC2.loaded = true
	tabC3 := newTab(4, c3)
	tabC3.loaded = true
	a := &app{
		tabs:      []*repoTab{tabParent, tabC1, tabC2, tabC3},
		active:    1, // service-a active
		found:     []string{parent, c1, c2, c3},
		foundFrom: "/home/alice/projects",
		repoSplit: 260,
		dispatch:  func(fn func()) {},
	}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()

	rowBox := func(name string) ui.Rect {
		t.Helper()
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleListItem && node.Bounds.X < a.repoSplit {
				if len(node.Name) >= len(name) && node.Name[:len(name)] == name {
					return node.Bounds
				}
			}
		}
		t.Fatalf("sidebar row %q not found", name)
		return ui.Rect{}
	}

	// Drag service-c up above service-a via real pointer drag.
	boxA, boxC := rowBox("service-a"), rowBox("service-c")
	tt.Drag(boxC.Center(), ui.Point{X: boxA.Center().X, Y: boxA.Y + 2})
	tt.Frame()

	want := []string{c3, c1, c2}
	if !slices.Equal(a.repoChildOrder[parent], want) {
		t.Fatalf("after dragging service-c up, repoChildOrder=%v, want %v", a.repoChildOrder[parent], want)
	}
	if len(a.repoOrder) != 0 {
		t.Fatalf("dragging nested child mutated repoOrder: %v", a.repoOrder)
	}
	if a.activeTab() != tabC1 {
		t.Fatalf("dragging inactive nested child switched active tab to %v", a.activeTab())
	}
	if !(rowBox("service-c").Y < rowBox("service-a").Y && rowBox("service-a").Y < rowBox("service-b").Y) {
		t.Fatalf("UI row order mismatch: c.Y=%.1f a.Y=%.1f b.Y=%.1f",
			rowBox("service-c").Y, rowBox("service-a").Y, rowBox("service-b").Y)
	}
}

func TestReorderGroupedReposWithinBucketAndNestedChildren(t *testing.T) {
	r1 := "/home/alice/projects/red-1"
	r1c1 := r1 + "/child-a"
	r1c2 := r1 + "/child-b"
	b1 := "/home/alice/projects/blue-1"
	r2 := "/home/alice/projects/red-2"
	u1 := "/home/alice/projects/untagged-1"
	b2 := "/home/alice/projects/blue-2"
	r3 := "/home/alice/projects/red-3"

	a := &app{
		found:     []string{r1, r1c1, r1c2, b1, r2, u1, b2, r3},
		foundFrom: "/home/alice/projects",
		repoColors: map[string]string{
			r1: "red",
			r2: "red",
			r3: "red",
			b1: "blue",
			b2: "blue",
		},
		repoGroupByColor: true,
		repoSplit:        260,
		dispatch:         func(fn func()) {},
	}

	// Grouped visible order: red(r1, child-a, child-b, r2, r3), blue(b1, b2), untagged(u1)
	plan := a.buildSidebarRepoPlan(false)
	wantInitialVisible := []string{r1, r1c1, r1c2, r2, r3, b1, b2, u1}
	if !plan.grouped || !slices.Equal(plan.visibleItems, wantInitialVisible) {
		t.Fatalf("initial grouped visibleItems=%v (grouped=%v), want %v", plan.visibleItems, plan.grouped, wantInitialVisible)
	}

	// 1. Drag r3 (idx 4) to top (to=0) reorders red slots in place without moving blue/untagged.
	a.reorderGroupedRepos(plan.items, plan.visibleItems, []int{4}, 0)
	wantOrder1 := []string{r3, b1, r1, u1, b2, r2}
	if !slices.Equal(a.repoOrder, wantOrder1) {
		t.Fatalf("repoOrder after red reorder=%v, want %v", a.repoOrder, wantOrder1)
	}
	plan = a.buildSidebarRepoPlan(false)
	if !slices.Equal(plan.visibleItems, []string{r3, r1, r1c1, r1c2, r2, b1, b2, u1}) {
		t.Fatalf("grouped visibleItems after red reorder=%v", plan.visibleItems)
	}

	// 2. Dragging a red repo (r3, idx 0) past blue/untagged clamps to end of red bucket.
	a.reorderGroupedRepos(plan.items, plan.visibleItems, []int{0}, len(plan.visibleItems))
	wantOrder2 := []string{r1, b1, r2, u1, b2, r3}
	if !slices.Equal(a.repoOrder, wantOrder2) {
		t.Fatalf("repoOrder after clamping r3 to end of red bucket=%v, want %v", a.repoOrder, wantOrder2)
	}
	plan = a.buildSidebarRepoPlan(false)

	// 3. Dragging b2 (idx 6) above red bucket (to=0) clamps to start of blue bucket.
	a.reorderGroupedRepos(plan.items, plan.visibleItems, []int{6}, 0)
	wantOrder3 := []string{r1, b2, r2, u1, b1, r3}
	if !slices.Equal(a.repoOrder, wantOrder3) {
		t.Fatalf("repoOrder after clamping b2 to start of blue bucket=%v, want %v", a.repoOrder, wantOrder3)
	}
	plan = a.buildSidebarRepoPlan(false)

	// 4. Dragging single untagged repo (u1, idx 7) to top is a no-op.
	a.reorderGroupedRepos(plan.items, plan.visibleItems, []int{7}, 0)
	if !slices.Equal(a.repoOrder, wantOrder3) {
		t.Fatalf("dragging solo bucket repo changed repoOrder=%v, want %v", a.repoOrder, wantOrder3)
	}

	// 5. Dragging nested child-b (idx 2) above child-a (idx 1) works while grouped!
	a.reorderGroupedRepos(plan.items, plan.visibleItems, []int{2}, 1)
	if !slices.Equal(a.repoChildOrder[r1], []string{r1c2, r1c1}) {
		t.Fatalf("grouped child reorder failed: repoChildOrder[r1]=%v", a.repoChildOrder[r1])
	}
	if !slices.Equal(a.repoOrder, wantOrder3) {
		t.Fatalf("grouped child reorder mutated top-level repoOrder=%v, want %v", a.repoOrder, wantOrder3)
	}

	// 6. Real pointer drag through sidebar UI updates grouped order and child order.
	tab := newTab(1, r1)
	tab.loaded = true
	a.tabs = []*repoTab{tab}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()

	rowBox := func(name string) ui.Rect {
		t.Helper()
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleListItem && node.Bounds.X < a.repoSplit {
				if len(node.Name) >= len(name) && node.Name[:len(name)] == name {
					return node.Bounds
				}
			}
		}
		t.Fatalf("sidebar row %q not found", name)
		return ui.Rect{}
	}

	// Drag blue-1 up above blue-2 via real pointer drag while grouped.
	boxB2, boxB1 := rowBox("blue-2"), rowBox("blue-1")
	tt.Drag(boxB1.Center(), ui.Point{X: boxB2.Center().X, Y: boxB2.Y + 2})
	tt.Frame()
	if !(rowBox("blue-1").Y < rowBox("blue-2").Y) {
		t.Fatalf("pointer drag within blue bucket did not reorder UI: b1.Y=%.1f b2.Y=%.1f",
			rowBox("blue-1").Y, rowBox("blue-2").Y)
	}
	wantOrder4 := []string{r1, b1, r2, u1, b2, r3}
	if !slices.Equal(a.repoOrder, wantOrder4) {
		t.Fatalf("repoOrder after UI blue drag=%v, want %v", a.repoOrder, wantOrder4)
	}

	// 7. Single-color filter view (e.g. clicking the red color dot) also supports dragging
	//    both top-level repos (slot-replacing only that color) and nested child repos.
	if err := tt.Click("玫瑰粉"); err != nil {
		t.Fatalf("Click(玫瑰粉) failed: %v", err)
	}
	tt.Frame()
	if a.repoListState.Reorder == nil {
		t.Fatal("expected Reorder enabled in single-color filter view")
	}
	boxC1, boxC2 := rowBox("child-a"), rowBox("child-b")
	tt.Drag(boxC1.Center(), ui.Point{X: boxC2.Center().X, Y: boxC2.Y + 2})
	tt.Frame()
	if !(rowBox("child-a").Y < rowBox("child-b").Y) {
		t.Fatalf("nested child drag inside color filter failed: child-a.Y=%.1f child-b.Y=%.1f",
			rowBox("child-a").Y, rowBox("child-b").Y)
	}
	if !slices.Equal(a.repoChildOrder[r1], []string{r1c1, r1c2}) {
		t.Fatalf("repoChildOrder[r1] after drag in color filter=%v", a.repoChildOrder[r1])
	}
	boxR1, boxR3 := rowBox("red-1"), rowBox("red-3")
	tt.Drag(boxR3.Center(), ui.Point{X: boxR1.Center().X, Y: boxR1.Y + 2})
	tt.Frame()
	if !(rowBox("red-3").Y < rowBox("red-1").Y) {
		t.Fatalf("top-level drag inside color filter failed: red-3.Y=%.1f red-1.Y=%.1f",
			rowBox("red-3").Y, rowBox("red-1").Y)
	}
	wantOrder5 := []string{r3, b1, r1, u1, b2, r2}
	if !slices.Equal(a.repoOrder, wantOrder5) {
		t.Fatalf("repoOrder after drag in color filter=%v, want %v", a.repoOrder, wantOrder5)
	}
}
