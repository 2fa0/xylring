package app

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type workspaceModePillMatch struct{}
type sourceSubModePillMatch struct{}

// chromeWorkspaceModeSwitch 在顶部栏渲染「历史 | 源码」主视图切换药丸。
func (a *app) chromeWorkspaceModeSwitch(tab *repoTab) {
	if tab == nil || tab.unavailable {
		return
	}
	c := ui.Current()
	th := c.Theme()
	mode := 0
	if tab.sourceMode {
		mode = 1
	}
	trackBg := s.RGBA(15, 23, 42, 0.045)
	pillActiveBg := s.Hex("#FFFFFF")
	if th.Dark {
		trackBg = s.RGBA(255, 255, 255, 0.05)
		pillActiveBg = s.Hex("#232630")
	}
	modeSig := draftSignal(&mode)
	seg := ui.SegmentedBase(modeSig)
	seg.Group.Key("workspace-mode-switch")
	seg.Group.Style(
		s.Height(28), s.NoShrink(true), s.Align(s.Stretch), s.Padding(2), s.Gap(2), s.Radius(14),
		s.Background(trackBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)),
	).Label(tr("视图切换"))
	seg.Group.Children(func() {
		labels := [2]string{"历史", "源码"}
		for i, name := range labels {
			active := i == mode
			lblText := tr(name)
			segItem := seg.Segment().Label(lblText).Style(
				s.Padding(0, 10), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), colorMotion(),
			)
			if !active {
				segItem.Style(s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(0.7))))
			}
			segItem.Children(func() {
				if active {
					pill := ui.Box().Key("workspace-mode-active-pill").Style(
						s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Radius(12),
						s.Background(pillActiveBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)),
						s.ZIndex(0),
						ui.Animate(&ui.Transition{Animation: uiSpring, Position: true, Size: true, Colors: true, Shadow: true, Match: workspaceModePillMatch{}}),
					).IgnoreInput(true)
					if th.Dark {
						pill.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.08), Inset: true}))
					} else {
						pill.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(15, 23, 42, 0.10)}))
					}
				}
				fg := s.Palette.TextMuted
				weight := s.Weight(500)
				if active {
					fg = s.Palette.Text
					weight = s.Weight(600)
				}
				ui.Text(lblText).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(fg), s.SingleLine(true), s.ZIndex(1))
			})
		}
	})
	seg.Group.OnChange(func() {
		if modeSig.Peek() == 1 {
			a.enterSourceMode(tab)
		} else {
			tab.contentTab = 0
			a.leaveSourceMode(tab)
		}
	})
}

