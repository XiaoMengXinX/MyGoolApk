package app

import (
	"context"
	"fmt"
	"math"
	"path"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/mobile"

	"app/internal/backend"
	"app/internal/diaglog"
)

// tapWindow is how long a tap waits for a second one before it closes the
// viewer.
const tapWindow = 220 * time.Millisecond

// viewer is the pictures the viewer shows.
type viewer struct {
	images  []viewerImage
	index   int
	closing bool
}

type viewerImage struct {
	backend.Image
	data []byte
	name string
}

// viewerMotion is how long the viewer takes to fade in and out.
const viewerMotion = 180 * time.Millisecond

// openImages shows the pictures of a post from the one at index, over the
// page that shows them: the viewer is no page of the stack, so a picture
// dragged away shows that page behind it.
func (a *App) openImages(images []backend.Image, index int) {
	if len(images) == 0 {
		return
	}
	items := make([]viewerImage, len(images))
	for i, im := range images {
		items[i].Image = im
	}
	a.openViewer(items, max(0, min(index, len(items)-1)))
}

func (a *App) openPicture(src core.ImageSource) {
	a.openViewer([]viewerImage{{
		Image: backend.Image{Width: int(src.Size.Width), Height: int(src.Size.Height)},
		data:  src.Data, name: "私信图片",
	}}, 0)
}

func (a *App) openViewer(images []viewerImage, index int) {
	if a.viewing.GetUntracked() != nil {
		return
	}
	diaglog.Infof("nav: open viewer at picture %d of %d", index+1, len(images))
	noteFrameActivity()
	a.viewerShown.Set(false)
	v := &viewer{images: images, index: index}
	a.viewing.Set(v)
	// The app owns the viewer's timers, not the row or sheet that opened or
	// closed it, which may go first.
	a.cx.Run(func() {
		a.cx.AfterFunc(16*time.Millisecond, func() {
			if !v.closing {
				a.viewerShown.Set(true)
			}
		})
	})
}

// closeViewer fades the viewer out, then takes it away.
func (a *App) closeViewer() {
	v := a.viewing.GetUntracked()
	if v == nil || v.closing {
		return
	}
	v.closing = true
	diaglog.Infof("nav: close viewer")
	a.viewerShown.Set(false)
	a.cx.Run(func() {
		a.cx.AfterFunc(viewerMotion, func() {
			if a.viewing.GetUntracked() == v {
				a.viewing.Set(nil)
			}
		})
	})
}

// viewerLayer holds the viewer over everything else while it is open.
func (a *App) viewerLayer() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		v := a.viewing.Get()
		if v == nil {
			return core.Group{}
		}
		bars := core.StatusBarSetting{Foreground: core.StatusBarLight}
		if cx.Env().OS() == core.OSAndroid {
			bars.Immersive = core.ToggleOn
		}
		return core.Modal{
			Animation:      core.ModalNone,
			Android:        core.AndroidModalProps{StatusBarTranslucent: true},
			OnRequestClose: func(string) { a.closeViewer() },
			StatusBar:      bars,
			Children:       []core.Node{core.View{Style: fillAbs, Children: []core.Node{a.viewerPage(cx, v)}}, a.modalToasts(a.viewerShown.Get)},
		}
	})
}

// dismissDistance is how far a picture is dragged up or down before letting
// go closes the viewer.
const dismissDistance core.Points = 120

// glideTime is how long a zoomed picture glides on after a fling.
const glideTime = 600 * time.Millisecond

// Android ends the app when it draws a bitmap above 100 MiB. Budget eight
// bytes per pixel for a wide-color decode.
const maxLongImagePixels = 100 * (1 << 20) / 8

// Direct3D 11 draws nothing for a picture with a longer side.
const maxDirect3DSide = 16384

// easeOutCubic is 1-(1-t)³.
var easeOutCubic = core.Curve{X1: 0.33, Y1: 1, X2: 0.68, Y2: 1}

// The picture settles more quickly than a full tab page.
var viewerPageSpring = core.SpringConfig{Stiffness: 520, Damping: 46}

