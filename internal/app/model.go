package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// commit 只保留图谱和列表要画的字段。
type commit struct {
	prov      uint16
	hash      [20]byte
	parents   [][20]byte
	author    string
	when      int64
	subject   string
	nodeCol   int
	nodeColor int
	segs      []seg
	file      *fileChange // 文件历史中，这条提交当时的路径（含重命名前路径）。
	lines     int32       // 新增+删除行数，来自 --shortstat；-1 表示没有统计（合并提交、文件历史）。
}

func (c commit) whenText() string {
	if c.when == 0 {
		return ""
	}
	return time.Unix(c.when, 0).Local().Format("2006-01-02 15:04")
}

// repoWorktree 是 `git worktree list` 的一条。本轮只读：不创建、不删除、不 prune。
// locked / prunable 非空即成立，值是 git 给的可选 reason（没有时是下面两个占位）。
type repoWorktree struct {
	path     string
	branch   string
	head     [20]byte
	detached bool
	locked   string
	prunable string
	bare     bool
	adminDir string
	adminID  string
}

const (
	worktreeMarkLocked   = "locked"
	worktreeMarkPrunable = "prunable"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Selection is gone: a multiple selection is a *ui.Set[K] (ui.NewSet[K]()) given to the collection's .SelectMany, one row a *ui.Signal[K] given to .Select
// TODO(mygo 1.0): ui.Element is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// TODO(mygo 1.0): ui.OutlineState is gone: ui.Tree and ui.OutlineTable take the items, a key and their children; what is open is .Expanded(set), a *ui.Set of keys
// repoTab 是一个已导入的仓库。当前只保留读历史和画图谱需要的状态。
type repoTab struct {
	dockerProbing     bool
	dockerProbed      time.Time
	dockerReplacement string
	ring              ringUI
	commitProv        provenance
	commitRingOpen    bool
	commitProvEdited  bool
	provenance        provenanceTable
	restorePending    bool
	pendingSession    *savedRepo
	operation         string
	id                int
	path              string
	title             string
	generation        int
	loading           bool
	loaded            bool
	err               string
	unavailable       bool
	holdAuto          bool
	closed            bool
	checking          bool
	metaKey           string
	refWatch          *refWatch
	refsChecked       time.Time
	fsWatcher         *localRepoWatcher
	fsWatchDisabled   bool
	fsWatchInit       bool
	fsWatchGen        int
	fsWatchDirty      bool
	fsWatchGitMeta    bool
	usedAt            time.Time
	notice            string
	lastFetch         time.Time
	fetching          bool
	fetchGen          int
	fetchCancel       context.CancelFunc
	manualFetchBusy   bool
	manualFetchGen    int
	manualFetchCancel context.CancelFunc
	fetchFailCount    int
	nextAutoFetch     time.Time

	historyCancel          context.CancelFunc
	historyStarted         time.Time
	pager                  *historyPager
	pagerCancel            context.CancelFunc
	commitIndex            map[[20]byte]int
	historyBytes           int64
	historyBudget          int64
	historyStatsCancel     context.CancelFunc
	historyStatsCapability historyStatsCapability
	historyStats           map[[20]byte]int32
	nextRepoCheck          time.Time
	repoCheckDelay         time.Duration

	branch            string
	head              [20]byte
	refs              map[[20]byte][]refInfo
	ahead             int
	behind            int
	incoming          map[[20]byte]bool // 远端独有；行渲染只做查表。
	outgoing          map[[20]byte]bool // 本地独有；行渲染只做查表。
	upstream          string
	hasUpstream       bool
	worktrees         []repoWorktree // 挂在仓库行下面的子行，主工作树不在里面。
	worktreesChecked  time.Time
	worktreeParent    string
	worktreeAdminDir  string
	worktreeAdminID   string
	wtParentChecking  bool
	wtParentCheckedAt time.Time
	pullBusy          bool
	pushBusy          bool
	commitMsg         string
	commitAmend       bool
	amendGen          int
	commitBusy        bool
	commitErr         string
	commitPinned      bool
	commits           []commit
	graph             graph
	hasMore           bool
	authors           map[string]string

	list               commitListState
	commitTableMainW   float32
	commitTableColMask uint8
	selection          *ui.Set[[20]byte]
	selected           int

	inspecting        [20]byte
	inspectParent     int
	inspectSplit      float32
	diffOpen          bool
	diffMaximized     bool
	diffSidebarPinned bool
	diffFrom          [20]byte
	diffTo            [20]byte

	focusFileList           bool
	pendingReviewGen        int
	rightInspectorClickFile string
	rightInspectorClickRect ui.Rect
	suppressFileRowOpen     bool
	stageInFlightKey        string
	pendingStageOps         map[string]stageOpKind
	pendingStageRev         *ui.Signal[uint64]
	stagePointerDown        bool
	stagePressKey           string
	stageBlockDoubleClick   bool

	locate     string
	locateHash [20]byte
	locateErr  string
	locateGen  int

	query             historyQuery
	historyTips       []string
	branchFilter      string
	searchText        string
	searchKind        string
	searchInput       ui.Element
	searchSuggestOpen bool
	historyBack       *historyLocation
	fileBack          *historyLocation
	restore           *historyLocation
	restoreFile       string
	// searchQuery is the text of the search field, which its suggestions
	// follow as it is typed.
	searchQuery *ui.Signal[string]
	// commitMsgSig is the commit message box's text, which the card's
	// expansion follows as it is typed or set.
	commitMsgSig *ui.Signal[string]
	// detailsSig drives the inline commit details card, so opening and
	// closing it animates without remaking the card.
	detailsSig *ui.Signal[bool]
	// reviewRev moves as files are marked read, so the list and its
	// header count follow.
	reviewRev *ui.Signal[uint64]
	// focusSearch asks the next build of the search field to take the focus,
	// as a remade toolbar drops the focus a shortcut gave.
	focusSearch bool
	// anchorTop is the commit kept at the list's top across a reload when the
	// table is unmounted; anchorTopIdx is its fallback nearest-neighbor row.
	anchorTop    [20]byte
	anchorTopIdx int
	restoreDiff  *historyLocation

	worktree           bool
	worktreeCount      int
	worktreeRefreshGen int
	worktreeCache      *worktreeStatusCache
	worktreeFiles      []fileChange
	worktreeRow        commit
	stagedCountInput   []fileChange
	stagedCount        int

	comparison          *commitComparison
	compareFiles        []fileChange
	fileRows            fileRowsCache
	fileReviewCounts    fileReviewCounts
	compareLoading      bool
	compareErr          string
	compareGen          int
	compareCancel       context.CancelFunc
	fileList            fileListState
	fileListScroll      *ui.ScrollState
	fileListRevision    *ui.Signal[uint64]
	fileStatsRevision   *ui.Signal[uint64]
	fileSel             int
	fileFilter          string
	fileFilterText      *ui.Signal[string]
	fileFilterInput     ui.Element
	fileUnreadOnly      bool
	fileUnreadOnlySig   *ui.Signal[bool]
	fileUnreadSavedKey  string
	fileOutline         fileOutlineState
	fileTreeScroll      *ui.ScrollState
	fileOutlineSel      int
	fileTreeKey         string
	fileTreeFilter      string
	fileTreeUnread      bool
	fileTreeReviewRev   uint64
	fileTreeInput       *fileChange
	fileTreeCount       int
	fileTreeData        fileTree
	fileSplit           float32
	reviewed            map[string]fileReview            // 文件路径 -> 审阅状态，生命周期是 reviewCtx。
	reviewedByCtx       map[string]map[string]fileReview // 按来源隔离的会话内已读记录，切回原来源时恢复。
	reviewCtx           string                           // "worktree" 或 "from:to"，换对比时已读和笔记一起切换。
	reviewWorktreeHead  [20]byte
	reviewStampCheckGen uint64
	diffNotes           []diffNote
	noteEdit            *diffNote // 正在写的笔记，Text 是草稿；nil 表示输入条没开。
	diffSource          *fileDiffSource
	diff                *editor.DiffState
	simpleDiff          *simpleDiff
	imageDiff           *imageDiff
	imageViewMode       int
	imageFitActual      bool
	diffNote            string
	diffLoading         bool
	sourceMode          bool
	source              *sourceViewState

	nav              reviewNavState
	reader           reviewReaderState
	history          reviewHistoryState
	reviewSigs       reviewSignals
	conflictSessions map[string]*conflictResolveSession

	details        *commitDetails
	detailsOpen    bool
	detailsShown   bool // drawn while the card opens or closes, before it is gone.
	detailsLoading bool
	detailsErr     string
	detailsGen     int
	detailsCancel  context.CancelFunc
}

// fileReview 是一个文件的审阅状态：标记为已读，以及标记时内容的指纹。
// status 判定不了失效——M 还是 M，内容可能已经变了——所以要指纹。
type fileReview struct {
	pendingCheck  uint64
	previousStamp string
	viewed        bool
	stamp         string
}

// diffNote 是一条行级笔记，锚在某一行的某一行上。
type diffNote struct {
	Path string
	Side string // "old" 或 "new"
	Line int    // 行号，从 1 起
	Text string
	// Section 是这条笔记所属的一侧：未提交改动里同名文件两侧各有一条 diff。
	Section fileSide
}

// noteKey 是笔记挂在列表哪一行的身份，和 fileChange.rowKey 一致。
func (n diffNote) noteKey() string {
	return fileChange{path: n.Path, side: n.Section}.rowKey()
}

// noteLabel 是导出时写进 Markdown 标题的文件名。
func (n diffNote) noteLabel() string {
	if n.Section == sideStaged {
		return n.Path + "（" + fileSideTitle(sideStaged) + "）"
	}
	return n.Path
}

func newTab(id int, path string) *repoTab {
	return &repoTab{
		id:                id,
		path:              path,
		title:             repoTitle(path),
		selected:          -1,
		selection:         ui.NewSet[[20]byte](),
		fileSel:           -1,
		fileListRevision:  ui.NewSignal(uint64(0)),
		fileStatsRevision: ui.NewSignal(uint64(0)),
		reviewRev:         ui.NewSignal(uint64(0)),
		pendingStageRev:   ui.NewSignal(uint64(0)),
		fileOutline:       newFileOutlineState(),
		fileOutlineSel:    -1,
		authors:           map[string]string{},
		refs:              map[[20]byte][]refInfo{},
		searchKind:        "说明",
		nav:               newReviewNavState(path),
	}
}

func repoTitle(path string) string {
	if t, ok := parseDockerRepoKey(path); ok {
		return dockerNameOf(t.container)
	}
	return filepath.Base(path)
}

func homePath(path string) string {
	if t, ok := parseDockerRepoKey(path); ok {
		return dockerTargetLocation(t)
	}
	home, err := os.UserHomeDir()
	if err == nil {
		if path == home {
			return "~"
		}
		prefix := home + string(filepath.Separator)
		if strings.HasPrefix(path, prefix) {
			return "~" + path[len(home):]
		}
	}
	return path
}

func repoChoiceLabel(from, path string) string {
	if isDockerRepoPath(path) {
		return repoTitle(path)
	}
	if from == "" {
		return repoTitle(path)
	}
	rel, err := filepath.Rel(from, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return repoTitle(path)
	}
	if rel == "." {
		return filepath.Base(path)
	}
	return rel
}

func repoContains(parent, child string) bool {
	pt, parentDocker := parseDockerRepoKey(parent)
	ct, childDocker := parseDockerRepoKey(child)
	if parentDocker || childDocker {
		// 容器之间、本机与容器之间不推断包含关系：同一个路径可能完全是两个仓库。
		if !parentDocker || !childDocker {
			return false
		}
		if pt.context != ct.context || pt.endpoint != ct.endpoint || pt.container != ct.container {
			return false
		}
		return containerPathContains(pt.path, ct.path)
	}
	parent = filepath.Clean(parent)
	child = filepath.Clean(child)
	if parent == child {
		return false
	}
	return strings.HasPrefix(child, parent+string(filepath.Separator))
}

// containerPathContains 只在同一个容器内按 Linux 路径段比较。
func containerPathContains(parent, child string) bool {
	if parent == child {
		return false
	}
	return strings.HasPrefix(child, parent+"/")
}

func repoNestLevel(items []string, path string) int {
	n := 0
	for _, other := range items {
		if repoContains(other, path) {
			n++
		}
	}
	return n
}

// worktreeRowLabel 是工作树子行的主文案：分支名；没有分支就是分离头指针的短哈希。
// 工作区有改动用单独的文本标记，不拼在分支名里（分支名会被截断）。
func worktreeRowLabel(wt repoWorktree) string {
	label := wt.branch
	if label == "" || wt.detached {
		if wt.head == zeroHash {
			label = tr("尚无提交")
		} else {
			label = tr("分离头指针") + " " + shortHash(wt.head)
		}
	}
	return label
}

func repoListLabel(from string, items []string, path string) string {
	if isDockerRepoPath(path) {
		return dockerRepoDisplayLabel(path, items)
	}
	parent := ""
	for _, other := range items {
		if repoContains(other, path) && (parent == "" || len(other) > len(parent)) {
			parent = other
		}
	}
	if parent != "" {
		if pt, ok := parseDockerRepoKey(parent); ok {
			if ct, cok := parseDockerRepoKey(path); cok && containerPathContains(pt.path, ct.path) {
				return ct.path[len(pt.path)+1:]
			}
		} else {
			rel, err := filepath.Rel(parent, path)
			if err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				return rel
			}
		}
	}
	return repoChoiceLabel(from, path)
}

