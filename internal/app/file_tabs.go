package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type fileDiffTab struct {
	id               int
	file             fileChange
	from, to         [20]byte
	worktree         bool
	openedAt         time.Time
	ignoreWhitespace bool
	source           *fileDiffSource
	loadGen          int
	diff             *editor.DiffState
	simple           *simpleDiff
	imageDiff        *imageDiff
	imageViewMode    int
	imageFitActual   bool
	note             string
	fullFile         bool
	fullRev          string
	fullRevRef       string
	fullContent      editor.State
	fullImage        *imageInfo
	blameView        bool
	blame            *blameTabState
	pendingLine      int
	backing          string
	cachePending     bool
	cacheCancel      context.CancelFunc
	evicted          bool
	contentVer       uint64
	focusContent     bool
	closed           bool
}

func (tab *fileDiffTab) applyPendingLine() {
	if tab == nil || tab.pendingLine <= 0 || tab.fullContent.Buffer == nil {
		return
	}
	target := tab.pendingLine - 1
	tab.pendingLine = 0
	tab.fullContent.GoTo(editor.Pos{Line: target})
	tab.fullContent.ScrollTo(target)
}

func (t *repoTab) clearPendingFileTab() {
	t.pendingFileTabKey = ""
	t.pendingFileTabGen = 0
}

func (a *app) openFileTabAt(t *repoTab, i int) {
	if a.reviewModeV2 {
		a.openReviewFromInspectFile(t, i)
		return
	}
	if t.compareLoading || i < 0 || i >= len(t.compareFiles) {
		return
	}
	f := t.compareFiles[i]
	if t.fileSel != i {
		t.fileSel = i
		a.loadFileDiff(t, i)
		if t.diffLoading {
			t.pendingFileTabKey = f.rowKey()
			t.pendingFileTabGen = t.compareGen
		} else {
			a.openFileTab(t)
		}
		return
	}
	if t.diffLoading {
		t.pendingFileTabKey = f.rowKey()
		t.pendingFileTabGen = t.compareGen
		return
	}
	a.openFileTab(t)
}

func (a *app) finishOpenFileTab(t *repoTab, gen int, fileKey string) {
	if t.pendingFileTabKey == "" || t.pendingFileTabKey != fileKey || t.pendingFileTabGen != gen {
		return
	}
	t.clearPendingFileTab()
	a.openFileTab(t)
}

func (a *app) openFileTab(t *repoTab) {
	defer a.updateWindowPage()
	t.clearPendingFileTab()
	if t.compareLoading || t.diffLoading || t.fileSel < 0 || t.fileSel >= len(t.compareFiles) {
		return
	}
	f := t.compareFiles[t.fileSel]
	for i, tab := range t.fileTabs {
		if tab.file == f && tab.from == t.diffFrom && tab.to == t.diffTo && tab.worktree == t.worktree {
			// A refreshed worktree may have different bytes for the same path.
			if !t.worktree || (tab.diff == t.diff && tab.imageDiff == t.imageDiff && tab.note == t.diffNote) {
				t.contentTab = i + 1
				t.revealFileTab = true
				return
			}
		}
	}
	t.nextFileTabID++
	// The loaded buffers are read-only. Retain this result and its reading
	// position; selecting another file or refreshing replaces the preview.
	t.fileTabs = append(t.fileTabs, &fileDiffTab{
		id: t.nextFileTabID, file: f, from: t.diffFrom, to: t.diffTo,
		worktree: t.worktree, openedAt: time.Now(),
		ignoreWhitespace: a.diffIgnoreWhitespace, source: t.diffSource, diff: t.diff, simple: t.simpleDiff, imageDiff: t.imageDiff,
		imageViewMode: t.imageViewMode, imageFitActual: t.imageFitActual, note: t.diffNote,
	})
	t.contentTab = len(t.fileTabs)
	t.revealFileTab = true
}