// viewerPage is the full-screen picture viewer: black, a page per picture
// that pinches, double taps and drags on a held second tap to zoom, a tap to
// close, a drag up or down to close and a long press for picture actions.
func (a *App) viewerPage(cx *core.Scope, v *viewer) core.Node {
	width := core.NewSignal(cx, core.Points(0))
	height := core.NewSignal(cx, core.Points(0))
	pos := core.NewSignal(cx, float32(v.index))
	menuOpen := core.NewSignal(cx, false)
	var held viewerImage
	showMenu := func(item viewerImage) {
		held = item
		menuOpen.Set(true)
	}
	// zoomed says a picture is magnified, whose drags pan it instead.
	zoomed := core.NewSignal(cx, false)
	// quick is the second tap held down, if any, whose drag zooms the picture,
	// and holding keeps the scroll views from taking it.
	var quick *quickZoom
	holding := core.NewSignal(cx, false)
	// closing waits for a second tap before the first closes the viewer.
	var closing func() bool
	dragY := core.NewSignal(cx, core.Points(0))
	dragging := core.NewSignal(cx, false)
	var pager core.Ref
	page := v.index // the picture shown, which a new width keeps in view
	var laidOut core.Points

	// current also includes an explicitly requested destination, so its page
	// can be built before the animation brings it into view.
	current := core.NewSignal(cx, v.index)
	// near is the page nearest the pictures as they move, which builds the
	// pages beside it before a quick run of flicks reaches them.
	near := core.NewSignal(cx, v.index)
	// Decode HDR around the last settled page, keeping its bitmap through drags.
	settled := core.NewSignal(cx, v.index)
	var slide *pageSlide
	if cx.Env().OS() == core.OSIOS {
		slide = newPageSlide(cx, width, len(v.images))
		slide.spring = viewerPageSpring
		slide.onPanStart = func(x float64) {
			near.Set(max(0, min(int(math.Round(-x/float64(width.GetUntracked()))), len(v.images)-1)))
			noteFrameActivity()
		}
		slide.onRest = func() { settled.Set(page); near.Set(page) }
	}
	selectPage := func(i int) {
		page = i
		current.Set(i)
		if slide != nil {
			pos.Set(float32(i))
		}
	}
	hdrAhead := 0
	if cx.Env().OS() == core.OSAndroid {
		hdrAhead = 1 // Android decodes off the UI thread at the fitted size.
	}
	liveVideo, liveControl := a.viewerLivePhoto(cx, v, current.Get, zoomed.Get, menuOpen.Get)
	reportPage := func(e core.ScrollEvent, atRest bool) {
		if e.Stale || e.Size.Width <= 0 || e.Size.Width != laidOut {
			return
		}
		p := e.Offset.X / e.Size.Width
		pos.Set(float32(p))
		i := max(0, min(int(p+0.5), len(v.images)-1))
		near.Set(i)
		aligned := math.Abs(float64(p-core.Points(i))) < 0.005
		if aligned || atRest {
			page = i
			current.Set(i)
		}
		if atRest && aligned {
			settled.Set(i)
		}
	}
	goTo := func(i int) {
		w := width.GetUntracked()
		if w <= 0 {
			return
		}
		selectPage(i)
		if slide != nil {
			slide.show(&pager, i, true)
			return
		}
		target := core.Point{X: core.Points(i) * w}
		if math.Abs((float64(pos.GetUntracked())-float64(i))*float64(w)) <= 0.5 {
			pager.ScrollTo(target, false)
			settled.Set(i)
		} else {
			pager.ScrollTo(target, true)
		}
	}
	isDesktop := cx.Env().Desktop()
	holdForMenu := func(item viewerImage) func(core.PressEvent) {
		if isDesktop {
			return nil
		}
		return func(core.PressEvent) {
			if quick == nil || !quick.moved {
				showMenu(item)
			}
		}
	}
	// The keyboard's arrows go between the pictures, as a desktop's viewers do.
	turn := func(d int) {
		if i := min(max(current.GetUntracked()+d, 0), len(v.images)-1); i != current.GetUntracked() {
			goTo(i)
		}
	}
	cx.OnKey("left", func() { turn(-1) })
	cx.OnKey("right", func() { turn(1) })
	// zooms are the pictures built, by page, for a drag on a zoomed one.
	zooms := map[int]*zoomPage{}
	activeOriginal := core.NewSignal(cx, (*viewerOriginal)(nil))
	var wheel func(core.WheelEvent) bool
	if isDesktop {
		pageWheel := pagedWheel(func(to core.Point, animated bool) {
			if animated {
				goTo(int(to.X/width.GetUntracked() + 0.5))
			} else {
				pager.ScrollTo(to, false)
			}
		}, width.GetUntracked, len(v.images), current.GetUntracked, turn)
		wheel = func(e core.WheelEvent) bool {
			zp := zooms[current.GetUntracked()]
			if zp != nil && (zoomed.GetUntracked() || zp.tall() && absPoints(e.Delta.Y) > absPoints(e.Delta.X)) {
				to := zp.clamp(core.Point{X: zp.off.X - e.Delta.X, Y: zp.off.Y - e.Delta.Y})
				if zoomed.GetUntracked() || e.Touchpad || absPoints(to.Y-zp.off.Y) > 0.5 {
					zp.ref.ScrollTo(to, false)
					return true
				}
				// A wheel at a tall picture's end goes on to the next one.
			}
			return pageWheel(e)
		}
	}
	// pinched is when a picture's zoom last changed: a pinch, whose fingers
	// the pans over the pictures must leave alone.
	var pinched time.Time
	// glide carries on a zoomed picture the App drags after the finger lets go,
	// as its scroll view's own fling does; stopGlide stops it, saying whether it ran.
	var glide func()
	stopGlide := func() bool {
		if glide == nil {
			return false
		}
		glide()
		glide = nil
		return true
	}
	pages := make([]core.Node, len(v.images))
	built := func(i int) bool {
		return width.Get() > 0 && (max(i-current.Get(), current.Get()-i) <= 1 || max(i-near.Get(), near.Get()-i) <= 1)
	}
	for i := range v.images {
		i := i
		item := v.images[i]
		im := item.Image
		pages[i] = core.Show{
			When: func() bool { return built(i) },
			Then: func(cx *core.Scope) core.Node {
				var zoom core.Ref
				zp := &zoomPage{ref: &zoom, scale: 1}
				zooms[i] = zp
				cx.Cleanup(func() {
					if zooms[i] == zp {
						delete(zooms, i)
					}
				})
				// A picture left zoomed comes back whole.
				cx.Effect(func() {
					if current.Get() != i && zp.scale > 1.05 {
						zp.scale = 1
						zoom.ZoomTo(1, nil, false)
					}
				})
				// A single tap closes the viewer once the double tap's window has
				// passed; a second tap zooms in on its point, or out again.
				press := func(e core.PressEvent) {
					if stopGlide() || quick != nil && quick.moved {
						return // a tap on a gliding picture stops it, as on a fling
					}
					if closing != nil || quick != nil {
						quick = nil
						if closing != nil {
							closing()
							closing = nil
						}
						if zp.scale > 1.05 {
							zoom.ZoomTo(1, nil, true)
						} else {
							zoom.ZoomTo(2.5, &e.Position, true)
						}
						return
					}
					closing = cx.AfterFunc(tapWindow, func() { closing = nil; a.closeViewer() })
				}
				fitted := func() core.Size {
					return viewerImageSize(im, core.Size{Width: width.Get(), Height: height.Get()})
				}
				// The platform tells where a picture is once it moves.
				cx.Effect(func() {
					size := fitted()
					if zp.scale <= 1.05 {
						zp.content, zp.size = size, core.Size{Width: width.Get(), Height: height.Get()}
					}
				})
				zoomedHere := core.NewSignal(cx, false)
				selected := func() bool { return current.Get() == i }
				if isHDRPhoto(im.URL) {
					ahead := 0
					if core.Untracked(a.cx, a.showsHDR) {
						ahead = hdrAhead
					}
					selected = func() bool {
						distance := settled.Get() - i
						return max(distance, -distance) <= ahead
					}
				}
				pictures, original := a.viewerPictures(cx, item, selected, zoomedHere.Get, fitted)
				cx.Effect(func() {
					if current.Get() == i {
						activeOriginal.Set(original)
					}
				})
				scroll := core.Scroll{
					Ref: &zoom, MinZoomScale: 1, MaxZoomScale: maxViewerZoom, CenterContent: true, HideIndicator: true,
					// Android can stop a zoom rebound outside the limits on the next touch.
					NoBouncesZoom: cx.Env().OS() == core.OSAndroid,
					BehaviorFunc:  func() core.ScrollBehavior { return core.ScrollBehavior{NoScroll: holding.Get()} },
					OnScroll: func(e core.ScrollEvent) {
						zp.off, zp.content, zp.size = e.Offset, e.ContentSize, e.Size
						if e.ZoomScale != zp.scale {
							pinched = cx.Now()
						}
						zp.scale = e.ZoomScale
						zoomedHere.Set(e.ZoomScale > 1.05)
						if current.GetUntracked() == i {
							zoomed.Set(e.ZoomScale > 1.05)
						}
					},
					StyleFunc: func() core.Style { return core.Style{Width: core.Pt(width.Get()), Height: core.Pt(height.Get())} },
					Children: []core.Node{core.View{
						StyleFunc: func() core.Style {
							size := fitted()
							return core.Style{Width: core.Pt(size.Width), Height: core.Pt(size.Height), FlexShrink: core.NoShrink, Overflow: core.Hidden}
						},
						OnPress:     press,
						OnLongPress: holdForMenu(item),
						OnWheel:     wheel,
						OnContextMenu: func(e core.ContextMenuEvent) {
							if !isDesktop {
								showMenu(item)
								return
							}
							desktop.PopupMenu(cx, []desktop.MenuItem{
								{Label: "保存图片", OnSelect: func() { a.saveImage(item) }},
								{Label: "分享图片", OnSelect: func() { a.shareImage(cx, item) }},
							}, e.PagePosition, nil)
						},
						Children: append(pictures, liveVideo(i)),
					}},
				}
				if original == nil {
					return scroll
				}
				return core.Group{scroll, original.indicator(func() bool { return current.Get() == i })}
			},
		}
	}
	for i := range pages {
		i := i
		pages[i] = core.View{StyleFunc: func() core.Style {
			return core.Style{Width: core.Pt(width.Get()), Height: core.Pt(height.Get()), Overflow: core.Hidden}
		}, Children: []core.Node{pages[i]}}
	}
	row := core.View{Style: core.Style{Direction: core.Row, Height: core.Pct(100)}, Children: pages}
	if slide != nil {
		row = slide.row(pages, selectPage)
		row.PanActivation = core.PanActivation{ActiveOffsetX: core.DefaultPanSlop, FailOffsetY: swipeActivation.FailOffsetY}
		if len(pages) == 1 {
			// The picture stays, and its badges with it.
			row.PanValues = core.AnimatedXY{}
		}
		follow, pan := row.StyleFunc, row.OnPan
		row.StyleFunc = func() core.Style {
			if zoomed.Get() || holding.Get() || len(pages) == 1 {
				return core.Style{Transform: core.Transform{TranslateX: -core.Points(current.Get()) * width.Get()}}
			}
			return follow()
		}
		// A zoomed picture takes the horizontal drag while the row stays fixed.
		var moving *zoomPage
		var from core.Point
		var paging bool
		row.OnPan = func(e core.PanEvent) {
			end := e.Phase == core.GestureEnded || e.Phase == core.GestureCancelled
			if e.Phase == core.GestureBegan {
				moving = nil
				paging = len(pages) > 1 && !zoomed.GetUntracked() && quick == nil
				if quick == nil && zoomed.GetUntracked() {
					moving = zooms[current.GetUntracked()]
					if moving != nil {
						from = moving.off
					}
				}
			}
			if cx.Now().Sub(pinched) < 150*time.Millisecond {
				moving, paging = nil, false
			}
			if paging {
				if end {
					noteFrameActivity()
				}
				pan(e)
				return
			}
			if moving != nil {
				to := moving.clamp(core.Point{X: from.X - e.Translation.X, Y: from.Y - e.Translation.Y})
				moving.ref.ScrollTo(to, false)
			}
			if end {
				moving = nil
				slide.releasePan()
				slide.show(&pager, page, false)
				slide.onRest()
			}
		}
	}
	paged := core.Scroll{
		TestID: "image-pager", Horizontal: true, HideIndicator: true, Ref: &pager,
		// A zoomed picture takes the drags, to move about in it.
		BehaviorFunc: func() core.ScrollBehavior {
			return core.ScrollBehavior{Paging: true, NoScroll: len(v.images) == 1 || zoomed.Get() || holding.Get()}
		},
		Style: fill.Merge(core.Style{Direction: core.Row}),
		OnLayout: func(b core.Bounds) {
			if b.Size.Width == 0 {
				return // laid out under a page a back gesture previews
			}
			width.Set(b.Size.Width)
			height.Set(b.Size.Height)
			if b.Size.Width != laidOut {
				laidOut = b.Size.Width
				if slide != nil {
					slide.show(&pager, page, false)
				} else {
					pager.ScrollTo(core.Point{X: core.Points(page) * b.Size.Width}, false)
				}
				pos.Set(float32(page))
				settled.Set(page)
			}
		},
		OnScroll:          func(e core.ScrollEvent) { noteFrameActivity(); reportPage(e, false) },
		OnScrollDragStart: func(core.ScrollEvent) { noteFrameActivity() },
		OnScrollEnd:       func(e core.ScrollEvent) { reportPage(e, true) },
		Children:          []core.Node{row},
	}
	// shift is the row's translation, which the badges over the pictures follow.
	var shift func() core.AnimatedNode
	if slide != nil {
		shift = slide.shift.Get
	} else {
		offset := core.NewAnimatedValue(cx, 0)
		paged.OffsetValues = core.AnimatedXY{X: offset}
		moved := core.Mul(offset, core.Constant(-1))
		shift = func() core.AnimatedNode { return moved }
	}
	if cx.Env().OS() == core.OSAndroid {
		flicks := newFlickPager()
		at := func(e core.ScrollEvent) float64 { return float64(e.Offset.X / e.Size.Width) }
		paged.OnScrollDragStart = func(e core.ScrollEvent) {
			if e.Size.Width > 0 {
				flicks.dragStart(at(e), time.Now())
			}
		}
		paged.OnScroll = func(e core.ScrollEvent) {
			reportPage(e, false)
			if e.Size.Width > 0 && !e.Stale {
				flicks.scrolled(at(e), time.Now())
			}
		}
		paged.OnScrollDragEnd = func(e core.ScrollEvent) {
			if e.Size.Width <= 0 {
				return
			}
			if i, differs := flicks.dragEnd(at(e), time.Now(), float64(e.Size.Width), len(v.images)); differs {
				diaglog.Debugf("viewer: flick caught a settle, paging on to %d", i+1)
				goTo(i)
			}
		}
		paged.OnMomentumStart = func(core.ScrollEvent) { flicks.momentumStart() }
		paged.OnScrollEnd = func(e core.ScrollEvent) {
			reportPage(e, true)
			if i := int(at(e) + 0.5); e.Size.Width > 0 && math.Abs(at(e)-float64(i)) < 0.005 {
				flicks.rest()
			}
		}
	}

	// A drag up or down moves the pictures with the finger and fades the black
	// behind them, which closes the viewer past dismissDistance or on a fling,
	// and springs back before it. Horizontal drags are the pager's and
	// magnified pictures' own.
	// On Android the drag begins where the picture's own scroll view cannot
	// go on, and moves a magnified picture from there. iOS hands the drag to
	// the scroll view first (PanScrollHandoff).
	var panning *zoomPage
	var panFrom core.Point
	android := cx.Env().OS() == core.OSAndroid
	ios := cx.Env().OS() == core.OSIOS
	// Where a finger went down, and how far its picture was scrolled then.
	var touchStartY, touchStartOff core.Points
	var closes core.Points // the sign of the one way a tall picture's drag goes, 0 for others
	// On Android a pan follows its first finger alone, and a pinch shows only
	// once the picture's zoom changes: a pan begun by a pinch's first finger
	// stops as the zoom changes. (A pinch handler of the viewer's own would
	// take the touch from the pictures' native zoom.)
	pinching := false
	stopForPinch := func() {
		pinching = true
		stopGlide()
		panning = nil
		if dragging.GetUntracked() {
			dragY.Set(0) // while dragging, so it goes back without the spring
			dragging.Set(false)
		}
	}
	onPan := func(e core.PanEvent) {
		if e.Phase == core.GestureBegan {
			pinching = false
			stopGlide()
		}
		if !pinching && cx.Now().Sub(pinched) < 150*time.Millisecond {
			stopForPinch()
		}
		if pinching || quick != nil {
			return
		}
		if panning != nil {
			to := panning.clamp(core.Point{X: panFrom.X - e.Translation.X, Y: panFrom.Y - e.Translation.Y})
			switch e.Phase {
			case core.GestureChanged:
				panning.ref.ScrollTo(to, false)
			case core.GestureEnded, core.GestureCancelled:
				panning.ref.ScrollTo(to, false)
				if e.Phase == core.GestureEnded {
					// An animated scroll on from there jumped there at once on
					// Android: the glide steps it. The cubic starts at three times
					// its mean speed, so a glide of velocity × glideTime/3 leaves
					// at the finger's speed.
					p := panning
					end := p.clamp(core.Point{X: to.X - e.Velocity.X*core.Points(glideTime.Seconds()/3), Y: to.Y - e.Velocity.Y*core.Points(glideTime.Seconds()/3)})
					glide = cx.Animate(glideTime, easeOutCubic, func(k float64) {
						p.ref.ScrollTo(core.Point{X: to.X + (end.X-to.X)*core.Points(k), Y: to.Y + (end.Y-to.Y)*core.Points(k)}, false)
					})
				}
				panning = nil
			}
			return
		}
		y := e.Translation.Y
		if ios {
			// The native handoff clamps upward translation at zero.
			y = e.PagePosition.Y - touchStartY
		}
		switch e.Phase {
		case core.GestureBegan:
			zp := zooms[current.GetUntracked()]
			closes = 0
			if zp != nil && zp.tall() && !zoomed.GetUntracked() {
				from := touchStartOff
				if isDesktop {
					from = zp.off.Y // a mouse's drag reports no touch
				}
				closes = zp.closes(from, y)
			}
			if zoomed.GetUntracked() || zp != nil && zp.tall() && closes == 0 {
				if (android || isDesktop) && zp != nil {
					panning, panFrom = zp, core.Point{X: zp.off.X + e.Translation.X, Y: zp.off.Y + e.Translation.Y}
				}
				return
			}
			dragging.Set(true)
		case core.GestureChanged:
			if dragging.GetUntracked() {
				if closes != 0 {
					y = closes * max(0, closes*y)
				}
				dragY.Set(y)
			}
		case core.GestureEnded, core.GestureCancelled:
			if !dragging.GetUntracked() {
				return
			}
			dragging.Set(false)
			if y := dragY.GetUntracked(); e.Phase == core.GestureEnded &&
				(y >= dismissDistance || y <= -dismissDistance || y > 0 && e.Velocity.Y > 900 || y < 0 && e.Velocity.Y < -900) {
				a.closeViewer()
				return
			}
			dragY.Set(0)
		}
	}
	fade := func() float32 { return 1 - min(float32(max(dragY.Get(), -dragY.Get()))/500, 0.7) }
	black := core.View{Class: "bg-black", Style: fillAbs, PointerEvents: core.PointerEventsNone,
		StyleFunc: func() core.Style {
			s := core.Style{Opacity: core.Alpha(fade())}
			if !dragging.Get() {
				s.Transition = core.Transition{Duration: 200 * time.Millisecond, Easing: emphasized, Properties: core.TransitionOpacity}
			}
			return s
		}}
	// A desktop's scroll views move by the wheel alone, so a mouse's drag
	// that goes any way moves a zoomed picture.
	panActivation := core.PanActivation{ActiveOffsetY: 10, FailOffsetX: 10}
	if isDesktop {
		panActivation = core.PanActivation{}
	}
	var backdropTap, tapEnded bool
	var tapAt core.Point
	var tapped time.Time // when the last tap ended, zero after anything else
	var tapSequence uint64
	// Observe completed taps without taking a drag or pinch away from the scroll views.
	onBackdrop := func(e core.TouchEvent) {
		if len(e.Touches) != 1 || e.Phase == core.TouchCancel {
			backdropTap, tapped = false, time.Time{}
			tapSequence++
			quick = nil
			holding.Set(false)
			return
		}
		p := e.Touches[0].Position
		if e.Phase == core.TouchStart {
			touchStartY = e.Touches[0].PagePosition.Y
			if zp := zooms[current.GetUntracked()]; zp != nil {
				touchStartOff = zp.off.Y
			}
			dx, dy := p.X-tapAt.X, p.Y-tapAt.Y
			second := cx.Now().Sub(tapped) < tapWindow && dx*dx+dy*dy < tapReach*tapReach
			quick, tapped, tapAt = nil, time.Time{}, p
			backdropTap, tapEnded = false, false
			tapSequence++
			sequence := tapSequence
			viewport := core.Size{Width: width.GetUntracked(), Height: height.GetUntracked()}
			if viewport.Width <= 0 {
				return
			}
			if i := current.GetUntracked(); second && !menuOpen.GetUntracked() {
				if quick = newQuickZoom(zooms[i], v.images[i].Image, viewport, p); quick != nil {
					holding.Set(true)
					if closing != nil {
						closing()
						closing = nil
					}
				}
			}
			// The pager can be between pictures while its animation is running.
			checkBackdrop := func(offset core.Points) {
				if tapSequence != sequence {
					return
				}
				pageX := p.X + offset
				i := max(0, min(int(pageX/viewport.Width), len(v.images)-1))
				if zp := zooms[i]; zp != nil {
					size := viewerImageSize(v.images[i].Image, viewport)
					x := max(0, (viewport.Width-size.Width*core.Points(zp.scale))/2)
					y := max(0, (viewport.Height-size.Height*core.Points(zp.scale))/2)
					localX := pageX - core.Points(i)*viewport.Width
					backdropTap = localX < x || localX >= viewport.Width-x || p.Y < y || p.Y >= viewport.Height-y
					if backdropTap && tapEnded {
						a.closeViewer()
					}
				}
			}
			if slide != nil && !zoomed.GetUntracked() {
				slide.value.Read(cx, func(x float64) { checkBackdrop(-core.Points(x)) })
			} else {
				checkBackdrop(core.Points(pos.GetUntracked()) * viewport.Width)
			}
			return
		}
		if quick != nil && !menuOpen.GetUntracked() {
			quick.move(p)
		}
		dx, dy := p.X-tapAt.X, p.Y-tapAt.Y
		strayed := dx*dx+dy*dy >= tapSlop*tapSlop
		if strayed {
			backdropTap = false
			tapSequence++
		}
		if e.Phase == core.TouchEnd {
			tapEnded = true
			if quick == nil && !strayed {
				tapped = cx.Now()
			}
			holding.Set(false)
			if backdropTap {
				backdropTap = false
				tapSequence++
				a.closeViewer()
			}
		}
	}
	var viewport core.Node = paged
	if slide != nil {
		viewport = panViewport(paged, row)
	}
	content := core.View{
		// A zoomed picture's own scroll view takes a drag first, and only
		// what goes on past its edge moves the pictures away.
		TestID: "image-viewer", Style: fill, OnPan: onPan, PanActivation: panActivation, PanScrollHandoff: true,
		OnTouchCapture: onBackdrop,
		StyleFunc: func() core.Style {
			s := core.Style{Transform: core.Transform{TranslateY: dragY.Get()}}
			if !dragging.Get() {
				s.Transition = core.Transition{Duration: 200 * time.Millisecond, Easing: emphasized, Properties: core.TransitionTransform}
			}
			return s
		},
		Children: []core.Node{viewport},
	}
	counter := core.Dynamic(func(cx *core.Scope) core.Node {
		if len(v.images) < 2 {
			return core.Group{}
		}
		// The counter sits above the system's bottom bar, whichever the user's
		// navigation setting makes it.
		counterNode := core.Node(core.Text{ContentFunc: func() string { return fmt.Sprintf("%d / %d", int(pos.Get()+0.5)+1, len(v.images)) },
			Class: "bg-black/60 text-white", Style: func() core.Style {
				s := textStyle(textSecondary, 500)
				s.Padding, s.CornerRadius = core.Symmetric(4, 12), 12
				return s
			}()})
		if isGlassUI(cx) {
			counterNode = core.View{
				Style: glassClear(16, false).Merge(core.Style{
					Padding: core.Symmetric(5, 14), Overflow: core.Hidden,
				}),
				Children: []core.Node{
					core.Text{ContentFunc: func() string { return fmt.Sprintf("%d / %d", int(pos.Get()+0.5)+1, len(v.images)) },
						Class: "text-white", Style: textStyle(textSecondary, 600)},
				},
			}
		}
		return core.View{
			PointerEvents: core.PointerEventsNone,
			Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), AlignItems: core.AlignCenter,
				Padding: core.Edges{Bottom: 16}, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}},
			Children: []core.Node{counterNode},
		}
	})
	closeMenu := func() { menuOpen.Set(false) }
	menu := a.bottomSheet(menuOpen.Get, closeMenu, sheetRows(
		listItem(&symbols.Download, "保存图片", nil, func() {
			closeMenu()
			a.saveImage(held)
		}),
		listItem(&symbols.Share, "分享图片", nil, func() {
			closeMenu()
			a.shareImage(cx, held)
		}),
	))
	pageBadges := func(cx *core.Scope, i int) core.Node {
		im := v.images[i].Image
		follow := overPage(cx, width, i, shift)
		return core.View{PointerEvents: core.PointerEventsBoxNone,
			AccessibilityElementsHidden: func() bool { return current.Get() != i },
			Style:                       core.Style{Position: core.Absolute, Right: core.Pt(8), Direction: core.Row, Gap: 4, AlignItems: core.AlignStart},
			StyleFunc: func() core.Style {
				viewport := core.Size{Width: width.Get(), Height: height.Get()}
				size := viewerImageSize(im, viewport)
				insets := cx.Env().SafeArea()
				return core.Style{Left: core.Pt(max(insets.Left, (viewport.Width-size.Width)/2) + 8),
					Top:      core.Pt(max(insets.Top, (viewport.Height-size.Height)/2) + 8),
					Animated: &core.AnimatedStyle{TranslateX: follow()}}
			},
			Children: a.photoBadges(func() backend.Image { return im }, liveControl()),
		}
	}
	badges := core.Show{
		When: func() bool { return width.Get() > 0 && !zoomed.Get() && !dragging.Get() && !menuOpen.Get() },
		Then: func(*core.Scope) core.Node {
			over := make(core.Group, len(v.images))
			for i := range v.images {
				over[i] = core.Show{When: func() bool { return built(i) }, Then: func(cx *core.Scope) core.Node { return pageBadges(cx, i) }}
			}
			return over
		},
	}
	// Keep this button outside the pager's backdrop tap capture.
	loadOriginal := core.Dynamic(func(cx *core.Scope) core.Node {
		o := activeOriginal.Get()
		if o == nil || o.request == nil || o.request.Get() || o.file() != (imageFileResult{}) ||
			!cx.Env().Network().Online || dragging.Get() || menuOpen.Get() {
			return core.Group{}
		}
		return core.View{PointerEvents: core.PointerEventsBoxNone,
			Style: core.Style{Position: core.Absolute, Right: core.Pt(16), Bottom: core.Pt(12),
				PaddingEnv: core.EnvEdges{Right: core.EnvSafeArea, Bottom: core.EnvSafeArea}},
			Children: []core.Node{tap("查看原图", func() { o.request.Set(true) },
				core.Style{Padding: core.Symmetric(10, 16), CornerRadius: 22}, "bg-black/60",
				label("查看原图", textSecondary, 500, "text-white"))},
		}
	})
	faded := []core.Node{black, content}
	controls := core.Group{counter, badges, loadOriginal}
	glass := isGlassUI(cx)
	if !glass {
		faded = append(faded, controls)
	}
	picture := core.View{
		Style: fillAbs.Merge(core.Style{Transition: core.Transition{Duration: viewerMotion, Easing: emphasized, Properties: core.TransitionOpacity | core.TransitionTransform}}),
		StyleFunc: func() core.Style {
			if a.viewerShown.Get() {
				return core.Style{Opacity: core.Alpha(1)}
			}
			return core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.96}}
		},
		Children: faded,
	}
	if !glass {
		return column(fill, "", picture, menu)
	}
	// Liquid Glass shows nothing under an ancestor that has faded, so its
	// controls stay out of the picture's fade.
	return column(fill, "", picture, core.Show{When: a.viewerShown.Get, Then: func(*core.Scope) core.Node { return controls }}, menu)
}

