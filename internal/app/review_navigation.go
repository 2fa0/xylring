package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	maxReviewNavEntries  = 100
	maxReviewRecentFiles = 30
)

type workspaceMode uint8

const (
	workspaceModeTimeline workspaceMode = iota
	workspaceModeReview
)

type reviewSourceKind uint8

const (
	reviewSourceNone reviewSourceKind = iota
	reviewSourceWorktree
	reviewSourceCommit
	reviewSourceCompare
	reviewSourceRepoTree
)

type reviewViewKind uint8

const (
	reviewViewDiff reviewViewKind = iota
	reviewViewSource
	reviewViewBlame
	reviewViewConflict
)

type reviewSide uint8

const (
	reviewSideAuto reviewSide = iota
	reviewSideOld
	reviewSideNew
)

type reviewLeftPaneMode uint8

const (
	reviewLeftFiles reviewLeftPaneMode = iota
	reviewLeftHistory
)

type reviewFocusArea uint8

const (
	reviewFocusNone reviewFocusArea = iota
	reviewFocusTimeline
	reviewFocusFileList
	reviewFocusHistoryList
	reviewFocusCode
	reviewFocusCommitBox
)

// timelineReturnPoint snapshots the timeline state when entering review.
// Drilling into another commit from review preserves this return point.
type timelineReturnPoint struct {
	valid            bool
	query            historyQuery
	selectedHash     [20]byte
	worktree         bool
	topHash          [20]byte
	topIdx           int
	scrollY          float32
	inspectParent    int
	inspectorOpen    bool
	inspectorFileKey string
	focus            reviewFocusArea
}

// reviewSource identifies the file collection shown in the left pane of review mode.
type reviewSource struct {
	kind      reviewSourceKind
	from      [20]byte
	to        [20]byte
	fromLabel string
	toLabel   string
	threeDot  bool
	parentIdx int
	anchor    string
}

func (s reviewSource) key() string {
	switch s.kind {
	case reviewSourceWorktree:
		return "worktree"
	case reviewSourceCommit:
		return fmt.Sprintf("commit:%s:%d:%s", hashHex(s.to), s.parentIdx, hashHex(s.from))
	case reviewSourceCompare:
		dots := ".."
		if s.threeDot {
			dots = "..."
		}
		return fmt.Sprintf("compare:%s%s%s", hashHex(s.from), dots, hashHex(s.to))
	case reviewSourceRepoTree:
		rev := s.toLabel
		if s.to != zeroHash {
			rev = hashHex(s.to)
		}
		if rev == "" {
			rev = "worktree"
		}
		return "tree:" + rev
	default:
		return ""
	}
}

// reviewVersionRef identifies one concrete version of a file (commit blob, index, worktree, or empty tree).
type reviewVersionRef struct {
	kind  string // "", "worktree", "index", "commit", "empty"
	hash  [20]byte
	rev   string
	path  string
	label string
}

func (r reviewVersionRef) key() string {
	if r.kind == "" && r.hash == zeroHash && r.rev == "" && r.path == "" {
		return ""
	}
	if r.kind == "commit" {
		ref := hashHex(r.hash)
		if r.hash == zeroHash && r.rev != "" {
			ref = r.rev
		}
		return "commit:" + ref + ":" + r.path
	}
	return r.kind + ":" + r.path
}

// reviewFileTarget is a lightweight value identifying what is being read in the review pane.
type reviewFileTarget struct {
	side                fileSide
	status              string
	extra               string
	oldPath             string
	path                string
	baseRev             reviewVersionRef
	targetRev           reviewVersionRef
	currentSide         reviewSide
	view                reviewViewKind
	leftPane            reviewLeftPaneMode
	historySnapshot     [20]byte
	historySnapshotKind string // "", "worktree", "index", "commit"
	compareActive       bool
	compareBase         reviewVersionRef
	compareTarget       reviewVersionRef
}

func (t reviewFileTarget) fileIdentityKey() string {
	return fileChange{path: t.path, side: t.side}.rowKey()
}

func (t reviewFileTarget) key() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%s|%s|%s|%s|%d|%d|%d|%s:%s",
		t.side, t.oldPath, t.path,
		t.baseRev.key(), t.targetRev.key(),
		t.currentSide, t.view, t.leftPane,
		t.historySnapshotKind, hashHex(t.historySnapshot),
	)
	if t.compareActive {
		fmt.Fprintf(&b, "|cmp:%s->%s", t.compareBase.key(), t.compareTarget.key())
	}
	return b.String()
}

