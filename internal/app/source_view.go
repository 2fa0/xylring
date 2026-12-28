package app

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type sourceSubMode int

const (
	sourceSubCode sourceSubMode = iota
	sourceSubBlame
	sourceSubHistory
)

const defaultSourceTreeWidth float32 = 260
const sourceHistoryPageSize = 100

type sourceViewState struct {
	rev      string // "" 表示工作区，否则为提交哈希或引用
	revLabel string

	files        []string
	filesLoaded  bool
	filesLoading bool
	filesErr     string
	filesGen     int
	filesCancel  context.CancelFunc

	filter      string
	filterSig   *ui.Signal[string]
	filterInput ui.Element
	focusFilter bool

	tree       fileTree
	treeKey    string
	treeFilter string
	treeFiles  []fileChange
	outline    fileOutlineState
	treeScroll *ui.ScrollState
	split      float32
	splitSig   *ui.Signal[float32]

	selectedPath string
	subMode      sourceSubMode

	codePath        string
	codeRev         string
	codeGen         int
	codeLoading     bool
	codeNote        string
	codeState       editor.State
	codeImage       *imageInfo
	imageFitActual  bool
	imageShowSource bool
	pendingLine     int

	blame     *blameTabState
	blamePath string
	blameRev  string

	histPath     string
	histRev      string
	histGen      int
	histLoading  bool
	histErr      string
	histCommits  []commit
	histSelected int
	histSelSig   *ui.Signal[string]
	histHasMore  bool
	histCancel   context.CancelFunc
	histScroll   *ui.ScrollState

	treeSig   *ui.Signal[uint64]
	detailSig *ui.Signal[uint64]
}

func newSourceViewState() *sourceViewState {
	return &sourceViewState{
		revLabel:     "工作区",
		filterSig:    ui.NewSignal(""),
		outline:      newFileOutlineState(),
		split:        defaultSourceTreeWidth,
		splitSig:     ui.NewSignal(defaultSourceTreeWidth),
		histSelected: -1,
		histSelSig:   ui.NewSignal(""),
		treeSig:      ui.NewSignal(uint64(0)),
		detailSig:    ui.NewSignal(uint64(0)),
	}
}

func (s *sourceViewState) bumpTree() {
	if s != nil && s.treeSig != nil {
		s.treeSig.Set(s.treeSig.Peek() + 1)
	}
}

func (s *sourceViewState) bumpDetail() {
	if s != nil && s.detailSig != nil {
		s.detailSig.Set(s.detailSig.Peek() + 1)
	}
}

func (s *sourceViewState) bumpAll() {
	s.bumpTree()
	s.bumpDetail()
}

func (s *sourceViewState) currentLine() int {
	if s == nil {
		return 0
	}
	switch s.subMode {
	case sourceSubBlame:
		if s.blame != nil {
			return s.blame.focusLine.Peek()
		}
	case sourceSubCode:
		if s.codeState.Buffer != nil {
			if pos := s.codeState.CursorPos(); pos.Line >= 0 {
				return pos.Line + 1
			}
		}
	}
	return 0
}

func (s *sourceViewState) selectedHistoryCommit() (commit, bool) {
	if s == nil || len(s.histCommits) == 0 {
		return commit{}, false
	}
	if s.histSelSig != nil {
		if want := s.histSelSig.Peek(); want != "" {
			for i, cm := range s.histCommits {
				if hashHex(cm.hash) == want {
					s.histSelected = i
					return cm, true
				}
			}
		}
	}
	if s.histSelected >= 0 && s.histSelected < len(s.histCommits) {
		return s.histCommits[s.histSelected], true
	}
	return commit{}, false
}

func (s *sourceViewState) cancel() {
	if s == nil {
		return
	}
	s.filesGen++
	if s.filesCancel != nil {
		s.filesCancel()
		s.filesCancel = nil
	}
	s.codeGen++
	s.histGen++
	if s.histCancel != nil {
		s.histCancel()
		s.histCancel = nil
	}
	if s.blame != nil {
		s.blame.gen++
	}
}

