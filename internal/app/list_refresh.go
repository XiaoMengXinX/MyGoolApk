package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

const (
	listRefreshRoom core.Points = 56
	// Keep the indicator up long enough for its reveal on a fast response.
	listRefreshMinimum = 500 * time.Millisecond
)

type pagerListView struct {
	list       core.List
	refreshTop func() core.Points
}

func (v pagerListView) Render(cx *core.Scope) core.Node {
	list := v.list
	if list.OnRefresh == nil {
		return list
	}

	pull := core.NewAnimatedValue(cx, 0)
	active := list.Refreshing
	visible := core.NewSignal(cx, false)
	closing := core.NewSignal(cx, false)
	rebound := core.NewAnimatedValue(cx, 0)
	// Keep the icon's release gradual even if the native offset closes first.
	displayPull := core.Add(pull, core.Interpolate(core.Sub(rebound, pull), core.Interpolation{
		Input: []float64{0, 1}, Output: []float64{0, 1},
		ExtrapolateLeft: core.ExtrapolateClamp, ExtrapolateRight: core.ExtrapolateExtend,
	}))

	var shownAt time.Time
	var stopReturn func() bool
	var dragging bool
	onDragStart, onDragEnd, onScrollEnd := list.OnScrollDragStart, list.OnScrollDragEnd, list.OnScrollEnd
	hide := func() {
		if stopReturn != nil {
			stopReturn()
			stopReturn = nil
		}
		if cx.Env().OS() == core.OSAndroid && !cx.Env().ReduceMotion() {
			// Android retracts the refresh space over 300 ms after Refreshing clears.
			closing.Set(true)
			cx.AfterFunc(350*time.Millisecond, func() { closing.Set(false) })
		}
		visible.Set(false)
	}
	list.OnScrollDragStart = func(e core.ScrollEvent) {
		dragging = true
		rebound.Set(0)
		closing.Set(false)
		if stopReturn != nil {
			hide()
		}
		if onDragStart != nil {
			onDragStart(e)
		}
	}
	list.OnScrollDragEnd = func(e core.ScrollEvent) {
		dragging = false
		if !core.Untracked(cx, active) && !visible.GetUntracked() && !cx.Env().ReduceMotion() && e.Offset.Y < 0 {
			rebound.Set(float64(-e.Offset.Y))
			cx.StartAnimation(core.Timing(rebound, 0, core.TimingConfig{
				Duration: 300 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut),
			}), nil)
		}
		if onDragEnd != nil {
			onDragEnd(e)
		}
	}
	list.OnScrollEnd = func(e core.ScrollEvent) {
		if stopReturn != nil && e.Offset.Y >= -0.5 {
			hide()
		}
		if onScrollEnd != nil {
			onScrollEnd(e)
		}
	}
	finish := func() {
		if cx.Env().OS() != core.OSIOS || dragging || cx.Env().ReduceMotion() {
			hide()
			return
		}
		// Animate to the resting offset before removing the native refresh inset.
		pull.Read(cx, func(distance float64) {
			if core.Untracked(cx, active) {
				return
			}
			if dragging || distance < 1 {
				hide()
				return
			}
			list.Ref.ScrollTo(core.Point{}, true)
			// UIKit can omit its completion event when the scroll is interrupted.
			stopReturn = cx.AfterFunc(450*time.Millisecond, hide)
		})
	}
	cx.Effect(func() {
		if active() {
			if stopReturn != nil {
				stopReturn()
				stopReturn = nil
			}
			shownAt = cx.Now()
			visible.Set(true)
		} else if visible.GetUntracked() {
			if left := listRefreshMinimum - cx.Now().Sub(shownAt); left > 0 {
				cx.AfterFunc(left, finish)
			} else {
				finish()
			}
		}
	})
	list.Refreshing = func() bool { return active() || visible.Get() }
	showSpinner := core.NewMemo(cx, func() bool { return list.Refreshing() || closing.Get() })
	list.Behavior.RefreshIndicator = listRefreshRoom
	list.PullValue = pull

	distance := []float64{0, float64(listRefreshRoom)}
	rotation := &core.AnimatedStyle{Rotate: core.Interpolate(displayPull, core.Interpolation{
		Input: distance, Output: []float64{0, 360}, Extrapolate: core.ExtrapolateExtend,
	})}
	iconSize := core.Points(24)
	if isGlassUI(cx) {
		iconSize = 22
	}
	badgeContent := core.Dynamic(func(*core.Scope) core.Node {
		if showSpinner.Get() {
			return spinner()
		}
		return core.View{
			StyleFunc: func() core.Style {
				if cx.Env().ReduceMotion() {
					return core.Style{}
				}
				return core.Style{Animated: rotation}
			},
			Children: []core.Node{icon(&symbols.Refresh, iconSize, "text-on-surface-variant")},
		}
	})
	indicatorChild := core.Node(badgeContent)
	if isGlassUI(cx) {
		badgeStyle := core.Style{
			Width: core.Pt(38), Height: core.Pt(38),
			CornerRadius: 19, BorderCurve: core.BorderCurveContinuous,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
		}
		if isIOSGlass(cx) {
			indicatorChild = core.View{
				Style:    glassRegular(19, false).Merge(badgeStyle),
				Children: []core.Node{badgeContent},
			}
		} else {
			// On macOS, avoid mounting an invisible idle NSGlassEffectView per list
			// (which stalls live window resize); only attach glass while visible.
			indicatorChild = core.View{
				Style: badgeStyle,
				StyleFunc: func() core.Style {
					if showSpinner.Get() && !isMacResizing(cx) {
						return glassRegular(19, false)
					}
					return core.Style{}
				},
				Children: []core.Node{badgeContent},
			}
		}
	}
	indicator := core.View{
		PointerEvents: core.PointerEventsNone,
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(0),
			Height: core.Pt(listRefreshRoom), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			Animated: &core.AnimatedStyle{
				TranslateY: core.Interpolate(displayPull, core.Interpolation{Input: distance, Output: []float64{-28, 0}, Extrapolate: core.ExtrapolateClamp}),
				Opacity:    core.Interpolate(displayPull, core.Interpolation{Input: distance, Output: []float64{0, 1}, Extrapolate: core.ExtrapolateClamp}),
			}},
		Children: []core.Node{indicatorChild},
	}
	if v.refreshTop != nil {
		indicator.StyleFunc = func() core.Style { return core.Style{Top: core.Pt(v.refreshTop())} }
	}
	return core.View{Style: fill.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{list, indicator}}
}
