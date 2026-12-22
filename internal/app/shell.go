package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/mobile"

	"app/internal/diaglog"
)

// The shell animates as Material 3 asks: a section fades through when the
// destination changes, and the bar's indicator grows from its center.
var (
	// emphasized is Material 3's emphasized decelerate curve.
	emphasized  = core.Curve{X1: 0.05, Y1: 0.7, X2: 0.1, Y2: 1}
	fadeThrough = core.Transition{Duration: 250 * time.Millisecond, Easing: emphasized, Properties: core.TransitionOpacity | core.TransitionTransform}
)

const navIndicatorHeight core.Points = 32

func (a *App) navBarMetrics() (minHeight, top, gap core.Points) {
	if a.cx.Env().OS() == core.OSIOS {
		return 54, 4, 2
	}
	return 64, 6, 4
}

func (a *App) bottomBarStyle() core.Style {
	return core.Style{Height: core.Pt(a.bottomBarHeight())}
}

// bottomBarHeight is a bottom bar's above the safe area, the navigation
// bar's and a post's.
func (a *App) bottomBarHeight() core.Points {
	minHeight, top, gap := a.navBarMetrics()
	return scaledPillHeight(a.cx, lineHeight(textCaption), minHeight, top+navIndicatorHeight+gap)
}

type destination struct {
	title           string
	sfSymbol        string
	outline, filled *symbol
	content         func(cx *core.Scope) core.Node
	// unread counts what waits behind the destination, nil for none.
	unread func() int
	// eager builds the destination at launch, so that its content has
	// loaded by the time it is first selected.
	eager bool
}

var setNavBarHidden = core.NewKey[func(bool)]("set-nav-bar-hidden", nil)

// navBarPageShown says whether the page around is the one in sight among
// pages that swipe sideways.
var navBarPageShown = core.NewKey[func() bool]("nav-bar-page-shown", func() bool { return true })

// navBarScroll hides the navigation bar as the reader drags a list up and
// shows it as they drag it down. ready holds a move back until the head over
// the list has folded or unfolded. With list, the bar also returns where no
// drag down is left to bring it back: at the list's top, or in one that fits.
func navBarScroll(cx *core.Scope, list *core.Ref, report func(core.ScrollEvent), ready func(bool) bool) (start, move, end func(core.ScrollEvent)) {
	hide := setNavBarHidden.Use(cx)
	if hide == nil {
		return nil, report, nil
	}
	if list != nil {
		shown := navBarPageShown.Use(cx)
		var at core.ScrollEvent
		settle := func() {
			fits := at.ContentSize.Height <= at.Size.Height+0.5
			atTop := at.Offset.Y <= 0 && (ready == nil || ready(false))
			if at.Size.Height > 0 && (fits || atTop) && core.Untracked(cx, shown) {
				hide(false)
			}
		}
		cx.WatchScroll(func() *core.Ref { return list }, func(event core.ScrollEvent) {
			at = event
			settle()
		})
		cx.Effect(func() {
			if shown() {
				cx.Post(settle)
			}
		})
	}
	var previous core.Points
	var active bool
	start = func(event core.ScrollEvent) {
		previous, active = max(0, event.Offset.Y), true
	}
	move = func(event core.ScrollEvent) {
		if report != nil {
			report(event)
		}
		if !active || event.Stale {
			return
		}
		offset := max(0, event.Offset.Y)
		up := offset > previous
		if offset != previous && (ready == nil || ready(up)) {
			hide(up)
		}
		previous = offset
	}
	end = func(core.ScrollEvent) { active = false }
	return
}

func navBarScroller(cx *core.Scope, scroll core.Scroll) core.Scroll {
	scroll.OnScrollDragStart, scroll.OnScroll, scroll.OnScrollEnd = navBarScroll(cx, scroll.Ref, scroll.OnScroll, nil)
	return scroll
}

func slidingNavBar(cx *core.Scope, bar core.View, hidden *core.Signal[bool]) core.View {
	if hidden == nil {
		return bar
	}
	surface := bar.StyleFunc
	bar.AccessibilityElementsHidden = hidden.Get
	bar.StyleFunc = func() core.Style {
		var style core.Style
		if surface != nil {
			style = surface()
		}
		if !cx.Env().ReduceMotion() {
			style.Transition = core.Transition{Duration: 200 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionTransform}
		}
		if hidden.Get() {
			style.Transform.TranslateYPercent = 100
			if floatingUI {
				style.Transform.TranslateY = floatingBarMargin
			}
			style.PointerEvents = core.PointerEventsNone
		}
		return style
	}
	return bar
}

