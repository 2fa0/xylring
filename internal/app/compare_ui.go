package app

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type fileViewPillMatch struct{ key string }

type diffLayoutPillMatch struct{}

type mergeParentPillMatch struct{ tabID int }

// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
func inspectFilesMotion(inDiff bool) style.Attr {
	if inDiff {
		return style.Of(
			ui.Animate(&ui.Transition{Animation: uiSpring, Opacity: true}),
			style.Enter(style.Opacity(0)),
		)
	}
	return diffPaneMotion()
}

func diffPaneMotion() style.Attr {
	return style.Of(
		ui.Animate(&ui.Transition{Animation: uiSpring, Pose: true, Opacity: true}),
		style.Enter(style.X(28), style.Opacity(0)),
	)
}

func floatingInspectorMotion() style.Attr {
	return style.Of(
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionPane, Ease: ui.EaseOut}, Pose: true, Opacity: true}),
		style.Enter(style.X(16), style.Opacity(0)),
	)
}

func historyPaneMotion() style.Attr {
	// 保持不透明，避免对整页提交图谱创建全窗离屏渲染目标。
	return style.Of(
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionPane, Ease: ui.EaseOut}, Pose: true}),
		style.Enter(style.X(-12)),
	)
}

func fileViewToggleWidget(key, label string, view *int, onChange func()) {
	c := ui.Current()
	theme := c.Theme()
	trackBg := style.RGBA(15, 23, 42, 0.045)
	pillActiveBg := paletteForTheme(theme).pillActiveBg
	if theme.Dark {
		trackBg = style.RGBA(255, 255, 255, 0.05)
	}
	seg := ui.SegmentedBase(draftSignal(view))
	seg.Group.Key(key)
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
	seg.Group.Style(style.NoShrink(true)).Style(style.Align(style.Stretch)).Style(style.Padding(2)).Style(style.Gap(2)).Style(style.Radius(8)).
		Style(style.Background(trackBg)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55))).Label(tr(label))
	seg.Group.Children(func() {
		icons := [2]*ui.SVG{iconList, iconListTree}
		names := [2]string{"列表", "树"}
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, ic := range icons {
			active := i == *view
			// TODO(mygo 1.0): .Segment() takes no index in 1.0: the first call makes segment 0, the next segment 1, so call it in their order (it was i)
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			s := seg.Segment().Label(tr(names[i])).Tooltip(tr(names[i])).
				Style(style.Padding(theme.Space(1), theme.Space(1.5))).Style(style.Radius(6)).Style(style.Align(style.Center), style.Justify(style.Center)).
				Style(style.Cursor(style.CursorPointer)).Style(colorMotion())
			if !active {
				s.Style(style.Background(style.Palette.SurfaceHover.Alpha(0.7)))
			}
			s.Children(func() {
				if active {
					// TODO(mygo 1.0): .Border(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					pill := ui.Box().Key(key+"-active-pill").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Radius(6), style.Background(pillActiveBg), style.BorderWidth(1), style.BorderColor(style.Palette.
						Border.Alpha(0.55)), style.ZIndex(0), ui.Animate(&ui.Transition{Animation: uiSpring, Position: true, Size: true, Colors: true, Shadow: true, Match: fileViewPillMatch{key: key}})).IgnoreInput(true)

					if theme.Dark {
						// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
						pill.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.08), Inset: true}))
					} else {
						// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
						pill.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: style.RGBA(15, 23, 42, 0.08)}))
					}
				}
				icColor := style.Palette.TextMuted
				if active {
					icColor = style.Palette.Text
				}
				ui.Icon(ic).Style(style.TextColor(icColor), style.ZIndex(1))
			})
		}
	})
	if onChange != nil {
		seg.Group.OnChange(onChange)
	}
}

func (a *app) fileViewToggle() {
	fileViewToggleWidget("file-view", "文件视图", &a.fileView, func() {
		a.queueSession()
	})
}

func (a *app) inspectAmbientColor(t *repoTab) style.Color {
	if t.worktree {
		for _, f := range t.worktreeFiles {
			if f.extra == "冲突" {
				return style.Palette.Danger
			}
		}
		return style.Palette.Warning
	}
	if t.comparison != nil {
		return style.Palette.Accent
	}
	if t.inspecting != zeroHash {
		if idx := t.indexOf(t.inspecting); idx >= 0 {
			return graphColor(t.commits[idx].nodeColor, nil)
		}
	}
	return style.Palette.Accent
}

func (a *app) inspectFilesPane(t *repoTab) {
	c := ui.Current()
	theme := c.Theme()
	tint := a.inspectAmbientColor(t)
	alpha := float32(0.065)
	if theme.Dark {
		alpha = 0.095
	}
	inDiff := a.hasInspectDiff(t)
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	col := ui.Column().Key(fmt.Sprintf("inspect-files-pane-%d", t.id)).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Background(style.Palette.Background), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 0, 1))
	if inDiff {
		col.Style(inspectFilesMotion(true))
	}
	col.Children(func() {
		ui.Column().Key("inspect-files-header-band").Style(style.Width(style.Fill), style.NoShrink(true), style.Background(tint.Alpha(alpha*0.7))).
			Children(func() {
				a.fileListHeader(t)
				if !t.worktree {
					a.commitSummaryCard(t)
					a.mergeParentBar(t)
				}
			})
		a.fileFilterBar(t)
		if t.compareLoading && len(t.compareFiles) == 0 {
			busyBlock("files-loading", tr("正在读取改动…"), "").Style(style.Grow(1))
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t.compareErr != "" && len(t.compareFiles) == 0 {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(12)).Children(func() {
				ui.Text(trMessage(t.compareErr)).Style(style.TextColor(style.Palette.Danger))
			})
			return
		}
		ui.Themed(listTheme()).Key("file-selection-theme").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
			if a.fileView == 1 {
				a.fileTreeList(t)
			} else {
				a.fileFlatList(t)
			}
			if len(t.compareFiles) == 0 && !t.compareLoading {
				emptyHint("files-empty", emptyHintProps{
					Icon:  iconGitCompare,
					Title: filesEmptyHint(t),
				}).Style(style.Grow(1))
			}
		})
		if t.worktree {
			a.worktreeCommitCard(t)
		}
	})
}

