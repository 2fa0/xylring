package app

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func boardWallAttentionRank(s boardStatus) int {
	switch s {
	case boardReview:
		return 0
	case boardDoing:
		return 1
	case boardTodo:
		return 2
	default:
		return 3
	}
}

type boardSortMode string

const (
	boardSortDefault  boardSortMode = ""
	boardSortRecent   boardSortMode = "recent"
	boardSortPriority boardSortMode = "priority"
	boardSortDue      boardSortMode = "due"
)

var boardSortModes = []boardSortMode{
	boardSortDefault,
	boardSortRecent,
	boardSortPriority,
	boardSortDue,
}

func parseBoardSortMode(raw string) boardSortMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(boardSortRecent):
		return boardSortRecent
	case string(boardSortPriority):
		return boardSortPriority
	case string(boardSortDue):
		return boardSortDue
	default:
		return boardSortDefault
	}
}

func boardSortLabel(mode boardSortMode) string {
	switch mode {
	case boardSortRecent:
		return "最近活跃"
	case boardSortPriority:
		return "重要紧急"
	case boardSortDue:
		return "截止日期"
	default:
		return "默认排序"
	}
}

func boardTaskActivityTime(t boardTask) time.Time {
	latest := t.UpdatedAt
	if t.CreatedAt.After(latest) {
		latest = t.CreatedAt
	}
	for _, n := range t.Notes {
		if ts := n.DisplayTime(); ts.After(latest) {
			latest = ts
		}
	}
	for _, cm := range t.Commits {
		if cm.AddedAt.After(latest) {
			latest = cm.AddedAt
		}
	}
	return latest
}

func boardPrioritySortRank(p boardPriority) int {
	switch p {
	case boardPriorityUrgentImportant:
		return 0
	case boardPriorityImportant:
		return 1
	case boardPriorityUrgent:
		return 2
	case boardPriorityLow:
		return 3
	default:
		return 4
	}
}

func boardDueSortKey(raw string) (time.Time, bool) {
	norm, ok := parseBoardDueDate(raw)
	if !ok || norm == "" {
		return time.Time{}, false
	}
	parsed, err := time.ParseInLocation("2006-01-02", norm, time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func cmpBoardTimeDesc(a, b time.Time) int {
	switch {
	case a.After(b):
		return -1
	case b.After(a):
		return 1
	default:
		return 0
	}
}

func sortBoardWallTasksByMode(tasks []boardTask, mode boardSortMode) {
	slices.SortStableFunc(tasks, func(a, b boardTask) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		switch mode {
		case boardSortRecent:
			if c := cmpBoardTimeDesc(boardTaskActivityTime(a), boardTaskActivityTime(b)); c != 0 {
				return c
			}
		case boardSortPriority:
			pa, pb := boardPrioritySortRank(a.Priority), boardPrioritySortRank(b.Priority)
			if pa != pb {
				if pa < pb {
					return -1
				}
				return 1
			}
			if ra, rb := boardWallAttentionRank(a.Status), boardWallAttentionRank(b.Status); ra != rb {
				if ra < rb {
					return -1
				}
				return 1
			}
			return cmpBoardTimeDesc(boardTaskActivityTime(a), boardTaskActivityTime(b))
		case boardSortDue:
			da, okA := boardDueSortKey(a.DueDate)
			db, okB := boardDueSortKey(b.DueDate)
			if okA != okB {
				if okA {
					return -1
				}
				return 1
			}
			if okA && !da.Equal(db) {
				if da.Before(db) {
					return -1
				}
				return 1
			}
			if ra, rb := boardWallAttentionRank(a.Status), boardWallAttentionRank(b.Status); ra != rb {
				if ra < rb {
					return -1
				}
				return 1
			}
			return cmpBoardTimeDesc(boardTaskActivityTime(a), boardTaskActivityTime(b))
		}
		ra, rb := boardWallAttentionRank(a.Status), boardWallAttentionRank(b.Status)
		if ra != rb {
			if ra < rb {
				return -1
			}
			return 1
		}
		return 0
	})
}

var boardActiveLanes = [3]boardStatus{
	boardTodo,
	boardDoing,
	boardReview,
}

func estimateBoardCardHeight(task boardTask, checklistItems int) int {
	h := 84
	if len([]rune(task.Title)) > 22 {
		h += 22
	}
	_, _, hasDue := boardTaskDueInfo(task.DueDate, task.Status == boardDone || task.Archived, time.Now())
	if task.Priority != boardPriorityNone || hasDue {
		h += 28
	}
	if checklistItems > 0 {
		shown := min(checklistItems, 5)
		h += 18 + shown*24 + 8
		if checklistItems > 5 {
			h += 18
		}
	} else if strings.TrimSpace(task.Description) != "" {
		h += 48
	}
	if n := len(task.Commits); n > 0 {
		h += min(n, 2)*30 + 10
	}
	if len(task.Notes) > 0 {
		h += 58
	}
	return h
}

// boardWallCard is one card of a lane, with everything only the task's own
// data decides kept: the parsed checklist, the repositories, and the height
// the card took when it was last built.
type boardWallCard struct {
	task             boardTask
	repos            []string
	items            []boardChecklistItem
	signature        uint64
	width            float32
	height           float32
	measured         bool
	measureRequested bool
	y                float32
}

// boardWallHeight remembers the height a card's content took at a width.
type boardWallHeight struct {
	signature uint64
	width     float32
	height    float32
}

type boardWallPending struct {
	id        string
	signature uint64
}

// boardWallKey is everything the built board depends on: the board data it
// shows and the place it shows it in.
type boardWallKey struct {
	filter  boardFilterKey
	sort    boardSortMode
	dataGen int
	width   int
}

type boardLaneLayout struct {
	status boardStatus
	cards  []boardWallCard
	totalH float32
}

// boardWallLayout keeps the sorted and measured swimlanes between frames, so a
// frame builds only the cards each lane's viewport shows.
type boardWallLayout struct {
	byID      map[string]*boardWallCard
	lanes     [3]boardLaneLayout
	hold      []boardTask
	done      []boardTask
	key       boardWallKey
	total     int
	laneWidth float32
	stacked   bool
	valid     bool
	relative  bool
}

const (
	boardLaneGap               = float32(12)
	boardLaneCardGap           = float32(10)
	boardLanePinDividerGap     = float32(24)
	boardLaneStackCutoff       = float32(720)
	boardShelvesDefaultPercent = float32(42)
)

func boardIsPinBoundary(cards []boardWallCard, ci int) bool {
	return ci > 0 && cards[ci-1].task.Pinned && !cards[ci].task.Pinned
}

// boardCardSignature changes when anything that sizes the card changes, so a
// measured height is reused only for the same content.
func boardCardSignature(task boardTask, checklistItems int) uint64 {
	h := fnv.New64a()
	// Done and archived tasks hide their due chip, so the status counts too.
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%d\x00%t\x00%t\x00%d\x00%d",
		task.Title, task.Status, task.Priority, task.DueDate, checklistItems, task.Pinned, task.Archived,
		len(task.Commits), len(task.Notes))
	if checklistItems == 0 {
		if desc := strings.TrimSpace(task.Description); desc != "" {
			fmt.Fprintf(h, "\x00%s", desc)
		}
	}
	if note, ok := latestBoardNote(task.Notes); ok {
		fmt.Fprintf(h, "\x00%d\x00%d", len([]rune(note.Text)), len(note.Author))
	}
	return h.Sum64()
}

func (a *app) boardWallAvailWidth() float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	availW := c.Size().Peek().Width
	if a.showRepoSidebar() {
		availW -= a.repoSplit + 1
	}
	return availW
}

// TODO(mygo 1.0): ui.Element is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// boardWallCardHandle keeps the identity assistive technology and the
// keyboard use, and reads the card's laid-out height a frame later.
func (a *app) boardWallCardHandle(id string) *ui.Element {
	if a.board.wallHandles == nil {
		a.board.wallHandles = make(map[string]*ui.Element)
	}
	h := a.board.wallHandles[id]
	if h == nil {
		h = &ui.Element{}
		a.board.wallHandles[id] = h
	}
	return h
}

func (a *app) boardWallCachedHeight(id string, signature uint64, width float32) (float32, bool) {
	got, ok := a.board.wallHeights[id]
	if !ok || got.signature != signature || got.height <= 0 || max(got.width-width, width-got.width) > 1 {
		return 0, false
	}
	return got.height, true
}

func (a *app) boardWallMakeCard(task boardTask, width float32) boardWallCard {
	items := parseBoardChecklist(task.Description)
	card := boardWallCard{
		task:      task,
		repos:     boardTaskAllRepos(task),
		items:     items,
		signature: boardCardSignature(task, len(items)),
		width:     width,
	}
	if h, ok := a.boardWallCachedHeight(task.ID, card.signature, width); ok {
		card.height, card.measured = h, true
	} else {
		card.height = float32(estimateBoardCardHeight(task, len(items)))
	}
	return card
}

