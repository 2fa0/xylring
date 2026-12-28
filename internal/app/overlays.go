package app

import "github.com/egoist/mygo/ui"

func (a *app) ensureQuickOpen() *quickOpenState {
	if a.quickOpenState == nil {
		a.quickOpenState = &quickOpenState{
			open:    ui.NewSignal(false),
			repo:    ui.NewSignal(""),
			query:   ui.NewSignal(""),
			files:   ui.NewSignalFunc([]string(nil), nil),
			busy:    ui.NewSignal(false),
			errText: ui.NewSignal(""),
		}
	}
	return a.quickOpenState
}

func (a *app) ensureReflog() *reflogState {
	if a.reflogState == nil {
		a.reflogState = &reflogState{
			open:     ui.NewSignal(false),
			repo:     ui.NewSignal(""),
			entries:  ui.NewSignalFunc([]reflogEntry(nil), nil),
			selKey:   ui.NewSignal(""),
			selected: ui.NewSignal(""),
			branch:   ui.NewSignal(""),
			busy:     ui.NewSignal(false),
			errText:  ui.NewSignal(""),
		}
	}
	return a.reflogState
}

func (a *app) ensureBlame() *blameState {
	if a.blameState == nil {
		a.blameState = &blameState{
			open:             ui.NewSignal(false),
			repo:             ui.NewSignal(""),
			target:           ui.NewSignal(""),
			filePath:         ui.NewSignal(""),
			ignoreWhitespace: ui.NewSignal(false),
			followRenames:    ui.NewSignal(true),
			lines:            ui.NewSignalFunc([]blameLine(nil), nil),
			busy:             ui.NewSignal(false),
			errText:          ui.NewSignal(""),
			origin:           ui.NewSignal(blameOrigin{}),
			focusLine:        ui.NewSignal(0),
		}
	}
	return a.blameState
}

func (a *app) ensureRepoSearch() *repoSearchState {
	if a.repoSearchState == nil {
		a.repoSearchState = &repoSearchState{
			open:     ui.NewSignal(false),
			repo:     ui.NewSignal(""),
			query:    ui.NewSignal(""),
			matches:  ui.NewSignalFunc([]repoSearchMatch(nil), nil),
			busy:     ui.NewSignal(false),
			searched: ui.NewSignal(false),
			errText:  ui.NewSignal(""),
		}
	}
	return a.repoSearchState
}
