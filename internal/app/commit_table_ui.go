package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	prov "github.com/2fa0/xylring/internal/provenance"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) graphScreen() {
	tab := a.activeTab()
	hasDiff := a.hasInspectDiff(tab)
	onGraph := tab == nil || !a.isReviewMode(tab)
	exitingDiff := onGraph && tab != nil && a.lastGraphTabID == tab.id && a.lastGraphWasDiff && !hasDiff
	if onGraph {
		if exitingDiff {
			a.exitingDiffTabID = tab.id
		} else {
			a.exitingDiffTabID = 0
		}
	}

	main := func() {
		ws := ui.Column().Key("workspace-main").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
		ws.Children(func() {
			if tab != nil {
				a.globalAlertBanner(tab)
				if a.isReviewMode(tab) {
					a.lastGraphTabID = tab.id
					a.lastGraphWasDiff = true
					if !tab.unavailable {
						a.dockerWriteGuardBanner(tab)
						a.operationBanner(tab)
					}
					a.reviewScreen(tab)
					return
				}
				if !tab.unavailable {
					a.dockerWriteGuardBanner(tab)
					a.operationBanner(tab)
				}
				if tab.sourceMode {
					a.lastGraphTabID = tab.id
					a.lastGraphWasDiff = false
					ui.Column().Key(fmt.Sprintf("source-pane-%d", tab.id)).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
						a.sourceScreen(tab)
					})
					return
				}
				if hasDiff {
					if tab.comparison != nil {
						a.comparisonBanner(tab)
					}
					a.lastGraphTabID = tab.id
					a.lastGraphWasDiff = true
					a.inspectBottomPane(tab)
					a.maybeInspectOrCompare(tab)
					return
				}
			}
			if tab != nil {
				a.lastGraphTabID = tab.id
				a.lastGraphWasDiff = false
			} else {
				a.lastGraphTabID = 0
				a.lastGraphWasDiff = false
			}
			pane := ui.Column().Key("history-pane").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
			if !exitingDiff {
				pane.Style(historyPaneMotion())
			}
			pane.Children(func() {
				a.graphMain(false)
			})
		})
	}
	main()
}

func (a *app) graphMain(includeBottom bool) {
	tab := a.activeTab()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if tab == nil {
		ui.Box().Style(s.Grow(1))
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if tab.unavailable {
		ui.Column().Key("repo-unavailable").Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(12)).Children(func() {
			ui.Text(tr("仓库不可用")).Style(s.FontWeight(600), s.TextColor(s.Palette.Danger))
			ui.Text(trMessage(tab.err)).Style(s.FontSize(13), s.Width(s.Fill), s.MaxWidth(560))
			ui.Button(tr("重新检查")).Key("repo-retry").Disabled(tab.loading).OnClick(func() {
				a.reload(tab)
			})
		})
		return
	}
	if tab.comparison != nil {
		a.comparisonBanner(tab)
	}
	a.historyToolbar(tab)
	a.commitPane(tab, includeBottom)
	a.historyStatusBar(tab)
}

func historyProvenanceStats(tab *repoTab) (ai, human, unknown int) {
	if tab == nil {
		return 0, 0, 0
	}
	for _, cm := range tab.commits {
		switch tab.provenance.Get(cm.prov).Source() {
		case prov.Recorded, prov.Detected:
			ai++
		case prov.Human:
			human++
		default:
			unknown++
		}
	}
	return ai, human, unknown
}

type historyStatusKey struct {
	loaded, loading, hasMore, budgetPaused bool
	fetching, manualFetchBusy              bool
	commits, ai, human, unknown            int
	err, notice, fetchLabel, fetchTip      string
}

func (tab *repoTab) historyBudgetPaused() bool {
	budget := tab.historyBudget
	if budget == 0 {
		budget = historyMemoryStep
	}
	return tab.hasMore && len(tab.commits) > 0 && tab.historyBytes >= budget
}