// sourceRevSelector 在源码视图顶部栏选择当前浏览的版本锚点（工作区 / HEAD / 当前提交）。
func (a *app) sourceRevSelector(tab *repoTab) {
	if tab == nil || tab.unavailable {
		return
	}
	c := ui.Current()
	th := c.Theme()
	sv := tab.ensureSourceView()
	label := tr(sv.revLabel)
	if sv.rev != "" && sv.rev != "HEAD" {
		label = sv.revLabel
	}
	bg := s.RGBA(15, 23, 42, 0.035)
	if th.Dark {
		bg = s.RGBA(255, 255, 255, 0.04)
	}
	borderCol := s.Palette.Border.Alpha(0.55)
	fgCol := s.Palette.Text
	if sv.rev != "" {
		bg = s.Palette.Accent.Alpha(0.11)
		borderCol = s.Palette.Accent.Alpha(0.42)
		fgCol = s.Palette.Accent
	}
	btn := ui.ButtonBase().Key("source-rev-selector").
		Style(
			s.Height(28), s.Padding(0, 10), s.Gap(5), s.Radius(14),
			s.Align(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
			s.Background(bg), s.BorderWidth(1), s.BorderColor(borderCol),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
			colorMotion(),
		).Label(tr("版本")).Tooltip(tr("切换源码视图读取的版本快照"))
	btn.Children(func() {
		ui.Icon(iconGitCommit).Style(s.Width(13), s.Height(13), s.TextColor(fgCol), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(fgCol), s.SingleLine(true))
		ui.Icon(iconChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
	btn.Menu(func(m *ui.Menu) {
		m.Item(tr("工作区")).Checked(sv.rev == "").OnClick(func() {
			a.setSourceRev(tab, "", "工作区")
		})
		if tab.head != zeroHash {
			m.Item("HEAD").Checked(sv.rev == "HEAD").OnClick(func() {
				a.setSourceRev(tab, "HEAD", "HEAD")
			})
		}
		if tab.inspecting != zeroHash {
			inspHex := hashHex(tab.inspecting)
			inspShort := shortHash(tab.inspecting)
			m.Item(tr("当前提交 · ") + inspShort).Checked(sv.rev == inspHex).OnClick(func() {
				a.setSourceRev(tab, inspHex, inspShort)
			})
		}
		if sv.rev != "" && sv.rev != "HEAD" && (tab.inspecting == zeroHash || sv.rev != hashHex(tab.inspecting)) {
			m.Separator()
			m.Item(sv.revLabel).Checked(true).Disabled(true)
		}
	})
}

func (a *app) sourceScreen(tab *repoTab) {
	if tab == nil {
		return
	}
	if tab.unavailable {
		ui.Column().Key("source-repo-unavailable").Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(12)).Children(func() {
			ui.Text(tr("仓库不可用")).Style(s.FontWeight(600), s.TextColor(s.Palette.Danger))
			ui.Text(trMessage(tab.err)).Style(s.FontSize(13), s.Width(s.Fill), s.MaxWidth(560))
			ui.Button(tr("重新检查")).Key("source-repo-retry").Disabled(tab.loading).OnClick(func() {
				a.reload(tab)
			})
		})
		return
	}
	sv := tab.ensureSourceView()
	if !sv.filesLoaded && !sv.filesLoading && sv.filesErr == "" {
		a.loadSourceFiles(tab)
	}
	if sv.split < 180 {
		sv.split = defaultSourceTreeWidth
		sv.splitSig.Set(defaultSourceTreeWidth)
	}
	ui.Watch(sv.splitSig.Get, func(val, prev float32) {
		if val != prev {
			clamped := max(float32(180), min(val, 520))
			sv.split = clamped
			if clamped != val {
				sv.splitSig.Set(clamped)
			}
		}
	})

	ui.Split(sv.splitSig, func() {
		a.sourceTreePane(tab, sv)
	}, func() {
		ui.Dynamic(func() {
			_ = sv.detailSig.Get()
			a.sourceDetailPane(tab, sv)
		})
	}).Reset(defaultSourceTreeWidth).Key(fmt.Sprintf("source-split-%d", tab.id)).Style(s.Grow(1), s.MinHeight(0))
}

func (a *app) sourceTreePane(tab *repoTab, sv *sourceViewState) {
	ui.Column().Key(fmt.Sprintf("source-tree-pane-%d", tab.id)).Style(
		s.Grow(1), s.MinWidth(0), s.MinHeight(0),
		s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0),
	).Children(func() {
		// 顶部筛选与展开/折叠栏保持常驻，避免输入过滤词时重建 SearchField 打断焦点或中文输入法。
		ui.Row().Style(
			s.Padding(8, 10), s.Gap(4), s.Align(s.Center), s.NoShrink(true),
			s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			if sv.filterSig == nil {
				sv.filterSig = ui.NewSignal(sv.filter)
			}
			sf := ui.SearchField(sv.filterSig).Placeholder(tr("筛选文件…")).
				Key(fmt.Sprintf("source-tree-filter-%d", tab.id)).
				Style(s.Grow(1), s.MinWidth(0)).
				OnChange(func() {
					sv.setFilter(sv.filterSig.Peek())
				}).Ref(&sv.filterInput)
			if sv.focusFilter {
				sv.focusFilter = false
				sf.Focus()
			}
			paneIconButton(fmt.Sprintf("source-expand-all-%d", tab.id), tr("展开全部目录"), iconExpandAll).
				Disabled(func() bool {
					_ = sv.treeSig.Get()
					return len(sv.files) == 0
				}).OnClick(func() {
				sv.expandAll()
			})
			paneIconButton(fmt.Sprintf("source-collapse-all-%d", tab.id), tr("折叠全部目录"), iconCollapseAll).
				Disabled(func() bool {
					_ = sv.treeSig.Get()
					return len(sv.files) == 0
				}).OnClick(func() {
				sv.collapseAll()
			})
		})

		ui.Dynamic(func() {
			_ = sv.treeSig.Get()
			a.sourceTreeBody(tab, sv)
		})
	})
}

func (a *app) sourceTreeBody(tab *repoTab, sv *sourceViewState) {
	c := ui.Current()
	if sv.filesLoading && !sv.filesLoaded {
		busyBlock("source-tree-loading", tr("正在读取文件树…"), "").Style(s.Grow(1))
		return
	}
	if sv.filesErr != "" {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(16), s.Gap(10)).Children(func() {
			ui.Text(trMessage(sv.filesErr)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.TextAlign(s.Center))
			ui.Button(tr("重试")).Key("source-tree-retry").OnClick(func() {
				a.loadSourceFiles(tab)
			})
		})
		return
	}
	if len(sv.files) == 0 {
		emptyHint("source-tree-empty", emptyHintProps{
			Icon:  iconFolder,
			Title: tr("当前版本没有受跟踪的文件"),
		}).Style(s.Grow(1))
		return
	}

	tree := sv.prepareTree()
	if len(tree.roots) == 0 {
		noMatchingFiles(func() { sv.setFilter("") })
		return
	}
	if sv.treeScroll == nil {
		sv.treeScroll = ui.NewScrollState()
	}

	// 工作区模式下用轻量状态标记标出有未提交改动的文件。
	var dirtyMap map[string]fileChange
	if sv.rev == "" && len(tab.worktreeFiles) > 0 {
		dirtyMap = make(map[string]fileChange, len(tab.worktreeFiles))
		for _, wf := range tab.worktreeFiles {
			if _, exists := dirtyMap[wf.path]; !exists {
				dirtyMap[wf.path] = wf
			}
		}
	}

	selection := sv.outline.selected
	outline := ui.Tree(tree.roots, func(key string) string { return key }, tree.children, func(key string, item ui.TreeRow) {
		n := tree.nodes[key]
		isFile := !n.dir && n.file >= 0 && n.file < len(sv.treeFiles)
		row := ui.Row().Style(s.Gap(5), s.MinWidth(0), s.Grow(1), s.MinHeight(22), s.Padding(1, 4, 1, 0), s.Align(s.Center))
		if isFile {
			fp := sv.treeFiles[n.file].path
			item.Element().Tooltip(func() string { return filePathTip(fp, sv.treeScroll.Scrolling()) })
			item.Element().ContextMenu(func(m *ui.Menu) {
				a.sourceTreeFileMenu(m, tab, sv, fp)
			})
		} else {
			row.Tooltip(strings.TrimSuffix(key, "/"))
		}
		row.Children(func() {
			if n.dir {
				ui.Icon(iconFolder).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			} else if isFile && isImageFile(sv.treeFiles[n.file].path) {
				ui.Icon(iconImage).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			} else {
				ui.Icon(iconFileText).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
			ui.Text(n.name).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			if isFile && dirtyMap != nil {
				if wf, ok := dirtyMap[sv.treeFiles[n.file].path]; ok {
					fileStatusMark(wf)
				}
			}
		})
	}).Expanded(sv.outline.Open).Indent(c.Theme().Space(1.5)).
		RowLabel(func(key string) string {
			n := tree.nodes[key]
			if !n.dir && n.file >= 0 && n.file < len(sv.treeFiles) {
				return sv.treeFiles[n.file].path
			}
			return n.name
		}).Select(selection)

	sv.outline.view = outline
	sv.outline.tree = tree
	outline.Key(fmt.Sprintf("source-tree-%d", tab.id)).
		Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 6), s.Gap(1)).
		TrackScroll(sv.treeScroll).
		OnChange(func() {
			key := selection.Peek()
			n, ok := tree.nodes[key]
			if ok && !n.dir && n.file >= 0 && n.file < len(sv.treeFiles) {
				a.selectSourceFile(tab, sv.treeFiles[n.file].path, 0)
			}
		})
}

