package app

import (
	"context"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"app/internal/diaglog"
)

// background runs work off the graph, then done on it with what work
// returned.
func background[T any](a *App, work func(context.Context) (T, error), done func(T, error)) {
	go func() {
		v, err := work(context.Background())
		a.cx.Post(func() { done(v, err) })
	}()
}

// backgroundErr is background for work that returns only its error.
func backgroundErr(a *App, work func(context.Context) error, done func(error)) {
	background(a, func(ctx context.Context) (struct{}, error) { return struct{}{}, work(ctx) },
		func(_ struct{}, err error) { done(err) })
}

// notice shows a transient message, such as a failed write.
func (a *App) notice(text string) {
	diaglog.Infof("notice: %s", text)
	a.toasts.Show(ui.ToastContent{Title: text, Duration: 3 * time.Second})
}

// toastLayer shows the app's toasts in the root or in a modal. A toast
// floats only over its own layer, which a later modal covers, so each
// modal holds one and the newest open modal shows the toasts, else the
// root. A modal passes whether it is open, so a closing one hands them
// back at once.
type toastLayer struct {
	a    *App
	open func() bool
	root bool
}

func (l toastLayer) Render(cx *core.Scope) core.Node {
	a := l.a
	layers := func() []*toastLayer { return a.toastLayers.GetUntracked() }
	if l.root {
		a.toastLayers.Set(append([]*toastLayer{&l}, layers()...))
	} else {
		a.toastLayers.Set(append(slices.Clone(layers()), &l))
	}
	cx.Cleanup(func() {
		a.toastLayers.Set(slices.DeleteFunc(slices.Clone(layers()), func(o *toastLayer) bool { return o == &l }))
	})
	return core.Show{When: func() bool {
		shown := a.toastLayers.Get()
		for i := len(shown) - 1; i >= 0; i-- {
			if shown[i].open() {
				return shown[i] == &l
			}
		}
		return false
	}, Then: func(*core.Scope) core.Node {
		return ui.Toasts{Toaster: a.toasts, Placement: ui.ToastBottom, Inset: 72}
	}}
}

func newToastLayers(cx *core.Scope) *core.Signal[[]*toastLayer] {
	return core.NewSignalFunc(cx, []*toastLayer(nil), func(a, b []*toastLayer) bool { return false })
}

// modalToasts is the toast layer of a modal shown while open holds.
func (a *App) modalToasts(open func() bool) core.Node {
	return toastLayer{a: a, open: open}
}

// shownModalToasts is the toast layer of a modal that is open while it is
// mounted.
func (a *App) shownModalToasts() core.Node {
	return a.modalToasts(func() bool { return true })
}

// rootToasts is the toast layer of the app's root, under every modal.
func (a *App) rootToasts() core.Node {
	return toastLayer{a: a, open: func() bool { return true }, root: true}
}
