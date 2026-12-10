package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestBoardCardChecklistKeepsExternalDescriptionEdits covers a card click that
// arrives after another client edited the same task: the marker is flipped in
// the stored text instead of replacing it with the card's old copy.
func TestBoardCardChecklistKeepsExternalDescriptionEdits(t *testing.T) {
	withTempBoardConfig(t)
	bf, task, err := boardAddTask("Concurrent audit", "- [ ] This is the original item", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{showBoard: true, board: boardState{loaded: true, file: bf}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()
	edited := "An external edit that must survive\n- [ ] This is the original item"
	if _, _, err := boardUpdateTask(task.ID, boardTaskPatch{Description: &edited}); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("This is the original item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saved, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if !hasSubstr(saved.Tasks[0].Description, "An external edit") {
		t.Fatalf("external text lost, saved %q", saved.Tasks[0].Description)
	}
	if !hasSubstr(saved.Tasks[0].Description, "- [x] This is the original item") {
		t.Fatalf("click did not flip the marker, saved %q", saved.Tasks[0].Description)
	}
}

// TestBoardDrawerChecklistUsesDraftLines covers a draft that inserted a line in
// the drawer: the checklist the user clicks and the write-back use that draft,
// so the item flipped is the one under the pointer, and the marker is written
// once.
func TestBoardDrawerChecklistUsesDraftLines(t *testing.T) {
	withTempBoardConfig(t)
	bf, task, err := boardAddTask("Draft audit", "- [ ] Alpha item\n- [ ] Beta item", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{showBoard: true, board: boardState{loaded: true, file: bf}}
	a.selectBoardTask(task.ID)
	tt := ui.NewTester(a.view, 1280, 900)
	defer retireTester(tt)
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, "任务描述")
	if !ok {
		t.Fatal("description field not found")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Frame()
	a.board.descDraft = "- [ ] Added item\n- [ ] Alpha item\n- [ ] Beta item"
	tt.Frame()
	clicked := false
	for _, elem := range tt.AccessAll() {
		if elem.Name == "Beta item" && elem.Bounds.X > 640 {
			tt.ClickAt(ui.Point{X: elem.Bounds.X + elem.Bounds.W/2, Y: elem.Bounds.Y + elem.Bounds.H/2})
			clicked = true
			break
		}
	}
	if !clicked {
		t.Fatalf("drawer checklist button not found: %q", tt.Texts())
	}
	tt.Frame()
	saved, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	desc := saved.Tasks[0].Description
	if !hasSubstr(desc, "- [x] Beta item") {
		t.Fatalf("expected Beta checked in the saved text, got %q", desc)
	}
	if hasSubstr(desc, "- [x] Alpha item") {
		t.Fatalf("wrong checklist line flipped, saved %q", desc)
	}
	if !hasSubstr(a.board.descDraft, "- [ ] Added item") || !hasSubstr(a.board.descDraft, "- [x] Beta item") {
		t.Fatalf("draft lost the inserted line or the flip: %q", a.board.descDraft)
	}
}

// TestBoardRefreshFollowsHighlightAndRelativeTime covers the two things that
// make a still board go stale: an external-update highlight ending, and a
// relative time moving into the next minute.
func TestBoardRefreshFollowsHighlightAndRelativeTime(t *testing.T) {
	highlight := time.Now().Add(-11 * time.Second)
	a := &app{showBoard: true, board: boardState{recentUpdated: map[string]time.Time{"T-1": highlight}}}
	if got, want := a.boardNextRefreshAt(time.Now(), &boardWallLayout{}), highlight.Add(12*time.Second); !got.Equal(want) {
		t.Fatalf("highlight repaint at %v, want %v", got, want)
	}
	// Past the twelve seconds, a board without relative times has no reason to
	// repaint itself.
	expired := highlight.Add(13 * time.Second)
	if got := a.boardNextRefreshAt(expired, &boardWallLayout{}); !got.IsZero() {
		t.Fatalf("expired highlight still asks for a repaint at %v", got)
	}
	// "Just now" becomes "1 min" when the minute turns.
	quiet := &app{showBoard: true}
	if got, want := quiet.boardNextRefreshAt(expired, &boardWallLayout{relative: true}), expired.Truncate(time.Minute).Add(time.Minute); !got.Equal(want) {
		t.Fatalf("relative time repaint at %v, want %v", got, want)
	}
	// A closed or hidden board keeps no timer running.
	hidden := &app{board: boardState{recentUpdated: map[string]time.Time{"T-1": time.Now()}}}
	hidden.boardScheduleRefresh(&boardWallLayout{})
	if hidden.board.refreshPending {
		t.Fatal("a hidden board scheduled a repaint")
	}
}

// TestBoardDrawerChecklistTogglesADraftOnlyItem covers an item typed into the
// drawer but not saved yet: ticking it stays in the draft instead of failing
// as if another program had changed the task.
func TestBoardDrawerChecklistTogglesADraftOnlyItem(t *testing.T) {
	withTempBoardConfig(t)
	bf, task, err := boardAddTask("Draft only", "- [ ] Alpha item", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{showBoard: true, board: boardState{loaded: true, file: bf}}
	a.selectBoardTask(task.ID)
	a.board.descDraft = "- [ ] Added item\n- [ ] Alpha item"
	item, ok := findBoardChecklistItem(parseBoardChecklist(a.board.descDraft), 0, "Added item")
	if !ok {
		t.Fatal("draft item not found")
	}
	a.toggleBoardChecklistItem(task.ID, item)
	if a.banner != "" {
		t.Fatalf("ticking a draft item reported an error: %q", a.banner)
	}
	if !hasSubstr(a.board.descDraft, "- [x] Added item") || !hasSubstr(a.board.descDraft, "- [ ] Alpha item") {
		t.Fatalf("draft lost the flip: %q", a.board.descDraft)
	}
	saved, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if desc := saved.Tasks[0].Description; desc != "- [ ] Alpha item" {
		t.Fatalf("a draft-only item reached the file: %q", desc)
	}
}

func TestBoardCardActionsAndFilterStatesAreExposed(t *testing.T) {
	task := boardTask{
		ID: "T-1", Title: "Semantic audit", Status: boardTodo,
		Description: "- [x] Checked item\n- [ ] Open item",
	}
	a := &app{showBoard: true, board: boardState{loaded: true, holdExpanded: true, doneExpanded: true, file: boardFile{Tasks: []boardTask{task}}}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Advance(time.Second)
	tt.Frame()
	for name, want := range map[string]string{
		"Checked item": "checked",
		"Open item":    "unchecked",
		"挂起":           "expanded",
		"已完成":          "expanded",
		"标记为已完成":       "action",
		"复制 Agent 上下文": "action",
	} {
		elem, ok := tt.AccessNamed(name)
		if !ok {
			t.Fatalf("missing %q in the accessibility tree: %q", name, tt.Texts())
		}
		switch want {
		case "checked":
			if !elem.Checked {
				t.Fatalf("%q does not say it is checked: %+v", name, elem)
			}
		case "unchecked":
			if elem.Checked {
				t.Fatalf("%q says it is checked: %+v", name, elem)
			}
		case "selected":
			if !elem.Selected {
				t.Fatalf("%q does not expose the selected state: %+v", name, elem)
			}
		case "expanded":
			if !elem.Expanded {
				t.Fatalf("%q does not expose the expanded state: %+v", name, elem)
			}
		}
	}
}

func TestBoardRestoreFromDoneClearsArchive(t *testing.T) {
	withTempBoardConfig(t)
	_, task, err := boardAddTask("Old archived task", "", boardDone, nil)
	if err != nil {
		t.Fatal(err)
	}
	archived := true
	bf, _, err := boardUpdateTask(task.ID, boardTaskPatch{Archived: &archived})
	if err != nil {
		t.Fatal(err)
	}
	a := &app{showBoard: true, board: boardState{loaded: true, file: bf, doneExpanded: true, showArchived: true}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()
	if err := tt.Click("移回待办"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saved, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if saved.Tasks[0].Archived {
		t.Fatalf("restored task is still archived, so the default board hides it: %+v", saved.Tasks[0])
	}
	if saved.Tasks[0].Status != boardTodo {
		t.Fatalf("restored task status = %q", saved.Tasks[0].Status)
	}
	if !boardMatchesFilter(saved.Tasks[0], "", "", false) {
		t.Fatalf("restored task is not visible on the default board: %+v", saved.Tasks[0])
	}
}

func TestBoardSearchShowsDoneMatchesWithoutChangingTheFold(t *testing.T) {
	task := boardTask{ID: "T-1", Title: "Completed search needle", Status: boardDone}
	a := &app{showBoard: true, board: boardState{loaded: true, file: boardFile{Tasks: []boardTask{task}}, search: "needle"}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()
	if !tt.HasText(task.Title) {
		t.Fatalf("matching done task is hidden by the collapsed section during search: %q", tt.Texts())
	}
	// The fold the user chose is untouched, so clearing the search hides it again.
	a.board.search = ""
	tt.Frame()
	if tt.HasText(task.Title) {
		t.Fatalf("clearing the search opened the completed fold: %q", tt.Texts())
	}
	if a.board.doneExpanded {
		t.Fatal("search changed the stored collapse preference")
	}
}

func TestBoardFilteredStatusHasOneAccurateEmptyState(t *testing.T) {
	review := boardTask{ID: "T-1", Title: "Unrelated review task", Status: boardReview}
	hold := boardTask{ID: "T-2", Title: "Found match on hold", Status: boardHold}
	done := boardTask{ID: "T-3", Title: "Found match done", Status: boardDone}
	for _, tc := range []struct {
		name      string
		tasks     []boardTask
		wantEmpty string
		wantTitle string
	}{
		{"no match shows empty state", []boardTask{review}, "没有匹配的任务", ""},
		{"hold match expands shelf", []boardTask{hold}, "", hold.Title},
		{"completed match shows up", []boardTask{done}, "", done.Title},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{showBoard: true, board: boardState{loaded: true, file: boardFile{Tasks: tc.tasks}, search: "Found"}}
			tt := ui.NewTester(a.view, 1280, 820)
			defer retireTester(tt)
			tt.Frame()
			if tc.wantEmpty != "" {
				if !tt.HasText(tc.wantEmpty) {
					t.Fatalf("no %q empty state: %q", tc.wantEmpty, tt.Texts())
				}
			} else if !tt.HasText(tc.wantTitle) {
				t.Fatalf("shelf match %q found by search is not shown: %q", tc.wantTitle, tt.Texts())
			}
		})
	}
}

func TestBoardQuickCaptureConfirmsTaskNumberUnderSearch(t *testing.T) {
	withTempBoardConfig(t)
	a := &app{showBoard: true, board: boardState{loaded: true, search: "unrelated search"}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()
	tt.ClickAt(ui.Point{X: 0.5, Y: 0.5}) // focus nothing, just a settled frame
	a.board.quickTitle = "New quick task"
	tt.Frame()
	a.submitQuickBoardTask()
	tt.Frame()
	bf, err := loadBoardFile()
	if err != nil || len(bf.Tasks) != 1 {
		t.Fatalf("expected the write, got %+v err=%v", bf, err)
	}
	expect := fmt.Sprintf(tr("已创建任务 %s"), bf.Tasks[0].ID)
	if !tt.HasText(expect) {
		t.Fatalf("no confirmation with the task number under a search that hides it: %q", tt.Texts())
	}
	if a.board.quickTitle != "" {
		t.Fatalf("quick input kept the title after a successful create: %q", a.board.quickTitle)
	}
}

// TestBoardFocusBarFitsNarrowWindows checks that every focus bar control is
// inside the viewport when the project sidebar takes a third of the window, in
// English and Chinese.
func TestBoardFocusBarFitsNarrowWindows(t *testing.T) {
	for _, english := range []bool{false, true} {
		for _, width := range []int{640, 760, 901, 960, 961, 1050} {
			t.Run(fmt.Sprintf("english=%v_width=%d", english, width), func(t *testing.T) {
				previous := englishUI.Swap(english)
				defer englishUI.Store(previous)
				tab := newTab(1, "/tmp/audit-narrow-repo")
				defer tab.cancel()
				a := &app{showBoard: true, tabs: []*repoTab{tab}, repoSplit: 320, board: boardState{loaded: true}}
				tt := ui.NewTester(a.view, float32(width), 760)
				defer retireTester(tt)
				tt.Frame()
				for _, name := range []string{"待办", "进行中", "待审阅"} {
					bounds, ok := tt.Find(tr(name))
					if !ok || bounds.X < 0 || bounds.X+bounds.W > float32(width)+0.5 {
						t.Fatalf("lane header %q outside the window at width %d: %+v present=%v", tr(name), width, bounds, ok)
					}
				}
				for _, name := range []string{"默认排序", "快速新建任务"} {
					elem, ok := tt.AccessNamed(tr(name))
					if ok && (elem.Bounds.X < 0 || elem.Bounds.X+elem.Bounds.W > float32(width)+0.5) {
						t.Fatalf("control %q outside the window at width %d: %+v", tr(name), width, elem.Bounds)
					}
				}
			})
		}
	}
}

// TestBoardCardDropReordersManualOrder covers the card-to-card drop in the
// default sort, the only one where manual order exists.
func TestBoardCardDropReordersManualOrder(t *testing.T) {
	withTempBoardConfig(t)
	_, upper, err := boardAddTask("Upper card", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, lower, err := boardAddTask("Lower card", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	// New tasks go first, so the stored order starts lower, upper.
	a := &app{showBoard: true, board: boardState{loaded: true, file: boardFile{Tasks: []boardTask{lower, upper}}}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Advance(time.Second)
	tt.Frame()
	src, ok := tt.Find("Upper card")
	if !ok {
		t.Fatal("missing source card")
	}
	dst, ok := tt.Find("Lower card")
	if !ok {
		t.Fatal("missing target card")
	}
	tt.Press(ui.Point{X: src.X + src.W/2, Y: src.Y + src.H/2}, 0)
	for k := 1; k <= 8; k++ {
		p := float32(k) / 8
		tt.MoveTo(ui.Point{X: src.X + src.W/2 + (dst.X-src.X)*p, Y: src.Y + src.H/2 + (dst.Y+src.H/2-src.Y-src.H/2)*p})
	}
	// Drop on the lower half of the card to place the dragged one after it.
	tt.Release(ui.Point{X: dst.X + dst.W/2, Y: dst.Y + dst.H*0.8})
	tt.Frame()
	saved, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, task := range saved.Tasks {
		order = append(order, task.ID)
	}
	if want := []string{lower.ID, upper.ID}; !slices.Equal(order, want) {
		t.Fatalf("order after drop = %v, want %v", order, want)
	}
	if saved.Tasks[0].Status != boardTodo || saved.Tasks[1].Status != boardTodo {
		t.Fatalf("reorder changed a status: %+v", saved.Tasks)
	}
}

func TestBoardCardDropIsIgnoredOutsideDefaultSort(t *testing.T) {
	withTempBoardConfig(t)
	_, upper, err := boardAddTask("Sorted upper", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, lower, err := boardAddTask("Sorted lower", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	for mode := range map[boardSortMode]bool{boardSortRecent: true, boardSortPriority: true, boardSortDue: true} {
		if (&app{board: boardState{sortMode: mode}}).boardCardDropAllowed(boardTaskDrag{taskID: upper.ID}, lower) {
			t.Fatalf("sort %q offered a manual drop target that the sort would undo", mode)
		}
	}
	if !(&app{board: boardState{}}).boardCardDropAllowed(boardTaskDrag{taskID: upper.ID}, lower) {
		t.Fatal("the default sort should allow manual reordering")
	}
	// A pinned card and a regular one never trade places: their groups sort apart.
	if (&app{board: boardState{}}).boardCardDropAllowed(boardTaskDrag{taskID: upper.ID, pinned: true}, lower) {
		t.Fatal("drop across pin groups should not be offered")
	}
}

func TestBoardPinnedBranchFollowsRepositoryFilter(t *testing.T) {
	repoA := "/tmp/branch-audit-a"
	repoB := "/tmp/branch-audit-b"
	tabA := newTab(1, repoA)
	tabA.branch, tabA.loaded = "feature-alpha", true
	defer tabA.cancel()
	tabB := newTab(2, repoB)
	tabB.branch, tabB.loaded = "main", true
	defer tabB.cancel()
	task := boardTask{
		ID: "T-1", Title: "Multi repo pinned", Status: boardDoing, Pinned: true,
		Repos: []string{repoA, repoB},
	}
	a := &app{showBoard: true, tabs: []*repoTab{tabA, tabB}, board: boardState{loaded: true, file: boardFile{Tasks: []boardTask{task}}}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()
	expect := repoTitle(repoA) + " · feature-alpha"
	if !tt.HasText(expect) {
		t.Fatalf("pinned card should show its first repository's branch %q: %q", expect, tt.Texts())
	}
	a.board.repoFilter = repoB
	tt.Frame()
	expect = repoTitle(repoB) + " · main"
	if !tt.HasText(expect) {
		t.Fatalf("filtering the second repository should show its branch %q: %q", expect, tt.Texts())
	}
}

func TestBoardCommitChipsWithSameHashInTwoRepos(t *testing.T) {
	hash := strings.Repeat("1", 40)
	task := boardTask{
		ID: "T-1", Title: "Shared commit", Status: boardTodo,
		Commits: []boardCommitLink{
			{Repo: "/tmp/repo-one", Hash: hash, Subject: "original", AddedAt: time.Now().Add(-time.Hour)},
			{Repo: "/tmp/repo-two", Hash: hash, Subject: "clone", AddedAt: time.Now()},
		},
	}
	a := &app{showBoard: true, board: boardState{loaded: true, file: boardFile{Tasks: []boardTask{task}}}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()
	tt.Frame()
	// Both links share a hash, so their chips must still be separate elements.
	count := 0
	for _, elem := range tt.AccessAll() {
		if strings.Contains(elem.Name, "1111111") {
			count++
		}
	}
	if count < 2 {
		t.Fatalf("expected two commit chips for the same hash, found %d: %q", count, tt.Texts())
	}
}

// TestBoardCommitClickOpensTheLinkedRepository checks the click path against
// real repositories: each commit chip opens the repository it names and selects
// the commit there, even when the task links two repositories.
func TestBoardCommitClickOpensTheLinkedRepository(t *testing.T) {
	withTempBoardConfig(t)
	repoA, gitA := initTestRepo(t)
	gitA("commit", "--allow-empty", "-m", "first linked commit")
	hashA := strings.TrimSpace(string(gitA("rev-parse", "HEAD")))
	repoB, gitB := initTestRepo(t)
	gitB("commit", "--allow-empty", "-m", "second linked commit")
	hashB := strings.TrimSpace(string(gitB("rev-parse", "HEAD")))

	bf, task, err := boardAddTask("Jump target", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range []boardCommitLink{
		{Repo: repoA, Hash: hashA, Subject: "first linked commit", AddedAt: time.Now().Add(-time.Minute)},
		{Repo: repoB, Hash: hashB, Subject: "second linked commit", AddedAt: time.Now()},
	} {
		if bf, _, err = boardLinkCommit(task.ID, link); err != nil {
			t.Fatal(err)
		}
	}
	updates := make(chan func(), 256)
	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { updates <- fn },
		board:     boardState{loaded: true, file: bf},
	}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	openChip := func(chip, wantRepo, wantHash string) {
		t.Helper()
		if !a.showBoard {
			a.openBoard()
		}
		for i := 0; i < 3; i++ {
			tt.Frame()
			drainUpdates(updates)
		}
		tt.Advance(time.Second)
		tt.Frame()
		drainUpdates(updates)
		if elem, ok := tt.AccessByRole(ui.RoleButton, chip); !ok || elem.Bounds.W <= 0 {
			t.Fatalf("commit chip %q has no clickable box: %q", chip, tt.Texts())
		} else {
			tt.ClickAt(ui.Point{X: elem.Bounds.X + elem.Bounds.W/2, Y: elem.Bounds.Y + elem.Bounds.H/2})
		}
		for i := 0; i < 100; i++ {
			tt.Frame()
			drainUpdates(updates)
			tab := a.activeTab()
			if tab == nil || normalizeBoardRepo(tab.path) != normalizeBoardRepo(wantRepo) ||
				!tab.loaded || tab.loading || len(tab.commits) == 0 {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			if tab.selected < 0 || tab.rowData(tab.selected) == nil {
				t.Fatalf("no commit selected after jumping to %s: selected=%d", wantRepo, tab.selected)
			}
			if got := hashHex(tab.rowData(tab.selected).hash); got != wantHash {
				t.Fatalf("selected commit %s, want %s", got, wantHash)
			}
			return
		}
		t.Fatalf("clicking %q did not open %s, tabs=%d texts=%q", chip, wantRepo, len(a.tabs), tt.Texts())
	}
	openChip(hashB[:7]+" second linked commit", repoB, hashB)
	openChip(hashA[:7]+" first linked commit", repoA, hashA)
}

func TestBoardQuickCaptureKeepsTheDraftWhenTheWriteFails(t *testing.T) {
	withTempBoardConfig(t)
	path, err := boardConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	// A directory where the file goes makes every write fail.
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	a := &app{showBoard: true, board: boardState{loaded: true}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	a.board.quickTitle = "Cannot be saved"
	a.submitQuickBoardTask()
	tt.Frame()
	if a.board.quickTitle != "Cannot be saved" {
		t.Fatalf("failed create lost the draft: %q", a.board.quickTitle)
	}
	if a.board.quickSaving {
		t.Fatal("a failed create should not stay busy")
	}
}

func TestBoardWallStatusFilterSwitchKeepsBalancedColumns(t *testing.T) {
	tasks := []boardTask{
		{ID: "T-1", Title: "Review task alpha", Status: boardReview},
		{ID: "T-2", Title: "Review task beta", Status: boardReview},
		{ID: "T-3", Title: "Doing task gamma", Status: boardDoing},
		{ID: "T-4", Title: "Todo task delta", Status: boardTodo},
		{ID: "T-5", Title: "Todo task epsilon", Status: boardTodo},
		{ID: "T-6", Title: "Todo task zeta", Status: boardTodo},
	}
	a := &app{showBoard: true, board: boardState{loaded: true, file: boardFile{Tasks: tasks}}}
	tt := ui.NewTester(a.view, 1400, 820)
	defer retireTester(tt)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	for _, task := range tasks {
		if _, ok := a.board.wallHeights[task.ID]; !ok {
			t.Fatalf("cached height for %s was not recorded", task.ID)
		}
	}
	gotLens := []int{
		len(a.board.wall.lanes[0].cards),
		len(a.board.wall.lanes[1].cards),
		len(a.board.wall.lanes[2].cards),
	}
	wantLens := []int{3, 1, 2}
	if !slices.Equal(gotLens, wantLens) {
		t.Fatalf("swimlane counts = %v, want %v", gotLens, wantLens)
	}
}

func TestBoardWallRebalancesColumnsAfterMeasuringNewCards(t *testing.T) {
	tasks := []boardTask{
		{ID: "T-1", Title: "Review task alpha", Status: boardReview},
		{ID: "T-2", Title: "Review task beta", Status: boardReview},
		{ID: "T-3", Title: "Doing task gamma", Status: boardDoing},
		{ID: "T-4", Title: "Todo task delta", Status: boardTodo},
		{ID: "T-5", Title: "Todo task epsilon", Status: boardTodo},
		{ID: "T-6", Title: "Todo task zeta", Status: boardTodo},
	}
	a := &app{showBoard: true, board: boardState{loaded: true, file: boardFile{Tasks: tasks}}}
	tt := ui.NewTester(a.view, 1400, 820)
	defer retireTester(tt)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}
	gotLens := []int{
		len(a.board.wall.lanes[0].cards),
		len(a.board.wall.lanes[1].cards),
		len(a.board.wall.lanes[2].cards),
	}
	wantLens := []int{3, 1, 2}
	if !slices.Equal(gotLens, wantLens) {
		t.Fatalf("swimlane counts after measuring new cards = %v, want %v", gotLens, wantLens)
	}
}

func TestBoardCardSignatureTracksPriorityAndDescription(t *testing.T) {
	base := boardTask{ID: "T-1", Title: "Service cleanup", Status: boardTodo}
	baseSig := boardCardSignature(base, 0)

	withPrio := base
	withPrio.Priority = boardPriorityUrgent
	if boardCardSignature(withPrio, 0) == baseSig {
		t.Fatal("boardCardSignature did not change when priority changed")
	}

	withDesc := base
	withDesc.Description = "Detail line for the card"
	if boardCardSignature(withDesc, 0) == baseSig {
		t.Fatal("boardCardSignature did not change when description changed")
	}
}

func TestBoardWallRestoringSelectedDoneTaskKeepsBalancedColumns(t *testing.T) {
	tasks := []boardTask{
		{ID: "T-1", Title: "Review task alpha", Status: boardReview},
		{ID: "T-2", Title: "Review task beta", Status: boardReview},
		{ID: "T-3", Title: "Doing task gamma", Status: boardDoing},
		{ID: "T-4", Title: "Todo task delta", Status: boardTodo},
		{ID: "T-5", Title: "Todo task epsilon", Status: boardTodo},
		{ID: "T-6", Title: "Todo task zeta", Status: boardTodo},
		{ID: "T-7", Title: "Done task eta", Status: boardDone},
	}
	a := &app{showBoard: true, board: boardState{loaded: true, doneExpanded: true, file: boardFile{Tasks: tasks}}}
	tt := ui.NewTester(a.view, 1400, 820)
	defer retireTester(tt)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	a.selectBoardTask("T-7")
	tt.Frame()
	tt.Frame()

	restored := []boardTask{
		{ID: "T-1", Title: "Review task alpha", Status: boardReview},
		{ID: "T-7", Title: "Done task eta", Status: boardReview},
		{ID: "T-2", Title: "Review task beta", Status: boardReview},
		{ID: "T-3", Title: "Doing task gamma", Status: boardDoing},
		{ID: "T-4", Title: "Todo task delta", Status: boardTodo},
		{ID: "T-5", Title: "Todo task epsilon", Status: boardTodo},
		{ID: "T-6", Title: "Todo task zeta", Status: boardTodo},
	}
	// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	a.applyBoardFile(boardFile{Tasks: restored})
	for i := 0; i < 4; i++ {
		tt.Frame()
	}

	a.closeBoardDrawer()
	for i := 0; i < 3; i++ {
		tt.Frame()
	}

	h1, ok1 := a.board.wallHeights["T-1"]
	h7, ok7 := a.board.wallHeights["T-7"]
	if !ok1 || !ok7 {
		t.Fatalf("expected measured heights for T-1 and T-7, got ok1=%v ok7=%v", ok1, ok7)
	}
	if max(h1.height-h7.height, h7.height-h1.height) > 0.5 {
		t.Fatalf("selected border changed card height: T-1=%.2f T-7=%.2f", h1.height, h7.height)
	}
	gotLens := []int{
		len(a.board.wall.lanes[0].cards),
		len(a.board.wall.lanes[1].cards),
		len(a.board.wall.lanes[2].cards),
	}
	wantLens := []int{3, 1, 3}
	if !slices.Equal(gotLens, wantLens) {
		t.Fatalf("swimlane counts after restoring selected done task = %v, want %v", gotLens, wantLens)
	}
}

func dragBoardElement(tt *ui.Tester, src, dst ui.Rect) {
	tt.Press(ui.Point{X: src.X + src.W/2, Y: src.Y + src.H/2}, 0)
	for k := 1; k <= 8; k++ {
		p := float32(k) / 8
		tt.MoveTo(ui.Point{X: src.X + src.W/2 + (dst.X-src.X)*p, Y: src.Y + src.H/2 + (dst.Y-src.Y)*p})
	}
	tt.Release(ui.Point{X: dst.X + dst.W/2, Y: dst.Y + dst.H*0.6})
	tt.Frame()
}

func TestBoardCrossLaneDropOntoCardSwitchesStatusUnderNonDefaultSortAndPinMismatch(t *testing.T) {
	for _, tc := range []struct {
		name      string
		sortMode  boardSortMode
		pinTarget bool
	}{
		{"non-default sort", boardSortPriority, false},
		{"unpinned onto pinned", boardSortDefault, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withTempBoardConfig(t)
			_, srcTask, err := boardAddTask("Source todo card", "", boardTodo, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, dstTask, err := boardAddTask("Target doing card", "", boardDoing, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.pinTarget {
				pin := true
				if _, _, err := boardUpdateTask(dstTask.ID, boardTaskPatch{Pinned: &pin}); err != nil {
					t.Fatal(err)
				}
			}
			bf, err := loadBoardFile()
			if err != nil {
				t.Fatal(err)
			}
			a := &app{
				showBoard: true,
				dispatch:  func(fn func()) { fn() },
				board:     boardState{loaded: true, sortMode: tc.sortMode, file: bf},
			}
			tt := ui.NewTester(a.view, 1280, 820)
			defer retireTester(tt)
			tt.Advance(time.Second)
			tt.Frame()

			src, ok1 := tt.Find("Source todo card")
			dst, ok2 := tt.Find("Target doing card")
			if !ok1 || !ok2 {
				t.Fatalf("missing cards: ok1=%v ok2=%v texts=%q", ok1, ok2, tt.Texts())
			}
			dragBoardElement(tt, src, dst)

			saved, err := loadBoardFile()
			if err != nil {
				t.Fatal(err)
			}
			idx := findBoardTaskIndex(saved.Tasks, srcTask.ID)
			if idx < 0 || saved.Tasks[idx].Status != boardDoing {
				t.Fatalf("cross-lane drop onto card did not switch status: %+v", saved.Tasks)
			}
		})
	}
}

func TestBoardDragPreservesArchiveOnSameLaneReorderAndFailedMove(t *testing.T) {
	t.Run("same-lane reorder keeps archived", func(t *testing.T) {
		withTempBoardConfig(t)
		_, archivedTodo, err := boardAddTask("Archived todo card", "", boardTodo, nil)
		if err != nil {
			t.Fatal(err)
		}
		archived := true
		if _, _, err := boardUpdateTask(archivedTodo.ID, boardTaskPatch{Archived: &archived}); err != nil {
			t.Fatal(err)
		}
		_, peerTodo, err := boardAddTask("Peer todo card", "", boardTodo, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = peerTodo
		bf, err := loadBoardFile()
		if err != nil {
			t.Fatal(err)
		}
		a := &app{
			showBoard: true,
			dispatch:  func(fn func()) { fn() },
			board:     boardState{loaded: true, showArchived: true, file: bf},
		}
		tt := ui.NewTester(a.view, 1280, 820)
		defer retireTester(tt)
		tt.Advance(time.Second)
		tt.Frame()

		src, ok1 := tt.Find("Archived todo card")
		dst, ok2 := tt.Find("Peer todo card")
		if !ok1 || !ok2 {
			t.Fatalf("missing cards: ok1=%v ok2=%v", ok1, ok2)
		}
		dragBoardElement(tt, src, dst)

		saved, err := loadBoardFile()
		if err != nil {
			t.Fatal(err)
		}
		idx := findBoardTaskIndex(saved.Tasks, archivedTodo.ID)
		if idx < 0 || saved.Tasks[idx].Status != boardTodo || !saved.Tasks[idx].Archived {
			t.Fatalf("same-lane reorder cleared archived: %+v", saved.Tasks[idx])
		}
	})

	t.Run("failed move onto deleted anchor keeps archived", func(t *testing.T) {
		withTempBoardConfig(t)
		_, doneTask, err := boardAddTask("Archived done row", "", boardDone, nil)
		if err != nil {
			t.Fatal(err)
		}
		archived := true
		if _, _, err := boardUpdateTask(doneTask.ID, boardTaskPatch{Archived: &archived}); err != nil {
			t.Fatal(err)
		}
		_, staleTarget, err := boardAddTask("Stale target card", "", boardTodo, nil)
		if err != nil {
			t.Fatal(err)
		}
		bf, err := loadBoardFile()
		if err != nil {
			t.Fatal(err)
		}
		// Another client deletes the target before the drop happens.
		if _, err := boardDeleteTask(staleTarget.ID); err != nil {
			t.Fatal(err)
		}
		a := &app{
			showBoard: true,
			dispatch:  func(fn func()) { fn() },
			board:     boardState{loaded: true, showArchived: true, doneExpanded: true, file: bf},
		}
		tt := ui.NewTester(a.view, 1280, 820)
		defer retireTester(tt)
		tt.Advance(time.Second)
		tt.Frame()

		src, ok1 := tt.Find("Archived done row")
		dst, ok2 := tt.Find("Stale target card")
		if !ok1 || !ok2 {
			t.Fatalf("missing row or stale target: ok1=%v ok2=%v", ok1, ok2)
		}
		dragBoardElement(tt, src, dst)

		saved, err := loadBoardFile()
		if err != nil {
			t.Fatal(err)
		}
		idx := findBoardTaskIndex(saved.Tasks, doneTask.ID)
		if idx < 0 || saved.Tasks[idx].Status != boardDone || !saved.Tasks[idx].Archived {
			t.Fatalf("failed move mutated archived done task: %+v", saved.Tasks[idx])
		}
	})
}

func TestBoardShelvesResizableAndSideBySide(t *testing.T) {
	tasks := []boardTask{
		{ID: "T-1", Title: "Active todo task", Status: boardTodo},
	}
	for i := 0; i < 8; i++ {
		tasks = append(tasks, boardTask{
			ID:     fmt.Sprintf("T-%d", 10+i),
			Title:  fmt.Sprintf("Hold task %d", i+1),
			Status: boardHold,
		})
	}
	for i := 0; i < 16; i++ {
		tasks = append(tasks, boardTask{
			ID:     fmt.Sprintf("T-%d", 30+i),
			Title:  fmt.Sprintf("Done task %d", i+1),
			Status: boardDone,
		})
	}

	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
		board:     boardState{loaded: true, file: boardFile{Tasks: tasks}},
	}
	tt := ui.NewTester(a.view, 1280, 960)
	defer retireTester(tt)
	tt.Frame()

	// Collapsed by default: both headers stay compact near the bottom of the window.
	holdBtnCollapsed, ok := tt.Find("挂起")
	if !ok {
		t.Fatal("missing hold toggle")
	}
	if holdBtnCollapsed.Y < 840 {
		t.Fatalf("collapsed shelves should stay compact at the bottom, got hold Y=%v", holdBtnCollapsed.Y)
	}

	// Expand done section: takes proportional default height (> old 280px cap on 960px window).
	if err := tt.Click("已完成"); err != nil {
		t.Fatalf("click done toggle: %v", err)
	}
	tt.Frame()
	if !a.board.doneExpanded {
		t.Fatal("expected doneExpanded to be true")
	}
	if a.board.shelvesPercent != boardShelvesDefaultPercent {
		t.Fatalf("expected default shelvesPercent=%v, got %v", boardShelvesDefaultPercent, a.board.shelvesPercent)
	}
	holdBtnExpanded, ok := tt.Find("挂起")
	if !ok {
		t.Fatal("missing hold toggle when done is expanded")
	}
	shelfHeight := 960 - holdBtnExpanded.Y
	if shelfHeight <= 300 {
		t.Fatalf("expanded shelf should have generous default height (>300), got %v (hold Y=%v)", shelfHeight, holdBtnExpanded.Y)
	}

	// Drag the vertical split divider upward to give the shelves even more room.
	dividerX := float32(640)
	dividerY := holdBtnExpanded.Y - 9
	tt.Press(ui.Point{X: dividerX, Y: dividerY}, 0)
	tt.MoveTo(ui.Point{X: dividerX, Y: dividerY - 140})
	tt.Release(ui.Point{X: dividerX, Y: dividerY - 140})
	tt.Frame()
	if a.board.shelvesPercent <= boardShelvesDefaultPercent {
		t.Fatalf("dragging divider upward should increase shelvesPercent, got %v (default %v)", a.board.shelvesPercent, boardShelvesDefaultPercent)
	}

	// Expand hold section as well: in wide layout both sections sit side by side.
	if err := tt.Click("挂起"); err != nil {
		t.Fatalf("click hold toggle: %v", err)
	}
	tt.Frame()
	if !a.board.holdExpanded || !a.board.doneExpanded {
		t.Fatalf("expected both expanded, hold=%v done=%v", a.board.holdExpanded, a.board.doneExpanded)
	}
	holdBtnBoth, ok1 := tt.Find("挂起")
	doneBtnBoth, ok2 := tt.Find("已完成")
	if !ok1 || !ok2 {
		t.Fatalf("missing toggles when both expanded: hold=%v done=%v", ok1, ok2)
	}
	if dy := holdBtnBoth.Y - doneBtnBoth.Y; dy < -4 || dy > 4 {
		t.Fatalf("expected hold and done side by side at same Y, got hold=%+v done=%+v", holdBtnBoth, doneBtnBoth)
	}
	if doneBtnBoth.X <= holdBtnBoth.X+300 {
		t.Fatalf("expected done column to the right of hold column, got hold.X=%v done.X=%v", holdBtnBoth.X, doneBtnBoth.X)
	}
}

func TestBoardShelvesResizableInNarrowWindowWithSidebar(t *testing.T) {
	tab := newTab(1, "/tmp/demo-app")
	defer tab.cancel()
	var tasks []boardTask
	for i := range 24 {
		tasks = append(tasks,
			boardTask{ID: fmt.Sprintf("T-%d", i+1), Title: fmt.Sprintf("Active task %02d", i+1), Status: boardTodo},
			boardTask{ID: fmt.Sprintf("T-%d", i+101), Title: fmt.Sprintf("Hold task %02d", i+1), Status: boardHold},
			boardTask{ID: fmt.Sprintf("T-%d", i+201), Title: fmt.Sprintf("Done task %02d", i+1), Status: boardDone},
		)
	}
	a := &app{
		showBoard: true,
		tabs:      []*repoTab{tab},
		repoSplit: 320,
		board:     boardState{loaded: true, file: boardFile{Tasks: tasks}},
	}
	tt := ui.NewTester(a.view, 1024, 760)
	defer retireTester(tt)
	tt.Frame()
	if !a.board.wall.stacked {
		t.Fatal("expected the sidebar to leave a narrow board")
	}

	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("%q is not visible: %+v", label, r)
		}
		return r
	}
	splitter := func() (ui.Rect, bool) {
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleSplitter && node.Bounds.W > node.Bounds.H {
				return node.Bounds, true
			}
		}
		return ui.Rect{}, false
	}

	if _, ok := splitter(); ok {
		t.Fatal("collapsed shelves should not have a horizontal divider")
	}
	click("已完成")
	tt.Advance(250 * time.Millisecond)
	div, ok := splitter()
	if !a.board.doneExpanded || !ok {
		t.Fatal("expanding done in a narrow board should show the horizontal divider")
	}
	if a.board.shelvesPercent != boardShelvesDefaultPercent {
		t.Fatalf("initial shelf share = %v, want %v", a.board.shelvesPercent, boardShelvesDefaultPercent)
	}
	if card, done := bounds("Active task 01"), bounds("已完成"); card.Y >= div.Y || done.Y <= div.Y {
		t.Fatalf("expected active cards above the divider and done below it: card=%+v divider=%+v done=%+v", card, div, done)
	}

	x, y := div.X+div.W/2, div.Y+div.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y - 100})
	tt.Release(ui.Point{X: x, Y: y - 100})
	tt.Frame()
	moved, ok := splitter()
	if !ok || moved.Y >= div.Y || a.board.shelvesPercent <= boardShelvesDefaultPercent {
		t.Fatalf("drag did not increase shelf height: before=%+v after=%+v share=%v", div, moved, a.board.shelvesPercent)
	}
	y = moved.Y + moved.H/2
	tt.PressButton(ui.Point{X: x, Y: y}, 0, 2)
	tt.ReleaseButton(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	reset, ok := splitter()
	if !ok || a.board.shelvesPercent != boardShelvesDefaultPercent || reset.Y != div.Y {
		t.Fatalf("double click did not restore the divider: initial=%+v reset=%+v share=%v", div, reset, a.board.shelvesPercent)
	}

	click("挂起")
	hold, done := bounds("挂起"), bounds("已完成")
	if !a.board.holdExpanded || !a.board.doneExpanded || hold.X != done.X || hold.Y >= done.Y {
		t.Fatalf("expected the expanded shelves to stack: hold=%+v done=%+v", hold, done)
	}
	firstHold, firstDone := bounds("Hold task 01"), bounds("Done task 01")
	tt.Scroll(ui.Point{X: firstHold.X + 4, Y: firstHold.Y + 4}, 0, 90)
	tt.Frame()
	if got := bounds("Hold task 04"); got.Y >= done.Y {
		t.Fatalf("hold task should scroll within its shelf: row=%+v done=%+v", got, done)
	}
	if bounds("挂起") != hold || bounds("已完成") != done || bounds("Done task 01") != firstDone {
		t.Fatal("scrolling hold should keep both headers and the done list in place")
	}
	click("挂起")
	click("已完成")
	if _, ok := splitter(); ok {
		t.Fatal("closing both shelves should remove the horizontal divider")
	}
}
