package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	reviewWideBreakpoint   float32 = 1100
	reviewNarrowBreakpoint float32 = 960
	reviewMinCodeWidth     float32 = 680
	reviewWideFilePaneW    float32 = defaultSidebarWidth
	reviewMediumFilePaneW  float32 = 280
	reviewMinFilePaneW     float32 = 200
	reviewMaxFilePaneW     float32 = 480
)

type reviewLayoutPlan struct {
	winW                float32
	wide                bool
	medium              bool
	narrow              bool
	sidebarInline       bool
	sidebarOverlay      bool
	filePaneInline      bool
	filePaneOverlay     bool
	filePaneWidth       float32
	codeWidth           float32
	effectiveDiffLayout int
}

func computeReviewLayout(winW, sidebarW, leftPaneW float32, leftCollapsed, sidebarOpen, fileDrawerOpen bool, userDiffLayout int) reviewLayoutPlan {
	if winW <= 0 {
		winW = 1280
	}
	if sidebarW <= 0 {
		sidebarW = defaultSidebarWidth
	}
	plan := reviewLayoutPlan{
		winW:                winW,
		effectiveDiffLayout: userDiffLayout,
	}
	switch {
	case winW >= reviewWideBreakpoint:
		plan.wide = true
		if leftPaneW <= 0 {
			plan.filePaneWidth = reviewWideFilePaneW
		} else {
			plan.filePaneWidth = max(reviewMinFilePaneW, min(leftPaneW, reviewMaxFilePaneW))
		}
		plan.filePaneInline = !leftCollapsed
		plan.sidebarInline = sidebarOpen
	case winW >= reviewNarrowBreakpoint:
		plan.medium = true
		if leftPaneW <= 0 {
			plan.filePaneWidth = reviewMediumFilePaneW
		} else {
			plan.filePaneWidth = max(reviewMinFilePaneW, min(leftPaneW, reviewMaxFilePaneW))
		}
		plan.filePaneInline = !leftCollapsed
		plan.sidebarOverlay = sidebarOpen
	default:
		plan.narrow = true
		plan.filePaneWidth = min(reviewWideFilePaneW, max(reviewMinFilePaneW, winW-80))
		plan.filePaneOverlay = fileDrawerOpen
		plan.sidebarOverlay = sidebarOpen && !fileDrawerOpen
	}

	// Code area minimum width protection (< 680px):
	// First demote expanded inline panes to overlay drawers, then fall back split Diff to unified.
	calcCodeWidth := func() float32 {
		w := winW
		if plan.sidebarInline {
			w -= sidebarW
		}
		if plan.filePaneInline {
			w -= plan.filePaneWidth
		}
		return w
	}

	if calcCodeWidth() < reviewMinCodeWidth && plan.sidebarInline {
		plan.sidebarInline = false
		plan.sidebarOverlay = sidebarOpen
	}
	if calcCodeWidth() < reviewMinCodeWidth && plan.filePaneInline {
		plan.filePaneInline = false
		plan.filePaneOverlay = !leftCollapsed && fileDrawerOpen
	}
	if plan.sidebarOverlay && plan.filePaneOverlay {
		plan.filePaneOverlay = false
	}

	plan.codeWidth = max(0, calcCodeWidth())
	if plan.codeWidth < reviewMinCodeWidth && plan.effectiveDiffLayout == 0 {
		plan.effectiveDiffLayout = 1
	}
	return plan
}

func (a *app) isReviewMode(tab *repoTab) bool {
	if tab == nil || a.showBoard || a.annual.open || a.showHome {
		return false
	}
	return tab.nav.mode == workspaceModeReview
}

func (a *app) effectiveWinWidth(winW float32) float32 {
	if winW > 0 {
		return winW
	}
	if a.lastWinWidth > 0 {
		return a.lastWinWidth
	}
	return 1280
}

func (a *app) reviewLayoutFor(winW float32, tab *repoTab) reviewLayoutPlan {
	w := a.effectiveWinWidth(winW)
	if tab == nil {
		return computeReviewLayout(w, a.repoSplit, a.reviewFilePaneWidth, false, false, false, a.diffLayout)
	}
	leftW := tab.nav.leftPaneWidth
	if leftW <= 0 {
		leftW = a.reviewFilePaneWidth
	}
	if leftW <= 0 && w >= reviewWideBreakpoint && a.repoSplit > 0 {
		leftW = a.repoSplit
	}
	return computeReviewLayout(
		w,
		a.repoSplit,
		leftW,
		tab.nav.leftPaneCollapsed,
		tab.nav.sidebarDrawerOpen,
		tab.nav.fileDrawerOpen,
		a.diffLayout,
	)
}

func (a *app) captureTimelineReturnPoint(tab *repoTab) timelineReturnPoint {
	rp := timelineReturnPoint{
		valid:         true,
		query:         tab.query,
		selectedHash:  tab.inspecting,
		inspectParent: tab.inspectParent,
		worktree:      tab.worktree,
		inspectorOpen: a.hasInspectBottom(tab),
		focus:         reviewFocusTimeline,
	}
	if tab.fileSel >= 0 && tab.fileSel < len(tab.compareFiles) {
		rp.inspectorFileKey = tab.compareFiles[tab.fileSel].rowKey()
	}
	if tab.list.scroll != nil {
		rp.scrollY = tab.list.scroll.Y()
	}
	first, _ := tab.list.Visible()
	rp.topIdx = first
	if row := tab.rowData(first); row != nil && row.hash != worktreeHash {
		rp.topHash = row.hash
	}
	return rp
}

func (a *app) buildReviewSource(tab *repoTab) reviewSource {
	if tab == nil {
		return reviewSource{}
	}
	if tab.sourceMode {
		src := reviewSource{kind: reviewSourceRepoTree}
		if tab.source != nil {
			src.toLabel = tab.source.rev
		}
		if src.toLabel == "" {
			src.toLabel = "worktree"
		}
		return src
	}
	if tab.comparison != nil {
		return reviewSource{
			kind:      reviewSourceCompare,
			from:      tab.comparison.from,
			to:        tab.comparison.to,
			fromLabel: tab.comparison.fromLabel,
			toLabel:   tab.comparison.toLabel,
			threeDot:  tab.comparison.threeDot,
		}
	}
	if tab.worktree {
		return reviewSource{kind: reviewSourceWorktree}
	}
	if tab.inspecting != zeroHash {
		parentHash := tab.diffFrom
		if idx := tab.indexOf(tab.inspecting); idx >= 0 {
			parents := tab.commits[idx].parents
			if tab.inspectParent >= 0 && tab.inspectParent < len(parents) {
				parentHash = parents[tab.inspectParent]
			} else if len(parents) > 0 {
				parentHash = parents[0]
			}
		}
		return reviewSource{
			kind:      reviewSourceCommit,
			from:      parentHash,
			to:        tab.inspecting,
			parentIdx: tab.inspectParent,
		}
	}
	return reviewSource{}
}

