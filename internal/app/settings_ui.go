package app

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 设置页沿用 Xylring 自己的纸感双层表面：左侧导航落在 sidebarBg 上，角隅带极淡的
// 同心年轮水印；右侧内容落在 canvasBg 画布上，卡片用 cardBg 浮起。主题与视图布局
// 直接以微缩预览卡呈现，不必展开下拉菜单就能看出差别。

// settingsControlWidth is how much room a row leaves for its control: enough
// for a menu's chosen value, less on a narrow window that has less to give.
func settingsControlWidth() float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	if w := c.Size().Peek().Width; w < 620 {
		return 142
	}
	return 176
}

// settingsInputWidth is how much room an inline text input takes on the right
// of a setting row.
func settingsInputWidth() float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	if w := c.Size().Peek().Width; w < 620 {
		return 172
	}
	return 320
}

// TODO(mygo 1.0): ui.Element is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type settingsNavItem struct {
	page   int
	key    string
	label  string
	icon   *ui.SVG
	dirty  bool
	handle *ui.Element
}

// settingsDialog lays out the settings modal with a pinned left sidebar on
// desktop widths and a wrapping pill bar on narrow windows, keeping the right
// content scrollable and the dialog height stable across page switches.
func (a *app) settingsDialog(title string, width, tall float32, busy bool, page *int, items []settingsNavItem, banner, content, footer func()) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	size := c.Size().Peek()
	w, h := size.Width, size.Height

	panelW := min(width, max(0, w-32))
	sidebar := panelW >= 580
	visible := ui.NewSignal(true)
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open {
			a.closeSettings(false)
			if a.settings.open {
				visible.Set(true)
			}
		}
	})
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep visible in a *ui.Signal and pass it
	ui.DialogBase(visible, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Style(s.Width(panelW)).Style(s.MaxHeight(max(0, h-32))).
			Style(s.Padding(0)).Style(s.Gap(0)).Style(s.Radius(14)).Style(s.Background(s.Palette.Background)).
			Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Style(s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 38, Spread: 0, Color: s.RGBA(0, 0, 0, 0.28)})).Label(tr(title))
		if tall > 0 {
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			panel.Style(s.Height(min(max(0, h-32), tall)))
		}
		a.observeModelChanges(panel)
		t := c.Theme()
		pal := paletteForTheme(t)
		panel.Children(func() {
			ui.Row().Key("header").Style(s.Padding(12, 16), s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Background(pal.canvasBg), s.BorderColor(s.Palette.
				Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Box().Style(s.Width(24), s.Height(24), s.Radius(7), s.Background(s.Palette.Accent.Alpha(0.11)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					ui.Icon(iconTreeRings).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Accent))
				})
				ui.Text(tr(title)).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
				closeIconButton("dialog-close", tr("关闭对话框")).Disabled(busy).OnClick(func() {
					a.closeSettings(false)
				})
			})
			scrollKey := fmt.Sprintf("body-%d", *page)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if sidebar {
				ui.Row().Key("settings-shell").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
					nav := ui.Column().Key("settings-nav").Role(ui.RoleTabList).FocusGroup(ui.Vertical).Label(tr("设置")).Style(s.Width(174), s.NoShrink(true), s.Height(s.Fill), s.Padding(12, 10), s.Gap(3), s.Background(pal.sidebarBg), s.Overflow(s.Clip), s.BorderColor(s.Palette.
						Border), s.BorderWidth(0, 1, 0, 0))
					nav.Draw(func(p *ui.Painter, r ui.Rect) {
						drawSettingsRingWatermark(p, r, t)
					})
					nav.Children(func() {
						for idx := range items {
							a.settingsNavButton(items, idx, page, true)
						}
					})
					ui.Column().Key("settings-main").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill), s.Background(pal.canvasBg)).Children(func() {
						if banner != nil {
							banner()
						}
						ui.ScrollView().Key(scrollKey).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
							ui.Column().Key("settings-page").Style(s.Width(s.Fill), s.Padding(16), s.Gap(14)).Children(func() {
								content()
							})
						})
					})
				})
			} else {
				ui.Row().Key("settings-nav-compact").Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Label(tr("设置")).Style(s.Width(s.Fill), s.Wrap(true), s.Padding(8, 12), s.Gap(4), s.NoShrink(true), s.Background(pal.sidebarBg), s.BorderColor(s.Palette.
					Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					for idx := range items {
						a.settingsNavButton(items, idx, page, false)
					}
				})
				ui.Column().Key("settings-main-compact").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(pal.canvasBg)).Children(func() {
					if banner != nil {
						banner()
					}
					ui.ScrollView().Key(scrollKey).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
						ui.Column().Key("settings-page").Style(s.Width(s.Fill), s.Padding(12), s.Gap(12)).Children(func() {
							content()
						})
					})
				})
			}
			if footer != nil {
				ui.Row().Key("footer").Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.Justify(s.End), s.NoShrink(true), s.Background(pal.canvasBg), s.BorderColor(s.Palette.
					Border), s.BorderWidth(1, 0, 0, 0)).Children(footer)
			}
		})
	})
}

