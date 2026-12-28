package app

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// swipesByPan reports whether pages swipe by the pan rather than by the scroll view.
func swipesByPan(cx *core.Scope) bool {
	os := cx.Env().OS()
	return os == core.OSIOS || os == core.OSAndroid
}

// swipeActivation starts a horizontal page drag without fighting vertical list
// scrolling or inner horizontal carousels: ActiveOffsetX sits just above the
// platform scroll slop (10pt iOS / 8dp Android), and FailOffsetY gives enough
// vertical slack so fast diagonal thumb flicks are not rejected on their first
// move sample while vertical drags still yield to the inner scroll view.
var swipeActivation = core.PanActivation{ActiveOffsetX: 11, FailOffsetY: 16}

func swipeActivationFor(os core.OS) core.PanActivation {
	if os == core.OSAndroid {
		return core.PanActivation{ActiveOffsetX: 10, FailOffsetY: 16}
	}
	return swipeActivation
}

type headerMode int

const (
	scrollHeader      headerMode = iota
	independentHeader            // The page manages its own header position.
	inheritHeader                // The page leaves space for the current visible header.
)

// headed keeps a head and a bar over lists that swipe sideways: the head
// scrolls away with the shown list while the bar stays at the top. Each list
// leaves room for both above its rows and tells its scrolling (under).
type headed struct {
	shown *core.Signal[int]
	count int
	list  func(i int) *core.Ref
	// head is the head's height, top the head's with the bar's, and shift how
	// far the head is scrolled away.
	head, top        *core.Signal[core.Points]
	viewport         *core.Signal[core.Points]
	inset            func() core.Points
	shift            core.Points
	folds            []*core.Signal[core.Points]
	foldSlack        []core.Points
	foldReset        []*core.Signal[int]
	filterHeights    []*core.Signal[core.Points]
	editing          func() bool
	tabBackdrop      *core.Signal[core.Points]
	clearTabBackdrop bool
	// frosted blurs the lists behind the head, the bar and the inset above them.
	frosted bool
	// clearHead says the head draws no background of its own, so the frost
	// runs behind it too.
	clearHead bool
	// ys follow the lists' offsets on the platform, which moves the head with
	// the shown list in the frame it scrolls; lifts turn them into the head's
	// translation.
	ys    []*core.AnimatedValue
	lifts []*core.Memo[core.AnimatedNode]
	// pulls follow how far the lists are pulled past their tops to refresh.
	pulls []*core.AnimatedValue
	// offsets are where the lists are: where each said it scrolled to, or
	// where it was sent since, which it may not tell (a report from before
	// it got there is stale, and some platforms send no other).
	offsets map[int]core.Points
	// rests let short lists scroll past their collapsible header and controls.
	rests []*core.Signal[core.Points]
	// collapseExtra is the distance after the head for controls that fold into the bar.
	collapseExtra func(i int) core.Points
	// ends are the room over the rows of each list and the room under them.
	ends [][2]core.Ref
	// held are the lists whose rows changed and are not laid out yet.
	held map[int]bool
	// mode distinguishes pages without a list from lists still being built.
	mode func(i int) headerMode
	// owed are the lists still to scroll to their offset, once they are laid out.
	owed map[int]bool
	// onScroll, when set, hears where list i scrolled to.
	onScroll func(i int, y core.Points)
}