type repoGroup struct {
	root     string
	children []string
}

func buildRepoGroups(items []string) []repoGroup {
	if len(items) == 0 {
		return nil
	}
	var roots []string
	for _, p := range items {
		if repoNestLevel(items, p) == 0 {
			roots = append(roots, p)
		}
	}
	if len(roots) == 0 {
		roots = append(roots, items...)
	}
	groups := make([]repoGroup, len(roots))
	rootMap := make(map[string]int, len(roots))
	for i, r := range roots {
		groups[i] = repoGroup{root: r}
		rootMap[r] = i
	}
	for _, p := range items {
		if _, isRoot := rootMap[p]; isRoot {
			continue
		}
		assigned := false
		for i, r := range roots {
			if repoContains(r, p) {
				groups[i].children = append(groups[i].children, p)
				assigned = true
				break
			}
		}
		if !assigned {
			groups = append(groups, repoGroup{root: p})
		}
	}
	return groups
}

func immediateRepoParent(items []string, path string) string {
	parent := ""
	for _, other := range items {
		if repoContains(other, path) && (parent == "" || len(other) > len(parent)) {
			parent = other
		}
	}
	return parent
}

func (a *app) repoOrderSignature() string {
	if len(a.repoOrder) == 0 && len(a.repoChildOrder) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(strings.Join(a.repoOrder, "\x00"))
	if len(a.repoChildOrder) > 0 {
		parents := make([]string, 0, len(a.repoChildOrder))
		for p := range a.repoChildOrder {
			parents = append(parents, p)
		}
		sort.Strings(parents)
		for _, p := range parents {
			b.WriteByte(1)
			b.WriteString(p)
			b.WriteByte(2)
			b.WriteString(strings.Join(a.repoChildOrder[p], "\x00"))
		}
	}
	return b.String()
}