func (a *App) viewerPictures(cx *core.Scope, item viewerImage, current, zoomed func() bool, fitted func() core.Size) ([]core.Node, *viewerOriginal) {
	im := item.Image
	if item.data != nil {
		picture := core.Image{Source: core.ImageSource{Data: item.data,
			Size: core.Size{Width: core.Points(im.Width), Height: core.Points(im.Height)}}, ResizeMode: core.Contain, Style: fillAbs}
		if isLongPhoto(im) {
			picture = longViewerPicture(cx, picture, im, fitted)
		}
		return []core.Node{picture}, nil
	}
	if isHDRPhoto(im.URL) && core.Untracked(a.cx, a.showsHDR) {
		return a.viewerHDRPicture(cx, im, current, zoomed)
	}
	long := isLongPhoto(im)
	if isHDRPhoto(im.URL) || !long && viewerUsesOriginal(im.URL) {
		return a.viewerOriginalPicture(cx, im, current, fitted)
	}
	mediumURL := thumbURL(im, thumbMedium)
	if !long && mediumURL == im.URL {
		shown := false
		return a.viewerOriginalPicture(cx, im, func() bool {
			shown = shown || current()
			return shown
		}, fitted)
	}
	mode := a.local.ViewerMode.effective()
	request := core.NewSignal(cx, false)
	// A network change can cancel an automatic download. Keep completed
	// originals and explicit requests through paging and network changes.
	seen, keep := false, false
	full := core.NewMemo(cx, func() bool {
		if keep {
			return true
		}
		if !current() && !seen {
			return false
		}
		seen = true
		if long || request.Get() || zoomed() {
			keep = true
			return true
		}
		if _, cached := a.images.cached(im.URL); cached {
			keep = true
			return true
		}
		net := cx.Env().Network()
		return current() && net.Online && (mode == viewerFull || mode == viewerAdaptive && !net.Expensive)
	})
	original := a.loadViewerOriginal(cx, im.URL, full.Get, nil)
	if !long {
		original.request = request
	}
	preview := core.NewMemo(cx, func() string {
		if original.decoded.Get() == originalReady {
			return ""
		}
		return a.viewerPreview(cx, im, original)
	})
	sharp := false
	medium := func() string {
		if long || original.decoded.Get() == originalReady || preview.Get() == mediumURL {
			return ""
		}
		if current() && !full.Get() {
			sharp = true
		}
		if !sharp {
			return ""
		}
		if full.Get() {
			if _, cached := a.images.cached(mediumURL); !cached {
				return ""
			}
		}
		return a.viewerURL(cx, mediumURL)
	}
	picture := original.picture()
	if long {
		picture = longViewerPicture(cx, picture, im, fitted)
	}
	return []core.Node{
		a.pic(cx, preview.Get, core.Contain, "", fillAbs),
		a.pic(cx, medium, core.Contain, "", fillAbs),
		picture,
	}, original
}

