package app

import (
	"context"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base/toast"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"app/internal/diaglog"
)

// background runs work off the graph for as long as the session lasts, then
// done on it with what work returned.
func background[T any](a *App, work func(context.Context) (T, error), done func(T, error)) {
	backgroundOn(a.cx, work, done)
}

// backgroundOn keeps the request alive until its owning page or session closes.
func backgroundOn[T any](cx *core.Scope, work func(context.Context) (T, error), done func(T, error)) {
	cx.Run(func() { runBackground(cx, cx.Context(), work, done) })
}

func runBackground[T any](cx *core.Scope, ctx context.Context, work func(context.Context) (T, error), done func(T, error)) {
	go func() {
		v, err := work(ctx)
		cx.Post(func() { done(v, err) })
	}()
}

// backgroundErr is background for work that returns only its error.
func backgroundErr(a *App, work func(context.Context) error, done func(error)) {
	background(a, func(ctx context.Context) (struct{}, error) { return struct{}{}, work(ctx) },
		func(_ struct{}, err error) { done(err) })
}

func (a *App) changeFollow(follow bool, name string, write func(context.Context) error, done func(error), cancel func()) {
	if follow {
		backgroundErr(a, write, done)
		return
	}
	diaglog.Infof("follow: opened unfollow confirmation")
	a.cx.ShowAlert(core.AlertConfig{
		Title: "取消关注？", Message: name, Cancelable: true,
		Actions: []core.AlertAction{{Label: "保留关注", Role: core.AlertCancel}, {Label: "取消关注", Role: core.AlertDestructive}},
	}, func(choice int) {
		diaglog.Infof("follow: unfollow confirmed=%t", choice == 1)
		if choice == 1 {
			backgroundErr(a, write, done)
		} else {
			cancel()
		}
	})
}

const (
	noticeLimit    = 3
	noticeLifetime = 3 * time.Second
)

var noticeMotion = toast.SonnerMotion()

type appNotice struct {
	text   string
	status *core.Signal[toast.Status]
	stop   func() bool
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
		if n.status.GetUntracked() == toast.Ending {
			n.status.Set(toast.Present)
		}
		notices = slices.Delete(notices, i, i+1)
	} else {
		n = &appNotice{text: text, status: core.NewSignal(a.cx, toast.Starting)}
		if len(notices) == noticeLimit {
			notices[0].stop()
			notices = notices[1:]
		}
	}
	a.cx.Run(func() {
		expiry := a.cx.AfterFunc(noticeLifetime, func() { a.dismissNotice(n) })
		n.stop = expiry
		if n.status.GetUntracked() == toast.Starting && !a.cx.Env().ReduceMotion() {
			entrance := a.cx.AfterFunc(noticeMotion.Duration, func() { n.status.Set(toast.Present) })
			n.stop = func() bool {
				stoppedEntrance := entrance()
				return expiry() || stoppedEntrance
			}
			return
		}
		n.status.Set(toast.Present)
	})
	a.toasts.Set(append(notices, n))
}

func (a *App) dismissNotice(n *appNotice) {
	if n.status.GetUntracked() == toast.Ending || !slices.Contains(a.toasts.GetUntracked(), n) {
		return
	}
	n.stop()
	remove := func() {
		notices := slices.Clone(a.toasts.GetUntracked())
		a.toasts.Set(slices.DeleteFunc(notices, func(current *appNotice) bool { return current == n }))
	}
	if a.cx.Env().ReduceMotion() {
		remove()
		return
	}
	n.status.Set(toast.Ending)
	a.cx.Run(func() { n.stop = a.cx.AfterFunc(noticeMotion.ExitDuration, remove) })
}

func (a *App) noticeStack() core.Node {
	motion := noticeMotion
	motion.ExpandedGap, motion.CollapsedVisible = 8, noticeLimit
	return core.Overlay{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{
		Left: core.Pt(0), Bottom: core.Pt(0), Width: core.Pct(100), AlignItems: core.AlignCenter,
		Padding: core.Edges{Left: 16, Right: 16, Bottom: 88}, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea},
	}, Children: []core.Node{toast.Stack[*appNotice, *appNotice]{
		Toasts: a.toasts.Get, Key: func(n *appNotice) *appNotice { return n },
		Placement: toast.AnchorBottomCenter, Style: core.Style{Width: core.Pt(360), MaxWidth: core.Pct(100)},
		Motion: motion,
		OnCancel: func() {
			notices := a.toasts.GetUntracked()
			for i := len(notices) - 1; i >= 0; i-- {
				if notices[i].status.GetUntracked() != toast.Ending {
					a.dismissNotice(notices[i])
					return
				}
			}
		},
		Toast: func(cx *core.Scope, get func() *appNotice) core.Node {
			n := core.Untracked(cx, get)
			close := func() { a.dismissNotice(n) }
			starting := core.Style{Opacity: core.Alpha(0), Transform: core.Transform{TranslateY: 16}}
			ending := core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.96}}
			iosGlass := isIOSGlass(cx)
			if iosGlass {
				// UIKit needs the glass and its ancestors at full opacity to sample the backdrop.
				starting = core.Style{Transform: core.Transform{TranslateY: 24}}
				ending = core.Style{Transform: core.Transform{TranslateY: 24}}
			}
			// Android clips translucent views to their bounds while compositing.
			// Leave room for the shadow without changing the stack's layout.
			const shadowOutset = 20 // 16dp blur plus 4dp offset
			return toast.Toast{Label: n.text, SwipeDirection: toast.SwipeDown,
				Status: n.status.Get, OnDismissRequest: close,
				StartingStyle: starting,
				EndingStyle:   ending,
				StyleFunc: func() core.Style {
					duration := motion.Duration
					if n.status.Get() == toast.Ending {
						duration = motion.ExitDuration
					}
					if cx.Env().ReduceMotion() {
						duration = 0
					}
					return core.Style{
						Transition: core.Transition{Duration: duration, Easing: core.EaseOut,
							Properties: core.TransitionOpacity | core.TransitionTransform},
					}
				},
				Style: core.Style{Margin: core.All(-shadowOutset), Padding: core.All(shadowOutset)},
				Children: []core.Node{func() core.Node {
					if isGlassUI(cx) {
						style := core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Left: 18, Right: 6, Top: 4, Bottom: 4}, Gap: 8}
						children := []core.Node{
							core.Text{Content: n.text, Class: "text-on-surface", Style: fill.Merge(textStyle(textSecondary, 500))},
							plainIconAction(&symbols.Close, "关闭提示", close),
						}
						if iosGlass {
							return row(style, "", append([]core.Node{glassTintedFill("surface-container-high", 0, 0.22, 24, false)}, children...)...)
						}
						return row(glassRegular(24, false).Merge(style).Merge(core.Style{Overflow: core.Hidden}), "bg-surface-container-high/94", children...)
					}
					return core.View{
						Class: "bg-surface-container-high",
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, CornerRadius: 12,
							Padding: core.Edges{Left: 16, Right: 4, Top: 4, Bottom: 4}, Gap: 8},
						StyleFunc: func() core.Style { return core.Style{Shadows: ui.FinOf(cx).Glass().Shadows} },
						Children: []core.Node{
							core.Text{Content: n.text, Class: "text-on-surface", Style: fill.Merge(textStyle(textSecondary, 400))},
							iconAction(&symbols.Close, "关闭提示", close),
						},
					}
				}()}}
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