// shell is the app's four top-level destinations over a navigation bar.
// A destination is built when first selected, or at launch when eager, and
// kept while others show.
func (a *App) shell(cx *core.Scope, dests []destination) core.Node {
	env := cx.Env()
	useIOSBar := isIOSGlass(cx)
	useMacGlass := isMacGlass(cx)
	useGlassShell := useIOSBar || useMacGlass
	var dockLook *dockLook
	switch {
	case useMacGlass:
		dockLook = macGlassDock(cx)
	case env.OS() == core.OSAndroid && a.floatingNavBar.GetUntracked():
		dockLook = a.androidFloatingDock(cx)
	}
	// Frosted, the docked bar lies over the destinations too.
	frostedBar := !useGlassShell && dockLook == nil && a.frostedBars()
	var hidden *core.Signal[bool]
	if env.OS() == core.OSAndroid && a.autoHideNavBar.GetUntracked() {
		hidden = core.NewSignal(cx, false)
		cx.Effect(func() {
			a.tab.Get()
			a.wide()
			hidden.Set(false)
		})
	}
	overlayBar := frostedBar || hidden != nil
	tabBarHeight := core.NewSignal(cx, core.Points(83))
	if useIOSBar || dockLook != nil || overlayBar {
		floatingTabInsetKey.Provide(cx, func() core.Points {
			if a.wide() || env.KeyboardHeight() > 0 {
				return 0
			}
			switch {
			case dockLook != nil:
				return dockLook.inset()
			case overlayBar:
				return a.bottomBarHeight() + env.SafeArea().Bottom
			}
			return tabBarHeight.Get()
		})
	}
	sections := make([]core.Node, len(dests))
	for i, d := range dests {
		i, d := i, d
		content := func(cx *core.Scope) core.Node {
			scrollPage.Provide(cx, pick(i, "home", "digital", "discovery", "account"))
			if hidden != nil {
				setNavBarHidden.Provide(cx, func(hide bool) {
					if a.tab.GetUntracked() == i && a.size.GetUntracked() == compact {
						hidden.Set(hide)
					}
				})
			}
			return d.content(cx)
		}
		seen := d.eager
		on := func() bool { return a.tab.Get() == i }
		if useGlassShell {
			// Native Apple tab switches are immediate; animating an ancestor
			// through Opacity 0 / Scale 0.96 causes iOS/macOS Liquid Glass
			// subviews to intermittently drop their glass backdrop.
			sections[i] = core.View{
				Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0)},
				StyleFunc: func() core.Style {
					if on() {
						return core.Style{Left: core.Pt(0), Right: core.Pt(0)}
					}
					return core.Style{Left: core.Pct(100), Right: core.Pct(-100), PointerEvents: core.PointerEventsNone}
				},
				AccessibilityElementsHidden: func() bool { return !on() },
				Children: []core.Node{core.Show{
					When: func() bool { seen = seen || on(); return seen },
					Then: content,
				}},
			}
			continue
		}
		// away is set once a destination has faded out: it then waits a
		// screen to the right, where no touch reaches it. Faded out in place,
		// Android still gave the sideways drags over the shown destination to
		// the tabs of a later one (the discovery's over the home's).
		away := core.NewSignal(cx, a.tab.GetUntracked() != i)
		sections[i] = core.View{
			Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0)},
			StyleFunc: func() core.Style {
				var s core.Style
				if on() {
					s = core.Style{Opacity: core.Alpha(1)}
				} else {
					s = core.Style{Opacity: core.Alpha(0), PointerEvents: core.PointerEventsNone, Transform: core.Transform{Scale: 0.96}}
				}
				if away.Get() && !on() {
					// Hidden, a destination stays out of the frames drawn,
					// and out of the backdrops a frosted bar blurs.
					s.Left, s.Right, s.Visibility = core.Pct(100), core.Pct(-100), core.VisibilityHidden
				} else {
					s.Left, s.Right = core.Pt(0), core.Pt(0)
					s.Transition = fadeThrough
				}
				return s
			},
			OnTransitionEnd: func() { away.Set(!on()) },
			Children: []core.Node{core.Show{
				When: func() bool { seen = seen || on(); return seen },
				Then: content,
			}},
		}
	}
	if useIOSBar {
		nativeBar := core.Show{
			When: func() bool { return !a.wide() },
			Then: func(*core.Scope) core.Node {
				return core.View{
					OnLayout: func(b core.Bounds) {
						if b.Size.Height > 0 && absPoints(b.Size.Height-tabBarHeight.GetUntracked()) >= 0.5 {
							tabBarHeight.Set(b.Size.Height)
						}
					},
					StyleFunc: func() core.Style {
						st := core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)}
						if env.KeyboardHeight() > 0 {
							st.Display = core.DisplayNone
						}
						return st
					},
					Children: []core.Node{
						mobile.TabBar{
							TestID:   "tab-bar",
							Label:    "酷安",
							Selected: func() int { return a.tab.Get() },
							OnChange: func(i int) { a.selectDestination(i) },
							Style:    core.Style{FlexGrow: 1},
							ItemsFunc: func() []mobile.TabBarItem {
								list := make([]mobile.TabBarItem, len(dests))
								for i, d := range dests {
									it := mobile.TabBarItem{
										Title: d.title,
										Icon:  d.sfSymbol,
									}
									if d.outline != nil {
										it.SVG = d.outline.in(core.RGB(0xffffff))
									}
									if d.unread != nil {
										if n := d.unread(); n > 0 {
											it.Badge = mobile.TabBadge{Text: formatCount(n)}
										}
									}
									list[i] = it
								}
								return list
							},
						},
					},
				}
			},
		}
		return core.View{Class: "bg-background", Style: fill, Children: []core.Node{
			core.View{Style: fill, Children: sections},
			nativeBar,
		}}
	}
	if dockLook != nil {
		dock := core.Show{
			When: func() bool { return !a.wide() && env.KeyboardHeight() == 0 },
			Then: func(cx *core.Scope) core.Node { return slidingNavBar(cx, a.floatingDock(cx, dests, dockLook), hidden) },
		}
		return core.View{Class: "bg-background", Style: fill, Children: []core.Node{
			core.View{Style: fill, Children: sections},
			dock,
		}}
	}
	items := make([]core.Node, len(dests))
	for i, d := range dests {
		items[i] = a.navItem(i, d, false)
	}
	bar := func(*core.Scope) core.Node {
		v := row(core.Style{Padding: core.Symmetric(0, 8), FlexShrink: core.NoShrink, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, "bg-surface-container",
			core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1}, StyleFunc: a.bottomBarStyle,
				Role: core.RoleTabList, Label: "酷安", Children: items}).(core.View)
		if frostedBar {
			v.Class = ""
		}
		if overlayBar {
			v.Style.Position, v.Style.Left, v.Style.Right, v.Style.Bottom = core.Absolute, core.Pt(0), core.Pt(0), core.Pt(0)
			v.StyleFunc = func() core.Style {
				var st core.Style
				if frostedBar {
					st = frostedSurface(cx, "surface-container")
				}
				if env.KeyboardHeight() > 0 {
					st.Display = core.DisplayNone
				}
				return st
			}
		}
		return slidingNavBar(cx, v, hidden)
	}
	shown := core.Show{When: func() bool { return !a.wide() }, Then: bar}
	if overlayBar {
		return core.View{Class: "bg-background", Style: fill, Children: []core.Node{core.View{Style: fill, Children: sections}, shown}}
	}
	return column(fill, "bg-background", core.View{Style: fill, Children: sections}, shown)
}