func (a *App) viewerHDRPicture(cx *core.Scope, im backend.Image, selected, zoomed func() bool) ([]core.Node, *viewerOriginal) {
	native := core.NewSignal(cx, true)
	started := false
	original := a.loadViewerOriginal(cx, im.URL, func() bool {
		started = started || selected()
		return started
	}, native.Get)
	return []core.Node{
		core.Show{When: func() bool { return original.decoded.Get() != originalReady }, Then: func(cx *core.Scope) core.Node {
			return a.pic(cx, func() string { return a.viewerPreview(cx, im, original) }, core.Contain, "", fillAbs)
		}},
		core.Show{When: native.Get, Then: func(*core.Scope) core.Node {
			return core.Show{When: func() bool { return original.path() != "" }, Then: func(*core.Scope) core.Node {
				return nativeHDRPhoto(original.path, zoomed, func(ok bool) {
					if ok {
						original.decoded.Set(originalReady)
					} else if original.decoded.GetUntracked() != originalReady {
						diaglog.Infof("viewer: using SDR for %s after HDR decode failed", imageLabel(im.URL))
						native.Set(false)
					}
				})
			}}
		}, Else: func(*core.Scope) core.Node { return original.picture() }},
	}, original
}

// When the CDN supplies a separate preview, show it until the selected page's original decodes.
func (a *App) viewerOriginalPicture(cx *core.Scope, im backend.Image, current func() bool, fitted func() core.Size) ([]core.Node, *viewerOriginal) {
	separate := thumbURL(im, thumbSmall) != im.URL
	original := a.loadViewerOriginal(cx, im.URL, func() bool { return !separate || current() }, nil)
	picture := original.picture()
	if isLongPhoto(im) {
		picture = longViewerPicture(cx, picture, im, fitted)
	}
	if !separate {
		return []core.Node{picture}, original
	}
	return []core.Node{
		core.Show{When: func() bool { return original.decoded.Get() != originalReady }, Then: func(cx *core.Scope) core.Node {
			return a.pic(cx, func() string { return a.viewerPreview(cx, im, original) }, core.Contain, "", fillAbs)
		}},
		picture,
	}, original
}

