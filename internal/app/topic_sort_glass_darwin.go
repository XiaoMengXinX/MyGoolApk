//go:build darwin

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

type topicSortLens struct {
	view, label, selection, chevron objc.ID
	labelWidth, chevronWidth        float64
	ink                             core.Color
}

type topicSortGlass struct {
	view, content    objc.ID
	lenses           []topicSortLens
	layout           sortGlassLayout
	scrollX, scrollY float64
}

func (g *topicSortGlass) View() any           { return uintptr(g.view) }
func (g *topicSortGlass) Command(string, any) {}
func (g *topicSortGlass) Close()              { g.view.Send(glassSel("release")) }

func (g *topicSortGlass) SetProp(name string, value any) {
	switch name {
	case "layout":
		g.layout = value.(sortGlassLayout)
		for len(g.lenses) < len(g.layout.chips) {
			lens := newTopicSortLens()
			g.content.Send(glassSel("addSubview:"), lens.view)
			lens.view.Send(glassSel("release"))
			g.lenses = append(g.lenses, lens)
		}
		for i := range g.lenses {
			g.lenses[i].configure(g.layout.titles[i], g.layout.fontSize, g.layout.ink, g.layout.accent.Faded(0.14))
		}
	case "scrollX":
		g.scrollX = value.(float64)
	case "scrollY":
		g.scrollY = value.(float64)
	}
	for i := range g.lenses {
		lens := &g.lenses[i]
		f := g.layout.frame(i, g.scrollX, g.scrollY)
		if f.width <= 0 || f.y+f.height <= 0 {
			lens.view.Send(glassSel("setHidden:"), true)
			continue
		}
		ink := g.layout.ink
		if i == g.layout.selected {
			ink = ink.Faded(float32(f.menu)).Over(g.layout.accent)
		}
		if lens.ink != ink {
			lens.ink = ink
			lens.label.Send(glassSel("setTextColor:"), lensColor(lensColorClass, uint32(ink)))
		}
		g.placeLens(lens, f)
		lens.view.Send(glassSel("setHidden:"), false)
	}
}

func (l *topicSortLens) contentWidth(f sortLensFrame) (labelWidth, chevronX float64) {
	const gap = 4
	labelWidth = max(0, f.width-(l.chevronWidth+gap)*f.menu)
	chevronX = (labelWidth+min(labelWidth, l.labelWidth))/2 + gap
	return
}

func lensString(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(glassSel("stringWithUTF8String:"), s)
}

func lensColor(class string, c uint32) objc.ID {
	component := func(shift uint) float64 { return float64((c>>shift)&255) / 255 }
	return objc.ID(objc.GetClass(class)).Send(glassSel("colorWithRed:green:blue:alpha:"),
		component(24), component(16), component(8), component(0))
}
