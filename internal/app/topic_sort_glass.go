package app

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const topicSortGlassComponent = "topic-sort-glass"

func TopicSortGlassComponent() nsgo.Option {
	return nsgo.Component(topicSortGlassComponent, newTopicSortGlass)
}

func selectorDockStart(head, end, rowHeight float64) float64 {
	if rowHeight <= 0 {
		rowHeight = float64(selectorHeight)
	}
	// Start docking once the sort row itself reaches the collapsed tab bar, so
	// prefix cards above it scroll away without holding the lenses in mid-air.
	// Neighboring tabs inherit the head's offset when they come into view.
	return max(head, end-rowHeight)
}

type topicSortSource struct {
	bounds []*core.Signal[core.Bounds]
	titles []string
	height *core.Signal[core.Points]
	x      *core.AnimatedValue
}

type sortGlassLayout struct {
	chips                               []core.Bounds
	titles                              []string
	slot                                core.Bounds
	selected                            int
	rowTop, slotY, start, end, fontSize float64
	ink, accent                         core.Color
}

type topicSortGlassRect struct{ x, y, width, height float64 }

type sortLensFrame struct {
	topicSortGlassRect
	text, selected, menu float64
}

func (l sortGlassLayout) frame(i int, scrollX, scrollY float64) sortLensFrame {
	chip := l.chips[i]
	w, h := float64(chip.Size.Width), float64(chip.Size.Height)
	if w == 0 || h == 0 {
		return sortLensFrame{}
	}
	x := float64(chip.Origin.X) + w/2 - scrollX
	y := l.rowTop + float64(chip.Origin.Y) + h/2 - scrollY
	frame := sortLensFrame{text: 1}
	if i == l.selected {
		frame.selected = 1
	}
	if l.slot.Size.Width > 0 && scrollY > l.start {
		if scrollY >= l.end {
			return sortLensFrame{}
		}
		progress := (scrollY - l.start) / (l.end - l.start)
		fold := smooth(progress)
		// Lead with horizontal motion so the lenses clear the last tab as
		// they rise. Every lens moves toward the same slot from the start.
		remaining := (1 - fold) * (1 - fold)
		travel := 1 - remaining*remaining
		rise := smooth(progress * progress * progress)
		slotW, slotH := float64(l.slot.Size.Width), float64(l.slot.Size.Height)
		dockX := float64(l.slot.Origin.X) + slotW/2
		x += (dockX - x) * travel
		// Start the rise at the inline position, independently of how much
		// scroll distance was available after the shared head collapsed.
		y += scrollY - l.start
		y += (l.slotY - y) * rise
		if i == l.selected {
			w += (slotW - w) * fold
			h += (slotH - h) * fold
			frame.selected = 1 - fold
			frame.menu = fold
		} else {
			shrink := 1 - smooth(unit((progress-0.45)/0.45))
			w *= shrink
			h *= shrink
			frame.text = 1 - smooth(unit(travel/0.55))
		}
	}
	frame.topicSortGlassRect = topicSortGlassRect{x - w/2, y - h/2, w, h}
	return frame
}

func unit(t float64) float64 { return min(1, max(0, t)) }

func smooth(t float64) float64 { return t * t * (3 - 2*t) }

func (s tabSort) glassLayer(over *headed, i int, l *pageList) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		source := s.source.Get()
		if source == nil {
			return nil
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: fillAbs, Children: []core.Node{core.Native{
			Component: topicSortGlassComponent, Style: fillAbs,
			PropsFunc: func() map[string]any {
				slot := s.slot.Get()
				if over.shown.Get() != i {
					slot = core.Bounds{}
				}
				head := over.head.Get()
				end := float64(head + s.height.Get())
				rowHeight := source.height.Get()
				collapsedBarBottom := over.totalHeight() - head
				// The visible pill is centered inside the menu's taller touch area on iOS.
				slotY := collapsedBarBottom - glassTabBottom - slot.Size.Height/2
				slot.Size.Height = glassTabCapsuleHeight(cx)
				layout := sortGlassLayout{
					chips: make([]core.Bounds, len(source.bounds)), titles: source.titles,
					slot: slot, selected: l.chosen.Get(), start: selectorDockStart(float64(head), end, float64(rowHeight)), end: end,
					rowTop:   float64(over.totalHeight() + s.height.Get() - rowHeight),
					slotY:    float64(slotY),
					fontSize: float64(textSecondary * effectiveTextScale(cx)),
				}
				palette := cx.Palette()
				layout.ink, _ = palette.Color("on-surface")
				layout.accent, _ = palette.Color("primary")
				for i, chip := range source.bounds {
					layout.chips[i] = chip.Get()
				}
				return map[string]any{"layout": layout, "scrollX": source.x, "scrollY": over.ys[i]}
			},
		}}}
	})
}
