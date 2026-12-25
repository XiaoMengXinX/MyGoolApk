package app

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// The in-app text size runs over these scales, a stop each.
const (
	textScaleMin  = 0.85
	textScaleMax  = 1.45
	textScaleStep = 0.05
)

// textScaled builds view at the chosen text size. A chosen size replaces the
// system's, which the framework applies on top, so the zoom divides it out.
// Text styles are set as the tree is built: a new size builds it again, the
// pages on the stack included.
func (a *App) textScaled(cx *core.Scope, view func(*core.Scope) core.Node) core.Node {
	env := cx.Env()
	zoom := core.NewMemo(cx, func() float32 {
		if s := a.textScale.Get(); s > 0 {
			return s / env.FontScale()
		}
		return 1
	})
	return core.Dynamic(func(cx *core.Scope) core.Node {
		textZoom = zoom.Get()
		a.liquidGlass.Get()
		a.floatingNavBar.Get()
		a.autoHideNavBar.Get()
		a.frostedGlass.Get()
		cx.Untrack(func() {
			iosGlassUI = isIOSGlass(cx)
			macGlass := isMacGlass(cx)
			glassUI = iosGlassUI || macGlass
			frostedUI = a.frostedBars()
			floatingUI = env.OS() == core.OSAndroid && a.floatingNavBar.GetUntracked()
			nativeSwitchUI = iosGlassUI || (macGlass && env.Display().Scale > 0)
		})
		return view(cx)
	})
}

// fitted is a one-line name in a tile that does not grow with the text size:
// larger text shrinks back towards its normal size before it is cut.
func fitted(cx *core.Scope, name core.Text) core.Text {
	name.MaxLines = 1
	if scale := float32(effectiveTextScale(cx)); scale > 1 {
		name.AdjustsFontSizeToFit, name.MinimumFontScale = true, 1/scale
	}
	return name
}

// tileName is a name centered under a tile's picture, as wide as the tile.
func tileName(name, class string, size core.Points, weight core.FontWeight) core.Text {
	return core.Text{Content: name, MaxLines: 1, Class: class,
		Style: textStyle(size, weight).Merge(core.Style{Width: core.Pct(100), TextAlign: core.TextAlignCenter})}
}

// wrapped gives a name a second line in larger text.
func wrapped(cx *core.Scope, name core.Text) core.Text {
	if effectiveTextScale(cx) > 1 {
		name.MaxLines = 2
	}
	return name
}

// nearestTextScale is the slider's stop closest to scale.
func nearestTextScale(scale float32) float32 {
	n := math.Round((float64(scale) - textScaleMin) / textScaleStep)
	return float32(textScaleMin + textScaleStep*min(max(n, 0), (textScaleMax-textScaleMin)/textScaleStep))
}

// textSizeSetting follows the system's text size, or sets the app's own on
// a slider. A drag previews its size in the sample and applies it once it
// ends, as applying builds the pages again.
func (a *App) textSizeSetting(cx *core.Scope) core.Node {
	env := cx.Env()
	following := core.NewSignal(cx, a.textScale.GetUntracked() == 0)
	follows := following.Get
	current := func() float32 {
		if s := a.textScale.Get(); s > 0 {
			return s
		}
		return nearestTextScale(env.FontScale())
	}
	draft := core.NewSignal(cx, core.Untracked(cx, current))
	var pendingStop func() bool
	var pendingScale float32
	cx.Cleanup(func() {
		if pendingStop != nil {
			pendingStop()
			pendingStop = nil
			a.textScale.Set(pendingScale)
		}
	})
	apply := func(scale float32, deferOnIOS bool) {
		if pendingStop != nil {
			pendingStop()
			pendingStop = nil
		}
		following.Set(scale == 0)
		if a.local.TextScale != scale {
			a.local.TextScale = scale
			a.saveLocalState()
		}
		if scale == a.textScale.GetUntracked() {
			return
		}
		if deferOnIOS && isIOSGlass(cx) {
			// Applying a different zoom rebuilds the switch. Let its motion finish.
			pendingScale = scale
			pendingStop = cx.AfterFunc(300*time.Millisecond, func() {
				pendingStop = nil
				a.textScale.Set(scale)
			})
			return
		}
		a.textScale.Set(scale)
	}
	sample := core.Text{Content: "拖动滑块调整帖子、评论和界面文字的大小", Class: "text-on-surface", StyleFunc: func() core.Style {
		// The sample shows the size being chosen, whatever the pages show now.
		k := core.Points(draft.Get() / env.FontScale())
		return core.Style{FontSize: textBody * k, LineHeight: lineHeight(textBody) * k}
	}}
	slider := m3Slider(cx, "字体大小", func() float64 { return float64(draft.Get()) }, follows, textScaleMin, textScaleMax, textScaleStep,
		func(v float64) { draft.Set(float32(v)) },
		func(v float64) { apply(nearestTextScale(float32(v)), false) })
	slider.TestID = "text-size"
	slider.ValueText = func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }
	glyph := func(size core.Points) core.Node {
		return core.Text{Content: "A", Class: "text-on-surface-variant", Style: textStyle(size, 500)}
	}
	return listGroup(
		toggleRow(nil, "跟随系统", follows, func(on bool) {
			if on {
				apply(0, true)
				return
			}
			apply(nearestTextScale(env.FontScale()), true)
		}),
		column(core.Style{Padding: core.Edges{Right: 16, Bottom: 12, Left: 16}, Gap: 8}, "",
			column(core.Style{MinHeight: core.Pt(56), JustifyContent: core.JustifyCenter, Padding: core.Symmetric(8, 0)}, "", sample),
			row(core.Style{Gap: 12, AlignItems: core.AlignCenter}, "",
				glyph(textCaption), core.View{Style: fill, Children: []core.Node{slider}}, glyph(textTitle)),
		),
	)
}

