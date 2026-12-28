package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type boardFilterKey struct {
	repo, search string
	archived     bool
	english      bool
}

// TODO(mygo 1.0): ui.Element is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
type boardScreenState struct {
	generation                   int
	filter, search, err          string
	sort                         boardSortMode
	hold, done, archived, saving bool
}

func (a *app) boardScreenSnapshot() boardScreenState {
	b := &a.board
	return boardScreenState{generation: b.dataGen, search: b.search, filter: b.repoFilter, err: b.loadErr,
		sort: b.sortMode, hold: b.holdExpanded, done: b.doneExpanded, archived: b.showArchived, saving: b.quickSaving}
}

type boardState struct {
	screen               *ui.Signal[boardScreenState]
	searchText           *ui.Signal[string]
	jobTail              chan struct{}
	jobs                 int
	loading              bool
	draftRecoveryName    string
	draftRecoveryBlocked bool
	draftWrites          map[boardDraftKey]boardDraftWrite
	draftSeq             uint64
	filterKey            boardFilterKey
	filtered             [][]boardTask
	filteredTotal        int
	loaded               bool
	loadedPath           string
	boardInstance        uint64
	file                 boardFile
	loadErr              string
	lastMod              time.Time
	lastSize             int64
	polling              bool
	repoFilter           string
	sortMode             boardSortMode
	holdExpanded         bool
	doneExpanded         bool
	shelvesPercent       float32
	search               string
	searchInput          ui.Element
	quickTitle           string
	quickInput           ui.Element
	quickSaving          bool
	showArchived         bool
	selectedID           string
	editTaskID           string
	titleDraft           string
	titleInput           ui.Element
	descDraft            string
	descInput            ui.Element
	noteDraft            string
	noteInput            ui.Element
	noteDrafts           map[string]string
	editingNoteID        string
	editingNoteText      string
	editNoteInput        ui.Element
	drawerStatusIdx      int
	drawerPriorityOpen   bool
	drawerDueOpen        bool
	drawerDuePicker      time.Time
	deleteTaskID         string
	deleteNoteTaskID     string
	deleteNoteID         string
	writeGen             int
	showNewModal         bool
	newSaving            bool
	newTitle             string
	newDesc              string
	newStatus            boardStatus
	newStatusIdx         int
	newPriority          boardPriority
	newPriorityOpen      bool
	newDueDate           string
	newDueOpen           bool
	newDuePicker         time.Time
	newRepos             []string
	newErr               string
	showLinkModal        bool
	linkRepo             string
	linkRef              string
	linkInput            ui.Element
	linkRefSig           *ui.Signal[string]
	linkErr              string
	linkBusy             bool
	showSnippet          bool
	showImportModal      bool
	importPlan           boardImportPlan
	importModeIdx        int
	importErr            string
	importBusy           bool
	showBackupsModal     bool
	backups              []boardBackupInfo
	backupsErr           string
	showStorageModal     bool
	storageErr           string
	showSwitchDirModal   bool
	switchTargetDir      string
	switchTargetCount    int
	switchDirErr         string
	storageInfo          boardStorageInfo
	storageLoaded        bool
	storageNeedsRepair   bool
	storageBusy          bool
	commitValid          map[string]bool
	checkingLinks        map[string]bool
	recentUpdated        map[string]time.Time
	dataGen              int
	wall                 boardWallLayout
	wallScroll           *ui.ScrollState
	wallMeasure          *ui.Signal[uint64]
	measureQueued        bool
	wallFocus            string
	laneScrolls          [3]*ui.ScrollState
	wallHandles          map[string]*ui.Element
	wallHeights          map[string]boardWallHeight
	wallPending          []boardWallPending
	refreshAt            time.Time
	refreshPending       bool
	drawerWidth          float32
	drawerWidthSig       *ui.Signal[float32]
}

const boardDrawerMinWidth float32 = 420

func clampBoardDrawerWidth(desired, winW float32) float32 {
	if winW <= 0 {
		if desired > 0 {
			return max(desired, boardDrawerMinWidth)
		}
		return 600
	}
	maxW := min(winW*0.85, max(winW-24, 320))
	minW := min(boardDrawerMinWidth, maxW)
	if desired <= 0 {
		desired = winW * 0.5
	}
	return min(max(desired, minW), maxW)
}

func (a *app) boardDrawerWidthSignal() *ui.Signal[float32] {
	if a.board.drawerWidthSig == nil {
		a.board.drawerWidthSig = ui.NewSignal(a.board.drawerWidth)
	} else if a.board.drawerWidthSig.Peek() != a.board.drawerWidth {
		a.board.drawerWidthSig.Set(a.board.drawerWidth)
	}
	return a.board.drawerWidthSig
}

func (a *app) setBoardDrawerWidth(w float32) {
	if w < 0 {
		w = 0
	}
	a.board.drawerWidth = w
	if a.board.drawerWidthSig != nil {
		a.board.drawerWidthSig.Set(w)
	}
}

func (a *app) boardModalOpen() bool {
	b := &a.board
	return b.showNewModal || b.showLinkModal || b.showSnippet ||
		b.deleteTaskID != "" || b.deleteNoteID != "" ||
		b.showImportModal || b.showBackupsModal || b.showStorageModal || b.showSwitchDirModal
}

func (a *app) ensureBoardLoaded() {
	if a.board.loaded || a.board.loading {
		return
	}
	a.board.loading = true
	var bf boardFile
	var info boardStorageInfo
	var infoErr error
	var path string
	var warning string
	var mod time.Time
	var size int64
	var err error
	a.runBoardJob(func() {
		info, infoErr = boardLocationInfo()
		bf, path, err = loadBoardSnapshot()
		_ = takeBoardWarnings()
		if err == nil {
			warning = boardRecoveryWarning()
		}
		if path != "" {
			if stat, statErr := os.Stat(path); statErr == nil {
				mod, size = stat.ModTime(), stat.Size()
			}
		}
	}, func() {
		a.board.loading, a.board.loaded = false, true
		a.applyBoardStorageInfo(info, infoErr)
		a.board.loadedPath = path
		if err != nil {
			a.board.loadErr = err.Error()
			return
		}
		a.board.lastMod, a.board.lastSize = mod, size
		// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		a.applyBoardFile(bf)
		if warning != "" {
			a.setBanner(warning, "")
		}
	})
}

func (a *app) refreshBoardStorageInfo() {
	a.applyBoardStorageInfo(boardLocationInfo())
}

