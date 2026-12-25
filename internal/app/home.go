package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// topBarHeight is the Material 3 small top app bar, as Google Play draws it.
const topBarHeight core.Points = 56
const phoneRootBarHeight core.Points = 48
const phoneSearchHeight core.Points = 40

func glassChannelGap(cx *core.Scope) core.Points {
	if cx.Env().Idiom() == core.IdiomPhone {
		return 10
	}
	return glassTabTop
}

func glassChannelBarHeight(cx *core.Scope) core.Points {
	if cx.Env().Idiom() == core.IdiomPhone {
		return scaledPillHeight(cx, 32, 40, 0)
	}
	return glassTopBarHeight
}

// topBar is the strip above a page: it keeps clear of the status bar and
// holds a 56dp row.
func (a *App) topBar(content ...core.Node) core.Node {
	return a.underStatusBar(
		row(core.Style{Height: core.Pt(topBarHeight), Padding: core.Edges{Right: 4, Left: 16}, Gap: 8, AlignItems: core.AlignCenter}, "", content...))
}

// iconAction is a 48dp icon button of a top bar, or a compact 40pt circular
// interactive Liquid Glass button on iOS.
func iconAction(glyph *symbol, name string, fn func()) core.View {
	return iconActionWithDisabled(glyph, name, fn, nil)
}

func iconActionWithDisabled(glyph *symbol, name string, fn func(), disabled func() bool) core.View {
	if glassUI {
		return glassCircleAction(glyph, name, "text-on-surface", fn, disabled)
	}
	v := iconButton(glyph, name, "text-on-surface-variant", fn)
	v.Disabled = disabled
	return v
}

// plainIconAction is an icon button without its own glass capsule, for controls
// already seated inside a Liquid Glass container (such as a search bar or toast).
func plainIconAction(glyph *symbol, name string, fn func()) core.View {
	return tap(name, fn, core.Style{Width: core.Pt(36), Height: core.Pt(36), CornerRadius: 18, AlignItems: core.AlignCenter,
		JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden}, "", icon(glyph, 20, "text-on-surface-variant"))
}

// backAction is the way back that leads a top bar, in on-surface as Material
// 3 draws a bar's navigation icon, or a circular Liquid Glass button on Apple platforms.
func backAction(fn func()) core.View {
	if glassUI {
		return glassCircleButton(&symbols.Back, "返回", "text-on-surface", fn)
	}
	return iconButton(&symbols.Back, "返回", "text-on-surface", fn)
}

func iconButton(glyph *symbol, name, class string, fn func()) core.View {
	if glassUI {
		return glassCircleButton(glyph, name, class, fn)
	}
	return iconButtonFace(name, fn, icon(glyph, 24, class))
}

func iconButtonFace(name string, fn func(), face core.Node) core.View {
	if glassUI {
		return glassCircleButtonFace(name, fn, face)
	}
	return tap(name, fn, core.Style{Width: core.Pt(48), Height: core.Pt(48), CornerRadius: 24, AlignItems: core.AlignCenter,
		JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden}, "", face)
}

func (a *App) homePage(cx *core.Scope) core.Node {
	channels := a.channels
	if isGlassUI(cx) {
		return core.View{
			Class: "bg-background",
			Style: fill,
			Children: []core.Node{
				core.Dynamic(func(cx *core.Scope) core.Node {
					g := a.home.Get()
					g.topBar = a.homeTopBar(cx)
					g.trailing = glassCircleButton(&symbols.Tune, "全部频道", "text-on-surface", channels.openPicker)
					return g.view(cx, a.topics.view)
				}),
				channels.view(),
			},
		}
	}
	return column(fill, "bg-background", a.rootTabs(cx, a.home, a.homeTopBar(cx)), channels.view())
}

func (a *App) rootTabs(cx *core.Scope, group *core.Signal[*tabGroup], top core.Node) core.Node {
	fixed := top
	var folding core.Node
	frosted := false
	if cx.Env().Idiom() == core.IdiomPhone {
		fixed, folding = a.underStatusBar(), top
		// Frosted, the lists run under the status bar and the head.
		if frosted = a.frostedBars(); frosted {
			fixed = nil
		}
	}
	return column(fill, "bg-background", fixed, core.Dynamic(func(cx *core.Scope) core.Node {
		if frosted {
			env := cx.Env()
			floatingTopInsetKey.Provide(cx, func() core.Points { return max(env.SafeArea().Top, 8) })
		}
		tabs := group.Get()
		tabs.head = folding
		tabs.foldOnScroll = folding != nil
		tabs.frosted = frosted
		tabs.clearHead = frosted
		if group == a.home {
			var header *headed
			tabs.bindHeader = func(h *headed) { header = h }
			tabs.trailing = iconAction(&symbols.Tune, "全部频道", func() {
				if header != nil {
					a.channels.folded = header.folds[header.shown.GetUntracked()].GetUntracked()
				}
				a.channels.openPicker()
			})
		}
		return tabs.view(cx, a.topics.view)
	}))
}

