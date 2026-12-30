package app

import (
	"slices"
	"testing"
	"time"

	prov "github.com/2fa0/xylring/internal/provenance"
	"github.com/egoist/mygo/ui"
)

func TestHistoryStatusBarSegmentsAndInteractions(t *testing.T) {
	tab := newTab(1, "/tmp/demo-app")
	tab.loaded = true
	aiID := tab.provenance.Intern(prov.Provenance{Agent: "Antigravity", Model: "test-model"})
	humanID := tab.provenance.Intern(prov.Provenance{Agent: "human"})
	tab.commits = []commit{
		{hash: perfHash(1), subject: "ai 1", prov: aiID},
		{hash: perfHash(2), subject: "ai 2", prov: aiID},
		{hash: perfHash(3), subject: "human 1", prov: humanID},
	}
	tab.lastFetch = time.Now().Add(-3 * time.Minute)
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 1200, 720)
	defer tt.Close()
	tt.Frame()

	for _, want := range []string{"3 条提交", "已加载全部", "AI 67%", "3 分钟前获取", formatShortcutDisplay("CmdOrCtrl+K")} {
		if !tt.HasText(want) {
			t.Fatalf("status bar missing %q; texts=%q", want, tt.Texts())
		}
	}

	tab.commits[0].prov = humanID
	tab.bumpCommitDataRev()
	tt.Frame()
	if !tt.HasText("AI 33%") {
		t.Fatalf("stale provenance after equal-length refresh: %q", tt.Texts())
	}

	tab.hasMore = true
	tab.manualFetchBusy = true
	tt.Frame()
	if !tt.HasText("加载更多") {
		t.Fatalf("expected 加载更多 when hasMore=true; texts=%q", tt.Texts())
	}
	if !tt.HasText("正在获取…") {
		t.Fatalf("expected 正在获取… when manualFetchBusy=true; texts=%q", tt.Texts())
	}

	if err := tt.Click(formatShortcutDisplay("CmdOrCtrl+K")); err != nil {
		t.Fatalf("click command palette chip: %v", err)
	}
	tt.Frame()
	if a.cmdPaletteState == nil {
		t.Fatal("clicking command palette chip did not open command palette")
	}
}

func TestHistoryStatusUnavailableActions(t *testing.T) {
	a, tab := dockerTestApp(t)
	defer tab.cancel()
	tab.loaded = true
	tab.err = "读取提交历史失败：demo"
	tt := ui.NewTester(a.view, 1100, 720)
	defer tt.Close()
	tt.Frame()
	if tt.HasText("已加载全部") || slices.Contains(tt.Texts(), "获取远程") {
		t.Fatalf("invalid actions: %q", tt.Texts())
	}
	n := 0
	for _, text := range tt.Texts() {
		if text == tab.err {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("expected one error: %q", tt.Texts())
	}
}

func TestHistoryStatusBudgetHasSingleAction(t *testing.T) {
	tab := newTab(1, "/home/alice/projects/demo-app")
	defer tab.cancel()
	tab.loaded, tab.hasMore = true, true
	tab.commits = []commit{{hash: perfHash(1), subject: "demo"}}
	tab.historyBytes = historyMemoryStep
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 1100, 720)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("继续加载") || tt.HasText("加载更多") {
		t.Fatalf("duplicate or missing continuation: %q", tt.Texts())
	}
	tab.historyBudget = 2 * historyMemoryStep
	tab.hasMore = false
	tt.Frame()
	if tt.HasText("继续加载") || !tt.HasText("已加载全部") {
		t.Fatalf("stale footer: %q", tt.Texts())
	}
}
