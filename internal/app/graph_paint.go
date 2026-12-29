package app

import (
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func parsePalette(s string) ([]style.Color, error) {
	var colors []style.Color
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimPrefix(strings.TrimSpace(part), "#")
		b, err := hex.DecodeString(part)
		if err != nil || len(b) != 3 {
			return nil, fmt.Errorf("图谱颜色须为逗号分隔的 #RRGGBB")
		}
		colors = append(colors, style.RGBA(b[0], b[1], b[2], 1))
	}
	if len(colors) == 0 {
		return nil, fmt.Errorf("没有可用的图谱颜色")
	}
	return colors, nil
}

type commitColumnSpec struct {
	col            ui.TableColumn
	defaultVisible bool
}

func validCommitColumnID(id string) bool {
	switch id {
	case "refs", "graph", "provenance", "date", "author", "hash":
		return true
	default:
		return false
	}
}

func sanitizeCommitColumnVisibility(src map[string]bool) map[string]bool {
	if len(src) == 0 {
		return nil
	}
	var out map[string]bool
	for id, visible := range src {
		if !validCommitColumnID(id) {
			continue
		}
		if out == nil {
			out = make(map[string]bool, len(src))
		}
		out[id] = visible
	}
	return out
}

func sanitizeRepoCommitColumnVisibility(src map[string]map[string]bool) map[string]map[string]bool {
	if len(src) == 0 {
		return nil
	}
	var out map[string]map[string]bool
	for path, cols := range src {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		cleaned := sanitizeCommitColumnVisibility(cols)
		if len(cleaned) == 0 {
			continue
		}
		if out == nil {
			out = make(map[string]map[string]bool, len(src))
		}
		out[path] = cleaned
	}
	return out
}