func (a *app) sourceTreeFileMenu(m *ui.Menu, t *repoTab, sv *sourceViewState, filePath string) {
	c := ui.Current()
	if !isBinaryImageFile(filePath) {
		m.Item(tr("查看行追溯")).OnClick(func() {
			a.selectSourceFileWithMode(t, filePath, sourceSubBlame)
		})
	}
	m.Item(tr("查看变更历史")).OnClick(func() {
		a.selectSourceFileWithMode(t, filePath, sourceSubHistory)
	})
	m.Separator()
	m.Item(tr("复制相对路径")).OnClick(func() {
		copyFilePath(t.path, filePath, 0)
	})
	m.Item(absolutePathMenuLabel(t.path)).OnClick(func() {
		copyFilePath(t.path, filePath, ui.Alt)
	})
	if isDockerRepoPath(t.path) {
		m.Separator()
		a.dockerTerminalMenu(m, t.path)
		return
	}
	m.Separator()
	fullPath := repoFilePath(t.path, filePath, true)
	m.Item(a.openEditorMenuLabelForContext(sv.rev == "")).OnClick(func() {
		if _, err := os.Stat(fullPath); err != nil {
			c.Toast(tr("工作区中不存在此文件"))
		} else if err := a.openInEditor(fullPath); err != nil {
			c.Toast(trMessage("打开失败: " + err.Error()))
		}
	})
	revealName := "在访达中显示"
	if runtime.GOOS != "darwin" {
		revealName = "在文件管理器中显示"
	}
	m.Item(tr(revealName)).OnClick(func() {
		if _, err := os.Stat(fullPath); err != nil {
			c.Toast(tr("工作区中不存在此文件"))
		} else if err := revealInFileManager(fullPath); err != nil {
			c.Toast(trMessage("定位失败: " + err.Error()))
		}
	})
}

