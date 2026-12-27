package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
)

func composedEditor(body richeditor.View, focused func() bool, viewport func() *core.Ref, editMenu **core.Ref) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		view := body.Render(cx).(core.View)
		// RichEditor places the input and its scroll viewport in the same sizing box.
		children := view.Children[0].(core.View).Children
		input := children[0].(core.Input)
		scroll := children[1].(core.Scroll)
		content := scroll.Children[0].(core.View)
		*editMenu = input.Ref
		cx.Cleanup(func() {
			if *editMenu == input.Ref {
				*editMenu = nil
			}
		})
		if cx.Env().OS() == core.OSIOS && content.OnLongPress != nil {
			var composing bool
			composition := input.OnCompositionChange
			input.OnCompositionChange = func(event core.Composition) {
				composing = event.Composing
				composition(event)
			}
			children[0] = input
			content = dragComposerCaret(content, body, func() bool { return focused() && !composing })
		}
		// The composer owns the scroll offset, including while a selection is active.
		if !cx.Env().Desktop() {
			content = scrollComposerSelection(content, viewport)
		}
		children[1] = core.View{Style: scroll.Style, OnLayout: scroll.OnLayout, Children: []core.Node{content}}
		// The form's viewport clips the editor: a handle's knob hangs out above its first line.
		view.Style.Overflow = core.Visible
		return view
	})
}

func scrollComposerSelection(content core.View, viewport func() *core.Ref) core.View {
	// RichEditor places the selection handles just before its block drag handle.
	index := len(content.Children) - 2
	handles := content.Children[index].(core.Show)
	render := handles.Then
	handles.Then = func(cx *core.Scope) core.Node {
		group := render(cx).(core.Group)
		for i, node := range group {
			handle := node.(core.View)
			responder := *handle.Responder
			grant, move := responder.OnGrant, responder.OnMove
			release, terminate := responder.OnRelease, responder.OnTerminate
			var start core.Point
			var finger core.ResponderEvent
			var stop func() bool
			var scroll func(previous *core.Points)
			scroll = func(previous *core.Points) {
				stop = nil
				bounds, ok := content.Ref.Bounds()
				area, visible := viewport().Bounds()
				if !ok || !visible {
					return
				}
				move(finger)
				if previous != nil && *previous == bounds.Origin.Y {
					return
				}
				// A handle often starts near an edge, its knob beyond the
				// line: the form scrolls only once the finger has moved on
				// toward that edge.
				const edge, step, toward = core.Points(24), core.Points(12), core.Points(12)
				top, bottom := area.Origin.Y, area.Origin.Y+area.Size.Height
				y0, y1 := start.Y, finger.PagePosition.Y
				var y core.Points
				switch {
				case y1 < top+edge && y1 < y0-toward && bounds.Origin.Y < top:
					y = top - step
				case y1 > bottom-edge && y1 > y0+toward && bounds.Origin.Y+bounds.Size.Height > bottom:
					y = bottom + step
				default:
					return
				}
				content.Ref.RevealBox(core.Bounds{Origin: core.Point{Y: y - bounds.Origin.Y}}, core.RevealOptions{Vertical: core.ScrollAlignNearest})
				stop = cx.AfterFunc(32*time.Millisecond, func() { scroll(&bounds.Origin.Y) })
			}
			cancel := func() {
				if stop != nil {
					stop()
					stop = nil
				}
			}
			responder.OnGrant = func(e core.ResponderEvent) {
				start = e.PagePosition
				grant(e)
			}
			responder.OnMove = func(e core.ResponderEvent) {
				cancel()
				finger = e
				scroll(nil)
			}
			responder.OnRelease = func(e core.ResponderEvent) { cancel(); release(e) }
			responder.OnTerminate = func(e core.ResponderEvent) { cancel(); terminate(e) }
			handle.Responder = &responder
			group[i] = handle
		}
		return group
	}
	content.Children[index] = handles
	return content
}

func dragComposerCaret(content core.View, body richeditor.View, canGrab func() bool) core.View {
	editor := body.Editor
	longPress := content.OnLongPress
	pressDown := content.OnPressDown
	grabbed := false
	content.OnPressDown = func(e core.PressEvent) {
		grabbed = false
		pressDown(e)
	}
	content.OnLongPress = func(e core.PressEvent) {
		if sel, ok := editor.State().Selection.(*richeditor.TextSelection); ok && sel.Empty() && editor.Editable() && canGrab() {
			caret := body.Ref.PageBounds(sel.Head())
			p := e.PagePosition
			const grabSlop = 10
			grabbed = caret.Size.Height > 0 &&
				p.X >= caret.Origin.X-grabSlop && p.X <= caret.Origin.X+grabSlop &&
				p.Y >= caret.Origin.Y && p.Y <= caret.Origin.Y+caret.Size.Height
		}
		// Use the editor's long-press path to clear its keyboard buffer.
		longPress(e)
	}
	responder := *content.Responder
	responder.Claims = append(responder.Claims, core.TouchClaim{OnMove: true, Ask: func(e core.ResponderEvent) bool {
		return grabbed && e.Gesture.Touches == 1
	}})
	move := responder.OnMove
	responder.OnMove = func(e core.ResponderEvent) {
		if !grabbed {
			move(e)
			return
		}
		if pos, ok := editor.PosAtPageCoords(float64(e.PagePosition.X), float64(e.PagePosition.Y)); ok {
			state := editor.State()
			if selection := richeditor.TextSelectionAt(state.Doc, pos, pos); !selection.Eq(state.Selection) {
				editor.Dispatch(state.Tr().SetSelection(selection).ScrollIntoView())
			}
			content.Ref.ShowTextLoupe(e.PagePosition, body.Ref.PageBounds(pos))
		}
	}
	// Collapsing the word selection ends RichEditor's loupe. The caret
	// drag owns the replacement until the touch ends or is cancelled.
	hide := func() {
		if grabbed {
			content.Ref.HideTextLoupe()
		}
	}
	release, terminate := responder.OnRelease, responder.OnTerminate
	responder.OnRelease = func(e core.ResponderEvent) { hide(); release(e) }
	responder.OnTerminate = func(e core.ResponderEvent) { hide(); terminate(e) }
	content.Responder = &responder
	return content
}