func (a *app) historyStatusBar(tab *repoTab) {
	// live 每 16 ms 刷新，只有提交数据变化才需要重新统计。
	var statsRev uint64
	var statsCount, ai, human, unknown int
	statusKey := func() historyStatusKey {
		a.live()
		k := historyStatusKey{
			loaded:          tab.loaded,
			loading:         tab.loading,
			hasMore:         tab.hasMore,
			budgetPaused:    tab.historyBudgetPaused(),
			fetching:        tab.fetching,
			manualFetchBusy: tab.manualFetchBusy,
			commits:         len(tab.commits),
			err:             tab.err,
			notice:          tab.notice,
		}
		if k.loaded && !k.loading && k.commits > 0 {
			var rev uint64
			if tab.list.commitDataRev != nil {
				rev = tab.list.commitDataRev.Get()
			}
			if statsCount != k.commits || statsRev != rev {
				ai, human, unknown = historyProvenanceStats(tab)
				statsCount, statsRev = k.commits, rev
			}
			k.ai, k.human, k.unknown = ai, human, unknown
		}
		if !tab.unavailable && !isDockerRepoPath(tab.path) {
			if k.fetching || k.manualFetchBusy {
				k.fetchLabel = tr("正在获取…")
				k.fetchTip = tr("获取远程更新")
			} else if !tab.lastFetch.IsZero() {
				k.fetchLabel = fmt.Sprintf(tr("%s获取"), formatBoardRelativeTime(tab.lastFetch))
				k.fetchTip = tab.lastFetch.Local().Format("2006-01-02 15:04:05")
			} else {
				k.fetchLabel = tr("获取远程")
				k.fetchTip = tr("获取远程更新")
			}
		}
		return k
	}
	ui.Row().Key("history-status-bar").Style(
		s.Width(s.Fill), s.Height(26), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border.Alpha(0.55)),
		s.Background(s.Palette.Surface.Alpha(0.35)),
	).Children(func() {
		ui.DynamicOn(statusKey, func(k historyStatusKey) {
			if k.loaded && !k.loading && k.err == "" {
				ui.Row().Key("history-status-left").Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Textf(tr("%d 条提交"), k.commits).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					if k.budgetPaused {
						return
					}
					ui.Text("·").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted.Alpha(0.55)), s.NoShrink(true))
					if k.hasMore {
						ui.Row().Key("history-status-load-more").Style(
							s.Height(20), s.Padding(0, 6), s.Radius(4), s.Align(s.Center), s.NoShrink(true),
							s.Cursor(s.CursorPointer),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
						).Tooltip(tr("加载更多历史提交")).OnClick(func() {
							if !tab.canLoadHistory() {
								tab.historyBudget = max(tab.historyBudget, tab.historyBytes) + historyMemoryStep
								tab.notice = ""
							}
							a.loadMore(tab)
						}).Children(func() {
							ui.Text(tr("加载更多")).Style(s.FontSize(11.5), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.NoShrink(true))
						})
					} else {
						ui.Text(tr("已加载全部")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted.Alpha(0.75)), s.SingleLine(true), s.NoShrink(true))
					}
				})
			}
			// 读取错误已在空状态或表格页脚提供重试入口。
			if k.err == "" && k.notice != "" {
				ui.Text(trMessage(k.notice)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			} else {
				ui.Box().Style(s.Grow(1), s.MinWidth(0))
			}
			ui.Row().Key("history-status-right").Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				if k.loaded && !k.loading && k.commits > 0 && k.ai > 0 {
					pct := (k.ai*100 + k.commits/2) / k.commits
					ui.Row().Key("history-status-ai").Style(
						s.Height(20), s.Padding(0, 7), s.Radius(4), s.Align(s.Center), s.NoShrink(true),
						s.Cursor(s.CursorPointer),
						s.Background(s.Palette.Accent.Alpha(0.10)),
						s.Hover(s.Background(s.Palette.Accent.Alpha(0.18))),
					).Tooltip(fmt.Sprintf(tr("AI %d · 人工 %d · 未标记 %d"), k.ai, k.human, k.unknown)).OnClick(func() {
						a.openAnnual()
					}).Children(func() {
						ui.Textf(tr("AI %d%%"), pct).Style(s.FontSize(11), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.NoShrink(true))
					})
				}
				if k.fetchLabel != "" {
					busy := k.fetching || k.manualFetchBusy
					fetchBtn := ui.Row().Key("history-status-fetch").Style(
						s.Height(20), s.Padding(0, 7), s.Radius(4), s.Align(s.Center), s.NoShrink(true),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
					).Tooltip(k.fetchTip)
					if !busy {
						fetchBtn.Style(s.Cursor(s.CursorPointer)).OnClick(func() {
							a.quickFetch(tab)
						})
					}
					fetchBtn.Children(func() {
						color := s.Palette.TextMuted
						if busy {
							color = s.Palette.TextMuted.Alpha(0.75)
						}
						ui.Text(k.fetchLabel).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(color), s.SingleLine(true), s.NoShrink(true))
					})
				}
				ui.Row().Key("history-status-palette").Style(
					s.Height(20), s.Padding(0, 6), s.Radius(4), s.Align(s.Center), s.NoShrink(true),
					s.Cursor(s.CursorPointer),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6)),
					s.Background(s.Palette.Surface.Alpha(0.55)),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
				).Tooltip(tr("命令面板")).OnClick(func() {
					a.runCommandByID("command-palette")
				}).Children(func() {
					ui.Text(formatShortcutDisplay("CmdOrCtrl+K")).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
				})
			})
		})
	})
}

const dockedInspectorBreakpoint float32 = 1100

func (a *app) dockRightInspector(tab *repoTab, mainW float32) bool {
	return tab != nil && a.hasRightInspector(tab) && mainW >= dockedInspectorBreakpoint
}

func (a *app) commitPane(tab *repoTab, includeBottom bool) {
	if len(tab.commits) > 0 {
		a.dockerReconnectButton(tab)
	}
	if (tab.loading || tab.restorePending) && len(tab.commits) == 0 && tab.err == "" {
		busyBlock("history-loading", tr("正在读取提交图谱…"), "").Style(s.Grow(1))
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if tab.err != "" && len(tab.commits) == 0 {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(12)).Children(func() {
			ui.Text(trMessage(tab.err)).Style(s.TextColor(s.Palette.Danger), s.TextAlign(s.Center))
			if isDockerRepoPath(tab.path) {
				a.dockerReconnectButton(tab)
				ui.PrimaryButton(tr("重试")).Key("docker-retry-pane").Disabled(tab.loading).OnClick(func() {
					a.reload(tab)
				})
			}
			// 仓库读不出来是因为 Git 本身不可用时，这里直接给重试入口。
			if !a.gitReady() && !isDockerRepoPath(tab.path) {
				ui.PrimaryButton(tr("重新检测")).Key("git-retry-pane").Disabled(a.git.checking).OnClick(func() {
					a.checkGit(true)
				})
			}
			// Git 正常却读取失败时也要能就地重试，否则用户只能关掉标签再打开。
			if a.gitReady() && !isDockerRepoPath(tab.path) {
				ui.PrimaryButton(tr("重试")).Key("history-retry-pane").Disabled(tab.loading).OnClick(func() {
					a.reload(tab)
				})
			}
		})
		return
	}
	columns := a.commitColumns(tab)
	mainW := a.workspaceMainWidth()
	hasRight := a.hasRightInspector(tab)
	docked := a.dockRightInspector(tab, mainW)
	tableMainW := mainW
	if docked {
		inspectorW := a.inspectFilesPaneWidth(tab, mainW)
		tableMainW = max(float32(520), mainW-inspectorW)
	}
	syncCommitTableFlex(tab, tableMainW, columns, ui.Current())
	subjectColW := a.subjectColumnWidth(columns)
	hasRefsCol := slices.ContainsFunc(columns, func(col ui.TableColumn) bool {
		return col.ID == "refs"
	})
	hasProvCol := slices.ContainsFunc(columns, func(col ui.TableColumn) bool {
		return col.ID == "provenance"
	})
	var rightWidthSig *ui.Signal[float32]
	if hasRight && !docked {
		rightWidthSig = ui.NewSignal(a.inspectFilesPaneWidth(tab, mainW))
	}
	graph := func() {
		if a.win != nil {
			a.loadVisibleHistoryStats(tab)
		}
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		col := ui.Column().Key("commit-graph-host").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
		if a.exitingDiffTabID != tab.id {
			col.Style(commitGraphMotion(tab.id))
		}
		col.Children(func() {
			if tab.rows() == 0 && !tab.loading {
				a.commitListEmpty(tab).Style(s.Grow(1))
				return
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				if tab.query.term != "" {
					a.searchFilterBanner(tab)
				}
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
					ui.Themed(listTheme()).Key("commit-selection-theme").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
						a.mountCommitTable(tab, columns, subjectColW, hasRefsCol, hasProvCol)
					})
					a.commitScrollTopButton(tab, rightWidthSig)
				})
				a.commitTableFooter(tab)
			})
		})
	}
	if docked {
		leftW := tableMainW
		left := ui.NewSignal(leftW)
		ui.Split(left, func() {
			graph()
		}, func() {
			ui.Column().Key(fmt.Sprintf("inspect-docked-pane-%d", tab.id)).
				Style(s.Grow(1), s.MinWidth(240), s.MinHeight(0), s.Background(s.Palette.Surface)).
				Children(func() {
					a.inspectFilesPane(tab)
				})
		}).Reset(max(float32(520), mainW-defaultInspectorWidth)).
			Key(fmt.Sprintf("commit-inspect-split-%d", tab.id)).
			Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
		ui.Watch(left.Get, func(value, previous float32) {
			if mainW > 0 && value != previous && value != leftW {
				maxRight := max(float32(240), mainW-480)
				next := max(float32(240), min(mainW-value, maxRight))
				tab.inspectSplit = next
				a.inspectorWidth = next
				a.queueSession()
			}
		})
	} else if hasRight {
		ui.Column().Key(fmt.Sprintf("commit-pane-host-%d", tab.id)).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			graph()
			a.floatingRightInspector(tab, mainW, rightWidthSig)
		})
	} else {
		graph()
	}
}