// noMatchingFiles says the filter hid every file, and clears it on request.
func noMatchingFiles(clearFilter func()) {
	emptyHint("files-no-match", emptyHintProps{
		Icon:  iconSearch,
		Title: tr("无匹配文件"),
		Action: func() {
			// TODO(mygo 1.0): this handler changes *filter, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(tr("清除筛选")).Key("files-clear-filter").OnClick(clearFilter)
		},
	})
}

// allFilesReviewedEmpty is shown when the unread-only filter hides all files because every file is reviewed.
func allFilesReviewedEmpty(showAll func()) {
	emptyHint("files-all-read", emptyHintProps{
		Icon:  iconCheck,
		Title: tr("所有文件均已读"),
		Action: func() {
			ui.Button(tr("显示全部")).Key("files-show-all").OnClick(showAll)
		},
	})
}

// filesEmptyHint is the one sentence an empty file list shows: a clean
// worktree, a commit that changed nothing, or two versions that match.
func filesEmptyHint(t *repoTab) string {
	switch {
	case t.worktree:
		return tr("工作区没有未提交的改动")
	case t.comparison != nil:
		return tr("这两个版本没有文件差异")
	default:
		if idx := t.indexOf(t.inspecting); idx >= 0 && len(t.commits[idx].parents) > 1 {
			return tr("这两个版本没有文件差异")
		}
		return tr("这条提交没有改动任何文件")
	}
}

func (a *app) fileDiffPane(t *repoTab) {
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	ui.Column().Key(fmt.Sprintf("inspect-diff-pane-%d", t.id)).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Style(diffPaneMotion()).Children(func() {
		a.fileDiffHeader(t)
		if t.compareLoading && len(t.compareFiles) == 0 {
			busyBlock("diff-loading", tr("正在读取改动…"), "").Style(style.Grow(1))
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t.compareErr != "" && len(t.compareFiles) == 0 {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(24)).Children(func() {
				ui.Text(trMessage(t.compareErr)).Style(style.TextColor(style.Palette.Danger))
			})
			return
		}
		a.fileDiffContent(t.diff, t.simpleDiff, t.imageDiff, t.diffNote, t.diffLoading, t.imageViewMode, t.imageFitActual)
		a.noteInputBar(t)
	})
}

// noteInputBar 是 diff 下方那条覆盖式输入条：不占布局，⌘↩ 保存，Esc 取消。
func (a *app) noteInputBar(t *repoTab) {
	n := t.noteEdit
	if n == nil {
		return
	}

	save := func() {
		text := strings.TrimSpace(n.Text)
		if text != "" && n.noteKey() == t.currentFileRowKey() {
			t.diffNotes = append(t.diffNotes, diffNote{Path: n.Path, Side: n.Side, Line: n.Line, Text: text, Section: n.Section})
		}
		t.noteEdit = nil
	}
	cancel := func() { t.noteEdit = nil }
	var input ui.Element
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	bar := ui.Row().Key("diff-note-bar").Style(style.Attach(style.AnchorBottomLeft, style.AnchorBottomLeft), style.Width(style.Fill), style.Padding(6, 10), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.
		Surface), style.BorderColor(style.Palette.
		Border), style.BorderWidth(1, 0, 0, 0)).Style(a.enterIn("diff-note-bar")).
		OnShortcut(commandModifier(), ui.KeyEnter, save).OnShortcut(0, ui.KeyEscape, cancel)
	bar.Children(func() {
		ui.Textf("L%d", n.Line).Style(style.Font(currentMonoFont()), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep n.Text in a *ui.Signal and pass it
		input = ui.TextInput(draftSignal(&n.Text)).Placeholder(tr("写一条笔记")).Key("diff-note-input").Label(tr("笔记")).Style(style.Grow(1), style.MinWidth(80)).AutoFocus()
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		ui.PrimaryButton(tr("保存")).Key("diff-note-save").Style(style.NoShrink(true)).OnClick(save)
		input.OnShortcut(0, ui.KeyEnter, save)
		kbdHint("diff-note-save-key", "⌘↩")
		ui.Button(tr("取消")).Key("diff-note-cancel").Style(style.NoShrink(true)).OnClick(func() {
			cancel()
		})
	})
}

