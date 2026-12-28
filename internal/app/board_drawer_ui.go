package app

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (a *app) boardDetailDrawer() {
	c := ui.Current()
	t := c.Theme()
	// The drawer mounts before the board screen: read the file first so the
	// selected task is there to show.
	if !a.board.loaded {
		a.ensureBoardLoaded()
	}
	idx := findBoardTaskIndex(a.board.file.Tasks, a.board.selectedID)
	if idx < 0 {
		a.board.selectedID = ""
		return
	}
	task := a.board.file.Tasks[idx]
	if a.board.editTaskID != task.ID {
		a.syncBoardDrafts(task)
		a.verifyBoardTaskCommits(task)
	}

	stCol := boardStatusColor(task.Status)
	bandCol := stCol
	h, _, _, _, _, _, _ := a.chromeMetrics()
	drawerWidthSig := a.boardDrawerWidthSignal()
	drawer := ui.Column().Key("board-detail-drawer").
		Style(s.Position(s.Absolute), s.Top(h+12), s.Bottom(12), s.Right(12),
			s.Width(func() s.Length {
				return s.Px(clampBoardDrawerWidth(drawerWidthSig.Get(), c.Size().Get().Width))
			}),
			s.ZIndex(20), s.Radius(16), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.8)), s.Overflow(s.Clip)).
		Style(boardDrawerMotion())
	if t.Dark {
		drawer.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.10), Inset: true})).
			Style(s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: s.RGBA(0, 0, 0, 0.32)})).
			Style(s.Shadow(s.BoxShadow{X: 0, Y: 18, Blur: 42, Spread: -6, Color: s.RGBA(0, 0, 0, 0.50)}))
	} else {
		drawer.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.90), Inset: true})).
			Style(s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: s.RGBA(15, 23, 42, 0.08)})).
			Style(s.Shadow(s.BoxShadow{X: 0, Y: 18, Blur: 42, Spread: -6, Color: s.RGBA(15, 23, 42, 0.16)}))
	}
	drawer.Children(func() {
		// Left-edge resize handle (drag to resize, double-click to reset to default width)
		var resizeFrom, resizeStartW float32
		resizing := ui.NewSignal(false)
		resizeHover := ui.NewSignal(false)
		ui.Box().Key("board-drawer-resize-handle").
			Label(tr("调整详情面板宽度")).
			Tooltip(tr("拖拽调整宽度（双击恢复默认）")).
			Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(8),
				s.ZIndex(30), s.Cursor(s.CursorResizeEW),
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
						a.setBoardDrawerWidth(0)
						a.queueSession()
						return
					}
					resizeFrom = ev.Window.X
					resizeStartW = clampBoardDrawerWidth(drawerWidthSig.Peek(), c.Size().Peek().Width)
					resizing.Set(true)
				case ui.PointerMove:
					if !resizing.Peek() {
						return
					}
					next := clampBoardDrawerWidth(resizeStartW+resizeFrom-ev.Window.X, c.Size().Peek().Width)
					a.setBoardDrawerWidth(next)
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
		// Top ambient drawer header
		// TODO(mygo 1.0): .LinearGradient(ui.LinearGradient{From: bandCol.Alpha(0.09), To: s.Transparent, Angle: 180, Oklab: true}) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, ui.GradientFill(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .BorderColor(s.Palette.Border.Alpha(0.65)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key("board-drawer-header").Style(s.Width(s.Fill), s.Padding(11, 18), s.Gap(6), s.Align(s.Center), ui.GradientFill(ui.LinearGradient{From: bandCol.Alpha(0.09), To: s.Transparent, Angle: 180, Oklab: true}), s.BorderColor(s.Palette.
			Border.Alpha(0.65)), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Key("board-drawer-id").Style(s.Padding(3, 8), s.Radius(5), s.Background(s.Palette.Surface), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(task.ID).Style(s.Font(currentMonoFont()), s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			copyIconButton("board-drawer-copy-id", tr("复制任务编号"), task.ID)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if task.Archived {
				ui.Row().Key("board-drawer-archived-badge").Style(s.Padding(3, 8), s.Radius(5), s.Background(s.Palette.Surface), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(tr("已归档")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			}
			ui.Box().Style(s.Grow(1))
			ctxBtn := ui.ButtonBase().Key("board-drawer-copy-ctx").
				Label(tr("复制 Agent 上下文")).Tooltip(tr("复制 Agent 上下文")).
				Style(s.Height(24), s.Padding(0, 8), s.Gap(4), s.Radius(6), s.Align(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true)).
				Style(colorMotion())
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			ctxBtn.Style(s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
			ctxBtn.Children(func() {
				ui.Icon(iconCopy).Style(s.Width(12.5), s.Height(12.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text(tr("复制上下文")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ctxBtn.OnClick(func() {
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				c.WriteClipboard(formatBoardAgentContext(task))
				c.Toast(tr("已复制 Agent 上下文"))
			})

			pinTip := tr("置顶聚焦")
			pinFg := s.Palette.TextMuted
			if task.Pinned {
				pinTip = tr("取消置顶")
				pinFg = woodColor(t)
			}
			pinBtn := ui.ButtonBase().Key("board-drawer-pin").Label(pinTip).Tooltip(pinTip)
			styleIconButton := func(b ui.Element) {
				b.Style(s.Width(24), s.Height(24), s.Align(s.Center), s.Justify(s.Center),
					s.Radius(func() float32 { return ui.Current().Theme().Radius }),
					s.NoShrink(true), s.Cursor(s.CursorPointer), colorMotion(),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
				)
			}
			if task.Pinned {
				pinBtn.Style(s.Background(pinFg.Alpha(0.12)))
			}
			styleIconButton(pinBtn)
			pinBtn.Children(func() {
				ui.Icon(iconPin).Style(s.Width(14), s.Height(14), s.TextColor(pinFg))
			}).OnClick(func() {
				next := !task.Pinned
				a.applyBoardTaskPatch(task.ID, boardTaskPatch{Pinned: &next})
			})

			moreBtn := paneIconButton("board-drawer-more", tr("任务操作"), iconMore)
			moreBtn.Menu(func(m *ui.Menu) {
				if task.Archived {
					m.Item(tr("取消归档")).OnClick(func() {
						next := false
						a.applyBoardTaskPatch(task.ID, boardTaskPatch{Archived: &next}, tr("已取消归档"))
					})
				} else {
					m.Item(tr("归档任务")).OnClick(func() {
						next := true
						a.applyBoardTaskPatch(task.ID, boardTaskPatch{Archived: &next}, tr("已归档"))
					})
				}
				m.Separator()
				// TODO(mygo 1.0): this handler changes a.board.deleteTaskID, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				m.Item(tr("删除任务")).OnClick(func() {
					a.board.deleteTaskID = task.ID
				})
			})
			closeIconButton("board-drawer-close", tr("关闭详情")).OnClick(a.closeBoardDrawer)
		})

		ui.ScrollView().Key("board-drawer-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Key("board-drawer-content-"+task.ID).Style(s.Width(s.Fill), s.Padding(16, 20, 28, 20), s.Gap(14)).
				Style(a.enterIn("board-drawer-content-" + task.ID)).Children(func() {
				// Borderless document-style title input
				// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep a.board.titleDraft in a *ui.Signal and pass it
				// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
				titleEl := ui.TextInputBase(draftSignal(&a.board.titleDraft)).
					Placeholder(tr("输入任务标题")).OnSubmit(func() { a.commitBoardDrafts() }).Key("board-drawer-title").
					Label(tr("标题")).
					Ref(&a.board.titleInput).
					Style(s.FontSize(20), s.FontWeight(700), s.Padding(5, 7), s.Radius(6), s.Width(s.Fill)).FocusRing(false).
					Style(colorMotion())
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				titleEl.Style(
					s.Hover(s.Background(s.Palette.Surface.Alpha(0.65))),
					s.Focused(s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Accent),
						s.Shadow(s.BoxShadow{Spread: 2, Color: s.Palette.Accent.Alpha(0.14)})),
				).OnFocusLeave(func() { a.commitBoardDrafts() })

				// Compact metadata rows
				ui.Column().Key("board-drawer-meta").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					// Status segmented control
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Text(tr("状态")).Style(s.Width(72), s.FontSize(14.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
							seg, segIdx := boardStatusSegmented("board-drawer-status-seg", &a.board.drawerStatusIdx, 14)
							seg.Group.OnChange(func() {
								target := boardStatuses[segIdx.Peek()]
								if target != task.Status {
									a.applyBoardTaskPatch(task.ID, boardTaskPatch{Status: &target})
								}
							})
						})
					})

					// Priority row
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Text(tr("重要紧急")).Style(s.Width(72), s.FontSize(14.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						boardPriorityPicker("board-drawer-priority", task.Priority, &a.board.drawerPriorityOpen, false, func(next boardPriority) {
							a.applyBoardTaskPatch(task.ID, boardTaskPatch{Priority: &next})
						})
					})

					// Due date row
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Text(tr("截止日期")).Style(s.Width(72), s.FontSize(14.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						boardDueDatePicker("board-drawer-due", task.DueDate, task.Status == boardDone || task.Archived, &a.board.drawerDueOpen, &a.board.drawerDuePicker, false, func(next string) {
							a.applyBoardTaskPatch(task.ID, boardTaskPatch{DueDate: &next})
						})
					})

					// Repos row
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
						ui.Text(tr("关联项目")).Style(s.Width(72), s.FontSize(14.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.Padding(4, 0, 0, 0))
						ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
							repos := boardTaskAllRepos(task)
							removeRepo := ""
							// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							for _, rp := range repos {
								repoPath := rp
								explicit := slices.ContainsFunc(task.Repos, func(r string) bool {
									return normalizeBoardRepo(r) == repoPath
								})
								filtered := normalizeBoardRepo(a.board.repoFilter) == repoPath
								pillBg := s.Palette.Surface.Alpha(0.7)
								pillBorder := s.Palette.Border.Alpha(0.7)
								if filtered {
									pillBg = s.Palette.Accent.Alpha(0.12)
									pillBorder = s.Palette.Accent.Alpha(0.45)
								}
								// TODO(mygo 1.0): .Background(pillBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								// TODO(mygo 1.0): .Border(pillBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Row().Key("board-drawer-repo-pill-"+repoPath).Style(s.Padding(3, 7), s.Gap(5), s.Radius(5), s.Background(pillBg), s.BorderWidth(1), s.BorderColor(pillBorder), s.Align(s.Center)).Children(func() {
									filterBtn := ui.ButtonBase().Key("board-drawer-repo-" + repoPath).
										Label(repoTitle(repoPath)).
										Tooltip(tr("按此项目筛选") + "\n" + repoPath).
										Style(s.Cursor(s.CursorPointer))
									filterBtn.Children(func() {
										ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
											boardRepoDot(repoPath, 7)
											lbl := ui.Text(repoTitle(repoPath)).Style(s.FontSize(14), s.SingleLine(true))
											if filtered {
												// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
												// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
												lbl.Style(s.TextColor(s.Palette.Accent)).Style(s.FontWeight(500))
											} else {
												// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
												lbl.Style(s.TextColor(s.Palette.Text))
											}
										})
									})
									// TODO(mygo 1.0): this handler changes a.board.repoFilter, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
									filterBtn.OnClick(func() {
										if filtered {
											a.board.repoFilter = ""
										} else {
											a.board.repoFilter = repoPath
										}
									})
									if explicit {
										rmBtn := ui.ButtonBase().Key("board-drawer-repo-rm-"+repoPath).
											Label(tr("从任务移除")).Tooltip(tr("从任务移除")).
											Style(s.Width(15), s.Height(15), s.Radius(3), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
										// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
										rmBtn.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
										rmBtn.Children(func() {
											ui.Icon(iconClose).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted))
										})
										// TODO(mygo 1.0): this handler changes removeRepo, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
										rmBtn.OnClick(func() {
											removeRepo = repoPath
										})
									}
								})
							}
							if removeRepo != "" {
								next := make([]string, 0, len(task.Repos))
								for _, r := range task.Repos {
									if normalizeBoardRepo(r) != removeRepo {
										next = append(next, r)
									}
								}
								a.applyBoardTaskPatch(task.ID, boardTaskPatch{Repos: &next})
							}

							addRepoBtn := ui.Button(tr("+ 项目")).Key("board-drawer-add-repo").Style(s.Padding(3, 9), s.FontSize(14))
							addRepoBtn.Menu(func(m *ui.Menu) {
								known := a.boardKnownRepos()
								if len(known) == 0 {
									m.Item(tr("暂无已打开仓库")).Disabled(true)
									return
								}
								for _, rp := range known {
									repoPath := rp
									already := slices.Contains(repos, repoPath)
									m.Item(repoTitle(repoPath) + " (" + homePath(repoPath) + ")").Checked(already).Disabled(already).OnClick(func() {
										a.applyBoardTaskPatch(task.ID, boardTaskPatch{AddRepos: []string{repoPath}})
									})
								}
							})
						})
					})
				})

				// TODO(mygo 1.0): .Background(s.Palette.Border.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border.Alpha(0.6)))

				// Description & interactive checklist (with Markdown preview toggle)
				ui.Column().Key("board-drawer-desc-sec-"+task.ID).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					descPreview := ui.NewSignal(false)
					readEffectiveDesc := func() string {
						if a.board.descDraft != "" {
							return a.board.descDraft
						}
						return task.Description
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text(tr("任务描述")).Style(s.FontSize(14.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
						ui.Box().Style(s.Grow(1))
						if strings.TrimSpace(readEffectiveDesc()) != "" {
							boardMarkdownToggle("board-drawer-desc-preview", descPreview)
						}
					})
					ui.DynamicOn(descPreview.Get, func(preview bool) {
						effectiveDesc := readEffectiveDesc()
						if preview {
							ui.Box().Key("board-drawer-desc-md").
								Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(8),
									s.Background(s.Palette.Surface.Alpha(0.35)),
									s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55))).
								Children(func() {
									markdown.View(effectiveDesc, boardMarkdownOptions(func(line int, checked bool) {
										cur := readEffectiveDesc()
										next, ok := toggleMarkdownTaskLine(cur, line, checked)
										if !ok || next == cur {
											return
										}
										a.board.descDraft = next
										a.applyBoardTaskPatch(task.ID, boardTaskPatch{Description: &next})
									})).Key("board-drawer-desc-md-view").Style(s.Width(s.Fill))
								})
							return
						}
						// The checklist and the field below show the same text: the draft
						// holds every edit not saved yet, so an item added in it gets the
						// line the user sees and a click rewrites only that marker.
						if drawerChecklist := parseBoardChecklist(effectiveDesc); len(drawerChecklist) > 0 {
							doneCount := 0
							for _, item := range drawerChecklist {
								if item.Checked {
									doneCount++
								}
							}
							pct := float32(doneCount) * 100 / float32(len(drawerChecklist))
							barCol := s.Palette.Accent
							if doneCount == len(drawerChecklist) {
								barCol = s.Palette.Success
							}
							ui.Column().Key("board-drawer-checklist").Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(4), s.Radius(10), s.Background(s.Palette.
								Surface.Alpha(0.5)), s.BorderWidth(1), s.BorderColor(s.Palette.
								Border.Alpha(0.6))).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(0, 4, 2, 4)).Children(func() {
									ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(3), s.Radius(1.5), s.Background(s.Palette.Border.Alpha(0.5)), s.Overflow(s.Clip)).Children(func() {
										ui.Box().Key("board-drawer-chk-fill").Style(s.Height(3), s.Width(s.Percent(pct)), s.Radius(1.5), s.Background(barCol), ui.Animate(&ui.Transition{Animation: boardSpring, Width: true, Colors: true}))
									})
									ui.Textf("%d/%d", doneCount, len(drawerChecklist)).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(s.Palette.
										TextMuted), s.SingleLine(true), s.NoShrink(true))
								})
								for _, item := range drawerChecklist {
									rowBtn := ui.ButtonBase().Key(fmt.Sprintf("board-drawer-chk-%s-%d", task.ID, item.LineIndex)).
										Label(item.Text).
										Role(ui.RoleCheckBox).Checked(item.Checked).
										Style(s.Width(s.Fill), s.Padding(4, 6), s.Gap(7), s.Radius(6), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer)).Style(colorMotion())
									rowBtn.Style(s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfaceHover)))
									rowBtn.Children(func() {
										if item.Checked {
											ui.Icon(iconCheckCircle2).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Success), s.NoShrink(true))
											ui.Text(item.Text).Style(s.FontSize(13.5), s.TextColor(s.Palette.TextMuted), s.Strikethrough(true), s.Grow(1), s.MinWidth(0))
										} else {
											ui.Icon(iconCircle).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
											ui.Text(item.Text).Style(s.FontSize(13.5), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0))
										}
									})
									rowBtn.OnClick(func() {
										picked := item
										a.toggleBoardChecklistItem(task.ID, picked)
									})
								}
							})
						}
						descEl := ui.TextAreaBase(draftSignal(&a.board.descDraft)).
							Placeholder(tr("补充任务背景、目标或验收标准…")).Key("board-drawer-desc").
							Label(tr("任务描述")).
							Ref(&a.board.descInput).
							Style(s.Height(96), s.Width(s.Fill), s.Padding(9, 11), s.Radius(8), s.FontSize(14.5), s.LineHeight(1.45)).FocusRing(false).Style(colorMotion())
						descEl.Style(
							s.Background(s.Palette.Surface.Alpha(0.45)), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6)),
							s.Hover(s.Background(s.Palette.Surface.Alpha(0.65)), s.BorderColor(s.Palette.Border)),
							s.Focused(s.Background(s.Palette.Background), s.BorderColor(s.Palette.Accent),
								s.Shadow(s.BoxShadow{Spread: 2, Color: s.Palette.Accent.Alpha(0.14)})),
						).OnFocusLeave(func() { a.commitBoardDrafts() })
					})
				})

				// TODO(mygo 1.0): .Background(s.Palette.Border.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border.Alpha(0.6)))

				// Linked commits (full-width section)
				ui.Column().Key("board-drawer-commits-sec").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Icon(iconGitCommit).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.Text(tr("关联提交")).Style(s.FontSize(14.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if len(task.Commits) > 0 {
							ui.Textf("%d", len(task.Commits)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
						}
						ui.Box().Style(s.Grow(1))
						paneIconButton("board-drawer-link-commit", tr("关联提交到任务"), iconPlus).OnClick(func() {
							a.openLinkCommitModal()
						})
					})
					for _, link := range task.Commits {
						a.boardCommitChipRow(task, link)
					}
				})

				// TODO(mygo 1.0): .Background(s.Palette.Border.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border.Alpha(0.6)))

				// Notes timeline
				ui.Column().Key("board-drawer-notes-sec").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Icon(iconMessage).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.Text(tr("备注")).Style(s.FontSize(14.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if len(task.Notes) > 0 {
							ui.Textf("%d", len(task.Notes)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
						}
					})
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if len(task.Notes) > 0 {
						ui.Column().Key("board-drawer-notes-list").Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
							for idx, n := range task.Notes {
								a.boardNoteCard(task, idx, n)
							}
						})
					}

					submitNote := func() {
						if strings.TrimSpace(a.board.noteDraft) == "" {
							return
						}
						text := a.board.noteDraft
						a.forgetBoardTaskDraft(task.ID)
						a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
							bf, _, err := boardAddNote(task.ID, text, "human", "", path)
							return bf, err
						}, func(err error) {
							if err == nil {
								return
							}
							a.setBanner(err.Error(), "")
							if a.board.selectedID == task.ID && a.board.noteDraft == "" {
								a.board.noteDraft = text
							} else if a.board.noteDrafts[task.ID] == "" {
								if a.board.noteDrafts == nil {
									a.board.noteDrafts = map[string]string{}
								}
								a.board.noteDrafts[task.ID] = text
							}
						})
					}
					composer := ui.Column().Key("board-drawer-note-box").Style(s.Width(s.Fill), s.Padding(9, 11), s.Gap(6), s.Radius(8)).Style(colorMotion()).
						OnShortcut(commandModifier(), ui.KeyEnter, submitNote)
					composerFocused := a.board.noteInput.Focused()
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					composer.Style(s.Background(s.Palette.Surface.Alpha(0.45)), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6)), s.When(func() bool { return composerFocused }, s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: s.Palette.Accent.Alpha(0.14)})), s.When(func() bool { return !(composerFocused) }, s.Hover(s.Background(s.Palette.Surface.Alpha(0.65)), s.BorderWidth(1), s.BorderColor(s.Palette.Border))))
					notePreview := ui.NewSignal(false)
					composer.Children(func() {
						ui.DynamicOn(notePreview.Get, func(preview bool) {
							if preview {
								text := a.board.noteDraft
								ui.Box().Key("board-drawer-note-preview-view").
									Style(s.Width(s.Fill), s.MinHeight(64), s.Padding(2, 0)).
									Children(func() {
										if strings.TrimSpace(text) == "" {
											ui.Text(tr("暂无内容可预览")).Style(s.FontSize(13.5), s.TextColor(s.Palette.TextMuted))
											return
										}
										markdown.View(text, boardMarkdownOptions(nil)).
											Key("board-drawer-note-md-preview").
											Style(s.Width(s.Fill))
									})
								return
							}
							ui.TextAreaBase(draftSignal(&a.board.noteDraft)).
								Placeholder(tr("记录进展或给 Agent 留备注…")).Key("board-drawer-note-input").
								Label(tr("备注")).
								Ref(&a.board.noteInput).
								Style(s.Height(64), s.Width(s.Fill), s.FontSize(14.5), s.LineHeight(1.45)).FocusRing(false)
						})
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							boardMarkdownToggle("board-drawer-note-preview", notePreview)
							ui.Box().Style(s.Grow(1))
							shortcut := "Ctrl+↩"
							if runtime.GOOS == "darwin" {
								shortcut = "⌘↩"
							}
							kbdHint("board-drawer-note-key", shortcut)
							ui.PrimaryButton(tr("添加备注")).Key("board-drawer-note-add").
								Style(s.Padding(4, 12), s.FontSize(14.5)).Disabled(func() bool {
								a.live()
								return strings.TrimSpace(a.board.noteDraft) == ""
							}).OnClick(func() {
								notePreview.Set(false)
								submitNote()
							})
						})
					})
				})
			})
		})
	})
}

