package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) boardModals() {
	a.newBoardTaskModal()
	a.linkBoardCommitModal()
	a.boardSnippetModal()
	a.boardDeleteTaskModal()
	a.boardDeleteNoteModal()
	a.boardImportModal()
	a.boardBackupRestoreModal()
	a.boardStorageModal()
	a.boardSwitchDirModal()
}

func (a *app) newBoardTaskModal() {
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-new-task-modal", &a.board.showNewModal, tr("新建看板任务"), 480, a.board.newSaving, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
			ui.Text(tr("标题")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.board.newTitle in a *ui.Signal and pass it
			ui.TextInput(draftSignal(&a.board.newTitle)).
				Placeholder(tr("一句话描述需要完成的任务")).OnSubmit(a.submitNewBoardTask).Key("board-new-title").
				Style(style.FontSize(13.5), style.Width(style.Fill)).AutoFocus()

			ui.Text(tr("状态")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
			newStatusSeg, newStatusIdx := boardStatusSegmented("board-new-status-seg", &a.board.newStatusIdx, 12.5)
			newStatusSeg.Group.OnChange(func() {
				a.board.newStatus = boardStatuses[newStatusIdx.Peek()]
			})

			ui.Row().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
					ui.Text(tr("重要紧急")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					boardPriorityPicker("board-new-priority", a.board.newPriority, &a.board.newPriorityOpen, true, func(p boardPriority) {
						a.board.newPriority = p
					})
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
					ui.Text(tr("截止日期")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					boardDueDatePicker("board-new-due", a.board.newDueDate, false, &a.board.newDueOpen, &a.board.newDuePicker, true, func(d string) {
						a.board.newDueDate = d
					})
				})
			})

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if known := a.boardKnownRepos(); len(known) > 0 {
				ui.Text(tr("关联项目（可选）")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
				ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					for _, rp := range known {
						repoPath := rp
						selected := slices.Contains(a.board.newRepos, repoPath)
						// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
						btn := ui.ButtonBase().Key("board-new-repo-"+repoPath).
							Label(repoTitle(repoPath)).Style(style.Padding(4, 9), style.Radius(5), style.Cursor(style.CursorPointer)).Style(colorMotion())
						if selected {
							// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							btn.Style(style.Background(style.Palette.Accent.Alpha(0.12))).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.5)))
						} else {
							// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							btn.Style(style.Background(style.Palette.Surface.Alpha(0.6))).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.7)))
						}
						btn.Children(func() {
							ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
								boardRepoDot(repoPath, 7)
								lbl := ui.Text(repoTitle(repoPath)).Style(style.FontSize(12.5), style.SingleLine(true))
								if selected {
									// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
									// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
									lbl.Style(style.TextColor(style.Palette.Accent)).Style(style.FontWeight(600))
								} else {
									// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
									lbl.Style(style.TextColor(style.Palette.TextMuted))
								}
							})
						})
						// TODO(mygo 1.0): this handler changes a.board.newRepos, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						btn.OnClick(func() {
							if selected {
								a.board.newRepos = slices.DeleteFunc(a.board.newRepos, func(s string) bool { return s == repoPath })
							} else {
								a.board.newRepos = append(a.board.newRepos, repoPath)
							}
						})
					}
				})
			}

			ui.Text(tr("任务描述（可选）")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep a.board.newDesc in a *ui.Signal and pass it
			ui.TextArea(draftSignal(&a.board.newDesc)).
				Placeholder(tr("补充任务背景、目标或验收标准…")).Key("board-new-desc").
				Style(style.Height(80), style.Width(style.Fill))

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.newErr != "" {
				ui.Text(trMessage(a.board.newErr)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
		})
	}, func() {
		// TODO(mygo 1.0): this handler changes a.board.showNewModal, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("取消")).Key("board-new-cancel").OnClick(func() {
			a.board.showNewModal = false
		})
		ui.PrimaryButton(tr("创建")).Key("board-new-submit").Disabled(func() bool {
			a.live()
			return a.board.newSaving || strings.TrimSpace(a.board.newTitle) == ""
		}).OnClick(func() {
			a.submitNewBoardTask()
		})
	})
}

func (a *app) submitNewBoardTask() {
	if a.board.newSaving {
		return
	}
	opts := boardAddTaskOptions{
		Title: a.board.newTitle, Description: a.board.newDesc, Status: a.board.newStatus,
		Priority: a.board.newPriority, DueDate: a.board.newDueDate, Repos: slices.Clone(a.board.newRepos),
	}
	a.board.newSaving = true
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		bf, _, err := boardAddTaskWithOptions(opts, path)
		return bf, err
	}, func(err error) {
		a.board.newSaving = false
		if err != nil {
			a.board.newErr = err.Error()
			return
		}
		a.board.showNewModal, a.board.newPriorityOpen, a.board.newDueOpen = false, false, false
	})
}