func (a *app) returnToPrimaryContent(t *repoTab) {
	if t == nil {
		return
	}
	t.contentTab = 0
	t.revealFileTab = true
	if !a.hasInspectDiff(t) {
		t.diffSidebarPinned = false
	}
	a.updateWindowPage()
}

func (a *app) fileTabBackLabel(t *repoTab) string {
	if t != nil && t.sourceMode {
		return tr("返回源码")
	}
	if a.hasInspectDiff(t) {
		return tr("返回 Diff")
	}
	return tr("返回提交历史")
}

func (a *app) closeFileTab(t *repoTab, index int) {
	defer a.updateWindowPage()
	if index < 0 || index >= len(t.fileTabs) {
		return
	}
	activeID := 0
	if t.contentTab > 0 && t.contentTab <= len(t.fileTabs) {
		activeID = t.fileTabs[t.contentTab-1].id
	}
	closingActive := activeID != 0 && t.fileTabs[index].id == activeID
	t.fileTabs[index].close()
	t.fileTabs = slices.Delete(t.fileTabs, index, index+1)
	if !closingActive {
		if activeID != 0 {
			for i, tab := range t.fileTabs {
				if tab.id == activeID {
					t.contentTab = i + 1
					break
				}
			}
		}
		return
	}
	if len(t.fileTabs) == 0 {
		a.returnToPrimaryContent(t)
		return
	}
	// 先右后左：连续关闭时由右侧相邻标签接替，处于最右时退回左侧标签。
	nextIdx := index
	if nextIdx >= len(t.fileTabs) {
		nextIdx = len(t.fileTabs) - 1
	}
	t.contentTab = nextIdx + 1
	t.revealFileTab = true
	t.fileTabs[nextIdx].focusContent = true
}

func (a *app) closeOtherFileTabs(t *repoTab, keepIndex int) {
	defer a.updateWindowPage()
	if keepIndex < 0 || keepIndex >= len(t.fileTabs) {
		return
	}
	activeID := 0
	if t.contentTab > 0 && t.contentTab <= len(t.fileTabs) {
		activeID = t.fileTabs[t.contentTab-1].id
	}
	target := t.fileTabs[keepIndex]
	for i, tab := range t.fileTabs {
		if i != keepIndex {
			tab.close()
		}
	}
	t.fileTabs = []*fileDiffTab{target}
	t.contentTab = 1
	t.revealFileTab = true
	if target.id != activeID {
		target.focusContent = true
	}
}

func (a *app) closeRightFileTabs(t *repoTab, fromIndex int) {
	defer a.updateWindowPage()
	if fromIndex < 0 || fromIndex >= len(t.fileTabs)-1 {
		return
	}
	for _, tab := range t.fileTabs[fromIndex+1:] {
		tab.close()
	}
	t.fileTabs = slices.Delete(t.fileTabs, fromIndex+1, len(t.fileTabs))
	if t.contentTab > fromIndex+1 {
		t.contentTab = fromIndex + 1
		t.revealFileTab = true
		t.fileTabs[fromIndex].focusContent = true
	}
}

func (a *app) closeAllFileTabs(t *repoTab) {
	defer a.updateWindowPage()
	for _, tab := range t.fileTabs {
		tab.close()
	}
	t.fileTabs = nil
	t.contentTab = 0
	t.revealFileTab = true
	if !a.hasInspectDiff(t) {
		t.diffSidebarPinned = false
	}
}

