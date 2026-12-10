package app

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func boardStatusColor(s boardStatus) style.Color {
	c := ui.Current()
	t := c.Theme()
	switch s {
	case boardTodo:
		return style.Palette.TextMuted
	case boardDoing:
		return style.Palette.Accent
	case boardReview:
		return style.Palette.Warning
	case boardHold:
		if t.Dark {
			return style.Hex("#A396C2")
		}
		return style.Hex("#7E6FA3")
	case boardDone:
		return style.Palette.Success
	default:
		return style.Palette.TextMuted
	}
}

func boardPriorityColor(p boardPriority) style.Color {
	switch p {
	case boardPriorityUrgentImportant:
		return style.Palette.Danger
	case boardPriorityImportant:
		return style.Palette.Accent
	case boardPriorityUrgent:
		return style.Palette.Warning
	default:
		return style.Palette.TextMuted
	}
}

func boardPriorityPill(key string, p boardPriority, fontSize float32) ui.Element {
	col := boardPriorityColor(p)
	// TODO(mygo 1.0): .Background(col.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	pill := ui.Row().Key(key).Style(style.Padding(2, 7), style.Gap(5), style.Radius(4), style.Background(col.Alpha(0.12)), style.Align(style.Center), style.NoShrink(true))
	pill.Children(func() {
		// TODO(mygo 1.0): .Background(col) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(col), style.NoShrink(true))
		// TODO(mygo 1.0): .TextColor(col) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		lbl := ui.Text(tr(boardPriorityLabel(p))).Style(style.FontSize(fontSize), style.TextColor(col), style.SingleLine(true))
		if p == boardPriorityUrgentImportant {
			// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
			lbl.Style(style.FontWeight(600))
		} else {
			// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
			lbl.Style(style.FontWeight(500))
		}
	})
	return pill
}

func sameBoardDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func boardCardDueAppearance(rawDue string, parsed time.Time, state boardDueState) (text, tip string, fg, bg style.Color) {
	now := time.Now()
	if sameBoardDay(parsed, now) {
		text = tr("今天")
	} else if parsed.Year() == now.Year() {
		text = parsed.Format("01-02")
	} else {
		text = parsed.Format("2006-01-02")
	}
	tip = rawDue
	switch state {
	case boardDueOverdue:
		fg = style.Palette.Danger
		bg = style.Palette.Danger.Alpha(0.12)
		tip = rawDue + " · " + tr("已逾期")
	case boardDueToday:
		fg = style.Palette.Warning
		bg = style.Palette.Warning.Alpha(0.14)
		tip = rawDue + " · " + tr("今天截止")
	default:
		fg = style.Palette.TextMuted
		bg = style.Palette.TextMuted.Alpha(0.10)
	}
	return text, tip, fg, bg
}

