package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

type savedRepo struct {
	Path             string
	Draft            string
	Amend            bool
	Commit           string
	File             string
	DockerName       string          `json:"docker_name,omitempty"`
	WorktreeParent   string          `json:"worktree_parent,omitempty"`
	WorktreeAdminID  string          `json:"worktree_admin_id,omitempty"`
	Provenance       savedProvenance `json:"provenance,omitempty"`
	ProvenanceEdited bool            `json:"provenance_edited,omitempty"`
}
type savedProvenance struct {
	Agent, Model string
	Attribution  string `json:"Attribution,omitempty"`
}
type savedSession struct {
	Preferences         *appPreferences            `json:"preferences,omitempty"`
	RepoAutoFetch       map[string]string          `json:"repo_auto_fetch,omitempty"`
	RepoColors          map[string]string          `json:"repo_colors,omitempty"`
	RepoGroupByColor    bool                       `json:"repo_group_by_color,omitempty"`
	CommitColumns       map[string]bool            `json:"commit_columns,omitempty"`
	RepoCommitColumns   map[string]map[string]bool `json:"repo_commit_columns,omitempty"`
	ThemeMode           string                     `json:"theme_mode,omitempty"`
	LightTheme          string                     `json:"light_theme,omitempty"`
	DarkTheme           string                     `json:"dark_theme,omitempty"`
	RingSkipNotice      bool                       `json:"ring_skip_notice,omitempty"`
	RecentProvenance    []savedProvenance          `json:"recent_provenance,omitempty"`
	Repos               []savedRepo
	RecoveredDrafts     []savedRepo `json:"recovered_drafts,omitempty"`
	Active              string
	RepoOrder           []string            `json:"repo_order,omitempty"`
	RepoChildOrder      map[string][]string `json:"repo_child_order,omitempty"`
	Found               []string            `json:"found,omitempty"`
	FoundFrom           string              `json:"found_from,omitempty"`
	BoardSort           string              `json:"board_sort,omitempty"`
	BoardDrawerWidth    float32             `json:"board_drawer_width,omitempty"`
	SidebarWidth        float32             `json:"sidebar_width,omitempty"`
	InspectorWidth      float32             `json:"inspector_width,omitempty"`
	ReviewFilePaneWidth float32             `json:"review_file_pane_width,omitempty"`
}

// restoredRepoUsable decides whether a saved repository stays in the session.
// A repository that only failed because Git itself is missing or broken must
// stay: its draft and tab belong to the user, and dropping it would also drop
// them from the session file written on the next save.
func restoredRepoUsable(root, want string, err error) bool {
	// 容器仓库离线、停止或被删除时仍保留标签和草稿：重开标签会显示真实原因，
	// 用户启动容器后可以重试。同名新容器不会被自动当成旧仓库。
	if isDockerRepoPath(want) {
		return true
	}
	if isGitUnavailable(err) {
		return true
	}
	return err == nil && root == want
}

type sessionLoadKind uint8

const (
	sessionOK sessionLoadKind = iota
	sessionMissing
	sessionReadError
	sessionDecodeError
)

func (k sessionLoadKind) failed() bool {
	return k == sessionReadError || k == sessionDecodeError
}

func loadSessionDetailed() (savedSession, sessionLoadKind, error) {
	s, kind, err, _ := sessionForStartup()
	return s, kind, err
}

// Keep the primary failure visible even when the fallback is readable.
// Never reuse a damaged recovery file as a write destination.
func sessionForStartup() (savedSession, sessionLoadKind, error, string) {
	s, kind, err := readSessionFile("session.json")
	if !kind.failed() {
		return s, kind, err, "session.json"
	}
	recovered, name, _ := readRecovery[savedSession]("session-recovery")
	return recovered, kind, err, name
}

// A corrupt or unreadable backup stays untouched. On subsequent launches
// follow the same sequence to find the first usable recovery file.
func readRecovery[T any](base string) (T, string, error) {
	var zero T
	name := base + ".json"
	var firstErr error
	for i := 2; ; i++ {
		path, err := configFile(name)
		if err != nil {
			return zero, "", err
		}
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return zero, name, firstErr
		}
		if err == nil {
			var value T
			if err = json.Unmarshal(data, &value); err == nil {
				return value, name, nil
			}
		}
		if firstErr == nil {
			firstErr = err
		}
		// Only advance past an existing file, never loop on a directory I/O error.
		if _, statErr := os.Lstat(path); statErr != nil {
			return zero, "", err
		}
		name = fmt.Sprintf("%s-%d.json", base, i)
	}
}

