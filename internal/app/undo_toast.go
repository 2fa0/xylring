package app

import (
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	undoToastDuration = 8 * time.Second
	maxUndoEntries    = 16
	maxUndoTotalBytes = 16 << 20 // 16 MiB across queued undo snapshots
)

type undoToastView struct {
	valid   bool
	id      uint64
	message string
	label   string
	busy    bool
}

type undoEntry struct {
	id      uint64
	message string
	label   string
	scope   string
	bytes   int64
	busy    bool
	undo    func(done func(ok bool))
	cancel  func()
}

type undoToastState struct {
	seq     uint64
	entries []*undoEntry
	view    *ui.Signal[undoToastView]
}

func (a *app) ensureUndoSignal() *ui.Signal[undoToastView] {
	if a.undo.view == nil {
		a.undo.view = ui.NewSignal(undoToastView{})
	}
	return a.undo.view
}

func (a *app) publishUndoView() {
	sig := a.ensureUndoSignal()
	if len(a.undo.entries) == 0 {
		sig.Set(undoToastView{})
		return
	}
	top := a.undo.entries[len(a.undo.entries)-1]
	sig.Set(undoToastView{
		valid:   true,
		id:      top.id,
		message: top.message,
		label:   top.label,
		busy:    top.busy,
	})
}

func (a *app) armUndoTimer(entry *undoEntry) {
	if entry == nil || entry.busy || a.viewContext == nil {
		return
	}
	if entry.cancel != nil {
		entry.cancel()
		entry.cancel = nil
	}
	id := entry.id
	entry.cancel = a.viewContext.After(undoToastDuration, func() {
		a.expireUndo(id)
	})
}

func (a *app) expireUndo(id uint64) {
	for i, e := range a.undo.entries {
		if e.id != id {
			continue
		}
		if e.busy {
			return
		}
		e.cancel = nil
		a.undo.entries = append(a.undo.entries[:i], a.undo.entries[i+1:]...)
		a.publishUndoView()
		return
	}
}

func (a *app) undoTotalBytes() int64 {
	var total int64
	for _, e := range a.undo.entries {
		total += e.bytes
	}
	return total
}

func (a *app) evictUndoIfNeeded() {
	for len(a.undo.entries) > maxUndoEntries || a.undoTotalBytes() > maxUndoTotalBytes {
		idx := -1
		for i, e := range a.undo.entries {
			if !e.busy {
				idx = i
				break
			}
		}
		if idx < 0 {
			return
		}
		if a.undo.entries[idx].cancel != nil {
			a.undo.entries[idx].cancel()
			a.undo.entries[idx].cancel = nil
		}
		a.undo.entries = append(a.undo.entries[:idx], a.undo.entries[idx+1:]...)
	}
}

func (a *app) showUndo(message string, undo func()) {
	a.showUndoLabel(message, "撤销", undo)
}

func (a *app) showUndoLabel(message, label string, undo func()) {
	if undo == nil || message == "" {
		return
	}
	a.showUndoAsync(message, label, "", 0, func(done func(bool)) {
		undo()
		done(true)
	})
}

func (a *app) showUndoAsync(message, label, scope string, bytes int64, undo func(done func(ok bool))) {
	if undo == nil || message == "" {
		return
	}
	if label == "" {
		label = "撤销"
	}
	if bytes < 0 {
		bytes = 0
	}
	a.ensureUndoSignal()
	a.undo.seq++
	entry := &undoEntry{
		id:      a.undo.seq,
		message: message,
		label:   label,
		scope:   scope,
		bytes:   bytes,
		undo:    undo,
	}
	a.undo.entries = append(a.undo.entries, entry)
	a.evictUndoIfNeeded()
	a.armUndoTimer(entry)
	a.publishUndoView()
}

func (a *app) removeUndoByID(id uint64) {
	for i, e := range a.undo.entries {
		if e.id != id {
			continue
		}
		if e.cancel != nil {
			e.cancel()
			e.cancel = nil
		}
		a.undo.entries = append(a.undo.entries[:i], a.undo.entries[i+1:]...)
		a.publishUndoView()
		return
	}
}