// boardWallLayoutFrom returns the swimlane layout for the current data and
// window, rebuilding it only when one of them changed.
func (a *app) boardWallLayoutFrom() *boardWallLayout {
	availW := a.boardWallAvailWidth()
	key := boardWallKey{
		dataGen: a.board.dataGen,
		filter:  boardFilterKey{repo: a.board.repoFilter, search: a.board.search, archived: a.board.showArchived, english: englishUI.Load()},
		sort:    a.board.sortMode,
		width:   int(availW),
	}
	l := &a.board.wall
	if l.valid && l.key == key {
		return l
	}
	cols, _ := a.boardFilteredByStatus()
	stacked := availW < boardLaneStackCutoff
	var laneW float32
	if stacked {
		laneW = max(availW-32-22, 160)
	} else {
		laneW = max((availW-32-boardLaneGap*2)/3-22, 160)
	}
	*l = boardWallLayout{
		valid:     true,
		key:       key,
		byID:      make(map[string]*boardWallCard),
		laneWidth: laneW,
		stacked:   stacked,
	}

	now := time.Now()
	seen := func(task boardTask) {
		if note, ok := latestBoardNote(task.Notes); ok {
			if ts := note.DisplayTime(); !ts.IsZero() && now.Sub(ts) < 24*time.Hour {
				l.relative = true
			}
		}
	}

	for li, st := range boardActiveLanes {
		raw := append([]boardTask(nil), cols[boardStatusIndex(st)]...)
		sortBoardWallTasksByMode(raw, a.board.sortMode)
		cards := make([]boardWallCard, 0, len(raw))
		for _, task := range raw {
			cards = append(cards, a.boardWallMakeCard(task, laneW))
			seen(task)
		}
		l.lanes[li] = boardLaneLayout{
			status: st,
			cards:  cards,
		}
		l.total += len(cards)
	}
	for li := range l.lanes {
		for ci := range l.lanes[li].cards {
			card := &l.lanes[li].cards[ci]
			l.byID[card.task.ID] = card
		}
	}
	l.hold = append([]boardTask(nil), cols[boardStatusIndex(boardHold)]...)
	sortBoardWallTasksByMode(l.hold, a.board.sortMode)
	l.done = cols[boardStatusIndex(boardDone)]
	a.boardWallRelayout(l)
	return l
}

// boardWallRelayout places every card at the vertical offset its lane gives it,
// so each lane's scroll window can build only visible cards.
func (a *app) boardWallRelayout(l *boardWallLayout) {
	for li := range l.lanes {
		lane := &l.lanes[li]
		var y float32
		for ci := range lane.cards {
			if ci > 0 {
				if boardIsPinBoundary(lane.cards, ci) {
					y += boardLanePinDividerGap
				} else {
					y += boardLaneCardGap
				}
			}
			lane.cards[ci].y = y
			y += lane.cards[ci].height
		}
		lane.totalH = y
	}
}

// boardWallNoteBuilt remembers a card the frame built, to read its real height
// once the frame is laid out. Cards keep the estimate until then.
func (a *app) boardWallNoteBuilt(id string) {
	c := ui.Current()
	card, ok := a.board.wall.byID[id]
	if !ok || card.measured {
		return
	}
	alreadyPending := false
	for _, pending := range a.board.wallPending {
		if pending.id == id {
			alreadyPending = true
			break
		}
	}
	if !alreadyPending {
		a.board.wallPending = append(a.board.wallPending, boardWallPending{id: id, signature: card.signature})
	}
	if !card.measureRequested {
		card.measureRequested = true
		if !c.WindowHidden().Peek() {
			// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
			c.After(0, func() {
				if a.board.wallMeasure != nil {
					a.board.wallMeasure.Set(a.board.wallMeasure.Peek() + 1)
				}
			})
		}
	}
}

// boardWallTrackCard records the size a card takes, once the frame that laid
// it out is done, and lays the lanes out again from the real heights.
func (a *app) boardWallTrackCard(el ui.Element, id string, signature uint64, width float32) {
	size := el.Size()
	ui.Watch(func() ui.Size { return size.Get() }, func(sz, _ ui.Size) {
		if sz.Width <= 0 || sz.Height <= 0 || max(sz.Width-width, width-sz.Width) > 4 {
			return
		}
		card, ok := a.board.wall.byID[id]
		if !ok || card.signature != signature {
			return
		}
		if card.measured && max(card.height-sz.Height, sz.Height-card.height) < 0.5 {
			return
		}
		card.height, card.measured = sz.Height, true
		if a.board.wallHeights == nil {
			a.board.wallHeights = make(map[string]boardWallHeight)
		}
		a.board.wallHeights[id] = boardWallHeight{signature: signature, width: sz.Width, height: sz.Height}
		a.boardWallRelayout(&a.board.wall)
		// Lay the lanes out again from the sizes, once this frame's other
		// cards recorded theirs too: writing now would remake the wall and
		// dispose the watches before they ran.
		if a.board.wallMeasure != nil && !a.board.measureQueued {
			a.board.measureQueued = true
			if c := a.viewContext; c != nil {
				c.After(0, func() {
					a.board.measureQueued = false
					if a.board.wallMeasure != nil {
						a.board.wallMeasure.Set(a.board.wallMeasure.Peek() + 1)
					}
				})
			}
		}
	})
}

// boardWallSyncMeasured reads the heights of the cards the last frame built and
// relayouts when any card's real height differs from its estimate.
func (a *app) boardWallSyncMeasured(l *boardWallLayout) {
	if len(a.board.wallPending) == 0 {
		return
	}
	pending := a.board.wallPending
	a.board.wallPending = nil
	changed := false
	for _, item := range pending {
		card, ok := l.byID[item.id]
		if !ok || card.measured || card.signature != item.signature {
			continue
		}
		h := a.board.wallHandles[item.id]
		if h == nil {
			continue
		}
		b := h.Bounds()
		if b.W <= 0 || b.H <= 0 || max(b.W-card.width, card.width-b.W) > 4 {
			continue
		}
		if max(b.H-card.height, card.height-b.H) > 0.5 {
			changed = true
		}
		card.height, card.measured = b.H, true
		if a.board.wallHeights == nil {
			a.board.wallHeights = make(map[string]boardWallHeight)
		}
		a.board.wallHeights[item.id] = boardWallHeight{signature: item.signature, width: b.W, height: b.H}
	}
	if changed {
		a.boardWallRelayout(l)
	}
}

// boardWallCardInWindow reports whether a card is near the scroll place, or
// holds the keyboard focus and must stay reachable however far it scrolled.
func (a *app) boardWallCardInWindow(card *boardWallCard, top, bottom float32) bool {
	if card.y+card.height >= top && card.y <= bottom {
		return true
	}
	if h := a.board.wallHandles[card.task.ID]; h != nil && h.FocusWithin() {
		// The card stays for the focus it holds; the window remake that
		// follows replaces it, so note it to give the focus back.
		a.board.wallFocus = card.task.ID
		return true
	}
	return false
}

// boardNextRefreshAt is the earliest moment the board must repaint itself for
// reasons no input caused: an external-update highlight ending, or a relative
// time crossing into the next minute.
func (a *app) boardNextRefreshAt(now time.Time, layout *boardWallLayout) time.Time {
	var target time.Time
	add := func(t time.Time) {
		if t.IsZero() || !t.After(now) {
			return
		}
		if target.IsZero() || t.Before(target) {
			target = t
		}
	}
	for _, ts := range a.board.recentUpdated {
		if !ts.IsZero() {
			add(ts.Add(12 * time.Second))
		}
	}
	if layout.relative {
		add(now.Truncate(time.Minute).Add(time.Minute))
	}
	return target
}

// boardScheduleRefresh asks for the frame that lets an external-update
// highlight expire and a relative time tick, and only while the board shows:
// a hidden board keeps no timer running.
func (a *app) boardScheduleRefresh(layout *boardWallLayout) {
	if a.closed || !a.showBoard {
		return
	}
	now := time.Now()
	target := a.boardNextRefreshAt(now, layout)
	if target.IsZero() || !target.After(now.Add(100*time.Millisecond)) {
		return
	}
	if a.board.refreshPending && !a.board.refreshAt.After(target) {
		return
	}
	a.board.refreshPending = true
	a.board.refreshAt = target
	delay := time.Until(target)
	time.AfterFunc(delay, func() {
		a.onMain(func() {
			fire := a.board.refreshPending && !a.closed && a.showBoard
			a.board.refreshPending = false
			a.board.refreshAt = time.Time{}
			if fire {
				a.post(func() {})
			}
		})
	})
}

// boardWallEmpty is the board's only words when nothing matches: what is empty
// and, while filtering, the one action that brings tasks back.
func (a *app) boardWallEmpty(msg string, clearable bool) {
	ui.Row().Key("board-wall-empty").Style(style.Width(style.Fill), style.Padding(24, 16), style.Gap(10), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
		if clearable {
			ui.Icon(iconSearch).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		}
		ui.Text(msg).Style(style.FontSize(13.5), style.TextColor(style.Palette.TextMuted))
		if clearable {
			// TODO(mygo 1.0): this handler changes a.board.repoFilter, a.board.search, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(tr("清除筛选")).Key("board-clear-filter").Style(style.Padding(2, 8), style.FontSize(12)).OnClick(func() {
				a.board.repoFilter = ""
				a.board.search = ""
			})
		}
	})
}

