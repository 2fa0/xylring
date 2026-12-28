package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type historyQuery struct {
	provs      *provenanceTable
	deferStats bool
	term, kind string
	ref        string // 空值为全部引用，HEAD 为当前分支，其余为完整 ref。
	hideRemote bool
	filePath   string
	fileAt     [20]byte
	extraTip   [20]byte // 从任意快照的文件历史回到图谱时，保留该提交的可达历史。
}

// filtered 表示这条查询只返回匹配的提交：父提交大多落在结果集外面。
func (q historyQuery) filtered() bool { return q.term != "" || q.filePath != "" }

type historyLocation struct {
	query       historyQuery
	hash        [20]byte
	top         [20]byte
	topIdx      int
	scrolled    bool
	file        string
	source      *fileDiffSource
	diff        *editor.DiffState
	simpleDiff  *simpleDiff
	imageDiff   *imageDiff
	note        string
	from, to    [20]byte
	comparison  *commitComparison
	details     *commitDetails
	detailsOpen bool
	worktree    bool
	loaded      int
}

func (t *repoTab) location() *historyLocation {
	l := &historyLocation{query: t.query, hash: t.inspecting, topIdx: -1}
	l.loaded = len(t.commits)
	l.diff, l.note, l.from, l.to = t.diff, t.diffNote, t.diffFrom, t.diffTo
	l.simpleDiff, l.imageDiff, l.source = t.simpleDiff, t.imageDiff, t.diffSource
	l.comparison = t.comparison
	l.details, l.detailsOpen = t.details, t.detailsOpen
	l.worktree = t.worktree
	if t.list.scroll != nil && t.list.scroll.Y() > 0.5 {
		l.scrolled = true
	}
	if first, _ := t.list.Visible(); first >= 0 {
		l.topIdx = first
		if item := t.rowData(first); item != nil && item.hash != worktreeHash {
			l.top = item.hash
		}
	}
	if t.fileSel >= 0 && t.fileSel < len(t.compareFiles) {
		// 行的身份而不是路径：未提交改动的同名文件两侧是两条不同的 diff。
		l.file = t.compareFiles[t.fileSel].rowKey()
	}
	return l
}

func (q historyQuery) searchArgs() []string {
	if q.term == "" {
		return nil
	}
	switch q.kind {
	case "Agent", "模型":
		// A display alias may not occur in the raw message; retain all candidate keys.
		return []string{"--extended-regexp", "--regexp-ignore-case", "--grep=^(AI-Agent|AI-Model|AI-Generated-By|Co-authored-by|Assisted-by):"}
	case "作者":
		return []string{"--regexp-ignore-case", "--fixed-strings", "--author=" + q.term}
	case "文件路径":
		return []string{"--full-history"}
	case "代码改动":
		return []string{"--regexp-ignore-case", "-S" + q.term}
	default:
		return []string{"--regexp-ignore-case", "--fixed-strings", "--grep=" + q.term}
	}
}