func (a *app) clampFloatingInspectorWidth(tab *repoTab, desired, winW, fallbackMainW float32) float32 {
	avail := winW
	if avail > 0 && a.repoSidebarVisible(avail, tab) {
		split := a.repoSplit
		if split <= 0 {
			split = defaultSidebarWidth
		}
		avail -= split
	}
	if avail <= 0 {
		avail = fallbackMainW
	}
	if avail > 0 {
		maxW := max(float32(240), avail-280)
		return max(float32(240), min(desired, maxW))
	}
	return max(float32(240), desired)
}

func (a *app) floatingRightInspector(tab *repoTab, mainW float32, widthSig *ui.Signal[float32]) {
	c := ui.Current()
	t := c.Theme()
	drawer := ui.Column().Key(fmt.Sprintf("inspect-right-drawer-%d", tab.id)).
		Style(
			s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0),
			s.Width(func() s.Length {
				return s.Px(a.clampFloatingInspectorWidth(tab, widthSig.Get(), c.Size().Get().Width, mainW))
			}),
			s.ZIndex(15), s.Background(s.Palette.Background), s.Overflow(s.Clip),
		)
	if a.exitingDiffTabID != tab.id {
		drawer.Style(floatingInspectorMotion())
	}
	if t.Dark {
		drawer.Style(
			s.Shadow(
				s.BoxShadow{X: -1, Y: 0, Blur: 4, Spread: 0, Color: s.RGBA(0, 0, 0, 0.30)},
				s.BoxShadow{X: -10, Y: 0, Blur: 28, Spread: -6, Color: s.RGBA(0, 0, 0, 0.50)},
			),
		)
	} else {
		drawer.Style(
			s.Shadow(
				s.BoxShadow{X: -1, Y: 0, Blur: 4, Spread: 0, Color: s.RGBA(15, 23, 42, 0.06)},
				s.BoxShadow{X: -10, Y: 0, Blur: 28, Spread: -6, Color: s.RGBA(15, 23, 42, 0.14)},
			),
		)
	}
	drawer.Children(func() {
		var resizeFrom, resizeStartW float32
		resizing := ui.NewSignal(false)
		resizeHover := ui.NewSignal(false)
		ui.Box().Key(fmt.Sprintf("inspect-right-resize-handle-%d", tab.id)).
			Label(tr("调整详情面板宽度")).
			Tooltip(tr("拖拽调整宽度（双击恢复默认）")).
			Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(8),
				s.ZIndex(20), s.Cursor(s.CursorResizeEW),
				s.Align(s.Center), s.Justify(s.Center),
			).
			OnHover(resizeHover.Set).
			OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button != 0 {
						return
					}
					if ev.Clicks >= 2 {
						resizing.Set(false)
						tab.inspectSplit = 0
						a.inspectorWidth = 0
						a.queueSession()
						next := a.clampFloatingInspectorWidth(tab, defaultInspectorWidth, c.Size().Peek().Width, mainW)
						widthSig.Set(next)
						return
					}
					resizeFrom = ev.Window.X
					resizeStartW = a.clampFloatingInspectorWidth(tab, widthSig.Peek(), c.Size().Peek().Width, mainW)
					resizing.Set(true)
				case ui.PointerMove:
					if !resizing.Peek() {
						return
					}
					next := a.clampFloatingInspectorWidth(tab, resizeStartW+resizeFrom-ev.Window.X, c.Size().Peek().Width, mainW)
					tab.inspectSplit = next
					a.inspectorWidth = next
					widthSig.Set(next)
				case ui.PointerRelease, ui.PointerCancel:
					if !resizing.Peek() {
						return
					}
					resizing.Set(false)
					a.queueSession()
				}
			}).
			Children(func() {
				ui.Box().Style(
					s.Width(3), s.Height(36), s.Radius(1.5),
					s.Background(func() s.Color {
						if resizing.Get() {
							return s.Palette.Accent
						}
						if resizeHover.Get() {
							return s.Palette.TextMuted.Alpha(0.55)
						}
						return s.Transparent
					}),
				).IgnoreInput(true)
			})
		a.inspectFilesPane(tab)
	})
}

// commitListEmpty says why the graph has no rows, and how to widen a filter
// that hid them, instead of leaving one sentence in the middle of the pane.
func (a *app) commitListEmpty(tab *repoTab) ui.Element {
	p := emptyHintProps{
		Icon:  iconGitCommit,
		Title: tr("这个仓库还没有提交"),
	}
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case tab.query.term != "":
		p = emptyHintProps{
			Icon:  iconSearch,
			Title: tr("没有匹配的提交"),
			Action: func() {
				ui.Button(tr("退出筛选")).Key("empty-leave-search").OnClick(func() {
					a.leaveSearch(tab)
				})
			},
		}
	case tab.query.filePath != "":
		p = emptyHintProps{
			Icon:  iconHistory,
			Title: tr("这个文件在所选版本之前没有历史"),
		}
	case tab.query.ref != "" || tab.query.hideRemote:
		p = emptyHintProps{
			Icon:  iconGitBranch,
			Title: tr("当前范围没有提交"),
		}
	}
	return emptyHint("commits-empty", p)
}

