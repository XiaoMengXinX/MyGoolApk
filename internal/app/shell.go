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

// navBarHeight is the height of the navigation bar above the system's:
// the 64dp Google Play draws, with a 56x32 indicator. On iOS the bar sits
// over the home indicator's 34 points, as the system's tab bar does, and
// keeps to 54, near the system's 49.
const navBarHeight, navBarHeightIOS core.Points = 64, 54
const navIndicatorHeight core.Points = 32

// navBar is the height of the navigation bar on this platform, and the
// room above its indicator and below it, over its label.
func (a *App) navBar() (height, top, gap core.Points) {
	height, top, gap = navBarHeight, 6, 4
	if a.cx.Env().OS() == core.OSIOS {
		height, top, gap = navBarHeightIOS, 4, 2
	}
	return scaledPillHeight(a.cx, lineHeight(textCaption), height, top+navIndicatorHeight+gap), top, gap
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

// shell is the app's four top-level destinations over a navigation bar.
// A destination is built when first selected, or at launch when eager, and
// kept while others show.
func (a *App) shell(cx *core.Scope, dests []destination) core.Node {
	env := cx.Env()
	useIOSBar := isIOSGlass(cx)
	useMacGlass := isMacGlass(cx)
	useGlassShell := useIOSBar || useMacGlass
	tabBarHeight := core.NewSignal(cx, core.Points(83))
	if useGlassShell {
		floatingTabInsetKey.Provide(cx, func() core.Points {
			if a.wide() || env.KeyboardHeight() > 0 {
				return 0
			}
			if useMacGlass {
				return 76
			}
			return tabBarHeight.Get()
		})
	}
	sections := make([]core.Node, len(dests))
	for i, d := range dests {
		i, d := i, d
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
					Then: d.content,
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
			Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0), Transition: fadeThrough},
			StyleFunc: func() core.Style {
				var s core.Style
				if on() {
					s = core.Style{Opacity: core.Alpha(1)}
				} else {
					s = core.Style{Opacity: core.Alpha(0), PointerEvents: core.PointerEventsNone, Transform: core.Transform{Scale: 0.96}}
				}
				if away.Get() && !on() {
					s.Left, s.Right = core.Pct(100), core.Pct(-100)
				} else {
					s.Left, s.Right = core.Pt(0), core.Pt(0)
				}
				return s
			},
			OnTransitionEnd: func() { away.Set(!on()) },
			Children: []core.Node{core.Show{
				When: func() bool { seen = seen || on(); return seen },
				Then: d.content,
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
	if useMacGlass {
		dock := core.Show{
			When: func() bool { return !a.wide() },
			Then: func(cx *core.Scope) core.Node { return a.glassBottomDock(cx, dests) },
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
	return column(fill, "bg-background",
		core.View{Style: fill, Children: sections},
		core.Show{When: func() bool { return !a.wide() }, Then: func(*core.Scope) core.Node {
			return row(core.Style{Padding: core.Symmetric(0, 8), FlexShrink: core.NoShrink, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, "bg-surface-container",
				core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1}, StyleFunc: func() core.Style {
					height, _, _ := a.navBar()
					return core.Style{Height: core.Pt(height)}
				}, Role: core.RoleTabList, Label: "酷安", Children: items})
		}},
	)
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
		Class:         "bg-on-surface/10",
		Style: core.Style{
			Position: core.Absolute, Top: core.Pt(padY), Left: core.Pt(padX), Right: core.Pt(padX),
			Height: core.Pt(itemH), CornerRadius: 16, BorderCurve: core.BorderCurveContinuous,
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
				Height: core.Pt(itemH), CornerRadius: 16, BorderCurve: core.BorderCurveContinuous,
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
			Width: core.Pt(68), CornerRadius: 22, BorderCurve: core.BorderCurveContinuous,
			Padding: core.Symmetric(padY, padX), Gap: itemGap, Overflow: core.Hidden,
		},
		StyleFunc: func() core.Style { return glassSurfaceStyle(cx, 22, false) },
		Children:  append([]core.Node{indicator}, items...),
	}
	return core.View{
		Class: "bg-background",
		Style: core.Style{
			Width: core.Pt(railWidth), FlexShrink: core.NoShrink,
			JustifyContent: core.JustifyStart,
			Padding:        core.Edges{Top: 10, Left: 10, Bottom: 10, Right: 2},
			PaddingEnv:     core.EnvEdges{Top: core.EnvSafeArea, Left: core.EnvSafeArea, Bottom: core.EnvSafeArea},
		},
		Children: []core.Node{capsule},
	}
}

// glassBottomDock renders a centered fixed-width floating Liquid Glass bottom
// dock capsule when a macOS window is resized narrow (compact size class).
// Keeping the capsule width fixed avoids NSGlassEffectView reallocation during
// live window resizing and matches macOS's centered floating dock aesthetic.
func (a *App) glassBottomDock(cx *core.Scope, dests []destination) core.Node {
	const dockWidth core.Points = 336
	n := len(dests)
	seg := float64(dockWidth-8) / float64(max(n, 1))
	pillX := core.NewAnimatedValue(cx, float64(a.tab.GetUntracked())*seg)
	lastTab := a.tab.GetUntracked()
	cx.Effect(func() {
		idx := a.tab.Get()
		if n == 0 {
			return
		}
		target := float64(idx) * seg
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
	indicator := core.View{
		PointerEvents: core.PointerEventsNone,
		Class:         "bg-on-surface/10",
		Style: core.Style{
			Position: core.Absolute, Top: core.Pt(4), Bottom: core.Pt(4), Left: core.Pt(4),
			Width: core.Pt(core.Points(seg)), CornerRadius: 22, BorderCurve: core.BorderCurveContinuous,
			Animated: &core.AnimatedStyle{TranslateX: pillX},
		},
	}
	items := make([]core.Node, n)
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
				FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pct(100),
				Gap: 2, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				CornerRadius: 22, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden,
			},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(32), Height: core.Pt(24), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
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
			Direction: core.Row, Width: core.Pt(dockWidth), MaxWidth: core.Pct(100), Height: core.Pt(56),
			CornerRadius: 26, BorderCurve: core.BorderCurveContinuous,
			Padding: core.Symmetric(0, 4), Overflow: core.Hidden,
		},
		StyleFunc: func() core.Style { return glassSurfaceStyle(cx, 26, false) },
		Children:  append([]core.Node{indicator}, items...),
	}
	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position: core.Absolute, Left: core.Pt(12), Right: core.Pt(12), Bottom: core.Pt(12),
			AlignItems: core.AlignCenter,
		},
		Children: []core.Node{capsule},
	}
}

// navItem is a destination of the bar or the rail: its icon in a 56x32 pill
// that grows from the center when the destination is selected, over its
// label.
func (a *App) navItem(i int, d destination, rail bool) core.Node {
	_, top, gap := a.navBar()
	size := core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pct(100)}
	if rail {
		top, gap = 0, 4
		size = core.Style{Width: core.Pt(railWidth)}
	}
	on := func() bool { return a.tab.Get() == i }
	selected := core.NewMemo(a.cx, on)
	pill := core.View{
		Class: "bg-secondary-container",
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
			return icon(d.filled, 24, "text-on-secondary-container")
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