func (a *App) withViewerFile(cx *core.Scope, im viewerImage, use func(core.SharedFile)) {
	if im.data != nil {
		name, media := imageSaveInfo(im.name, im.data)
		use(core.SharedFile{Name: name, Data: im.data, MIME: media})
		return
	}
	backgroundOn(cx, func(ctx context.Context) (core.SharedFile, error) {
		file, err := a.images.fetch(ctx, im.URL)
		if err != nil {
			return core.SharedFile{}, err
		}
		name, media, err := imageFileSaveInfo(file, path.Base(imageURLPath(im.URL)))
		return core.SharedFile{Name: name, Path: file, MIME: media}, err
	}, func(file core.SharedFile, err error) {
		if err != nil {
			a.notice("读取原图失败：" + err.Error())
			return
		}
		use(file)
	})
}

func (a *App) shareImage(cx *core.Scope, im viewerImage) {
	diaglog.Infof("viewer: share picture %s", imageLabel(im.URL))
	a.withViewerFile(cx, im, func(file core.SharedFile) {
		cx.Share(core.ShareOptions{Files: []core.SharedFile{file}}, func(_ bool, err error) {
			if err != nil {
				a.notice("分享失败：" + err.Error())
			}
		})
	})
}

func (a *App) saveImage(im viewerImage) {
	done := func(saved bool, _ string, err error) {
		switch {
		case err != nil:
			a.notice("保存失败：" + err.Error())
		case saved:
			a.notice("已保存")
		}
	}
	a.withViewerFile(a.cx, im, func(file core.SharedFile) {
		if os := a.cx.Env().OS(); os == core.OSAndroid || os == core.OSIOS {
			mobile.SavePhoto(a.cx, mobile.PhotoSaveOptions{Name: file.Name, Path: file.Path, MIME: file.MIME, Data: file.Data}, done)
		} else {
			a.cx.SaveFile(core.SaveOptions{Name: file.Name, Path: file.Path, MIME: file.MIME, Data: file.Data}, done)
		}
	})
}

