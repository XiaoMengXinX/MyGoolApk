//go:build darwin && !ios

package app

import (
	"math"
	"slices"
	"sync"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

// macTabLens draws the Liquid Lens folder tab strip inside macOS's outer glass
// capsule while Go's sideScroll + RoleTab views handle layout, scrolling,
// hover, clicks and accessibility.
type macTabLens struct {
	host           objc.ID // MGMacTabLensHost (NSView, hitTest -> nil)
	restingPill    objc.ID // CALayer translucent resting selection pill
	regularHost    objc.ID // NSView holding regularRow, masked by regularMask
	regularRow     objc.ID // NSView holding unselected NSTextFields
	regularMask    objc.ID // CAShapeLayer (even-odd) cleanly cutting out the lens region
	lensGlass      objc.ID // NSGlassEffectView lifted droplet lens
	lensContent    objc.ID // NSView
	selectedMask   objc.ID // CALayer mask clipping accent labels to the lens
	selectedRow    objc.ID // NSView holding accent NSTextFields
	timer          objc.ID // NSTimer at 120Hz while animating
	regularLabels  []objc.ID
	selectedLabels []objc.ID
	spans          []tabLensSpan
	scrollX        float64
	lensHeight     float64

	cfg    tabLensConfig
	hasCfg bool
	engine tabLensEngine
	closed bool
}

var macTabLensNative struct {
	once  sync.Once
	host  objc.Class
	hosts map[objc.ID]*macTabLens
}

func initMacTabLensNative() {
	macFollowGlassNative.once.Do(initMacFollowGlassNative)
	n := &macTabLensNative
	n.hosts = make(map[objc.ID]*macTabLens)
	cls, err := objc.RegisterClass("MGMacTabLensHost", objc.GetClass("NSView"), nil, nil, []objc.MethodDef{
		{
			Cmd: glassSel("isFlipped"),
			Fn:  func(objc.ID, objc.SEL) bool { return true },
		},
		{
			Cmd: glassSel("hitTest:"),
			Fn:  func(objc.ID, objc.SEL, applePoint) objc.ID { return 0 },
		},
		{
			Cmd: glassSel("layout"),
			Fn: func(self objc.ID, cmd objc.SEL) {
				objc.SendSuper[objc.ID](self, cmd)
				if t := n.hosts[self]; t != nil {
					t.applyVisuals(appleNow())
				}
			},
		},
		{
			Cmd: glassSel("mgMacTabLensTick:"),
			Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if t := n.hosts[self]; t != nil {
					t.tick()
				}
			},
		},
	})
	if err != nil {
		panic(err)
	}
	n.host = cls
}

func newTabLens(*core.NativeContext) core.NativeComponent {
	macTabLensNative.once.Do(initMacTabLensNative)
	host := objc.ID(macTabLensNative.host).Send(glassSel("new"))
	host.Send(glassSel("setWantsLayer:"), true)
	hostLayer := host.Send(glassSel("layer"))
	hostLayer.Send(glassSel("setMasksToBounds:"), false)

	restingPill := objc.ID(objc.GetClass("CALayer")).Send(glassSel("new"))
	restingPill.Send(glassSel("setCornerCurve:"), lensString("continuous"))
	hostLayer.Send(glassSel("addSublayer:"), restingPill)
	restingPill.Send(glassSel("release"))

	regularHost := objc.ID(macFollowGlassNative.flipped).Send(glassSel("new"))
	regularHost.Send(glassSel("setWantsLayer:"), true)
	regHostLayer := regularHost.Send(glassSel("layer"))
	regHostLayer.Send(glassSel("setMasksToBounds:"), true)

	regularRow := objc.ID(macFollowGlassNative.flipped).Send(glassSel("new"))
	regularRow.Send(glassSel("setWantsLayer:"), true)
	regularHost.Send(glassSel("addSubview:"), regularRow)
	regularRow.Send(glassSel("release"))

	regularMask := objc.ID(objc.GetClass("CAShapeLayer")).Send(glassSel("new"))
	regularMask.Send(glassSel("setFillRule:"), lensString("even-odd"))
	regHostLayer.Send(glassSel("setMask:"), regularMask)
	regularMask.Send(glassSel("release"))

	host.Send(glassSel("addSubview:"), regularHost)
	regularHost.Send(glassSel("release"))

	lensGlass := objc.ID(objc.GetClass("NSGlassEffectView")).Send(glassSel("new"))
	lensGlass.Send(glassSel("setWantsLayer:"), true)
	lensContent := objc.ID(macFollowGlassNative.flipped).Send(glassSel("new"))
	lensContent.Send(glassSel("setWantsLayer:"), true)
	lensGlass.Send(glassSel("setContentView:"), lensContent)
	lensContent.Send(glassSel("release"))
	host.Send(glassSel("addSubview:"), lensGlass)
	lensGlass.Send(glassSel("release"))

	selectedRow := objc.ID(macFollowGlassNative.flipped).Send(glassSel("new"))
	selectedRow.Send(glassSel("setWantsLayer:"), true)
	selectedMask := objc.ID(objc.GetClass("CALayer")).Send(glassSel("new"))
	selectedMask.Send(glassSel("setBackgroundColor:"), macWhiteColor(1).Send(glassSel("CGColor")))
	selectedMask.Send(glassSel("setCornerCurve:"), lensString("continuous"))
	selectedRow.Send(glassSel("layer")).Send(glassSel("setMask:"), selectedMask)
	selectedMask.Send(glassSel("release"))
	host.Send(glassSel("addSubview:"), selectedRow)
	selectedRow.Send(glassSel("release"))

	t := &macTabLens{
		host:          host,
		restingPill:   restingPill,
		regularHost:   regularHost,
		regularRow:    regularRow,
		regularMask:   regularMask,
		lensGlass:     lensGlass,
		lensContent:   lensContent,
		selectedMask:  selectedMask,
		selectedRow:   selectedRow,
		engine:        newTabLensEngine(),
	}
	macTabLensNative.hosts[host] = t
	return t
}

