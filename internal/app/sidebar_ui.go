package app

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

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

func (a *app) emptyState(c *ui.Context) {
	t := c.Theme()
	canvasBg := ui.Hex("#F4F3EF")
	if t.Dark {
		canvasBg = ui.Hex("#111215")
	}
	wood := woodColor(t)
	glowAlpha := float32(0.08)
	if t.Dark {
		glowAlpha = 0.11
	}
	dotCol := ui.RGBA(15, 23, 42, 0.045)
	if t.Dark {
		dotCol = ui.RGBA(255, 255, 255, 0.032)
	}
	ui.Scroll(c).Grow(1).Background(canvasBg).Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.5, Y: 0.14},
			Radius: max(r.W*0.45, 320),
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: wood.Alpha(glowAlpha), At: 0},
				{Color: ui.Transparent, At: 1},
			},
		}, 0)
		const pitch = float32(24)
		for y := r.Y + 12; y < r.Y+r.H; y += pitch {
			for x := r.X + 12; x < r.X+r.W; x += pitch {
				p.Fill(ui.Rect{X: x, Y: y, W: 1.5, H: 1.5}, dotCol, 0.75)
			}
		}
	}).Children(func() {
		ui.Column(c).FillWidth().Padding(36, 40, 28, 40).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(480).MaxWidthPercent(100).Gap(18).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(28, 28).Radius(8).
						Background(wood.Alpha(0.12)).Border(1, wood.Alpha(0.28)).
						Center().Shrink(0).Children(func() {
						ui.Icon(c, iconTreeRings).Size(18, 18).TextColor(wood)
					})
					ui.Text(c, "Xylring").FontSize(26).Bold().LetterSpacing(-0.5)
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if ui.PrimaryButton(c.Key("import-empty"), "").Label(tr("导入仓库")).Children(func() {
						ui.Icon(c, iconFolderPlus).Size(16, 16)
						ui.Text(c, tr("导入仓库"))
					}).Clicked() {
						a.pickRepo()
					}
					if dockerReposSupported() {
						if ui.Button(c.Key("import-docker-empty"), tr("打开容器仓库…")).Clicked() {
							a.openDockerRepoDialog()
						}
					}
					if runtime.GOOS == "windows" {
						if ui.Button(c.Key("import-wsl-empty"), tr("导入 WSL 仓库")).Clicked() {
							a.pickWSLRepo()
						}
					}
					if a.activeTab() != nil || len(a.found) > 1 {
						if ui.Button(c.Key("return-open-repo"), tr("返回当前仓库")).Clicked() {
							a.showHome = false
						}
					}
				})
				if a.banner != "" && !a.bannerOnRecentVisible() {
					a.globalAlertBanner(c, nil)
				}
				a.gitNoticeCard(c)
				if len(a.recent) == 0 {
					return
				}
				ui.Column(c).Gap(6).FillWidth().Children(func() {
					ui.Text(c, tr("最近的仓库")).FontSize(12).TextColor(t.TextMuted).Padding(4, 2, 4, 2)
					if len(a.recent) > 8 {
						search := ui.SearchField(c.Key("search-recent"), &a.recentSearch).
							Placeholder(tr("查找最近仓库")).
							Label(tr("查找最近仓库")).
							Bind(&a.recentSearchInput).
							FillWidth().
							Margin(0, 0, 4, 0)
						if search.Submitted() {
							for _, p := range a.recent {
								if matchRecentRepo(p, a.recentSearch) {
									a.openRepo(p)
									break
								}
							}
						}
					} else {
						a.recentSearch = ""
					}
					forget := ""
					matches := 0
					for i, p := range a.recent {
						if !matchRecentRepo(p, a.recentSearch) {
							continue
						}
						matches++
						if a.recentRepoRow(c, i, p) {
							forget = p
						}
					}
					if a.recentSearch != "" && matches == 0 {
						emptyHint(c, "recent-empty", emptyHintProps{
							Icon:  iconSearch,
							Title: tr("未找到匹配的仓库"),
							Action: func() {
								if ui.Button(c.Key("recent-clear-search"), tr("清空搜索")).Clicked() {
									a.recentSearch = ""
								}
							},
						})
					}
					if forget != "" {
						a.forget(forget)
					}
				})
			})
		})
	})
}