// containedSize is im's size, whole, within viewport.
func containedSize(im backend.Image, viewport core.Size) core.Size {
	if viewport.Width <= 0 || viewport.Height <= 0 {
		return core.Size{}
	}
	ratio := core.Points(mediaRatio(im, float32(viewport.Width/viewport.Height), 0, 1e6))
	width := min(viewport.Width, viewport.Height*ratio)
	return core.Size{Width: width, Height: width / ratio}
}

func viewerImageSize(im backend.Image, viewport core.Size) core.Size {
	size := containedSize(im, viewport)
	if isLongPhoto(im) {
		// A long picture is read from its top, at a post's width in a wide window.
		size.Width = max(size.Width, min(viewport.Width, postPicturesWidth))
		size.Height = size.Width * core.Points(im.Height) / core.Points(im.Width)
	}
	return size
}

func longViewerPicture(cx *core.Scope, picture core.Image, im backend.Image, fitted func() core.Size) core.Image {
	// NSGo sizes the decode from the layout box, by halves on Android. Lay out
	// at the source's pixel size, or the first half of it within the budget, and
	// fit with a transform so zoom keeps smooth pixels.
	reduce := 1
	for (im.Width/reduce)*(im.Height/reduce) > maxLongImagePixels ||
		cx.Env().OS() == core.OSWindows && im.Height/reduce > maxDirect3DSide {
		reduce *= 2
	}
	picture.Style = core.Style{
		Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0),
		TransformOrigin: core.ObjectPosition{X: core.PositionStart, Y: core.PositionStart},
	}
	picture.StyleFunc = func() core.Style {
		density := core.Points(max(cx.Env().PixelRatio(), 1))
		height := core.Points(im.Height/reduce) / density
		return core.Style{
			Width:     core.Pt(core.Points(im.Width/reduce) / density),
			Height:    core.Pt(height),
			Transform: core.Transform{Scale: float32(fitted().Height / height)},
		}
	}
	return picture
}