func defaultReviewViewForChange(fc fileChange, sourceKind reviewSourceKind) reviewViewKind {
	if sourceKind == reviewSourceRepoTree {
		return reviewViewSource
	}
	if sourceKind == reviewSourceWorktree && (fc.extra == "冲突" || fc.side == sideConflict) {
		return reviewViewConflict
	}
	if fc.status == "A" || fc.status == "?" {
		return reviewViewSource
	}
	return reviewViewDiff
}

func (a *app) buildReviewTargetForChange(tab *repoTab, source reviewSource, fc fileChange) reviewFileTarget {
	oldPath := fc.oldPath
	if oldPath == "" {
		oldPath = fc.path
	}
	target := reviewFileTarget{
		side:        fc.side,
		status:      fc.status,
		extra:       fc.extra,
		oldPath:     oldPath,
		path:        fc.path,
		currentSide: reviewSideAuto,
		view:        defaultReviewViewForChange(fc, source.kind),
		leftPane:    reviewLeftFiles,
	}
	if fc.status == "D" {
		target.currentSide = reviewSideOld
	}
	switch source.kind {
	case reviewSourceWorktree:
		switch {
		case fc.extra == "冲突" || fc.side == sideConflict:
			if tab.head != zeroHash {
				target.baseRev = reviewVersionRef{kind: "commit", hash: tab.head, path: oldPath, label: "HEAD"}
			} else {
				target.baseRev = reviewVersionRef{kind: "empty", path: oldPath}
			}
			target.targetRev = reviewVersionRef{kind: "worktree", path: fc.path, label: tr("工作区")}
		case fc.side == sideStaged:
			target.baseRev = reviewVersionRef{kind: "commit", hash: tab.head, path: oldPath, label: "HEAD"}
			target.targetRev = reviewVersionRef{kind: "index", path: fc.path, label: tr("暂存区")}
		case fc.status == "?":
			target.baseRev = reviewVersionRef{kind: "empty", path: fc.path}
			target.targetRev = reviewVersionRef{kind: "worktree", path: fc.path, label: tr("工作区")}
		default:
			target.baseRev = reviewVersionRef{kind: "index", path: oldPath, label: tr("暂存区")}
			target.targetRev = reviewVersionRef{kind: "worktree", path: fc.path, label: tr("工作区")}
		}
	case reviewSourceCommit:
		if source.from != zeroHash {
			target.baseRev = reviewVersionRef{kind: "commit", hash: source.from, path: oldPath, label: shortHash(source.from)}
		} else {
			target.baseRev = reviewVersionRef{kind: "empty", path: oldPath}
		}
		target.targetRev = reviewVersionRef{kind: "commit", hash: source.to, path: fc.path, label: shortHash(source.to)}
	case reviewSourceCompare:
		target.baseRev = reviewVersionRef{kind: "commit", hash: source.from, path: oldPath, label: source.fromLabel}
		target.targetRev = reviewVersionRef{kind: "commit", hash: source.to, path: fc.path, label: source.toLabel}
	case reviewSourceRepoTree:
		if source.to != zeroHash {
			target.targetRev = reviewVersionRef{kind: "commit", hash: source.to, path: fc.path, label: shortHash(source.to)}
		} else {
			target.targetRev = reviewVersionRef{kind: "worktree", path: fc.path, label: tr("工作区")}
		}
	}
	if remembered, ok := tab.nav.lastViewFor(source, target.fileIdentityKey()); ok {
		target.view = remembered
	}
	if !target.allowsView(target.view) {
		target.view = reviewViewSource
	}
	return target
}

func (a *app) openReviewFromInspectFile(tab *repoTab, idx int) {
	defer a.updateWindowPage()
	if tab == nil || len(tab.compareFiles) == 0 || idx < 0 || idx >= len(tab.compareFiles) {
		return
	}
	tab.nav.ensureInit(tab.path)
	source := a.buildReviewSource(tab)
	if source.kind == reviewSourceNone {
		return
	}
	fc := tab.compareFiles[idx]
	target := a.buildReviewTargetForChange(tab, source, fc)

	// Deduplicate rapid double-click / redundant open on the exact same review target.
	if cur, ok := tab.nav.currentEntry(); ok && cur.mode == workspaceModeReview &&
		cur.source.key() == source.key() && cur.target.fileIdentityKey() == target.fileIdentityKey() &&
		!cur.target.compareActive && cur.target.leftPane == reviewLeftFiles {
		tab.fileSel = idx
		tab.nav.fileDrawerOpen = false
		return
	}

	pos, _ := tab.nav.readingPosFor(source, target)
	if tab.nav.mode == workspaceModeTimeline {
		rp := a.captureTimelineReturnPoint(tab)
		tab.nav.updateTimeline(rp, false)
		tab.nav.pushReview(source, target, pos, &rp)
		tab.focusFileList = true
		tab.nav.sidebarDrawerOpen = false
		tab.nav.fileDrawerOpen = false
	} else if cur, ok := tab.nav.currentEntry(); ok && cur.source.key() == source.key() {
		a.checkpointReview(tab)
		target.leftPane = cur.target.leftPane
		tab.nav.updateReviewInPlace(target, pos, true)
	} else {
		a.checkpointReview(tab)
		tab.nav.pushReview(source, target, pos, nil)
	}

	// Narrow screen: selecting a file from the file drawer closes the drawer
	// unless the user is picking versions in history multi-select.
	layout := a.reviewLayoutFor(0, tab)
	if layout.narrow && tab.nav.fileDrawerOpen && target.leftPane == reviewLeftFiles {
		tab.nav.fileDrawerOpen = false
	}

	tab.fileSel = idx
	if tab.fileList.selected != nil {
		tab.fileList.selected.Set(fc.rowKey())
	}
	if a.fileView == 1 {
		tab.syncFileOutlineSel(tab.prepareFileTree())
	}
	a.loadReviewTarget(tab)
}

