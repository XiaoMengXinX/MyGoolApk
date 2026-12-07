//go:build ios

package app

import (
	"math"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/apple"
	"github.com/nsgo-dev/nsgo/core"
)

type iosFollowGlyph struct {
	wrap     objc.ID // transparent padded UIView carrying blur & vertical roll
	view     objc.ID // UILabel or UIImageView inside wrap
	isIcon   bool
	baseRect appleRect
}

type iosFollowLabel struct {
	container objc.ID // UIView
	glyphs    []iosFollowGlyph
	width     float64
	height    float64
}

type iosFollowGlass struct {
	cx             *core.NativeContext
	host           objc.ID // MGFollowGlassHost (UIView)
	capsule        objc.ID // UIView carrying press scale transform
	glass          objc.ID // UIVisualEffectView with interactive UIGlassEffect
	paintLayer     objc.ID // CALayer inset inside glass
	shineLayer     objc.ID // CALayer with plusL compositing
	shineMaskLayer objc.ID // CALayer rounded pill mask
	bandLayers     [2]objc.ID
	labelContainer objc.ID // UIView clipped to capsule
	button         objc.ID // transparent UIButton taking touches
	haptic         objc.ID // UIImpactFeedbackGenerator (soft)
	link           objc.ID // CADisplayLink

	incoming *iosFollowLabel
	outgoing *iosFollowLabel

	spec        followGlassSpec
	hasSpec     bool
	clearStyle  bool
	motion      followMotion
	hapticTimer *time.Timer
	closed      bool
}

var followGlassNative struct {
	once  sync.Once
	host  objc.Class
	hosts map[objc.ID]*iosFollowGlass
}

func initFollowGlassNative() {
	n := &followGlassNative
	n.hosts = make(map[objc.ID]*iosFollowGlass)
	cls, err := objc.RegisterClass("MGFollowGlassHost", objc.GetClass("UIView"), nil, nil, []objc.MethodDef{
		{
			Cmd: glassSel("layoutSubviews"),
			Fn: func(self objc.ID, cmd objc.SEL) {
				objc.SendSuper[objc.ID](self, cmd)
				if g := n.hosts[self]; g != nil {
					g.layout(appleNow())
				}
			},
		},
		{
			Cmd: glassSel("mgFollowTick:"),
			Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if g := n.hosts[self]; g != nil {
					g.tick()
				}
			},
		},
	})
	if err != nil {
		panic(err)
	}
	n.host = cls
}

func iosUIColor(c core.Color) objc.ID {
	r, g, b, a := c.Components()
	return objc.ID(objc.GetClass("UIColor")).Send(glassSel("colorWithRed:green:blue:alpha:"), r, g, b, a)
}

func iosWhiteColor(alpha float64) objc.ID {
	return objc.ID(objc.GetClass("UIColor")).Send(glassSel("colorWithWhite:alpha:"), 1.0, alpha)
}