func (a *app) settingsNavButton(items []settingsNavItem, idx int, page *int, fullWidth bool) {
	item := items[idx]

	active := *page == item.page
	c := ui.Current()
	t := c.Theme()
	pal := paletteForTheme(t)
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	btn := ui.ButtonBase().Key(item.key).Role(ui.RoleTab).Label(tr(item.label)).AccessSelected(active).Style(s.Align(s.Center), s.Radius(8), s.Cursor(s.CursorPointer)).Style(colorMotion())
	if item.handle != nil {
		if active && a.settingsNavFocus {
			btn.AutoFocus()
		}
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		btn.Ref(item.handle)
	}
	if fullWidth {
		btn.Style(s.Width(s.Fill)).Style(s.Padding(8, 10)).Style(s.Gap(8))
	} else {
		btn.Style(s.Padding(6, 10)).Style(s.Gap(6))
	}
	if active {
		btn.Style(s.Background(pal.pillActiveBg), s.BorderWidth(1), s.BorderColor(t.Border.Mix(t.Accent, 0.28)))
		if !t.Dark {
			btn.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(0, 0, 0, 0.06)}))
		}
	} else {
		btn.Style(s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, 0)), s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	fg := s.Palette.Text
	iconFg := s.Palette.TextMuted
	if active {
		fg = s.Palette.Text
		iconFg = s.Palette.Accent
	}
	navHovered := ui.NewSignal(false)
	btn.OnHover(navHovered.Set)
	btn.Children(func() {
		if fullWidth {
			renderActionIcon(item.icon, 16, iconFg, navHovered.Peek)
		}
		txt := ui.Text(tr(item.label)).Style(s.FontSize(13), s.TextColor(fg), s.SingleLine(true))
		if active {
			// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
			txt.Style(s.FontWeight(600))
		}
		if fullWidth {
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
			txt.Style(s.Grow(1)).Style(s.MinWidth(0))
		}
		if item.dirty {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent), s.NoShrink(true))
		}
	})
	selectIndex := func(target int) {
		if len(items) == 0 {
			return
		}
		target = (target%len(items) + len(items)) % len(items)
		*page = items[target].page
		a.settingsNavFocus = true
		a.updateWindowPage()
	}
	// TODO(mygo 1.0): this handler changes *page, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	btn.OnClick(func() {
		*page = item.page
		a.settingsNavFocus = true
		a.updateWindowPage()
	})
	// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
	for _, key := range []ui.Key{ui.KeyDown, ui.KeyRight} {
		btn.OnShortcut(0, key, func() { selectIndex(idx + 1) })
	}
	for _, key := range []ui.Key{ui.KeyUp, ui.KeyLeft} {
		btn.OnShortcut(0, key, func() { selectIndex(idx - 1) })
	}
	btn.OnShortcut(0, ui.KeyHome, func() { selectIndex(0) }).
		OnShortcut(0, ui.KeyEnd, func() { selectIndex(len(items) - 1) })
}

func settingsName(label string) {
	ui.Text(tr(label)).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(s.Palette.Text))
}

func settingsDetail(text string) {
	ui.Text(trMessage(text)).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
}

// settingsCardDivider separates the rows of a card. The card's own border
// already outlines the group, so the lines between rows sit most of the way
// toward the card's background and leave the row names the heaviest thing in it.
func settingsCardDivider() {
	c := ui.Current()
	t := c.Theme()
	pal := paletteForTheme(t)
	ui.Box().Style(s.Height(1), s.NoShrink(true), s.Width(s.Fill), s.Background(t.Border.Mix(pal.cardBg, 0.68)))
}