func (a *app) boardContextWall() {
	filtering := a.board.repoFilter != "" || strings.TrimSpace(a.board.search) != ""
	layout := a.boardWallLayoutFrom()
	a.boardWallSyncMeasured(layout)
	holdTasks := layout.hold
	doneTasks := layout.done
	holdExpanded := a.board.holdExpanded || (filtering && len(holdTasks) > 0)
	doneExpanded := a.board.doneExpanded || (filtering && len(doneTasks) > 0)
	a.boardScheduleRefresh(layout)

	allEmpty := layout.total == 0 && len(holdTasks) == 0 && len(doneTasks) == 0

	if a.board.wallScroll == nil {
		a.board.wallScroll = ui.NewScrollState()
	}
	for i := range a.board.laneScrolls {
		if a.board.laneScrolls[i] == nil {
			a.board.laneScrolls[i] = ui.NewScrollState()
		}
	}
	if a.board.wallMeasure == nil {
		a.board.wallMeasure = ui.NewSignal(uint64(0))
	}
	renderSwimlanes := func(inSplit bool) {
		var lanes ui.Element
		if layout.stacked {
			lanes = ui.ScrollView().Key("board-wall-scroll").TrackScroll(a.board.wallScroll)
		} else {
			lanes = ui.Row().Key("board-swimlanes").
				Style(style.Padding(8, 16, 10, 16), style.Gap(boardLaneGap), style.Align(style.Stretch))
		}
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		lanes.Style(style.MinWidth(0)).Style(style.MinHeight(0))
		if inSplit {
			// TODO(mygo 1.0): .Fill is an attribute now: put s.Width(s.Fill), s.Height(s.Fill) in the element's Style, given a signal or a function of the state
			lanes.Style(style.Width(style.Fill), style.Height(style.Fill))
		} else {
			// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
			lanes.Style(style.Width(style.Fill)).Style(style.Grow(1))
		}
		if layout.stacked {
			scrollTop := a.board.wallScroll.Y
			viewport := func() float32 {
				height := lanes.Size().Get().Height
				if height > 0 {
					return height
				}
				return 600
			}
			lanes.Children(func() {
				ui.Column().Key("board-wall-content").Style(style.Width(style.Fill), style.Padding(8, 16, 20, 16), style.Gap(12)).Children(func() {
					var laneOffset float32 = 8
					for li := range layout.lanes {
						lane := &layout.lanes[li]
						offset := laneOffset
						a.boardSwimlane(li, lane, true, filtering, func() float32 { return scrollTop() - offset - 40 }, viewport)
						laneOffset += lane.totalH + 64
					}
				})
			})
			return
		}
		lanes.Children(func() {
			for li := range layout.lanes {
				lane := &layout.lanes[li]
				a.boardSwimlane(li, lane, false, filtering, a.board.laneScrolls[li].Y, func() float32 {
					height := lanes.Size().Get().Height
					if height > 0 {
						return height
					}
					return 600
				})
			}
		})
	}

	ui.Column().Key("board-swimlanes-root").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0)).Children(func() {
		if allEmpty && filtering {
			a.boardWallEmpty(tr("没有匹配的任务"), true)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !holdExpanded && !doneExpanded {
			renderSwimlanes(false)
			// TODO(mygo 1.0): .BorderColor(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Key("board-shelves").Style(style.Width(style.Fill), style.NoShrink(true), style.BorderColor(style.Palette.
				Border.Alpha(0.55)), style.Padding(6, 16, 10, 16), style.Gap(4), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				a.boardHoldSection(holdTasks, false, false, false)
				a.boardDoneSection(doneTasks, false, false, false)
			})
			return
		}

		if a.board.shelvesPercent <= 0 {
			a.board.shelvesPercent = boardShelvesDefaultPercent
		}
		// TODO(mygo 1.0): ui.SplitVerticalPercent takes a signal in 1.0, not a pointer: keep a.board.shelvesPercent in a *ui.Signal and pass it
		// TODO(mygo 1.0): SplitReset is a split's .Reset in 1.0, called before Style
		// TODO(mygo 1.0): SplitLimits is a split's .Limits in 1.0, called before Style
		// TODO(mygo 1.0): SplitSecond is a split's .Second in 1.0, called before Style
		ui.SplitVerticalPercent(draftSignal(&a.board.shelvesPercent), func() {
			renderSwimlanes(true)
		}, func() {
			ui.Column().Key("board-shelves").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Padding(6, 16, 10, 16), style.Gap(4)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if !layout.stacked && holdExpanded && doneExpanded {
					ui.Row().Key("board-shelves-columns").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Gap(12), style.Align(style.Stretch)).Children(func() {
						a.boardHoldSection(holdTasks, true, true, true)
						// TODO(mygo 1.0): .Background(style.Palette.Border.Alpha(0.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Key("board-shelves-divider").Style(style.Width(1), style.Height(style.Fill), style.Background(style.Palette.
							Border.Alpha(0.45)), style.NoShrink(true))
						a.boardDoneSection(doneTasks, true, true, true)
					})
					return
				}
				a.boardHoldSection(holdTasks, holdExpanded, holdExpanded, false)
				a.boardDoneSection(doneTasks, doneExpanded, doneExpanded, false)
			})
		}).Second().Limits(ui.SplitLimits{FirstMin: 180, SecondMin: 140}).
			Reset(boardShelvesDefaultPercent).Key("board-shelves-split").
			Style(style.Width(style.Fill), style.Grow(1), style.MinWidth(0), style.MinHeight(0))
	})
}

func (a *app) boardSwimlane(laneIdx int, lane *boardLaneLayout, stacked, filtering bool, scrollTop, viewportHeight func() float32) {
	c := ui.Current()
	t := c.Theme()
	st := lane.status
	stCol := boardStatusColor(st)

	laneBg := style.RGBA(255, 255, 255, 0.45)
	laneBorder := style.Palette.Border.Alpha(0.50)
	if t.Dark {
		laneBg = style.RGBA(255, 255, 255, 0.025)
		laneBorder = style.RGBA(255, 255, 255, 0.07)
	}

	// TODO(mygo 1.0): .Border(laneBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	col := ui.Column().Key("board-lane-"+string(st)).
		Style(style.Radius(12), style.Background(laneBg), style.BorderWidth(1), style.BorderColor(laneBorder), style.Overflow(style.Clip)).Style(colorMotion())
	if stacked {
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		col.Style(style.Width(style.Fill)).Style(style.NoShrink(true))
	} else {
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillHeight is an attribute now: put s.Height(s.Fill) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		col.Style(style.Grow(1)).Style(style.MinWidth(0)).Style(style.Height(style.Fill)).Style(style.MinHeight(0))
	}

	// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	over := ui.NewSignal(false)
	col.OnDragOver(func(drag boardTaskDrag, in bool) { over.Set(in && drag.status != st) }).
		OnDrop(func(drag boardTaskDrag, _ ui.Point) {
			if drag.status != st {
				a.moveBoardTaskToStatus(drag.taskID, st)
			}
		}).
		Style(style.When(over.Get, style.Background(stCol.Alpha(0.10)),
			style.BorderWidth(1.5), style.BorderColor(stCol.Alpha(0.60))))

	renderCards := func() {
		if len(lane.cards) == 0 {
			if !filtering {
				ui.Row().Key("board-lane-empty-"+string(st)).Style(style.Width(style.Fill), style.Padding(24, 10), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.65)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("暂无任务")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted.Alpha(0.65)), style.SingleLine(true))
				})
			}
			return
		}
		// TODO(mygo 1.0): .Height(lane.totalH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Key("board-lane-cards-"+string(st)).Style(style.Width(style.Fill),
			style.Height(func() float32 { _ = a.board.wallMeasure.Get(); return lane.totalH }),
		).Children(func() {
			type window struct {
				first, end int
			}
			ui.DynamicOn(func() window {
				top, height := scrollTop(), viewportHeight()
				_ = a.board.wallMeasure.Get()
				first, end := len(lane.cards), 0
				for i := range lane.cards {
					if a.boardWallCardInWindow(&lane.cards[i], top-height*0.5, top+height*1.5) {
						first, end = min(first, i), i+1
					}
				}
				return window{first, end}
			}, func(vis window) {
				for ci := vis.first; ci < vis.end; ci++ {
					card := &lane.cards[ci]
					if boardIsPinBoundary(lane.cards, ci) {
						pinLine := woodColor(t).Alpha(0.24)
						if t.Dark {
							pinLine = woodColor(t).Alpha(0.22)
						}
						pinGlyph := woodColor(t).Alpha(0.62)
						if t.Dark {
							pinGlyph = woodColor(t).Alpha(0.58)
						}
						ui.Row().Key("board-lane-pin-divider-"+string(st)).
							Style(style.Position(style.Absolute), style.Left(0),
								style.Top(func() float32 { _ = a.board.wallMeasure.Get(); return card.y - boardLanePinDividerGap }),
								style.Width(style.Fill), style.Height(boardLanePinDividerGap),
								style.Padding(0, 8), style.Gap(8), style.Align(style.Center)).
							IgnoreInput(true).
							Children(func() {
								ui.Box().Style(style.Grow(1), style.Height(1), style.Background(pinLine))
								ui.Icon(iconPin).Style(style.Width(11), style.Height(11), style.TextColor(pinGlyph), style.NoShrink(true))
								ui.Box().Style(style.Grow(1), style.Height(1), style.Background(pinLine))
							})
					}
					ui.Box().Key("board-lane-slot-"+card.task.ID).Style(style.Position(style.Absolute), style.Left(0),
						style.Top(func() float32 { _ = a.board.wallMeasure.Get(); return card.y }), style.Width(style.Fill),
					).Children(func() {
						a.boardCard(*card, card.task.Pinned)
						if a.board.wallFocus == card.task.ID {
							a.board.wallFocus = ""
							if h := a.board.wallHandles[card.task.ID]; h != nil {
								h.Focus()
							}
						}
					})
				}
			})
		})
	}

	col.Children(func() {
		// Lane header
		// TODO(mygo 1.0): .BorderColor(style.Palette.Border.Alpha(0.35)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key("board-lane-header-"+string(st)).Style(style.Width(style.Fill), style.Padding(10, 12, 8, 12), style.Gap(7), style.Align(style.Center), style.NoShrink(true), style.BorderColor(style.Palette.
			Border.Alpha(0.35)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			boardStatusDot(st, 8)
			ui.Text(tr(boardStatusLabel(st))).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("%d", len(lane.cards)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.
				TextMuted.Alpha(0.85)), style.SingleLine(true))
			ui.Box().Style(style.Grow(1))
			addBtn := ui.ButtonBase().Key("board-lane-add-"+string(st)).
				Label(tr("新建任务")).Tooltip(tr("新建任务")).
				Style(style.Width(24), style.Height(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).Style(colorMotion())

			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			addBtn.Style(style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)), style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text)))
			addBtn.Children(func() {
				ui.Icon(iconPlus).Style(style.Width(13.5), style.Height(13.5))
			})
			addBtn.OnClick(func() {
				a.openNewBoardTaskModal(st)
			})
		})

		if stacked {
			ui.Box().Key("board-lane-body-"+string(st)).Style(style.Width(style.Fill), style.Padding(10)).Children(renderCards)
			return
		}
		ui.ScrollView().Key("board-lane-scroll-"+string(st)).Style(style.Width(style.Fill), style.Grow(1), style.MinWidth(0), style.MinHeight(0)).
			TrackScroll(a.board.laneScrolls[laneIdx]).Children(func() {
			ui.Box().Key("board-lane-body-"+string(st)).Style(style.Width(style.Fill), style.Padding(10, 10, 14, 10)).Children(renderCards)
		})
	})

}

