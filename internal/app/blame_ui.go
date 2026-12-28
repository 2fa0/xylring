package app

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	blameRowHeight     float32 = 23
	blameAgeBarWidth   float32 = 3
	blameGutterWidth   float32 = 264
	blameLineNumWidth  float32 = 46
	blameCodeLeftPad   float32 = 14
	blameCharWidthEst  float32 = 7.2
	blameScrollStepX   float32 = 120
	blameMaxScrollPadX float32 = 32
)

type blameOrigin struct {
	repo             string
	target           string
	filePath         string
	line             int
	ignoreWhitespace bool
	followRenames    bool
}

type blameTabState struct {
	repo             string
	target           string
	targetLabel      string
	filePath         string
	ignoreWhitespace *ui.Signal[bool]
	followRenames    *ui.Signal[bool]
	lines            *ui.Signal[[]blameLine]
	minTime          *ui.Signal[int64]
	maxTime          *ui.Signal[int64]
	maxCols          *ui.Signal[int]
	busy             *ui.Signal[bool]
	errText          *ui.Signal[string]
	activeHash       *ui.Signal[string]
	hoverHash        *ui.Signal[string]
	focusLine        *ui.Signal[int]
	findOpen         *ui.Signal[bool]
	findQuery        *ui.Signal[string]
	findMatches      *ui.Signal[[]int]
	findMatchIdx     *ui.Signal[int]
	scrollX          *ui.Signal[float32]
	origin           *ui.Signal[blameOrigin]
	listView         *ui.ListElement[blameLine, string]
	findInput        *ui.TextInputElement
	pendingScroll    int
	pendingFocus     bool
	gen              int
	linesVer         int
	spanVer          int
	spanDark         bool
	spanCache        [][]ui.Span
}

func newBlameTabState(repo, target, filePath string, line int) *blameTabState {
	label := "工作区"
	trimmed := strings.TrimSpace(target)
	if trimmed != "" {
		if len(trimmed) > 8 {
			label = trimmed[:8]
		} else {
			label = trimmed
		}
	}
	return &blameTabState{
		repo:             repo,
		target:           trimmed,
		targetLabel:      label,
		filePath:         filePath,
		ignoreWhitespace: ui.NewSignal(false),
		followRenames:    ui.NewSignal(true),
		lines:            ui.NewSignalFunc([]blameLine(nil), nil),
		minTime:          ui.NewSignal(int64(0)),
		maxTime:          ui.NewSignal(int64(0)),
		maxCols:          ui.NewSignal(0),
		busy:             ui.NewSignal(false),
		errText:          ui.NewSignal(""),
		activeHash:       ui.NewSignal(""),
		hoverHash:        ui.NewSignal(""),
		focusLine:        ui.NewSignal(line),
		findOpen:         ui.NewSignal(false),
		findQuery:        ui.NewSignal(""),
		findMatches:      ui.NewSignalFunc([]int(nil), nil),
		findMatchIdx:     ui.NewSignal(0),
		scrollX:          ui.NewSignal(float32(0)),
		origin:           ui.NewSignal(blameOrigin{}),
		pendingScroll:    line,
	}
}

func (p *blameTabState) cachedSpans(filePath string, lines []blameLine, edTheme *editor.Theme, defaultText s.Color, isDark bool) [][]ui.Span {
	if p.spanVer == p.linesVer && p.spanDark == isDark && len(p.spanCache) == len(lines) {
		return p.spanCache
	}
	p.spanCache = tokenizeBlameLines(filePath, lines, edTheme, defaultText)
	p.spanVer = p.linesVer
	p.spanDark = isDark
	return p.spanCache
}

func (p *blameTabState) maxScrollXFor(panelWidth float32) float32 {
	codeViewport := panelWidth - blameAgeBarWidth - blameGutterWidth - blameLineNumWidth - blameCodeLeftPad - 12
	if codeViewport < 160 {
		codeViewport = 160
	}
	contentW := float32(p.maxCols.Peek())*blameCharWidthEst + blameMaxScrollPadX
	if contentW <= codeViewport+8 {
		return 0
	}
	return contentW - codeViewport
}

func (a *app) blamePanelWidth(t *repoTab, winW float32) float32 {
	w := winW
	if a.repoSidebarVisible(winW, t) {
		split := a.repoSplit
		if split <= 0 {
			split = defaultSidebarWidth
		}
		w -= split
	}
	if w < 320 {
		w = 320
	}
	return w
}

func (p *blameTabState) hasMultipleCommits() bool {
	lines := p.lines.Get()
	if len(lines) <= 1 {
		return false
	}
	first := lines[0].hash
	for i := 1; i < len(lines); i++ {
		if lines[i].hash != first {
			return true
		}
	}
	return false
}