func searchPathspec(term string) string {
	term = strings.TrimPrefix(filepath.ToSlash(term), "./")
	term = strings.NewReplacer(`\`, `\\`, `*`, `[*]`, `?`, `[?]`, `[`, `[[]`, `]`, `[]]`).Replace(term)
	return ":(icase)*" + term + "*"
}

// 分页固定在本轮加载的提交上，外部新提交不会让 skip 页重复或漏项。
func queryTips(ctx context.Context, dir string, meta repoMeta, q historyQuery) ([]string, error) {
	if q.filePath != "" {
		return []string{hashHex(q.fileAt)}, nil
	}
	if q.ref == "HEAD" {
		if meta.head == zeroHash {
			return nil, nil
		}
		return []string{hashHex(meta.head)}, nil
	}
	if q.ref != "" {
		h, err := resolveCommit(ctx, dir, q.ref)
		if err != nil {
			return nil, err
		}
		return []string{hashHex(h)}, nil
	}
	set := map[[20]byte]bool{}
	if q.extraTip != zeroHash {
		set[q.extraTip] = true
	}
	if meta.head != zeroHash {
		set[meta.head] = true
	}
	for h, refs := range meta.refs {
		for _, ref := range refs {
			if !q.hideRemote || ref.kind != refRemote {
				set[h] = true
			}
		}
	}
	var tips []string
	for h := range set {
		tips = append(tips, hashHex(h))
	}
	sort.Strings(tips)
	return tips, nil
}

func (a *app) searchHistory(t *repoTab) {
	t.searchSuggestOpen = false
	term := strings.TrimSpace(t.searchText)
	if term == "" {
		a.leaveSearch(t)
		return
	}
	if t.historyBack == nil {
		t.historyBack = t.location()
	}
	q := t.query
	q.term, q.kind = term, t.searchKind
	a.changeHistory(t, q)
}

func (a *app) leaveSearch(t *repoTab) {
	if t.historyBack == nil {
		return
	}
	back := t.historyBack
	t.historyBack = nil
	t.searchText = ""
	t.locate = ""
	t.searchKind = "说明"
	t.searchSuggestOpen = false
	a.changeHistory(t, back.query)
	t.restore = back
}

func (a *app) changeHistory(t *repoTab, q historyQuery) {
	t.query = q
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	t.list = commitListState{}
	t.selected = -1
	t.selection.Clear()
	t.worktree = false
	a.closeInspection(t)
	a.closeComparison(t)
	t.restore = nil
	t.restoreFile, t.restoreDiff = "", nil
	t.commits = nil
	t.commitIndex, t.authors = nil, nil
	t.graph = graph{}
	t.historyBytes, t.historyBudget = 0, 0
	a.reload(t)
}

func (a *app) continueRestore(t *repoTab) {
	l := t.restore
	if l == nil {
		return
	}
	if !containsLocation(t.commits, l) && t.hasMore && (l.loaded == 0 || len(t.commits) < l.loaded+pageFirst) {
		a.loadMore(t)
		return
	}
	t.restore = nil
	if !containsLocation(t.commits, l) {
		t.notice = "原阅读位置已不在已加载范围内"
	}
	if i := t.rowIndex(l.hash); i >= 0 {
		t.restoreFile = l.file
		t.restoreDiff = l
		a.selectCommit(t, i)
		t.details, t.detailsOpen = l.details, l.detailsOpen
		if l.detailsOpen && l.details == nil {
			t.detailsOpen = false
			a.toggleDetails(t)
		}
	} else if l.comparison != nil {
		t.restoreFile, t.restoreDiff = l.file, l
		cmp := l.comparison
		a.showComparison(t, cmp.from, cmp.to, cmp.fromLabel, cmp.toLabel, cmp.threeDot)
	}
	if l.top != zeroHash {
		if i := t.rowIndex(l.top); i >= 0 {
			t.list.ScrollTo(i, style.Start)
		} else if l.topIdx >= 0 && t.rows() > 0 {
			t.list.ScrollTo(min(l.topIdx, t.rows()-1), style.Start)
		}
	}
	if l.worktree {
		a.showWorktree(t)
	}
}

type omniSuggestItem struct {
	kind     string
	icon     *ui.SVG
	title    string
	subtitle string
	action   func()
}

func isKnownRef(t *repoTab, text string) bool {
	if text == "HEAD" || text == "@" {
		return true
	}
	if text == t.branch {
		return true
	}
	for _, refs := range t.refs {
		for _, r := range refs {
			if r.name == text || "refs/heads/"+r.name == text || "refs/remotes/"+r.name == text || "refs/tags/"+r.name == text {
				return true
			}
		}
	}
	return false
}

func isHexCommitHash(s string) bool {
	if len(s) < 6 || len(s) > 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func cutSearchPrefix(s string, prefixes ...string) (string, bool) {
	lower := strings.ToLower(s)
	for _, p := range prefixes {
		if strings.HasPrefix(lower, strings.ToLower(p)) {
			return strings.TrimSpace(s[len(p):]), true
		}
	}
	return s, false
}

func (a *app) omniSubmit(t *repoTab) {
	text := strings.TrimSpace(t.searchText)
	if text == "" {
		if t.query.term != "" {
			a.leaveSearch(t)
		} else {
			a.locateRef(t, "HEAD")
		}
		return
	}
	t.searchSuggestOpen = false

	for _, kind := range []struct{ prefix, name string }{{"agent:", "Agent"}, {"model:", "模型"}} {
		if term, ok := cutSearchPrefix(text, kind.prefix); ok {
			t.searchKind, t.searchText = kind.name, term
			a.searchHistory(t)
			return
		}
	}
	if term, ok := cutSearchPrefix(text, "code:", "diff:", "content:", "代码:", "内容:", "代码改动:"); ok {
		t.searchKind = "代码改动"
		t.searchText = term
		a.searchHistory(t)
		return
	}
	if term, ok := cutSearchPrefix(text, "author:", "作者:"); ok {
		t.searchKind = "作者"
		t.searchText = term
		a.searchHistory(t)
		return
	}
	if term, ok := cutSearchPrefix(text, "path:", "file:", "文件:", "路径:"); ok {
		t.searchKind = "文件路径"
		t.searchText = term
		a.searchHistory(t)
		return
	}

	if t.query.term != "" && t.searchKind != "说明" {
		a.searchHistory(t)
		return
	}

	if isKnownRef(t, text) {
		t.locate = text
		a.locateRef(t, text)
		return
	}

	if isHexCommitHash(text) {
		t.locate = text
		a.locateRef(t, text)
		return
	}

	t.searchKind = "说明"
	a.searchHistory(t)
}

func sortCaseInsensitive(items []string) {
	sort.Slice(items, func(i, j int) bool {
		li, lj := strings.ToLower(items[i]), strings.ToLower(items[j])
		if li != lj {
			return li < lj
		}
		return items[i] < items[j]
	})
}

func (a *app) omniSuggestions(t *repoTab, term string) []omniSuggestItem {
	var items []omniSuggestItem
	clean := strings.TrimSpace(term)
	lower := strings.ToLower(clean)

	if term, ok := cutSearchPrefix(clean, "code:", "diff:", "content:", "代码:", "内容:", "代码改动:"); ok {
		items = append(items, omniSuggestItem{
			kind:  "搜索",
			icon:  iconFileText,
			title: fmt.Sprintf("在代码改动中搜索 “%s”", term),
			action: func() {
				t.searchSuggestOpen = false
				t.searchKind = "代码改动"
				t.searchText = term
				a.searchHistory(t)
			},
		})
		return items
	}
	if term, ok := cutSearchPrefix(clean, "author:", "作者:"); ok {
		items = append(items, omniSuggestItem{
			kind:  "搜索",
			icon:  iconSearch,
			title: fmt.Sprintf("按作者筛选 “%s”", term),
			action: func() {
				t.searchSuggestOpen = false
				t.searchKind = "作者"
				t.searchText = term
				a.searchHistory(t)
			},
		})
		return items
	}
	if term, ok := cutSearchPrefix(clean, "path:", "file:", "文件:", "路径:"); ok {
		items = append(items, omniSuggestItem{
			kind:  "搜索",
			icon:  iconFolder,
			title: fmt.Sprintf("在修改文件路径中搜索 “%s”", term),
			action: func() {
				t.searchSuggestOpen = false
				t.searchKind = "文件路径"
				t.searchText = term
				a.searchHistory(t)
			},
		})
		return items
	}

	var localBranches, remoteBranches, tags []string
	seenRefs := map[string]bool{}
	for _, refs := range t.refs {
		for _, r := range refs {
			if clean != "" && !strings.Contains(strings.ToLower(r.name), lower) {
				continue
			}
			switch r.kind {
			case refBranch:
				if !seenRefs["branch:"+r.name] {
					seenRefs["branch:"+r.name] = true
					localBranches = append(localBranches, r.name)
				}
			case refRemote:
				if !t.query.hideRemote && !seenRefs["remote:"+r.name] {
					seenRefs["remote:"+r.name] = true
					remoteBranches = append(remoteBranches, r.name)
				}
			case refTag:
				if !seenRefs["tag:"+r.name] {
					seenRefs["tag:"+r.name] = true
					tags = append(tags, r.name)
				}
			}
		}
	}
	sort.Slice(localBranches, func(i, j int) bool {
		if (localBranches[i] == t.branch) != (localBranches[j] == t.branch) {
			return localBranches[i] == t.branch
		}
		li, lj := strings.ToLower(localBranches[i]), strings.ToLower(localBranches[j])
		if li != lj {
			return li < lj
		}
		return localBranches[i] < localBranches[j]
	})
	sortCaseInsensitive(remoteBranches)
	sortCaseInsensitive(tags)

	branchBudget := 5
	for _, refName := range localBranches {
		if branchBudget == 0 {
			break
		}
		branchBudget--
		name := refName
		items = append(items, omniSuggestItem{
			kind:  "分支",
			icon:  iconGitBranch,
			title: name,
			action: func() {
				t.searchSuggestOpen = false
				t.searchText = name
				t.locate = name
				a.locateRef(t, name)
			},
		})
	}
	for _, refName := range remoteBranches {
		if branchBudget == 0 {
			break
		}
		branchBudget--
		name := refName
		items = append(items, omniSuggestItem{
			kind:  "远程分支",
			icon:  iconGitBranch,
			title: name,
			action: func() {
				t.searchSuggestOpen = false
				t.searchText = name
				t.locate = name
				a.locateRef(t, name)
			},
		})
	}
	for i, refName := range tags {
		if i >= 3 {
			break
		}
		name := refName
		items = append(items, omniSuggestItem{
			kind:  "标签",
			icon:  iconLocate,
			title: name,
			action: func() {
				t.searchSuggestOpen = false
				t.searchText = name
				t.locate = name
				a.locateRef(t, name)
			},
		})
	}

	var agents, models []string
	seenProv := map[string]bool{}
	for idx, p := range t.provenance.Snapshot() {
		// Index 0 is empty and index 1 is the overflow sentinel ("其他"), not a real commit agent.
		if idx < 2 {
			continue
		}
		if p.Agent != "" && !seenProv["Agent:"+p.Agent] && (clean == "" || strings.Contains(strings.ToLower(p.Agent), lower)) {
			seenProv["Agent:"+p.Agent] = true
			agents = append(agents, p.Agent)
		}
		model := normalizeModel(p.Model)
		if model != "" && !seenProv["模型:"+model] && (clean == "" || strings.Contains(strings.ToLower(model), lower)) {
			seenProv["模型:"+model] = true
			models = append(models, model)
		}
	}
	sortCaseInsensitive(agents)
	sortCaseInsensitive(models)

	provBudget := 8
	for _, agent := range agents {
		if provBudget == 0 {
			break
		}
		provBudget--
		val := agent
		items = append(items, omniSuggestItem{
			kind:   "Agent",
			icon:   iconSearch,
			title:  fmt.Sprintf("按%s筛选：%s", "Agent", val),
			action: func() { t.searchKind = "Agent"; t.searchText = val; a.searchHistory(t) },
		})
	}
	for _, model := range models {
		if provBudget == 0 {
			break
		}
		provBudget--
		val := model
		items = append(items, omniSuggestItem{
			kind:   "模型",
			icon:   iconSearch,
			title:  fmt.Sprintf("按%s筛选：%s", "模型", val),
			action: func() { t.searchKind = "模型"; t.searchText = val; a.searchHistory(t) },
		})
	}

	if clean != "" && isHexCommitHash(clean) {
		fullHex := strings.ToLower(clean)
		matchedCommits := 0
		for i := range t.commits {
			c := &t.commits[i]
			hHex := hashHex(c.hash)
			if strings.HasPrefix(hHex, fullHex) {
				commitHash := c.hash
				subj := c.subject
				matchedCommits++
				items = append(items, omniSuggestItem{
					kind:     "提交",
					icon:     iconLocate,
					title:    shortHash(commitHash) + " " + subj,
					subtitle: fmt.Sprintf("%s · %s", c.author, c.whenText()),
					action: func() {
						t.searchSuggestOpen = false
						t.searchText = shortHash(commitHash)
						t.locate = hHex
						a.jumpToHash(t, commitHash)
					},
				})
				if matchedCommits >= 3 {
					break
				}
			}
		}
	}

	if clean != "" && len(t.authors) > 0 {
		var authors []string
		for author := range t.authors {
			if strings.Contains(strings.ToLower(author), lower) {
				authors = append(authors, author)
			}
		}
		sortCaseInsensitive(authors)
		for i, aut := range authors {
			if i >= 3 {
				break
			}
			author := aut
			items = append(items, omniSuggestItem{
				kind:  "作者",
				icon:  iconSearch,
				title: author,
				action: func() {
					t.searchSuggestOpen = false
					t.searchKind = "作者"
					t.searchText = author
					a.searchHistory(t)
				},
			})
		}
	}

	if clean != "" {
		items = append(items, omniSuggestItem{
			kind:  "搜索",
			icon:  iconSearch,
			title: fmt.Sprintf("在提交说明中搜索 “%s”", clean),
			action: func() {
				t.searchSuggestOpen = false
				t.searchKind = "说明"
				t.searchText = clean
				a.searchHistory(t)
			},
		})
		items = append(items, omniSuggestItem{
			kind:  "搜索",
			icon:  iconFileText,
			title: fmt.Sprintf("在代码改动中搜索 “%s”", clean),
			action: func() {
				t.searchSuggestOpen = false
				t.searchKind = "代码改动"
				t.searchText = clean
				a.searchHistory(t)
			},
		})
		items = append(items, omniSuggestItem{
			kind:  "搜索",
			icon:  iconFolder,
			title: fmt.Sprintf("在修改文件路径中搜索 “%s”", clean),
			action: func() {
				t.searchSuggestOpen = false
				t.searchKind = "文件路径"
				t.searchText = clean
				a.searchHistory(t)
			},
		})
	}

	return items
}

func (a *app) omniSuggestionsPopover(t *repoTab, anchor ui.Element) {
	// TODO(mygo 1.0): ui.Popover takes a signal in 1.0, not a pointer: keep t.searchSuggestOpen in a *ui.Signal and pass it
	ui.Popover(anchor, draftSignal(&t.searchSuggestOpen), func(_ ui.Element) {
		ui.Dynamic(func() {
			text := t.searchText
			if t.searchQuery != nil {
				text = t.searchQuery.Get()
			}
			items := a.omniSuggestions(t, text)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(items) == 0 {
				ui.Row().Style(style.Padding(8, 12)).Children(func() {
					ui.Text(tr("未找到匹配项，直接回车可搜索提交")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
				return
			}
			ui.ScrollView().Key(fmt.Sprintf("suggest-scroll-%d", t.id)).Style(style.MaxHeight(320), style.Width(style.Fill)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(4), style.Gap(2)).Children(func() {
					keySeen := map[string]int{}
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, item := range items {
						itemCopy := item
						baseKey := itemCopy.kind + "\x00" + itemCopy.title
						n := keySeen[baseKey]
						keySeen[baseKey] = n + 1
						rowKey := fmt.Sprintf("suggest-item-%d-%s-%d", t.id, baseKey, n)
						// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
						row := ui.ButtonBase().Key(rowKey).
							Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(6, 10), style.Radius(7), style.Cursor(style.CursorPointer)).
							Style(colorMotion())
						// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						row.Style(style.Pressed(style.Background(style.Palette.SurfacePressed)), style.Hover(style.Background(style.Palette.SurfaceHover)))
						row.OnClick(func() {
							itemCopy.action()
						})
						row.Children(func() {
							ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
								if itemCopy.icon != nil {
									ui.Icon(itemCopy.icon).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
								}
								ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
									ui.Text(func() string {
										if itemCopy.kind == "搜索" || itemCopy.kind == "Agent" || itemCopy.kind == "模型" {
											return trMessage(itemCopy.title)
										}
										return itemCopy.title
									}()).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.TextColor(style.Palette.Text))
									if itemCopy.subtitle != "" {
										ui.Text(tr(itemCopy.subtitle)).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
									}
								})
								// TODO(mygo 1.0): .Background(style.Palette.Border.Alpha(0.4)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(tr(itemCopy.kind)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.Background(style.Palette.
									Border.Alpha(0.4)), style.Padding(1, 7), style.Radius(9), style.TextColor(style.Palette.
									TextMuted), style.NoShrink(true))
							})
						})
					}
				})
			})
		})
	})
}

type historyScopePillMatch struct{}

func (a *app) historyScopeControls(t *repoTab) {
	c := ui.Current()
	th := c.Theme()
	scope := 0
	if !t.query.hideRemote {
		scope = 1
	}
	trackBg := style.RGBA(15, 23, 42, 0.045)
	pillActiveBg := style.Hex("#FFFFFF")
	if th.Dark {
		trackBg = style.RGBA(255, 255, 255, 0.05)
		pillActiveBg = style.Hex("#232630")
	}
	// TODO(mygo 1.0): ui.SegmentedBase takes a signal in 1.0, not a pointer: keep scope in a *ui.Signal and pass it
	scopeSig := draftSignal(&scope)
	seg := ui.SegmentedBase(scopeSig)
	seg.Group.Key("branch-visibility")
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	seg.Group.Style(style.Height(28)).Style(style.NoShrink(true)).Style(style.Align(style.Stretch)).Style(style.Padding(2)).Style(style.Gap(2)).Style(style.Radius(14)).
		Style(style.Background(trackBg)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55))).Label(tr("分支显示范围"))
	seg.Group.Children(func() {
		labels := [2]string{"本地分支", "全部分支"}
		for i, name := range labels {
			active := i == scope
			lblText := tr(name)
			// TODO(mygo 1.0): .Segment() takes no index in 1.0: the first call makes segment 0, the next segment 1, so call it in their order (it was i)
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			s := seg.Segment().Label(lblText).Style(style.Padding(0, 9)).Style(style.Radius(12)).Style(style.Align(style.Center), style.Justify(style.Center)).
				Style(style.Cursor(style.CursorPointer)).Style(colorMotion())
			if !active {
				s.Style(style.Background(style.Palette.SurfaceHover.Alpha(0.7)))
			}
			s.Children(func() {
				if active {
					// TODO(mygo 1.0): .Border(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					pill := ui.Box().Key("branch-visibility-active-pill").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Radius(12), style.Background(pillActiveBg), style.BorderWidth(1), style.BorderColor(style.Palette.
						Border.Alpha(0.55)), style.ZIndex(0), ui.Animate(&ui.Transition{Animation: uiSpring, Position: true, Size: true, Colors: true, Shadow: true, Match: historyScopePillMatch{}})).IgnoreInput(true)

					if th.Dark {
						// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
						pill.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.08), Inset: true}))
					} else {
						// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
						pill.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: style.RGBA(15, 23, 42, 0.10)}))
					}
				}
				fg := style.Palette.TextMuted
				weight := 500
				if active {
					fg = style.Palette.Text
					weight = 600
				}
				ui.Text(lblText).Style(style.FontSize(12), style.FontWeight(style.Weight(weight)), style.TextColor(fg), style.SingleLine(true), style.ZIndex(1))
			})
		}
	})
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	seg.Group.OnChange(func() {
		q := t.query
		q.ref, q.hideRemote = "", scopeSig.Peek() == 0
		a.changeScope(t, q)
	})
	a.scopeMenu(t)
}

func (a *app) historySearchControls(t *repoTab, maxWidth float32) {
	c := ui.Current()
	if t.locate != "" && t.searchText == "" {
		t.searchText = t.locate
	}
	searchBox := ui.Row().Key(fmt.Sprintf("search-container-%d", t.id)).
		Style(style.Grow(1), style.MinWidth(160), style.Align(style.Center), style.Gap(4))
	if maxWidth > 0 && t.query.term == "" {
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		searchBox.Style(style.MaxWidth(maxWidth))
	}

	searchBox.Children(func() {
		input := omniSearchField(t, func() { a.omniSubmit(t) })

		input.OnChange(func() {
			t.locate = t.searchText
			t.locateErr = ""
			t.locateGen++
			t.searchSuggestOpen = true
		})

		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t.query.term != "" {
			ui.Button(tr("定位到此提交")).Key("search-locate").Style(style.NoShrink(true)).Disabled(t.inspecting == zeroHash).OnClick(func() {
				a.locateCommitInGraph(t, t.inspecting)
			})
			// TODO(mygo 1.0): .Radius(c.Theme().Radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			backBtn := ui.ButtonBase().Key("search-clear").
				Label(tr("返回")).
				Tooltip(tr("返回完整提交历史 (Esc)")).
				Style(style.Padding(2, 8), style.Radius(c.Theme().Radius), style.Background(style.Palette.
					SurfaceHover), style.NoShrink(true), style.Cursor(style.CursorPointer))
			backBtn.Children(func() {
				ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					ui.Icon(iconBack).Style(style.Width(13), style.Height(13))
					ui.Text(tr("返回")).Style(style.FontSize(12))
				})
			})
			backBtn.OnClick(func() {
				a.leaveSearch(t)
			})
		}
	})

	if t.searchSuggestOpen {
		a.omniSuggestionsPopover(t, searchBox)
	}
}

func (a *app) historyToolbar(t *repoTab) {
	if t.query.filePath != "" {
		a.fileHistoryToolbar(t)
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !a.unifiedTopToolbar(t) {
		actionButtons := func() {
			iconButton("compare", tr("比较"), iconGitCompare).Style(style.NoShrink(true)).Disabled(t.loading).OnClick(func() {
				a.openCompareModal(t)
			})
		}

		_, _, _, _, _, _, rightW := a.chromeMetrics()
		if rightW >= 660 {
			ui.Row().Style(style.Padding(4, 12, 8, 12), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				a.historyScopeControls(t)
				a.historySearchControls(t, 0)
				actionButtons()
			})
		} else {
			ui.Row().Style(style.Padding(4, 12, 4, 12), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				a.historyScopeControls(t)
				actionButtons()
			})
			ui.Row().Style(style.Padding(0, 12, 8, 12), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				a.historySearchControls(t, 0)
			})
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if t.locateErr != "" {
		ui.Row().Style(style.Padding(4, 12, 6, 12), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Icon(iconAlertCircle).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Danger))
			ui.Text(trMessage(t.locateErr)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		})
	}
}

func (a *app) scopeMenu(t *repoTab) {
	c := ui.Current()
	label := tr("筛选分支")
	if t.query.ref == "HEAD" {
		label = tr("当前分支")
	} else if t.query.ref != "" {
		label = strings.TrimPrefix(strings.TrimPrefix(t.query.ref, "refs/heads/"), "refs/remotes/")
	}
	th := c.Theme()
	refSig := draftSignal(&t.query.ref)
	sel := ui.SelectBase(refSig)
	activeRef := t.query.ref != ""
	bg := style.RGBA(15, 23, 42, 0.035)
	if th.Dark {
		bg = style.RGBA(255, 255, 255, 0.04)
	}
	borderCol := style.Palette.Border.Alpha(0.55)
	fgCol := style.Palette.Text
	chevronCol := style.Palette.TextMuted
	fontWeight := 500
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case activeRef:
		bg = style.Palette.Accent.Alpha(0.11)
		borderCol = style.Palette.Accent.Alpha(0.42)
		fgCol = style.Palette.Accent
		chevronCol = style.Palette.Accent
		fontWeight = 600
	default:
		sel.Trigger.Style(
			style.Hover(style.Background(style.Palette.SurfaceHover)),
			style.Pressed(style.Background(style.Palette.SurfacePressed)),
		)
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	sel.Trigger.Style(style.Height(28)).Style(style.Padding(0, 10)).Style(style.Gap(5)).Style(style.Radius(14)).
		Style(style.Background(bg)).Style(style.BorderWidth(1), style.BorderColor(borderCol)).Style(style.Justify(style.SpaceBetween)).Style(style.Align(style.Center)).
		Style(style.MinWidth(88)).Style(style.MaxWidth(156)).Style(style.NoShrink(true)).Label(tr("筛选分支")).Style(colorMotion())
	sel.Trigger.Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(style.Weight(fontWeight)), style.TextColor(fgCol), style.SingleLine(true), style.MinWidth(0))
		// TODO(mygo 1.0): .Size(th.Space(2.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(th.Space(2.5)), style.Height(th.Space(2.5)), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
			var path ui.Path
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			p.StrokePath(&path, 1.5, chevronCol)
		})
	})
	maxH := th.Space(70)
	sel.Popup(func(panel ui.Element) {
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Style(style.Margin(th.Space(1), 0, 0, 0)).Style(style.Padding(th.Space(1.5))).Style(style.Radius(th.Radius+4)).Style(style.Background(style.Palette.Background)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Style(style.MinWidth(220))
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		panel.Style(style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -2, Color: style.RGBA(0, 0, 0, 0.22)}))
		// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep t.branchFilter in a *ui.Signal and pass it
		// TODO(mygo 1.0): .Margin(th.Space(1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.SearchField(draftSignal(&t.branchFilter)).Placeholder(tr("搜索分支…")).Key(fmt.Sprintf("branch-filter-%d", t.id)).Style(style.Margin(0, 0, th.Space(1), 0))
		filter := strings.ToLower(strings.TrimSpace(t.branchFilter))
		// TODO(mygo 1.0): .MaxHeight(maxH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Style(style.MaxHeight(maxH)).Children(func() {
			add := func(name, ref string) {
				// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				item := sel.Item(ref).Style(style.Padding(th.Space(1.5), th.Space(2.5))).Style(style.Radius(th.Radius)).Style(style.NoShrink(true))
				item.Style(style.Hover(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)),
					style.Focused(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText)))
				if t.query.ref == ref {
					item.Style(style.Background(style.Palette.Surface))
				}
				item.Children(func() { ui.Text(name).Style(style.SingleLine(true)) })
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if filter == "" {
				add(tr("范围内全部分支"), "")
				add(tr("当前分支"), "HEAD")
				// TODO(mygo 1.0): .Margin(th.Space(1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(1), style.Margin(th.Space(1), th.Space(2)), style.Background(style.Palette.Border), style.NoShrink(true))
			}
			var branches []string
			for _, refs := range t.refs {
				for _, ref := range refs {
					if ref.kind == refBranch {
						branches = append(branches, "refs/heads/"+ref.name)
					} else if ref.kind == refRemote && !t.query.hideRemote {
						branches = append(branches, "refs/remotes/"+ref.name)
					}
				}
			}
			sort.Strings(branches)
			matched := 0
			for _, ref := range branches {
				rawName := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/")
				if filter != "" && !strings.Contains(strings.ToLower(rawName), filter) {
					continue
				}
				name := rawName
				if strings.HasPrefix(ref, "refs/remotes/") {
					name = tr("远程 · ") + name
				} else {
					name = tr("本地 · ") + name
				}
				add(name, ref)
				matched++
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if filter != "" && matched == 0 {
				// TODO(mygo 1.0): .Padding(th.Space(1.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("无匹配分支")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(th.Space(1.5), th.Space(2.5)))
			}
		})
	})
	sel.Trigger.OnChange(func() {
		// The signal holds the choice as the user makes it; the draft it
		// mirrors is written back once the effects run.
		q := t.query
		q.ref = refSig.Peek()
		a.changeScope(t, q)
	})
}

func (a *app) changeScope(t *repoTab, q historyQuery) {
	if t.historyBack != nil {
		t.historyBack = &historyLocation{query: historyQuery{ref: q.ref, hideRemote: q.hideRemote}}
	}
	a.changeHistory(t, q)
}