// settingsSection groups settings that belong together on one card, titled
// inside it: the title is the card's own first row, so a section reads as one
// thing instead of a small caption over a box.
func settingsSection(key, title string, rows ...func()) {
	c := ui.Current()
	pal := paletteForTheme(c.Theme())
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Radius(12), s.Background(pal.cardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text(tr(title)).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Padding(11, 16))
		settingsCardDivider()
		for i, row := range rows {
			if i > 0 {
				settingsCardDivider()
			}
			row()
		}
	})
}

// drawSettingsRingWatermark paints subtle concentric tree rings anchored in the
// lower-left corner of the settings sidebar — Xylring's quiet studio signature.
func drawSettingsRingWatermark(p *ui.Painter, r ui.Rect, t *ui.Theme) {
	if r.W < 40 || r.H < 120 {
		return
	}
	cx := r.X + r.W*0.18
	cy := r.Y + r.H - 28
	alpha := float32(0.11)
	if t.Dark {
		alpha = 0.08
	}
	ink := t.TextMuted.Mix(s.Hex("#9A6B42"), 0.4).Alpha(alpha)
	p.Clip(r, 0, func() {
		for ring := 1; ring <= 8; ring++ {
			baseR := float64(ring) * 19.0
			var path ui.Path
			const steps = 48
			for i := 0; i <= steps; i++ {
				ang := float64(i) * (2 * math.Pi / steps)
				// Gentle organic wobble so the curves read as tree rings, not a bullseye.
				wobble := 1.0 + 0.035*math.Sin(ang*3+float64(ring)*0.7) + 0.02*math.Cos(ang*5-float64(ring)*0.4)
				px := cx + float32(baseR*wobble*math.Cos(ang))
				py := cy + float32(baseR*wobble*math.Sin(ang))
				if i == 0 {
					path.MoveTo(px, py)
				} else {
					path.LineTo(px, py)
				}
			}
			stroke := float32(1.0)
			if ring%3 == 0 {
				stroke = 1.4
			}
			p.StrokePath(&path, stroke, ink)
		}
	})
}

// settingsThemeSwatchRow renders a palette preset group as miniature Xylring
// window cards so users can see each paper/ink mood before clicking.
func settingsThemeSwatchRow(key, label, selectedID string, presets []themePalette, choose func(string)) {
	c := ui.Current()
	t := c.Theme()
	compact := c.Size().Peek().Width < 620
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Padding(11, 16), s.Gap(9)).Children(func() {
		settingsName(label)
		if compact {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				for i := 0; i < len(presets); i += 2 {
					end := min(i+2, len(presets))
					ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						for _, preset := range presets[i:end] {
							themeSwatchCard(key+"-"+preset.id, preset, selectedID == preset.id, t, choose)
						}
					})
				}
			})
		} else {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				for _, preset := range presets {
					themeSwatchCard(key+"-"+preset.id, preset, selectedID == preset.id, t, choose)
				}
			})
		}
	})
}