// zoomPage is a picture of the viewer: its zoom scroll view and where it is.
type zoomPage struct {
	ref           *core.Ref
	scale         float32
	off           core.Point
	content, size core.Size
}

// tall says the picture is higher than the view, so a drag scrolls it.
func (z *zoomPage) tall() bool { return z.content.Height > z.size.Height+0.5 }

// closes is the sign of dy when a drag by it that began at offset from
// leaves a tall picture past an end it was already at, 0 when it scrolls.
func (z *zoomPage) closes(from, dy core.Points) core.Points {
	if dy > 0 && from <= 0.5 {
		return 1
	}
	if dy < 0 && from >= z.content.Height-z.size.Height-0.5 {
		return -1
	}
	return 0
}

// clamp keeps an offset of the zoomed content within its bounds.
func (z *zoomPage) clamp(p core.Point) core.Point {
	return core.Point{
		X: max(0, min(p.X, z.content.Width-z.size.Width)),
		Y: max(0, min(p.Y, z.content.Height-z.size.Height)),
	}
}

// pagedWheel turns one page per wheel step and settles a touchpad swipe on
// the page beside the one it started on.
func pagedWheel(scrollTo func(core.Point, bool), width func() core.Points, count int, at func() int, turn func(d int)) func(core.WheelEvent) bool {
	var startPage int
	var moved core.Points
	var swiping bool
	var notched time.Time
	return func(e core.WheelEvent) bool {
		// AppKit's deltas move the content; offsets move the other way.
		if !e.Touchpad {
			// Keep a burst of wheel events from skipping pictures.
			d := e.Delta.Y
			if d == 0 {
				d = e.Delta.X
			}
			if d == 0 || time.Since(notched) < 250*time.Millisecond {
				return true
			}
			notched = time.Now()
			if d < 0 {
				turn(1)
			} else {
				turn(-1)
			}
			return true
		}
		w := width()
		switch e.Phase {
		case core.GestureBegan:
			swiping, startPage, moved = true, at(), 0
		case core.GestureChanged:
			if swiping {
				moved += e.Delta.X
				scrollTo(core.Point{X: max(0, min(core.Points(startPage)*w-moved, core.Points(count-1)*w))}, false)
			}
		case core.GestureEnded, core.GestureCancelled:
			if !swiping {
				return true // the system's glide after the fingers, which the settle replaces
			}
			swiping = false
			d := 0
			if moved < -w/5 || e.Velocity.X < -300 {
				d = 1
			} else if moved > w/5 || e.Velocity.X > 300 {
				d = -1
			}
			next := max(0, min(startPage+d, count-1))
			if delta := next - at(); delta != 0 {
				turn(delta)
			} else {
				scrollTo(core.Point{X: core.Points(next) * w}, true)
			}
		}
		return true
	}
}