func (a *app) exitReviewMode(tab *repoTab) {
	defer a.updateWindowPage()
	if tab == nil {
		return
	}
	a.checkpointReview(tab)
	rp, ok := tab.nav.exitReviewToTimeline()
	if !ok {
		return
	}
	tab.reader.cancelLoad()
	a.restoreTimelineReturnPoint(tab, rp)
}

func (a *app) restoreTimelineReturnPoint(tab *repoTab, rp timelineReturnPoint) {
	if tab == nil || !rp.valid {
		return
	}
	tab.nav.restoring = true
	defer func() { tab.nav.restoring = false }()
	if tab.list.scroll != nil && rp.query == tab.query {
		y := rp.scrollY
		if n := tab.rows(); n > 0 && rp.topHash != zeroHash && tab.list.rows != nil {
			if i := tab.rowIndex(rp.topHash); i >= 0 {
				y += float32(i-rp.topIdx) * tab.list.rows.ContentHeight() / float32(n)
			}
		}
		tab.list.scroll.ScrollTo(0, max(float32(0), y))
	}
	if rp.worktree {
		if !tab.worktree && len(tab.worktreeFiles) > 0 {
			a.showWorktree(tab)
		}
	} else if rp.selectedHash != zeroHash {
		if tab.inspecting != rp.selectedHash || tab.inspectParent != rp.inspectParent {
			if idx := tab.indexOf(rp.selectedHash); idx >= 0 {
				tab.worktree, tab.comparison, tab.inspecting = false, nil, rp.selectedHash
				a.clearDetails(tab)
				tab.restoreFile = rp.inspectorFileKey
				a.startCommitDiff(tab, &tab.commits[idx], rp.inspectParent)
				a.ensureDetails(tab)
			}
		}
	}
	if rp.inspectorFileKey != "" {
		if idx, _, found := tab.findCompareFileByKey(rp.inspectorFileKey); found {
			tab.fileSel = idx
			if tab.fileList.selected != nil {
				tab.fileList.selected.Set(rp.inspectorFileKey)
			}
		}
	}
	tab.diffOpen = false
	tab.diffMaximized = false
}

// Keep the file list on the same revision as the reader, including commits outside the loaded page.
func (a *app) syncReviewCommit(tab *repoTab, src reviewSource) {
	if tab.inspecting == src.to && tab.inspectParent == src.parentIdx && !tab.worktree && tab.comparison == nil {
		return
	}
	tab.worktree, tab.comparison, tab.inspecting = false, nil, src.to
	tab.inspectParent = src.parentIdx
	a.clearDetails(tab)
	item := commit{hash: src.to}
	if i := tab.indexOf(src.to); i >= 0 {
		item = tab.commits[i]
	} else if src.from != zeroHash {
		item.parents = [][20]byte{src.from}
	}
	a.startCommitDiff(tab, &item, src.parentIdx)
}

func (a *app) applyReviewNavEntry(tab *repoTab, entry reviewNavEntry) {
	if tab == nil {
		return
	}
	tab.nav.restoring = true
	defer func() { tab.nav.restoring = false }()
	if entry.mode == workspaceModeTimeline {
		tab.reader.cancelLoad()
		tab.nav.fileDrawerOpen = false
		tab.nav.sidebarDrawerOpen = false
		a.restoreTimelineReturnPoint(tab, entry.returnPoint)
		return
	}
	// Restore the file behind a historical preview, even after visiting another history.
	tab.history.compareOrder = nil
	if entry.target.leftPane == reviewLeftHistory {
		a.loadReviewFileHistory(tab, false)
		tab.history.selectedKey = reviewHistoryVersionKey(entry.target.targetRev)
		if entry.target.compareActive {
			tab.history.compareOrder = []string{reviewHistoryVersionKey(entry.target.compareBase), reviewHistoryVersionKey(entry.target.compareTarget)}
		}
	}
	// Restore review source & target.
	switch entry.source.kind {
	case reviewSourceWorktree:
		if !tab.worktree {
			a.showWorktree(tab)
		}
	case reviewSourceCommit:
		a.syncReviewCommit(tab, entry.source)
	case reviewSourceCompare:
		if tab.comparison == nil || tab.comparison.from != entry.source.from || tab.comparison.to != entry.source.to {
			a.showComparison(tab, entry.source.from, entry.source.to, entry.source.fromLabel, entry.source.toLabel, entry.source.threeDot)
		}
	}
	if idx, _, found := tab.findCompareFileByKey(entry.target.fileIdentityKey()); found {
		tab.fileSel = idx
		if tab.fileList.selected != nil {
			tab.fileList.selected.Set(entry.target.fileIdentityKey())
		}
	}
	a.loadReviewTarget(tab)
}

func (a *app) reviewGoBack(tab *repoTab) bool {
	if tab == nil {
		return false
	}
	a.checkpointReview(tab)
	entry, ok := tab.nav.goBack(nil)
	if !ok {
		return false
	}
	a.applyReviewNavEntry(tab, entry)
	a.updateWindowPage()
	return true
}

func (a *app) reviewGoForward(tab *repoTab) bool {
	if tab == nil {
		return false
	}
	a.checkpointReview(tab)
	entry, ok := tab.nav.goForward(nil)
	if !ok {
		return false
	}
	a.applyReviewNavEntry(tab, entry)
	a.updateWindowPage()
	return true
}

type reviewTopBarState struct {
	sourceKey       string
	targetPath      string
	view            reviewViewKind
	isConflict      bool
	canBack         bool
	canForward      bool
	leftFolded      bool
	fileDrawerOpen  bool
	compareActive   bool
	compareBase     string
	compareTarget   string
	historySnapshot [20]byte
	targetRevKind   string
	targetRevHash   [20]byte
	baseRevKind     string
	sourceRevKind   string
	narrow          bool
}

type reviewLeftModeState struct {
	leftPane   reviewLeftPaneMode
	sourceKind reviewSourceKind
}

type reviewHistoryViewState struct {
	fileKey       string
	loading       bool
	errText       string
	count         int
	hasMore       bool
	selectedKey   string
	statsRevision uint64
	cmpCount      int
	cmpFirst      string
	cmpSecond     string
}

type reviewReaderViewState struct {
	targetKey            string
	view                 reviewViewKind
	loading              bool
	showLoading          bool
	staleSelectionLocked bool
	contentVer           uint64
	note                 string
	errText              string
	imageMode            int
	imageActual          bool
	mdShowSource         bool
	diffLayout           int
	diffWrap             bool
	diffConnectors       bool
	diffIgnoreWS         bool
}

