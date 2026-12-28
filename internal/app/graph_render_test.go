package app

import (
	"fmt"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestGraphLinesMeetAcrossRows(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			testGraphLinesMeetAcrossRows(t, dark)
		})
	}
}

func testGraphLinesMeetAcrossRows(t *testing.T, dark bool) {
	tab := newTab(1, "/tmp/graph-gap")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), parents: [][20]byte{hashN(2), hashN(3)}, subject: "merge", author: "A", when: 1700000000},
		{hash: hashN(2), parents: [][20]byte{hashN(4)}, subject: "left", author: "A", when: 1700000000},
		{hash: hashN(3), parents: [][20]byte{hashN(4)}, subject: "right", author: "A", when: 1700000000},
		{hash: hashN(4), subject: "base", author: "A", when: 1700000000},
	}
	for i := range tab.commits {
		tab.graph.add(&tab.commits[i])
	}
	tab.head = tab.commits[0].hash
	tab.selected = 0
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(a.view, 900, 500)
	tt.SetDark(dark)
	tt.Frame()
	img := tt.Image()
	if path := os.Getenv("GRAPH_PNG"); path != "" {
		if dark {
			path += ".dark.png"
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, img)
		f.Close()
	}
	header, ok := tt.Find("图谱")
	if !ok {
		t.Fatal("图谱列没有显示")
	}
	for i := 0; i < len(tab.commits)-1; i++ {
		row, _ := tt.Find(tab.commits[i].subject)
		next, _ := tt.Find(tab.commits[i+1].subject)
		boundary := int((row.Y + row.H/2 + next.Y + next.H/2) / 2)
		for _, s := range tab.commits[i].segs {
			if !s.bot {
				continue
			}
			// 表头格子从列的左边缘量起，图谱列的内容从 lanePad 处开始画。
			x := header.X + lanePad + laneGap/2 + float32(s.a)*laneGap
			if s.bend == 1 {
				x += float32(s.b-s.a) * laneGap / 2
			}
			for y := boundary - 1; y <= boundary; y++ {
				ink := false
				for px := int(x) - 2; px <= int(x)+2; px++ {
					r, g, b, _ := img.At(px, y).RGBA()
					ink = ink || max(r, g, b)-min(r, g, b) > 0x1800
				}
				if !ink {
					t.Fatalf("第 %d 行泳道 %d→%d 在行边界 y=%d 断开", i, s.a, s.b, y)
				}
			}
		}
	}
}

func TestWorktreeRowJoinsHeadLane(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			tab := newTab(1, "/tmp/graph-worktree")
			tab.loaded, tab.branch = true, "main"
			tab.commits = []commit{
				{hash: hashN(1), parents: [][20]byte{hashN(2), hashN(3)}, subject: "merge", author: "A", when: 1700000000},
				{hash: hashN(2), parents: [][20]byte{hashN(4)}, subject: "left", author: "A", when: 1700000000},
				{hash: hashN(3), parents: [][20]byte{hashN(4)}, subject: "right", author: "A", when: 1700000000},
				{hash: hashN(4), subject: "base", author: "A", when: 1700000000},
			}
			for i := range tab.commits {
				tab.graph.add(&tab.commits[i])
			}
			tab.head = tab.commits[0].hash
			a := &app{tabs: []*repoTab{tab}}
			tt := ui.NewTester(a.view, 900, 500)
			tt.SetDark(dark)
			tt.Frame()
			// 首屏里工作区行比提交晚一帧到达，只有它自己是新挂载的，
			// 已经画过的提交行不会被重建，行号却整体下移了一行。
			tab.worktreeCount = 1
			tab.worktreeFiles = []fileChange{{path: "a.go", indexStatus: 'M', workStatus: 'M'}}
			tab.publishCommitRows()
			// 只推进一帧，不改窗口尺寸：插入工作区行后已有 HEAD 行必须自己重绘并向上接线。
			tt.Frame()
			img := tt.Image()
			wt, ok := tt.Find(tr("未提交改动"))
			if !ok {
				t.Fatal("工作区行没有显示")
			}
			head, ok := tt.Find("merge")
			if !ok {
				t.Fatal("head 行没有显示")
			}
			header, ok := tt.Find(tr("图谱"))
			if !ok {
				t.Fatal("图谱列没有显示")
			}
			col, _, connected := tab.worktreeLane()
			if !connected {
				t.Fatal("工作区行没有连上 HEAD")
			}
			x := header.X + lanePad + laneGap/2 + float32(col)*laneGap
			// 只查两行之间的接缝，节点光晕本来就压在线上。
			for y := int(wt.Y+wt.H) - 4; y <= int(head.Y)+8; y++ {
				ink := false
				for px := int(x) - 2; px <= int(x)+2; px++ {
					r, g, b, _ := img.At(px, y).RGBA()
					ink = ink || max(r, g, b)-min(r, g, b) > 0x1800
				}
				if !ink {
					t.Fatalf("工作区行与 HEAD 行在 y=%d 断开", y)
				}
			}
			// 移除工作区行后，HEAD 行上方的连线也要在同一帧重绘中消失。
			tab.worktreeCount = 0
			tab.worktreeFiles = nil
			tab.publishCommitRows()
			tt.Frame()
			img = tt.Image()
			head, ok = tt.Find("merge")
			if !ok {
				t.Fatal("移除工作区行后 head 行没有显示")
			}
			header, ok = tt.Find(tr("图谱"))
			if !ok {
				t.Fatal("移除工作区行后图谱列没有显示")
			}
			x = header.X + lanePad + laneGap/2 + float32(tab.commits[0].nodeCol)*laneGap
			for y := int(head.Y) - 6; y <= int(head.Y); y++ {
				for px := int(x) - 2; px <= int(x)+2; px++ {
					r, g, b, _ := img.At(px, y).RGBA()
					if max(r, g, b)-min(r, g, b) > 0x1800 {
						t.Fatalf("移除工作区行后 HEAD 行上方 y=%d 仍残留连线", y)
					}
				}
			}
		})
	}
}

