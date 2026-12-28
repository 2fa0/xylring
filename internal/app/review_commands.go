package app

import (
	"slices"

	"github.com/egoist/mygo/ui/editor"
)

func (a *app) handleReviewCloseWindowShortcut() bool {
	if a.hasBlockingModalOpen() || a.closeTabKeyRepeat {
		return false
	}
	a.windowCloseRequested++
	if a.win != nil {
		a.win.Close()
	}
	return true
}

// handleReviewEscape consumes exactly one layer at a time in Review mode:
// 1) visible find bar, 2) open overlay drawer, 3) dual-version compare, 4) exit Review to Timeline.
func (a *app) handleReviewEscape(tab *repoTab) bool {
	if !a.isReviewMode(tab) {
		return false
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return false
	}
	// Layer 1: active find bar in reader.
	switch cur.target.view {
	case reviewViewDiff:
		if tab.reader.diff != nil && tab.reader.diff.BarOpen() {
			tab.reader.diff.Run(editor.Cancel)
			return true
		}
		if tab.reader.simpleDiff != nil && (tab.reader.simpleDiff.new.Run(editor.Cancel) || tab.reader.simpleDiff.old.Run(editor.Cancel)) {
			return true
		}
	case reviewViewSource:
		if tab.reader.sourceState.Buffer != nil && tab.reader.sourceState.Run(editor.Cancel) {
			return true
		}
	case reviewViewBlame:
		if tab.reader.blame != nil && tab.reader.blame.findOpen != nil && tab.reader.blame.findOpen.Peek() {
			a.closeBlameFind(tab.reader.blame)
			return true
		}
	}

	// Layer 2: open overlay drawer.
	layout := a.reviewLayoutFor(0, tab)
	if layout.sidebarOverlay && tab.nav.sidebarDrawerOpen {
		tab.nav.sidebarDrawerOpen = false
		a.updateWindowPage()
		return true
	}
	if layout.filePaneOverlay && tab.nav.fileDrawerOpen {
		tab.nav.fileDrawerOpen = false
		a.updateWindowPage()
		return true
	}

	// Layer 3: active dual-version compare.
	if cur.target.compareActive {
		a.clearReviewHistoryCompare(tab)
		return true
	}

	// Layer 4: exit Review to Timeline.
	a.exitReviewMode(tab)
	return true
}

func (a *app) handleReviewFind(tab *repoTab) bool {
	if !a.isReviewMode(tab) {
		return false
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return false
	}
	switch cur.target.view {
	case reviewViewDiff:
		if tab.reader.diff != nil {
			tab.reader.diff.Run(editor.Find)
			return true
		}
		if tab.reader.simpleDiff != nil {
			tab.reader.simpleDiff.new.Run(editor.Find)
			return true
		}
	case reviewViewSource:
		if tab.reader.sourceState.Buffer != nil {
			tab.reader.sourceState.Run(editor.Find)
			return true
		}
	case reviewViewBlame:
		if tab.reader.blame != nil {
			a.openBlameFind(tab.reader.blame)
			return true
		}
	}
	return true
}

// stepReviewList moves selection by delta (+1 = j, -1 = k) in the active left list
// (either file list or history list).
func (a *app) stepReviewList(tab *repoTab, delta int) bool {
	if !a.isReviewMode(tab) || delta == 0 {
		return false
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return false
	}
	if cur.target.leftPane == reviewLeftHistory {
		items := tab.history.items
		if len(items) == 0 {
			return false
		}
		pos := -1
		for i, it := range items {
			if it.key == tab.history.selectedKey {
				pos = i
				break
			}
		}
		next := pos + delta
		if pos < 0 {
			if delta > 0 {
				next = 0
			} else {
				next = len(items) - 1
			}
		}
		if next < 0 {
			next = 0
		} else if next >= len(items) {
			next = len(items) - 1
		}
		if next == pos {
			return false
		}
		a.previewReviewHistoryItem(tab, items[next])
		return true
	}

	order := a.visibleFileOrder(tab)
	if len(order) == 0 {
		return false
	}
	pos := slices.Index(order, tab.fileSel)
	next := pos + delta
	if pos < 0 {
		if delta > 0 {
			next = 0
		} else {
			next = len(order) - 1
		}
	}
	if next < 0 {
		next = 0
	} else if next >= len(order) {
		next = len(order) - 1
	}
	if next == pos {
		return false
	}
	a.openReviewFromInspectFile(tab, order[next])
	return true
}
