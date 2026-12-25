package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

const (
	sheetEnterDuration = 280 * time.Millisecond
	sheetExitDuration  = 200 * time.Millisecond
)

func iosSheet(open func() bool, onClose func(), class string, style func() core.Style, children []core.Node) core.Node {
	return core.Presence{When: open, Wait: true, Then: func(cx *core.Scope) core.Node {
		reduced := core.Untracked(cx, cx.Env().ReduceMotion)
		entered := core.NewSignal(cx, reduced)
		if !reduced {
			cx.RequestAnimationFrame(func(time.Time) { entered.Set(true) })
		}
		started := time.Now()
		noteFrameActivity()
		var height, exitHeight core.Points
		var finishExit func()
		cx.OnExit(func(done func()) {
			if reduced {
				done()
				return
			}
			noteFrameActivity()
			exitHeight = height
			finishExit = done
		})
		motion := func(property core.TransitionProperty) core.Transition {
			tr := core.Transition{Properties: property, Duration: sheetEnterDuration, Easing: core.EaseOut}
			if !cx.Present() {
				tr.Duration, tr.Easing = sheetExitDuration, core.EaseInOut
			}
			return tr
		}
		close := func() {
			if core.Untracked(cx, cx.Present) {
				onClose()
			}
		}
		drag := core.NewAnimatedValue(cx, 0)
		down := core.Interpolate(drag, core.Interpolation{
			Input: []float64{0, 1}, Output: []float64{0, 1}, ExtrapolateRight: core.ExtrapolateExtend,
		})
		extent := core.NewAnimatedValue(cx, 1)
		scrim := core.Interpolate(core.Div(down, extent), core.Interpolation{
			Input: []float64{0, 1}, Output: []float64{1, 0},
		})
		// Keep gesture bindings on the inner layers so the outer layers use
		// Core Animation for the timed slide and fade.
		backdrop := core.View{Style: fillAbs, NoFocus: true, OnPress: func(core.PressEvent) { close() },
			StyleFunc: func() core.Style {
				var opacity float32
				if entered.Get() && cx.Present() {
					opacity = 1
				}
				return core.Style{Opacity: core.Alpha(opacity), Transition: motion(core.TransitionOpacity)}
			},
			Children: []core.Node{core.View{PointerEvents: core.PointerEventsNone, Style: fillAbs.Merge(core.Style{
				Background: core.RGBA(0, 0.32), Animated: &core.AnimatedStyle{Opacity: scrim},
			})}},
		}
		var panelStyle core.Style
		clock := core.NewAnimatedValue(cx, 0)
		var hold *core.AnimationRun
		panel := core.View{
			Class: class, Style: core.Style{Animated: &core.AnimatedStyle{TranslateY: paced(down, clock)}}, StyleFunc: func() core.Style {
				if cx.Present() {
					panelStyle = style()
				}
				return panelStyle
			},
			Role: core.RoleDialog, NoFocus: true, OnPress: func(core.PressEvent) {},
			PanActivation:    core.PanActivation{ActiveOffsetY: 8, FailOffsetX: 12},
			PanScrollHandoff: true,
			PanValues:        core.AnimatedXY{Y: drag},
			OnPan: func(e core.PanEvent) {
				switch e.Phase {
				case core.GestureBegan:
					// A PanValues gesture alone does not keep ProMotion ticking at full rate.
					if hold == nil && core.Untracked(cx, cx.Present) {
						hold = cx.StartAnimation(core.Loop(core.Timing(clock, 1, core.TimingConfig{Duration: time.Second}), 0), nil)
					}
					noteFrameActivity()
				case core.GestureEnded, core.GestureCancelled:
					if hold != nil {
						hold.Stop()
						hold = nil
					}
					if e.Phase == core.GestureEnded && e.Values.Y > 0 && (e.Values.Y >= 0.3*height || e.Velocity.Y >= 800) {
						close()
					}
					if core.Untracked(cx, open) {
						if reduced {
							drag.Set(0)
						} else {
							cx.StartAnimation(core.Timing(drag, 0, core.TimingConfig{Duration: sheetExitDuration, Easing: core.BezierEasing(core.EaseOut)}), nil)
						}
					}
				}
			},
			Children: children,
		}
		surface := core.View{
			Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
			StyleFunc: func() core.Style {
				s := core.Style{Transition: motion(core.TransitionTransform)}
				if !entered.Get() || !cx.Present() {
					s.Transform.TranslateYPercent = 100
				}
				if !cx.Present() {
					// Keep the sheet anchored while its content or keyboard insets change.
					if exitHeight > 0 {
						s.Height = core.Pt(exitHeight)
					}
					s.PointerEvents = core.PointerEventsNone
				}
				return s
			},
			OnTransitionEnd: func() {
				if finishExit != nil {
					finishExit()
				}
			},
			OnLayout: func(b core.Bounds) {
				h := max(b.Size.Height, 1)
				if height == h {
					return
				}
				if height == 0 {
					diaglog.Observe("sheet-layout", time.Since(started), true)
				}
				height = h
				extent.Set(float64(h))
			},
			Children: []core.Node{panel},
		}
		// A drag from the left edge to the right lowers the sheet by as much as
		// the finger moves, as a drag down does.
		edge := core.View{
			TestID: "sheet-back-edge",
			Style:  core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Bottom: core.Pt(0), Width: core.Pt(backEdgeWidth)},
			StyleFunc: func() core.Style {
				if !cx.Present() {
					return core.Style{PointerEvents: core.PointerEventsNone}
				}
				return core.Style{}
			},
			PanActivation: core.PanActivation{ActiveOffsetX: 8, FailOffsetY: 12},
			PanValues:     core.AnimatedXY{X: drag},
			OnPan: func(e core.PanEvent) {
				e.Values.Y, e.Velocity.Y = e.Values.X, e.Velocity.X
				panel.OnPan(e)
			},
		}
		return core.Overlay{Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100)},
			PointerEvents: core.PointerEventsBoxNone, OnCancel: close,
			Children: []core.Node{backdrop, surface, edge}}
	}}
}
