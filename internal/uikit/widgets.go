package uikit

// Adapted from Lobe MyGo's pkg/action/{actionicon,copybutton}.go,
// pkg/field/searchbar.go, pkg/feedback/modal.go and pkg/nav/tabs.go.
// Copyright (c) 2026 LobeHub. MIT license: ../../third_party/lobe-mygo.LICENSE.
// https://github.com/lobehub/lobe-mygo

import (
	"strings"
	"time"

	"github.com/2fa0/xylring/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ColorMotion / FocusRingAttr live in uikit so input containers share one
// accessible double-ring focus indicator (1.5px surface gap + outer Accent ring).
func FocusRingAttr() style.Attr {
	return style.Of(
		style.BorderColor(style.Palette.Accent),
		style.Shadow(
			style.BoxShadow{Spread: 1.5, Color: style.Palette.Background},
			style.BoxShadow{Spread: 3, Color: style.Palette.Accent.Alpha(0.75)},
		),
	)
}

// StyleActionIcon keeps MyGo's button semantics and shares the app's visual treatment.
func StyleActionIcon(b ui.Element, icon *ui.SVG, box, glyph float32, foreground style.Color, active bool) ui.Element {
	if active {
		b.Style(style.Background(style.Palette.Accent.Alpha(0.12)))
		foreground = style.Palette.Accent
	}
	styleIconButton(b, box)
	return b.Children(func() {
		ui.Icon(icon).Style(style.Width(glyph), style.Height(glyph), style.TextColor(foreground))
	})
}

func styleIconButton(b ui.Element, box float32) {
	b.Style(style.Width(box), style.Height(box), style.Align(style.Center), style.Justify(style.Center),
		style.Radius(func() float32 { return ui.Current().Theme().Radius }),
		style.NoShrink(true), style.Cursor(style.CursorPointer), ColorMotion(),
		style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)),
	)
}

func CopyIconButton(key, name, content string) ui.Element {
	return copyIconButton(key, name, func() string { return content })
}

func copyIconButton(key, name string, content func() string) ui.Element {
	copied, copyContent := copyConfirmation(content)
	label := copyLabel(name, copied)
	b := ui.ButtonBase().Key(key).Label(label).Tooltip(label).OnClick(copyContent)
	b.Style(style.When(copied.Get, style.Background(style.Palette.Accent.Alpha(0.12))))
	styleIconButton(b, 24)
	return b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if copied.Get() {
				return IconCheck
			}
			return IconCopy
		}).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted),
			style.When(copied.Get, style.TextColor(style.Palette.Accent)))
	})
}

func copyConfirmation(content func() string) (*ui.Signal[bool], func()) {
	c := ui.Current()
	copied := ui.NewSignal(false)
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	return copied, func() {
		c.WriteClipboard(content())
		copied.Set(true)
		cancel()
		cancel = c.After(2*time.Second, func() { copied.Set(false) })
	}
}

func copyLabel(name string, copied *ui.Signal[bool]) func() string {
	return func() string {
		if copied.Get() {
			return i18n.Tr("已复制")
		}
		return i18n.Tr(name)
	}
}

// AppModal keeps the native dialog's focus trap and dismissal, but pin actions outside
// the scrollable body. A running job must be cancelled through its own action.
func AppModal(open *bool, title string, width float32, busy func() bool, content, footer func()) {
	AppModalSized(open, title, width, 0, busy, content, footer)
}

// AppModalSized keeps the panel at one height when tall is above zero: it fills
// the window up to that height, so a dialog whose pages or loading states differ
// in length does not collapse and grow back while they change.
func AppModalSized(open *bool, title string, width, tall float32, busy func() bool, content, footer func()) {
	appModalSized("", open, title, width, tall, busy, content, footer)
}

func KeyedModal(key string, open *bool, title string, width float32, busy func() bool, content, footer func()) {
	appModalSized(key, open, title, width, 0, busy, content, footer)
}

func appModalSized(key string, open *bool, title string, width, tall float32, busy func() bool, content, footer func()) {
	if !*open {
		return
	}
	visible := ui.NewSignal(true)
	ui.Watch(visible.Get, func(on, _ bool) {
		if on {
			return
		}
		if !busy() {
			*open = false
		}
	})
	Modal(key, visible, title, width, tall, busy, content, footer)
}