func boardPriorityPicker(key string, current boardPriority, open *bool, fillWidth bool, onChange func(boardPriority)) {
	c := ui.Current()
	t := c.Theme()
	label := tr("请选择")
	if current != boardPriorityNone {
		label = tr(boardPriorityLabel(current))
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	btn := ui.ButtonBase().Key(key).
		Label(label).
		Style(style.Height(30), style.Padding(0, 10), style.Gap(6), style.Radius(t.Radius), style.Align(style.Center), style.Cursor(style.CursorPointer)).
		Style(colorMotion())
	if fillWidth {
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		btn.Style(style.Width(style.Fill))
	} else {
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		btn.Style(style.MinWidth(180))
	}
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	btn.Style(style.Background(style.Palette.Surface.Alpha(0.6)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.7)), style.When(func() bool { return *open }, style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: style.Palette.Accent.Alpha(0.14)})), style.When(func() bool { return !(*open) }, style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border))), style.When(func() bool { return !(*open) }, style.Pressed(style.Background(style.Palette.SurfacePressed), style.BorderWidth(1), style.BorderColor(style.Palette.Border))))
	btn.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if current != boardPriorityNone {
			col := boardPriorityColor(current)
			// TODO(mygo 1.0): .Background(col) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(7), style.Height(7), style.Radius(3.5), style.Background(col), style.NoShrink(true))
			// TODO(mygo 1.0): .TextColor(col) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			lbl := ui.Text(tr(boardPriorityLabel(current))).Style(style.FontSize(13.5), style.TextColor(col), style.FontWeight(500), style.SingleLine(true))
			if current == boardPriorityUrgentImportant {
				// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
				lbl.Style(style.FontWeight(600))
			}
		} else {
			ui.Icon(iconFlag).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			ui.Text(tr("请选择")).Style(style.FontSize(13.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		}
		ui.Box().Style(style.Grow(1), style.MinWidth(4))
		ui.Icon(iconChevronDown).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
	})
	// TODO(mygo 1.0): this handler changes *open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	visible := draftSignal(open)
	btn.OnClick(func() { visible.Set(!visible.Peek()) })
	ui.PopoverBase(btn, visible, func(panel ui.Element) {
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		panel.Style(style.MinWidth(max(btn.Bounds().W, 180))).Style(style.Margin(4, 0, 0, 0)).Style(style.Padding(4)).Style(style.Gap(2)).
			Style(style.Radius(t.Radius+2)).Style(style.Background(style.Palette.Background)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border)).
			Style(style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: style.RGBA(0, 0, 0, 0.18)}))
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, opt := range boardPriorities {
			p := opt
			selected := current == p
			col := boardPriorityColor(p)
			row := ui.ButtonBase().Key(key+"-opt-"+string(p)).
				Label(tr(boardPriorityLabel(p))).
				Style(style.Width(style.Fill), style.Padding(6, 8), style.Gap(8), style.Radius(t.Radius), style.Align(style.Center), style.Cursor(style.CursorPointer)).
				Style(colorMotion())
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			row.Style(style.When(func() bool { return selected }, style.Background(style.Palette.SurfaceHover)), style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
			row.Children(func() {
				pill := boardPriorityPill(key+"-opt-pill-"+string(p), p, 13)
				if selected {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					pill.Style(style.Background(col.Alpha(0.18)))
				}
				ui.Box().Style(style.Grow(1))
				if selected {
					ui.Icon(iconCheck).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Accent), style.NoShrink(true))
				}
			})
			row.OnClick(func() {
				visible.Set(false)
				if current != p {
					onChange(p)
				}
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if current != boardPriorityNone {
			// TODO(mygo 1.0): .Background(style.Palette.Border.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(2, 0), style.Background(style.Palette.Border.Alpha(0.6)))
			clearBtn := ui.ButtonBase().Key(key+"-clear").
				Label(tr("清除")).
				Style(style.Width(style.Fill), style.Padding(6, 8), style.Gap(6), style.Radius(t.Radius), style.Align(style.Center), style.Cursor(style.CursorPointer)).
				Style(colorMotion())
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			clearBtn.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			clearBtn.Children(func() {
				ui.Icon(iconClose).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(tr("清除")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			})
			clearBtn.OnClick(func() {
				visible.Set(false)
				onChange(boardPriorityNone)
			})
		}
	})
}

const (
	boardCalModeDate = iota
	boardCalModeMonth
	boardCalModeYear
)