func (p *blameTabState) scrollToLine(line int) {
	if line <= 0 {
		return
	}
	p.focusLine.Set(line)
	lines := p.lines.Peek()
	if line-1 >= 0 && line-1 < len(lines) {
		p.activeHash.Set(lines[line-1].hash)
	}
	if p.listView != nil && p.listView.Valid() && len(lines) > 0 {
		idx := min(max(0, line-1), len(lines)-1)
		p.listView.ScrollTo(idx, s.Center)
		p.pendingScroll = 0
		return
	}
	p.pendingScroll = line
}

func (p *blameTabState) updateFindMatches() {
	lines := p.lines.Peek()
	if len(lines) == 0 {
		p.findMatches.Set(nil)
		p.findMatchIdx.Set(0)
		return
	}
	matches := filterBlameMatches(lines, p.findQuery.Peek())
	p.findMatches.Set(matches)
	if len(matches) == 0 {
		p.findMatchIdx.Set(0)
		return
	}
	p.findMatchIdx.Set(0)
	if matches[0] >= 0 && matches[0] < len(lines) {
		p.scrollToLine(lines[matches[0]].line)
	}
}

func (p *blameTabState) stepFindMatch(delta int) {
	q := p.findQuery.Peek()
	lines := p.lines.Peek()
	if len(lines) == 0 {
		p.findMatches.Set(nil)
		p.findMatchIdx.Set(0)
		return
	}
	if targetLine, ok := parseBlameLineJump(q, len(lines)); ok {
		p.scrollToLine(targetLine)
		return
	}
	matches := p.findMatches.Peek()
	if len(matches) == 0 {
		return
	}
	next := (p.findMatchIdx.Peek() + delta + len(matches)) % len(matches)
	idx := matches[next]
	if idx < 0 || idx >= len(lines) {
		p.findMatches.Set(nil)
		p.findMatchIdx.Set(0)
		return
	}
	p.findMatchIdx.Set(next)
	p.scrollToLine(lines[idx].line)
}

func (p *blameTabState) activeLine() (blameLine, bool) {
	lines := p.lines.Peek()
	if len(lines) == 0 {
		return blameLine{}, false
	}
	focus := p.focusLine.Get()
	if focus >= 1 && focus <= len(lines) {
		return lines[focus-1], true
	}
	active := p.activeHash.Get()
	if active != "" {
		for _, l := range lines {
			if l.hash == active {
				return l, true
			}
		}
	}
	return lines[0], true
}

func (a *app) openInlineBlame(repo, target, filePath string, line int) {
	if t := a.tabByPath(repo); t != nil {
		a.openBlameTab(t, target, filePath, line)
	}
}

func (a *app) openBlameTab(t *repoTab, target, filePath string, line int) {
	if t == nil || filePath == "" {
		return
	}
	trimmed := strings.TrimSpace(target)
	for i, tab := range t.fileTabs {
		if tab.blameView && tab.blame != nil && tab.blame.filePath == filePath && tab.blame.target == trimmed {
			t.contentTab = i + 1
			t.revealFileTab = true
			if line > 0 {
				tab.blame.scrollToLine(line)
			}
			a.updateWindowPage()
			return
		}
	}
	t.nextFileTabID++
	p := newBlameTabState(t.path, trimmed, filePath, line)
	newTab := &fileDiffTab{
		id:        t.nextFileTabID,
		file:      fileChange{path: filePath},
		worktree:  trimmed == "",
		blameView: true,
		blame:     p,
		openedAt:  time.Now(),
	}
	t.fileTabs = append(t.fileTabs, newTab)
	t.contentTab = len(t.fileTabs)
	t.revealFileTab = true
	a.reloadBlameTab(t, newTab)
	a.updateWindowPage()
}

func (a *app) reloadBlameTab(t *repoTab, tab *fileDiffTab) {
	if t == nil || tab == nil || tab.blame == nil {
		return
	}
	a.reloadBlameState(t, tab.blame, func() bool { return tab.closed })
}

