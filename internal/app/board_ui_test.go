package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

func TestBoardUIWorkflowAndDrawer(t *testing.T) {
	withTempBoardConfig(t)
	updates := make(chan func(), 64)
	tab := newTab(1, "/tmp/demo-repo")
	tab.loaded, tab.branch = true, "main"
	tab.commits = []commit{{hash: hashN(1), author: "Ada", subject: "Initial commit", when: 1700000000}}
	tab.graph.add(&tab.commits[0])

	a := &app{
		tabs:     []*repoTab{tab},
		dispatch: func(fn func()) { updates <- fn },
	}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	defer tab.cancel()

	tt.Frame()
	drainUpdates(updates)

	if err := tt.Click("看板"); err != nil {
		t.Fatalf("click board nav: %v", err)
	}
	tt.Frame()
	if !a.showBoard || !tt.HasText("待办") || !tt.HasText("进行中") || !tt.HasText("待审阅") || !tt.HasText("已完成") {
		t.Fatalf("board columns missing, showBoard=%v texts=%q", a.showBoard, tt.Texts())
	}

	// Create task via modal
	if err := tt.Click("新建任务"); err != nil {
		t.Fatalf("click new task: %v", err)
	}
	tt.Frame()
	if !a.board.showNewModal || !tt.HasText("新建看板任务") {
		t.Fatalf("new task modal did not open: %q", tt.Texts())
	}
	if len(a.board.newRepos) != 0 {
		t.Fatalf("new task modal should not preselect repos by default, got %v", a.board.newRepos)
	}
	a.board.newTitle = "完善看板交互"
	a.board.newDesc = "支持备注与多提交绑定"
	tt.Frame()
	if err := tt.Click("创建"); err != nil {
		t.Fatalf("click create: %v", err)
	}
	tt.Frame()
	if a.board.showNewModal || a.board.selectedID != "" {
		t.Fatalf("task creation should close modal without opening drawer: modal=%v sel=%q", a.board.showNewModal, a.board.selectedID)
	}
	if !tt.HasText("完善看板交互") {
		t.Fatalf("created task card missing: %q", tt.Texts())
	}
	if tt.HasText("任务描述") {
		t.Fatalf("drawer should not open by default after creating task: %q", tt.Texts())
	}

	// Open drawer by clicking the created task card
	if err := tt.Click("完善看板交互"); err != nil {
		t.Fatalf("click created task: %v", err)
	}
	tt.Frame()
	if a.board.selectedID != "T-1" {
		t.Fatalf("expected task selected after click, got sel=%q", a.board.selectedID)
	}
	if !tt.HasText("任务描述") || !tt.HasText("备注") {
		t.Fatalf("drawer should be open: %q", tt.Texts())
	}

	// Add note in drawer
	a.board.noteDraft = "开始验证抽屉备注"
	tt.Frame()
	if err := tt.Click("添加备注"); err != nil {
		t.Fatalf("click add note: %v", err)
	}
	tt.Frame()
	if !tt.HasText("开始验证抽屉备注") {
		t.Fatalf("note should appear in drawer: %q", tt.Texts())
	}

	// Quick toggle done from card check button
	if err := tt.Click("标记为已完成"); err != nil {
		t.Fatalf("click check done: %v", err)
	}
	tt.Frame()
	bf, err := loadBoardFile()
	if err != nil || len(bf.Tasks) != 1 || bf.Tasks[0].Status != boardDone {
		t.Fatalf("expected task done, got %+v err=%v", bf.Tasks, err)
	}
}

func TestCommitRowMenuLinksCommitToBoardTask(t *testing.T) {
	withTempBoardConfig(t)
	tab := graphTabForWrite()
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	defer tab.cancel()

	tt.Frame()
	if err := tt.RightClick("画出提交图谱"); err != nil {
		t.Fatalf("right click commit: %v", err)
	}
	if err := tt.ChooseMenuItem("关联到看板任务", "新建任务并关联…"); err != nil {
		t.Fatalf("choose create and link: %v", err)
	}
	tt.Frame()

	bf, err := loadBoardFile()
	if err != nil || len(bf.Tasks) != 1 {
		t.Fatalf("expected 1 board task, got %+v err=%v", bf.Tasks, err)
	}
	if bf.Tasks[0].Title != "画出提交图谱" || len(bf.Tasks[0].Commits) != 1 {
		t.Fatalf("unexpected linked task: %+v", bf.Tasks[0])
	}
}