func (a *app) boardNoteCard(task boardTask, idx int, n boardNote) {
	editing := a.board.editingNoteID == n.ID
	isHuman := strings.EqualFold(n.Author, "human") || n.Author == ""
	who := n.Author
	if isHuman {
		who = tr("人工")
	}

	saveEdit := func() {
		if strings.TrimSpace(a.board.editingNoteText) == "" {
			return
		}
		text := a.board.editingNoteText
		a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
			bf, _, err := boardUpdateNote(task.ID, n.ID, text, path)
			return bf, err
		}, func(err error) {
			if err != nil {
				a.setBanner(err.Error(), "")
			} else if a.board.editingNoteID == n.ID && a.board.editingNoteText == text {
				a.board.editingNoteID, a.board.editingNoteText = "", ""
			}
		})
	}
	cancelEdit := func() {
		a.board.editingNoteID = ""
		a.board.editingNoteText = ""
	}

	slot := ui.Column().Key("board-note-slot-"+n.ID).Style(s.Width(s.Fill), s.Padding(4, 0))
	dropOver := ui.NewSignal((*boardNoteDrag)(nil))
	if !editing && len(task.Notes) > 1 {
		slot.OnDragOver(func(drag boardNoteDrag, over bool) {
			if !over || drag.taskID != task.ID || drag.noteID == n.ID {
				dropOver.Set(nil)
				return
			}
			dropOver.Set(&drag)
		}).OnDrop(func(drag boardNoteDrag, _ ui.Point) {
			if drag.taskID != task.ID || drag.noteID == n.ID {
				return
			}
			a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
				bf, _, err := boardMoveNote(task.ID, drag.noteID, idx, path)
				return bf, err
			}, nil)
		})
		slot.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if drag := dropOver.Peek(); drag != nil {
				drawBoardDropLine(p, r, drag.index < idx, s.Palette.Accent)
			}
		})
		ui.Watch(dropOver.Get, func(_, _ *boardNoteDrag) { slot.Repaint() })
	}

	slot.Children(func() {
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		card := ui.Column().Key("board-note-"+n.ID).Style(s.Width(s.Fill), s.Padding(9, 11), s.Gap(5), s.Radius(8)).Style(boardNoteMotion(n.ID))
		var dragging *ui.Signal[bool]

		switch {
		case editing:
			card.Style(s.Background(s.Palette.Background)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Accent)).Style(s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: s.Palette.Accent.Alpha(0.14)})).
				OnShortcut(commandModifier(), ui.KeyEnter, saveEdit).
				OnShortcut(0, ui.KeyEscape, cancelEdit)
		default:
			if len(task.Notes) > 1 {
				dragging = ui.NewSignal(false)
				card.Style(s.When(dragging.Get, s.Opacity(0.4)))
			}
			card.Style(s.Background(s.Palette.Surface.Alpha(0.6)), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.45)),
				s.When(func() bool { return dropOver.Get() == nil },
					s.Hover(s.Background(s.Palette.Surface.Alpha(0.75)), s.BorderColor(s.Palette.Border.Alpha(0.85)))),
			)
		}

		card.Children(func() {
			headerRow := ui.Row().Key("board-note-header-"+n.ID).Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center))
			if dragging != nil {
				headerRow.Drag(boardNoteDrag{taskID: task.ID, noteID: n.ID, index: idx}).OnDragging(dragging.Set).
					Style(s.Cursor(s.CursorGrab), s.When(dragging.Get, s.Cursor(s.CursorGrabbing)))
			}
			headerRow.Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if !editing && len(task.Notes) > 1 {
					// TODO(mygo 1.0): .TextColor(s.Palette.TextMuted.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconGripVertical).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted.Alpha(0.55)), s.NoShrink(true))
				}
				if !isHuman {
					ui.Icon(iconBot).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent), s.NoShrink(true))
					ui.Text(who).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.SingleLine(true))
				} else {
					ui.Text(who).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
				}
				if n.Model != "" {
					ui.Text(n.Model).Style(s.FontSize(13.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0))
				}
				ui.Box().Style(s.Grow(1))
				timeEl := ui.Text(n.DisplayTime().Local().Format("01-02 15:04")).Style(s.FontSize(13.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
				if !n.UpdatedAt.IsZero() && n.UpdatedAt.After(n.CreatedAt) {
					timeEl.Tooltip(fmt.Sprintf(tr("创建于 %s · 编辑于 %s"), n.CreatedAt.Local().Format("01-02 15:04"), n.UpdatedAt.Local().Format("01-02 15:04")))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if !editing {
					copyIconButton("board-note-copy-"+n.ID, tr("复制备注"), n.Text)
					editBtn := ui.ButtonBase().Key("board-note-edit-" + n.ID).Label(tr("编辑备注")).Tooltip(tr("编辑备注"))
					styleActionIcon(editBtn, iconPencil, 22, 13, s.Palette.TextMuted, false).OnClick(func() {
						a.board.editingNoteID = n.ID
						a.board.editingNoteText = n.Text
						a.board.editNoteInput.Focus()
					})
					delBtn := ui.ButtonBase().Key("board-note-del-" + n.ID).Label(tr("删除备注")).Tooltip(tr("删除备注"))
					styleActionIcon(delBtn, iconTrash2, 22, 13, s.Palette.TextMuted, false).OnClick(func() {
						a.board.deleteNoteTaskID = task.ID
						a.board.deleteNoteID = n.ID
					})
				}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if editing {
				editPreview := ui.NewSignal(false)
				ui.DynamicOn(editPreview.Get, func(preview bool) {
					if preview {
						ui.Box().Key("board-note-edit-preview-view-"+n.ID).
							Style(s.Width(s.Fill), s.MinHeight(68), s.Padding(2, 0)).
							Children(func() {
								markdown.View(a.board.editingNoteText, boardMarkdownOptions(nil)).
									Key("board-note-edit-md-preview-" + n.ID).
									Style(s.Width(s.Fill))
							})
						return
					}
					ui.TextAreaBase(draftSignal(&a.board.editingNoteText)).Key("board-note-edit-input-"+n.ID).
						Label(tr("编辑备注")).
						Ref(&a.board.editNoteInput).
						Style(s.Height(68), s.Width(s.Fill), s.FontSize(14.5), s.LineHeight(1.45)).FocusRing(false).AutoFocus()
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					boardMarkdownToggle("board-note-edit-preview-"+n.ID, editPreview)
					ui.Box().Style(s.Grow(1))
					shortcut := "Ctrl+↩"
					if runtime.GOOS == "darwin" {
						shortcut = "⌘↩"
					}
					kbdHint("board-note-edit-key-"+n.ID, shortcut)
					ui.Button(tr("取消")).Key("board-note-edit-cancel-"+n.ID).Style(s.Padding(3, 10), s.FontSize(13.5)).OnClick(func() {
						cancelEdit()
					})
					canSave := strings.TrimSpace(a.board.editingNoteText) != ""
					ui.PrimaryButton(tr("保存")).Key("board-note-edit-save-"+n.ID).
						Style(s.Padding(3, 10), s.FontSize(13.5)).Disabled(!canSave).OnClick(func() {
						saveEdit()
					})
				})
			} else {
				markdown.View(n.Text, a.boardNoteMarkdownOptions(task.ID, n)).
					Key("board-note-md-" + n.ID).
					Style(s.Width(s.Fill))
			}
		})
	})
}

