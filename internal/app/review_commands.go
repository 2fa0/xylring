package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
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
	case reviewViewConflict:
		if cs := tab.getConflictSession(cur.target.path); cs != nil {
			if cs.findOpen != nil && cs.findOpen.Peek() {
				cs.findOpen.Set(false)
				return true
			}
			if cs.pendingSideAction != 0 {
				cs.pendingSideAction = 0
				cs.bump()
				return true
			}
			if cs.hasUnconfirmedEdits() {
				for idx, editing := range cs.editing {
					if editing {
						cs.cancelEdit(idx)
					}
				}
				return true
			}
		}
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
	case reviewViewConflict:
		if cs := tab.getConflictSession(cur.target.path); cs != nil && cs.findOpen != nil {
			cs.findOpen.Set(true)
			cs.findInput.Focus()
			return true
		}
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
			if tab.reader.mdIsMarkdown && !tab.reader.mdShowSource {
				tab.reader.mdShowSource = true
				a.updateWindowPage()
			}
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

// stepReviewHistory steps the file history list by delta (+1 / -1).
func (a *app) stepReviewHistory(tab *repoTab, delta int) bool {
	if !a.isReviewMode(tab) || delta == 0 {
		return false
	}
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

// stepReviewFile steps the visible file list (or repo source tree) by delta (+1 / -1),
// independent of whether the left pane is showing files or history.
func (a *app) stepReviewFile(tab *repoTab, delta int) bool {
	if !a.isReviewMode(tab) || delta == 0 {
		return false
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return false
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
		return a.stepReviewHistory(tab, delta)
	}
	return a.stepReviewFile(tab, delta)
}

// handleReviewJK is the single focus-aware dispatcher for plain j/k in Review mode:
// - History pane open -> step history list
// - Reader pane focused -> in Diff view step hunk; in Source/Blame view return false
// - Otherwise (file list focused or focus unclear) -> step file list
func (a *app) handleReviewJK(tab *repoTab, delta int) bool {
	if !a.isReviewMode(tab) || delta == 0 {
		return false
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return false
	}
	if cur.target.leftPane == reviewLeftHistory {
		return a.stepReviewHistory(tab, delta)
	}
	if tab.reader.readerPaneEl.FocusWithin() {
		if cur.target.view == reviewViewDiff && tab.reader.diff != nil {
			if delta > 0 {
				tab.reader.diff.Run(editor.NextHunk)
			} else {
				tab.reader.diff.Run(editor.PreviousHunk)
			}
			return true
		}
		return false
	}
	return a.stepReviewFile(tab, delta)
}

// reviewToggleHistoryPane toggles between the changed-files pane and the file-history pane ('h'),
// saving and restoring focus on close.
func (a *app) reviewToggleHistoryPane(tab *repoTab) bool {
	if !a.isReviewMode(tab) {
		return false
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return false
	}
	if cur.target.leftPane == reviewLeftHistory {
		a.reviewSetLeftPane(tab, reviewLeftFiles)
		target := tab.nav.historyReturnFocus
		tab.nav.historyReturnFocus = ui.Element{}
		if target != (ui.Element{}) {
			target.Focus()
			if target.Focused() {
				return true
			}
		}
		if a.fileView == 1 && tab.fileOutline.view != nil {
			tab.fileOutline.view.Focus()
		} else if tab.fileList.view != nil {
			tab.fileList.view.Focus()
		}
		return true
	}
	if tab.reader.readerPaneEl.FocusWithin() {
		tab.nav.historyReturnFocus = tab.reader.readerPaneEl
	} else {
		tab.nav.historyReturnFocus = ui.Element{}
	}
	a.reviewSetLeftPane(tab, reviewLeftHistory)
	return true
}

// reviewMarkViewedAndNextUnread marks the current file version as viewed and jumps
// to the next unread file in the current visible order (wrapping once, stopping if none remain).
func (a *app) reviewMarkViewedAndNextUnread(tab *repoTab) bool {
	if !a.isReviewMode(tab) {
		return false
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return false
	}
	if tab.reader.loading || tab.reader.errText != "" || tab.reader.note != "" || tab.reader.staleSelectionLocked {
		return false
	}
	if cur.source.kind == reviewSourceRepoTree || cur.target.compareActive || cur.target.historySnapshotKind != "" {
		return false
	}
	curKey := cur.target.fileIdentityKey()
	if curKey == "" || !tab.fileStampKnown(curKey) {
		return false
	}
	// Capture full visible order BEFORE marking viewed so unread-only filtering doesn't skip neighbors.
	order := a.visibleFileOrder(tab)
	curPos := slices.Index(order, tab.fileSel)
	if curPos < 0 {
		for i, idx := range order {
			if idx >= 0 && idx < len(tab.compareFiles) && tab.compareFiles[idx].rowKey() == curKey {
				curPos = i
				break
			}
		}
	}
	if !tab.fileViewed(curKey) {
		tab.toggleFileReviewed(curKey)
		a.queueSession()
	}
	nextFileIdx := -1
	if len(order) > 0 {
		start := curPos + 1
		if curPos < 0 {
			start = 0
		}
		for i := start; i < len(order); i++ {
			idx := order[i]
			if idx >= 0 && idx < len(tab.compareFiles) && !tab.fileViewed(tab.compareFiles[idx].rowKey()) {
				nextFileIdx = idx
				break
			}
		}
		if nextFileIdx < 0 && curPos > 0 {
			for i := 0; i < curPos; i++ {
				idx := order[i]
				if idx >= 0 && idx < len(tab.compareFiles) && !tab.fileViewed(tab.compareFiles[idx].rowKey()) {
					nextFileIdx = idx
					break
				}
			}
		}
	}
	if nextFileIdx >= 0 {
		tab.reader.lastStepDir = 1
		a.openReviewFromInspectFile(tab, nextFileIdx)
		return true
	}
	a.updateWindowPage()
	return true
}

// reviewToggleStageCurrentFile stages or unstages the current worktree file ('s').
func (a *app) reviewToggleStageCurrentFile(tab *repoTab) bool {
	if a.stageKeyRepeat || !a.isReviewMode(tab) || tab.reader.loading || tab.reader.errText != "" || !a.canWriteInReview(tab) || tab.pullBusy {
		return false
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview || cur.source.kind != reviewSourceWorktree {
		return false
	}
	rowKey := cur.target.fileIdentityKey()
	_, fc, found := tab.findCompareFileByKey(rowKey)
	if !found || fc.extra == "冲突" || fc.side == sideConflict {
		return false
	}
	if pendKind, isPending := tab.isStagePending(rowKey); isPending {
		if pendKind == stageOpStage {
			return a.enqueueWorktreeStage(tab, fc, stageOpUnstage, rowKey)
		}
		return a.enqueueWorktreeStage(tab, fc, stageOpStage, rowKey)
	}
	stamp := captureReviewWriteStamp(tab, fc)
	if !a.verifyReviewWriteStamp(tab, stamp) {
		return false
	}
	if fc.side == sideStaged {
		return a.enqueueWorktreeStage(tab, fc, stageOpUnstage, rowKey)
	}
	return a.enqueueWorktreeStage(tab, fc, stageOpStage, rowKey)
}
