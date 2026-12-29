package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type sidebarListState struct {
	view        *ui.ListElement[sidebarRow, string]
	scroll      *ui.ScrollState
	first, last int
	pending     bool
	Reorder     func(rows []int, to int)
}

// Visible returns the rows the list showed, first and last included.
func (s *sidebarListState) Visible() (int, int) {
	if s.view == nil || !s.view.Valid() {
		return -1, -1
	}
	first, last := s.view.Visible()
	return first, last - 1
}

func (s *sidebarListState) ScrollTo(row int, align style.Alignment) {
	if s.view != nil && s.view.Valid() {
		s.view.ScrollTo(row, align)
	}
}

func (s *sidebarListState) ScrollToEnd() {
	if s.view != nil && s.view.Valid() {
		s.view.ScrollToEnd()
	}
}
