package app

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type commitListState struct {
	rows           *ui.ListElement[[20]byte, [20]byte]
	items          *ui.Signal[[][20]byte]
	top            *ui.Signal[commitGraphTop]
	worktreeBadges *ui.Signal[worktreeBadgeCounts]
	commitDataRev  *ui.Signal[uint64]
	layout         *ui.Signal[ui.TableLayout]
	scroll         *ui.ScrollState
	jump           *commitListJump
	// lead is the row the keys move from: the row chosen, or the last one
	// chosen of several. The app sets it with the selection so that Down
	// goes on from the commit it chose, not from the top.
	lead *ui.Signal[[20]byte]
}

type commitGraphTop struct {
	hasWorktree bool
	head        [20]byte
	headRow     int
	col         int
	color       int
}

type rowWorktreeEdge struct {
	cont    bool
	through bool
	col     int
	color   int
}

// setLead says which row the keys move from.
func (l *commitListState) setLead(hash [20]byte) {
	if l.lead != nil {
		l.lead.Set(hash)
	}
}

type commitListJump struct {
	row   int
	align s.Alignment
}

func (l *commitListState) columnLayout() ui.TableLayout {
	if l.layout == nil {
		return ui.TableLayout{}
	}
	return l.layout.Peek()
}

func (l *commitListState) setLayout(layout ui.TableLayout) {
	if l.layout == nil {
		l.layout = ui.NewSignalFunc(layout, ui.TableLayout.Equal)
		return
	}
	l.layout.Set(layout)
}

// Visible returns the rows the list showed, first and last included.
func (l *commitListState) Visible() (int, int) {
	if l.rows == nil || !l.rows.Valid() {
		return -1, -1
	}
	first, last := l.rows.Visible()
	return first, last - 1
}

func (l *commitListState) ScrollTo(row int, align s.Alignment) {
	if l.rows != nil && l.rows.Valid() {
		l.rows.ScrollTo(row, align)
		return
	}
	l.jump = &commitListJump{row: row, align: align}
}

func (l *commitListState) ScrollIntoView(row int) {
	l.ScrollTo(row, s.Alignment(0))
}

func (l *commitListState) Focus() {
	if l.rows != nil && l.rows.Valid() {
		l.rows.Focus()
	}
}

func (t *repoTab) commitRowKeys() [][20]byte {
	keys := make([][20]byte, 0, t.rows())
	if t.hasWorktreeRow() {
		keys = append(keys, worktreeHash)
	}
	for i := range t.commits {
		keys = append(keys, t.commits[i].hash)
	}
	return keys
}

func (t *repoTab) commitGraphTop() commitGraphTop {
	if !t.hasWorktreeRow() {
		return commitGraphTop{}
	}
	h := t.worktreeHead()
	if h == nil {
		return commitGraphTop{hasWorktree: true, headRow: -1}
	}
	return commitGraphTop{
		hasWorktree: true,
		head:        t.head,
		headRow:     t.rowIndex(t.head),
		col:         h.nodeCol,
		color:       h.nodeColor,
	}
}

func (t *repoTab) rowWorktreeEdge(row int) rowWorktreeEdge {
	edge := rowWorktreeEdge{
		cont:    t.worktreeConnectsFromTop(row),
		through: t.worktreeThrough(row),
	}
	if edge.through {
		if h := t.worktreeHead(); h != nil {
			edge.col = h.nodeCol
			edge.color = h.nodeColor
		}
	}
	return edge
}

func (t *repoTab) bumpCommitDataRev() {
	if t.list.commitDataRev != nil {
		t.list.commitDataRev.Set(t.list.commitDataRev.Peek() + 1)
	}
}

func (t *repoTab) publishCommitRows() {
	if t.list.top != nil {
		t.list.top.Set(t.commitGraphTop())
	}
	if t.list.worktreeBadges != nil {
		t.list.worktreeBadges.Set(worktreeBadgeCountsOf(t.worktreeFiles))
	}
	if t.list.items != nil {
		t.list.items.Set(t.commitRowKeys())
	}
}