func (a *app) linkBoardCommitModal() {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-link-commit-modal", &a.board.showLinkModal, tr("关联提交到任务"), 540, a.board.linkBusy, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
			a.linkCommitRepoField()
			refEl := a.linkCommitRefField()
			a.linkCommitRecentPicker()

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.linkErr != "" {
				// TODO(mygo 1.0): .Background(style.Palette.Danger.Alpha(0.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(style.Palette.Danger.Alpha(0.3)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Key("board-link-err").Style(style.Width(style.Fill), style.Padding(8, 10), style.Gap(6), style.Align(style.Center), style.Radius(t.Radius), style.Background(style.Palette.
					Danger.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(style.Palette.
					Danger.Alpha(0.3))).Children(func() {
					ui.Icon(iconAlertCircle).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Danger), style.NoShrink(true))
					ui.Text(trMessage(a.board.linkErr)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
				})
			}
			if a.board.linkBusy {
				busyRow("board-link-busy", tr("正在读取提交信息…"), "")
			}
			// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
			refEl.OnShortcut(0, ui.KeyEnter, func() {
				if !a.board.linkBusy {
					a.submitBoardLinkCommit()
				}
			})
		})
	}, func() {
		// TODO(mygo 1.0): this handler changes a.board.showLinkModal, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("取消")).Key("board-link-cancel").Disabled(a.board.linkBusy).OnClick(func() {
			a.board.showLinkModal = false
		})
		ui.PrimaryButton(tr("关联")).Key("board-link-submit").Disabled(func() bool {
			a.live()
			return a.board.linkBusy || a.board.linkRepo == "" || strings.TrimSpace(a.board.linkRef) == ""
		}).OnClick(func() {
			a.submitBoardLinkCommit()
		})
	})
}

func (a *app) linkCommitRepoField() {
	c := ui.Current()
	t := c.Theme()
	known := a.boardKnownRepos()
	ui.Column().Key("board-link-repo-sec").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		ui.Text(tr("选择仓库")).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(known) == 0 {
			// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(0.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(style.Palette.Border.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Width(style.Fill), style.Padding(8, 10), style.Gap(8), style.Align(style.Center), style.Radius(t.Radius), style.Background(style.Palette.
				Surface.Alpha(0.5)), style.BorderWidth(1), style.BorderColor(style.Palette.
				Border.Alpha(0.6))).Children(func() {
				ui.Icon(iconFolderGit).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(tr("请先打开至少一个 Git 仓库")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			})
			return
		}
		repoLabel := tr("选择仓库")
		if a.board.linkRepo != "" {
			repoLabel = repoTitle(a.board.linkRepo) + " (" + homePath(a.board.linkRepo) + ")"
		}
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		repoBtn := ui.ButtonBase().Key("board-link-repo-btn").
			Label(repoLabel).
			Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(t.Radius), style.Align(style.Center), style.Cursor(style.CursorPointer)).Style(colorMotion()).Disabled(a.board.linkBusy)
		if a.board.linkRepo != "" {
			repoBtn.Tooltip(homePath(a.board.linkRepo))
		}
		repoBtn.Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderColor(style.Palette.TextMuted.Alpha(0.55))),
			style.Pressed(style.Background(style.Palette.SurfacePressed)))
		repoBtn.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.board.linkRepo != "" {
					boardRepoDot(a.board.linkRepo, 8)
					ui.Text(repoTitle(a.board.linkRepo)).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true), style.NoShrink(true))
					ui.Text(homePath(a.board.linkRepo)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				} else {
					ui.Icon(iconFolderGit).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.Text(tr("选择仓库")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				}
				ui.Icon(iconChevronDown).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			})
		})
		repoBtn.Menu(func(m *ui.Menu) {
			for _, rp := range known {
				repoPath := rp
				// TODO(mygo 1.0): this handler changes a.board.linkRepo, a.board.linkErr, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				m.Item(repoTitle(repoPath) + " (" + homePath(repoPath) + ")").Checked(a.board.linkRepo == repoPath).OnClick(func() {
					a.board.linkRepo = repoPath
					a.board.linkErr = ""
				})
			}
		})
	})
}

func (a *app) linkCommitRefField() ui.Element {
	c := ui.Current()
	t := c.Theme()
	var refEl ui.Element
	ui.Column().Key("board-link-ref-sec").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		ui.Text(tr("输入提交哈希或引用")).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		box := ui.Row().Key("board-link-ref-box").Style(style.Width(style.Fill), style.Height(34), style.Padding(0, 6, 0, 10), style.Gap(6), style.Align(style.Center), style.Radius(t.Radius), style.Background(style.Palette.
			Background)).Style(colorMotion())
		box.Children(func() {
			ui.Icon(iconGitCommit).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			if a.board.linkRefSig == nil {
				a.board.linkRefSig = draftSignal(&a.board.linkRef)
			}
			refEl = ui.TextInputBase(a.board.linkRefSig).
				Placeholder(tr("例如 HEAD、main 或提交哈希前缀")).Key("board-link-ref").
				Label(tr("输入提交哈希或引用")).
				Ref(&a.board.linkInput).
				Style(style.FontSize(13), style.Grow(1), style.MinWidth(0)).Disabled(a.board.linkBusy).
				FocusRing(false).AutoFocus()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			refEl.OnChange(func() {
				a.board.linkErr = ""
			})
			ui.Show(func() bool {
				return a.board.linkRefSig.Get() != "" && !a.board.linkBusy
			}, func() {
				closeIconButton("board-link-ref-clear", tr("清空")).OnClick(func() {
					a.board.linkRef = ""
					a.board.linkRefSig.Set("")
					a.board.linkErr = ""
					refEl.Focus()
				})
			})
		})
		border := style.Palette.Border
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		switch {
		case a.board.linkErr != "":
			border = style.Palette.Danger
		case refEl.Focused():
			border = style.Palette.Accent
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
			box.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: style.Palette.Accent.Alpha(0.15)}))
		}
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		box.Style(style.BorderWidth(1), style.BorderColor(border), style.Hover(style.BorderColor(style.Palette.TextMuted.Alpha(0.6))))
	})
	return refEl
}

