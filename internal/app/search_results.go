package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

type searchResultTab struct {
	query *core.Signal[backend.SearchQuery]
	list  *pageList
}

func (t searchResultTab) apply(update func(*backend.SearchQuery)) {
	previous := t.query.GetUntracked()
	next := previous
	update(&next)
	if next != previous {
		t.query.Set(next)
		t.list.p.list.ScrollTo(core.Point{}, false)
		t.list.p.reset()
	}
}

var feedSearchOrders = []option{
	{"综合", ""}, {"实时", "dateline"}, {"热度", "hot"}, {"评论", "reply"}, {"精确", "none"},
}

var feedSearchTypes = []option{
	{"全部", ""}, {"动态", "feed"}, {"图文", "feedArticle"}, {"点评", "rating"},
	{"好物推荐", "goods"}, {"酷图", "picture"}, {"提问", "question"}, {"回答", "answer"}, {"评论", "comment"},
	{"视频", "video"}, {"二手", "ershou"}, {"投票", "vote"},
}

var questionSearchTypes = []option{
	{"全部问答", ""}, {"只看提问", "question"}, {"只看回答", "answer"},
}

var tradeSearchOrders = []option{
	{"综合排序", ""}, {"按发布时间", "dateline"}, {"价格从低到高", "priceDown"},
	{"价格从高到低", "priceUp"}, {"只看面议", backend.SearchTradeNegotiable},
}

func (a *App) searchResultView(cx *core.Scope, tab searchResultTab, spec listSpec) core.Node {
	filters := a.searchFilters(cx, tab)
	if filters == nil {
		return a.searchResultList(cx, tab, spec)
	}
	if isGlassUI(cx) {
		return searchResultsHeader(cx, filters, func(cx *core.Scope) core.Node { return a.searchResultList(cx, tab, spec) })
	}
	return column(fill, "bg-background", filters, a.searchResultList(cx, tab, spec))
}

func (a *App) searchResultList(cx *core.Scope, tab searchResultTab, spec listSpec) core.Node {
	kind := tab.query.GetUntracked().Kind
	if kind == backend.SearchProducts || kind == backend.SearchTopics {
		spec.empty, spec.emptyHint, spec.bottom, spec.skeleton = "暂无内容", "换个关键词试试。", 24, skeletonCard
		return centeredPage(pagerList(cx, tab.list.p, spec, func(cx *core.Scope, get func() backend.PageEntry, _ core.ListRow) core.Node {
			return a.searchMatchRow(cx, kind == backend.SearchProducts, get)
		}))
	}
	return a.entryList(cx, tab.list, spec)
}

func (a *App) searchFilters(cx *core.Scope, tab searchResultTab) core.Node {
	switch tab.query.GetUntracked().Kind {
	case backend.SearchFeeds:
		sort := searchFilterChips(feedSearchOrders, 8, func() string { return tab.query.Get().Sort }, func(value string) {
			tab.apply(func(q *backend.SearchQuery) { q.Sort = value })
		})
		options := feedSearchTypes
		if tab.query.GetUntracked().Topic != "" {
			options = slices.DeleteFunc(slices.Clone(options), func(o option) bool { return o.value == "rating" || o.value == "goods" })
			options[0].label = "全部"
		}
		types := optionMenuCompact(cx, "动态类型", core.AlignEnd, options, func() string { return tab.query.Get().FeedType }, func(value string) {
			tab.apply(func(q *backend.SearchQuery) { q.FeedType = value })
		})
		return searchFilterBar(sort, types)
	case backend.SearchQuestions:
		filters := searchFilterChips(questionSearchTypes, 12, func() string { return tab.query.Get().FeedType }, func(value string) {
			tab.apply(func(q *backend.SearchQuery) { q.FeedType = value })
		})
		return searchFilterBar(filters)
	case backend.SearchTrades:
		return a.tradeSearchFilters(cx, tab)
	}
	return nil
}

const (
	searchFilterChipFont core.Points = 13
	searchFilterChipLine core.Points = 18
)

func searchFilterPadding(cx *core.Scope) core.Points {
	pillHeight := scaledPillHeight(cx, searchFilterChipLine, 32, 12)
	return max(7, (optionMenuTouchHeight-pillHeight)/2)
}

func searchFilterBar(children ...core.Node) core.Node {
	if !glassUI {
		return row(core.Style{Height: core.Pt(56), FlexShrink: core.NoShrink, Padding: core.Symmetric(0, 16), Gap: 8, AlignItems: core.AlignCenter}, "bg-background", children...)
	}
	return core.Func(func(cx *core.Scope) core.Node {
		pillH := scaledPillHeight(cx, searchFilterChipLine, 32, 12)
		barH := pillH + 2*searchFilterPadding(cx)
		return row(core.Style{Height: core.Pt(barH), FlexShrink: core.NoShrink, Padding: core.Symmetric(0, 12), Gap: 6, AlignItems: core.AlignCenter}, "", children...)
	})
}