func (a *app) sourceSubModeSwitch(tab *repoTab, sv *sourceViewState) {
	c := ui.Current()
	th := c.Theme()
	cur := int(sv.subMode)
	trackBg := s.RGBA(15, 23, 42, 0.045)
	pillActiveBg := s.Hex("#FFFFFF")
	if th.Dark {
		trackBg = s.RGBA(255, 255, 255, 0.05)
		pillActiveBg = s.Hex("#232630")
	}
	modeSig := draftSignal(&cur)
	seg := ui.SegmentedBase(modeSig)
	seg.Group.Key(fmt.Sprintf("source-submode-%d", tab.id))
	seg.Group.Style(
		s.Height(26), s.NoShrink(true), s.Align(s.Stretch), s.Padding(2), s.Gap(2), s.Radius(13),
		s.Background(trackBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)),
	).Label(tr("文件视图模式"))
	seg.Group.Children(func() {
		labels := [3]string{"源码", "行追溯", "变更历史"}
		for i, name := range labels {
			active := i == cur
			lblText := tr(name)
			segItem := seg.Segment().Label(lblText).Style(
				s.Padding(0, 9), s.Radius(11), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), colorMotion(),
			)
			if !active {
				segItem.Style(s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(0.7))))
			}
			segItem.Children(func() {
				if active {
					pill := ui.Box().Key("source-submode-active-pill").Style(
						s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Radius(11),
						s.Background(pillActiveBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)),
						s.ZIndex(0),
						ui.Animate(&ui.Transition{Animation: uiSpring, Position: true, Size: true, Colors: true, Shadow: true, Match: sourceSubModePillMatch{}}),
					).IgnoreInput(true)
					if th.Dark {
						pill.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.08), Inset: true}))
					} else {
						pill.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(15, 23, 42, 0.10)}))
					}
				}
				fg := s.Palette.TextMuted
				weight := s.Weight(500)
				if active {
					fg = s.Palette.Text
					weight = s.Weight(600)
				}
				ui.Text(lblText).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(fg), s.SingleLine(true), s.ZIndex(1))
			})
		}
	})
	seg.Group.OnChange(func() {
		a.setSourceSubMode(tab, sourceSubMode(modeSig.Peek()))
	})
}

