//go:build ios

package app

import (
	"math"
	"slices"
	"sync"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/apple"
	"github.com/nsgo-dev/nsgo/core"
)

type iosTabLens struct {
	cx *core.NativeContext

	host            objc.ID // MGTabLensHost (UIView)
	outerGlass      objc.ID // UIVisualEffectView (UIGlassEffect regular)
	lensContainer   objc.ID // UIView inset by tabLensInset
	regularHost     objc.ID // UIView holding scrollView, masked by regularMask
	regularMask     objc.ID // CAShapeLayer (even-odd) cleanly cutting out the lens region
	scrollView      objc.ID // UIScrollView holding regularLabels
	selectedScroll  objc.ID // UIView synced to scrollView.contentOffset holding selectedLabels
	liftedContainer objc.ID // UIView holding selectedScroll
	restingHost     objc.ID // UIView horizontally clipping restingPill while allowing vertical lift expansion
	restingPill     objc.ID // UIView translucent resting selection pill
	punchoutSink    objc.ID // hidden UIView for UIKit's overridePunchoutView
	punchoutTarget  objc.ID
	lensView        objc.ID // _UILiquidLensView (if available) or UIVisualEffectView fallback
	selectedMask    objc.ID // CALayer mask on selectedScroll when fallback mode
	usesNativeLens  bool
	nativeLifted    bool
	retractUntil    float64
	hasAppliedBounds bool
	appliedBoundsW   float64
	appliedBoundsH   float64
	link             objc.ID // CADisplayLink

	regularLabels  []objc.ID
	selectedLabels []objc.ID
	itemWidths     []float64
	contentWidth   float64
	viewportWidth  float64
	lensHeight     float64

	cfg    tabLensConfig
	hasCfg bool
	engine tabLensEngine
	closed bool
}

var tabLensNative struct {
	once  sync.Once
	host  objc.Class
	hosts map[objc.ID]*iosTabLens
}

func initTabLensNative() {
	n := &tabLensNative
	n.hosts = make(map[objc.ID]*iosTabLens)
	cls, err := objc.RegisterClass("MGTabLensHost", objc.GetClass("UIView"), nil, nil, []objc.MethodDef{
		{
			Cmd: glassSel("layoutSubviews"),
			Fn: func(self objc.ID, cmd objc.SEL) {
				objc.SendSuper[objc.ID](self, cmd)
				if t := n.hosts[self]; t != nil {
					t.layout(appleNow())
				}
			},
		},
		{
			Cmd: glassSel("mgTabLensTick:"),
			Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if t := n.hosts[self]; t != nil {
					t.tick()
				}
			},
		},
		{
			Cmd: glassSel("mgTabLensTap:"),
			Fn: func(self objc.ID, _ objc.SEL, rec objc.ID) {
				if t := n.hosts[self]; t != nil {
					t.onTap(rec)
				}
			},
		},
		{
			Cmd: glassSel("mgTabLensScrub:"),
			Fn: func(self objc.ID, _ objc.SEL, rec objc.ID) {
				if t := n.hosts[self]; t != nil {
					t.onScrub(rec)
				}
			},
		},
		{
			Cmd: glassSel("scrollViewDidScroll:"),
			Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if t := n.hosts[self]; t != nil {
					t.syncScrollAndLens(appleNow())
				}
			},
		},
	})
	if err != nil {
		panic(err)
	}
	n.host = cls
}

func tryCreateLiquidLensView() (objc.ID, bool) {
	cls := objc.GetClass("_UILiquidLensView")
	if cls == 0 {
		return 0, false
	}
	clsID := objc.ID(cls)
	for _, s := range []string{
		"initWithRestingBackground:",
		"setLiftedContentView:",
		"setLiftedContainerView:",
		"setLifted:animated:alongsideAnimations:completion:",
	} {
		if !objc.Send[bool](clsID, glassSel("instancesRespondToSelector:"), glassSel(s)) {
			return 0, false
		}
	}
	resting := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	view := clsID.Send(glassSel("alloc")).Send(glassSel("initWithRestingBackground:"), resting)
	resting.Send(glassSel("release"))
	if view == 0 {
		return 0, false
	}
	return view, true
}