func (t *macTabLens) View() any           { return uintptr(t.host) }
func (t *macTabLens) Command(string, any) {}

func (t *macTabLens) SetProp(name string, value any) {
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
		if !had || !slices.Equal(prev.titles, cfg.titles) || math.Abs(prev.fontSize-cfg.fontSize) >= 0.2 {
			t.rebuildLabels(cfg)
		} else if prev.ink != cfg.ink || prev.accent != cfg.accent {
			ink := macNSColor(cfg.ink)
			accent := macNSColor(cfg.accent)
			for _, lbl := range t.regularLabels {
				lbl.Send(glassSel("setTextColor:"), ink)
			}
			for _, lbl := range t.selectedLabels {
				lbl.Send(glassSel("setTextColor:"), accent)
			}
		}
		t.restingPill.Send(glassSel("setBackgroundColor:"), macNSColor(cfg.restingPill).Send(glassSel("CGColor")))
		if had && prev.selected != cfg.selected {
			if t.engine.isTrackingSwipe(now) {
				t.engine.syncSwipeSelected(cfg.selected)
			} else {
				t.engine.selectTab(cfg.selected, true, now)
			}
		} else if !had && len(t.spans) > 0 {
			t.engine.selectTab(cfg.selected, false, now)
		}
		t.applyVisuals(now)
		t.updateTimer(now)

	case "spans":
		spans := value.([]tabLensSpan)
		t.spans = spans
		t.engine.setLayout(spans, t.cfg.selected, now)
		t.layoutLabels()
		t.applyVisuals(now)
		t.updateTimer(now)

	case "scrollX":
		t.scrollX = value.(float64)
		t.applyVisuals(now)

	case "offset":
		if !t.hasCfg {
			return
		}
		t.engine.setPagerOffset(value.(float64), t.cfg.pageWidth, now)
		t.applyVisuals(now)
		t.updateTimer(now)
	}
}

func (t *macTabLens) rebuildLabels(cfg tabLensConfig) {
	for _, lbl := range t.regularLabels {
		lbl.Send(glassSel("removeFromSuperview"))
	}
	for _, lbl := range t.selectedLabels {
		lbl.Send(glassSel("removeFromSuperview"))
	}
	t.regularLabels = make([]objc.ID, len(cfg.titles))
	t.selectedLabels = make([]objc.ID, len(cfg.titles))
	regFont := objc.ID(objc.GetClass("NSFont")).Send(glassSel("systemFontOfSize:weight:"), cfg.fontSize, float64(0.18))
	selFont := objc.ID(objc.GetClass("NSFont")).Send(glassSel("systemFontOfSize:weight:"), cfg.fontSize, float64(0.28))
	ink := macNSColor(cfg.ink)
	accent := macNSColor(cfg.accent)
	for i, title := range cfg.titles {
		nsTitle := lensString(title)
		reg := objc.ID(objc.GetClass("NSTextField")).Send(glassSel("labelWithString:"), nsTitle)
		reg.Send(glassSel("setWantsLayer:"), true)
		reg.Send(glassSel("setFont:"), regFont)
		reg.Send(glassSel("setTextColor:"), ink)
		reg.Send(glassSel("setAlignment:"), int64(1))
		reg.Send(glassSel("setAccessibilityElement:"), false)
		t.regularRow.Send(glassSel("addSubview:"), reg)
		t.regularLabels[i] = reg

		sel := objc.ID(objc.GetClass("NSTextField")).Send(glassSel("labelWithString:"), nsTitle)
		sel.Send(glassSel("setWantsLayer:"), true)
		sel.Send(glassSel("setFont:"), selFont)
		sel.Send(glassSel("setTextColor:"), accent)
		sel.Send(glassSel("setAlignment:"), int64(1))
		sel.Send(glassSel("setAccessibilityElement:"), false)
		t.selectedRow.Send(glassSel("addSubview:"), sel)
		t.selectedLabels[i] = sel
	}
	t.layoutLabels()
}