func searchFilterChips(options []option, inset core.Points, selected func() string, apply func(string)) core.Node {
	if glassUI {
		return core.Func(func(cx *core.Scope) core.Node {
			padX := max(inset, 10)
			pillH := scaledPillHeight(cx, searchFilterChipLine, 32, 12)
			pillR := pillH / 2
			pillTextStyle := func(weight core.FontWeight) core.Style {
				return core.Style{FontSize: zoomed(searchFilterChipFont), LineHeight: zoomed(searchFilterChipLine), FontWeight: weight}
			}
			chips := make([]core.Node, len(options))
			for i, opt := range options {
				opt := opt
				on := func() bool { return selected() == opt.value }
				if isIOSGlass(cx) {
					style := core.Style{
						Height: core.Pt(pillH), MinWidth: core.Pt(42), Padding: core.Symmetric(0, padX),
						AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink,
					}
					pill := nativeGlassSizedControl(opt.label, style, func(cx *core.Scope) nativeMenuButtonSpec {
						return nativeGlassChoice(cx, opt.label, searchFilterChipFont, on())
					}, nil, func() {
						if !on() {
							apply(opt.value)
						}
					}, core.Text{Content: opt.label, MaxLines: 1, Style: pillTextStyle(500)})
					pill.Selected = on
					chips[i] = pill
					continue
				}
				chips[i] = dynamicShape(cx, on, func(cx *core.Scope, chosen bool) core.Node {
					if chosen {
						return pressable(core.View{
							Class: "bg-primary-container",
							Role:  core.RoleButton, Label: opt.label, Selected: on,
							OnPress: func(core.PressEvent) {},
							Style: glassClear(pillR, true).Merge(core.Style{
								Direction: core.Row, Height: core.Pt(pillH), MinWidth: core.Pt(42),
								Padding:    core.Symmetric(0, padX),
								AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
								FlexShrink: core.NoShrink, Overflow: core.Hidden,
							}),
							HitSlop: core.Symmetric(8, 0),
							Children: []core.Node{
								core.Text{Content: opt.label, MaxLines: 1, Class: "text-on-primary-container", Style: pillTextStyle(600)},
							},
						})
					}
					return pressable(core.View{
						Role: core.RoleButton, Label: opt.label, Selected: on,
						OnPress: func(core.PressEvent) { apply(opt.value) },
						Style: glassRegular(pillR, true).Merge(core.Style{
							Direction: core.Row, Height: core.Pt(pillH), MinWidth: core.Pt(42),
							Padding:    core.Symmetric(0, padX),
							AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
							FlexShrink: core.NoShrink, Overflow: core.Hidden,
						}),
						HitSlop: core.Symmetric(8, 0),
						Children: []core.Node{
							core.Text{Content: opt.label, MaxLines: 1, Class: "text-on-surface-variant", Style: pillTextStyle(500)},
						},
					})
				})
			}
			scrollH := max(core.Points(42), pillH+10)
			return sideScroll{
				Style:    fill.Merge(core.Style{Height: core.Pt(scrollH), Overflow: core.Hidden}),
				Children: []core.Node{row(core.Style{Height: core.Pct(100), Gap: 6, AlignItems: core.AlignCenter, Padding: core.Edges{Left: 2, Right: 10}}, "", chips...)},
			}
		})
	}
	chips := make([]core.Node, len(options))
	for i, opt := range options {
		chip := compactChip(opt.label, func() bool { return selected() == opt.value }, func() { apply(opt.value) })
		chip.Style.Padding = core.Symmetric(0, inset)
		chip.Style.MinWidth = core.Pt(48)
		chip.HitSlop = core.Symmetric(8, 0)
		chips[i] = chip
	}
	return sideScroll{Style: fill.Merge(core.Style{Height: core.Pt(48)}),
		Children: []core.Node{row(core.Style{Height: core.Pct(100), Gap: 8, AlignItems: core.AlignCenter}, "", chips...)}}
}