func themeSwatchCard(key string, preset themePalette, active bool, t *ui.Theme, choose func(string)) {
	pal := paletteForTheme(t)
	borderCol := t.Border
	if active {
		borderCol = t.Accent
	}
	cardBg := pal.canvasBg
	if active {
		cardBg = pal.cardBg
	}
	card := ui.ButtonBase().Key(key).Role(ui.RoleRadio).Label(tr(preset.label)).AccessSelected(active).
		Style(s.Grow(1), s.MinWidth(0), s.Padding(6), s.Radius(10), s.Cursor(s.CursorPointer),
			s.Background(cardBg), s.BorderWidth(1.5), s.BorderColor(borderCol)).
		Style(colorMotion())
	if !active {
		card.Style(s.Hover(s.BorderColor(t.TextMuted.Alpha(0.6))))
	}
	if active {
		card.Style(s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1.5, Color: t.Accent.Alpha(0.2)}))
	}
	card.OnClick(func() { choose(preset.id) })
	card.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			preview := ui.Box().Style(s.Width(s.Fill), s.Height(46), s.Radius(6), s.Overflow(s.Clip))
			preview.Draw(func(p *ui.Painter, r ui.Rect) {
				// Miniature Xylring window: sidebar + canvas + commit graph card.
				p.Fill(r, preset.canvasBg, 5)
				sbW := r.W * 0.27
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: sbW, H: r.H}, preset.sidebarBg, 0)
				p.Line(r.X+sbW, r.Y, r.X+sbW, r.Y+r.H, 1, preset.border)
				// Active item inside miniature sidebar.
				p.Fill(ui.Rect{X: r.X + 4, Y: r.Y + 8, W: sbW - 8, H: 7}, preset.activeRowBg, 2)
				p.Fill(ui.Rect{X: r.X + 4, Y: r.Y + 19, W: sbW - 10, H: 4}, preset.textMuted.Alpha(0.32), 2)
				p.Fill(ui.Rect{X: r.X + 4, Y: r.Y + 27, W: sbW - 14, H: 4}, preset.textMuted.Alpha(0.22), 2)
				// Miniature card & git graph lanes on right.
				gx := r.X + sbW + 10
				cardR := ui.Rect{X: r.X + sbW + 5, Y: r.Y + 5, W: r.W - sbW - 10, H: r.H - 10}
				p.Fill(cardR, preset.cardBg, 4)
				p.Line(gx+3, cardR.Y+7, gx+3, cardR.Y+cardR.H-7, 1.3, t.Accent.Alpha(0.75))
				p.Fill(ui.Rect{X: gx + 0.5, Y: cardR.Y + 6, W: 5, H: 5}, t.Accent, 2.5)
				p.Fill(ui.Rect{X: gx + 0.5, Y: cardR.Y + 15.5, W: 5, H: 5}, s.Hex("#22C55E"), 2.5)
				p.Fill(ui.Rect{X: gx + 0.5, Y: cardR.Y + 25, W: 5, H: 5}, s.Hex("#F59E0B"), 2.5)
				// Mock commit subject lines.
				lineW := max(12, cardR.W-20)
				p.Fill(ui.Rect{X: gx + 10, Y: cardR.Y + 7, W: lineW * 0.85, H: 3}, preset.text.Alpha(0.72), 1.5)
				p.Fill(ui.Rect{X: gx + 10, Y: cardR.Y + 16.5, W: lineW * 0.65, H: 3}, preset.textMuted.Alpha(0.6), 1.5)
				p.Fill(ui.Rect{X: gx + 10, Y: cardR.Y + 26, W: lineW * 0.5, H: 3}, preset.textMuted.Alpha(0.45), 1.5)
				// Subtle outer border for the mini window frame.
				p.Border(r, preset.border.Alpha(0.95), 1, 5)
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(4)).Children(func() {
				if active {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent), s.NoShrink(true))
				}
				labelCol := s.Palette.TextMuted
				weight := 500
				if active {
					labelCol = s.Palette.Text
					weight = 600
				}
				ui.Text(tr(preset.label)).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(labelCol), s.SingleLine(true))
			})
		})
	})
}

// settingsPreviewChoiceRow renders a layout choice as side-by-side miniature
// diagrams instead of hiding the options inside a dropdown menu.
func settingsPreviewChoiceRow(key, label, value string, options []configOption, drawThumb func(*ui.Painter, ui.Rect, string, *ui.Theme, themePalette, bool), choose func(string)) {
	c := ui.Current()
	t := c.Theme()
	pal := paletteForTheme(t)
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Padding(11, 16), s.Gap(9)).Children(func() {
		settingsName(label)
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			for _, opt := range options {
				active := value == opt.value
				borderCol := t.Border
				if active {
					borderCol = t.Accent
				}
				cardBg := pal.canvasBg
				if active {
					cardBg = pal.cardBg
				}
				card := ui.ButtonBase().Key(key+"-"+opt.value).Role(ui.RoleRadio).Label(tr(opt.label)).AccessSelected(active).
					Style(s.Grow(1), s.MinWidth(0), s.Padding(6), s.Radius(10), s.Cursor(s.CursorPointer),
						s.Background(cardBg), s.BorderWidth(1.5), s.BorderColor(borderCol)).
					Style(colorMotion())
				if !active {
					card.Style(s.Hover(s.BorderColor(t.TextMuted.Alpha(0.6))))
				}
				if active {
					card.Style(s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1.5, Color: t.Accent.Alpha(0.2)}))
				}
				val := opt.value
				card.OnClick(func() { choose(val) })
				card.Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						thumb := ui.Box().Style(s.Width(s.Fill), s.Height(46), s.Radius(6), s.Overflow(s.Clip))
						thumb.Draw(func(p *ui.Painter, r ui.Rect) {
							drawThumb(p, r, val, t, pal, active)
						})
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(4)).Children(func() {
							if active {
								ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent), s.NoShrink(true))
							}
							txtCol := s.Palette.TextMuted
							weight := 500
							if active {
								txtCol = s.Palette.Text
								weight = 600
							}
							ui.Text(tr(opt.label)).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(txtCol), s.SingleLine(true))
						})
					})
				})
			}
		})
	})
}

