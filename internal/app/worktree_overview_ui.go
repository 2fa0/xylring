package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type worktreeOverviewState struct {
	open     *ui.Signal[bool]
	entries  *ui.Signal[[]worktreeOverviewEntry]
	overlaps *ui.Signal[[]worktreeOverlap]
	busy     *ui.Signal[bool]
}

func (a *app) openWorktreeOverview() {
	p := a.ensureWorktreeOverview()
	var paths []string
	for _, t := range a.tabs {
		if t != nil && t.path != "" {
			paths = append(paths, t.path)
		}
	}
	p.busy.Set(true)
	p.entries.Set(nil)
	p.overlaps.Set(nil)
	p.open.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		entries, overlaps := collectWorktreeOverview(ctx, paths)
		a.post(func() {
			p.busy.Set(false)
			p.entries.Set(entries)
			p.overlaps.Set(overlaps)
		})
	}()
}

func (a *app) worktreeOverviewModal() {
	p := a.ensureWorktreeOverview()
	size := ui.Current().Size()
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("worktree-overview-modal").Style(
			s.Width(func() float32 { return min(720, max(0, size.Get().Width-32)) }),
			s.Height(func() float32 { return min(520, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("工作树总览"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("工作树总览")).Style(s.FontSize(14), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0))
				closeIconButton("worktree-overview-close", tr("关闭对话框")).OnClick(func() {
					p.open.Set(false)
				})
			})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(12, 16), s.Gap(10)).Children(func() {
				ui.Show(func() bool { return p.busy.Get() }, func() {
					busyBlock("wt-overview-loading", tr("正在刷新工作树状态…"), "")
				})
				ui.Show(func() bool { return len(p.overlaps.Get()) > 0 }, func() {
					ui.Text(tr("重叠修改文件")).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning))
					ui.For(p.overlaps, func(o worktreeOverlap) string { return o.File + "\x00" + strings.Join(o.Worktrees, "\x00") }, func(o worktreeOverlap) {
						ui.Text(fmt.Sprintf("%s (%d)", o.File, len(o.Worktrees))).Style(s.Font(currentMonoFont()), s.FontSize(11), s.TextColor(s.Palette.Warning)).Tooltip(strings.Join(o.Worktrees, "\n"))
					})
				})
				ui.Show(func() bool { return len(p.entries.Get()) > 0 }, func() {
					ui.For(p.entries, func(e worktreeOverviewEntry) string { return e.Path }, func(e worktreeOverviewEntry) {
						ui.Row().Style(s.Width(s.Fill), s.Padding(6, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(e.Path).Style(s.Font(currentMonoFont()), s.FontSize(11), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(e.Path)
							if e.Unavailable {
								ui.Text(tr("不可用")).Style(s.FontSize(11), s.TextColor(s.Palette.Danger), s.NoShrink(true)).Tooltip(e.Err)
							} else {
								ui.Text(fmt.Sprintf("%s · %d", e.Branch, len(e.DirtyFiles))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							}
						})
					})
				})
			})
		})
	})
}