func (a *app) sortRepoSubtree(parent string, directChildren map[string][]string) []string {
	children := directChildren[parent]
	if len(children) == 0 {
		return nil
	}
	ordered := slices.Clone(children)
	if len(ordered) > 1 {
		if saved := a.repoChildOrder[parent]; len(saved) > 0 {
			orderMap := make(map[string]int, len(saved))
			for idx, path := range saved {
				orderMap[path] = idx
			}
			sort.SliceStable(ordered, func(i, j int) bool {
				idxI, okI := orderMap[ordered[i]]
				idxJ, okJ := orderMap[ordered[j]]
				if okI && okJ {
					return idxI < idxJ
				}
				if okI {
					return true
				}
				if okJ {
					return false
				}
				return i < j
			})
		}
	}
	out := make([]string, 0, len(ordered))
	for _, child := range ordered {
		out = append(out, child)
		out = append(out, a.sortRepoSubtree(child, directChildren)...)
	}
	return out
}

func (a *app) orderRepoItems(items []string) []string {
	if len(items) <= 1 {
		return items
	}
	groups := buildRepoGroups(items)
	if len(groups) > 1 && len(a.repoOrder) > 0 {
		orderMap := make(map[string]int, len(a.repoOrder))
		for idx, path := range a.repoOrder {
			orderMap[path] = idx
		}
		sort.SliceStable(groups, func(i, j int) bool {
			idxI, okI := orderMap[groups[i].root]
			idxJ, okJ := orderMap[groups[j].root]
			if okI && okJ {
				return idxI < idxJ
			}
			if okI {
				return true
			}
			if okJ {
				return false
			}
			return i < j
		})
	}
	directChildren := make(map[string][]string)
	for _, p := range items {
		if parent := immediateRepoParent(items, p); parent != "" {
			directChildren[parent] = append(directChildren[parent], p)
		}
	}
	res := make([]string, 0, len(items))
	for _, g := range groups {
		res = append(res, g.root)
		res = append(res, a.sortRepoSubtree(g.root, directChildren)...)
	}
	return res
}