// settingsSegmentedRow lays out a short mutually exclusive choice as a tactile
// pill bar instead of hiding the options inside a dropdown menu.
func (a *app) settingsSegmentedRow(key, label, value string, options []configOption, choose func(string)) {
	c := ui.Current()
	t := c.Theme()
	pal := paletteForTheme(t)
	settingsRow(key, func() {
		settingsName(label)
	}, func() {
		ui.Row().Key(key+"-seg").Role(ui.RoleRadioGroup).Label(tr(label)).Style(s.Padding(2), s.Gap(2), s.Radius(8),
			s.Background(pal.canvasBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			for _, opt := range options {
				active := value == opt.value
				btn := ui.ButtonBase().Key(key+"-"+opt.value).Role(ui.RoleRadio).Label(tr(opt.label)).AccessSelected(active).
					Style(s.Padding(4, 10), s.Radius(6), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center)).
					Style(colorMotion())
				if active {
					btn.Style(s.Background(pal.pillActiveBg), s.BorderWidth(1), s.BorderColor(t.Border.Mix(t.Accent, 0.25)))
					if !t.Dark {
						btn.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: s.RGBA(0, 0, 0, 0.08)}))
					}
				} else {
					btn.Style(s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, 0)), s.Hover(s.Background(s.Palette.SurfaceHover)))
				}
				val := opt.value
				btn.OnClick(func() {
					choose(val)
					a.updateWindowPage()
				})
				btn.Children(func() {
					txtCol := s.Palette.TextMuted
					weight := 500
					if active {
						txtCol = s.Palette.Text
						weight = 600
					}
					ui.Text(tr(opt.label)).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(txtCol), s.SingleLine(true))
				})
			}
		})
	})
}

func drawThumbFrame(p *ui.Painter, r ui.Rect, pal themePalette) {
	p.Fill(r, pal.cardBg, 5)
	p.Border(r, pal.border.Alpha(0.75), 1, 5)
}

func drawThumbRefs(p *ui.Painter, r ui.Rect, val string, t *ui.Theme, pal themePalette, active bool) {
	drawThumbFrame(p, r, pal)
	accent := t.Accent
	muted := pal.textMuted.Alpha(0.45)
	pillCol := accent.Alpha(0.22)
	if !active {
		pillCol = pal.textMuted.Alpha(0.22)
	}
	if val == "1" {
		// Inline refs inside subject column.
		gx := r.X + 16
		p.Line(gx, r.Y+6, gx, r.Y+r.H-6, 1.5, accent.Alpha(0.7))
		for i, dy := range []float32{10, 20, 30} {
			p.Fill(ui.Rect{X: gx - 2.5, Y: r.Y + dy - 2.5, W: 5, H: 5}, accent, 2.5)
			tx := gx + 10
			if i == 0 {
				p.Fill(ui.Rect{X: tx, Y: r.Y + dy - 3.5, W: 24, H: 7}, pillCol, 2.5)
				tx += 28
			}
			p.Fill(ui.Rect{X: tx, Y: r.Y + dy - 1.5, W: max(18, r.X+r.W-tx-14), H: 3}, muted, 1.5)
		}
		return
	}
	// Separate refs column to the left of the graph.
	gx := r.X + 42
	p.Line(gx, r.Y+6, gx, r.Y+r.H-6, 1.5, accent.Alpha(0.7))
	p.Line(gx-8, r.Y+4, gx-8, r.Y+r.H-4, 1, pal.border.Alpha(0.5))
	for i, dy := range []float32{10, 20, 30} {
		if i == 0 {
			p.Fill(ui.Rect{X: r.X + 8, Y: r.Y + dy - 3.5, W: 22, H: 7}, pillCol, 2.5)
		}
		p.Fill(ui.Rect{X: gx - 2.5, Y: r.Y + dy - 2.5, W: 5, H: 5}, accent, 2.5)
		p.Fill(ui.Rect{X: gx + 10, Y: r.Y + dy - 1.5, W: max(18, r.X+r.W-gx-24), H: 3}, muted, 1.5)
	}
}

