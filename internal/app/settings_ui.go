package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 设置页读起来是一摞卡片：卡片自己带着标题、边框和底色，行与行用一条往底色里
// 褪过的细线分开。一行的形状固定——名字和说明在左，改它的控件在右。卡片的分组、
// 行距和字号跟着另一个应用 snapover 的设置页走，两边的设置页因此是同一种手感。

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
		return 156
	}
	return 220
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
			Style(s.Padding(0)).Style(s.Gap(0)).Style(s.Radius(12)).Style(s.Background(s.Palette.Background)).
			Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Style(s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 30, Spread: 0, Color: s.RGBA(0, 0, 0, 0.3)})).Label(tr(title))
		if tall > 0 {
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			panel.Style(s.Height(min(max(0, h-32), tall)))
		}
		a.observeModelChanges(panel)
		panel.Children(func() {
			ui.Row().Key("header").Style(s.Padding(12, 16), s.Gap(12), s.Align(s.Center), s.NoShrink(true), s.BorderColor(s.Palette.
				Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(tr(title)).Style(s.FontSize(14), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0))
				closeIconButton("dialog-close", tr("关闭对话框")).Disabled(busy).OnClick(func() {
					a.closeSettings(false)
				})
			})
			scrollKey := fmt.Sprintf("body-%d", *page)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if sidebar {
				ui.Row().Key("settings-shell").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
					ui.Column().Key("settings-nav").Role(ui.RoleTabList).FocusGroup(ui.Vertical).Label(tr("设置")).Style(s.Width(168), s.NoShrink(true), s.Height(s.Fill), s.Padding(12, 10), s.Gap(2), s.BorderColor(s.Palette.
						Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
						for idx := range items {
							a.settingsNavButton(items, idx, page, true)
						}
					})
					ui.Column().Key("settings-main").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
						if banner != nil {
							banner()
						}
						ui.ScrollView().Key(scrollKey).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
							ui.Column().Key("settings-page").Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
								content()
							})
						})
					})
				})
			} else {
				ui.Row().Key("settings-nav-compact").Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Label(tr("设置")).Style(s.Width(s.Fill), s.Wrap(true), s.Padding(8, 12), s.Gap(4), s.NoShrink(true), s.BorderColor(s.Palette.
					Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					for idx := range items {
						a.settingsNavButton(items, idx, page, false)
					}
				})
				if banner != nil {
					banner()
				}
				ui.ScrollView().Key(scrollKey).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Key("settings-page").Style(s.Width(s.Fill), s.Padding(12), s.Gap(12)).Children(func() {
						content()
					})
				})
			}
			ui.Row().Key("footer").Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.Justify(s.End), s.NoShrink(true), s.BorderColor(s.Palette.
				Border), s.BorderWidth(1, 0, 0, 0)).Children(footer)
		})
	})
}

func (a *app) settingsNavButton(items []settingsNavItem, idx int, page *int, fullWidth bool) {
	item := items[idx]

	active := *page == item.page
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
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		btn.Style(s.Width(s.Fill)).Style(s.Padding(8, 10)).Style(s.Gap(8))
	} else {
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		btn.Style(s.Padding(6, 10)).Style(s.Gap(6))
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if active {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Style(s.Background(s.Palette.Accent.Alpha(0.12)))
	} else {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	fg := s.Palette.Text
	iconFg := s.Palette.TextMuted
	if active {
		fg = s.Palette.Accent
		iconFg = s.Palette.Accent
	}
	btn.Children(func() {
		if fullWidth {
			ui.Icon(item.icon).Style(s.Width(15), s.Height(15), s.TextColor(iconFg), s.NoShrink(true))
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
	// TODO(mygo 1.0): .Background(t.Border.Mix(t.Surface, 0.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(1), s.NoShrink(true), s.Width(s.Fill), s.Background(t.Border.Mix(t.Surface, 0.7)))
}

// settingsSection groups settings that belong together on one card, titled
// inside it: the title is the card's own first row, so a section reads as one
// thing instead of a small caption over a box.
func settingsSection(key, title string, rows ...func()) {
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Radius(12), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text(tr(title)).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Padding(12, 16))
		settingsCardDivider()
		for i, row := range rows {
			if i > 0 {
				settingsCardDivider()
			}
			row()
		}
	})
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
