package app

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func sidebarToggleTip(visible bool) string {
	mod := "Ctrl"
	if runtime.GOOS == "darwin" {
		mod = "⌘"
	}
	if visible {
		return tr("隐藏侧边栏 (") + mod + "+B)"
	}
	return tr("显示侧边栏 (") + mod + "+B)"
}

func (a *app) emptyState() {
	c := ui.Current()
	t := c.Theme()
	canvasBg := paletteForTheme(t).canvasBg
	wood := woodColor(t)
	dotCol := style.RGBA(15, 23, 42, 0.045)
	if t.Dark {
		dotCol = style.RGBA(255, 255, 255, 0.032)
	}
	ui.ScrollView().Style(style.Grow(1), style.Background(canvasBg)).Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		const pitch = float32(24)
		for y := r.Y + 12; y < r.Y+r.H; y += pitch {
			for x := r.X + 12; x < r.X+r.W; x += pitch {
				p.Fill(ui.Rect{X: x, Y: y, W: 1.5, H: 1.5}, dotCol, 0.75)
			}
		}
	}).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(36, 40, 28, 40), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Width(480), style.MaxWidth(style.Percent(100)), style.Gap(18)).Children(func() {
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): .Background(wood.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(wood.Alpha(0.28)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(28), style.Height(28), style.Radius(8), style.Background(wood.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(wood.Alpha(0.28)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
						ui.Icon(iconTreeRings).Style(style.Width(18), style.Height(18), style.TextColor(wood))
					})
					ui.Text("Xylring").Style(style.FontSize(26), style.FontWeight(600), style.LetterSpacing(-0.5))
				})
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					importHovered := ui.NewSignal(false)
					ui.PrimaryButton("").Key("import-empty").Label(tr("导入仓库")).OnHover(importHovered.Set).Children(func() {
						renderActionIcon(iconFolderPlus, 16, style.Palette.AccentText, importHovered.Peek)
						ui.Text(tr("导入仓库"))
					}).OnClick(func() {
						a.pickRepo()
					})
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if dockerReposSupported() {
						ui.Button(tr("打开容器仓库…")).Key("import-docker-empty").OnClick(func() {
							a.openDockerRepoDialog()
						})
					}
					if runtime.GOOS == "windows" {
						ui.Button(tr("导入 WSL 仓库")).Key("import-wsl-empty").OnClick(func() {
							a.pickWSLRepo()
						})
					}
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if a.activeTab() != nil || len(a.found) > 1 {
						// TODO(mygo 1.0): this handler changes a.showHome, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						ui.Button(tr("返回当前仓库")).Key("return-open-repo").OnClick(func() {
							a.showHome = false
							a.updateWindowPage()
						})
					}
				})
				if a.banner != "" && !a.bannerOnRecentVisible() {
					a.globalAlertBanner(nil)
				}
				a.gitNoticeCard()
				if len(a.recent) == 0 {
					return
				}
				ui.Column().Style(style.Gap(6), style.Width(style.Fill)).Children(func() {
					if a.recentFilter == nil {
						a.recentFilter = ui.NewSignal(a.recentSearch)
						a.recentVersion = ui.NewSignal(uint64(0))
					}
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(12), style.Padding(0, 2, 4, 2)).Children(func() {
						ui.Text(tr("最近的仓库")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
						ui.Show(func() bool {
							_ = a.recentVersion.Get()
							return len(a.recent) > 8 || a.recentFilter.Get() != ""
						}, func() {
							softSearchBox(softSearchBoxProps{
								key:         "search-recent",
								clearKey:    "search-recent-clear",
								placeholder: tr("查找最近仓库"),
								query:       a.recentFilter,
								inputRef:    &a.recentSearchInput,
								height:      30,
								radius:      9,
								widthStyle:  style.Of(style.Width(216), style.MaxWidth(style.Percent(60)), style.MinWidth(0)),
								onChange:    func() { a.recentSearch = a.recentFilter.Peek() },
								onSubmit: func() {
									for _, path := range a.recent {
										if matchRecentRepo(path, a.recentFilter.Peek()) {
											a.openRepo(path)
											break
										}
									}
								},
							})
						})
					})
					type recentRow struct {
						index int
						path  string
					}
					matches := ui.NewMemoFunc(func() []recentRow {
						query := a.recentFilter.Get()
						_ = a.recentVersion.Get()
						var rows []recentRow
						for i, path := range a.recent {
							if matchRecentRepo(path, query) {
								rows = append(rows, recentRow{i, path})
							}
						}
						return rows
					}, slices.Equal[[]recentRow])
					ui.For(matches, func(r recentRow) recentRow { return r }, func(r recentRow) {
						type data struct {
							color string
							tasks int
						}
						ui.DynamicOn(func() data {
							_ = a.repoColorsRevision()
							_ = a.board.screen.Get()
							return data{a.repoColors[r.path], a.boardRepoActiveCount(r.path)}
						}, func(data) { a.recentRepoRow(r.index, r.path) })
					})
					ui.Show(func() bool { return a.recentFilter.Get() != "" && len(matches.Get()) == 0 }, func() {
						emptyHint("recent-empty", emptyHintProps{Icon: iconSearch, Title: tr("未找到匹配的仓库"), Action: func() {
							ui.Button(tr("清空搜索")).Key("recent-clear-search").OnClick(func() { a.setRecentFilter("") })
						}})
					})
				})
			})
		})
	})
}

func (a *app) setRecentFilter(filter string) {
	a.recentSearch = filter
	if a.recentFilter != nil {
		a.recentFilter.Set(filter)
	}
}

func (a *app) recentRepoRow(i int, path string) {
	t := ui.Current().Theme()
	title := dockerRepoDisplayLabel(path, a.recent)
	row := ui.ButtonBase().Key(fmt.Sprintf("recent-%d", i)).Label(title).Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(10), style.Radius(12), style.Justify(style.Start), style.Align(style.Center), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: uiSpring, Colors: true, Shadow: true}))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered, focused := ui.NewSignal(false), ui.NewSignal(false)
	row.OnHover(hovered.Set).OnFocus(focused.Set)
	cardBg := paletteForTheme(t).cardBg
	row.Style(
		style.Background(cardBg),
		style.BorderWidth(1), style.BorderColor(style.LightDark(style.RGBA(15, 23, 42, 0.08), style.RGBA(255, 255, 255, 0.08))),
		style.Shadow(style.BoxShadow{Y: 3, Blur: 10, Color: style.LightDark(style.RGBA(15, 23, 42, 0.08), style.RGBA(0, 0, 0, 0.24))}),
		style.Hover(style.Y(-1.5), style.BorderColor(style.Palette.Accent.Alpha(0.45))),
		style.Pressed(style.Y(0), style.BorderColor(style.Palette.Accent.Alpha(0.55))),
		ui.Animate(&ui.Transition{Animation: uiSpring, Pose: true, Colors: true, Shadow: true}),
	)
	a.repoContextMenu(row, repoContextMenuOptions{path: path, allowColor: true, removeRecent: func() { a.forget(path) }})
	row.Children(func() {
		ui.Icon(iconFolder).Style(style.Width(16), style.Height(16), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if tag, ok := a.repoColor(path); ok {
					// TODO(mygo 1.0): .Background(tag.color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(tag.color), style.NoShrink(true))
				}
				ui.Text(title).Style(style.SingleLine(true), style.MinWidth(0))
			})
			shown := homePath(path)
			sub := ui.Text(shown).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0))
			// 路径看得全就不弹黑框；只有副行被裁掉时才把整条路径放上去。
			truncated := sub.Truncated()
			sub.Tooltip(func() string {
				if truncated.Get() {
					return repoLocationTooltip(path)
				}
				return ""
			})
			if a.banner != "" && a.bannerPath == path {
				ui.Text(trMessage(bannerWithoutLocation(a.banner, path))).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if taskCount := a.boardRepoActiveCount(path); taskCount > 0 {
			// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(0.10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Padding(2, 7), style.Gap(4), style.Radius(10), style.Background(style.Palette.Accent.Alpha(0.10)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				ui.Icon(iconKanban).Style(style.Width(11), style.Height(11), style.TextColor(style.Palette.Accent), style.NoShrink(true))
				ui.Textf("%d", taskCount).Style(style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(style.Palette.
					Accent), style.SingleLine(true))
			})
		}
		closeFocused := ui.NewSignal(false)
		closeIconButton(fmt.Sprintf("close-recent-%d", i), tr("关闭 ")+title).
			Style(ui.LiveOpacity(func() float32 {
				if hovered.Get() || focused.Get() || closeFocused.Get() {
					return 1
				}
				return 0
			})).
			OnFocus(closeFocused.Set).OnClick(func() { a.forget(path) })
	})
	row.OnClick(func() { a.openRepo(path) })

}