func (a *app) recentRepoRow(c *ui.Context, i int, path string) bool {
	t := c.Theme()
	title := dockerRepoDisplayLabel(path, a.recent)
	row := ui.ButtonBase(c.Key(fmt.Sprintf("recent-%d", i))).Label(title).FillWidth().
		Padding(10, 12).Gap(10).Radius(12).Justify(ui.Start).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Transition(ui.ElementTransition{Animation: &uiSpring, Colors: true, Shadows: true})
	hovered := row.Hovered()
	pressed := row.Pressed()
	liftTarget := float32(0)
	if hovered && !pressed {
		liftTarget = -1.5
	}
	if liftY := row.AnimateTo("hover-lift", liftTarget, uiSpring); liftY != 0 {
		row.Translate(0, liftY)
	}
	if t.Dark {
		row.LinearGradient(ui.LinearGradient{From: ui.Hex("#1D2028"), To: ui.Hex("#171920"), Angle: 180}).
			InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, 0.06))
	} else {
		row.LinearGradient(ui.LinearGradient{From: ui.Hex("#FFFFFF"), To: ui.Hex("#FCFBF9"), Angle: 180}).
			InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, 0.95))
	}
	switch {
	case pressed:
		if t.Dark {
			row.Border(1, t.Accent.Alpha(0.55)).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.25))
		} else {
			row.Border(1, t.Accent.Alpha(0.45)).Shadow(0, 1, 2, 0, ui.RGBA(15, 23, 42, 0.05))
		}
	case hovered:
		if t.Dark {
			row.Border(1, t.Accent.Alpha(0.45)).
				Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.28)).
				Shadow(0, 10, 22, -4, ui.RGBA(0, 0, 0, 0.36))
		} else {
			row.Border(1, t.Accent.Alpha(0.45)).
				Shadow(0, 2, 4, 0, ui.RGBA(15, 23, 42, 0.06)).
				Shadow(0, 10, 22, -4, ui.RGBA(15, 23, 42, 0.10))
		}
	default:
		if t.Dark {
			row.Border(1, ui.RGBA(255, 255, 255, 0.08)).
				Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.20)).
				Shadow(0, 4, 12, -3, ui.RGBA(0, 0, 0, 0.24))
		} else {
			row.Border(1, ui.RGBA(15, 23, 42, 0.08)).
				Shadow(0, 1, 2, 0, ui.RGBA(15, 23, 42, 0.04)).
				Shadow(0, 4, 12, -3, ui.RGBA(15, 23, 42, 0.06))
		}
	}
	remove := false
	a.repoContextMenu(c, row, repoContextMenuOptions{
		path:       path,
		allowColor: true,
		removeRecent: func() {
			remove = true
		},
	})
	row.Children(func() {
		ui.Icon(c, iconFolder).Size(16, 16).TextColor(t.TextMuted).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				if tag, ok := a.repoColor(path); ok {
					ui.Box(c).Size(8, 8).Radius(4).Background(tag.color).Shrink(0)
				}
				ui.Text(c, title).SingleLine().MinWidth(0)
			})
			shown := homePath(path)
			sub := ui.Text(c, shown).FontSize(12).TextColor(t.TextMuted).SingleLine().MinWidth(0)
			// 路径看得全就不弹黑框；只有副行被裁掉时才把整条路径放上去。
			if hovered || row.Focused() {
				w, _ := c.MeasureText(0, ui.Span{Text: shown, Size: 12})
				if tip := cutTip(repoLocationTooltip(path), w, sub.Bounds().W); tip != "" {
					sub.Tooltip(tip)
				}
			}
			if a.banner != "" && a.bannerPath == path {
				ui.Text(c, trMessage(bannerWithoutLocation(a.banner, path))).FontSize(12).TextColor(t.Danger)
			}
		})
		if taskCount := a.boardRepoActiveCount(path); taskCount > 0 {
			ui.Row(c).Padding(2, 7).Gap(4).Radius(10).Background(t.Accent.Alpha(0.10)).
				AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Icon(c, iconKanban).Size(11, 11).TextColor(t.Accent).Shrink(0)
				ui.Text(c, fmt.Sprintf("%d", taskCount)).FontSize(11).FontWeight(600).
					FontFeatures("tnum").TextColor(t.Accent).SingleLine()
			})
		}
		closeBtn := closeIconButton(c, fmt.Sprintf("close-recent-%d", i), tr("关闭 ")+title)
		if hovered || row.Focused() || closeBtn.Hovered() || closeBtn.Focused() {
			closeBtn.Opacity(1)
		} else {
			closeBtn.Opacity(0.22)
		}
		if closeBtn.Clicked() {
			remove = true
		}
	})
	if remove {
		return true
	}
	if row.Clicked() {
		a.openRepo(path)
	}
	return false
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

