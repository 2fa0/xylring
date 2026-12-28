package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCommitTableHeaderMenuTogglesAndResetsColumns(t *testing.T) {
	h := hashN(1)
	tab := newTab(1, "/work/demo-app")
	tab.loaded = true
	tab.head = h
	tab.commits = []commit{
		{
			hash:    h,
			subject: "feat: customize commit columns",
			author:  "alice",
			when:    time.Now().Unix(),
		},
	}
	tab.commits[0].prov = tab.provenance.Intern(provenance{Agent: "Codex", Model: "gpt-5-codex"})
	tab.refs = map[[20]byte][]refInfo{h: {{kind: refBranch, name: "main"}}}
	tab.graph.add(&tab.commits[0])

	a := &app{
		tabs:          []*repoTab{tab},
		active:        0,
		sidebarHidden: true,
		dispatch:      func(func()) {},
	}
	tt := ui.NewTester(a.view, 1200, 500)
	defer retireTester(tt)
	tt.Frame()

	for _, want := range []string{"引用", "图谱", "描述", "年轮", "日期", "作者", "哈希"} {
		if !tt.HasText(want) {
			t.Fatalf("expected default column header %q, got %q", want, tt.Texts())
		}
	}

	// 右键表头可隐藏作者列。
	tt.RightClick("日期")
	menu := tt.Menu()
	for _, want := range []string{"引用", "图谱", "描述", "年轮", "日期", "作者", "哈希", "恢复默认列"} {
		if !slices.Contains(menu, want) {
			t.Fatalf("header menu missing %q: %q", want, menu)
		}
	}
	if err := tt.ChooseMenuItem("作者"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(tt.Texts(), "作者") || tt.HasText("alice") {
		t.Fatalf("expected author column hidden, got %q", tt.Texts())
	}

	// 显式隐藏年轮列后，行内年轮徽章也一并隐藏。
	tt.RightClick("日期")
	if err := tt.ChooseMenuItem("年轮"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(tt.Texts(), "年轮") || tt.HasText("◎ Codex · GPT-5 Codex") || tt.HasText("◎ Codex") {
		t.Fatalf("expected provenance column and inline pill hidden, got %q", tt.Texts())
	}

	// 恢复默认列后重新显示所有默认列。
	tt.RightClick("日期")
	if err := tt.ChooseMenuItem("恢复默认列"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("作者") || !tt.HasText("alice") || !slices.Contains(tt.Texts(), "年轮") {
		t.Fatalf("expected reset to restore author and provenance columns, got %q", tt.Texts())
	}
}

func TestCommitTableHeaderMenuOverridesNarrowAutoHide(t *testing.T) {
	h := hashN(2)
	tab := newTab(1, "/work/demo-app")
	tab.loaded = true
	tab.head = h
	tab.commits = []commit{
		{
			hash:    h,
			subject: "fix: narrow display columns",
			author:  "alice",
			when:    time.Now().Unix(),
		},
	}
	tab.graph.add(&tab.commits[0])

	a := &app{
		tabs:          []*repoTab{tab},
		active:        0,
		sidebarHidden: true,
		dispatch:      func(func()) {},
	}
	// 500px < 560px: 默认隐藏哈希列，保留日期列。
	tt := ui.NewTester(a.view, 500, 400)
	defer retireTester(tt)
	tt.Frame()
	if tt.HasText("哈希") {
		t.Fatalf("expected hash column auto-hidden at 500px, got %q", tt.Texts())
	}

	// 通过右键表头强制开启哈希列，即使在窄屏也保持显示。
	tt.RightClick("日期")
	if err := tt.ChooseMenuItem("哈希"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("哈希") || !tt.HasText(shortHash(h)) {
		t.Fatalf("expected explicitly enabled hash column visible at 500px, got %q", tt.Texts())
	}
}

func TestSessionPersistsCommitColumnVisibility(t *testing.T) {
	config := t.TempDir()
	old := userConfigDir
	userConfigDir = func() (string, error) { return config, nil }
	defer func() { userConfigDir = old }()

	tab := newTab(1, "/work/demo-app")
	a := newApp()
	a.tabs = []*repoTab{tab}
	a.persist = true
	a.sessionReady = true
	a.setCommitColumnVisible("author", false)
	a.setCommitColumnVisible("hash", true)
	a.queueSession()
	close(a.sessionWrites)
	a.sessionWrites = nil
	<-a.sessionDone

	restored := newApp()
	if v, ok := restored.commitColVisibility["author"]; !ok || v {
		t.Fatalf("expected restored author=false, got %+v", restored.commitColVisibility)
	}
	if v, ok := restored.commitColVisibility["hash"]; !ok || !v {
		t.Fatalf("expected restored hash=true, got %+v", restored.commitColVisibility)
	}
	// sanitizeCommitColumnVisibility drops unknown keys and required subject column.
	cleaned := sanitizeCommitColumnVisibility(map[string]bool{
		"subject": false,
		"unknown": false,
		"date":    false,
	})
	if len(cleaned) != 1 || cleaned["date"] {
		t.Fatalf("unexpected sanitized visibility map: %+v", cleaned)
	}
}

func TestProvenanceColumnHiddenWhenNoCommitHasProvenanceAndToggleable(t *testing.T) {
	h := hashN(3)
	tab := newTab(1, "/work/demo-empty-ring")
	tab.loaded = true
	tab.head = h
	tab.ring.status = "已开启（v1）"
	// 即使 provenance 池曾经 intern 过记录，只要当前提交列表一条都没有，也不默认展示。
	_ = tab.provenance.Intern(provenance{Agent: "Codex", Model: "gpt-5-codex"})
	tab.commits = []commit{
		{
			hash:    h,
			subject: "chore: no ai trailer yet",
			author:  "alice",
			when:    time.Now().Unix(),
		},
	}
	tab.graph.add(&tab.commits[0])

	a := &app{
		tabs:          []*repoTab{tab},
		active:        0,
		sidebarHidden: true,
		dispatch:      func(func()) {},
	}
	tt := ui.NewTester(a.view, 1200, 500)
	defer retireTester(tt)
	tt.Frame()

	if slices.Contains(tt.Texts(), "年轮") {
		t.Fatalf("expected provenance column hidden when no commit has provenance, got %q", tt.Texts())
	}

	// 右键表头仍可随时手动开启年轮列。
	tt.RightClick("日期")
	if !slices.Contains(tt.Menu(), "年轮") {
		t.Fatalf("expected header menu to include 年轮 even when default hidden: %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("年轮"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Texts(), "年轮") {
		t.Fatalf("expected manually enabled provenance column visible, got %q", tt.Texts())
	}

	// 恢复默认列后再次隐藏。
	tt.RightClick("日期")
	if err := tt.ChooseMenuItem("恢复默认列"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(tt.Texts(), "年轮") {
		t.Fatalf("expected reset to hide provenance column again, got %q", tt.Texts())
	}
}

func TestCommitColumnVisibilityIsPerProjectAndPersists(t *testing.T) {
	config := t.TempDir()
	old := userConfigDir
	userConfigDir = func() (string, error) { return config, nil }
	defer func() { userConfigDir = old }()

	hA, hB := hashN(10), hashN(11)
	tabA := newTab(1, "/work/project-a")
	tabA.loaded = true
	tabA.head = hA
	tabA.commits = []commit{{hash: hA, subject: "feat: a", author: "alice", when: time.Now().Unix()}}
	tabA.commits[0].prov = tabA.provenance.Intern(provenance{Agent: "Codex", Model: "gpt-5-codex"})
	tabA.graph.add(&tabA.commits[0])

	tabB := newTab(2, "/work/project-b")
	tabB.loaded = true
	tabB.head = hB
	tabB.commits = []commit{{hash: hB, subject: "feat: b", author: "bob", when: time.Now().Unix()}}
	tabB.commits[0].prov = tabB.provenance.Intern(provenance{Agent: "Codex", Model: "gpt-5-codex"})
	tabB.graph.add(&tabB.commits[0])

	a := newApp()
	a.tabs = []*repoTab{tabA, tabB}
	a.active = 0
	a.sidebarHidden = true
	a.persist = true
	a.sessionReady = true

	// 在项目 A 中隐藏年轮和作者，不应影响项目 B。
	a.setCommitColumnVisibleFor(tabA, "provenance", false)
	a.setCommitColumnVisibleFor(tabA, "author", false)
	a.setCommitColumnVisibleFor(tabB, "hash", false)

	var colsA, colsB []ui.TableColumn
	tt := ui.NewTester(func() {
		colsA = a.commitColumns(tabA)
		colsB = a.commitColumns(tabB)
	}, 1200, 500)
	defer retireTester(tt)
	tt.Frame()
	hasCol := func(cols []ui.TableColumn, id string) bool {
		return slices.ContainsFunc(cols, func(c ui.TableColumn) bool { return c.ID == id })
	}
	if hasCol(colsA, "provenance") || hasCol(colsA, "author") {
		t.Fatalf("expected project A to hide provenance and author: %+v", colsA)
	}
	if !hasCol(colsB, "provenance") || !hasCol(colsB, "author") || hasCol(colsB, "hash") {
		t.Fatalf("expected project B to keep provenance/author and hide hash: %+v", colsB)
	}

	// 验证会话持久化按项目保存。
	a.queueSession()
	close(a.sessionWrites)
	a.sessionWrites = nil
	<-a.sessionDone

	restored := newApp()
	if got := restored.repoCommitColVisibility["/work/project-a"]; got == nil {
		t.Fatalf("missing restored overrides for project A: %+v", restored.repoCommitColVisibility)
	} else {
		if v, ok := got["provenance"]; !ok || v {
			t.Fatalf("expected project A provenance=false, got %+v", got)
		}
		if v, ok := got["author"]; !ok || v {
			t.Fatalf("expected project A author=false, got %+v", got)
		}
	}
	if got := restored.repoCommitColVisibility["/work/project-b"]; got == nil {
		t.Fatalf("missing restored overrides for project B: %+v", restored.repoCommitColVisibility)
	} else if v, ok := got["hash"]; !ok || v {
		t.Fatalf("expected project B hash=false, got %+v", got)
	}

	// 重置项目 A 不影响项目 B。
	a.resetCommitColumns(tabA)
	if len(a.repoCommitColVisibility["/work/project-a"]) != 0 {
		t.Fatalf("expected project A overrides cleared, got %+v", a.repoCommitColVisibility)
	}
	if got := a.repoCommitColVisibility["/work/project-b"]; got == nil {
		t.Fatalf("expected project B overrides preserved, got %+v", a.repoCommitColVisibility)
	} else if v, ok := got["hash"]; !ok || v {
		t.Fatalf("expected project B hash=false preserved, got %+v", got)
	}
}