type reviewDrawerViewState struct {
	fileDrawerOpen    bool
	sidebarDrawerOpen bool
	narrow            bool
}

type reviewSignals struct {
	topBar   *ui.Signal[reviewTopBarState]
	leftMode *ui.Signal[reviewLeftModeState]
	history  *ui.Signal[reviewHistoryViewState]
	reader   *ui.Signal[reviewReaderViewState]
	drawer   *ui.Signal[reviewDrawerViewState]
}

func (a *app) reviewTopBarSnapshot(tab *repoTab) reviewTopBarState {
	if tab == nil {
		return reviewTopBarState{}
	}
	cur, hasCur := tab.nav.currentEntry()
	layout := a.reviewLayoutFor(0, tab)
	st := reviewTopBarState{
		sourceKey:  tab.nav.currentSourceKey(),
		canBack:    tab.nav.canGoBack(),
		canForward: tab.nav.canGoForward(),
		leftFolded: tab.nav.leftPaneCollapsed,
		narrow:     layout.narrow,
	}
	if hasCur {
		st.targetPath = cur.target.path
		st.view = cur.target.view
		st.isConflict = cur.target.allowsView(reviewViewConflict)
		st.compareActive = cur.target.compareActive
		st.compareBase = cur.target.compareBase.key()
		st.compareTarget = cur.target.compareTarget.key()
		st.historySnapshot = cur.target.historySnapshot
		st.targetRevKind = cur.target.targetRev.kind
		st.targetRevHash = cur.target.targetRev.hash
		st.baseRevKind = cur.target.baseRev.kind
		st.sourceRevKind = resolveReviewSourceVersion(cur.target).kind
	}
	return st
}

func (a *app) reviewLeftModeSnapshot(tab *repoTab) reviewLeftModeState {
	if tab == nil {
		return reviewLeftModeState{}
	}
	if cur, ok := tab.nav.currentEntry(); ok {
		return reviewLeftModeState{
			leftPane:   cur.target.leftPane,
			sourceKind: cur.source.kind,
		}
	}
	return reviewLeftModeState{}
}

func (a *app) reviewHistorySnapshot(tab *repoTab) reviewHistoryViewState {
	if tab == nil {
		return reviewHistoryViewState{}
	}
	st := reviewHistoryViewState{
		fileKey:       tab.history.fileKey,
		loading:       tab.history.loading,
		errText:       tab.history.errText,
		count:         len(tab.history.items),
		hasMore:       tab.history.hasMore,
		selectedKey:   tab.history.selectedKey,
		statsRevision: tab.history.statsRevision,
		cmpCount:      len(tab.history.compareOrder),
	}
	if len(tab.history.compareOrder) > 0 {
		st.cmpFirst = tab.history.compareOrder[0]
	}
	if len(tab.history.compareOrder) > 1 {
		st.cmpSecond = tab.history.compareOrder[1]
	}
	return st
}

func (a *app) reviewReaderSnapshot(tab *repoTab) reviewReaderViewState {
	if tab == nil {
		return reviewReaderViewState{}
	}
	layout := a.reviewLayoutFor(0, tab)
	return reviewReaderViewState{
		targetKey:            tab.reader.targetKey,
		view:                 tab.reader.view,
		loading:              tab.reader.loading,
		showLoading:          tab.reader.showLoading,
		staleSelectionLocked: tab.reader.staleSelectionLocked,
		contentVer:           tab.reader.contentVer,
		note:                 tab.reader.note,
		errText:              tab.reader.errText,
		imageMode:            tab.reader.imageMode,
		imageActual:          tab.reader.imageActual,
		mdShowSource:         tab.reader.mdShowSource,
		diffLayout:           layout.effectiveDiffLayout,
		diffWrap:             a.diffWrap,
		diffConnectors:       a.diffConnectors,
		diffIgnoreWS:         a.diffIgnoreWhitespace,
	}
}

func (a *app) reviewDrawerSnapshot(tab *repoTab) reviewDrawerViewState {
	if tab == nil {
		return reviewDrawerViewState{}
	}
	layout := a.reviewLayoutFor(0, tab)
	return reviewDrawerViewState{
		fileDrawerOpen:    tab.nav.fileDrawerOpen,
		sidebarDrawerOpen: tab.nav.sidebarDrawerOpen,
		narrow:            layout.narrow,
	}
}

func (s *reviewSignals) ensure(a *app, tab *repoTab) {
	if s.topBar != nil {
		return
	}
	s.topBar = ui.NewSignal(a.reviewTopBarSnapshot(tab))
	s.leftMode = ui.NewSignal(a.reviewLeftModeSnapshot(tab))
	s.history = ui.NewSignal(a.reviewHistorySnapshot(tab))
	s.reader = ui.NewSignal(a.reviewReaderSnapshot(tab))
	s.drawer = ui.NewSignal(a.reviewDrawerSnapshot(tab))
}

func (a *app) syncReviewSignals(tab *repoTab) {
	if tab == nil || tab.reviewSigs.topBar == nil {
		return
	}
	tab.reviewSigs.topBar.Set(a.reviewTopBarSnapshot(tab))
	tab.reviewSigs.leftMode.Set(a.reviewLeftModeSnapshot(tab))
	tab.reviewSigs.history.Set(a.reviewHistorySnapshot(tab))
	tab.reviewSigs.reader.Set(a.reviewReaderSnapshot(tab))
	tab.reviewSigs.drawer.Set(a.reviewDrawerSnapshot(tab))
}

func (a *app) captureDrawerReturnFocus(tab *repoTab) {
	if tab == nil {
		return
	}
	if tab.nav.fileToggleBtn.Focused() {
		tab.nav.drawerReturnFocus = tab.nav.fileToggleBtn
		return
	}
	tab.nav.drawerReturnFocus = tab.nav.fileToggleBtn
}

func (a *app) restoreDrawerReturnFocus(tab *repoTab) {
	if tab == nil {
		return
	}
	var zero ui.Element
	target := tab.nav.drawerReturnFocus
	tab.nav.drawerReturnFocus = zero
	if target != zero {
		target.Focus()
		if target.Focused() {
			return
		}
	}
	if a.fileView == 1 && tab.fileOutline.view != nil {
		tab.fileOutline.view.Focus()
		return
	}
	if tab.fileList.view != nil {
		tab.fileList.view.Focus()
		return
	}
	if tab.nav.fileToggleBtn != zero {
		tab.nav.fileToggleBtn.Focus()
	}
}