func (t *repoTab) ensureSourceView() *sourceViewState {
	if t.source == nil {
		t.source = newSourceViewState()
	}
	if t.source.splitSig == nil {
		w := t.source.split
		if w < 180 {
			w = defaultSourceTreeWidth
		}
		t.source.split = w
		t.source.splitSig = ui.NewSignal(w)
	}
	if t.source.histSelSig == nil {
		t.source.histSelSig = ui.NewSignal("")
	}
	if t.source.treeSig == nil {
		t.source.treeSig = ui.NewSignal(uint64(0))
	}
	if t.source.detailSig == nil {
		t.source.detailSig = ui.NewSignal(uint64(0))
	}
	return t.source
}

// listSourceTreeFiles 列出工作区（rev == ""）或指定提交快照下的所有受跟踪文件路径。
func listSourceTreeFiles(ctx context.Context, dir, rev string) ([]string, error) {
	rev = strings.TrimSpace(rev)
	if rev == "" {
		return listRepoFiles(ctx, dir)
	}
	out, err := runGitLimit(ctx, dir, 8<<20, "ls-tree", "-r", "--name-only", "-z", rev)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) > 0 {
			files = append(files, string(rec))
		}
	}
	slices.Sort(files)
	return files, nil
}

func isMissingInRevError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "does not exist in") ||
		strings.Contains(msg, "exists on disk, but not in") ||
		strings.Contains(msg, "Not a valid object name")
}

func (s *sourceViewState) setFilter(filter string) {
	if s == nil || s.filter == filter {
		return
	}
	s.filter = filter
	if s.filterSig != nil && s.filterSig.Peek() != filter {
		s.filterSig.Set(filter)
	}
	s.bumpTree()
}

func (s *sourceViewState) prepareTree() fileTree {
	if s.outline.Open == nil {
		s.outline = newFileOutlineState()
	}
	filter := strings.ToLower(strings.TrimSpace(s.filter))
	key := fmt.Sprintf("%d\x00%s\x00%s", s.filesGen, s.rev, filter)
	if s.treeKey == key && s.treeFilter == filter && len(s.treeFiles) == len(s.files) {
		return s.tree
	}
	s.treeKey = key
	s.treeFilter = filter
	s.treeFiles = make([]fileChange, len(s.files))
	indices := make([]int, 0, len(s.files))
	for i, p := range s.files {
		s.treeFiles[i] = fileChange{path: p}
		if filter == "" || strings.Contains(strings.ToLower(p), filter) {
			indices = append(indices, i)
		}
	}
	prevOpen := s.outline.Open
	s.tree = buildFilteredFileTree(s.treeFiles, indices, true)
	if filter != "" {
		// 过滤词非空时自动展开所有命中的目录，方便直接点选。
		keys := make([]string, 0, len(s.tree.kids))
		for k, n := range s.tree.nodes {
			if n.dir {
				keys = append(keys, k)
			}
		}
		s.outline = newFileOutlineState(keys...)
	} else if prevOpen != nil && prevOpen.PeekLen() > 0 {
		s.outline = fileOutlineState{Open: prevOpen, selected: s.outline.selected}
	} else {
		// 初次载入默认展开顶层目录（如果数量不多），避免整棵树全收起。
		var openKeys []string
		if len(s.tree.roots) <= 12 {
			for _, rk := range s.tree.roots {
				if n, ok := s.tree.nodes[rk]; ok && n.dir {
					openKeys = append(openKeys, rk)
				}
			}
		}
		s.outline = newFileOutlineState(openKeys...)
	}
	s.outline.tree = s.tree
	if s.selectedPath != "" {
		s.outline.selected.Set(slashPath(s.selectedPath))
	}
	return s.tree
}

func (s *sourceViewState) expandAll() {
	tree := s.prepareTree()
	for k, n := range tree.nodes {
		if n.dir {
			s.outline.Open.Add(k)
		}
	}
	s.bumpTree()
}

func (s *sourceViewState) collapseAll() {
	if s.outline.Open != nil {
		s.outline.Open.Clear()
	}
	s.bumpTree()
}

func (s *sourceViewState) revealPathInTree(filePath string) {
	if filePath == "" {
		return
	}
	tree := s.prepareTree()
	want := slashPath(filePath)
	// 展开包含该文件的所有祖先目录节点。
	for k, n := range tree.nodes {
		if n.dir && strings.HasPrefix(want, k) {
			s.outline.Open.Add(k)
		}
	}
	s.outline.selected.Set(want)
}