func (a *app) linkCommitRecentPicker() {
	var matchedTab *repoTab
	for _, tab := range a.tabs {
		if normalizeBoardRepo(tab.path) == normalizeBoardRepo(a.board.linkRepo) {
			matchedTab = tab
			break
		}
	}
	if matchedTab == nil {
		return
	}

	var recent []commit
	for _, cm := range matchedTab.commits {
		if cm.hash == worktreeHash || cm.hash == zeroHash {
			continue
		}
		recent = append(recent, cm)
		if len(recent) >= 6 {
			break
		}
	}
	if len(recent) == 0 {
		return
	}

	linkedHashes := map[string]bool{}
	if idx := findBoardTaskIndex(a.board.file.Tasks, a.board.selectedID); idx >= 0 {
		for _, l := range a.board.file.Tasks[idx].Commits {
			if normalizeBoardRepo(l.Repo) == normalizeBoardRepo(a.board.linkRepo) {
				linkedHashes[strings.ToLower(l.Hash)] = true
			}
		}
	}
	trimmedRef := strings.ToLower(strings.TrimSpace(a.board.linkRef))

	ui.Column().Key("board-link-recent-sec").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(tr("或从近期提交选择")).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
			ui.Box().Style(style.Grow(1))
			if matchedTab.branch != "" {
				ui.Row().Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					ui.Icon(iconGitBranch).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.Text(matchedTab.branch).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
			}
		})

		// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(0.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key("board-link-recent-list").Style(style.Width(style.Fill), style.Padding(4), style.Gap(2), style.Radius(8), style.Background(style.Palette.
			Surface.Alpha(0.45)), style.BorderWidth(1), style.BorderColor(style.Palette.
			Border)).Children(func() {
			for _, cm := range recent {
				hexStr := hashHex(cm.hash)
				short := hexStr[:7]
				selected := trimmedRef != "" && (strings.EqualFold(trimmedRef, hexStr) || (len(trimmedRef) >= 6 && strings.HasPrefix(hexStr, trimmedRef)))
				alreadyLinked := linkedHashes[hexStr]
				subj := cm.subject
				if subj == "" {
					subj = tr("（无说明）")
				}

				tipParts := []string{short}
				if cm.author != "" {
					tipParts = append(tipParts, cm.author)
				}
				if when := cm.whenText(); when != "" {
					tipParts = append(tipParts, when)
				}
				tip := strings.Join(tipParts, " · ") + "\n" + subj
				if alreadyLinked {
					tip += "\n" + tr("已关联到此任务")
				}

				// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
				row := ui.ButtonBase().Key("board-link-pick-"+hexStr).
					Label(short+" "+subj).
					Tooltip(tip).
					Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(6), style.Justify(style.Start), style.Cursor(style.CursorPointer)).Style(colorMotion()).Disabled(a.board.linkBusy)
				// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				row.Style(style.BorderWidth(1), style.BorderColor(style.Transparent), style.When(func() bool { return selected }, style.Background(style.Palette.Accent.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.4))), style.When(func() bool { return !(selected) }, style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Transparent))), style.When(func() bool { return !(selected) }, style.Pressed(style.Background(style.Palette.SurfacePressed), style.BorderWidth(1), style.BorderColor(style.Transparent))))

				row.Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						hashBg := style.Palette.SurfaceHover
						hashFg := style.Palette.TextMuted
						if selected {
							hashBg = style.Palette.Accent.Alpha(0.16)
							hashFg = style.Palette.Accent
						}
						ui.Row().Style(style.Padding(1, 6), style.Radius(4), style.Background(hashBg), style.NoShrink(true)).Children(func() {
							ht := ui.Text(short).Style(style.Font(currentMonoFont()), style.FontSize(11.5), style.TextColor(hashFg), style.SingleLine(true))
							if selected {
								// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
								ht.Style(style.FontWeight(600))
							}
						})
						subEl := ui.Text(subj).Style(style.FontSize(12.5), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						switch {
						case selected:
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
							subEl.Style(style.FontWeight(500)).Style(style.TextColor(style.Palette.Text))
						case alreadyLinked:
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							subEl.Style(style.TextColor(style.Palette.TextMuted))
						default:
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							subEl.Style(style.TextColor(style.Palette.Text))
						}
						// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						switch {
						case selected:
							ui.Icon(iconCheck).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Accent), style.NoShrink(true))
						case alreadyLinked:
							ui.Icon(iconLink).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
						case cm.when > 0:
							ui.Text(time.Unix(cm.when, 0).Local().Format("01-02")).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
						}
					})
				})
				// TODO(mygo 1.0): this handler changes a.board.linkRef, a.board.linkErr, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				row.OnClick(func() {
					a.board.linkRef = hexStr
					if a.board.linkRefSig != nil {
						a.board.linkRefSig.Set(hexStr)
					}
					a.board.linkErr = ""
				})
			}
		})
	})
}