func (a *app) closeReviewFileDrawer(tab *repoTab) {
	if tab == nil || !tab.nav.fileDrawerOpen {
		return
	}
	tab.nav.fileDrawerOpen = false
	a.restoreDrawerReturnFocus(tab)
	a.updateWindowPage()
}

func (a *app) closeReviewSidebarDrawer(tab *repoTab) {
	if tab == nil || !tab.nav.sidebarDrawerOpen {
		return
	}
	tab.nav.sidebarDrawerOpen = false
	a.restoreDrawerReturnFocus(tab)
	a.updateWindowPage()
}

func (a *app) reviewToggleFilePane(tab *repoTab) {
	defer a.updateWindowPage()
	if tab == nil {
		return
	}
	layout := a.reviewLayoutFor(0, tab)
	if layout.narrow || (!layout.filePaneInline && !tab.nav.leftPaneCollapsed) {
		next := !tab.nav.fileDrawerOpen
		if next {
			a.captureDrawerReturnFocus(tab)
			tab.nav.fileDrawerOpen = true
			tab.nav.sidebarDrawerOpen = false
		} else {
			tab.nav.fileDrawerOpen = false
			a.restoreDrawerReturnFocus(tab)
		}
		return
	}
	tab.nav.leftPaneCollapsed = !tab.nav.leftPaneCollapsed
}

func (a *app) reviewToggleSidebar(tab *repoTab) {
	defer a.updateWindowPage()
	if tab == nil {
		return
	}
	next := !tab.nav.sidebarDrawerOpen
	if next {
		a.captureDrawerReturnFocus(tab)
		tab.nav.sidebarDrawerOpen = true
		// Mutual exclusion with overlay file drawer.
		layout := a.reviewLayoutFor(0, tab)
		if layout.sidebarOverlay {
			tab.nav.fileDrawerOpen = false
		}
	} else {
		tab.nav.sidebarDrawerOpen = false
		a.restoreDrawerReturnFocus(tab)
	}
}

func (a *app) reviewSetView(tab *repoTab, view reviewViewKind) {
	defer a.updateWindowPage()
	if tab == nil {
		return
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return
	}
	if !cur.target.allowsView(view) {
		return
	}
	if cur.target.view == view {
		return
	}
	a.checkpointReview(tab)
	pos := a.captureReviewReadingPos(tab)
	next := cur.target
	next.view = view

	// Cross-view line mapping: preserve logical line on same side, map across hunks on side change.
	if cur.target.view == reviewViewDiff && (view == reviewViewSource || view == reviewViewBlame) && tab.reader.diff != nil && pos.line > 0 {
		d := tab.reader.diff
		fromOld := pos.side == reviewSideOld || (pos.side == reviewSideAuto && cur.target.currentSide == reviewSideOld)
		wantOld := next.status == "D" || next.currentSide == reviewSideOld
		if fromOld && !wantOld {
			mapped, pureDeleted := mapDiffLineAcrossHunks(d.Hunks(), true, pos.line, d.Old.LineCount(), d.New.LineCount())
			if pureDeleted && next.baseRev.kind != "" && next.baseRev.kind != "empty" {
				// Pure deleted line: open old side when possible.
				oldTarget := next
				oldTarget.currentSide = reviewSideOld
				if oldTarget.allowsView(view) {
					next.currentSide = reviewSideOld
					pos.side = reviewSideOld
				} else {
					pos.line = mapped
					pos.side = reviewSideNew
				}
			} else {
				pos.line = mapped
				pos.side = reviewSideNew
			}
		} else if !fromOld && wantOld {
			mapped, _ := mapDiffLineAcrossHunks(d.Hunks(), false, pos.line, d.Old.LineCount(), d.New.LineCount())
			pos.line = mapped
			pos.side = reviewSideOld
		} else if wantOld {
			pos.side = reviewSideOld
		} else {
			pos.side = reviewSideNew
		}
		pos.pixelOffset = 0
		pos.highlight = true
	} else if (cur.target.view == reviewViewSource || cur.target.view == reviewViewBlame) && view == reviewViewDiff && pos.line > 0 {
		pos.pixelOffset = 0
		pos.highlight = true
	}

	tab.nav.updateReviewInPlace(next, pos, true)
	a.loadReviewTarget(tab)
}

func (a *app) reviewSetLeftPane(tab *repoTab, mode reviewLeftPaneMode) {
	defer a.updateWindowPage()
	if tab == nil {
		return
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return
	}
	if cur.target.leftPane != mode {
		if mode == reviewLeftHistory {
			a.checkpointReview(tab)
			cur.historyOrigin, cur.historyPos = cur.target, cur.pos.clone()
			next := cur.target
			next.leftPane = reviewLeftHistory
			tab.nav.updateReviewInPlace(next, cur.pos, false)
			a.loadReviewFileHistory(tab, false)
		} else {
			tab.history.compareOrder = nil
			if cur.historyOrigin.path != "" {
				restored := cur.historyOrigin
				restored.leftPane = reviewLeftFiles
				pos := cur.historyPos
				tab.nav.updateReviewInPlace(restored, pos, false)
				a.loadReviewTarget(tab)
			} else {
				next := cur.target
				next.leftPane = reviewLeftFiles
				next.compareActive = false
				tab.nav.updateReviewInPlace(next, cur.pos, false)
				a.loadReviewTarget(tab)
			}
		}
	}
	layout := a.reviewLayoutFor(0, tab)
	if layout.narrow {
		if !tab.nav.fileDrawerOpen {
			a.captureDrawerReturnFocus(tab)
		}
		tab.nav.fileDrawerOpen = true
		tab.nav.sidebarDrawerOpen = false
	} else {
		tab.nav.leftPaneCollapsed = false
	}
}

func middleTruncatePath(path string, maxRunes int) string {
	if maxRunes <= 0 {
		return path
	}
	runes := []rune(path)
	if len(runes) <= maxRunes {
		return path
	}
	if maxRunes <= 5 {
		return string(runes[:maxRunes])
	}
	slash := strings.LastIndex(path, "/")
	if slash >= 0 {
		base := []rune(path[slash+1:])
		if len(base)+5 < maxRunes {
			headLen := maxRunes - len(base) - 4 // ".../"
			if headLen < 1 {
				headLen = 1
			}
			return string(runes[:headLen]) + "…/" + string(base)
		}
	}
	head := (maxRunes - 1) / 2
	tail := maxRunes - 1 - head
	return string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
}