func (a *app) searchFilterBanner(tab *repoTab) {
	c := ui.Current()
	th := c.Theme()
	// TODO(mygo 1.0): .Background(s.Palette.Accent.Alpha(0.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.Palette.Accent.Alpha(0.2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	ui.Row().Key(fmt.Sprintf("search-banner-%d", tab.id)).
		Style(s.Margin(0, 12, 6, 12), s.Padding(6, 12), s.Background(s.Palette.
			Accent.Alpha(0.08)), s.BorderWidth(1), s.BorderColor(s.Palette.
			Accent.Alpha(0.2)), s.Radius(th.Radius), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Style(a.enterIn(fmt.Sprintf("search-banner-%d", tab.id))).
		Children(func() {
			ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
			msg := fmt.Sprintf(tr("正在按%s筛选：“%s”"), tr(tab.query.kind), tab.query.term)
			ui.Text(msg).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.Grow(1), s.SingleLine(true))
		})
}

const commitScrollTopThreshold = 8

func (a *app) commitScrollTopButton(tab *repoTab, rightWidthSig *ui.Signal[float32]) {
	c := ui.Current()
	fallbackMainW := a.workspaceMainWidth()
	ui.Show(func() bool {
		if tab.list.scroll == nil {
			return false
		}
		_ = tab.list.scroll.Y()
		first, _ := tab.list.Visible()
		return first >= commitScrollTopThreshold && !tab.unavailable &&
			!a.isReviewMode(tab) && tab.rows() > 0 && !a.hasInspectDiff(tab)
	}, func() {
		bg := s.LightDark(s.Palette.Background, s.Palette.Surface)
		b := ui.ButtonBase().Key(fmt.Sprintf("commit-scroll-top-%d", tab.id)).
			Label(tr("回到顶部")).Tooltip(tr("回到顶部")).
			Style(s.Position(s.Absolute),
				s.Right(func() s.Length {
					if rightWidthSig == nil {
						return s.Px(18)
					}
					return s.Px(18 + a.clampFloatingInspectorWidth(tab, rightWidthSig.Get(), c.Size().Get().Width, fallbackMainW))
				}),
				s.Bottom(14), s.ZIndex(5),
				s.Width(30), s.Height(30), s.Radius(15), s.Align(s.Center), s.Justify(s.Center),
				s.NoShrink(true), s.Cursor(s.CursorPointer), a.enterIn(fmt.Sprintf("commit-scroll-top-%d", tab.id)),
				s.Background(bg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.TextColor(s.Palette.TextMuted),
				s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.Accent.Alpha(0.55)), s.TextColor(s.Palette.Accent)),
				s.Pressed(s.Background(s.Palette.SurfacePressed), s.BorderColor(s.Palette.Border), s.TextColor(s.Palette.Text)),
				s.Shadow(
					s.BoxShadow{Y: 2, Blur: 8, Color: s.LightDark(s.RGBA(15, 23, 42, 0.12), s.RGBA(0, 0, 0, 0.34))},
					s.BoxShadow{Y: 1, Inset: true, Color: s.LightDark(s.RGBA(255, 255, 255, 0.85), s.RGBA(255, 255, 255, 0.08))},
				),
			)
		b.Children(func() {
			ui.Icon(iconScrollTop).Style(s.Width(15), s.Height(15))
		})
		b.OnScroll(func(ev ui.ScrollEvent) bool {
			return tab.list.rows != nil && tab.list.rows.ScrollBy(ev.DY)
		})
		b.OnClick(func() {
			tab.list.ScrollTo(0, s.Start)
			tab.list.Focus()
		})
	})
}

func (a *app) commitTableFooter(tab *repoTab) {
	if tab == nil || len(tab.commits) == 0 {
		return
	}

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if tab.loading {
		// TODO(mygo 1.0): .Background(s.Palette.Surface.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		ui.Row().Key("commit-footer-loading").Style(s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(s.Palette.Surface.Alpha(0.6))).Style(a.enterIn("commit-footer-loading")).Children(func() {
			busyRow("history-footer-busy", tr("正在加载更多历史提交…"), "")
		})
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if tab.err == "" && tab.historyBudgetPaused() {
		// TODO(mygo 1.0): .Background(s.Palette.Surface.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key("commit-footer-budget").Style(s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(s.Palette.Surface.Alpha(0.6))).Children(func() {
			ui.Text(tr("还有更多历史")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			// TODO(mygo 1.0): this handler changes tab.historyBudget, tab.notice, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(tr("继续加载")).Key("history-continue").Style(s.NoShrink(true)).OnClick(func() {
				tab.historyBudget = max(tab.historyBudget, tab.historyBytes) + historyMemoryStep
				tab.notice = ""
				a.loadMore(tab)
			})
		})
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if tab.err != "" && len(tab.commits) > 0 {
		// TODO(mygo 1.0): .Background(s.Palette.Danger.Alpha(0.1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key("commit-footer-err").Style(s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(s.Palette.Danger.Alpha(0.1))).Children(func() {
			ui.Text(trMessage(tab.err)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			// TODO(mygo 1.0): this handler changes tab.err, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(tr("重试")).Key("history-retry").Style(s.NoShrink(true)).OnClick(func() {
				if tab.hasMore && tab.canLoadHistory() {
					a.loadMore(tab)
				} else {
					a.reload(tab)
				}
			})
		})
		return
	}
}

type commitRefBadge struct {
	kind    refKind
	name    string
	remotes []string
}

