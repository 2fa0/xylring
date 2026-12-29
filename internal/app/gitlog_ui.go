package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 命令日志面板按打开时的仓库过滤。
type gitLogState struct {
	dir      string
	revision uint64
	open     *ui.Signal[bool]
	entries  *ui.Signal[[]gitCall]
	selected *ui.Signal[uint64]
}

var gitLogView = &gitLogState{
	open:     ui.NewSignal(false),
	entries:  ui.NewSignalFunc([]gitCall(nil), nil),
	selected: ui.NewSignal(uint64(0)),
}

// openGitLog 打开面板。dir 为空时取活动仓库；selectFailure 选中最近一条失败。
func (a *app) openGitLog(dir string, selectFailure bool) {
	a.openGitLogTarget(dir, 0, selectFailure)
}

// openGitLogCall 打开面板并定位到指定的命令记录 ID（并发失败时仍不会跳错）。
func (a *app) openGitLogCall(dir string, callID uint64) {
	a.openGitLogTarget(dir, callID, callID == 0)
}

func (a *app) openGitLogTarget(dir string, callID uint64, selectFailure bool) {
	if dir == "" {
		if t := a.activeTab(); t != nil {
			dir = t.path
		}
	}
	p := gitLogView
	p.dir, p.revision = dir, gitLog.Revision()
	entries := gitLog.Entries(dir)
	var selected uint64
	if callID != 0 {
		for _, call := range entries {
			if call.ID == callID {
				selected = call.ID
				break
			}
		}
	}
	if selected == 0 && selectFailure {
		for _, call := range entries {
			if call.Status == gitCallFailed || call.Status == gitCallCancelled {
				selected = call.ID
				break
			}
		}
	}
	p.entries.Set(entries)
	p.selected.Set(selected)
	p.open.Set(true)
}

func (p *gitLogState) syncEntries() {
	if p == nil || !p.open.Peek() {
		return
	}
	if rev := gitLog.Revision(); rev != p.revision {
		p.revision = rev
		p.entries.Set(gitLog.Entries(p.dir))
	}
}

func (a *app) gitLogModal() {
	size := ui.Current().Size()
	p := gitLogView
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("git-log-modal").Style(
			s.Width(func() float32 { return min(680, max(0, size.Get().Width-32)) }),
			s.Height(func() float32 { return min(560, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("Git 日志"))
		panel.Children(func() {
			ui.Row().Key("header").Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("Git 日志")).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
				ui.Button(tr("清空")).Key("git-log-clear").Disabled(func() bool {
					return len(p.entries.Get()) == 0
				}).OnClick(func() {
					gitLog.Clear()
					p.selected.Set(0)
					p.entries.Set(nil)
				})
				closeIconButton("git-log-close", tr("关闭对话框")).OnClick(func() {
					p.open.Set(false)
				})
			})
			ui.Themed(listTheme()).Key("git-log-list-theme").Style(
				s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(6, 8, 8, 8),
			).Children(func() {
				ui.Show(func() bool { return len(p.entries.Get()) == 0 }, func() {
					emptyHint("git-log-empty", emptyHintProps{Title: tr("没有记录")})
				})
				ui.Show(func() bool { return len(p.entries.Get()) > 0 }, a.gitLogList)
			})
		})
	})
}

// gitLogList 列出这几次调用，最近的一条在上。展开的是选中行：
// 点击、上下键都只有一个落点，不会出现「选中一行、展开另一行」。
func (a *app) gitLogList() {
	p := gitLogView
	list := ui.List(p.entries, func(call gitCall) uint64 { return call.ID }, func(call gitCall, item ui.ListRow) {
		id := call.ID
		liveCall := func() gitCall {
			for _, entry := range p.entries.Get() {
				if entry.ID == id {
					return entry
				}
			}
			return call
		}
		ui.DynamicOn(liveCall, func(current gitCall) {
			a.gitLogRow(current, item)
		})
	}).Select(p.selected).RowLabel(func(call gitCall) string { return call.Command })
	list.Key("git-log-list").Style(s.Grow(1), s.MinHeight(0), s.Gap(2))
}

func (a *app) gitLogRow(call gitCall, item ui.ListRow) {
	// Selected rows are painted by the list itself (listTheme); a stripe of our
	// own would look the same as the choice.
	row := ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(8), s.Align(s.Start))
	color := s.Palette.Text
	switch call.Status {
	case gitCallFailed:
		color = s.Palette.Danger
	case gitCallCancelled:
		color = s.Palette.Warning
	}
	row.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
			ui.Text(call.Command).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(color), s.SingleLine(true), s.MinWidth(0)).Tooltip(call.Command)
			ui.Show(item.Selected, func() { a.gitLogDetails(call) })
		})
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(gitLogDuration(call)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Tooltip(tr("耗时"))
			if label := gitLogExit(call); label != "" {
				ui.Text("·").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Tooltip(tr("退出码"))
			}
		})
	})
}

func gitLogDuration(call gitCall) string {
	if call.Status == gitCallRunning {
		return tr("进行中")
	}
	return fmt.Sprintf("%d ms", call.MS)
}

func gitLogExit(call gitCall) string {
	switch call.Status {
	case gitCallRunning:
		return ""
	case gitCallCancelled:
		return tr("已取消")
	default:
		return fmt.Sprintf("%d", call.Exit)
	}
}

func (a *app) gitLogDetails(call gitCall) {
	a.gitLogOutput(call, "out", tr("输出"), call.Out, call.Stream)
	a.gitLogOutput(call, "err", tr("错误"), call.Err, false)
}

// gitLogOutput 是一段可复制的输出。二进制只说字节数，流式输出干脆不记内容。
func (a *app) gitLogOutput(call gitCall, part, title string, out gitCallOutput, stream bool) {
	c := ui.Current()
	t := c.Theme()
	text := out.Text
	// 只有真有内容可拿的块才配「复制」：字节数和不记录都不值得复制。
	copyable := text != ""
	switch {
	case stream:
		text, copyable = tr("流式输出不记录"), false
	case out.Binary:
		text, copyable = fmt.Sprintf(tr("二进制输出（%d 字节）"), out.Bytes), false
	case text == "":
		return
	case out.Truncated:
		text += "\n" + fmt.Sprintf(tr("已截断，共 %d 字节"), out.Bytes)
	}
	if copyable {
		text = redactGitText(text)
	}
	key := fmt.Sprintf("git-log-%d-%s", call.ID, part)
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
		if copyable {
			copyTextButton(key+"-copy", "复制", text)
		}
	})
	ui.ScrollView().Key(key).Style(s.MaxHeight(160), s.Width(s.Fill), s.Padding(6, 8), s.Radius(t.Radius), s.Background(s.Palette.Background)).Children(func() {
		ui.Text(text).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}
