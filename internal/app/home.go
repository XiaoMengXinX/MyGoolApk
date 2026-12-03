package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// topBarHeight is the Material 3 small top app bar, as Google Play draws it.
const topBarHeight core.Points = 56

// topBar is the strip above a page: it keeps clear of the status bar and
// holds a 56dp row.
func (a *App) topBar(content ...core.Node) core.Node {
	return a.underStatusBar(
		row(core.Style{Height: core.Pt(topBarHeight), Padding: core.Edges{Right: 4, Left: 16}, Gap: 8, AlignItems: core.AlignCenter}, "", content...))
}

// iconAction is a 48dp icon button of a top bar.
func iconAction(glyph *symbol, name string, fn func()) core.View {
	return iconButton(glyph, name, "text-on-surface-variant", fn)
}

// backAction is the way back that leads a top bar, in on-surface as Material
// 3 draws a bar's navigation icon.
func backAction(fn func()) core.View {
	return iconButton(&symbols.Back, "返回", "text-on-surface", fn)
}

func iconButton(glyph *symbol, name, class string, fn func()) core.View {
	return iconButtonFace(name, fn, icon(glyph, 24, class))
}

func iconButtonFace(name string, fn func(), face core.Node) core.View {
	return tap(name, fn, core.Style{Width: core.Pt(48), Height: core.Pt(48), CornerRadius: 24, AlignItems: core.AlignCenter,
		JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden}, "", face)
}

func (a *App) homePage(cx *core.Scope) core.Node {
	channels := a.channels
	return column(fill, "bg-background",
		a.homeTopBar(cx),
		core.Dynamic(func(cx *core.Scope) core.Node {
			g := a.home.Get()
			g.trailing = iconAction(&symbols.Tune, "全部频道", channels.openPicker)
			return g.view(cx, a.topics.view)
		}),
		channels.view(),
	)
}

func (a *App) homeTopBar(cx *core.Scope) core.Node {
	return a.topBar(
		tap("账号", func() { a.tab.Set(3) }, core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 20, AlignItems: core.AlignCenter,
			JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden}, "", a.accountAvatar(cx, 32)),
		tap("搜索", a.openSearch, fill.Merge(core.Style{Direction: core.Row, Height: core.Pt(48), CornerRadius: 24, Padding: core.Symmetric(0, 16),
			Gap: 12, AlignItems: core.AlignCenter, Overflow: core.Hidden}), "bg-surface-container-high",
			icon(&symbols.Search, 24, "text-on-surface-variant"),
			core.Text{ContentFunc: a.searchPlaceholder, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textBody, 400)}),
		actionPopup(core.PlaceBottom, core.AlignEnd, "发帖",
			row(core.Style{Width: core.Pt(48), Height: core.Pt(48), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				"", icon(&symbols.Add, 24, "text-on-surface")),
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
	)
}

// pageHeader is the top bar of the digital and discovery pages.
func (a *App) rootTopBar(title string) core.Node {
	return a.topBar(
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

// screenBack is screen with a way back of the page's own.
func (a *App) screenBack(back func(), title func() string, trailing core.Node, body ...core.Node) core.Node {
	bar := []core.Node{
		backAction(back),
		core.Text{ContentFunc: title, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textTitle, 400))},
	}
	if trailing != nil {
		bar = append(bar, trailing)
	}
	// The bar takes surface-container while rows are under it, as Material
	// 3's on-scroll state of a top app bar.
	top := core.Dynamic(func(cx *core.Scope) core.Node {
		under := scrolledUnder.Use(cx)
		v := a.underStatusBar(
			row(core.Style{Height: core.Pt(topBarHeight), Padding: core.Edges{Right: 12, Left: 4}, Gap: 4, AlignItems: core.AlignCenter}, "", bar...)).(core.View)
		if under != nil {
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