func (a *app) reorderChildRepo(items []string, draggedPath, parent string, to int) {
	type siblingSpan struct {
		path       string
		start, end int
	}
	var siblings []siblingSpan
	for i := 0; i < len(items); {
		p := items[i]
		if immediateRepoParent(items, p) != parent {
			i++
			continue
		}
		end := i + 1
		for end < len(items) && repoContains(p, items[end]) {
			end++
		}
		siblings = append(siblings, siblingSpan{path: p, start: i, end: end})
		i = end
	}
	if len(siblings) <= 1 {
		return
	}
	fromIdx := -1
	for i, s := range siblings {
		if s.path == draggedPath {
			fromIdx = i
			break
		}
	}
	if fromIdx < 0 {
		return
	}
	toIdx := len(siblings)
	if to <= siblings[0].start {
		toIdx = 0
	} else if to < siblings[len(siblings)-1].end {
		for i, s := range siblings {
			if to >= s.start && to < s.end {
				mid := s.start + (s.end-s.start)/2
				if to <= mid {
					toIdx = i
				} else {
					toIdx = i + 1
				}
				break
			}
		}
	}
	if toIdx == fromIdx || toIdx == fromIdx+1 {
		return
	}
	moved := siblings[fromIdx]
	siblings = slices.Delete(siblings, fromIdx, fromIdx+1)
	if toIdx > fromIdx {
		toIdx--
	}
	siblings = slices.Insert(siblings, toIdx, moved)

	newOrder := make([]string, len(siblings))
	for i, s := range siblings {
		newOrder[i] = s.path
	}
	if a.repoChildOrder == nil {
		a.repoChildOrder = make(map[string][]string)
	}
	a.repoChildOrder[parent] = newOrder
	if a.repoOrderRev != nil {
		a.repoOrderRev.Set(a.repoOrderRev.Peek() + 1)
	}
	a.queueSession()
}