func newTabLens(cx *core.NativeContext) core.NativeComponent {
	tabLensNative.once.Do(initTabLensNative)
	host := objc.ID(tabLensNative.host).Send(glassSel("new"))
	host.Send(glassSel("setClipsToBounds:"), false)

	// Outer Liquid Glass capsule (regular glass).
	outerEffect := objc.ID(objc.GetClass("UIGlassEffect")).Send(glassSel("effectWithStyle:"), glassVariant(false))
	outerGlass := objc.ID(objc.GetClass("UIVisualEffectView")).Send(glassSel("alloc")).Send(glassSel("initWithEffect:"), outerEffect)
	outerGlass.Send(glassSel("setUserInteractionEnabled:"), false)
	outerGlass.Send(glassSel("setClipsToBounds:"), true)
	outerGlass.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))
	host.Send(glassSel("addSubview:"), outerGlass)
	outerGlass.Send(glassSel("release"))

	lensContainer := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	lensContainer.Send(glassSel("setClipsToBounds:"), false)
	lensContainer.Send(glassSel("layer")).Send(glassSel("setZPosition:"), 1.0)
	host.Send(glassSel("addSubview:"), lensContainer)
	lensContainer.Send(glassSel("release"))

	regularHost := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	regularHost.Send(glassSel("setClipsToBounds:"), true)
	regularHost.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))

	regularMask := objc.ID(objc.GetClass("CAShapeLayer")).Send(glassSel("new"))
	regularMask.Send(glassSel("setFillRule:"), lensString("even-odd"))
	regularHost.Send(glassSel("layer")).Send(glassSel("setMask:"), regularMask)
	regularMask.Send(glassSel("release"))

	scrollView := objc.ID(objc.GetClass("UIScrollView")).Send(glassSel("new"))
	scrollView.Send(glassSel("setShowsHorizontalScrollIndicator:"), false)
	scrollView.Send(glassSel("setShowsVerticalScrollIndicator:"), false)
	scrollView.Send(glassSel("setAlwaysBounceVertical:"), false)
	scrollView.Send(glassSel("setAlwaysBounceHorizontal:"), false)
	scrollView.Send(glassSel("setScrollsToTop:"), false)
	scrollView.Send(glassSel("setDelaysContentTouches:"), false)
	scrollView.Send(glassSel("setCanCancelContentTouches:"), true)
	scrollView.Send(glassSel("setContentInsetAdjustmentBehavior:"), int64(2)) // never
	scrollView.Send(glassSel("setClipsToBounds:"), true)
	scrollView.Send(glassSel("setDelegate:"), host)
	regularHost.Send(glassSel("addSubview:"), scrollView)
	scrollView.Send(glassSel("release"))

	liftedContainer := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	liftedContainer.Send(glassSel("setUserInteractionEnabled:"), false)
	liftedContainer.Send(glassSel("setClipsToBounds:"), true)
	liftedContainer.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))

	restingHost := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	restingHost.Send(glassSel("setUserInteractionEnabled:"), false)
	restingHost.Send(glassSel("setClipsToBounds:"), true)
	restingHost.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))

	restingPill := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	restingPill.Send(glassSel("setUserInteractionEnabled:"), false)
	restingPill.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))
	restingHost.Send(glassSel("addSubview:"), restingPill)
	restingPill.Send(glassSel("release"))

	selectedScroll := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	selectedScroll.Send(glassSel("setUserInteractionEnabled:"), false)
	selectedScroll.Send(glassSel("setClipsToBounds:"), true)
	selectedScroll.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))

	t := &iosTabLens{
		cx:              cx,
		host:            host,
		outerGlass:      outerGlass,
		lensContainer:   lensContainer,
		regularHost:     regularHost,
		regularMask:     regularMask,
		scrollView:      scrollView,
		selectedScroll:  selectedScroll,
		liftedContainer: liftedContainer,
		restingHost:     restingHost,
		restingPill:     restingPill,
		engine:          newTabLensEngine(),
	}

	if lensView, ok := tryCreateLiquidLensView(); ok {
		t.usesNativeLens = true
		t.lensView = lensView
		lensView.Send(glassSel("setUserInteractionEnabled:"), false)
		lensView.Send(glassSel("layer")).Send(glassSel("setZPosition:"), 10.0)
		// Draw restingPill in restingHost beneath lensView, tracking the lens's
		// live presentation bounds and flex transform across lift and retract.
		liftedContainer.Send(glassSel("setClipsToBounds:"), false)
		liftedContainer.Send(glassSel("addSubview:"), selectedScroll)
		selectedScroll.Send(glassSel("release"))

		sink := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
		sink.Send(glassSel("setHidden:"), true)
		sink.Send(glassSel("setUserInteractionEnabled:"), false)
		target := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
		sink.Send(glassSel("addSubview:"), target)
		target.Send(glassSel("release"))
		t.punchoutSink = sink
		t.punchoutTarget = target

		lensContainer.Send(glassSel("addSubview:"), restingHost)
		restingHost.Send(glassSel("release"))
		lensContainer.Send(glassSel("addSubview:"), liftedContainer)
		liftedContainer.Send(glassSel("release"))
		lensContainer.Send(glassSel("addSubview:"), lensView)
		lensView.Send(glassSel("release"))
		lensContainer.Send(glassSel("addSubview:"), regularHost)
		regularHost.Send(glassSel("release"))
		lensContainer.Send(glassSel("addSubview:"), sink)
		sink.Send(glassSel("release"))

		lensView.Send(glassSel("setLiftedContainerView:"), lensContainer)
		lensView.Send(glassSel("setLiftedContentView:"), liftedContainer)
		if objc.Send[bool](lensView, glassSel("respondsToSelector:"), glassSel("setOverridePunchoutView:")) {
			lensView.Send(glassSel("setOverridePunchoutView:"), target)
		}
		if objc.Send[bool](lensView, glassSel("respondsToSelector:"), glassSel("setLiftedContentMode:")) {
			lensView.Send(glassSel("setLiftedContentMode:"), int32(1))
		}
		if objc.Send[bool](lensView, glassSel("respondsToSelector:"), glassSel("setStyle:")) {
			lensView.Send(glassSel("setStyle:"), int32(1))
		}
		if objc.Send[bool](lensView, glassSel("respondsToSelector:"), glassSel("setWarpsContentBelow:")) {
			lensView.Send(glassSel("setWarpsContentBelow:"), true)
		}
		// Disable UIKit's sampled flexInteraction so our mirror-symmetric
		// LiquidLensFlex drives the deformation cleanly.
		if objc.Send[bool](lensView, glassSel("respondsToSelector:"), glassSel("flexInteraction")) {
			if flex := lensView.Send(glassSel("flexInteraction")); flex != 0 {
				if objc.Send[bool](flex, glassSel("respondsToSelector:"), glassSel("setPreferredFlexSources:")) {
					flex.Send(glassSel("setValue:forKey:"), appleNSNumber(0), lensString("preferredFlexSources"))
				}
			}
		}
	} else {
		// Graceful public-API Liquid Glass fallback.
		lensEffect := objc.ID(objc.GetClass("UIGlassEffect")).Send(glassSel("effectWithStyle:"), glassVariant(false))
		lensGlass := objc.ID(objc.GetClass("UIVisualEffectView")).Send(glassSel("alloc")).Send(glassSel("initWithEffect:"), lensEffect)
		lensGlass.Send(glassSel("setUserInteractionEnabled:"), false)
		lensGlass.Send(glassSel("setClipsToBounds:"), true)
		lensGlass.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))
		t.lensView = lensGlass

		mask := objc.ID(objc.GetClass("CALayer")).Send(glassSel("new"))
		mask.Send(glassSel("setBackgroundColor:"), iosWhiteColor(1).Send(glassSel("CGColor")))
		mask.Send(glassSel("setCornerCurve:"), lensString("continuous"))
		selectedScroll.Send(glassSel("layer")).Send(glassSel("setMask:"), mask)
		mask.Send(glassSel("release"))
		t.selectedMask = mask

		lensContainer.Send(glassSel("addSubview:"), restingHost)
		restingHost.Send(glassSel("release"))
		lensContainer.Send(glassSel("addSubview:"), lensGlass)
		lensGlass.Send(glassSel("release"))
		lensContainer.Send(glassSel("addSubview:"), regularHost)
		regularHost.Send(glassSel("release"))
		lensContainer.Send(glassSel("addSubview:"), selectedScroll)
		selectedScroll.Send(glassSel("release"))
		liftedContainer.Send(glassSel("release"))
		t.liftedContainer = 0
	}

	tap := objc.ID(objc.GetClass("UITapGestureRecognizer")).Send(glassSel("alloc")).Send(glassSel("initWithTarget:action:"), host, glassSel("mgTabLensTap:"))
	tap.Send(glassSel("setCancelsTouchesInView:"), false)
	host.Send(glassSel("addGestureRecognizer:"), tap)
	tap.Send(glassSel("release"))

	scrub := objc.ID(objc.GetClass("UILongPressGestureRecognizer")).Send(glassSel("alloc")).Send(glassSel("initWithTarget:action:"), host, glassSel("mgTabLensScrub:"))
	scrub.Send(glassSel("setMinimumPressDuration:"), 0.14)
	scrub.Send(glassSel("setAllowableMovement:"), 24.0)
	host.Send(glassSel("addGestureRecognizer:"), scrub)
	scrub.Send(glassSel("release"))

	tabLensNative.hosts[host] = t
	return t
}