func (a *app) dismissUndo(id uint64) {
	for i, e := range a.undo.entries {
		if e.id != id {
			continue
		}
		if e.busy {
			return
		}
		if e.cancel != nil {
			e.cancel()
			e.cancel = nil
		}
		a.undo.entries = append(a.undo.entries[:i], a.undo.entries[i+1:]...)
		a.publishUndoView()
		return
	}
}

func (a *app) clearUndo() {
	kept := a.undo.entries[:0]
	for _, e := range a.undo.entries {
		if e.busy {
			kept = append(kept, e)
			continue
		}
		if e.cancel != nil {
			e.cancel()
			e.cancel = nil
		}
	}
	a.undo.entries = kept
	if len(a.undo.entries) == 0 {
		a.undo.entries = nil
	}
	if a.undo.view != nil {
		a.publishUndoView()
	}
}

func (a *app) invalidateUndoScope(scope string) {
	if scope == "" || len(a.undo.entries) == 0 {
		return
	}
	kept := a.undo.entries[:0]
	changed := false
	for _, e := range a.undo.entries {
		if !e.busy && e.scope == scope {
			if e.cancel != nil {
				e.cancel()
				e.cancel = nil
			}
			changed = true
			continue
		}
		kept = append(kept, e)
	}
	if !changed {
		return
	}
	if len(kept) == 0 {
		a.undo.entries = nil
	} else {
		a.undo.entries = kept
	}
	a.publishUndoView()
}

func (a *app) triggerUndo(id uint64) {
	var target *undoEntry
	for _, e := range a.undo.entries {
		if e.id == id {
			target = e
			break
		}
	}
	if target == nil || target.busy {
		return
	}
	target.busy = true
	if target.cancel != nil {
		target.cancel()
		target.cancel = nil
	}
	a.publishUndoView()

	var once sync.Once
	finish := func(ok bool) {
		once.Do(func() {
			if ok {
				a.removeUndoByID(id)
				return
			}
			for _, e := range a.undo.entries {
				if e.id == id {
					e.busy = false
					a.armUndoTimer(e)
					a.publishUndoView()
					return
				}
			}
		})
	}
	target.undo(finish)
}

func (a *app) undoToastOverlay() {
	sig := a.ensureUndoSignal()
	ui.DynamicOn(sig.Get, func(entry undoToastView) {
		if !entry.valid {
			return
		}
		t := ui.Current().Theme()
		ui.Row().Key("undo-toast").
			Style(
				style.Position(style.Absolute),
				style.Right(24), style.Bottom(20),
				style.ZIndex(60),
				style.Gap(12), style.Align(style.Center),
				style.Padding(8, 12, 8, 14),
				style.Radius(max(t.Radius, 8)),
				style.Background(style.Palette.Background),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border),
				style.Shadow(style.BoxShadow{Y: 6, Blur: 18, Color: style.RGBA(0, 0, 0, 0.16)}),
				style.Enter(style.Opacity(0), style.Y(8)),
				style.Exit(style.Opacity(0), style.Y(6)),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionPane, Ease: ui.EaseOut}, Pose: true, Opacity: true}),
			).
			Children(func() {
				ui.Text(trMessage(entry.message)).
					Style(style.FontSize(13), style.TextColor(style.Palette.Text), style.SingleLine(true), style.MaxWidth(420))
				ui.Button(tr(entry.label)).Key("undo-toast-action").
					Disabled(entry.busy).
					Style(style.Padding(4, 10), style.FontSize(12), style.FontWeight(600), style.NoShrink(true)).
					OnClick(func() {
						a.triggerUndo(entry.id)
					})
				closeIconButton("undo-toast-close", tr("关闭提示")).
					Disabled(entry.busy).
					OnClick(func() {
						a.dismissUndo(entry.id)
					})
			})
	})
}