func newFollowGlass(cx *core.NativeContext) core.NativeComponent {
	followGlassNative.once.Do(initFollowGlassNative)
	host := objc.ID(followGlassNative.host).Send(glassSel("new"))
	host.Send(glassSel("setClipsToBounds:"), false)

	capsule := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	capsule.Send(glassSel("setClipsToBounds:"), false)
	host.Send(glassSel("addSubview:"), capsule)
	capsule.Send(glassSel("release"))

	effect := objc.ID(objc.GetClass("UIGlassEffect")).Send(glassSel("effectWithStyle:"), glassVariant(false))
	effect.Send(glassSel("setInteractive:"), true)
	glass := objc.ID(objc.GetClass("UIVisualEffectView")).Send(glassSel("alloc")).Send(glassSel("initWithEffect:"), effect)
	glass.Send(glassSel("setClipsToBounds:"), true)
	glass.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))
	capsule.Send(glassSel("addSubview:"), glass)
	glass.Send(glassSel("release"))

	content := glass.Send(glassSel("contentView"))
	contentLayer := content.Send(glassSel("layer"))

	paintLayer := objc.ID(objc.GetClass("CALayer")).Send(glassSel("new"))
	paintLayer.Send(glassSel("setCornerCurve:"), lensString("continuous"))
	contentLayer.Send(glassSel("addSublayer:"), paintLayer)
	paintLayer.Send(glassSel("release"))

	shineLayer := objc.ID(objc.GetClass("CALayer")).Send(glassSel("new"))
	shineLayer.Send(glassSel("setCompositingFilter:"), lensString("plusL"))
	shineMask := objc.ID(objc.GetClass("CALayer")).Send(glassSel("new"))
	shineMask.Send(glassSel("setBackgroundColor:"), iosWhiteColor(1).Send(glassSel("CGColor")))
	shineMask.Send(glassSel("setCornerCurve:"), lensString("continuous"))
	shineLayer.Send(glassSel("setMask:"), shineMask)
	shineMask.Send(glassSel("release"))

	var bands [2]objc.ID
	for i := range bands {
		band := objc.ID(objc.GetClass("CAGradientLayer")).Send(glassSel("new"))
		band.Send(glassSel("setStartPoint:"), applePoint{x: 0, y: 0.5})
		band.Send(glassSel("setEndPoint:"), applePoint{x: 1, y: 0.5})
		shineLayer.Send(glassSel("addSublayer:"), band)
		band.Send(glassSel("release"))
		bands[i] = band
	}
	contentLayer.Send(glassSel("addSublayer:"), shineLayer)
	shineLayer.Send(glassSel("release"))

	labelContainer := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	labelContainer.Send(glassSel("setUserInteractionEnabled:"), false)
	labelContainer.Send(glassSel("setClipsToBounds:"), true)
	labelContainer.Send(glassSel("setAccessibilityElementsHidden:"), true)
	content.Send(glassSel("addSubview:"), labelContainer)
	labelContainer.Send(glassSel("release"))

	button := objc.ID(objc.GetClass("UIButton")).Send(glassSel("buttonWithType:"), int64(0))
	button.Send(glassSel("setBackgroundColor:"), objc.ID(objc.GetClass("UIColor")).Send(glassSel("clearColor")))
	content.Send(glassSel("addSubview:"), button)

	// UIImpactFeedbackStyleSoft = 4
	haptic := objc.ID(objc.GetClass("UIImpactFeedbackGenerator")).Send(glassSel("alloc")).Send(glassSel("initWithStyle:"), int64(4))

	g := &iosFollowGlass{
		cx:             cx,
		host:           host,
		capsule:        capsule,
		glass:          glass,
		paintLayer:     paintLayer,
		shineLayer:     shineLayer,
		shineMaskLayer: shineMask,
		bandLayers:     bands,
		labelContainer: labelContainer,
		button:         button,
		haptic:         haptic,
	}
	followGlassNative.hosts[host] = g

	addEvent := func(events uint64, fn func()) {
		block := apple.NewBlock(func(_ objc.Block, _ objc.ID) { fn() })
		action := objc.ID(objc.GetClass("UIAction")).Send(glassSel("actionWithHandler:"), block)
		block.Release()
		button.Send(glassSel("addAction:forControlEvents:"), action, events)
	}
	const (
		evTouchDown      = uint64(1 << 0)
		evTouchDragEnter = uint64(1 << 4)
		evTouchDragExit  = uint64(1 << 5)
		evTouchUpInside  = uint64(1 << 6)
		evTouchUpOutside = uint64(1 << 7)
		evTouchCancel    = uint64(1 << 8)
	)
	addEvent(evTouchDown|evTouchDragEnter, func() {
		if g.spec.enabled {
			g.setPressed(true)
		}
	})
	addEvent(evTouchDragExit|evTouchUpOutside|evTouchCancel, func() {
		g.setPressed(false)
	})
	addEvent(evTouchUpInside, func() {
		g.setPressed(false)
		if g.cx != nil && g.spec.enabled {
			g.cx.Emit("press", nil)
		}
	})
	return g
}

func (g *iosFollowGlass) View() any           { return uintptr(g.host) }
func (g *iosFollowGlass) Command(string, any) {}

func (g *iosFollowGlass) SetProp(name string, value any) {
	if name != "spec" || g.closed {
		return
	}
	spec := value.(followGlassSpec)
	now := appleNow()
	prev := g.spec
	had := g.hasSpec
	g.spec = spec
	g.hasSpec = true

	if !had || g.clearStyle != spec.clear {
		g.clearStyle = spec.clear
		effect := objc.ID(objc.GetClass("UIGlassEffect")).Send(glassSel("effectWithStyle:"), glassVariant(spec.clear))
		effect.Send(glassSel("setInteractive:"), true)
		g.glass.Send(glassSel("setEffect:"), effect)
	}

	g.button.Send(glassSel("setEnabled:"), spec.enabled)
	g.button.Send(glassSel("setAccessibilityLabel:"), lensString(spec.accessLabel))
	alpha := 1.0
	if !spec.enabled {
		alpha = 0.45
	}
	g.capsule.Send(glassSel("setAlpha:"), alpha)

	labelChanged := !had || prev.title != spec.title || prev.icon != spec.icon || math.Abs(prev.fontSize-spec.fontSize) >= 0.2
	stateChanged := had && prev.followed != spec.followed

	if !had {
		g.replaceIncoming(g.makeLabel(spec))
	} else if stateChanged {
		if spec.reduceMotion {
			g.clearOutgoing()
			g.replaceIncoming(g.makeLabel(spec))
		} else {
			g.clearOutgoing()
			g.outgoing = g.incoming
			g.incoming = g.makeLabel(spec)
			g.labelContainer.Send(glassSel("addSubview:"), g.incoming.container)
			g.scheduleSettleHaptic()
		}
	} else if labelChanged {
		g.replaceIncoming(g.makeLabel(spec))
	}

	targetW := g.targetWidth(spec)
	g.motion.updateState(spec.followed, targetW, now, spec.reduceMotion)
	g.layout(now)
	g.updateLink(now)
}

