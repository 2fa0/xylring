package app

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// closeGuardState 是退出前唯一一次确认。allow 一旦置上，窗口就按用户的意愿关掉：
// 这条路径只通向退出，所以不需要复位。idle 区分「空闲时确认关闭」与「有写操作在跑」。
type closeGuardState struct {
	repo  string
	open  bool
	allow bool
	idle  bool
}

// 正在跑的写操作记在 app 上，而不是仓库标签上：关掉仓库不会停下已经发起的 Git，
// 那个仓库也不在 a.tabs 里了。键是开始顺序，退出确认只说最近开始的那一个。
// 只在主线程读写，和其他界面状态一样。
func (a *app) startGitWrite(label string) int {
	if a.writes == nil {
		a.writes = map[int]string{}
	}
	a.writeSeq++
	a.writes[a.writeSeq] = label
	return a.writeSeq
}

func (a *app) finishGitWrite(id int) { delete(a.writes, id) }

const unsavedBoardDrafts = "有未保存的看板草稿"
const unsavedConflictDrafts = "有未保存的冲突解决草稿"

// quitBusy 说明这一刻退出会放过哪个写操作。只认真正改仓库或远端状态的 Git 调用：
// fetch、读取历史和 diff 都能干净取消，看板写入在 OnClosed 里有 commitBoardDrafts
// 冲刷并在退出前等队列跑完；准备对话框里的读操作、打开弹窗时的查状态，都不会写东西。
func (a *app) quitBusy() string {
	label, newest := "", 0
	for id, name := range a.writes {
		if id > newest {
			label, newest = name, id
		}
	}
	if label != "" {
		return label
	}
	if a.hasFailedBoardDrafts() {
		return unsavedBoardDrafts
	}
	if a.hasAnyUnsavedConflictDrafts() {
		return unsavedConflictDrafts
	}
	return ""
}

// closeGuardHook 挂在窗口关上之前：有写操作在跑，或 Windows 上关闭主窗口时先拦住问一句再退。
// Windows 关闭按钮在右上角且紧邻 diff 视图关闭按钮，空闲时也做一次二次确认防止误关。
// 关窗口和 ⌘Q 都会走到这里，退出也是关窗口；系统注销、关机时 mygo 会忽略拦截，
// 那已经不是用户还能决定的事。
func (a *app) closeGuardHook(e *mygo.CloseEvent) {
	a.closeGuardHookForOS(e, runtime.GOOS)
}

func (a *app) closeGuardHookForOS(e *mygo.CloseEvent, goos string) {
	busy := a.quitBusy()
	if a.quitGuard.allow || (busy == "" && goos != "windows") {
		return
	}
	e.PreventDefault()
	a.quitGuard.repo = ""
	a.quitGuard.open = true
	a.quitGuard.idle = busy == ""
	if a.win == nil {
		a.updateWindowPage()
	}
	// OnClose 跑在原生关闭回调里，得自己把这一帧要回来，窗口才不会停在关了一半的样子。
	if a.win != nil {
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		a.win.Update(a.updateWindowPage)
	}
}

// closeGuardText 是确认框里那一句：说清正在做什么，以及退出的真实后果。退出只是关窗口，
// 已经交给 Git 的子进程不会被取消，所以不能说「退出会中断」。操作在确认期间结束时这句话
// 跟着变，不放着一个已经不成立的旧操作名；若本就是空闲时触发的关闭确认，则直接提示确认关闭。
func closeGuardText(busy string, idle bool) string {
	if busy == unsavedBoardDrafts {
		return tr("看板草稿尚未保存，仍要退出吗？")
	}
	if busy == unsavedConflictDrafts {
		return tr("存在未保存的冲突解决草稿，仍要退出吗？")
	}
	if busy != "" {
		return fmt.Sprintf(tr("%s，退出不会取消这次操作。"), trMessage(busy))
	}
	if idle {
		return tr("确认关闭主窗口？")
	}
	return tr("操作已完成。")
}

func (a *app) closeGuardModal() {
	d := &a.quitGuard
	if !d.open {
		return
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	if path := d.repo; path != "" {
		a.keyedModal("close-repo-drafts", &d.open, tr("关闭仓库？"), 420, false, func() {
			ui.Text(tr("关闭仓库将丢弃未保存的冲突解决草稿。"))
		}, func() {
			ui.Button(tr("取消")).OnClick(func() { *d = closeGuardState{}; a.updateWindowPage() })
			dangerButton("discard-conflict-drafts", tr("放弃草稿并关闭")).OnClick(func() { *d = closeGuardState{}; a.closeRepoTreeConfirmed(path) })
		})
		return
	}
	a.keyedModal("close-guard-modal", &d.open, tr("退出 Xylring？"), 420, false, func() {
		ui.Text(closeGuardText(a.quitBusy(), d.idle)).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
	}, func() {
		// TODO(mygo 1.0): this handler changes d.open, d.idle, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("先不退出")).Key("close-guard-stay").OnClick(func() {
			d.open = false
			d.idle = false
		})
		dangerButton("close-guard-quit", tr("仍要退出")).OnClick(func() {
			d.open = false
			d.idle = false
			d.allow = true
			if a.win != nil {
				a.win.Close()
			}
		})
	})
}
