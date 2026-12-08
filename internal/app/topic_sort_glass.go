package app

import (
	"math"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const topicSortGlassComponent = "topic-sort-glass"

func TopicSortGlassComponent() nsgo.Option {
	return nsgo.Component(topicSortGlassComponent, newTopicSortGlass)
}

const (
	sortGlassSpringResponse = 0.34
	sortGlassSpringDamping  = 0.90
)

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
	chips                                     []core.Bounds
	titles                                    []string
	slot                                      core.Bounds
	selected                                  int
	head, rowTop, slotY, start, end, fontSize float64
	ink, accent                               core.Color
	active                                    bool
	docked                                    bool
	keepDockedFace, menuOpen                  bool
	reduceMotion                              bool
}

type topicSortGlassRect struct{ x, y, width, height float64 }

type sortLensFrame struct {
	topicSortGlassRect
	text, selected, menu float64
}

func (l sortGlassLayout) targetProgress(scrollY float64) float64 {
	if l.slot.Size.Width <= 0 || scrollY <= l.start || l.end <= l.start {
		return 0
	}
	if scrollY >= l.end {
		return 1
	}
	return unit((scrollY - l.start) / (l.end - l.start))
}

func (l sortGlassLayout) frame(i int, scrollX, scrollY float64) sortLensFrame {
	p := l.targetProgress(scrollY)
	return l.frameAt(i, scrollX, scrollY, p, p >= 1)
}

func (l sortGlassLayout) frameAt(i int, scrollX, scrollY, progress float64, docked bool) sortLensFrame {
	if i < 0 || i >= len(l.chips) {
		return sortLensFrame{}
	}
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
	if l.slot.Size.Width > 0 && progress > 0 {
		if progress >= 1 && docked {
			return sortLensFrame{}
		}
		p := unit(progress)
		fold := smooth(p)
		// Lead with horizontal motion so the lenses clear the last tab as
		// they rise (including wide desktop spans), while keeping the arc tight.
		rem := 1 - fold
		travel := 1 - math.Pow(rem, 3.6)
		rise := smooth(math.Pow(p, 2.3))
		slotW, slotH := float64(l.slot.Size.Width), float64(l.slot.Size.Height)
		dockX := float64(l.slot.Origin.X) + slotW/2
		x += (dockX - x) * travel
		// When scrolling down past l.start, anchor the inline origin at l.start
		// so fast flicks don't drag chips upward. When scrolling back up below
		// l.start, track the live scrollY so unfolding chips land directly in
		// the inline row below any prefix banner without overlapping or snapping.
		y = l.rowTop + float64(chip.Origin.Y) + h/2 - min(scrollY, l.start)
		// When the collapsible header slides back into view (scrollY < head),
		// the tab bar itself shifts down by head - max(0, scrollY). Track that
		// exact live tab-bar Y so an unfolding pill never lags above the bar.
		liveSlotY := l.slotY
		if l.head > 0 && scrollY < l.head {
			liveSlotY += l.head - max(0, scrollY)
		}
		y += (liveSlotY - y) * rise
		if i == l.selected {
			w += (slotW - w) * fold
			h += (slotH - h) * fold
			frame.selected = 1 - smooth(unit(p/0.78))
			// Delay chevron fade-in until the chips have started coalescing so
			// it never overlaps the right edge of the inline chip.
			frame.menu = smooth(unit((p - 0.35) / 0.55))
		} else {
			shrink := 1 - smooth(unit((p-0.35)/0.55))
			w *= shrink
			h *= shrink
			frame.text = 1 - smooth(unit(p/0.26))
		}
	}
	frame.topicSortGlassRect = topicSortGlassRect{x - w/2, y - h/2, w, h}
	return frame
}

// sortGlassSpring smooths scroll-driven dock progress with Telegram-style
// spring inertia so fast flicks play a complete ~380ms Liquid Glass merge
// instead of flashing away in 2 frames, while slow drags stay responsive.
type sortGlassSpring struct {
	initialized bool
	progress    float64
	vel         float64
	target      float64
	lastAt      float64
}

func (s *sortGlassSpring) setTarget(target, now float64, reduceMotion bool) {
	target = unit(target)
	if !s.initialized || reduceMotion {
		s.initialized = true
		s.progress = target
		s.target = target
		s.vel = 0
		s.lastAt = now
		return
	}
	if !s.isMoving() && math.Abs(target-s.progress) >= 0.0015 {
		s.lastAt = now
	}
	s.target = target
}

