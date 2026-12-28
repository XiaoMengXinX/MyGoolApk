package app

import (
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// Pages pushed over the shell are NSGo's native screen stack on an iPhone,
// which slides them as UIKit does and pops them on its edge swipe.
//
// Elsewhere the pages are layers of the app's own. Android's native stack
// shows a pushed screen at once and hides the one it covers. Each layer
// slides in from the right and out again, and what it covers, the shell or a
// page, shifts a little. A covered page stays laid out, which keeps its
// lists' places, and is hidden once the slide ends, so it stops drawing and
// its animated images stop asking for frames.
const (
	pageMotion     = 300 * time.Millisecond
	pageEntryDelay = 16 * time.Millisecond
	pageExitDelay  = pageMotion + 30*time.Millisecond
	// NSGo disables input on the native iOS stack during its programmatic slide.
	nativePageMotion = 350 * time.Millisecond
)

var pageTransition = core.Transition{Duration: pageMotion, Easing: emphasized, Properties: core.TransitionOpacity | core.TransitionTransform}

// shellShift is how far the shell, or a page, moves under a page, in percent
// of its width.
const shellShift = -22

var pageVisible = core.NewKey[func() bool]("page-visible", func() bool { return true })

// onBackWhen shares the condition between predictive back and ordinary back.
func onBackWhen(cx *core.Scope, takes func() bool, action func()) func() bool {
	visible := pageVisible.Use(cx)
	active := func() bool { return visible() && takes() }
	back := func() bool {
		if !active() {
			return false
		}
		action()
		return true
	}
	cx.OnBackPressWith(back, core.BackOptions{Takes: active})
	return back
}

type route struct {
	kind, id    string
	replyID     string
	comments    bool // a post opens at its comments
	title       string
	topic       *backend.TopicDetail
	profile     *backend.UserProfile
	share       *backend.MessageDraft
	board       backend.LinkTarget
	question    *backend.QuestionRef // the question an answer is written to
	draft       *composeDraft
	edit        *postEdit
	draftImport *draftImport
	article     *articleComposer
	fullEditor  *articleFullscreen
}

// pageLayer is a pushed page of the app's own stack: it comes in as shown
// turns true and goes out as leaving does.
type pageLayer struct {
	id             int
	route          route
	shown, leaving *core.Signal[bool]
	view, scrim    core.Ref // the layer, which a back gesture moves, and the scrim over it
}

// Only the page directly under an entering page moves with it.
type pageEntry struct {
	from *core.Ref
	to   *pageLayer
}

type pageStack struct {
	a   *App
	cx  *core.Scope
	nav *base.Nav[route] // an iPhone's
	// layers are the app's own pages, the top one last.
	layers *core.Signal[[]*pageLayer]
	nextID int
	// fromList is set while a press in an expanded window began on the
	// destinations: a page it opens takes the place of those shown.
	fromList bool
	// shell and shellScrim are the shell's layer and its scrim, which a back
	// gesture uncovers under the first page.
	shell, shellScrim core.Ref
	detailPane        core.Ref
	settling          *core.Signal[bool]
	// peeking is the covered layer a back gesture shows again. A cancelled
	// gesture tells the app nothing, so the next touch hides it again (touched).
	peeking       *core.Signal[*core.Ref]
	popped        *core.Ref
	entering      *core.Signal[pageEntry]
	transitioning *core.Signal[bool]
	resumeInput   func() bool
}

func (a *App) newPageStack(cx *core.Scope) *pageStack {
	return &pageStack{a: a, cx: cx, nav: base.NewNav(cx, route{}), layers: core.NewSignalFunc(cx, []*pageLayer(nil), nil),
		entering: core.NewSignal(cx, pageEntry{}),
		settling: core.NewSignal(cx, false), peeking: core.NewSignal[*core.Ref](cx, nil), transitioning: core.NewSignal(cx, false)}
}

// native reports whether the pages are the platform's own stack.
func (s *pageStack) native() bool {
	env := s.cx.Env()
	return env.OS() == core.OSIOS && env.Idiom() == core.IdiomPhone
}

// top is the topmost layer not on its way out, with its index, or -1.
func (s *pageStack) top(layers []*pageLayer, leaving func(*pageLayer) bool) (int, *pageLayer) {
	for i := len(layers) - 1; i >= 0; i-- {
		if !leaving(layers[i]) {
			return i, layers[i]
		}
	}
	return -1, nil
}

// Depth is how many pages are over the shell, without those on their way
// out.
func (s *pageStack) Depth() int {
	if s.native() {
		return s.nav.Depth()
	}
	n := 0
	for _, l := range s.layers.Get() {
		if !l.leaving.Get() {
			n++
		}
	}
	return n
}

// Push shows a page over the others. In an expanded window a page opened
// from the destinations takes the place of the pages shown beside them.
// loggedTargets are the routes whose ID the debug log names: public posts,
// users, topics and events. Searches, web pages and chats, whose IDs hold
// what the user typed or who they talk to, stay out.
var loggedTargets = map[string]bool{
	routeFeed: true, routeEvent: true, routeUser: true, routeUserInfo: true, routeFollows: true, routeFans: true,
	routeTopic: true, routeTopicRatings: true, routeRatingData: true,
}

func (s *pageStack) Push(r route) {
	if !core.Untracked(s.cx, pageVisible.Use(s.cx)) {
		diaglog.Debugf("nav: ignored route %s from a covered page", r.kind)
		return
	}
	if r.kind == routeTopic {
		current := s.currentRoute()
		if current.kind == r.kind && current.id == r.id {
			diaglog.Debugf("nav: ignored duplicate topic")
			return
		}
	}
	diaglog.Infof("nav: open %s", r.kind)
	if loggedTargets[r.kind] {
		diaglog.Debugf("nav: %s target %s", r.kind, r.id)
	}
	noteFrameActivity()
	// How long until the frame after the push: the page's build and layout.
	pushed := time.Now()
	s.cx.RequestAnimationFrame(func(time.Time) { diaglog.ObserveNamed("page_open", r.kind, time.Since(pushed), true) })
	replaces := s.fromList && s.a.size.GetUntracked() == expanded
	if s.native() {
		s.blockInput(nativePageMotion)
		if replaces {
			s.nav.Pop(s.nav.Depth())
		}
		s.nav.Push(r)
		return
	}
	from := s.popped
	if from == nil {
		from = &s.shell
		if _, previous := s.top(s.layers.GetUntracked(), func(l *pageLayer) bool { return l.leaving.GetUntracked() }); previous != nil {
			from = &previous.view
		}
	}
	if replaces {
		s.Clear()
	}
	// The stack owns the layer and its timer: a push from a sheet that
	// closes as it pushes would otherwise take them away with the sheet.
	s.cx.Run(func() {
		s.settling.Set(false)
		s.peeking.Set(nil)
		s.nextID++
		reduceMotion := s.cx.Env().ReduceMotion()
		l := &pageLayer{id: s.nextID, route: r, shown: core.NewSignal(s.cx, reduceMotion), leaving: core.NewSignal(s.cx, false)}
		if !reduceMotion {
			s.entering.Set(pageEntry{from: from, to: l})
			s.blockInput(pageEntryDelay + pageMotion)
		}
		s.layers.Set(append(slices.Clone(s.layers.GetUntracked()), l))
		if !reduceMotion {
			// Begin the slide after the page has been laid out offscreen.
			s.cx.AfterFunc(pageEntryDelay, func() { l.shown.Set(true) })
		}
	})
}

func (s *pageStack) currentRoute() route {
	if s.native() {
		routes := s.nav.Routes()
		return routes[len(routes)-1]
	}
	_, top := s.top(s.layers.GetUntracked(), func(l *pageLayer) bool { return l.leaving.GetUntracked() })
	if top == nil {
		return route{}
	}
	return top.route
}

// Pop takes the top page away. iOS animates a pop itself; the app's own
// page slides out first.
func (s *pageStack) Pop() bool {
	diaglog.Infof("nav: back")
	noteFrameActivity()
	if s.native() {
		depth := s.nav.Depth()
		if depth == 0 {
			return false
		}
		s.blockInput(nativePageMotion)
		s.nav.Pop(1)
		return true
	}
	_, l := s.top(s.layers.GetUntracked(), func(l *pageLayer) bool { return l.leaving.GetUntracked() })
	if l == nil {
		return false
	}
	// A Push in the same callback replaces this page, as when publishing a post.
	s.popped = &l.view
	s.cx.Post(func() { s.popped = nil })
	s.leave(l)
	return true
}

// popCurrent captures which page may close when an asynchronous action finishes.
func (s *pageStack) popCurrent() func() {
	if s.native() {
		routes := s.nav.Routes()
		return func() {
			if slices.Equal(s.nav.Routes(), routes) {
				s.Pop()
			}
		}
	}
	leaving := func(l *pageLayer) bool { return l.leaving.GetUntracked() }
	_, page := s.top(s.layers.GetUntracked(), leaving)
	return func() {
		if _, top := s.top(s.layers.GetUntracked(), leaving); page != nil && top == page {
			s.leave(page)
		}
	}
}

// preview names what a predictive back gesture moves on the app's own stack:
// the top page, and the page or the shell it uncovers with the scrim over it.
// An expanded window leaves the empty pane under its first page, with nothing
// to slide back.
func (s *pageStack) preview() (moving, uncovered, scrim *core.Ref) {
	if !s.a.local.PredictiveBack || s.native() {
		return nil, nil, nil
	}
	leaving := func(l *pageLayer) bool { return l.leaving.GetUntracked() }
	layers := s.layers.GetUntracked()
	i, top := s.top(layers, leaving)
	if top == nil {
		return nil, nil, nil
	}
	if _, below := s.top(layers[:i], leaving); below != nil {
		s.peeking.Set(&below.view)
		return &top.view, &below.view, &below.scrim
	}
	if s.a.size.GetUntracked() == expanded {
		return nil, nil, nil
	}
	s.peeking.Set(&s.shell)
	return &top.view, &s.shell, &s.shellScrim
}

// dropTop takes the top page away at once: a back gesture has moved it off
// the screen and the layer below into its place, which it keeps there
// rather than slide it in again.
func (s *pageStack) dropTop() {
	_, l := s.top(s.layers.GetUntracked(), func(l *pageLayer) bool { return l.leaving.GetUntracked() })
	if l == nil {
		return
	}
	diaglog.Infof("nav: predictive back from %s", l.route.kind)
	noteFrameActivity()
	s.settling.Set(true)
	s.entering.Set(pageEntry{})
	s.peeking.Set(nil)
	s.layers.Set(slices.DeleteFunc(slices.Clone(s.layers.GetUntracked()), func(x *pageLayer) bool { return x == l }))
}

// motion gives a predictively uncovered layer its settled style until the next ordinary page move.
func (s *pageStack) motion() core.Transition {
	if s.settling.Get() || s.cx.Env().ReduceMotion() {
		return core.Transition{}
	}
	return pageTransition
}

// moving is motion while pages move. A restyle at other times, such as
// hiding a covered layer once its page is in or showing it for a back
// gesture, would otherwise run the transition again and keep the layer's
// look animating under a back gesture.
func (s *pageStack) moving() core.Transition {
	if !s.transitioning.Get() {
		return core.Transition{}
	}
	return s.motion()
}

// Clear takes every page away.
func (s *pageStack) Clear() {
	if s.native() {
		if depth := s.nav.Depth(); depth > 0 {
			s.blockInput(nativePageMotion)
			s.nav.Pop(depth)
		}
		return
	}
	for _, l := range s.layers.GetUntracked() {
		if !l.leaving.GetUntracked() {
			s.leave(l)
		}
	}
}

func (s *pageStack) leave(l *pageLayer) {
	remove := func() {
		s.layers.Set(slices.DeleteFunc(slices.Clone(s.layers.GetUntracked()), func(x *pageLayer) bool { return x == l }))
	}
	s.settling.Set(false)
	s.entering.Set(pageEntry{})
	s.peeking.Set(nil)
	if s.cx.Env().ReduceMotion() {
		remove()
		return
	}
	s.blockInput(pageExitDelay)
	l.leaving.Set(true)
	s.cx.Run(func() {
		s.cx.AfterFunc(pageExitDelay, remove)
	})
}

func (s *pageStack) blockInput(duration time.Duration) {
	if s.resumeInput != nil {
		s.resumeInput()
	}
	s.transitioning.Set(true)
	s.cx.Run(func() {
		s.resumeInput = s.cx.AfterFunc(duration, func() {
			s.resumeInput = nil
			s.entering.Set(pageEntry{})
			s.transitioning.Set(false)
		})
	})
}

// touched hides a layer a cancelled back gesture left shown. Only a touch
// going down does: the system cancels the touch it takes for the gesture
// once the gesture has begun.
func (s *pageStack) touched(e core.TouchEvent) {
	if e.Phase == core.TouchStart {
		s.peeking.Set(nil)
	}
}

// The slide moves the hit regions with the pages. Keep the affected pane
// covered in window coordinates until the pages reach their final positions.
func pageInputSurface() core.View {
	return core.View{Style: fillAbs, PointerEvents: core.PointerEventsBoxOnly,
		NoFocus: true, AccessibilityElementsHidden: func() bool { return true },
		OnPress: func(core.PressEvent) {}}
}

func (s *pageStack) inputShield() core.Node {
	return core.Show{When: s.transitioning.Get, Then: func(*core.Scope) core.Node {
		return pageInputSurface()
	}}
}

// covers reports whether a page not on its way out is over layer i, or over
// the shell for i of -1, which an expanded window shows beside the pages.
func (s *pageStack) covers(i int) bool {
	if i < 0 && s.a.size.Get() == expanded {
		return false
	}
	if s.native() {
		return s.nav.Depth() > 0
	}
	top, _ := s.top(s.layers.Get(), func(l *pageLayer) bool { return l.leaving.Get() })
	return top > i
}

// view is the stack, the shell at its bottom. It keeps one tree whatever the
// window's size, so a resize keeps every page as it was: the shell's pane and
// the pages' pane are side by side in an expanded window, and the pages' pane
// lies over the shell's in a narrower one.
func (s *pageStack) view(cx *core.Scope, shell func(cx *core.Scope) core.Node, page func(cx *core.Scope, r route) core.Node) core.Node {
	env := cx.Env()
	size := s.a.size
	desktop := env.Desktop()
	listWidth := core.NewSignal(cx, s.a.local.DesktopListWidth)
	clampWidth := func(width core.Points) core.Points {
		return min(max(width, 280), contentRoom(cx)-360)
	}
	paneW := core.NewMemo(cx, func() core.Points {
		if size.Get() != expanded {
			return 0
		}
		if desktop {
			width := listWidth.Get()
			if width == 0 {
				width = desktopListWidth
			}
			return clampWidth(width)
		}
		return listPaneWidth(contentRoom(cx))
	})
	var under, pages core.Node
	if s.native() {
		under, pages = s.nativeShell(shell), s.nativePages(page)
	} else {
		under = paneContent(func(cx *core.Scope) core.Node {
			covered := func() bool { return s.covers(-1) }
			pageVisible.Provide(cx, func() bool { return !covered() })
			return s.under(&s.shell, &s.shellScrim, covered, shell(cx), "", nil)
		})
		layers := core.Each(s.layers.Get, func(l *pageLayer) int { return l.id }, func(cx *core.Scope, item func() *pageLayer, _ func() int) core.Node {
			l := core.Untracked(cx, item)
			index := func() int { return slices.Index(s.layers.Get(), l) }
			pageVisible.Provide(cx, func() bool { return !l.leaving.Get() && !s.covers(index()) })
			return s.under(&l.view, &l.scrim, func() bool { return s.covers(index()) }, page(cx, l.route), l.route.kind, func() core.Style {
				if !l.shown.Get() || l.leaving.Get() {
					return core.Style{Transform: core.Transform{TranslateXPercent: 100}}
				}
				return core.Style{}
			})
		})
		pages = paneContent(func(*core.Scope) core.Node { return layers })
	}
	listPane := core.View{
		StyleFunc: func() core.Style {
			if w := paneW.Get(); w > 0 {
				return core.Style{Width: core.Pt(w), FlexShrink: core.NoShrink}
			}
			return fill
		},
		OnMouseDown:    func(core.MouseButtonEvent) { s.fromList = true },
		OnTouchCapture: func(e core.TouchEvent) { s.fromList = true; s.touched(e) },
		Children:       []core.Node{under},
	}
	pagePane := core.View{
		Ref: &s.detailPane,
		StyleFunc: func() core.Style {
			if size.Get() == expanded {
				return fill.Merge(core.Style{Overflow: core.Hidden, Borders: core.Edges{Left: 1}})
			}
			return fillAbs.Merge(core.Style{PointerEvents: core.PointerEventsBoxNone})
		},
		Class:          "border-outline-variant",
		OnMouseDown:    func(core.MouseButtonEvent) { s.fromList = false },
		OnTouchCapture: func(e core.TouchEvent) { s.fromList = false; s.touched(e) },
		Children: []core.Node{
			core.Show{When: func() bool { return size.Get() == expanded && s.Depth() == 0 }, Then: func(*core.Scope) core.Node { return emptyPane() }},
			pages,
			s.inputShield(),
		},
	}
	if !desktop {
		return row(fill, "", listPane, pagePane)
	}
	return row(fill, "", listPane, pagePane,
		core.Show{When: func() bool { return size.Get() == expanded }, Then: func(cx *core.Scope) core.Node {
			split := paneSplit{width: paneW, preferred: listWidth, clamp: clampWidth, save: func(width core.Points) {
				s.a.local.DesktopListWidth = width
				s.a.saveLocalState()
				diaglog.Infof("nav: saved desktop list width %.0f", width)
			}}
			return split.handle(cx, "desktop-splitter", "调整列表栏宽度")
		}})
}

// nativeShell is the shell under an iPhone's stack, which slides its pages
// over it.
func (s *pageStack) nativeShell(shell func(cx *core.Scope) core.Node) core.Node {
	covered := func() bool { return s.covers(-1) }
	return core.View{
		Class: "bg-background", Style: fillAbs,
		AccessibilityElementsHidden: covered,
		StyleFunc: func() core.Style {
			if covered() || s.transitioning.Get() {
				return core.Style{PointerEvents: core.PointerEventsNone}
			}
			return core.Style{}
		},
		Children: []core.Node{core.Func(func(cx *core.Scope) core.Node {
			pageVisible.Provide(cx, func() bool { return !covered() })
			return shell(cx)
		})},
	}
}

// nativePages is an iPhone's stack. Its first screen is empty, so the shell,
// or the empty pane of an expanded window, shows through it: a screen another
// covers is hidden and laid out empty, which would scroll the shell's lists
// back to the top and show it blank as a page slides in over it.
func (s *pageStack) nativePages(page func(cx *core.Scope, r route) core.Node) core.Node {
	return s.nav.Stack(fill.Merge(core.Style{PointerEvents: core.PointerEventsBoxNone}), func(cx *core.Scope, r route, depth func() int) base.NavPage {
		if r.kind == "" {
			return base.NavPage{HeaderHidden: true, Style: core.Style{PointerEvents: core.PointerEventsBoxNone}}
		}
		// The image viewer covers the page: iOS's edge swipe, which goes to the
		// stack before any handler, must not pop the page under it.
		viewing := func() bool { return s.a.viewing.Get() != nil }
		pageVisible.Provide(cx, func() bool { return depth() == s.nav.Depth() })
		// Pages are centered in a wide pane.
		content := core.View{Style: fill.Merge(core.Style{Width: core.Pct(100)}), StyleFunc: func() core.Style {
			return core.Style{MaxWidth: core.Pt(layerMaxWidth(s.cx, r.kind))}
		}, Children: []core.Node{page(cx, r)}}
		screen := base.NavPage{HeaderHidden: true, Class: "bg-background", NoPopOnSwipeFunc: viewing,
			Style: core.Style{AlignItems: core.AlignCenter}, Children: []core.Node{pageInputSurface(), content}}
		if r.kind == routeQRScanner {
			screen.Class = "bg-black"
			screen.StatusBar.Foreground = core.StatusBarLight
		}
		return screen
	})
}

// emptyPane is the pages' pane of an expanded window while no page is open.
func emptyPane() core.Node {
	return column(fillAbs.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 16}), "bg-background",
		icon(&symbols.Explore, 48, "text-outline"),
		label("选择内容后在这里查看", textSecondary, 400, "text-on-surface-variant"))
}

