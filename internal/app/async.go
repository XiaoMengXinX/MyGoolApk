package app

import (
	"context"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base/toast"
	"github.com/nsgo-dev/nsgo/core"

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

const noticeLimit = 3

type appNotice struct {
	text string
	stop func() bool
}

// notice shows a transient message, such as a failed write.
func (a *App) notice(text string) {
	diaglog.Infof("notice: %s", text)
	notices := slices.Clone(a.toasts.GetUntracked())
	i := slices.IndexFunc(notices, func(n *appNotice) bool { return n.text == text })
	var n *appNotice
	if i >= 0 {
		n = notices[i]
		n.stop()
		notices = slices.Delete(notices, i, i+1)
	} else {
		n = &appNotice{text: text}
		if len(notices) == noticeLimit {
			notices[0].stop()
			notices = notices[1:]
		}
	}
	a.cx.Run(func() {
		n.stop = a.cx.AfterFunc(3*time.Second, func() { a.dismissNotice(n) })
	})
	a.toasts.Set(append(notices, n))
}

func (a *App) dismissNotice(n *appNotice) {
	n.stop()
	notices := slices.Clone(a.toasts.GetUntracked())
	a.toasts.Set(slices.DeleteFunc(notices, func(current *appNotice) bool { return current == n }))
}

func (a *App) noticeStack() core.Node {
	return core.Overlay{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{
		Left: core.Pt(0), Bottom: core.Pt(0), Width: core.Pct(100), AlignItems: core.AlignCenter,
		Padding: core.Edges{Left: 16, Right: 16, Bottom: 88}, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea},
	}, Children: []core.Node{toast.Stack[*appNotice, *appNotice]{
		Toasts: a.toasts.Get, Key: func(n *appNotice) *appNotice { return n },
		Placement: toast.AnchorBottomCenter, Style: core.Style{Width: core.Pt(360), MaxWidth: core.Pct(100)},
		Motion: toast.Motion{CollapsedPeek: 14, ExpandedGap: 8, CollapsedVisible: noticeLimit},
		OnCancel: func() {
			if notices := a.toasts.GetUntracked(); len(notices) > 0 {
				a.dismissNotice(notices[len(notices)-1])
			}
		},
		Toast: func(cx *core.Scope, get func() *appNotice) core.Node {
			n := core.Untracked(cx, get)
			close := func() { a.dismissNotice(n) }
			return toast.Toast{Label: n.text, Class: "bg-surface-container-high", SwipeDirection: toast.SwipeDown,
				Status: func() toast.Status { return toast.Present }, OnDismissRequest: close,
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, CornerRadius: 12,
					Padding: core.Edges{Left: 16, Right: 4, Top: 4, Bottom: 4}, Gap: 8},
				Children: []core.Node{
					core.Text{Content: n.text, Class: "text-on-surface", Style: fill.Merge(textStyle(textSecondary, 400))},
					iconAction(&symbols.Close, "关闭提示", close),
				}}
		},
	}}}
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
		return a.noticeStack()
	}}
}

func newNotices(cx *core.Scope) *core.Signal[[]*appNotice] {
	return core.NewSignalFunc(cx, []*appNotice(nil), func(a, b []*appNotice) bool { return slices.Equal(a, b) })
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