// rail is Material 3's navigation rail, or a floating Liquid Glass sidebar
// capsule on macOS / iPadOS Liquid Glass.
func (a *App) rail(dests []destination) core.Node {
	if a.glass() {
		return core.Func(func(cx *core.Scope) core.Node {
			return a.glassRail(cx, dests)
		})
	}
	items := make([]core.Node, len(dests))
	for i, d := range dests {
		items[i] = a.navItem(i, d, true)
	}
	return core.View{
		Role: core.RoleTabList, Label: "酷安", Class: "bg-surface-container",
		// Its items are railWidth wide; the safe area at its side widens it.
		Style: core.Style{FlexShrink: core.NoShrink, Padding: core.Edges{Top: 16}, Gap: 12, AlignItems: core.AlignCenter,
			PaddingEnv: core.EnvEdges{Top: core.EnvSafeArea, Left: core.EnvSafeArea, Bottom: core.EnvSafeArea}},
		Children: items,
	}
}

func (a *App) glassRail(cx *core.Scope, dests []destination) core.Node {
	const itemH, itemGap, padY, padX core.Points = 56, 6, 10, 6
	const pitch = float64(itemH + itemGap)
	pillY := core.NewAnimatedValue(cx, float64(a.tab.GetUntracked())*pitch)
	inited := false
	cx.Effect(func() {
		target := float64(a.tab.Get()) * pitch
		if !inited || cx.Env().ReduceMotion() {
			inited = true
			pillY.Set(target)
			return
		}
		cx.StartAnimation(core.Spring(pillY, target, core.SpringConfig{
			Stiffness: 420, Damping: 32, Mass: 1,
		}), nil)
	})
	indicator := core.View{
		PointerEvents: core.PointerEventsNone,
		Class:         "bg-primary/16",
		Style: core.Style{
			Position: core.Absolute, Top: core.Pt(padY), Left: core.Pt(padX), Right: core.Pt(padX),
			Height: core.Pt(itemH), CornerRadius: 16, BorderCurve: cornerCurve,
			Animated: &core.AnimatedStyle{TranslateY: pillY},
		},
	}
	items := make([]core.Node, len(dests))
	for i, d := range dests {
		i, d := i, d
		on := func() bool { return a.tab.Get() == i }
		selected := core.NewMemo(cx, on)
		glyph := core.Dynamic(func(*core.Scope) core.Node {
			if selected.Get() {
				return icon(d.filled, 22, "text-primary")
			}
			return icon(d.outline, 22, "text-on-surface-variant")
		})
		items[i] = pressable(core.View{
			Role: core.RoleTab, Label: d.title,
			OnPress: func(core.PressEvent) { a.selectDestination(i) },
			Style: core.Style{
				Height: core.Pt(itemH), CornerRadius: 16, BorderCurve: cornerCurve,
				Gap: 3, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
			},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(36), Height: core.Pt(26), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
					Children: []core.Node{glyph,
						core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(-2), Right: core.Pt(-2)}, PointerEvents: core.PointerEventsNone,
							Children: []core.Node{badge(func() int {
								if d.unread == nil {
									return 0
								}
								return d.unread()
							})}}}},
				core.Text{Content: d.title, MaxLines: 1, Style: textStyle(textCaption, 500), ClassFunc: func() string {
					if on() {
						return "text-primary"
					}
					return "text-on-surface-variant"
				}},
			},
		})
	}
	capsule := core.View{
		Role: core.RoleTabList, Label: "酷安",
		Style: core.Style{
			Width: core.Pt(68), CornerRadius: 22, BorderCurve: cornerCurve,
			Padding: core.Symmetric(padY, padX), Gap: itemGap, Overflow: core.Hidden,
		},
		StyleFunc: func() core.Style { return glassSurfaceStyle(cx, 22, false) },
		Children:  append([]core.Node{indicator}, items...),
	}
	return core.View{
		Class: "bg-background",
		Style: core.Style{
			FlexShrink: core.NoShrink, JustifyContent: core.JustifyStart,
			Padding:    core.Edges{Top: 10, Left: 10, Bottom: 10, Right: 2},
			PaddingEnv: core.EnvEdges{Top: core.EnvSafeArea, Left: core.EnvSafeArea, Bottom: core.EnvSafeArea},
		},
		StyleFunc: func() core.Style { return core.Style{Width: core.Pt(railSpace(cx))} },
		Children:  []core.Node{capsule},
	}
}

