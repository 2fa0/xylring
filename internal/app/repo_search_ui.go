package app

import (
	"context"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type repoSearchState struct {
	open     *ui.Signal[bool]
	repo     *ui.Signal[string]
	query    *ui.Signal[string]
	matches  *ui.Signal[[]repoSearchMatch]
	busy     *ui.Signal[bool]
	searched *ui.Signal[bool]
	errText  *ui.Signal[string]
	gen      int
	cancel   context.CancelFunc
}

func (p *repoSearchState) cancelSearch() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
}

func (a *app) openRepoSearch(tab *repoTab) {
	if tab == nil || tab.unavailable {
		return
	}
	p := a.ensureRepoSearch()
	p.cancelSearch()
	p.gen++
	p.repo.Set(tab.path)
	p.query.Set("")
	p.matches.Set(nil)
	p.errText.Set("")
	p.busy.Set(false)
	p.searched.Set(false)
	p.open.Set(true)
}

func (a *app) runRepoSearch() {
	p := a.ensureRepoSearch()
	p.cancelSearch()
	p.gen++
	q := p.query.Peek()
	p.matches.Set(nil)
	p.errText.Set("")
	p.searched.Set(false)
	if q == "" {
		p.busy.Set(false)
		return
	}
	gen := p.gen
	repo := p.repo.Peek()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	p.cancel = cancel
	p.busy.Set(true)
	go func() {
		defer cancel()
		matches, err := searchRepoContent(ctx, repo, q, "", 200)
		a.post(func() {
			if p.gen != gen {
				return
			}
			p.cancel = nil
			p.busy.Set(false)
			if err != nil {
				p.matches.Set(nil)
				p.searched.Set(false)
				p.errText.Set(err.Error())
				return
			}
			p.searched.Set(true)
			p.matches.Set(matches)
		})
	}()
}

func (a *app) repoSearchModal() {
	p := a.ensureRepoSearch()
	ui.Watch(p.open.Get, func(on, _ bool) {
		if !on {
			p.cancelSearch()
			p.gen++
			p.busy.Set(false)
		}
	})
	size := ui.Current().Size()
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("repo-search-modal").Style(
			s.Width(func() float32 { return min(720, max(0, size.Get().Width-32)) }),
			s.Height(func() float32 { return min(520, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("搜索仓库内容"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(10, 14), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.TextInputBase(p.query).Placeholder(tr("输入关键字并按回车搜索…")).OnChange(func() {
					p.cancelSearch()
					p.gen++
					p.busy.Set(false)
					p.searched.Set(false)
					p.errText.Set("")
					p.matches.Set(nil)
				}).OnSubmit(func() {
					a.runRepoSearch()
				}).Key("repo-search-input").AutoFocus().Style(s.Grow(1))
				ui.Button(tr("搜索")).Key("repo-search-run").Disabled(p.busy).OnClick(func() {
					a.runRepoSearch()
				})
				closeIconButton("repo-search-close", tr("关闭对话框")).OnClick(func() {
					p.cancelSearch()
					p.gen++
					p.busy.Set(false)
					p.open.Set(false)
				})
			})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(8, 12)).Children(func() {
				ui.Show(func() bool { return p.busy.Get() }, func() {
					busyBlock("repo-search-loading", tr("正在搜索…"), "")
				})
				ui.Show(func() bool { return !p.busy.Get() && p.errText.Get() != "" }, func() {
					ui.Text(func() string { return trMessage(p.errText.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
				ui.Show(func() bool {
					return !p.busy.Get() && p.errText.Get() == "" && p.searched.Get() && len(p.matches.Get()) == 0
				}, func() {
					emptyHint("repo-search-empty", emptyHintProps{Title: tr("没有匹配结果")})
				})
				ui.Show(func() bool {
					return !p.busy.Get() && p.errText.Get() == "" && len(p.matches.Get()) > 0
				}, func() {
					ui.For(p.matches, func(m repoSearchMatch) string { return fmt.Sprintf("%s:%d", m.Path, m.Line) }, func(m repoSearchMatch) {
						match := m
						ui.ButtonBase().Style(
							s.Width(s.Fill), s.Padding(6, 8), s.Gap(8), s.Radius(6),
							s.Align(s.Center), s.Cursor(s.CursorPointer),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
						).OnClick(func() {
							p.open.Set(false)
							if t := a.tabByPath(p.repo.Peek()); t != nil {
								if t.sourceMode && t.contentTab == 0 {
									a.jumpToSourceFile(t, match.Path, match.Line, true)
									return
								}
								a.openFullFileTabAtLine(t, match.Path, "worktree", "工作区", match.Line)
							}
						}).Children(func() {
							ui.Text(fmt.Sprintf("%s:%d", match.Path, match.Line)).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.Accent), s.NoShrink(true))
							ui.Text(match.Text).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						})
					})
				})
			})
		})
	})
}
