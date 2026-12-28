package app

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type reviewInboxState struct {
	open      *ui.Signal[bool]
	repo      *ui.Signal[string]
	branch    *ui.Signal[string]
	base      *ui.Signal[string]
	roundEnd  *ui.Signal[string]
	rewritten *ui.Signal[bool]
	commits   *ui.Signal[[]commit]
	busy      *ui.Signal[bool]
	saving    *ui.Signal[bool]
	errText   *ui.Signal[string]
	gen       int
}

func (a *app) openReviewInbox(tab *repoTab) {
	if tab == nil || tab.unavailable {
		return
	}
	p := a.ensureReviewInbox()
	p.gen++
	gen := p.gen
	repo, branch := tab.path, tab.branch
	p.repo.Set(repo)
	p.branch.Set(branch)
	p.base.Set("")
	p.roundEnd.Set("")
	p.busy.Set(true)
	p.saving.Set(false)
	p.errText.Set("")
	p.rewritten.Set(false)
	p.commits.Set(nil)
	p.open.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cursors, err := loadReviewCursors(defaultReviewInboxPath())
		var snap reviewInboxSnapshot
		if err == nil {
			snap, err = inspectReviewInbox(ctx, repo, branch, cursors)
		}
		a.post(func() {
			if p.gen != gen || p.repo.Peek() != repo || p.branch.Peek() != branch {
				return
			}
			p.busy.Set(false)
			if err != nil {
				p.base.Set("")
				p.roundEnd.Set("")
				p.rewritten.Set(false)
				p.commits.Set(nil)
				p.errText.Set(err.Error())
				return
			}
			p.base.Set(snap.Base)
			p.roundEnd.Set(snap.RoundEnd)
			p.rewritten.Set(snap.Rewritten)
			p.commits.Set(snap.Commits)
		})
	}()
}

func (a *app) reviewInboxModal() {
	p := a.ensureReviewInbox()
	size := ui.Current().Size()
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("review-inbox-modal").Style(
			s.Width(func() float32 { return min(680, max(0, size.Get().Width-32)) }),
			s.Height(func() float32 { return min(520, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("审阅收件箱"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("审阅收件箱")).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
				closeIconButton("review-inbox-close", tr("关闭对话框")).Disabled(p.saving).OnClick(func() {
					if !p.saving.Peek() {
						p.open.Set(false)
					}
				})
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(12, 16), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return p.rewritten.Get() }, func() {
					ui.Text(tr("分支历史已改写，请重新选择基准提交。")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
				})
				ui.Show(func() bool { return p.errText.Get() != "" }, func() {
					ui.Text(func() string { return trMessage(p.errText.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
				ui.Show(func() bool { return p.busy.Get() }, func() {
					busyBlock("review-inbox-loading", tr("正在读取待审提交…"), "")
				})
				ui.Show(func() bool {
					return !p.busy.Get() && p.errText.Get() == "" && len(p.commits.Get()) == 0 && !p.rewritten.Get()
				}, func() {
					emptyHint("review-inbox-empty", emptyHintProps{
						Title: tr("没有新的待审提交"),
						Action: func() {
							ui.Button(tr("刷新")).Key("review-inbox-refresh-empty").OnClick(func() {
								a.openReviewInbox(a.tabByPath(p.repo.Peek()))
							})
						},
					})
				})
				ui.Show(func() bool { return len(p.commits.Get()) > 0 }, func() {
					ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
						ui.For(p.commits, func(c commit) string { return hashHex(c.hash) }, func(c commit) {
							ui.Row().Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(shortHash(c.hash)).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.Accent), s.NoShrink(true))
								ui.Text(c.subject).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
								ui.Text(c.author).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							})
						})
					})
				})
			})
			ui.Row().Style(s.Padding(10, 16), s.Gap(8), s.Justify(s.End), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0),
			).Children(func() {
				ui.PrimaryButton(func() string {
					if p.rewritten.Get() {
						return tr("重置基准到当前提交")
					}
					return tr("标记本轮已审阅")
				}).Key("review-inbox-mark-done").Disabled(func() bool {
					return p.busy.Get() || p.saving.Get() || p.errText.Get() != "" || p.roundEnd.Get() == ""
				}).OnClick(func() {
					if p.busy.Peek() || p.saving.Peek() || p.errText.Peek() != "" || p.roundEnd.Peek() == "" {
						return
					}
					gen := p.gen
					repo, branch, roundEnd := p.repo.Peek(), p.branch.Peek(), p.roundEnd.Peek()
					p.saving.Set(true)
					go func() {
						err := updateReviewCursorFile(defaultReviewInboxPath(), repo, branch, roundEnd)
						a.post(func() {
							if p.gen != gen || p.repo.Peek() != repo || p.branch.Peek() != branch {
								return
							}
							p.saving.Set(false)
							if err != nil {
								p.errText.Set(err.Error())
								return
							}
							p.open.Set(false)
							a.pendingToast = tr("已更新审阅基准")
						})
					}()
				})
			})
		})
	})
}
