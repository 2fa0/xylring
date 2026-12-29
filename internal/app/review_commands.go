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
		if st := &tab.reader.sourceState; st.Buffer != nil {
			if sel := st.Selection(); sel.Head != sel.Anchor {
				st.Select(sel.Head, sel.Head)
			}
			if st.Run(editor.Cancel) {
				return true
			}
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
		a.closeReviewSidebarDrawer(tab)
		return true
	}
	if layout.filePaneOverlay && tab.nav.fileDrawerOpen {
		a.closeReviewFileDrawer(tab)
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

	if cur.source.kind == reviewSourceRepoTree {
		sv := a.ensureReviewTree(tab, *cur)
		tree := sv.prepareTree()
		var paths []string
		var walk func([]string)
		walk = func(keys []string) {
			for _, key := range keys {
				n := tree.nodes[key]
				if n.dir {
					if sv.outline.Open.Has(key) {
						walk(tree.children(key))
					}
					continue
				}
				if n.file >= 0 && n.file < len(sv.treeFiles) {
					paths = append(paths, sv.treeFiles[n.file].path)
				}
			}
		}
		walk(tree.roots)
		i := slices.Index(paths, cur.target.path)
		if i < 0 && delta < 0 {
			i = len(paths)
		}
		next := i + delta
		return next >= 0 && next < len(paths) && a.selectReviewTreeFile(tab, paths[next], sourceSubCode)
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
	if delta > 0 {
		tab.reader.lastStepDir = 1
	} else {
		tab.reader.lastStepDir = -1
	}
	a.openReviewFromInspectFile(tab, order[next])
	return true
}