func (a *app) boardHoldSection(holdTasks []boardTask, expanded, scrollable, sideBySide bool) {
	holdCol := boardStatusColor(boardHold)
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	sec := ui.Column().Key("board-hold-section").Style(style.Gap(6), style.Radius(8), style.Padding(2)).Style(colorMotion())
	switch {
	case sideBySide:
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillHeight is an attribute now: put s.Height(s.Fill) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		sec.Style(style.Grow(1)).Style(style.MinWidth(0)).Style(style.Height(style.Fill)).Style(style.MinHeight(0))
	case scrollable:
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		sec.Style(style.Width(style.Fill)).Style(style.Grow(1)).Style(style.MinWidth(0)).Style(style.MinHeight(0))
	default:
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		sec.Style(style.Width(style.Fill)).Style(style.NoShrink(true))
	}
	// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	over := ui.NewSignal(false)
	sec.OnDragOver(func(drag boardTaskDrag, in bool) { over.Set(in && drag.status != boardHold) }).
		OnDrop(func(drag boardTaskDrag, _ ui.Point) {
			if drag.status != boardHold {
				next := boardHold
				a.applyBoardTaskPatch(drag.taskID, boardTaskPatch{Status: &next})
			}
		}).
		Style(style.BorderWidth(1), style.BorderColor(style.Transparent),
			style.When(over.Get, style.Background(holdCol.Alpha(0.14)), style.BorderColor(holdCol.Alpha(0.6))))

	sec.Children(func() {
		header := ui.Row().Key("board-hold-header").Style(style.Width(style.Fill), style.Gap(8), style.Padding(2, 4), style.Align(style.Center), style.NoShrink(true))
		header.Children(func() {
			chev := iconChevronRight
			if expanded {
				chev = iconChevronDown
			}
			toggleBtn := ui.ButtonBase().Key("board-hold-toggle").
				Label(tr("挂起")).
				Expanded(expanded).
				Style(style.Height(26), style.Padding(0, 8), style.Gap(6), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).
				Style(colorMotion())
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			toggleBtn.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
			toggleBtn.Children(func() {
				ui.Icon(chev).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				boardStatusDot(boardHold, 7)
				ui.Text(tr("挂起")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Textf("%d", len(holdTasks)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.
					TextMuted.Alpha(0.8)), style.SingleLine(true))
			})
			// TODO(mygo 1.0): this handler changes a.board.holdExpanded, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			toggleBtn.OnClick(func() {
				a.board.holdExpanded = !expanded
			})
			ui.Box().Style(style.Grow(1))
		})

		if !expanded {
			return
		}
		if len(holdTasks) == 0 {
			// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("暂无挂起任务")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted.Alpha(0.8)), style.Padding(4, 10))
			return
		}
		renderList := func() {
			ui.Column().Key("board-hold-list").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				for _, task := range holdTasks {
					a.boardShelfRow(task, false)
				}
			})
		}
		if scrollable {
			ui.ScrollView().Key("board-hold-scroll").Style(style.Width(style.Fill), style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(renderList)
			return
		}
		renderList()
	})
}

// boardDoneSection shows the completed tasks. expanded is how the list shows
// this frame, which search makes true without changing the user's preference.
func (a *app) boardDoneSection(doneTasks []boardTask, expanded, scrollable, sideBySide bool) {
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	doneSec := ui.Column().Key("board-done-section").Style(style.Gap(6), style.Radius(8), style.Padding(2)).Style(colorMotion())
	switch {
	case sideBySide:
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillHeight is an attribute now: put s.Height(s.Fill) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		doneSec.Style(style.Grow(1)).Style(style.MinWidth(0)).Style(style.Height(style.Fill)).Style(style.MinHeight(0))
	case scrollable:
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		doneSec.Style(style.Width(style.Fill)).Style(style.Grow(1)).Style(style.MinWidth(0)).Style(style.MinHeight(0))
	default:
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		doneSec.Style(style.Width(style.Fill)).Style(style.NoShrink(true))
	}
	// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	over := ui.NewSignal(false)
	doneSec.OnDragOver(func(drag boardTaskDrag, in bool) { over.Set(in && drag.status != boardDone) }).
		OnDrop(func(drag boardTaskDrag, _ ui.Point) {
			if drag.status != boardDone {
				next := boardDone
				a.applyBoardTaskPatch(drag.taskID, boardTaskPatch{Status: &next})
			}
		}).
		Style(style.BorderWidth(1), style.BorderColor(style.Transparent),
			style.When(over.Get, style.Background(style.Palette.Success.Alpha(0.12)), style.BorderColor(style.Palette.Success.Alpha(0.55))))

	doneSec.Children(func() {
		doneHeader := ui.Row().Key("board-done-header").Style(style.Width(style.Fill), style.Gap(8), style.Padding(2, 4), style.Align(style.Center), style.NoShrink(true))
		doneHeader.Children(func() {
			chev := iconChevronRight
			if expanded {
				chev = iconChevronDown
			}
			toggleBtn := ui.ButtonBase().Key("board-done-toggle").
				Label(tr("已完成")).
				Expanded(expanded).
				Style(style.Height(26), style.Padding(0, 8), style.Gap(6), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).
				Style(colorMotion())
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			toggleBtn.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
			toggleBtn.Children(func() {
				ui.Icon(chev).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				boardStatusDot(boardDone, 7)
				ui.Text(tr("已完成")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Textf("%d", len(doneTasks)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.
					TextMuted.Alpha(0.8)), style.SingleLine(true))
			})
			// TODO(mygo 1.0): this handler changes a.board.doneExpanded, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			toggleBtn.OnClick(func() {
				a.board.doneExpanded = !expanded
			})

			ui.Box().Style(style.Grow(1))

			if expanded && len(doneTasks) > 0 {
				archBtn := ui.ButtonBase().Key("board-done-archive").
					Label(tr("归档已完成任务")).
					Style(style.Height(26), style.Padding(0, 10), style.Gap(5), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).
					Style(colorMotion())
				// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				archBtn.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
				archBtn.Children(func() {
					ui.Icon(iconArchive).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.Text(tr("归档已完成任务")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
				archBtn.OnClick(func() {
					ids := make([]string, 0, len(doneTasks))
					for _, task := range doneTasks {
						if !task.Archived {
							ids = append(ids, task.ID)
						}
					}
					var count int
					a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
						bf, n, err := boardArchiveDoneTasks(ids, path)
						count = n
						return bf, err
					}, func(err error) {
						if err != nil {
							a.setBanner(err.Error(), "")
						} else if count > 0 {
							a.pendingToast = fmt.Sprintf(tr("已归档 %d 个任务"), count)
						}
					})
				})
			}
		})

		if !expanded {
			return
		}
		if len(doneTasks) == 0 {
			// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("暂无已完成任务")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted.Alpha(0.8)), style.Padding(4, 10))
			return
		}
		renderList := func() {
			ui.Column().Key("board-done-list").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				for _, task := range doneTasks {
					a.boardShelfRow(task, true)
				}
			})
		}
		if scrollable {
			ui.ScrollView().Key("board-done-scroll").Style(style.Width(style.Fill), style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(renderList)
			return
		}
		renderList()
	})
}