func (a *app) commitSummaryCard(t *repoTab) {
	c := ui.Current()
	if t.inspecting == zeroHash || t.comparison != nil || t.worktree {
		return
	}
	idx := t.indexOf(t.inspecting)
	if idx < 0 {
		return
	}
	item := &t.commits[idx]
	theme := c.Theme()
	ui.Column().Key(fmt.Sprintf("commit-summary-%d", t.id)).Style(style.Padding(2, 8, 6, 8), style.Gap(4), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(item.author).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			ui.Text("·").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			ui.Text(item.whenText()).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			ui.Text("·").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			ui.Text(shortHash(item.hash)).Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			copyIconButton("copy-commit-hash", "复制哈希", hashHex(item.hash))
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			btn := ui.ButtonBase().Key("commit-details").Label(func() string {
				a.live()
				if t.detailsOpen {
					return tr("收起信息")
				}
				return tr("完整信息")
			}).Style(style.Padding(1, 6), style.Radius(theme.Radius), style.Cursor(style.CursorPointer), style.NoShrink(true)).Style(colorMotion())
			if t.detailsOpen {
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				btn.Style(style.Background(style.Palette.Accent.Alpha(0.16))).Style(style.TextColor(style.Palette.Accent)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.4)))
			} else {
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				btn.Style(style.Background(style.Palette.Surface)).Style(style.TextColor(style.Palette.TextMuted)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
			}
			btn.Children(func() {
				ui.Text(func() string {
					a.live()
					if t.detailsOpen {
						return tr("收起信息")
					}
					return tr("完整信息")
				}).Style(style.FontSize(12), style.SingleLine(true))
			})
			btn.OnClick(func() {
				a.toggleDetails(t)
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if tasks := a.boardTasksForCommit(t.path, hashHex(item.hash)); len(tasks) > 0 {
				limit := min(len(tasks), 2)
				for _, bt := range tasks[:limit] {
					taskCopy := bt
					stCol := boardStatusColor(taskCopy.Status)
					tBtn := ui.ButtonBase().Key("commit-board-task-"+taskCopy.ID).
						Label(taskCopy.ID).Tooltip(taskCopy.ID+" · "+taskCopy.Title).
						Style(style.Padding(1, 6), style.Gap(4), style.Radius(9), style.Align(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).Style(colorMotion())
					bg := stCol.Alpha(0.12)
					border := stCol.Alpha(0.38)
					// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					tBtn.Style(style.Pressed(style.Background(stCol.Alpha(0.22))), style.Hover(style.Background(stCol.Alpha(0.18)), style.BorderColor(stCol.Alpha(0.6))))
					tBtn.Style(style.Background(bg)).Style(style.BorderWidth(1), style.BorderColor(border))
					tBtn.Children(func() {
						// TODO(mygo 1.0): .TextColor(stCol) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(iconKanban).Style(style.Width(11), style.Height(11), style.TextColor(stCol), style.NoShrink(true))
						// TODO(mygo 1.0): .TextColor(stCol) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(taskCopy.ID).Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontWeight(600), style.TextColor(stCol), style.SingleLine(true))
					})
					tBtn.OnClick(func() {
						a.openBoard()
						a.selectBoardTask(taskCopy.ID)
					})
				}
			}
		})
		a.commitDetailsInline(t)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !t.detailsShown && t.details != nil && t.details.hash == hashHex(item.hash) {
			if body := t.details.body(); body != "" {
				ui.ScrollView().Key(fmt.Sprintf("commit-body-%d", t.id)).Style(style.MaxHeight(68), style.Padding(4, 6), style.Radius(theme.Radius), style.Background(style.Palette.Surface)).Children(func() {
					ui.Text(body).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
			}
		}
	})
}

func (a *app) mergeParentBar(t *repoTab) {
	c := ui.Current()
	if t.inspecting == zeroHash || t.comparison != nil || t.worktree {
		return
	}
	idx := t.indexOf(t.inspecting)
	if idx < 0 || len(t.commits[idx].parents) <= 1 {
		return
	}
	item := &t.commits[idx]
	theme := c.Theme()
	selected := t.inspectParent
	if selected < 0 || selected >= len(item.parents) {
		selected = 0
	}
	trackBg := style.RGBA(15, 23, 42, 0.045)
	pillActiveBg := paletteForTheme(theme).pillActiveBg
	if theme.Dark {
		trackBg = style.RGBA(255, 255, 255, 0.05)
	}
	ui.Row().Key(fmt.Sprintf("merge-parent-bar-%d", t.id)).Style(style.Width(style.Fill), style.Padding(2, 8, 6, 8), style.Gap(6), style.Align(style.Center), style.Wrap(true), style.NoShrink(true)).Children(func() {
		ui.Text(tr("对比")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		// TODO(mygo 1.0): ui.SegmentedBase takes a signal in 1.0, not a pointer: keep selected in a *ui.Signal and pass it
		parent := ui.NewSignal(selected)
		seg := ui.SegmentedBase(parent)
		seg.Group.Key(fmt.Sprintf("merge-parent-seg-%d-%x", t.id, item.hash))
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Wrap is an attribute now: put s.Wrap(true) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxWidthPercent is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		seg.Group.Style(style.MaxWidth(style.Percent(100))).Style(style.Wrap(true)).Style(style.Align(style.Center)).Style(style.Padding(2)).Style(style.Gap(2)).Style(style.Radius(8)).
			Style(style.Background(trackBg)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55))).Label(tr("对比父提交"))
		seg.Group.Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for pi, parent := range item.parents {
				active := pi == selected
				label := t.refLabel(parent)
				// TODO(mygo 1.0): .Segment() takes no index in 1.0: the first call makes segment 0, the next segment 1, so call it in their order (it was pi)
				// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
				// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				s := seg.Segment().Label(label).Tooltip(mergeParentTooltip(t, parent)).
					Style(style.Height(20)).Style(style.Padding(0, 8)).Style(style.Radius(6)).Style(style.Align(style.Center), style.Justify(style.Center)).Style(style.MaxWidth(150)).
					Style(style.Cursor(style.CursorPointer)).Style(colorMotion())
				if !active {
					s.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.7))))
				}
				s.Children(func() {
					if active {
						// TODO(mygo 1.0): .Border(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Transition(ui.ElementTransition{Animation: &uiSpring, Match: mergeParentPillMatch{tabID: t.id}}) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Transition(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						pill := ui.Box().Key(fmt.Sprintf("merge-parent-pill-%d", t.id)).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Radius(6), style.Background(pillActiveBg), style.BorderWidth(1), style.BorderColor(style.Palette.
							Border.Alpha(0.55)), style.ZIndex(0), ui.Animate(&ui.Transition{Animation: uiSpring, Position: true, Size: true, Colors: true, Shadow: true, Match: mergeParentPillMatch{tabID: t.id}})).IgnoreInput(true)

						if theme.Dark {
							// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
							pill.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.08), Inset: true}))
						} else {
							// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
							pill.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: style.RGBA(15, 23, 42, 0.08)}))
						}
					}
					fg := style.Palette.TextMuted
					weight := 500
					if active {
						fg = style.Palette.Text
						weight = 600
					}
					ui.Text(label).Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontFeatures("tnum"), style.FontWeight(style.Weight(weight)), style.TextColor(fg), style.SingleLine(true), style.ZIndex(1))
				})
			}
		})
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		seg.Group.OnChange(func() {
			a.switchInspectParent(t, item, parent.Peek())
		})
		ui.Text("→").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		ui.Text(shortHash(item.hash)).Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
	})
}