func (t *macTabLens) layoutLabels() {
	bounds := objc.Send[appleRect](t.host, glassSel("bounds"))
	lh := max(0, bounds.height-2*tabLensInset)
	t.lensHeight = lh
	for i := range t.selectedLabels {
		if i >= len(t.spans) {
			break
		}
		sp := t.spans[i]
		sz := objc.Send[appleSize](t.selectedLabels[i], glassSel("intrinsicContentSize"))
		y := (lh - sz.height) / 2
		r := appleRect{x: sp.x - t.scrollX, y: y, width: sp.width, height: sz.height}
		t.regularLabels[i].Send(glassSel("setFrame:"), r)
		t.selectedLabels[i].Send(glassSel("setFrame:"), r)
	}
}

func (t *macTabLens) applyVisuals(now float64) {
	if !t.hasCfg || t.closed || len(t.engine.spans) == 0 {
		return
	}
	bounds := objc.Send[appleRect](t.host, glassSel("bounds"))
	if bounds.width <= 0 || bounds.height <= 0 {
		return
	}
	lh := max(0, bounds.height-2*tabLensInset)
	t.lensHeight = lh

	appleCATransactionBegin()
	defer appleCATransactionCommit()

	rowFrame := appleRect{x: 0, y: tabLensInset, width: bounds.width, height: lh}
	t.regularHost.Send(glassSel("setFrame:"), rowFrame)
	t.regularRow.Send(glassSel("setFrame:"), appleRect{width: bounds.width, height: lh})
	t.selectedRow.Send(glassSel("setFrame:"), rowFrame)
	t.layoutLabels()

	baseX := t.engine.curX - t.scrollX
	baseW := t.engine.curW
	baseH := lh
	lift := unit(t.engine.liftAmount)
	expand := tabLensMacLiftInset * lift
	flex := t.engine.flexAnim.flex

	lensW := max(1, (baseW+2*expand)*flex.scaleX)
	lensH := max(1, (baseH+2*expand)*flex.scaleY)
	cx := baseX + baseW/2 + flex.driftX*flex.scaleX
	cy := tabLensInset + baseH/2 + flex.driftY*flex.scaleY

	t.restingPill.Send(glassSel("setFrame:"), appleRect{x: baseX, y: tabLensInset, width: baseW, height: baseH})
	t.restingPill.Send(glassSel("setCornerRadius:"), baseH/2)
	t.restingPill.Send(glassSel("setOpacity:"), float32(1.0-lift*0.85))

	lensFrame := appleRect{x: cx - lensW/2, y: cy - lensH/2, width: lensW, height: lensH}
	t.lensGlass.Send(glassSel("setFrame:"), lensFrame)
	t.lensGlass.Send(glassSel("setCornerRadius:"), min(lensW, lensH)/2)
	if t.cfg.resizing {
		t.lensGlass.Send(glassSel("setAlphaValue:"), 0.0)
	} else {
		t.lensGlass.Send(glassSel("setAlphaValue:"), lift)
	}

	localMaskFrame := appleRect{x: cx - lensW/2, y: cy - tabLensInset - lensH/2, width: lensW, height: lensH}
	maskRadius := min(lensW, lensH) / 2
	t.selectedMask.Send(glassSel("setFrame:"), localMaskFrame)
	t.selectedMask.Send(glassSel("setCornerRadius:"), maskRadius)

	outerPath := objc.ID(objc.GetClass("NSBezierPath")).Send(glassSel("bezierPathWithRect:"), appleRect{width: bounds.width, height: lh})
	holePath := objc.ID(objc.GetClass("NSBezierPath")).Send(glassSel("bezierPathWithRoundedRect:xRadius:yRadius:"), localMaskFrame, maskRadius, maskRadius)
	outerPath.Send(glassSel("appendBezierPath:"), holePath)
	t.regularMask.Send(glassSel("setPath:"), outerPath.Send(glassSel("CGPath")))
}

func (t *macTabLens) updateTimer(now float64) {
	if t.closed {
		return
	}
	if t.engine.isMoving(now) {
		if t.timer == 0 {
			tm := objc.ID(objc.GetClass("NSTimer")).Send(
				glassSel("timerWithTimeInterval:target:selector:userInfo:repeats:"),
				1.0/120.0, t.host, glassSel("mgMacTabLensTick:"), objc.ID(0), true,
			)
			objc.ID(objc.GetClass("NSRunLoop")).Send(glassSel("mainRunLoop")).Send(glassSel("addTimer:forMode:"), tm, appleCommonModes())
			t.timer = tm.Send(glassSel("retain"))
		}
	} else if t.timer != 0 {
		t.timer.Send(glassSel("invalidate"))
		t.timer.Send(glassSel("release"))
		t.timer = 0
	}
}

func (t *macTabLens) tick() {
	now := appleNow()
	t.engine.stepTo(now, t.lensHeight)
	t.applyVisuals(now)
	t.updateTimer(now)
}

func (t *macTabLens) Close() {
	t.closed = true
	if t.timer != 0 {
		t.timer.Send(glassSel("invalidate"))
		t.timer.Send(glassSel("release"))
		t.timer = 0
	}
	delete(macTabLensNative.hosts, t.host)
	if t.host != 0 {
		t.host.Send(glassSel("release"))
		t.host = 0
	}
}