func (a *app) boardShelfRow(task boardTask, isDone bool) {
	selected := a.board.selectedID == task.ID
	prefix := "board-hold-row-"
	if isDone {
		prefix = "board-done-row-"
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	row := ui.ButtonBase().Key(prefix+task.ID).
		Label(task.ID+" "+task.Title).
		Style(style.Width(style.Fill), style.Padding(7, 10), style.Gap(8), style.Radius(7), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer)).
		Drag(boardTaskDrag{taskID: task.ID, status: task.Status, pinned: false}).
		Style(colorMotion())

	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	row.Style(style.Background(style.Palette.Surface.Alpha(0.45)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.3)), style.When(func() bool { return selected }, style.Background(style.Palette.Accent.Alpha(0.10)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.55))), style.When(func() bool { return !(selected) }, style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.45)))), style.When(func() bool { return !(selected) }, style.Pressed(style.Background(style.Palette.SurfacePressed), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.5)))))

	row.Children(func() {
		if isDone {
			// TODO(mygo 1.0): .TextColor(style.Palette.Success.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconCheckCircle2).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Success.Alpha(0.75)), style.NoShrink(true))
		} else {
			boardStatusDot(boardHold, 7)
		}
		repos := boardTaskAllRepos(task)
		if a.board.repoFilter == "" && len(repos) > 0 {
			boardRepoDot(repos[0], 6)
		}
		// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(task.ID).Style(style.Font(currentMonoFont()), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted.Alpha(0.85)), style.SingleLine(true), style.NoShrink(true))
		titleCol := style.Palette.TextMuted
		if !isDone {
			titleCol = style.Palette.Text.Alpha(0.88)
		}
		ui.Text(task.Title).Style(style.FontSize(13), style.TextColor(titleCol), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if task.Priority != boardPriorityNone && !isDone {
			boardPriorityPill(prefix+"prio-"+task.ID, task.Priority, 11)
		}
		if task.Archived {
			// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("已归档")).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted.Alpha(0.75)), style.SingleLine(true), style.NoShrink(true))
		}
		restoreBtn := ui.ButtonBase().Key(prefix+"restore-"+task.ID).
			Label(tr("移回待办")).Tooltip(tr("移回待办")).
			Style(style.Width(22), style.Height(22), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).Style(colorMotion())

		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		restoreBtn.Style(style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)), style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text)))
		restoreBtn.Children(func() {
			// TODO(mygo 1.0): .TextColor(restoreFg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconRotateCcw).Style(style.Width(13), style.Height(13))
		})
		restoreBtn.OnClick(func() {
			next, archived := boardTodo, false
			a.applyBoardTaskPatch(task.ID, boardTaskPatch{Status: &next, Archived: &archived})
		})
	})

	row.OnClick(func() {
		a.selectBoardTask(task.ID)
	})
}

func drawBoardDropLine(p *ui.Painter, r ui.Rect, after bool, accent style.Color) {
	y := r.Y + 2
	if after {
		y = r.Y + r.H - 2
	}
	p.Fill(ui.Rect{X: r.X, Y: y - 4, W: 8, H: 8}, accent, 4)
	p.Fill(ui.Rect{X: r.X + 4, Y: y - 1, W: r.W - 4, H: 2}, accent, 1)
}

// formatBoardCardExcerpt strips lightweight Markdown syntax so card previews
// stay readable without exposing raw hashes, fences, or link targets.
func formatBoardCardExcerpt(src string) string {
	lines := strings.Split(src, "\n")
	parts := make([]string, 0, len(lines))
	inFence := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inFence = !inFence
			continue
		}
		if line == "" {
			continue
		}
		if !inFence {
			// Skip thematic breaks.
			if isMarkdownRule(line) {
				continue
			}
			// Strip blockquote prefixes.
			for strings.HasPrefix(line, ">") {
				line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
			}
			// Strip ATX heading markers.
			if hashes := strings.TrimLeft(line, "#"); hashes != line && (hashes == "" || strings.HasPrefix(hashes, " ")) {
				line = strings.TrimSpace(hashes)
			}
			// Strip bullet / ordered list prefixes.
			line = stripMarkdownListPrefix(line)
			line = stripMarkdownInline(line)
		}
		line = strings.TrimSpace(line)
		if line != "" {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, " ")
}