// newHeaded is a head over count lists that list returns the refs of, nil for
// one not made yet, of which shown is in sight.
func newHeaded(cx *core.Scope, shown *core.Signal[int], count int, foldOnScroll bool, list func(i int) *core.Ref) *headed {
	h := &headed{shown: shown, count: count, list: list, head: core.NewSignal(cx, core.Points(0)), top: core.NewSignal(cx, core.Points(0)),
		viewport: core.NewSignal(cx, core.Points(0)), inset: func() core.Points { return floatingTopInset(cx) },
		offsets: map[int]core.Points{}, held: map[int]bool{}, owed: map[int]bool{}}
	if hosted := navBackdropHostedKey.Use(cx); hosted != nil {
		h.tabBackdrop = core.NewSignal(cx, core.Points(0))
		hosted.Set(true)
		cx.Cleanup(func() { hosted.Set(false) })
	}
	h.rests, h.ends = make([]*core.Signal[core.Points], count), make([][2]core.Ref, count)
	h.ys, h.pulls = make([]*core.AnimatedValue, count), make([]*core.AnimatedValue, count)
	h.lifts = make([]*core.Memo[core.AnimatedNode], count)
	if foldOnScroll {
		h.foldReset = make([]*core.Signal[int], count)
		h.folds = make([]*core.Signal[core.Points], count)
		h.foldSlack = make([]core.Points, count)
	}
	for i := range h.rests {
		if foldOnScroll {
			h.folds[i] = core.NewSignal(cx, core.Points(0))
			h.foldReset[i] = core.NewSignal(cx, 0)
		}
		h.rests[i] = core.NewSignal(cx, core.Points(0))
		h.ys[i] = core.NewAnimatedValue(cx, 0)
		h.pulls[i] = core.NewAnimatedValue(cx, 0)
		h.lifts[i] = core.NewMemo(cx, func() core.AnimatedNode {
			head := float64(h.head.Get())
			if head <= 0 {
				return nil
			}
			y := h.ys[i]
			if !foldOnScroll {
				return core.Interpolate(y, core.Interpolation{Input: []float64{0, head}, Output: []float64{0, -head}, Extrapolate: core.ExtrapolateClamp})
			}
			h.foldReset[i].Get()
			positive := core.Interpolate(y, core.Interpolation{Input: []float64{0, head}, Output: []float64{0, head}, ExtrapolateLeft: core.ExtrapolateClamp, ExtrapolateRight: core.ExtrapolateExtend})
			// Beyond the header, absorb small reversals before moving the bar.
			past := core.Interpolate(y, core.Interpolation{Input: []float64{head, head + 1}, Output: []float64{0, 1}, ExtrapolateRight: core.ExtrapolateExtend})
			slack := core.DiffClamp(past, 0, float64(core.DefaultPanSlop))
			return core.Mul(core.Constant(-1), core.DiffClamp(core.Sub(positive, slack), 0, head))
		})
	}
	last := shown.GetUntracked()
	cx.Effect(func() {
		i := shown.Get()
		if i != last {
			h.follow(i)
		}
		last = i
		h.shift = min(h.offsets[i], h.head.Get())
		if h.folds != nil {
			h.shift = h.folds[i].GetUntracked()
		}
		h.updateTabBackdrop()
		h.follow(i - 1)
		h.follow(i + 1)
	})
	return h
}

// The collapsed boundary still belongs to the header. Native scroll offsets
// can round to the nearest pixel when a neighboring list is placed there.
func (h *headed) needsSync(i int) bool {
	if h.offsets[i] > h.head.GetUntracked()+0.5 {
		return false
	}
	// Reversing direction can expose the bar before the list reaches its top.
	if h.folds != nil {
		return h.folds[i].GetUntracked() != h.shift
	}
	return h.offsets[i] != h.shift
}

// follow aligns the incoming page and its neighbors with the visible header.
func (h *headed) follow(i int) {
	if i < 0 || i >= h.count {
		return
	}
	ref := h.list(i)
	if ref == nil && h.mode != nil {
		switch h.mode(i) {
		case independentHeader:
			return
		case inheritHeader:
			if h.offsets[i] != h.shift {
				h.place(i, h.shift)
			}
			return
		}
	}
	// Switch the visible header immediately, even if the list is still mounting.
	if (ref != nil || i == h.shown.GetUntracked()) && h.needsSync(i) {
		h.place(i, h.shift)
		h.owed[i] = true
	}
	if ref == nil {
		return
	}
	// The list scrolls once the room under its rows is laid out.
	if h.fit(i, ref) {
		ref.Measure(func(_, _ core.Bounds, ok bool) {
			if ok {
				h.follow(i)
			}
		})
		return
	}
	if h.owed[i] {
		h.scrollTo(i, ref, h.offsets[i])
		_, laidOut := ref.Frame()
		h.owed[i] = !laidOut
	}
}

// place aligns the list offset and the header before the next scroll event.
func (h *headed) place(i int, y core.Points) {
	if h.folds != nil {
		// After a reversal DiffClamp remembers a fold smaller than the
		// offset. Start this list's graph at y instead of applying the delta.
		if h.folds[i].GetUntracked() != h.offsets[i] {
			h.foldReset[i].Update(func(n int) int { return n + 1 })
		}
		h.foldSlack[i] = 0
		h.folds[i].Set(y)
	}
	h.offsets[i] = y
	h.ys[i].Set(float64(y))
}