func (t *iosTabLens) View() any           { return uintptr(t.host) }
func (t *iosTabLens) Command(string, any) {}

func (t *iosTabLens) SetProp(name string, value any) {
	if t.closed {
		return
	}
	now := appleNow()
	switch name {
	case "config":
		cfg := value.(tabLensConfig)
		prev := t.cfg
		had := t.hasCfg
		t.cfg = cfg
		t.hasCfg = true
		t.engine.reduceMotion = cfg.reduceMotion

		titlesChanged := !had || !slices.Equal(prev.titles, cfg.titles) || math.Abs(prev.fontSize-cfg.fontSize) >= 0.2
		colorsChanged := !had || prev.ink != cfg.ink || prev.accent != cfg.accent || prev.restingPill != cfg.restingPill
		if titlesChanged {
			t.rebuildLabels(cfg)
		} else if colorsChanged {
			t.applyColors(cfg)
		}
		t.restingPill.Send(glassSel("setBackgroundColor:"), iosUIColor(cfg.restingPill))

		selectionChanged := had && prev.selected != cfg.selected
		t.layoutTabs(now)
		if selectionChanged {
			switch {
			case cfg.selected == t.engine.selected:
				// Already triggered by onTap/onScrub; just ensure visibility.
				t.revealTab(cfg.selected, true)
			case t.engine.isTrackingSwipe(now):
				// Page swipe crossed into a neighbor tab: glide resting pill without lifting glass.
				t.engine.syncSwipeSelected(cfg.selected)
				t.revealTab(cfg.selected, true)
			default:
				t.engine.selectTab(cfg.selected, true, now)
				t.revealTab(cfg.selected, true)
			}
		} else if !had {
			t.engine.selectTab(cfg.selected, false, now)
			t.revealTab(cfg.selected, false)
		}
		t.applyLensVisuals(now)
		t.updateLink(now)

	case "offset":
		if !t.hasCfg {
			return
		}
		offset := value.(float64)
		t.engine.setPagerOffset(offset, t.cfg.pageWidth, now)
		t.applyLensVisuals(now)
		t.updateLink(now)
	}
}