// cutTip 返回 tip 只在内容放不下的时候：看得全的内容，悬停不该在它上面盖一个黑框。
func cutTip(tip string, width, room float32) string {
	if room <= 0 || width <= room+0.5 {
		return ""
	}
	return tip
}

func (a *app) bannerOnRecentVisible() bool {
	if !a.bannerOnRecent() {
		return false
	}
	if len(a.recent) > 8 && a.recentSearch != "" {
		return matchRecentRepo(a.bannerPath, a.recentSearch)
	}
	return true
}

func matchRecentRepo(path, query string) bool {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return true
	}
	words := strings.Fields(q)
	title := strings.ToLower(repoTitle(path))
	home := strings.ToLower(homePath(path))
	full := strings.ToLower(repoLocation(path))
	for _, word := range words {
		if !strings.Contains(title, word) && !strings.Contains(home, word) && !strings.Contains(full, word) {
			return false
		}
	}
	return true
}

func (a *app) isCodeReadingMode(tab *repoTab) bool {
	if a.showBoard || a.annual.open || a.showHome || tab == nil {
		return false
	}
	return a.isReviewMode(tab)
}

func (a *app) toggleSidebar() {
	defer a.updateWindowPage()
	tab := a.activeTab()
	if a.isReviewMode(tab) {
		a.reviewToggleSidebar(tab)
		return
	}
	a.sidebarHidden = !a.sidebarHidden
}

func (a *app) repoSidebarVisible(winW float32, tab *repoTab) bool {
	if a.isReviewMode(tab) {
		if len(a.found) == 0 && len(a.tabs) == 0 {
			return false
		}
		return a.reviewLayoutFor(winW, tab).sidebarInline
	}
	return a.showRepoSidebar()
}

func (a *app) hasInspectBottom(tab *repoTab) bool {
	return tab != nil && (tab.inspecting != zeroHash || tab.comparison != nil || tab.worktree)
}

func (a *app) hasInspectDiff(tab *repoTab) bool {
	return false
}

func (a *app) hasRightInspector(tab *repoTab) bool {
	return a.hasInspectBottom(tab) && !a.hasInspectDiff(tab)
}

func (a *app) inspectFilesPaneWidth(tab *repoTab, mainW float32) float32 {
	if tab == nil {
		return 0
	}
	w := tab.inspectSplit
	if w <= 0 {
		w = a.inspectorWidth
	}
	if w <= 0 {
		w = defaultInspectorWidth
	}
	if mainW > 0 {
		maxW := max(float32(240), mainW-280)
		w = max(float32(240), min(w, maxW))
	}
	return w
}

func (a *app) showRepoSidebar() bool {
	if a.sidebarHidden {
		return false
	}
	return len(a.found) > 0 || len(a.tabs) > 0
}

func (a *app) repoItems() []string {
	if len(a.found) > 0 {
		items := append([]string{}, a.found...)
		seen := map[string]bool{}
		for _, p := range items {
			seen[p] = true
		}
		for _, tab := range a.tabs {
			if !seen[tab.path] {
				items = append(items, tab.path)
			}
		}
		return a.orderRepoItems(items)
	}
	items := make([]string, 0, len(a.tabs))
	for _, tab := range a.tabs {
		items = append(items, tab.path)
	}
	return a.orderRepoItems(items)
}

func repoSidebarBackground(t *ui.Theme) style.Color {
	return paletteForTheme(t).sidebarBg
}

type sidebarBodyKey struct {
	onRepoPage bool
	activePath string
	found      int
	tabs       int
	colors     uint64
	orderRev   uint64
	orderSig   string
	bannerPath string
	unavail    bool
	banner     string
}

type sidebarRepoListKey struct {
	activePath string
	found      int
	tabs       int
	colors     uint64
	orderRev   uint64
	orderSig   string
	filterRev  uint64
}

func (a *app) currentSidebarBodyKey() sidebarBodyKey {
	p := a.windowPage.Get()
	onRepoPage := !p.board && !p.annual && !p.home
	k := sidebarBodyKey{
		onRepoPage: onRepoPage,
		found:      len(a.found),
		tabs:       len(a.tabs),
		colors:     a.repoColorsRevision(),
		orderRev:   a.repoOrderRevision(),
		orderSig:   a.repoOrderSignature(),
		bannerPath: a.bannerPath,
	}
	k.banner = a.workspaceView.Get().banner
	if onRepoPage && p.tab != nil {
		k.activePath = p.tab.path
		k.unavail = p.tab.unavailable
	}
	return k
}

func (a *app) currentSidebarRepoListKey() sidebarRepoListKey {
	p := a.windowPage.Get()
	active := ""
	if !p.board && !p.annual && p.tab != nil {
		active = p.tab.path
	}
	return sidebarRepoListKey{
		activePath: active,
		found:      len(a.found),
		tabs:       len(a.tabs),
		colors:     a.repoColorsRevision(),

		orderRev:  a.repoOrderRevision(),
		orderSig:  a.repoOrderSignature(),
		filterRev: a.repoFilterRevision(),
	}
}

func (a *app) repoList() {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Background(repoSidebarBackground(t)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.MinHeight(0), style.Background(repoSidebarBackground(t)), style.Padding(6, 0, 8, 0)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(0, 8), style.NoShrink(true)).Children(func() {
			a.sidebarBoardRow()
			a.annualButton()
			// TODO(mygo 1.0): .Background(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border.Alpha(0.55)), style.Margin(2, 2, 8, 2), style.NoShrink(true))
		})
		ui.DynamicOn(a.currentSidebarBodyKey, func(k sidebarBodyKey) {
			a.sidebarRepoSection()
			if k.onRepoPage {
				if tab := a.activeTab(); tab != nil && !tab.unavailable {
					ui.Column().Style(style.Width(style.Fill), style.Padding(0, 8), style.NoShrink(true)).Children(func() {
						ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border.Alpha(0.55)), style.Margin(6, 2, 6, 2), style.NoShrink(true))
						ui.DynamicOn(func() string {
							a.live()
							return tab.ring.status
						}, func(string) { a.ringStatusControl(tab, "sidebar-ring-settings") })
					})
				}
			}
		})
	})
}

type softSearchBoxProps struct {
	key         string
	clearKey    string
	placeholder string
	query       *ui.Signal[string]
	inputRef    *ui.Element
	height      float32
	radius      float32
	widthStyle  style.Attr
	onChange    func()
	onSubmit    func()
}

