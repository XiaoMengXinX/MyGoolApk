package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

var (
	glassUI        bool
	iosGlassUI     bool
	nativeSwitchUI bool
	// frostedUI is Android's frosted glass, and floatingUI its floating
	// bottom bars, set with the tree as glassUI is.
	frostedUI, floatingUI bool
)

// floatingSurface is a bottom bar floating over the content in the palette's
// surface-container: frosted when frostedUI, with the shadow that lifts it.
func floatingSurface(cx *core.Scope) core.Style {
	var st core.Style
	if frostedUI {
		st = frostedSurface(cx, "surface-container")
	} else {
		palette := cx.Palette()
		st.Background, _ = palette.Color("surface-container")
	}
	st.Shadows = []core.BoxShadow{{Offset: core.Point{Y: 3}, Blur: 12, Color: core.RGBA(0, 0.18)}}
	return st
}

// fieldFill fills v, a field or pill seated in a bar, with the palette's
// role. In a frosted bar the fill lets the blur through, more as the frost's
// transparency rises, and keeps a trace of its shape at the most.
func fieldFill(cx *core.Scope, v core.View, role string, frosted bool) core.View {
	if !frosted {
		v.Class = "bg-" + role
		return v
	}
	v.Class = ""
	prev := v.StyleFunc
	v.StyleFunc = func() core.Style {
		var st core.Style
		if prev != nil {
			st = prev()
		}
		palette := cx.Palette()
		color, _ := palette.Color(role)
		st.Background = color.Faded(max(0.15, 0.6*(1-frostTransparency(cx))/(1-frostDefaultTransparency)))
		return st
	}
	return v
}

// barClass is the background of a bar over scrolling content: clear over
// Android's frost, which lies behind it.
func barClass() string {
	if frostedUI {
		return ""
	}
	return "bg-background"
}

var liquidGlassKey = core.NewKey[*core.Signal[bool]]("liquid-glass", nil)

func glassEnabled(cx *core.Scope) bool {
	setting := liquidGlassKey.Use(cx)
	return setting == nil || setting.GetUntracked()
}

func supportsGlass(cx *core.Scope) bool {
	return supportsIOSGlass(cx) || supportsMacGlass(cx)
}

func isGlassUI(cx *core.Scope) bool {
	return supportsGlass(cx) && glassEnabled(cx)
}

func isIOSGlass(cx *core.Scope) bool {
	return supportsIOSGlass(cx) && glassEnabled(cx)
}

func supportsIOSGlass(cx *core.Scope) bool {
	env := cx.Env()
	return env.OS() == core.OSIOS && env.Idiom() != core.IdiomWatch && env.OSVersion().AtLeast(26, 0)
}

func isMacGlass(cx *core.Scope) bool {
	return supportsMacGlass(cx) && glassEnabled(cx)
}

func supportsMacGlass(cx *core.Scope) bool {
	env := cx.Env()
	return env.OS() == core.OSMacOS && env.OSVersion().AtLeast(26, 0)
}

func (a *App) glass() bool { return isGlassUI(a.cx) }

// macResizingKey reports whether a macOS window is actively being live-resized.
// Moving or resizing an NSGlassEffectView on macOS 27 reallocates its refraction
// surface on every drag frame; glass controls temporarily switch to a matching
// translucent surface while dragging, restoring Liquid Glass 150ms after settle.
var macResizingKey = core.NewKey[func() bool]("mac-resizing", nil)

func isMacResizing(cx *core.Scope) bool {
	if cx == nil {
		return false
	}
	if fn := macResizingKey.Use(cx); fn != nil {
		return fn()
	}
	return false
}

// provideMacResizing tracks active macOS window resizes on cx and provides
// macResizingKey to descendant scopes.
func provideMacResizing(cx *core.Scope) {
	if !supportsMacGlass(cx) {
		return
	}
	env := cx.Env()
	resizing := core.NewSignal(cx, false)
	macResizingScope = cx
	cx.Cleanup(func() {
		if macResizingScope == cx {
			macResizingScope = nil
		}
	})
	prev := env.Window()
	var stop func() bool
	cx.Effect(func() {
		w := env.Window()
		if w == prev {
			return
		}
		prev = w
		if !resizing.GetUntracked() {
			resizing.Set(true)
		}
		if stop != nil {
			stop()
		}
		stop = cx.AfterFunc(150*time.Millisecond, func() {
			resizing.Set(false)
		})
	})
	macResizingKey.Provide(cx, resizing.Get)
}