func (a *App) rootBarRow(children ...core.Node) core.Node {
	if a.cx.Env().Idiom() != core.IdiomPhone {
		return a.topBar(children...)
	}
	class := "bg-background"
	if a.frostedBars() {
		class = ""
	}
	return row(core.Style{Height: core.Pt(phoneRootBarHeight), Padding: core.Edges{Left: 16, Right: 4}, Gap: 8, AlignItems: core.AlignCenter}, class, children...)
}

// searchHint is the recommended search in the home bar, whose size stays:
// larger text that does not fit shrinks back towards its normal size before it
// is cut. Its line shrinks too, which AdjustsFontSizeToFit leaves as it is,
// with the text above the middle of the bar.
func (a *App) searchHint(cx *core.Scope, size core.Points) core.Node {
	room := core.NewSignal(cx, core.Points(0))
	return core.Text{ContentFunc: a.searchPlaceholder, MaxLines: 1, Class: "text-on-surface-variant", Style: fill,
		OnLayout: func(b core.Bounds) { room.Set(b.Size.Width) },
		StyleFunc: func() core.Style {
			s, scale := textStyle(size, 400), effectiveTextScale(cx)
			// textWidth is an estimate, so it keeps some room to spare.
			if need := textWidth(a.searchPlaceholder(), size*scale) * 1.05; scale > 1 && room.Get() > 0 && need > room.Get() {
				k := max(1/scale, room.Get()/need)
				s.FontSize, s.LineHeight = s.FontSize*k, s.LineHeight*k
			}
			return s
		}}
}

func (a *App) homeTopBar(cx *core.Scope) core.Node {
	if isGlassUI(cx) {
		env := a.cx.Env()
		searchStyle := fill.Merge(core.Style{
			Direction: core.Row, Height: core.Pt(40),
			Padding: core.Symmetric(0, 14), Gap: 8,
			CornerRadius: 20, BorderCurve: cornerCurve,
			AlignItems: core.AlignCenter, Overflow: core.Visible,
		})
		searchBtn := tap("搜索", a.openSearch, searchStyle, "",
			icon(&symbols.Search, 20, "text-on-surface-variant"),
			a.searchHint(cx, textSecondary))
		searchBtn.StyleFunc = func() core.Style { return glassSurfaceStyle(cx, 20, true) }
		account := glassCircleButtonFace("账号", func() { a.tab.Set(3) }, a.accountAvatar(cx, 32))
		if isIOSGlass(cx) {
			openAccount := func() { a.tab.Set(3) }
			a.ensureAccount()
			path := a.imageFile(cx, func() string { return a.account.profile.Get().Author.AvatarURL })
			account = nativeGlassControl("账号", glassCircleStyle, func(cx *core.Scope) nativeMenuButtonSpec {
				return nativeMenuButtonSpec{Icon: "person", ImagePath: path(), Ink: nativeGlassInk(cx, "text-on-surface")}
			}, nil, openAccount)
			searchBtn = nativeGlassControl("搜索", fill.Merge(core.Style{Height: core.Pt(40), Overflow: core.Visible}), func(cx *core.Scope) nativeMenuButtonSpec {
				return nativeMenuButtonSpec{Title: a.searchPlaceholder(), Icon: "magnifyingglass", Leading: true,
					FontSize: float64(textSecondary * effectiveTextScale(cx)), Ink: nativeGlassInk(cx, "text-on-surface-variant")}
			}, nil, a.openSearch)
		}
		return core.View{
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{FlexShrink: core.NoShrink},
			StyleFunc:     func() core.Style { return core.Style{Padding: core.Edges{Top: max(env.SafeArea().Top, 8)}} },
			Children: []core.Node{
				through(row(core.Style{Height: core.Pt(glassChannelBarHeight(cx)), Padding: core.Symmetric(0, 12), Gap: 10, AlignItems: core.AlignCenter}, "",
					account, searchBtn,
					actionPopup(core.PlaceBottom, core.AlignEnd, "发帖", menuIcon(&symbols.Add, "text-on-surface"),
						popupAction(&symbols.Comment, "发动态", a.openCompose),
						popupAction(&symbols.Article, "写图文", func() {
							if a.requireLogin() {
								a.push(routeComposeArticle, "")
							}
						}),
						popupAction(&symbols.Folder, "草稿箱", func() {
							if a.requireLogin() {
								a.push(routeComposeDrafts, "")
							}
						})),
				)),
			},
		}
	}
	account := tap("账号", func() { a.tab.Set(3) }, core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 20, AlignItems: core.AlignCenter,
		JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden}, "", a.accountAvatar(cx, 32))
	searchHeight := core.Points(48)
	phone := cx.Env().Idiom() == core.IdiomPhone
	if phone {
		searchHeight = phoneSearchHeight
	}
	search := tap("搜索", a.openSearch, fill.Merge(core.Style{Direction: core.Row, Height: core.Pt(searchHeight), CornerRadius: searchHeight / 2, Padding: core.Symmetric(0, 16),
		Gap: 12, AlignItems: core.AlignCenter, Overflow: core.Hidden}), "",
		icon(&symbols.Search, 24, "text-on-surface-variant"),
		a.searchHint(cx, textBody))
	search = fieldFill(cx, search, "surface-container-high", phone && a.frostedBars())
	compose := actionPopup(core.PlaceBottom, core.AlignEnd, "发帖", menuIcon(&symbols.Add, "text-on-surface"),
		popupAction(&symbols.Comment, "发动态", a.openCompose),
		popupAction(&symbols.Article, "写图文", func() {
			if a.requireLogin() {
				a.push(routeComposeArticle, "")
			}
		}),
		popupAction(&symbols.Folder, "草稿箱", func() {
			if a.requireLogin() {
				a.push(routeComposeDrafts, "")
			}
		}))
	return a.rootBarRow(account, search, compose)
}

