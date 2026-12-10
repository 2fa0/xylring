package app

import (
	"iter"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fileListState struct {
	view       *ui.ListElement[fileListRow, string]
	selected   *ui.Signal[string]
	pendingRow *int
}

func (s *fileListState) Visible() (int, int) {
	if s.view == nil || !s.view.Valid() {
		return -1, -1
	}
	return s.view.Visible()
}

func (s *fileListState) ScrollIntoView(row int) {
	if s.view != nil && s.view.Valid() {
		s.view.ScrollTo(row, style.Alignment(0))
		return
	}
	s.pendingRow = &row
}

type fileOutlineState struct {
	Open     *ui.Set[string]
	selected *ui.Signal[string]
	view     *ui.TreeElement[string, string]
	tree     fileTree
}

func newFileOutlineState(open ...string) fileOutlineState {
	return fileOutlineState{Open: ui.NewSet(open...), selected: ui.NewSignal("")}
}

func (s *fileOutlineState) visible() iter.Seq[string] {
	return func(yield func(string) bool) {
		var walk func([]string) bool
		walk = func(keys []string) bool {
			for _, key := range keys {
				if !yield(key) {
					return false
				}
				if s.Open.PeekHas(key) && !walk(s.tree.children(key)) {
					return false
				}
			}
			return true
		}
		walk(s.tree.roots)
	}
}

func (s *fileOutlineState) Rows() int {
	count := 0
	for range s.visible() {
		count++
	}
	return count
}

func (s *fileOutlineState) Item(index int) string {
	for key := range s.visible() {
		if index == 0 {
			return key
		}
		index--
	}
	return ""
}