func readSessionFile(name string) (savedSession, sessionLoadKind, error) {
	var s savedSession
	p, e := configFile(name)
	if e != nil {
		return s, sessionReadError, e
	}
	b, e := os.ReadFile(p)
	if e != nil {
		if os.IsNotExist(e) {
			return s, sessionMissing, nil
		}
		return s, sessionReadError, e
	}
	if e := json.Unmarshal(b, &s); e != nil {
		return savedSession{}, sessionDecodeError, e
	}
	return s, sessionOK, nil
}

func loadSession() savedSession {
	s, _, _ := loadSessionDetailed()
	return s
}

func (a *app) sessionOutputName() string {
	if a.sessionLoadKind.failed() {
		return a.sessionRecoveryName
	}
	return "session.json"
}
func (a *app) queueSession() {
	a.queueSessionWithPending(false)
}

func (a *app) flushSessionOnClose() {
	a.queueSessionWithPending(true)
	if a.sessionWrites != nil {
		close(a.sessionWrites)
		a.sessionWrites = nil
	}
}

func (a *app) queueSessionWithPending(allowPendingRestore bool) {
	if !a.persist || a.closed {
		return
	}
	if !a.sessionReady && !(allowPendingRestore && a.sessionLoaded) {
		return
	}
	select {
	case err := <-a.sessionResults:
		if err != nil {
			a.setBanner("保存会话失败，将自动重试："+err.Error(), "")
		} else if strings.HasPrefix(a.banner, "保存会话失败，将自动重试：") {
			a.setBanner("", "")
		}
	default:
	}
	prefs := a.preferences()
	if !a.sessionDirty {
		a.sessionDirty = a.sessionStateChanged(prefs)
	}
	if !allowPendingRestore && !a.sessionDirty {
		return
	}
	if a.sessionLoadKind.failed() && !a.sessionDirty && len(a.tabs) == 0 && len(a.recoveredDrafts) == 0 {
		return
	}
	found, foundFrom := a.sessionFound()
	snapshotPreferences := prefs
	s := savedSession{
		Preferences:         &snapshotPreferences,
		RepoAutoFetch:       a.repoAutoFetch,
		RepoColors:          a.repoColors,
		RepoGroupByColor:    a.repoGroupByColor,
		CommitColumns:       a.commitColVisibility,
		RepoCommitColumns:   a.repoCommitColVisibility,
		ThemeMode:           a.themeMode,
		LightTheme:          a.lightTheme,
		DarkTheme:           a.darkTheme,
		RingSkipNotice:      a.ringSkipNotice,
		Repos:               make([]savedRepo, 0, len(a.tabs)),
		RecoveredDrafts:     slices.Clone(a.recoveredDrafts),
		RepoOrder:           a.repoOrder,
		RepoChildOrder:      a.repoChildOrder,
		Found:               found,
		FoundFrom:           foundFrom,
		BoardSort:           string(a.board.sortMode),
		BoardDrawerWidth:    a.board.drawerWidth,
		SidebarWidth:        a.repoSplit,
		InspectorWidth:      a.inspectorWidth,
		ReviewFilePaneWidth: a.reviewFilePaneWidth,
	}
	for _, p := range a.recentProvenance {
		s.RecentProvenance = append(s.RecentProvenance, savedProvenance{Agent: p.Agent, Model: p.Model})
	}
	for _, t := range a.tabs {
		s.Repos = append(s.Repos, savedRepoForTab(t))
	}
	for _, r := range a.preservedRepos {
		if a.tabByPath(r.Path) == nil {
			s.Repos = append(s.Repos, r)
		}
	}
	s.Active = a.sessionActive()
	if a.sessionWrites == nil {
		name := a.sessionOutputName()
		if name == "" {
			return
		}
		p, err := configFile(name)
		if err != nil {
			a.setBanner("保存会话失败："+err.Error(), "")
			return
		}
		a.sessionWrites = make(chan savedSession, 1)
		a.sessionDone = make(chan struct{})
		a.sessionResults = make(chan error, 1)
		ch, done, results := a.sessionWrites, a.sessionDone, a.sessionResults
		go func() {
			defer close(done)
			writeSessionQueue(ch, results, func(s savedSession) error { return writeJSON(p, s) })
		}()
	}
	s.RepoAutoFetch = maps.Clone(s.RepoAutoFetch)
	s.RepoColors = maps.Clone(s.RepoColors)
	s.CommitColumns = maps.Clone(s.CommitColumns)
	s.RepoCommitColumns = cloneRepoCommitColumns(s.RepoCommitColumns)
	s.RepoOrder = slices.Clone(s.RepoOrder)
	s.RepoChildOrder = cloneRepoChildOrder(s.RepoChildOrder)
	s.Found = slices.Clone(s.Found)
	a.lastSession = &s
	a.sessionDirty = false
	select {
	case <-a.sessionWrites:
	default:
	}
	a.sessionWrites <- s
}