func (a *app) toggleSidebar() {
	tab := a.activeTab()
	if !a.showBoard && !a.showHome && tab != nil && tab.contentTab == 0 && a.hasInspectDiff(tab) {
		if tab.diffMaximized {
			tab.diffMaximized = false
			a.sidebarHidden = false
			tab.diffSidebarPinned = true
			return
		}
		if a.sidebarHidden {
			a.sidebarHidden = false
			tab.diffSidebarPinned = true
		} else {
			tab.diffSidebarPinned = !tab.diffSidebarPinned
		}
		return
	}
	a.sidebarHidden = !a.sidebarHidden
}

func (a *app) repoSidebarVisible(winW float32, tab *repoTab) bool {
	if !a.showRepoSidebar() {
		return false
	}
	if !a.showBoard && tab != nil && tab.contentTab == 0 && a.hasInspectDiff(tab) {
		if tab.diffMaximized || !tab.diffSidebarPinned {
			return false
		}
	}
	return true
}

func (a *app) hasInspectBottom(tab *repoTab) bool {
	return tab != nil && (tab.inspecting != zeroHash || tab.comparison != nil || tab.worktree)
}

func (a *app) hasInspectDiff(tab *repoTab) bool {
	return a.hasInspectBottom(tab) && (tab.diffOpen || tab.comparison != nil)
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
		w = defaultInspectorWidth
	}
	if mainW > 0 {
		maxW := max(float32(240), mainW-280)
		w = max(float32(240), min(w, maxW))
	}
	return w
}

func (a *app) rightInspectorWidth(tab *repoTab, mainW float32) float32 {
	if !a.hasRightInspector(tab) {
		return 0
	}
	return a.inspectFilesPaneWidth(tab, mainW)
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

func repoSidebarBackground(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#141519")
	}
	return ui.Hex("#F7F6F3")
}

func (a *app) repoList(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().MinHeight(0).Background(repoSidebarBackground(t)).Padding(6, 8, 8, 8).Children(func() {
		a.sidebarBoardRow(c)
		ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.55)).Margin(2, 2, 8, 2).Shrink(0)
		a.sidebarRepoSection(c)
		if !a.showBoard {
			if tab := a.activeTab(); tab != nil && !tab.unavailable {
				a.ringStatusControl(c, tab, "sidebar-ring-settings")
			}
		}
	})
}