func mergeParentTooltip(t *repoTab, parent [20]byte) string {
	label := t.refLabel(parent)
	short := shortHash(parent)
	target := short
	if label != short {
		target = label + " (" + short + ")"
	}
	tip := fmt.Sprintf(tr("对比 %s"), target)
	if pIdx := t.indexOf(parent); pIdx >= 0 && t.commits[pIdx].subject != "" {
		tip += " · " + t.commits[pIdx].subject
	}
	return tip
}

func (a *app) fileListHeader(t *repoTab) {
	if t.reviewRev == nil {
		t.reviewRev = ui.NewSignal(uint64(0))
	}
	ui.Row().Style(style.Width(style.Fill), style.Padding(6, 8, 4, 8), style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		a.fileListTitle(t)
		// 已读计数只在真读过东西时出现，且整屏只有这一处。
		ui.DynamicOn(func() uint64 {
			if t.reviewRev == nil {
				return 0
			}
			return t.reviewRev.Get()
		}, func(uint64) {
			if viewed, total := t.reviewedCount(); viewed > 0 {
				pct := float32(viewed) * 100 / float32(max(total, 1))
				barCol := style.Palette.Accent
				if viewed >= total {
					barCol = style.Palette.Success
				}
				ui.Row().Key("file-review-progress").Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					// TODO(mygo 1.0): .Background(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(36), style.Height(3), style.Radius(1.5), style.Background(style.Palette.Border.Alpha(0.55)), style.Overflow(style.Clip)).Children(func() {
						// TODO(mygo 1.0): .WidthPercent(pct) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Key("file-review-progress-fill").Style(style.Height(3), style.Width(style.Percent(pct)), style.Radius(1.5), style.Background(barCol), ui.Animate(&ui.Transition{Animation: uiSpring, Width: true, Colors: true}))
					})
					ui.Textf(tr("%d/%d 已读"), viewed, total).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				})
			}
		})
		if t.comparison != nil && !a.isReviewMode(t) {
			paneIconButton("compare-close", tr("返回"), iconBack).OnClick(func() {
				a.endComparison(t)
			})
		}
		a.fileViewToggle()
		if a.fileView == 1 {
			paneIconButton("tree-expand-all", tr("全部展开"), iconExpandAll).OnClick(func() {
				t.expandAllTree()
			})
			paneIconButton("tree-collapse-all", tr("全部收起"), iconCollapseAll).OnClick(func() {
				t.collapseAllTree()
			})
		}
		// 只剩一侧时列表不分组，这一侧的批量操作就落在列表行尾，不跟着分组标题一起消失。
		a.bulkStageButton(t, t.soloFileSide())
		// 导出管的是这批文件，所以放在文件列表行尾，不占 diff 头部。
		paneIconButton("copy-diff-notes", tr("复制审阅笔记"), iconCopy).Disabled(len(t.diffNotes) == 0).OnClick(func() {
			a.copyDiffNotes(t)
		})
		if !a.hasInspectDiff(t) && !a.isReviewMode(t) {
			closeIconButton("close-inspector-pane", tr("关闭详情")).Style(style.NoShrink(true)).OnClick(func() {
				a.closeBottomPane(t)
			})
		}
	})
}

func (a *app) fileFilterBar(t *repoTab) {
	if len(t.compareFiles) == 0 && !t.compareLoading {
		return
	}
	if t.fileFilterText == nil {
		t.fileFilterText = ui.NewSignal(t.fileFilter)
	}
	if t.fileUnreadOnlySig == nil {
		t.fileUnreadOnlySig = ui.NewSignal(t.fileUnreadOnly)
	}
	filter := t.fileFilterText
	unreadSig := t.fileUnreadOnlySig
	ui.Row().Key(fmt.Sprintf("file-filter-bar-%d", t.id)).
		Style(style.Width(style.Fill), style.Padding(2, 8, 6, 8), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).
		Children(func() {
			ui.Row().Key(fmt.Sprintf("filter-files-box-%d", t.id)).
				Style(style.Grow(1), style.MinWidth(60), style.Height(28), style.Padding(0, 8), style.Gap(6),
					style.Align(style.Center), style.Radius(14), style.Background(style.Palette.Background),
					style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.75)),
					style.Hover(style.BorderColor(style.Palette.TextMuted)),
					style.FocusWithin(focusRingAttr()),
					colorMotion(),
				).Children(func() {
				ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				input := ui.TextInputBase(filter).Placeholder(tr("过滤文件"))
				input.OnChange(func() { t.setFileFilter(filter.Peek()) })
				input.Key(fmt.Sprintf("filter-files-input-%d", t.id)).Label(tr("过滤文件")).Ref(&t.fileFilterInput).
					Style(style.FontSize(12.5), style.Grow(1), style.MinWidth(0)).FocusRing(false)
				ui.Show(func() bool { return filter.Get() != "" || unreadSig.Get() }, func() {
					ui.Text(func() string {
						_ = filter.Get()
						_ = unreadSig.Get()
						if t.fileListRevision != nil {
							_ = t.fileListRevision.Get()
						}
						return fmt.Sprintf("%d/%d", len(t.filteredFileIndices()), len(t.compareFiles))
					}).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.Show(func() bool { return filter.Get() != "" }, func() {
						closeIconButton(fmt.Sprintf("clear-file-filter-%d", t.id), tr("清除过滤")).OnClick(func() {
							t.setFileFilter("")
							input.Focus()
						})
					})
				})
			})
			unreadBtn := ui.ButtonBase().Key(fmt.Sprintf("filter-unread-toggle-%d", t.id)).
				Label(tr("仅未读")).Tooltip(tr("筛选未读文件")).
				Style(style.Height(28), style.Padding(0, 8), style.Radius(14), style.NoShrink(true),
					style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
					style.Background(style.Palette.Surface), style.TextColor(style.Palette.TextMuted),
					style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.75)),
					style.When(unreadSig.Get,
						style.Background(style.Palette.Accent.Alpha(0.16)),
						style.TextColor(style.Palette.Accent),
						style.BorderColor(style.Palette.Accent.Alpha(0.45)),
					),
					colorMotion(),
				).OnClick(func() {
				a.toggleFileUnreadFilter(t)
			})
			unreadBtn.Children(func() {
				ui.Text(tr("仅未读")).Style(style.FontSize(12), style.SingleLine(true))
			})
		})
}