func softSearchBox(p softSearchBoxProps) ui.Element {
	pal := paletteForTheme(ui.Current().Theme())
	focused := ui.NewSignal(false)
	hovered := ui.NewSignal(false)
	idleBg := style.LightDark(style.RGBA(0, 0, 0, 0.03), style.RGBA(255, 255, 255, 0.05))
	hoverBg := style.LightDark(style.RGBA(0, 0, 0, 0.048), style.RGBA(255, 255, 255, 0.075))
	idleBorder := style.LightDark(style.RGBA(15, 23, 42, 0.08), style.RGBA(255, 255, 255, 0.09))
	hoverBorder := style.LightDark(style.RGBA(15, 23, 42, 0.14), style.RGBA(255, 255, 255, 0.16))
	root := ui.Row().Key(p.key+"-box").OnHover(hovered.Set).Style(
		p.widthStyle,
		style.Height(p.height),
		style.Padding(0, 6, 0, 10),
		style.Gap(7),
		style.Radius(p.radius),
		style.Align(style.Center),
		style.Cursor(style.CursorText),
		style.Background(func() style.Color {
			if focused.Get() {
				return pal.cardBg
			}
			if hovered.Get() {
				return hoverBg
			}
			return idleBg
		}),
		style.BorderWidth(1),
		style.BorderColor(func() style.Color {
			if focused.Get() {
				return style.Palette.Accent.Alpha(0.55)
			}
			if hovered.Get() {
				return hoverBorder
			}
			return idleBorder
		}),
		style.Shadow(func() style.BoxShadow {
			if focused.Get() {
				return style.BoxShadow{Spread: 2, Color: style.Palette.Accent.Alpha(0.14)}
			}
			return style.BoxShadow{}
		}),
		colorMotion(),
	)
	var input ui.Element
	root.Children(func() {
		ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted.Alpha(0.85)), style.NoShrink(true))
		control := ui.TextInputBase(p.query).Placeholder(p.placeholder)
		if p.onChange != nil {
			control.OnChange(p.onChange)
		}
		if p.onSubmit != nil {
			control.OnSubmit(p.onSubmit)
		}
		input = control.Key(p.key).Label(p.placeholder).OnFocus(focused.Set).
			Style(style.FontSize(13), style.Grow(1), style.MinWidth(0)).FocusRing(false)
		if p.inputRef != nil {
			input.Ref(p.inputRef)
		}
		ui.Show(func() bool { return p.query.Get() != "" }, func() {
			closeIconButton(p.clearKey, tr("清空搜索输入")).OnClick(func() {
				p.query.Set("")
				if p.onChange != nil {
					p.onChange()
				}
				input.Focus()
			})
		})
	})
	root.OnClick(func() {
		input.Focus()
	})
	return root
}

const sidebarRepoSearchThreshold = 8

func (a *app) setSidebarRepoFilter(filter string) {
	a.sidebarRepoSearch = filter
	if a.sidebarRepoFilter != nil {
		a.sidebarRepoFilter.Set(filter)
	}
	a.bumpRepoFilterRev()
}

func (a *app) sidebarRepoSection() {
	if a.sidebarRepoFilter == nil {
		a.sidebarRepoFilter = ui.NewSignal(a.sidebarRepoSearch)
	}
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
		plan := ui.NewMemoFunc(func() sidebarRepoPlan {
			_ = a.repoSummaryRevision()
			_ = a.repoFilterRevision()
			return a.buildSidebarRepoPlan(false)
		}, nil)
		// 仅在仓库数超过阈值或已有搜索词时渲染，并保持节点常驻避免输入时重建打断焦点与输入法。
		ui.Show(func() bool {
			return len(plan.Get().items) > sidebarRepoSearchThreshold || a.sidebarRepoFilter.Get() != ""
		}, func() {
			ui.Box().Style(style.Width(style.Fill), style.Padding(0, 8, 8, 8), style.NoShrink(true)).Children(func() {
				softSearchBox(softSearchBoxProps{
					key:         "search-sidebar-repos",
					clearKey:    "search-sidebar-repos-clear",
					placeholder: tr("查找仓库"),
					query:       a.sidebarRepoFilter,
					inputRef:    &a.sidebarRepoSearchInput,
					height:      30,
					radius:      8,
					widthStyle:  style.Width(style.Fill),
					onChange: func() {
						a.sidebarRepoSearch = a.sidebarRepoFilter.Peek()
						a.bumpRepoFilterRev()
					},
					onSubmit: a.submitSidebarRepoSearch,
				})
			})
		})
		type colorOptions struct {
			used     string
			untagged bool
		}
		ui.DynamicOn(func() colorOptions {
			p := plan.Get()
			var ids strings.Builder
			for _, tag := range p.usedColors {
				ids.WriteString(tag.id)
				ids.WriteByte(0)
			}
			return colorOptions{ids.String(), p.hasUntagged}
		}, func(colorOptions) {
			p := plan.Peek()
			a.repoColorFilter = p.filter
			if len(p.usedColors) > 0 {
				a.sidebarColorFilterBar(p.usedColors, p.hasUntagged)
			}
		})
		if a.repoListState.scroll == nil {
			a.repoListState.scroll = ui.NewScrollState()
		}
		type listData struct {
			key  sidebarRepoListKey
			plan sidebarRepoPlan
		}
		ui.DynamicOnFunc(func() listData {
			return listData{a.currentSidebarRepoListKey(), plan.Get()}
		}, func(data listData) {
			if data.plan.searchQuery != "" && len(data.plan.rows) == 0 {
				a.repoListState.Reorder = nil
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(12, 8)).Children(func() {
					emptyHint("sidebar-repo-empty", emptyHintProps{
						Icon:  iconSearch,
						Title: tr("未找到匹配的仓库"),
						Action: func() {
							ui.Button(tr("清空搜索")).Key("sidebar-repo-clear-search").OnClick(func() {
								a.setSidebarRepoFilter("")
							})
						},
					})
				})
				return
			}
			a.sidebarRepoListBody(data.key.activePath, data.plan)
		}, func(x, y listData) bool {
			return x.key == y.key && x.plan.filter == y.plan.filter && x.plan.searchQuery == y.plan.searchQuery && x.plan.grouped == y.plan.grouped &&
				slices.Equal(x.plan.visibleItems, y.plan.visibleItems) && slices.EqualFunc(x.plan.rows, y.plan.rows, sameSidebarRow)
		})
	})
}

func (a *app) sidebarRepoSearchTarget(plan sidebarRepoPlan) (sidebarRow, int, bool) {
	if len(plan.rows) == 0 {
		return sidebarRow{}, -1, false
	}
	q := plan.searchQuery
	if q != "" {
		for i, row := range plan.rows {
			if row.worktree != nil && matchSidebarWorktree(*row.worktree, q) {
				if !matchSidebarRepo(a.foundFrom, plan.items, row.parentRepo, q) {
					return row, i, true
				}
			}
			if row.worktree == nil && matchSidebarRepo(a.foundFrom, plan.items, row.path, q) {
				return row, i, true
			}
		}
	}
	return plan.rows[0], 0, true
}

func (a *app) submitSidebarRepoSearch() {
	plan := a.buildSidebarRepoPlan(false)
	target, targetIdx, ok := a.sidebarRepoSearchTarget(plan)
	if !ok {
		return
	}
	a.repoSel = targetIdx
	if wt := target.worktree; wt != nil {
		if wt.prunable != "" {
			a.openWorktreeRemoveModal(target.parentRepo, *wt)
		} else {
			a.openWorktreeRepo(target.parentRepo, *wt)
		}
	} else {
		a.openRoot(target.path)
	}
}