func (a *app) sourceDetailPane(tab *repoTab, sv *sourceViewState) {
	if sv.selectedPath == "" {
		emptyHint("source-detail-empty", emptyHintProps{
			Icon:  iconFileText,
			Title: tr("从左侧选择文件以查看源码、行追溯或变更历史"),
		}).Style(s.Grow(1))
		return
	}
	c := ui.Current()
	theme := c.Theme()
	ui.Column().Key(fmt.Sprintf("source-detail-%d", tab.id)).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		// 右侧文件顶部工具栏
		ui.Row().Style(
			s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
			s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			pathBreadcrumb("source-detail-path", sv.selectedPath).Style(s.Grow(0), s.Shrink(1), s.MinWidth(0))
			iconButton("source-copy-path", tr("复制路径"), iconCopy).Tooltip(copyPathTip()).OnClick(func() {
				copyFilePath(tab.path, sv.selectedPath, ui.Current().Modifiers())
			})
			ui.Box().Style(s.Grow(1), s.MinWidth(8))
			a.sourceSubModeSwitch(tab, sv)

			switch sv.subMode {
			case sourceSubCode:
				if sv.codeImage != nil && sv.codeState.Buffer != nil {
					toggleLabel := "源码"
					toggleTip := "查看 SVG 源码"
					if sv.imageShowSource {
						toggleLabel = "预览"
						toggleTip = "预览 SVG 图像"
					}
					toggleBtn := ui.ButtonBase().Key("source-svg-toggle").Style(
						s.Height(24), s.Padding(0, 8), s.Radius(theme.Radius), s.Cursor(s.CursorPointer), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center), colorMotion(),
					).Label(tr(toggleLabel)).Tooltip(tr(toggleTip))
					if sv.imageShowSource {
						toggleBtn.Style(s.Background(s.Palette.Accent.Alpha(0.16)), s.TextColor(s.Palette.Accent), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.4)))
					} else {
						toggleBtn.Style(s.Background(s.Palette.Surface), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					}
					toggleBtn.Children(func() {
						ui.Text(tr(toggleLabel)).Style(s.FontSize(12), s.SingleLine(true))
					})
					toggleBtn.OnClick(func() {
						sv.imageShowSource = !sv.imageShowSource
						sv.bumpDetail()
					})
				}
				if sv.codeImage != nil && !sv.imageShowSource {
					fitLabel := "自适应"
					fitTip := "当前自适应窗口，点击切换至 1:1 实际尺寸"
					if sv.imageFitActual {
						fitLabel = "1:1 尺寸"
						fitTip = "当前 1:1 实际尺寸，点击切换至自适应缩放"
					}
					fitBtn := ui.ButtonBase().Key("source-img-fit").Style(
						s.Height(24), s.Padding(0, 8), s.Radius(theme.Radius), s.Cursor(s.CursorPointer), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center), colorMotion(),
					).Label(tr(fitLabel)).Tooltip(tr(fitTip))
					if sv.imageFitActual {
						fitBtn.Style(s.Background(s.Palette.Accent.Alpha(0.16)), s.TextColor(s.Palette.Accent), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.4)))
					} else {
						fitBtn.Style(s.Background(s.Palette.Surface), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					}
					fitBtn.Children(func() {
						ui.Text(tr(fitLabel)).Style(s.FontSize(12), s.SingleLine(true))
					})
					fitBtn.OnClick(func() {
						sv.imageFitActual = !sv.imageFitActual
						sv.bumpDetail()
					})
				} else if sv.codeState.Buffer != nil {
					findTip := "在文件中查找 (⌘F)"
					if runtime.GOOS != "darwin" {
						findTip = "在文件中查找 (Ctrl+F)"
					}
					paneIconButton("source-code-find", tr("在文件中查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
						a.handleSourceFind(tab)
					})
				}
			case sourceSubBlame:
				if p := sv.blame; p != nil {
					blameTogglePill(
						fmt.Sprintf("source-blame-ignore-ws-%d", tab.id),
						tr("忽略空白"),
						tr("忽略空白字符改动"),
						p.ignoreWhitespace,
						func() {
							p.ignoreWhitespace.Set(!p.ignoreWhitespace.Peek())
							a.reloadBlameState(tab, p, func() bool { return sv.blame != p })
						},
					)
					blameTogglePill(
						fmt.Sprintf("source-blame-follow-%d", tab.id),
						tr("追踪重命名"),
						tr("追踪文件重命名与跨文件移动"),
						p.followRenames,
						func() {
							p.followRenames.Set(!p.followRenames.Peek())
							a.reloadBlameState(tab, p, func() bool { return sv.blame != p })
						},
					)
					findTip := "在行追溯中查找 (⌘F)"
					if runtime.GOOS != "darwin" {
						findTip = "在行追溯中查找 (Ctrl+F)"
					}
					paneIconButton("source-blame-find", tr("查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
						a.toggleBlameFind(p)
					})
				}
			case sourceSubHistory:
				noSel := func() bool { return sv.histSelSig.Get() == "" || len(sv.histCommits) == 0 }
				ui.Button(tr("查看改动")).Key("source-hist-open-diff").Style(s.NoShrink(true)).Disabled(noSel).OnClick(func() {
					if cm, ok := sv.selectedHistoryCommit(); ok {
						a.openSourceHistoryCommitDiff(tab, cm)
					}
				})
				ui.Button(tr("在此版本看行追溯")).Key("source-hist-blame").Style(s.NoShrink(true)).Disabled(noSel).OnClick(func() {
					if cm, ok := sv.selectedHistoryCommit(); ok {
						a.jumpSourceHistoryToBlame(tab, cm)
					}
				})
				ui.Button(tr("在图谱中定位")).Key("source-hist-locate").Style(s.NoShrink(true)).Disabled(noSel).OnClick(func() {
					if cm, ok := sv.selectedHistoryCommit(); ok {
						a.locateSourceHistoryCommit(tab, cm)
					}
				})
			}
		})

		// 主内容区
		switch sv.subMode {
		case sourceSubCode:
			a.sourceCodeBody(tab, sv)
		case sourceSubBlame:
			a.sourceBlameBody(tab, sv)
		case sourceSubHistory:
			a.sourceHistoryBody(tab, sv)
		}
	})
}