func TestGraphLaneBendsAreSmooth(t *testing.T) {
	for _, span := range []int{1, 3} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("lanes=%d/reverse=%t", span, reverse), func(t *testing.T) {
				a, b := 0, span
				if reverse {
					a, b = b, a
				}
				tt := ui.NewTester(func() {
					ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(r, style.RGB(255, 255, 255), 0)
						for half := uint8(1); half <= 2; half++ {
							row := ui.Rect{Y: float32(half-1) * 40, W: r.W, H: 40}
							path := lanePath(row, seg{a: a, b: b, bend: half})
							p.Clip(row, 0, func() { p.StrokePath(&path, graphStroke, style.RGB(0, 0, 0)) })
						}
					})
				}, 110, 80)
				tt.Frame()
				img := tt.Image()
				ink := func(x, y int) bool {
					r, _, _, _ := img.At(x, y).RGBA()
					return r < 0x8000
				}
				x0, x1 := laneCenter(ui.Rect{}, a), laneCenter(ui.Rect{}, b)
				if ink(int(x0), 40) || ink(int(x1), 40) {
					t.Fatal("转弯仍经过直角顶点")
				}
				if !ink(int(x0), 21) || !ink(int(x1), 58) {
					t.Fatal("曲线没有沿泳道竖直进出")
				}
				for y := 21; y < 60; y++ {
					pixels := 0
					for x := int(min(x0, x1)) - 2; x <= int(max(x0, x1))+2; x++ {
						if ink(x, y) {
							pixels++
						}
					}
					if pixels == 0 || pixels > 10 {
						t.Fatalf("y=%d 有 %d 个线条像素，曲线断开或出现水平段", y, pixels)
					}
				}
			})
		}
	}
}