func isMarkdownRule(line string) bool {
	trimmed := strings.ReplaceAll(line, " ", "")
	if len(trimmed) < 3 {
		return false
	}
	ch := trimmed[0]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	for i := 1; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func stripMarkdownListPrefix(line string) string {
	if len(line) >= 2 && (line[0] == '-' || line[0] == '*' || line[0] == '+') && line[1] == ' ' {
		return strings.TrimSpace(line[2:])
	}
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(line) && (line[i] == '.' || line[i] == ')') && line[i+1] == ' ' {
		return strings.TrimSpace(line[i+2:])
	}
	return line
}

func stripMarkdownInline(s string) string {
	// Convert ![alt](url) -> alt and [text](url) -> text.
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '!' && i+1 < len(s) && s[i+1] == '[' {
			if end := strings.IndexByte(s[i+2:], ']'); end >= 0 {
				closePos := i + 2 + end
				if closePos+1 < len(s) && s[closePos+1] == '(' {
					if paren := strings.IndexByte(s[closePos+2:], ')'); paren >= 0 {
						b.WriteString(s[i+2 : closePos])
						i = closePos + 2 + paren + 1
						continue
					}
				}
			}
		}
		if s[i] == '[' {
			if end := strings.IndexByte(s[i+1:], ']'); end >= 0 {
				closePos := i + 1 + end
				if closePos+1 < len(s) && s[closePos+1] == '(' {
					if paren := strings.IndexByte(s[closePos+2:], ')'); paren >= 0 {
						b.WriteString(s[i+1 : closePos])
						i = closePos + 2 + paren + 1
						continue
					}
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	out := b.String()
	for _, token := range []string{"**", "__", "~~", "`"} {
		out = strings.ReplaceAll(out, token, "")
	}
	return out
}

func formatBoardRelativeTime(ts time.Time) string {
	d := time.Since(ts)
	switch {
	case d < time.Minute:
		return tr("刚刚")
	case d < time.Hour:
		return fmt.Sprintf(tr("%d 分钟前"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(tr("%d 小时前"), int(d.Hours()))
	default:
		return ts.Local().Format("01-02 15:04")
	}
}

// boardCardBranch picks the repository whose branch a pinned card shows: the
// project the board is filtered to when the task belongs to it, so filtering a
// multi-repository task shows the branch the user is looking at.
func (a *app) boardCardBranch(repos []string) (chosen, branch string) {
	if len(repos) == 0 {
		return "", ""
	}
	chosen = repos[0]
	if filter := normalizeBoardRepo(a.board.repoFilter); filter != "" && slices.Contains(repos, filter) {
		chosen = filter
	}
	return chosen, a.boardRepoActiveBranch(chosen)
}

func (a *app) boardRepoActiveBranch(repo string) string {
	norm := normalizeBoardRepo(repo)
	if norm == "" {
		return ""
	}
	for _, tab := range a.tabs {
		if normalizeBoardRepo(tab.path) == norm {
			return tab.branch
		}
	}
	return ""
}

func (a *app) boardCard(wallCard boardWallCard, hero bool) bool {
	c := ui.Current()
	task := wallCard.task
	t := c.Theme()
	selected := a.board.selectedID == task.ID
	isFocus := task.Pinned && task.Status != boardDone && task.Status != boardHold
	stCol := boardStatusColor(task.Status)

	recentPulse := false
	if ts, ok := a.board.recentUpdated[task.ID]; ok && time.Since(ts) < 12*time.Second {
		recentPulse = true
	}

	const radius = float32(14)

	primaryText := style.Palette.Text
	mutedText := style.Palette.TextMuted
	accentOnCard := style.Palette.Accent
	chipBg := style.Palette.Surface.Alpha(0.85)
	chipHoverBg := style.Palette.SurfaceHover
	chipBorder := style.Palette.Border.Alpha(0.6)
	dividerCol := style.Palette.Border.Alpha(0.55)
	actionHoverBg := style.Palette.SurfaceHover
	actionPillBg := style.Palette.Surface.Alpha(0.88)

	// The card is a group, not one big button: its copy, pin, done and
	// checklist actions must stay reachable to assistive technology, which
	// reads nothing inside a button. A click anywhere else still opens it.
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	card := ui.ButtonBase().Key("board-card-"+task.ID).
		Label(task.ID+" "+task.Title).
		Role(ui.RoleGroup).
		Style(style.Width(style.Fill), style.Radius(radius), style.Cursor(style.CursorPointer)).
		Drag(boardTaskDrag{taskID: task.ID, status: task.Status, pinned: isFocus}).
		Style(boardCardMotion(task.ID))
	// The card keeps its identity for focus and assistive technology, and
	// follows the size it takes so the wall can lay cards out from the real
	// heights instead of the estimate.
	card.Ref(a.boardWallCardHandle(task.ID))
	a.boardWallTrackCard(card, task.ID, wallCard.signature, wallCard.width)
	if selected {
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		card.Style(style.Padding(14, 15))
	} else {
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		card.Style(style.Padding(15, 16))
	}

	switch {
	case isFocus:
		if t.Dark {
			card.Style(ui.GradientFill(ui.LinearGradient{From: style.Hex("#23211D"), To: style.Hex("#1B1916"), Angle: 180}))
			card.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: style.RGBA(255, 245, 232, 0.08), Inset: true}))
		} else {
			card.Style(ui.GradientFill(ui.LinearGradient{From: style.Hex("#FFFCF6"), To: style.Hex("#FAF5EB"), Angle: 180}))
			card.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.95), Inset: true}))
		}
	case t.Dark:
		// TODO(mygo 1.0): .LinearGradient is an attribute now: put ui.GradientFill(…) in the element's Style, given a signal or a function of the state
		card.Style(ui.GradientFill(ui.LinearGradient{From: style.Hex("#1D2028"), To: style.Hex("#171920"), Angle: 180}))
		// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		card.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.06), Inset: true}))
	default:
		// TODO(mygo 1.0): .LinearGradient is an attribute now: put ui.GradientFill(…) in the element's Style, given a signal or a function of the state
		card.Style(ui.GradientFill(ui.LinearGradient{From: style.Hex("#FFFFFF"), To: style.Hex("#FCFBF9"), Angle: 180}))
		// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		card.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.95), Inset: true}))
	}

	card.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		if task.Status == boardReview || task.Status == boardDoing {
			glowAlpha := float32(0.065)
			if t.Dark {
				glowAlpha = 0.10
			}
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: ui.Point{X: 0.15, Y: 0.0},
				Radius: 180,
				Oklab:  true,
				Stops: []ui.GradientStop{
					{Color: stCol.Alpha(glowAlpha), At: 0},
					{Color: style.Transparent, At: 1},
				},
			}, radius)
		}
	})

	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered, dragging := ui.NewSignal(false), ui.NewSignal(false)
	card.OnHover(hovered.Set).OnDragging(dragging.Set)
	card.Style(
		style.When(func() bool { return hovered.Get() && !dragging.Get() }, style.Y(-2)),
		style.When(dragging.Get, style.Opacity(0.42), style.Cursor(style.CursorGrabbing)),
	)
	pinCol := woodColor(t)
	switch {
	case selected:
		card.Style(style.BorderWidth(2), style.BorderColor(style.Palette.Accent),
			style.Shadow(style.BoxShadow{Spread: 3, Color: style.Palette.Accent.Alpha(0.20)}),
		)
	case isFocus:
		card.Style(style.BorderWidth(1), style.BorderColor(style.LightDark(pinCol.Alpha(0.22), pinCol.Alpha(0.24))),
			style.Shadow(
				style.BoxShadow{Y: 2, Blur: 5, Color: style.LightDark(style.RGBA(15, 23, 42, 0.05), style.RGBA(0, 0, 0, 0.24))},
				style.BoxShadow{Y: 8, Blur: 20, Spread: -4, Color: style.LightDark(style.RGBA(15, 23, 42, 0.06), style.RGBA(0, 0, 0, 0.28))},
			),
			style.Hover(style.BorderColor(pinCol.Alpha(0.45)),
				style.Shadow(
					style.BoxShadow{Y: 4, Blur: 8, Color: style.LightDark(style.RGBA(15, 23, 42, 0.06), style.RGBA(0, 0, 0, 0.30))},
					style.BoxShadow{Y: 13, Blur: 29, Spread: -4, Color: style.LightDark(style.RGBA(15, 23, 42, 0.11), style.RGBA(0, 0, 0, 0.40))},
				)),
		)
	default:
		card.Style(style.BorderWidth(1), style.BorderColor(style.LightDark(style.RGBA(15, 23, 42, 0.085), style.RGBA(255, 255, 255, 0.08))),
			style.Shadow(
				style.BoxShadow{Y: 2, Blur: 5, Color: style.LightDark(style.RGBA(15, 23, 42, 0.05), style.RGBA(0, 0, 0, 0.24))},
				style.BoxShadow{Y: 8, Blur: 20, Spread: -4, Color: style.LightDark(style.RGBA(15, 23, 42, 0.06), style.RGBA(0, 0, 0, 0.28))},
			),
			style.Hover(style.BorderColor(style.Palette.Accent.Alpha(0.45)),
				style.Shadow(
					style.BoxShadow{Y: 4, Blur: 8, Color: style.LightDark(style.RGBA(15, 23, 42, 0.06), style.RGBA(0, 0, 0, 0.30))},
					style.BoxShadow{Y: 13, Blur: 29, Spread: -4, Color: style.LightDark(style.RGBA(15, 23, 42, 0.11), style.RGBA(0, 0, 0, 0.40))},
				)),
		)
		if t.Dark {
			card.Style(ui.BorderGradient(ui.LinearGradient{From: style.RGBA(255, 255, 255, 0.13), To: style.RGBA(255, 255, 255, 0.04), Angle: 180}))
		}
	}
	if recentPulse && !selected {
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		card.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 12, Spread: 2, Color: style.Palette.Accent.Alpha(0.24)}))
	}

	copyContext := func() {
		c.WriteClipboard(formatBoardAgentContext(task))
		c.Toast(tr("已复制 Agent 上下文"))
	}
	togglePin := func() {
		next := !task.Pinned
		a.applyBoardTaskPatch(task.ID, boardTaskPatch{Pinned: &next})
	}
	toggleDone := func() {
		next := boardDone
		if task.Status == boardDone {
			next = boardTodo
		}
		a.applyBoardTaskPatch(task.ID, boardTaskPatch{Status: &next})
	}

	card.ContextMenu(func(m *ui.Menu) {
		for _, st := range boardStatuses {
			target := st
			// TODO(mygo 1.0): this handler changes moveStatus, hasMove, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			m.Item(tr("移至") + " " + tr(boardStatusLabel(target))).Checked(task.Status == target).Disabled(task.Status == target).OnClick(func() {
				a.applyBoardTaskPatch(task.ID, boardTaskPatch{Status: &target})
			})
		}
		m.Separator()
		pinLabel := tr("置顶聚焦")
		if task.Pinned {
			pinLabel = tr("取消置顶")
		}
		// TODO(mygo 1.0): this handler changes doPinToggle, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		m.Item(pinLabel).OnClick(func() {
			togglePin()
		})
		// TODO(mygo 1.0): this handler changes doCopyCtx, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		m.Item(tr("复制 Agent 上下文")).OnClick(func() {
			copyContext()
		})
		m.Item(tr("复制任务编号")).OnClick(func() {
			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			c.WriteClipboard(task.ID)
			c.Toast(tr("已复制任务编号"))
		})
		if task.Archived {
			// TODO(mygo 1.0): this handler changes doUnarchive, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			m.Item(tr("取消归档")).OnClick(func() {
				archived := false
				a.applyBoardTaskPatch(task.ID, boardTaskPatch{Archived: &archived})
			})
		} else if task.Status == boardDone || task.Status == boardHold {
			// TODO(mygo 1.0): this handler changes doArchive, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			m.Item(tr("归档任务")).OnClick(func() {
				archived := true
				a.applyBoardTaskPatch(task.ID, boardTaskPatch{Archived: &archived})
			})
		}
		// TODO(mygo 1.0): this handler changes doDelete, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		m.Item(tr("删除任务")).OnClick(func() {
			a.board.deleteTaskID = task.ID
		})
	})

	repos, checklist := wallCard.repos, wallCard.items

	card.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(9)).Children(func() {
			// Card Header
			ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if a.board.repoFilter == "" && len(repos) > 0 {
						boardRepoDot(repos[0], 7)
						repoText := repoTitle(repos[0])
						if len(repos) > 1 {
							repoText += fmt.Sprintf(" +%d", len(repos)-1)
						}
						ui.Text(repoText).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(mutedText), style.SingleLine(true), style.MinWidth(0))
					}
					// TODO(mygo 1.0): .TextColor(mutedText.Alpha(0.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(task.ID).Style(style.Font(currentMonoFont()), style.FontSize(11.5), style.TextColor(mutedText.Alpha(0.85)), style.SingleLine(true), style.NoShrink(true))
					if hero {
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if chosen, branch := a.boardCardBranch(repos); branch != "" {
							label := branch
							if len(repos) > 1 {
								// With several repositories the branch alone does not
								// say whose it is once the project row is hidden.
								label = repoTitle(chosen) + " · " + branch
							}
							// TODO(mygo 1.0): .Background(chipBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(style.Padding(1, 6), style.Gap(4), style.Radius(9), style.Background(chipBg), style.Align(style.Center), style.NoShrink(true)).
								Tooltip(repoTitle(chosen) + " · " + branch + "\n" + chosen).
								Children(func() {
									boardRepoDot(chosen, 6)
									ui.Icon(iconGitBranch).Style(style.Width(10.5), style.Height(10.5), style.TextColor(mutedText), style.NoShrink(true))
									ui.Text(label).Style(style.FontSize(11), style.TextColor(mutedText), style.SingleLine(true))
								})
						}
					}
				})

				// Quiet-at-rest floating action capsule: Copy Agent Context, Pin/Unpin, Mark Done
				actionRow := ui.Row().Key("board-card-actions-"+task.ID).Style(style.Gap(2), style.Padding(2), style.Radius(8), style.Align(style.Center), style.NoShrink(true)).Style(colorMotion())
				actionRow.Style(style.When(func() bool { return hovered.Get() || selected }, style.Background(actionPillBg)))
				actionRow.Children(func() {
					copied := ui.NewSignal(false)
					var cancelCopy func()
					ui.OnCleanup(func() {
						if cancelCopy != nil {
							cancelCopy()
						}
					})
					actionButton := func(key, tip string, active func() bool, glyph func() *ui.SVG, fg, bg style.Color, size float32, action func()) {
						b := ui.ButtonBase().Key(key + task.ID).Label(tip).Tooltip(tip)
						over := ui.NewSignal(false)
						b.OnHover(over.Set).OnClick(action).Style(
							style.Width(22), style.Height(22), style.Radius(6), style.Align(style.Center), style.Justify(style.Center),
							style.NoShrink(true), style.Cursor(style.CursorPointer), colorMotion(),
							style.TextColor(mutedText.Alpha(0.75)),
							style.When(func() bool { return hovered.Get() || selected }, style.TextColor(mutedText)),
							style.Hover(style.Background(bg), style.TextColor(fg)),
							style.Pressed(style.Background(bg), style.TextColor(fg)),
							ui.LiveOpacity(func() float32 {
								if hovered.Get() || selected || over.Get() || active() {
									return 1
								}
								return 0.22
							}),
							style.When(active, style.TextColor(fg)),
						)
						b.Children(func() { ui.Icon(glyph).Style(style.Width(size), style.Height(size)) })
					}
					actionButton("board-card-copy-ctx-", tr("复制 Agent 上下文"), copied.Get, func() *ui.SVG {
						if copied.Get() {
							return iconCheck
						}
						return iconCopy
					}, style.Palette.Success, actionHoverBg, 12.5, func() {
						copyContext()
						copied.Set(true)
						if cancelCopy != nil {
							cancelCopy()
						}
						cancelCopy = c.After(2*time.Second, func() { copied.Set(false) })
					})
					pinTip := tr("置顶聚焦")
					if task.Pinned {
						pinTip = tr("取消置顶")
					}
					actionButton("board-card-pin-", pinTip, func() bool { return task.Pinned }, func() *ui.SVG { return iconPin },
						pinCol, actionHoverBg, 13, togglePin)
					actionButton("board-card-check-", tr("标记为已完成"), func() bool { return false }, func() *ui.SVG { return iconCircle },
						style.Palette.Success, style.Palette.Success.Alpha(0.16), 14, toggleDone)
				})
			})

			// Title
			ui.Text(task.Title).Style(style.FontSize(14.5), style.FontWeight(600), style.LineHeight(1.38), style.MaxLines(2), style.Width(style.Fill), style.MinWidth(0), style.TextColor(primaryText))

			// Priority & Due chips
			dueParsed, dueState, hasDue := boardTaskDueInfo(task.DueDate, task.Status == boardDone || task.Archived, time.Now())
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if task.Priority != boardPriorityNone || hasDue || task.Archived {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					if task.Priority != boardPriorityNone {
						boardPriorityPill("board-card-prio-"+task.ID, task.Priority, 11.5)
					}
					if hasDue {
						dueText, dueTip, dueFg, dueBg := boardCardDueAppearance(task.DueDate, dueParsed, dueState)
						// TODO(mygo 1.0): .Background(dueBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						dueChip := ui.Row().Key("board-card-due-"+task.ID).Style(style.Padding(2, 7), style.Gap(4), style.Radius(4), style.Background(dueBg), style.Align(style.Center), style.NoShrink(true)).Tooltip(dueTip)
						dueChip.Children(func() {
							// TODO(mygo 1.0): .TextColor(dueFg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Icon(iconCalendar).Style(style.Width(11), style.Height(11), style.TextColor(dueFg), style.NoShrink(true))
							// TODO(mygo 1.0): .TextColor(dueFg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							lbl := ui.Text(dueText).Style(style.FontSize(11.5), style.TextColor(dueFg), style.FontFeatures("tnum"), style.SingleLine(true))
							if dueState == boardDueOverdue || dueState == boardDueToday {
								// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
								lbl.Style(style.FontWeight(600))
							} else {
								// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
								lbl.Style(style.FontWeight(500))
							}
						})
					}
					if task.Archived {
						ui.Text(tr("已归档")).Style(style.FontSize(11.5), style.TextColor(mutedText), style.SingleLine(true))
					}
				})
			}

			// Live Checklist with Progress Bar or Description Excerpt
			if len(checklist) > 0 {
				doneCount := 0
				for _, item := range checklist {
					if item.Checked {
						doneCount++
					}
				}
				pct := float32(doneCount) * 100 / float32(len(checklist))
				barCol := accentOnCard
				if doneCount == len(checklist) {
					barCol = style.Palette.Success
				}
				trackCol := style.Palette.Border.Alpha(0.5)

				ui.Column().Key("board-card-checklist-"+task.ID).Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
					ui.Row().Key("board-card-chk-prog-"+task.ID).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(0, 4, 2, 4)).Children(func() {
						// TODO(mygo 1.0): .Background(trackCol) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(3), style.Radius(1.5), style.Background(trackCol), style.Overflow(style.Clip)).Children(func() {
							// TODO(mygo 1.0): .WidthPercent(pct) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Key("board-card-chk-fill-"+task.ID).Style(style.Height(3), style.Width(style.Percent(pct)), style.Radius(1.5), style.Background(barCol), ui.Animate(&ui.Transition{Animation: boardSpring, Width: true, Colors: true}))
						})
						// TODO(mygo 1.0): .TextColor(mutedText.Alpha(0.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Textf("%d/%d", doneCount, len(checklist)).Style(style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(mutedText.Alpha(0.85)), style.SingleLine(true), style.NoShrink(true))
					})
					limit := min(len(checklist), 5)
					for i := range limit {
						item := checklist[i]
						rowBtn := ui.ButtonBase().Key(fmt.Sprintf("board-card-chk-%s-%d", task.ID, item.LineIndex)).
							Label(item.Text).
							Role(ui.RoleCheckBox).Checked(item.Checked).
							Style(style.Width(style.Fill), style.Padding(3, 5), style.Gap(6), style.Radius(5), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer)).Style(colorMotion())
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
						rowBtn.Style(style.Hover(style.Background(actionHoverBg)), style.Pressed(style.Background(actionHoverBg)))
						rowBtn.Children(func() {
							if item.Checked {
								ui.Icon(iconCheckCircle2).Style(style.Width(13.5), style.Height(13.5), style.TextColor(style.Palette.Success), style.NoShrink(true))
								// TODO(mygo 1.0): .TextColor(mutedText.Alpha(0.68)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(item.Text).Style(style.FontSize(12.5), style.TextColor(mutedText.Alpha(0.68)), style.Strikethrough(true), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
							} else {
								// TODO(mygo 1.0): .TextColor(mutedText.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Icon(iconCircle).Style(style.Width(13.5), style.Height(13.5), style.TextColor(mutedText.Alpha(0.75)), style.NoShrink(true))
								// TODO(mygo 1.0): .TextColor(primaryText.Alpha(0.92)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(item.Text).Style(style.FontSize(12.5), style.TextColor(primaryText.Alpha(0.92)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
							}
						})
						// TODO(mygo 1.0): this handler changes toggledItem, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						rowBtn.OnClick(func() {
							a.toggleBoardChecklistItem(task.ID, item)
						})
					}
					if len(checklist) > 5 {
						// TODO(mygo 1.0): .TextColor(mutedText.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Textf("+%d", len(checklist)-5).Style(style.FontSize(11.5), style.TextColor(mutedText.Alpha(0.8)), style.Padding(1, 5), style.SingleLine(true))
					}
				})
			} else if desc := strings.TrimSpace(task.Description); desc != "" {
				if excerpt := formatBoardCardExcerpt(desc); excerpt != "" {
					ui.Text(excerpt).Style(style.FontSize(12.5), style.LineHeight(1.45), style.MaxLines(3), style.Width(style.Fill), style.MinWidth(0), style.TextColor(mutedText))
				}
			}

			// Embedded Recent Commits (latest 1–2)
			if len(task.Commits) > 0 {
				ui.Column().Key("board-card-commits-"+task.ID).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, link := range boardNewestCommits(task.Commits, 2) {
						short := link.Hash
						if len(short) > 7 {
							short = short[:7]
						}
						label := short
						if link.Subject != "" {
							label = short + " " + link.Subject
						}
						// The same commit can hang off a task from two repositories,
						// so the chip's identity names both.
						linkKey := boardCommitCacheKey(link.Repo, link.Hash)
						cBtn := ui.ButtonBase().Key("board-card-commit-"+task.ID+"-"+linkKey).
							Label(label).
							Tooltip(link.Repo+" @ "+link.Hash).
							Style(style.Width(style.Fill), style.Padding(5, 8), style.Gap(5), style.Radius(8), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer)).Style(colorMotion())
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
						cBtn.Style(style.Background(chipBg), style.BorderWidth(1), style.BorderColor(chipBorder),
							style.Hover(style.Background(chipHoverBg), style.BorderColor(style.Palette.Accent.Alpha(0.5))),
							style.Pressed(style.Background(chipHoverBg), style.BorderColor(style.Palette.Accent.Alpha(0.5))),
						)
						cBtn.Children(func() {
							ui.Icon(iconGitCommit).Style(style.Width(12), style.Height(12), style.TextColor(mutedText), style.NoShrink(true))
							ui.Text(short).Style(style.Font(currentMonoFont()), style.FontSize(11), style.TextColor(mutedText), style.SingleLine(true), style.NoShrink(true))
							if link.Subject != "" {
								// TODO(mygo 1.0): .TextColor(primaryText.Alpha(0.9)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(link.Subject).Style(style.FontSize(11.5), style.TextColor(primaryText.Alpha(0.9)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
							} else {
								ui.Box().Style(style.Grow(1))
							}
							if link.Agent != "" {
								// TODO(mygo 1.0): .Background(accentOnCard.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Row().Style(style.Padding(1, 5), style.Radius(4), style.Background(accentOnCard.Alpha(0.14)), style.NoShrink(true)).Children(func() {
									ui.Text(link.Agent).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(accentOnCard), style.SingleLine(true))
								})
							}
						})
						// TODO(mygo 1.0): this handler changes clickedCommit, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						cBtn.OnClick(func() {
							a.openBoardCommit(link)
						})
					}
				})
			}

			// Latest Breakpoint Note
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if latest, ok := latestBoardNote(task.Notes); ok {
				isHuman := strings.EqualFold(latest.Author, "human") || latest.Author == ""
				who := latest.Author
				if isHuman {
					who = tr("人工")
				}
				// TODO(mygo 1.0): .BorderColor(dividerCol) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Key("board-card-note-"+task.ID).Style(style.Width(style.Fill), style.Gap(3), style.Padding(8, 0, 0, 0), style.BorderColor(dividerCol), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(5), style.Align(style.Center)).Children(func() {
						if !isHuman {
							ui.Icon(iconBot).Style(style.Width(11.5), style.Height(11.5), style.TextColor(accentOnCard), style.NoShrink(true))
							ui.Text(who).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(accentOnCard), style.SingleLine(true))
						} else {
							ui.Text(who).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(mutedText), style.SingleLine(true))
						}
						if ts := latest.DisplayTime(); !ts.IsZero() {
							// TODO(mygo 1.0): .TextColor(mutedText.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text("· "+formatBoardRelativeTime(ts)).Style(style.FontSize(11), style.TextColor(mutedText.Alpha(0.8)), style.SingleLine(true), style.NoShrink(true)).Tooltip(ts.Local().Format("2006-01-02 15:04:05"))

						}
						if recentPulse {
							ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(accentOnCard), style.NoShrink(true))
						}
					})
					ui.Text(latest.Text).Style(style.FontSize(12), style.LineHeight(1.4), style.MaxLines(2), style.Width(style.Fill), style.MinWidth(0), style.TextColor(mutedText))
				})
			}
		})
	})

	// In the default sort a card can be dropped on another to take its place,
	// inside the same pin group; a status drop there also moves the card. The
	// other sorts would put it back, so they offer no target.
	// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	drop := ui.NewSignal(struct{ visible, after bool }{})
	card.OnDragMove(func(drag boardTaskDrag, at ui.Point) {
		bounds := card.Bounds()
		drop.Set(struct{ visible, after bool }{a.boardCardDropAllowed(drag, task), at.Y > bounds.Y+bounds.H/2})
	}).OnDragOver(func(_ boardTaskDrag, in bool) {
		if !in {
			drop.Set(struct{ visible, after bool }{})
		}
	}).OnDrop(func(drag boardTaskDrag, at ui.Point) {
		if a.boardCardDropAllowed(drag, task) {
			bounds := card.Bounds()
			a.moveBoardTaskNear(drag.taskID, task, at.Y > bounds.Y+bounds.H/2)
		} else if drag.taskID != task.ID && drag.status != task.Status {
			a.moveBoardTaskToStatus(drag.taskID, task.Status)
		}
	})
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if state := drop.Peek(); state.visible {
			drawBoardDropLine(p, r, state.after, style.Palette.Accent)
		}
	})
	ui.Watch(drop.Get, func(_, _ struct{ visible, after bool }) { card.Repaint() })

	card.OnClick(func() {
		a.selectBoardTask(task.ID)
	})
	return false
}