func (g *iosFollowGlass) targetWidth(spec followGlassSpec) float64 {
	labelW := 0.0
	if g.incoming != nil {
		labelW = g.incoming.width
	}
	return max(spec.height+24, math.Ceil(labelW+2*spec.hPad))
}

func (g *iosFollowGlass) makeLabel(spec followGlassSpec) *iosFollowLabel {
	const blurPad = 8.0
	clearColor := objc.ID(objc.GetClass("UIColor")).Send(glassSel("clearColor"))
	container := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	container.Send(glassSel("setUserInteractionEnabled:"), false)
	container.Send(glassSel("setClipsToBounds:"), false)
	container.Send(glassSel("setBackgroundColor:"), clearColor)
	container.Send(glassSel("setOpaque:"), false)

	wrapGlyph := func(child objc.ID, x, y, w, h float64, isIcon bool) iosFollowGlyph {
		wrap := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
		wrap.Send(glassSel("setUserInteractionEnabled:"), false)
		wrap.Send(glassSel("setBackgroundColor:"), clearColor)
		wrap.Send(glassSel("setOpaque:"), false)
		wrap.Send(glassSel("setClipsToBounds:"), false)
		rect := appleRect{x: x - blurPad, y: y - blurPad, width: w + 2*blurPad, height: h + 2*blurPad}
		wrap.Send(glassSel("setFrame:"), rect)
		child.Send(glassSel("setFrame:"), appleRect{x: blurPad, y: blurPad, width: w, height: h})
		wrap.Send(glassSel("addSubview:"), child)
		child.Send(glassSel("release"))
		container.Send(glassSel("addSubview:"), wrap)
		wrap.Send(glassSel("release"))
		return iosFollowGlyph{wrap: wrap, view: child, isIcon: isIcon, baseRect: rect}
	}

	font := objc.ID(objc.GetClass("UIFont")).Send(glassSel("systemFontOfSize:weight:"), spec.fontSize, float64(0.23)) // semibold
	var glyphs []iosFollowGlyph
	x := 0.0
	maxH := spec.fontSize * 1.3

	if spec.icon != "" {
		cfg := objc.ID(objc.GetClass("UIImageSymbolConfiguration")).Send(glassSel("configurationWithPointSize:weight:"), spec.fontSize*0.86, int64(6))
		img := objc.ID(objc.GetClass("UIImage")).Send(glassSel("systemImageNamed:withConfiguration:"), lensString(spec.icon), cfg)
		if img != 0 {
			iv := objc.ID(objc.GetClass("UIImageView")).Send(glassSel("new"))
			iv.Send(glassSel("setImage:"), img)
			iv.Send(glassSel("setContentMode:"), int64(4)) // center
			iv.Send(glassSel("setBackgroundColor:"), clearColor)
			iv.Send(glassSel("setOpaque:"), false)
			sz := objc.Send[appleSize](img, glassSel("size"))
			w := max(sz.width, spec.fontSize*0.85)
			h := max(sz.height, spec.fontSize*0.85)
			if h > maxH {
				maxH = h
			}
			glyphs = append(glyphs, wrapGlyph(iv, x, (maxH-h)/2, w, h, true))
			x += w + 4
		}
	}

	for _, r := range spec.title {
		lbl := objc.ID(objc.GetClass("UILabel")).Send(glassSel("new"))
		lbl.Send(glassSel("setFont:"), font)
		lbl.Send(glassSel("setText:"), lensString(string(r)))
		lbl.Send(glassSel("setTextAlignment:"), int64(1))
		lbl.Send(glassSel("setBackgroundColor:"), clearColor)
		lbl.Send(glassSel("setOpaque:"), false)
		sz := objc.Send[appleSize](lbl, glassSel("intrinsicContentSize"))
		if sz.height > maxH {
			maxH = sz.height
		}
		glyphs = append(glyphs, wrapGlyph(lbl, x, (maxH-sz.height)/2, sz.width, sz.height, false))
		x += sz.width
	}

	for i := range glyphs {
		contentH := glyphs[i].baseRect.height - 2*blurPad
		glyphs[i].baseRect.y = (maxH-contentH)/2 - blurPad
		glyphs[i].wrap.Send(glassSel("setFrame:"), glyphs[i].baseRect)
	}

	return &iosFollowLabel{
		container: container,
		glyphs:    glyphs,
		width:     x,
		height:    maxH,
	}
}