func (a *app) submitBoardLinkCommit() {
	taskID := a.board.selectedID
	repo := a.board.linkRepo
	ref := strings.TrimSpace(a.board.linkRef)
	if taskID == "" || repo == "" || ref == "" {
		return
	}
	instance := a.board.boardInstance
	a.board.linkBusy = true
	a.board.linkErr = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		link, err := readBoardCommitSnapshot(ctx, repo, ref, "human")
		if err != nil {
			a.post(func() {
				if a.closed || a.board.boardInstance != instance {
					return
				}
				a.board.linkBusy = false
				a.board.linkErr = err.Error()
			})
			return
		}
		a.post(func() {
			if a.closed || a.board.boardInstance != instance {
				return
			}
			a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
				bf, _, err := boardLinkCommit(taskID, link, path)
				return bf, err
			}, func(err error) {
				a.board.linkBusy = false
				if err != nil {
					a.board.linkErr = err.Error()
					return
				}
				a.rememberBoardCommit(link)
				a.board.showLinkModal = false
			})
		})
	}()
}

func (a *app) boardSnippetModal() {
	snippet := boardRuleSnippet()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-snippet-modal", &a.board.showSnippet, tr("Agent 看板协作规则"), 560, false, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep snippet in a *ui.Signal and pass it
			ui.TextArea(draftSignal(&snippet)).Key("board-snippet-text").Style(style.Font(currentMonoFont()), style.FontSize(12), style.Height(210), style.Width(style.Fill)).ReadOnly(true)
		})
	}, func() {
		copyTextButton("board-snippet-copy", "复制规则", snippet)
		// TODO(mygo 1.0): this handler changes a.board.showSnippet, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.PrimaryButton(tr("完成")).Key("board-snippet-close").OnClick(func() {
			a.board.showSnippet = false
		})
	})
}

// boardDeleteTaskModal asks before a task and everything linked to it disappears;
// there is no undo, so one click in the card menu or drawer must not be enough.
func (a *app) boardDeleteTaskModal() {
	open := a.board.deleteTaskID != ""
	if !open {
		return
	}
	id := a.board.deleteTaskID

	task, ok := boardTaskByID(a.board.file.Tasks, id)
	label := id
	if ok {
		label = task.ID + " " + task.Title
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-delete-task-modal", &open, tr("删除看板任务"), 420, false, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text))
			ui.Text(tr("任务和它的关联提交、备注会一起删除，无法恢复。")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
		})
	}, func() {
		ui.Button(tr("取消")).Key("board-delete-cancel").OnClick(func() {
			a.board.deleteTaskID = ""
		})
		dangerButton("board-delete-confirm", tr("确认删除")).OnClick(func() {
			a.board.deleteTaskID = ""
			a.changeBoard(func(path boardWriteTarget) (boardFile, error) { return boardDeleteTask(id, path) }, func(err error) {
				if err != nil {
					a.setBanner(err.Error(), "")
				} else {
					a.forgetBoardTaskDraft(id)
				}
			})
		})
	})
}

// boardDeleteNoteModal asks before removing a note from a task; notes have no
// undo, so clicking the trash icon opens a confirmation dialog first.
func (a *app) boardDeleteNoteModal() {
	open := a.board.deleteNoteTaskID != "" && a.board.deleteNoteID != ""
	if !open {
		return
	}
	taskID := a.board.deleteNoteTaskID
	noteID := a.board.deleteNoteID
	task, ok := boardTaskByID(a.board.file.Tasks, taskID)
	var note boardNote
	found := false
	if ok {
		for _, n := range task.Notes {
			if n.ID == noteID {
				note = n
				found = true
				break
			}
		}
	}
	if !found {
		a.board.deleteNoteTaskID = ""
		a.board.deleteNoteID = ""
		return
	}

	preview := strings.Join(strings.Fields(note.Text), " ")
	if runes := []rune(preview); len(runes) > 120 {
		preview = string(runes[:120]) + "…"
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-delete-note-modal", &open, tr("删除备注"), 420, false, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			if preview != "" {
				ui.Text(preview).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text))
			}
			ui.Text(tr("备注删除后无法恢复。")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
		})
	}, func() {
		ui.Button(tr("取消")).Key("board-delete-note-cancel").OnClick(func() {
			a.board.deleteNoteTaskID, a.board.deleteNoteID = "", ""
		})
		dangerButton("board-delete-note-confirm", tr("确认删除")).OnClick(func() {
			a.board.deleteNoteTaskID, a.board.deleteNoteID = "", ""
			a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
				bf, _, err := boardDeleteNote(taskID, noteID, path)
				return bf, err
			}, func(err error) {
				if err != nil {
					a.setBanner(err.Error(), "")
				} else if a.board.editingNoteID == noteID {
					a.board.editingNoteID, a.board.editingNoteText = "", ""
				}
			})
		})
	})
}