// dockLook is how a floating bottom dock draws: the fixed-width Liquid Glass
// capsule of a narrow macOS window, or Android's floating bar.
type dockLook struct {
	width, height, radius core.Points
	// margin is the dock's distance from the window's bottom, over the
	// bottom safe area when safeArea is set.
	margin   core.Points
	safeArea bool
	iconSize core.Points
	// item gives a destination its press feedback.
	item    func(core.View) core.View
	surface func() core.Style
	indicatorClass,
	selectedText, selectedIcon string
	// inset is the room a destination's last row leaves below it.
	inset func() core.Points
}

// macGlassDock keeps its width fixed, which avoids reallocating the
// NSGlassEffectView during a live window resize.
func macGlassDock(cx *core.Scope) *dockLook {
	return &dockLook{
		width: 336, height: 56, radius: 26, margin: 12, iconSize: 22, item: pressable,
		surface:        func() core.Style { return glassSurfaceStyle(cx, 26, false) },
		indicatorClass: "bg-primary/16", selectedText: "text-primary", selectedIcon: "text-primary",
		inset: func() core.Points { return 76 },
	}
}

// floatingBarMargin is how far a floating bottom bar keeps from the window's
// sides and bottom.
const floatingBarMargin core.Points = 12

// androidFloatingDock is Material 3 Expressive's floating navigation bar:
// a pill over the destinations whose indicator slides between the items.
func (a *App) androidFloatingDock(cx *core.Scope) *dockLook {
	const margin = floatingBarMargin
	minHeight, top, gap := a.navBarMetrics()
	height := scaledPillHeight(cx, lineHeight(textCaption), minHeight, 2*top+navIndicatorHeight+gap)
	return &dockLook{
		// As on the docked bar, the indicator is the item's only feedback.
		width: 320, height: height, radius: height / 2, margin: margin, safeArea: true, iconSize: 24, item: pointing,
		surface:        func() core.Style { return floatingSurface(cx) },
		indicatorClass: "bg-secondary-container", selectedText: "text-on-secondary-container", selectedIcon: "text-on-secondary-container",
		inset: func() core.Points { return height + margin + cx.Env().SafeArea().Bottom },
	}
}