func (s *sortGlassSpring) stepTo(now float64) {
	if !s.initialized || !s.isMoving() {
		s.lastAt = now
		return
	}
	dt := now - s.lastAt
	if dt <= 0 {
		return
	}
	s.lastAt = now
	if dt > 0.1 {
		dt = 0.1
	}
	stiffness := math.Pow(2*math.Pi/sortGlassSpringResponse, 2)
	damping := 4 * math.Pi * sortGlassSpringDamping / sortGlassSpringResponse
	rem := dt
	for rem > 0 {
		step := min(rem, 1.0/480.0)
		rem -= step
		lensSpringStep(&s.progress, &s.vel, s.target, stiffness, damping, step)
	}
	if s.progress < 0 {
		s.progress = 0
		if s.vel < 0 {
			s.vel = 0
		}
	} else if s.progress > 1 {
		s.progress = 1
		if s.vel > 0 {
			s.vel = 0
		}
	}
	if math.Abs(s.progress-s.target) < 0.0015 && math.Abs(s.vel) < 0.01 {
		s.progress = s.target
		s.vel = 0
	}
}

func (s *sortGlassSpring) isMoving() bool {
	if !s.initialized {
		return false
	}
	return math.Abs(s.progress-s.target) >= 0.0015 || math.Abs(s.vel) >= 0.01
}

func (s *sortGlassSpring) isDocked() bool {
	return s.initialized && s.target >= 1 && s.progress >= 0.995 && math.Abs(s.vel) < 0.02
}

// inBar reports whether the morphing pill is still up in the tab bar slot so
// the tab bar holds its slot open until an unfolding pill drops cleanly below it.
func (s *sortGlassSpring) inBar() bool {
	return s.initialized && (s.target > 0 || s.progress > 0.65)
}

func unit(t float64) float64 { return min(1, max(0, t)) }

func smooth(t float64) float64 { return t * t * (3 - 2*t) }

func (s tabSort) glassLayer(over *headed, i int, l *pageList) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		source := s.source.Get()
		if source == nil {
			return nil
		}
		// The chips move with the content. macOS keeps a list's offset at its
		// top while the content is pulled down to refresh, which PullValue
		// follows instead; iOS reports that pull as a negative offset.
		var scrollY core.AnimatedNode = over.ys[i]
		if cx.Env().OS() == core.OSMacOS {
			scrollY = core.Sub(over.ys[i], over.pulls[i])
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: fillAbs, Children: []core.Node{core.Native{
			Component: topicSortGlassComponent, Style: fillAbs,
			PropsFunc: func() map[string]any {
				active := over.shown.Get() == i
				slot := s.slot.Get()
				if !active {
					slot = core.Bounds{}
				}
				head := over.head.Get()
				end := float64(head + s.height.Get())
				rowHeight := source.height.Get()
				collapsedBarBottom := over.totalHeight() - head
				// The visible pill is centered inside the menu's taller touch area on iOS.
				slotY := collapsedBarBottom - glassTabBottom - slot.Size.Height/2
				slot.Size.Height = glassTabCapsuleHeight(cx)
				docked := s.docked != nil && s.docked.Get()
				layout := sortGlassLayout{
					chips: make([]core.Bounds, len(source.bounds)), titles: source.titles,
					slot: slot, selected: l.chosen.Get(), head: float64(head),
					start: selectorDockStart(float64(head), end, float64(rowHeight)), end: end,
					rowTop:       float64(over.totalHeight() + s.height.Get() - rowHeight),
					slotY:        float64(slotY),
					fontSize:     float64(textSecondary * effectiveTextScale(cx)),
					active:       active,
					docked:       docked,
					reduceMotion: cx.Env().ReduceMotion(),
				}
				if s.menuOpen != nil {
					layout.keepDockedFace = true
					layout.menuOpen = s.menuOpen.Get()
				}
				palette := cx.Palette()
				layout.ink, _ = palette.Color("on-surface")
				layout.accent, _ = palette.Color("primary")
				for i, chip := range source.bounds {
					layout.chips[i] = chip.Get()
				}
				return map[string]any{"layout": layout, "scrollX": source.x, "scrollY": scrollY}
			},
			OnEvent: func(name string, data any) {
				v, ok := data.(bool)
				if !ok {
					return
				}
				switch name {
				case "docked":
					if s.docked != nil {
						s.docked.Set(v)
					}
				case "inBar":
					if s.inBar != nil {
						s.inBar.Set(v)
					}
				}
			},
		}}}
	})
}
