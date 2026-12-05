package app

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const tintedGlassComponent = "tinted-glass"

// TintedGlassComponent registers the Apple-native material for tinted controls.
func TintedGlassComponent() nsgo.Option {
	return nsgo.Component(tintedGlassComponent, newTintedGlass)
}

type tintedGlassStyle struct {
	color  core.Color
	radius core.Points
	clear  bool
}

func glassTintedFill(token string, direct core.Color, alpha float32, radius core.Points, clear bool) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		return core.View{PointerEvents: core.PointerEventsNone, Style: fillAbs, Children: []core.Node{
			core.Native{Component: tintedGlassComponent, Style: fillAbs,
				PropsFunc: func() map[string]any {
					color := direct
					if token != "" {
						palette := cx.Palette()
						color, _ = palette.Color(token)
					}
					return map[string]any{"style": tintedGlassStyle{color: color.Faded(alpha), radius: radius, clear: clear}}
				}},
		}}
	})
}

func glassProminentBackdrop(radius core.Points) core.Node {
	return glassTintedFill("primary", 0, 0.90, radius, false)
}