func (t *iosTabLens) rebuildLabels(cfg tabLensConfig) {
	for _, lbl := range t.regularLabels {
		lbl.Send(glassSel("removeFromSuperview"))
	}
	for _, lbl := range t.selectedLabels {
		lbl.Send(glassSel("removeFromSuperview"))
	}
	t.regularLabels = make([]objc.ID, len(cfg.titles))
	t.selectedLabels = make([]objc.ID, len(cfg.titles))
	t.itemWidths = make([]float64, len(cfg.titles))

	regularFont := objc.ID(objc.GetClass("UIFont")).Send(glassSel("systemFontOfSize:weight:"), cfg.fontSize, float64(0.18))
	selectedFont := objc.ID(objc.GetClass("UIFont")).Send(glassSel("systemFontOfSize:weight:"), cfg.fontSize, float64(0.28))
	ink := iosUIColor(cfg.ink)
	accent := iosUIColor(cfg.accent)

	for i, title := range cfg.titles {
		nsTitle := lensString(title)

		reg := objc.ID(objc.GetClass("UILabel")).Send(glassSel("new"))
		reg.Send(glassSel("setFont:"), regularFont)
		reg.Send(glassSel("setTextColor:"), ink)
		reg.Send(glassSel("setText:"), nsTitle)
		reg.Send(glassSel("setTextAlignment:"), int64(1))
		reg.Send(glassSel("setUserInteractionEnabled:"), false)
		t.scrollView.Send(glassSel("addSubview:"), reg)
		reg.Send(glassSel("release"))
		t.regularLabels[i] = reg

		sel := objc.ID(objc.GetClass("UILabel")).Send(glassSel("new"))
		sel.Send(glassSel("setFont:"), selectedFont)
		sel.Send(glassSel("setTextColor:"), accent)
		sel.Send(glassSel("setText:"), nsTitle)
		sel.Send(glassSel("setTextAlignment:"), int64(1))
		sel.Send(glassSel("setUserInteractionEnabled:"), false)
		t.selectedScroll.Send(glassSel("addSubview:"), sel)
		sel.Send(glassSel("release"))
		t.selectedLabels[i] = sel

		sz := objc.Send[appleSize](sel, glassSel("intrinsicContentSize"))
		t.itemWidths[i] = max(48.0, math.Ceil(sz.width)+28.0)
	}
}

func (t *iosTabLens) applyColors(cfg tabLensConfig) {
	ink := iosUIColor(cfg.ink)
	accent := iosUIColor(cfg.accent)
	for _, lbl := range t.regularLabels {
		lbl.Send(glassSel("setTextColor:"), ink)
	}
	for _, lbl := range t.selectedLabels {
		lbl.Send(glassSel("setTextColor:"), accent)
	}
}

func (t *iosTabLens) layout(now float64) {
	if !t.hasCfg || t.closed {
		return
	}
	t.layoutTabs(now)
	t.applyLensVisuals(now)
}