func (a *app) reorderRepos(items []string, rows []int, to int) {
	if len(rows) == 0 || rows[0] < 0 || rows[0] >= len(items) {
		return
	}
	draggedPath := items[rows[0]]
	if parent := immediateRepoParent(items, draggedPath); parent != "" {
		a.reorderChildRepo(items, draggedPath, parent, to)
		return
	}
	groups := buildRepoGroups(items)
	if len(groups) <= 1 {
		return
	}
	fromGroup := -1
	for i, g := range groups {
		if g.root == draggedPath {
			fromGroup = i
			break
		}
	}
	if fromGroup < 0 {
		return
	}

	groupStarts := make([]int, len(groups)+1)
	cur := 0
	for i, g := range groups {
		groupStarts[i] = cur
		cur += 1 + len(g.children)
	}
	groupStarts[len(groups)] = cur

	toGroup := len(groups)
	if to < cur {
		for i := 0; i < len(groups); i++ {
			start := groupStarts[i]
			end := groupStarts[i+1]
			if to >= start && to < end {
				mid := start + (end-start)/2
				if to <= mid {
					toGroup = i
				} else {
					toGroup = i + 1
				}
				break
			}
		}
	}

	if toGroup == fromGroup || toGroup == fromGroup+1 {
		return
	}

	g := groups[fromGroup]
	groups = slices.Delete(groups, fromGroup, fromGroup+1)
	if toGroup > fromGroup {
		toGroup--
	}
	groups = slices.Insert(groups, toGroup, g)

	newOrder := make([]string, len(groups))
	for i, grp := range groups {
		newOrder[i] = grp.root
	}
	a.repoOrder = newOrder
	if a.repoOrderRev != nil {
		a.repoOrderRev.Set(a.repoOrderRev.Peek() + 1)
	}
	a.queueSession()
}