func boardDueDatePicker(key, current string, doneOrArchived bool, open *bool, pickerDate *time.Time, fillWidth bool, onChange func(string)) {
	c := ui.Current()
	t := c.Theme()
	now := time.Now()
	parsed, dueState, hasDue := boardTaskDueInfo(current, doneOrArchived, now)
	label := tr("请选择日期")
	fg := style.Palette.TextMuted
	iconFg := style.Palette.TextMuted
	if hasDue {
		label = current
		switch dueState {
		case boardDueOverdue:
			fg = style.Palette.Danger
			iconFg = style.Palette.Danger
		case boardDueToday:
			fg = style.Palette.Warning
			iconFg = style.Palette.Warning
		default:
			fg = style.Palette.Text
		}
	}

	wrap := ui.Row().Key(key + "-wrap").Style(style.Align(style.Center))
	if fillWidth {
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		wrap.Style(style.Width(style.Fill))
	}
	wrap.Children(func() {
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		btn := ui.ButtonBase().Key(key).
			Label(label).
			Style(style.Height(30), style.Padding(0, 10), style.Gap(6), style.Radius(t.Radius), style.Align(style.Center), style.Cursor(style.CursorPointer)).
			Style(colorMotion())
		if fillWidth {
			// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
			btn.Style(style.Width(style.Fill))
		} else {
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			btn.Style(style.MinWidth(180))
		}
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		btn.Style(style.Background(style.Palette.Surface.Alpha(0.6)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.7)), style.When(func() bool { return *open }, style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: style.Palette.Accent.Alpha(0.14)})), style.When(func() bool { return dueState == boardDueOverdue }, style.Background(style.Palette.Danger.Alpha(0.06)), style.BorderWidth(1), style.BorderColor(style.Palette.Danger.Alpha(0.36))), style.When(func() bool { return dueState == boardDueToday }, style.Background(style.Palette.Warning.Alpha(0.07)), style.BorderWidth(1), style.BorderColor(style.Palette.Warning.Alpha(0.38))), style.When(func() bool { return !(*open) }, style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border))), style.When(func() bool { return !(*open) }, style.Pressed(style.Background(style.Palette.SurfacePressed), style.BorderWidth(1), style.BorderColor(style.Palette.Border))))
		btn.Children(func() {
			ui.Icon(iconCalendar).Style(style.Width(13), style.Height(13), style.TextColor(iconFg), style.NoShrink(true))
			lbl := ui.Text(label).Style(style.FontSize(13.5), style.TextColor(fg), style.SingleLine(true))
			if hasDue {
				// TODO(mygo 1.0): .FontFeatures() is gone: s.Columns(…) or s.Rows(…) in the element's Style make it a grid
				lbl.Style(style.FontFeatures("tnum"))
				if dueState == boardDueOverdue || dueState == boardDueToday {
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					lbl.Style(style.FontWeight(600))
				} else {
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					lbl.Style(style.FontWeight(500))
				}
			}
			if hasDue && dueState == boardDueToday {
				boardDueStatusChip(tr("今天"), style.Palette.Warning)
			} else if hasDue && dueState == boardDueOverdue {
				boardDueStatusChip(tr("已逾期"), style.Palette.Danger)
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(4))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if hasDue {
				// Reserve room for the overlaid inline clear button so text never collides.
				ui.Box().Style(style.Width(18), style.Height(18), style.NoShrink(true))
			} else {
				ui.Icon(iconChevronDown).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			}
		})
		// TODO(mygo 1.0): this handler changes *open, *pickerDate, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		visible := draftSignal(open)
		btn.OnClick(func() {
			willOpen := !visible.Peek()
			if willOpen {
				if hasDue {
					*pickerDate = parsed
				} else {
					*pickerDate = now
				}
			}
			visible.Set(willOpen)
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if hasDue {
			clearBtn := ui.ButtonBase().Key(key+"-clear-inline").
				Label(tr("清除截止日期")).Tooltip(tr("清除截止日期")).
				Style(style.Position(style.Absolute), style.Right(6), style.Top(5), style.Width(20), style.Height(20), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(colorMotion())
			clearBtn.Style(style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)),
				style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text)))
			clearBtn.Children(func() {
				ui.Icon(iconClose).Style(style.Width(11), style.Height(11))
			})
			clearBtn.OnClick(func() {
				visible.Set(false)
				onChange("")
			})
		}
		ui.PopoverBase(btn, visible, func(panel ui.Element) {
			boardDueCalendarPopover(panel, key, current, parsed, hasDue, now, func() { visible.Set(false) }, pickerDate, onChange)
		})
	})
}