func (t *iosTabLens) layoutTabs(now float64) {
	bounds := objc.Send[appleRect](t.host, glassSel("bounds"))
	if bounds.width <= 0 || bounds.height <= 0 {
		return
	}
	prevVW := t.viewportWidth
	vw := max(0, bounds.width-2*tabLensInset)
	lh := max(0, bounds.height-2*tabLensInset)
	t.viewportWidth = vw
	t.lensHeight = lh

	appleCATransactionBegin()
	defer appleCATransactionCommit()

	t.outerGlass.Send(glassSel("setFrame:"), bounds)
	t.outerGlass.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), bounds.height/2)

	lensRect := appleRect{x: tabLensInset, y: tabLensInset, width: vw, height: lh}
	t.lensContainer.Send(glassSel("setFrame:"), lensRect)

	localFull := appleRect{width: vw, height: lh}
	t.regularHost.Send(glassSel("setFrame:"), localFull)
	t.regularHost.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), lh/2)
	t.scrollView.Send(glassSel("setFrame:"), localFull)
	t.scrollView.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), lh/2)
	if t.liftedContainer != 0 {
		t.liftedContainer.Send(glassSel("setFrame:"), localFull)
		t.liftedContainer.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), lh/2)
	}
	t.selectedScroll.Send(glassSel("setCenter:"), applePoint{x: vw / 2, y: lh / 2})
	t.selectedScroll.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), lh/2)

	spans, contentW, _ := tabLensLayout(t.itemWidths, vw)
	t.contentWidth = contentW
	t.scrollView.Send(glassSel("setContentSize:"), appleSize{width: contentW, height: lh})
	t.scrollView.Send(glassSel("setScrollEnabled:"), contentW > vw+0.5)

	for i, sp := range spans {
		r := appleRect{x: sp.x, y: 0, width: sp.width, height: lh}
		t.regularLabels[i].Send(glassSel("setFrame:"), r)
		t.selectedLabels[i].Send(glassSel("setFrame:"), r)
	}
	t.engine.setLayout(spans, t.cfg.selected, now)
	if prevVW > 0 && vw < prevVW-0.5 && contentW > vw+0.5 {
		t.revealTab(t.engine.selected, true)
	}
}

func (t *iosTabLens) revealTab(index int, animated bool) {
	if index < 0 || index >= len(t.engine.spans) || t.viewportWidth <= 0 {
		return
	}
	targetX := tabLensTargetScroll(t.engine.spans[index], t.contentWidth, t.viewportWidth)
	cur := objc.Send[applePoint](t.scrollView, glassSel("contentOffset"))
	if math.Abs(cur.x-targetX) < 0.5 {
		return
	}
	t.scrollView.Send(glassSel("setContentOffset:animated:"), applePoint{x: targetX, y: 0}, animated && !t.cfg.reduceMotion)
}

func (t *iosTabLens) syncScrollAndLens(now float64) {
	if !t.hasCfg || t.closed {
		return
	}
	t.applyLensVisuals(now)
}

func iosAnimateSpring(duration, bounce float64, animations func()) {
	uiview := objc.ID(objc.GetClass("UIView"))
	block := apple.NewBlock(func(objc.Block) { animations() })
	defer block.Release()
	const opts = uint64((1 << 1) | (1 << 2)) // AllowUserInteraction | BeginFromCurrentState
	sel := glassSel("animateWithSpringDuration:bounce:initialSpringVelocity:delay:options:animations:completion:")
	if objc.Send[bool](uiview, glassSel("respondsToSelector:"), sel) {
		uiview.Send(sel, duration, bounce, 0.0, 0.0, opts, block, objc.Block(0))
		return
	}
	uiview.Send(
		glassSel("animateWithDuration:delay:usingSpringWithDamping:initialSpringVelocity:options:animations:completion:"),
		duration, 0.0, max(0.01, 1.0-bounce), 0.0, opts, block, objc.Block(0),
	)
}

func iosAnimateEaseOut(duration, delay float64, animations func()) {
	uiview := objc.ID(objc.GetClass("UIView"))
	block := apple.NewBlock(func(objc.Block) { animations() })
	defer block.Release()
	// AllowUserInteraction | BeginFromCurrentState | CurveEaseOut (2 << 16)
	const opts = uint64((1 << 1) | (1 << 2) | (2 << 16))
	uiview.Send(
		glassSel("animateWithDuration:delay:options:animations:completion:"),
		duration, delay, opts, block, objc.Block(0),
	)
}

func iosLensViewIsLifted(lensView objc.ID) (bool, bool) {
	sel := glassSel("_lifted")
	if !objc.Send[bool](lensView, glassSel("respondsToSelector:"), sel) {
		return false, false
	}
	return objc.Send[bool](lensView, sel), true
}