func groupCommitRefs(refs []refInfo, hideRemote bool) []commitRefBadge {
	var locals []string
	localRemotes := map[string][]string{}
	localSet := map[string]bool{}
	for _, ref := range refs {
		if ref.kind == refBranch {
			locals = append(locals, ref.name)
			localSet[ref.name] = true
		}
	}
	var standaloneRemotes []string
	var tags []string
	for _, ref := range refs {
		switch ref.kind {
		case refRemote:
			if hideRemote {
				continue
			}
			remote, local, ok := strings.Cut(ref.name, "/")
			if ok && local != "" && local != "HEAD" && localSet[local] {
				localRemotes[local] = append(localRemotes[local], remote)
			} else {
				standaloneRemotes = append(standaloneRemotes, ref.name)
			}
		case refTag:
			tags = append(tags, ref.name)
		}
	}
	var out []commitRefBadge
	for _, name := range locals {
		out = append(out, commitRefBadge{
			kind:    refBranch,
			name:    name,
			remotes: localRemotes[name],
		})
	}
	for _, name := range standaloneRemotes {
		out = append(out, commitRefBadge{
			kind: refRemote,
			name: name,
		})
	}
	for _, name := range tags {
		out = append(out, commitRefBadge{
			kind: refTag,
			name: name,
		})
	}
	return out
}

func (b commitRefBadge) label() string {
	switch b.kind {
	case refTag:
		return tr("标签 ") + b.name
	case refBranch:
		if len(b.remotes) > 0 {
			return b.name + " · " + strings.Join(b.remotes, ",")
		}
		return b.name
	default:
		return b.name
	}
}

// 徽章要的是真强调色：listTheme 把 Accent 换成了 SurfacePressed（行的按下色），
// 拿那个画图标，亮色模式下和行底色几乎一样，等于没画。
var (
	lightAccent = ui.LightTheme().Accent
	darkAccent  = ui.DarkTheme().Accent
)

// rowAccent 给列表行用真强调色，不受 listTheme 的覆盖影响。
func rowAccent(t *ui.Theme) s.Color {
	if t.Dark {
		return darkAccent
	}
	return lightAccent
}

// iconBadge 是只有图标的类型徽章，行里用来标同步状态。
func iconBadge(key string, icon *ui.SVG, color s.Color, tip string) ui.Element {
	// TODO(mygo 1.0): .Background(color.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(color.Alpha(0.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	e := ui.Row().Key(key).Style(s.Align(s.Center), s.NoShrink(true), s.Padding(1, 2), s.Radius(4), s.Background(color.Alpha(0.14)), s.BorderWidth(1), s.BorderColor(color.Alpha(0.45))).Tooltip(tip)
	e.Children(func() {
		ui.Icon(icon).Style(s.Width(12), s.Height(12), s.TextColor(color))
	})
	return e
}

func (a *app) workspaceMainWidth() float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	winW := c.Size().Peek().Width
	mainW := winW
	if a.showRepoSidebar() {
		split := a.repoSplit
		if split <= 0 {
			split = defaultSidebarWidth
		}
		mainW -= split
	}
	return mainW
}

func (a *app) commitTableWidth(tab *repoTab) float32 {
	mainW := a.workspaceMainWidth()
	if a.dockRightInspector(tab, mainW) {
		inspectorW := a.inspectFilesPaneWidth(tab, mainW)
		return max(float32(520), mainW-inspectorW)
	}
	return mainW
}

func commitColumnsMask(columns []ui.TableColumn) uint8 {
	var mask uint8
	for _, col := range columns {
		switch col.ID {
		case "refs":
			mask |= 1 << 0
		case "graph":
			mask |= 1 << 1
		case "subject":
			mask |= 1 << 2
		case "provenance":
			mask |= 1 << 3
		case "date":
			mask |= 1 << 4
		case "author":
			mask |= 1 << 5
		case "hash":
			mask |= 1 << 6
		}
	}
	return mask
}

// syncCommitTableFlex 在提交表可用宽度或可见列变化时解除 subject 列的固化像素宽度。
// 拖动后续列头改宽时，mygo 会把前方的弹性列写入 Columns.Widths；
// 若不随容器宽度变化释放它，关闭右侧详情栏或展宽窗口后表格右侧会留白。
func syncCommitTableFlex(tab *repoTab, tableMainW float32, columns []ui.TableColumn, c *ui.Context) {
	if tab == nil {
		return
	}
	mask := commitColumnsMask(columns)
	diff := tableMainW - tab.commitTableMainW
	widthChanged := tableMainW > 0 && tab.commitTableMainW > 0 && (diff < -0.5 || diff > 0.5)
	colsChanged := tab.commitTableColMask != 0 && tab.commitTableColMask != mask
	if widthChanged || colsChanged {
		layout := tab.list.columnLayout()
		if _, ok := layout.Widths["subject"]; ok {
			widths := maps.Clone(layout.Widths)
			delete(widths, "subject")
			if len(widths) == 0 {
				widths = nil
			}
			layout.Widths = widths
			if c != nil {
				next := layout
				c.Post(func() { tab.list.setLayout(next) })
			} else {
				tab.list.setLayout(layout)
			}
		}
	}
	if tableMainW > 0 {
		tab.commitTableMainW = tableMainW
	}
	tab.commitTableColMask = mask
}

func (a *app) subjectColumnWidth(columns []ui.TableColumn) float32 {
	mainW := a.commitTableWidth(a.activeTab())
	// Table has Padding(0, 12) -> 24px horizontal padding.
	avail := mainW - 24
	var subjectMin float32
	for _, col := range columns {
		if col.ID == "subject" {
			subjectMin = col.MinWidth
			continue
		}
		w := col.Width
		if w <= 0 {
			w = col.MinWidth
		}
		avail -= w
	}
	if avail < subjectMin {
		return subjectMin
	}
	return avail
}

func worktreeBadgeColor(t *ui.Theme, label string, fallback s.Color) s.Color {
	switch {
	case strings.HasPrefix(label, tr("冲突")):
		return t.Danger
	case strings.HasPrefix(label, tr("已暂存")):
		return t.Success
	case strings.HasPrefix(label, tr("未暂存")):
		if t.Dark {
			return t.Warning
		}
		return s.Hex("#D97706")
	case strings.HasPrefix(label, tr("未跟踪")):
		return t.TextMuted
	default:
		return fallback
	}
}

