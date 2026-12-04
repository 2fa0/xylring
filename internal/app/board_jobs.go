package app

import "errors"

// Board transactions run in submission order, including the final draft save
// when the window closes. Each still uses the shared filesystem lock.
func (a *app) runBoardJob(work func(), publish func()) {
	if a.win == nil {
		work()
		publish()
		return
	}
	previous := a.board.jobTail
	done := make(chan struct{})
	a.board.jobTail = done
	a.board.jobs++
	a.board.writeGen++
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		work()
		a.post(func() {
			a.board.jobs--
			if !a.closed {
				publish()
			}
		})
	}()
}

func (a *app) boardReplacing() bool {
	return a.board.storageBusy || a.board.importBusy
}

func (a *app) boardWriteTarget() boardWriteTarget {
	return boardWriteTarget{Path: a.board.loadedPath, InstanceID: a.board.file.InstanceID}
}

func (a *app) changeBoard(work func(boardWriteTarget) (boardFile, error), done func(error)) {
	finish := func(err error) {
		if done != nil {
			done(err)
		} else if err != nil {
			a.setBanner(err.Error(), "")
		}
	}
	if a.boardReplacing() {
		finish(errors.New(tr("看板正在切换或恢复，请稍后再试")))
		return
	}
	target := a.boardWriteTarget()
	var bf boardFile
	var err error
	a.runBoardJob(func() { bf, err = work(target) }, func() {
		if err == nil {
			a.applyBoardFile(bf, nil)
		}
		finish(err)
	})
}