func glassSurfaceStyle(cx *core.Scope, radius core.Points, interactive bool) core.Style {
	if !isMacResizing(cx) {
		return glassRegular(radius, interactive)
	}
	palette := cx.Palette()
	surface, _ := palette.Color("surface-container-low")
	outline, _ := palette.Color("outline-variant")
	return core.Style{
		CornerRadius: radius, BorderCurve: cornerCurve,
		Background: surface.Faded(0.92), BorderWidth: 0.5, BorderColor: outline.Faded(0.35),
	}
}

// frostedBars reports whether Android's frosted glass setting is on where
// Android draws a backdrop blur, from Android 12. The tree is rebuilt when
// the setting changes.
func (a *App) frostedBars() bool {
	env := a.cx.Env()
	return env.OS() == core.OSAndroid && env.OSVersion().AtLeast(31, 0) && a.frostedGlass.GetUntracked()
}

// The frosted bars' transparency, which the appearance settings set between the bounds in steps:
// how much of the blur behind shows through their tint.
const (
	frostDefaultTransparency float32 = 0.3
	frostMinTransparency             = 0.1
	frostMaxTransparency             = 1.0
	frostTransparencyStep            = 0.05
)

// frostTransparencyKey gives the chosen transparency, 0 for the default.
var frostTransparencyKey = core.NewKey[func() float32]("frost-transparency", nil)

// frostedSurface is a bar in the palette's role, translucent over a blur of
// what scrolls behind it. Read in a StyleFunc, it follows the transparency
// as it is being chosen.
func frostedSurface(cx *core.Scope, role string) core.Style {
	palette := cx.Palette()
	color, _ := palette.Color(role)
	return core.Style{Background: color.Faded(1 - frostTransparency(cx)), BackdropFilters: []core.Filter{core.Blur(24), core.Saturate(1.4)}}
}

func frostTransparency(cx *core.Scope) float32 {
	if fn := frostTransparencyKey.Use(cx); fn != nil {
		if t := fn(); t > 0 {
			return t
		}
	}
	return frostDefaultTransparency
}

// floatingTabInsetKey provides the height of iOS's floating Liquid Glass tab bar
// so scrollable root sections extend behind the bar while keeping their last row
// reachable above it.
var floatingTabInsetKey = core.NewKey[func() core.Points]("floating-tab-inset", nil)

// floatingTopInsetKey provides the height of a floating top header, Liquid
// Glass or Android's frost, so scrollable lists extend behind it and place
// pull-to-refresh below it.
var floatingTopInsetKey = core.NewKey[func() core.Points]("floating-top-inset", nil)

// Headed lists draw the shared backdrop between their scrolling rows and chrome.
var navBackdropHostedKey = core.NewKey[*core.Signal[bool]]("nav-backdrop-hosted", nil)

func floatingTabInset(cx *core.Scope) core.Points {
	if fn := floatingTabInsetKey.Use(cx); fn != nil {
		return fn()
	}
	return 0
}

func floatingTopInset(cx *core.Scope) core.Points {
	if fn := floatingTopInsetKey.Use(cx); fn != nil {
		return fn()
	}
	return 0
}

// glassRegular returns the style of an Apple Liquid Glass surface (UIGlassEffect
// regular style on iOS 26+, falling back to system material blur on older iOS).
// Outer background stays transparent so UIGlassEffect refracts live content behind it.
func glassRegular(radius core.Points, interactive bool) core.Style {
	return core.Style{
		CornerRadius:     radius,
		BorderCurve:      cornerCurve,
		GlassEffect:      core.GlassRegular,
		GlassInteractive: interactive,
		BackdropFilters:  []core.Filter{core.Blur(20)},
	}
}

// glassClear returns the clear Liquid Glass style intended for floating controls
// and badges over rich media such as photos in the image viewer.
func glassClear(radius core.Points, interactive bool) core.Style {
	return core.Style{
		CornerRadius:     radius,
		BorderCurve:      cornerCurve,
		GlassEffect:      core.GlassClear,
		GlassInteractive: interactive,
		BackdropFilters:  []core.Filter{core.Blur(16)},
	}
}

// glassTopBarHeight is the compact floating chrome height on iOS Liquid Glass.
const (
	glassTopBarHeight core.Points = 52
	glassBarGutter    core.Points = 12
	glassTabTop       core.Points = 6
)

// glassCircleButton is a circular interactive Liquid Glass button (40x40pt).
func glassCircleButton(glyph *symbol, name, class string, fn func()) core.View {
	return glassCircleAction(glyph, name, class, fn, nil)
}