// floatingDock is a centered capsule over the bottom of the destinations
// in a compact window.
func (a *App) floatingDock(cx *core.Scope, dests []destination, look *dockLook) core.View {
	const pad core.Points = 4
	n := len(dests)
	// A window narrower than the dock and its margins narrows it, so the
	// indicator follows the width it is laid out at.
	width := core.NewSignal(cx, look.width)
	seg := func() float64 { return float64(width.Get()-2*pad) / float64(max(n, 1)) }
	pillX := core.NewAnimatedValue(cx, float64(a.tab.GetUntracked())*core.Untracked(cx, seg))
	lastTab := a.tab.GetUntracked()
	cx.Effect(func() {
		idx := a.tab.Get()
		if n == 0 {
			return
		}
		target := float64(idx) * seg()
		tabChanged := lastTab != idx
		lastTab = idx
		if !tabChanged || cx.Env().ReduceMotion() {
			pillX.Set(target)
			return
		}
		cx.StartAnimation(core.Spring(pillX, target, core.SpringConfig{
			Stiffness: 440, Damping: 33, Mass: 1,
		}), nil)
	})
	inner := look.radius - pad
	indicator := core.View{
		PointerEvents: core.PointerEventsNone,
		Class:         look.indicatorClass,
		Style: core.Style{
			Position: core.Absolute, Top: core.Pt(pad), Bottom: core.Pt(pad), Left: core.Pt(pad),
			CornerRadius: inner, BorderCurve: cornerCurve,
			Animated: &core.AnimatedStyle{TranslateX: pillX},
		},
		StyleFunc: func() core.Style { return core.Style{Width: core.Pt(core.Points(seg()))} },
	}
	items := make([]core.Node, n)
	for i, d := range dests {
		i, d := i, d
		on := func() bool { return a.tab.Get() == i }
		selected := core.NewMemo(cx, on)
		glyph := core.Dynamic(func(*core.Scope) core.Node {
			if selected.Get() {
				return icon(d.filled, look.iconSize, look.selectedIcon)
			}
			return icon(d.outline, look.iconSize, "text-on-surface-variant")
		})
		items[i] = look.item(core.View{
			Role: core.RoleTab, Label: d.title,
			OnPress: func(core.PressEvent) { a.selectDestination(i) },
			Style: core.Style{
				FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pct(100),
				Gap: 2, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				CornerRadius: inner, BorderCurve: cornerCurve, Overflow: core.Hidden,
			},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(look.iconSize + 10), Height: core.Pt(look.iconSize + 2), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
					Children: []core.Node{glyph,
						core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(-2), Right: core.Pt(-4)}, PointerEvents: core.PointerEventsNone,
							Children: []core.Node{badge(func() int {
								if d.unread == nil {
									return 0
								}
								return d.unread()
							})}}}},
				core.Text{Content: d.title, MaxLines: 1, Style: textStyle(textCaption, 500), ClassFunc: func() string {
					if on() {
						return look.selectedText
					}
					return "text-on-surface-variant"
				}},
			},
		})
	}
	capsule := core.View{
		Role: core.RoleTabList, Label: "酷安",
		Style: core.Style{
			Direction: core.Row, Width: core.Pt(look.width), MaxWidth: core.Pct(100), Height: core.Pt(look.height),
			CornerRadius: look.radius, BorderCurve: cornerCurve,
			Padding: core.Symmetric(0, pad), Overflow: core.Hidden,
		},
		StyleFunc: look.surface,
		OnLayout: func(b core.Bounds) {
			if w, d := b.Size.Width, b.Size.Width-width.GetUntracked(); w > 0 && (d >= 0.5 || d <= -0.5) {
				width.Set(w)
			}
		},
		Children: append([]core.Node{indicator}, items...),
	}
	place := core.Style{
		Position: core.Absolute, Left: core.Pt(look.margin), Right: core.Pt(look.margin), Bottom: core.Pt(look.margin),
		AlignItems: core.AlignCenter,
	}
	if look.safeArea {
		place.Bottom = core.Pt(0)
		place.Padding = core.Edges{Bottom: look.margin}
		place.PaddingEnv = core.EnvEdges{Bottom: core.EnvSafeArea}
	}
	return core.View{PointerEvents: core.PointerEventsBoxNone, Style: place, Children: []core.Node{capsule}}
}