func (a *app) sourceCodeBody(tab *repoTab, sv *sourceViewState) {
	if sv.codeLoading {
		busyBlock("source-code-loading", tr("正在读取文件…"), "").Style(s.Grow(1))
		return
	}
	if sv.codeImage != nil && !sv.imageShowSource {
		a.imageSingleView(sv.codeImage, sv.selectedPath, sv.imageFitActual)
		return
	}
	if sv.codeNote != "" && sv.codeState.Buffer == nil {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
			ui.Text(trMessage(sv.codeNote)).Style(s.TextColor(s.Palette.TextMuted))
		})
		return
	}
	if sv.codeState.Buffer == nil {
		return
	}
	sv.codeState.Font.Family = a.effectiveMonoFont()
	sv.codeState.Label = sv.selectedPath + " (" + tr(sv.revLabel) + ")"
	sv.codeState.RenderFindBar = renderFindBar
	sv.codeState.Bindings = []editor.Binding{{Key: ui.KeyEscape, Command: editor.NoCommand}}
	editor.View(&sv.codeState).Key(fmt.Sprintf("source-editor-%d-%d", tab.id, sv.codeGen)).
		Style(s.Grow(1), s.MinHeight(0))
}

func (a *app) sourceBlameBody(tab *repoTab, sv *sourceViewState) {
	if isBinaryImageFile(sv.selectedPath) {
		emptyHint("source-blame-binary-image", emptyHintProps{
			Icon:  iconImage,
			Title: tr("二进制图片不支持行追溯"),
		}).Style(s.Grow(1))
		return
	}
	p := sv.blame
	if p == nil {
		return
	}
	c := ui.Current()
	theme := c.Theme()
	keyID := fmt.Sprintf("src-%d", tab.id)
	panelW := func(winW float32) float32 {
		w := a.blamePanelWidth(tab, winW) - sv.splitSig.Get()
		if w < 320 {
			w = 320
		}
		return w
	}

	a.blameFindBar(p, keyID)
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return p.busy.Get() && len(p.lines.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				busyBlock("source-blame-loading", tr("正在读取行追溯…"), "")
			})
		})
		ui.Show(func() bool { return p.errText.Get() != "" }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(10)).Children(func() {
				ui.Text(func() string { return trMessage(p.errText.Get()) }).
					Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.MaxWidth(520))
				ui.Button(tr("重试")).Key("source-blame-retry").OnClick(func() {
					a.reloadBlameState(tab, p, func() bool { return sv.blame != p })
				})
			})
		})
		ui.Show(func() bool { return !p.busy.Get() && p.errText.Get() == "" && len(p.lines.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				emptyHint("source-blame-empty", emptyHintProps{Title: tr("这个文件是空的")})
			})
		})
		ui.Show(func() bool { return len(p.lines.Get()) > 0 }, func() {
			a.blameLinesListWithWidth(p, keyID, theme, panelW)
			a.blameHorizBarWithWidth(p, keyID, c.Size(), panelW)
			a.blameInspectorBarWithWidth(tab, p, keyID, theme, func() {
				tab.sourceMode = false
				tab.contentTab = 0
				a.updateWindowPage()
			})
		})
	})
}