func boardMarkdownToggle(key string, preview *ui.Signal[bool]) {
	label := func() string {
		if preview.Get() {
			return tr("编辑")
		}
		return tr("预览")
	}
	b := ui.ButtonBase().Key(key).Label(label).
		Style(s.Height(22), s.Padding(0, 7), s.Radius(5), s.Align(s.Center), s.Justify(s.Center),
			s.NoShrink(true), s.Cursor(s.CursorPointer), colorMotion(),
			s.TextColor(s.Palette.TextMuted),
			s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
			s.When(preview.Get, s.Background(s.Palette.Accent.Alpha(0.12)), s.TextColor(s.Palette.Accent)),
		).
		OnClick(func() { preview.Set(!preview.Peek()) })
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true))
	})
}

func boardMarkdownOptions(onTask func(line int, checked bool)) *markdown.Options {
	codeBg := s.LightDark(s.RGBA(15, 23, 42, 0.055), s.RGBA(255, 255, 255, 0.08))
	blockBg := s.LightDark(s.RGBA(15, 23, 42, 0.035), s.RGBA(255, 255, 255, 0.045))
	tableHdr := s.LightDark(s.RGBA(15, 23, 42, 0.04), s.RGBA(255, 255, 255, 0.055))
	borderCol := s.Palette.Border.Alpha(0.65)
	return &markdown.Options{
		PreserveLineBreaks: true,
		WrapCode:           true,
		Theme: &markdown.Theme{
			FontSize:            14,
			LineHeight:          1.5,
			CodeFont:            currentMonoFont(),
			CodeLineHeight:      1.42,
			CodeSize:            0.88,
			InlineCodeSize:      0.9,
			InlineCodeMargin:    0.12,
			InlineCodePadding:   0.18,
			BlockSpacing:        0.65,
			ItemSpacing:         0.25,
			ListIndent:          1.5,
			Text:                s.Palette.Text,
			Muted:               s.Palette.TextMuted,
			Link:                s.Palette.Accent,
			LinkWeight:          500,
			Strong:              s.Palette.Text,
			StrongWeight:        600,
			Code:                s.Palette.Text,
			CodeBackground:      codeBg,
			QuoteBar:            s.Palette.Border,
			QuoteBarWidth:       2.5,
			QuoteText:           s.Palette.TextMuted,
			Rule:                borderCol,
			CodeBlockBackground: blockBg,
			CodeBlockBorder:     borderCol,
			CodeBlockRadius:     7,
			CodeBlockPadding:    0.72,
			CodeColors:          markdown.DefaultCodeColors(),
			TableBorder:         borderCol,
			TableHeader:         tableHdr,
			TableCellPadding:    [2]float32{0.55, 0.35},
			Checkbox:            s.Palette.Accent,
			Headings: [6]markdown.HeadingStyle{
				{Size: 1.18, Weight: 600, Top: 0.9, Bottom: 0.35},
				{Size: 1.12, Weight: 600, Top: 0.8, Bottom: 0.3},
				{Size: 1.06, Weight: 600, Top: 0.7, Bottom: 0.25},
				{Size: 1.0, Weight: 600, Top: 0.6, Bottom: 0.2},
				{Size: 0.96, Weight: 600, Top: 0.5, Bottom: 0.2},
				{Size: 0.92, Weight: 600, Top: 0.5, Bottom: 0.2, Color: s.Palette.TextMuted},
			},
		},
		OnTask: onTask,
	}
}