func (g *iosFollowGlass) replaceIncoming(lbl *iosFollowLabel) {
	if g.incoming != nil {
		g.incoming.container.Send(glassSel("removeFromSuperview"))
		g.incoming.container.Send(glassSel("release"))
	}
	g.incoming = lbl
	if lbl != nil {
		g.labelContainer.Send(glassSel("addSubview:"), lbl.container)
	}
}

func (g *iosFollowGlass) clearOutgoing() {
	if g.outgoing != nil {
		g.outgoing.container.Send(glassSel("removeFromSuperview"))
		g.outgoing.container.Send(glassSel("release"))
		g.outgoing = nil
	}
}

func (g *iosFollowGlass) scheduleSettleHaptic() {
	if g.hapticTimer != nil {
		g.hapticTimer.Stop()
	}
	g.hapticTimer = time.AfterFunc(time.Duration(followHapticDelay*float64(time.Second)), func() {
		apple.OnMain(func() {
			if !g.closed && g.haptic != 0 {
				g.haptic.Send(glassSel("impactOccurredWithIntensity:"), float64(followHapticIntensity))
			}
		})
	})
}

func (g *iosFollowGlass) setPressed(pressed bool) {
	now := appleNow()
	g.motion.setPressed(pressed, now, g.spec.reduceMotion)
	g.layout(now)
	g.updateLink(now)
}

func (g *iosFollowGlass) updateLink(now float64) {
	if g.closed {
		return
	}
	if g.motion.isMoving(now) {
		if g.link == 0 {
			link := objc.ID(objc.GetClass("CADisplayLink")).Send(glassSel("displayLinkWithTarget:selector:"), g.host, glassSel("mgFollowTick:"))
			if link != 0 {
				rate := float32(60)
				if screen := objc.ID(objc.GetClass("UIScreen")).Send(glassSel("mainScreen")); screen != 0 {
					if fps := objc.Send[int](screen, glassSel("maximumFramesPerSecond")); fps > 60 {
						rate = float32(fps)
					}
				}
				link.Send(glassSel("setPreferredFrameRateRange:"), appleFrameRateRange{minimum: 30, maximum: rate, preferred: rate})
				link.Send(glassSel("addToRunLoop:forMode:"), objc.ID(objc.GetClass("NSRunLoop")).Send(glassSel("mainRunLoop")), appleCommonModes())
				g.link = link.Send(glassSel("retain"))
			}
		}
		if g.link != 0 {
			g.link.Send(glassSel("setPaused:"), false)
		}
	} else if g.link != 0 {
		g.link.Send(glassSel("setPaused:"), true)
	}
}

func (g *iosFollowGlass) tick() {
	now := appleNow()
	g.layout(now)
	g.updateLink(now)
}