func TestGraphReleaseRendering(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			tab := newTab(1, "/tmp/release-graph")
			tab.loaded, tab.branch = true, "master"
			tab.commits = releaseHistory()
			tab.refs = map[[20]byte][]refInfo{}
			for i := range tab.commits {
				tab.commits[i].author = "Ada"
				tab.commits[i].when = 1700000000
				tab.graph.add(&tab.commits[i])
				if i%3 == 0 && i < 12 {
					tab.refs[tab.commits[i].hash] = []refInfo{{name: fmt.Sprintf("v1-%d", i/3+1), kind: refTag}}
				}
			}
			tab.head = tab.commits[0].hash
			a := &app{tabs: []*repoTab{tab}}
			tt := ui.NewTester(a.view, 1200, 760)
			tt.SetDark(dark)
			tt.Frame()
			if !tt.HasText("标签 v1-1") || tt.HasText("🏷 v1-1") {
				t.Fatal("标签徽章应使用文字而不是图标")
			}
			if path := os.Getenv("GRAPH_PNG"); path != "" {
				f, err := os.Create(fmt.Sprintf("%s.releases-dark-%t.png", path, dark))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestGraphCrossingsAndNodeHalos(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			var background style.Color
			tt := ui.NewTester(func() {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
					// 主题色在绘制时才解析：style.Palette 是跟随主题的 token，
					// 直接读它的 R/G/B 得到的是 0。
					background = p.Theme().Background
					p.Fill(r, background, 0)
					for half := uint8(1); half <= 2; half++ {
						row := ui.Rect{Y: float32(half-1) * 40, W: r.W, H: 40}
						item := commit{nodeCol: 0, segs: []seg{
							{a: 1, b: 1, color: 1, top: true, bot: true},
							{a: 0, b: 2, color: 2, bend: half},
						}}
						p.Clip(row, 0, func() { paintCommit(p, row, &item, false, nil, background) })
					}
					for i, radius := range []float32{4.5, 5.5, 4.5} {
						x := float32(20 + i*30)
						p.Line(x, 85, x, 115, graphStroke, laneColor(0))
						paintGraphNode(p, x, 100, radius, laneColor(0), background, i == 2)
					}
				})
			}, 110, 120)
			tt.SetDark(dark)
			tt.Frame()
			img := tt.Image()
			near := func(x, y int, color style.Color) bool {
				r, g, b, _ := img.At(x, y).RGBA()
				delta := func(a, b int) int { return max(a-b, b-a) }
				return delta(int(r>>8), int(color.R)) < 25 && delta(int(g>>8), int(color.G)) < 25 && delta(int(b>>8), int(color.B)) < 25
			}
			x := int(laneCenter(ui.Rect{}, 1))
			if !near(x, 40, laneColor(2)) || !near(x, 25, laneColor(1)) {
				t.Fatal("短曲线没有从长泳道上方跨过")
			}
			if !near(x, 42, background) {
				t.Fatal("交叉处没有背景色衬底")
			}
			if !near(23, 100, laneColor(0)) || !near(54, 100, laneColor(0)) {
				t.Fatal("普通节点或引用节点的半径不足")
			}
			if !near(20, 105, background) || !near(50, 106, background) {
				t.Fatal("节点没有背景色外圈")
			}
			if !near(80, 100, background) || !near(83, 100, laneColor(0)) {
				t.Fatal("合并节点没有空心描边")
			}
		})
	}
}

func TestGraphSidebarClosedSpacing(t *testing.T) {
	tab := newTab(1, "/tmp/graph-closed-gap")
	tab.loaded = true
	tab.branch = "main"
	tab.commits = []commit{
		{hash: hashN(1), subject: "commit-spacing-check", author: "A", when: 1700000000},
	}
	tab.graph.add(&tab.commits[0])
	tab.head = tab.commits[0].hash

	a := &app{
		tabs:          []*repoTab{tab},
		sidebarHidden: true,
	}

	tt := ui.NewTester(a.view, 900, 500)
	tt.Frame()
	defer retireTester(tt)

	header, ok := tt.Find("图谱")
	if !ok {
		t.Fatal("未找到图谱列头")
	}
	if header.X < 12 {
		t.Fatalf("关闭侧栏后图谱列过于靠近边框: X = %v, want >= 12", header.X)
	}

	row, ok := tt.Find("commit-spacing-check")
	if !ok {
		t.Fatal("未找到提交行")
	}
	if row.X < 12 {
		t.Fatalf("关闭侧栏后提交行过于靠近边框: X = %v, want >= 12", row.X)
	}
}

