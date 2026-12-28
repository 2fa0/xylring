package app

import "github.com/egoist/mygo/ui"

func (a *app) ensureCommandPalette() *commandPaletteState {
	if a.cmdPaletteState == nil {
		a.cmdPaletteState = &commandPaletteState{
			open:      ui.NewSignal(false),
			query:     ui.NewSignal(""),
			sheetOpen: ui.NewSignal(false),
		}
	}
	return a.cmdPaletteState
}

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

func (a *app) ensureReviewInbox() *reviewInboxState {
	if a.reviewInboxState == nil {
		a.reviewInboxState = &reviewInboxState{
			open:      ui.NewSignal(false),
			repo:      ui.NewSignal(""),
			branch:    ui.NewSignal(""),
			base:      ui.NewSignal(""),
			roundEnd:  ui.NewSignal(""),
			rewritten: ui.NewSignal(false),
			commits:   ui.NewSignalFunc([]commit(nil), nil),
			busy:      ui.NewSignal(false),
			saving:    ui.NewSignal(false),
			errText:   ui.NewSignal(""),
		}
	}
	return a.reviewInboxState
}

func (a *app) ensureWorktreeOverview() *worktreeOverviewState {
	if a.wtOverviewState == nil {
		a.wtOverviewState = &worktreeOverviewState{
			open:     ui.NewSignal(false),
			entries:  ui.NewSignalFunc([]worktreeOverviewEntry(nil), nil),
			overlaps: ui.NewSignalFunc([]worktreeOverlap(nil), nil),
			busy:     ui.NewSignal(false),
		}
	}
	return a.wtOverviewState
}

func (a *app) ensureSquash() *squashState {
	if a.squashState == nil {
		a.squashState = &squashState{
			open:           ui.NewSignal(false),
			repo:           ui.NewSignal(""),
			baseRef:        ui.NewSignal(""),
			message:        ui.NewSignal(""),
			busy:           ui.NewSignal(false),
			errText:        ui.NewSignal(""),
			backup:         ui.NewSignal(""),
			published:      ui.NewSignal(false),
			confirmForce:   ui.NewSignal(false),
			checkState:     ui.NewSignal(""),
			checkErr:       ui.NewSignal(""),
			verifiedHead:   ui.NewSignal(""),
			verifiedBranch: ui.NewSignal(""),
			verifiedBase:   ui.NewSignal(""),
		}
	}
	return a.squashState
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

func (a *app) ensureConflictResolve() *conflictResolveState {
	if a.conflictResState == nil {
		a.conflictResState = &conflictResolveState{
			open:       ui.NewSignal(false),
			repo:       ui.NewSignal(""),
			filePath:   ui.NewSignal(""),
			operation:  ui.NewSignal("merge"),
			doc:        ui.NewSignalFunc(conflictDocument{}, nil),
			unresolved: ui.NewSignal(0),
			errText:    ui.NewSignal(""),
			saving:     ui.NewSignal(false),
		}
	}
	return a.conflictResState
}
