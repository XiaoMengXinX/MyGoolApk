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
	if im := images[index]; im.data == nil && !viewerUsesOriginal(im.URL) {
		go a.images.fetch(context.Background(), thumbURL(im.Image, thumbSmall))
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
		return core.Modal{
			Animation:      core.ModalNone,
			Android:        core.AndroidModalProps{StatusBarTranslucent: true},
			OnRequestClose: func(string) { a.closeViewer() },
			StatusBar:      core.StatusBarSetting{Foreground: core.StatusBarLight},
			Children: []core.Node{core.View{
				Style: fillAbs.Merge(core.Style{Transition: core.Transition{Duration: viewerMotion, Easing: emphasized, Properties: core.TransitionOpacity | core.TransitionTransform}}),
				StyleFunc: func() core.Style {
					if a.viewerShown.Get() {
						return core.Style{Opacity: core.Alpha(1)}
					}
					return core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.96}}
				},
				Children: []core.Node{a.viewerPage(cx, v)},
			}, a.modalToasts(a.viewerShown.Get)},
		}
	})
}

// dismissDistance is how far a picture is dragged up or down before letting
// go closes the viewer.
const dismissDistance core.Points = 120

// glideTime is how long a zoomed picture glides on after a fling.
const glideTime = 600 * time.Millisecond

// Android's recording canvas can reject bitmaps above 100 MiB. Budget
// eight bytes per pixel for a wide-color decode.
const maxLongImagePixels = 100 * (1 << 20) / 8

// easeOutCubic is 1-(1-t)³.
var easeOutCubic = core.Curve{X1: 0.33, Y1: 1, X2: 0.68, Y2: 1}

