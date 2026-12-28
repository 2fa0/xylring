package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMotionTokensStayQuiet(t *testing.T) {
	if motionColor != 120*time.Millisecond || motionPane != 180*time.Millisecond {
		t.Fatal("hover and pane transitions should retain their short durations")
	}
	for _, tc := range []struct {
		name   string
		motion style.Attr
	}{
		{"page fade", fadeEnter()},
		{"file inspector", inspectFilesMotion(false)},
		{"diff file list", inspectFilesMotion(true)},
		{"diff pane", diffPaneMotion()},
		{"history pane", historyPaneMotion()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var show *ui.Signal[bool]
			tt := ui.NewTester(func() {
				show = ui.NewSignal(false)
				ui.Show(show.Get, func() { ui.Text("pane").Style(tc.motion) })
			}, 320, 160)
			defer tt.Close()
			show.Set(true)
			tt.Frame()
			if !tt.FrameRequested() {
				t.Fatal("pane did not animate in")
			}
			tt.Advance(time.Second)
			if !tt.HasText("pane") || tt.FrameRequested() {
				t.Fatal("pane did not settle")
			}
		})
	}
}

func TestHomeGraphSwitchKeepsLabels(t *testing.T) {
	tab := newTab(1, "/tmp/work/myrepo")
	tab.loaded = true
	tab.branch = "main"
	a := &app{tabs: []*repoTab{tab}, showHome: true, recent: []string{"/tmp/work/myrepo"}}
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if !tt.HasText("最近的仓库") {
		t.Fatalf("home faded away: %q", tt.Texts())
	}
	a.showHome = false
	a.updateWindowPage()
	tt.Frame()
	if !tt.HasText("图谱") && !tt.HasText("仓库") {
		t.Fatalf("graph page missing after fade-in: %q", tt.Texts())
	}
}

func TestBoardAndAnnualSwitchKeepSidebarStable(t *testing.T) {
	withTempBoardConfig(t)
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "demo")
	tab := newTab(1, dir)
	defer tab.cancel()
	tab.loaded = true
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1100, 740)
	defer retireTester(tt)
	defer a.annual.close()
	tt.Frame()

	boardBefore, ok := tt.AccessByRole(ui.RoleButton, "看板")
	if !ok {
		t.Fatal("missing board sidebar button")
	}
	annualBefore, ok := tt.AccessByRole(ui.RoleButton, "我的编程年轮")
	if !ok {
		t.Fatal("missing annual sidebar button")
	}

	if err := tt.Click("看板"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.showBoard || a.annual.open {
		t.Fatalf("expected board active, showBoard=%v annual=%v", a.showBoard, a.annual.open)
	}
	boardOnBoard, ok := tt.AccessByRole(ui.RoleButton, "看板")
	if !ok {
		t.Fatal("missing board button after click")
	}
	if boardOnBoard.Bounds != boardBefore.Bounds {
		t.Fatalf("board button shifted on click: before=%+v after=%+v", boardBefore.Bounds, boardOnBoard.Bounds)
	}

	if err := tt.Click("我的编程年轮"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.annual.open || a.showBoard {
		t.Fatalf("expected annual active, showBoard=%v annual=%v", a.showBoard, a.annual.open)
	}
	annualOnAnnual, ok := tt.AccessByRole(ui.RoleButton, "我的编程年轮")
	if !ok {
		t.Fatal("missing annual button after click")
	}
	if annualOnAnnual.Bounds != annualBefore.Bounds {
		t.Fatalf("annual button shifted on click: before=%+v after=%+v", annualBefore.Bounds, annualOnAnnual.Bounds)
	}

	// Switching back from annual to board should not publish an intermediate graph page.
	if err := tt.Click("看板"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.showBoard || a.annual.open {
		t.Fatalf("expected board active on return, showBoard=%v annual=%v", a.showBoard, a.annual.open)
	}
}