// reorderGroupedRepos handles drag reordering while color grouping is active:
// nested child repos reorder within their direct parent, and top-level repos
// reorder only within their own color bucket (clamping cross-group drops to
// bucket boundaries) while preserving every other color's slots in repoOrder.
func (a *app) reorderGroupedRepos(items, visibleItems []string, rows []int, to int) {
	if len(rows) == 0 || rows[0] < 0 || rows[0] >= len(visibleItems) {
		return
	}
	draggedPath := visibleItems[rows[0]]
	if parent := immediateRepoParent(visibleItems, draggedPath); parent != "" {
		a.reorderChildRepo(visibleItems, draggedPath, parent, to)
		return
	}
	_, ownerOf, _ := a.sidebarWorktreeOwnership(items)
	visibleGroups := buildRepoGroups(visibleItems)
	if len(visibleGroups) <= 1 {
		return
	}
	type groupSpan struct {
		root       string
		color      int
		start, end int
	}
	spans := make([]groupSpan, len(visibleGroups))
	cur := 0
	for i, g := range visibleGroups {
		size := 1 + len(g.children)
		spans[i] = groupSpan{
			root:  g.root,
			color: a.repoGroupColorKey(g.root, ownerOf),
			start: cur,
			end:   cur + size,
		}
		cur += size
	}
	fromIdx := -1
	for i, sp := range spans {
		if sp.root == draggedPath {
			fromIdx = i
			break
		}
	}
	if fromIdx < 0 {
		return
	}
	color := spans[fromIdx].color
	var bucket []groupSpan
	bucketFrom := -1
	for _, sp := range spans {
		if sp.color == color {
			if sp.root == draggedPath {
				bucketFrom = len(bucket)
			}
			bucket = append(bucket, sp)
		}
	}
	if len(bucket) <= 1 {
		return
	}
	toBucket := len(bucket)
	if to <= bucket[0].start {
		toBucket = 0
	} else if to < bucket[len(bucket)-1].end {
		for i, sp := range bucket {
			if to >= sp.start && to < sp.end {
				mid := sp.start + (sp.end-sp.start)/2
				if to <= mid {
					toBucket = i
				} else {
					toBucket = i + 1
				}
				break
			}
		}
	}
	if toBucket == bucketFrom || toBucket == bucketFrom+1 {
		return
	}
	moved := bucket[bucketFrom]
	bucket = slices.Delete(bucket, bucketFrom, bucketFrom+1)
	if toBucket > bucketFrom {
		toBucket--
	}
	bucket = slices.Insert(bucket, toBucket, moved)

	allGroups := buildRepoGroups(items)
	fullOrder := make([]string, len(allGroups))
	for i, g := range allGroups {
		fullOrder[i] = g.root
	}
	inBucket := make(map[string]bool, len(bucket))
	for _, sp := range bucket {
		inBucket[sp.root] = true
	}
	next := 0
	for i, root := range fullOrder {
		if inBucket[root] && next < len(bucket) {
			fullOrder[i] = bucket[next].root
			next++
		}
	}
	a.repoOrder = fullOrder
	if a.repoOrderRev != nil {
		a.repoOrderRev.Set(a.repoOrderRev.Peek() + 1)
	}
	a.queueSession()
}