func (a *app) reviewSourceLabel(tab *repoTab, src reviewSource) string {
	switch src.kind {
	case reviewSourceWorktree:
		return tr("未提交改动")
	case reviewSourceCommit:
		return shortHash(src.to)
	case reviewSourceCompare:
		from := src.fromLabel
		if from == "" {
			from = shortHash(src.from)
		}
		to := src.toLabel
		if to == "" {
			to = shortHash(src.to)
		}
		if src.threeDot {
			return from + "..." + to
		}
		return from + ".." + to
	case reviewSourceRepoTree:
		if src.toLabel != "" && src.toLabel != "worktree" {
			return src.toLabel
		}
		return tr("源码")
	default:
		return ""
	}
}

func reviewSnapshotBadge(target reviewFileTarget) string {
	if target.compareActive {
		b := target.compareBase.label
		if b == "" && target.compareBase.hash != zeroHash {
			b = shortHash(target.compareBase.hash)
		}
		t := target.compareTarget.label
		if t == "" && target.compareTarget.hash != zeroHash {
			t = shortHash(target.compareTarget.hash)
		}
		if b != "" && t != "" {
			return b + " → " + t
		}
	}
	if target.historySnapshot != zeroHash {
		return shortHash(target.historySnapshot)
	}
	if target.targetRev.kind == "commit" && target.targetRev.hash != zeroHash {
		return shortHash(target.targetRev.hash)
	}
	return ""
}

func (a *app) reviewScreen(tab *repoTab) {
	c := ui.Current()
	tab.reviewSigs.ensure(a, tab)
	ui.DynamicOn(func() bool {
		_ = tab.reviewSigs.drawer.Get()
		return a.reviewLayoutFor(c.Size().Get().Width, tab).filePaneInline
	}, func(bool) {
		winW := c.Size().Peek().Width
		layout := a.reviewLayoutFor(winW, tab)

		ui.Column().Key(fmt.Sprintf("review-screen-%d", tab.id)).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
			if !a.chromeHostsReviewTopBar {
				ui.DynamicOn(tab.reviewSigs.topBar.Get, func(reviewTopBarState) {
					a.reviewTopBar(tab, a.reviewLayoutFor(c.Size().Peek().Width, tab))
				})
			}
			bodyHost := ui.Box().Key("review-body-host").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0))
			if a.chromeHostsReviewTopBar {
				bodyHost.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border))
			}
			bodyHost.Children(func() {
				if layout.filePaneInline {
					w := tab.nav.leftPaneWidth
					if w <= 0 {
						w = layout.filePaneWidth
						tab.nav.leftPaneWidth = w
					}
					splitSig := draftSignal(&tab.nav.leftPaneWidth)
					ui.Watch(splitSig.Get, func(value, previous float32) {
						if value != previous && value > 0 {
							a.reviewFilePaneWidth = max(reviewMinFilePaneW, min(value, reviewMaxFilePaneW))
							a.queueSession()
						}
					})
					ui.Split(splitSig, func() {
						a.reviewLeftPane(tab, layout)
					}, func() {
						a.reviewReaderPane(tab)
					}).Reset(reviewWideFilePaneW).Key(fmt.Sprintf("review-split-%d", tab.id)).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0))
				} else {
					a.reviewReaderPane(tab)
				}

				type overlays struct{ files, sidebar bool }
				ui.DynamicOn(func() overlays {
					_ = tab.reviewSigs.drawer.Get()
					l := a.reviewLayoutFor(c.Size().Get().Width, tab)
					return overlays{l.filePaneOverlay, l.sidebarOverlay}
				}, func(overlays) {
					curLayout := a.reviewLayoutFor(c.Size().Peek().Width, tab)
					if curLayout.filePaneOverlay {
						a.reviewFileDrawerOverlay(tab, curLayout)
					}
					if curLayout.sidebarOverlay {
						a.reviewSidebarOverlay(tab)
					}
				})
			})
		})
	})
}

func (a *app) reviewChromeToolbar(tab *repoTab, padR, rightPadL, rightW float32, sidebarOpen bool) {
	tab.reviewSigs.ensure(a, tab)
	winW := ui.Current().Size().Peek().Width
	maxPathRunes := 48
	if rightW > 0 && rightW < 620 {
		maxPathRunes = 24
	} else if rightW > 0 && rightW < 820 {
		maxPathRunes = 34
	}
	ui.DynamicOn(tab.reviewSigs.topBar.Get, func(reviewTopBarState) {
		ui.Row().Key("review-chrome-toolbar").Style(
			style.Width(style.Fill), style.Height(style.Fill),
			style.Padding(0, padR, 0, rightPadL), style.Gap(6), style.Align(style.Center),
		).Children(func() {
			if !sidebarOpen {
				ui.Box().Style(
					style.Width(1), style.Height(16), style.Margin(0, 2, 0, 0),
					style.Background(style.Palette.Border.Alpha(0.75)), style.NoShrink(true),
				)
			}
			a.reviewTopBarContents(tab, a.reviewLayoutFor(winW, tab), maxPathRunes)
		})
	})
}

func (a *app) reviewTopBar(tab *repoTab, layout reviewLayoutPlan) {
	maxPathRunes := 48
	if layout.narrow {
		maxPathRunes = 26
	}
	ui.Row().Key("review-top-bar").Style(
		style.Width(style.Fill), style.Height(38), style.Padding(0, 10), style.Gap(6),
		style.Align(style.Center), style.NoShrink(true),
		style.Background(style.Palette.Surface),
		style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border),
	).Children(func() {
		a.reviewTopBarContents(tab, layout, maxPathRunes)
	})
}