func matchSidebarRepo(from string, items []string, path, query string) bool {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return true
	}
	words := strings.Fields(q)
	label := strings.ToLower(repoListLabel(from, items, path))
	title := strings.ToLower(repoTitle(path))
	home := strings.ToLower(homePath(path))
	full := strings.ToLower(repoLocation(path))
	for _, word := range words {
		if !strings.Contains(label, word) && !strings.Contains(title, word) && !strings.Contains(home, word) && !strings.Contains(full, word) {
			return false
		}
	}
	return true
}

func matchSidebarWorktree(wt repoWorktree, query string) bool {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return true
	}
	words := strings.Fields(q)
	label := strings.ToLower(worktreeRowLabel(wt))
	branch := strings.ToLower(wt.branch)
	home := strings.ToLower(homePath(wt.path))
	full := strings.ToLower(repoLocation(wt.path))
	for _, word := range words {
		if !strings.Contains(label, word) && !strings.Contains(branch, word) && !strings.Contains(home, word) && !strings.Contains(full, word) {
			return false
		}
	}
	return true
}

func filterSidebarRowsByQuery(from string, visibleItems []string, rows []sidebarRow, query string) ([]string, []sidebarRow) {
	if query == "" {
		return visibleItems, rows
	}
	var filteredItems []string
	var filteredRows []sidebarRow
	prevWorktree := false
	for i := 0; i < len(rows); {
		parent := rows[i]
		j := i + 1
		for j < len(rows) && rows[j].worktree != nil {
			j++
		}
		wtRows := rows[i+1 : j]
		parentMatch := matchSidebarRepo(from, visibleItems, parent.path, query)
		var keptWTs []sidebarRow
		if parentMatch {
			keptWTs = wtRows
		} else {
			for _, wt := range wtRows {
				if matchSidebarWorktree(*wt.worktree, query) {
					keptWTs = append(keptWTs, wt)
				}
			}
		}
		if parentMatch || len(keptWTs) > 0 {
			repoIdx := len(filteredItems)
			filteredItems = append(filteredItems, parent.path)
			parent.repo = repoIdx
			parent.startsColorGroup = false
			parent.afterWorktree = prevWorktree
			filteredRows = append(filteredRows, parent)
			prevWorktree = false
			for _, wt := range keptWTs {
				wt.repo = repoIdx
				wt.startsColorGroup = false
				wt.afterWorktree = false
				filteredRows = append(filteredRows, wt)
				prevWorktree = true
			}
		}
		i = j
	}
	return filteredItems, filteredRows
}

func sameSidebarRow(x, y sidebarRow) bool {
	if x.worktree != nil && y.worktree != nil && *x.worktree == *y.worktree {
		x.worktree, y.worktree = nil, nil
	}
	return x == y
}

func (a *app) sidebarRepoListBody(active string, plan sidebarRepoPlan) {
	c := ui.Current()
	items := plan.items
	visibleItems := plan.visibleItems
	rows := plan.rows
	grouped := plan.grouped
	reorder := func(dragged []int, to int) {
		if grouped || plan.filter != "" {
			a.reorderGroupedRepos(items, visibleItems, repoIndexes(rows, dragged), repoIndexAt(rows, to, len(visibleItems)))
			return
		}
		a.reorderRepos(items, repoIndexes(rows, dragged), repoIndexAt(rows, to, len(items)))
	}
	if plan.searchQuery != "" {
		reorder = nil
	}
	a.repoListState.Reorder = reorder
	requestClose := a.closeRepoTree
	selected := ui.NewSignal(active)
	openSidebarRow := func(row sidebarRow, idx int) {
		a.repoSel = idx
		selected.Set(row.path)
		if wt := row.worktree; wt != nil {
			if wt.prunable != "" {
				a.openWorktreeRemoveModal(row.parentRepo, *wt)
			} else {
				a.openWorktreeRepo(row.parentRepo, *wt)
			}
		} else {
			a.openRoot(visibleItems[row.repo])
		}
	}
	ui.Themed(sidebarListTheme()).Key("sidebar-repo-theme").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Background(style.Transparent)).Children(func() {
		list := ui.List(rows, func(r sidebarRow) string { return r.path }, func(record sidebarRow, item ui.ListRow) {
			p := record.path
			type status struct {
				branch        string
				dirty         bool
				ahead, behind int
			}
			ui.DynamicOn(func() status {
				_ = a.repoSummaryRevision()
				branch, dirty, ahead, behind := a.repoStatus(p)
				return status{branch, dirty, ahead, behind}
			}, func(st status) {
				rowIdx := item.Index()
				level := repoNestLevel(visibleItems, visibleItems[record.repo])
				isTopLevel := repoNestLevel(items, visibleItems[record.repo]) == 0
				if record.worktree != nil {
					level++
				}
				padL := float32(9) + float32(level)*c.Theme().Space(4)
				if record.worktree != nil {
					parentRepo := record.parentRepo
					ui.Box().Style(style.Width(style.Fill), style.Padding(1, 0), style.Background(repoSidebarBackground(c.Theme()))).
						OnClick(func() { openSidebarRow(record, rowIdx) }).
						Children(func() {
							a.sidebarWorktreeRow(p, *record.worktree, padL, p == active, repoContextMenuOptions{
								path:       p,
								parentRepo: parentRepo,
								worktree:   record.worktree,
								closeRepo:  requestClose,
							})
						})
					return
				}
				isActive := p == active
				label := repoListLabel(a.foundFrom, visibleItems, p)
				branch, dirty, ahead, behind := st.branch, st.dirty, st.ahead, st.behind
				branchName := sidebarBranchName(branch)
				branchStatus := sidebarBranchStatus(dirty, ahead, behind)
				tip := tr("当前分支：") + displayBranch(branch)
				if dirty {
					tip += tr("（工作区有未提交或未跟踪的代码）")
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if record.startsColorGroup {
					ui.Box().Style(style.Width(style.Fill), style.Height(10), style.Background(repoSidebarBackground(c.Theme()))).
						AccessHidden(true).OnClick(func() {})
				} else if record.afterWorktree && level > 0 {
					ui.Box().Style(style.Width(style.Fill), style.Height(4), style.Background(repoSidebarBackground(c.Theme()))).
						AccessHidden(true).OnClick(func() {})
				}
				// TODO(mygo 1.0): .Padding(padL) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
				ui.Box().Style(style.Width(style.Fill), style.Padding(1, 0), style.Background(repoSidebarBackground(c.Theme()))).
					OnClick(func() { openSidebarRow(record, rowIdx) }).
					Children(func() {
						row := ui.Row().Style(style.Width(style.Fill), style.MinHeight(36), style.Padding(7, 9, 7, padL), style.Gap(6), style.Radius(8), style.Align(style.Center)).Style(colorMotion())
						styleSidebarCardRow(row, isActive)
						a.repoContextMenu(row, repoContextMenuOptions{
							path:       p,
							parentRepo: p,
							allowColor: isTopLevel,
							closeRepo:  requestClose,
						})
						row.Children(func() {
							th := c.Theme()
							// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							if isTopLevel {
								if tag, ok := a.repoColor(p); ok {
									// TODO(mygo 1.0): .Background(tag.color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									dot := ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(tag.color), style.NoShrink(true))
									if isActive {
										// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
										dot.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: tag.color.Alpha(0.24)}))
									}
								}
							} else if !isDockerRepoPath(p) {
								iconCol := style.Palette.TextMuted
								if isActive {
									iconCol = style.Palette.Text.Alpha(0.85)
								}
								ui.Icon(iconFolderGit).Style(style.Width(13), style.Height(13), style.TextColor(iconCol), style.NoShrink(true))
							}
							// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							if isDockerRepoPath(p) {
								// 类型标记只出现一次：名字已经说明是哪个容器。
								ui.Icon(iconContainer).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true)).Tooltip(tr("容器仓库"))
							}
							nameLbl := ui.Text(label).Style(style.FontSize(13), style.SingleLine(true), style.MinWidth(0), style.Grow(1)).Tooltip(repoLocationTooltip(p))
							if isActive {
								// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
								nameLbl.Style(style.FontWeight(600))
							}
							// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							if branchName != "" || branchStatus != "" {
								// 分支名可以被截断，状态标记不参与收缩：侧栏再窄也留得下状态。
								ui.Row().Style(style.Gap(3), style.Align(style.Center), style.NoShrink(true), style.MaxWidth(130)).Tooltip(tip).Children(func() {
									ui.Icon(iconGitBranch).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
									if branchName != "" {
										ui.Text(branchName).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0))
									}
									if branchStatus != "" {
										statusCol := style.Palette.TextMuted
										switch {
										case dirty:
											if th.Dark {
												statusCol = style.Palette.Warning
											} else {
												statusCol = style.Hex("#B45309")
											}
										case ahead > 0 || behind > 0:
											statusCol = rowAccent(th)
										}
										statusLbl := ui.Text(branchStatus).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(statusCol), style.SingleLine(true), style.NoShrink(true))
										if dirty || ahead > 0 || behind > 0 {
											// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
											statusLbl.Style(style.FontWeight(500))
										}
									}
								})
							}
							hovered := ui.NewSignal(false)
							focused := ui.NewSignal(false)
							item.Element().OnHover(hovered.Set)
							closeIconButton("close-repo:"+p, tr("关闭 ")+label).
								Style(ui.LiveOpacity(func() float32 {
									if hovered.Get() || focused.Get() {
										return 1
									}
									return 0
								})).
								OnFocus(focused.Set).OnClick(func() { requestClose(p) })

						})
					})
			})
		}).Select(selected).
			SelectionColor(style.Transparent).
			SelectionTextColor(style.Palette.Text).
			Reorder(reorder)
		a.repoListState.view = list
		a.repoListState.pending = true
		// Newly discovered repositories have no tab snapshot yet.
		if len(a.found) > 0 {
			c.Post(func() {
				if a.repoListState.view == list && list.Valid() {
					a.refreshVisibleSummaryRange()
				}
			})
		}
		list.Key("repositories").Style(style.Grow(1), style.MinHeight(0), style.Gap(0), style.Padding(0, 8)).
			TrackScroll(a.repoListState.scroll).
			OnChange(func() {
				want := selected.Peek()
				curActive := ""
				if tab := a.activeTab(); tab != nil && !a.showBoard && !a.annual.open {
					curActive = tab.path
				}
				for i, row := range rows {
					if row.path != want {
						continue
					}
					if row.path == curActive && a.repoSel == i {
						return
					}
					openSidebarRow(row, i)
					return
				}
			})
	})
}