func (a *app) openFileHistoryForTab(t *repoTab, tab *fileDiffTab) {
	defer a.updateWindowPage()
	if tab == nil || t.query.filePath != "" {
		return
	}
	at := tab.to
	if at == zeroHash && tab.blameView && tab.blame != nil {
		target := strings.TrimSpace(tab.blame.target)
		if target == "" {
			at = t.head
		} else if parsed, err := parseHash(target); err == nil {
			at = parsed
		} else {
			filePath := tab.file.path
			repoPath := t.path
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				resolved, err := resolveCommit(ctx, repoPath, target)
				a.post(func() {
					if t.closed {
						return
					}
					if err != nil || resolved == zeroHash {
						if err != nil {
							a.setBannerErr("读取文件历史失败: ", err, repoPath)
						}
						return
					}
					t.contentTab = 0
					t.revealFileTab = true
					if !a.hasInspectDiff(t) {
						t.diffSidebarPinned = false
					}
					t.fileBack = t.location()
					q := historyQuery{filePath: filePath, fileAt: resolved}
					a.changeHistory(t, q)
					a.updateWindowPage()
				})
			}()
			return
		}
	}
	if at == zeroHash {
		if tab.worktree {
			at = t.head
		} else {
			at = tab.from
		}
	}
	if at == zeroHash {
		return
	}
	t.contentTab = 0
	t.revealFileTab = true
	if !a.hasInspectDiff(t) {
		t.diffSidebarPinned = false
	}
	t.fileBack = t.location()
	q := historyQuery{filePath: tab.file.path, fileAt: at}
	a.changeHistory(t, q)
}

func revealInFileManager(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", path).Start()
	case "windows":
		return exec.Command("explorer", "/select,", path).Start()
	default:
		if info.IsDir() {
			return exec.Command("xdg-open", path).Start()
		}
		return exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}

func openFolderInFileManager(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", dir).Start()
	case "windows":
		return exec.Command("explorer", dir).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}

func openInTerminal(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-a", "Terminal", abs).Start()
	case "windows":
		if bin, args, ok := resolveWindowsWSLTerminalCommand(abs, exec.LookPath); ok {
			cmd := exec.Command(bin, args...)
			hideConsoleWindow(cmd)
			return cmd.Start()
		}
		cmd := exec.Command("cmd", "/c", "start", "cmd.exe")
		cmd.Dir = abs
		return cmd.Start()
	default:
		term := os.Getenv("TERMINAL")
		if term != "" {
			cmd := exec.Command(term)
			cmd.Dir = abs
			return cmd.Start()
		}
		for _, name := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xfce4-terminal", "alacritty", "xterm"} {
			if p, err := exec.LookPath(name); err == nil {
				cmd := exec.Command(p)
				cmd.Dir = abs
				return cmd.Start()
			}
		}
		return errors.New("未找到可用的终端应用")
	}
}

func (a *app) closeCurrentTab() {
	t := a.activeTab()
	if t == nil {
		return
	}
	if t.contentTab > 0 {
		a.closeFileTab(t, t.contentTab-1)
		if t.contentTab == 0 {
			a.blockCloseRepoOnRepeat = true
		}
		return
	}
	if a.closeTabKeyRepeat && a.blockCloseRepoOnRepeat {
		return
	}
	a.closeTab(a.active)
}

func (a *app) closeFileTabFind(ft *fileDiffTab) bool {
	if ft == nil {
		return false
	}
	if ft.blameView && ft.blame != nil {
		if ft.blame.findOpen.Peek() {
			a.closeBlameFind(ft.blame)
			return true
		}
		return false
	}
	if ft.fullFile {
		if ft.fullContent.Buffer != nil {
			sel := ft.fullContent.Selection()
			if sel.Anchor != sel.Head {
				ft.fullContent.Select(sel.Head, sel.Head)
			}
			if ft.fullContent.Run(editor.Cancel) {
				return true
			}
		}
		return false
	}
	if ft.diff != nil && ft.diff.BarOpen() {
		ft.diff.Run(editor.Cancel)
		return true
	}
	if ft.simple != nil {
		if ft.simple.new.Run(editor.Cancel) || ft.simple.old.Run(editor.Cancel) {
			return true
		}
	}
	return false
}

func (tab *fileDiffTab) labels() (string, string) {
	if tab.blameView {
		if tab.blame != nil {
			return "", tr(tab.blame.targetLabel)
		}
		return "", tr("行追溯")
	}
	if tab.fullFile {
		return "", tr(tab.fullRev)
	}
	from, to := shortHash(tab.from), shortHash(tab.to)
	if tab.from == zeroHash {
		from = tr("空树")
	}
	if tab.worktree {
		to = tr("工作区快照 · ") + tab.openedAt.Format("15:04:05")
	}
	return from, to
}