func (a *app) reviewTopBarContents(tab *repoTab, layout reviewLayoutPlan, maxPathRunes int) {
	if a.reviewBuildCounters != nil {
		a.reviewBuildCounters.topBar++
	}
	tab.reviewSigs.ensure(a, tab)
	cur, hasCur := tab.nav.currentEntry()
	var src reviewSource
	var target reviewFileTarget
	if hasCur {
		src = cur.source
		target = cur.target
	}
	repoName := a.dockerTabLabel(tab)
	versionLabel := a.reviewSourceLabel(tab, src)
	pathLabel := middleTruncatePath(target.path, maxPathRunes)
	snapBadge := reviewSnapshotBadge(target)
	if snapBadge == versionLabel {
		snapBadge = ""
	}

	// Back / Forward navigation buttons.
	paneIconButton("review-nav-back", tr("后退"), iconChevronLeft).Disabled(!tab.nav.canGoBack()).OnClick(func() {
		a.reviewGoBack(tab)
	})
	paneIconButton("review-nav-forward", tr("前进"), iconChevronRight).Disabled(!tab.nav.canGoForward()).OnClick(func() {
		a.reviewGoForward(tab)
	})

	// File pane toggle.
	fileToggleBtn := paneIconButton("review-toggle-files", tr("文件列表"), iconPanelLeft).Ref(&tab.nav.fileToggleBtn).OnClick(func() {
		a.reviewToggleFilePane(tab)
	})
	fileToggleBtn.Style(style.When(func() bool {
		d := tab.reviewSigs.drawer.Get()
		curLayout := a.reviewLayoutFor(layout.winW, tab)
		return curLayout.filePaneInline || (curLayout.filePaneOverlay && d.fileDrawerOpen)
	}, style.Background(style.Palette.SurfaceHover)))

	// Breadcrumb: Back-to-Repo pill / Version / FilePath + Snapshot Hash
	ui.Row().Key("review-breadcrumb").Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
		repoBtn := ui.ButtonBase().Key("review-breadcrumb-repo").Label(repoName).Tooltip(tr("返回时间线")+" (Esc)").
			Style(
				style.Height(26), style.Padding(0, 9, 0, 7), style.Gap(5), style.Radius(7),
				style.Align(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer),
				style.Background(style.LightDark(style.RGBA(15, 23, 42, 0.045), style.RGBA(255, 255, 255, 0.06))),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.6)),
				style.Hover(
					style.Background(style.Palette.SurfaceHover),
					style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.85)),
				),
				style.Pressed(
					style.Background(style.Palette.SurfacePressed),
					style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.9)),
				),
			).Style(colorMotion()).OnClick(func() {
			a.exitReviewMode(tab)
		})
		repoBtn.Children(func() {
			ui.Icon(iconBack).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			ui.Text(repoName).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
		})

		if versionLabel != "" {
			ui.Text("/").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted.Alpha(0.5)), style.NoShrink(true))
			verBtn := ui.ButtonBase().Key("review-breadcrumb-version").Label(versionLabel).Tooltip(tr("查看文件历史")).
				Style(style.Padding(2, 6), style.Radius(5), style.NoShrink(true), style.Cursor(style.CursorPointer),
					style.Hover(style.Background(style.Palette.SurfaceHover)),
					style.Pressed(style.Background(style.Palette.SurfacePressed)),
				).OnClick(func() {
				a.reviewSetLeftPane(tab, reviewLeftHistory)
			})
			verBtn.Children(func() {
				ui.Text(versionLabel).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			})
		}

		if target.path != "" {
			ui.Text("/").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted.Alpha(0.5)), style.NoShrink(true))
			ui.Text(pathLabel).Key("review-breadcrumb-path").Tooltip(target.path).
				Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
		}

		if snapBadge != "" && snapBadge != versionLabel {
			chip("review-snapshot-hash", snapBadge, chipStyle{
				Text:       style.Palette.TextMuted,
				Background: style.Palette.Background,
				Border:     style.Palette.Border,
				FontSize:   11.5,
			})
		}
	})

	// Narrow screen commit entry in top bar for writable worktree review.
	if layout.narrow && src.kind == reviewSourceWorktree && !target.compareActive {
		ui.Button(tr("提交")).Key("review-narrow-commit").Style(style.NoShrink(true)).OnClick(func() {
			a.captureDrawerReturnFocus(tab)
			tab.nav.fileDrawerOpen = true
			tab.nav.sidebarDrawerOpen = false
			if cur, ok := tab.nav.currentEntry(); ok && cur.target.leftPane != reviewLeftFiles {
				next := cur.target
				next.leftPane = reviewLeftFiles
				tab.nav.updateReviewInPlace(next, cur.pos, false)
			}
			a.updateWindowPage()
		})
	}

	// Diff / 源码 / Blame segmented switch.
	a.reviewViewSwitch(tab, target)
}

type reviewViewPillMatch struct{}
type reviewLeftPillMatch struct{}

func (a *app) reviewViewSwitch(tab *repoTab, target reviewFileTarget) {
	th := ui.Current().Theme()
	type viewSwitchItem struct {
		view  reviewViewKind
		key   string
		label string
	}
	items := make([]viewSwitchItem, 0, 4)
	if target.allowsView(reviewViewConflict) {
		items = append(items, viewSwitchItem{reviewViewConflict, "review-view-conflict", tr("解决")})
	}
	items = append(items,
		viewSwitchItem{reviewViewDiff, "review-view-diff", tr("Diff")},
		viewSwitchItem{reviewViewSource, "review-view-source", tr("源码")},
		viewSwitchItem{reviewViewBlame, "review-view-blame", tr("行追溯")},
	)
	ui.Row().Key("review-view-switch").Style(
		style.Height(26), style.Align(style.Stretch), style.Padding(2), style.Gap(2), style.Radius(7), style.NoShrink(true),
		style.Background(segmentedTrackBg(th)),
		style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)),
	).Children(func() {
		for _, it := range items {
			v := it.view
			active := target.view == v
			disabled := !target.allowsView(v)
			btn := ui.ButtonBase().Key(it.key).
				Role(ui.RoleRadio).Checked(active).Disabled(disabled).
				Label(it.label).
				Style(
					style.Padding(0, 9), style.Radius(5),
					style.Align(style.Center), style.Justify(style.Center),
					style.Cursor(style.CursorPointer), colorMotion(),
				)
			if !active && !disabled {
				btn.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.7))))
			}
			btn.Children(func() {
				if active {
					mountActiveSegmentPill("review-view-active-pill", 5, reviewViewPillMatch{}, th)
				}
				col := style.Palette.TextMuted
				weight := style.Weight(500)
				if active {
					col = style.Palette.Text
					weight = style.Weight(600)
				} else if disabled {
					col = style.Palette.TextMuted.Alpha(0.45)
				}
				ui.Text(it.label).Style(style.FontSize(12), style.FontWeight(weight), style.TextColor(col), style.SingleLine(true), style.ZIndex(1))
			})
			btn.OnClick(func() {
				a.reviewSetView(tab, v)
			})
		}
	})
}

