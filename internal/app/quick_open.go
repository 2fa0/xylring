package app

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type quickOpenState struct {
	open     *ui.Signal[bool]
	repo     *ui.Signal[string]
	query    *ui.Signal[string]
	selected *ui.Signal[string]
	files    *ui.Signal[[]string]
	busy     *ui.Signal[bool]
	errText  *ui.Signal[string]
	input    *ui.TextInputElement
	rowEls   map[string]ui.Element
	gen      int
}

func listRepoFiles(ctx context.Context, dir string) ([]string, error) {
	out, err := runGitLimit(ctx, dir, 8<<20, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) > 0 {
			files = append(files, string(rec))
		}
	}
	slices.Sort(files)
	return files, nil
}

func filterRepoFiles(files []string, rawQuery string, limit int) []string {
	pathQuery, _ := parseFileJumpTarget(rawQuery)
	q := strings.ToLower(strings.TrimSpace(pathQuery))
	if limit <= 0 {
		limit = 80
	}
	var exact, prefix, substr []string
	for _, f := range files {
		if q == "" {
			substr = append(substr, f)
			if len(substr) >= limit {
				break
			}
			continue
		}
		lf := strings.ToLower(f)
		switch {
		case lf == q:
			exact = append(exact, f)
		case strings.HasPrefix(lf, q) || strings.Contains(lf, "/"+q):
			prefix = append(prefix, f)
		case strings.Contains(lf, q):
			substr = append(substr, f)
		}
	}
	out := make([]string, 0, min(limit, len(exact)+len(prefix)+len(substr)))
	for _, list := range [][]string{exact, prefix, substr} {
		for _, f := range list {
			out = append(out, f)
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func (a *app) openQuickOpen(tab *repoTab) {
	if tab == nil || tab.unavailable {
		return
	}
	p := a.ensureQuickOpen()
	p.gen++
	gen := p.gen
	repo := tab.path
	p.repo.Set(repo)
	p.query.Set("")
	p.selected.Set("")
	p.files.Set(nil)
	p.errText.Set("")
	p.busy.Set(true)
	p.open.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		files, err := listRepoFiles(ctx, repo)
		a.post(func() {
			if p.gen != gen {
				return
			}
			p.busy.Set(false)
			if err != nil {
				p.errText.Set(err.Error())
				return
			}
			p.files.Set(files)
		})
	}()
}

func (a *app) quickOpenModal() {
	p := a.ensureQuickOpen()
	size := ui.Current().Size()
	currentMatches := func(files []string, raw string) ([]string, []paletteNavItem) {
		var matches []string
		if a.reviewModeV2 {
			matches = quickOpenMatchesForTab(a.tabByPath(p.repo.Peek()), files, raw, 80)
		} else {
			matches = filterRepoFiles(files, raw, 80)
		}
		nav := make([]paletteNavItem, len(matches))
		for i, fp := range matches {
			nav[i] = paletteNavItem{id: fp, enabled: true}
		}
		return matches, nav
	}
	jump := func(filePath string, line int) {
		p.open.Set(false)
		if t := a.tabByPath(p.repo.Peek()); t != nil {
			if a.reviewModeV2 {
				a.openQuickOpenFileInReview(t, filePath, line)
				return
			}
			if t.sourceMode && t.contentTab == 0 {
				a.jumpToSourceFile(t, filePath, line, true)
				return
			}
			a.openFullFileTabAtLine(t, filePath, "worktree", "工作区", line)
		}
	}
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("quick-open-modal").Style(
			s.Width(func() float32 { return min(580, max(0, size.Get().Width-32)) }),
			s.MaxHeight(func() float32 { return min(480, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("快速打开文件"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(10, 14), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				input := ui.TextInputBase(p.query)
				p.input = input
				input.Placeholder(tr("输入路径或 path:line，例如 src/main.go:42")).OnTextKey(func(k ui.TextKey) bool {
					if input.Composing() || k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyDown, ui.KeyUp:
						delta := 1
						if k.Key == ui.KeyUp {
							delta = -1
						}
						_, nav := currentMatches(p.files.Peek(), p.query.Peek())
						next := stepPaletteSelection(nav, p.selected.Peek(), delta)
						p.selected.Set(next)
						if el, ok := p.rowEls[next]; ok {
							el.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
						return true
					}
					return false
				}).OnSubmit(func() {
					if input.Composing() {
						return
					}
					raw := p.query.Peek()
					_, line := parseFileJumpTarget(raw)
					_, nav := currentMatches(p.files.Peek(), raw)
					if sel := resolvePaletteSelection(nav, p.selected.Peek()); sel != "" {
						jump(sel, line)
					}
				}).Key("quick-open-input").AutoFocus().Style(s.Grow(1))
				closeIconButton("quick-open-close", tr("关闭对话框")).OnClick(func() {
					p.open.Set(false)
				})
			})
			ui.ScrollView().Key("quick-open-list").Style(s.Grow(1), s.MinHeight(0), s.MaxHeight(380), s.Padding(6, 8)).Children(func() {
				ui.Dynamic(func() {
					if p.busy.Get() && len(p.files.Get()) == 0 {
						p.rowEls = nil
						busyBlock("quick-open-loading", tr("正在列出文件…"), "")
						return
					}
					if errStr := p.errText.Get(); errStr != "" {
						p.rowEls = nil
						ui.Text(trMessage(errStr)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Padding(8))
						return
					}
					raw := p.query.Get()
					_, line := parseFileJumpTarget(raw)
					matches, nav := currentMatches(p.files.Get(), raw)
					sel := resolvePaletteSelection(nav, p.selected.Peek())
					if p.selected.Peek() != sel {
						p.selected.Set(sel)
					}
					p.rowEls = make(map[string]ui.Element, len(matches))
					if len(matches) == 0 {
						emptyHint("quick-open-empty", emptyHintProps{Title: tr("没有匹配的文件")})
						return
					}
					for _, f := range matches {
						fp := f
						row := ui.ButtonBase().Key("qo-"+fp).Style(
							s.Width(s.Fill), s.Padding(6, 10), s.Gap(8), s.Radius(6),
							s.Align(s.Center), s.Cursor(s.CursorPointer),
							s.Background(func() s.Color {
								if p.selected.Get() == fp {
									return s.Palette.Accent.Alpha(0.14)
								}
								return s.Color{}
							}),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
						).OnClick(func() {
							jump(fp, line)
						})
						p.rowEls[fp] = row
						row.Children(func() {
							ui.Text(fp).Style(s.Font(currentMonoFont()), s.FontSize(12), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						})
					}
				})
			})
		})
	})
}