func (t reviewFileTarget) readingPosKey(sourceKey string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|%s|%s|%s|%d",
		sourceKey, t.side, t.path,
		t.baseRev.key(), t.targetRev.key(), t.view,
	)
	if t.compareActive {
		fmt.Fprintf(&b, "|cmp:%s->%s", t.compareBase.key(), t.compareTarget.key())
	}
	return b.String()
}

// reviewReadingPos stores lightweight scroll/cursor state for a target.
type reviewReadingPos struct {
	line            int
	side            reviewSide
	pixelOffset     float32
	horizScroll     float32
	expandedRegions []string
	focus           reviewFocusArea
	highlight       bool
}

func (p reviewReadingPos) clone() reviewReadingPos {
	out := p
	if len(p.expandedRegions) > 0 {
		out.expandedRegions = slices.Clone(p.expandedRegions)
	}
	return out
}

type reviewNavEntry struct {
	historyOrigin reviewFileTarget
	historyPos    reviewReadingPos

	mode        workspaceMode
	returnPoint timelineReturnPoint
	source      reviewSource
	target      reviewFileTarget
	pos         reviewReadingPos
}

func (e reviewNavEntry) sameDestination(other reviewNavEntry) bool {
	if e.mode != other.mode {
		return false
	}
	if e.mode == workspaceModeTimeline {
		return e.returnPoint.query == other.returnPoint.query &&
			e.returnPoint.selectedHash == other.returnPoint.selectedHash &&
			e.returnPoint.worktree == other.returnPoint.worktree
	}
	return e.source.key() == other.source.key() && e.target.key() == other.target.key()
}

type reviewRecentFile struct {
	source    reviewSource
	sourceKey string
	side      fileSide
	path      string
	oldPath   string
	target    reviewFileTarget
	pos       reviewReadingPos
	usedAt    time.Time
}

func (r reviewRecentFile) dedupKey() string {
	return fmt.Sprintf("%s\x00%d\x00%s", r.sourceKey, r.side, r.path)
}

type reviewLoadRequest struct {
	tabID            int
	targetKey        string
	contentGen       uint64
	ignoreWhitespace bool
	diffLayout       int
	seq              uint64
}

// reviewNavState holds per-worktree navigation history, recent files, reading positions,
// and async load tracking. It lives on repoTab and is keyed by canonical worktree root.
type reviewNavState struct {
	repoKey          string
	mode             workspaceMode
	entries          []reviewNavEntry
	cursor           int
	restoring        bool
	recent           []reviewRecentFile
	positions        map[string]reviewReadingPos
	lastViewByFile   map[string]reviewViewKind
	lastFileBySource map[string]string

	contentRev uint64
	dataRev    uint64
	loadSeq    uint64
	activeLoad reviewLoadRequest

	leftPaneWidth      float32
	leftPaneCollapsed  bool
	fileDrawerOpen     bool
	sidebarDrawerOpen  bool
	drawerReturnFocus  ui.Element
	historyReturnFocus ui.Element
	fileToggleBtn      ui.Element
}

func canonicalWorktreeKey(path string) string {
	if path == "" || isDockerRepoPath(path) {
		return path
	}
	cleaned := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return cleaned
}

func newReviewNavState(repoPath string) reviewNavState {
	return reviewNavState{
		repoKey:          canonicalWorktreeKey(repoPath),
		mode:             workspaceModeTimeline,
		cursor:           -1,
		positions:        map[string]reviewReadingPos{},
		lastViewByFile:   map[string]reviewViewKind{},
		lastFileBySource: map[string]string{},
	}
}

func (s *reviewNavState) ensureInit(repoPath string) {
	if s.repoKey == "" && repoPath != "" {
		s.repoKey = canonicalWorktreeKey(repoPath)
	}
	if s.positions == nil {
		s.positions = map[string]reviewReadingPos{}
	}
	if s.lastViewByFile == nil {
		s.lastViewByFile = map[string]reviewViewKind{}
	}
	if s.lastFileBySource == nil {
		s.lastFileBySource = map[string]string{}
	}
	if len(s.entries) == 0 {
		s.cursor = -1
	}
}