func (a *app) applyBoardStorageInfo(info boardStorageInfo, err error) {
	var locationErr *boardLocationConfigError
	a.board.storageNeedsRepair = errors.As(err, &locationErr)
	a.board.storageInfo = info
	a.board.storageLoaded = err == nil
}

func (a *app) currentBoardStorageInfo() boardStorageInfo {
	if !a.board.storageLoaded {
		a.refreshBoardStorageInfo()
	}
	return a.board.storageInfo
}

func (a *app) boardDraftScope() string {
	if a.board.file.InstanceID != "" {
		return "id:" + a.board.file.InstanceID
	}
	return fmt.Sprintf("path:%s:%d", a.board.loadedPath, a.board.boardInstance)
}

func (a *app) boardDraftKey(id string) boardDraftKey {
	return boardDraftKey{board: a.boardDraftScope(), id: id}
}

func (a *app) hasFailedBoardDrafts() bool {
	for _, d := range a.board.draftWrites {
		if d.failed {
			return true
		}
	}
	return false
}

type recoveredBoardDraft struct {
	Board       string `json:"board"`
	TaskID      string `json:"task_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	HasTitle    bool   `json:"has_title"`
	HasDesc     bool   `json:"has_desc"`
}

func (a *app) restoreBoardDrafts() error {
	drafts, name, err := readRecovery[[]recoveredBoardDraft]("board-drafts-recovery")
	a.board.draftRecoveryName = name
	a.board.draftRecoveryBlocked = name == ""
	if err != nil {
		return err
	}
	a.board.draftWrites = make(map[boardDraftKey]boardDraftWrite, len(drafts))
	for _, d := range drafts {
		key := boardDraftKey{board: d.Board, id: d.TaskID}
		a.board.draftWrites[key] = boardDraftWrite{title: d.Title, description: d.Description, hasTitle: d.HasTitle, hasDesc: d.HasDesc, failed: true}
	}
	return nil
}

// The queue tail synchronizes reads of the final results even when the
// window has closed and the UI callbacks can no longer run.
func (a *app) finishBoardWrites() {
	if a.board.jobTail != nil {
		<-a.board.jobTail
	}
	if len(a.board.draftWrites) == 0 {
		return
	}
	for key, d := range a.board.draftWrites {
		if d.failed || d.err == nil {
			continue
		}
		if *d.err == nil {
			delete(a.board.draftWrites, key)
		} else {
			d.failed = true
			a.board.draftWrites[key] = d
		}
	}
	a.saveFailedBoardDrafts()
}

func (a *app) saveFailedBoardDrafts() {
	if !a.persist || a.board.draftRecoveryBlocked {
		return
	}
	var out []recoveredBoardDraft
	for k, d := range a.board.draftWrites {
		if !d.failed {
			continue
		}
		out = append(out, recoveredBoardDraft{
			Board:       k.board,
			TaskID:      k.id,
			Title:       d.title,
			Description: d.description,
			HasTitle:    d.hasTitle,
			HasDesc:     d.hasDesc,
		})
	}
	name := a.board.draftRecoveryName
	if name == "" {
		name = "board-drafts-recovery.json"
	}
	p, err := configFile(name)
	if err == nil {
		if len(out) == 0 {
			err = os.Remove(p)
			if os.IsNotExist(err) {
				return
			}
		} else {
			err = writeJSON(p, out)
		}
	}
	if err != nil {
		log.Print(err)
		a.setBanner(err.Error(), "")
	}
}

func (a *app) resetBoardAfterReplace() {
	a.board.boardInstance++
	a.board.deleteTaskID = ""
	a.board.deleteNoteID = ""
	a.board.deleteNoteTaskID = ""
	a.board.showLinkModal = false
	a.board.linkBusy = false
	a.board.selectedID = ""
	a.board.editTaskID = ""
	a.board.titleDraft = ""
	a.board.descDraft = ""
	a.board.noteDraft = ""
	a.board.noteDrafts = nil
	a.board.editingNoteID = ""
	a.board.editingNoteText = ""
	a.board.drawerPriorityOpen = false
	a.board.drawerDueOpen = false
	a.board.commitValid = nil
	a.board.checkingLinks = nil
	a.board.recentUpdated = nil
}

func (a *app) markExternalBoardUpdates(prev, next []boardTask) {
	now := time.Now()
	for id, ts := range a.board.recentUpdated {
		if now.Sub(ts) > 15*time.Second {
			delete(a.board.recentUpdated, id)
		}
	}
	prevByID := make(map[string]boardTask, len(prev))
	for _, t := range prev {
		prevByID[t.ID] = t
	}
	for _, t := range next {
		old, ok := prevByID[t.ID]
		if !ok || !t.UpdatedAt.Equal(old.UpdatedAt) || t.Status != old.Status ||
			len(t.Notes) != len(old.Notes) || len(t.Commits) != len(old.Commits) {
			if a.board.recentUpdated == nil {
				a.board.recentUpdated = map[string]time.Time{}
			}
			a.board.recentUpdated[t.ID] = now
		}
	}
}

func (a *app) applyBoardFile(bf boardFile) {
	a.board.writeGen++
	// Every view derived from the tasks is stale now; the wall rebuilds from
	// this generation and keeps its measured card heights per task.
	a.board.dataGen++
	a.board.wall.valid = false
	// The previous file is only needed to tell what the open drawer's drafts
	// differ from, so keep that one task and let the rest go before the new
	// file is held: the two files no longer sit side by side in memory.
	var prevTask boardTask
	var hasPrev bool
	if a.board.selectedID != "" {
		prevTask, hasPrev = boardTaskByID(a.board.file.Tasks, a.board.selectedID)
	}
	a.board.file = bf
	a.board.loadErr = ""
	a.board.filtered = nil
	if len(a.board.wallHeights) > 0 {
		live := make(map[string]struct{}, len(bf.Tasks))
		for _, task := range bf.Tasks {
			live[task.ID] = struct{}{}
		}
		for id := range a.board.wallHeights {
			if _, ok := live[id]; !ok {
				delete(a.board.wallHeights, id)
			}
		}
	}
	if a.board.selectedID == "" {
		return
	}
	idx := findBoardTaskIndex(bf.Tasks, a.board.selectedID)
	if idx < 0 {
		a.board.selectedID = ""
		a.board.editTaskID = ""
		return
	}
	t := bf.Tasks[idx]
	if a.board.editTaskID != t.ID {
		a.syncBoardDrafts(t)
		return
	}
	// A snapshot can arrive from another process while the drawer is open. Keep
	// anything the user typed but has not saved yet; refresh the rest.
	titleDirty := !hasPrev || a.board.titleDraft != prevTask.Title
	queued := a.board.draftWrites[a.boardDraftKey(t.ID)]
	if queued.token != nil || queued.failed {
		titleDirty = queued.hasTitle || titleDirty
	}
	if !titleDirty && !a.board.titleInput.Focused() {
		a.board.titleDraft = t.Title
	}
	descDirty := !hasPrev || a.board.descDraft != prevTask.Description || (queued.token != nil || queued.failed) && queued.hasDesc
	if !descDirty && !a.board.descInput.Focused() {
		a.board.descDraft = t.Description
	}
	a.board.drawerStatusIdx = boardStatusIndex(t.Status)
}

func boardTaskByID(tasks []boardTask, id string) (boardTask, bool) {
	if idx := findBoardTaskIndex(tasks, id); idx >= 0 {
		return tasks[idx], true
	}
	return boardTask{}, false
}

func boardStatusIndex(s boardStatus) int {
	if i := slices.Index(boardStatuses, s); i >= 0 {
		return i
	}
	return 0
}

func (a *app) syncBoardDrafts(t boardTask) {
	a.stashNoteDraft()
	a.board.editTaskID = t.ID
	a.board.titleDraft = t.Title
	a.board.descDraft = t.Description
	if queued, ok := a.board.draftWrites[a.boardDraftKey(t.ID)]; ok {
		if queued.hasTitle {
			a.board.titleDraft = queued.title
		}
		if queued.hasDesc {
			a.board.descDraft = queued.description
		}
	}
	a.board.drawerStatusIdx = boardStatusIndex(t.Status)
	a.board.noteDraft = ""
	if draft, ok := a.board.noteDrafts[t.ID]; ok {
		a.board.noteDraft = draft
	}
	a.board.editingNoteID = ""
	a.board.editingNoteText = ""
	a.board.drawerPriorityOpen = false
	a.board.drawerDueOpen = false
	a.board.deleteNoteTaskID = ""
	a.board.deleteNoteID = ""
}

// stashNoteDraft keeps an unsent note with its task, so closing the drawer or
// committing another field does not throw the text away.
func (a *app) stashNoteDraft() {
	id := a.board.editTaskID
	if id == "" {
		return
	}
	if strings.TrimSpace(a.board.noteDraft) == "" {
		delete(a.board.noteDrafts, id)
		return
	}
	if a.board.noteDrafts == nil {
		a.board.noteDrafts = map[string]string{}
	}
	a.board.noteDrafts[id] = a.board.noteDraft
}

func (a *app) forgetBoardTaskDraft(id string) {
	delete(a.board.noteDrafts, id)
	delete(a.board.draftWrites, a.boardDraftKey(id))
	if a.board.editTaskID == id {
		a.board.noteDraft = ""
	}
}

func (a *app) selectBoardTask(id string) {
	defer a.updateWindowPage()
	if a.board.selectedID != "" && a.board.selectedID != id {
		a.commitBoardDrafts()
	}
	a.board.selectedID = id
	if idx := findBoardTaskIndex(a.board.file.Tasks, id); idx >= 0 {
		a.syncBoardDrafts(a.board.file.Tasks[idx])
		a.verifyBoardTaskCommits(a.board.file.Tasks[idx])
	}
}

func (a *app) closeBoardDrawer() {
	defer a.updateWindowPage()
	a.commitBoardDrafts()
	a.stashNoteDraft()
	a.board.selectedID = ""
	a.board.editTaskID = ""
	a.board.editingNoteID = ""
	a.board.editingNoteText = ""
	a.board.drawerPriorityOpen = false
	a.board.drawerDueOpen = false
	a.board.deleteNoteTaskID = ""
	a.board.deleteNoteID = ""
}

type boardDraftKey struct {
	board string
	id    string
}

type boardDraftWrite struct {
	title, description string
	hasTitle, hasDesc  bool
	version            uint64
	failed             bool
	errText            string
	token              *boardTaskPatch
	err                *error
}

// The returned result, when present, is safe to read from a subsequent board job.
func (a *app) commitBoardDrafts() *error {
	if a.boardReplacing() {
		return nil
	}
	id := a.board.editTaskID
	if id == "" {
		return nil
	}
	cur, ok := boardTaskByID(a.board.file.Tasks, id)
	if !ok {
		return nil
	}
	key := a.boardDraftKey(id)
	base, queued := a.board.draftWrites[key]
	cmpTitle, cmpDesc := cur.Title, cur.Description
	if queued && !base.failed {
		cmpTitle, cmpDesc = base.title, base.description
	}
	title, desc := strings.TrimSpace(a.board.titleDraft), a.board.descDraft
	if title == "" {
		a.setBanner(tr("任务标题不能为空"), "")
		title = cmpTitle
		a.board.titleDraft = title
	}
	patch := &boardTaskPatch{}
	if title != cmpTitle {
		patch.Title = &title
	}
	if desc != cmpDesc {
		patch.Description = &desc
	}
	if patch.Title == nil && patch.Description == nil {
		if base.failed {
			delete(a.board.draftWrites, key)
			a.saveFailedBoardDrafts()
			return nil
		}
		return base.err
	}
	if queued && base.hasTitle {
		patch.Title = &title
	}
	if queued && base.hasDesc {
		patch.Description = &desc
	}
	if a.board.draftWrites == nil {
		a.board.draftWrites = make(map[boardDraftKey]boardDraftWrite)
	}
	a.board.draftSeq++
	version := a.board.draftSeq
	var writeErr error
	a.board.draftWrites[key] = boardDraftWrite{
		title:       title,
		description: desc,
		hasTitle:    patch.Title != nil,
		hasDesc:     patch.Description != nil,
		version:     version,
		token:       patch,
		err:         &writeErr,
	}
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		var bf boardFile
		bf, _, writeErr = boardUpdateTask(id, *patch, path)
		return bf, writeErr
	}, func(err error) {
		curDraft, exists := a.board.draftWrites[key]
		if !exists || curDraft.version != version {
			return
		}
		if err == nil {
			delete(a.board.draftWrites, key)
			if a.board.editTaskID == id && a.boardDraftKey(id) == key && strings.TrimSpace(a.board.titleDraft) == title {
				a.board.titleDraft = title
			}
			a.saveFailedBoardDrafts()
			return
		}
		curDraft.failed = true
		curDraft.errText = err.Error()
		a.board.draftWrites[key] = curDraft
		a.saveFailedBoardDrafts()
		a.setBanner(err.Error(), "")
	})
	return &writeErr
}

// leaveBoard saves the open drawer before the board page goes away, so text
// typed there is not left only in memory.
func (a *app) leaveBoard() {
	if a.showBoard {
		a.commitBoardDrafts()
	}
	// The filtered columns hold a copy of every task they show; the board page
	// builds them again when it comes back, so let them go while it is away.
	a.board.filtered = nil
	a.board.filteredTotal = 0
	a.showBoard = false
}

func (a *app) openBoard() {
	a.ensureBoardLoaded()
	a.showHome = false
	a.showBoard = true
	a.updateWindowPage()
	a.pollBoardFile()
}

func (a *app) pollBoardFile() {
	if a.closed || a.board.polling || a.board.jobs != 0 {
		return
	}
	lastMod := a.board.lastMod
	lastSize := a.board.lastSize
	loaded := a.board.loaded
	loadedPath := a.board.loadedPath
	loadedInstance := a.board.file.InstanceID
	hasTasks := len(a.board.file.Tasks) > 0
	gen := a.board.writeGen
	a.board.polling = true
	go func() {
		defer a.onMain(func() {
			a.board.polling = false
		})
		path, err := boardConfigPath()
		if err != nil {
			return
		}
		pathChanged := loadedPath != "" && path != loadedPath
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) && loaded && (hasTasks || pathChanged) {
				a.post(func() {
					if gen != a.board.writeGen || a.closed {
						return
					}
					a.board.lastMod = time.Time{}
					a.board.lastSize = 0
					if pathChanged {
						a.resetBoardAfterReplace()
					}
					a.board.loadedPath = path
					// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
					a.applyBoardFile(boardFile{Version: 1, NextSeq: 1})
				})
			}
			return
		}
		if loaded && path == loadedPath && info.ModTime().Equal(lastMod) && info.Size() == lastSize {
			return
		}
		bf, rErr := readBoardFileAt(path)
		if rErr != nil {
			return
		}
		mod := info.ModTime()
		size := info.Size()
		a.post(func() {
			// A local change landed while this read was in flight; applying the
			// older snapshot would show it reverting.
			if a.closed || gen != a.board.writeGen {
				return
			}
			a.board.lastMod = mod
			a.board.lastSize = size
			a.board.loaded = true
			a.board.loadedPath = path
			if pathChanged || loadedInstance != bf.InstanceID {
				a.resetBoardAfterReplace()
				a.refreshBoardStorageInfo()
			} else if loaded {
				a.markExternalBoardUpdates(a.board.file.Tasks, bf.Tasks)
			}
			// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			a.applyBoardFile(bf)
			if idx := findBoardTaskIndex(bf.Tasks, a.board.selectedID); idx >= 0 {
				a.verifyBoardTaskCommits(bf.Tasks[idx])
			}
		})
	}()
}

func boardCommitCacheKey(repo, hash string) string {
	return normalizeBoardRepo(repo) + "\x00" + strings.ToLower(strings.TrimSpace(hash))
}

func (a *app) verifyBoardTaskCommits(task boardTask) {
	if !a.gitReady() || len(task.Commits) == 0 {
		return
	}
	if a.board.commitValid == nil {
		a.board.commitValid = map[string]bool{}
	}
	if a.board.checkingLinks == nil {
		a.board.checkingLinks = map[string]bool{}
	}
	for _, link := range task.Commits {
		key := boardCommitCacheKey(link.Repo, link.Hash)
		if _, known := a.board.commitValid[key]; known || a.board.checkingLinks[key] {
			continue
		}
		a.board.checkingLinks[key] = true
		repo, hash := link.Repo, link.Hash
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := resolveCommit(ctx, repo, hash)
			ok := err == nil
			a.post(func() {
				delete(a.board.checkingLinks, key)
				if a.board.commitValid == nil {
					a.board.commitValid = map[string]bool{}
				}
				a.board.commitValid[key] = ok
			})
		}()
	}
}

func (a *app) openBoardCommit(link boardCommitLink) {
	if isDockerRepoPath(link.Repo) {
		a.setBanner(tr("容器仓库暂不支持从看板打开"), link.Repo)
		return
	}
	h, hashErr := parseHash(link.Hash)
	if hashErr != nil {
		a.setBanner(fmt.Sprintf("无法解析哈希 %q", link.Hash), link.Repo)
		return
	}
	repoPath := link.Repo
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		root, err := repoRoot(ctx, repoPath)
		if err != nil {
			a.post(func() {
				a.setBanner(trimMsg(err.Error()), repoPath)
			})
			return
		}
		_, commitErr := resolveCommit(ctx, root, link.Hash)
		key := boardCommitCacheKey(root, link.Hash)
		a.post(func() {
			if a.board.commitValid == nil {
				a.board.commitValid = map[string]bool{}
			}
			a.board.commitValid[key] = commitErr == nil
			if commitErr != nil {
				a.pendingToast = "该提交已不存在，可能已被变基或修改"
				return
			}
			a.leaveBoard()
			a.openRoot(root)
			if tab := a.activeTab(); tab != nil {
				if tab.query.term != "" || tab.query.filePath != "" || tab.query.ref != "" || tab.query.hideRemote {
					a.locateCommitInGraph(tab, h)
				} else {
					a.jumpToHash(tab, h)
				}
			}
		})
	}()
}

func (a *app) boardActiveCount() int {
	n := 0
	for _, t := range a.board.file.Tasks {
		if !t.Archived && t.Status != boardDone && t.Status != boardHold {
			n++
		}
	}
	return n
}

func (a *app) boardRepoActiveCount(repo string) int {
	if !a.board.loaded {
		return 0
	}
	norm := normalizeBoardRepo(repo)
	if norm == "" {
		return 0
	}
	n := 0
	for _, t := range a.board.file.Tasks {
		if t.Archived || t.Status == boardDone || t.Status == boardHold {
			continue
		}
		if slices.Contains(boardTaskAllRepos(t), norm) {
			n++
		}
	}
	return n
}

func (a *app) boardTasksForCommit(repo, fullHash string) []boardTask {
	if !a.board.loaded || fullHash == "" {
		return nil
	}
	normRepo := normalizeBoardRepo(repo)
	normHash := strings.ToLower(strings.TrimSpace(fullHash))
	var out []boardTask
	for _, t := range a.board.file.Tasks {
		for _, link := range t.Commits {
			if strings.ToLower(strings.TrimSpace(link.Hash)) == normHash &&
				(normRepo == "" || normalizeBoardRepo(link.Repo) == normRepo) {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

func (a *app) boardKnownRepos() []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if isDockerRepoPath(p) {
			// 看板与容器仓库的关联暂不开放；已有本机数据保持不变。
			return
		}
		norm := normalizeBoardRepo(p)
		if norm == "" || seen[norm] {
			return
		}
		seen[norm] = true
		out = append(out, norm)
	}
	for _, p := range a.repoItems() {
		add(p)
	}
	for _, p := range a.recent {
		add(p)
	}
	for _, t := range a.board.file.Tasks {
		for _, r := range boardTaskAllRepos(t) {
			add(r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(repoTitle(out[i])) < strings.ToLower(repoTitle(out[j]))
	})
	return out
}

func (a *app) openNewBoardTaskModal(status boardStatus) {
	if status == "" {
		status = boardTodo
	}
	a.board.newTitle = ""
	a.board.newDesc = ""
	a.board.newStatus = status
	a.board.newStatusIdx = boardStatusIndex(status)
	a.board.newPriority = boardPriorityNone
	a.board.newPriorityOpen = false
	a.board.newDueDate = ""
	a.board.newDueOpen = false
	a.board.newDuePicker = time.Now()
	if a.board.repoFilter != "" {
		a.board.newRepos = []string{a.board.repoFilter}
	} else {
		a.board.newRepos = nil
	}
	a.board.newErr = ""
	a.board.showNewModal = true
}

func (a *app) openLinkCommitModal() {
	a.board.linkErr = ""
	a.board.linkRef = ""
	if a.board.linkRepo == "" {
		if tab := a.activeTab(); tab != nil {
			a.board.linkRepo = tab.path
		} else if idx := findBoardTaskIndex(a.board.file.Tasks, a.board.selectedID); idx >= 0 {
			repos := boardTaskAllRepos(a.board.file.Tasks[idx])
			if len(repos) > 0 {
				a.board.linkRepo = repos[0]
			}
		}
		if a.board.linkRepo == "" {
			if repos := a.boardKnownRepos(); len(repos) > 0 {
				a.board.linkRepo = repos[0]
			}
		}
	}
	a.board.showLinkModal = true
}

func (a *app) sidebarBoardRow() {
	a.ensureBoardLoaded()
	active := a.showBoard
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	row := ui.ButtonBase().Key("sidebar-board-nav").
		Label(tr("看板")).
		Style(style.Width(style.Fill), style.Padding(9, 12), style.Gap(9), style.Radius(8), style.Justify(style.Start), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Margin(0, 0, 6, 0)).
		Style(colorMotion())
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	row.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)),
		style.Background(style.LightDark(style.RGBA(255, 255, 255, 0.78), style.RGBA(255, 255, 255, 0.04))),
		style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)))
	if active {
		row.Style(style.Background(style.Palette.Accent.Alpha(0.14)), style.BorderColor(style.Palette.Accent.Alpha(0.4)))
	}

	row.Children(func() {
		fg := style.Palette.TextMuted
		if active {
			fg = style.Palette.Accent
		}
		ui.Icon(iconKanban).Style(style.Width(16), style.Height(16), style.TextColor(fg), style.NoShrink(true))
		lbl := ui.Text(tr("看板")).Style(style.FontSize(13.5), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		if active {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
			lbl.Style(style.FontWeight(600)).Style(style.TextColor(style.Palette.Accent))
		} else {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
			lbl.Style(style.FontWeight(500)).Style(style.TextColor(style.Palette.Text))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if count := a.boardActiveCount(); count > 0 {
			badgeBg := style.Palette.SurfaceHover
			badgeFg := style.Palette.TextMuted
			if active {
				badgeBg = style.Palette.Accent.Alpha(0.18)
				badgeFg = style.Palette.Accent
			}
			ui.Row().Style(style.Padding(1, 7), style.Radius(10), style.Background(badgeBg), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				ui.Textf("%d", count).Style(style.FontSize(11.5), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(badgeFg), style.SingleLine(true))
			})
		}
	})
	row.OnClick(func() {
		a.openBoard()
	})
}

type boardNoteDrag struct {
	taskID string
	noteID string
	index  int
}

type boardNoteMatch struct{ id string }

// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
func boardNoteMotion(id string) style.Attr {
	return ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: motionColor, Ease: ui.EaseOut},
		Position:  true, Colors: true, Match: boardNoteMatch{id: id},
	})
}

type boardCardMatch struct{ id string }

type boardSegIndicatorMatch struct{ key string }

type boardTaskDrag struct {
	taskID string
	status boardStatus
	pinned bool
}

var boardSpring = uiSpring

// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
func boardPageMotion() style.Attr {
	// Keep the page opaque to avoid a window-sized offscreen render target.
	return style.Of(
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionPane, Ease: ui.EaseOut}, Pose: true}),
		style.Enter(style.Y(6)),
	)
}

// boardPageStill 是看板页因为数据变化重建时用的样式：同样的过渡，但不带进入动画，
// 换进看板才滑入一次（见 enterChoice）。
func boardPageStill() style.Attr {
	return ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionPane, Ease: ui.EaseOut}, Pose: true})
}

func boardDrawerMotion() style.Attr {
	return style.Of(
		ui.Animate(&ui.Transition{Animation: boardSpring, Colors: true, Pose: true, Opacity: true}),
		style.Enter(style.X(22)), style.Exit(style.X(22), style.Opacity(0)),
	)
}

func boardCardMotion(id string) style.Attr {
	return style.Of(
		ui.Animate(&ui.Transition{
			Animation: boardSpring, Position: true, Colors: true, Shadow: true, Pose: true,
			Opacity: true, Match: boardCardMatch{id: id},
		}),
		style.Enter(style.Opacity(0), style.Scale(0.96), style.Y(6)),
		style.Exit(style.Opacity(0), style.Scale(0.96)),
	)
}

func boardStatusDot(s boardStatus, size float32) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(boardStatusColor(s)), style.NoShrink(true))
}

func boardRepoDot(repo string, size float32) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(boardRepoColor(repo)), style.NoShrink(true))
}

func boardAgentTag(key, agent string) ui.Element {
	// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(0.10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	tag := ui.Row().Key(key).Style(style.Padding(2, 6), style.Gap(4), style.Radius(4), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.
		Accent.Alpha(0.10)))
	tag.Children(func() {
		ui.Icon(iconBot).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.Accent), style.NoShrink(true))
		ui.Text(agent).Style(style.FontSize(12), style.TextColor(style.Palette.Accent), style.SingleLine(true))
	})
	return tag
}

func boardStatusSegmented(key string, selected *int, fontSize float32) (*ui.SegmentedParts, *ui.Signal[int]) {
	c := ui.Current()
	t := c.Theme()
	sig := draftSignal(selected)
	seg := ui.SegmentedBase(sig)
	seg.Group.Key(key)
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
	seg.Group.Style(style.Width(style.Fill)).Style(style.Align(style.Stretch)).Style(style.Padding(2)).Style(style.Gap(2)).Style(style.Radius(t.Radius)).
		Style(style.Background(style.Palette.Surface)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.7))).Label(tr("状态"))
	seg.Group.Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, st := range boardStatuses {
			active := i == *selected
			// TODO(mygo 1.0): .Segment() takes no index in 1.0: the first call makes segment 0, the next segment 1, so call it in their order (it was i)
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
			s := seg.Segment().Label(tr(boardStatusLabel(st))).
				Style(style.Grow(1)).Style(style.MinWidth(0)).Style(style.Align(style.Center), style.Justify(style.Center)).Style(style.Padding(5, 4)).Style(style.Gap(5)).
				Style(style.Radius(max(t.Radius-2, 0))).Style(style.Cursor(style.CursorPointer)).Style(colorMotion())
			if !active {
				s.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			}
			s.Children(func() {
				stCol := boardStatusColor(st)
				if active {
					pillBg := stCol.Alpha(0.16)
					pillBorder := stCol.Alpha(0.65)
					if st == boardTodo {
						pillBg = style.Palette.Background
						if t.Dark {
							pillBg = style.Palette.SurfacePressed
						}
						pillBorder = style.Palette.TextMuted.Alpha(0.55)
					}
					// TODO(mygo 1.0): .Background(pillBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(pillBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Key(key+"-active-pill").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Radius(max(t.Radius-2, 0)), style.Background(pillBg), style.BorderWidth(1.5), style.BorderColor(pillBorder), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: style.RGBA(0, 0, 0, 0.06)}), style.ZIndex(0), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionPane, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Match: boardSegIndicatorMatch{key: key}})).IgnoreInput(true)

				}
				ui.Row().Style(style.Align(style.Center), style.Gap(5), style.ZIndex(1)).Children(func() {
					boardStatusDot(st, 7)
					lbl := ui.Text(tr(boardStatusLabel(st))).Style(style.FontSize(fontSize), style.SingleLine(true))
					if active {
						// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
						lbl.Style(style.FontWeight(600))
						if st == boardTodo {
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							lbl.Style(style.TextColor(style.Palette.Text))
						} else {
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							lbl.Style(style.TextColor(stCol))
						}
					} else {
						// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
						lbl.Style(style.TextColor(style.Palette.TextMuted))
					}
				})
			})
		}
	})
	return seg, sig
}

func (a *app) boardFilteredByStatus() ([][]boardTask, int) {
	b := &a.board
	key := boardFilterKey{repo: b.repoFilter, search: b.search, archived: b.showArchived, english: englishUI.Load()}
	if b.filtered != nil && b.filterKey == key {
		return b.filtered, b.filteredTotal
	}
	cols := make([][]boardTask, len(boardStatuses))
	total := 0
	for _, task := range a.board.file.Tasks {
		if !boardMatchesFilter(task, a.board.repoFilter, a.board.search, a.board.showArchived) {
			continue
		}
		cols[boardStatusIndex(task.Status)] = append(cols[boardStatusIndex(task.Status)], task)
		total++
	}
	b.filterKey, b.filtered, b.filteredTotal = key, cols, total
	return cols, total
}

func (a *app) boardScreen() {
	c := ui.Current()
	a.ensureBoardLoaded()
	if a.board.screen == nil {
		a.board.screen = ui.NewSignal(a.boardScreenSnapshot())
	}
	if a.board.wallMeasure == nil {
		a.board.wallMeasure = ui.NewSignal(uint64(0))
	}
	t := c.Theme()
	canvasBg := style.Hex("#F4F3EF")
	if t.Dark {
		canvasBg = style.Hex("#111215")
	}
	statusTint := style.Palette.Accent
	tintAlpha := float32(0.035)
	if t.Dark {
		tintAlpha = 0.05
	}
	dotCol := style.RGBA(15, 23, 42, 0.045)
	if t.Dark {
		dotCol = style.RGBA(255, 255, 255, 0.032)
	}
	body := func() {
		// TODO(mygo 1.0): .BorderColor(style.Palette.Border.Alpha(0.65)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		ui.Column().Key("board-workspace").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Background(canvasBg), style.BorderColor(style.Palette.
			Border.Alpha(0.65)), style.BorderWidth(1, 0, 0, 0)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				if r.W <= 0 || r.H <= 0 {
					return
				}
				p.FillRadialGradient(r, ui.RadialGradient{
					Center: ui.Point{X: 0.35, Y: 0.0},
					Radius: max(r.W*0.55, 360),
					Oklab:  true,
					Stops: []ui.GradientStop{
						{Color: statusTint.Alpha(tintAlpha), At: 0},
						{Color: style.Transparent, At: 1},
					},
				}, 0)
				const pitch = float32(24)
				for y := r.Y + 12; y < r.Y+r.H; y += pitch {
					for x := r.X + 12; x < r.X+r.W; x += pitch {
						p.Fill(ui.Rect{X: x, Y: y, W: 1.5, H: 1.5}, dotCol, 0.75)
					}
				}
			}).
			Style(workspaceMainMotion()).Children(func() {
			a.globalAlertBanner(nil)
			if a.board.loadErr != "" {
				// TODO(mygo 1.0): .Background(style.Palette.Danger.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Key("board-error-banner").Style(style.Width(style.Fill), style.Padding(6, 16), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.
					Danger.Alpha(0.12))).Children(func() {
					ui.Text(trMessage(a.board.loadErr)).Style(style.FontSize(12.5), style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
					ui.Button(tr("恢复备份…")).Key("board-err-restore").Style(style.Padding(2, 8), style.FontSize(12)).OnClick(func() {
						a.openBoardBackupsModal()
					})
					ui.Button(tr("数据目录…")).Key("board-err-dir").Style(style.Padding(2, 8), style.FontSize(12)).OnClick(func() {
						a.openBoardStorageModal()
					})
				})
			}
			ui.DynamicOn(func() struct {
				sort   boardSortMode
				saving bool
			} {
				state := a.board.screen.Get()
				return struct {
					sort   boardSortMode
					saving bool
				}{state.sort, state.saving}
			}, func(_ struct {
				sort   boardSortMode
				saving bool
			}) {
				a.boardControlBar()
			})
			ui.Box().Key("board-body").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
				ui.DynamicOn(func() struct {
					state   boardScreenState
					width   int
					measure uint64
				} {
					var measure uint64
					if a.board.wallMeasure != nil {
						measure = a.board.wallMeasure.Get()
					}
					st := a.board.screen.Get()
					w := int(c.Size().Get().Width)
					return struct {
						state   boardScreenState
						width   int
						measure uint64
					}{st, w, measure}
				}, func(_ struct {
					state   boardScreenState
					width   int
					measure uint64
				}) {
					a.boardContextWall()
				})
			})
		})
	}
	if !a.showRepoSidebar() {
		body()
		return
	}
	if a.repoSplit <= 0 {
		a.repoSplit = defaultSidebarWidth
	}
	// TODO(mygo 1.0): ui.Split takes a signal in 1.0, not a pointer: keep a.repoSplit in a *ui.Signal and pass it
	ui.Split(draftSignal(&a.repoSplit), func() {
		a.repoList()
	}, body).Key("board-repo-split").
		Style(style.Grow(1), style.MinHeight(0))
}

func (a *app) boardSearchField(rightW float32) {
	c := ui.Current()
	t := c.Theme()
	maxW := float32(320)
	if rightW < 620 {
		maxW = 200
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	root := ui.Row().Key("board-search-box").Style(style.Grow(1), style.MinWidth(130), style.MaxWidth(maxW), style.Height(30), style.Padding(0, 8), style.Gap(6), style.Align(style.Center), style.Radius(t.Radius), style.Background(style.Palette.
		Background)).
		Style(colorMotion())
	var input ui.Element
	root.Children(func() {
		ui.Icon(iconSearch).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep a.board.search in a *ui.Signal and pass it
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		input = ui.TextInputBase(draftSignal(&a.board.search)).
			Placeholder(tr("搜索任务…")).Key("board-search").
			Label(tr("搜索看板任务")).
			Ref(&a.board.searchInput).
			Style(style.FontSize(13), style.Grow(1), style.MinWidth(0)).FocusRing(false)
		if a.board.search != "" {
			closeIconButton("board-search-clear", tr("清空搜索输入")).OnClick(func() {
				a.board.search = ""
				// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
				input.Focus()
			})
		} else if !input.Focused() && rightW >= 540 {
			shortcut := "Ctrl+F"
			if runtime.GOOS == "darwin" {
				shortcut = "⌘F"
			}
			kbdHint("board-search-shortcut", shortcut)
		}
	})
	border := style.Palette.Border
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	root.Style(style.Hover(style.BorderColor(style.Palette.TextMuted)))
	if input.Focused() {
		border = style.Palette.Accent
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		root.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: style.Palette.Accent.Alpha(0.15)}))
	}
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	root.Style(style.BorderWidth(1), style.BorderColor(border))
}

func (a *app) boardChromeToolbar(padR, rightPadL, rightW float32) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	ui.Row().Key("board-chrome-toolbar").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, padR, 0, rightPadL), style.Gap(8), style.Align(style.Center)).
		Style(a.enterIn("board-chrome-toolbar")).Children(func() {
		filterLabel := tr("全部项目")
		if a.board.repoFilter != "" {
			filterLabel = repoTitle(a.board.repoFilter)
		}
		filterBtn := ui.ButtonBase().Key("board-repo-filter").Style(style.Height(30), style.Padding(0, 9), style.Gap(6), style.Radius(t.Radius), style.Align(style.Center), style.Cursor(style.CursorPointer), style.MinWidth(0), style.MaxWidth(190), style.Shrink(1)).Label(filterLabel).Style(colorMotion())
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		filterBtn.Style(style.When(func() bool { return a.board.repoFilter != "" }, style.Background(style.Palette.Accent.Alpha(0.12))), style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
		filterBtn.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.repoFilter != "" {
				boardRepoDot(a.board.repoFilter, 7)
			} else {
				ui.Icon(iconFolderGit).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			}
			lbl := ui.Text(filterLabel).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.MinWidth(0))
			if a.board.repoFilter != "" {
				// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				lbl.Style(style.TextColor(style.Palette.Accent)).Style(style.FontWeight(600))
			} else {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				lbl.Style(style.TextColor(style.Palette.Text))
			}
			ui.Icon(iconChevronDown).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		})
		filterBtn.Menu(func(m *ui.Menu) {
			// TODO(mygo 1.0): this handler changes a.board.repoFilter, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			m.Item(tr("全部项目")).Checked(a.board.repoFilter == "").OnClick(func() {
				a.board.repoFilter = ""
				a.updateWindowPage()
			})
			repos := a.boardKnownRepos()
			if len(repos) > 0 {
				m.Separator()
			}
			for _, rp := range repos {
				repoPath := rp
				m.Item(repoTitle(repoPath)).Checked(a.board.repoFilter == repoPath).OnClick(func() {
					a.board.repoFilter = repoPath
					a.updateWindowPage()
				})
			}
		})

		a.boardSearchField(rightW)

		ui.Box().Style(style.Grow(1), style.MinWidth(4))

		archTip := tr("显示已归档")
		if a.board.showArchived {
			archTip = tr("隐藏已归档")
		}
		archBtn := ui.ButtonBase().Key("board-toggle-archived").Label(tr("显示已归档")).Tooltip(archTip)
		styleActionIcon(archBtn, iconArchive, 30, 15, style.Palette.TextMuted, a.board.showArchived)
		// TODO(mygo 1.0): this handler changes a.board.showArchived, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		archBtn.OnClick(func() {
			a.board.showArchived = !a.board.showArchived
		})

		rulesBtn := ui.ButtonBase().Key("board-agent-snippet").Style(style.Height(30), style.Padding(0, 9), style.Gap(5), style.Radius(t.Radius), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).Label(tr("Agent 规则")).Tooltip(tr("Agent 看板协作规则")).Style(colorMotion())
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		rulesBtn.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
		rulesBtn.Children(func() {
			ui.Icon(iconBot).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			if rightW >= 640 {
				ui.Text(tr("Agent 规则")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			}
		})
		// TODO(mygo 1.0): this handler changes a.board.showSnippet, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		rulesBtn.OnClick(func() {
			a.board.showSnippet = true
		})

		moreBtn := ui.ButtonBase().Key("board-more-menu").Label(tr("更多操作")).Tooltip(tr("更多操作"))
		styleActionIcon(moreBtn, iconMore, 30, 15, style.Palette.TextMuted, false)
		moreBtn.Menu(func(m *ui.Menu) {
			m.Item(tr("导出备份…")).Disabled(a.picking).OnClick(func() {
				a.startBoardExport()
			})
			m.Item(tr("导入备份…")).Disabled(a.picking).OnClick(func() {
				a.startBoardImport()
			})
			m.Item(tr("从自动备份恢复…")).OnClick(func() {
				a.openBoardBackupsModal()
			})
			m.Separator()
			m.Item(tr("数据目录…")).OnClick(func() {
				a.openBoardStorageModal()
			})
			m.Item(tr("打开数据目录")).OnClick(func() {
				a.openBoardFolder()
			})
		})

		newBtn := ui.PrimaryButton("").Key("board-new-task").Label(tr("新建任务")).
			Style(style.Height(30), style.Padding(0, 12), style.Radius(t.Radius), style.NoShrink(true))
		newBtn.Children(func() {
			ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
				ui.Icon(iconPlus).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.AccentText), style.NoShrink(true))
				ui.Text(tr("新建任务")).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.AccentText), style.SingleLine(true))
			})
		})
		newBtn.OnClick(func() {
			a.openNewBoardTaskModal(boardTodo)
		})
	})
}

func (a *app) boardControlBar() {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	availW := c.Size().Peek().Width
	if a.showRepoSidebar() {
		availW -= a.repoSplit + 1
	}

	bar := ui.Row().Key("board-focus-bar").Style(style.Width(style.Fill), style.Padding(10, 16, 4, 16), style.Gap(10), style.Align(style.Center), style.NoShrink(true))
	bar.Children(func() {
		capBg := style.RGBA(255, 255, 255, 0.85)
		if t.Dark {
			capBg = style.RGBA(255, 255, 255, 0.05)
		}
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		capBox := ui.Row().Key("board-quick-capture").Style(style.Grow(1), style.MinWidth(140), style.MaxWidth(340), style.Height(32), style.Padding(0, 10), style.Gap(6), style.Radius(16), style.Background(capBg), style.Align(style.Center)).Style(colorMotion())
		var quickEl ui.Element
		capBox.Children(func() {
			ui.Icon(iconPlus).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep a.board.quickTitle in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			quickEl = ui.TextInputBase(draftSignal(&a.board.quickTitle)).
				Placeholder(tr("快速记一条任务…")).Key("board-quick-input").
				Label(tr("快速新建任务")).
				Ref(&a.board.quickInput).
				Disabled(a.board.quickSaving).
				Style(style.FontSize(12.5), style.Grow(1), style.MinWidth(0)).FocusRing(false)
			if quickEl.Focused() && strings.TrimSpace(a.board.quickTitle) != "" {
				kbdHint("board-quick-enter", "↩")
			}
		})
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		capBox.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.65)), style.When(func() bool { return quickEl.Focused() }, style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: style.Palette.Accent.Alpha(0.14)})), style.When(func() bool { return !(quickEl.Focused()) }, style.Hover(style.BorderWidth(1), style.BorderColor(style.Palette.TextMuted.Alpha(0.5)))))
		quickEl.OnShortcut(0, ui.KeyEnter, func() {
			a.submitQuickBoardTask()
		})

		ui.Box().Style(style.Grow(1), style.MinWidth(4))

		sortLabel := tr(boardSortLabel(a.board.sortMode))
		isCustomSort := a.board.sortMode != boardSortDefault
		sortBtn := ui.ButtonBase().Key("board-sort-menu").
			Label(sortLabel).Tooltip(tr("排序方式")).
			Style(style.Height(32), style.Padding(0, 11), style.Gap(5), style.Radius(16), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
			Style(colorMotion())
		sortFg := style.Palette.TextMuted
		sortBtn.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.6)),
			style.Background(style.LightDark(style.RGBA(255, 255, 255, 0.72), style.RGBA(255, 255, 255, 0.04))),
			style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
		if isCustomSort {
			sortFg = style.Palette.Accent
			sortBtn.Style(style.Background(style.Palette.Accent.Alpha(0.11)), style.BorderColor(style.Palette.Accent.Alpha(0.40)))
		}
		sortBtn.Children(func() {
			ui.Icon(iconArrowUpDown).Style(style.Width(13), style.Height(13), style.TextColor(sortFg), style.NoShrink(true))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if availW >= 540 {
				lbl := ui.Text(sortLabel).Style(style.FontSize(12.5), style.TextColor(sortFg), style.SingleLine(true))
				if isCustomSort {
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					lbl.Style(style.FontWeight(600))
				} else {
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					lbl.Style(style.FontWeight(500))
				}
			}
			ui.Icon(iconChevronDown).Style(style.Width(12), style.Height(12), style.TextColor(sortFg), style.NoShrink(true))
		})
		sortBtn.Menu(func(m *ui.Menu) {
			for _, mode := range boardSortModes {
				target := mode
				// TODO(mygo 1.0): this handler changes a.board.sortMode, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				m.Item(tr(boardSortLabel(target))).Checked(a.board.sortMode == target).OnClick(func() {
					a.board.sortMode = target
					a.updateWindowPage()
				})
			}
		})
	})
}

func (a *app) submitQuickBoardTask() {
	title := strings.TrimSpace(a.board.quickTitle)
	if title == "" || a.board.quickSaving {
		return
	}
	var repos []string
	if a.board.repoFilter != "" {
		repos = []string{a.board.repoFilter}
	}
	a.board.quickSaving = true
	a.board.quickTitle = ""
	var created boardTask
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		bf, task, err := boardAddTaskWithOptions(boardAddTaskOptions{
			Title:  title,
			Status: boardTodo,
			Repos:  repos,
		}, path)
		created = task
		return bf, err
	}, func(err error) {
		a.board.quickSaving = false
		if err != nil {
			// The draft stays so nothing typed is lost.
			a.board.quickTitle = title
			a.setBanner(err.Error(), "")
			return
		}
		if created.ID != "" {
			a.pendingToast = fmt.Sprintf(tr("已创建任务 %s"), created.ID)
		}
	})
}