func (a *app) reloadBlameState(t *repoTab, p *blameTabState, isClosed func() bool) {
	if t == nil || p == nil {
		return
	}
	p.gen++
	gen := p.gen
	repo := p.repo
	target := p.target
	filePath := p.filePath
	ignoreWS := p.ignoreWhitespace.Peek()
	follow := p.followRenames.Peek()
	p.busy.Set(true)
	p.errText.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		lines, err := queryInlineBlame(ctx, repo, target, filePath, ignoreWS, follow)
		a.post(func() {
			if t.closed || (isClosed != nil && isClosed()) || p.gen != gen {
				return
			}
			p.busy.Set(false)
			if err != nil {
				p.lines.Set(nil)
				p.spanCache = nil
				p.maxCols.Set(0)
				p.findMatches.Set(nil)
				p.findMatchIdx.Set(0)
				p.pendingScroll = 0
				p.errText.Set(err.Error())
				return
			}
			minT, maxT := computeBlameGroups(lines)
			p.minTime.Set(minT)
			p.maxTime.Set(maxT)
			p.maxCols.Set(maxDisplayLineCols(lines, 4))
			p.linesVer++
			p.spanCache = nil
			p.lines.Set(lines)
			if p.scrollX.Peek() > 0 {
				p.scrollX.Set(0)
			}
			if q := strings.TrimSpace(p.findQuery.Peek()); q != "" {
				matches := filterBlameMatches(lines, q)
				p.findMatches.Set(matches)
				if p.findMatchIdx.Peek() >= len(matches) {
					p.findMatchIdx.Set(0)
				}
			}
			focus := p.focusLine.Peek()
			if focus >= 1 && focus <= len(lines) {
				p.activeHash.Set(lines[focus-1].hash)
				p.pendingScroll = focus
			} else if len(lines) > 0 {
				if p.activeHash.Peek() == "" {
					p.activeHash.Set(lines[0].hash)
				}
				p.focusLine.Set(lines[0].line)
			}
		})
	}()
}

func (a *app) openBlameFind(p *blameTabState) {
	if p == nil {
		return
	}
	if !p.findOpen.Peek() {
		p.findOpen.Set(true)
		return
	}
	if p.findInput != nil && p.findInput.Valid() {
		p.findInput.Focus()
		p.findInput.SetTextSelection(0, len(p.findQuery.Peek()))
	}
}

func (a *app) closeBlameFind(p *blameTabState) {
	if p == nil || !p.findOpen.Peek() {
		return
	}
	p.findOpen.Set(false)
	p.findQuery.Set("")
	p.findMatches.Set(nil)
	p.findMatchIdx.Set(0)
	if p.listView != nil && p.listView.Valid() {
		p.listView.Focus()
	}
}

func (a *app) toggleBlameFind(p *blameTabState) {
	if p == nil {
		return
	}
	if p.findOpen.Peek() {
		a.closeBlameFind(p)
		return
	}
	a.openBlameFind(p)
}

func blameTogglePill(key, label, tooltip string, active *ui.Signal[bool], onClick func()) ui.Element {
	btn := ui.ButtonBase().Key(key).
		Style(s.Height(24), s.Padding(0, 8), s.Radius(6), s.Cursor(s.CursorPointer), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1),
			s.Background(func() s.Color {
				if active.Get() {
					return s.Palette.Accent.Alpha(0.16)
				}
				return s.Palette.Surface
			}),
			s.TextColor(func() s.Color {
				if active.Get() {
					return s.Palette.Accent
				}
				return s.Palette.TextMuted
			}),
			s.BorderColor(func() s.Color {
				if active.Get() {
					return s.Palette.Accent.Alpha(0.4)
				}
				return s.Palette.Border
			})).
		Label(label).Tooltip(tooltip).Style(colorMotion()).OnClick(onClick)
	btn.Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.SingleLine(true))
	})
	return btn
}