func (a *app) linkCommitToBoardTask(tab *repoTab, cm commit, taskID string) {
	if a.dockerActionBlocked(tab) {
		return
	}
	if tab == nil || cm.hash == zeroHash || cm.hash == worktreeHash {
		return
	}
	link := boardCommitFromRow(tab, cm)
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		bf, _, err := boardLinkCommit(taskID, link, path)
		return bf, err
	}, func(err error) {
		if err != nil {
			a.setBanner(err.Error(), "")
			return
		}
		a.rememberBoardCommit(link)
		a.pendingToast = fmt.Sprintf("已关联到 %s", taskID)
	})
}

func boardCommitFromRow(tab *repoTab, cm commit) boardCommitLink {
	prov := tab.provenance.Get(cm.prov)
	return boardCommitLink{
		Repo:    canonicalRepoDir(tab.path),
		Hash:    hashHex(cm.hash),
		Subject: cm.subject,
		Branch:  tab.branch,
		Agent:   prov.Agent,
		Model:   prov.Model,
		AddedBy: "human",
		AddedAt: time.Now().UTC(),
	}
}

func (a *app) rememberBoardCommit(link boardCommitLink) {
	if a.board.commitValid == nil {
		a.board.commitValid = map[string]bool{}
	}
	a.board.commitValid[boardCommitCacheKey(link.Repo, link.Hash)] = true
}

func (a *app) createBoardTaskWithCommit(tab *repoTab, cm commit) {
	if a.dockerActionBlocked(tab) {
		return
	}
	if tab == nil || cm.hash == zeroHash || cm.hash == worktreeHash {
		return
	}
	title := strings.TrimSpace(cm.subject)
	if title == "" {
		title = hashHex(cm.hash)[:7]
	}
	link := boardCommitFromRow(tab, cm)
	opts := boardAddTaskOptions{Title: title, Status: boardDoing, Repos: []string{tab.path}, Commit: &link}
	var created boardTask
	a.changeBoard(func(path boardWriteTarget) (boardFile, error) {
		bf, task, err := boardAddTaskWithOptions(opts, path)
		created = task
		return bf, err
	}, func(err error) {
		if err != nil {
			a.setBanner(err.Error(), "")
			return
		}
		a.rememberBoardCommit(link)
		a.pendingToast = fmt.Sprintf("已关联到 %s", created.ID)
	})
}

func boardBackupReasonLabel(reason string) string {
	switch reason {
	case "delete":
		return tr("删除前")
	case "archive":
		return tr("归档前")
	case "import":
		return tr("导入前")
	case "restore":
		return tr("恢复前")
	case "switch-merge", "switch-overwrite":
		return tr("切换目录前")
	default:
		return tr("自动快照")
	}
}

