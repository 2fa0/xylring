package app

import (
	"github.com/2fa0/xylring/internal/uikit"
	"github.com/egoist/mygo/ui"
)

type dialogView struct {
	open                    bool
	busy, preparing         bool
	generation, page, count int
	choice                  bool
	error, detail           string
}

type windowDialogs struct {
	write, fetch, push, discard, worktree, operation dialogView
	ring, folder, docker, recovery, quit, checkout   dialogView
	settings                                         settingsView
	board                                            boardDialogView
}

type settingsView struct {
	open, confirm, editor, customCLIAgent, dirty     bool
	globalDirty, localDirty, globalEmpty, localEmpty bool
	page, generation                                 int
	editorProbeGen                                   uint64
	editorDraft                                      string
	terminalProbeGen                                 uint64
	cliAgentProbeGen                                 uint64
	cliAgentDraft                                    string
	global, local                                    dialogView
	prefs                                            appPreferences
	appearance                                       string
	lightTheme, darkTheme                            string
}

type boardDialogView struct {
	newTask, link, snippet, importBackup, backups, storage, switchDir dialogView
	deleteTask, deleteNoteTask, deleteNote                            string
}

func (a *app) dialogsSnapshot() windowDialogs {
	b := &a.board
	d := windowDialogs{
		write:     dialogView{open: a.showWrite, busy: a.write.busy, preparing: a.write.preparing, generation: a.write.gen, count: len(a.write.remotes), choice: a.write.annotated, detail: a.write.kind, error: a.write.err},
		fetch:     dialogView{open: a.showFetch, busy: a.fetch.busy, preparing: a.fetch.preparing, generation: a.fetch.gen, count: len(a.fetch.remotes), error: a.fetch.err},
		push:      dialogView{open: a.showPush, detail: a.push.path},
		discard:   dialogView{open: a.showDiscard, detail: a.discard.file.rowKey()},
		worktree:  dialogView{open: a.showWorktreeRemove, busy: a.wtRemove.busy, generation: a.wtRemove.gen, error: a.wtRemove.err, detail: a.wtRemove.check.err},
		operation: dialogView{open: a.showOperation, busy: a.op.busy, preparing: !a.op.ready, generation: a.op.gen, page: a.op.hunk, count: len(a.op.stashes) + len(a.op.remotes), error: a.op.err, detail: a.op.output},
		folder:    dialogView{open: a.folderImport.open, busy: a.folderImport.busy, generation: a.folderImport.gen, error: a.folderImport.err},
		docker:    dialogView{open: a.docker.open, busy: a.docker.busy, generation: a.docker.gen, page: a.docker.selected, error: a.docker.err, count: len(a.docker.suggestions)},
		recovery:  dialogView{open: a.dockerWrites.recovery.open, busy: a.dockerWrites.recovery.busy, generation: a.dockerWrites.recovery.gen, error: a.dockerWrites.recovery.err},
		quit:      dialogView{open: a.quitGuard.open, choice: a.quitGuard.idle, detail: a.quitBusy() + a.quitGuard.repo},
		checkout:  dialogView{open: a.showCheckoutGuard, page: int(a.checkoutGuard.kind), count: a.checkoutGuard.dirtyCount, detail: a.checkoutGuard.repo + "\x00" + a.checkoutGuard.branch + "\x00" + shortHash(a.checkoutGuard.commitHash) + "\x00" + a.checkoutGuard.operation},
		settings:  a.settingsSnapshot(),
		board: boardDialogView{
			newTask:      dialogView{open: b.showNewModal, busy: b.newSaving, error: b.newErr},
			link:         dialogView{open: b.showLinkModal, busy: b.linkBusy, error: b.linkErr},
			snippet:      dialogView{open: b.showSnippet},
			importBackup: dialogView{open: b.showImportModal, busy: b.importBusy, error: b.importErr},
			backups:      dialogView{open: b.showBackupsModal, busy: b.storageBusy, count: len(b.backups), error: b.backupsErr},
			storage:      dialogView{open: b.showStorageModal, busy: b.storageBusy, preparing: !b.storageLoaded, error: b.storageErr},
			switchDir:    dialogView{open: b.showSwitchDirModal, busy: b.storageBusy, error: b.switchDirErr},
			deleteTask:   b.deleteTaskID, deleteNoteTask: b.deleteNoteTaskID, deleteNote: b.deleteNoteID,
		},
	}
	if tab := a.activeTab(); tab != nil {
		r := &tab.ring
		d.ring = dialogView{open: r.open, busy: r.busy, preparing: r.rulesBusy, count: len(r.ruleStatuses), detail: r.status, error: r.err}
	}
	return d
}

func (a *app) mountDialogs() {
	dialogs := a.windowDialogs
	views := []struct {
		state func(windowDialogs) dialogView
		draw  func()
	}{
		{func(d windowDialogs) dialogView { return d.write }, a.commitWriteModal},
		{func(d windowDialogs) dialogView { return d.fetch }, a.fetchModal},
		{func(d windowDialogs) dialogView { return d.push }, a.pushModal},
		{func(d windowDialogs) dialogView { return d.discard }, a.discardModal},
		{func(d windowDialogs) dialogView { return d.worktree }, a.worktreeRemoveModal},
		{func(d windowDialogs) dialogView { return d.ring }, a.ringModal},
		{func(d windowDialogs) dialogView { return d.operation }, a.operationModal},
		{func(d windowDialogs) dialogView { return d.folder }, a.folderImportModal},
		{func(d windowDialogs) dialogView { return d.docker }, a.dockerRepoModal},
		{func(d windowDialogs) dialogView { return d.recovery }, a.dockerRecoveryModal},
		{func(d windowDialogs) dialogView { return d.quit }, a.closeGuardModal},
		{func(d windowDialogs) dialogView { return d.checkout }, a.checkoutGuardModal},
	}
	for _, view := range views {
		ui.DynamicOn(func() dialogView { return view.state(dialogs.Get()) }, func(d dialogView) {
			if d.open {
				view.draw()
			}
		})
	}
	ui.DynamicOn(func() settingsView { return dialogs.Get().settings }, func(d settingsView) {
		if d.open {
			a.settingsModal()
		}
	})
	ui.DynamicOn(func() boardDialogView { return dialogs.Get().board }, func(boardDialogView) { a.boardModals() })
}

func (a *app) observeModelChanges(element ui.Element, before ...func(ui.InputEvent)) {
	c := ui.Current()
	var cancel func()
	element.ObserveInput(func(ev ui.InputEvent) {
		for _, handle := range before {
			handle(ev)
		}
		switch ev.Kind {
		case ui.InputKeyDown, ui.InputPointerDown, ui.InputPointerUp, ui.InputText:
			if cancel != nil {
				cancel()
			}
			cancel = c.After(0, a.updateWindowPage)
		}
	})
}

func (a *app) keyedModal(key string, open *bool, title string, width float32, busy bool, content, footer func(), onClose ...func()) {
	if !*open {
		return
	}
	visible := ui.NewSignal(true)
	ui.Watch(visible.Get, func(on, _ bool) {
		if !on && !busy {
			*open = false
			for _, close := range onClose {
				close()
			}
			a.updateWindowPage()
		}
	})
	uikit.Modal(key, visible, title, width, 0, func() bool { return busy }, content, footer, func(panel ui.Element) { a.observeModelChanges(panel) })
}