func boardDueStatusChip(text string, col style.Color) {
	// TODO(mygo 1.0): .Background(col.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(1, 5), style.Radius(4), style.Background(col.Alpha(0.14)), style.NoShrink(true)).Children(func() {
		ui.Text(text).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(col), style.SingleLine(true))
	})
}

func boardDueCalendarPopover(panel ui.Element, key, current string, parsed time.Time, hasDue bool, now time.Time, closePopover func(), pickerDate *time.Time, onChange func(string)) {
	// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
	// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
	panel.Style(style.Width(276)).Style(style.Margin(4, 0)).Style(style.Padding(0)).Style(style.Gap(0)).
		Style(style.Radius(10)).Style(style.Background(style.Palette.Background)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Style(style.Overflow(style.Clip)).
		Style(style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: style.RGBA(0, 0, 0, 0.20)}))

	if pickerDate.IsZero() {
		*pickerDate = now
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	calMode := boardCalModeDate
	revision := ui.NewSignal(uint64(0))
	changed := func() { revision.Set(revision.Peek() + 1) }
	stepMonth := func(delta int) {
		if calMode == boardCalModeDate {
			*pickerDate = time.Date(pickerDate.Year(), pickerDate.Month()+time.Month(delta), 1, 0, 0, 0, 0, time.Local)
			changed()
		}
	}
	panel.OnShortcut(0, ui.KeyPageUp, func() { stepMonth(-1) }).
		OnShortcut(0, ui.KeyPageDown, func() { stepMonth(1) })

	pickDate := func(target time.Time) {
		*pickerDate = target
		closePopover()
		next := target.Format("2006-01-02")
		if next != current {
			onChange(next)
		}
	}

	// Quick preset bar
	// TODO(mygo 1.0): .BorderColor(style.Palette.Border.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Padding(10, 12, 8, 12), style.Gap(6), style.Align(style.Center), style.BorderColor(style.Palette.
		Border.Alpha(0.55)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		quickChip := func(id, text string, target time.Time) {
			active := hasDue && current == target.Format("2006-01-02")
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			b := ui.ButtonBase().Key(key+"-"+id).
				Label(tr(text)).Style(style.Height(24), style.Padding(0, 9), style.Radius(12), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(colorMotion())
			fg := style.Palette.Text
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			switch {
			case active:
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				b.Style(style.Background(style.Palette.Accent.Alpha(0.14))).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.45)))
				fg = style.Palette.Accent
			default:
				b.Style(style.Background(style.Palette.Surface.Alpha(0.8)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)),
					style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderColor(style.Palette.Border)),
					style.Pressed(style.Background(style.Palette.SurfacePressed), style.BorderColor(style.Palette.Border)))
			}
			b.Children(func() {
				lbl := ui.Text(tr(text)).Style(style.FontSize(12), style.TextColor(fg), style.SingleLine(true))
				if active {
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					lbl.Style(style.FontWeight(600))
				} else {
					// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
					lbl.Style(style.FontWeight(500))
				}
			})
			b.OnClick(func() {
				pickDate(target)
			})
		}
		quickChip("today", "今天", now)
		quickChip("tomorrow", "明天", now.AddDate(0, 0, 1))
		quickChip("nextweek", "下周", now.AddDate(0, 0, 7))
		ui.Box().Style(style.Grow(1))
		if hasDue {
			clr := ui.ButtonBase().Key(key+"-clear").
				Label(tr("清除")).Style(style.Height(24), style.Padding(0, 7), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(colorMotion())
			clr.Style(style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.Danger.Alpha(0.08)), style.TextColor(style.Palette.Danger)),
				style.Pressed(style.Background(style.Palette.Danger.Alpha(0.14)), style.TextColor(style.Palette.Danger)))
			clr.Children(func() {
				ui.Text(tr("清除")).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
			})
			// TODO(mygo 1.0): this handler changes *open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			clr.OnClick(func() {
				closePopover()
				onChange("")
			})
		}
	})

	ui.Dynamic(func() {
		_ = revision.Get()
		locale, firstWeekday := boardCalendarLocale()
		view := time.Date(pickerDate.Year(), pickerDate.Month(), 1, 0, 0, 0, 0, time.Local)

		boardCalendarHeader(key, locale, view, &calMode, pickerDate, changed)

		ui.Column().Style(style.Width(style.Fill), style.Padding(2, 12, 12, 12), style.Gap(2)).Children(func() {
			switch calMode {
			case boardCalModeMonth:
				boardCalendarMonthGrid(key, locale, view, parsed, hasDue, &calMode, pickerDate, changed)
			case boardCalModeYear:
				boardCalendarYearGrid(key, view, parsed, hasDue, &calMode, pickerDate, changed)
			default:
				boardCalendarDayGrid(key, locale, firstWeekday, view, parsed, hasDue, now, pickDate)
			}
		})
	})
}