// forget drops where list i was as a page without one takes its place.
func (h *headed) forget(i int) {
	h.owed[i] = false
	h.place(i, 0)
	if i == h.shown.GetUntracked() {
		h.shift = 0
		h.updateTabBackdrop()
	}
}

func (h *headed) collapseDistance(i int) core.Points {
	at := h.head.GetUntracked()
	if h.collapseExtra != nil {
		at += h.collapseExtra(i)
	}
	return at
}

// fit leaves enough space to reach the collapsed position in a short list.
func (h *headed) fit(i int, ref *core.Ref) bool {
	frame, ok := ref.Frame()
	above, hasHeader := h.ends[i][0].Bounds()
	below, hasFooter := h.ends[i][1].Bounds()
	if !ok || !hasHeader || !hasFooter {
		return false
	}
	rest := h.rests[i].GetUntracked()
	want := max(0, frame.Size.Height+h.collapseDistance(i)-(below.Origin.Y-above.Origin.Y))
	if d := want - rest; d > -0.5 && d < 0.5 {
		return false
	}
	h.rests[i].Set(want)
	return true
}

// under makes spec the spec of list i under the head. rows reads what the
// list shows, in an effect: a list whose rows change stays where it was
// under the head, which a list that grew short would bring back.
func (h *headed) totalHeight() core.Points { return h.top.Get() + h.inset() }

func (h *headed) listTop(i int) core.Points {
	if h.filterHeights != nil && h.filterHeights[i] != nil {
		return h.totalHeight() + h.filterHeights[i].Get()
	}
	return h.totalHeight()
}

func (h *headed) withFilters(cx *core.Scope, i int, list, filters core.Node) core.Node {
	if h.filterHeights == nil {
		h.filterHeights = make([]*core.Signal[core.Points], h.count)
	}
	h.filterHeights[i] = core.NewSignal(cx, core.Points(0))
	return core.View{Style: fill, Children: []core.Node{list, core.View{
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0)},
		StyleFunc: func() core.Style {
			var st core.Style
			if h.frosted {
				// Under the bar's rule, the filters frost the list on their own.
				st = frostedSurface(cx, "background")
			}
			st.Top, st.Animated = core.Pt(h.totalHeight()), h.lift()
			return st
		},
		OnLayout:     func(b core.Bounds) { h.filterHeights[i].Set(b.Size.Height) },
		ScrollTarget: func() *core.Ref { return h.list(i) },
		Children:     []core.Node{filters},
	}}}
}

func (h *headed) visibleHeight(index int) core.Points {
	if h.editing != nil && h.editing() {
		return h.listTop(index)
	}
	return h.listTop(index) - h.folds[index].Get()
}

func (h *headed) updateTabBackdrop() {
	if h.tabBackdrop == nil || h.clearTabBackdrop {
		return
	}
	head := h.head.GetUntracked()
	var extension core.Points
	if head > 0 && h.offsets[h.shown.GetUntracked()] >= head-0.5 {
		extension = max(0, h.top.GetUntracked()-head)
	}
	h.tabBackdrop.Set(extension)
}

func (h *headed) under(cx *core.Scope, i int, spec listSpec, rows func()) listSpec {
	spec.header = core.View{Ref: &h.ends[i][0], StyleFunc: func() core.Style { return core.Style{Height: core.Pt(h.listTop(i))} }}
	spec.refreshTop = func() core.Points { return h.listTop(i) }
	spec.footer = core.View{
		Ref:       &h.ends[i][1],
		StyleFunc: func() core.Style { return core.Style{Height: core.Pt(h.rests[i].Get())} },
		// A list made beside the shown one starts where the head is.
		OnLayout: func(core.Bounds) {
			if i != h.shown.GetUntracked() || h.owed[i] {
				h.follow(i)
			} else {
				h.fit(i, h.list(i))
			}
		},
	}
	spec.onScroll = h.scrolled(i)
	if h.folds != nil && setNavBarHidden.Use(cx) != nil {
		spec.navBarReady = func(hide bool) bool {
			if h.shown.GetUntracked() != i {
				return false
			}
			fold := h.folds[i].GetUntracked()
			if hide {
				return fold == h.head.GetUntracked()
			}
			return fold == 0
		}
	}
	spec.offset = core.AnimatedXY{Y: h.ys[i]}
	spec.pull = h.pulls[i]
	cx.Effect(func() {
		rows()
		h.rowsChanged(i)
	})
	return spec
}