func cloneRepoCommitColumns(src map[string]map[string]bool) map[string]map[string]bool {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]bool, len(src))
	for path, cols := range src {
		if len(cols) > 0 {
			out[path] = maps.Clone(cols)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func repoCommitColumnsEqual(a, b map[string]map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for path, colsA := range a {
		colsB, ok := b[path]
		if !ok || !maps.Equal(colsA, colsB) {
			return false
		}
	}
	return true
}

func (t *repoTab) hasCommitProvenance() bool {
	if t == nil || !t.provenance.HasAny() {
		return false
	}
	for i := range t.commits {
		if t.commits[i].prov != 0 {
			return true
		}
	}
	return false
}

func (a *app) commitColumnOverrideFor(tab *repoTab, id string) (visible bool, explicitlySet bool) {
	if tab != nil && tab.path != "" {
		if cols := a.repoCommitColVisibility[tab.path]; cols != nil {
			if v, ok := cols[id]; ok {
				return v, true
			}
		}
	}
	if v, ok := a.commitColVisibility[id]; ok {
		return v, true
	}
	return false, false
}

func (a *app) commitColumnVisible(id string, defaultVisible bool) bool {
	return a.commitColumnVisibleFor(nil, id, defaultVisible)
}

func (a *app) commitColumnVisibleFor(tab *repoTab, id string, defaultVisible bool) bool {
	if id == "subject" {
		return true
	}
	if v, ok := a.commitColumnOverrideFor(tab, id); ok {
		return v
	}
	return defaultVisible
}

func (a *app) isCommitColumnExplicitlyHidden(id string) bool {
	return a.isCommitColumnExplicitlyHiddenFor(nil, id)
}

func (a *app) isCommitColumnExplicitlyHiddenFor(tab *repoTab, id string) bool {
	v, ok := a.commitColumnOverrideFor(tab, id)
	return ok && !v
}

func (a *app) hasCommitColumnOverrides(tab *repoTab) bool {
	if tab != nil && tab.path != "" && len(a.repoCommitColVisibility[tab.path]) > 0 {
		return true
	}
	return len(a.commitColVisibility) > 0
}

func (a *app) setCommitColumnVisible(id string, visible bool) {
	a.setCommitColumnVisibleFor(nil, id, visible)
}

func (a *app) setCommitColumnVisibleFor(tab *repoTab, id string, visible bool) {
	defer a.updateWindowPage()
	if !validCommitColumnID(id) {
		return
	}
	if tab != nil && tab.path != "" {
		if a.repoCommitColVisibility == nil {
			a.repoCommitColVisibility = make(map[string]map[string]bool)
		}
		if a.repoCommitColVisibility[tab.path] == nil {
			a.repoCommitColVisibility[tab.path] = make(map[string]bool)
		}
		a.repoCommitColVisibility[tab.path][id] = visible
		a.sessionDirty = true
		return
	}
	if a.commitColVisibility == nil {
		a.commitColVisibility = make(map[string]bool)
	}
	a.commitColVisibility[id] = visible
	a.sessionDirty = true
}

func (a *app) resetCommitColumns(tab *repoTab) {
	defer a.updateWindowPage()
	if tab != nil && tab.path != "" && len(a.repoCommitColVisibility[tab.path]) > 0 {
		delete(a.repoCommitColVisibility, tab.path)
		if len(a.repoCommitColVisibility) == 0 {
			a.repoCommitColVisibility = nil
		}
	}
	a.commitColVisibility = nil
	if tab != nil {
		tab.list.setLayout(ui.TableLayout{})
	}
	a.sessionDirty = true
}

func (a *app) commitColumnSpecs(tab *repoTab) []commitColumnSpec {
	mainW := a.commitTableWidth(tab)
	narrow := mainW > 0 && mainW < 700
	hideHash := mainW > 0 && mainW < 560
	hideAuthor := mainW > 0 && mainW < 480
	hideDate := mainW > 0 && mainW < 390
	showProv := tab != nil && tab.hasCommitProvenance()
	provDefault := !narrow && showProv
	provVisible := a.commitColumnVisibleFor(tab, "provenance", provDefault)
	showGraph := tab == nil || tab.query.filePath == ""
	lanes := 1
	if tab != nil {
		lanes = tab.graph.lanes()
	}

	specs := make([]commitColumnSpec, 0, 7)
	add := func(col ui.TableColumn, defaultVisible bool) {
		specs = append(specs, commitColumnSpec{col: col, defaultVisible: defaultVisible})
	}

	if narrow {
		if a.refsInline {
			if showGraph {
				add(ui.TableColumn{ID: "graph", Title: tr("图谱"), Width: graphWidth(lanes), MinWidth: 56}, true)
			}
			add(ui.TableColumn{ID: "subject", Title: tr("描述 / 引用"), MinWidth: 160}, true)
			add(ui.TableColumn{ID: "provenance", Title: tr("年轮"), Width: 156, MinWidth: 110}, false)
			add(ui.TableColumn{ID: "date", Title: tr("日期"), Width: 128, MinWidth: 100}, !hideDate)
			add(ui.TableColumn{ID: "author", Title: tr("作者"), Width: 96, MinWidth: 60}, !hideAuthor)
			add(ui.TableColumn{ID: "hash", Title: tr("哈希"), Width: 84, MinWidth: 70}, !hideHash)
			return specs
		}
		add(ui.TableColumn{ID: "refs", Title: tr("引用"), Width: 132, MinWidth: 128}, true)
		if showGraph {
			add(ui.TableColumn{ID: "graph", Title: tr("图谱"), Width: graphWidth(lanes), MinWidth: 56}, true)
		}
		add(ui.TableColumn{ID: "subject", Title: tr("描述"), MinWidth: 116}, true)
		add(ui.TableColumn{ID: "provenance", Title: tr("年轮"), Width: 156, MinWidth: 110}, false)
		add(ui.TableColumn{ID: "date", Title: tr("日期"), Width: 112, MinWidth: 92}, !hideDate)
		add(ui.TableColumn{ID: "author", Title: tr("作者"), Width: 72, MinWidth: 56}, !hideAuthor)
		add(ui.TableColumn{ID: "hash", Title: tr("哈希"), Width: 72, MinWidth: 64}, !hideHash)
		return specs
	}

	if a.refsInline {
		if showGraph {
			add(ui.TableColumn{ID: "graph", Title: tr("图谱"), Width: graphWidth(lanes), MinWidth: 56}, true)
		}
		add(ui.TableColumn{ID: "subject", Title: tr("描述 / 引用"), MinWidth: 200}, true)
		add(ui.TableColumn{ID: "provenance", Title: tr("年轮"), Width: 228, MinWidth: 130}, provDefault)
		if provVisible {
			add(ui.TableColumn{ID: "date", Title: tr("日期"), Width: 144, MinWidth: 120}, true)
			add(ui.TableColumn{ID: "author", Title: tr("作者"), Width: 108, MinWidth: 80}, true)
			add(ui.TableColumn{ID: "hash", Title: tr("哈希"), Width: 112, MinWidth: 88}, true)
			return specs
		}
		add(ui.TableColumn{ID: "date", Title: tr("日期"), Width: 172, MinWidth: 128}, true)
		add(ui.TableColumn{ID: "author", Title: tr("作者"), Width: 156, MinWidth: 96}, true)
		add(ui.TableColumn{ID: "hash", Title: tr("哈希"), Width: 120, MinWidth: 96}, true)
		return specs
	}

	add(ui.TableColumn{ID: "refs", Title: tr("引用"), Width: 168, MinWidth: 128}, true)
	if showGraph {
		add(ui.TableColumn{ID: "graph", Title: tr("图谱"), Width: graphWidth(lanes), MinWidth: 56}, true)
	}
	add(ui.TableColumn{ID: "subject", Title: tr("描述"), MinWidth: 160}, true)
	add(ui.TableColumn{ID: "provenance", Title: tr("年轮"), Width: 216, MinWidth: 120}, provDefault)
	if provVisible {
		add(ui.TableColumn{ID: "date", Title: tr("日期"), Width: 140, MinWidth: 112}, true)
		add(ui.TableColumn{ID: "author", Title: tr("作者"), Width: 104, MinWidth: 76}, true)
		add(ui.TableColumn{ID: "hash", Title: tr("哈希"), Width: 96, MinWidth: 76}, true)
		return specs
	}
	add(ui.TableColumn{ID: "date", Title: tr("日期"), Width: 144, MinWidth: 116}, true)
	add(ui.TableColumn{ID: "author", Title: tr("作者"), Width: 108, MinWidth: 80}, true)
	add(ui.TableColumn{ID: "hash", Title: tr("哈希"), Width: 84, MinWidth: 72}, true)
	return specs
}

func (a *app) commitColumns(tab *repoTab) []ui.TableColumn {
	specs := a.commitColumnSpecs(tab)
	hideInspectMeta := a.dockRightInspector(tab, a.workspaceMainWidth())
	cols := make([]ui.TableColumn, 0, len(specs))
	for _, spec := range specs {
		if hideInspectMeta && (spec.col.ID == "date" || spec.col.ID == "author" || spec.col.ID == "hash") {
			continue
		}
		if a.commitColumnVisibleFor(tab, spec.col.ID, spec.defaultVisible) {
			cols = append(cols, spec.col)
		}
	}
	return cols
}

func graphWidth(lanes int) float32 {
	if lanes < 1 {
		lanes = 1
	}
	// 至少留够表头「图谱」两个字的宽度，否则单泳道仓库的表头只剩省略号。
	return max(lanePad*2+float32(lanes)*laneGap, 56)
}

func laneCenter(r ui.Rect, col int) float32 {
	return r.X + lanePad + float32(col)*laneGap + laneGap/2
}

func laneColor(col int) style.Color {
	if col < 0 {
		col = 0
	}
	return laneColors[col%len(laneColors)]
}

func graphColor(chain int, palette []style.Color) style.Color {
	if len(palette) > 0 {
		return palette[max(0, chain)%len(palette)]
	}
	return laneColor(chain)
}

func paintCommit(p *ui.Painter, r ui.Rect, c *commit, contFromTop bool, palette []style.Color, background style.Color, inferred ...bool) {
	mid := r.Y + r.H/2
	// 引导点线先画，后面的泳道会压在它上面。
	paintGuide(p, r, laneCenter(r, c.nodeCol), commitRadius(c)+3, palette, c.nodeColor)
	// 长泳道在下，短曲线带背景色衬底跨过泳道，最后再画节点。
	for _, bends := range []bool{false, true} {
		for _, s := range c.segs {
			if (s.bend != 0) != bends {
				continue
			}
			path := lanePath(r, s)
			color, width := graphColor(s.color, palette), float32(graphStroke)
			if s.dash {
				color, width = color.Alpha(0.5), 1.6
			}
			if bends {
				p.StrokePath(&path, graphStroke+3, background)
			}
			p.StrokePath(&path, width, color)
		}
	}
	if contFromTop {
		x := laneCenter(r, c.nodeCol)
		p.Line(x, r.Y-1, x, mid, graphStroke, graphColor(c.nodeColor, palette))
	}
	radius := commitRadius(c)
	if c.prov != 0 {
		var ring ui.Path
		x, y, rr := laneCenter(r, c.nodeCol), mid, min(radius+2.5, maxRingRadius)
		if len(inferred) > 0 && inferred[0] {
			for i := 0; i < 12; i++ {
				for j := 0; j <= 4; j++ {
					angle := (float64(i) + float64(j)/8) * math.Pi / 6
					px, py := x+rr*float32(math.Cos(angle)), y+rr*float32(math.Sin(angle))
					if j == 0 {
						ring.MoveTo(px, py)
					} else {
						ring.LineTo(px, py)
					}
				}
			}
		} else {
			ring.Circle(x, y, rr)
		}
		p.StrokePath(&ring, 1.2, graphColor(c.nodeColor, palette).Alpha(0.45))
	}

	paintGraphNode(p, laneCenter(r, c.nodeCol), mid, radius, graphColor(c.nodeColor, palette), background, len(c.parents) > 1)
}

// commitRadius 用新增+删除的行数表示改动量。
// 合并提交和文件历史拿不到 shortstat，用中间档的基准大小。
func commitRadius(c *commit) float32 {
	switch {
	case c.lines < 0:
		return 4
	case c.lines == 0:
		return 3
	case c.lines <= 10:
		return 3.5
	case c.lines <= 50:
		return 4
	case c.lines <= 200:
		return 4.5
	case c.lines <= 1000:
		return 5
	default:
		return 6
	}
}

// 每次换道用一个行高的三次贝塞尔。两行分别画下半段和上半段，
// 行边界处位置和切线相同，节点处则沿泳道竖直进出。
func lanePath(r ui.Rect, s seg) ui.Path {
	x0, x1 := laneCenter(r, s.a), laneCenter(r, s.b)
	mid, bottom := r.Y+r.H/2, r.Y+r.H
	var path ui.Path
	if s.dash {
		path.MoveTo(x0, mid)
		path.LineTo(x0, bottom-5)
		path.Dash(0, 2, 3)
		return path
	}
	switch s.bend {
	case 1:
		path.MoveTo(x0, mid)
		path.CubeTo(x0, mid+r.H/4, x0+(x1-x0)/4, bottom-r.H/8, (x0+x1)/2, bottom)
	case 2:
		path.MoveTo((x0+x1)/2, r.Y)
		path.CubeTo(x1-(x1-x0)/4, r.Y+r.H/8, x1, r.Y+r.H/4, x1, mid)
	case 3:
		y0 := mid
		if s.top {
			y0 = r.Y
		}
		path.MoveTo(x0, y0)
		path.CubeTo(x0, mid, (x0+x1)/2, mid, x1, mid)
	default:
		y0, y1 := mid, mid
		if s.top {
			y0 = r.Y - 1
		}
		if s.bot {
			y1 = bottom + 1
		}
		path.MoveTo(x0, y0).LineTo(x1, y1)
	}
	return path
}

func paintWorktreeCommit(p *ui.Painter, r ui.Rect, c *commit, background style.Color) {
	mid := r.Y + r.H/2
	x := laneCenter(r, c.nodeCol)
	color := graphColor(c.nodeColor, nil)
	paintGuide(p, r, x, 6, nil, c.nodeColor)
	if len(c.segs) > 0 && c.segs[0].bot {
		p.Line(x, mid, x, r.Y+r.H+1, graphStroke, color)
	}
	paintWorktreeNode(p, x, mid, 5, color, background)
}

// paintGuide 从节点往右拉一条淡点线一直到图谱列末尾。
// 泳道多的时候，一眼就能把这条提交和它的标题连起来。
func paintGuide(p *ui.Painter, r ui.Rect, nodeX, gap float32, palette []style.Color, color int) {
	paintGuideSpan(p, nodeX+gap, r.X+r.W-1, r.Y+r.H/2, palette, color)
}

func paintGuideLeft(p *ui.Painter, r ui.Rect, nodeX, gap float32, palette []style.Color, color int) {
	paintGuideSpan(p, r.X+1, nodeX-gap, r.Y+r.H/2, palette, color)
}

func paintGuideSpan(p *ui.Painter, x0, x1, y float32, palette []style.Color, color int) {
	if x1-x0 < 6 {
		return
	}
	var path ui.Path
	path.MoveTo(x0, y)
	path.LineTo(x1, y)
	path.Dash(0, 1.5, 3)
	p.StrokePath(&path, 1, graphColor(color, palette).Alpha(0.35))
}

func commitHasRefs(tab *repoTab, item *commit) bool {
	if item.hash == tab.head && tab.head != zeroHash {
		return true
	}
	return len(groupCommitRefs(tab.refs[item.hash], tab.query.hideRemote)) > 0
}

func paintWorktreeNode(p *ui.Painter, x, y, radius float32, color, background style.Color) {
	var halo ui.Path
	halo.Circle(x, y, radius+2)
	p.FillPath(&halo, background)
	glowSize := radius*1.65 + 4
	p.Fill(ui.Rect{X: x - glowSize/2, Y: y - glowSize/2, W: glowSize, H: glowSize}, color.Alpha(0.22), 3.5)
	size := radius * 1.65
	p.Fill(ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}, color, 2)
}

func paintGraphNode(p *ui.Painter, x, y, radius float32, color, background style.Color, hollow bool) {
	var halo ui.Path
	halo.Circle(x, y, radius+2)
	p.FillPath(&halo, background)
	var node ui.Path
	if hollow {
		node.Circle(x, y, radius-1)
		p.StrokePath(&node, 2, color)
	} else {
		node.Circle(x, y, radius)
		p.FillPath(&node, color)
	}
}