// pageHeader is the top bar of the digital and discovery pages.
func (a *App) rootTopBar(title string) core.Node {
	if a.glass() {
		env := a.cx.Env()
		return core.View{
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{FlexShrink: core.NoShrink},
			StyleFunc:     func() core.Style { return core.Style{Padding: core.Edges{Top: max(env.SafeArea().Top, 8)}} },
			Children: []core.Node{
				through(row(core.Style{Height: core.Pt(glassChannelBarHeight(a.cx)), Padding: core.Edges{Left: 16, Right: 12}, Gap: 8, AlignItems: core.AlignCenter}, "",
					core.Text{Content: title, Class: "text-on-surface", Style: fill.Merge(core.Style{FontSize: zoomed(26), LineHeight: zoomed(32), FontWeight: 700})},
					glassCircleButton(&symbols.Search, "搜索", "text-on-surface", a.openSearch),
				)),
			},
		}
	}
	return a.rootBarRow(
		core.Text{Content: title, Class: "text-on-surface", Style: fill.Merge(textStyle(textTitle, 400))},
		iconAction(&symbols.Search, "搜索", a.openSearch),
	)
}

// underStatusBar is the strip at the top of a full-screen page, which keeps
// its children clear of the window's status bar. It reads the window's safe
// area itself: a screen pushed on the stack reports no inset at its top.
func (a *App) underStatusBar(children ...core.Node) core.Node {
	env := a.cx.Env()
	return core.View{Class: "bg-background", Style: core.Style{FlexShrink: core.NoShrink},
		// A desktop's window has no status bar: the bar keeps 8dp from the title
		// bar, which the 56dp row's 4dp alone leaves too close.
		StyleFunc: func() core.Style { return core.Style{Padding: core.Edges{Top: max(env.SafeArea().Top, 8)}} },
		Children:  children}
}

func titled(s string) func() string { return func() string { return s } }

// screen is a page pushed over the destinations: a small top app bar with
// the way back, the title and what trails it, over body. The bar is the
// app's, 56dp high as Google Play's is, so every page has the same one.
func (a *App) screen(title func() string, trailing core.Node, body ...core.Node) core.Node {
	return a.screenBack(func() { a.nav.Pop() }, title, trailing, body...)
}