// Modal binds visibility and dismissal to the owning component's state.
func Modal(key string, visible *ui.Signal[bool], title string, width, tall float32, busy func() bool, content, footer func(), setup ...func(ui.Element)) {
	size := ui.Current().Size()
	ui.Watch(visible.Get, func(on, _ bool) {
		if !on && busy() {
			visible.Set(true)
		}
	})
	ui.DialogBase(visible, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.4)))
		panel.Key(key).Style(
			style.Width(func() float32 { return min(width, max(0, size.Get().Width-32)) }),
			style.MaxHeight(func() float32 { return max(0, size.Get().Height-32) }),
			style.Padding(0), style.Gap(0), style.Radius(12),
			style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: style.RGBA(0, 0, 0, 0.3)}),
		).Label(i18n.Tr(title))
		if tall > 0 {
			panel.Style(style.Height(func() float32 { return min(max(0, size.Get().Height-32), tall) }))
		}
		for _, configure := range setup {
			configure(panel)
		}
		panel.Children(func() {
			ui.Row().Key("header").Style(
				style.Padding(12, 16), style.Gap(12), style.Align(style.Center), style.NoShrink(true),
				style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(i18n.Tr(title)).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
				CloseIconButton("dialog-close", i18n.Tr("关闭对话框")).Disabled(busy).OnClick(func() {
					visible.Set(false)
				})
			})
			ui.ScrollView().Key("body").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(16), style.Gap(10)).Children(content)
			})
			ui.Row().Key("footer").Style(
				style.Padding(12, 16), style.Gap(8), style.Align(style.Center), style.Justify(style.End),
				style.NoShrink(true), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0),
			).Children(footer)
		})
	})
}

// BusyRow says work is in progress: the spinner, what it is doing, and an
// optional hint, so panes, footers and dialogs read the same way.
func BusyRow(key, label, hint string) ui.Element {
	row := ui.Row().Key(key).Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true))
	row.Children(func() {
		ui.Spinner().Style(style.NoShrink(true))
		ui.Text(i18n.TrMessage(label)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		if hint != "" {
			ui.Text(i18n.TrMessage(hint)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		}
	})
	return row
}

// BusyBlock centers the spinner in the room the work is replacing.
func BusyBlock(key, label, hint string) ui.Element {
	col := ui.Column().Key(key).Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center))
	col.Children(func() {
		BusyRow(key+"-row", label, hint)
	})
	return col
}

type EmptyHintProps struct {
	// Icon shows above the title in the faintest text color.
	Icon *ui.SVG
	// Title and Description say what is missing and what to do about it.
	Title, Description string
	// Action builds a button under the text; it is left out when nil.
	Action func()
}

// EmptyHint holds the room of content there is none of yet, naming what is
// missing instead of leaving a bare sentence. Callers grow it into the pane.
func EmptyHint(key string, p EmptyHintProps) ui.Element {
	col := ui.Column().Key(key).Style(style.Align(style.Center), style.Justify(style.Center), style.Padding(16), style.Gap(2))
	col.Children(func() {
		if p.Icon != nil {
			ui.Icon(p.Icon).Style(style.Width(28), style.Height(28), style.TextColor(style.Palette.TextMuted.Alpha(0.5)))
		}
		if p.Title != "" {
			ui.Text(i18n.TrMessage(p.Title)).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.Palette.Text), style.TextAlign(style.Center), style.Margin(6, 0, 0, 0))
		}
		if p.Description != "" {
			ui.Text(i18n.TrMessage(p.Description)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center), style.MaxWidth(300))
		}
		if p.Action != nil {
			ui.Row().Style(style.Gap(8), style.Justify(style.Center), style.Margin(10, 0, 0, 0)).Children(p.Action)
		}
	})
	return col
}

// ChipStyle is the surface a chip is painted on. A zero color leaves that
// layer out, so a chip may be only text.
type ChipStyle struct {
	Text, Background, Border style.Color
	Bold                     bool
	FontSize                 float32
	MaxWidth                 float32
}