func (a *app) sidebarRepoSection(c *ui.Context) {
	active := ""
	if !a.showBoard {
		if tab := a.activeTab(); tab != nil {
			active = tab.path
		}
	}
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
		plan := a.buildSidebarRepoPlan(true)
		items := plan.items
		usedColors := plan.usedColors
		if len(usedColors) > 0 {
			a.sidebarColorFilterBar(c, usedColors, plan.hasUntagged)
		}
		visibleItems := plan.visibleItems
		rows := plan.rows
		grouped := plan.grouped
		a.repoSel = -1
		for i, row := range rows {
			if row.path == active {
				a.repoSel = i
				break
			}
		}
		a.repoListState.Selected = &a.repoSel
		a.repoListState.Key = func(i int) any { return rows[i].path }
		if c.Theme().Dark {
			a.repoListState.SelectionColor = ui.Hex("#21242D")
		} else {
			a.repoListState.SelectionColor = ui.Hex("#FFFFFF")
		}
		a.repoListState.SelectionTextColor = c.Theme().Text
		if a.repoColorFilter == "" && !grouped {
			a.repoListState.Reorder = func(dragged []int, to int) {
				a.reorderRepos(items, repoIndexes(rows, dragged), repoIndexAt(rows, to, len(items)))
			}
		} else {
			a.repoListState.Reorder = nil
		}
		closing := ""
		requestClose := func(p string) {
			closing = p
		}
		var list ui.Element
		ui.Themed(c.Key("sidebar-repo-theme"), sidebarListTheme(c)).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			list = ui.List(c.Key("repositories"), &a.repoListState, len(rows), func(i int) {
				record := rows[i]
				p := record.path
				tabIdx := a.tabIndex(p)
				level := repoNestLevel(visibleItems, visibleItems[record.repo])
				if record.worktree != nil {
					level++
				}
				padL := float32(9) + float32(level)*c.Theme().Space(4)
				if record.worktree != nil {
					parentRepo := record.parentRepo
					a.sidebarWorktreeRow(c, p, *record.worktree, padL, p == active, repoContextMenuOptions{
						path:       p,
						parentRepo: parentRepo,
						worktree:   record.worktree,
						closeRepo:  requestClose,
					})
					return
				}
				isActive := p == active
				label := repoListLabel(a.foundFrom, visibleItems, p)
				branch, dirty, ahead, behind := a.repoStatus(p)
				if tabIdx < 0 || !a.tabs[tabIdx].loaded {
					if !a.isRepoSummaryFresh(p) {
						a.ensureRepoSummary(p)
					}
				}
				branchName := sidebarBranchName(branch)
				branchStatus := sidebarBranchStatus(dirty, ahead, behind)
				tip := tr("当前分支：") + displayBranch(branch)
				if dirty {
					tip += tr("（工作区有未提交或未跟踪的代码）")
				}
				if record.startsColorGroup {
					// 分组间距接住按下事件，避免选中下方仓库。
					ui.Box(c).FillWidth().Height(10).Background(repoSidebarBackground(c.Theme())).AccessHidden(true).HandleInput(func(ev ui.InputEvent) bool {
						return ev.Kind == ui.InputPointerDown
					})
				}
				row := ui.Row(c).FillWidth().MinHeight(36).Padding(7, 9, 7, padL).Gap(6).Radius(8).
					AlignItems(ui.Center).Transition(colorMotion())
				styleSidebarCardRow(c, row, isActive)
				a.repoContextMenu(c, row, repoContextMenuOptions{
					path:       p,
					parentRepo: p,
					allowColor: level == 0,
					closeRepo:  requestClose,
				})
				row.Children(func() {
					th := c.Theme()
					if level == 0 {
						if tag, ok := a.repoColor(p); ok {
							dot := ui.Box(c).Size(8, 8).Radius(4).Background(tag.color).Shrink(0)
							if isActive {
								dot.Shadow(0, 0, 0, 2, tag.color.Alpha(0.24))
							}
						}
					}
					if isDockerRepoPath(p) {
						// 类型标记只出现一次：名字已经说明是哪个容器。
						ui.Icon(c, iconContainer).Size(12, 12).TextColor(th.TextMuted).Shrink(0).Tooltip(tr("容器仓库"))
					}
					nameLbl := ui.Text(c, label).FontSize(13).SingleLine().MinWidth(0).Grow(1).Tooltip(repoLocationTooltip(p))
					if isActive {
						nameLbl.FontWeight(600)
					}
					if branchName != "" || branchStatus != "" {
						// 分支名可以被截断，状态标记不参与收缩：侧栏再窄也留得下状态。
						ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).MaxWidth(130).Tooltip(tip).Children(func() {
							ui.Icon(c, iconGitBranch).Size(12, 12).TextColor(th.TextMuted)
							if branchName != "" {
								ui.Text(c, branchName).FontSize(11).TextColor(th.TextMuted).SingleLine().MinWidth(0)
							}
							if branchStatus != "" {
								statusCol := th.TextMuted
								switch {
								case dirty:
									if th.Dark {
										statusCol = th.Warning
									} else {
										statusCol = ui.Hex("#B45309")
									}
								case ahead > 0 || behind > 0:
									statusCol = rowAccent(th)
								}
								statusLbl := ui.Text(c, branchStatus).FontSize(11).FontFeatures("tnum").TextColor(statusCol).SingleLine().Shrink(0)
								if dirty || ahead > 0 || behind > 0 {
									statusLbl.FontWeight(500)
								}
							}
						})
					}
					closeBtn := closeIconButton(c, "close-repo:"+p, tr("关闭 ")+label)
					if row.Hovered() || isActive || closeBtn.Hovered() || closeBtn.Focused() {
						closeBtn.Opacity(1)
					} else {
						closeBtn.Opacity(0.18)
					}
					if closeBtn.Clicked() {
						requestClose(p)
					}
				})
			}).Grow(1).MinHeight(0).Gap(2)
		})
		if closing != "" {
			a.closeRepoTree(closing)
		} else if list.Changed() && a.repoSel >= 0 && a.repoSel < len(rows) {
			if wt := rows[a.repoSel].worktree; wt != nil {
				if wt.prunable != "" {
					a.openWorktreeRemoveModal(rows[a.repoSel].parentRepo, *wt)
				} else {
					a.openWorktreeRepo(rows[a.repoSel].parentRepo, *wt)
				}
			} else {
				a.openRoot(visibleItems[rows[a.repoSel].repo])
			}
		}
	})
}