// navItem is a destination of the bar or the rail: its icon in a 56x32 pill
// that grows from the center when the destination is selected, over its
// label.
func (a *App) navItem(i int, d destination, rail bool) core.Node {
	_, top, gap := a.navBarMetrics()
	size := core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pct(100)}
	if rail {
		top, gap = 0, 4
		size = core.Style{Width: core.Pt(railWidth)}
	}
	on := func() bool { return a.tab.Get() == i }
	selected := core.NewMemo(a.cx, on)
	pill := core.View{
		Class: "bg-primary-container",
		Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), CornerRadius: 16,
			Transition: fadeThrough},
		StyleFunc: func() core.Style {
			if on() {
				return core.Style{Opacity: core.Alpha(1), Transform: core.Transform{ScaleX: 1}}
			}
			return core.Style{Opacity: core.Alpha(0), Transform: core.Transform{ScaleX: 0.3}}
		},
	}
	glyph := core.Dynamic(func(cx *core.Scope) core.Node {
		if selected.Get() {
			return icon(d.filled, 24, "text-on-primary-container")
		}
		return icon(d.outline, 24, "text-on-surface-variant")
	})
	// The indicator is the item's only feedback.
	return pointing(core.View{
		Role: core.RoleTab, Label: d.title,
		OnPress: func(core.PressEvent) { a.selectDestination(i) },
		Style:   size.Merge(core.Style{Padding: core.Edges{Top: top}, Gap: gap, AlignItems: core.AlignCenter, Overflow: core.Hidden}),
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(56), Height: core.Pt(navIndicatorHeight), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{pill, glyph,
					// Let multi-digit badges extend beyond the indicator.
					core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(32), Right: core.Pt(-32), AlignItems: core.AlignStart},
						PointerEvents: core.PointerEventsNone,
						Children: []core.Node{badge(func() int {
							if d.unread == nil {
								return 0
							}
							return d.unread()
						})}}}},
			core.Text{Content: d.title, MaxLines: 1, Style: textStyle(textCaption, 500), ClassFunc: func() string {
				if on() {
					return "text-on-surface"
				}
				return "text-on-surface-variant"
			}},
		},
	})
}

// selectDestination shows destination i, or its first row when it is shown,
// or on a double press the tab it opens on. Pressing Home on Headline
// returns to its top and refreshes. The rail clears pages over a medium window.
func (a *App) selectDestination(i int) {
	if a.size.GetUntracked() == medium {
		a.nav.Clear()
	}
	now := time.Now()
	again := a.lastPress.dest == i && now.Sub(a.lastPress.at) < doublePress
	selected := a.tab.GetUntracked() == i
	g := a.destinationTabs(i)
	a.lastPress.dest, a.lastPress.at = i, now
	if selected {
		switch {
		case i == 0 && g != nil && g.tabs[g.selected.GetUntracked()].Kind == tabHeadline:
			a.lastPress.at = time.Time{}
			diaglog.Infof("nav: refresh headline on home press")
			g.refreshHeadline()
		case again && g != nil:
			g.home()
		case g != nil:
			g.scrollToTop()
		}
		return
	}
	a.tab.Set(i)
	a.refreshUnread()
}

// doublePress is how soon a second press on a destination of the bar makes
// a double press.
const doublePress = 350 * time.Millisecond

// refreshDestination loads the shown destination's list again.
func (a *App) refreshDestination() {
	if g := a.destinationTabs(a.tab.GetUntracked()); g != nil {
		g.refresh()
		return
	}
	a.refreshUnread()
}

// destinationTabs is the tabs of destination i, nil for one without.
func (a *App) destinationTabs(i int) *tabGroup {
	g := []*tabGroup{a.home.GetUntracked(), a.digital.GetUntracked(), a.discovery.GetUntracked()}
	if i < len(g) {
		return g[i]
	}
	return nil
}