func (g *iosFollowGlass) layout(now float64) {
	if !g.hasSpec || g.closed {
		return
	}
	bounds := objc.Send[appleRect](g.host, glassSel("bounds"))
	h := g.spec.height
	if bounds.height > 0 {
		h = bounds.height
	}
	w := g.motion.width(now)
	if w <= 0 {
		w = g.targetWidth(g.spec)
	}
	if bounds.width > 0 && w > bounds.width {
		w = bounds.width
	}
	// Right-align the capsule inside the host slot so width morphs expand smoothly
	// leftward without disturbing sibling headers.
	x := max(0, bounds.width-w)
	y := (bounds.height - h) / 2
	if bounds.height <= 0 {
		y = 0
	}

	appleCATransactionBegin()
	defer appleCATransactionCommit()

	g.capsule.Send(glassSel("setBounds:"), appleRect{width: w, height: h})
	g.capsule.Send(glassSel("setCenter:"), applePoint{x: x + w/2, y: y + h/2})
	scale := g.motion.scale(now)
	g.capsule.Send(glassSel("setTransform:"), appleAffineTransform{a: scale, d: scale})

	full := appleRect{width: w, height: h}
	g.glass.Send(glassSel("setFrame:"), full)
	g.glass.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), h/2)
	g.button.Send(glassSel("setFrame:"), full)
	g.labelContainer.Send(glassSel("setFrame:"), full)
	g.labelContainer.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), h/2)

	dye := g.motion.dye(now)
	inset := followPaintInset
	innerW := max(0, w-2*inset)
	innerH := max(0, h-2*inset)
	inner := appleRect{x: inset, y: inset, width: innerW, height: innerH}

	g.paintLayer.Send(glassSel("setFrame:"), inner)
	g.paintLayer.Send(glassSel("setCornerRadius:"), innerH/2)
	g.paintLayer.Send(glassSel("setBackgroundColor:"), iosUIColor(g.spec.accent).Send(glassSel("CGColor")))
	g.paintLayer.Send(glassSel("setOpacity:"), float32(dye.fill))

	g.shineLayer.Send(glassSel("setFrame:"), inner)
	g.shineMaskLayer.Send(glassSel("setFrame:"), appleRect{width: innerW, height: innerH})
	g.shineMaskLayer.Send(glassSel("setCornerRadius:"), innerH/2)
	g.shineLayer.Send(glassSel("setOpacity:"), float32(dye.shineAlpha))
	g.shineLayer.Send(glassSel("setHidden:"), dye.shineAlpha < 0.001)
	if dye.shineAlpha >= 0.001 {
		center := applePoint{x: dye.shine * innerW, y: innerH / 2}
		rot := appleTransform3DRotateZ(-followShineAngleRad)
		for i, spec := range followShineBands {
			band := g.bandLayers[i]
			clearW := iosWhiteColor(0).Send(glassSel("CGColor"))
			peakW := iosWhiteColor(spec.peak).Send(glassSel("CGColor"))
			band.Send(glassSel("setColors:"), appleNSArray(clearW, peakW, clearW))
			band.Send(glassSel("setBounds:"), appleRect{width: 2 * spec.halfWidth * innerW, height: innerW + innerH})
			band.Send(glassSel("setPosition:"), center)
			band.Send(glassSel("setTransform:"), rot)
		}
	}

	ink := iosUIColor(followBlendColor(g.spec.glassInk, g.spec.onAccent, dye.fill))
	rollP, rolling := g.motion.rollProgress(now)
	if !rolling && g.outgoing != nil {
		g.clearOutgoing()
	}
	if g.incoming != nil {
		g.applyLabel(g.incoming, w, h, ink, rollP, rolling, true)
	}
	if g.outgoing != nil {
		g.applyLabel(g.outgoing, w, h, ink, rollP, rolling, false)
	}
}

func (g *iosFollowGlass) applyLabel(lbl *iosFollowLabel, capW, capH float64, ink objc.ID, rollP float64, rolling, isIncoming bool) {
	ox := (capW - lbl.width) / 2
	oy := (capH - lbl.height) / 2
	lbl.container.Send(glassSel("setFrame:"), appleRect{x: ox, y: oy, width: lbl.width, height: lbl.height})
	count := len(lbl.glyphs)
	for i, gl := range lbl.glyphs {
		if gl.isIcon {
			gl.view.Send(glassSel("setTintColor:"), ink)
		} else {
			gl.view.Send(glassSel("setTextColor:"), ink)
		}
		var state followGlyphRoll
		if !rolling {
			if isIncoming {
				state = followGlyphRoll{alpha: 1}
			} else {
				state = followGlyphRoll{alpha: 0}
			}
		} else {
			local := followRollLocal(rollP, i, count)
			if isIncoming {
				state = followRollIncoming(local)
			} else {
				state = followRollOutgoing(local)
			}
		}
		r := gl.baseRect
		r.y += state.dy
		gl.wrap.Send(glassSel("setFrame:"), r)
		gl.wrap.Send(glassSel("setAlpha:"), state.alpha)
		appleSetLayerBlur(gl.wrap.Send(glassSel("layer")), state.blur)
	}
}

func (g *iosFollowGlass) Close() {
	g.closed = true
	g.cx = nil
	if g.hapticTimer != nil {
		g.hapticTimer.Stop()
		g.hapticTimer = nil
	}
	if g.link != 0 {
		g.link.Send(glassSel("invalidate"))
		g.link.Send(glassSel("release"))
		g.link = 0
	}
	g.clearOutgoing()
	g.replaceIncoming(nil)
	if g.haptic != 0 {
		g.haptic.Send(glassSel("release"))
		g.haptic = 0
	}
	delete(followGlassNative.hosts, g.host)
	if g.host != 0 {
		g.host.Send(glassSel("release"))
		g.host = 0
	}
}