func (a *app) sidebarColorFilterBar(usedColors []repoColorTag, hasUntagged bool) {
	applyFilter := func(next string) {
		a.repoColorFilter = next
		a.bumpRepoFilterRev()

	}
	curFilter := func() string {
		_ = a.repoFilterRevision()
		return a.repoColorFilter
	}
	curGrouped := func() bool {
		_ = a.repoFilterRevision()
		return a.repoGroupByColor
	}
	ui.Row().Style(style.Width(style.Fill), style.Padding(0, 12, 6, 12), style.Gap(4), style.Align(style.Start), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(3), style.Wrap(true), style.Align(style.Center)).Children(func() {
			allActive := func() bool { return curFilter() == "" }
			allBtn := ui.ButtonBase().Key("color-filter-all").
				Role(ui.RoleToggleButton).
				Label(tr("全部")).
				Checked(allActive).
				Style(
					style.Height(22), style.Padding(0, 8), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer),
					style.Background(func() style.Color {
						if allActive() {
							return style.Palette.SurfaceHover
						}
						return style.Transparent
					}),
					style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.6))),
				).
				Style(colorMotion())
			allBtn.Children(func() {
				ui.Text(tr("全部")).Style(
					style.FontSize(12),
					style.SingleLine(true),
					style.TextColor(func() style.Color {
						if allActive() {
							return style.Palette.Text
						}
						return style.Palette.TextMuted
					}),
					style.FontWeight(func() style.Weight {
						if allActive() {
							return 500
						}
						return 400
					}),
				)
			})
			allBtn.OnClick(func() {
				applyFilter("")
			})
			for _, tag := range usedColors {
				tag := tag
				active := func() bool { return curFilter() == tag.id }
				dotBtn := ui.ButtonBase().Key("color-filter-"+tag.id).
					Role(ui.RoleToggleButton).
					Label(tr(tag.label)).
					Tooltip(tr(tag.label)).
					Checked(active).
					Style(
						style.Width(22), style.Height(22), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer),
						style.Background(func() style.Color {
							if active() {
								return style.Palette.SurfaceHover
							}
							return style.Transparent
						}),
						style.BorderWidth(func() float32 {
							if active() {
								return 1.5
							}
							return 0
						}),
						style.BorderColor(func() style.Color {
							if active() {
								return tag.color.Alpha(0.65)
							}
							return style.Transparent
						}),
						style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.6))),
					).
					Style(colorMotion())
				dotBtn.Children(func() {
					ui.Box().Style(style.Width(9), style.Height(9), style.Radius(4.5), style.Background(tag.color), style.NoShrink(true))
				})
				dotBtn.OnClick(func() {
					if a.repoColorFilter == tag.id {
						applyFilter("")
					} else {
						applyFilter(tag.id)
					}
				})
			}
			if hasUntagged {
				active := func() bool { return curFilter() == repoColorFilterUntagged }
				untaggedBtn := ui.ButtonBase().Key("color-filter-untagged").
					Role(ui.RoleToggleButton).
					Label(tr("无标签")).
					Tooltip(tr("无标签")).
					Checked(active).
					Style(
						style.Width(22), style.Height(22), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer),
						style.Background(func() style.Color {
							if active() {
								return style.Palette.SurfaceHover
							}
							return style.Transparent
						}),
						style.BorderWidth(func() float32 {
							if active() {
								return 1.5
							}
							return 0
						}),
						style.BorderColor(func() style.Color {
							if active() {
								return style.Palette.TextMuted.Alpha(0.55)
							}
							return style.Transparent
						}),
						style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.6))),
					).
					Style(colorMotion())
				untaggedBtn.Children(func() {
					ui.Box().Style(
						style.Width(9), style.Height(9), style.Radius(4.5), style.BorderWidth(1.5), style.NoShrink(true),
						style.BorderColor(func() style.Color {
							if active() {
								return style.Palette.Text
							}
							return style.Palette.TextMuted.Alpha(0.65)
						}),
					)
				})
				untaggedBtn.OnClick(func() {
					if a.repoColorFilter == repoColorFilterUntagged {
						applyFilter("")
					} else {
						applyFilter(repoColorFilterUntagged)
					}
				})
			}
		})
		ui.Show(func() bool { return curFilter() == "" }, func() {
			groupBtn := ui.ButtonBase().Key("group-repos-by-color").
				Role(ui.RoleToggleButton).
				Label(tr("按颜色分组")).
				Tooltip(tr("按颜色分组")).
				Checked(curGrouped).
				Style(
					style.Height(22), style.Padding(0, 8), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer),
					style.Background(func() style.Color {
						if curGrouped() {
							return style.Palette.Accent.Alpha(0.12)
						}
						return style.Transparent
					}),
					style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.6))),
					style.Pressed(style.Background(style.Palette.SurfacePressed)),
				).
				Style(colorMotion())
			groupBtn.Children(func() {
				ui.Text(tr("分组")).Style(
					style.FontSize(12),
					style.SingleLine(true),
					style.TextColor(func() style.Color {
						if curGrouped() {
							return style.Palette.Accent
						}
						return style.Palette.TextMuted
					}),
					style.FontWeight(func() style.Weight {
						if curGrouped() {
							return 500
						}
						return 400
					}),
				)
			})
			groupBtn.OnClick(func() {
				a.repoGroupByColor = !a.repoGroupByColor
				a.bumpRepoFilterRev()
				a.queueSession()

			})
		})
	})
}