func (s *reviewNavState) currentEntry() (*reviewNavEntry, bool) {
	if s.cursor < 0 || s.cursor >= len(s.entries) {
		return nil, false
	}
	return &s.entries[s.cursor], true
}

func (s *reviewNavState) canGoBack() bool {
	return s.cursor > 0 && s.cursor < len(s.entries)
}

func (s *reviewNavState) canGoForward() bool {
	return s.cursor >= 0 && s.cursor < len(s.entries)-1
}

func (s *reviewNavState) bumpContentRev() {
	s.contentRev++
}

func (s *reviewNavState) bumpDataRev() {
	s.dataRev++
}

func (s *reviewNavState) currentSourceKey() string {
	if cur, ok := s.currentEntry(); ok && cur.mode == workspaceModeReview {
		return cur.source.key()
	}
	return ""
}

func (s *reviewNavState) currentTargetKey() string {
	if cur, ok := s.currentEntry(); ok && cur.mode == workspaceModeReview {
		return cur.target.key()
	}
	return ""
}

func (s *reviewNavState) saveReadingPos(source reviewSource, target reviewFileTarget, pos reviewReadingPos) {
	if target.path == "" {
		return
	}
	s.ensureInit("")
	key := target.readingPosKey(source.key())
	s.positions[key] = pos.clone()
	if !target.compareActive {
		viewKey := source.key() + "\x00" + target.fileIdentityKey()
		s.lastViewByFile[viewKey] = target.view
	}
	if srcKey := source.key(); srcKey != "" {
		s.lastFileBySource[srcKey] = target.fileIdentityKey()
	}
}

func (s *reviewNavState) readingPosFor(source reviewSource, target reviewFileTarget) (reviewReadingPos, bool) {
	if s.positions == nil || target.path == "" {
		return reviewReadingPos{}, false
	}
	pos, ok := s.positions[target.readingPosKey(source.key())]
	return pos.clone(), ok
}

func (s *reviewNavState) lastViewFor(source reviewSource, fileKey string) (reviewViewKind, bool) {
	if s.lastViewByFile == nil || fileKey == "" {
		return reviewViewDiff, false
	}
	v, ok := s.lastViewByFile[source.key()+"\x00"+fileKey]
	return v, ok
}

func (s *reviewNavState) lastFileForSource(source reviewSource) string {
	if s.lastFileBySource == nil {
		return ""
	}
	return s.lastFileBySource[source.key()]
}

func (s *reviewNavState) recordRecentFile(source reviewSource, target reviewFileTarget, pos reviewReadingPos) {
	if target.path == "" || source.kind == reviewSourceNone {
		return
	}
	s.ensureInit("")
	rec := reviewRecentFile{
		source:    source,
		sourceKey: source.key(),
		side:      target.side,
		path:      target.path,
		oldPath:   target.oldPath,
		target:    target,
		pos:       pos.clone(),
		usedAt:    time.Now(),
	}
	key := rec.dedupKey()
	for i := range s.recent {
		if s.recent[i].dedupKey() == key {
			s.recent = slices.Delete(s.recent, i, i+1)
			break
		}
	}
	s.recent = slices.Insert(s.recent, 0, rec)
	if len(s.recent) > maxReviewRecentFiles {
		s.recent = s.recent[:maxReviewRecentFiles]
	}
}

// updateTimeline updates the active timeline entry in-place (or seeds entry 0).
// Pure timeline selection/filter/scroll does not push a new history entry and does not
// truncate forward entries when triggered by scroll/focus/restore.
func (s *reviewNavState) updateTimeline(rp timelineReturnPoint, activeChange bool) {
	s.ensureInit("")
	rp.valid = true
	if cur, ok := s.currentEntry(); ok && cur.mode == workspaceModeTimeline {
		cur.returnPoint = rp
		if activeChange && !s.restoring && s.cursor < len(s.entries)-1 {
			s.entries = s.entries[:s.cursor+1]
		}
		return
	}
	if len(s.entries) == 0 {
		s.entries = append(s.entries, reviewNavEntry{
			mode:        workspaceModeTimeline,
			returnPoint: rp,
		})
		s.cursor = 0
		s.mode = workspaceModeTimeline
	}
}