func (a *app) startBoardExport() {
	if a.picking || a.win == nil {
		return
	}
	a.picking = true
	win := a.win
	defaultName := fmt.Sprintf("xylring-board-%s.json", time.Now().Format("20060102"))
	go func() {
		outPath, err := saveBoardExportDialog(win, defaultName)
		if err != nil || strings.TrimSpace(outPath) == "" {
			a.post(func() {
				a.picking = false
				if err != nil {
					a.setBanner(trimMsg(err.Error()), "")
				}
			})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		bundle, expErr := boardExport(ctx, boardExportOptions{IncludeArchived: true})
		if expErr == nil {
			expErr = writeBoardExportFile(outPath, bundle)
		}
		a.post(func() {
			a.picking = false
			if expErr != nil {
				a.setBanner(trimMsg(expErr.Error()), "")
				return
			}
			a.pendingToast = fmt.Sprintf("已导出 %d 个任务", len(bundle.Tasks))
		})
	}()
}

func (a *app) startBoardImport() {
	if a.picking || a.win == nil {
		return
	}
	a.picking = true
	win := a.win
	known := a.boardKnownRepos()
	go func() {
		paths, err := openBoardImportDialog(win)
		if err != nil || len(paths) == 0 {
			a.post(func() {
				a.picking = false
				if err != nil {
					a.setBanner(trimMsg(err.Error()), "")
				}
			})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		plan, planErr := buildBoardImportPlan(ctx, paths[0], known)
		a.post(func() {
			a.picking = false
			if planErr != nil {
				a.setBanner(trimMsg(planErr.Error()), "")
				return
			}
			a.board.importPlan = plan
			a.board.importModeIdx = 0
			a.board.importErr = ""
			a.board.importBusy = false
			a.board.showImportModal = true
		})
	}()
}

func (a *app) executeBoardImport() {
	if a.boardReplacing() {
		return
	}
	mode := boardImportMerge
	if a.board.importModeIdx == 1 {
		mode = boardImportReplace
	}
	repoMap := map[string]string{}
	for _, m := range a.board.importPlan.RepoMappings {
		if strings.TrimSpace(m.ChosenPath) != "" && normalizeBoardRepo(m.ChosenPath) != normalizeBoardRepo(m.OldPath) {
			repoMap[m.OldPath] = m.ChosenPath
		}
	}
	draftErr := a.commitBoardDrafts()
	path := a.boardWriteTarget()
	a.board.importBusy = true
	a.board.importErr = ""
	srcPath := a.board.importPlan.SourcePath
	var bf boardFile
	var res boardImportResult
	var err error
	var warnings []string
	a.runBoardJob(func() {
		if draftErr != nil && *draftErr != nil {
			err = *draftErr
			return
		}
		bf, res, err = boardImport(srcPath, boardImportOptions{Mode: mode, RepoMap: repoMap}, path)
		warnings = takeBoardWarnings()
	}, func() {
		a.board.importBusy = false
		if err != nil {
			a.board.importErr = err.Error()
			return
		}
		a.resetBoardAfterReplace()
		// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		a.applyBoardFile(bf)
		a.board.loaded = true
		if len(warnings) > 0 {
			a.setBanner(warnings[0], "")
		}
		a.board.showImportModal = false
		a.pendingToast = fmt.Sprintf("已导入 %d 个任务", res.ImportedTasks)
	})
}

func (a *app) pickRemapRepoDir(idx int) {
	if a.picking || a.win == nil || idx < 0 || idx >= len(a.board.importPlan.RepoMappings) {
		return
	}
	a.picking = true
	win := a.win
	defDir := a.board.importPlan.RepoMappings[idx].ChosenPath
	go func() {
		paths, err := openBoardDirDialog(win, defDir)
		a.post(func() {
			a.picking = false
			if err != nil {
				a.board.importErr = trimMsg(err.Error())
				return
			}
			if len(paths) == 0 || idx >= len(a.board.importPlan.RepoMappings) {
				return
			}
			chosen := normalizeBoardRepo(paths[0])
			if !isBoardRepoAvailable(chosen) {
				a.board.importErr = "所选目录不是有效的 Git 仓库"
				return
			}
			a.board.importErr = ""
			a.board.importPlan.RepoMappings[idx].ChosenPath = chosen
			a.board.importPlan.RepoMappings[idx].Status = "matched"
		})
	}()
}

func (a *app) openBoardBackupsModal() {
	defer a.updateWindowPage()
	items, err := listBoardBackups()
	if err != nil {
		a.board.backups = nil
		a.board.backupsErr = err.Error()
	} else {
		a.board.backups = items
		a.board.backupsErr = ""
	}
	a.board.showBackupsModal = true
}

func (a *app) restoreBoardFromBackup(backupPath string) {
	if a.boardReplacing() {
		return
	}
	draftErr := a.commitBoardDrafts()
	path := a.boardWriteTarget()
	a.board.storageBusy = true
	var bf boardFile
	var err error
	var warnings []string
	a.runBoardJob(func() {
		if draftErr != nil && *draftErr != nil {
			err = *draftErr
			return
		}
		bf, err = boardRestoreBackup(backupPath, path)
		warnings = takeBoardWarnings()
	}, func() {
		a.board.storageBusy = false
		if err != nil {
			a.board.backupsErr = err.Error()
			return
		}
		a.resetBoardAfterReplace()
		// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		a.applyBoardFile(bf)
		a.board.loaded = true
		if len(warnings) > 0 {
			a.setBanner(warnings[0], "")
		}
		a.board.showBackupsModal = false
		a.pendingToast = fmt.Sprintf("已恢复 %d 个任务", len(bf.Tasks))
	})
}

func (a *app) openBoardStorageModal() {
	defer a.updateWindowPage()
	a.refreshBoardStorageInfo()
	a.board.storageErr = ""
	a.board.showStorageModal = true
}

func (a *app) openBoardFolder() {
	info := a.currentBoardStorageInfo()
	if info.ActiveDir == "" {
		return
	}
	_ = os.MkdirAll(info.ActiveDir, 0o755)
	if err := openFolderInFileManager(info.ActiveDir); err != nil {
		a.setBanner(trimMsg(err.Error()), "")
	}
}

func (a *app) pickBoardStorageDir() {
	if a.picking || a.win == nil {
		return
	}
	a.picking = true
	win := a.win
	info := a.currentBoardStorageInfo()
	go func() {
		paths, err := openBoardDirDialog(win, info.ActiveDir)
		a.post(func() {
			a.picking = false
			if err != nil {
				a.board.storageErr = trimMsg(err.Error())
				return
			}
			if len(paths) == 0 {
				return
			}
			a.beginSwitchBoardDir(paths[0])
		})
	}()
}

func (a *app) beginSwitchBoardDir(targetDir string) {
	clean := strings.TrimSpace(targetDir)
	if clean == "" {
		return
	}
	clean = filepath.Clean(clean)
	a.refreshBoardStorageInfo()
	if !a.board.storageNeedsRepair && clean == filepath.Clean(a.board.storageInfo.ActiveDir) {
		return
	}
	hasBoard, count, err := boardProbeDir(clean)
	if err != nil {
		a.board.storageErr = err.Error()
		return
	}
	if hasBoard {
		a.board.switchTargetDir = clean
		a.board.switchTargetCount = count
		a.board.switchDirErr = ""
		a.board.showSwitchDirModal = true
		return
	}
	if a.board.storageNeedsRepair {
		a.board.storageErr = fmt.Sprintf(tr("目标目录没有可用的看板数据: %s"), clean)
		return
	}
	a.applySwitchBoardDir(clean, boardSwitchAuto)
}

func (a *app) applySwitchBoardDir(targetDir string, strategy boardDirSwitchStrategy) {
	if a.boardReplacing() {
		return
	}
	path := a.boardWriteTarget()
	targetPath := filepath.Join(targetDir, "board.json")
	repairSameBoard := a.board.storageNeedsRepair && path.Path == targetPath
	var draftErr *error
	if !repairSameBoard {
		draftErr = a.commitBoardDrafts()
	}
	a.board.storageBusy = true
	var bf boardFile
	var info boardStorageInfo
	var err, infoErr error
	a.runBoardJob(func() {
		if draftErr != nil && *draftErr != nil {
			err = *draftErr
			return
		}
		bf, err = boardSwitchStorageDir(targetDir, strategy, path)
		info, infoErr = boardLocationInfo()
	}, func() {
		a.board.storageBusy = false
		if info.ActiveDir != "" || infoErr != nil {
			a.applyBoardStorageInfo(info, infoErr)
		}
		if err != nil {
			a.board.switchDirErr = err.Error()
			a.board.storageErr = err.Error()
			return
		}
		a.board.showSwitchDirModal = false
		a.board.showStorageModal = false
		a.board.storageErr = ""
		a.board.switchDirErr = ""
		keepDraft := repairSameBoard && path.InstanceID == bf.InstanceID
		if !keepDraft {
			a.resetBoardAfterReplace()
		}
		a.board.loadedPath = targetPath
		// TODO(mygo 1.0): applyBoardFile reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		a.applyBoardFile(bf)
		a.board.loaded = true
		if keepDraft {
			a.commitBoardDrafts()
		}
		a.pendingToast = "已切换看板数据目录"
	})
}

func (a *app) boardImportModal() {
	c := ui.Current()
	if !a.board.showImportModal {
		return
	}
	t := c.Theme()
	plan := &a.board.importPlan
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-import-modal", &a.board.showImportModal, tr("导入看板备份"), 520, a.board.importBusy, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Icon(iconFileText).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(filepath.Base(plan.SourcePath)).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(plan.SourcePath)
				ui.Textf(tr("%d 个任务"), plan.TotalTasks).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			})
			// TODO(mygo 1.0): ui.Segmented takes a signal in 1.0, not a pointer: keep a.board.importModeIdx in a *ui.Signal and pass it
			ui.Segmented(draftSignal(&a.board.importModeIdx), tr("合并到现有看板"), tr("覆盖现有看板")).Key("board-import-mode").Style(style.Width(style.Fill))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.importModeIdx == 0 && len(plan.ConflictIDs) > 0 {
				ui.Textf(tr("%d 个任务编号冲突，导入时将自动重新编号。"), len(plan.ConflictIDs)).
					Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.importModeIdx == 1 {
				ui.Text(tr("覆盖将替换当前所有任务，操作前会自动备份。")).Style(style.FontSize(12.5), style.TextColor(style.Palette.Danger))
			}
			hasUnmatched := false
			for _, m := range plan.RepoMappings {
				if m.Status != "matched" {
					hasUnmatched = true
					break
				}
			}
			if hasUnmatched {
				ui.Divider()
				ui.Text(tr("仓库路径映射")).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text))
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i := range plan.RepoMappings {
					idx := i
					m := plan.RepoMappings[idx]
					if m.Status == "matched" {
						continue
					}
					ui.Row().Key(fmt.Sprintf("remap-repo-%d", idx)).Style(style.Width(style.Fill), style.Padding(8, 10), style.Gap(8), style.Align(style.Center), style.Radius(t.Radius), style.Background(style.Palette.
						Surface), style.BorderWidth(1), style.BorderColor(style.Palette.
						Border)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Text(repoTitle(m.OldPath)).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
								if m.Status == "suggested" {
									chip("suggested", tr("已自动匹配"), chipStyle{Text: style.Palette.Accent, Background: style.Palette.Accent.Alpha(0.12), FontSize: 10})
								} else {
									chip("missing", tr("未在本机找到"), chipStyle{Text: style.Palette.Warning, Background: style.Palette.Warning.Alpha(0.12), FontSize: 10})
								}
							})
							sub := m.OldPath
							if m.ChosenPath != "" {
								sub = homePath(m.ChosenPath)
							}
							ui.Text(sub).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(sub)
						})
						ui.Button(tr("选择目录…")).Key(fmt.Sprintf("remap-pick-%d", idx)).Style(style.Padding(3, 8), style.FontSize(12)).Disabled(a.picking).OnClick(func() {
							a.pickRemapRepoDir(idx)
						})
					})
				}
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.importErr != "" {
				ui.Text(trMessage(a.board.importErr)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
		})
	}, func() {
		// TODO(mygo 1.0): this handler changes a.board.showImportModal, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("取消")).Key("board-import-cancel").Disabled(a.board.importBusy).OnClick(func() {
			a.board.showImportModal = false
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.board.importModeIdx == 1 {
			dangerButton("board-import-confirm", tr("确认覆盖")).Disabled(a.board.importBusy).OnClick(func() {
				a.executeBoardImport()
			})
		} else {
			ui.PrimaryButton(tr("确认导入")).Key("board-import-confirm").Disabled(a.board.importBusy).OnClick(func() {
				a.executeBoardImport()
			})
		}
	})
}