func (a *app) reviewLeftPane(tab *repoTab, layout reviewLayoutPlan) {
	ui.DynamicOn(tab.reviewSigs.leftMode.Get, func(reviewLeftModeState) {
		if a.reviewBuildCounters != nil {
			a.reviewBuildCounters.leftPane++
		}
		cur, hasCur := tab.nav.currentEntry()
		mode := reviewLeftFiles
		if hasCur {
			mode = cur.target.leftPane
		}
		ui.Column().Key(fmt.Sprintf("review-left-pane-%d", tab.id)).Style(
			style.Grow(1), style.MinWidth(reviewMinFilePaneW), style.MinHeight(0),
			style.Background(style.Palette.Background),
			style.BorderWidth(0, 1, 0, 0), style.BorderColor(style.Palette.Border),
		).Children(func() {
			// Top mode switch: 改动文件 | 历史
			th := ui.Current().Theme()
			ui.Row().Key("review-left-mode").Style(
				style.Width(style.Fill), style.Padding(6, 8),
				style.Align(style.Center), style.NoShrink(true),
				style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border),
			).Children(func() {
				filesLabel := tr("改动文件")
				if hasCur && cur.source.kind == reviewSourceRepoTree {
					filesLabel = tr("源码")
				}
				modes := []struct {
					m     reviewLeftPaneMode
					key   string
					label string
				}{
					{reviewLeftFiles, "review-left-files-tab", filesLabel},
					{reviewLeftHistory, "review-left-history-tab", tr("历史")},
				}
				ui.Row().Key("review-left-mode-track").Style(
					style.Width(style.Fill), style.Height(28), style.Align(style.Stretch), style.Padding(2), style.Gap(2), style.Radius(8),
					style.Background(segmentedTrackBg(th)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)),
				).Children(func() {
					for _, it := range modes {
						m := it.m
						active := mode == m
						btn := ui.ButtonBase().Key(it.key).
							Role(ui.RoleTab).Checked(active).Label(it.label).
							Style(
								style.Grow(1), style.Radius(6),
								style.Align(style.Center), style.Justify(style.Center),
								style.Cursor(style.CursorPointer), colorMotion(),
							)
						if !active {
							btn.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.7))))
						}
						btn.Children(func() {
							if active {
								mountActiveSegmentPill("review-left-active-pill", 6, reviewLeftPillMatch{}, th)
							}
							col := style.Palette.TextMuted
							weight := style.Weight(500)
							if active {
								col = style.Palette.Text
								weight = style.Weight(600)
							}
							ui.Text(it.label).Style(style.FontSize(12), style.FontWeight(weight), style.TextColor(col), style.SingleLine(true), style.ZIndex(1))
						})
						btn.OnClick(func() {
							a.reviewSetLeftPane(tab, m)
						})
					}
				})
			})

			if mode == reviewLeftHistory {
				a.reviewHistoryPane(tab)
				return
			}
			if hasCur && cur.source.kind == reviewSourceRepoTree {
				a.sourceTreePane(tab, tab.ensureSourceView())
				return
			}
			a.inspectFilesPane(tab)
		})
	})
}

func (a *app) reviewHistoryPane(tab *repoTab) {
	ui.DynamicOn(tab.reviewSigs.history.Get, func(reviewHistoryViewState) {
		a.renderReviewHistoryPane(tab)
	})
}

func (a *app) reviewFileDrawerOverlay(tab *repoTab, layout reviewLayoutPlan) {
	t := ui.Current().Theme()
	ui.Box().Key("review-file-drawer-backdrop").Style(
		style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Right(0),
		style.ZIndex(18), style.Background(style.RGBA(0, 0, 0, 0.20)),
	).OnClick(func() {
		a.closeReviewFileDrawer(tab)
	})
	drawer := ui.Column().Key(fmt.Sprintf("review-file-drawer-%d", tab.id)).Style(
		style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0),
		style.Width(layout.filePaneWidth), style.ZIndex(19),
		style.Background(style.Palette.Background), style.Overflow(style.Clip),
	)
	if t.Dark {
		drawer.Style(style.Shadow(style.BoxShadow{X: 8, Y: 0, Blur: 24, Color: style.RGBA(0, 0, 0, 0.45)}))
	} else {
		drawer.Style(style.Shadow(style.BoxShadow{X: 8, Y: 0, Blur: 24, Color: style.RGBA(15, 23, 42, 0.16)}))
	}
	drawer.Children(func() {
		a.reviewLeftPane(tab, layout)
	})
}

func (a *app) reviewSidebarOverlay(tab *repoTab) {
	t := ui.Current().Theme()
	w := a.repoSplit
	if w <= 0 {
		w = defaultSidebarWidth
	}
	ui.Box().Key("review-sidebar-drawer-backdrop").Style(
		style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Right(0),
		style.ZIndex(20), style.Background(style.RGBA(0, 0, 0, 0.22)),
	).OnClick(func() {
		a.closeReviewSidebarDrawer(tab)
	})
	drawer := ui.Column().Key(fmt.Sprintf("review-sidebar-drawer-%d", tab.id)).Style(
		style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0),
		style.Width(w), style.ZIndex(21),
		style.Background(repoSidebarBackground(t)), style.Overflow(style.Clip),
		style.BorderWidth(0, 1, 0, 0), style.BorderColor(style.Palette.Border),
	)
	if t.Dark {
		drawer.Style(style.Shadow(style.BoxShadow{X: 8, Y: 0, Blur: 28, Color: style.RGBA(0, 0, 0, 0.5)}))
	} else {
		drawer.Style(style.Shadow(style.BoxShadow{X: 8, Y: 0, Blur: 28, Color: style.RGBA(15, 23, 42, 0.18)}))
	}
	drawer.Children(func() {
		a.repoList()
	})
}

func (a *app) reviewReaderPane(tab *repoTab) {
	ui.Column().Key(fmt.Sprintf("review-reader-pane-%d", tab.id)).Ref(&tab.reader.readerPaneEl).Style(
		style.Grow(1), style.MinWidth(0), style.MinHeight(0),
		style.Background(style.Palette.Background),
	).Children(func() {
		ui.DynamicOn(tab.reviewSigs.reader.Get, func(reviewReaderViewState) {
			a.renderReviewReader(tab, a.reviewLayoutFor(ui.Current().Size().Peek().Width, tab))
		})
	})
}
