package app

import (
	"context"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type reflogState struct {
	open     *ui.Signal[bool]
	repo     *ui.Signal[string]
	entries  *ui.Signal[[]reflogEntry]
	selKey   *ui.Signal[string]
	selected *ui.Signal[string]
	branch   *ui.Signal[string]
	busy     *ui.Signal[bool]
	errText  *ui.Signal[string]
}

func (a *app) openReflog(tab *repoTab) {
	if tab == nil || tab.unavailable {
		return
	}
	if !isDockerRepoPath(tab.path) && !a.gitReady() {
		a.setBanner(a.git.err, "")
		return
	}
	p := a.ensureReflog()
	repo := tab.path
	p.repo.Set(repo)
	p.entries.Set(nil)
	p.selected.Set("")
	p.branch.Set("")
	p.errText.Set("")
	p.busy.Set(true)
	p.open.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		entries, err := listReflog(ctx, repo, 100)
		a.post(func() {
			if p.repo.Peek() != repo {
				return
			}
			p.busy.Set(false)
			if err != nil {
				p.errText.Set(err.Error())
				return
			}
			p.entries.Set(entries)
			if len(entries) > 0 {
				p.selKey.Set(entries[0].selector + ":" + entries[0].hash)
				p.selected.Set(entries[0].hash)
				p.branch.Set("recover/" + entries[0].shortHash())
			} else {
				p.selKey.Set("")
			}
		})
	}()
}

func (a *app) reflogModal() {
	p := a.ensureReflog()
	size := ui.Current().Size()
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("reflog-modal").Style(
			s.Width(func() float32 { return min(680, max(0, size.Get().Width-32)) }),
			s.Height(func() float32 { return min(540, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("Reflog 找回"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("Reflog 找回")).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
				closeIconButton("reflog-close", tr("关闭对话框")).OnClick(func() {
					p.open.Set(false)
				})
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(10, 16), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return p.busy.Get() && len(p.entries.Get()) == 0 }, func() {
					busyBlock("reflog-loading", tr("正在读取 Reflog…"), "")
				})
				ui.Show(func() bool { return !p.busy.Get() && len(p.entries.Get()) == 0 && p.errText.Get() == "" }, func() {
					emptyHint("reflog-empty", emptyHintProps{
						Title: tr("没有 Reflog 记录"),
						Action: func() {
							ui.Button(tr("刷新")).Key("reflog-refresh-empty").OnClick(func() {
								a.openReflog(a.tabByPath(p.repo.Peek()))
							})
						},
					})
				})
				ui.Show(func() bool { return len(p.entries.Get()) > 0 }, func() {
					ui.Themed(listTheme()).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
						list := ui.List(p.entries, func(e reflogEntry) string { return e.selector + ":" + e.hash }, func(e reflogEntry, item ui.ListRow) {
							ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(e.selector).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								ui.Text(e.shortHash()).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.Accent), s.NoShrink(true))
								ui.Text(e.subject).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).Tooltip(e.summary())
								if !e.when.IsZero() {
									ui.Text(e.when.Format("2006-01-02 15:04")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								}
							})
						}).RowLabel(func(e reflogEntry) string { return e.summary() })
						ui.Watch(p.selKey.Get, func(val, _ string) {
							for _, e := range p.entries.Peek() {
								if e.selector+":"+e.hash == val {
									p.selected.Set(e.hash)
									p.branch.Set("recover/" + e.shortHash())
									break
								}
							}
						})
						list.Select(p.selKey).Key("reflog-list").Style(s.Grow(1), s.MinHeight(0))
					})
				})
				ui.Show(func() bool { return p.errText.Get() != "" }, func() {
					ui.Text(func() string { return trMessage(p.errText.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
			})
			ui.Row().Style(s.Padding(10, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0),
			).Children(func() {
				ui.TextInput(p.branch).Placeholder(tr("新分支名，例如 recover/before-reset")).Key("reflog-branch").Style(s.Grow(1)).Disabled(p.busy)
				ui.PrimaryButton(tr("创建恢复分支")).Key("reflog-create").Disabled(func() bool {
					return p.busy.Get() || p.selected.Get() == "" || p.branch.Get() == ""
				}).OnClick(func() {
					repo, name, hash := p.repo.Peek(), p.branch.Peek(), p.selected.Peek()
					p.busy.Set(true)
					p.errText.Set("")
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer cancel()
						err := createRecoveryBranchFromReflog(ctx, repo, name, hash)
						a.post(func() {
							p.busy.Set(false)
							if err != nil {
								p.errText.Set(err.Error())
								return
							}
							p.open.Set(false)
							a.pendingToast = fmt.Sprintf(tr("已创建恢复分支 %s"), name)
							if t := a.tabByPath(repo); t != nil {
								a.refresh(t)
							}
						})
					}()
				})
			})
		})
	})
}