func (a *app) enterSourceMode(t *repoTab) {
	if t == nil || t.unavailable {
		return
	}
	t.contentTab = 0
	t.sourceMode = true
	sv := t.ensureSourceView()
	if !sv.filesLoaded && !sv.filesLoading {
		a.loadSourceFiles(t)
	}
	if sv.selectedPath != "" {
		a.reloadSourceSelection(t, sv.currentLine(), false)
	}
	a.updateWindowPage()
}

func (a *app) leaveSourceMode(t *repoTab) {
	if t == nil {
		return
	}
	t.sourceMode = false
	a.updateWindowPage()
}

func (a *app) toggleSourceMode(t *repoTab) {
	if t == nil || t.unavailable {
		return
	}
	if t.sourceMode && t.contentTab == 0 {
		a.leaveSourceMode(t)
		return
	}
	a.enterSourceMode(t)
}

func (a *app) setSourceRev(t *repoTab, rev, label string) {
	if t == nil {
		return
	}
	sv := t.ensureSourceView()
	rev = strings.TrimSpace(rev)
	if label == "" {
		if rev == "" {
			label = "工作区"
		} else if len(rev) > 8 {
			label = rev[:8]
		} else {
			label = rev
		}
	}
	if sv.rev == rev && sv.revLabel == label && sv.filesLoaded {
		return
	}
	carryLine := sv.currentLine()
	sv.rev = rev
	sv.revLabel = label
	sv.filesLoaded = false
	sv.codePath, sv.codeRev = "", ""
	sv.blamePath, sv.blameRev = "", ""
	sv.histPath, sv.histRev = "", ""
	a.loadSourceFiles(t)
	if sv.selectedPath != "" {
		a.reloadSourceSelection(t, carryLine, true)
	}
	a.updateWindowPage()
}

// refreshSourceView 在仓库刷新、切分支或新提交后同步失效并刷新源码视图。
func (a *app) refreshSourceView(t *repoTab) {
	if t == nil {
		return
	}
	// Reload worktree blame tabs that may now be stale after branch switch/commit/refresh.
	for _, ft := range t.fileTabs {
		if ft != nil && !ft.closed && ft.blameView && ft.blame != nil && ft.blame.target == "" {
			a.reloadBlameTab(t, ft)
		}
	}
	if t.source == nil {
		return
	}
	sv := t.source
	carryLine := sv.currentLine()
	sv.filesLoaded = false
	sv.codePath, sv.codeRev = "", ""
	sv.blamePath, sv.blameRev = "", ""
	sv.histPath, sv.histRev = "", ""
	if t.sourceMode {
		a.loadSourceFiles(t)
		if sv.selectedPath != "" {
			a.reloadSourceSelection(t, carryLine, true)
		}
	}
}

func worktreeChangeSetsDifferInPaths(prev, next []fileChange) bool {
	if len(prev) != len(next) {
		return true
	}
	prevMap := make(map[string]fileChange, len(prev))
	for _, f := range prev {
		prevMap[f.path] = f
	}
	for _, f := range next {
		old, ok := prevMap[f.path]
		if !ok || old.status != f.status || old.indexStatus != f.indexStatus || old.workStatus != f.workStatus || old.oldPath != f.oldPath {
			return true
		}
	}
	return false
}

// onSourceWorktreeChanged 在工作区改动集合变化时失效缓存，并在对应视图可见时立即刷新。
func (a *app) onSourceWorktreeChanged(t *repoTab, prev, next []fileChange) {
	if t == nil {
		return
	}
	touched := make(map[string]bool, len(prev)+len(next))
	for _, f := range prev {
		touched[f.path] = true
		if f.oldPath != "" {
			touched[f.oldPath] = true
		}
	}
	for _, f := range next {
		touched[f.path] = true
		if f.oldPath != "" {
			touched[f.oldPath] = true
		}
	}
	// Worktree blame tabs also track working copy state even outside source mode.
	for _, ft := range t.fileTabs {
		if ft != nil && !ft.closed && ft.blameView && ft.blame != nil && ft.blame.target == "" && touched[ft.blame.filePath] {
			a.reloadBlameTab(t, ft)
		}
	}
	if t.source == nil || t.source.rev != "" {
		return
	}
	sv := t.source
	pathsChanged := worktreeChangeSetsDifferInPaths(prev, next)
	if pathsChanged {
		sv.filesLoaded = false
	}
	// Always invalidate cached code/blame entries for touched files even when hidden
	// or browsing history, so returning never shows stale contents.
	if sv.codePath != "" && touched[sv.codePath] {
		sv.codePath, sv.codeRev = "", ""
	}
	if sv.blamePath != "" && touched[sv.blamePath] {
		sv.blamePath, sv.blameRev = "", ""
	}
	sv.bumpTree()
	if !t.sourceMode {
		return
	}
	if pathsChanged {
		a.loadSourceFiles(t)
	}
	if sv.selectedPath == "" || !touched[sv.selectedPath] {
		return
	}
	switch sv.subMode {
	case sourceSubCode, sourceSubBlame:
		a.reloadSourceSelection(t, sv.currentLine(), true)
	}
}