// syncNativeLensState drives _UILiquidLensView's lift/retract and bounds
// animations OUTSIDE CATransaction.setDisableActions(true). UIKit lays its
// internal glass material out along with UIView animations on bounds and
// setLifted:animated:alongsideAnimations:completion:, so running them inside a
// disabled-actions transaction kills the lift and retract animations.
func (t *iosTabLens) syncNativeLensState(desiredLifted bool, desiredW, desiredH float64, animated bool, now float64) {
	if !t.usesNativeLens {
		return
	}
	targetBounds := appleRect{width: desiredW, height: desiredH}
	restingAlpha := 1.0
	if desiredLifted {
		restingAlpha = 0.0
	}

	if !t.hasAppliedBounds {
		t.hasAppliedBounds = true
		t.appliedBoundsW = desiredW
		t.appliedBoundsH = desiredH
		t.nativeLifted = desiredLifted
		appleCATransactionBegin()
		t.lensView.Send(glassSel("setBounds:"), targetBounds)
		t.restingPill.Send(glassSel("setAlpha:"), restingAlpha)
		appleCATransactionCommit()
		if desiredLifted {
			t.lensView.Send(
				glassSel("setLifted:animated:alongsideAnimations:completion:"),
				true, false, objc.Block(0), objc.Block(0),
			)
		}
		return
	}

	if t.nativeLifted != desiredLifted {
		t.nativeLifted = desiredLifted
		t.appliedBoundsW = desiredW
		t.appliedBoundsH = desiredH
		if !desiredLifted && animated {
			t.retractUntil = now + tabLensLiftResponse + 0.12
		}
		if animated {
			// Explicitly re-enable Core Animation actions even when invoked
			// inside NSGo's apple.WithoutAnimation transaction.
			appleCATransactionBeginAnimated()
			defer appleCATransactionCommit()
		}
		if actual, ok := iosLensViewIsLifted(t.lensView); !ok || actual != desiredLifted {
			t.lensView.Send(
				glassSel("setLifted:animated:alongsideAnimations:completion:"),
				desiredLifted, animated, objc.Block(0), objc.Block(0),
			)
		}
		if animated {
			iosAnimateSpring(tabLensLiftResponse, 0.0, func() {
				t.lensView.Send(glassSel("setBounds:"), targetBounds)
			})
			if desiredLifted {
				// Clear resting tint quickly as the droplet lifts so no green
				// smudge trails behind the glass.
				iosAnimateEaseOut(0.06, 0.0, func() {
					t.restingPill.Send(glassSel("setAlpha:"), 0.0)
				})
			} else {
				// Fade resting tint back in smoothly while restingPill matches
				// lensView's exact shrinking presentation bounds every frame.
				iosAnimateEaseOut(0.18, 0.04, func() {
					t.restingPill.Send(glassSel("setAlpha:"), 1.0)
				})
			}
		} else {
			t.lensView.Send(glassSel("setBounds:"), targetBounds)
			t.restingPill.Send(glassSel("setAlpha:"), restingAlpha)
		}
		return
	}

	if math.Abs(desiredW-t.appliedBoundsW) >= 0.5 || math.Abs(desiredH-t.appliedBoundsH) >= 0.5 {
		t.appliedBoundsW = desiredW
		t.appliedBoundsH = desiredH
		if animated && (t.nativeLifted || t.engine.isMoving(now)) {
			appleCATransactionBeginAnimated()
			defer appleCATransactionCommit()
			iosAnimateSpring(tabLensLiftResponse, 0.0, func() {
				t.lensView.Send(glassSel("setBounds:"), targetBounds)
			})
		} else {
			appleCATransactionBegin()
			t.lensView.Send(glassSel("setBounds:"), targetBounds)
			appleCATransactionCommit()
		}
	}
}