func (a *app) fileTabBar(t *repoTab) {
	c := ui.Current()
	if len(t.fileTabs) == 0 {
		return
	}
	// 同一文件的两侧各开一个标签页时，标签要能分开：只有这时才在名字前说侧。
	samePaths := map[string]int{}
	for _, tab := range t.fileTabs {
		samePaths[tab.file.path]++
	}
	primaryLabel := tr("提交历史")
	if t.sourceMode {
		primaryLabel = tr("源码")
	}
	labels := []string{primaryLabel}
	for _, tab := range t.fileTabs {
		name := filepath.Base(tab.file.path)
		if tab.blameView {
			name += " (" + tr("行追溯") + ")"
		} else if tab.fullFile {
			name += " (" + tr(tab.fullRev) + ")"
		} else if tab.file.side != sideNone && samePaths[tab.file.path] > 1 {
			name = fileSideTitle(tab.file.side) + " " + name
		}
		labels = append(labels, name)
	}

	ui.Row().Key(fmt.Sprintf("file-tabs-%d", t.id)).
		Style(s.Padding(0, 12), s.Align(s.Center), s.NoShrink(true), s.BorderColor(s.Palette.
			Border), s.BorderWidth(0, 0, 1, 0)).
		Children(func() {
			// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
			if t.fileTabsScroll == nil {
				t.fileTabsScroll = ui.NewScrollState()
			}
			ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.MinWidth(0), s.Height(40)).Key("file-tab-scroll").
				Scrollbars(false).
				TrackScroll(t.fileTabsScroll).
				OnScroll(func(ev ui.ScrollEvent) bool {
					if ev.DY == 0 || ev.DX != 0 || (ev.Mods != 0 && ev.Mods != ui.Shift) {
						return false
					}
					scroll := t.fileTabsScroll
					if ev.Precise {
						t.fileTabsScrollTarget = max(0, min(scroll.X()+ev.DY, scroll.MaxX()))
						scroll.ScrollTo(t.fileTabsScrollTarget, 0)
					} else {
						if !scroll.Scrolling() {
							t.fileTabsScrollTarget = scroll.X()
						}
						t.fileTabsScrollTarget = max(0, min(t.fileTabsScrollTarget+ev.DY, scroll.MaxX()))
						scroll.ScrollTo(t.fileTabsScrollTarget, 0, ui.Smooth)
					}
					return true
				}).
				Children(func() {
					contentTabSig := ui.NewSignal(t.contentTab)
					ui.Watch(contentTabSig.Get, func(value, prev int) {
						if value == prev {
							return
						}
						t.contentTab = value
						if value == 0 && !a.hasInspectDiff(t) {
							t.diffSidebarPinned = false
						}
						a.updateWindowPage()
					})
					tabs := ui.TabsBase(contentTabSig)
					tabs.List.Key("file-tab-choices")
					selected := t.contentTab
					// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
					tabs.List.Style(s.Gap(4)).Children(func() {
						// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						for i, label := range labels {
							// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
							// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
							item := tabs.Tab().Style(s.Padding(6, 8)).Style(s.Gap(4)).Style(s.Align(s.Center)).Style(s.MaxWidth(280)).Style(s.Radius(4)).Style(s.TextColor(s.Palette.TextMuted)).Style(colorMotion())
							if i > 0 && i-1 < len(t.fileTabs) {
								fileIdx := i - 1
								tab := t.fileTabs[fileIdx]
								_, to := tab.labels()
								item.Label(label + " · " + to).Tooltip(tab.file.path + " · " + to)
								item.ContextMenu(func(m *ui.Menu) {
									fullPath := repoFilePath(t.path, tab.file.path, true)
									// TODO(mygo 1.0): this handler changes action, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
									m.Item(tr("关闭")).Shortcut(commandModifier(), ui.KeyW).OnClick(func() {
										a.closeFileTab(t, fileIdx)
									})
									if len(t.fileTabs) > 1 {
										m.Item(tr("关闭其他")).OnClick(func() {
											a.closeOtherFileTabs(t, fileIdx)
										})
									}
									if fileIdx < len(t.fileTabs)-1 {
										m.Item(tr("关闭右侧标签页")).OnClick(func() {
											a.closeRightFileTabs(t, fileIdx)
										})
									}
									m.Item(tr("全部关闭")).OnClick(func() {
										a.closeAllFileTabs(t)
									})

									m.Separator()

									m.Item(tr("复制相对路径")).OnClick(func() {
										copyFilePath(t.path, tab.file.path, 0)
									})
									m.Item(absolutePathMenuLabel(t.path)).OnClick(func() {
										copyFilePath(t.path, tab.file.path, ui.Alt)
									})

									m.Separator()

									if t.query.filePath == "" {
										m.Item(tr("查看文件历史")).OnClick(func() {
											a.openFileHistoryForTab(t, tab)
										})
									}
									// 容器里的文件没有本机外部编辑器或访达位置。
									if isDockerRepoPath(t.path) {
										a.dockerTerminalMenu(m, t.path)
										return
									}
									m.Item(a.openEditorMenuLabelForContext(tab.worktree || (tab.fullFile && tab.fullRev == "worktree") || (tab.blameView && tab.blame != nil && tab.blame.target == ""))).OnClick(func() {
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
								})
							} else if i == 0 {
								if len(t.fileTabs) > 0 {
									item.ContextMenu(func(m *ui.Menu) {
										m.Item(tr("关闭全部文件标签页")).OnClick(func() {
											a.closeAllFileTabs(t)
										})
									})
								}
							}
							if i == t.contentTab {
								item.Style(s.TextColor(s.Palette.Text))
								if t.revealFileTab || t.shownFileTab != selected {
									item.ScrollIntoView(ui.ScrollIntoViewOptions{})
								}
							} else {
								item.Style(s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(0.6)), s.TextColor(s.Palette.Text)))
							}
							item.Children(func() {
								if i == t.contentTab {
									fileTabIndicator(t)
								}
								ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0))
								if i > 0 && i-1 < len(t.fileTabs) {
									fileIdx := i - 1
									id := t.fileTabs[fileIdx].id
									closeIconButton(fmt.Sprintf("close-file-tab-%d", id), tr("关闭标签页")).OnClick(func() {
										a.closeFileTab(t, fileIdx)
									})
								}
							})
						}
					})
					t.revealFileTab = false
					t.shownFileTab = selected
				})
		})
}