// webPage gives the shared header a native scroll target while the site
// keeps its own viewport and handles scrolling within the document.
func (h *headed) webPage(i int, ref *core.Ref, web core.Node) core.Node {
	return core.Scroll{Ref: ref, Style: fill, HideIndicator: true,
		OnScroll: h.scrolled(i), OffsetValues: core.AnimatedXY{Y: h.ys[i]},
		Children: []core.Node{
			core.View{StyleFunc: func() core.Style { return core.Style{Height: core.Pt(h.totalHeight()), FlexShrink: core.NoShrink} }},
			core.View{StyleFunc: func() core.Style {
				return core.Style{Height: core.Pt(max(0, h.viewport.Get()-h.totalHeight()+h.head.Get())), FlexShrink: core.NoShrink}
			}, OnLayout: func(core.Bounds) {
				if i != h.shown.GetUntracked() || h.owed[i] {
					h.follow(i)
				}
			}, Children: []core.Node{web}},
		},
	}
}

func (h *headed) webScrolled(i int, ref *core.Ref) func(string) {
	return func(message string) {
		if i != h.shown.GetUntracked() {
			return
		}
		var y core.Points
		switch message {
		case "header:away":
			y = h.head.GetUntracked()
		case "header:top":
		default:
			return
		}
		ref.ScrollTo(core.Point{Y: y}, true)
	}
}

// Preserve the offset of a collapsing cover across layout.
// A direction-sensitive bar can be fully visible at any scroll offset.
func (h *headed) rowsChanged(i int) {
	ref := h.list(i)
	if ref == nil || h.held[i] {
		return
	}
	var at core.Points
	if h.folds == nil {
		at = min(h.offsets[i], h.collapseDistance(i))
	}
	if at > 0 {
		h.held[i] = true
	}
	ref.Measure(func(_, _ core.Bounds, _ bool) {
		h.fit(i, ref)
		if at == 0 {
			return
		}
		ref.Measure(func(_, _ core.Bounds, _ bool) {
			delete(h.held, i)
			if h.offsets[i] < at {
				h.offsets[i] = at
				h.scrollTo(i, ref, at)
			}
			if h.onScroll != nil {
				h.onScroll(i, h.offsets[i])
			}
		})
	})
}

// scrolled hears list i scroll.
func (h *headed) scrolled(i int) func(core.ScrollEvent) {
	return func(e core.ScrollEvent) {
		if e.Stale || h.owed[i] {
			return
		}
		previous := h.offsets[i]
		h.offsets[i] = max(0, e.Offset.Y)
		head := h.head.GetUntracked()
		shift := min(h.offsets[i], head)
		if h.folds != nil {
			pastDelta := max(0, h.offsets[i]-head) - max(0, previous-head)
			oldSlack := h.foldSlack[i]
			h.foldSlack[i] = min(core.DefaultPanSlop, max(0, oldSlack+pastDelta))
			delta := (h.offsets[i] - previous) - (h.foldSlack[i] - oldSlack)
			shift = min(shift, max(0, h.folds[i].GetUntracked()+delta))
			h.folds[i].Set(shift)
		}
		if h.held[i] {
			return
		}
		if h.onScroll != nil {
			h.onScroll(i, h.offsets[i])
		}
		if i == h.shown.GetUntracked() {
			if shift == h.shift {
				return
			}
			h.shift = shift
			h.updateTabBackdrop()
			h.follow(i - 1)
			h.follow(i + 1)
		}
	}
}

// scrollTo scrolls list i to y. A scroll the app asks for does not move the
// list's offset value on every platform, so it is set along.
func (h *headed) scrollTo(i int, ref *core.Ref, y core.Points) {
	ref.ScrollTo(core.Point{Y: y}, false)
	h.ys[i].Set(float64(y))
	if i == h.shown.GetUntracked() {
		h.updateTabBackdrop()
	}
}

// lift moves the head up with the shown list, by as much as the list
// scrolled up to the head's height.
func (h *headed) lift() *core.AnimatedStyle {
	if h.editing != nil && h.editing() {
		return nil
	}
	i := h.shown.Get()
	if i < 0 || i >= len(h.lifts) {
		return nil
	}
	lift := h.lifts[i].Get()
	if lift == nil {
		return nil
	}
	return &core.AnimatedStyle{TranslateY: lift}
}