func (a *app) fileDiffHeader(t *repoTab) {
	maxLabel := tr("放大阅读")
	maxIcon := iconMaximize
	if t.diffMaximized {
		maxLabel = tr("还原布局")
		maxIcon = iconMinimize
	}
	// TODO(mygo 1.0): .Background(style.Palette.Surface.Alpha(0.35)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .BorderColor(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Padding(6, 12), style.Gap(8), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.
		Surface.Alpha(0.35)), style.BorderColor(style.Palette.
		Border.Alpha(0.55)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t.comparison != nil {
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep t.comparison.threeDot in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			ui.Checkbox(draftSignal(&t.comparison.threeDot), tr("从分叉点起")).Key("compare-three-live").OnChange(func() {
				a.loadComparisonDiff(t)
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t.fileSel >= 0 && t.fileSel < len(t.compareFiles) {
			f := t.compareFiles[t.fileSel]
			dir := filepath.Dir(f.path)
			base := filepath.Base(f.path)
			if f.oldPath != "" && f.oldPath != f.path {
				base = displayPath(f.oldPath) + " → " + displayPath(f.path)
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
				fileStatusMark(f)
				// 列表藏起来时（放大阅读）这里补一句这是哪一侧，不然两行看着一样。
				if f.side != sideNone && t.diffMaximized {
					ui.Text(fileSideTitle(f.side)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				}
				ui.Text(base).Style(style.FontWeight(600), style.FontSize(12), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(f.fullPath())
				if dir != "" && dir != "." {
					ui.Text(dir).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(2), style.MinWidth(0)).Tooltip(dir)
				}
			})
		} else if t.worktree {
			ui.Text(tr("选择文件")).Style(style.FontWeight(600), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
		}
		ui.Box().Style(style.Grow(1))
		if t.imageDiff != nil {
			a.imageDiffControls(t.id, t.imageDiff, &t.imageViewMode, &t.imageFitActual)
		} else {
			if t.diff != nil {
				if t.diffMaximized {
					diffStatsSummary(t.diff)
				}
				diffHunkNavControls(t.diff)
				diffExpandToggle(t.diff)
			}
			a.diffLayoutToggle()
			a.diffConnectorsToggle(a.diffLayout)
			a.diffIgnoreWhitespaceToggle(t)
			a.diffWrapToggle()
			if t.diff != nil || t.simpleDiff != nil {
				findTip := "在 Diff 中查找 (⌘F)"
				if runtime.GOOS != "darwin" {
					findTip = "在 Diff 中查找 (Ctrl+F)"
				}
				paneIconButton("find-in-diff", tr("在 Diff 中查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
					a.openDiffFind(t)
				})
			}
		}
		paneIconButton("toggle-diff-max", maxLabel, maxIcon).OnClick(func() {
			t.diffMaximized = !t.diffMaximized
		})
		closeIconButton("close-bottom-pane", tr("关闭详情")).Style(style.NoShrink(true)).OnClick(func() {
			a.exitInspectDiff(t)
		})
	})
}

func (a *app) currentDiffLayout() editor.DiffLayout {
	if a.diffLayout == 1 {
		return editor.DiffUnified
	}
	return editor.DiffSplit
}

// prepareDiffState 给每个 diff 装上显示选项和按键，两条渲染路径共用。
func (a *app) prepareDiffState(d *editor.DiffState) {
	d.Wrap = a.diffWrap
	d.Layout = a.currentDiffLayout()
	d.Connectors = a.diffConnectors
	d.Font.Family = a.effectiveMonoFont()
	if d.RenderFindBar == nil {
		d.RenderFindBar = renderFindBar
	}
	d.Bindings = append([]editor.Binding{
		{Key: ui.KeyEscape, Command: editor.NoCommand},
		{Key: ui.KeyJ, Command: editor.NextHunk},
		{Key: ui.KeyK, Command: editor.PreviousHunk},
	}, editor.DefaultBindings()...)
	// 行级笔记只装在底栏详情面板的 diff 上：文件标签页共用这个渲染函数，
	// 但输入条画在详情面板里，标签页没有它的位置。
	if t := a.activeTab(); t != nil && t.diff == d {
		a.prepareDiffNotes(t, d)
	}
}

// noteAnnotationHeight 是每条笔记在行下占的高度。
const noteAnnotationHeight float32 = 22

// prepareDiffNotes 把笔记接到 mygo 的行选择、行号加号和行下注释上。
func (a *app) prepareDiffNotes(t *repoTab, d *editor.DiffState) {
	notes := t.notesFor(t.currentFileRowKey())
	d.LineSelection = true
	d.OnGutterButton = func(r editor.DiffLineRange) {
		a.openNoteEditor(t, r)
	}
	d.Annotations = make([]editor.DiffAnnotation, 0, len(notes))
	for i, n := range notes {
		d.Annotations = append(d.Annotations, editor.DiffAnnotation{
			Side:   noteSide(n.Side),
			Line:   n.Line - 1, // 笔记里的行号从 1 起，diff 的从 0 起。
			Height: noteAnnotationHeight,
			Key:    i,
		})
	}
	d.RenderAnnotation = func(ann editor.DiffAnnotation) {
		i, ok := ann.Key.(int)
		if !ok || i < 0 || i >= len(notes) {
			return
		}
		renderDiffNote(notes[i])
	}
}

// renderDiffNote 在行下画出笔记正文。
func renderDiffNote(n diffNote) {
	ui.Row().Style(style.Width(style.Fill), style.Padding(0, 8), style.Align(style.Center)).Children(func() {
		ui.Text(n.Text).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(n.Text)
	})
}

// openNoteEditor 在点中的那一行下打开输入条。
func (a *app) openNoteEditor(t *repoTab, r editor.DiffLineRange) {
	path := t.currentFilePath()
	if path == "" {
		return
	}
	t.noteEdit = &diffNote{Path: path, Side: noteSideText(r.Side), Line: r.Start + 1, Section: t.compareFiles[t.fileSel].side}
}

// noteSide 把笔记里的边翻回 mygo 的边。
func noteSide(side string) editor.DiffSide {
	if side == "old" {
		return editor.DiffOld
	}
	return editor.DiffNew
}

// noteSideText 把 mygo 的边写成笔记里的 "old" / "new"。
func noteSideText(s editor.DiffSide) string {
	if s == editor.DiffOld {
		return "old"
	}
	return "new"
}

func (a *app) openDiffFind(t *repoTab) {
	if t == nil {
		return
	}
	if a.isReviewMode(t) {
		a.handleReviewFind(t)
		return
	}
	if t.diff != nil {
		t.diff.Run(editor.Find)
	} else if t.simpleDiff != nil {
		t.simpleDiff.new.Run(editor.Find)
	}
}

func (a *app) diffLayoutToggle() {
	c := ui.Current()
	theme := c.Theme()
	trackBg := style.RGBA(15, 23, 42, 0.045)
	pillActiveBg := paletteForTheme(theme).pillActiveBg
	if theme.Dark {
		trackBg = style.RGBA(255, 255, 255, 0.05)
	}
	// TODO(mygo 1.0): ui.SegmentedBase takes a signal in 1.0, not a pointer: keep a.diffLayout in a *ui.Signal and pass it
	seg := ui.SegmentedBase(draftSignal(&a.diffLayout))
	seg.Group.Key("diff-layout-toggle")
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	seg.Group.Style(style.Height(24)).Style(style.NoShrink(true)).Style(style.Align(style.Stretch)).Style(style.Padding(2)).Style(style.Gap(2)).Style(style.Radius(8)).
		Style(style.Background(trackBg)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55))).Label(tr("差异排版"))
	seg.Group.Children(func() {
		icons := [2]*ui.SVG{iconColumns2, iconRows2}
		names := [2]string{"并排", "内联"}
		tips := [2]string{"左右分栏 (Split)", "内联展示 (Unified)"}
		for i := 0; i < 2; i++ {
			active := i == a.diffLayout
			// TODO(mygo 1.0): .Segment() takes no index in 1.0: the first call makes segment 0, the next segment 1, so call it in their order (it was i)
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			s := seg.Segment().Label(tr(names[i])).Tooltip(tr(tips[i])).
				Style(style.Padding(0, 6)).Style(style.Radius(6)).Style(style.Align(style.Center), style.Justify(style.Center)).Style(style.Cursor(style.CursorPointer)).Style(colorMotion())
			if !active {
				s.Style(style.Background(style.Palette.SurfaceHover.Alpha(0.7)))
			}
			s.Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if active {
					// TODO(mygo 1.0): .Border(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					pill := ui.Box().Key("diff-layout-active-pill").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Radius(6), style.Background(pillActiveBg), style.BorderWidth(1), style.BorderColor(style.Palette.
						Border.Alpha(0.55)), style.ZIndex(0), ui.Animate(&ui.Transition{Animation: uiSpring, Position: true, Size: true, Colors: true, Shadow: true, Match: diffLayoutPillMatch{}})).IgnoreInput(true)

					if theme.Dark {
						// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
						pill.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.08), Inset: true}))
					} else {
						// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
						pill.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: style.RGBA(15, 23, 42, 0.08)}))
					}
				}
				icColor := style.Palette.TextMuted
				if active {
					icColor = style.Palette.Text
				}
				ui.Icon(icons[i]).Style(style.Width(14), style.Height(14), style.TextColor(icColor), style.ZIndex(1))
			})
		}
	})
	seg.Group.OnChange(func() {
		a.queueSession()
	})
}