func (a *app) fileTabPane(t *repoTab, tab *fileDiffTab) {
	c := ui.Current()
	if tab.evicted {
		a.restoreFileTab(t, tab)
	}
	if tab.blameView {
		a.blameTabPane(t, tab)
		return
	}
	if tab.fullFile {
		a.fullFileTabPane(t, tab)
		return
	}
	fileIdx := -1
	if tab.from == t.diffFrom && tab.to == t.diffTo && tab.worktree == t.worktree {
		for i, f := range t.compareFiles {
			if f.rowKey() == tab.file.rowKey() {
				fileIdx = i
				break
			}
		}
	}
	ui.Column().Key(fmt.Sprintf("file-tab-%d-%d", t.id, tab.id)).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			paneIconButton("back-to-history", a.fileTabBackLabel(t), iconBack).OnClick(func() {
				a.returnToPrimaryContent(t)
			})
			pathBreadcrumb("file-tab-path", tab.file.fullPath())
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if fileIdx >= 0 && len(t.compareFiles) > 1 {
				ui.Textf("%d / %d", fileIdx+1, len(t.compareFiles)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Button(tr("上一文件")).Key("prev-file").Disabled(fileIdx <= 0).Style(s.NoShrink(true)).OnClick(func() {
					a.openFileTabAt(t, fileIdx-1)
				})
				ui.Button(tr("下一文件")).Key("next-file").Disabled(fileIdx >= len(t.compareFiles)-1).Style(s.NoShrink(true)).OnClick(func() {
					a.openFileTabAt(t, fileIdx+1)
				})
			}
			copy := iconButton("copy-tab-path", tr("复制路径"), iconCopy).Tooltip(copyPathTip())
			copy.OnClick(func() {
				copyFilePath(t.path, tab.file.path, ui.Current().Modifiers())
			})
			ui.Box().Style(s.Grow(1))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if tab.imageDiff != nil {
				a.imageDiffControls(tab.id, tab.imageDiff, &tab.imageViewMode, &tab.imageFitActual)
			} else {
				a.diffLayoutToggle()
				// TODO(mygo 1.0): .Radius(c.Theme().Radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
				tabIgnoreBtn := ui.ButtonBase().Key(fmt.Sprintf("tab-diff-ignore-whitespace-%d", tab.id)).Style(s.Height(24), s.Padding(0, 8), s.Radius(c.Theme().Radius), s.Cursor(s.CursorPointer), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Label(tr("忽略空白")).Disabled(tab.source == nil).Tooltip(tr("忽略空白字符改动")).Style(colorMotion())
				if tab.ignoreWhitespace {
					// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					tabIgnoreBtn.Style(s.Background(s.Palette.Accent.Alpha(0.16))).Style(s.TextColor(s.Palette.Accent)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.4)))
				} else {
					// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					tabIgnoreBtn.Style(s.Background(s.Palette.Surface)).Style(s.TextColor(s.Palette.TextMuted)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				}
				tabIgnoreBtn.Children(func() {
					ui.Text(tr("忽略空白")).Style(s.FontSize(12), s.SingleLine(true))
				})
				// TODO(mygo 1.0): this handler changes tab.ignoreWhitespace, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				tabIgnoreBtn.OnClick(func() {
					tab.ignoreWhitespace = !tab.ignoreWhitespace
					a.reloadFileTab(t, tab)
				})
				if tab.diff != nil || tab.simple != nil {
					findTip := "在 Diff 中查找 (⌘F)"
					if runtime.GOOS != "darwin" {
						findTip = "在 Diff 中查找 (Ctrl+F)"
					}
					paneIconButton(fmt.Sprintf("tab-find-in-diff-%d", tab.id), tr("在 Diff 中查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
						a.openFileTabFind(tab)
					})
				}
			}
		})
		from, to := tab.labels()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if tab.imageDiff == nil {
			ui.Row().Style(s.Padding(0, 12, 8, 12), s.Gap(12), s.NoShrink(true)).Children(func() {
				ui.Text(tr("原版本 · ")+from).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true)).Tooltip(hashHex(tab.from))
				ui.Text(tr("新版本 · ")+to).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true)).Tooltip(hashHex(tab.to))
			})
		}
		if tab.focusContent {
			tab.focusContent = false
			if tab.diff != nil {
				tab.diff.Focus()
			}
		}
		a.fileDiffContent(tab.diff, tab.simple, tab.imageDiff, tab.note, false, tab.imageViewMode, tab.imageFitActual)
	})
}