func drawThumbDiffLayout(p *ui.Painter, r ui.Rect, val string, _ *ui.Theme, pal themePalette, _ bool) {
	drawThumbFrame(p, r, pal)
	delBg := s.Hex("#EF4444").Alpha(0.22)
	delBar := s.Hex("#EF4444").Alpha(0.65)
	addBg := s.Hex("#22C55E").Alpha(0.22)
	addBar := s.Hex("#22C55E").Alpha(0.65)
	muted := pal.textMuted.Alpha(0.35)
	if val == "0" {
		// Side-by-side split diff.
		mid := r.X + r.W/2
		p.Line(mid, r.Y+4, mid, r.Y+r.H-4, 1, pal.border.Alpha(0.8))
		// Left deleted block
		p.Fill(ui.Rect{X: r.X + 6, Y: r.Y + 12, W: r.W/2 - 12, H: 14}, delBg, 2)
		p.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 7, W: r.W/2 - 28, H: 2.5}, muted, 1.2)
		p.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 15, W: r.W/2 - 22, H: 2.5}, delBar, 1.2)
		p.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 21, W: r.W/2 - 30, H: 2.5}, delBar, 1.2)
		p.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 30, W: r.W/2 - 26, H: 2.5}, muted, 1.2)
		// Right added block
		p.Fill(ui.Rect{X: mid + 6, Y: r.Y + 12, W: r.W/2 - 12, H: 14}, addBg, 2)
		p.Fill(ui.Rect{X: mid + 10, Y: r.Y + 7, W: r.W/2 - 28, H: 2.5}, muted, 1.2)
		p.Fill(ui.Rect{X: mid + 10, Y: r.Y + 15, W: r.W/2 - 20, H: 2.5}, addBar, 1.2)
		p.Fill(ui.Rect{X: mid + 10, Y: r.Y + 21, W: r.W/2 - 26, H: 2.5}, addBar, 1.2)
		p.Fill(ui.Rect{X: mid + 10, Y: r.Y + 30, W: r.W/2 - 26, H: 2.5}, muted, 1.2)
		return
	}
	// Unified stacked diff.
	p.Fill(ui.Rect{X: r.X + 8, Y: r.Y + 6, W: r.W - 16, H: 2.5}, muted, 1.2)
	p.Fill(ui.Rect{X: r.X + 6, Y: r.Y + 11, W: r.W - 12, H: 8}, delBg, 2)
	p.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 14, W: r.W * 0.56, H: 2.5}, delBar, 1.2)
	p.Fill(ui.Rect{X: r.X + 6, Y: r.Y + 21, W: r.W - 12, H: 8}, addBg, 2)
	p.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 24, W: r.W * 0.68, H: 2.5}, addBar, 1.2)
	p.Fill(ui.Rect{X: r.X + 8, Y: r.Y + 32, W: r.W * 0.48, H: 2.5}, muted, 1.2)
}

func drawThumbFileView(p *ui.Painter, r ui.Rect, val string, t *ui.Theme, pal themePalette, _ bool) {
	drawThumbFrame(p, r, pal)
	muted := pal.textMuted.Alpha(0.45)
	folder := t.Accent.Alpha(0.65)
	if val == "0" {
		// Flat file list.
		for i, dy := range []float32{9, 19, 29} {
			w := r.W * 0.58
			if i == 1 {
				w = r.W * 0.42
			}
			p.Fill(ui.Rect{X: r.X + 10, Y: r.Y + dy - 2, W: 4, H: 4}, muted, 1)
			p.Fill(ui.Rect{X: r.X + 18, Y: r.Y + dy - 1.5, W: w, H: 3}, muted, 1.5)
		}
		return
	}
	// Indented directory tree.
	p.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 7, W: 6, H: 4.5}, folder, 1)
	p.Fill(ui.Rect{X: r.X + 20, Y: r.Y + 8, W: r.W * 0.3, H: 3}, pal.text.Alpha(0.6), 1.5)
	p.Line(r.X+13, r.Y+13, r.X+13, r.Y+30, 1, pal.border)
	p.Line(r.X+13, r.Y+19, r.X+20, r.Y+19, 1, pal.border)
	p.Line(r.X+13, r.Y+29, r.X+20, r.Y+29, 1, pal.border)
	p.Fill(ui.Rect{X: r.X + 22, Y: r.Y + 17.5, W: r.W * 0.46, H: 3}, muted, 1.5)
	p.Fill(ui.Rect{X: r.X + 22, Y: r.Y + 27.5, W: r.W * 0.38, H: 3}, muted, 1.5)
}