func (a *app) mountCommitTable(tab *repoTab, columns []ui.TableColumn, subjectWidth float32, refs, provenance bool) {
	l := &tab.list
	if l.top == nil {
		l.top = ui.NewSignal(tab.commitGraphTop())
	}
	if l.worktreeBadges == nil {
		l.worktreeBadges = ui.NewSignal(worktreeBadgeCountsOf(tab.worktreeFiles))
	}
	if l.commitDataRev == nil {
		l.commitDataRev = ui.NewSignal(uint64(0))
	}
	if l.items == nil {
		l.items = ui.NewSignalFunc(tab.commitRowKeys(), slices.Equal[[][20]byte])
	}
	if l.layout == nil {
		l.layout = ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)
	}
	if l.scroll == nil {
		l.scroll = ui.NewScrollState()
	}
	if l.lead == nil {
		l.lead = ui.NewSignal([20]byte{})
	}
	pointer := ui.NewSignal(struct {
		y    float32
		over bool
	}{})
	rowHovered := func(r ui.Rect) bool {
		p := pointer.Peek()
		return p.over && p.y >= r.Y && p.y < r.Y+r.H
	}
	table := ui.Table(l.items, func(hash [20]byte) [20]byte { return hash }, columns, func(hash [20]byte, col int) {
		a.commitCell(tab, tab.rowIndex(hash), columns[col].ID, subjectWidth, refs, provenance, rowHovered)
	}).
		Columns(l.layout).
		SelectMany(tab.selection).
		Select(l.lead).
		MenuKeepsSelection().
		// 行高随内容量出来：图谱格至少 28 高，加上单元格内边距正好一整行，
		// 跨行的连线才能首尾相接。固定 32 会让图谱格溢出到相邻行。
		RowHeight(0).
		HeaderMenu(func(m *ui.Menu, _ int) { a.commitHeaderMenu(m, tab) }).
		CellMenu(func(m *ui.Menu, hash [20]byte, _ int) {
			if i := tab.rowIndex(hash); i >= 0 {
				a.commitRowMenu(m, tab, i)
			}
		}).
		RowLabel(func(hash [20]byte) string {
			if commit := tab.rowData(tab.rowIndex(hash)); commit != nil {
				return commit.subject
			}
			return ""
		}).
		OnActivate(func(hash [20]byte) {
			i := tab.rowIndex(hash)
			if i < 0 {
				return
			}
			if tab.query.term != "" || tab.query.filePath != "" {
				a.locateCommitInGraph(tab, hash)
				return
			}
			a.openCommitDiff(tab, i)
		})
	table.Key(fmt.Sprintf("commits-%d", tab.id)).Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 12)).
		OnPointerMove(func(_, y float32) {
			p := pointer.Peek()
			p.y, p.over = table.Bounds().Y+y, true
			pointer.Set(p)
			table.Repaint()
		}).
		OnHover(func(hover bool) {
			if !hover {
				p := pointer.Peek()
				p.over = false
				pointer.Set(p)
				table.Repaint()
			}
		}).
		OnChange(func() {
			a.commitTableSelectionChanged(tab)
		})
	rows := table.Rows
	l.rows = rows
	rows.TrackScroll(l.scroll)
	rows.KeepOffset(func() bool {
		return l.scroll != nil && l.scroll.Y() <= 0.5
	})
	rows.EndReached(func(_ int) {
		if tab.hasMore && !tab.loading && tab.err == "" && tab.canLoadHistory() {
			a.loadMore(tab)
		}
	})
	ui.Watch(l.scroll.Y, func(_, _ float32) {
		if a.win != nil {
			a.loadVisibleHistoryStats(tab)
		}
	})
	if l.jump != nil {
		rows.ScrollTo(l.jump.row, l.jump.align)
		l.jump = nil
	}
	// A reload remakes the table: put back the commit that was at its top,
	// falling back to the nearest neighbor row if the anchor commit vanished.
	if tab.anchorTop != zeroHash {
		if i := tab.rowIndex(tab.anchorTop); i >= 0 {
			rows.ScrollTo(i, s.Start)
		} else if tab.anchorTopIdx >= 0 && tab.rows() > 0 {
			rows.ScrollTo(min(tab.anchorTopIdx, tab.rows()-1), s.Start)
		}
		tab.anchorTop = zeroHash
		tab.anchorTopIdx = -1
	}
	ui.OnCleanup(func() {
		if l.rows == rows {
			l.rows = nil
		}
	})
}

func (a *app) commitTableSelectionChanged(tab *repoTab) {
	keys := tab.selection.PeekKeys()
	prev := tab.rowData(tab.selected)
	if prev == nil || !tab.selection.PeekHas(prev.hash) || len(keys) == 2 {
		tab.selected = -1
		for _, hash := range keys {
			if len(keys) == 2 && prev != nil && hash == prev.hash {
				continue
			}
			if row := tab.rowIndex(hash); row >= 0 && (tab.selected < 0 || row < tab.selected) {
				tab.selected = row
			}
		}
	}
	a.maybeInspectOrCompare(tab)
	a.updateWindowPage()
}