func (t *iosTabLens) applyLensVisuals(now float64) {
	if !t.hasCfg || t.closed || t.viewportWidth <= 0 || t.lensHeight <= 0 || len(t.engine.spans) == 0 {
		return
	}
	scrollX := objc.Send[applePoint](t.scrollView, glassSel("contentOffset")).x
	baseX := t.engine.curX - scrollX
	baseW := t.engine.curW
	baseH := t.lensHeight
	lift := unit(t.engine.liftAmount)
	expand := tabLensLiftedInset * lift
	lensW := baseW + 2*expand
	lensH := baseH + 2*expand
	center := applePoint{x: baseX + baseW/2, y: baseH / 2}
	flex := t.engine.flexAnim.flex
	transform := appleTransform3DScaleTranslate(flex.scaleX, flex.scaleY, flex.driftX, flex.driftY)

	if t.usesNativeLens {
		targetBaseW := baseW
		if !t.engine.trackingOffset && !t.engine.scrubbing && t.engine.dstW > 0 {
			targetBaseW = t.engine.dstW
		}
		expandTarget := 0.0
		if t.engine.lifted {
			expandTarget = tabLensLiftedInset
		}
		t.syncNativeLensState(t.engine.lifted, targetBaseW+2*expandTarget, baseH+2*expandTarget, !t.cfg.reduceMotion, now)
	}

	appleCATransactionBegin()
	defer appleCATransactionCommit()

	t.selectedScroll.Send(glassSel("setBounds:"), appleRect{x: scrollX, y: 0, width: t.viewportWidth, height: t.lensHeight})

	// Punch a clean transparent pill hole out of regularHost via even-odd mask
	// so unselected labels never bleed through behind the selected lens labels.
	holeW, holeH := lensW, lensH
	if t.usesNativeLens {
		if pres := t.lensView.Send(glassSel("layer")).Send(glassSel("presentationLayer")); pres != 0 {
			pb := objc.Send[appleRect](pres, glassSel("bounds"))
			if pb.width > 0 && pb.height > 0 {
				holeW, holeH = pb.width, pb.height
			}
		}
	}
	// Match restingPill to the lens's live presentation bounds and flex transform
	// while lifted or retracting so retracting from lifted -> resting always forms
	// one unified capsule rather than a small inner pill inside a larger glass ring.
	// Expand restingHost vertically only while lifted/retracting; at rest clip it
	// cleanly to the inner rounded capsule so scrolled tabs round into the edges.
	expanded := t.usesNativeLens && (t.nativeLifted || now < t.retractUntil)
	pillW, pillH := baseW, baseH
	hostYOffset := 0.0
	if expanded {
		pillW, pillH = holeW, holeH
		hostYOffset = tabLensLiftedInset
		t.restingHost.Send(glassSel("setFrame:"), appleRect{x: 0, y: -tabLensLiftedInset, width: t.viewportWidth, height: t.lensHeight + 2*tabLensLiftedInset})
		t.restingHost.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), 0.0)
	} else {
		t.restingHost.Send(glassSel("setFrame:"), appleRect{x: 0, y: 0, width: t.viewportWidth, height: t.lensHeight})
		t.restingHost.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), t.lensHeight/2)
	}
	t.restingPill.Send(glassSel("setBounds:"), appleRect{width: pillW, height: pillH})
	t.restingPill.Send(glassSel("setCenter:"), applePoint{x: center.x, y: center.y + hostYOffset})
	t.restingPill.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), min(pillW, pillH)/2)
	t.restingPill.Send(glassSel("layer")).Send(glassSel("setTransform:"), transform)
	if !t.usesNativeLens {
		t.restingPill.Send(glassSel("setAlpha:"), 1.0-lift)
	}
	flexedW := max(1, holeW*flex.scaleX)
	flexedH := max(1, holeH*flex.scaleY)
	flexedCX := center.x + flex.driftX*flex.scaleX
	flexedCY := center.y + flex.driftY*flex.scaleY
	holeRect := appleRect{x: flexedCX - flexedW/2, y: flexedCY - flexedH/2, width: flexedW, height: flexedH}
	outerPath := objc.ID(objc.GetClass("UIBezierPath")).Send(glassSel("bezierPathWithRect:"), appleRect{width: t.viewportWidth, height: t.lensHeight})
	holePath := objc.ID(objc.GetClass("UIBezierPath")).Send(glassSel("bezierPathWithRoundedRect:cornerRadius:"), holeRect, min(flexedW, flexedH)/2)
	outerPath.Send(glassSel("appendPath:"), holePath)
	t.regularMask.Send(glassSel("setPath:"), outerPath.Send(glassSel("CGPath")))

	if t.usesNativeLens {
		t.lensView.Send(glassSel("setCenter:"), center)
		t.lensView.Send(glassSel("layer")).Send(glassSel("setTransform:"), transform)
	} else {
		lensBounds := appleRect{width: lensW, height: lensH}
		t.lensView.Send(glassSel("setBounds:"), lensBounds)
		t.lensView.Send(glassSel("setCenter:"), center)
		t.lensView.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), min(lensW, lensH)/2)
		t.lensView.Send(glassSel("layer")).Send(glassSel("setTransform:"), transform)
		t.lensView.Send(glassSel("setAlpha:"), lift)

		if t.selectedMask != 0 {
			t.selectedMask.Send(glassSel("setBounds:"), appleRect{width: baseW + 2*expand, height: baseH + 2*expand})
			t.selectedMask.Send(glassSel("setPosition:"), applePoint{x: t.engine.curX + baseW/2, y: baseH / 2})
			t.selectedMask.Send(glassSel("setCornerRadius:"), min(lensW, lensH)/2)
			t.selectedMask.Send(glassSel("setTransform:"), transform)
		}
	}
}

