package app

import "github.com/nsgo-dev/nsgo/core"

// sideScroll is a row that scrolls sideways, as a horizontal core.Scroll with
// no indicator. On desktop, overflowing rows take either wheel axis and
// also support dragging sideways with the mouse.
type sideScroll struct {
	KeepKeyboard bool
	NativeWheel  bool // Leave vertical wheel events to the surrounding feed.
	OffsetValues core.AnimatedXY
	Style        core.Style
	Children     []core.Node
}

func (s sideScroll) Render(cx *core.Scope) core.Node {
	scroll := core.Scroll{Horizontal: true, HideIndicator: true, OffsetValues: s.OffsetValues, Style: s.Style, Children: s.Children}
	if s.KeepKeyboard {
		scroll.Behavior.KeyboardShouldPersistTaps = core.KeyboardTapsAlways
	}
	if !hoverable {
		return scroll
	}
	var ref core.Ref
	var offset, view, content, from core.Points
	var glide func()
	to := func(x core.Points) {
		offset = min(max(x, 0), max(content-view, 0))
		ref.ScrollTo(core.Point{X: offset}, false)
	}
	scroll.Ref = &ref
	scroll.OnLayout = func(b core.Bounds) { view = b.Size.Width }
	scroll.OnScroll = func(e core.ScrollEvent) {
		if !e.Stale {
			offset = e.Offset.X
		}
	}
	track := core.View{
		Style:         core.Style{Direction: core.Row, FlexShrink: core.NoShrink},
		OnLayout:      func(b core.Bounds) { content = b.Size.Width },
		PanActivation: core.PanActivation{ActiveOffsetX: 6, FailOffsetY: 6},
		OnPan: func(e core.PanEvent) {
			switch e.Phase {
			case core.GestureBegan:
				if glide != nil {
					glide()
				}
				from = offset
			case core.GestureChanged:
				to(from - e.Translation.X)
			case core.GestureEnded:
				// The glide starts at the pointer's speed: an ease-out cubic
				// starts at three times its mean.
				x := from - e.Translation.X
				distance := -e.Velocity.X * core.Points(glideTime.Seconds()/3)
				glide = cx.Animate(glideTime, easeOutCubic, func(k float64) { to(x + distance*core.Points(k)) })
			}
		},
		Children: s.Children,
	}
	if !s.NativeWheel {
		track.OnWheel = func(e core.WheelEvent) bool {
			if content <= view {
				return false
			}
			delta := e.Delta.X
			if max(e.Delta.Y, -e.Delta.Y) > max(delta, -delta) {
				delta = e.Delta.Y
			}
			if glide != nil {
				glide()
				glide = nil
			}
			to(offset - delta)
			return true
		}
	}
	scroll.Children = []core.Node{track}
	return scroll
}
