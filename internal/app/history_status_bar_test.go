package app

import (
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
	tt.Frame()

	for _, want := range []string{"3 条提交", "已加载全部", "AI 67%", "3 分钟前获取", formatShortcutDisplay("CmdOrCtrl+K")} {
		if !tt.HasText(want) {
			t.Fatalf("status bar missing %q; texts=%q", want, tt.Texts())
		}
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