func (a *app) diffIgnoreWhitespaceToggle(t *repoTab) {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if t != nil && isDockerRepoPath(t.path) && !a.gitReady() {
		// 这一项用的是本机 Git；容器仓库可以照常看差异，只是这个算法暂时不可用。
		ui.ButtonBase().Key("diff-ignore-whitespace").Style(style.Height(24), style.Padding(0, 9), style.Radius(12), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Label(tr("忽略空白")).
			Tooltip(tr("忽略空白差异需要本机 Git")).
			Disabled(true).Children(func() {
			ui.Text(tr("忽略空白")).Style(style.FontSize(12), style.SingleLine(true))
		})
		return
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	btn := ui.ButtonBase().Key("diff-ignore-whitespace").Style(style.Height(24), style.Padding(0, 9), style.Radius(12), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Label(tr("忽略空白")).Tooltip(tr("忽略空白字符改动")).Style(colorMotion())
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	btn.Style(style.Background(style.Palette.Surface), style.TextColor(style.Palette.TextMuted), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.8)), style.When(func() bool { a.live(); return a.diffIgnoreWhitespace }, style.Background(style.Palette.Accent.Alpha(0.16)), style.TextColor(style.Palette.Accent), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.4))), style.When(func() bool { a.live(); return !(a.diffIgnoreWhitespace) }, style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text), style.BorderWidth(1), style.BorderColor(style.Palette.Border))), style.When(func() bool { a.live(); return !(a.diffIgnoreWhitespace) }, style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text), style.BorderWidth(1), style.BorderColor(style.Palette.Border))))
	btn.Children(func() {
		ui.Text(tr("忽略空白")).Style(style.FontSize(12), style.SingleLine(true))
	})
	// TODO(mygo 1.0): this handler changes a.diffIgnoreWhitespace, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	btn.OnClick(func() {
		a.diffIgnoreWhitespace = !a.diffIgnoreWhitespace
		a.queueSession()
		if a.isReviewMode(t) {
			a.checkpointReview(t)
			a.loadReviewTarget(t)
			return
		}
		if t != nil && t.fileSel >= 0 && t.fileSel < len(t.compareFiles) {
			a.loadFileDiff(t, t.fileSel)
		}
	})
}