var glassCircleStyle = core.Style{
	Width: core.Pt(40), Height: core.Pt(40),
	CornerRadius: 20, BorderCurve: core.BorderCurveContinuous,
	AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
	FlexShrink: core.NoShrink, Overflow: core.Visible,
}

func glassCircleAction(glyph *symbol, name, class string, fn func(), disabled func() bool) core.View {
	if symbol := glassActionSymbol(glyph); iosGlassUI && symbol != "" {
		return nativeGlassControl(name, glassCircleStyle, func(cx *core.Scope) nativeMenuButtonSpec {
			return nativeMenuButtonSpec{Icon: symbol, Ink: nativeGlassInk(cx, class)}
		}, func() bool { return disabled == nil || !disabled() }, fn)
	}
	v := glassCircleButtonFace(name, fn, icon(glyph, 22, class))
	v.Disabled = disabled
	return v
}

func glassCircleButtonFace(name string, fn func(), face core.Node) core.View {
	v := tap(name, fn, glassCircleStyle, "", face)
	v.StyleFunc = func() core.Style { return glassSurfaceStyle(macResizingScope, 20, true) }
	return v
}

// The root scope gives helpers that return a plain View access to resize state.
var macResizingScope *core.Scope

func glassTopBackdrop(cx *core.Scope) core.View {
	if !isGlassUI(cx) {
		// Android's frosted bars float in the same places.
		return core.View{PointerEvents: core.PointerEventsNone, Style: fillAbs,
			StyleFunc: func() core.Style { return frostedSurface(cx, "background") }}
	}
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style:         fillAbs,
		StyleFunc: func() core.Style {
			palette := cx.Palette()
			bg, _ := palette.Color("background")
			if isMacResizing(cx) {
				return core.Style{Background: bg.Faded(0.88)}
			}
			// A plain blur on iOS selects a tinted system material. Sampling
			// the content with an even translucent background keeps a blank page
			// pure while giving scrolled images a clean, uniform frosted bar.
			return core.Style{
				Background:      bg.Faded(0.52),
				BackdropFilters: []core.Filter{core.Blur(18), core.Saturate(0.94)},
			}
		},
	}
}

// glassBottomScrim returns a subtle bottom gradient behind floating bottom bars.
func glassBottomScrim(cx *core.Scope) core.Style {
	p := cx.Palette()
	bg, _ := p.Color("background")
	return core.Style{
		Gradients: []core.Gradient{{
			Kind:  core.GradientLinear,
			Angle: 0,
			Stops: []core.ColorStop{
				{Color: bg.Faded(0.45), At: core.Pct(0)},
				{Color: bg.Faded(0), At: core.Pct(100)},
			},
		}},
	}
}