// glassScreen is a pushed page whose top bar floats over the scrolling body:
// Liquid Glass on Apple platforms, the frost on Android 12+ with frosted bars.
// Elsewhere it behaves as screen does. body builds the page in the scope that
// knows the bar's height, so lists start below the bar.
func (a *App) glassScreen(cx *core.Scope, title func() string, trailing core.Node, body func(cx *core.Scope) core.Node, belowTitle ...core.Node) core.Node {
	return a.glassScreenHeading(cx, a.titleText(title), trailing, body, belowTitle...)
}

// glassScreenHeading is glassScreen with heading in place of a title, a node
// that fills the room between the way back and trailing.
func (a *App) glassScreenHeading(cx *core.Scope, heading, trailing core.Node, body func(cx *core.Scope) core.Node, belowTitle ...core.Node) core.Node {
	if !isGlassUI(cx) {
		if !a.frostedBars() {
			return a.screenBackHeading(func() { a.nav.Pop() }, heading, trailing, append(belowTitle, body(cx))...)
		}
		bar := a.pageHeadingBar(backAction(func() { a.nav.Pop() }), heading, trailing)
		bar.Class = ""
		var header core.Node = bar
		if len(belowTitle) > 0 {
			header = column(core.Style{FlexShrink: core.NoShrink}, "", append([]core.Node{bar}, belowTitle...)...)
		}
		return glassFloatingNavHeader(cx, header, body)
	}
	env := a.cx.Env()
	barItems := []core.Node{
		glassCircleButton(&symbols.Back, "返回", "text-on-surface", func() { a.nav.Pop() }),
		heading,
	}
	if trailing != nil {
		barItems = append(barItems, trailing)
	}
	var header core.Node = core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style:         core.Style{FlexShrink: core.NoShrink},
		StyleFunc:     func() core.Style { return core.Style{Padding: core.Edges{Top: max(env.SafeArea().Top, 8), Bottom: 6}} },
		Children: []core.Node{
			through(row(core.Style{Height: core.Pt(glassTopBarHeight), Padding: core.Symmetric(0, 12), Gap: 10, AlignItems: core.AlignCenter}, "", barItems...)),
		},
	}
	if len(belowTitle) > 0 {
		header = through(column(core.Style{FlexShrink: core.NoShrink}, "", append([]core.Node{header}, belowTitle...)...))
	}
	return glassFloatingNavHeader(cx, header, body)
}

// screenBack is screen with a way back of the page's own.
func (a *App) screenBack(back func(), title func() string, trailing core.Node, body ...core.Node) core.Node {
	return a.screenBackHeading(back, a.titleText(title), trailing, body...)
}

// titleText is the title of a page's top bar.
func (a *App) titleText(title func() string) core.Node {
	text := textStyle(textTitle, 400)
	if a.glass() {
		text = core.Style{FontSize: zoomed(18), LineHeight: zoomed(24), FontWeight: 600}
	}
	return core.Text{ContentFunc: title, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(text)}
}

func (a *App) screenBackHeading(back func(), heading, trailing core.Node, body ...core.Node) core.Node {
	// The bar takes surface-container while rows are under it, as Material
	// 3's on-scroll state of a top app bar.
	top := core.Dynamic(func(cx *core.Scope) core.Node {
		v := a.pageHeadingBar(backAction(back), heading, trailing)
		under := scrolledUnder.Use(cx)
		if under != nil && !a.glass() {
			v.Style.Transition = core.Transition{Duration: 200 * time.Millisecond, Easing: emphasized, Properties: core.TransitionBackground}
			v.Class, v.ClassFunc = "", func() string {
				if under.Get() {
					return "bg-surface-container"
				}
				return "bg-background"
			}
		}
		return v
	})
	return column(fill, "bg-background", append([]core.Node{top}, body...)...)
}

func (a *App) pageTitleBar(leading core.Node, title func() string, trailing core.Node) core.View {
	return a.pageHeadingBar(leading, a.titleText(title), trailing)
}

func (a *App) pageHeadingBar(leading, heading, trailing core.Node) core.View {
	bar := core.Style{Height: core.Pt(topBarHeight), Padding: core.Edges{Right: 12, Left: 4}, Gap: 4, AlignItems: core.AlignCenter}
	glass := a.glass()
	if glass {
		bar.Height, bar.Padding.Left, bar.Gap = core.Pt(glassTopBarHeight), glassBarGutter, 10
	}
	top := a.underStatusBar(row(bar, "", leading, heading, trailing)).(core.View)
	if glass {
		inset := top.StyleFunc
		top.StyleFunc = func() core.Style {
			style := inset()
			style.Padding.Bottom = 4
			return style
		}
	}
	return top
}