func (a *App) tradeSearchFilters(cx *core.Scope, tab searchResultTab) core.Node {
	order := optionMenuCompact(cx, "二手排序", core.AlignStart, tradeSearchOrders, func() string { return tab.query.Get().Sort }, func(value string) {
		tab.apply(func(q *backend.SearchQuery) { q.Sort = value })
	})
	cityOpen := core.NewSignal(cx, false)
	cityInput := core.NewSignal(cx, "")
	currentArea := func() string {
		if tab.query.Get().City != "" {
			return "city"
		}
		return ""
	}
	area := optionMenuCompact(cx, "二手地区", core.AlignStart, []option{{"全部地区", ""}, {"只看同城", "city"}}, currentArea, func(value string) {
		if value == "" {
			tab.apply(func(q *backend.SearchQuery) { q.City = "" })
			return
		}
		city := tab.query.GetUntracked().City
		if city == "" {
			city = a.tradeCity()
		}
		cityInput.Set(city)
		cityOpen.Set(true)
	})
	name := func() string { return strings.TrimSuffix(strings.TrimSpace(cityInput.Get()), "市") }
	apply := func() {
		city := name()
		if city == "" {
			return
		}
		cx.DismissKeyboard()
		cityOpen.Set(false)
		tab.apply(func(q *backend.SearchQuery) { q.City = city })
	}
	return core.Group{
		searchFilterBar(order, area),
		a.bottomSheet(cityOpen.Get, func() { cityOpen.Set(false) },
			label("只看同城", textTitle, 500, "text-on-surface"),
			sheetTextField(cx, core.Input{Value: cityInput.Get, OnChange: cityInput.Set, OnSubmit: func(string) { apply() },
				Placeholder: "城市，如深圳", Label: "城市", ReturnKeyType: core.ReturnKeySearch, Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), CornerRadius: 8})}),
			filledButton("应用", func() bool { return name() != "" }, apply)),
	}
}

func (a *App) searchPreview(cx *core.Scope, c *backend.Card, open func(backend.CardItem)) core.Node {
	parts := []core.Node{cardTitle(c.Title, core.Edges{Top: 12, Right: 16, Bottom: 4, Left: 16})}
	matches := make([]core.Node, 0, len(c.Results))
	for _, result := range c.Results {
		matches = append(matches, a.searchMatchRow(cx, result.Kind == backend.EntryProduct, func() backend.PageEntry { return result }))
	}
	parts = append(parts, cardGrid(cx, matches, core.Edges{}, 1, cardMinWidth))
	if c.More != "" {
		parts = append(parts, tap(c.More, func() { open(backend.CardItem{Title: c.Title, URL: c.URL}) },
			core.Style{Direction: core.Row, Height: core.Pt(44), Padding: core.Symmetric(0, 16), Gap: 4, AlignItems: core.AlignCenter}, "",
			label(c.More, textSecondary, 500, "text-primary"), icon(&symbols.ChevronRight, 18, "text-primary")))
	}
	return column(core.Style{Padding: core.Symmetric(4, 8)}, "bg-surface-container-low",
		column(core.Style{CornerRadius: 16, Overflow: core.Hidden}, "bg-background", parts...))
}

func (a *App) searchMatchRow(cx *core.Scope, product bool, get func() backend.PageEntry) core.Node {
	return a.selectSearchMatch(cx, product, get, func() {
		e := get()
		if e.Kind == backend.EntryProduct {
			a.openTarget(&backend.Target{ID: e.ID, Title: e.Title, Product: true})
		} else {
			a.openCardItem(backend.CardItem{Title: e.Title, URL: e.URL})
		}
	})
}

func (a *App) selectSearchMatch(cx *core.Scope, product bool, get func() backend.PageEntry, choose func()) core.View {
	var thumbnail core.Node
	if product {
		thumbnail = core.View{Class: "bg-white", Style: core.Style{Width: core.Pt(56), Height: core.Pt(56), CornerRadius: 10, Overflow: core.Hidden, FlexShrink: core.NoShrink},
			Children: []core.Node{a.pic(cx, func() string { return get().LogoURL }, core.Contain, "", fillAbs)}}
	} else {
		thumbnail = a.clippedPicFrom(cx, func() string { return get().LogoURL }, 48, 48, 10)
	}
	view := tap("", choose, core.Style{Direction: core.Row, Padding: core.Symmetric(10, 16), Gap: 12, AlignItems: core.AlignCenter}, "bg-background",
		thumbnail,
		column(fill.Merge(core.Style{MinWidth: core.Pt(0), Gap: 4}), "",
			core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 2, Class: "text-on-surface", Style: textStyle(textBody, 600)},
			heatLine(func() string { return get().Hot }, func() string {
				return itemActivity(get().Hot, get().Discussions)
			}, "text-on-surface-variant")),
		dynamicShape(cx, func() string { return get().Score }, func(cx *core.Scope, score string) core.Node {
			if score == "" {
				return icon(&symbols.ChevronRight, 20, "text-on-surface-variant")
			}
			value, _ := strconv.ParseFloat(score, 64)
			return column(core.Style{Gap: 2, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink}, "",
				label(score, textTitle, 600, "text-on-surface"), stars(value/2, 12))
		}))
	view.LabelFunc = func() string { return get().Title }
	return view
}