func (a *app) diffWrapToggle() {
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	btn := ui.ButtonBase().Key("diff-wrap-toggle").Style(style.Height(24), style.Padding(0, 9), style.Radius(12), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Label(tr("折行")).Tooltip(tr("折行显示长行")).Style(colorMotion())
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	btn.Style(style.Background(style.Palette.Surface), style.TextColor(style.Palette.TextMuted), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.8)), style.When(func() bool { a.live(); return a.diffWrap }, style.Background(style.Palette.Accent.Alpha(0.16)), style.TextColor(style.Palette.Accent), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.4))), style.When(func() bool { a.live(); return !(a.diffWrap) }, style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text), style.BorderWidth(1), style.BorderColor(style.Palette.Border))), style.When(func() bool { a.live(); return !(a.diffWrap) }, style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text), style.BorderWidth(1), style.BorderColor(style.Palette.Border))))
	btn.Children(func() {
		ui.Text(tr("折行")).Style(style.FontSize(12), style.SingleLine(true))
	})
	// TODO(mygo 1.0): this handler changes a.diffWrap, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	btn.OnClick(func() {
		a.diffWrap = !a.diffWrap
		a.queueSession()
	})
}

func (a *app) diffConnectorsToggle(effectiveLayout int) {
	if effectiveLayout == 1 {
		btn := ui.ButtonBase().Key("diff-connectors-toggle").
			Style(style.Height(24), style.Padding(0, 9), style.Radius(12), style.NoShrink(true),
				style.Align(style.Center), style.Justify(style.Center),
				style.Background(style.Palette.Surface.Alpha(0.5)), style.TextColor(style.Palette.TextMuted.Alpha(0.5)),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.5))).
			Label(tr("连接带")).Tooltip(tr("连接带仅在并排视图可用")).Disabled(true)
		btn.Children(func() {
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				ui.Icon(iconSpline).Style(style.Width(13), style.Height(13))
				ui.Text(tr("连接带")).Style(style.FontSize(12), style.SingleLine(true))
			})
		})
		return
	}
	btn := ui.ButtonBase().Key("diff-connectors-toggle").
		Style(style.Height(24), style.Padding(0, 9), style.Radius(12), style.Cursor(style.CursorPointer), style.NoShrink(true),
			style.Align(style.Center), style.Justify(style.Center)).
		Label(tr("连接带")).Tooltip(tr("在左右分栏中显示连接带")).Style(colorMotion())
	btn.Style(style.Background(style.Palette.Surface), style.TextColor(style.Palette.TextMuted),
		style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.8)),
		style.When(func() bool { a.live(); return a.diffConnectors },
			style.Background(style.Palette.Accent.Alpha(0.16)), style.TextColor(style.Palette.Accent),
			style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.4))),
		style.When(func() bool { a.live(); return !a.diffConnectors },
			style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border))),
		style.When(func() bool { a.live(); return !a.diffConnectors },
			style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border))))
	btn.Children(func() {
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.Icon(iconSpline).Style(style.Width(13), style.Height(13))
			ui.Text(tr("连接带")).Style(style.FontSize(12), style.SingleLine(true))
		})
	})
	btn.OnClick(func() {
		a.diffConnectors = !a.diffConnectors
		a.queueSession()
	})
}

func diffStatsSummary(d *editor.DiffState) {
	if d == nil {
		return
	}
	added, deleted := d.Stats()
	if added == 0 && deleted == 0 {
		return
	}
	ui.Row().Key("diff-stats-summary").Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		if added > 0 {
			ui.Text(func() string {
				a, _ := d.Stats()
				return fmt.Sprintf("+%d", a)
			}).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.Success), style.SingleLine(true))
		}
		if deleted > 0 {
			ui.Text(func() string {
				_, del := d.Stats()
				return fmt.Sprintf("-%d", del)
			}).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.Danger), style.SingleLine(true))
		}
	})
}

func diffHunkNavControls(d *editor.DiffState) {
	if d == nil {
		return
	}
	rev := ui.NewSignal(0)
	ui.Show(func() bool { return len(d.Hunks()) > 0 }, func() {
		ui.Row().Key("diff-hunk-nav").Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Text(func() string {
				_ = rev.Get()
				hunks := d.Hunks()
				if len(hunks) == 0 {
					return ""
				}
				cur, _ := d.CurrentHunk()
				if cur < 0 {
					return fmt.Sprintf("—/%d", len(hunks))
				}
				return fmt.Sprintf("%d/%d", cur+1, len(hunks))
			}).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.Padding(0, 4), style.SingleLine(true), style.NoShrink(true))

			paneIconButton("diff-hunk-prev", tr("上一个差异块"), iconChevronUp).
				Style(style.When(func() bool {
					_ = rev.Get()
					cur, _ := d.CurrentHunk()
					return len(d.Hunks()) == 0 || cur <= 0
				}, style.TextColor(style.Palette.TextMuted.Alpha(0.35)))).
				OnClick(func() {
					hunks := d.Hunks()
					if len(hunks) == 0 {
						return
					}
					cur, _ := d.CurrentHunk()
					if cur <= 0 {
						return
					}
					d.GoToHunk(cur - 1)
					d.Focus()
					rev.Set(rev.Get() + 1)
				})

			paneIconButton("diff-hunk-next", tr("下一个差异块"), iconChevronDown).
				Style(style.When(func() bool {
					_ = rev.Get()
					hunks := d.Hunks()
					cur, _ := d.CurrentHunk()
					return len(hunks) == 0 || cur >= len(hunks)-1
				}, style.TextColor(style.Palette.TextMuted.Alpha(0.35)))).
				OnClick(func() {
					hunks := d.Hunks()
					if len(hunks) == 0 {
						return
					}
					cur, _ := d.CurrentHunk()
					next := cur + 1
					if next >= len(hunks) {
						return
					}
					d.GoToHunk(next)
					d.Focus()
					rev.Set(rev.Get() + 1)
				})
		})
	})
}

