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
	cx               *core.NativeContext
	view, content    objc.ID
	tickerTarget     objc.ID
	ticker           objc.ID
	lenses           []topicSortLens
	layout           sortGlassLayout
	scrollX, scrollY float64
	spring           sortGlassSpring
	hasLayout        bool
	snapOnSlot       bool
	emittedDocked    bool
	emittedInBar     bool
	closed           bool
}

func (g *topicSortGlass) View() any           { return uintptr(g.view) }
func (g *topicSortGlass) Command(string, any) {}
func (g *topicSortGlass) Close() {
	g.closed = true
	g.cx = nil
	g.stopTicker()
	if g.view != 0 {
		g.view.Send(glassSel("release"))
		g.view = 0
	}
}

func (g *topicSortGlass) SetProp(name string, value any) {
	if g.closed {
		return
	}
	now := appleNow()
	switch name {
	case "layout":
		prevActive := g.hasLayout && g.layout.active
		g.hasLayout = true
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
		// Tab switches (becoming active or inactive) are horizontal transitions,
		// not vertical scrolls: snap immediately instead of flying chips up out
		// of thin air on an already-scrolled destination tab.
		snap := g.layout.reduceMotion || prevActive != g.layout.active
		if !prevActive && g.layout.active && g.layout.slot.Size.Width <= 0 {
			g.snapOnSlot = true
		} else if g.snapOnSlot && g.layout.active && g.layout.slot.Size.Width > 0 {
			snap = true
			g.snapOnSlot = false
		} else if !g.layout.active {
			g.snapOnSlot = false
		}
		g.spring.setTarget(g.layout.targetProgress(g.scrollY), now, snap)
	case "scrollX":
		g.scrollX = value.(float64)
	case "scrollY":
		g.scrollY = value.(float64)
		if g.scrollY <= g.layout.start {
			g.snapOnSlot = false
		}
		g.spring.setTarget(g.layout.targetProgress(g.scrollY), now, g.layout.reduceMotion || !g.layout.active)
	}
	g.render()
	g.updateTicker()
}

func (g *topicSortGlass) tick() {
	if g.closed {
		return
	}
	g.spring.stepTo(appleNow())
	g.render()
	g.updateTicker()
}

func (g *topicSortGlass) render() {
	wantDocked := g.spring.isDocked()
	wantInBar := g.spring.inBar()
	if g.layout.active {
		if wantDocked != g.emittedDocked {
			g.emittedDocked = wantDocked
			if g.cx != nil {
				g.cx.Emit("docked", wantDocked)
			}
		}
		if wantInBar != g.emittedInBar {
			g.emittedInBar = wantInBar
			if g.cx != nil {
				g.cx.Emit("inBar", wantInBar)
			}
		}
	} else {
		g.emittedDocked = false
		g.emittedInBar = false
	}
	// Disable implicit Core Animation layer actions during per-frame CADisplayLink
	// updates so cornerRadius and frame track the spring with zero 0.25s lag.
	appleCATransactionBegin()
	defer appleCATransactionCommit()
	// Keep the glass lens drawn at the exact slot frame until Go flips the
	// native trailing menu visible, avoiding any 1-frame blink or double pill.
	hideDocked := (wantDocked && g.layout.docked && !g.layout.keepDockedFace) || (!g.layout.active && g.scrollY >= g.layout.end)
	progress := g.spring.progress
	for i := range g.lenses {
		lens := &g.lenses[i]
		f := g.layout.frameAt(i, g.scrollX, g.scrollY, progress, hideDocked)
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