func (a *app) sidebarColorFilterBar(c *ui.Context, usedColors []repoColorTag, hasUntagged bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(0, 4, 6, 4).Gap(4).AlignItems(ui.Start).Shrink(0).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(3).Wrap().AlignItems(ui.Center).Children(func() {
			allActive := a.repoColorFilter == ""
			allBtn := ui.ButtonBase(c.Key("color-filter-all")).
				Role(ui.RoleToggleButton).
				Label(tr("全部")).
				Checked(allActive).
				Height(22).
				Padding(0, 8).
				Radius(11).
				Center().
				Shrink(0).
				Cursor(ui.CursorPointer).
				Transition(colorMotion())
			if allActive {
				allBtn.Background(t.SurfaceHover)
			} else if allBtn.Hovered() {
				allBtn.Background(t.SurfaceHover.Alpha(0.6))
			}
			allBtn.Children(func() {
				col := t.TextMuted
				if allActive {
					col = t.Text
				}
				lbl := ui.Text(c, tr("全部")).FontSize(11).TextColor(col).SingleLine()
				if allActive {
					lbl.FontWeight(500)
				}
			})
			if allBtn.Clicked() {
				a.repoColorFilter = ""
			}
			for _, tag := range usedColors {
				active := a.repoColorFilter == tag.id
				dotBtn := ui.ButtonBase(c.Key("color-filter-"+tag.id)).
					Role(ui.RoleToggleButton).
					Label(tr(tag.label)).
					Tooltip(tr(tag.label)).
					Checked(active).
					Size(22, 22).
					Radius(11).
					Center().
					Shrink(0).
					Cursor(ui.CursorPointer).
					Transition(colorMotion())
				if active {
					dotBtn.Background(t.SurfaceHover).Border(1.5, tag.color.Alpha(0.65))
				} else if dotBtn.Hovered() {
					dotBtn.Background(t.SurfaceHover.Alpha(0.6))
				}
				dotBtn.Children(func() {
					ui.Box(c).Size(9, 9).Radius(4.5).Background(tag.color).Shrink(0)
				})
				if dotBtn.Clicked() {
					if active {
						a.repoColorFilter = ""
					} else {
						a.repoColorFilter = tag.id
					}
				}
			}
			if hasUntagged {
				active := a.repoColorFilter == repoColorFilterUntagged
				untaggedBtn := ui.ButtonBase(c.Key("color-filter-untagged")).
					Role(ui.RoleToggleButton).
					Label(tr("无标签")).
					Tooltip(tr("无标签")).
					Checked(active).
					Size(22, 22).
					Radius(11).
					Center().
					Shrink(0).
					Cursor(ui.CursorPointer).
					Transition(colorMotion())
				if active {
					untaggedBtn.Background(t.SurfaceHover).Border(1.5, t.TextMuted.Alpha(0.55))
				} else if untaggedBtn.Hovered() {
					untaggedBtn.Background(t.SurfaceHover.Alpha(0.6))
				}
				untaggedBtn.Children(func() {
					ringCol := t.TextMuted.Alpha(0.65)
					if active {
						ringCol = t.Text
					}
					ui.Box(c).Size(9, 9).Radius(4.5).Border(1.5, ringCol).Shrink(0)
				})
				if untaggedBtn.Clicked() {
					if active {
						a.repoColorFilter = ""
					} else {
						a.repoColorFilter = repoColorFilterUntagged
					}
				}
			}
		})
		if a.repoColorFilter == "" {
			groupBtn := ui.ButtonBase(c.Key("group-repos-by-color")).
				Role(ui.RoleToggleButton).
				Label(tr("按颜色分组")).
				Tooltip(tr("按颜色分组")).
				Checked(a.repoGroupByColor).
				Height(22).
				Padding(0, 8).
				Radius(11).
				Center().
				Shrink(0).
				Cursor(ui.CursorPointer).
				Transition(colorMotion())
			groupCol := t.TextMuted
			switch {
			case groupBtn.Pressed():
				groupBtn.Background(t.SurfacePressed)
			case a.repoGroupByColor:
				groupBtn.Background(t.Accent.Alpha(0.12))
				groupCol = t.Accent
			case groupBtn.Hovered():
				groupBtn.Background(t.SurfaceHover.Alpha(0.6))
			}
			groupBtn.Children(func() {
				lbl := ui.Text(c, tr("分组")).FontSize(11).TextColor(groupCol).SingleLine()
				if a.repoGroupByColor {
					lbl.FontWeight(500)
				}
			})
			if groupBtn.Clicked() {
				a.repoGroupByColor = !a.repoGroupByColor
				a.queueSession()
			}
		}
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
	items        []string
	visibleItems []string
	rows         []sidebarRow
	usedColors   []repoColorTag
	hasUntagged  bool
	grouped      bool
}