// 节点往右的引导点线要淡、要断；父提交缺席时的短桩必须是虚线。
func TestGraphGuideLineAndBoundaryStub(t *testing.T) {
	var background style.Color
	tt := ui.NewTester(func() {
		background = style.Palette.Background
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, background, 0)
			item := commit{nodeCol: 0, segs: []seg{
				{a: 0, b: 0, dash: true},
				{a: 1, b: 1, top: true, bot: true, color: 1},
			}}
			p.Clip(r, 0, func() { paintCommit(p, r, &item, false, nil, background) })
		})
	}, 120, 40)
	tt.Frame()
	img := tt.Image()
	chroma := func(x, y int) uint32 {
		r, g, b, _ := img.At(x, y).RGBA()
		return max(r, g, b) - min(r, g, b)
	}
	// 引导点线：节点右侧到列尾之间断续出现，段数远多于一条实线。
	mid, runs, prev := 20, 0, false
	for x := 28; x < 118; x++ {
		ink := chroma(x, mid) > 0x800
		if ink && !prev {
			runs++
		}
		prev = ink
	}
	if runs < 4 {
		t.Fatalf("节点右侧只有 %d 段线，引导线不是点线", runs)
	}
	// 短桩：节点下方的同一条竖直线上有墨也有空隙。
	ink, gap := 0, 0
	for y := mid + 8; y < 36; y++ {
		if chroma(int(laneCenter(ui.Rect{}, 0)), y) > 0x800 {
			ink++
		} else {
			gap++
		}
	}
	if ink == 0 || gap == 0 {
		t.Fatalf("缺失父提交的短桩不是虚线：墨 %d 像素，空隙 %d 像素", ink, gap)
	}
}

// 搜索只返回匹配的提交，父提交都在结果集外面：图谱要照画，缺失的父边画成虚线短桩。
func TestFilteredHistoryKeepsGraphWithStubs(t *testing.T) {
	tab := newTab(1, "/tmp/graph-filtered")
	tab.loaded, tab.branch = true, "main"
	tab.query.term = "fix"
	cs := []commit{
		{hash: hashN(1), parents: [][20]byte{hashN(9)}, subject: "fix-one", author: "A", when: 1700000000},
		{hash: hashN(2), parents: [][20]byte{hashN(3), hashN(10)}, subject: "fix-two", author: "A", when: 1700000000},
		{hash: hashN(3), parents: [][20]byte{hashN(11)}, subject: "fix-three", author: "A", when: 1700000000},
	}
	a := &app{tabs: []*repoTab{tab}}
	installHistoryForTest(a, tab, repoMeta{}, cs, -1)
	tab.head = tab.commits[0].hash
	if tab.graph.lanes() != 1 {
		t.Fatalf("过滤历史占了 %d 条泳道", tab.graph.lanes())
	}

	tt := ui.NewTester(a.view, 900, 500)
	tt.Frame()
	defer retireTester(tt)
	img := tt.Image()
	chroma := func(x, y int) uint32 {
		r, g, b, _ := img.At(x, y).RGBA()
		return max(r, g, b) - min(r, g, b)
	}
	refsHeader, ok1 := tt.Find("引用")
	graphHeader, ok2 := tt.Find("图谱")
	if !ok1 || !ok2 {
		t.Fatal("未找到引用或图谱列头")
	}
	refsW := graphHeader.X - refsHeader.X
	// fix-two 的第一父提交也在结果集里，它下面是实线；另外两行只有虚线短桩。
	for subject, dashed := range map[string]bool{"fix-one": true, "fix-two": false, "fix-three": true} {
		row, ok := tt.Find(subject)
		if !ok {
			t.Fatalf("未找到行 %q", subject)
		}
		x := int(row.X + refsW + lanePad + laneGap/2)
		mid := int(row.Y + row.H/2)
		ink, gap := 0, 0
		for y := mid + 8; y < int(row.Y+row.H)-2; y++ {
			if chroma(x, y) > 0x800 {
				ink++
			} else {
				gap++
			}
		}
		if ink == 0 {
			t.Fatalf("行 %q 没有画出父边", subject)
		}
		if dashed && gap == 0 {
			t.Fatalf("行 %q 的父边不是虚线短桩：墨 %d 像素，空隙 %d 像素", subject, ink, gap)
		}
		if !dashed && gap > 0 {
			t.Fatalf("行 %q 与下一行的父链断了：墨 %d 像素，空隙 %d 像素", subject, ink, gap)
		}
	}
}