func (a *app) loadSourceFiles(t *repoTab) {
	if t == nil {
		return
	}
	sv := t.ensureSourceView()
	if sv.filesCancel != nil {
		sv.filesCancel()
		sv.filesCancel = nil
	}
	sv.filesGen++
	gen := sv.filesGen
	repo := t.path
	rev := sv.rev
	sv.filesLoading = true
	sv.filesErr = ""
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	sv.filesCancel = cancel
	sv.bumpTree()
	go func() {
		defer cancel()
		files, err := listSourceTreeFiles(ctx, repo, rev)
		a.post(func() {
			if t.closed || sv.filesGen != gen {
				return
			}
			sv.filesCancel = nil
			sv.filesLoading = false
			if err != nil {
				sv.filesErr = err.Error()
				sv.files = nil
				sv.bumpTree()
				return
			}
			sv.filesLoaded = true
			sv.files = files
			sv.treeKey = ""
			if sv.selectedPath != "" {
				sv.revealPathInTree(sv.selectedPath)
			}
			sv.bumpTree()
		})
	}()
}

func (a *app) selectSourceFile(t *repoTab, filePath string, line int) {
	if t == nil || filePath == "" {
		return
	}
	sv := t.ensureSourceView()
	sv.selectedPath = filePath
	sv.revealPathInTree(filePath)
	a.reloadSourceSelection(t, line, false)
	sv.bumpAll()
}

func (a *app) selectSourceFileWithMode(t *repoTab, filePath string, mode sourceSubMode) {
	if t == nil || filePath == "" {
		return
	}
	sv := t.ensureSourceView()
	if sv.selectedPath == filePath {
		a.setSourceSubMode(t, mode)
		return
	}
	sv.subMode = mode
	a.selectSourceFile(t, filePath, 0)
}

// jumpToSourceFile 供快速打开（⌘P）与仓库搜索（⌘⇧F）在源码视图下直接定位文件与行号。
func (a *app) jumpToSourceFile(t *repoTab, filePath string, line int, requireWorktree bool) {
	if t == nil || filePath == "" {
		return
	}
	sv := t.ensureSourceView()
	if line > 0 && sv.subMode == sourceSubHistory {
		sv.subMode = sourceSubCode
	}
	if requireWorktree && sv.rev != "" {
		sv.selectedPath = filePath
		sv.rev = ""
		sv.revLabel = "工作区"
		sv.filesLoaded = false
		sv.codePath, sv.codeRev = "", ""
		sv.blamePath, sv.blameRev = "", ""
		sv.histPath, sv.histRev = "", ""
		a.loadSourceFiles(t)
		a.reloadSourceSelection(t, line, true)
		sv.bumpAll()
		a.updateWindowPage()
		return
	}
	a.selectSourceFile(t, filePath, line)
}

func (a *app) setSourceSubMode(t *repoTab, mode sourceSubMode) {
	if t == nil {
		return
	}
	sv := t.ensureSourceView()
	if sv.subMode == mode {
		return
	}
	// 在源码与行追溯之间切换时尽量继承当前聚焦行号。
	carryLine := sv.currentLine()
	sv.subMode = mode
	if sv.selectedPath != "" {
		a.reloadSourceSelection(t, carryLine, false)
	}
	sv.bumpDetail()
}