func (a *app) renderProvenancePill(tab *repoTab, item *commit, selected func() bool, maxWidth float32) {
	c := ui.Current()
	t := c.Theme()
	prov := tab.provenance.Get(item.prov)
	if prov.Agent == "" {
		return
	}
	label := prov.Badge
	if maxWidth > 0 {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		if cW := c.Size().Peek().Width; cW < 900 && item.prov != 1 {
			label = "◎ " + prov.Agent
		}
	}
	tagCol := rowAccent(t)
	borderAlpha := float32(0.26)
	if strings.EqualFold(prov.Agent, "human") {
		tagCol = woodColor(t)
		borderAlpha = 0.28
	}
	bgCol := func() s.Color {
		if selected != nil && selected() {
			return tagCol.Alpha(0.16)
		}
		return tagCol.Alpha(0.10)
	}
	borderCol := func() s.Color {
		if selected != nil && selected() {
			return tagCol.Alpha(0.40)
		}
		return tagCol.Alpha(borderAlpha)
	}
	pill := ui.Row().Key("prov-pill-"+hashHex(item.hash)).
		Style(s.Padding(1, 6), s.Radius(9), s.Align(s.Center), s.Overflow(s.Clip), s.Background(bgCol), s.BorderWidth(1), s.BorderColor(borderCol)).
		Tooltip(prov.Description()).ContextMenu(func(m *ui.Menu) {
		// TODO(mygo 1.0): this handler changes tab.searchKind, tab.searchText, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		m.Item(tr("按此 Agent 筛选")).OnClick(func() {
			tab.searchKind = "Agent"
			tab.searchText = prov.Agent
			a.searchHistory(tab)
		})
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if prov.Model != "" {
			m.Item(tr("按此模型筛选")).OnClick(func() {
				tab.searchKind = "模型"
				tab.searchText = normalizeModel(prov.Model)
				a.searchHistory(tab)
			})
		}
	})
	if maxWidth > 0 {
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		pill.Style(s.NoShrink(true)).Style(s.MaxWidth(maxWidth))
	} else {
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		pill.Style(s.Shrink(1)).Style(s.MinWidth(0))
	}
	pill.Children(func() {
		// TODO(mygo 1.0): .TextColor(tagCol) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(500), s.TextColor(tagCol))
	})
}

func (a *app) commitHeaderMenu(m *ui.Menu, tab *repoTab) {
	specs := a.commitColumnSpecs(tab)
	for _, spec := range specs {
		id := spec.col.ID
		visible := a.commitColumnVisibleFor(tab, id, spec.defaultVisible)
		item := m.Item(spec.col.Title).Checked(visible)
		if id == "subject" {
			item.Disabled(true)
			continue
		}
		item.OnClick(func() {
			a.setCommitColumnVisibleFor(tab, id, !visible)
		})
	}
	m.Separator()
	canReset := a.hasCommitColumnOverrides(tab) || (tab != nil && (len(tab.list.columnLayout().Widths) > 0 || len(tab.list.columnLayout().Order) > 0))
	m.Item(tr("恢复默认列")).Disabled(!canReset).OnClick(func() {
		a.resetCommitColumns(tab)
	})
}