func (a *app) boardBackupRestoreModal() {
	c := ui.Current()
	if !a.board.showBackupsModal {
		return
	}
	t := c.Theme()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-backups-modal", &a.board.showBackupsModal, tr("恢复自动备份"), 500, a.board.storageBusy, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.backupsErr != "" {
				ui.Text(trMessage(a.board.backupsErr)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(a.board.backups) == 0 {
				ui.Column().Style(style.Width(style.Fill), style.Padding(18), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Text(tr("暂无自动备份")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
				})
				return
			}
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, b := range a.board.backups {
				backup := b
				ui.Row().Key(fmt.Sprintf("backup-item-%d", i)).Style(style.Width(style.Fill), style.Padding(9, 12), style.Gap(10), style.Align(style.Center), style.Radius(t.Radius), style.Background(style.Palette.
					Surface), style.BorderWidth(1), style.BorderColor(style.Palette.
					Border)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Text(backup.CreatedAt.Local().Format("2006-01-02 15:04:05")).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text))
							chip("reason", boardBackupReasonLabel(backup.Reason), chipStyle{Text: style.Palette.TextMuted, Background: style.Palette.Border.Alpha(0.4), FontSize: 10})
						})
						ui.Textf(tr("%d 个任务"), backup.TaskCount).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					})
					ui.Button(tr("恢复")).Key(fmt.Sprintf("backup-restore-%d", i)).Style(style.Padding(4, 10), style.FontSize(12)).OnClick(func() {
						a.restoreBoardFromBackup(backup.Path)
					})
				})
			}
		})
	}, func() {
		// TODO(mygo 1.0): this handler changes a.board.showBackupsModal, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("完成")).Key("board-backups-close").OnClick(func() {
			a.board.showBackupsModal = false
		})
	})
}

