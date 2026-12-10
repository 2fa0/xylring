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
	root := ui.Row().Key("search-field").Style(s.Grow(1), s.MinWidth(0), s.Height(30), s.Padding(0, 6), s.Gap(4),
		s.Align(s.Center), s.Radius(15), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.BorderColor(s.Palette.TextMuted)),
		s.FocusWithin(s.BorderColor(s.Palette.Accent),
			s.Shadow(s.BoxShadow{Spread: 2, Color: s.Palette.Accent.Alpha(0.15)})),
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
			Ref(&tab.searchInput).Style(s.Grow(1), s.MinWidth(0)).FocusRing(false).KeyShortcuts(commandModifier(), ui.KeyP)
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
			shortcut := "Ctrl+P"
			if runtime.GOOS == "darwin" {
				shortcut = "⌘P"
			}
			kbdHint("search-shortcut", shortcut)
		})
	})
	return input
}