// under is a layer of the app's own stack: the shell or a page, which
// shifts and dims while covered and takes no touches then; ref and scrim name
// it and its dimming for a back gesture to move. place, when not nil, is
// where the layer is while not covered. Pages are centered in a wide pane.
func (s *pageStack) under(ref, scrim *core.Ref, covered func() bool, content core.Node, kind string, place func() core.Style) core.Node {
	android := s.cx.Env().OS() == core.OSAndroid
	// Block input immediately, but start both translations and the scrim
	// together once the new page has been placed offscreen.
	motion := func(isCovered bool) (shifted, hidden bool, transition core.Transition) {
		if !isCovered {
			return false, false, s.moving()
		}
		if entry := s.entering.Get(); entry.from == ref {
			if !entry.to.shown.Get() {
				// Finish any interrupted slide before starting the next one.
				return false, false, core.Transition{}
			}
			return true, false, s.moving()
		}
		return true, s.peeking.Get() != ref, core.Transition{}
	}
	var surface core.Node
	if place != nil {
		// A covered page can still contain views that opt into pointer events.
		// Claim the foreground page's empty space before UIKit can hit those views.
		surface = core.Show{When: func() bool { return !covered() }, Then: func(*core.Scope) core.Node {
			return pageInputSurface()
		}}
	}
	return core.View{
		Ref:   ref,
		Class: "bg-background",
		Style: fillAbs.Merge(core.Style{Overflow: core.Hidden, AlignItems: core.AlignCenter}),
		StyleFunc: func() core.Style {
			isCovered := covered()
			shifted, hidden, transition := motion(isCovered)
			var st core.Style
			if isCovered {
				st.PointerEvents = core.PointerEventsNone
				if shifted {
					st.Transform.TranslateXPercent = shellShift
				}
				if hidden {
					st.Visibility = core.VisibilityHidden
				}
			} else if place != nil {
				st = place()
			}
			st.Transition = transition
			return st
		},
		Children: []core.Node{
			surface,
			core.View{Style: fill.Merge(core.Style{Width: core.Pct(100)}), StyleFunc: func() core.Style {
				return core.Style{MaxWidth: core.Pt(layerMaxWidth(s.cx, kind))}
			}, Children: []core.Node{content}},
			core.View{
				Ref:   scrim,
				Class: "bg-black/10",
				Style: fillAbs.Merge(core.Style{PointerEvents: core.PointerEventsNone}),
				StyleFunc: func() core.Style {
					dimmed, _, transition := motion(covered())
					style := core.Style{Opacity: core.Alpha(shown(dimmed)), Transition: transition}
					// Android's text-selection hit test still sees fully transparent views.
					if android && !dimmed && !s.transitioning.Get() {
						style.Display = core.DisplayNone
					}
					return style
				},
			},
		},
	}
}

func shown(on bool) float32 {
	if on {
		return 1
	}
	return 0
}