// applyBoardTaskPatch flushes the open drawer first: its typed title or
// description must not be replaced by the snapshot this change returns.
func (a *app) applyBoardTaskPatch(id string, patch boardTaskPatch, toast ...string) {
	a.commitBoardDrafts()
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		bf, _, err := boardUpdateTask(id, patch, path)
		return bf, err
	}, func(err error) {
		if err != nil {
			a.setBanner(err.Error(), "")
		} else if len(toast) > 0 {
			a.pendingToast = toast[0]
		}
	})
}

// boardCardDropAllowed reports whether a card may take the place of target:
// manual order only exists in the default sort, and only inside one pin group.
func (a *app) boardCardDropAllowed(dragged boardTaskDrag, target boardTask) bool {
	if a.board.sortMode != boardSortDefault || dragged.taskID == target.ID {
		return false
	}
	return dragged.pinned == (target.Pinned && target.Status != boardDone && target.Status != boardHold)
}

// moveBoardTaskNear puts a dragged card before or after another one with the
// stored manual order, moving it to that card's status as well when they differ.
func (a *app) moveBoardTaskNear(id string, target boardTask, after bool) {
	status := target.Status
	a.commitBoardDrafts()
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		bf, _, err := boardMoveTask(id, status, target.ID, after, path)
		return bf, err
	}, func(err error) {
		if err != nil {
			a.setBanner(err.Error(), "")
		}
	})
}