func (a *app) reloadFileTab(t *repoTab, tab *fileDiffTab) {
	if tab == nil || tab.source == nil {
		return
	}
	tab.loadGen++
	gen, source, f, ignoreWhitespace := tab.loadGen, tab.source, tab.file, tab.ignoreWhitespace
	tab.note = "正在读取改动…"
	tab.diff, tab.simple, tab.imageDiff = nil, nil, nil
	tab.contentVer++
	a.updateWindowPage()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		prepared, err := source.prepareData(ctx, f.path, ignoreWhitespace && f.status != "A" && f.status != "D")
		a.post(func() {
			if t.closed || tab.closed || tab.loadGen != gen {
				return
			}
			if err != nil {
				tab.note = err.Error()
				tab.diff, tab.simple, tab.imageDiff = nil, nil, nil
				tab.contentVer++
				a.updateWindowPage()
				return
			}
			tab.diff, tab.simple, tab.imageDiff, tab.note = prepared.materialize()
			tab.contentVer++
			a.updateWindowPage()
		})
	}()
}

func (a *app) openFullFileTab(t *repoTab, filePath, rev, revLabel string) {
	a.openFullFileTabAtLine(t, filePath, rev, revLabel, 0)
}

func (a *app) openFullFileTabAtLine(t *repoTab, filePath, rev, revLabel string, line int) {
	defer a.updateWindowPage()
	if t == nil || filePath == "" {
		return
	}
	for i, tab := range t.fileTabs {
		if tab.fullFile && tab.file.path == filePath && tab.fullRev == revLabel {
			t.contentTab = i + 1
			t.revealFileTab = true
			tab.focusContent = true
			if line > 0 {
				tab.pendingLine = line
				if !tab.evicted && tab.fullContent.Buffer != nil {
					tab.applyPendingLine()
				}
			}
			if tab.evicted {
				a.restoreFileTab(t, tab)
			}
			return
		}
	}
	t.nextFileTabID++
	f := fileChange{path: filePath}
	newTab := &fileDiffTab{
		id:           t.nextFileTabID,
		file:         f,
		fullFile:     true,
		fullRev:      revLabel,
		fullRevRef:   rev,
		pendingLine:  line,
		focusContent: true,
		openedAt:     time.Now(),
		note:         "正在读取文件…",
	}
	t.fileTabs = append(t.fileTabs, newTab)
	t.contentTab = len(t.fileTabs)
	t.revealFileTab = true

	repoPath := t.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var content []byte
		var note string
		var err error
		if rev == "" || rev == "worktree" {
			content, note, err = readWorktreeFile(ctx, repoPath, filePath)
		} else {
			content, note, err = readBlob(ctx, repoPath, rev, filePath)
		}
		if err != nil {
			note = err.Error()
		}
		var imgInfo *imageInfo
		var state editor.State
		if isImageFile(filePath) && len(content) > 0 && err == nil && note == "" {
			imgInfo, err = decodeImageInfo(content, filePath)
			if err != nil {
				note = fmt.Sprintf("图片解码失败：%v", err)
			}
		} else if err == nil && note == "" {
			buf := editor.NewBuffer(string(content))
			buf.SetLanguage(editor.LanguageFor(filePath))
			state = editor.State{
				Buffer:   buf,
				ReadOnly: true,
				Label:    filePath + " (" + revLabel + ")",
			}
		}
		a.post(func() {
			if t.closed || newTab.closed {
				return
			}
			newTab.fullContent = state
			newTab.fullImage = imgInfo
			newTab.note = note
			newTab.contentVer++
			newTab.applyPendingLine()
			a.trimInactiveHistory()
			a.updateWindowPage()
		})
	}()
}