func (a *app) sidebarWorktreeOwnership(items []string) (map[string]bool, map[string]string, map[string][]repoWorktree) {
	worktrees := make(map[string][]repoWorktree, len(items))
	inAnyWorktree := map[string]bool{}
	for _, p := range items {
		wts := a.repoWorktrees(p)
		worktrees[p] = wts
		for _, wt := range wts {
			inAnyWorktree[wt.path] = true
		}
	}
	topLevel := make(map[string]bool, len(items))
	ownerOf := make(map[string]string, len(items))
	claimed := make(map[string]bool, len(items))
	claim := func(p string) {
		topLevel[p] = true
		claimed[p] = true
		ownerOf[p] = p
		for _, wt := range worktrees[p] {
			if !claimed[wt.path] {
				claimed[wt.path] = true
				ownerOf[wt.path] = p
			}
		}
	}
	for _, p := range items {
		if !inAnyWorktree[p] {
			claim(p)
		}
	}
	for _, p := range items {
		if !claimed[p] {
			claim(p)
		}
	}
	return topLevel, ownerOf, worktrees
}

type sidebarRepoPlan struct {
	filter       string
	searchQuery  string
	items        []string
	visibleItems []string
	rows         []sidebarRow
	usedColors   []repoColorTag
	hasUntagged  bool
	grouped      bool
}

func (a *app) buildSidebarRepoPlan(sanitizeFilter bool) sidebarRepoPlan {
	items := a.repoItems()
	searchQuery := strings.TrimSpace(a.sidebarRepoSearch)
	if len(a.repoColors) == 0 || len(items) == 0 {
		if sanitizeFilter {
			a.repoColorFilter = ""
		}
		visibleItems := items
		rows := a.sidebarRows(items)
		if searchQuery != "" {
			visibleItems, rows = filterSidebarRowsByQuery(a.foundFrom, visibleItems, rows, searchQuery)
		}
		return sidebarRepoPlan{
			searchQuery:  searchQuery,
			items:        items,
			visibleItems: visibleItems,
			rows:         rows,
		}
	}
	topLevel, ownerOf, worktrees := a.sidebarWorktreeOwnership(items)
	groups := buildRepoGroups(items)
	usedColors, hasUntagged := a.repoColorStats(items, topLevel, groups)
	filter := a.repoColorFilter
	if filter == repoColorFilterUntagged {
		if !hasUntagged || len(usedColors) == 0 {
			filter = ""
		}
	} else if filter != "" && !slices.ContainsFunc(usedColors, func(tag repoColorTag) bool { return tag.id == filter }) {
		filter = ""
	}
	if sanitizeFilter {
		a.repoColorFilter = filter
	}
	visibleItems := a.visibleRepoItemsWith(items, topLevel, ownerOf, groups, usedColors, hasUntagged, filter)
	rows := buildSidebarRows(visibleItems, topLevel, worktrees)
	grouped := filter == "" && searchQuery == "" && a.repoGroupByColor && len(usedColors) > 0
	if grouped {
		groupRoots := make(map[string]bool, len(groups))
		for _, g := range groups {
			groupRoots[g.root] = true
		}
		a.markColorGroupStarts(rows, groupRoots)
	}
	if searchQuery != "" {
		visibleItems, rows = filterSidebarRowsByQuery(a.foundFrom, visibleItems, rows, searchQuery)
	}
	return sidebarRepoPlan{
		items:        items,
		visibleItems: visibleItems,
		filter:       filter,
		searchQuery:  searchQuery,
		rows:         rows,
		usedColors:   usedColors,
		hasUntagged:  hasUntagged,
		grouped:      grouped,
	}
}

func (a *app) sidebarRenderedRows() []sidebarRow {
	return a.buildSidebarRepoPlan(false).rows
}

func (a *app) visibleRepoItems() []string {
	items := a.repoItems()
	if len(a.repoColors) == 0 || len(items) == 0 {
		return items
	}
	topLevel, ownerOf, _ := a.sidebarWorktreeOwnership(items)
	groups := buildRepoGroups(items)
	usedColors, hasUntagged := a.repoColorStats(items, topLevel, groups)
	return a.visibleRepoItemsWith(items, topLevel, ownerOf, groups, usedColors, hasUntagged, a.repoColorFilter)
}

func (a *app) visibleRepoItemsWith(items []string, topLevel map[string]bool, ownerOf map[string]string, groups []repoGroup, usedColors []repoColorTag, hasUntagged bool, filter string) []string {
	if filter == "" {
		if a.repoGroupByColor && len(usedColors) > 0 {
			return a.groupReposByColorWith(items, ownerOf, groups)
		}
		return items
	}
	if filter == repoColorFilterUntagged {
		if len(usedColors) == 0 || !hasUntagged {
			return items
		}
	} else if !slices.ContainsFunc(usedColors, func(tag repoColorTag) bool { return tag.id == filter }) {
		return items
	}
	visibleRoots := make(map[string]bool, len(groups))
	for _, g := range groups {
		if !topLevel[g.root] {
			continue
		}
		if filter == repoColorFilterUntagged {
			if _, ok := a.repoColor(g.root); !ok {
				visibleRoots[g.root] = true
			}
		} else if a.repoColors[g.root] == filter {
			visibleRoots[g.root] = true
		}
	}
	visible := make([]string, 0, len(items))
	for _, g := range groups {
		rootVisible := visibleRoots[g.root] || (!topLevel[g.root] && visibleRoots[ownerOf[g.root]])
		if rootVisible {
			visible = append(visible, g.root)
		}
		for _, child := range g.children {
			if topLevel[child] {
				if rootVisible {
					visible = append(visible, child)
				}
			} else if visibleRoots[ownerOf[child]] {
				visible = append(visible, child)
			}
		}
	}
	return visible
}

// sidebarRow 是侧栏列表里的一行：仓库本身（worktree 为 nil）或工作树子行。
type sidebarRow struct {
	path             string
	parentRepo       string
	worktree         *repoWorktree
	repo             int // visibleItems 里的下标，工作树行指向它所属的仓库
	startsColorGroup bool
	afterWorktree    bool
}

