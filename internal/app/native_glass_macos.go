//go:build darwin && !ios

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

func newTintedGlass(*core.NativeContext) core.NativeComponent {
	return &tintedGlass{view: objc.ID(objc.GetClass("NSGlassEffectView")).Send(glassSel("new"))}
}

func (g *tintedGlass) applyStyle(s tintedGlassStyle) {
	r, green, b, a := s.color.Components()
	color := objc.ID(objc.GetClass("NSColor")).Send(glassSel("colorWithSRGBRed:green:blue:alpha:"), r, green, b, a)
	g.view.Send(glassSel("setStyle:"), glassVariant(s.clear))
	g.view.Send(glassSel("setTintColor:"), color)
	g.view.Send(glassSel("setCornerRadius:"), float64(s.radius))
}