// Chip is the pill the app puts a ref, a state or a count in: one height,
// padding and radius wherever it shows. Callers own its key, tooltip, click
// and menu, and may add children beside the label.
func Chip(key, text string, s ChipStyle) ui.Element {
	e := ui.Row().Key(key).Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true), style.Padding(1, 6), style.Radius(4))
	if s.MaxWidth > 0 {
		e.Style(style.MaxWidth(s.MaxWidth), style.Overflow(style.Clip))
	}
	if s.Background != style.Transparent {
		e.Style(style.Background(s.Background))
	}
	if s.Border != style.Transparent {
		e.Style(style.BorderWidth(1), style.BorderColor(s.Border))
	}
	font := s.FontSize
	if font == 0 {
		font = 12
	}
	e.Children(func() {
		t := ui.Text(text).Style(style.SingleLine(true), style.MinWidth(0), style.FontSize(font), style.TextColor(s.Text))
		if s.MaxWidth > 0 {
			t.Style(style.Shrink(1))
		}
		if s.Bold {
			t.Style(style.FontWeight(600))
		}
	})
	return e
}

// ChipSoft tints the chip with the color itself, for refs and states.
func ChipSoft(key, text string, color style.Color, bold bool) ui.Element {
	return Chip(key, text, ChipStyle{Text: color, Background: color.Alpha(0.14), Border: color.Alpha(0.45), Bold: bold})
}

// DangerButton matches MyGo's Button/PrimaryButton geometry while emphasizing
// destructive confirmations with the theme's Danger color.
func DangerButton(key, label string) ui.Element {
	theme := ui.Current().Theme()
	bg := style.Hex("#DC2626")
	hover := style.Hex("#B91C1C")
	pressed := style.Hex("#991B1B")
	return ui.ButtonBase().Key(key).Label(label).Style(
		style.Padding(theme.Space(1.5), theme.Space(3.5)), style.Gap(theme.Space(1.5)),
		style.Radius(theme.Radius), style.Cursor(style.CursorPointer), ColorMotion(),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(bg), style.TextColor(style.Palette.AccentText),
		style.Hover(style.Background(hover), style.BorderColor(hover)),
		style.Pressed(style.Background(pressed), style.BorderColor(pressed)),
	).Children(func() {
		ui.Text(label).Style(style.SingleLine(true), style.TextColor(style.Palette.AccentText))
	})
}

func CopyTextButton(key, name, content string) ui.Element {
	copied, copyContent := copyConfirmation(func() string { return content })
	return ui.Button(copyLabel(name, copied)).Key(key).Style(style.NoShrink(true)).OnClick(copyContent)
}

// KbdHint is a key cap: the shortcut reads as a key the user presses, not as
// part of the label it sits beside.
func KbdHint(key, keys string) ui.Element {
	e := ui.Row().Key(key).Style(style.Padding(2, 5), style.Radius(4), style.NoShrink(true), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	e.Children(func() {
		ui.Text(keys).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
	})
	return e
}

// DisplayPath shortens a path for a title row: the file and the directory it
// is in, with what comes before them folded into an ellipsis. Keeping the
// nearest directory says more than keeping the topmost one. Paths of three
// segments or fewer are shown whole.
func DisplayPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	parts := strings.Split(p, "/")
	if len(parts) <= 3 {
		return p
	}
	return "…/" + parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

// PathBreadcrumb names a file in its directory: the directory muted and the
// file itself bold, in one line that keeps the full path as its tooltip. A
// path already folded by DisplayPath reads the same way.
func PathBreadcrumb(key, path string) ui.Element {
	short := DisplayPath(path)
	dir, name := "", short
	if i := strings.LastIndex(short, "/"); i >= 0 {
		dir, name = short[:i+1], short[i+1:]
	}
	spans := make([]ui.Span, 0, 2)
	if dir != "" {
		spans = append(spans, ui.Span{Text: dir, Style: style.TextColor(style.Palette.TextMuted)})
	}
	spans = append(spans, ui.Span{Text: name, Style: style.Of(style.TextColor(style.Palette.Text), style.FontWeight(600))})
	return ui.Spans(spans).Key(key).Tooltip(path).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
}