// sidebarRows 摊平仓库列表：每个仓库后面跟它的工作树子行。
// 同一个 Git 仓库家族只选定唯一的展示父级（优先主工作树，其次列表里最靠前的项），
// 避免两个已打开的兄弟工作树互相把对方标成子行而一起消失。
// 先在完整仓库列表上确定归属，再按 items 筛选，防止筛选掉父仓库后把工作树误显示为普通仓库。
func (a *app) sidebarRows(items []string) []sidebarRow {
	fullItems := items
	if all := a.repoItems(); len(all) > 0 {
		fullItems = all
	}
	topLevel, _, worktrees := a.sidebarWorktreeOwnership(fullItems)
	return buildSidebarRows(items, topLevel, worktrees)
}

func buildSidebarRows(items []string, topLevel map[string]bool, worktrees map[string][]repoWorktree) []sidebarRow {
	rows := make([]sidebarRow, 0, len(items))
	prevWorktree := false
	for i, p := range items {
		if !topLevel[p] {
			continue
		}
		rows = append(rows, sidebarRow{repo: i, path: p, parentRepo: p, afterWorktree: prevWorktree})
		prevWorktree = false
		for _, wt := range worktrees[p] {
			wt := wt
			rows = append(rows, sidebarRow{repo: i, path: wt.path, parentRepo: p, worktree: &wt})
			prevWorktree = true
		}
	}
	return rows
}

func (a *app) markColorGroupStarts(rows []sidebarRow, groupRoots map[string]bool) {
	hasPrev := false
	prevColor := -1
	for i := range rows {
		rec := &rows[i]
		if rec.worktree == nil && groupRoots[rec.path] {
			curColor := repoColorIndex(a.repoColors[rec.path])
			if hasPrev && curColor != prevColor {
				rec.startsColorGroup = true
			}
			prevColor = curColor
			hasPrev = true
		}
	}
}

// repoWorktrees 返回仓库的工作树：已打开且加载完成的标签页直接取它的，否则复用后台摘要。
func (a *app) repoWorktrees(path string) []repoWorktree {
	for _, tab := range a.tabs {
		if tab.path == path && tab.loaded {
			return tab.worktrees
		}
	}
	a.summaryMu.Lock()
	s, ok := a.repoSummaries[path]
	a.summaryMu.Unlock()
	if ok {
		return s.worktrees
	}
	return nil
}

func (a *app) tabIndex(path string) int {
	for i, tab := range a.tabs {
		if tab.path == path {
			return i
		}
	}
	return -1
}

// repoIndexes 把列表行号换回仓库下标：抓住工作树子行拖动等于拖动它所属的仓库。
func repoIndexes(rows []sidebarRow, indexes []int) []int {
	out := make([]int, 0, len(indexes))
	for _, i := range indexes {
		if i >= 0 && i < len(rows) {
			out = append(out, rows[i].repo)
		}
	}
	return out
}

func repoIndexAt(rows []sidebarRow, at, count int) int {
	if at >= 0 && at < len(rows) {
		return rows[at].repo
	}
	return count
}

// sidebarWorktreeRow 画一个工作树子行：比它所属的仓库低一层，左侧带归属竖线与分支图标，
// 后面是改动标记与锁定 / 可清理图标，点开这个目录。
func (a *app) sidebarWorktreeRow(p string, wt repoWorktree, padL float32, isActive bool, menuOpts repoContextMenuOptions) {
	c := ui.Current()
	th := c.Theme()
	var dirty bool
	if wt.prunable == "" {
		_, dirty, _, _ = a.repoStatus(p)
	}
	tip := p
	if wt.prunable != "" {
		tip = p + "\n" + tr("目录已不存在，可清理")
	} else if isTempWorktreePath(p) {
		tip = p + "\n" + tr("临时目录")
	}
	railCol := style.RGBA(15, 23, 42, 0.16)
	if th.Dark {
		railCol = style.RGBA(255, 255, 255, 0.16)
	}
	if tag, ok := a.repoColor(menuOpts.parentRepo); ok {
		if isActive {
			railCol = tag.color.Alpha(0.65)
		} else {
			railCol = tag.color.Alpha(0.38)
		}
	} else if isActive {
		railCol = rowAccent(th).Alpha(0.55)
	}
	railX := max(float32(6), padL-12)
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	row := ui.Row().Style(style.Width(style.Fill), style.MinHeight(28), style.Padding(5, 9, 5, padL), style.Gap(5), style.Radius(8), style.Align(style.Center)).Style(colorMotion())
	styleSidebarCardRow(row, isActive)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		p.Fill(ui.Rect{X: r.X + railX, Y: r.Y + 4, W: 1.5, H: max(0, r.H-8)}, railCol, 0.75)
	})
	a.repoContextMenu(row, menuOpts)
	row.Children(func() {
		iconCol := style.Palette.TextMuted.Alpha(0.8)
		if wt.prunable != "" {
			iconCol = style.Palette.TextMuted.Alpha(0.6)
		} else if isActive {
			iconCol = style.Palette.Text.Alpha(0.85)
		}
		ui.Icon(iconGitBranch).Style(style.Width(12), style.Height(12), style.TextColor(iconCol), style.NoShrink(true))
		label := ui.Text(worktreeRowLabel(wt)).Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0), style.Grow(1)).Tooltip(tip)
		if wt.prunable != "" {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			label.Style(style.TextColor(style.Palette.TextMuted))
		} else if isActive {
			// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
			label.Style(style.FontWeight(600))
		} else {
			label.Style(style.TextColor(style.Palette.Text.Alpha(0.75)))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if status := sidebarBranchStatus(dirty, 0, 0); status != "" {
			statusCol := style.Palette.Warning
			if !th.Dark {
				statusCol = style.Hex("#B45309")
			}
			ui.Text(status).Style(style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(statusCol), style.SingleLine(true), style.NoShrink(true))
		}
		if wt.locked != "" {
			ui.Icon(iconLock).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true)).Tooltip(tr("已锁定"))
		}
		if wt.prunable != "" {
			ui.Icon(iconAlertCircle).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.Warning), style.NoShrink(true)).Tooltip(tr("目录已不存在，可清理"))
		}
	})
}

func listTheme() *ui.Theme {
	c := ui.Current()
	theme := *c.Theme()
	theme.Accent = theme.SurfacePressed
	theme.AccentText = theme.Text
	return &theme
}

func sidebarListTheme() *ui.Theme {
	c := ui.Current()
	theme := *c.Theme()
	// 保留 theme.Accent 供 MyGo 绘制拖拽排序时的插入提示线和圆点；
	// 选中行底色由 ListState.SelectionColor 控制，悬停态由 styleSidebarCardRow 绘制。
	theme.InactiveAccent = paletteForTheme(&theme).activeRowBg
	theme.SurfaceHover = style.Transparent
	theme.AccentText = theme.Text
	theme.Radius = 8
	// 细长轻透的滚动条落在列表右侧 8px 留白里，避免压住圆角卡片边缘。
	theme.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 8,
		ThumbWidth: 3,
		MinLength:  28,
		Hover:      theme.ScrollbarStyle.Hover,
		Active:     theme.ScrollbarStyle.Active,
	}
	return &theme
}

func styleSidebarCardRow(row ui.Element, isActive bool) {
	row.Style(style.BorderWidth(1), style.BorderColor(style.Transparent))
	if !isActive {
		row.Style(style.Hover(style.Background(style.LightDark(
			style.RGBA(15, 23, 42, 0.045), style.RGBA(255, 255, 255, 0.05),
		))))
		return
	}
	pal := paletteForTheme(ui.Current().Theme())
	row.Style(
		style.Background(pal.activeRowBg),
		style.BorderColor(style.LightDark(style.RGBA(15, 23, 42, 0.09), style.RGBA(255, 255, 255, 0.10))),
		style.Shadow(
			style.BoxShadow{Y: 1, Blur: 3, Color: style.LightDark(style.RGBA(15, 23, 42, 0.06), style.RGBA(0, 0, 0, 0.28))},
			style.BoxShadow{Y: 1, Inset: true, Color: style.LightDark(style.RGBA(255, 255, 255, 0.9), style.RGBA(255, 255, 255, 0.07))},
		),
	)
}

