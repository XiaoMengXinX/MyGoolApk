//go:build darwin

package app

import "github.com/ebitengine/purego/objc"

type tintedGlass struct {
	view objc.ID
}

func glassSel(name string) objc.SEL { return objc.RegisterName(name) }

func glassVariant(clear bool) int64 {
	if clear {
		return 1
	}
	return 0
}

func (g *tintedGlass) View() any           { return uintptr(g.view) }
func (g *tintedGlass) Command(string, any) {}
func (g *tintedGlass) SetProp(name string, value any) {
	if name == "style" {
		g.applyStyle(value.(tintedGlassStyle))
	}
}
func (g *tintedGlass) Close() {
	g.view.Send(glassSel("release"))
}