func boardCalendarLocale() (locale string, firstWeekday time.Weekday) {
	c := ui.Current()
	lang := c.Locale()
	if lang == "" {
		if englishUI.Load() {
			lang = "en"
		} else {
			lang = "zh-Hans"
		}
	}
	// TODO(mygo 1.0): c.Region().Peek() returns a ui.Reader[i18n.Region] in 1.0: read it with Get in a binding to follow it
	region := c.Region().Peek()
	if region.HourCycle != 12 && region.HourCycle != 24 {
		region = i18n.RegionFor(lang)
	}
	return region.FormatLocale(lang), region.FirstWeekday
}

func boardCalendarNavButton(key, label string, icon *ui.SVG, onClick func()) {
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	b := ui.ButtonBase().Key(key).Label(label).Tooltip(label).
		Style(style.Width(26), style.Height(26), style.Radius(13), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).Style(colorMotion())
	b.Style(style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text)),
		style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text)))
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(14), style.Height(14))
	})
	b.OnClick(func() {
		onClick()
	})
}

func boardCalendarTitleButton(key, text, tip string, onClick func()) {
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	b := ui.ButtonBase().Key(key).Label(text).Tooltip(tip).
		Style(style.Padding(3, 6), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(colorMotion())
	b.Style(style.TextColor(style.Palette.Text), style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Accent)),
		style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Accent)))
	b.Children(func() {
		ui.Text(text).Style(style.FontSize(13.5), style.FontWeight(600), style.FontFeatures("tnum"), style.SingleLine(true))
	})
	b.OnClick(func() {
		onClick()
	})
}