func (a *app) fullFileTabPane(t *repoTab, tab *fileDiffTab) {
	c := ui.Current()
	theme := c.Theme()
	ui.Column().Key(fmt.Sprintf("full-file-tab-%d-%d", t.id, tab.id)).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			paneIconButton("back-to-history-full", a.fileTabBackLabel(t), iconBack).OnClick(func() {
				a.returnToPrimaryContent(t)
			})
			ui.Icon(iconFileText).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
			pathBreadcrumb("file-tab-path", tab.file.fullPath())
			ui.Text("· "+tr(tab.fullRev)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			copy := iconButton("copy-tab-path-full", tr("复制路径"), iconCopy).Tooltip(copyPathTip())
			copy.OnClick(func() {
				copyFilePath(t.path, tab.file.path, ui.Current().Modifiers())
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if tab.fullImage != nil {
				ui.Box().Style(s.Grow(1))
				fitLabel := "自适应"
				fitTip := "当前自适应窗口，点击切换至 1:1 实际尺寸"
				if tab.imageFitActual {
					fitLabel = "1:1 尺寸"
					fitTip = "当前 1:1 实际尺寸，点击切换至自适应缩放"
				}
				// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
				fitBtn := ui.ButtonBase().Key(fmt.Sprintf("full-img-fit-%d", tab.id)).Style(s.Height(24), s.Padding(0, 8), s.Radius(theme.Radius), s.Cursor(s.CursorPointer), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Label(tr(fitLabel)).Tooltip(tr(fitTip)).Style(colorMotion())
				if tab.imageFitActual {
					// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					fitBtn.Style(s.Background(s.Palette.Accent.Alpha(0.16))).Style(s.TextColor(s.Palette.Accent)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.4)))
				} else {
					// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					fitBtn.Style(s.Background(s.Palette.Surface)).Style(s.TextColor(s.Palette.TextMuted)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				}
				fitBtn.Children(func() {
					ui.Text(tr(fitLabel)).Style(s.FontSize(12), s.SingleLine(true))
				})
				// TODO(mygo 1.0): this handler changes tab.imageFitActual, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				fitBtn.OnClick(func() {
					tab.imageFitActual = !tab.imageFitActual
				})
			} else if tab.fullContent.Buffer != nil {
				ui.Box().Style(s.Grow(1))
				blameBtn := ui.ButtonBase().Key(fmt.Sprintf("tab-open-blame-%d", tab.id)).
					Style(s.Height(24), s.Padding(0, 8), s.Radius(theme.Radius), s.Cursor(s.CursorPointer), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center),
						s.Background(s.Palette.Surface), s.TextColor(s.Palette.TextMuted),
						s.BorderWidth(1), s.BorderColor(s.Palette.Border),
						s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))).
					Label(tr("行追溯")).Tooltip(tr("切换到行追溯视图")).Style(colorMotion())
				blameBtn.Children(func() {
					ui.Text(tr("行追溯")).Style(s.FontSize(12), s.SingleLine(true))
				})
				blameBtn.OnClick(func() {
					rev := tab.fullRevRef
					if rev == "worktree" {
						rev = ""
					}
					a.openBlameTab(t, rev, tab.file.path, 0)
				})
				findTip := "在文件中查找 (⌘F)"
				if runtime.GOOS != "darwin" {
					findTip = "在文件中查找 (Ctrl+F)"
				}
				paneIconButton(fmt.Sprintf("tab-find-in-file-%d", tab.id), tr("在文件中查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
					a.openFileTabFind(tab)
				})
			}
		})
		if tab.fullImage != nil {
			a.imageSingleView(tab.fullImage, tab.file.path, tab.imageFitActual)
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if tab.note != "" && tab.fullContent.Buffer == nil {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(trMessage(tab.note)).Style(s.TextColor(s.Palette.TextMuted))
			})
			return
		}
		tab.fullContent.Font.Family = a.effectiveMonoFont()
		tab.fullContent.Label = tab.file.path + " (" + tr(tab.fullRev) + ")"
		tab.fullContent.RenderFindBar = renderFindBar
		tab.fullContent.Bindings = []editor.Binding{{Key: ui.KeyEscape, Command: editor.NoCommand}}
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		ed := editor.View(&tab.fullContent).Key(fmt.Sprintf("full-editor-%d", tab.id)).Style(s.Grow(1)).Style(s.MinHeight(0))
		if tab.focusContent {
			tab.focusContent = false
			ed.Focus()
		}
	})
}

func (a *app) openFileTabFind(ft *fileDiffTab) {
	if ft == nil {
		return
	}
	if ft.blameView && ft.blame != nil {
		a.openBlameFind(ft.blame)
		return
	}
	if ft.fullFile {
		if ft.fullContent.Buffer != nil {
			ft.fullContent.Run(editor.Find)
		}
	} else {
		if ft.diff != nil {
			ft.diff.Run(editor.Find)
		} else if ft.simple != nil {
			ft.simple.new.Run(editor.Find)
		}
	}
}