func (a *app) blameTabPane(t *repoTab, tab *fileDiffTab) {
	if tab == nil || tab.blame == nil {
		return
	}
	c := ui.Current()
	theme := c.Theme()
	p := tab.blame
	if tab.focusContent {
		tab.focusContent = false
		p.pendingFocus = true
	}

	ui.Column().Key(fmt.Sprintf("blame-tab-%d-%d", t.id, tab.id)).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		// Toolbar
		ui.Row().Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
			s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			paneIconButton("blame-back-to-history", a.fileTabBackLabel(t), iconBack).OnClick(func() {
				a.returnToPrimaryContent(t)
			})
			ui.Icon(iconFileText).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			pathBreadcrumb("blame-tab-path", p.filePath).Style(s.Grow(0), s.Shrink(1), s.MinWidth(0))
			ui.Text("· "+tr(p.targetLabel)).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			copyIcon := iconButton("blame-copy-path", tr("复制路径"), iconCopy).Tooltip(copyPathTip())
			copyIcon.OnClick(func() {
				copyFilePath(t.path, p.filePath, ui.Current().Modifiers())
			})
			ui.Box().Style(s.Grow(1), s.MinWidth(8))

			blameTogglePill(
				fmt.Sprintf("blame-ignore-ws-%d", tab.id),
				tr("忽略空白"),
				tr("忽略空白字符改动"),
				p.ignoreWhitespace,
				func() {
					p.ignoreWhitespace.Set(!p.ignoreWhitespace.Peek())
					a.reloadBlameTab(t, tab)
				},
			)
			blameTogglePill(
				fmt.Sprintf("blame-follow-renames-%d", tab.id),
				tr("追踪重命名"),
				tr("追踪文件重命名与跨文件移动"),
				p.followRenames,
				func() {
					p.followRenames.Set(!p.followRenames.Peek())
					a.reloadBlameTab(t, tab)
				},
			)
			ui.Show(func() bool { return p.origin.Get().filePath != "" }, func() {
				ui.Button(tr("返回原位置")).Key(fmt.Sprintf("blame-return-origin-%d", tab.id)).Style(s.NoShrink(true)).OnClick(func() {
					o := p.origin.Peek()
					if o.repo == "" || o.filePath == "" {
						return
					}
					if repoTab := a.tabByPath(o.repo); repoTab != nil {
						a.openBlameTab(repoTab, o.target, o.filePath, o.line)
					}
				})
			})
			fullBtn := ui.ButtonBase().Key(fmt.Sprintf("blame-open-full-%d", tab.id)).
				Style(s.Height(24), s.Padding(0, 8), s.Radius(theme.Radius), s.Cursor(s.CursorPointer), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(s.Palette.Surface), s.TextColor(s.Palette.TextMuted),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))).
				Label(tr("完整文件")).Tooltip(tr("在完整文件视图中打开")).Style(colorMotion())
			fullBtn.Children(func() {
				ui.Text(tr("完整文件")).Style(s.FontSize(12), s.SingleLine(true))
			})
			fullBtn.OnClick(func() {
				rev := p.target
				revLabel := p.targetLabel
				if rev == "" {
					rev = "worktree"
					revLabel = "工作区"
				}
				a.openFullFileTabAtLine(t, p.filePath, rev, revLabel, p.focusLine.Peek())
			})
			findTip := "在行追溯中查找 (⌘F)"
			if runtime.GOOS != "darwin" {
				findTip = "在行追溯中查找 (Ctrl+F)"
			}
			paneIconButton(fmt.Sprintf("blame-find-toggle-%d", tab.id), tr("查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
				a.toggleBlameFind(p)
			})
		})

		// Find bar
		a.blameFindBar(p, fmt.Sprintf("%d", tab.id))

		// Body
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool { return p.busy.Get() && len(p.lines.Get()) == 0 }, func() {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					busyBlock("blame-loading", tr("正在读取行追溯…"), "")
				})
			})
			ui.Show(func() bool { return p.errText.Get() != "" }, func() {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(10)).Children(func() {
					ui.Text(func() string { return trMessage(p.errText.Get()) }).
						Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.MaxWidth(520))
					ui.Button(tr("重试")).Key(fmt.Sprintf("blame-retry-%d", tab.id)).OnClick(func() {
						a.reloadBlameTab(t, tab)
					})
				})
			})
			ui.Show(func() bool { return !p.busy.Get() && p.errText.Get() == "" && len(p.lines.Get()) == 0 }, func() {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					emptyHint("blame-empty", emptyHintProps{Title: tr("这个文件是空的")})
				})
			})
			ui.Show(func() bool { return len(p.lines.Get()) > 0 }, func() {
				keyID := fmt.Sprintf("%d", tab.id)
				panelW := func(winW float32) float32 { return a.blamePanelWidth(t, winW) }
				a.blameLinesListWithWidth(p, keyID, theme, panelW)
				a.blameHorizBarWithWidth(p, keyID, c.Size(), panelW)
				a.blameInspectorBarWithWidth(t, p, keyID, theme, func() {
					a.returnToPrimaryContent(t)
				})
			})
		})
	})
}