func (a *app) commitCell(tab *repoTab, i int, column string, subjectColW float32, hasRefsCol, hasProvCol bool, rowHovered func(ui.Rect) bool) {
	c := ui.Current()
	t := c.Theme()
	item := tab.rowData(i)
	if item == nil {
		return
	}
	hash := item.hash
	isSelected := func() bool { return tab.selection.Has(hash) }
	mutedColor := func() s.Color {
		if isSelected() {
			return s.Palette.Text.Alpha(0.75)
		}
		return s.Palette.TextMuted
	}
	muted := s.Palette.TextMuted
	if tab.selection.PeekHas(hash) {
		muted = s.Palette.Text.Alpha(0.75)
	}
	commitDataRev := func() uint64 {
		if tab.list.commitDataRev == nil {
			return 0
		}
		return tab.list.commitDataRev.Get()
	}
	liveItem := func() *commit {
		if r := tab.rowIndex(hash); r >= 0 {
			if cur := tab.rowData(r); cur != nil {
				return cur
			}
		}
		return item
	}
	worktree := hash == worktreeHash
	if column == "graph" {
		padX, padY := c.Theme().Space(graphCellPadX), c.Theme().Space(graphCellPadY)
		box := ui.Box().Style(s.Grow(1), s.MinHeight(28), s.AlignSelf(s.Stretch))
		ui.Watch(isSelected, func(_, _ bool) {
			box.Repaint()
		})
		if tab.list.commitDataRev != nil {
			ui.Watch(tab.list.commitDataRev.Get, func(_, _ uint64) {
				box.Repaint()
			})
		}
		if tab.list.top != nil {
			// 工作区行插到最上面或移除时，已有行的图层可能只被搬动而不会重绘；
			// 监听本行与工作区连线的变化，只在连线状态真的改变时触发重绘。
			if worktree {
				ui.Watch(tab.list.top.Get, func(_, _ commitGraphTop) {
					box.Repaint()
				})
			} else {
				ui.Watch(func() rowWorktreeEdge {
					_ = tab.list.top.Get()
					row := i
					if r := tab.rowIndex(hash); r >= 0 {
						row = r
					}
					return tab.rowWorktreeEdge(row)
				}, func(_, _ rowWorktreeEdge) {
					box.Repaint()
				})
			}
		}
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			full := ui.Rect{X: r.X - padX, Y: r.Y - padY, W: r.W + padX*2, H: r.H + padY*2}
			selectedNow := tab.selection.PeekHas(hash)
			bg := s.Palette.Background
			if selectedNow {
				bg = s.Palette.Accent
			} else if rowHovered(full) {
				bg = s.Palette.SurfaceHover
			}
			cur := liveItem()
			if worktree {
				tab.syncWorktreeCommit()
				paintWorktreeCommit(p, full, cur, bg)
				return
			}
			if hasRefsCol && cur.nodeCol > 0 && commitHasRefs(tab, cur) {
				paintGuideLeft(p, full, laneCenter(full, cur.nodeCol), commitRadius(cur)+3, nil, cur.nodeColor)
			}
			// 单元格按哈希复用，工作区行插到最上面之后，建单元格时的行号就旧了；
			// 画线按哈希重新取行号，否则 HEAD 行会以为自己是第一行而不向上接线。
			row := i
			if r := tab.rowIndex(hash); r >= 0 {
				row = r
			}
			paintCommit(p, full, cur, tab.worktreeConnectsFromTop(row), nil, bg, tab.provenance.Get(cur.prov).Attribution == "inferred")
			if tab.worktreeThrough(row) {
				if h := tab.worktreeHead(); h != nil {
					x := laneCenter(full, h.nodeCol)
					p.Line(x, full.Y-1, x, full.Y+full.H+1, graphStroke, graphColor(h.nodeColor, nil))
				}
			}
		})
		return
	}
	padEnd := float32(8)
	gap := float32(6)
	switch column {
	case "refs":
		padEnd = 0
		gap = 4
	case "hash":
		padEnd = 16
	}
	cellRow := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(28), s.Padding(2, padEnd, 2, 8), s.Gap(gap), s.Align(s.Center))

	cellRow.Children(func() {
		switch column {
		case "refs":
			if worktree {
				return
			}
			ui.DynamicOn(commitDataRev, func(uint64) {
				cur := liveItem()
				color := graphColor(cur.nodeColor, nil)
				if !a.renderCommitRefBadges(tab, cur, color, muted, false, 0) {
					return
				}
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.AlignSelf(s.Stretch)).Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W < 6 {
						return
					}
					var path ui.Path
					y := r.Y + r.H/2
					path.MoveTo(r.X, y)
					path.LineTo(r.X+r.W-1, y)
					path.Dash(0, 1.5, 3)
					p.StrokePath(&path, 1, color.Alpha(0.35))
				})
			})
		case "subject":
			if worktree {
				ui.Text(tr("未提交改动")).Style(s.FontWeight(600), s.SingleLine(true), s.NoShrink(true))
				ui.DynamicOn(func() worktreeBadgeCounts {
					if tab.list.worktreeBadges != nil {
						return tab.list.worktreeBadges.Get()
					}
					return worktreeBadgeCountsOf(tab.worktreeFiles)
				}, func(counts worktreeBadgeCounts) {
					color := graphColor(liveItem().nodeColor, nil)
					for _, label := range counts.labels() {
						col := worktreeBadgeColor(t, label, color)
						chip("worktree-badge-"+label, label, chipStyle{
							Text:       col,
							Background: col.Alpha(0.12),
							Border:     col.Alpha(0.32),
							FontSize:   12,
						})
					}
				})
				ui.Box().Style(s.Grow(1), s.MinWidth(0))
				return
			}
			ui.DynamicOn(commitDataRev, func(uint64) {
				cur := liveItem()
				color := graphColor(cur.nodeColor, nil)
				if a.refsInline {
					a.renderCommitRefBadges(tab, cur, color, muted, true, subjectColW)
				}
				if tab.outgoing[cur.hash] {
					iconBadge("sync-out-"+hashHex(cur.hash), iconUpload, rowAccent(t), tr("待推送"))
				} else if tab.incoming[cur.hash] {
					iconBadge("sync-in-"+hashHex(cur.hash), iconDownload, s.Palette.TextMuted, tr("远端独有"))
				}
				if !hasProvCol && !a.isCommitColumnExplicitlyHiddenFor(tab, "provenance") {
					a.renderProvenancePill(tab, cur, isSelected, 220)
				}
				text := cur.subject
				if text == "" {
					text = tr("（无说明）")
				}
				minSubjectW := float32(120)
				if subjectColW > 0 && subjectColW < 280 {
					minSubjectW = 80
				}
				e := ui.Text(text).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(minSubjectW))
				if len(cur.parents) > 1 {
					e.Style(s.TextColor(mutedColor))
				}
			})
		case "provenance":
			if worktree {
				return
			}
			ui.DynamicOn(commitDataRev, func(uint64) {
				a.renderProvenancePill(tab, liveItem(), isSelected, 0)
			})
		case "date":
			text := item.whenText()
			if worktree {
				text = tr("现在")
			}
			ui.Text(text).Style(s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(mutedColor))
		case "author":
			ui.Text(item.author).Style(s.SingleLine(true), s.TextColor(mutedColor))
		case "hash":
			if worktree {
				ui.Text(tr("工作区")).Style(s.SingleLine(true), s.TextColor(mutedColor))
				return
			}
			full := hashHex(item.hash)
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			btn := ui.ButtonBase().Key("copy-hash-"+full).Label(tr("复制哈希")).Tooltip(full).
				Style(s.Padding(1, 5), s.Radius(5), s.Gap(4), s.Align(s.Center), s.Cursor(s.CursorPointer)).
				Style(colorMotion())
			copied := ui.NewSignal(false)
			var cancel func()
			ui.OnCleanup(func() {
				if cancel != nil {
					cancel()
				}
			})
			btn.OnClick(func() {
				c.WriteClipboard(full)
				c.Toast(tr("已复制哈希"))
				copied.Set(true)
				if cancel != nil {
					cancel()
				}
				cancel = c.After(1500*time.Millisecond, func() { copied.Set(false) })
			}).Style(
				s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)),
				s.When(copied.Get, s.Background(s.Palette.Success.Alpha(0.12))),
			)
			btn.Children(func() {
				ui.Show(copied, func() {
					ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.Success), s.NoShrink(true))
				})
				ui.Text(shortHash(item.hash)).Style(s.Font(currentMonoFont()), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(mutedColor),
					s.When(copied.Get, s.TextColor(s.Palette.Success)),
				)
			})
		}
	})
}

func inlineRefLayoutBudget(subjectWidth float32, isHead bool, badges []commitRefBadge) (maxVisible int, maxBadgeW float32) {
	// Reserve enough room in the subject column so the commit subject remains visible.
	minSubjectW := float32(120)
	if subjectWidth < 280 {
		minSubjectW = max(80, subjectWidth*0.42)
	}
	// Account for cell padding (16) and gap between badges and subject (6).
	maxTotalW := subjectWidth - minSubjectW - 22
	if maxTotalW < 0 {
		maxTotalW = 0
	}
	if maxTotalW > 280 {
		maxTotalW = 280
	}

	maxBadgeW = 160
	maxCount := 3
	if maxTotalW < 220 {
		maxBadgeW = 120
		maxCount = 2
	}
	if maxTotalW < 150 {
		maxBadgeW = 92
		maxCount = 1
	}
	if maxBadgeW > maxTotalW-34 && maxTotalW > 56 {
		maxBadgeW = max(56, maxTotalW-34)
	}

	usedW := float32(0)
	if isHead {
		usedW = 48
	}
	for i, b := range badges {
		if i >= maxCount {
			break
		}
		est := float32(len([]rune(b.label())))*7 + 18
		if est > maxBadgeW {
			est = maxBadgeW
		}
		reserveMore := float32(0)
		if i+1 < len(badges) {
			reserveMore = 32
		}
		if usedW+est+reserveMore > maxTotalW {
			break
		}
		usedW += est + 4
		maxVisible = i + 1
	}
	return maxVisible, maxBadgeW
}