func (a *app) reloadSourceSelection(t *repoTab, line int, force bool) {
	sv := t.ensureSourceView()
	if sv.selectedPath == "" {
		return
	}
	switch sv.subMode {
	case sourceSubCode:
		a.loadSourceCode(t, sv.selectedPath, line, force)
	case sourceSubBlame:
		a.loadSourceBlame(t, sv.selectedPath, line, force)
	case sourceSubHistory:
		a.loadSourceHistory(t, sv.selectedPath, false, force)
	}
}

func (a *app) loadSourceCode(t *repoTab, filePath string, line int, force bool) {
	sv := t.ensureSourceView()
	if !force && sv.codePath == filePath && sv.codeRev == sv.rev && !sv.codeLoading && (sv.codeState.Buffer != nil || sv.codeImage != nil || sv.codeNote != "") {
		if line > 0 && sv.codeState.Buffer != nil {
			if sv.codeImage != nil && !sv.imageShowSource {
				sv.imageShowSource = true
				sv.bumpDetail()
			}
			target := line - 1
			sv.codeState.GoTo(editor.Pos{Line: target})
			sv.codeState.ScrollTo(target)
		}
		return
	}
	sameFile := sv.codePath == filePath
	sv.codeGen++
	gen := sv.codeGen
	sv.codePath = filePath
	sv.codeRev = sv.rev
	sv.codeLoading = true
	sv.codeNote = ""
	sv.codeState = editor.State{}
	sv.codeImage = nil
	if !sameFile {
		sv.imageShowSource = false
	}
	sv.pendingLine = line
	repo := t.path
	rev := sv.rev
	revLabel := sv.revLabel
	sv.bumpDetail()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var content []byte
		var note string
		var err error
		if rev == "" {
			content, note, err = readWorktreeFile(ctx, repo, filePath)
		} else {
			content, note, err = readBlob(ctx, repo, rev, filePath)
		}
		if err != nil {
			if rev != "" && isMissingInRevError(err) {
				note = "该版本中不存在此文件"
			} else {
				note = err.Error()
			}
		} else if rev != "" && note == "" && content == nil {
			// readBlob 在目标版本缺少该文件时返回 nil, "", nil。
			note = "该版本中不存在此文件"
		}
		var imgInfo *imageInfo
		var state editor.State
		if err == nil && note == "" {
			switch {
			case isSVGFile(filePath):
				// SVG 同时准备图像预览和 XML 源码缓冲，方便切换查看与按行定位。
				buf := editor.NewBuffer(string(content))
				buf.SetLanguage(editor.LanguageFor(filePath))
				state = editor.State{
					Buffer:   buf,
					ReadOnly: true,
					Label:    filePath + " (" + revLabel + ")",
				}
				if len(content) > 0 {
					if decoded, decErr := decodeImageInfo(content, filePath); decErr == nil {
						imgInfo = decoded
					}
				}
			case isImageFile(filePath):
				if len(content) == 0 {
					note = "图片文件为空"
				} else {
					imgInfo, err = decodeImageInfo(content, filePath)
					if err != nil {
						note = fmt.Sprintf("图片解码失败：%v", err)
					}
				}
			default:
				buf := editor.NewBuffer(string(content))
				buf.SetLanguage(editor.LanguageFor(filePath))
				state = editor.State{
					Buffer:   buf,
					ReadOnly: true,
					Label:    filePath + " (" + revLabel + ")",
				}
			}
		}
		a.post(func() {
			if t.closed || sv.codeGen != gen {
				return
			}
			sv.codeLoading = false
			sv.codeState = state
			sv.codeImage = imgInfo
			sv.codeNote = note
			if sv.pendingLine > 0 && sv.codeState.Buffer != nil {
				if sv.codeImage != nil {
					sv.imageShowSource = true
				}
				target := sv.pendingLine - 1
				sv.pendingLine = 0
				sv.codeState.GoTo(editor.Pos{Line: target})
				sv.codeState.ScrollTo(target)
			}
			sv.bumpDetail()
		})
	}()
}