func boardCalendarHeader(key, locale string, view time.Time, calMode *int, pickerDate *time.Time, changed func()) {
	prevTip, nextTip := tr("上个月"), tr("下个月")
	step := func(delta int) {
		switch *calMode {
		case boardCalModeMonth:
			*pickerDate = view.AddDate(delta, 0, 0)
		case boardCalModeYear:
			*pickerDate = view.AddDate(delta*10, 0, 0)
		default:
			*pickerDate = view.AddDate(0, delta, 0)
		}
		changed()
	}
	switch *calMode {
	case boardCalModeMonth:
		prevTip, nextTip = tr("上一年"), tr("下一年")
	case boardCalModeYear:
		prevTip, nextTip = tr("上一年代"), tr("下一年代")
	}

	ui.Row().Style(style.Width(style.Fill), style.Padding(10, 12, 4, 12), style.Gap(4), style.Align(style.Center)).Children(func() {
		boardCalendarNavButton(key+"-prev", prevTip, iconChevronLeft, func() { step(-1) })

		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(2), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			yearLabel := strconv.Itoa(view.Year())
			if !englishUI.Load() {
				yearLabel = fmt.Sprintf("%d年", view.Year())
			}
			monthWidth := i18n.Abbreviated
			if englishUI.Load() {
				monthWidth = i18n.Wide
			}
			monthNames := i18n.Months(locale, monthWidth, true)
			monthLabel := monthNames[view.Month()-1]

			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch *calMode {
			case boardCalModeDate:
				if englishUI.Load() {
					boardCalendarTitleButton(key+"-mode-month", monthLabel, tr("选择月份"), func() { *calMode = boardCalModeMonth; changed() })
					boardCalendarTitleButton(key+"-mode-year", yearLabel, tr("选择年份"), func() { *calMode = boardCalModeYear; changed() })
				} else {
					boardCalendarTitleButton(key+"-mode-year", yearLabel, tr("选择年份"), func() { *calMode = boardCalModeYear; changed() })
					boardCalendarTitleButton(key+"-mode-month", monthLabel, tr("选择月份"), func() { *calMode = boardCalModeMonth; changed() })
				}
			case boardCalModeMonth:
				boardCalendarTitleButton(key+"-mode-year", yearLabel, tr("选择年份"), func() { *calMode = boardCalModeYear; changed() })
			case boardCalModeYear:
				decadeStart := (view.Year() / 10) * 10
				ui.Textf("%d - %d", decadeStart, decadeStart+9).
					Style(style.FontSize(13.5), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(style.Palette.Text), style.Padding(3, 6), style.SingleLine(true))
			}
		})

		boardCalendarNavButton(key+"-next", nextTip, iconChevronRight, func() { step(1) })
	})
}

func boardCalendarDayGrid(key, locale string, firstWeekday time.Weekday, view, parsed time.Time, hasDue bool, now time.Time, pickDate func(time.Time)) {
	weekdays := i18n.Weekdays(locale, i18n.Short, true)
	ui.Row().Style(style.Width(style.Fill)).Children(func() {
		for i := range 7 {
			name := weekdays[(int(firstWeekday)+i)%7]
			// TODO(mygo 1.0): .TextColor(style.Palette.TextMuted.Alpha(0.78)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(name).Style(style.Width(36), style.Height(24), style.TextAlign(style.Center), style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.
				TextMuted.Alpha(0.78)), style.LineHeight(24.0/11.5), style.SingleLine(true))
		}
	})

	startOffset := (int(view.Weekday()) - int(firstWeekday) + 7) % 7
	gridStart := view.AddDate(0, 0, -startOffset)
	for w := range 6 {
		ui.Row().Key(fmt.Sprintf("%s-w-%d", key, w)).Style(style.Width(style.Fill)).Children(func() {
			for d := range 7 {
				day := gridStart.AddDate(0, 0, w*7+d)
				inMonth := day.Month() == view.Month() && day.Year() == view.Year()
				isToday := sameBoardDay(day, now)
				isSelected := hasDue && sameBoardDay(day, parsed)

				dayLabel := i18n.FormatDate(locale, day, i18n.DateOptions{Skeleton: "yMMMMd"})
				ui.Box().Style(style.Width(36), style.Height(32), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
					cell := ui.ButtonBase().Key(fmt.Sprintf("%s-d-%d-%d", key, w, d)).
						Label(dayLabel).
						Style(style.Width(30), style.Height(30), style.Radius(15), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(colorMotion())

					fg := style.Palette.Text
					weight := 400
					switch {
					case isSelected:
						fg = style.Palette.AccentText
						weight = 600
						// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						cell.Style(style.Background(style.Palette.Accent), style.Hover(style.Background(style.Palette.AccentHover)), style.Pressed(style.Background(style.Palette.AccentPressed)))
					case isToday:
						fg = style.Palette.Accent
						weight = 600
						// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						cell.Style(style.Background(style.Palette.Accent.Alpha(0.10)), style.Hover(style.Background(style.Palette.Accent.Alpha(0.16))), style.Pressed(style.Background(style.Palette.Accent.Alpha(0.22))))
					case inMonth:
						// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						cell.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
					default:
						fg = style.Palette.TextMuted.Alpha(0.38)
						// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						cell.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.6))), style.Pressed(style.Background(style.Palette.SurfacePressed.Alpha(0.6))))
					}

					cell.Children(func() {
						ui.Text(strconv.Itoa(day.Day())).
							Style(style.FontSize(12.5), style.FontWeight(style.Weight(weight)), style.FontFeatures("tnum"), style.TextColor(fg), style.SingleLine(true))
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if isToday && !isSelected {
							ui.Box().Style(style.Position(style.Absolute), style.Bottom(3), style.Width(3), style.Height(3), style.Radius(1.5), style.Background(style.Palette.Accent))
						}
					})
					cell.OnClick(func() {
						pickDate(day)
					})
				})
			}
		})
	}
}

