package app

import "github.com/nsgo-dev/nsgo/core"

// sizeClass is Material 3's window size class, by the window's width. A
// compact window is a phone's: a navigation bar, and pages over the
// destinations. A medium one moves the destinations to a navigation rail.
// An expanded one shows the destinations as a list pane and the pages beside
// them, as Material 3's list-detail layout does.
type sizeClass int

const (
	compact sizeClass = iota
	medium
	expanded
)

func classOf(width core.Points) sizeClass {
	switch {
	case width >= 840:
		return expanded
	case width >= 600:
		return medium
	}
	return compact
}

const (
	// railWidth is the navigation rail's.
	railWidth core.Points = 80
	// pageMaxWidth keeps a page's lines short enough to read in a wide pane.
	pageMaxWidth        core.Points = 760
	desktopPageMaxWidth core.Points = 960
	// Keep the list from reflowing with every pixel of a desktop window resize.
	desktopListWidth core.Points = 400
	// dialogWidth is the width of what a compact window shows as a bottom
	// sheet, shown as a dialog in a wider one.
	dialogWidth core.Points = 560
)

// listPaneWidth is the width of the destinations beside the pages in an
// expanded window, at most half of the room the two share (contentRoom).
func listPaneWidth(room core.Points) core.Points {
	return min(max(room*0.4, 360), 480, room/2)
}

// contentRoom is the width beside the rail, inside the window's safe area.
func contentRoom(cx *core.Scope) core.Points {
	return cx.Env().Window().Width - railWidth - cx.Env().SafeArea().Horizontal()
}

// railSpace is the room the rail takes at the window's left: its items are
// railWidth wide, beside the safe area at that side.
func railSpace(cx *core.Scope) core.Points {
	return railWidth + cx.Env().SafeArea().Left
}

func absPoints(x core.Points) core.Points {
	if x < 0 {
		return -x
	}
	return x
}

var multiColumn = core.NewKey[func() bool]("multi-column", func() bool { return false })

// newSize follows the window's size class. The wide layout keeps an expanded
// window to one pane, its content in columns.
func (a *App) newSize(cx *core.Scope) *core.Memo[sizeClass] {
	env := cx.Env()
	columns := core.NewMemo(cx, func() bool {
		return a.wideLayout.Get() && classOf(env.Window().Width) == expanded
	})
	multiColumn.Provide(cx, columns.Get)
	return core.NewMemo(cx, func() sizeClass {
		if columns.Get() {
			return medium
		}
		return classOf(env.Window().Width)
	})
}

// Topic and product lists share a three-column phone grid.
func gridColumns(cx *core.Scope, width *core.Signal[core.Points]) *core.Memo[int] {
	enabled := multiColumn.Use(cx)
	return core.NewMemo(cx, func() int {
		if enabled() {
			return max(3, int(width.Get()/(140*effectiveTextScale(cx))))
		}
		return 3
	})
}

const wideFeedMaxWidth = 2*cardInset + cardMaxCols*480 + (cardMaxCols-1)*staggerGap

// wideDetailMaxWidth bounds a post's page laid out in two columns.
const wideDetailMaxWidth core.Points = 1440

// Keep controls within reading distance while letting feeds use the
// available columns. The shell also contains the account page, which
// constrains its own width.
func layerMaxWidth(cx *core.Scope, kind string) core.Points {
	if multiColumn.Use(cx)() {
		switch kind {
		case "", routeTopic, routeTopicRatings, routeList, routeUser, routeAccountArticles,
			routeSearch, routeTopicSearch, routeUserSearch:
			return wideFeedMaxWidth
		case routeFeed:
			return wideDetailMaxWidth
		case routeWeb, routeLogin, routeComposeArticle, routeChat, routeMessages,
			routeNotices, routeHistory, routeLocalCollections, routeLocalFollows, routeRatingData, routeEvent:
			// Use the platform reading width below (960pt on desktop, 760pt elsewhere).
		default:
			return pageMaxWidth
		}
	}
	return readingWidth(cx)
}

// readingWidth bounds a single-column page, such as a post's, on the platform.
func readingWidth(cx *core.Scope) core.Points {
	if cx.Env().Desktop() {
		return desktopPageMaxWidth
	}
	return pageMaxWidth
}

// Limit the distance between a title and the trailing score, date or action.
func readingRow(content core.Node) core.Node {
	return column(core.Style{Width: core.Pct(100), MaxWidth: core.Pt(desktopPageMaxWidth), AlignSelf: core.AlignCenter}, "", content)
}

func centeredPage(content core.Node) core.Node {
	return core.View{
		Style:    fill.Merge(core.Style{Width: core.Pct(100), MaxWidth: core.Pt(desktopPageMaxWidth), AlignSelf: core.AlignCenter}),
		Children: []core.Node{content},
	}
}

// wide reports whether the window is wider than a phone's.
func (a *App) wide() bool { return a.size.Get() != compact }

// A smaller window can constrain the displayed width without changing the
// preference. Only a completed drag to a new position replaces it.
type paneSplit struct {
	width     *core.Memo[core.Points]
	preferred *core.Signal[core.Points]
	clamp     func(core.Points) core.Points
	save      func(core.Points)
}

func (p paneSplit) handle(cx *core.Scope, id, label string) core.View {
	target := core.Points(8)
	if !cx.Env().Desktop() {
		target = 24
	}
	var start, before core.Points
	return core.View{TestID: id, Label: label, PointerEvents: core.PointerEventsBoxOnly,
		Class: "hover:bg-on-surface/8",
		Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0),
			Width: core.Pt(target), Cursor: core.CursorColResize},
		StyleFunc: func() core.Style { return core.Style{Left: core.Pt(p.width.Get() - target/2)} },
		OnPan: func(e core.PanEvent) {
			switch e.Phase {
			case core.GestureBegan:
				start, before = p.width.GetUntracked(), p.preferred.GetUntracked()
			case core.GestureChanged:
				p.preferred.Set(p.clamp(start + e.Translation.X))
			case core.GestureEnded:
				if width := p.clamp(start + e.Translation.X); width != start {
					p.preferred.Set(width)
					p.save(width)
				} else {
					p.preferred.Set(before)
				}
			case core.GestureCancelled:
				p.preferred.Set(before)
			}
		},
	}
}