// settingsRow lays out one setting, the shape every row of a card has: its
// name and details on the left, its control on the right.
func settingsRow(key string, left, right func()) {
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Padding(11, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(left)
		ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(right)
	})
}

// settingsSwitch paints a switch on the row that is one, at the row's right
// edge, in the theme's colors and at the place the row reserved for it.
func settingsSwitch(p *ui.Painter, r ui.Rect, pos float32, t *ui.Theme, disabled bool) {
	const trackW, trackH, inset float32 = 34, 20, 2
	track := ui.Rect{X: r.X + r.W - 16 - trackW, Y: r.Y + (r.H-trackH)/2, W: trackW, H: trackH}
	angle := float32(0.15)
	if t.Dark {
		angle = 0.25
	}
	trackColor := t.Border.Mix(t.Text, angle).Mix(t.Accent, pos)
	knobD := trackH - 2*inset
	knob := ui.Rect{X: track.X + inset + pos*(trackW-knobD-2*inset), Y: track.Y + inset, W: knobD, H: knobD}
	shadow := s.RGBA(0, 0, 0, 0.25)
	if disabled {
		trackColor, shadow = trackColor.Alpha(0.5), s.RGBA(0, 0, 0, 0.1)
	}
	p.Fill(track, trackColor, trackH/2)
	p.Shadow(knob, knobD/2, 0, 1, 2, 0, shadow)
	p.Fill(knob, s.RGB(255, 255, 255), knobD/2)
}

// settingsSwitchRow is a setting that is on or off: the whole row is the
// switch, so a click or Space anywhere on it changes the value.
func settingsSwitchRow(key, label, detail string, value *bool, disabled bool, onChange func()) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	valueSignal := draftSignal(value)
	row := ui.SwitchBase(valueSignal).Key(key).Label(tr(label)).Style(s.Width(s.Fill), s.Padding(11, 16), s.Gap(12), s.Align(s.Center), s.Cursor(s.CursorPointer)).
		Disabled(disabled).Style(colorMotion())
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if !disabled {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	row.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4), s.Padding(0, 46, 0, 0)).Children(func() {
			settingsName(label)
			if detail != "" {
				settingsDetail(detail)
			}
		})
	})
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	pos := ui.AnimateTo(func() float32 { return boolFloat(valueSignal.Get()) }, ui.Animation{Duration: motionColor, Ease: ui.EaseOut})
	row.DrawOver(func(p *ui.Painter, r ui.Rect) { settingsSwitch(p, r, pos.Peek(), t, disabled) })
	if onChange != nil {
		row.OnChange(func() { *value = valueSignal.Peek(); onChange() })
	}
}

// settingsChoice is a setting's menu: the row names the setting, and the menu
// shows the value chosen for it.
func settingsChoice(key, label, value string, options []configOption, choose func(string)) ui.Element {
	optionLabel := func(label string) string {
		if label == "关闭" && englishUI.Load() {
			return "Off"
		}
		return tr(label)
	}
	selected := value
	for _, o := range options {
		if o.value == value {
			selected = optionLabel(o.label)
		}
	}
	if selected == "" {
		selected = tr("未设置")
	}
	// TODO(mygo 1.0): .Width(settingsControlWidth()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	btn := ui.MenuButton(selected, func(m *ui.Menu) {
		for _, o := range options {
			m.Item(optionLabel(o.label)).Checked(value == o.value).OnClick(func() {
				choose(o.value)
			})
		}
	}).Key(key).
		Label(tr(label)).Style(s.NoShrink(true), s.Width(settingsControlWidth()))
	return btn
}

// settingsChoiceRow is a setting chosen from a menu rather than typed.
func (a *app) settingsChoiceRow(key, label, detail, value string, options []configOption, choose func(string)) {
	settingsRow(key, func() {
		settingsName(label)
		if detail != "" {
			settingsDetail(detail)
		}
	}, func() {
		settingsChoice(key+"-menu", label, value, options, func(choice string) {
			choose(choice)
			a.updateWindowPage()
		})
	})
}

func boolFloat(v bool) float32 {
	if v {
		return 1
	}
	return 0
}