// UI controls can write directly to the model. Detect those edits in place,
// without constructing an owned snapshot for each frame.
func (a *app) sessionStateChanged(prefs appPreferences) bool {
	last := a.lastSession
	found, foundFrom := a.sessionFound()
	if last == nil || last.Preferences == nil || *last.Preferences != prefs ||
		last.ThemeMode != a.themeMode ||
		last.LightTheme != a.lightTheme ||
		last.DarkTheme != a.darkTheme ||
		last.Active != a.sessionActive() ||
		last.RingSkipNotice != a.ringSkipNotice || last.BoardSort != string(a.board.sortMode) ||
		last.BoardDrawerWidth != a.board.drawerWidth ||
		last.SidebarWidth != a.repoSplit ||
		last.InspectorWidth != a.inspectorWidth ||
		last.ReviewFilePaneWidth != a.reviewFilePaneWidth ||
		last.FoundFrom != foundFrom || !slices.Equal(last.Found, found) ||
		!slices.Equal(last.RepoOrder, a.repoOrder) ||
		!repoChildOrderEqual(last.RepoChildOrder, a.repoChildOrder) ||
		!maps.Equal(last.RepoAutoFetch, a.repoAutoFetch) || !maps.Equal(last.RepoColors, a.repoColors) ||
		!maps.Equal(last.CommitColumns, a.commitColVisibility) ||
		!repoCommitColumnsEqual(last.RepoCommitColumns, a.repoCommitColVisibility) ||
		last.RepoGroupByColor != a.repoGroupByColor ||
		!slices.Equal(last.RecoveredDrafts, a.recoveredDrafts) ||
		len(last.RecentProvenance) != len(a.recentProvenance) {
		return true
	}
	for i, p := range a.recentProvenance {
		if last.RecentProvenance[i] != (savedProvenance{Agent: p.Agent, Model: p.Model}) {
			return true
		}
	}
	i := 0
	for _, tab := range a.tabs {
		if i >= len(last.Repos) || !sameSavedRepo(tab, last.Repos[i]) {
			return true
		}
		i++
	}
	for _, repo := range a.preservedRepos {
		if a.tabByPath(repo.Path) == nil {
			if i >= len(last.Repos) || last.Repos[i] != repo {
				return true
			}
			i++
		}
	}
	return i != len(last.Repos)
}

func (a *app) sessionActive() string {
	if t := a.activeTab(); t != nil {
		return t.path
	}
	return a.preservedActive
}

func (a *app) sessionFound() ([]string, string) {
	if len(a.found) == 0 && a.foundFrom == "" {
		return a.preservedFound, a.preservedFoundFrom
	}
	return a.found, a.foundFrom
}

const (
	sessionWriteDebounce   = 250 * time.Millisecond
	sessionRetryMinBackoff = time.Second
	sessionRetryMaxBackoff = time.Minute
)

// Coalesce edits, retry failed writes with backoff, and flush the newest snapshot on shutdown.
func writeSessionQueue(ch <-chan savedSession, results chan error, write func(savedSession) error) {
	var pending *savedSession
	retryDelay := sessionRetryMinBackoff
	retrying := false
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	var tick <-chan time.Time
	save := func() bool {
		err := write(*pending)
		if err != nil {
			log.Printf("save session: %v", err)
		}
		select {
		case <-results:
		default:
		}
		select {
		case results <- err:
		default:
		}
		return err == nil
	}
	for {
		select {
		case s, ok := <-ch:
			if !ok {
				if pending != nil {
					save()
				}
				return
			}
			pending = &s
			if !retrying {
				timer.Reset(sessionWriteDebounce)
				tick = timer.C
			}
		case <-tick:
			if save() {
				pending, tick = nil, nil
				retrying = false
				retryDelay = sessionRetryMinBackoff
			} else {
				retrying = true
				timer.Reset(retryDelay)
				tick = timer.C
				retryDelay = min(retryDelay*2, sessionRetryMaxBackoff)
			}
		}
	}
}