func (a *app) boardStorageModal() {
	c := ui.Current()
	if !a.board.showStorageModal {
		return
	}
	t := c.Theme()
	info := a.currentBoardStorageInfo()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-storage-modal", &a.board.showStorageModal, tr("看板数据目录"), 480, false, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(8), style.Align(style.Center), style.Radius(t.Radius), style.Background(style.Palette.
				Surface), style.BorderWidth(1), style.BorderColor(style.Palette.
				Border)).Children(func() {
				ui.Icon(iconFolder).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(homePath(info.ActiveDir)).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(info.ActiveDir)
				if info.IsCustom {
					chip("custom", tr("自定义"), chipStyle{Text: style.Palette.Accent, Background: style.Palette.Accent.Alpha(0.12), FontSize: 10})
				}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if info.FromEnv {
				ui.Text(tr("当前通过环境变量 XYLRING_BOARD_DIR 指定目录。")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.storageErr != "" {
				ui.Text(trMessage(a.board.storageErr)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
		})
	}, func() {
		ui.Button(tr("打开目录")).Key("board-storage-open").OnClick(func() {
			a.openBoardFolder()
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if info.IsCustom {
			ui.Button(tr("恢复默认")).Key("board-storage-reset").Disabled(info.FromEnv || a.picking).OnClick(func() {
				a.beginSwitchBoardDir(info.DefaultDir)
			})
		}
		ui.PrimaryButton(tr("更改目录…")).Key("board-storage-change").Disabled(info.FromEnv || a.picking).OnClick(func() {
			a.pickBoardStorageDir()
		})
	})
}

func (a *app) boardSwitchDirModal() {
	if !a.board.showSwitchDirModal {
		return
	}

	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("board-switch-dir-modal", &a.board.showSwitchDirModal, tr("目标目录已有看板数据"), 480, a.board.storageBusy, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Text(homePath(a.board.switchTargetDir)).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true)).Tooltip(a.board.switchTargetDir)
			ui.Textf(tr("该目录中已有 %d 个任务，请选择处理方式。"), a.board.switchTargetCount).
				Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.board.switchDirErr != "" {
				ui.Text(trMessage(a.board.switchDirErr)).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
		})
	}, func() {
		// TODO(mygo 1.0): this handler changes a.board.showSwitchDirModal, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("取消")).Key("board-switch-cancel").OnClick(func() {
			a.board.showSwitchDirModal = false
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !a.board.storageNeedsRepair {
			dangerButton("board-switch-overwrite", tr("覆盖目标")).OnClick(func() {
				a.applySwitchBoardDir(a.board.switchTargetDir, boardSwitchOverwriteTarget)
			})
			ui.Button(tr("合并过去")).Key("board-switch-merge").OnClick(func() {
				a.applySwitchBoardDir(a.board.switchTargetDir, boardSwitchMergeTarget)
			})
		}
		ui.PrimaryButton(tr("使用目标数据")).Key("board-switch-use").OnClick(func() {
			a.applySwitchBoardDir(a.board.switchTargetDir, boardSwitchUseTarget)
		})
	})
}