func (t *iosTabLens) hitTabAtHostPoint(pt applePoint) int {
	if len(t.engine.spans) == 0 {
		return -1
	}
	scrollX := objc.Send[applePoint](t.scrollView, glassSel("contentOffset")).x
	cx := pt.x - tabLensInset + scrollX
	for i, sp := range t.engine.spans {
		if cx >= sp.x && cx <= sp.x+sp.width {
			return i
		}
	}
	if cx < 0 {
		return 0
	}
	return len(t.engine.spans) - 1
}

func (t *iosTabLens) onTap(rec objc.ID) {
	if t.closed || !t.hasCfg {
		return
	}
	if objc.Send[int64](rec, glassSel("state")) != 3 { // UIGestureRecognizerStateEnded
		return
	}
	pt := objc.Send[applePoint](rec, glassSel("locationInView:"), t.host)
	idx := t.hitTabAtHostPoint(pt)
	if idx < 0 || idx >= len(t.cfg.titles) {
		return
	}
	now := appleNow()
	if idx == t.engine.selected {
		t.engine.triggerLift(now, 0.18)
		t.applyLensVisuals(now)
		t.updateLink(now)
		if t.cx != nil {
			t.cx.Emit("reselect", idx)
		}
		return
	}
	t.engine.selectTab(idx, true, now)
	t.revealTab(idx, true)
	t.applyLensVisuals(now)
	t.updateLink(now)
	if t.cx != nil {
		t.cx.Emit("select", idx)
	}
}

func (t *iosTabLens) onScrub(rec objc.ID) {
	if t.closed || !t.hasCfg || len(t.engine.spans) == 0 {
		return
	}
	state := objc.Send[int64](rec, glassSel("state"))
	pt := objc.Send[applePoint](rec, glassSel("locationInView:"), t.host)
	scrollX := objc.Send[applePoint](t.scrollView, glassSel("contentOffset")).x
	contentX := pt.x - tabLensInset + scrollX
	now := appleNow()

	switch state {
	case 1: // Began
		t.engine.beginScrub(contentX, now)
	case 2: // Changed
		t.engine.moveScrub(contentX, now)
	case 3, 4, 5: // Ended, Cancelled, Failed
		idx := t.engine.endScrub(contentX, now)
		t.revealTab(idx, true)
		if t.cx != nil && idx != t.cfg.selected {
			t.cx.Emit("select", idx)
		}
	default:
		return
	}
	t.applyLensVisuals(now)
	t.updateLink(now)
}

func (t *iosTabLens) updateLink(now float64) {
	if t.closed {
		return
	}
	if t.engine.isMoving(now) || (t.usesNativeLens && now < t.retractUntil) {
		if t.link == 0 {
			link := objc.ID(objc.GetClass("CADisplayLink")).Send(glassSel("displayLinkWithTarget:selector:"), t.host, glassSel("mgTabLensTick:"))
			if link != 0 {
				rate := float32(60)
				if screen := objc.ID(objc.GetClass("UIScreen")).Send(glassSel("mainScreen")); screen != 0 {
					if fps := objc.Send[int](screen, glassSel("maximumFramesPerSecond")); fps > 60 {
						rate = float32(fps)
					}
				}
				link.Send(glassSel("setPreferredFrameRateRange:"), appleFrameRateRange{minimum: 30, maximum: rate, preferred: rate})
				link.Send(glassSel("addToRunLoop:forMode:"), objc.ID(objc.GetClass("NSRunLoop")).Send(glassSel("mainRunLoop")), appleCommonModes())
				t.link = link.Send(glassSel("retain"))
			}
		}
		if t.link != 0 {
			t.link.Send(glassSel("setPaused:"), false)
		}
	} else if t.link != 0 {
		t.link.Send(glassSel("setPaused:"), true)
	}
}

func (t *iosTabLens) tick() {
	now := appleNow()
	t.engine.stepTo(now, t.lensHeight)
	t.applyLensVisuals(now)
	t.updateLink(now)
}

func (t *iosTabLens) Close() {
	t.closed = true
	t.cx = nil
	if t.link != 0 {
		t.link.Send(glassSel("invalidate"))
		t.link.Send(glassSel("release"))
		t.link = 0
	}
	if t.scrollView != 0 {
		t.scrollView.Send(glassSel("setDelegate:"), objc.ID(0))
	}
	delete(tabLensNative.hosts, t.host)
	if t.host != 0 {
		t.host.Send(glassSel("release"))
		t.host = 0
	}
}
