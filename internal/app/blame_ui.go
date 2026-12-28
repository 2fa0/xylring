package app

import (
	"context"
	"fmt"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type blameOrigin struct {
	repo             string
	target           string
	filePath         string
	line             int
	ignoreWhitespace bool
	followRenames    bool
}

type blameState struct {
	open             *ui.Signal[bool]
	repo             *ui.Signal[string]
	target           *ui.Signal[string]
	filePath         *ui.Signal[string]
	ignoreWhitespace *ui.Signal[bool]
	followRenames    *ui.Signal[bool]
	lines            *ui.Signal[[]blameLine]
	busy             *ui.Signal[bool]
	errText          *ui.Signal[string]
	origin           *ui.Signal[blameOrigin]
	focusLine        *ui.Signal[int]
	gen              int
}

func (a *app) openInlineBlame(repo, target, filePath string, line int) {
	p := a.ensureBlame()
	if p.repo.Peek() != repo || p.target.Peek() != target || p.filePath.Peek() != filePath {
		p.lines.Set(nil)
		p.origin.Set(blameOrigin{})
		p.errText.Set("")
	}
	p.repo.Set(repo)
	p.target.Set(target)
	p.filePath.Set(filePath)
	p.focusLine.Set(line)
	p.open.Set(true)
	a.reloadInlineBlame()
}

func (a *app) returnToBlameOrigin() {
	p := a.ensureBlame()
	o := p.origin.Peek()
	if o.repo == "" || o.filePath == "" {
		return
	}
	if p.repo.Peek() != o.repo || p.target.Peek() != o.target || p.filePath.Peek() != o.filePath {
		p.lines.Set(nil)
	}
	p.repo.Set(o.repo)
	p.target.Set(o.target)
	p.filePath.Set(o.filePath)
	p.ignoreWhitespace.Set(o.ignoreWhitespace)
	p.followRenames.Set(o.followRenames)
	p.focusLine.Set(o.line)
	p.open.Set(true)
	a.reloadInlineBlame()
}

func (a *app) reloadInlineBlame() {
	p := a.ensureBlame()
	p.gen++
	gen := p.gen
	repo := p.repo.Peek()
	target := p.target.Peek()
	filePath := p.filePath.Peek()
	ignoreWS := p.ignoreWhitespace.Peek()
	follow := p.followRenames.Peek()
	p.busy.Set(true)
	p.errText.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		lines, err := queryInlineBlame(ctx, repo, target, filePath, ignoreWS, follow)
		a.post(func() {
			if p.gen != gen {
				return
			}
			p.busy.Set(false)
			if err != nil {
				p.lines.Set(nil)
				p.errText.Set(err.Error())
				return
			}
			p.lines.Set(lines)
		})
	}()
}

func (a *app) inlineBlameModal() {
	p := a.ensureBlame()
	size := ui.Current().Size()
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("inline-blame-modal").Style(
			s.Width(func() float32 { return min(920, max(0, size.Get().Width-32)) }),
			s.Height(func() float32 { return min(620, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("行内 Blame"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(func() string { return tr("行内 Blame") + " · " + p.filePath.Get() }).
					Style(s.FontSize(14), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Checkbox(p.ignoreWhitespace, tr("忽略空白")).Key("blame-ignore-ws").OnChange(func() {
					a.reloadInlineBlame()
				})
				ui.Checkbox(p.followRenames, tr("追踪重命名")).Key("blame-follow-renames").OnChange(func() {
					a.reloadInlineBlame()
				})
				ui.Show(func() bool { return p.origin.Get().filePath != "" }, func() {
					ui.Button(tr("返回原位置")).Key("blame-return-origin").OnClick(func() {
						a.returnToBlameOrigin()
					})
				})
				closeIconButton("blame-close", tr("关闭对话框")).OnClick(func() {
					p.open.Set(false)
				})
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(8, 12), s.Gap(6)).Children(func() {
				ui.Show(func() bool { return p.busy.Get() && len(p.lines.Get()) == 0 }, func() {
					busyBlock("blame-loading", tr("正在读取 Blame…"), "")
				})
				ui.Show(func() bool { return p.errText.Get() != "" }, func() {
					ui.Text(func() string { return trMessage(p.errText.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
				ui.Show(func() bool { return len(p.lines.Get()) > 0 }, func() {
					ui.ScrollView().Key("blame-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
						ui.For(p.lines, func(l blameLine) string { return strconv.Itoa(l.line) + ":" + l.hash }, func(l blameLine) {
							line := l
							curPath := p.filePath.Get()
							focus := p.focusLine.Get()
							renamed := line.origPath != "" && line.origPath != curPath
							bg := s.Transparent
							if focus > 0 && line.line == focus {
								bg = s.Palette.Accent.Alpha(0.14)
							}
							row := ui.Row().Key(fmt.Sprintf("blame-line-%d", line.line)).Style(
								s.Width(s.Fill), s.Padding(1, 6), s.Gap(8), s.Align(s.Center), s.Background(bg),
							)
							row.Children(func() {
								ui.Text(strconv.Itoa(line.line)).Style(s.Width(36), s.Font(currentMonoFont()), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								if line.uncommitted() {
									ui.Text(tr("未提交")).Style(s.Width(72), s.Font(currentMonoFont()), s.FontSize(11), s.TextColor(s.Palette.Warning), s.NoShrink(true))
								} else {
									ui.ButtonBase().Style(s.Width(72), s.Cursor(s.CursorPointer), s.NoShrink(true)).Tooltip(tr("跳转到此提交")).OnClick(func() {
										p.origin.Set(blameOrigin{
											repo:             p.repo.Peek(),
											target:           p.target.Peek(),
											filePath:         p.filePath.Peek(),
											line:             line.line,
											ignoreWhitespace: p.ignoreWhitespace.Peek(),
											followRenames:    p.followRenames.Peek(),
										})
										p.open.Set(false)
										if t := a.tabByPath(p.repo.Peek()); t != nil {
											a.locateRef(t, line.hash)
										}
									}).Children(func() {
										ui.Text(line.shortHash()).Style(s.Font(currentMonoFont()), s.FontSize(11), s.TextColor(s.Palette.Accent))
									})
								}
								meta := line.author
								if line.date != "" {
									meta = fmt.Sprintf("%s · %s", line.author, line.date)
								}
								if renamed {
									meta = fmt.Sprintf("%s (%s)", meta, line.origPath)
								}
								ui.Text(meta).Style(s.Width(210), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true)).Tooltip(meta)
								ui.Text(line.text).Style(s.Font(currentMonoFont()), s.FontSize(12), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
							})
						})
					})
				})
			})
		})
	})
}