func diffExpandToggle(d *editor.DiffState) {
	if d == nil {
		return
	}
	ui.Dynamic(func() {
		expanded := d.Expanded()
		label := tr("展开全部上下文")
		ic := iconUnfoldVertical
		if expanded {
			label = tr("折叠未修改上下文")
			ic = iconFoldVertical
		}
		btn := paneIconButton("diff-expand-toggle", label, ic)
		if expanded {
			btn.Style(style.Background(style.Palette.Accent.Alpha(0.14)), style.TextColor(style.Palette.Accent))
		}
		btn.OnClick(func() {
			if d.Expanded() {
				d.CollapseAll()
			} else {
				d.ExpandAll()
			}
		})
	})
}

func (a *app) formatCompareRef(t *repoTab, hash [20]byte, label string) string {
	if hash == zeroHash {
		if label != "" {
			return label
		}
		return "HEAD"
	}
	short := shortHash(hash)
	refName := label
	if refName == "" || refName == short || refName == hashHex(hash) {
		if t != nil && len(t.refs[hash]) > 0 {
			refName = t.refs[hash][0].name
		} else {
			refName = ""
		}
	}
	if refName != "" && refName != short && refName != hashHex(hash) {
		return fmt.Sprintf("%s (%s)", short, refName)
	}
	return short
}

func (a *app) comparisonBanner(tab *repoTab) {
	if tab == nil || tab.comparison == nil {
		return
	}

	cmp := tab.comparison
	fromText := a.formatCompareRef(tab, cmp.from, cmp.fromLabel)
	toText := a.formatCompareRef(tab, cmp.to, cmp.toLabel)

	// TODO(mygo 1.0): .Background(style.Palette.Accent.Alpha(0.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(style.Palette.Accent.Alpha(0.2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	ui.Row().Key("comparison-banner").Style(style.Width(style.Fill), style.Padding(6, 12), style.Gap(10), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.Accent.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.2))).Style(a.enterIn("comparison-banner")).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
			ui.Text(tr("对比模式")).Style(style.FontWeight(600), style.FontSize(12), style.TextColor(style.Palette.Accent), style.NoShrink(true))
			ui.Text("·").Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			ui.Text(fromText).Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			ui.Text("⇄").Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Accent), style.NoShrink(true))
			ui.Text(toText).Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if cmp.threeDot {
				ui.Text(tr("(三点)")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			}
		})

		ui.Box().Style(style.Grow(1))

		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Button(tr("退出对比")).Key("compare-banner-exit").Label(tr("退出对比")).Style(style.NoShrink(true)).OnClick(func() {
				a.endComparison(tab)
			})
			kbdHint("compare-banner-esc", "Esc")
		})
	})
}

func (a *app) fileListTitle(t *repoTab) {
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case t.worktree:
		ui.Text(tr("未提交改动")).Style(style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
	case t.comparison != nil:
		from, to := t.comparison.fromLabel, t.comparison.toLabel
		if from == "" {
			from = shortHash(t.comparison.from)
		}
		if to == "" {
			to = shortHash(t.comparison.to)
		}
		sep := "→"
		if t.comparison.threeDot {
			sep = "..."
		}
		ui.Text(from).Style(style.Font(currentMonoFont()), style.SingleLine(true), style.NoShrink(true))
		ui.Text(sep).Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		ui.Text(to).Style(style.Font(currentMonoFont()), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
	default:
		text := tr("提交")
		idx := t.indexOf(t.inspecting)
		row := t.rowIndex(t.inspecting)
		if idx >= 0 {
			text = t.commits[idx].subject
			if text == "" {
				text = tr("（无说明）")
			}
		}
		title := ui.Text(text).Style(style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(text)
		if row >= 0 {
			title.ContextMenu(func(m *ui.Menu) {
				a.commitRowMenu(m, t, row)
			})
		}
	}
}

func fileIconButton(key, name string, icon *ui.SVG) ui.Element {
	c := ui.Current()
	theme := c.Theme()
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	btn := ui.ButtonBase().Key(key).Label(tr(name)).Tooltip(tr(name)).Style(style.Padding(4), style.Radius(theme.Radius), style.Cursor(style.CursorPointer)).Style(colorMotion())
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	btn.Style(style.Hover(style.Background(style.Palette.Text.Alpha(0.08))), style.Pressed(style.Background(style.Palette.SurfacePressed)))
	btn.Children(func() {
		ui.Icon(icon)
	})
	return btn
}

// fileReviewButton 是文件行上的已读勾选按钮，排在悬停操作的最左侧：
// 已读是文件列表的事实，不归 diff 头部管。
func fileReviewButton(t *repoTab, f fileChange) {
	c := ui.Current()
	theme := c.Theme()
	reviewed := t.fileViewed(f.rowKey())
	tip := "标记为已读"
	if reviewed {
		tip = "标记为未读"
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	btn := ui.ButtonBase().Key("file-review-"+f.rowKey()).Label(tr(tip)).Tooltip(tr(tip)).Disabled(!reviewed && !t.fileStampKnown(f.rowKey())).
		Style(style.Padding(4), style.Radius(theme.Radius), style.Cursor(style.CursorPointer), style.NoShrink(true)).Style(colorMotion())
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	btn.Style(style.Hover(style.Background(style.Palette.Text.Alpha(0.08))), style.Pressed(style.Background(style.Palette.SurfacePressed)))
	color := style.Palette.TextMuted
	if reviewed {
		color = style.Palette.Accent
	}
	btn.Children(func() {
		ui.Icon(iconCheck).Style(style.Width(14), style.Height(14), style.TextColor(color))
	})
	btn.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress {
			t.suppressFileRowOpen = true
			t.rightInspectorClickFile = ""
		}
	})
	btn.OnClick(func() {
		t.suppressFileRowOpen = true
		t.rightInspectorClickFile = ""
		if !t.fileViewed(f.rowKey()) && (!t.fileStampKnown(f.rowKey()) || (t.reader.staleSelectionLocked && t.nav.mode == workspaceModeReview)) {
			return
		}
		t.toggleFileReviewed(f.rowKey())
	})
}