func (a *app) blameFindBar(p *blameTabState, keyID string) {
	ui.Show(p.findOpen.Get, func() {
		ui.Row().Key("blame-find-bar-"+keyID).
			Style(s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
			findIn := ui.TextInput(p.findQuery).
				Placeholder(tr("搜索代码、作者、哈希，或输入 :行号")).
				OnChange(func() {
					p.updateFindMatches()
				}).
				OnSubmit(func() {
					p.stepFindMatch(1)
				})
			findIn.AutoFocus().
				Key("blame-find-input-"+keyID).
				Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(420))
			p.findInput = findIn
			ui.OnCleanup(func() {
				if p.findInput == findIn {
					p.findInput = nil
				}
			})
			ui.Show(func() bool { return strings.TrimSpace(p.findQuery.Get()) != "" }, func() {
				ui.Text(func() string {
					q := p.findQuery.Get()
					lines := p.lines.Get()
					if lineNo, ok := parseBlameLineJump(q, len(lines)); ok {
						return fmt.Sprintf(":%d", lineNo)
					}
					matches := p.findMatches.Get()
					if len(matches) == 0 {
						return tr("无匹配")
					}
					return fmt.Sprintf("%d / %d", p.findMatchIdx.Get()+1, len(matches))
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
			paneIconButton("blame-find-prev-"+keyID, tr("上一个匹配"), iconChevronLeft).OnClick(func() {
				p.stepFindMatch(-1)
			})
			paneIconButton("blame-find-next-"+keyID, tr("下一个匹配"), iconChevronRight).OnClick(func() {
				p.stepFindMatch(1)
			})
			closeIconButton("blame-find-close-"+keyID, tr("关闭查找")).OnClick(func() {
				a.toggleBlameFind(p)
			})
		})
	})
}

func (a *app) blameLinesListWithWidth(p *blameTabState, keyID string, theme *ui.Theme, panelWidth func(float32) float32) {
	c := ui.Current()
	winSize := c.Size()
	edTheme := editor.DefaultTheme(theme)
	isDark := theme.Dark
	monoFont := currentMonoFont()

	// Wrap ui.List in a non-virtual container so horizontal wheel/Shift+wheel
	// can adjust scrollX without overriding ui.List's own vertical wheel handler
	// (calling Element.OnScroll directly on ui.List sets appScroll=true and
	// disables native gliding vertical scrolling).
	ui.Column().Key("blame-list-wrap-"+keyID).
		Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Width(s.Fill), s.Background(theme.Background)).
		OnScroll(func(ev ui.ScrollEvent) bool {
			dx := ev.DX
			if dx == 0 && ev.Mods == ui.Shift && ev.DY != 0 {
				dx = ev.DY
			}
			if dx == 0 {
				return false
			}
			maxX := p.maxScrollXFor(panelWidth(winSize.Peek().Width))
			if maxX <= 0 {
				p.scrollX.Set(0)
				return false
			}
			next := p.scrollX.Peek() + dx
			if next < 0 {
				next = 0
			} else if next > maxX {
				next = maxX
			}
			if next == p.scrollX.Peek() {
				return false
			}
			p.scrollX.Set(next)
			return true
		}).
		Children(func() {
			list := ui.List(p.lines, func(l blameLine) string {
				return fmt.Sprintf("%d:%s:%t:%d", l.line, l.hash, l.groupStart, l.groupIndex)
			}, func(l blameLine, row ui.ListRow) {
				line := l
				idx := line.line - 1
				linesNow := p.lines.Peek()
				allSpans := p.cachedSpans(p.filePath, linesNow, edTheme, theme.Text, isDark)
				var rowSpans []ui.Span
				if idx >= 0 && idx < len(allSpans) {
					rowSpans = allSpans[idx]
				} else {
					rowSpans = []ui.Span{{Text: expandTabsForDisplay(line.text, 4), Style: s.TextColor(theme.Text)}}
				}
				tip := blameLineTooltip(line, p.filePath)
				renamed := line.origPath != "" && line.origPath != p.filePath

				topBorder := float32(0)
				if line.groupStart && line.line > 1 {
					topBorder = 1
				}

				el := ui.Row().Key(fmt.Sprintf("blame-line-%d", line.line)).
					Style(
						s.Width(s.Fill),
						s.Height(blameRowHeight),
						s.Align(s.Center),
						s.Gap(0),
						s.Background(func() s.Color {
							if p.focusLine.Get() == line.line {
								return theme.Accent.Alpha(0.08)
							}
							if matches := p.findMatches.Get(); len(matches) > 0 {
								if _, found := slices.BinarySearch(matches, idx); found {
									curIdx := p.findMatchIdx.Get()
									if curIdx >= 0 && curIdx < len(matches) && matches[curIdx] == idx {
										return theme.Warning.Alpha(0.24)
									}
									return theme.Warning.Alpha(0.11)
								}
							}
							if p.hasMultipleCommits() {
								if hover := p.hoverHash.Get(); hover != "" && hover == line.hash {
									return theme.Accent.Alpha(0.04)
								}
							}
							return s.Transparent
						}),
					).
					OnHover(func(in bool) {
						if in {
							p.hoverHash.Set(line.hash)
						} else if p.hoverHash.Peek() == line.hash {
							p.hoverHash.Set("")
						}
					}).
					OnClick(func() {
						p.focusLine.Set(line.line)
						p.activeHash.Set(line.hash)
					})
				el.Children(func() {
					// Left gutter (pinned): heat bar + commit attribution
					gutter := ui.Row().Style(
						s.Width(blameAgeBarWidth+blameGutterWidth),
						s.Height(s.Fill),
						s.Align(s.Center),
						s.NoShrink(true),
						s.BorderWidth(topBorder, 1, 0, 0),
						s.BorderColor(s.Palette.Border.Alpha(0.55)),
						s.Background(func() s.Color {
							if p.focusLine.Get() == line.line {
								return theme.Accent.Alpha(0.10)
							}
							if p.hasMultipleCommits() {
								if hover := p.hoverHash.Get(); hover != "" && hover == line.hash {
									return theme.Accent.Alpha(0.08)
								}
								if active := p.activeHash.Get(); active != "" && active == line.hash {
									return theme.Accent.Alpha(0.05)
								}
								if line.groupIndex%2 == 1 {
									return theme.Surface.Alpha(0.85)
								}
							}
							return theme.Surface.Alpha(0.45)
						}),
					).Tooltip(tip)
					gutter.Children(func() {
						// Age heat bar
						ui.Box().Style(
							s.Width(blameAgeBarWidth),
							s.Height(s.Fill),
							s.NoShrink(true),
							s.Background(func() s.Color {
								return blameAgeColor(theme, line, p.minTime.Get(), p.maxTime.Get())
							}),
						)
						ui.Row().Style(
							s.Grow(1), s.MinWidth(0), s.Height(s.Fill),
							s.Padding(0, 10, 0, 8), s.Gap(6), s.Align(s.Center),
						).Children(func() {
							switch {
							case line.groupStart:
								badgeBg := theme.Accent.Alpha(0.10)
								badgeFg := theme.Accent
								badgeText := line.shortHash()
								if line.uncommitted() {
									badgeBg = theme.Warning.Alpha(0.16)
									badgeFg = theme.Warning
									badgeText = tr("未提交")
								}
								ui.Row().Style(
									s.Padding(1, 5), s.Radius(4), s.NoShrink(true),
									s.Background(badgeBg),
								).Children(func() {
									ui.Text(badgeText).Style(
										s.Font(monoFont), s.FontSize(12), s.FontWeight(s.Medium),
										s.TextColor(badgeFg), s.SingleLine(true),
									)
								})
								author := line.author
								if renamed {
									author += " ↳"
								}
								ui.Text(author).Style(
									s.Grow(1), s.MinWidth(0), s.FontSize(12),
									s.TextColor(theme.Text.Alpha(0.82)), s.SingleLine(true),
								)
								if line.date != "" {
									ui.Text(line.date).Style(
										s.Font(monoFont), s.FontSize(12),
										s.TextColor(theme.TextMuted), s.NoShrink(true), s.SingleLine(true),
									)
								}
							case line.groupRow == 1 && line.groupSize >= 2 && line.summary != "":
								ui.Text(line.summary).Style(
									s.Grow(1), s.MinWidth(0), s.FontSize(12),
									s.TextColor(theme.TextMuted), s.SingleLine(true),
								)
							}
						})
					})

					// Line number (right-aligned, pinned)
					ui.Row().Style(
						s.Width(blameLineNumWidth),
						s.Height(s.Fill),
						s.Padding(0, 8, 0, 4),
						s.Align(s.Center),
						s.Justify(s.End),
						s.NoShrink(true),
						s.Background(func() s.Color {
							if p.focusLine.Get() == line.line {
								return theme.Accent.Alpha(0.08)
							}
							return s.Transparent
						}),
					).Children(func() {
						ui.Text(fmt.Sprintf("%d", line.line)).Style(
							s.Font(monoFont), s.FontSize(12), s.TextAlign(s.End),
							s.FontWeight(func() s.Weight {
								if p.focusLine.Get() == line.line {
									return s.Semibold
								}
								return s.Regular
							}),
							s.TextColor(func() s.Color {
								if p.focusLine.Get() == line.line {
									return theme.Text
								}
								return theme.TextMuted.Alpha(0.62)
							}),
							s.NoShrink(true),
						)
					})

					// Code column (clean background, syntax-highlighted, horizontal scroll in lockstep)
					ui.Row().Style(
						s.Grow(1),
						s.MinWidth(0),
						s.Height(s.Fill),
						s.Align(s.Center),
						s.Padding(0, 12, 0, blameCodeLeftPad),
						s.Overflow(s.Clip),
					).Children(func() {
						ui.Spans(rowSpans).Style(
							s.Font(monoFont),
							s.FontSize(12),
							s.NoWrap(true),
							s.NoShrink(true),
							s.MarginLeft(func() float32 { return -p.scrollX.Get() }),
						)
					})
				})
			}).
				RowHeight(blameRowHeight).
				Overscan(16)
			list.Key("blame-list-"+keyID).
				Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Width(s.Fill))

			p.listView = list
			if p.pendingFocus {
				p.pendingFocus = false
				list.Focus()
			}
			if p.pendingScroll > 0 {
				lines := p.lines.Peek()
				if len(lines) > 0 {
					idx := min(max(0, p.pendingScroll-1), len(lines)-1)
					list.ScrollTo(idx, s.Center)
					p.pendingScroll = 0
				}
			}
			ui.OnCleanup(func() {
				if p.listView == list {
					p.listView = nil
				}
			})
		})
}