func (a *app) sourceHistoryBody(tab *repoTab, sv *sourceViewState) {
	c := ui.Current()
	if sv.histLoading && len(sv.histCommits) == 0 {
		busyBlock("source-history-loading", tr("正在读取变更历史…"), "").Style(s.Grow(1))
		return
	}
	if sv.histErr != "" && len(sv.histCommits) == 0 {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(10)).Children(func() {
			ui.Text(trMessage(sv.histErr)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.MaxWidth(520))
			ui.Button(tr("重试")).Key("source-history-retry").OnClick(func() {
				a.loadSourceHistory(tab, sv.selectedPath, false, true)
			})
		})
		return
	}
	if len(sv.histCommits) == 0 {
		emptyHint("source-history-empty", emptyHintProps{
			Icon:  iconHistory,
			Title: tr("这个文件在所选版本之前没有历史"),
		}).Style(s.Grow(1))
		return
	}

	if sv.histScroll == nil {
		sv.histScroll = ui.NewScrollState()
	}
	selSig := sv.histSelSig

	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		ui.Themed(listTheme()).Key("source-history-list-theme").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			list := ui.List(sv.histCommits, func(cm commit) string {
				return hashHex(cm.hash)
			}, func(cm commit, row ui.ListRow) {
				item := cm
				fullHash := hashHex(item.hash)
				row.Element().ContextMenu(func(m *ui.Menu) {
					m.Item(tr("查看改动")).OnClick(func() {
						a.openSourceHistoryCommitDiff(tab, item)
					})
					m.Item(tr("在此版本看行追溯")).OnClick(func() {
						a.jumpSourceHistoryToBlame(tab, item)
					})
					m.Item(tr("在图谱中定位")).OnClick(func() {
						a.locateSourceHistoryCommit(tab, item)
					})
					m.Separator()
					m.Item(tr("复制哈希")).OnClick(func() {
						c.WriteClipboard(fullHash)
						c.Toast(tr("已复制哈希"))
					})
				})
				ui.Row().Style(
					s.Width(s.Fill), s.MinHeight(34), s.Padding(4, 12), s.Gap(8), s.Align(s.Center),
				).Children(func() {
					if item.file != nil {
						fileStatusMark(*item.file)
					}
					ui.Text(shortHash(item.hash)).Style(
						s.Font(currentMonoFont()), s.FontSize(12), s.FontFeatures("tnum"),
						s.TextColor(s.Palette.TextMuted), s.NoShrink(true),
					)
					subj := item.subject
					if subj == "" {
						subj = tr("（无说明）")
					}
					ui.Text(subj).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					if item.file != nil && item.file.oldPath != "" && item.file.oldPath != item.file.path {
						ui.Text(item.file.oldPath+" → "+item.file.path).Style(
							s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted),
							s.SingleLine(true), s.MaxWidth(220),
						)
					}
					if item.prov != 0 {
						a.renderProvenancePill(tab, &item, false, 180)
					}
					ui.Text(item.author).Style(
						s.FontSize(12), s.TextColor(s.Palette.TextMuted),
						s.SingleLine(true), s.MaxWidth(120), s.NoShrink(true),
					)
					ui.Text(item.whenText()).Style(
						s.FontFeatures("tnum"), s.FontSize(12), s.TextColor(s.Palette.TextMuted),
						s.SingleLine(true), s.NoShrink(true),
					)
				})
			}).Select(selSig).OnActivate(func(cm commit) {
				a.openSourceHistoryCommitDiff(tab, cm)
			})

			list.Key(fmt.Sprintf("source-history-list-%d", tab.id)).
				Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 0)).
				TrackScroll(sv.histScroll).
				OnChange(func() {
					want := selSig.Peek()
					for i, cm := range sv.histCommits {
						if hashHex(cm.hash) == want {
							sv.histSelected = i
							break
						}
					}
				})
		})

		if sv.histLoading && len(sv.histCommits) > 0 {
			ui.Row().Style(s.Width(s.Fill), s.Padding(6, 12), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				busyRow("source-hist-more-busy", tr("正在加载更多历史提交…"), "")
			})
		} else if sv.histHasMore {
			ui.Row().Style(s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(s.Palette.Surface.Alpha(0.6))).Children(func() {
				ui.Text(tr("还有更多历史")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Button(tr("继续加载")).Key("source-hist-continue").Style(s.NoShrink(true)).OnClick(func() {
					a.loadSourceHistory(tab, sv.selectedPath, true, false)
				})
			})
		}
	})
}
