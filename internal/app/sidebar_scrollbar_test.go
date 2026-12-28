package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSidebarScrollbarStyleAndGutter(t *testing.T) {
	paths := make([]string, 0, 20)
	colors := make(map[string]string, 20)
	summaries := make(map[string]repoSummary, 20)
	for i := 1; i <= 20; i++ {
		p := fmt.Sprintf("/home/alice/projects/demo-group/service-%02d", i)
		paths = append(paths, p)
		switch {
		case i <= 6:
			colors[p] = "amber"
		case i <= 12:
			colors[p] = "green"
		default:
			colors[p] = "blue"
		}
		summaries[p] = repoSummary{branch: "main", dirty: i%3 == 0, checked: time.Now()}
	}
	tab := graphTabForWrite()
	tab.path = paths[1]
	a := &app{
		found:            paths,
		tabs:             []*repoTab{tab},
		repoColors:       colors,
		repoSummaries:    summaries,
		repoGroupByColor: true,
		repoSplit:        260,
	}

	tt := ui.NewTester(a.view, 900, 560)
	defer retireTester(tt)
	tt.SetPreferences(ui.Preferences{AlwaysShowScrollbars: true})

	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		th := a.viewContext.Theme()
		if th.ScrollbarStyle.ThumbWidth != 4 || th.ScrollbarStyle.TrackWidth != 10 {
			t.Fatalf("dark=%t: app scrollbar style=%+v, want ThumbWidth=4 TrackWidth=10", dark, th.ScrollbarStyle)
		}
		if !th.ScrollbarStyle.Hover.IsSet() || !th.ScrollbarStyle.Active.IsSet() {
			t.Fatalf("dark=%t: hover/active scrollbar colors must be set", dark)
		}
		name := "sidebar-scrollbar-light"
		if dark {
			name = "sidebar-scrollbar-dark"
		}
		saveLobePreview(t, tt, name)
	}
}