// view lays head and bar over pages.
func (h *headed) view(cx *core.Scope, head, bar, pages core.Node) core.Node {
	chrome := core.View{
		Style:         core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0)},
		PointerEvents: core.PointerEventsBoxNone,
		StyleFunc:     func() core.Style { return core.Style{Animated: h.lift()} },
		OnLayout: func(b core.Bounds) {
			h.top.Set(b.Size.Height)
			h.updateTabBackdrop()
		},
		Children: []core.Node{
			core.View{OnLayout: func(b core.Bounds) { h.head.Set(b.Size.Height) }, Children: []core.Node{head}},
			bar,
		},
	}
	layers := []core.Node{column(fill, "", pages)}
	if h.frosted {
		// One frost behind the bar and an inset's height above it, moving
		// with the chrome: lifted by the head, it covers the inset and the
		// bar. An opaque head needs none under it, which would be spent on
		// every frame for nothing; a clear one is frosted whole. Kept out of
		// the clipping layer, which Android draws unclipped around a backdrop.
		layers = append(layers, core.View{PointerEvents: core.PointerEventsNone,
			Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0)},
			StyleFunc: func() core.Style {
				st := frostedSurface(cx, "background")
				var top core.Points
				if !h.clearHead {
					top = h.head.Get()
				}
				st.Top = core.Pt(top)
				st.Height = core.Pt(h.totalHeight() - top)
				st.Animated = h.lift()
				return st
			}})
	}
	if h.folds != nil {
		layers = append(layers, core.View{PointerEvents: core.PointerEventsBoxNone, Style: fillAbs, StyleFunc: func() core.Style {
			return core.Style{Top: core.Pt(h.visibleHeight(h.shown.Get()))}
		}, Children: []core.Node{ui.Scrollbar{TestID: "channel-scrollbar", Scroll: func() *core.Ref { return h.list(h.shown.Get()) }}}})
	}
	if h.tabBackdrop != nil && !h.frosted {
		backdrop := glassTopBackdrop(cx)
		backdrop.Style = core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0)}
		material := backdrop.StyleFunc
		backdrop.StyleFunc = func() core.Style {
			style := material()
			style.Top = core.Pt(0)
			style.Height = core.Pt(h.inset() + h.tabBackdrop.Get())
			return style
		}
		layers = append(layers, backdrop)
	}
	// Clip at the title so the last strip of the cover cannot remain behind it.
	layers = append(layers, core.View{
		Style:         fillAbs.Merge(core.Style{Overflow: core.Hidden}),
		PointerEvents: core.PointerEventsBoxNone,
		StyleFunc:     func() core.Style { return core.Style{Top: core.Pt(h.inset())} },
		// The head and the bar lie over the lists. Route their scrolls to the visible list.
		ScrollTarget: func() *core.Ref { return h.list(h.shown.Get()) },
		Children:     []core.Node{chrome},
	})
	return core.View{Style: fill.Merge(core.Style{Overflow: core.Hidden}),
		OnLayout: func(b core.Bounds) { h.viewport.Set(b.Size.Height) }, Children: layers}
}

// pageSlide moves count pages that lie side by side in a row. On a touch
// screen a sideways drag moves the row on the platform's main thread
// (PanValues) and letting go springs it, from the finger's speed, to the page
// a throw carries it to, at most one page on; elsewhere the row is a paged
// scroll view. offset follows where the row is, in points from the first
// page, for what moves with it, such as the tabs' indicator.
type pageSlide struct {
	instant func() bool // wide tab pages switch without moving the content during a swipe
	cx      *core.Scope
	byPan   bool
	gliding bool // an animated tab press skips the pages it passes
	width   *core.Signal[core.Points]
	count   int
	value   *core.AnimatedValue // the row's translation by pan, its scroll offset otherwise
	offset  core.AnimatedNode
	shift   *core.Memo[core.AnimatedNode] // the row's translation, resisting past the ends
	run     *core.AnimationRun
	from    float64 // the value as a drag began
	spring  core.SpringConfig
	// onPanStart hears the position a drag grabbed, before its translation.
	onPanStart func(float64)
	onRest     func()
	// On iOS a drag loops an animation of clock as hold. NSGo moves the row
	// from the touches themselves and runs its frame clock only while an
	// animation moves something visible, for which the row's translation and
	// the tab indicator's offset include clock (paced). Without a display link
	// asking for the full rate a ProMotion iPhone delivers touches and shows
	// their moves at 60 Hz. The running animation keeps the clock ticking at
	// the screen's rate (the iOS backend's WantsFrames, wantedPace and
	// applyFrameRate), so the drag is shown at 120 Hz. This leans on how the
	// frame clock is paced, not on a documented contract: check a drag's frame
	// rate after upgrading NSGo, and drop clock and hold once a PanValues pan
	// holds the full rate itself.
	clock *core.AnimatedValue
	hold  *core.AnimationRun
}

