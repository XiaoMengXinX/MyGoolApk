//go:build ios

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

func newTintedGlass(*core.NativeContext) core.NativeComponent {
	view := objc.ID(objc.GetClass("UIVisualEffectView")).Send(glassSel("alloc")).Send(glassSel("initWithEffect:"), objc.ID(0))
	view.Send(glassSel("setUserInteractionEnabled:"), false)
	view.Send(glassSel("setClipsToBounds:"), true)
	layer := view.Send(glassSel("layer"))
	curve := objc.ID(objc.GetClass("NSString")).Send(glassSel("stringWithUTF8String:"), "continuous")
	layer.Send(glassSel("setCornerCurve:"), curve)
	return &tintedGlass{view: view}
}

func (g *tintedGlass) applyStyle(s tintedGlassStyle) {
	r, green, b, a := s.color.Components()
	color := objc.ID(objc.GetClass("UIColor")).Send(glassSel("colorWithRed:green:blue:alpha:"), r, green, b, a)
	effect := objc.ID(objc.GetClass("UIGlassEffect")).Send(glassSel("effectWithStyle:"), glassVariant(s.clear))
	effect.Send(glassSel("setTintColor:"), color)
	g.view.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), float64(s.radius))
	g.view.Send(glassSel("setEffect:"), effect)
}