func (a *app) loadSourceBlame(t *repoTab, filePath string, line int, force bool) {
	sv := t.ensureSourceView()
	if isBinaryImageFile(filePath) {
		if sv.blame != nil {
			sv.blame.gen++
			sv.blame = nil
		}
		sv.blamePath = filePath
		sv.blameRev = sv.rev
		sv.bumpDetail()
		return
	}
	if !force && sv.blame != nil && sv.blamePath == filePath && sv.blameRev == sv.rev {
		if line > 0 {
			sv.blame.scrollToLine(line)
		}
		return
	}
	ignoreWS := false
	follow := true
	if sv.blame != nil {
		ignoreWS = sv.blame.ignoreWhitespace.Peek()
		follow = sv.blame.followRenames.Peek()
	}
	p := newBlameTabState(t.path, sv.rev, filePath, line)
	p.ignoreWhitespace.Set(ignoreWS)
	p.followRenames.Set(follow)
	sv.blame = p
	sv.blamePath = filePath
	sv.blameRev = sv.rev
	a.reloadBlameState(t, p, func() bool { return sv.blame != p })
	sv.bumpDetail()
}

func (a *app) loadSourceHistory(t *repoTab, filePath string, more, force bool) {
	sv := t.ensureSourceView()
	if !more && !force && sv.histPath == filePath && sv.histRev == sv.rev && !sv.histLoading && len(sv.histCommits) > 0 {
		return
	}
	if sv.histCancel != nil {
		sv.histCancel()
		sv.histCancel = nil
	}
	sv.histGen++
	gen := sv.histGen
	skip := 0
	if more && sv.histPath == filePath && sv.histRev == sv.rev {
		skip = len(sv.histCommits)
	} else {
		sv.histCommits = nil
		sv.histSelected = -1
		if sv.histSelSig != nil {
			sv.histSelSig.Set("")
		}
		sv.histHasMore = false
	}
	sv.histPath = filePath
	sv.histRev = sv.rev
	sv.histLoading = true
	sv.histErr = ""
	repo := t.path
	rev := sv.rev
	headHash := t.head
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	sv.histCancel = cancel
	sv.bumpDetail()

	go func() {
		defer cancel()
		at := headHash
		if rev != "" {
			resolved, err := resolveCommit(ctx, repo, rev)
			if err != nil || resolved == zeroHash {
				errMsg := "无法解析指定版本"
				if err != nil {
					errMsg = err.Error()
				}
				a.post(func() {
					if t.closed || sv.histGen != gen {
						return
					}
					sv.histCancel = nil
					sv.histLoading = false
					sv.histHasMore = false
					sv.histErr = errMsg
					sv.bumpDetail()
				})
				return
			}
			at = resolved
		}
		if at == zeroHash {
			a.post(func() {
				if t.closed || sv.histGen != gen {
					return
				}
				sv.histCancel = nil
				sv.histLoading = false
				sv.histHasMore = false
				sv.bumpDetail()
			})
			return
		}
		q := historyQuery{filePath: filePath, fileAt: at, provs: &t.provenance}
		var page []commit
		err := streamFileHistory(ctx, repo, q, skip, sourceHistoryPageSize+1, func(c commit) error {
			page = append(page, c)
			return nil
		})
		a.post(func() {
			if t.closed || sv.histGen != gen {
				return
			}
			sv.histCancel = nil
			sv.histLoading = false
			if err != nil {
				sv.histErr = err.Error()
				sv.bumpDetail()
				return
			}
			hasMore := len(page) > sourceHistoryPageSize
			if hasMore {
				page = page[:sourceHistoryPageSize]
			}
			sv.histHasMore = hasMore
			sv.histCommits = append(sv.histCommits, page...)
			if sv.histSelected < 0 && len(sv.histCommits) > 0 {
				sv.histSelected = 0
				if sv.histSelSig != nil {
					sv.histSelSig.Set(hashHex(sv.histCommits[0].hash))
				}
			}
			sv.bumpDetail()
		})
	}()
}