func (a *app) hasTabPath(path string) bool {
	for _, t := range a.tabs {
		if t.path == path {
			return true
		}
	}
	return false
}

type repoContextMenuOptions struct {
	path         string
	parentRepo   string
	worktree     *repoWorktree
	allowColor   bool
	closeRepo    func(string)
	removeRecent func()
}

// repoContextMenu 用无样式菜单基座绘制仓库右键菜单，使顶层仓库可在一级菜单
// 顶部直接横排选择颜色标签（类似 macOS 访达），同时保持工作树与嵌套仓库视觉一致。
func (a *app) repoContextMenu(target ui.Element, opts repoContextMenuOptions) {
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	open := ui.NewSignal(false)
	m := ui.ContextMenuBase(target, open)
	m.Popup(func(panel ui.Element) {
		t := c.Theme()
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		panel.Style(style.MinWidth(196)).Style(style.Padding(5)).Style(style.Gap(1)).Style(style.Radius(10))
		pal := paletteForTheme(t)
		dotHoverBg := style.RGBA(15, 23, 42, 0.08)
		dotEdge := style.RGBA(0, 0, 0, 0.16)
		if t.Dark {
			panel.Style(style.Background(pal.menuPanelBg)).
				Style(style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, 0.12))).
				Style(style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: style.RGBA(0, 0, 0, 0.45)})).
				Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: style.RGBA(0, 0, 0, 0.28)}))
			dotHoverBg = style.RGBA(255, 255, 255, 0.10)
			dotEdge = style.RGBA(255, 255, 255, 0.18)
		} else {
			panel.Style(style.Background(pal.menuPanelBg)).
				Style(style.BorderWidth(1), style.BorderColor(style.RGBA(15, 23, 42, 0.12))).
				Style(style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: style.RGBA(0, 0, 0, 0.14)})).
				Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: style.RGBA(0, 0, 0, 0.08)}))
		}

		// sidebarListTheme 将 AccentText 改为 Text 以适配浅色选中行底色；
		// 菜单高亮使用主主题的强调色与前景配对，避免蓝底黑字。
		focusTheme := ui.LightTheme()
		if t.Dark {
			focusTheme = ui.DarkTheme()
		}
		menuItem := func(label string, action func()) {
			item := m.Item().Label(label).Style(style.Width(style.Fill), style.Padding(5, 10), style.Radius(6),
				style.Align(style.Center), style.Cursor(style.CursorPointer),
				style.Focused(style.Background(focusTheme.Accent), style.TextColor(focusTheme.AccentText)),
			).OnClick(action)
			item.Children(func() { ui.Text(label).Style(style.FontSize(13), style.SingleLine(true)) })
		}
		menuSep := func() {
			// TODO(mygo 1.0): .Background(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(4, 6), style.Background(style.Palette.Border.Alpha(0.55)))
		}

		p := opts.path
		if opts.worktree != nil && opts.worktree.prunable != "" {
			menuItem(tr("清理失效记录"), func() {
				a.runPruneWorktreeRecord(opts.parentRepo, p)
			})
			menuSep()
			menuItem(tr("复制路径"), func() {
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				c.WriteClipboard(repoCopyPath(p))
				c.Toast(tr("已复制路径"))
			})
			return
		}

		if opts.allowColor {
			currentColor := a.repoColors[p]
			m.Group(func(group ui.Element) {
				// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
				group.Style(style.Width(style.Fill)).Style(style.Padding(4, 6)).Style(style.Gap(4)).Style(style.Align(style.Center)).
					Style(style.Justify(style.SpaceBetween)).Label(tr("标签颜色"))
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, tag := range repoColorTags {
					selected := currentColor == tag.id
					// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Size is an attribute now: put s.Width(…), s.Height(…) in the element's Style, given a signal or a function of the state
					dot := m.Item().Role(ui.RoleMenuItemRadio).Checked(selected).Label(tr(tag.label)).Tooltip(tr(tag.label)).
						Style(style.Width(22), style.Height(22), style.Radius(11), style.Align(style.Center), style.Justify(style.Center),
							style.Cursor(style.CursorPointer), colorMotion(), style.BorderWidth(1), style.BorderColor(style.Transparent),
							style.Hover(style.Background(dotHoverBg), style.BorderColor(tag.color.Alpha(0.45))),
						)
					if selected {
						dot.Style(style.BorderWidth(1.5), style.BorderColor(style.Palette.Text.Alpha(0.75)),
							style.Background(tag.color.Alpha(0.12)), style.Hover(style.Background(tag.color.Alpha(0.22))))
					}
					dot.Children(func() {
						// TODO(mygo 1.0): .Background(tag.color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(style.Width(14), style.Height(14), style.Radius(7), style.Background(tag.color), style.BorderWidth(0.75), style.BorderColor(dotEdge), style.NoShrink(true))
					})
					dot.OnClick(func() {
						if selected {
							a.setRepoColor(p, "")
						} else {
							a.setRepoColor(p, tag.id)
						}
					})
				}
			})
			menuSep()
		}

		if isDockerRepoPath(p) {
			menuItem(tr("进入容器终端"), func() {
				a.enterDockerTerminal(p)
			})
		} else {
			revealName := "在访达中显示"
			if runtime.GOOS == "windows" {
				revealName = "在资源管理器中显示"
			} else if runtime.GOOS != "darwin" {
				revealName = "在文件管理器中显示"
			}
			menuItem(tr(revealName), func() {
				if err := revealInFileManager(p); err != nil {
					a.setBanner("定位失败: "+err.Error(), p)
				}
			})
			menuItem(a.openEditorMenuLabel(), func() {
				if err := a.openInEditor(p); err != nil {
					a.setBanner("打开失败: "+err.Error(), p)
				}
			})
			menuItem(a.openTerminalMenuLabel(), func() {
				if err := a.openInTerminal(p); err != nil {
					a.setBanner("打开终端失败: "+err.Error(), p)
				}
			})
			if strings.TrimSpace(a.cliAgent) != "" {
				menuItem(a.openCLIAgentMenuLabel(), func() {
					if err := a.openInCLIAgent(p); err != nil {
						a.setBanner("打开失败: "+err.Error(), p)
					}
				})
			}
		}

		copyLabel := tr("复制路径")
		if isDockerRepoPath(p) {
			copyLabel = tr("复制容器内路径")
		}
		menuItem(copyLabel, func() {
			c.WriteClipboard(repoCopyPath(p))
			c.Toast(tr("已复制路径"))
		})

		if opts.removeRecent != nil {
			menuSep()
			menuItem(tr("从最近列表中移除"), func() {
				opts.removeRecent()
			})
			return
		}

		if opts.worktree != nil {
			menuSep()
			menuItem(tr("移除工作树…"), func() {
				a.openWorktreeRemoveModal(opts.parentRepo, *opts.worktree)
			})
			if a.tabIndex(p) >= 0 && opts.closeRepo != nil {
				menuItem(tr("关闭标签页"), func() {
					opts.closeRepo(p)
				})
			}
			return
		}

		if opts.closeRepo != nil {
			menuSep()
			menuItem(tr("关闭仓库"), func() {
				opts.closeRepo(p)
			})
		}
	})
}
