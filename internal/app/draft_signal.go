package app

import "github.com/egoist/mygo/ui"

// draftSignal binds a retained widget to the scalar draft used by a
// dialog's existing validation and submission code.
func draftSignal[T comparable](draft *T) *ui.Signal[T] {
	signal := ui.NewSignal(*draft)
	ui.Watch(signal.Get, func(value, _ T) { *draft = value })
	return signal
}