func TestEnglishBoardUIHasNoChineseApplicationText(t *testing.T) {
	withTempBoardConfig(t)
	old := englishUI.Load()
	englishUI.Store(true)
	t.Cleanup(func() { englishUI.Store(old) })

	_, created, err := boardAddTaskWithOptions(boardAddTaskOptions{
		Title:       "English Task",
		Description: "English description",
		Status:      boardDoing,
		Priority:    boardPriorityUrgentImportant,
		DueDate:     time.Now().Format("2006-01-02"),
		Repos:       []string{"/tmp/example"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = boardLinkCommit(created.ID, boardCommitLink{
		Repo:    "/tmp/example",
		Hash:    "1111111111111111111111111111111111111111",
		Subject: "Commit subject",
		Agent:   "Codex",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(created.ID, "Progress note", "human", ""); err != nil {
		t.Fatal(err)
	}

	updates := make(chan func(), 64)
	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { updates <- fn },
	}
	a.ensureBoardLoaded()
	a.selectBoardTask(created.ID)

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()
	drainUpdates(updates)
	assertEnglishUITexts(t, tt)
	if !tt.HasText("In Progress") || !tt.HasText("Notes") {
		t.Fatalf("expected English board UI labels: %q", tt.Texts())
	}
}

func TestBoardUnifiedChromeDrawerAndPreviews(t *testing.T) {
	withTempBoardConfig(t)
	updates := make(chan func(), 64)
	tab := newTab(1, "/tmp/xylring")
	tab.loaded, tab.branch = true, "main"
	tab.commits = []commit{{hash: hashN(1), author: "Ada", subject: "Initial commit", when: 1700000000}}
	tab.graph.add(&tab.commits[0])

	_, t1, err := boardAddTask("重构看板顶部导航与卡片层级", "合并顶栏并减少胶囊边框", boardDoing, []string{"/tmp/xylring"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = boardLinkCommit(t1.ID, boardCommitLink{
		Repo:    "/tmp/xylring",
		Hash:    "1111111111111111111111111111111111111111",
		Subject: "feat(board): unify top chrome toolbar",
		Agent:   "Antigravity",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(t1.ID, "已完成初版骨架，待检查暗色模式对比度。", "Antigravity", "Gemini 4"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTask("补充空搜索筛选提示", "", boardTodo, []string{"/tmp/other-repo"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTask("合并提交跳转定位", "", boardReview, []string{"/tmp/xylring"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTask("清理旧的文案翻译键", "", boardDone, []string{"/tmp/xylring"}); err != nil {
		t.Fatal(err)
	}

	for _, dark := range []bool{false, true} {
		a := &app{
			tabs:      []*repoTab{tab},
			showBoard: true,
			dispatch:  func(fn func()) { updates <- fn },
			board: boardState{
				commitValid: map[string]bool{
					boardCommitCacheKey("/tmp/xylring", "1111111111111111111111111111111111111111"): true,
				},
			},
		}
		a.ensureBoardLoaded()
		a.selectBoardTask(t1.ID)

		tt := ui.NewTester(a.view, 1280, 820)
		tt.SetTitleBar(ui.TitleBar{Height: 28, Left: 72, Right: 10})
		tt.SetDark(dark)
		tt.Frame()
		drainUpdates(updates)
		tt.Frame()

		// Verify top chrome toolbar controls do not overlap the sidebar
		newBtn, ok := tt.AccessByRole(ui.RoleButton, "新建任务")
		if !ok {
			t.Fatalf("missing primary button in chrome: %q", tt.Texts())
		}
		if newBtn.Bounds.Y+newBtn.Bounds.H > 46 {
			t.Fatalf("new task button should be inside top chrome bar, bounds=%+v", newBtn.Bounds)
		}
		filterBtn, ok := tt.Find("全部项目")
		if !ok || filterBtn.X < defaultSidebarWidth {
			t.Fatalf("repo filter should clear sidebar: ok=%v bounds=%+v", ok, filterBtn)
		}

		mode := "light"
		if dark {
			mode = "dark"
		}
		saveLobePreview(t, tt, "board-"+mode)

		if !dark {
			// Test segmented status control in drawer updates task status
			segItem, ok := tt.AccessByRole(ui.RoleRadio, "待审阅")
			if !ok {
				t.Fatalf("missing status radio segment: %q", tt.Texts())
			}
			tt.ClickAt(ui.Point{X: segItem.Bounds.X + segItem.Bounds.W/2, Y: segItem.Bounds.Y + segItem.Bounds.H/2})
			tt.Frame()
			bf, err := loadBoardFile()
			if err != nil {
				t.Fatal(err)
			}
			if idx := findBoardTaskIndex(bf.Tasks, t1.ID); idx < 0 || bf.Tasks[idx].Status != boardReview {
				t.Fatalf("expected %s status to be review, got %+v", t1.ID, bf.Tasks)
			}

			// Test Escape closes drawer
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.board.selectedID != "" {
				t.Fatalf("expected Escape to close drawer, selectedID=%q", a.board.selectedID)
			}
			saveLobePreview(t, tt, "board-overview-light")

			// Verify all 4 columns are visible side-by-side at 1280px when drawer is closed
			doneHeader, ok := tt.Find("已完成")
			if !ok || doneHeader.X+doneHeader.W > 1280 {
				t.Fatalf("expected done column fully inside 1280px window, ok=%v bounds=%+v", ok, doneHeader)
			}

			// Test filter empty banner + clear filter with drawer closed
			a.board.search = "nonexistent-query-xyz"
			tt.Frame()
			if !tt.HasText("没有匹配的任务") {
				t.Fatalf("expected filter empty banner: %q", tt.Texts())
			}
			if err := tt.Click("清除筛选"); err != nil {
				t.Fatalf("click clear filter: %v", err)
			}
			tt.Frame()
			if a.board.search != "" {
				t.Fatalf("expected search cleared, got %q", a.board.search)
			}
		}
		retireTester(tt)
	}
	tab.cancel()
}

func TestBoardContextWallFocusTabsAndPinnedOrdering(t *testing.T) {
	withTempBoardConfig(t)
	_, tTodo, err := boardAddTask("普通待办任务", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, tDoing, err := boardAddTask("正在进行的任务", "", boardDoing, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, tReview, err := boardAddTask("等待审阅的任务", "", boardReview, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, tPinned, err := boardAddTask("置顶聚焦任务", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	pin := true
	if _, _, err := boardUpdateTask(tPinned.ID, boardTaskPatch{Pinned: &pin}); err != nil {
		t.Fatal(err)
	}
	_ = tTodo

	// Verify attention-weight ordering: Pinned > Review > Doing > Todo
	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()

	var wall []boardTask
	cols, _ := a.boardFilteredByStatus()
	for _, st := range []boardStatus{boardReview, boardDoing, boardTodo} {
		wall = append(wall, cols[boardStatusIndex(st)]...)
	}
	sortBoardWallTasksByMode(wall, boardSortDefault)
	gotOrder := make([]string, len(wall))
	for i, task := range wall {
		gotOrder[i] = task.ID
	}
	wantOrder := []string{tPinned.ID, tReview.ID, tDoing.ID, tTodo.ID}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("unexpected wall attention order: got %v want %v", gotOrder, wantOrder)
	}

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// All active tasks visible in their respective swimlanes (待办 -> 进行中 -> 待审阅)
	for _, title := range []string{"置顶聚焦任务", "等待审阅的任务", "正在进行的任务", "普通待办任务"} {
		if !tt.HasText(title) {
			t.Fatalf("expected %q visible in swimlanes: %q", title, tt.Texts())
		}
	}

	todoHdr, okTodo := tt.Find("待办")
	doingHdr, okDoing := tt.Find("进行中")
	reviewHdr, okReview := tt.Find("待审阅")
	if !okTodo || !okDoing || !okReview {
		t.Fatalf("missing lane headers: todo=%v doing=%v review=%v texts=%q", okTodo, okDoing, okReview, tt.Texts())
	}
	if !(todoHdr.X < doingHdr.X && doingHdr.X < reviewHdr.X) {
		t.Fatalf("expected lanes left-to-right 待办 -> 进行中 -> 待审阅, got todo=%.1f doing=%.1f review=%.1f", todoHdr.X, doingHdr.X, reviewHdr.X)
	}
	pinnedBounds, okP := tt.Find("置顶聚焦任务")
	todoBounds, okT := tt.Find("普通待办任务")
	if !okP || !okT || pinnedBounds.Y >= todoBounds.Y {
		t.Fatalf("expected pinned task above regular task in 待办 lane: pinned=%+v todo=%+v", pinnedBounds, todoBounds)
	}

	// Verify 挂起 shelf stays collapsed by default and expands on click
	if _, _, err := boardAddTask("暂缓处理事项", "", boardHold, nil); err != nil {
		t.Fatal(err)
	}
	a.board.loaded = false
	a.ensureBoardLoaded()
	tt.Frame()
	if tt.HasText("暂缓处理事项") {
		t.Fatalf("expected hold task collapsed by default: %q", tt.Texts())
	}
	if err := tt.Click("挂起"); err != nil {
		t.Fatalf("click hold shelf toggle: %v", err)
	}
	tt.Frame()
	if !tt.HasText("暂缓处理事项") {
		t.Fatalf("expected hold task visible after expanding shelf: %q", tt.Texts())
	}
}

func TestBoardContextWallCardChecklistCommitAndCopyContext(t *testing.T) {
	withTempBoardConfig(t)
	repo := filepath.Join(t.TempDir(), "missing")
	_, created, err := boardAddTask(
		"卡片直接交互验证",
		"- [ ] 补齐检查项测试\n- [x] 完成数据模型",
		boardDoing,
		[]string{repo},
	)
	if err != nil {
		t.Fatal(err)
	}
	commitHash := "abcdef1234567890abcdef1234567890abcdef12"
	if _, _, err := boardLinkCommit(created.ID, boardCommitLink{
		Repo:    repo,
		Hash:    commitHash,
		Subject: "feat: context wall card",
		Agent:   "Codex",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(created.ID, "断点：待验证内联勾选", "Codex", "GPT-5"); err != nil {
		t.Fatal(err)
	}

	updates := make(chan func(), 16)
	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { updates <- fn },
	}
	a.ensureBoardLoaded()

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// 1. Toggle checklist item directly on card without opening drawer
	if err := tt.Click("补齐检查项测试"); err != nil {
		t.Fatalf("click checklist item on card: %v", err)
	}
	tt.Frame()
	if a.board.selectedID != "" {
		t.Fatalf("toggling checklist item should not open drawer, selectedID=%q", a.board.selectedID)
	}
	bf, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	items := parseBoardChecklist(bf.Tasks[0].Description)
	if len(items) != 2 || !items[0].Checked {
		t.Fatalf("expected first checklist item checked after click, got %+v (desc=%q)", items, bf.Tasks[0].Description)
	}

	// 2. Copy Agent Context action on card copies formatted context without opening drawer
	if err := tt.Click("复制 Agent 上下文"); err != nil {
		t.Fatalf("click copy agent context: %v", err)
	}
	tt.Frame()
	if a.board.selectedID != "" {
		t.Fatalf("copying agent context should not open drawer, selectedID=%q", a.board.selectedID)
	}
	clip := tt.Clipboard()
	if clip == "" || !slices.Contains([]string{created.ID}, created.ID) || !hasSubstr(clip, created.ID) || !hasSubstr(clip, "abcdef1") || !hasSubstr(clip, "断点：待验证内联勾选") {
		t.Fatalf("unexpected copied agent context: %q", clip)
	}

	// 3. Pin action on card toggles Pinned without opening drawer
	if err := tt.Click("置顶聚焦"); err != nil {
		t.Fatalf("click pin on card: %v", err)
	}
	tt.Frame()
	if a.board.selectedID != "" {
		t.Fatalf("pinning card should not open drawer, selectedID=%q", a.board.selectedID)
	}
	bf, err = loadBoardFile()
	if err != nil || !bf.Tasks[0].Pinned {
		t.Fatalf("expected task pinned after click, got %+v err=%v", bf.Tasks, err)
	}

	// 4. Embedded recent commit chip click triggers openBoardCommit without opening drawer
	if err := tt.Click("abcdef1 feat: context wall card"); err != nil {
		t.Fatalf("click embedded commit chip: %v", err)
	}
	waitUpdates(t, updates, func() bool { return a.bannerPath == repo })
	tt.Frame()
	if a.board.selectedID != "" {
		t.Fatalf("clicking embedded commit should not open drawer, selectedID=%q", a.board.selectedID)
	}
}

func hasSubstr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestBoardContextWallDoneSectionCollapsedAndExpandable(t *testing.T) {
	withTempBoardConfig(t)
	if _, _, err := boardAddTask("活跃进行中任务", "", boardDoing, nil); err != nil {
		t.Fatal(err)
	}
	_, doneTask, err := boardAddTask("已完成低权重任务", "", boardDone, nil)
	if err != nil {
		t.Fatal(err)
	}

	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// Collapsed by default: done task title is hidden
	if a.board.doneExpanded {
		t.Fatal("done section should be collapsed by default")
	}
	if tt.HasText("已完成低权重任务") {
		t.Fatalf("done task should not be visible while collapsed: %q", tt.Texts())
	}

	// Expand done section
	if err := tt.Click("已完成"); err != nil {
		t.Fatalf("click done section toggle: %v", err)
	}
	tt.Frame()
	if !a.board.doneExpanded || !tt.HasText("已完成低权重任务") || !tt.HasText("归档已完成任务") {
		t.Fatalf("done section should expand and show done task & archive action: expanded=%v texts=%q", a.board.doneExpanded, tt.Texts())
	}

	// Quick restore button moves done task back to todo without opening drawer
	if err := tt.Click("移回待办"); err != nil {
		t.Fatalf("click restore done task: %v", err)
	}
	tt.Frame()
	if a.board.selectedID != "" {
		t.Fatalf("restoring done task should not open drawer, selectedID=%q", a.board.selectedID)
	}
	bf, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	idx := findBoardTaskIndex(bf.Tasks, doneTask.ID)
	if idx < 0 || bf.Tasks[idx].Status != boardTodo {
		t.Fatalf("expected %s restored to todo, got %+v", doneTask.ID, bf.Tasks)
	}
}

func TestBoardBackgroundDraftWritesKeepSubmissionOrder(t *testing.T) {
	withTempBoardConfig(t)
	bf, task, err := boardAddTask("original", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	updates := make(chan func(), 4)
	a := &app{win: &mygo.Window{}, dispatch: func(fn func()) { updates <- fn }}
	// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	a.applyBoardFile(bf)
	a.selectBoardTask(task.ID)

	a.board.titleDraft = "first draft"
	a.commitBoardDrafts()
	a.board.titleDraft = "original"
	a.board.descDraft = "latest description"
	a.commitBoardDrafts()
	if a.board.jobs != 2 {
		t.Fatal("both edits should be queued without waiting for disk")
	}
	waitUpdates(t, updates, func() bool { return a.board.jobs == 0 })
	stored, err := loadBoardFile()
	if err != nil || len(stored.Tasks) != 1 || stored.Tasks[0].Title != "original" || stored.Tasks[0].Description != "latest description" {
		t.Fatalf("stored task after queued edits: %+v, %v", stored.Tasks, err)
	}
}

func TestBoardExternalSyncKeepsUnsavedDrafts(t *testing.T) {
	withTempBoardConfig(t)
	a := &app{showBoard: true, dispatch: func(func()) {}}
	a.ensureBoardLoaded()
	bf, created, err := boardAddTask("外部同步测试", "原始描述", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	a.applyBoardFile(bf)
	a.selectBoardTask(created.ID)

	a.board.titleDraft = "正在输入的标题"
	a.board.descDraft = "正在输入的描述"

	// Another process (CLI or a second window) rewrites the file underneath us.
	external, _, err := boardAddNote(created.ID, "另一个进程的备注", "Antigravity", "Gemini")
	if err != nil {
		t.Fatal(err)
	}
	// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	a.applyBoardFile(external)

	if a.board.titleDraft != "正在输入的标题" || a.board.descDraft != "正在输入的描述" {
		t.Fatalf("external sync dropped unsaved drafts: title=%q desc=%q", a.board.titleDraft, a.board.descDraft)
	}

	a.commitBoardDrafts()
	stored, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	idx := findBoardTaskIndex(stored.Tasks, created.ID)
	if idx < 0 || stored.Tasks[idx].Title != "正在输入的标题" || stored.Tasks[idx].Description != "正在输入的描述" {
		t.Fatalf("typed drafts were not saved: %+v", stored.Tasks)
	}
}

func TestBoardNoteDraftIsKeptPerTask(t *testing.T) {
	withTempBoardConfig(t)
	a := &app{showBoard: true, dispatch: func(func()) {}}
	a.ensureBoardLoaded()
	_, first, err := boardAddTask("第一个任务", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	bf, second, err := boardAddTask("第二个任务", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	a.applyBoardFile(bf)

	a.selectBoardTask(first.ID)
	a.board.noteDraft = "第一个任务的备注草稿"
	a.closeBoardDrawer()
	a.selectBoardTask(first.ID)
	if a.board.noteDraft != "第一个任务的备注草稿" {
		t.Fatalf("closing the drawer dropped the note draft: %q", a.board.noteDraft)
	}

	a.selectBoardTask(second.ID)
	if a.board.noteDraft != "" {
		t.Fatalf("another task should start with an empty note, got %q", a.board.noteDraft)
	}
	a.board.noteDraft = "第二个任务的备注草稿"
	a.selectBoardTask(first.ID)
	if a.board.noteDraft != "第一个任务的备注草稿" {
		t.Fatalf("note draft not restored per task: %q", a.board.noteDraft)
	}
	a.selectBoardTask(second.ID)
	if a.board.noteDraft != "第二个任务的备注草稿" {
		t.Fatalf("note draft not restored per task: %q", a.board.noteDraft)
	}
}

func TestBoardEmptyTitleDraftReverts(t *testing.T) {
	withTempBoardConfig(t)
	a := &app{showBoard: true, dispatch: func(func()) {}}
	a.ensureBoardLoaded()
	bf, created, err := boardAddTask("标题不能清空", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	a.applyBoardFile(bf)
	a.selectBoardTask(created.ID)

	a.board.titleDraft = "   "
	a.commitBoardDrafts()
	if a.board.titleDraft != "标题不能清空" {
		t.Fatalf("cleared title should fall back to the stored one, got %q", a.board.titleDraft)
	}
	if a.banner != tr("任务标题不能为空") {
		t.Fatalf("expected a banner about the empty title, got %q", a.banner)
	}
}

func TestBoardDeleteAsksBeforeRemoving(t *testing.T) {
	withTempBoardConfig(t)
	a := &app{showBoard: true, dispatch: func(func()) {}}
	a.ensureBoardLoaded()
	_, created, err := boardAddTask("等待确认删除", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.board.loaded = false
	a.ensureBoardLoaded()
	a.selectBoardTask(created.ID)

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	if err := tt.Click("任务操作"); err != nil {
		t.Fatalf("click drawer actions: %v", err)
	}
	if err := tt.ChooseMenuItem("删除任务"); err != nil {
		t.Fatalf("click delete: %v", err)
	}
	tt.Frame()
	if a.board.deleteTaskID != created.ID {
		t.Fatalf("expected a confirmation step, deleteTaskID=%q", a.board.deleteTaskID)
	}
	if bf, err := loadBoardFile(); err != nil || findBoardTaskIndex(bf.Tasks, created.ID) < 0 {
		t.Fatalf("task must survive until confirmed: %+v err=%v", bf.Tasks, err)
	}
	cancelBtn, ok1 := tt.AccessByRole(ui.RoleButton, "取消")
	confirmBtn, ok2 := tt.AccessByRole(ui.RoleButton, "确认删除")
	if !ok1 || !ok2 {
		t.Fatalf("missing delete modal buttons: ok1=%v ok2=%v", ok1, ok2)
	}
	if abs := func(v float32) float32 {
		if v < 0 {
			return -v
		}
		return v
	}; abs(cancelBtn.Bounds.Y-confirmBtn.Bounds.Y) > 0.5 || abs(cancelBtn.Bounds.H-confirmBtn.Bounds.H) > 0.5 {
		t.Fatalf("delete modal buttons misaligned: cancel=%+v confirm=%+v", cancelBtn.Bounds, confirmBtn.Bounds)
	}
	saveLobePreview(t, tt, "board-delete-confirm")

	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click cancel: %v", err)
	}
	tt.Frame()
	if a.board.deleteTaskID != "" {
		t.Fatalf("cancel should close the confirmation, deleteTaskID=%q", a.board.deleteTaskID)
	}
	if bf, err := loadBoardFile(); err != nil || findBoardTaskIndex(bf.Tasks, created.ID) < 0 {
		t.Fatalf("cancel must keep the task: %+v err=%v", bf.Tasks, err)
	}

	if err := tt.Click("任务操作"); err != nil {
		t.Fatalf("click drawer actions again: %v", err)
	}
	if err := tt.ChooseMenuItem("删除任务"); err != nil {
		t.Fatalf("click delete again: %v", err)
	}
	tt.Frame()
	if err := tt.Click("确认删除"); err != nil {
		t.Fatalf("click confirm: %v", err)
	}
	tt.Frame()
	bf, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if findBoardTaskIndex(bf.Tasks, created.ID) >= 0 {
		t.Fatalf("task should be deleted after confirming: %+v", bf.Tasks)
	}
	if a.board.selectedID != "" || a.board.deleteTaskID != "" {
		t.Fatalf("delete should close drawer and dialog: sel=%q del=%q", a.board.selectedID, a.board.deleteTaskID)
	}
}

func TestLinkBoardCommitModal(t *testing.T) {
	withTempBoardConfig(t)
	updates := make(chan func(), 64)
	repo1 := "/Users/example/Documents/company/SRC代码/zasrc-bapi-front"
	repo2 := "/Users/example/Documents/company/xylring"
	tab1 := newTab(1, repo1)
	tab1.loaded, tab1.branch = true, "master"
	tab1.commits = []commit{
		{hash: hashN(1), author: "Ada", subject: "feat: [TASK-FE-14169] (release) 增加版本更新提示与静态资源缓存策略", when: 1700005000},
		{hash: hashN(2), author: "Ada", subject: "feat: [TASK-FE-13784] (sla) 默认修复期限按工作日计算", when: 1700004000},
		{hash: hashN(3), author: "Bob", subject: "chore: [TASK-FE-13784] (repo) 忽略 .ai-tracks 目录", when: 1700003000},
		{hash: hashN(4), author: "Bob", subject: "fix: [TASK-FE-13784] (detail) 避免动作面板请求竞态覆盖", when: 1700002000},
		{hash: hashN(5), author: "Ada", subject: "feat: [TASK-FE-13784] (detail) 统一详情视角并支持只读视角", when: 1700001000},
		{hash: hashN(6), author: "CI", subject: "Merge branch 'ZA-PR-1021130_13784' into 'master' from ship", when: 1700000000},
	}
	tab2 := newTab(2, repo2)
	tab2.loaded, tab2.branch = true, "main"
	tab2.commits = []commit{
		{hash: hashN(7), author: "Ada", subject: "fix(board): polish link commit modal layout", when: 1700006000},
	}
	defer tab1.cancel()
	defer tab2.cancel()

	_, created, err := boardAddTask("优化关联提交对话框", "", boardDoing, []string{repo1, repo2})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = boardLinkCommit(created.ID, boardCommitLink{
		Repo:    normalizeBoardRepo(repo1),
		Hash:    hashHex(hashN(3)),
		Subject: tab1.commits[2].subject,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, dark := range []bool{false, true} {
		a := &app{
			tabs:      []*repoTab{tab1, tab2},
			showBoard: true,
			dispatch:  func(fn func()) { updates <- fn },
		}
		a.ensureBoardLoaded()
		a.selectBoardTask(created.ID)
		a.openLinkCommitModal()

		tt := ui.NewTester(a.view, 900, 720)
		tt.SetDark(dark)
		tt.Frame()
		drainUpdates(updates)
		tt.Frame()

		dialog, ok := tt.AccessByRole(ui.RoleDialog, "关联提交到任务")
		if !ok {
			retireTester(tt)
			t.Fatalf("missing link commit dialog: %q", tt.Texts())
		}
		if dialog.Bounds.X < 0 || dialog.Bounds.Y < 0 || dialog.Bounds.X+dialog.Bounds.W > 900 || dialog.Bounds.Y+dialog.Bounds.H > 720 {
			retireTester(tt)
			t.Fatalf("dialog clipped: %+v", dialog.Bounds)
		}

		// Pick a recent commit and verify selection + clear + submit button enablement
		pickLabel := hashHex(hashN(1))[:7] + " " + tab1.commits[0].subject
		if err := tt.Click(pickLabel); err != nil {
			retireTester(tt)
			t.Fatalf("click recent commit: %v", err)
		}
		tt.Frame()
		if a.board.linkRef != hashHex(hashN(1)) {
			retireTester(tt)
			t.Fatalf("expected linkRef=%s, got %q", hashHex(hashN(1)), a.board.linkRef)
		}
		submitBtn, ok := tt.AccessByRole(ui.RoleButton, "关联")
		if !ok || submitBtn.Disabled {
			retireTester(tt)
			t.Fatalf("expected submit button enabled after picking commit: ok=%v disabled=%v", ok, submitBtn.Disabled)
		}

		mode := "light"
		if dark {
			mode = "dark"
		}
		saveLobePreview(t, tt, "board-link-commit-"+mode)

		if !dark {
			if err := tt.Click("清空"); err != nil {
				retireTester(tt)
				t.Fatalf("click clear ref: %v", err)
			}
			tt.Frame()
			if a.board.linkRef != "" {
				retireTester(tt)
				t.Fatalf("expected linkRef cleared, got %q", a.board.linkRef)
			}
		}
		retireTester(tt)
	}
}

func TestBoardNoteEditDeleteAndReorder(t *testing.T) {
	withTempBoardConfig(t)
	_, created, err := boardAddTask("备注交互测试", "", boardDoing, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(created.ID, "第一条备注", "human", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(created.ID, "第二条备注", "human", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(created.ID, "第三条备注", "human", ""); err != nil {
		t.Fatal(err)
	}
	oldCreatedAt := time.Now().UTC().Add(-2 * time.Hour)
	if _, err := mutateBoardFile(func(f *boardFile) error {
		for j := range f.Tasks[0].Notes {
			f.Tasks[0].Notes[j].CreatedAt = oldCreatedAt
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	oldTimeLabel := oldCreatedAt.Local().Format("01-02 15:04")

	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()
	a.selectBoardTask(created.ID)

	tt := ui.NewTester(a.view, 1280, 900)
	defer retireTester(tt)
	tt.Frame()

	// Drag first note down over the third note (near bottom edge) to reorder.
	// Note: the latest note also appears on the card front on the left, so derive
	// the third note's position inside the drawer from the first two drawer notes.
	firstNote, ok1 := tt.Find("第一条备注")
	secondNote, ok2 := tt.Find("第二条备注")
	if !ok1 || !ok2 {
		t.Fatalf("missing notes: %q", tt.Texts())
	}
	stepY := secondNote.Y - firstNote.Y
	// Drag from the note header row (above the selectable Markdown body).
	fromX, fromY := firstNote.X+firstNote.W/2, firstNote.Y-14
	toX, toY := firstNote.X+firstNote.W/2, secondNote.Y+stepY+firstNote.H+2
	tt.Press(ui.Point{X: fromX, Y: fromY}, 0)
	for k := 1; k <= 4; k++ {
		f := float32(k) / 4
		tt.MoveTo(ui.Point{X: fromX + (toX-fromX)*f, Y: fromY + (toY-fromY)*f})
	}
	saveLobePreview(t, tt, "board-notes-dragging")
	tt.Release(ui.Point{X: toX, Y: toY})
	tt.Frame()
	// The note cards tween to their new places: let them settle before
	// reading their boxes for the next drag.
	tt.Advance(300 * time.Millisecond)

	bf, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if len(bf.Tasks[0].Notes) != 3 ||
		bf.Tasks[0].Notes[0].Text != "第二条备注" ||
		bf.Tasks[0].Notes[1].Text != "第三条备注" ||
		bf.Tasks[0].Notes[2].Text != "第一条备注" {
		t.Fatalf("expected notes reordered downward after drag, got %+v", bf.Tasks[0].Notes)
	}

	// Drag last note ("第一条备注") back up onto the first note ("第二条备注")
	topNote, okTop := tt.Find("第二条备注")
	midNote, okMid := tt.Find("第三条备注")
	if !okTop || !okMid {
		t.Fatalf("missing reordered notes: %q", tt.Texts())
	}
	stepY = midNote.Y - topNote.Y
	fromX, fromY = topNote.X+topNote.W/2, midNote.Y+stepY-14
	toX, toY = topNote.X+topNote.W/2, topNote.Y-14
	tt.Press(ui.Point{X: fromX, Y: fromY}, 0)
	for k := 1; k <= 4; k++ {
		f := float32(k) / 4
		tt.MoveTo(ui.Point{X: fromX + (toX-fromX)*f, Y: fromY + (toY-fromY)*f})
	}
	tt.Release(ui.Point{X: toX, Y: toY})
	tt.Frame()
	tt.Advance(300 * time.Millisecond)

	bf, err = loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if bf.Tasks[0].Notes[0].Text != "第一条备注" || bf.Tasks[0].Notes[1].Text != "第二条备注" {
		t.Fatalf("expected notes reordered upward after drag, got %+v", bf.Tasks[0].Notes)
	}

	// Edit the first note ("第一条备注")
	if err := tt.Click("编辑备注"); err != nil {
		t.Fatalf("click edit note: %v", err)
	}
	tt.Frame()
	if a.board.editingNoteID == "" {
		t.Fatalf("expected editingNoteID to be set")
	}
	saveLobePreview(t, tt, "board-notes-edit")

	a.board.editingNoteText = "第一条备注（已编辑）"
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("click save note: %v", err)
	}
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	if a.board.editingNoteID != "" {
		t.Fatalf("expected editingNoteID cleared after save, got %q", a.board.editingNoteID)
	}
	bf, err = loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if bf.Tasks[0].Notes[0].Text != "第一条备注（已编辑）" {
		t.Fatalf("expected edited note persisted, got %+v", bf.Tasks[0].Notes)
	}
	editedTimeLabel := bf.Tasks[0].Notes[0].DisplayTime().Local().Format("01-02 15:04")
	if editedTimeLabel == oldTimeLabel {
		t.Fatalf("expected edited note time %q to differ from old time %q", editedTimeLabel, oldTimeLabel)
	}
	if !tt.HasText(editedTimeLabel) {
		t.Fatalf("expected updated note timestamp %q in UI: %q", editedTimeLabel, tt.Texts())
	}

	// Delete the first note: deletes immediately without a confirmation modal and offers Undo.
	if err := tt.Click("删除备注"); err != nil {
		t.Fatalf("click delete note: %v", err)
	}
	tt.Frame()
	if a.board.deleteNoteTaskID != "" || a.board.deleteNoteID != "" {
		t.Fatalf("expected direct note delete without confirmation modal, task=%q note=%q", a.board.deleteNoteTaskID, a.board.deleteNoteID)
	}
	bf, err = loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if len(bf.Tasks[0].Notes) != 2 || bf.Tasks[0].Notes[0].Text != "第二条备注" {
		t.Fatalf("expected first note deleted immediately, got %+v", bf.Tasks[0].Notes)
	}
	if !tt.HasText("已删除备注") || !tt.HasText("撤销") {
		t.Fatalf("expected undo toast after deleting note, got %q", tt.Texts())
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// Clicking Undo restores the note at its original position.
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click undo note delete: %v", err)
	}
	tt.Frame()
	bf, err = loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if len(bf.Tasks[0].Notes) != 3 {
		t.Fatalf("undo must restore deleted note, got %+v", bf.Tasks[0].Notes)
	}

	if err := tt.Click("删除备注"); err != nil {
		t.Fatalf("click delete note again: %v", err)
	}
	tt.Frame()
	bf, err = loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if len(bf.Tasks[0].Notes) != 2 || bf.Tasks[0].Notes[0].Text != "第二条备注" {
		t.Fatalf("expected first note deleted, got %+v", bf.Tasks[0].Notes)
	}
	if a.board.deleteNoteTaskID != "" || a.board.deleteNoteID != "" {
		t.Fatalf("confirm should close note delete confirmation: task=%q note=%q", a.board.deleteNoteTaskID, a.board.deleteNoteID)
	}
}

func TestBoardDrawerActionsMenu(t *testing.T) {
	withTempBoardConfig(t)
	_, created, err := boardAddTask("整理抽屉顶栏菜单", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()
	a.selectBoardTask(created.ID)

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// Standalone archive/delete icon buttons should be consolidated under 任务操作.
	if _, ok := tt.AccessByRole(ui.RoleButton, "归档任务"); ok {
		t.Fatalf("expected standalone archive icon button removed from drawer header")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "删除任务"); ok {
		t.Fatalf("expected standalone delete icon button removed from drawer header")
	}

	if err := tt.Click("任务操作"); err != nil {
		t.Fatalf("click drawer actions button: %v", err)
	}
	if err := tt.ChooseMenuItem("归档任务"); err != nil {
		t.Fatalf("choose archive task: %v", err)
	}
	tt.Frame()

	bf, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if !bf.Tasks[0].Archived {
		t.Fatalf("expected task archived, got %+v", bf.Tasks[0])
	}
	if !tt.HasText("已归档") {
		t.Fatalf("expected archived badge in drawer header: %q", tt.Texts())
	}

	if err := tt.Click("任务操作"); err != nil {
		t.Fatalf("click drawer actions button for unarchive: %v", err)
	}
	if err := tt.ChooseMenuItem("取消归档"); err != nil {
		t.Fatalf("choose unarchive task: %v", err)
	}
	tt.Frame()

	bf, err = loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	if bf.Tasks[0].Archived {
		t.Fatalf("expected task unarchived, got %+v", bf.Tasks[0])
	}

	if err := tt.Click("任务操作"); err != nil {
		t.Fatalf("click drawer actions button for delete: %v", err)
	}
	if err := tt.ChooseMenuItem("删除任务"); err != nil {
		t.Fatalf("choose delete task: %v", err)
	}
	tt.Frame()
	if a.board.deleteTaskID != created.ID {
		t.Fatalf("expected delete confirmation for %s, got %q", created.ID, a.board.deleteTaskID)
	}
}

func TestBoardBackupRestoreImportAndStorageModals(t *testing.T) {
	withTempBoardConfig(t)
	if _, _, err := boardAddTask("原始任务", "", boardTodo, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTask("误删任务", "", boardDoing, nil); err != nil {
		t.Fatal(err)
	}
	exportPath := filepath.Join(t.TempDir(), "backup.json")
	bundle, err := boardExport(context.Background(), boardExportOptions{IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeBoardExportFile(exportPath, bundle); err != nil {
		t.Fatal(err)
	}
	if _, err := boardDeleteTask("T-2"); err != nil {
		t.Fatal(err)
	}

	a := &app{showBoard: true, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// Open storage modal via toolbar more menu
	if err := tt.Click("更多操作"); err != nil {
		t.Fatalf("click board more menu: %v", err)
	}
	if err := tt.ChooseMenuItem("数据目录…"); err != nil {
		t.Fatalf("choose data dir menu: %v", err)
	}
	tt.Frame()
	if !a.board.showStorageModal || !tt.HasText("看板数据目录") {
		t.Fatalf("storage modal did not open: %q", tt.Texts())
	}
	a.board.showStorageModal = false
	tt.Frame()

	// Open auto backup restore modal and restore T-2
	if err := tt.Click("更多操作"); err != nil {
		t.Fatalf("click board more menu for restore: %v", err)
	}
	if err := tt.ChooseMenuItem("从自动备份恢复…"); err != nil {
		t.Fatalf("choose restore backup menu: %v", err)
	}
	tt.Frame()
	if !a.board.showBackupsModal || !tt.HasText("恢复自动备份") || !tt.HasText("删除前") {
		t.Fatalf("backups modal missing expected items: %q", tt.Texts())
	}
	if err := tt.Click("恢复"); err != nil {
		t.Fatalf("click restore button: %v", err)
	}
	tt.Frame()
	if a.board.showBackupsModal || len(a.board.file.Tasks) != 2 {
		t.Fatalf("expected 2 tasks restored, modal=%v tasks=%d", a.board.showBackupsModal, len(a.board.file.Tasks))
	}

	// Open import modal from prepared plan (merge with conflict)
	plan, err := buildBoardImportPlan(context.Background(), exportPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.board.importPlan = plan
	a.board.importModeIdx = 0
	a.board.showImportModal = true
	tt.Frame()
	if !tt.HasText("导入看板备份") || !tt.HasText("2 个任务编号冲突，导入时将自动重新编号。") {
		t.Fatalf("import modal conflict notice missing: %q", tt.Texts())
	}
	if err := tt.Click("确认导入"); err != nil {
		t.Fatalf("click confirm import: %v", err)
	}
	tt.Frame()
	if a.board.showImportModal || len(a.board.file.Tasks) != 4 {
		t.Fatalf("expected 4 tasks after merge import, modal=%v tasks=%d", a.board.showImportModal, len(a.board.file.Tasks))
	}

	// Switch dir conflict modal
	targetDir := filepath.Join(t.TempDir(), "existing-board")
	if err := writeBoardFileAtomic(filepath.Join(targetDir, "board.json"), boardFile{
		Version: 1,
		NextSeq: 2,
		Tasks:   []boardTask{{ID: "T-1", Title: "远端任务", Status: boardTodo}},
	}); err != nil {
		t.Fatal(err)
	}
	a.beginSwitchBoardDir(targetDir)
	tt.Frame()
	if !a.board.showSwitchDirModal || !tt.HasText("目标目录已有看板数据") {
		t.Fatalf("switch dir conflict modal did not open: %q", tt.Texts())
	}
	if err := tt.Click("使用目标数据"); err != nil {
		t.Fatalf("click use target data: %v", err)
	}
	tt.Frame()
	if a.board.showSwitchDirModal || len(a.board.file.Tasks) != 1 || a.board.file.Tasks[0].Title != "远端任务" {
		t.Fatalf("expected switched to target dir board, modal=%v tasks=%+v", a.board.showSwitchDirModal, a.board.file.Tasks)
	}
}

func TestEnglishBoardBackupAndStorageModals(t *testing.T) {
	withTempBoardConfig(t)
	oldEn := englishUI.Load()
	englishUI.Store(true)
	t.Cleanup(func() { englishUI.Store(oldEn) })

	a := &app{
		settings: settingsState{open: true},
		board: boardState{
			showImportModal: true,
			importModeIdx:   1,
			importPlan: boardImportPlan{
				SourcePath: "/tmp/board-backup.json",
				TotalTasks: 2,
				RepoMappings: []boardRepoMapping{
					{OldPath: "/missing/demo-repo", Status: "missing"},
				},
			},
		},
		dispatch: func(func()) {},
	}
	tt := ui.NewTester(func() {
		a.settingsModal()
		a.boardModals()
	}, 1100, 820)
	defer retireTester(tt)
	tt.SetLocale("en")
	tt.Frame()
	assertEnglishUITexts(t, tt)

	a.settings.open = false
	a.board.showImportModal = false
	a.board.showBackupsModal = true
	a.board.backups = []boardBackupInfo{{
		Name:      "board-20261117-120000-delete.json",
		Reason:    "delete",
		CreatedAt: time.Now(),
		TaskCount: 3,
	}}
	a.board.showStorageModal = true
	a.board.showSwitchDirModal = true
	a.board.switchTargetDir = "/tmp/other-board"
	a.board.switchTargetCount = 4
	tt.Frame()
	assertEnglishUITexts(t, tt)
}

func TestBoardMissingCustomDirShowsRecoveryActions(t *testing.T) {
	withTempBoardConfig(t)
	missing := filepath.Join(t.TempDir(), "vanished-board")
	if err := os.MkdirAll(missing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeBoardLocationConfig(missing); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(missing); err != nil {
		t.Fatal(err)
	}

	a := &app{showBoard: true, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1100, 760)
	defer retireTester(tt)
	tt.Frame()
	if a.board.loadErr == "" || !tt.HasText("恢复备份…") || !tt.HasText("数据目录…") {
		t.Fatalf("expected missing-dir banner and recovery buttons, loadErr=%q texts=%q", a.board.loadErr, tt.Texts())
	}
}

func TestBoardUIPriorityAndDueDatePickers(t *testing.T) {
	withTempBoardConfig(t)
	today := time.Now().Format("2006-01-02")
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")

	a := &app{showBoard: true, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// 1. Open new task modal and choose priority + due date
	if err := tt.Click("新建任务"); err != nil {
		t.Fatalf("click new task: %v", err)
	}
	tt.Frame()
	if !tt.HasText("重要紧急") || !tt.HasText("截止日期") {
		t.Fatalf("new task modal missing priority/due fields: %q", tt.Texts())
	}

	if err := tt.Click("请选择"); err != nil {
		t.Fatalf("open priority picker: %v", err)
	}
	tt.Frame()
	if !tt.HasText("重要且紧急") || !tt.HasText("重要不紧急") || !tt.HasText("紧急不重要") || !tt.HasText("不重要不紧急") {
		t.Fatalf("priority popover missing quadrants: %q", tt.Texts())
	}
	if err := tt.Click("重要且紧急"); err != nil {
		t.Fatalf("choose priority: %v", err)
	}
	tt.Frame()
	if a.board.newPriority != boardPriorityUrgentImportant || a.board.newPriorityOpen {
		t.Fatalf("priority not applied in modal: prio=%q open=%v", a.board.newPriority, a.board.newPriorityOpen)
	}

	if err := tt.Click("请选择日期"); err != nil {
		t.Fatalf("open due date picker: %v", err)
	}
	tt.Frame()
	if err := tt.Click("今天"); err != nil {
		t.Fatalf("choose today shortcut: %v", err)
	}
	tt.Frame()
	if a.board.newDueDate != today || a.board.newDueOpen {
		t.Fatalf("due date not applied in modal: due=%q open=%v", a.board.newDueDate, a.board.newDueOpen)
	}

	a.board.newTitle = "补齐截止日期与重要紧急"
	tt.Frame()
	if err := tt.Click("创建"); err != nil {
		t.Fatalf("click create: %v", err)
	}
	tt.Frame()

	bf, err := loadBoardFile()
	if err != nil || len(bf.Tasks) != 1 {
		t.Fatalf("loadBoardFile: %+v err=%v", bf, err)
	}
	if bf.Tasks[0].Priority != boardPriorityUrgentImportant || bf.Tasks[0].DueDate != today {
		t.Fatalf("created task missing priority/due: %+v", bf.Tasks[0])
	}
	if !tt.HasText("重要且紧急") || !tt.HasText("今天") {
		t.Fatalf("card/drawer missing priority/due texts: %q", tt.Texts())
	}

	// 2. Open detail drawer and edit priority in it
	if err := tt.Click("补齐截止日期与重要紧急"); err != nil {
		t.Fatalf("open created task drawer: %v", err)
	}
	tt.Frame()
	prioBtn, ok := tt.AccessByRole(ui.RoleButton, "重要且紧急")
	if !ok {
		t.Fatalf("missing drawer priority button: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: prioBtn.Bounds.X + prioBtn.Bounds.W/2, Y: prioBtn.Bounds.Y + prioBtn.Bounds.H/2})
	tt.Frame()
	if !a.board.drawerPriorityOpen {
		t.Fatalf("drawer priority popover did not open")
	}
	if err := tt.Click("重要不紧急"); err != nil {
		t.Fatalf("change drawer priority: %v", err)
	}
	tt.Frame()
	bf, err = loadBoardFile()
	if err != nil || bf.Tasks[0].Priority != boardPriorityImportant {
		t.Fatalf("drawer priority update failed: %+v err=%v", bf.Tasks, err)
	}

	// Clear priority from drawer popover
	prioBtn, ok = tt.AccessByRole(ui.RoleButton, "重要不紧急")
	if !ok {
		t.Fatalf("missing updated drawer priority button: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: prioBtn.Bounds.X + prioBtn.Bounds.W/2, Y: prioBtn.Bounds.Y + prioBtn.Bounds.H/2})
	tt.Frame()
	if err := tt.Click("清除"); err != nil {
		t.Fatalf("clear drawer priority: %v", err)
	}
	tt.Frame()
	bf, err = loadBoardFile()
	if err != nil || bf.Tasks[0].Priority != boardPriorityNone {
		t.Fatalf("drawer priority clear failed: %+v err=%v", bf.Tasks, err)
	}

	// 3. Edit due date in detail drawer using tomorrow preset, then clear inline
	dueBtn, ok := tt.AccessByRole(ui.RoleButton, today)
	if !ok {
		t.Fatalf("missing drawer due date button: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: dueBtn.Bounds.X + dueBtn.Bounds.W/2, Y: dueBtn.Bounds.Y + dueBtn.Bounds.H/2})
	tt.Frame()
	if err := tt.Click("明天"); err != nil {
		t.Fatalf("choose tomorrow: %v", err)
	}
	tt.Frame()
	bf, err = loadBoardFile()
	if err != nil || bf.Tasks[0].DueDate != tomorrow {
		t.Fatalf("drawer due date update failed: %+v err=%v", bf.Tasks, err)
	}

	if err := tt.Click("清除截止日期"); err != nil {
		t.Fatalf("clear due date inline: %v", err)
	}
	tt.Frame()
	bf, err = loadBoardFile()
	if err != nil || bf.Tasks[0].DueDate != "" {
		t.Fatalf("drawer due date clear failed: %+v err=%v", bf.Tasks, err)
	}

	// 4. Verify overdue date label shows in drawer
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	if _, _, err := boardUpdateTask(bf.Tasks[0].ID, boardTaskPatch{DueDate: &yesterday}); err != nil {
		t.Fatal(err)
	}
	a.board.loaded = false
	a.ensureBoardLoaded()
	tt.Frame()
	if !tt.HasText("已逾期") {
		t.Fatalf("expected overdue indicator for yesterday due date: %q", tt.Texts())
	}
}

func TestBoardUIDueDateCalendarInteractions(t *testing.T) {
	withTempBoardConfig(t)
	now := time.Now()
	today := now.Format("2006-01-02")
	_, created, err := boardAddTaskWithOptions(boardAddTaskOptions{
		Title:  "验证日历浮层交互",
		Status: boardTodo,
	})
	if err != nil {
		t.Fatalf("boardAddTaskWithOptions: %v", err)
	}

	a := &app{showBoard: true, dispatch: func(func()) {}}
	a.board.selectedID = created.ID
	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// 1. Trigger alignment: priority & due date triggers align at same X and width when unset
	prioBtn, ok := tt.AccessByRole(ui.RoleButton, "请选择")
	if !ok {
		t.Fatalf("missing priority button: %q", tt.Texts())
	}
	dueBtn, ok := tt.AccessByRole(ui.RoleButton, "请选择日期")
	if !ok {
		t.Fatalf("missing due date button: %q", tt.Texts())
	}
	if prioBtn.Bounds.X != dueBtn.Bounds.X || prioBtn.Bounds.W != dueBtn.Bounds.W {
		t.Fatalf("picker triggers misaligned: prio=%+v due=%+v", prioBtn.Bounds, dueBtn.Bounds)
	}

	// 2. Open calendar and click Today directly on the calendar grid (even when no due date was set)
	if err := tt.Click("请选择日期"); err != nil {
		t.Fatalf("open due date calendar: %v", err)
	}
	tt.Frame()
	if !a.board.drawerDueOpen {
		t.Fatal("expected drawer due calendar to open")
	}

	todayLabel := i18n.FormatDate("zh-Hans", now, i18n.DateOptions{Skeleton: "yMMMMd"})
	todayCell, ok := tt.AccessByRole(ui.RoleButton, todayLabel)
	if !ok {
		t.Fatalf("missing today day cell %q in calendar: %q", todayLabel, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: todayCell.Bounds.X + todayCell.Bounds.W/2, Y: todayCell.Bounds.Y + todayCell.Bounds.H/2})
	tt.Frame()

	if a.board.drawerDueOpen {
		t.Fatal("expected calendar popover to close after selecting day")
	}
	bf, err := loadBoardFile()
	if err != nil || bf.Tasks[0].DueDate != today {
		t.Fatalf("expected today %q to be saved when clicked on grid, got %+v err=%v", today, bf.Tasks, err)
	}

	// 3. Inline clear button stays inside the trigger bounds
	dueBtn, ok = tt.AccessByRole(ui.RoleButton, today)
	if !ok {
		t.Fatalf("missing updated due button %q: %q", today, tt.Texts())
	}
	clearBtn, ok := tt.AccessByRole(ui.RoleButton, "清除截止日期")
	if !ok {
		t.Fatalf("missing inline clear button: %q", tt.Texts())
	}
	if clearBtn.Bounds.X < dueBtn.Bounds.X || clearBtn.Bounds.X+clearBtn.Bounds.W > dueBtn.Bounds.X+dueBtn.Bounds.W {
		t.Fatalf("inline clear button %+v outside trigger %+v", clearBtn.Bounds, dueBtn.Bounds)
	}

	// 4. Open calendar, step to next month, switch via year/month picker, and select the 15th
	tt.ClickAt(ui.Point{X: dueBtn.Bounds.X + dueBtn.Bounds.W/2, Y: dueBtn.Bounds.Y + dueBtn.Bounds.H/2})
	tt.Frame()
	if !a.board.drawerDueOpen {
		t.Fatal("expected calendar popover to reopen")
	}
	if err := tt.Click("下个月"); err != nil {
		t.Fatalf("click next month: %v", err)
	}
	tt.Frame()
	if !a.board.drawerDueOpen {
		t.Fatal("navigating month must keep calendar open")
	}

	nextMonth := time.Date(now.Year(), now.Month()+1, 15, 0, 0, 0, 0, time.Local)
	nextMonthCellLabel := i18n.FormatDate("zh-Hans", nextMonth, i18n.DateOptions{Skeleton: "yMMMMd"})
	if err := tt.Click(nextMonthCellLabel); err != nil {
		t.Fatalf("click 15th of next month (%q): %v", nextMonthCellLabel, err)
	}
	tt.Frame()
	if a.board.drawerDueOpen {
		t.Fatal("expected calendar popover to close after picking next month day")
	}
	bf, err = loadBoardFile()
	if err != nil || bf.Tasks[0].DueDate != nextMonth.Format("2006-01-02") {
		t.Fatalf("expected %q, got %+v err=%v", nextMonth.Format("2006-01-02"), bf.Tasks, err)
	}

	// 5. Switch into year & month picker grids, then clear from inside popover
	dueBtn, ok = tt.AccessByRole(ui.RoleButton, nextMonth.Format("2006-01-02"))
	if !ok {
		t.Fatalf("missing due button after month pick: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: dueBtn.Bounds.X + dueBtn.Bounds.W/2, Y: dueBtn.Bounds.Y + dueBtn.Bounds.H/2})
	tt.Frame()
	if err := tt.Click(fmt.Sprintf("%d年", nextMonth.Year())); err != nil {
		t.Fatalf("open year grid: %v", err)
	}
	tt.Frame()
	decadeStart := (nextMonth.Year() / 10) * 10
	if !tt.HasText(fmt.Sprintf("%d", decadeStart)) || !tt.HasText(fmt.Sprintf("%d", decadeStart+9)) {
		t.Fatalf("year grid missing decade years: %q", tt.Texts())
	}
	if err := tt.Click(fmt.Sprintf("%d", nextMonth.Year())); err != nil {
		t.Fatalf("pick year in year grid: %v", err)
	}
	tt.Frame()
	if err := tt.Click(fmt.Sprintf("%d月", nextMonth.Month())); err != nil {
		t.Fatalf("open month grid: %v", err)
	}
	tt.Frame()
	if !tt.HasText("1月") || !tt.HasText("12月") {
		t.Fatalf("month grid missing months: %q", tt.Texts())
	}
	if err := tt.Click("6月"); err != nil {
		t.Fatalf("pick June in month grid: %v", err)
	}
	tt.Frame()
	if !a.board.drawerDueOpen {
		t.Fatal("picking month must keep popover open for day selection")
	}

	if err := tt.Click("清除"); err != nil {
		t.Fatalf("clear due date inside popover: %v", err)
	}
	tt.Frame()
	if a.board.drawerDueOpen {
		t.Fatal("expected popover to close after clearing")
	}
	bf, err = loadBoardFile()
	if err != nil || bf.Tasks[0].DueDate != "" {
		t.Fatalf("expected cleared due date, got %+v err=%v", bf.Tasks, err)
	}
}

func TestBoardDetailDrawerClearsTitleBar(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_DATA_HOME", home)

	_, task, err := boardAddTask("Windows 标题栏避让", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, bar := range []ui.TitleBar{
		{Height: 40, Left: 0, Right: 138},
		{Height: 52, Left: 0, Right: 138},
	} {
		a := &app{
			showBoard: true,
			dispatch:  func(fn func()) { fn() },
		}
		a.ensureBoardLoaded()
		a.selectBoardTask(task.ID)

		tt := ui.NewTester(a.view, 1280, 820)
		tt.SetTitleBar(bar)
		tt.Frame()

		minY := max(bar.Height, chromeMinHeight)
		closeBtn, ok := tt.AccessByRole(ui.RoleButton, "关闭详情")
		if !ok {
			t.Fatalf("missing drawer close button: %q", tt.Texts())
		}
		if closeBtn.Bounds.Y < minY {
			t.Fatalf("drawer close button overlaps titlebar (bar=%+v): bounds=%+v minY=%v", bar, closeBtn.Bounds, minY)
		}

		tt.ClickAt(ui.Point{X: closeBtn.Bounds.X + closeBtn.Bounds.W/2, Y: closeBtn.Bounds.Y + closeBtn.Bounds.H/2})
		tt.Frame()
		if a.board.selectedID != "" {
			t.Fatalf("expected clicking close button to close drawer, selectedID=%q", a.board.selectedID)
		}
	}
}

func TestLeaveBoardReleasesFilteredColumns(t *testing.T) {
	withTempBoardConfig(t)
	a := &app{showBoard: true, dispatch: func(func()) {}}
	a.board.loaded = true
	bf := boardFile{Version: 1, NextSeq: 3, Tasks: []boardTask{
		{ID: "T-1", Title: "待办任务", Status: boardTodo},
		{ID: "T-2", Title: "已完成任务", Status: boardDone},
	}}
	// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	a.applyBoardFile(bf)

	cols, total := a.boardFilteredByStatus()
	if total != len(bf.Tasks) || len(cols) != len(boardStatuses) {
		t.Fatalf("columns not built: total=%d cols=%d", total, len(cols))
	}

	a.leaveBoard()
	if a.board.filtered != nil || a.board.filteredTotal != 0 {
		t.Fatalf("leaving the board should release the filtered copies")
	}
	if _, total := a.boardFilteredByStatus(); total != len(bf.Tasks) {
		t.Fatalf("reopening should rebuild the columns, got total=%d", total)
	}
}

func TestBoardInlineQuickCapture(t *testing.T) {
	withTempBoardConfig(t)
	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	quickInput, ok := tt.AccessByRole(ui.RoleTextField, "快速新建任务")
	if !ok {
		t.Fatalf("missing inline quick capture input: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: quickInput.Bounds.X + quickInput.Bounds.W/2, Y: quickInput.Bounds.Y + quickInput.Bounds.H/2})
	a.board.quickTitle = "极简速记新任务"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if a.board.quickTitle != "" {
		t.Fatalf("expected quickTitle cleared after submit, got %q", a.board.quickTitle)
	}
	if a.board.selectedID != "" {
		t.Fatalf("quick capture should not open drawer, selectedID=%q", a.board.selectedID)
	}
	bf, err := loadBoardFile()
	if err != nil || len(bf.Tasks) != 1 {
		t.Fatalf("expected 1 created task, got %+v err=%v", bf.Tasks, err)
	}
	if bf.Tasks[0].Title != "极简速记新任务" || bf.Tasks[0].Status != boardTodo {
		t.Fatalf("unexpected quick captured task: %+v", bf.Tasks[0])
	}
	if !tt.HasText("极简速记新任务") {
		t.Fatalf("quick captured task card missing: %q", tt.Texts())
	}
}

func TestBoardHeroSectionAndChecklistProgress(t *testing.T) {
	withTempBoardConfig(t)
	_, regularTask, err := boardAddTask("普通泳道任务", "", boardDoing, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, heroTask, err := boardAddTask(
		"置顶焦点 Hero 任务",
		"- [ ] 完成视觉层级调优\n- [x] 建立基准测试",
		boardDoing,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	pin := true
	if _, _, err := boardUpdateTask(heroTask.ID, boardTaskPatch{Pinned: &pin}); err != nil {
		t.Fatal(err)
	}
	_ = regularTask

	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	heroBounds, ok1 := tt.Find("置顶焦点 Hero 任务")
	regBounds, ok2 := tt.Find("普通泳道任务")
	if !ok1 || !ok2 {
		t.Fatalf("missing hero or regular card: ok1=%v ok2=%v texts=%q", ok1, ok2, tt.Texts())
	}
	if heroBounds.Y >= regBounds.Y {
		t.Fatalf("expected pinned card above regular cards in same lane: hero=%+v regular=%+v", heroBounds, regBounds)
	}
	if !tt.HasText("1/2") {
		t.Fatalf("expected checklist progress 1/2: %q", tt.Texts())
	}

	if err := tt.Click("完成视觉层级调优"); err != nil {
		t.Fatalf("click checklist item: %v", err)
	}
	tt.Frame()
	if !tt.HasText("2/2") {
		t.Fatalf("expected checklist progress updated to 2/2: %q", tt.Texts())
	}
}

func TestBoardExternalUpdateMarksRecentPulse(t *testing.T) {
	now := time.Now().UTC()
	prev := []boardTask{
		{ID: "T-1", Title: "Unchanged", Status: boardTodo, UpdatedAt: now.Add(-time.Minute)},
		{ID: "T-2", Title: "Updated", Status: boardDoing, UpdatedAt: now.Add(-time.Minute)},
	}
	next := []boardTask{
		{ID: "T-1", Title: "Unchanged", Status: boardTodo, UpdatedAt: now.Add(-time.Minute)},
		{ID: "T-2", Title: "Updated", Status: boardReview, UpdatedAt: now},
		{ID: "T-3", Title: "Newly Added", Status: boardTodo, UpdatedAt: now},
	}

	a := &app{
		board: boardState{
			recentUpdated: map[string]time.Time{
				"T-OLD": time.Now().Add(-30 * time.Second),
			},
		},
	}
	a.markExternalBoardUpdates(prev, next)

	if _, ok := a.board.recentUpdated["T-OLD"]; ok {
		t.Fatal("stale recentUpdated entry should be pruned")
	}
	if _, ok := a.board.recentUpdated["T-1"]; ok {
		t.Fatal("unchanged task should not be marked recently updated")
	}
	if _, ok := a.board.recentUpdated["T-2"]; !ok {
		t.Fatal("modified task T-2 should be marked recently updated")
	}
	if _, ok := a.board.recentUpdated["T-3"]; !ok {
		t.Fatal("newly added task T-3 should be marked recently updated")
	}
}

func TestBoardCraftWallShowcasePreviews(t *testing.T) {
	withTempBoardConfig(t)
	updates := make(chan func(), 64)
	tab1 := newTab(1, "/tmp/xylring")
	tab1.loaded, tab1.branch = true, "feat/context-wall-board"
	tab1.commits = []commit{{hash: hashN(1), author: "Ada", subject: "feat(board): context wall", when: 1700000000}}
	tab1.graph.add(&tab1.commits[0])
	defer tab1.cancel()

	tab2 := newTab(2, "/tmp/mygo-engine")
	tab2.loaded, tab2.branch = true, "main"
	tab2.commits = []commit{{hash: hashN(2), author: "Bob", subject: "perf(gpu): batch shadows", when: 1700000100}}
	tab2.graph.add(&tab2.commits[0])
	defer tab2.cancel()

	_, tHero, err := boardAddTaskWithOptions(boardAddTaskOptions{
		Title:       "升级并行 Agent 上下文墙视觉质感",
		Description: "- [x] 顶部滑动聚焦胶囊与速记框\n- [x] Hero 焦点区与双层光影卡片\n- [ ] 拖拽改状态与呼吸感微交互",
		Status:      boardDoing,
		Priority:    boardPriorityUrgentImportant,
		DueDate:     time.Now().Format("2006-01-02"),
		Repos:       []string{"/tmp/xylring"},
	})
	if err != nil {
		t.Fatal(err)
	}
	pin := true
	if _, _, err := boardUpdateTask(tHero.ID, boardTaskPatch{Pinned: &pin}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardLinkCommit(tHero.ID, boardCommitLink{
		Repo:    "/tmp/xylring",
		Hash:    "762ae643754c80756f7de6346b93e4523d70dd64",
		Subject: "feat(board): 重构看板为并行 Agent 上下文墙",
		Agent:   "Antigravity",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(tHero.ID, "Hero 焦点卡与渐变光晕已就绪，正在验证亮暗色对比度。", "Antigravity", "Gemini 4"); err != nil {
		t.Fatal(err)
	}

	_, tReview, err := boardAddTaskWithOptions(boardAddTaskOptions{
		Title:       "审阅阴影批处理与圆角裁剪性能",
		Description: "- [x] 验证 Metal 阴影合批\n- [ ] 核对回归测试通过率",
		Status:      boardReview,
		Priority:    boardPriorityImportant,
		Repos:       []string{"/tmp/mygo-engine"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardLinkCommit(tReview.ID, boardCommitLink{
		Repo:    "/tmp/mygo-engine",
		Hash:    "2222222222222222222222222222222222222222",
		Subject: "perf(gpu): batch rounded rect shadows",
		Agent:   "Codex",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(tReview.ID, "已补充基准测试，等待审阅合并。", "Codex", "GPT-5"); err != nil {
		t.Fatal(err)
	}

	_, tDoing, err := boardAddTask("接入桌面端自动更新签名校验", "补充 macOS 公证后回执校验与失败降级提示。", boardDoing, []string{"/tmp/xylring"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(tDoing.ID, "已完成证书链解析。", "Claude", "Sonnet"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTask("整理设置页与快捷键映射文档", "", boardTodo, []string{"/tmp/xylring"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTask("修复 Windows 锁文件竞争问题", "", boardDone, []string{"/tmp/xylring"}); err != nil {
		t.Fatal(err)
	}

	for _, dark := range []bool{false, true} {
		a := &app{
			tabs:      []*repoTab{tab1, tab2},
			showBoard: true,
			dispatch:  func(fn func()) { updates <- fn },
			board: boardState{
				recentUpdated: map[string]time.Time{
					tReview.ID: time.Now(),
				},
				commitValid: map[string]bool{
					boardCommitCacheKey("/tmp/xylring", "762ae643754c80756f7de6346b93e4523d70dd64"):     true,
					boardCommitCacheKey("/tmp/mygo-engine", "2222222222222222222222222222222222222222"): true,
				},
			},
		}
		a.ensureBoardLoaded()

		tt := ui.NewTester(a.view, 1280, 820)
		tt.SetTitleBar(ui.TitleBar{Height: 28, Left: 72, Right: 10})
		tt.SetDark(dark)
		tt.Frame()
		drainUpdates(updates)
		tt.Frame()

		if !tt.HasText(tHero.Title) || !tt.HasText(tReview.Title) || !tt.HasText(tDoing.Title) {
			retireTester(tt)
			t.Fatalf("showcase missing expected tasks: %q", tt.Texts())
		}

		mode := "light"
		if dark {
			mode = "dark"
		}
		saveLobePreview(t, tt, "board-wall-"+mode)

		a.selectBoardTask(tHero.ID)
		tt.Frame()
		drainUpdates(updates)
		tt.Frame()
		saveLobePreview(t, tt, "board-drawer-"+mode)

		retireTester(tt)
	}
}

func TestBoardWallSortModesAndSessionPersistence(t *testing.T) {
	now := time.Now()
	today := now.Format("2006-01-02")
	tomorrow := now.AddDate(0, 0, 1).Format("2006-01-02")
	base := now.UTC()

	pinned := boardTask{
		ID: "T-1", Title: "置顶任务", Status: boardTodo, Pinned: true,
		Priority: boardPriorityLow, UpdatedAt: base.Add(-3 * time.Hour),
	}
	reviewOld := boardTask{
		ID: "T-2", Title: "旧审阅低优", Status: boardReview,
		Priority: boardPriorityLow, DueDate: tomorrow, UpdatedAt: base.Add(-2 * time.Hour),
	}
	doingUrgent := boardTask{
		ID: "T-3", Title: "进行中高优今日截止", Status: boardDoing,
		Priority: boardPriorityUrgentImportant, DueDate: today, UpdatedAt: base.Add(-time.Hour),
	}
	todoNewest := boardTask{
		ID: "T-4", Title: "刚更新待办", Status: boardTodo,
		Priority: boardPriorityImportant, UpdatedAt: base,
	}

	taskIDs := func(mode boardSortMode) []string {
		list := []boardTask{todoNewest, doingUrgent, reviewOld, pinned}
		sortBoardWallTasksByMode(list, mode)
		ids := make([]string, len(list))
		for i, task := range list {
			ids[i] = task.ID
		}
		return ids
	}

	if got, want := taskIDs(boardSortDefault), []string{"T-1", "T-2", "T-3", "T-4"}; !slices.Equal(got, want) {
		t.Fatalf("default sort mismatch: got %v want %v", got, want)
	}
	if got, want := taskIDs(boardSortRecent), []string{"T-1", "T-4", "T-3", "T-2"}; !slices.Equal(got, want) {
		t.Fatalf("recent sort mismatch: got %v want %v", got, want)
	}
	if got, want := taskIDs(boardSortPriority), []string{"T-1", "T-3", "T-4", "T-2"}; !slices.Equal(got, want) {
		t.Fatalf("priority sort mismatch: got %v want %v", got, want)
	}
	if got, want := taskIDs(boardSortDue), []string{"T-1", "T-3", "T-2", "T-4"}; !slices.Equal(got, want) {
		t.Fatalf("due sort mismatch: got %v want %v", got, want)
	}

	// UI sort menu switches mode and reorders cards within a swimlane
	withTempBoardConfig(t)
	if _, _, err := boardAddTaskWithOptions(boardAddTaskOptions{
		Title: "紧急待办任务", Status: boardTodo, Priority: boardPriorityUrgentImportant,
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTaskWithOptions(boardAddTaskOptions{
		Title: "普通待办任务", Status: boardTodo, Priority: boardPriorityLow,
	}); err != nil {
		t.Fatal(err)
	}

	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// Default sort places the newest added task (普通待办任务) above 紧急待办任务
	lowBefore, ok1 := tt.Find("普通待办任务")
	urgBefore, ok2 := tt.Find("紧急待办任务")
	if !ok1 || !ok2 || lowBefore.Y >= urgBefore.Y {
		t.Fatalf("expected newest todo above older todo in default sort: low=%+v urg=%+v", lowBefore, urgBefore)
	}

	if err := tt.Click("默认排序"); err != nil {
		t.Fatalf("open sort menu: %v", err)
	}
	if err := tt.ChooseMenuItem("重要紧急"); err != nil {
		t.Fatalf("choose priority sort: %v", err)
	}
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if a.board.sortMode != boardSortPriority {
		t.Fatalf("expected sortMode=priority, got %q", a.board.sortMode)
	}
	if !tt.HasText("重要紧急") {
		t.Fatalf("expected active sort label in button: %q", tt.Texts())
	}

	lowAfter, ok1 := tt.Find("普通待办任务")
	urgAfter, ok2 := tt.Find("紧急待办任务")
	if !ok1 || !ok2 || urgAfter.Y >= lowAfter.Y {
		t.Fatalf("expected urgent_important card above low-priority card in same lane: urg=%+v low=%+v", urgAfter, lowAfter)
	}

	// Session restore & fallback
	var sApp app
	sApp.applySharedSessionState(savedSession{BoardSort: "recent"})
	if sApp.board.sortMode != boardSortRecent {
		t.Fatalf("expected restored recent sort, got %q", sApp.board.sortMode)
	}
	var fallbackApp app
	fallbackApp.applySharedSessionState(savedSession{BoardSort: "unknown-mode"})
	if fallbackApp.board.sortMode != boardSortDefault {
		t.Fatalf("expected unknown sort to fall back to default, got %q", fallbackApp.board.sortMode)
	}

	// The mode also survives the file: write the session the app saves, read it
	// back the way a restart does, and restore the mode from what came back.
	sessionPath, err := configFile("session.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"board_sort":"due","repos":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if loaded := loadSession(); loaded.BoardSort != string(boardSortDue) {
		t.Fatalf("session file kept board_sort=%q, want %q", loaded.BoardSort, boardSortDue)
	}
	var restarted app
	restarted.applySharedSessionState(loadSession())
	if restarted.board.sortMode != boardSortDue {
		t.Fatalf("restored sort after reopening the session = %q, want %q", restarted.board.sortMode, boardSortDue)
	}
}

func TestBoardWallSortAndSessionDefault(t *testing.T) {
	withTempBoardConfig(t)
	_, first, err := boardAddTask("First todo", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := boardAddTask("Second todo", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, third, err := boardAddTask("Third todo", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardMoveTask(first.ID, "", third.ID, false); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	loaded, err := loadBoardFile()
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, task := range loaded.Tasks {
		order = append(order, task.ID)
	}
	wall := append([]boardTask(nil), loaded.Tasks...)
	sortBoardWallTasksByMode(wall, boardSortDefault)
	var wallOrder []string
	for _, task := range wall {
		wallOrder = append(wallOrder, task.ID)
	}
	if len(wallOrder) != len(order) || wallOrder[0] != first.ID || wallOrder[1] != third.ID || wallOrder[2] != second.ID {
		t.Fatalf("wall order = %v, want %v", wallOrder, order)
	}
	var restored app
	restored.applySharedSessionState(savedSession{})
	if restored.board.sortMode != boardSortDefault {
		t.Fatalf("missing session sort should fall back to default, got %q", restored.board.sortMode)
	}
}

func TestBoardRepairsCachedDirectoryWhenLocationBecomesCorrupt(t *testing.T) {
	withTempBoardConfig(t)
	dir := t.TempDir()
	if err := writeBoardLocationConfig(dir); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTask("existing task", "", boardTodo, nil); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	info := a.currentBoardStorageInfo()
	if info.ActiveDir != dir {
		t.Fatalf("expected active directory already cached: %+v", info)
	}
	if err := os.WriteFile(filepath.Join(info.DefaultDir, "location.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	a.beginSwitchBoardDir(dir)
	tt := ui.NewTester(a.boardSwitchDirModal, 900, 640)
	defer retireTester(tt)
	tt.Frame()
	if !tt.HasText("使用目标数据") || tt.HasText("覆盖目标") || tt.HasText("合并过去") {
		t.Fatalf("expected only the data adoption action, got %q", tt.Texts())
	}
	if err := tt.Click("使用目标数据"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.board.storageNeedsRepair || a.board.showSwitchDirModal || len(a.board.file.Tasks) != 1 ||
		a.board.file.Tasks[0].Title != "existing task" {
		t.Fatalf("UI did not repair the original directory: %q, tasks=%+v", a.board.switchDirErr, a.board.file.Tasks)
	}
}

func TestBoardRejectsStaleTaskWritesAfterExternalChange(t *testing.T) {
	for _, mode := range []string{"switch directory", "replace in place"} {
		t.Run(mode, func(t *testing.T) {
			withTempBoardConfig(t)
			if _, _, err := boardAddTask("old task", "", boardTodo, nil); err != nil {
				t.Fatal(err)
			}
			updates := make(chan func(), 8)
			a := &app{dispatch: func(fn func()) { updates <- fn }}
			a.ensureBoardLoaded()
			a.selectBoardTask("T-1")
			a.board.titleDraft = "old unsaved title"

			newDir := t.TempDir()
			newPath := filepath.Join(newDir, "board.json")
			if err := writeBoardFileAtomic(newPath, boardFile{
				Tasks: []boardTask{{ID: "T-1", Title: "new task", Status: boardTodo}},
			}); err != nil {
				t.Fatal(err)
			}
			if mode == "switch directory" {
				if _, err := boardSwitchStorageDir(newDir, boardSwitchUseTarget); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(newPath, a.board.lastMod, a.board.lastMod); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, _, err := boardImport(newPath, boardImportOptions{Mode: boardImportReplace}); err != nil {
					t.Fatal(err)
				}
			}

			status := boardDone
			a.applyBoardTaskPatch("T-1", boardTaskPatch{Status: &status})
			active, err := loadBoardFile()
			if err != nil || len(active.Tasks) != 1 || active.Tasks[0].Title != "new task" || active.Tasks[0].Status != boardTodo {
				t.Fatalf("a write addressed to the old task reached the new board: %+v, %v", active.Tasks, err)
			}
			if a.banner == "" {
				t.Fatal("stale write was rejected without feedback")
			}

			a.pollBoardFile()
			waitUpdates(t, updates, func() bool { return !a.board.polling })
			if len(a.board.file.Tasks) != 1 || a.board.file.Tasks[0].Title != "new task" ||
				a.board.selectedID != "" || a.board.titleDraft != "" {
				t.Fatalf("poll failed to replace the old UI state: %+v, selected=%q draft=%q",
					a.board.file.Tasks, a.board.selectedID, a.board.titleDraft)
			}
			a.applyBoardTaskPatch("T-1", boardTaskPatch{Status: &status})
			active, err = loadBoardFile()
			if err != nil || active.Tasks[0].Status != boardDone {
				t.Fatalf("fresh writes failed after reload: %+v, %v", active, err)
			}
		})
	}
}

func TestBoardSwitchSavesDrawerDraftInOriginalBoard(t *testing.T) {
	withTempBoardConfig(t)
	if _, _, err := boardAddTask("original title", "", boardTodo, nil); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.ensureBoardLoaded()
	original := a.board.loadedPath
	a.selectBoardTask("T-1")
	a.board.titleDraft = "saved before switch"
	a.board.descDraft = "edited description"

	dir := t.TempDir()
	path := filepath.Join(dir, "board.json")
	if err := writeBoardFileAtomic(path, boardFile{
		Tasks: []boardTask{{ID: "T-1", Title: "destination task", Status: boardTodo}},
	}); err != nil {
		t.Fatal(err)
	}
	updates := make(chan func(), 8)
	a.win = &mygo.Window{}
	a.dispatch = func(fn func()) { updates <- fn }
	a.applySwitchBoardDir(dir, boardSwitchUseTarget)
	waitUpdates(t, updates, func() bool { return a.board.jobs == 0 })

	source, err := readBoardFileAt(original)
	if err != nil || len(source.Tasks) != 1 || source.Tasks[0].Title != "saved before switch" ||
		source.Tasks[0].Description != "edited description" {
		t.Fatalf("original draft was lost: %+v, %v", source, err)
	}
	if a.board.loadedPath != path || len(a.board.file.Tasks) != 1 || a.board.file.Tasks[0].Title != "destination task" {
		t.Fatalf("the draft changed the destination board: %+v, %q", a.board.file, a.board.switchDirErr)
	}
}

func TestBoardSwitchKeepsDraftWhenSavingFails(t *testing.T) {
	withTempBoardConfig(t)
	if _, _, err := boardAddTask("original title", "", boardTodo, nil); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.ensureBoardLoaded()
	a.selectBoardTask("T-1")
	a.board.titleDraft = "unsaved changes"
	source := a.board.loadedPath
	if err := os.WriteFile(source, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := writeBoardFileAtomic(filepath.Join(dir, "board.json"), boardFile{}); err != nil {
		t.Fatal(err)
	}
	a.applySwitchBoardDir(dir, boardSwitchUseTarget)
	info, err := boardLocationInfo()
	if err != nil || info.BoardPath != source || a.board.titleDraft != "unsaved changes" || a.board.switchDirErr == "" {
		t.Fatalf("failed draft save should block switching and retain the draft: path=%q, draft=%q, err=%q (%v)",
			info.BoardPath, a.board.titleDraft, a.board.switchDirErr, err)
	}
}

func TestBoardRepairsLocationThenSavesDraftInOriginalBoard(t *testing.T) {
	withTempBoardConfig(t)
	dir := t.TempDir()
	if err := writeBoardLocationConfig(dir); err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddTask("original title", "", boardTodo, nil); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.ensureBoardLoaded()
	a.selectBoardTask("T-1")
	a.board.titleDraft = "saved after repair"
	location := filepath.Join(a.board.storageInfo.DefaultDir, "location.json")
	if err := os.WriteFile(location, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.beginSwitchBoardDir(dir)
	a.applySwitchBoardDir(dir, boardSwitchUseTarget)
	got, err := loadBoardFile()
	if err != nil || len(got.Tasks) != 1 || got.Tasks[0].Title != "saved after repair" {
		t.Fatalf("repair did not save the original board's draft: %+v, %v", got.Tasks, err)
	}
}

func TestBoardDrawerEscapeWithMenuAndSearch(t *testing.T) {
	withTempBoardConfig(t)
	_, created, err := boardAddTask("看板详情 Esc 关闭测试", "原始描述", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := boardAddNote(created.ID, "第一条备注", "human", ""); err != nil {
		t.Fatal(err)
	}

	a := &app{
		menu:      mygo.NewMenu(nil),
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()
	a.board.search = "Esc"
	a.selectBoardTask(created.ID)

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// 1. Editing a note: first Esc cancels note edit without closing the drawer.
	if err := tt.Click("编辑备注"); err != nil {
		t.Fatalf("click edit note: %v", err)
	}
	tt.Frame()
	if a.board.editingNoteID == "" {
		t.Fatal("expected editingNoteID to be set")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.board.editingNoteID != "" {
		t.Fatalf("expected Esc to cancel note edit, editingNoteID=%q", a.board.editingNoteID)
	}
	if a.board.selectedID != created.ID {
		t.Fatalf("expected drawer to stay open after cancelling note edit, selectedID=%q", a.board.selectedID)
	}

	// 2. Focus inside drawer description input: Esc closes the drawer (even with a.menu != nil and active search).
	descInput, ok := tt.AccessByRole(ui.RoleTextField, "任务描述")
	if !ok {
		t.Fatalf("missing drawer description input: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: descInput.Bounds.X + descInput.Bounds.W/2, Y: descInput.Bounds.Y + descInput.Bounds.H/2})
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.board.selectedID != "" {
		t.Fatalf("expected Esc to close drawer when menu is installed, selectedID=%q", a.board.selectedID)
	}
	if a.board.search != "Esc" {
		t.Fatalf("expected background search to remain until drawer is closed, search=%q", a.board.search)
	}

	// 3. Second Esc with drawer closed clears board search.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.board.search != "" {
		t.Fatalf("expected second Esc to clear search, search=%q", a.board.search)
	}
}

func TestBoardDrawerResizeAndSessionPersistence(t *testing.T) {
	withTempBoardConfig(t)
	_, created, err := boardAddTask("详情面板宽度调整测试", "验证拖拽调宽、边界限制、双击重置和会话持久化", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}

	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()
	a.selectBoardTask(created.ID)

	const winW float32 = 1280
	tt := ui.NewTester(a.view, winW, 820)
	defer retireTester(tt)
	tt.Frame()

	handle, ok := tt.Find("调整详情面板宽度")
	if !ok {
		t.Fatalf("missing drawer resize handle: %q", tt.Texts())
	}
	// Default width is 50% of 1280 = 640, anchored 12px from right edge -> handle X = 1280 - 12 - 640 = 628.
	const defaultX = winW - 12 - winW*0.5
	if handle.X < defaultX-2 || handle.X > defaultX+2 {
		t.Fatalf("expected default handle X near %.1f, got %.1f", defaultX, handle.X)
	}

	// 1. Drag left by 160px to widen drawer to 800px.
	midY := handle.Y + handle.H/2
	startX := handle.X + handle.W/2
	tt.Press(ui.Point{X: startX, Y: midY}, 0)
	tt.MoveTo(ui.Point{X: startX - 160, Y: midY})
	tt.Release(ui.Point{X: startX - 160, Y: midY})
	tt.Frame()
	if a.board.drawerWidth < 798 || a.board.drawerWidth > 802 {
		t.Fatalf("expected drawerWidth near 800 after widening, got %.1f", a.board.drawerWidth)
	}

	// 2. Drag far right to verify minimum width clamp (420px).
	handle, ok = tt.Find("调整详情面板宽度")
	if !ok {
		t.Fatalf("missing resize handle after widen")
	}
	startX = handle.X + handle.W/2
	tt.Press(ui.Point{X: startX, Y: midY}, 0)
	tt.MoveTo(ui.Point{X: winW - 50, Y: midY})
	tt.Release(ui.Point{X: winW - 50, Y: midY})
	tt.Frame()
	if a.board.drawerWidth != boardDrawerMinWidth {
		t.Fatalf("expected drawerWidth clamped to min %.1f, got %.1f", boardDrawerMinWidth, a.board.drawerWidth)
	}

	// 3. Drag far left to verify maximum width clamp (85% of winW).
	handle, ok = tt.Find("调整详情面板宽度")
	if !ok {
		t.Fatalf("missing resize handle after narrow")
	}
	startX = handle.X + handle.W/2
	tt.Press(ui.Point{X: startX, Y: midY}, 0)
	tt.MoveTo(ui.Point{X: 10, Y: midY})
	tt.Release(ui.Point{X: 10, Y: midY})
	tt.Frame()
	wantMax := clampBoardDrawerWidth(winW, winW)
	if a.board.drawerWidth != wantMax {
		t.Fatalf("expected drawerWidth clamped to max %.1f, got %.1f", wantMax, a.board.drawerWidth)
	}

	// 4. Double-click resize handle resets to default width (0 -> 50%).
	handle, ok = tt.Find("调整详情面板宽度")
	if !ok {
		t.Fatalf("missing resize handle before double click")
	}
	dblPt := ui.Point{X: handle.X + handle.W/2, Y: midY}
	tt.PressButton(dblPt, 0, 2)
	tt.ReleaseButton(dblPt, 0)
	tt.Frame()
	if a.board.drawerWidth != 0 {
		t.Fatalf("expected double-click to reset drawerWidth to 0, got %.1f", a.board.drawerWidth)
	}

	// 5. Session persistence and restore of BoardDrawerWidth.
	sessionPath, err := configFile("session.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"board_drawer_width":760,"repos":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded := loadSession()
	if loaded.BoardDrawerWidth != 760 {
		t.Fatalf("expected BoardDrawerWidth=760 from session.json, got %.1f", loaded.BoardDrawerWidth)
	}
	var restarted app
	restarted.applySharedSessionState(loaded)
	if restarted.board.drawerWidth != 760 {
		t.Fatalf("expected restored drawerWidth=760, got %.1f", restarted.board.drawerWidth)
	}
}

func TestBoardDrawerNoteMarkdownRenderingAndTaskToggle(t *testing.T) {
	withTempBoardConfig(t)
	_, created, err := boardAddTask("备注 Markdown 渲染测试", "", boardDoing, nil)
	if err != nil {
		t.Fatal(err)
	}
	noteMD := "### 阶段总结\n\n支持 **加粗** 和 `inline_code`\n\n```go\nfmt.Println(\"hello\")\n```\n\n- [ ] 待完成子项\n- [x] 已完成子项"
	if _, _, err := boardAddNote(created.ID, noteMD, "human", ""); err != nil {
		t.Fatal(err)
	}

	a := &app{
		showBoard: true,
		dispatch:  func(fn func()) { fn() },
	}
	a.ensureBoardLoaded()
	a.selectBoardTask(created.ID)

	tt := ui.NewTester(a.view, 1280, 1200)
	defer retireTester(tt)
	tt.Frame()

	// Verify Markdown syntax is rendered in the drawer (heading, inline bold/code, fenced code block with copy control, task list).
	for _, want := range []string{"阶段总结", "支持 加粗 和 inline_code", "Code, go", "fmt.Println(\"hello\")", "待完成子项", "已完成子项"} {
		if !tt.HasText(want) {
			t.Fatalf("expected rendered Markdown text %q in drawer, got %q", want, tt.Texts())
		}
	}

	// Toggle the unchecked task checkbox in the Markdown note and verify persistence.
	chk, ok := tt.AccessByRole(ui.RoleCheckBox, "待完成子项")
	if !ok {
		t.Fatalf("missing Markdown task checkbox in note: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: chk.Bounds.X + chk.Bounds.W/2, Y: chk.Bounds.Y + chk.Bounds.H/2})
	tt.Frame()

	bf, err := loadBoardFile()
	if err != nil || len(bf.Tasks) != 1 || len(bf.Tasks[0].Notes) != 1 {
		t.Fatalf("loadBoardFile: %+v err=%v", bf, err)
	}
	if !hasSubstr(bf.Tasks[0].Notes[0].Text, "- [x] 待完成子项") {
		t.Fatalf("expected toggled task checkbox persisted in note, got %q", bf.Tasks[0].Notes[0].Text)
	}

	// Unit tests for toggleMarkdownTaskLine edge cases.
	got, ok := toggleMarkdownTaskLine("1. [ ] ordered\r\n> - [x] quoted", 1, true)
	if !ok || got != "1. [x] ordered\r\n> - [x] quoted" {
		t.Fatalf("unexpected ordered CRLF toggle: ok=%v got=%q", ok, got)
	}
	got, ok = toggleMarkdownTaskLine(got, 2, false)
	if !ok || got != "1. [x] ordered\r\n> - [ ] quoted" {
		t.Fatalf("unexpected quoted toggle: ok=%v got=%q", ok, got)
	}
}

func TestBoardMarkdownOptionsAndCardExcerpt(t *testing.T) {
	opts := boardMarkdownOptions(nil)
	if opts.Theme == nil {
		t.Fatal("expected markdown theme")
	}
	// MyGo markdown.Theme spacing fields are in ems, not pixels.
	if opts.Theme.BlockSpacing >= 2 || opts.Theme.ItemSpacing >= 1 || opts.Theme.CodeBlockPadding >= 2 {
		t.Fatalf("markdown theme spacing looks like pixels instead of ems: block=%v item=%v codePad=%v",
			opts.Theme.BlockSpacing, opts.Theme.ItemSpacing, opts.Theme.CodeBlockPadding)
	}

	raw := "# 背景\n> 重点 **加粗** 与 `code`、~~废弃~~\n- 查看 [设计稿](https://example.com/spec) 和 ![草图](https://example.com/img.png)\n---\n```go\nfmt.Println(\"ok\")\n```"
	got := formatBoardCardExcerpt(raw)
	want := "背景 重点 加粗 与 code、废弃 查看 设计稿 和 草图 fmt.Println(\"ok\")"
	if got != want {
		t.Fatalf("formatBoardCardExcerpt mismatch:\n got: %q\nwant: %q", got, want)
	}
}

func TestBoardDrawerDescriptionMarkdownPreviewToggle(t *testing.T) {
	withTempBoardConfig(t)
	_, task, err := boardAddTask("描述预览", "## 验收标准\n- [ ] 检查 **加粗**\n- [x] 已完成", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{showBoard: true}
	a.ensureBoardLoaded()
	a.selectBoardTask(task.ID)

	tt := ui.NewTester(a.view, 1280, 820)
	defer retireTester(tt)
	tt.Frame()

	// Default stays editable so existing text-field workflows keep working.
	if _, ok := tt.AccessByRole(ui.RoleTextField, "任务描述"); !ok {
		t.Fatalf("expected description text field in default edit mode")
	}
	if err := tt.Click("预览"); err != nil {
		t.Fatalf("click description preview: %v", err)
	}
	tt.Frame()
	if !tt.HasText("验收标准") || !tt.HasText("编辑") {
		t.Fatalf("expected rendered markdown description in preview mode: %q", tt.Texts())
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("click back to edit: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, "任务描述"); !ok {
		t.Fatalf("expected description text field after toggling back to edit")
	}
}

func TestBoardDrawerSwitchTaskKeepsShellSteady(t *testing.T) {
	withTempBoardConfig(t)
	a := &app{showBoard: true, sidebarHidden: true, dispatch: func(func()) {}}
	a.ensureBoardLoaded()
	a.board.file.Tasks = []boardTask{
		{ID: "TASK-001", Title: "第一个任务", Status: boardTodo},
		{ID: "TASK-002", Title: "第二个任务", Status: boardTodo},
	}
	a.board.dataGen++

	tt := ui.NewTester(a.view, 1280, 760)
	defer retireTester(tt)
	tt.Frame()

	// Open Task 1 and let the initial slide-in transition settle.
	if err := tt.Click("第一个任务"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	settledHandle, ok := tt.Find("调整详情面板宽度")
	if !ok {
		t.Fatal("missing drawer resize handle after opening task 1")
	}

	// Switching to Task 2 must keep the drawer shell anchored in place every frame.
	if err := tt.Click("第二个任务"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("TASK-002") {
		t.Fatalf("expected drawer to switch to TASK-002")
	}
	for _, ms := range []int{0, 16, 16, 32, 60, 120} {
		if ms > 0 {
			tt.Advance(time.Duration(ms) * time.Millisecond)
			tt.Frame()
		}
		h, ok := tt.Find("调整详情面板宽度")
		if !ok {
			t.Fatal("missing drawer resize handle while switching tasks")
		}
		if h.X < settledHandle.X-1 || h.X > settledHandle.X+1 {
			t.Fatalf("board drawer shell shifted when switching task: want≈%.1f got=%.1f (at +%dms)", settledHandle.X, h.X, ms)
		}
	}
}