// viewerPage is the full-screen picture viewer: black, a page per picture
// that pinches and double taps to zoom, a tap to close, a drag up or down to close
// and a long press that offers to save.
func (a *App) viewerPage(cx *core.Scope, v *viewer) core.Node {
	width := core.NewSignal(cx, core.Points(0))
	height := core.NewSignal(cx, core.Points(0))
	pos := core.NewSignal(cx, float32(v.index))
	saving := core.NewSignal(cx, false)
	held := core.NewSignal(cx, 0)
	// zoomed says a picture is magnified, whose drags pan it instead.
	zoomed := core.NewSignal(cx, false)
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
	// HDR switches the native renderer's dynamic range. Wait for the pager
	// to stop, even if it passes a fully aligned page during the gesture.
	hdrPage := core.NewSignal(cx, v.index)
	beginPaging := func() { hdrPage.Set(-1) }
	liveVideo, liveControl := a.viewerLivePhoto(cx, v, current.Get, zoomed.Get, saving.Get)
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
			hdrPage.Set(i)
		} else if !aligned || hdrPage.GetUntracked() != i {
			beginPaging()
		}
	}
	goTo := func(i int) {
		w := width.GetUntracked()
		if w <= 0 {
			return
		}
		page = i
		current.Set(i)
		target := core.Point{X: core.Points(i) * w}
		// UIKit does not send an animation completion for an unchanged offset.
		if math.Abs((float64(pos.GetUntracked())-float64(i))*float64(w)) <= 0.5 {
			pager.ScrollTo(target, false)
			hdrPage.Set(i)
		} else {
			beginPaging()
			pager.ScrollTo(target, true)
		}
	}
	// A hold offers to save the picture, on a touch screen.
	holdToSave := func(i int) func(core.PressEvent) {
		if hoverable {
			return nil
		}
		return func(core.PressEvent) {
			held.Set(i)
			saving.Set(true)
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
	var wheel func(core.WheelEvent)
	if hoverable {
		pageWheel := pagedWheel(func(to core.Point, animated bool) {
			if animated {
				goTo(int(to.X/width.GetUntracked() + 0.5))
			} else {
				beginPaging()
				pager.ScrollTo(to, false)
			}
		}, width.GetUntracked, len(v.images), current.GetUntracked, turn)
		wheel = func(e core.WheelEvent) {
			if zp := zooms[current.GetUntracked()]; zoomed.GetUntracked() && zp != nil {
				zp.ref.ScrollTo(zp.clamp(core.Point{X: zp.off.X - e.Delta.X, Y: zp.off.Y - e.Delta.Y}), false)
				return
			}
			pageWheel(e)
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
	for i := range v.images {
		i := i
		item := v.images[i]
		im := item.Image
		pages[i] = core.Show{
			When: func() bool {
				return width.Get() > 0 && (max(i-current.Get(), current.Get()-i) <= 1 || max(i-near.Get(), near.Get()-i) <= 1)
			},
			Then: func(cx *core.Scope) core.Node {
				var zoom core.Ref
				zp := &zoomPage{ref: &zoom, scale: 1}
				zooms[i] = zp
				cx.Cleanup(func() {
					if zooms[i] == zp {
						delete(zooms, i)
					}
				})
				var closing func() bool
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
					if stopGlide() {
						return // a tap on a gliding picture stops it, as on a fling
					}
					if closing != nil {
						closing()
						closing = nil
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
				zoomedHere := core.NewSignal(cx, false)
				selected := func() bool { return current.Get() == i }
				if isHDRPhoto(im.URL) {
					selected = func() bool { return hdrPage.Get() == i }
				}
				pictures := a.viewerPictures(cx, item, selected, zoomedHere.Get, fitted)
				return core.Scroll{
					Ref: &zoom, MinZoomScale: 1, MaxZoomScale: 4, CenterContent: true, HideIndicator: true,
					OnScroll: func(e core.ScrollEvent) {
						zp.off, zp.content, zp.size = e.Offset, e.ContentSize, e.Size
						if e.ZoomScale != zp.scale {
							pinched = time.Now()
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
						OnLongPress: holdToSave(i),
						OnWheel:     wheel,
						// A desktop's secondary click offers to save as its own menu.
						OnContextMenu: func(e core.ContextMenuEvent) {
							if !hoverable {
								held.Set(i)
								saving.Set(true)
								return
							}
							desktop.PopupMenu(cx, []desktop.MenuItem{{Label: "保存图片", OnSelect: func() { a.saveImage(v.images[i]) }}}, e.PagePosition, nil)
						},
						Children: append(pictures, liveVideo(i)),
					}},
				}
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
	// Android pages the pictures itself well: no lists are in them to slant into.
	byPan := cx.Env().OS() == core.OSIOS
	if byPan {
		sp := &swipePager{ref: &pager, width: width.GetUntracked, count: len(v.images), at: current.GetUntracked, goTo: goTo}
		// A zoomed picture takes the drag to move about in it, which this pan
		// over it would otherwise keep.
		var moving *zoomPage
		var from core.Point
		row.OnPan, row.PanActivation = func(e core.PanEvent) {
			if time.Since(pinched) < 150*time.Millisecond {
				moving = nil // a pinch's fingers move the picture's own zoom
				return
			}
			if e.Phase == core.GestureBegan && zoomed.GetUntracked() {
				if zp := zooms[current.GetUntracked()]; zp != nil {
					moving, from = zp, zp.off
				}
			}
			if moving == nil {
				if len(v.images) > 1 {
					if e.Phase == core.GestureBegan {
						beginPaging()
					}
					sp.pan(e)
				}
				return
			}
			to := moving.clamp(core.Point{X: from.X - e.Translation.X, Y: from.Y - e.Translation.Y})
			moving.ref.ScrollTo(to, false)
			if e.Phase == core.GestureEnded || e.Phase == core.GestureCancelled {
				moving = nil
			}
		}, swipeActivation
	}
	paged := core.Scroll{
		TestID: "image-pager", Horizontal: true, HideIndicator: true, Ref: &pager,
		// A zoomed picture takes the drags, to move about in it.
		BehaviorFunc: func() core.ScrollBehavior {
			return core.ScrollBehavior{Paging: true, NoScroll: len(v.images) == 1 || byPan || zoomed.Get()}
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
				pager.ScrollTo(core.Point{X: core.Points(page) * b.Size.Width}, false)
				pos.Set(float32(page))
				hdrPage.Set(page)
			}
		},
		OnScroll:          func(e core.ScrollEvent) { noteFrameActivity(); reportPage(e, false) },
		OnScrollDragStart: func(core.ScrollEvent) { noteFrameActivity(); beginPaging() },
		OnScrollEnd:       func(e core.ScrollEvent) { reportPage(e, true) },
		Children:          []core.Node{row},
	}
	if cx.Env().OS() == core.OSAndroid {
		flicks := newFlickPager()
		at := func(e core.ScrollEvent) float64 { return float64(e.Offset.X / e.Size.Width) }
		paged.OnScrollDragStart = func(e core.ScrollEvent) {
			beginPaging()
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
	// On Android the drag is an ancestor of the zoomed picture's scroll
	// view and takes every vertical drag from it, so it moves a zoomed
	// picture itself. iOS hands the drag to the scroll view first
	// (PanScrollHandoff).
	var panning *zoomPage
	var panFrom core.Point
	android := cx.Env().OS() == core.OSAndroid
	ios := cx.Env().OS() == core.OSIOS
	var panStartY, touchStartY core.Points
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
		if !pinching && time.Since(pinched) < 150*time.Millisecond {
			stopForPinch()
		}
		if pinching {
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
		switch e.Phase {
		case core.GestureBegan:
			if zoomed.GetUntracked() {
				if zp := zooms[current.GetUntracked()]; (android || hoverable) && zp != nil {
					panning, panFrom = zp, zp.off
				}
				return
			}
			panStartY = touchStartY
			dragging.Set(true)
		case core.GestureChanged:
			if dragging.GetUntracked() {
				y := e.Translation.Y
				if ios {
					// The native handoff clamps upward translation at zero.
					y = e.PagePosition.Y - panStartY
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
	if hoverable {
		panActivation = core.PanActivation{}
	}
	var backdropTap bool
	var tapAt core.Point
	// Observe completed taps without taking a drag or pinch away from the scroll views.
	onBackdrop := func(e core.TouchEvent) {
		if len(e.Touches) != 1 || e.Phase == core.TouchCancel {
			backdropTap = false
			return
		}
		p := e.Touches[0].Position
		if e.Phase == core.TouchStart {
			touchStartY = e.Touches[0].PagePosition.Y
			tapAt = p
			backdropTap = false
			viewport := core.Size{Width: width.GetUntracked(), Height: height.GetUntracked()}
			if viewport.Width <= 0 {
				return
			}
			// The pager can be between pictures while its animation is running.
			pageX := p.X + core.Points(pos.GetUntracked())*viewport.Width
			i := max(0, min(int(pageX/viewport.Width), len(v.images)-1))
			if zp := zooms[i]; zp != nil {
				size := viewerImageSize(v.images[i].Image, viewport)
				x := max(0, (viewport.Width-size.Width*core.Points(zp.scale))/2)
				y := max(0, (viewport.Height-size.Height*core.Points(zp.scale))/2)
				localX := pageX - core.Points(i)*viewport.Width
				backdropTap = localX < x || localX >= viewport.Width-x || p.Y < y || p.Y >= viewport.Height-y
			}
			return
		}
		dx, dy := p.X-tapAt.X, p.Y-tapAt.Y
		if dx*dx+dy*dy >= 10*10 {
			backdropTap = false
		}
		if e.Phase == core.TouchEnd && backdropTap {
			backdropTap = false
			a.closeViewer()
		}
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
		Children: []core.Node{paged},
	}
	counter := core.Dynamic(func(cx *core.Scope) core.Node {
		if len(v.images) < 2 {
			return core.Group{}
		}
		// The counter sits above the system's bottom bar, whichever the user's
		// navigation setting makes it.
		return core.View{
			PointerEvents: core.PointerEventsNone,
			Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), AlignItems: core.AlignCenter,
				Padding: core.Edges{Bottom: 16}, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}},
			Children: []core.Node{core.Text{ContentFunc: func() string { return fmt.Sprintf("%d / %d", int(pos.Get()+0.5)+1, len(v.images)) },
				Class: "bg-black/60 text-white", Style: func() core.Style {
					s := textStyle(textSecondary, 500)
					s.Padding, s.CornerRadius = core.Symmetric(4, 12), 12
					return s
				}()}},
		}
	})
	save := a.bottomSheet(saving.Get, func() { saving.Set(false) },
		listItem(&symbols.Download, "保存图片", nil, func() {
			saving.Set(false)
			a.saveImage(v.images[held.GetUntracked()])
		}))
	badges := core.Show{
		When: func() bool { return width.Get() > 0 && !zoomed.Get() && !dragging.Get() && !saving.Get() },
		Then: func(*core.Scope) core.Node {
			get := func() backend.Image { return v.images[current.Get()].Image }
			return core.View{PointerEvents: core.PointerEventsBoxNone,
				Style: core.Style{Position: core.Absolute, Right: core.Pt(8), Direction: core.Row, Gap: 4, AlignItems: core.AlignStart},
				StyleFunc: func() core.Style {
					viewport := core.Size{Width: width.Get(), Height: height.Get()}
					size := viewerImageSize(get(), viewport)
					insets := cx.Env().SafeArea()
					return core.Style{Left: core.Pt(max(insets.Left, (viewport.Width-size.Width)/2) + 8),
						Top: core.Pt(max(insets.Top, (viewport.Height-size.Height)/2) + 8)}
				},
				Children: a.photoBadges(get, liveControl),
			}
		},
	}
	return column(fill, "", black, content, counter, badges, save)
}

func (a *App) viewerPictures(cx *core.Scope, item viewerImage, current, zoomed func() bool, fitted func() core.Size) []core.Node {
	im := item.Image
	if item.data != nil {
		picture := core.Image{Source: core.ImageSource{Data: item.data,
			Size: core.Size{Width: core.Points(im.Width), Height: core.Points(im.Height)}}, ResizeMode: core.Contain, Style: fillAbs}
		if isLongPhoto(im) && im.Width <= maxLongImagePixels/im.Height {
			return []core.Node{core.Show{When: current, Then: func(cx *core.Scope) core.Node {
				return fullSizeViewerPicture(cx, picture, im, fitted)
			}, Else: func(*core.Scope) core.Node { return picture }}}
		}
		return []core.Node{picture}
	}
	// A long picture cannot use the CDN's previews, which crop to the top.
	long := isLongPhoto(im)
	if isHDRPhoto(im.URL) || !long && viewerUsesOriginal(im.URL) {
		return []core.Node{a.viewerOriginalPicture(cx, im, current)}
	}
	// Over the small copy, the page that is current gets the
	// screen-wide copy, and a zoomed one the original: originals
	// run to 2494x3326 and more, which cost frames to decode and
	// draw at a size the screen does not show unzoomed. Each stays
	// once loaded.
	sharp, full := false, false
	medium := func() string {
		if long {
			return ""
		}
		if current() {
			sharp = true
		}
		if sharp {
			return thumbURL(im, thumbMedium)
		}
		return ""
	}
	original := func() string {
		if long && current() || zoomed() {
			full = true
		}
		if full && (long || thumbURL(im, thumbMedium) != im.URL) {
			return im.URL
		}
		return ""
	}
	originalFile := a.imageFile(cx, original)
	preview := cachedPicture(originalFile, core.Contain, "", fillAbs)
	var originalView core.Node = preview
	if long && im.Width <= maxLongImagePixels/im.Height {
		originalView = core.Show{
			When: func() bool { return current() },
			Then: func(cx *core.Scope) core.Node {
				return fullSizeViewerPicture(cx, preview, im, fitted)
			},
			Else: func(*core.Scope) core.Node { return preview },
		}
	}
	return []core.Node{
		a.pic(cx, func() string {
			if long {
				return ""
			}
			return thumbURL(im, thumbSmall)
		}, core.Contain, "", fillAbs),
		a.pic(cx, medium, core.Contain, "", fillAbs),
		originalView,
	}
}

// When the CDN supplies a separate preview, show it while paging and until
// the selected page's original decodes.
func (a *App) viewerOriginalPicture(cx *core.Scope, im backend.Image, current func() bool) core.Node {
	thumb := thumbURL(im, thumbSmall)
	hdr := isHDRPhoto(im.URL) && a.hdrDisplay.GetUntracked() && supportsNativeHDR()
	if thumb == im.URL && !hdr {
		return a.picOf(cx, im.URL, core.Contain, "", fillAbs)
	}
	preview := a.picOf(cx, thumb, core.Contain, "", fillAbs)
	if hdr {
		return core.Group{preview, core.Show{When: current, Then: func(cx *core.Scope) core.Node {
			url := func() string { return im.URL }
			file := a.loadImageFile(cx, url, true)
			failed := core.NewSignal(cx, false)
			return core.Show{
				When: func() bool { return !failed.Get() },
				Then: func(*core.Scope) core.Node {
					return nativeHDRPhoto(file, func(ok bool) { failed.Set(!ok) })
				},
				Else: func(cx *core.Scope) core.Node { return a.pic(cx, url, core.Contain, "", fillAbs) },
			}
		}}}
	}
	return core.Show{
		When: current,
		Then: func(cx *core.Scope) core.Node {
			file := a.imageFile(cx, func() string { return im.URL })
			full := cachedPicture(file, core.Contain, "", fillAbs)
			loaded := core.NewSignal(cx, false)
			full.OnLoad = func(core.Size) { loaded.Set(true) }
			return core.Group{
				core.Show{When: func() bool { return !loaded.Get() },
					Then: func(*core.Scope) core.Node { return preview }},
				full,
			}
		},
		Else: func(*core.Scope) core.Node { return preview },
	}
}

// saveImage keeps the original in the mobile photo library or a desktop file.
func (a *App) saveImage(im viewerImage) {
	if im.data != nil {
		name, media := imageSaveInfo(im.name, im.data)
		a.saveViewerFile(core.SaveOptions{Name: name, Data: im.data, MIME: media})
		return
	}
	go func() {
		p, err := a.images.fetch(context.Background(), im.URL)
		var options core.SaveOptions
		if err == nil {
			name, media, readErr := imageFileSaveInfo(p, path.Base(imageURLPath(im.URL)))
			options = core.SaveOptions{Name: name, Path: p, MIME: media}
			err = readErr
		}
		a.cx.Post(func() {
			if err != nil {
				a.notice("保存失败：" + err.Error())
				return
			}
			a.saveViewerFile(options)
		})
	}()
}

func (a *App) saveViewerFile(options core.SaveOptions) {
	done := func(saved bool, _ string, err error) {
		switch {
		case err != nil:
			a.notice("保存失败：" + err.Error())
		case saved:
			a.notice("已保存")
		}
	}
	if os := a.cx.Env().OS(); os == core.OSAndroid || os == core.OSIOS {
		mobile.SavePhoto(a.cx, mobile.PhotoSaveOptions{Name: options.Name, Path: options.Path, MIME: options.MIME, Data: options.Data}, done)
	} else {
		a.cx.SaveFile(options, done)
	}
}

func viewerImageSize(im backend.Image, viewport core.Size) core.Size {
	if viewport.Width <= 0 || viewport.Height <= 0 {
		return core.Size{}
	}
	ratio := core.Points(mediaRatio(im, float32(viewport.Width/viewport.Height), 0, 1e6))
	width := min(viewport.Width, viewport.Height*ratio)
	return core.Size{Width: width, Height: width / ratio}
}

func fullSizeViewerPicture(cx *core.Scope, picture core.Image, im backend.Image, fitted func() core.Size) core.Image {
	// NSGo sizes the decode from the layout box. Lay out at the source's
	// pixel size and fit with a transform so zoom keeps smooth, full-size pixels.
	picture.Style = core.Style{
		Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0),
		TransformOrigin: core.ObjectPosition{X: core.PositionStart, Y: core.PositionStart},
	}
	picture.StyleFunc = func() core.Style {
		density := core.Points(max(cx.Env().PixelRatio(), 1))
		height := core.Points(im.Height) / density
		return core.Style{
			Width:     core.Pt(core.Points(im.Width) / density),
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

// clamp keeps an offset of the zoomed content within its bounds.
func (z *zoomPage) clamp(p core.Point) core.Point {
	return core.Point{
		X: max(0, min(p.X, z.content.Width-z.size.Width)),
		Y: max(0, min(p.Y, z.content.Height-z.size.Height)),
	}
}

// pagedWheel turns one page per wheel step and settles a touchpad swipe on
// the page beside the one it started on.
func pagedWheel(scrollTo func(core.Point, bool), width func() core.Points, count int, at func() int, turn func(d int)) func(core.WheelEvent) {
	var startPage int
	var moved core.Points
	var swiping bool
	var notched time.Time
	return func(e core.WheelEvent) {
		// AppKit's deltas move the content; offsets move the other way.
		if !e.Touchpad {
			// Keep a burst of wheel events from skipping pictures.
			d := e.Delta.Y
			if d == 0 {
				d = e.Delta.X
			}
			if d == 0 || time.Since(notched) < 250*time.Millisecond {
				return
			}
			notched = time.Now()
			if d < 0 {
				turn(1)
			} else {
				turn(-1)
			}
			return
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
				return // the system's glide after the fingers, which the settle replaces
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
	}
}
