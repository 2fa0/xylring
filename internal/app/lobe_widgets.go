package app

import (
	"fmt"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fileTabIndicatorMatch struct{ tab *repoTab }

func fileTabIndicator(tab *repoTab) {
	ui.Box().Key("selected-indicator").Style(s.Position(s.Absolute), s.Left(6), s.Right(6), s.Bottom(0), s.Height(2), s.Radius(1), s.Background(s.Palette.
		Accent), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionPane, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Match: fileTabIndicatorMatch{tab}})).IgnoreInput(true)

}

func omniSearchField(tab *repoTab, submit func()) ui.Element {
	// The field starts from the text the app set, and follows the one it
	// keeps as it is typed: a rebuild starts it anew when the app changed
	// the text itself, as leaving a search clears it.
	query := tab.searchQuery
	if query == nil || query.Peek() != tab.searchText {
		query = draftSignal(&tab.searchText)
		tab.searchQuery = query
	}
	busy := func() bool {
		return tab.loading && strings.TrimSpace(query.Get()) == tab.query.term && tab.searchKind == tab.query.kind
	}
	root := ui.Row().Key("search-field").Style(s.Grow(1), s.MinWidth(0), s.Height(28), s.Padding(0, 6), s.Gap(4),
		s.Align(s.Center), s.Radius(8), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.BorderColor(s.Palette.TextMuted)),
		s.FocusWithin(focusRingAttr()),
		colorMotion(),
	)
	var input ui.Element
	root.Children(func() {
		ui.Show(busy, func() {
			ui.Spinner().Key("search-loading").Style(s.Width(16), s.Height(16), s.Margin(4), s.NoShrink(true)).Label(tr("正在搜索"))
		})
		ui.Show(func() bool { return !busy() }, func() {
			paneIconButton("search-history", tr("搜索"), iconSearch).Tooltip(tr("搜索或跳转 (Enter)")).OnClick(submit)
		})
		control := ui.TextInputBase(query).Placeholder(tr("搜索提交、代码、分支、作者或路径…"))
		control.OnChange(func() {
			// Handlers that run after this one read the draft, which the
			// signal only mirrors once the effects run: write it here first.
			tab.searchText = query.Peek()
		})
		control.OnSubmit(func() {
			if !busy() {
				submit()
			}
		})
		input = control.Key(fmt.Sprintf("search-%d", tab.id)).Label(tr("搜索提交、代码、分支、作者或路径")).
			Ref(&tab.searchInput).Style(s.Grow(1), s.MinWidth(0)).FocusRing(false).KeyShortcuts(commandModifier(), ui.KeyF)
		// A shortcut focuses a field the next build makes anew.
		if tab.focusSearch {
			tab.focusSearch = false
			input.AutoFocus()
		}
		ui.Show(func() bool { return query.Get() != "" }, func() {
			closeIconButton("search-reset", tr("清空搜索输入")).OnClick(func() {
				query.Set("")
				tab.searchText, tab.locate, tab.locateErr = "", "", ""
				tab.locateGen++
				tab.searchSuggestOpen = false
				input.Focus()
			})
		})
		ui.Show(func() bool { return query.Get() == "" && !input.Focused() }, func() {
			shortcut := "Ctrl+F"
			if runtime.GOOS == "darwin" {
				shortcut = "⌘F"
			}
			kbdHint("search-shortcut", shortcut)
		})
	})
	return input
}

type segmentedPillItem struct {
	Key      string
	Label    string
	Tooltip  string
	Icon     *ui.SVG
	Disabled bool
}

type segmentedPillOpts struct {
	Key        string
	AriaLabel  string
	Match      any
	Height     float32
	Radius     float32
	PadX       float32
	FullWidth  bool
	ExtraStyle []s.Attr
}

func segmentedTrackBg(th *ui.Theme) s.Color {
	if th.Dark {
		return s.RGBA(255, 255, 255, 0.05)
	}
	return s.RGBA(15, 23, 42, 0.045)
}

func mountActiveSegmentPill(pillKey string, innerRadius float32, match any, th *ui.Theme) {
	pillActiveBg := paletteForTheme(th).pillActiveBg
	pill := ui.Box().Key(pillKey).Style(
		s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Radius(innerRadius),
		s.Background(pillActiveBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)),
		s.ZIndex(0),
	).IgnoreInput(true)
	if match != nil {
		pill.Style(ui.Animate(&ui.Transition{Animation: uiSpring, Position: true, Size: true, Colors: true, Shadow: true, Match: match}))
	}
	if th.Dark {
		pill.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.08), Inset: true}))
	} else {
		pill.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: s.RGBA(15, 23, 42, 0.08)}))
	}
}

// segmentedPillGroup 统一封装顶栏/二级工具栏分段选择器，收敛圆角、背景层级、弹簧滑块与悬停态。
func segmentedPillGroup(sig *ui.Signal[int], opts segmentedPillOpts, items []segmentedPillItem, onChange func()) {
	th := ui.Current().Theme()
	h := opts.Height
	if h <= 0 {
		h = 26
	}
	r := opts.Radius
	if r <= 0 {
		if h >= 28 {
			r = 8
		} else {
			r = 7
		}
	}
	innerR := max(float32(4), r-2)
	padX := opts.PadX
	if padX <= 0 {
		padX = 9
	}
	cur := sig.Peek()
	seg := ui.SegmentedBase(sig)
	seg.Group.Key(opts.Key)
	groupStyle := []s.Attr{
		s.Height(h), s.NoShrink(true), s.Align(s.Stretch), s.Padding(2), s.Gap(2), s.Radius(r),
		s.Background(segmentedTrackBg(th)), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)),
	}
	if opts.FullWidth {
		groupStyle = append(groupStyle, s.Width(s.Fill))
	}
	groupStyle = append(groupStyle, opts.ExtraStyle...)
	seg.Group.Style(groupStyle...)
	if opts.AriaLabel != "" {
		seg.Group.Label(opts.AriaLabel)
	}
	seg.Group.Children(func() {
		for i, it := range items {
			active := i == cur
			segItem := seg.Segment().Label(it.Label).Style(
				s.Padding(0, padX), s.Radius(innerR), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), colorMotion(),
			)
			if opts.FullWidth {
				segItem.Style(s.Grow(1))
			}
			if it.Tooltip != "" {
				segItem.Tooltip(it.Tooltip)
			}
			if !active {
				segItem.Style(s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(0.7))))
			}
			segItem.Children(func() {
				if active {
					mountActiveSegmentPill(opts.Key+"-active-pill", innerR, opts.Match, th)
				}
				fg := s.Palette.TextMuted
				weight := s.Weight(500)
				if active {
					fg = s.Palette.Text
					weight = s.Weight(600)
				}
				if it.Icon != nil {
					ui.Icon(it.Icon).Style(s.TextColor(fg), s.ZIndex(1))
				} else {
					ui.Text(it.Label).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(fg), s.SingleLine(true), s.ZIndex(1))
				}
			})
		}
	})
	if onChange != nil {
		seg.Group.OnChange(onChange)
	}
}