func (a *app) applySharedSessionState(s savedSession) {
	a.ringSkipNotice = s.RingSkipNotice
	if len(a.recentProvenance) == 0 {
		for _, p := range s.RecentProvenance {
			if len(a.recentProvenance) >= 8 {
				break
			}
			a.recentProvenance = append(a.recentProvenance, provenance{Agent: p.Agent, Model: p.Model})
		}
	}
	if len(a.repoOrder) == 0 && len(s.RepoOrder) > 0 {
		a.repoOrder = slices.Clone(s.RepoOrder)
	}
	if len(a.repoChildOrder) == 0 && len(s.RepoChildOrder) > 0 {
		a.repoChildOrder = cloneRepoChildOrder(s.RepoChildOrder)
	}
	if a.board.sortMode == "" && s.BoardSort != "" {
		a.board.sortMode = parseBoardSortMode(s.BoardSort)
	}
	if a.board.drawerWidth == 0 && s.BoardDrawerWidth > 0 {
		a.setBoardDrawerWidth(s.BoardDrawerWidth)
	}
	if a.repoSplit <= 0 && s.SidebarWidth > 0 {
		a.repoSplit = s.SidebarWidth
	}
	if a.inspectorWidth <= 0 && s.InspectorWidth > 0 {
		a.inspectorWidth = s.InspectorWidth
	}
	if a.reviewFilePaneWidth <= 0 && s.ReviewFilePaneWidth > 0 {
		a.reviewFilePaneWidth = max(reviewMinFilePaneW, min(s.ReviewFilePaneWidth, reviewMaxFilePaneW))
	}
}

func (a *app) preserveSessionRepos(s savedSession) {
	a.preservedRepos = slices.Clone(s.Repos)
	for _, draft := range s.RecoveredDrafts {
		a.archiveWorktreeDraft(draft)
	}
	a.preservedActive = s.Active
	a.preservedFound = slices.Clone(s.Found)
	a.preservedFoundFrom = s.FoundFrom
	for _, r := range s.Repos {
		if isDockerRepoPath(r.Path) && r.DockerName != "" {
			if t, ok := parseDockerRepoKey(r.Path); ok {
				rememberDockerContainer(t.container, r.DockerName)
			}
		}
	}
}

func (a *app) consumePreservedRepo(path string) (savedRepo, bool) {
	for i, r := range a.preservedRepos {
		if r.Path == path || sameWorktreePath(r.Path, path) {
			a.preservedRepos = slices.Delete(a.preservedRepos, i, i+1)
			return r, true
		}
	}
	return savedRepo{}, false
}

func (a *app) archiveWorktreeDraft(draft savedRepo) {
	if strings.TrimSpace(draft.Draft) != "" && !slices.Contains(a.recoveredDrafts, draft) {
		a.draftRecoveryIndex = len(a.recoveredDrafts)
		a.recoveredDrafts = append(a.recoveredDrafts, draft)
	}
}

func (a *app) consumePreservedRepoForOpen(path string) (savedRepo, bool) {
	r, ok := a.consumePreservedRepo(path)
	if !ok || r.WorktreeAdminID == "" {
		return r, ok
	}
	_, curID := resolveLinkedWorktreeIdentity(path)
	if curID != r.WorktreeAdminID {
		a.archiveWorktreeDraft(r)
		return savedRepo{}, false
	}
	return r, true
}