func (a *app) boardNoteMarkdownOptions(taskID string, n boardNote) *markdown.Options {
	return boardMarkdownOptions(func(line int, checked bool) {
		itemText, ok := markdownTaskItemText(n.Text, line)
		if !ok {
			return
		}
		a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
			bf, _, err := boardToggleNoteTask(taskID, n.ID, line, itemText, checked, path)
			return bf, err
		}, func(err error) {
			if err != nil {
				a.setBanner(err.Error(), "")
			}
		})
	})
}

func toggleMarkdownTaskLine(src string, line int, checked bool) (string, bool) {
	if line < 1 {
		return src, false
	}
	lines := strings.Split(src, "\n")
	if line > len(lines) {
		return src, false
	}
	raw := lines[line-1]
	cr := ""
	if strings.HasSuffix(raw, "\r") {
		cr = "\r"
		raw = strings.TrimSuffix(raw, "\r")
	}
	i := 0
	for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t' || raw[i] == '>') {
		i++
	}
	if i >= len(raw) {
		return src, false
	}
	switch raw[i] {
	case '-', '*', '+':
		i++
	default:
		start := i
		for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
			i++
		}
		if i == start || i >= len(raw) || (raw[i] != '.' && raw[i] != ')') {
			return src, false
		}
		i++
	}
	if i >= len(raw) || (raw[i] != ' ' && raw[i] != '\t') {
		return src, false
	}
	for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t') {
		i++
	}
	if i+2 >= len(raw) || raw[i] != '[' || raw[i+2] != ']' {
		return src, false
	}
	if raw[i+1] != ' ' && raw[i+1] != 'x' && raw[i+1] != 'X' {
		return src, false
	}
	mark := byte(' ')
	if checked {
		mark = 'x'
	}
	lines[line-1] = raw[:i+1] + string(mark) + raw[i+2:] + cr
	return strings.Join(lines, "\n"), true
}