func boardCalendarSubGrid(key string, count int, cellAt func(i int) (label string, inScope, selected bool, onPick func())) {
	for r := range (count + 2) / 3 {
		ui.Row().Key(fmt.Sprintf("%s-r-%d", key, r)).Style(style.Width(style.Fill)).Children(func() {
			for col := range 3 {
				i := r*3 + col
				if i >= count {
					break
				}
				label, inScope, selected, onPick := cellAt(i)
				ui.Box().Style(style.Width(84), style.Height(42), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
					b := ui.ButtonBase().Key(fmt.Sprintf("%s-c-%d", key, i)).
						Label(label).Style(style.Width(76), style.Height(32), style.Radius(16), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(colorMotion())
					fg := style.Palette.Text
					weight := 400
					if !inScope {
						fg = style.Palette.TextMuted.Alpha(0.45)
					}
					// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					switch {
					case selected:
						fg = style.Palette.AccentText
						weight = 600
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						b.Style(style.Background(style.Palette.Accent), style.Hover(style.Background(style.Palette.AccentHover)))
					default:
						b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)), style.Pressed(style.Background(style.Palette.SurfacePressed)))
					}
					b.Children(func() {
						ui.Text(label).Style(style.FontSize(13), style.FontWeight(style.Weight(weight)), style.FontFeatures("tnum"), style.TextColor(fg), style.SingleLine(true))
					})
					b.OnClick(func() {
						onPick()
					})
				})
			}
		})
	}
}

func boardCalendarMonthGrid(key, locale string, view, parsed time.Time, hasDue bool, calMode *int, pickerDate *time.Time, changed func()) {
	months := i18n.Months(locale, i18n.Abbreviated, true)
	boardCalendarSubGrid(key+"-months", 12, func(i int) (string, bool, bool, func()) {
		m := time.Month(i + 1)
		selected := (hasDue && parsed.Year() == view.Year() && parsed.Month() == m) ||
			(!hasDue && view.Month() == m)
		return months[i], true, selected, func() {
			*pickerDate = time.Date(view.Year(), m, 1, 0, 0, 0, 0, time.Local)
			*calMode = boardCalModeDate
			changed()
		}
	})
}

func boardCalendarYearGrid(key string, view, parsed time.Time, hasDue bool, calMode *int, pickerDate *time.Time, changed func()) {
	start := (view.Year()/10)*10 - 1
	boardCalendarSubGrid(key+"-years", 12, func(i int) (string, bool, bool, func()) {
		y := start + i
		inDecade := i > 0 && i < 11
		selected := (hasDue && parsed.Year() == y) || (!hasDue && view.Year() == y)
		return strconv.Itoa(y), inDecade, selected, func() {
			*pickerDate = time.Date(y, view.Month(), 1, 0, 0, 0, 0, time.Local)
			*calMode = boardCalModeDate
			changed()
		}
	})
}

func boardRepoColor(repo string) style.Color {
	palette := []style.Color{
		style.Palette.Accent,
		style.Palette.Success,
		style.Palette.Warning,
		style.Palette.Danger,
		style.RGB(147, 51, 234),
		style.RGB(13, 148, 136),
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(repoTitle(repo))))
	return palette[h.Sum32()%uint32(len(palette))]
}