func mergeSavedRepoIntoTab(tab *repoTab, saved savedRepo) {
	if tab == nil {
		return
	}
	if tab.commitMsg == "" && saved.Draft != "" {
		tab.commitMsg = saved.Draft
	}
	if !tab.commitAmend && saved.Amend {
		tab.commitAmend = true
	}
	if !tab.commitProvEdited && tab.commitProv == (provenance{}) && (saved.Provenance != (savedProvenance{}) || saved.ProvenanceEdited) {
		tab.commitProv = provenance{
			Agent:       saved.Provenance.Agent,
			Model:       saved.Provenance.Model,
			Attribution: saved.Provenance.Attribution,
		}
		tab.commitProvEdited = saved.ProvenanceEdited
	}
	if tab.worktreeParent == "" && saved.WorktreeParent != "" {
		tab.worktreeParent = saved.WorktreeParent
	}
	if tab.worktreeAdminID == "" && saved.WorktreeAdminID != "" {
		tab.worktreeAdminID = saved.WorktreeAdminID
	}
	if tab.pendingSession == nil && tab.inspecting == zeroHash && tab.restore == nil && (saved.Commit != "" || saved.File != "") {
		savedCopy := saved
		tab.pendingSession = &savedCopy
	}
}

func savedRepoForTab(t *repoTab) savedRepo {
	repo, hash := sessionRepoFields(t)
	if hash != zeroHash {
		repo.Commit = hashHex(hash)
	}
	return repo
}

func cloneRepoChildOrder(src map[string][]string) map[string][]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string][]string, len(src))
	for k, v := range src {
		dst[k] = slices.Clone(v)
	}
	return dst
}

func repoChildOrderEqual(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !slices.Equal(va, vb) {
			return false
		}
	}
	return true
}

func sameSavedRepo(t *repoTab, saved savedRepo) bool {
	live, hash := sessionRepoFields(t)
	if hash != zeroHash {
		var buf [40]byte
		hex.Encode(buf[:], hash[:])
		if saved.Commit != string(buf[:]) {
			return false
		}
		live.Commit = saved.Commit
	}
	return live == saved
}

func sessionRepoFields(t *repoTab) (savedRepo, [20]byte) {
	var f, commit string
	hash := t.inspecting
	if t.fileSel >= 0 && t.fileSel < len(t.compareFiles) {
		f = t.compareFiles[t.fileSel].path
	}
	if t.restore != nil {
		hash, f = t.restore.hash, t.restore.file
	}
	if t.pendingSession != nil {
		hash, commit, f = zeroHash, t.pendingSession.Commit, t.pendingSession.File
	}
	if hash == worktreeHash {
		hash = zeroHash
	}
	name := ""
	if isDockerRepoPath(t.path) {
		name = repoTitle(t.path)
	}
	return savedRepo{
		Path: t.path, Draft: t.commitMsg, Amend: t.commitAmend, Commit: commit, File: f, DockerName: name,
		WorktreeParent:   t.worktreeParent,
		WorktreeAdminID:  t.worktreeAdminID,
		Provenance:       savedProvenance{Agent: t.commitProv.Agent, Model: t.commitProv.Model, Attribution: t.commitProv.Attribution},
		ProvenanceEdited: t.commitProvEdited,
	}, hash
}