// openSourceHistoryCommitDiff 打开指定提交里该文件的只读 Diff 标签页。
func (a *app) openSourceHistoryCommitDiff(t *repoTab, c commit) {
	if t == nil || c.hash == zeroHash {
		return
	}
	sv := t.ensureSourceView()
	fc := fileChange{status: "M", path: sv.selectedPath}
	if c.file != nil {
		fc = *c.file
	}
	var from [20]byte
	if len(c.parents) > 0 {
		from = c.parents[0]
	}
	to := c.hash
	for i, tab := range t.fileTabs {
		if !tab.fullFile && !tab.blameView && !tab.worktree && tab.file == fc && tab.from == from && tab.to == to {
			t.contentTab = i + 1
			t.revealFileTab = true
			a.updateWindowPage()
			return
		}
	}
	t.nextFileTabID++
	newTab := &fileDiffTab{
		id:               t.nextFileTabID,
		file:             fc,
		from:             from,
		to:               to,
		openedAt:         time.Now(),
		ignoreWhitespace: a.diffIgnoreWhitespace,
		note:             "正在读取改动…",
	}
	t.fileTabs = append(t.fileTabs, newTab)
	t.contentTab = len(t.fileTabs)
	t.revealFileTab = true
	a.updateWindowPage()

	repo := t.path
	fromRev, toRev := "", hashHex(to)
	if from != zeroHash {
		fromRev = hashHex(from)
	}
	ignoreWS := newTab.ignoreWhitespace
	if ignoreWS && isDockerRepoPath(repo) && !a.gitReady() {
		ignoreWS = false
	}
	newTab.loadGen++
	gen := newTab.loadGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		src, err := readFileDiffSource(ctx, repo, fromRev, toRev, fc, false)
		var prepared diffPayload
		if err == nil {
			prepared, err = src.prepareData(ctx, fc.path, ignoreWS && fc.status != "A" && fc.status != "D")
		}
		a.post(func() {
			if t.closed || newTab.closed || newTab.loadGen != gen {
				return
			}
			newTab.source = src
			if err != nil {
				newTab.note = err.Error()
				newTab.contentVer++
				a.updateWindowPage()
				return
			}
			newTab.diff, newTab.simple, newTab.imageDiff, newTab.note = prepared.materialize()
			newTab.contentVer++
			a.updateWindowPage()
		})
	}()
}

// jumpSourceHistoryToBlame 将源码视图版本锚点切到指定提交并打开行追溯。
func (a *app) jumpSourceHistoryToBlame(t *repoTab, c commit) {
	if t == nil || c.hash == zeroHash {
		return
	}
	sv := t.ensureSourceView()
	targetPath := sv.selectedPath
	if c.file != nil && c.file.path != "" {
		targetPath = c.file.path
	}
	rev := hashHex(c.hash)
	label := shortHash(c.hash)
	sameRev := sv.rev == rev && sv.revLabel == label && sv.filesLoaded
	sv.subMode = sourceSubBlame
	sv.selectedPath = targetPath
	if sameRev {
		a.reloadSourceSelection(t, sv.currentLine(), false)
		sv.bumpDetail()
		a.updateWindowPage()
		return
	}
	a.setSourceRev(t, rev, label)
}

// locateSourceHistoryCommit 切回提交图谱并定位高亮指定提交。
func (a *app) locateSourceHistoryCommit(t *repoTab, c commit) {
	if t == nil || c.hash == zeroHash {
		return
	}
	t.sourceMode = false
	t.contentTab = 0
	a.locateCommitInGraph(t, c.hash)
	a.updateWindowPage()
}

func (a *app) handleSourceFind(t *repoTab) {
	if t == nil {
		return
	}
	sv := t.ensureSourceView()
	switch {
	case sv.selectedPath != "" && sv.subMode == sourceSubCode && sv.codeState.Buffer != nil:
		if sv.codeImage != nil && !sv.imageShowSource {
			sv.imageShowSource = true
			sv.bumpDetail()
		}
		sv.codeState.Run(editor.Find)
	case sv.selectedPath != "" && sv.subMode == sourceSubBlame && sv.blame != nil:
		a.openBlameFind(sv.blame)
	default:
		sv.focusFilter = true
		sv.filterInput.Focus()
		sv.bumpTree()
	}
}

func (a *app) handleSourceEscape(t *repoTab) {
	if t == nil {
		return
	}
	sv := t.ensureSourceView()
	if sv.subMode == sourceSubCode && sv.codeState.Buffer != nil {
		sel := sv.codeState.Selection()
		if sel.Anchor != sel.Head {
			sv.codeState.Select(sel.Head, sel.Head)
		}
		if sv.codeState.Run(editor.Cancel) {
			return
		}
	}
	if sv.subMode == sourceSubBlame && sv.blame != nil && sv.blame.findOpen.Peek() {
		a.closeBlameFind(sv.blame)
		return
	}
	if sv.filter != "" {
		sv.setFilter("")
		return
	}
	a.leaveSourceMode(t)
}
