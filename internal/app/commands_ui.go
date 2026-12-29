package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type paletteNavItem struct {
	id      string
	enabled bool
}

func resolvePaletteSelection(items []paletteNavItem, currentID string) string {
	if currentID != "" {
		for _, it := range items {
			if it.id == currentID && it.enabled {
				return currentID
			}
		}
	}
	for _, it := range items {
		if it.enabled {
			return it.id
		}
	}
	return ""
}

func stepPaletteSelection(items []paletteNavItem, currentID string, delta int) string {
	if len(items) == 0 || delta == 0 {
		return ""
	}
	cur := -1
	for i, it := range items {
		if it.id == currentID && it.enabled {
			cur = i
			break
		}
	}
	if cur < 0 {
		if delta > 0 {
			for _, it := range items {
				if it.enabled {
					return it.id
				}
			}
		} else {
			for i := len(items) - 1; i >= 0; i-- {
				if items[i].enabled {
					return items[i].id
				}
			}
		}
		return ""
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	for i := cur + step; i >= 0 && i < len(items); i += step {
		if items[i].enabled {
			return items[i].id
		}
	}
	return currentID
}

type commandPaletteState struct {
	open      *ui.Signal[bool]
	query     *ui.Signal[string]
	selected  *ui.Signal[string]
	sheetOpen *ui.Signal[bool]
	input     *ui.TextInputElement
	rowEls    map[string]ui.Element
}

func (a *app) openCommandPalette() {
	p := a.ensureCommandPalette()
	p.query.Set("")
	cmds := filterCommands(a.appCommands(), "")
	nav := make([]paletteNavItem, len(cmds))
	for i, cmd := range cmds {
		nav[i] = paletteNavItem{id: cmd.id, enabled: cmd.enabled == nil || cmd.enabled(a)}
	}
	p.selected.Set(resolvePaletteSelection(nav, ""))
	p.open.Set(true)
}

func (a *app) openShortcutsSheet() {
	a.ensureCommandPalette().sheetOpen.Set(true)
}

func (a *app) commandPaletteModal() {
	p := a.ensureCommandPalette()
	size := ui.Current().Size()
	currentItems := func(q string) ([]appCommand, []paletteNavItem) {
		cmds := filterCommands(a.appCommands(), q)
		nav := make([]paletteNavItem, len(cmds))
		for i, cmd := range cmds {
			nav[i] = paletteNavItem{id: cmd.id, enabled: cmd.enabled == nil || cmd.enabled(a)}
		}
		return cmds, nav
	}
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("command-palette-modal").Style(
			s.Width(func() float32 { return min(560, max(0, size.Get().Width-32)) }),
			s.MaxHeight(func() float32 { return min(480, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("命令面板"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(10, 14), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				input := ui.TextInputBase(p.query)
				p.input = input
				input.Placeholder(tr("搜索命令…")).OnTextKey(func(k ui.TextKey) bool {
					if input.Composing() || k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyDown, ui.KeyUp:
						delta := 1
						if k.Key == ui.KeyUp {
							delta = -1
						}
						_, nav := currentItems(p.query.Peek())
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
					cmds, nav := currentItems(p.query.Peek())
					sel := resolvePaletteSelection(nav, p.selected.Peek())
					for _, cmd := range cmds {
						if cmd.id == sel && (cmd.enabled == nil || cmd.enabled(a)) {
							p.open.Set(false)
							cmd.run(a)
							return
						}
					}
				}).Key("command-palette-input").AutoFocus().Style(s.Grow(1))
				closeIconButton("command-palette-close", tr("关闭对话框")).OnClick(func() {
					p.open.Set(false)
				})
			})
			ui.ScrollView().Key("command-palette-list").Style(s.Grow(1), s.MinHeight(0), s.MaxHeight(380), s.Padding(6, 8)).Children(func() {
				ui.Watch(func() string {
					_, nav := currentItems(p.query.Get())
					return resolvePaletteSelection(nav, p.selected.Get())
				}, func(next, _ string) {
					if next != p.selected.Peek() {
						p.selected.Set(next)
					}
				})
				ui.Dynamic(func() {
					cmds, _ := currentItems(p.query.Get())
					p.rowEls = make(map[string]ui.Element, len(cmds))
					if len(cmds) == 0 {
						emptyHint("command-palette-empty", emptyHintProps{Title: tr("没有匹配的命令")})
						return
					}
					for _, item := range cmds {
						cmd := item
						enabled := cmd.enabled == nil || cmd.enabled(a)
						row := ui.ButtonBase().Key("cmd-"+cmd.id).Disabled(!enabled).Style(
							s.Width(s.Fill), s.Padding(8, 10), s.Gap(8), s.Radius(6),
							s.Align(s.Center), s.Cursor(s.CursorPointer),
							s.Background(func() s.Color {
								if enabled && p.selected.Get() == cmd.id {
									return s.Palette.Accent.Alpha(0.14)
								}
								return s.Color{}
							}),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
						).OnClick(func() {
							if !enabled {
								return
							}
							p.open.Set(false)
							cmd.run(a)
						})
						p.rowEls[cmd.id] = row
						row.Children(func() {
							ui.Text(tr(cmd.label)).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
							if cmd.group != "" {
								ui.Text(tr(cmd.group)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							}
							if sc := formatShortcutDisplay(cmd.shortcut); sc != "" {
								kbdHint("cmd-kbd-"+cmd.id, sc)
							}
						})
					}
				})
			})
		})
	})
}

func (a *app) shortcutsSheetModal() {
	p := a.ensureCommandPalette()
	size := ui.Current().Size()
	ui.DialogBase(p.sheetOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("shortcuts-sheet-modal").Style(
			s.Width(func() float32 { return min(520, max(0, size.Get().Width-32)) }),
			s.MaxHeight(func() float32 { return min(520, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("快捷键速查"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("快捷键速查")).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
				closeIconButton("shortcuts-sheet-close", tr("关闭对话框")).OnClick(func() {
					p.sheetOpen.Set(false)
				})
			})
			ui.ScrollView().Key("shortcuts-sheet-list").Style(s.Grow(1), s.MinHeight(0), s.Padding(10, 16)).Children(func() {
				for _, item := range a.appCommands() {
					if item.shortcut == "" {
						continue
					}
					ui.Row().Style(s.Width(s.Fill), s.Padding(6, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(tr(item.label)).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0))
						kbdHint("sheet-kbd-"+item.id, formatShortcutDisplay(item.shortcut))
					})
				}
			})
		})
	})
}