// pageSpring settles the row on a page, critically damped (ζ ≈ 1.0, ~305ms).
var pageSpring = core.SpringConfig{Stiffness: 420, Damping: 41}

const (
	swipeFlickVelocity = 320.0
	swipeFlickMinDrag  = 16.0
	swipeMaxVelocity   = 3200.0
)

func pageSlideTarget(from, current, velocity, width float64, count int, cancelled bool) int {
	if count <= 1 || width <= 0 {
		return 0
	}
	if cancelled {
		return max(0, min(int(math.Round(-current/width)), count-1))
	}
	start := max(0, min(int(math.Round(-from/width)), count-1))
	to := -(current + velocity*0.22) / width
	i := int(math.Round(to))
	if i == start {
		if velocity <= -swipeFlickVelocity && current <= from-swipeFlickMinDrag {
			i = start + 1
		} else if velocity >= swipeFlickVelocity && current >= from+swipeFlickMinDrag {
			i = start - 1
		}
	}
	i = max(start-1, min(i, start+1))
	return max(0, min(i, count-1))
}

func newPageSlide(cx *core.Scope, width *core.Signal[core.Points], count int) *pageSlide {
	s := &pageSlide{cx: cx, byPan: swipesByPan(cx), width: width, count: count, value: core.NewAnimatedValue(cx, 0), spring: pageSpring}
	s.offset = s.value
	if s.byPan {
		if cx.Env().OS() == core.OSIOS {
			s.clock = core.NewAnimatedValue(cx, 0)
		}
		s.offset = core.Mul(paced(s.value, s.clock), core.Constant(-1))
	}
	s.shift = core.NewMemoFunc(cx, func() core.AnimatedNode {
		w := float64(width.Get())
		if !s.byPan || w <= 0 {
			return nil
		}
		return core.Resist(paced(s.value, s.clock), -float64(count-1)*w, 0, w)
	}, func(a, b core.AnimatedNode) bool { return false })
	return s
}

// paced is n for a view to show, which clock, when not nil, animates without
// moving it.
func paced(n core.AnimatedNode, clock *core.AnimatedValue) core.AnimatedNode {
	if clock == nil {
		return n
	}
	return core.Add(n, core.Mul(clock, core.Constant(0)))
}

func newTabSlide(cx *core.Scope, width *core.Signal[core.Points], count int) *pageSlide {
	s := newPageSlide(cx, width, count)
	s.instant = multiColumn.Use(cx)
	return s
}

// In instant mode the old page never moves through the viewport.
// Keep its layout and scroll position while hiding its native subtree.
func (s *pageSlide) pageStyle(selected *core.Signal[int], i int) func() core.Style {
	return func() core.Style {
		style := core.Style{Width: core.Pt(s.width.Get()), Height: core.Pct(100), Overflow: core.Hidden}
		if s.instant != nil && s.instant() && selected.Get() != i {
			style.Visibility = core.VisibilityHidden
		}
		return style
	}
}

// iOS culls text against scroll offsets before applying the row's TranslateX.
func panViewport(scroll core.Scroll, row core.View) core.View {
	row.Style.FlexShrink = core.NoShrink
	return core.View{
		TestID: scroll.TestID, OnLayout: scroll.OnLayout,
		Style: scroll.Style.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{row},
	}
}

// overPage is the translation of something that lies over page i of a row and
// moves with it, where shift is the row's. It is laid out in the viewport, not
// at the page's place in the row, so that iOS does not cull its text.
func overPage(cx *core.Scope, width *core.Signal[core.Points], i int, shift func() core.AnimatedNode) func() core.AnimatedNode {
	return core.NewMemoFunc(cx, func() core.AnimatedNode {
		n := shift()
		if n == nil {
			return nil
		}
		return core.Add(n, core.Constant(float64(i)*float64(width.Get())))
	}, nil).Get
}