func (a *app) buildSidebarRepoPlan(sanitizeFilter bool) sidebarRepoPlan {
	items := a.repoItems()
	if len(a.repoColors) == 0 || len(items) == 0 {
		if sanitizeFilter {
			a.repoColorFilter = ""
		}
		return sidebarRepoPlan{
			items:        items,
			visibleItems: items,
			rows:         a.sidebarRows(items),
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
	grouped := filter == "" && a.repoGroupByColor && len(usedColors) > 0
	if grouped {
		groupRoots := make(map[string]bool, len(groups))
		for _, g := range groups {
			groupRoots[g.root] = true
		}
		a.markColorGroupStarts(rows, groupRoots)
	}
	return sidebarRepoPlan{
		items:        items,
		visibleItems: visibleItems,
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
	for i, p := range items {
		if !topLevel[p] {
			continue
		}
		rows = append(rows, sidebarRow{repo: i, path: p, parentRepo: p})
		for _, wt := range worktrees[p] {
			wt := wt
			rows = append(rows, sidebarRow{repo: i, path: wt.path, parentRepo: p, worktree: &wt})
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

// sidebarWorktreeRow 画一个工作树子行：比它所属的仓库低一层，主文案是分支，
// 后面是锁定 / 可清理两个图标，点开这个目录。
func (a *app) sidebarWorktreeRow(c *ui.Context, p string, wt repoWorktree, padL float32, isActive bool, menuOpts repoContextMenuOptions) {
	var dirty bool
	if wt.prunable == "" {
		_, dirty, _, _ = a.repoStatus(p)
		if !a.isRepoSummaryFresh(p) {
			a.ensureRepoSummary(p)
		}
	}
	tip := p
	if wt.prunable != "" {
		tip = p + "\n" + tr("目录已不存在，可清理")
	} else if isTempWorktreePath(p) {
		tip = p + "\n" + tr("临时目录")
	}
	row := ui.Row(c).FillWidth().MinHeight(28).Padding(5, 9, 5, padL).Gap(6).Radius(8).
		AlignItems(ui.Center).Transition(colorMotion())
	styleSidebarCardRow(c, row, isActive)
	a.repoContextMenu(c, row, menuOpts)
	row.Children(func() {
		th := c.Theme()
		label := ui.Text(c, worktreeRowLabel(wt)).FontSize(12).SingleLine().MinWidth(0).Grow(1).Tooltip(tip)
		if wt.prunable != "" {
			label.TextColor(th.TextMuted)
		} else if isActive {
			label.FontWeight(600)
		}
		if status := sidebarBranchStatus(dirty, 0, 0); status != "" {
			statusCol := th.Warning
			if !th.Dark {
				statusCol = ui.Hex("#B45309")
			}
			ui.Text(c, status).FontSize(12).FontWeight(600).FontFeatures("tnum").TextColor(statusCol).SingleLine().Shrink(0)
		}
		if wt.locked != "" {
			ui.Icon(c, iconLock).Size(12, 12).TextColor(th.TextMuted).Shrink(0).Tooltip(tr("已锁定"))
		}
		if wt.prunable != "" {
			ui.Icon(c, iconAlertCircle).Size(12, 12).TextColor(th.Warning).Shrink(0).Tooltip(tr("目录已不存在，可清理"))
		}
	})
}

func listTheme(c *ui.Context) *ui.Theme {
	theme := *c.Theme()
	theme.Accent = theme.SurfacePressed
	theme.AccentText = theme.Text
	return &theme
}

func sidebarListTheme(c *ui.Context) *ui.Theme {
	theme := *c.Theme()
	// 保留 theme.Accent 供 MyGo 绘制拖拽排序时的插入提示线和圆点；
	// 选中行底色由 ListState.SelectionColor 控制，悬停态由 styleSidebarCardRow 绘制。
	if theme.Dark {
		theme.InactiveAccent = ui.Hex("#21242D")
	} else {
		theme.InactiveAccent = ui.Hex("#FFFFFF")
	}
	theme.SurfaceHover = ui.Transparent
	theme.AccentText = theme.Text
	theme.Radius = 8
	return &theme
}

func styleSidebarCardRow(c *ui.Context, row ui.Element, isActive bool) {
	th := c.Theme()
	if !isActive {
		row.Border(1, ui.Transparent)
		if row.Hovered() {
			if th.Dark {
				row.Background(ui.RGBA(255, 255, 255, 0.05))
			} else {
				row.Background(ui.RGBA(15, 23, 42, 0.045))
			}
		}
		return
	}
	if th.Dark {
		row.Background(ui.Hex("#21242D")).
			Border(1, ui.RGBA(255, 255, 255, 0.10)).
			Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.28)).
			InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, 0.07))
		return
	}
	row.Background(ui.Hex("#FFFFFF")).
		Border(1, ui.RGBA(15, 23, 42, 0.09)).
		Shadow(0, 1, 2, 0, ui.RGBA(15, 23, 42, 0.06)).
		InsetShadow(0, 1, 0, 0, ui.RGBA(255, 255, 255, 0.9))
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
func (a *app) repoContextMenu(c *ui.Context, target ui.Element, opts repoContextMenuOptions) {
	open := ui.Local(target, "repo-ctx-open", func() bool { return false })
	m := ui.ContextMenuBase(c, target, open)
	m.Popup(func(panel ui.Element) {
		t := c.Theme()
		panel.MinWidth(196).Padding(5).Gap(1).Radius(10)
		highlightBg := ui.Hex("#007AFF")
		dotHoverBg := ui.RGBA(15, 23, 42, 0.08)
		dotEdge := ui.RGBA(0, 0, 0, 0.16)
		if t.Dark {
			panel.Background(ui.Hex("#25272F")).
				Border(1, ui.RGBA(255, 255, 255, 0.12)).
				Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, 0.45)).
				Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.28))
			highlightBg = ui.Hex("#0A84FF")
			dotHoverBg = ui.RGBA(255, 255, 255, 0.10)
			dotEdge = ui.RGBA(255, 255, 255, 0.18)
		} else {
			panel.Background(ui.Hex("#FFFFFF")).
				Border(1, ui.RGBA(15, 23, 42, 0.12)).
				Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.14)).
				Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.08))
		}

		menuItem := func(label string) bool {
			item := m.Item().Label(label).FillWidth().Padding(5, 10).Radius(6).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Transition(colorMotion())
			fg := t.Text
			if item.Highlighted() {
				item.Background(highlightBg)
				fg = ui.Hex("#FFFFFF")
			}
			item.Children(func() {
				ui.Text(c, label).FontSize(13).TextColor(fg).SingleLine()
			})
			return item.Clicked()
		}
		menuSep := func() {
			ui.Box(c).FillWidth().Height(1).Margin(4, 6).Background(t.Border.Alpha(0.55))
		}

		p := opts.path
		if opts.worktree != nil && opts.worktree.prunable != "" {
			if menuItem(tr("清理失效记录")) {
				a.runPruneWorktreeRecord(opts.parentRepo, p)
			}
			menuSep()
			if menuItem(tr("复制路径")) {
				c.Services().WriteClipboard(repoCopyPath(p))
				c.Toast(tr("已复制路径"))
			}
			return
		}

		if opts.allowColor {
			currentColor := a.repoColors[p]
			m.Group(func(group ui.Element) {
				group.FillWidth().Padding(4, 6).Gap(4).AlignItems(ui.Center).
					Justify(ui.SpaceBetween).Label(tr("标签颜色"))
				for _, tag := range repoColorTags {
					selected := currentColor == tag.id
					dot := m.RadioItem(selected).
						Label(tr(tag.label)).
						Tooltip(tr(tag.label)).
						Size(22, 22).
						Radius(11).
						Center().
						Cursor(ui.CursorPointer).
						Transition(colorMotion())
					switch {
					case selected:
						dot.Border(1.5, t.Text.Alpha(0.75))
						if dot.Highlighted() {
							dot.Background(tag.color.Alpha(0.22))
						} else {
							dot.Background(tag.color.Alpha(0.12))
						}
					case dot.Highlighted():
						dot.Background(dotHoverBg).Border(1, tag.color.Alpha(0.45))
					default:
						dot.Border(1, ui.Transparent)
					}
					dot.Children(func() {
						ui.Box(c).Size(14, 14).Radius(7).Background(tag.color).Border(0.75, dotEdge).Shrink(0)
					})
					if dot.Clicked() {
						if selected {
							a.setRepoColor(p, "")
						} else {
							a.setRepoColor(p, tag.id)
						}
					}
				}
			})
			menuSep()
		}

		if isDockerRepoPath(p) {
			if menuItem(tr("进入容器终端")) {
				a.enterDockerTerminal(p)
			}
		} else {
			revealName := "在访达中显示"
			if runtime.GOOS == "windows" {
				revealName = "在资源管理器中显示"
			} else if runtime.GOOS != "darwin" {
				revealName = "在文件管理器中显示"
			}
			if menuItem(tr(revealName)) {
				if err := revealInFileManager(p); err != nil {
					a.setBanner("定位失败: "+err.Error(), p)
				}
			}
			if menuItem(tr("在终端中打开")) {
				if err := openInTerminal(p); err != nil {
					a.setBanner("打开终端失败: "+err.Error(), p)
				}
			}
			if menuItem(a.openEditorMenuLabel()) {
				if err := a.openInEditor(p); err != nil {
					a.setBanner("打开失败: "+err.Error(), p)
				}
			}
		}

		copyLabel := tr("复制路径")
		if isDockerRepoPath(p) {
			copyLabel = tr("复制容器内路径")
		}
		if menuItem(copyLabel) {
			c.Services().WriteClipboard(repoCopyPath(p))
			c.Toast(tr("已复制路径"))
		}

		if opts.removeRecent != nil {
			menuSep()
			if menuItem(tr("从最近列表中移除")) {
				opts.removeRecent()
			}
			return
		}

		if opts.worktree != nil {
			menuSep()
			if menuItem(tr("移除工作树…")) {
				a.openWorktreeRemoveModal(opts.parentRepo, *opts.worktree)
			}
			if a.tabIndex(p) >= 0 && opts.closeRepo != nil {
				if menuItem(tr("关闭标签页")) {
					opts.closeRepo(p)
				}
			}
			return
		}

		if opts.closeRepo != nil {
			menuSep()
			if menuItem(tr("关闭仓库")) {
				opts.closeRepo(p)
			}
		}
	})
}