// pushReview appends a new review navigation entry (e.g. entering review from timeline,
// jumping to another commit from Blame, tracing parent, or Cmd+P to a different target).
// If entering from timeline, rp is captured as the entry's returnPoint.
// If already in review, the existing returnPoint is preserved unless an explicit valid rp is given.
func (s *reviewNavState) pushReview(source reviewSource, target reviewFileTarget, pos reviewReadingPos, rp *timelineReturnPoint) {
	s.ensureInit("")
	if s.restoring {
		return
	}
	var returnPoint timelineReturnPoint
	if cur, ok := s.currentEntry(); ok {
		if cur.mode == workspaceModeReview {
			s.saveReadingPos(cur.source, cur.target, cur.pos)
			returnPoint = cur.returnPoint
		} else {
			returnPoint = cur.returnPoint
		}
	}
	if rp != nil && rp.valid {
		returnPoint = *rp
	}
	if len(s.entries) == 0 && returnPoint.valid {
		s.entries = append(s.entries, reviewNavEntry{
			mode:        workspaceModeTimeline,
			returnPoint: returnPoint,
		})
		s.cursor = 0
	}
	entry := reviewNavEntry{
		mode:        workspaceModeReview,
		returnPoint: returnPoint,
		source:      source,
		target:      target,
		pos:         pos.clone(),
	}
	if cur, ok := s.currentEntry(); ok && cur.sameDestination(entry) {
		cur.pos = entry.pos
		cur.source = entry.source
		cur.target = entry.target
		s.mode = workspaceModeReview
		s.saveReadingPos(source, target, pos)
		s.recordRecentFile(source, target, pos)
		return
	}
	s.appendEntry(entry)
	s.mode = workspaceModeReview
	s.saveReadingPos(source, target, pos)
	s.recordRecentFile(source, target, pos)
	s.bumpContentRev()
}

// updateReviewInPlace updates the current review entry in-place for same-source file switch,
// view switch, opening history pane, clicking a snapshot, or scroll.
// When activeChange is true (user actively switched file/version/view), forward entries
// after the cursor are truncated. Pure scroll/focus/restore passes activeChange=false.
func (s *reviewNavState) updateReviewInPlace(target reviewFileTarget, pos reviewReadingPos, activeChange bool) {
	s.ensureInit("")
	cur, ok := s.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return
	}
	prevTargetKey := cur.target.key()
	if cur.target.path != "" && prevTargetKey != target.key() {
		s.saveReadingPos(cur.source, cur.target, cur.pos)
	}
	if activeChange && !s.restoring && s.cursor < len(s.entries)-1 {
		s.entries = s.entries[:s.cursor+1]
		cur = &s.entries[s.cursor]
	}
	cur.target = target
	cur.pos = pos.clone()
	s.saveReadingPos(cur.source, target, pos)
	if activeChange && target.path != "" {
		s.recordRecentFile(cur.source, target, pos)
	}
	if prevTargetKey != target.key() {
		s.bumpContentRev()
	}
}

// enterDualCompare pushes a navigation entry when entering dual-version compare.
// Swapping direction updates the current compare entry in-place.
func (s *reviewNavState) enterDualCompare(base, target reviewVersionRef, pos reviewReadingPos) {
	s.ensureInit("")
	cur, ok := s.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return
	}
	nextTarget := cur.target
	nextTarget.compareActive = true
	nextTarget.compareBase = base
	nextTarget.compareTarget = target
	nextTarget.view = reviewViewDiff
	if cur.target.compareActive {
		// Already in dual-version compare (e.g. swapping direction): update in-place.
		s.updateReviewInPlace(nextTarget, pos, true)
		return
	}
	origin, originPos := cur.historyOrigin, cur.historyPos.clone()
	s.pushReview(cur.source, nextTarget, pos, nil)
	s.entries[s.cursor].historyOrigin, s.entries[s.cursor].historyPos = origin, originPos
}

func (s *reviewNavState) swapDualCompare() bool {
	cur, ok := s.currentEntry()
	if !ok || cur.mode != workspaceModeReview || !cur.target.compareActive {
		return false
	}
	nextTarget := cur.target
	nextTarget.compareBase, nextTarget.compareTarget = nextTarget.compareTarget, nextTarget.compareBase
	s.updateReviewInPlace(nextTarget, cur.pos, true)
	return true
}