// Wide tabs leave the content fixed until the selected page changes. On
// desktop, route horizontal input to an empty native pager behind the row.
// Inner lists and carousels still get first choice of their own axis.
func (s *pageSlide) tabs(selected *core.Signal[int], scroll core.Scroll, pages []core.Node, choose func(int)) core.Node {
	row := s.row(pages, choose)
	if !s.byPan {
		// Keyboard paging has no drag start and can report an entire page
		// in one step. A key can also interrupt an animated tab press.
		follow := func(e core.ScrollEvent) {
			// During a resize the offset can still belong to the previous page width.
			i := int(math.Round(float64(e.Offset.X / e.Size.Width)))
			if i >= 0 && i < s.count && i != selected.GetUntracked() {
				choose(i)
			}
		}
		scroll.OnScrollDragStart = func(core.ScrollEvent) { s.gliding = false }
		scroll.OnScroll = func(e core.ScrollEvent) {
			if e.Stale || e.Size.Width <= 0 {
				return
			}
			noteFrameActivity()
			if !s.gliding {
				follow(e)
			}
		}
		scroll.OnScrollEnd = func(e core.ScrollEvent) {
			if e.Stale || e.Size.Width <= 0 {
				return
			}
			s.gliding = false
			follow(e)
			if s.onRest != nil {
				s.onRest()
			}
		}
	}
	if s.instant != nil {
		moving := row.StyleFunc
		row.StyleFunc = func() core.Style {
			if s.instant() {
				return core.Style{Left: core.Pt(-core.Points(selected.Get()) * s.width.Get()), FlexShrink: core.NoShrink}
			}
			if moving != nil {
				return moving()
			}
			return core.Style{}
		}
	}
	if s.cx.Env().OS() == core.OSIOS {
		return panViewport(scroll, row)
	}
	if s.byPan || s.instant == nil {
		scroll.Children = []core.Node{row}
		return scroll
	}
	// The holder inherits the floating header's inset at the pager's mount point.
	return core.Func(func(cx *core.Scope) core.Node {
		held := core.NewHolder(cx, func(*core.Scope) core.Node { return row })
		scroll.Children = []core.Node{core.Show{
			When: s.instant,
			Then: func(*core.Scope) core.Node {
				return core.View{StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(core.Points(s.count) * s.width.Get()), FlexShrink: core.NoShrink}
				}}
			},
			Else: func(*core.Scope) core.Node { return held.Place() },
		}}
		return core.View{Style: fill.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{
			scroll,
			core.Show{When: s.instant, Then: func(*core.Scope) core.Node {
				return core.View{
					Style:        fillAbs.Merge(core.Style{Direction: core.Row}),
					ScrollTarget: func() *core.Ref { return scroll.Ref },
					Children:     []core.Node{held.Place()},
				}
			}},
		}}
	})
}

// row is the view that holds the pages; settle is told the page a drag
// settles on.
func (s *pageSlide) row(pages []core.Node, settle func(i int)) core.View {
	v := core.View{Style: core.Style{Direction: core.Row, Height: core.Pct(100)}, Children: pages}
	if s.byPan {
		v.StyleFunc = func() core.Style {
			if n := s.shift.Get(); n != nil {
				return core.Style{Animated: &core.AnimatedStyle{TranslateX: n}}
			}
			return core.Style{}
		}
		v.PanValues, v.OnPan, v.PanActivation = core.AnimatedXY{X: s.value}, s.pan(settle), swipeActivationFor(s.cx.Env().OS())
	}
	return v
}

func (s *pageSlide) pan(settle func(i int)) func(core.PanEvent) {
	return func(e core.PanEvent) {
		w := float64(s.width.GetUntracked())
		if w <= 0 {
			return
		}
		switch e.Phase {
		case core.GestureBegan:
			s.from = float64(e.Values.X - e.Translation.X)
			if s.onPanStart != nil {
				s.onPanStart(s.from)
			}
			if s.clock != nil && s.hold == nil {
				s.hold = s.cx.StartAnimation(core.Loop(core.Timing(s.clock, 1, core.TimingConfig{Duration: time.Second}), 0), nil)
			}
		case core.GestureEnded, core.GestureCancelled:
			s.releasePan()
			cancelled := e.Phase == core.GestureCancelled
			vx := float64(e.Velocity.X)
			i := pageSlideTarget(s.from, float64(e.Values.X), vx, w, s.count, cancelled)
			if s.instant != nil && s.instant() {
				s.slide(i, nil)
				settle(i)
				if s.onRest != nil {
					s.onRest()
				}
				return
			}
			spring := s.spring
			if !cancelled {
				spring.Velocity = max(-swipeMaxVelocity, min(vx, swipeMaxVelocity))
			}
			s.slide(i, &spring)
			settle(i)
		}
	}
}

