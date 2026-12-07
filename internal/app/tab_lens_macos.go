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
	selectedMask   objc.ID // CALayer mask clipping accent labels to the lens
	selectedRow    objc.ID // NSView holding accent NSTextFields
	regularLabels  []objc.ID
	selectedLabels []objc.ID
	spans          []tabLensSpan
	scrollX        float64

	cfg    tabLensConfig
	hasCfg bool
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
					t.applyVisuals()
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
		host:         host,
		restingPill:  restingPill,
		regularHost:  regularHost,
		regularRow:   regularRow,
		regularMask:  regularMask,
		selectedMask: selectedMask,
		selectedRow:  selectedRow,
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
	switch name {
	case "config":
		cfg := value.(tabLensConfig)
		prev := t.cfg
		had := t.hasCfg
		t.cfg = cfg
		t.hasCfg = true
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
		t.applyVisuals()

	case "spans":
		spans := value.([]tabLensSpan)
		t.spans = spans
		t.layoutLabels()
		t.applyVisuals()

	case "scrollX":
		t.scrollX = value.(float64)
		t.applyVisuals()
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

func (t *macTabLens) applyVisuals() {
	if !t.hasCfg || t.closed || t.cfg.selected < 0 || t.cfg.selected >= len(t.spans) {
		return
	}
	bounds := objc.Send[appleRect](t.host, glassSel("bounds"))
	if bounds.width <= 0 || bounds.height <= 0 {
		return
	}
	lh := max(0, bounds.height-2*tabLensInset)

	appleCATransactionBegin()
	defer appleCATransactionCommit()

	rowFrame := appleRect{x: 0, y: tabLensInset, width: bounds.width, height: lh}
	t.regularHost.Send(glassSel("setFrame:"), rowFrame)
	t.regularRow.Send(glassSel("setFrame:"), appleRect{width: bounds.width, height: lh})
	t.selectedRow.Send(glassSel("setFrame:"), rowFrame)
	t.layoutLabels()

	span := t.spans[t.cfg.selected]
	selection := appleRect{x: span.x - t.scrollX, width: span.width, height: lh}
	maskRadius := lh / 2
	pill := selection
	pill.y = tabLensInset
	t.restingPill.Send(glassSel("setFrame:"), pill)
	t.restingPill.Send(glassSel("setCornerRadius:"), maskRadius)

	t.selectedMask.Send(glassSel("setFrame:"), selection)
	t.selectedMask.Send(glassSel("setCornerRadius:"), maskRadius)

	outerPath := objc.ID(objc.GetClass("NSBezierPath")).Send(glassSel("bezierPathWithRect:"), appleRect{width: bounds.width, height: lh})
	holePath := objc.ID(objc.GetClass("NSBezierPath")).Send(glassSel("bezierPathWithRoundedRect:xRadius:yRadius:"), selection, maskRadius, maskRadius)
	outerPath.Send(glassSel("appendBezierPath:"), holePath)
	t.regularMask.Send(glassSel("setPath:"), outerPath.Send(glassSel("CGPath")))
}

func (t *macTabLens) Close() {
	t.closed = true
	delete(macTabLensNative.hosts, t.host)
	if t.host != 0 {
		t.host.Send(glassSel("release"))
		t.host = 0
	}
}