func (t *repoTab) intern(s string) string {
	if t.authors == nil {
		t.authors = map[string]string{}
	}
	if v, ok := t.authors[s]; ok {
		return v
	}
	s = strings.Clone(s)
	t.authors[s] = s
	return s
}

func (t *repoTab) rows() int { return len(t.commits) + t.worktreeOffset() }

func (t *repoTab) rowData(row int) *commit {
	off := t.worktreeOffset()
	if off == 1 && row == 0 {
		t.syncWorktreeCommit()
		return &t.worktreeRow
	}
	row -= off
	if row < 0 || row >= len(t.commits) {
		return nil
	}
	return &t.commits[row]
}

func (t *repoTab) indexOf(h [20]byte) int {
	if t.commitIndex != nil {
		if i, ok := t.commitIndex[h]; ok {
			return i
		}
		return -1
	}
	for i := range t.commits {
		if t.commits[i].hash == h {
			return i
		}
	}
	return -1
}

func (t *repoTab) remoteBusy() bool {
	return t != nil && (t.manualFetchBusy || t.pullBusy || t.pushBusy)
}

func (t *repoTab) anySyncBusy() bool {
	return t != nil && (t.pullBusy || t.pushBusy)
}

func (t *repoTab) cancel() {
	t.stopAutoFetch()
	t.stopManualFetch()
	t.stopHistory()
	t.generation++
	t.compareGen++
	t.locateGen++
	if t.compareCancel != nil {
		t.compareCancel()
		t.compareCancel = nil
	}
	t.detailsGen++
	if t.detailsCancel != nil {
		t.detailsCancel()
		t.detailsCancel = nil
	}
	if t.source != nil {
		t.source.cancel()
	}
}

func (t *repoTab) stopHistory() {
	if t.historyStatsCancel != nil {
		t.historyStatsCancel()
		t.historyStatsCancel = nil
	}
	if t.pagerCancel != nil {
		t.pagerCancel()
		t.pagerCancel = nil
	}
	if t.pager != nil {
		t.pager.close()
		t.pager = nil
	}
	if t.historyCancel != nil {
		t.historyCancel()
		t.historyCancel = nil
	}
}

var userConfigDir = os.UserConfigDir

const (
	appConfigName    = "Xylring"
	legacyConfigName = "GitClientPrototype"
)

func configFile(name string) (string, error) {
	dir, err := userConfigDir()
	if err != nil {
		return "", err
	}
	cur := filepath.Join(dir, appConfigName)
	if err := migrateConfigDir(filepath.Join(dir, legacyConfigName), cur); err != nil {
		return "", err
	}
	if err := os.MkdirAll(cur, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(cur, name), nil
}

func migrateConfigDir(legacy, cur string) error {
	legacyInfo, err := os.Stat(legacy)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !legacyInfo.IsDir() {
		return nil
	}
	curInfo, err := os.Stat(cur)
	if os.IsNotExist(err) {
		return os.Rename(legacy, cur)
	}
	if err != nil {
		return err
	}
	if !curInfo.IsDir() {
		return nil
	}
	return migrateMissingConfigEntries(legacy, cur)
}

func migrateMissingConfigEntries(srcDir, dstDir string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		src := filepath.Join(srcDir, entry.Name())
		dst := filepath.Join(dstDir, entry.Name())
		dstInfo, err := os.Stat(dst)
		if err == nil {
			if entry.IsDir() && dstInfo.IsDir() {
				if err := migrateMissingConfigEntries(src, dst); err != nil {
					return err
				}
			}
			continue
		}
		if !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	_ = os.Remove(srcDir)
	return nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".xylring-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func loadRecent() []string {
	path, err := configFile("recent.json")
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var paths []string
	if json.Unmarshal(b, &paths) != nil {
		return nil
	}
	return paths
}