func (s *pageSlide) releasePan() {
	if s.hold != nil {
		s.hold.Stop()
		s.hold = nil
	}
}

// show moves the row to page i, springing there when animated. A scroll
// view's row is scrolled through ref.
func (s *pageSlide) show(ref *core.Ref, i int, animated bool) {
	w := s.width.GetUntracked()
	if !s.byPan {
		s.gliding = animated
		ref.ScrollTo(core.Point{X: core.Points(i) * w}, animated)
		return
	}
	if !animated {
		s.slide(i, nil)
		return
	}
	s.slide(i, &s.spring)
}

func (s *pageSlide) slide(i int, spring *core.SpringConfig) {
	if s.run != nil {
		s.run.Stop()
		s.run = nil
	}
	to := -float64(i) * float64(s.width.GetUntracked())
	if spring == nil {
		s.value.Set(to)
		return
	}
	s.run = s.cx.StartAnimation(core.Spring(s.value, to, *spring), func(finished bool) {
		if finished && s.onRest != nil {
			s.onRest()
		}
	})
}

// scroll is what a scroll view of the row follows: its offset, when it is
// the scroll view that moves the row.
func (s *pageSlide) scroll() core.AnimatedXY {
	if s.byPan {
		return core.AnimatedXY{}
	}
	return core.AnimatedXY{X: s.value}
}

// tabPages builds a page when it is first shown or beside the selected one.
func tabPages(cx *core.Scope, selected *core.Signal[int], slide *pageSlide, page func(cx *core.Scope, i int) core.Node) core.Node {
	var ref core.Ref
	width := slide.width
	shown := -1
	show := func(i int, animated bool) {
		if slide.instant != nil && core.Untracked(cx, slide.instant) {
			animated = false
		}
		shown = i
		slide.show(&ref, i, animated)
	}
	cx.Effect(func() {
		if i := selected.Get(); i != shown && width.GetUntracked() > 0 {
			show(i, true)
		}
	})
	hasWidth := core.NewMemo(cx, func() bool { return width.Get() > 0 })
	pages := make([]core.Node, slide.count)
	for i := range pages {
		built := false
		pages[i] = core.View{
			AccessibilityElementsHidden: func() bool { return selected.Get() != i },
			StyleFunc:                   slide.pageStyle(selected, i),
			Children: []core.Node{core.Show{
				When: func() bool {
					d := selected.Get() - i
					built = built || hasWidth.Get() && d >= -1 && d <= 1
					return built
				},
				Then: func(cx *core.Scope) core.Node { return page(cx, i) },
			}},
		}
	}
	choose := func(i int) {
		shown = i
		selected.Set(i)
	}
	scroll := core.Scroll{
		TestID: "tab-pages", Horizontal: true, HideIndicator: true, Ref: &ref,
		Behavior:     core.ScrollBehavior{Paging: true, NoScroll: slide.byPan},
		OffsetValues: slide.scroll(),
		Style:        fill.Merge(core.Style{Direction: core.Row}),
		OnLayout: func(b core.Bounds) {
			if w := b.Size.Width; w > 0 && absPoints(w-width.GetUntracked()) >= 0.5 {
				width.Set(w)
				show(selected.GetUntracked(), false)
			}
		},
	}
	return edgeBackStrip(cx, fill, slide.tabs(selected, scroll, pages, choose))
}

// backEdgeWidth is the strip along a pushed page's left edge where a drag
// goes back, as UIKit's edge swipe takes it.
const backEdgeWidth core.Points = 20

// edgeBackStrip lays a strip over the left edge of what swipes sideways on a
// pushed iOS page, in a view of style: a drag from there reaches the
// navigation's edge swipe instead of turning the pages, on any of them.
func edgeBackStrip(cx *core.Scope, style core.Style, pages core.Node) core.Node {
	if cx.Env().OS() != core.OSIOS || scrolledUnder.Use(cx) == nil {
		return pages
	}
	return core.View{Style: style, Children: []core.Node{pages, core.View{TestID: "back-edge",
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Bottom: core.Pt(0), Width: core.Pt(backEdgeWidth)}}}}
}