func (a *app) blameHorizBarWithWidth(p *blameTabState, keyID string, winSize ui.Reader[ui.Size], panelWidth func(float32) float32) {
	ui.Show(func() bool {
		return p.maxScrollXFor(panelWidth(winSize.Get().Width)) > 0
	}, func() {
		ui.Row().Style(
			s.Height(18), s.Padding(0, 10), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
			s.Background(s.Palette.Background),
			s.BorderColor(s.Palette.Border.Alpha(0.45)), s.BorderWidth(1, 0, 0, 0),
		).Children(func() {
			ui.ButtonBase().Key("blame-scroll-left-"+keyID).
				Style(s.Padding(1, 3), s.Radius(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
				Label(tr("向左滚动")).OnClick(func() {
				p.scrollX.Set(max(0, p.scrollX.Peek()-blameScrollStepX))
			}).Children(func() {
				ui.Icon(iconChevronLeft).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
			})
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(5), s.Radius(2.5), s.Background(s.Palette.Surface), s.Overflow(s.Clip)).Children(func() {
				thumbFrac := func() float32 {
					panelW := panelWidth(winSize.Get().Width)
					maxX := p.maxScrollXFor(panelW)
					if maxX <= 0 {
						return 1
					}
					codeW := max(160, panelW-blameAgeBarWidth-blameGutterWidth-blameLineNumWidth)
					return min(1, max(0.12, codeW/(codeW+maxX)))
				}
				scrollRatio := func() float32 {
					maxX := p.maxScrollXFor(panelWidth(winSize.Get().Width))
					if maxX <= 0 {
						return 0
					}
					return min(1, max(0, p.scrollX.Get()/maxX))
				}
				ui.Box().Style(s.Grow(func() float32 {
					return scrollRatio() * (1 - thumbFrac())
				}))
				ui.Box().Style(
					s.Height(s.Fill),
					s.Radius(2.5),
					s.Background(s.Palette.TextMuted.Alpha(0.32)),
					s.Grow(thumbFrac),
				)
				ui.Box().Style(s.Grow(func() float32 {
					return max(0, (1-scrollRatio())*(1-thumbFrac()))
				}))
			})
			ui.ButtonBase().Key("blame-scroll-right-"+keyID).
				Style(s.Padding(1, 3), s.Radius(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
				Label(tr("向右滚动")).OnClick(func() {
				maxX := p.maxScrollXFor(panelWidth(winSize.Peek().Width))
				p.scrollX.Set(min(maxX, p.scrollX.Peek()+blameScrollStepX))
			}).Children(func() {
				ui.Icon(iconChevronRight).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func (a *app) blameInspectorBarWithWidth(t *repoTab, p *blameTabState, keyID string, theme *ui.Theme, onBeforeJump func()) {
	ui.Show(func() bool {
		_, ok := p.activeLine()
		return ok
	}, func() {
		ui.Row().Key("blame-inspector-"+keyID).
			Style(
				s.Height(42), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.Background(theme.Surface.Alpha(0.7)),
				s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0),
			).Children(func() {
			ui.Row().Style(
				s.Padding(2, 6), s.Radius(4), s.NoShrink(true),
				s.Background(func() s.Color {
					if l, ok := p.activeLine(); ok && l.uncommitted() {
						return theme.Warning.Alpha(0.16)
					}
					return theme.Accent.Alpha(0.10)
				}),
			).Children(func() {
				ui.Text(func() string {
					l, ok := p.activeLine()
					if !ok {
						return ""
					}
					if l.uncommitted() {
						return tr("未提交")
					}
					return l.shortHash()
				}).Style(s.Font(currentMonoFont()), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(func() s.Color {
					if l, ok := p.activeLine(); ok && l.uncommitted() {
						return theme.Warning
					}
					return theme.Accent
				}))
			})
			ui.Text(func() string {
				l, ok := p.activeLine()
				if !ok {
					return ""
				}
				if l.summary != "" {
					return l.summary
				}
				if l.uncommitted() {
					return tr("工作区未提交修改")
				}
				return l.author
			}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).
				Tooltip(func() string {
					l, ok := p.activeLine()
					if !ok {
						return ""
					}
					return blameLineTooltip(l, p.filePath)
				})
			ui.Show(func() bool {
				l, ok := p.activeLine()
				return ok && l.origPath != "" && l.origPath != p.filePath
			}, func() {
				ui.Row().Style(
					s.Padding(1, 6), s.Radius(4), s.NoShrink(true), s.MaxWidth(180), s.Overflow(s.Clip),
					s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Text(func() string {
						l, _ := p.activeLine()
						return l.origPath
					}).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
			ui.Text(func() string {
				l, ok := p.activeLine()
				if !ok {
					return ""
				}
				if l.date != "" && l.author != "" {
					return l.author + " · " + l.date
				}
				return l.author
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.SingleLine(true))
			ui.Show(func() bool {
				l, ok := p.activeLine()
				return ok && !l.uncommitted()
			}, func() {
				c := ui.Current()
				copied := ui.NewSignal(false)
				cancel := func() {}
				ui.OnCleanup(func() { cancel() })
				ui.Button(func() string {
					if copied.Get() {
						return tr("已复制")
					}
					return tr("复制哈希")
				}).Key("blame-copy-hash-" + keyID).Style(s.NoShrink(true)).OnClick(func() {
					cur, ok := p.activeLine()
					if !ok || cur.uncommitted() {
						return
					}
					c.WriteClipboard(cur.hash)
					copied.Set(true)
					cancel()
					cancel = c.After(2*time.Second, func() { copied.Set(false) })
				})
				ui.Button(tr("此行历史…")).Key("blame-line-history-" + keyID).Style(s.NoShrink(true)).OnClick(func() {
					cur, ok := p.activeLine()
					if !ok || cur.uncommitted() {
						return
					}
					target, filePath, lineNo := p.target, p.filePath, cur.line
					if target == "" {
						target = cur.hash
						if cur.origPath != "" {
							filePath = cur.origPath
						}
						if cur.origLine > 0 {
							lineNo = cur.origLine
						}
					}
					a.openLineHistory(target, filePath, lineNo)
				})
				if a.isReviewMode(t) {
					ui.Button(tr("追溯上一版")).Key("blame-trace-parent-" + keyID).Style(s.NoShrink(true)).OnClick(func() {
						cur, ok := p.activeLine()
						if !ok || cur.uncommitted() {
							return
						}
						filePath := p.filePath
						if cur.origPath != "" {
							filePath = cur.origPath
						}
						lineNo := cur.line
						if cur.origLine > 0 {
							lineNo = cur.origLine
						}
						a.reviewBlameTraceParent(t, cur.hash, filePath, lineNo, 0)
					})
				}
				ui.ButtonBase().Key("blame-jump-commit-"+keyID).
					Style(
						s.Height(26), s.Padding(0, 10), s.Radius(theme.Radius), s.Cursor(s.CursorPointer), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center),
						s.Background(theme.Accent.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(theme.Accent.Alpha(0.35)),
						s.Hover(s.Background(theme.Accent.Alpha(0.20))),
					).Label(tr("跳转到此提交")).OnClick(func() {
					cur, ok := p.activeLine()
					if !ok || cur.uncommitted() {
						return
					}
					if a.isReviewMode(t) {
						if h, ok := parseHashHex(cur.hash); ok {
							filePath := p.filePath
							if cur.origPath != "" {
								filePath = cur.origPath
							}
							lineNo := cur.line
							if cur.origLine > 0 {
								lineNo = cur.origLine
							}
							a.reviewOpenHistoryCommit(t, h, filePath, lineNo)
							return
						}
					}
					p.origin.Set(blameOrigin{
						repo:             p.repo,
						target:           p.target,
						filePath:         p.filePath,
						line:             cur.line,
						ignoreWhitespace: p.ignoreWhitespace.Peek(),
						followRenames:    p.followRenames.Peek(),
					})
					if onBeforeJump != nil {
						onBeforeJump()
					}
					a.locateRef(t, cur.hash)
				}).Children(func() {
					ui.Text(tr("跳转到此提交")).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Accent), s.SingleLine(true))
				})
			})
		})
	})
}