func (a *app) restoreSessionWithRepos(openRepos bool) {
	s, kind, err, name := sessionForStartup()
	a.sessionRecoveryName = name
	a.sessionLoadKind = kind
	a.sessionLoadErr = err
	if kind.failed() {
		if name == "" {
			a.setBanner(tr("无法读取会话及恢复文件，已暂停自动保存"), "")
		} else {
			a.setBanner(tr("原会话无法读取，已切换到恢复文件"), "")
		}
	}
	a.applySharedSessionState(s)
	a.preserveSessionRepos(s)
	a.sessionLoaded = true
	for _, t := range a.tabs {
		if saved, ok := a.consumePreservedRepoForOpen(t.path); ok {
			mergeSavedRepoIntoTab(t, saved)
		}
	}
	if !openRepos || a.restoreDisabled || len(a.tabs) != 0 {
		a.sessionReady = true
		return
	}
	var active *repoTab
	seen := make(map[string]bool, len(s.Repos))
	for _, saved := range s.Repos {
		if saved.Path == "" || seen[saved.Path] {
			continue
		}
		seen[saved.Path] = true
		a.nextID++
		tab := newTab(a.nextID, saved.Path)
		tab.restorePending = true
		mergeSavedRepoIntoTab(tab, saved)
		if saved.Path == s.Active {
			a.active, active = len(a.tabs), tab
		}
		a.tabs = append(a.tabs, tab)
	}
	if active == nil {
		active = a.activeTab()
	}
	if active != nil {
		active.usedAt = time.Now()
		a.showHome = false
	}
	checks := make([]repoRestoreCheck, 0, len(a.tabs))
	var activeCheck repoRestoreCheck
	for _, tab := range a.tabs {
		check := repoRestoreCheck{
			tab: tab, path: tab.path, parent: tab.worktreeParent, adminID: tab.worktreeAdminID,
		}
		if tab == active {
			activeCheck = check
		} else {
			checks = append(checks, check)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	done := make(chan struct{})
	a.restoreCancel = cancel
	a.restoreDone = done
	go func() {
		defer cancel()
		defer close(done)

		validate := func(check repoRestoreCheck) repoRestoreCheck {
			if isDockerRepoPath(check.path) {
				check.usable = true
				return check
			}
			root, err := repoRoot(ctx, check.path)
			// A timed-out check leaves the tab available for a later attempt.
			check.usable = ctx.Err() != nil || restoredRepoUsable(root, check.path, err)
			if err == nil && check.usable && check.adminID != "" {
				_, curID := resolveLinkedWorktreeIdentity(check.path)
				check.identityChanged = curID != check.adminID
			}
			if !check.usable && ctx.Err() == nil && check.parent != "" && !isGitWorkTree(check.path) {
				check.parentCheckedAt = time.Now()
				if linked, werr := listWorktrees(ctx, check.parent); werr == nil {
					_, stillRegistered := findWorktreeInList(linked, check.path)
					check.removedWorktree = !stillRegistered
					check.parentWorktrees = linked
				}
			}
			return check
		}
		if activeCheck.tab != nil {
			r := validate(activeCheck)
			a.post(func() { a.finishRestoredRepo(r) })
		}

		jobs := make(chan repoRestoreCheck, len(checks))
		for _, check := range checks {
			jobs <- check
		}
		close(jobs)
		results := make(chan repoRestoreCheck)
		var workers sync.WaitGroup
		for range min(3, len(jobs)) {
			workers.Go(func() {
				for tab := range jobs {
					results <- validate(tab)
				}
			})
		}
		go func() {
			workers.Wait()
			close(results)
		}()
		for r := range results {
			a.post(func() { a.finishRestoredRepo(r) })
		}

		missing := make(map[string]bool)
		for _, path := range s.Found {
			if ctx.Err() != nil {
				break
			}
			if !isGitWorkTree(path) {
				missing[path] = true
			}
		}
		a.post(func() {
			if a.closed {
				return
			}
			if a.foundFrom == "" {
				a.preservedFound = slices.DeleteFunc(a.preservedFound, func(path string) bool {
					return missing[path]
				})
				a.found, a.foundFrom = slices.Clone(a.preservedFound), a.preservedFoundFrom
			}
			a.sessionReady = true
		})
	}()
}

type repoRestoreCheck struct {
	tab             *repoTab
	path            string
	parent          string
	adminID         string
	usable          bool
	identityChanged bool
	removedWorktree bool
	parentWorktrees []repoWorktree
	parentCheckedAt time.Time
}

func (a *app) finishRestoredRepo(check repoRestoreCheck) {
	tab := check.tab
	if a.closed || tab.closed {
		return
	}
	a.consumePreservedRepo(tab.path)
	tab.restorePending = false
	if tab.path != check.path {
		if a.activeTab() == tab {
			a.reload(tab)
		}
		return
	}
	if check.identityChanged {
		a.archiveWorktreeDraft(savedRepoForTab(tab))
		tab.commitMsg, tab.commitAmend = "", false
		tab.commitProv, tab.commitProvEdited = provenance{}, false
		tab.pendingSession = nil
		tab.worktreeParent, tab.worktreeAdminDir, tab.worktreeAdminID = "", "", ""
	}
	if check.removedWorktree {
		accepted := a.applyParentWorktreeListAt(check.parent, check.parentWorktrees, check.parentCheckedAt)
		if tab.closed || tab.path != check.path {
			return
		}
		if accepted && !isGitWorkTree(check.path) {
			a.cleanupRemovedWorktreeState(check.parent, check.path, true)
			return
		}
		// A newer result or a reappeared path supersedes the failed startup check.
		check.usable = true
	}
	if !check.usable {
		// Keep the latest draft and location for reopening an offline directory.
		a.preservedRepos = append(a.preservedRepos, savedRepoForTab(tab))
		a.closeTab(a.tabIndex(tab.path))
		return
	}
	if a.activeTab() == tab {
		a.reload(tab)
	}
}