// moveBoardTaskToStatus moves a dragged task to another status in a single
// atomic board write (including clearing Archived when restoring from done/hold).
func (a *app) moveBoardTaskToStatus(id string, status boardStatus) {
	a.commitBoardDrafts()
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		bf, _, err := boardMoveTask(id, status, "", false, path)
		return bf, err
	}, func(err error) {
		if err != nil {
			a.setBanner(err.Error(), "")
		}
	})
}

// toggleBoardChecklistItem flips one checklist marker where the task is
// stored, identifying the item by its line and text. Only the marker byte is
// rewritten, so a description another client just edited keeps its changes
// and an item that moved or changed state fails instead of flipping another
// line. An open drawer for the same task flips the marker in its draft too;
// the rest of the draft stays unsaved until it is committed.
func (a *app) toggleBoardChecklistItem(id string, item boardChecklistItem) {
	if a.board.editTaskID == id && a.board.descDraft != "" {
		if next, ok := toggleBoardChecklistItem(a.board.descDraft, item.LineIndex, item.Text, item.Checked); ok {
			a.board.descDraft = next
		}
		// An item only the draft has carries no line to flip on disk: the
		// drawer's next save writes it together with its marker.
		if !a.boardChecklistItemStored(id, item) {
			return
		}
	}
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		bf, _, err := boardToggleChecklistTask(id, item.LineIndex, item.Text, item.Checked, path)
		return bf, err
	}, func(err error) {
		if err == nil {
			return
		}
		// Nothing was written, so the draft must not keep the flip either: it
		// would be saved later over the text that made the click fail.
		if a.board.editTaskID == id {
			if back, ok := toggleBoardChecklistItem(a.board.descDraft, item.LineIndex, item.Text, !item.Checked); ok {
				a.board.descDraft = back
			}
		}
		a.setBanner(err.Error(), "")
	})
}

// boardChecklistItemStored reports whether the saved description still holds
// this item in the state the caller saw, using the same identity the write
// uses.
func (a *app) boardChecklistItemStored(id string, item boardChecklistItem) bool {
	idx := findBoardTaskIndex(a.board.file.Tasks, id)
	if idx < 0 {
		return false
	}
	_, ok := toggleBoardChecklistItem(a.board.file.Tasks[idx].Description, item.LineIndex, item.Text, item.Checked)
	return ok
}