// exitReviewToTimeline restores the associated timelineReturnPoint and appends a timeline
// entry so Back can reopen the review target.
func (s *reviewNavState) exitReviewToTimeline() (timelineReturnPoint, bool) {
	s.ensureInit("")
	cur, ok := s.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		s.mode = workspaceModeTimeline
		return timelineReturnPoint{}, false
	}
	s.saveReadingPos(cur.source, cur.target, cur.pos)
	rp := cur.returnPoint
	entry := reviewNavEntry{
		mode:        workspaceModeTimeline,
		returnPoint: rp,
	}
	s.appendEntry(entry)
	s.mode = workspaceModeTimeline
	s.fileDrawerOpen = false
	s.sidebarDrawerOpen = false
	s.bumpContentRev()
	return rp, true
}

func (s *reviewNavState) goBack(currentPos *reviewReadingPos) (reviewNavEntry, bool) {
	if !s.canGoBack() {
		return reviewNavEntry{}, false
	}
	if cur, ok := s.currentEntry(); ok && cur.mode == workspaceModeReview && currentPos != nil {
		cur.pos = currentPos.clone()
		s.saveReadingPos(cur.source, cur.target, cur.pos)
	}
	s.cursor--
	entry := s.entries[s.cursor]
	s.mode = entry.mode
	s.bumpContentRev()
	return entry, true
}

func (s *reviewNavState) goForward(currentPos *reviewReadingPos) (reviewNavEntry, bool) {
	if !s.canGoForward() {
		return reviewNavEntry{}, false
	}
	if cur, ok := s.currentEntry(); ok && cur.mode == workspaceModeReview && currentPos != nil {
		cur.pos = currentPos.clone()
		s.saveReadingPos(cur.source, cur.target, cur.pos)
	}
	s.cursor++
	entry := s.entries[s.cursor]
	s.mode = entry.mode
	s.bumpContentRev()
	return entry, true
}

// swapRecentFile implements Ctrl+Tab: toggles between the two most recent distinct files.
// Cross-source switches push a new navigation entry; same-source switches update in-place.
// With <= 1 recent file, this is a no-op.
func (s *reviewNavState) swapRecentFile(currentPos *reviewReadingPos) (reviewRecentFile, bool) {
	if len(s.recent) < 2 {
		return reviewRecentFile{}, false
	}
	cur, hasCur := s.currentEntry()
	var currentDedup string
	if hasCur && cur.mode == workspaceModeReview {
		if currentPos != nil {
			cur.pos = currentPos.clone()
			s.saveReadingPos(cur.source, cur.target, cur.pos)
		}
		currentDedup = fmt.Sprintf("%s\x00%d\x00%s", cur.source.key(), cur.target.side, cur.target.path)
	}
	pickIdx := 0
	if s.recent[0].dedupKey() == currentDedup {
		pickIdx = 1
	}
	chosen := s.recent[pickIdx]
	pos := chosen.pos
	if savedPos, ok := s.readingPosFor(chosen.source, chosen.target); ok {
		pos = savedPos
	}
	if hasCur && cur.mode == workspaceModeReview && cur.source.key() == chosen.source.key() {
		s.updateReviewInPlace(chosen.target, pos, true)
	} else {
		s.pushReview(chosen.source, chosen.target, pos, nil)
	}
	return chosen, true
}

func (s *reviewNavState) appendEntry(entry reviewNavEntry) {
	if s.cursor >= 0 && s.cursor < len(s.entries)-1 {
		s.entries = s.entries[:s.cursor+1]
	}
	s.entries = append(s.entries, entry)
	if len(s.entries) > maxReviewNavEntries {
		drop := len(s.entries) - maxReviewNavEntries
		s.entries = s.entries[drop:]
	}
	s.cursor = len(s.entries) - 1
}

// beginLoad increments the load request sequence and returns the new request token.
func (s *reviewNavState) beginLoad(tabID int, targetKey string, contentGen uint64, ignoreWhitespace bool, diffLayout int) reviewLoadRequest {
	s.loadSeq++
	req := reviewLoadRequest{
		tabID:            tabID,
		targetKey:        targetKey,
		contentGen:       contentGen,
		ignoreWhitespace: ignoreWhitespace,
		diffLayout:       diffLayout,
		seq:              s.loadSeq,
	}
	s.activeLoad = req
	return req
}

func (s *reviewNavState) matchesLoad(req reviewLoadRequest) bool {
	return s.activeLoad == req && req.seq != 0
}