// m3Slider is Material 3's discrete slider: a 16dp track split by a 4×44dp
// handle with a 6dp gap on each side, round at its outer ends and 2dp round
// at the gap, and a stop at each step. Disabled, its parts take on-surface at
// the spec's opacities. onChange follows a drag, onChangeEnd its last value.
func m3Slider(cx *core.Scope, label string, value func() float64, disabled func() bool, lo, hi, step float64,
	onChange, onChangeEnd func(float64)) base.Slider {
	const height, track, handle, pressed, gap, inner, stop = 44, 16, 4, 2, 6, 2, 4
	const outer = track / 2
	palette := func(name string) core.Color { p := cx.Palette(); c, _ := p.Color(name); return c }
	fraction := func() float64 { return (value() - lo) / (hi - lo) }
	paint := func(enabled string, off float32) core.Style {
		if disabled() {
			return core.Style{Background: palette("on-surface"), Opacity: core.Alpha(off)}
		}
		return core.Style{Background: palette(enabled), Opacity: core.Alpha(1)}
	}
	// The handle and the stops travel between the centers of the track's
	// round ends: the indicator they are placed on is inset by half the
	// track, and the two segments reach out to the track's full length.
	segment := core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0)}
	active := core.View{PointerEvents: core.PointerEventsNone, Style: segment,
		StyleFunc: func() core.Style {
			s := paint("primary", 0.38)
			s.Left, s.Right = core.Pt(-outer), core.Pct(float32((1-fraction())*100))
			s.Margin = core.Edges{Right: handle/2 + gap}
			s.CornerRadii = core.Corners{TopLeft: outer, BottomLeft: outer, TopRight: inner, BottomRight: inner}
			return s
		}}
	inactive := core.View{PointerEvents: core.PointerEventsNone, Style: segment,
		StyleFunc: func() core.Style {
			s := paint("secondary-container", 0.12)
			s.Left, s.Right = core.Pct(float32(fraction()*100)), core.Pt(-outer)
			s.Margin = core.Edges{Left: handle/2 + gap}
			s.CornerRadii = core.Corners{TopLeft: inner, BottomLeft: inner, TopRight: outer, BottomRight: outer}
			return s
		}}
	marks := []core.Node{active, inactive}
	for i := 0; i <= int(math.Round((hi-lo)/step)); i++ {
		f := float64(i) * step / (hi - lo)
		marks = append(marks, core.View{PointerEvents: core.PointerEventsNone,
			Style: core.Style{Position: core.Absolute, Top: core.Pt((track - stop) / 2), Left: core.Pct(float32(f * 100)),
				Width: core.Pt(stop), Height: core.Pt(stop), CornerRadius: stop / 2, Margin: core.Edges{Left: -stop / 2}},
			StyleFunc: func() core.Style {
				// The stop under the handle falls in its gap.
				switch {
				case math.Abs(f-fraction()) < 1e-6:
					return core.Style{Opacity: core.Alpha(0)}
				case f < fraction() && disabled():
					return core.Style{Background: palette("inverse-on-surface"), Opacity: core.Alpha(1)}
				case f < fraction():
					return core.Style{Background: palette("on-primary"), Opacity: core.Alpha(1)}
				case disabled():
					return core.Style{Background: palette("on-surface"), Opacity: core.Alpha(0.38)}
				}
				return core.Style{Background: palette("on-secondary-container"), Opacity: core.Alpha(1)}
			}})
	}
	return base.Slider{
		Label:          label,
		Value:          func() base.SliderValue { return base.SingleValue(value()) },
		Min:            func() float64 { return lo },
		Max:            func() float64 { return hi },
		Step:           func() float64 { return step },
		Disabled:       disabled,
		OnChange:       func(v base.SliderValue) { onChange(v.End) },
		OnChangeEnd:    func(v base.SliderValue) { onChangeEnd(v.End) },
		Style:          core.Style{Height: core.Pt(height)},
		TrackStyle:     core.Style{Height: core.Pct(100)},
		IndicatorStyle: core.Style{Height: core.Pt(track), Margin: core.Edges{Top: (height - track) / 2, Left: outer, Right: outer}},
		ThumbStyle: core.Style{Width: core.Pt(handle), Height: core.Pt(height), CornerRadius: handle / 2,
			Active: &core.Style{Width: core.Pt(pressed)}},
		ThumbStyleFunc: func() core.Style { return paint("primary", 0.38) },
		Marks:          marks,
	}
}