func TestCommitTableReflowsAfterColumnResizeAndClosingInspector(t *testing.T) {
	tab := newTab(1, "/tmp/graph-column-reflow")
	tab.loaded, tab.branch = true, "main"
	tab.commits = []commit{
		{hash: hashN(1), subject: "feat: keep subject flexible", author: "alice", when: 1700000000},
		{hash: hashN(2), parents: [][20]byte{hashN(1)}, subject: "modify document", author: "alice", when: 1700000000},
	}
	p := tab.provenance.Intern(provenance{Agent: "Codex", Model: "gpt-5-codex"})
	tab.commits[0].prov = p
	tab.commits[1].prov = p
	for i := range tab.commits {
		tab.graph.add(&tab.commits[i])
	}
	tab.head = tab.commits[0].hash

	a := &app{tabs: []*repoTab{tab}, sidebarHidden: true, refsInline: true}
	tt := ui.NewTester(a.view, 1440, 900)
	defer retireTester(tt)
	tt.Frame()

	initialHashHdr, ok := tt.Find("哈希")
	if !ok {
		t.Fatal("未找到哈希列头")
	}

	if err := tt.Click("modify document"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// 拖动年轮列右边缘改宽，会连带把前方的 subject 写入 Columns.Widths。
	dateHdr, ok := tt.Find("日期")
	if !ok {
		t.Fatal("未找到日期列头")
	}
	// 表头格子的左边缘就是它所在列的左边缘，拖拽点落在条目列右边缘 8px 宽的
	// 缩放热区内。
	dragX, dragY := dateHdr.X-4, dateHdr.Y+dateHdr.H/2
	tt.Press(ui.Point{X: dragX, Y: dragY}, 0)
	tt.MoveTo(ui.Point{X: dragX - 46, Y: dragY})
	tt.Release(ui.Point{X: dragX - 46, Y: dragY})
	tt.Frame()

	provW, ok := tab.list.columnLayout().Widths["provenance"]
	if !ok || provW >= 220 {
		t.Fatalf("拖动后年轮列宽未生效: widths=%v", tab.list.columnLayout().Widths)
	}

	if err := tt.Click("关闭详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if _, frozen := tab.list.columnLayout().Widths["subject"]; frozen {
		t.Fatalf("关闭右侧详情栏后 subject 仍被定宽锁死: widths=%v", tab.list.columnLayout().Widths)
	}
	if got := tab.list.columnLayout().Widths["provenance"]; got != provW {
		t.Fatalf("用户调整过的年轮列宽丢失: got=%v want=%v", got, provW)
	}
	closedHashHdr, ok := tt.Find("哈希")
	if !ok {
		t.Fatal("关闭详情后未找到哈希列头")
	}
	if closedHashHdr.X < initialHashHdr.X-2 || closedHashHdr.X > initialHashHdr.X+2 {
		t.Fatalf("关闭右侧详情栏后表格右侧仍留白: closedHashHdr.X=%v want≈%v", closedHashHdr.X, initialHashHdr.X)
	}

	// 在全宽状态下再次拖动年轮列，确认 subject 重新被写进 Widths 后，
	// 再次打开右侧面板仍能释放回弹性以适配较窄主区域。
	closedDateHdr, ok := tt.Find("日期")
	if !ok {
		t.Fatal("关闭详情后未找到日期列头")
	}
	dragX2, dragY2 := closedDateHdr.X-4, closedDateHdr.Y+closedDateHdr.H/2
	tt.Press(ui.Point{X: dragX2, Y: dragY2}, 0)
	tt.MoveTo(ui.Point{X: dragX2 + 20, Y: dragY2})
	tt.Release(ui.Point{X: dragX2 + 20, Y: dragY2})
	tt.Frame()
	if _, frozen := tab.list.columnLayout().Widths["subject"]; !frozen {
		t.Fatalf("关闭详情后拖动年轮列未记录 subject 宽度: widths=%v", tab.list.columnLayout().Widths)
	}
	provW2 := tab.list.columnLayout().Widths["provenance"]

	if err := tt.Click("modify document"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if _, frozen := tab.list.columnLayout().Widths["subject"]; frozen {
		t.Fatalf("再次打开右侧详情栏后 subject 仍被定宽锁死: widths=%v", tab.list.columnLayout().Widths)
	}
	if got := tab.list.columnLayout().Widths["provenance"]; got != provW2 {
		t.Fatalf("再次打开详情后用户调整过的年轮列宽丢失: got=%v want=%v", got, provW2)
	}
	reopenedHashHdr, ok := tt.Find("哈希")
	if !ok {
		t.Fatal("再次打开详情后未找到哈希列头")
	}
	if reopenedHashHdr.X >= closedHashHdr.X-200 {
		t.Fatalf("再次打开右侧详情栏后表格未收缩适配: reopened=%v closed=%v", reopenedHashHdr.X, closedHashHdr.X)
	}
}