func (a *app) renderCommitRefBadges(tab *repoTab, item *commit, color, muted s.Color, inline bool, subjectColW float32) bool {
	isHead := item.hash == tab.head && tab.head != zeroHash
	badges := groupCommitRefs(tab.refs[item.hash], tab.query.hideRemote)
	if !isHead && len(badges) == 0 {
		return false
	}
	if isHead {
		chip("chip-head", "HEAD", chipStyle{Text: s.RGBA(255, 255, 255, 1), Background: color, Bold: true}).
			Tooltip(tr("当前检出位置 (HEAD)"))
	}
	maxVisible := 1
	maxBadgeW := float32(0)
	if inline {
		maxVisible, maxBadgeW = inlineRefLayoutBudget(subjectColW, isHead, badges)
	} else {
		// 左侧引用列空间紧凑：默认展示主引用，其余折叠成 +N 徽章，悬停查看全部，右键可操作折叠引用。
		if !isHead && len(badges) == 2 && len(badges[0].name)+len(badges[1].name) <= 18 {
			maxVisible = 2
		}
	}
	hasMore := len(badges) > maxVisible
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for idx, badge := range badges {
		if idx == maxVisible {
			var rest []string
			collapsed := slices.Clone(badges[maxVisible:])
			for _, b := range collapsed {
				rest = append(rest, b.label())
			}
			commitCopy := *item
			more := chip(fmt.Sprintf("ref-more-%s", hashHex(item.hash)), fmt.Sprintf("+%d", len(rest)),
				chipStyle{Text: muted, Background: s.Palette.Surface, Border: s.Palette.Border}).
				Role(ui.RoleButton).
				Style(s.Cursor(s.CursorPointer)).
				OnClick(func() {}).
				Tooltip(strings.Join(rest, "\n") + "\n" + tr("（右键操作更多引用）"))
			more.ContextMenu(func(m *ui.Menu) {
				for _, rb := range collapsed {
					b := rb
					m.Submenu(b.label(), func(sub *ui.Menu) {
						a.refBadgeMenu(sub, tab, commitCopy, b)
					})
				}
			})
			break
		}
		b := badge
		commitCopy := *item
		var pill ui.Element
		switch b.kind {
		case refBranch:
			tip := tr("本地分支 ") + b.name + tr("（右键更多操作）")
			if len(b.remotes) > 0 {
				tip = tr("本地分支 ") + b.name + tr(" · 同步远端 ") + strings.Join(b.remotes, ", ") + tr("（右键更多操作）")
			}
			pill = chip(fmt.Sprintf("ref-branch-%s-%s", hashHex(item.hash), b.name), b.name,
				chipStyle{Text: color, Background: color.Alpha(0.14), Border: color.Alpha(0.45), Bold: true, MaxWidth: maxBadgeW}).
				Style(s.Cursor(s.CursorPointer)).Tooltip(tip)
			pill.ContextMenu(func(m *ui.Menu) {
				a.refBadgeMenu(m, tab, commitCopy, b)
			})
			if len(b.remotes) > 0 && (!hasMore && (!inline || subjectColW >= 360)) {
				pill.Children(func() {
					ui.Text("· "+strings.Join(b.remotes, ",")).Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(muted))
				})
			}
		case refRemote:
			pill = chip(fmt.Sprintf("ref-remote-%s-%s", hashHex(item.hash), b.name), b.name,
				chipStyle{Text: muted, Background: s.Palette.Surface, Border: s.Palette.Border, MaxWidth: maxBadgeW}).
				Style(s.Cursor(s.CursorPointer)).Tooltip(tr("远程分支 ") + b.name + tr("（双击检出跟踪分支，右键更多操作）"))
			// TODO(mygo 1.0): RowDoubleClicked is gone: the collection's .OnActivate(func(item T) { … }) runs on a double click and on Enter
			pill.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind != ui.PointerPress || ev.Button != 0 || ev.Clicks != 2 {
					return
				}
				a.openCommitWrite(tab, writeBranch, commitCopy)
				a.write.track = true
				a.write.trackRemote = b.name
				if local := remoteLocalName(b.name); local != "" {
					a.write.name = local
				}
				a.write.checkout = true
			})
			pill.ContextMenu(func(m *ui.Menu) {
				a.refBadgeMenu(m, tab, commitCopy, b)
			})
		case refTag:
			pill = chip(fmt.Sprintf("ref-tag-%s-%s", hashHex(item.hash), b.name), tr("标签 ")+b.name,
				chipStyle{Text: s.Palette.Warning, Background: s.Palette.Warning.Alpha(0.14), Border: s.Palette.Warning.Alpha(0.45), MaxWidth: maxBadgeW}).
				Style(s.Cursor(s.CursorPointer)).Tooltip(tr("标签 ") + b.name + tr("（右键更多操作）"))
			pill.ContextMenu(func(m *ui.Menu) {
				a.refBadgeMenu(m, tab, commitCopy, b)
			})
		}
		if !inline && pill.Valid() {
			// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
			// The chip keeps its size in a row of its own; in the refs column it
			// gives room to the +N badge, whose menu reaches the folded refs.
			pill.Style(s.NoShrink(false), s.Shrink(1), s.MinWidth(0), s.Overflow(s.Clip))
		}
	}
	return true
}

func (a *app) refBadgeMenu(m *ui.Menu, tab *repoTab, commitCopy commit, b commitRefBadge) {
	switch b.kind {
	case refBranch:
		a.branchBadgeMenu(m, tab, commitCopy, b.name)
	case refRemote:
		a.remoteBadgeMenu(m, tab, commitCopy, b.name)
	case refTag:
		a.tagBadgeMenu(m, tab, commitCopy, b.name)
	}
}