// glassSegmentedControl renders a compact Apple iOS 26/27 segmented control:
// one outer Liquid Glass capsule with a spring-animated concentric tinted
// selection pill inside (avoiding glass-on-glass).
func glassSegmentedControl(cx *core.Scope, role core.Role, labels []string, selected func() int, onSelect func(int)) core.Node {
	n := len(labels)
	xs := make([]core.Points, n)
	ws := make([]core.Points, n)
	laid := core.NewSignal(cx, 0)
	pillX := core.NewAnimatedValue(cx, 0)
	pillW := core.NewSignal(cx, core.Points(0))
	lastIdx := -1
	cx.Effect(func() {
		laid.Get()
		idx := selected()
		if idx < 0 || idx >= n || ws[idx] <= 0 {
			return
		}
		pillW.Set(ws[idx])
		target := float64(xs[idx])
		changed := lastIdx >= 0 && lastIdx != idx
		lastIdx = idx
		if !changed || cx.Env().ReduceMotion() {
			pillX.Set(target)
			return
		}
		cx.StartAnimation(core.Spring(pillX, target, core.SpringConfig{
			Stiffness: 460, Damping: 34, Mass: 1,
		}), nil)
	})
	pill := core.View{
		PointerEvents: core.PointerEventsNone,
		Class:         "bg-primary/16",
		Style: core.Style{
			Position:     core.Absolute,
			Top:          core.Pt(3),
			Left:         core.Pt(0),
			Height:       core.Pt(30),
			CornerRadius: 15,
			BorderCurve:  cornerCurve,
			Animated:     &core.AnimatedStyle{TranslateX: pillX},
		},
		StyleFunc: func() core.Style {
			w := pillW.Get()
			if w <= 0 {
				return core.Style{Display: core.DisplayNone}
			}
			return core.Style{Width: core.Pt(w)}
		},
	}
	items := make([]core.Node, n)
	for i, text := range labels {
		i, text := i, text
		isSelected := func() bool { return selected() == i }
		v := core.View{
			Role: role, Label: text, Selected: isSelected,
			OnPress: func(core.PressEvent) { onSelect(i) },
			OnLayout: func(b core.Bounds) {
				if b.Size.Width > 0 && (absPoints(xs[i]-b.Origin.X) >= 0.5 || absPoints(ws[i]-b.Size.Width) >= 0.5) {
					xs[i], ws[i] = b.Origin.X, b.Size.Width
					laid.Set(laid.GetUntracked() + 1)
				}
			},
			Style: core.Style{
				Height: core.Pt(30), MinWidth: core.Pt(50), Padding: core.Symmetric(0, 12),
				CornerRadius: 15, BorderCurve: cornerCurve, Overflow: core.Hidden,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink,
			},
			Children: []core.Node{
				core.Text{Content: text, MaxLines: 1, Style: textStyle(textSecondary, 500), ClassFunc: func() string {
					if isSelected() {
						return "text-primary"
					}
					return "text-on-surface"
				}},
			},
		}
		if role == core.RoleRadio {
			v.Checked = isSelected
		}
		items[i] = pressable(v)
	}
	return core.View{
		Style: glassRegular(18, false).Merge(core.Style{
			Direction: core.Row, Height: core.Pt(36), Padding: core.Symmetric(0, 3),
			AlignItems: core.AlignCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden,
		}),
		Children: append([]core.Node{pill}, items...),
	}
}

// glassTopSpacer reserves room at the top of a scroll view or list for a
// floating header provided via floatingTopInsetKey.
func glassTopSpacer(cx *core.Scope) core.Node {
	if floatingTopInsetKey.Use(cx) == nil {
		return core.Group{}
	}
	return core.View{
		PointerEvents: core.PointerEventsNone,
		Style:         core.Style{FlexShrink: core.NoShrink},
		StyleFunc:     func() core.Style { return core.Style{Height: core.Pt(floatingTopInset(cx))} },
	}
}

// glassFloatingHeader wraps content and a floating top chrome view so content
// scrolls directly underneath the Liquid Glass header.
func glassFloatingHeader(cx *core.Scope, header core.Node, content func(cx *core.Scope) core.Node) core.Node {
	return glassHeader(cx, glassTopBackdrop(cx), header, content)
}

func glassFloatingNavHeader(cx *core.Scope, header core.Node, content func(cx *core.Scope) core.Node) core.Node {
	hosted := core.NewSignal(cx, false)
	backdrop := core.Show{When: func() bool { return !hosted.Get() }, Then: func(cx *core.Scope) core.Node {
		return glassTopBackdrop(cx)
	}}
	return glassHeader(cx, backdrop, header, func(cx *core.Scope) core.Node {
		navBackdropHostedKey.Provide(cx, hosted)
		return content(cx)
	})
}

func glassBackdropThroughTitle(cx *core.Scope) core.View {
	backdrop := glassTopBackdrop(cx)
	material := backdrop.StyleFunc
	backdrop.StyleFunc = func() core.Style {
		style := material()
		style.Top = core.Pt(-floatingTopInset(cx))
		return style
	}
	return backdrop
}

func glassHeader(cx *core.Scope, backdrop, header core.Node, content func(cx *core.Scope) core.Node) core.Node {
	topH := core.NewSignal(cx, core.Points(0))
	parentInset := floatingTopInsetKey.Use(cx)
	inset := func() core.Points {
		if parentInset != nil {
			return parentInset()
		}
		return 0
	}
	overlay := core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style:         core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), ZIndex: 1},
		StyleFunc:     func() core.Style { return core.Style{Top: core.Pt(inset())} },
		OnLayout: func(b core.Bounds) {
			if absPoints(b.Size.Height-topH.GetUntracked()) >= 0.5 {
				topH.Set(b.Size.Height)
			}
		},
		Children: []core.Node{backdrop, header},
	}
	body := core.Func(func(cx *core.Scope) core.Node {
		floatingTopInsetKey.Provide(cx, func() core.Points { return inset() + topH.Get() })
		return content(cx)
	})
	return core.View{
		Class:    "bg-background",
		Style:    fill,
		Children: []core.Node{body, overlay},
	}
}