func (a *app) boardCommitChipRow(task boardTask, link boardCommitLink) {
	short := link.Hash
	if len(short) > 7 {
		short = short[:7]
	}
	key := boardCommitCacheKey(link.Repo, link.Hash)
	valid, checked := a.board.commitValid[key]
	stale := checked && !valid

	bg := s.Palette.Surface.Alpha(0.55)
	border := s.Palette.Border.Alpha(0.7)
	if stale {
		bg = s.Palette.Danger.Alpha(0.08)
		border = s.Palette.Danger.Alpha(0.35)
	}
	// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	row := ui.Row().Key("board-commit-row-"+link.Repo+"-"+link.Hash).
		Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(8), s.Align(s.Center), s.Radius(8), s.Background(bg)).Style(colorMotion())
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if !stale {
		row.Style(s.Hover(s.BorderColor(s.Palette.Accent.Alpha(0.5))))
	}
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	row.Style(s.BorderWidth(1), s.BorderColor(border))
	row.Children(func() {
		jumpBtn := ui.ButtonBase().Key("board-commit-open-"+link.Repo+"-"+link.Hash).
			Label(repoTitle(link.Repo)+" "+short).
			Tooltip(link.Repo+" @ "+link.Hash).
			Style(s.Grow(1), s.MinWidth(0), s.Justify(s.Start), s.Cursor(s.CursorPointer))
		jumpBtn.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					boardRepoDot(link.Repo, 7)
					ui.Text(repoTitle(link.Repo)).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true), s.NoShrink(true))
					ui.Text(short).Style(s.Font(currentMonoFont()), s.FontSize(13.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
					ui.Box().Style(s.Grow(1))
					if link.Agent != "" {
						boardAgentTag("board-commit-agent-"+link.Repo+"-"+link.Hash, link.Agent)
					}
					if stale {
						chipSoft("board-commit-stale-"+link.Repo+"-"+link.Hash, tr("提交已失效"), s.Palette.Danger, false)
					}
				})
				if link.Subject != "" {
					sub := ui.Text(link.Subject).Style(s.FontSize(14.5), s.SingleLine(true), s.MinWidth(0))
					if stale {
						// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
						sub.Style(s.TextColor(s.Palette.TextMuted))
					} else {
						// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
						sub.Style(s.TextColor(s.Palette.Text))
					}
				}
			})
		})
		jumpBtn.OnClick(func() {
			a.openBoardCommit(link)
		})
		paneIconButton("board-commit-unlink-"+link.Repo+"-"+link.Hash, tr("移除关联"), iconClose).OnClick(func() {
			a.commitBoardDrafts()
			a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
				bf, _, err := boardUnlinkCommit(task.ID, link.Repo, link.Hash, path)
				return bf, err
			}, nil)
		})
	})
}
