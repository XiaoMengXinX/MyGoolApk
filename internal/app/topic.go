package app

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// The route id of a topic holds the product id and the name, which may hold
// "/", as base64url of "id\x00name".
func topicParam(name, productID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(productID + "\x00" + name))
}

func topicIdentity(param string) (productID, name string) {
	raw, _ := base64.RawURLEncoding.DecodeString(param)
	productID, name, _ = strings.Cut(string(raw), "\x00")
	return productID, name
}

// openTopic shows a topic above the current page.
func (a *App) openTopic(name string) {
	if name = strings.Trim(strings.TrimSpace(name), "#"); name != "" {
		a.push(routeTopic, topicParam(name, ""))
	}
}

// openTarget shows the topic or product a post is filed under.
func (a *App) openTarget(t *backend.Target) {
	a.push(routeTopic, topicParam(t.Title, t.ID))
}

// topicPage is the page of a topic or a product: its head with the follow
// button over the lists the server names, which swipe as the home tabs do.
// A topic whose page tells no lists shows its posts alone.
func (a *App) topicPage(cx *core.Scope, param string, ratings bool) core.Node {
	productID, name := topicIdentity(param)
	title := "#" + name + "#"
	if productID != "" {
		title = name
		scrollPage.Provide(cx, "product")
	}
	detail := core.NewSignalFunc(cx, backend.TopicDetail{}, nil)
	loaded, errText := core.NewSignal(cx, false), core.NewSignal(cx, "")
	load := func() {
		background(a, func(ctx context.Context) (backend.TopicDetail, error) { return a.backend.Topic(ctx, name, productID) },
			func(d backend.TopicDetail, err error) {
				if err != nil {
					errText.Set(err.Error())
					return
				}
				if ratings {
					if i := topicReviewTab(d.Tabs); i >= 0 {
						d.Selected = i
					}
				}
				detail.Set(d)
				loaded.Set(true)
			})
	}
	load()
	// target is what the page is, as the device follows it.
	target := func() localFollow {
		d := detail.GetUntracked()
		if productID != "" {
			return localFollow{Kind: followProduct, ID: productID, Title: d.Title, LogoURL: d.LogoURL}
		}
		return localFollow{Kind: followTopic, ID: name, Title: name, LogoURL: d.LogoURL}
	}
	// withFollow is the detail with a guest's follow on the device.
	withFollow := func() backend.TopicDetail {
		d := detail.Get()
		if a.usesLocalFollows() {
			t := target()
			d.Followed = a.localFollowed(t.Kind, t.ID)
		}
		return d
	}
	busy := false
	follow := func() {
		if a.usesLocalFollows() {
			a.toggleLocalFollow(target())
			return
		}
		if busy || !a.requireLogin() {
			return
		}
		busy = true
		to := !detail.GetUntracked().Followed
		a.changeFollow(to, detail.GetUntracked().Title, func(ctx context.Context) error { return a.backend.SetTopicFollow(ctx, name, productID, to) },
			func(err error) {
				busy = false
				if err != nil {
					a.notice("操作失败：" + err.Error())
					return
				}
				d := detail.GetUntracked()
				d.Followed = to
				if to {
					d.Followers++
				} else {
					d.Followers--
				}
				detail.Set(d)
			}, func() { busy = false })
	}
	// A product a link named by its id alone is titled once loaded.
	shown := func() string {
		if name == "" {
			return detail.Get().Title
		}
		return title
	}
	var search core.Node
	if productID != "" || name != "" {
		action := "搜索此话题的内容"
		if productID != "" {
			action = "搜索此板块的内容"
		}
		search = iconAction(&symbols.Search, action, func() { a.push(routeTopicSearch, param) })
	}
	writer := core.Show{When: loaded.Get, Then: func(*core.Scope) core.Node {
		d := detail.GetUntracked()
		board := backend.LinkTarget{Kind: backend.LinkTopic, Param: name, Title: name}
		if productID != "" {
			board = backend.LinkTarget{Kind: backend.LinkProduct, Param: productID, Title: d.Title}
		}
		open := func(kind string) func() {
			return func() {
				if a.requireLogin() {
					a.nav.Push(route{kind: kind, board: board, topic: &d})
				}
			}
		}
		trigger := menuIcon(&symbols.Add, "text-on-surface")
		actions := []core.Node{popupAction(&symbols.Article, "发布动态", open(routeCompose)),
			popupAction(&symbols.Article, "发布图文", open(routeComposeArticle))}
		if productID != "" && len(d.RatingItems) != 0 {
			actions = append(actions, popupAction(&symbols.Star, "发表点评", open(routeComposeReview)))
		}
		return actionPopup(core.PlaceBottom, core.AlignEnd, "发布", trigger, actions...)
	}}
	more := core.Show{When: loaded.Get, Then: func(*core.Scope) core.Node {
		follow := target
		node := func() backend.BlockRule {
			d := detail.GetUntracked()
			kind := backend.NodeTopic
			if productID != "" {
				kind = backend.NodeProduct
			}
			return backend.BlockRule{Kind: backend.RuleNode, ID: backend.NodeFullID(kind, d.ID), Title: d.Title, LogoURL: d.LogoURL}
		}
		return actionPopup(core.PlaceBottom, core.AlignEnd, "更多", menuIcon(&symbols.More, "text-on-surface"),
			core.Dynamic(func(*core.Scope) core.Node {
				if !a.localOn(localFollows) {
					return core.Group{}
				}
				f := follow()
				if a.localFollowed(f.Kind, f.ID) {
					return popupAction(&symbols.BookmarkRemove, "取消本地关注", func() { a.setLocalFollow(f, false) })
				}
				return popupAction(&symbols.BookmarkAdd, "加入本地关注", func() { a.setLocalFollow(follow(), true) })
			}),
			core.Dynamic(func(*core.Scope) core.Node {
				if node().ID == "" || !a.canBlock() {
					return core.Group{}
				}
				return popupAction(&symbols.Block, "屏蔽", func() { a.openBlockSheet(blockOffer{choices: []backend.BlockRule{node()}}) })
			}))
	}}
	trailing := row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", search, writer, more)
	return a.glassScreen(cx, shown, trailing, func(cx *core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			switch {
			case !loaded.Get() && errText.Get() != "":
				return statusBlock("加载失败", errText.Get(), "重试", func() { errText.Set(""); load() })
			case !loaded.Get():
				return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
			}
			d := core.Untracked(cx, detail.Get)
			if len(d.Tabs) == 0 {
				head := a.topicHead(cx, withFollow, follow, nil)
				feeds := newCursorPager(cx, func(ctx context.Context, page int, cursor backend.ListCursor) (pageBatch[backend.PageEntry], error) {
					r, err := a.backend.Feed(ctx, backend.FeedQuery{Kind: backend.FeedTopic, Topic: name, ProductID: productID, Page: page, Cursor: cursor})
					items := make([]backend.PageEntry, len(r.Feeds))
					for i := range r.Feeds {
						items[i] = backend.PageEntry{Kind: backend.EntryFeed, ID: r.Feeds[i].ID, Feed: &r.Feeds[i]}
					}
					return pageBatch[backend.PageEntry]{items: items, hasMore: r.HasMore, cursor: r.Cursor}, err
				}, entryKey)
				return a.postList(cx, feeds, listSpec{pushed: true, header: head, empty: "暂无内容", emptyHint: "这里还没有帖子。"})
			}
			return a.topicTabs(cx, d, withFollow, follow)
		})
	})
}

func (a *App) topicTabs(cx *core.Scope, d backend.TopicDetail, get func() backend.TopicDetail, follow func()) core.Node {
	tabs := make([]pageTab, len(d.Tabs))
	hasWeb := false
	for i, t := range d.Tabs {
		tabs[i] = pageTab{Title: t.Title, Kind: tabPage, URL: t.URL}
		if showsInApp(t.URL) {
			tabs[i].Kind, hasWeb = tabWeb, true
		}
	}
	g := a.newTabGroup(cx, tabs, d.Selected)
	g.pushed = true
	g.liquidSort = isGlassUI(cx)
	var reviews func()
	if i := topicReviewTab(d.Tabs); i >= 0 {
		reviews = func() { g.selectTab(i) }
	}
	head := a.topicHead(cx, get, follow, reviews)
	if !hasWeb {
		g.head = head
		return g.view(cx, nil)
	}
	lotto := core.NewSignal[*core.Ref](cx, nil)
	lottoTab := d.Selected
	for i, tab := range tabs {
		if tab.Kind == tabWeb {
			lottoTab = i
			break
		}
	}
	g.webTab = func(cx *core.Scope, i int, hooks webTabHooks) core.Node {
		ready := func(loadedURL string, ref *core.Ref) {
			if hooks.loaded != nil {
				hooks.loaded(ref)
			}
			if d.LottoLogo != "" && i == lottoTab && loadedURL == tabs[i].URL {
				lotto.Set(ref)
			}
		}
		web, _ := a.siteContent(cx, tabs[i].URL, nil, func() bool { return g.selected.GetUntracked() == i }, ready, hooks.message)
		return web
	}
	g.head = column(core.Style{}, "bg-background", head, core.Show{
		When: func() bool { return lotto.Get() != nil },
		Then: func(cx *core.Scope) core.Node {
			return tap("一键抽奖", func() {
				g.selectTab(lottoTab)
				lotto.GetUntracked().InjectJavaScript(openActivityDrawing)
			},
				core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
					Margin: core.Edges{Left: 16, Right: 16, Bottom: 8}, Padding: core.Symmetric(8, 12), CornerRadius: 12},
				"bg-primary-container", a.clippedPic(cx, d.LottoLogo, 36, 36, 8),
				column(fill.Merge(core.Style{Gap: 2}), "",
					label("一键抽奖", textSecondary, 600, "text-on-primary-container"),
					label("参与互动，赢取奖品", textCaption, 400, "text-on-primary-container")),
				icon(&symbols.ChevronRight, 20, "text-on-primary-container"))
		},
	})
	return g.view(cx, nil)
}

// The activity site supplies the drawing ID in the same link its button uses.
const openActivityDrawing = `(function () {
	const a = document.querySelector('a[href*="/mp/feedLotto/detail/"]');
	if (!a) return;
	const u = new URL(a.href);
	if (u.origin === "https://m.coolapk.com" && u.pathname === "/mp/feedLotto/detail/" && u.searchParams.has("id")) {
		window.location.assign(u.href);
	}
})();`

const topicHeadBottom core.Points = 12

// topicHead shows what a topic is: its logo, name and counts, the button
// that follows it, and its introduction.
func (a *App) topicHead(cx *core.Scope, get func() backend.TopicDetail, follow, reviews func()) core.Node {
	counts := func() string {
		d := get()
		return joinNonEmpty([]string{itemActivity(d.Hot, ""), countLabel(d.Comments, "讨论"), countLabel(d.Followers, "关注")}, "  ")
	}
	followed := core.NewMemo(cx, func() bool { return get().Followed })
	// The rating and the tags are the page's own, which a follow leaves alone.
	d := core.Untracked(cx, get)
	var rating, tags core.Node
	if d.Rating != nil {
		var data func()
		if d.Rating.Stats != nil && d.ID != "" {
			data = func() { a.nav.Push(route{kind: routeRatingData, topic: &d}) }
		}
		rating = ratingCard(cx, d.Rating, data, reviews)
	}
	if len(d.Tags) > 0 {
		chips := make([]core.Node, len(d.Tags))
		for i, t := range d.Tags {
			chips[i] = core.View{Class: "bg-surface-container-high",
				Style:    core.Style{Height: core.Pt(32), Padding: core.Symmetric(0, 12), CornerRadius: 8, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{core.Text{Content: t, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 500)}}}
		}
		tags = sideScroll{Style: core.Style{Margin: core.Symmetric(0, -16)},
			Children: []core.Node{row(core.Style{Gap: 8, Padding: core.Symmetric(0, 16)}, "", chips...)}}
	}
	info := column(core.Style{Gap: 12, MinWidth: core.Pt(0)}, "",
		row(core.Style{Gap: 12, AlignItems: core.AlignCenter}, "",
			a.clippedPicFrom(cx, func() string { return get().LogoURL }, 56, 56, 16),
			column(fill.Merge(core.Style{Gap: 4}), "",
				core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 600)},
				core.Text{ContentFunc: counts, MaxLines: 2, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}),
			followActionButton(cx, followButtonSpec{
				followed:           followed.Get,
				onPress:            follow,
				height:             36,
				hPad:               18,
				glassFollowedClass: "text-primary",
			})),
		dynamicShape(cx, func() bool { return get().Intro != "" }, func(cx *core.Scope, has bool) core.Node {
			if !has {
				return core.Group{}
			}
			return core.Text{ContentFunc: func() string { return get().Intro }, Class: "text-on-surface-variant",
				Style: textStyle(textSecondary, 400).Merge(core.Style{LineHeight: zoomed(24)})}
		}))
	pad := core.Edges{Top: 8, Right: 16, Bottom: topicHeadBottom, Left: 16}
	if rating == nil {
		return column(core.Style{Padding: pad, Gap: 12}, "bg-background", info, tags)
	}
	return column(core.Style{Padding: pad, Gap: 12}, "bg-background",
		core.View{Style: core.Style{Gap: 12}, StyleFunc: func() core.Style {
			if multiColumn.Use(cx)() {
				return core.Style{Display: core.DisplayGrid, GridTemplateColumns: core.GridTracks("1fr 1fr"), AlignItems: core.AlignCenter, Gap: 24}
			}
			return core.Style{}
		}, Children: []core.Node{info, rating}}, tags)
}

func topicReviewTab(tabs []backend.TopicTab) int {
	for i, tab := range tabs {
		if tab.Title == "点评" {
			return i
		}
	}
	return -1
}

func ratingCard(cx *core.Scope, r *backend.Rating, data, open func()) core.Node {
	// Read in a style, the text size changes the widths without building the page again.
	// The bars keep some room in the largest text.
	width := func(w core.Points) func() core.Style {
		return func() core.Style { return core.Style{Width: core.Pt(w * max(1, min(effectiveTextScale(cx), 1.5)))} }
	}
	sides := make([]core.Node, len(r.Sides))
	for i, s := range r.Sides {
		sides[i] = row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
			core.Text{Content: s.Name, MaxLines: 1, Class: "text-on-surface-variant",
				Style: textStyle(textCaption, 400).Merge(core.Style{TextAlign: core.TextAlignRight}), StyleFunc: width(64)},
			core.View{Class: "bg-surface-container-highest", Style: fill.Merge(core.Style{Height: core.Pt(6), CornerRadius: 3, Overflow: core.Hidden}),
				Children: []core.Node{core.View{Class: "bg-star", Style: core.Style{Width: core.Pct(s.Score * 10), Height: core.Pt(6), CornerRadius: 3}}}},
			core.Text{Content: strconv.FormatFloat(float64(s.Score), 'f', 1, 32), Class: "text-on-surface-variant",
				Style: textStyle(textCaption, 400), StyleFunc: width(28)})
	}
	scorer, count := "用户评分", countLabel(r.Users, "用户点评")
	if r.Owners > 0 {
		scorer, count = "机主评分", countLabel(r.Owners, "机主点评")
	}
	score, _ := strconv.ParseFloat(r.Score, 64)
	summary := column(core.Style{Width: core.Pt(88), Gap: 4, AlignItems: core.AlignCenter}, "",
		label(r.Score, textTitle, 600, "text-on-surface"), stars(score/2, 12),
		label(scorer, textCaption, 400, "text-on-surface-variant"))
	body := []core.Node{summary}
	if len(sides) != 0 {
		body = append(body, column(fill.Merge(core.Style{Gap: 3}), "", sides...))
	} else if r.Stats != nil {
		body = append(body, ratingStarBars(r.Stats.Stars))
	}
	footer := []core.Node{core.Text{Content: joinNonEmpty([]string{count, countLabel(r.Detailed, "详细点评")}, "  "),
		MaxLines: 2, Class: "text-on-surface-variant", Style: fill.Merge(textStyle(textCaption, 400))}}
	if open != nil {
		footer = append(footer, textButton("查看点评", open))
	}
	heading := []core.Node{core.Text{Content: "酷安评分", Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 600))}}
	if data != nil {
		heading = append(heading, textButton("详细数据", data))
	}
	return column(core.Style{Padding: core.All(12), Gap: 10, CornerRadius: 16}, "bg-surface-container-low",
		row(core.Style{AlignItems: core.AlignCenter}, "", heading...),
		row(core.Style{Gap: 16, AlignItems: core.AlignCenter}, "", body...),
		core.View{Class: "bg-outline-variant", Style: core.Style{Height: core.Pt(1)}},
		row(core.Style{Gap: 6, MinHeight: core.Pt(32), AlignItems: core.AlignCenter}, "", footer...))
}

// listPage shows a server list that a row opened, such as the products of a
// category.
func (a *App) listPage(cx *core.Scope, param string) core.Node {
	raw, _ := base64.RawURLEncoding.DecodeString(param)
	title, url, _ := strings.Cut(string(raw), "\x00")
	if id, ok := strings.CutPrefix(url, backend.CollectionURLPrefix); ok {
		return a.collectionPage(cx, title, id)
	}
	if url == accountRatings {
		return a.myRatingsPage(cx)
	}
	if id, ok := strings.CutPrefix(url, localFolderURL); ok {
		return a.localFolderPage(cx, id)
	}
	if url == accountCollections {
		return a.collectionsPage(cx, false)
	}
	if tabs := accountTabs(url); tabs != nil {
		g := a.newTabGroup(cx, tabs, 0)
		g.pushed = true
		return a.glassScreen(cx, titled(title), nil, func(cx *core.Scope) core.Node { return g.view(cx, nil) })
	}
	switch url {
	case backend.MyRecentVisitsURL:
		return centeredPage(a.recentVisitsPage(cx, title))
	case backend.ProductCategoriesURL:
		return centeredPage(a.glassScreen(cx, titled(title), nil, func(cx *core.Scope) core.Node {
			return a.productCatalog(cx, a.newPageList(cx, url, title, nil, 0, ""), func(*core.Scope, *pageList) listSpec { return listSpec{pushed: true} }, nil, 0)
		}))
	case backend.TradeBrandsURL:
		return centeredPage(a.tradeBrandsPage(cx, title))
	case backend.TradeCityURL:
		return centeredPage(a.tradeCityPage(cx, title))
	}
	l := a.newPageList(cx, url, title, nil, 0, "")
	l.split = true
	// at is the row of the tabs the page ends with, -1 when it has none.
	at := core.NewMemo(cx, func() int {
		rows := l.p.items.Get()
		if n := len(rows) - 1; n >= 0 && rows[n].Card != nil && rows[n].Card.Kind == backend.CardTabs {
			return n
		}
		return -1
	})
	// A page that ends with tabs swipes between their lists as the home tabs
	// do, under the cards before them.
	return a.glassScreen(cx, l.pageTitle.Get, a.fabMenu(l), func(cx *core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			n := at.Get()
			if n < 0 {
				return a.entryList(cx, l, listSpec{pushed: true})
			}
			rows := l.p.items.GetUntracked()
			c := rows[n].Card
			pages := make([]pageTab, len(c.Items))
			for i, it := range c.Items {
				pages[i] = pageTab{Title: it.Title, Kind: tabPage, URL: it.URL}
			}
			g := a.newTabGroup(cx, pages, c.DefaultTab)
			g.pushed = true
			if n > 0 {
				head := make([]core.Node, n)
				for i := range head {
					head[i] = a.entryView(cx, func() backend.PageEntry { return rows[i] }, nil, nil)
				}
				g.head = column(core.Style{}, "bg-background", head...)
			}
			return g.view(cx, nil)
		})
	})
}

// fabMenu offers the topics the page of l posts to, as the official client's
// floating button does.
func (a *App) fabMenu(l *pageList) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		c := l.fab.Get()
		if c == nil {
			return core.Group{}
		}
		items := make([]core.Node, len(c.Items))
		for i, it := range c.Items {
			items[i] = popupAction(&symbols.Comment, it.Title, func() { a.openURL(it.URL) })
		}
		return actionPopup(core.PlaceBottom, core.AlignEnd, "发布", menuIcon(&symbols.Add, "text-on-surface"), items...)
	})
}

func (a *App) openList(title, url string) {
	a.push(routeList, base64.RawURLEncoding.EncodeToString([]byte(title+"\x00"+url)))
}

// topicHome is the topic tab: a rail of categories and the grid of the
// selected one, as the official clients lay it out.
type topicHome struct {
	a        *App
	cats     *core.Signal[[]backend.TopicCategory]
	loading  bool
	err      *core.Signal[string]
	selected *core.Signal[int]
	pagers   map[int]*pager[backend.TopicItem]
	started  bool
}

func (a *App) newTopicHome(cx *core.Scope) *topicHome {
	return &topicHome{
		a: a, cats: core.NewSignalFunc(cx, []backend.TopicCategory(nil), nil),
		err: core.NewSignal(cx, ""), selected: core.NewSignal(cx, 0), pagers: map[int]*pager[backend.TopicItem]{},
	}
}

func (t *topicHome) load() {
	if t.loading {
		return
	}
	t.loading = true
	t.started = true
	background(t.a, t.a.backend.TopicCategories, func(cats []backend.TopicCategory, err error) {
		t.loading = false
		if err != nil {
			t.err.Set(err.Error())
			return
		}
		for i, cat := range cats {
			if cat.Default {
				t.selected.Set(i)
				break
			}
		}
		t.cats.Set(cats)
		t.err.Set("")
	})
}

// pager returns the grid of category i, made when first shown.
func (t *topicHome) pager(i int) *pager[backend.TopicItem] {
	if p := t.pagers[i]; p != nil {
		return p
	}
	cat := t.cats.GetUntracked()[i]
	p := newCursorPager(t.a.cx, func(ctx context.Context, page int, cursor backend.ListCursor) (pageBatch[backend.TopicItem], error) {
		r, err := t.a.backend.TopicList(ctx, cat, page, cursor)
		return pageBatch[backend.TopicItem]{items: r.Items, hasMore: r.HasMore, cursor: r.Cursor}, err
	}, func(it backend.TopicItem) string { return it.ID })
	p.name = "topic list / " + cat.Title
	t.pagers[i] = p
	return p
}

func (t *topicHome) view(cx *core.Scope) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if len(t.cats.Get()) == 0 {
			if !t.started {
				t.load()
			}
			if t.err.Get() != "" {
				return statusBlock("加载失败", t.err.Get(), "重试", func() { t.err.Set(""); t.load() })
			}
			return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
		}
		var rail []core.Node
		for i, cat := range t.cats.Get() {
			i := i
			rail = append(rail, categoryTab(cat.Title, func() bool { return t.selected.Get() == i }, func() { t.selected.Set(i) }))
		}
		glass := isGlassUI(cx)
		grid := core.Dynamic(func(cx *core.Scope) core.Node {
			spec := listSpec{empty: "暂无话题", width: core.NewSignal(cx, core.Points(0))}
			if glass {
				spec.bottom = 16
			}
			cols := gridColumns(cx, spec.width)
			rows := func(items []backend.TopicItem) [][]backend.TopicItem {
				n := cols.Get()
				var out [][]backend.TopicItem
				for i := 0; i < len(items); i += n {
					out = append(out, items[i:min(i+n, len(items))])
				}
				return out
			}
			list := pagerRows(cx, t.pager(t.selected.Get()), rows, func(row []backend.TopicItem) string { return row[0].ID }, spec,
				func(cx *core.Scope, get func() []backend.TopicItem, _ core.ListRow) core.Node {
					return dynamicShape(cx, cols.Get, func(cx *core.Scope, n int) core.Node { return t.a.topicGridRow(cx, get, n) })
				})
			return column(fill, "", list)
		})
		if glass {
			sidebar := core.View{
				Style: core.Style{Width: core.Pt(86), FlexShrink: core.NoShrink},
				StyleFunc: func() core.Style {
					return core.Style{
						Padding: core.Edges{
							Top:    floatingTopInset(cx) + 4,
							Left:   8,
							Right:  2,
							Bottom: floatingTabInset(cx) + 8,
						},
					}
				},
				Children: []core.Node{
					glassSidebarRail(cx, t.selected.Get, rail),
				},
			}
			return row(fill, "", sidebar, grid)
		}
		// The rail is a card beside the grid, clear of the bars floating
		// over the page.
		return row(fill, "",
			navBarScroller(cx, core.Scroll{HideIndicator: true, Class: "bg-surface-container-low",
				Style: core.Style{Width: core.Pt(80), FlexShrink: core.NoShrink, CornerRadius: 18, Overflow: core.Hidden},
				StyleFunc: func() core.Style {
					return core.Style{Margin: core.Edges{Left: 8, Top: 8 + floatingTopInset(cx), Bottom: 8 + floatingTabInset(cx)}}
				},
				Children: []core.Node{core.View{Style: core.Style{Padding: core.All(6), Gap: 4}, Children: rail}}}),
			grid,
		)
	})
}

const (
	glassSidebarItemHeight core.Points = 40
	glassSidebarItemGap    core.Points = 4
	glassSidebarPadY       core.Points = 6
	glassSidebarPadX       core.Points = 5
)

// glassSidebarRail renders the floating Liquid Glass category rail on iOS with
// a spring-animated concentric selection pill (avoiding glass-on-glass).
func glassSidebarRail(cx *core.Scope, selected func() int, rail []core.Node) core.Node {
	const pitch = float64(glassSidebarItemHeight + glassSidebarItemGap)
	pillY := core.NewAnimatedValue(cx, float64(core.Untracked(cx, selected))*pitch)
	initialized := false
	cx.Effect(func() {
		idx := selected()
		if idx < 0 {
			idx = 0
		}
		target := float64(idx) * pitch
		if !initialized || cx.Env().ReduceMotion() {
			initialized = true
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
			Position:     core.Absolute,
			Top:          core.Pt(glassSidebarPadY),
			Left:         core.Pt(glassSidebarPadX),
			Right:        core.Pt(glassSidebarPadX),
			Height:       core.Pt(glassSidebarItemHeight),
			CornerRadius: 19,
			BorderCurve:  cornerCurve,
			Animated:     &core.AnimatedStyle{TranslateY: pillY},
		},
	}
	items := append([]core.Node{indicator}, rail...)
	return core.View{
		Style:     fill.Merge(core.Style{CornerRadius: 24, BorderCurve: cornerCurve, Overflow: core.Hidden}),
		StyleFunc: func() core.Style { return glassSurfaceStyle(cx, 24, false) },
		Children: []core.Node{
			core.Scroll{HideIndicator: true, Style: fill,
				Children: []core.Node{column(core.Style{Padding: core.Symmetric(glassSidebarPadY, glassSidebarPadX), Gap: glassSidebarItemGap}, "", items...)}},
		},
	}
}

func categoryTab(title string, selected func() bool, pick func()) core.Node {
	if glassUI {
		return pressable(core.View{
			Role: core.RoleTab, Label: title, OnPress: func(core.PressEvent) { pick() },
			Style: core.Style{Height: core.Pt(glassSidebarItemHeight), CornerRadius: 19, BorderCurve: cornerCurve, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden},
			Children: []core.Node{
				core.Text{Content: title, MaxLines: 1, Style: textStyle(textSecondary, 500), ClassFunc: func() string {
					if selected() {
						return "text-primary"
					}
					return "text-on-surface"
				}},
			},
		})
	}
	return pressable(core.View{
		Role: core.RoleTab, Label: title, OnPress: func(core.PressEvent) { pick() },
		ClassFunc: func() string {
			if selected() {
				return "bg-primary-container"
			}
			return ""
		},
		// The topic rail card's corners less its padding, so the two stay concentric.
		Style: core.Style{Height: core.Pt(48), CornerRadius: 12, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden},
		Children: []core.Node{core.Text{Content: title, MaxLines: 1, Style: textStyle(textSecondary, 500), ClassFunc: func() string {
			if selected() {
				return "text-on-primary-container"
			}
			return "text-on-surface-variant"
		}}},
	})
}

func (a *App) topicGridRow(cx *core.Scope, get func() []backend.TopicItem, cols int) core.Node {
	var cells []core.Node
	cell := fill.Merge(core.Style{Padding: core.Symmetric(8, 4)})
	for i := range cols {
		item := func() (backend.TopicItem, bool) {
			r := get()
			if i < len(r) {
				return r[i], true
			}
			return backend.TopicItem{}, false
		}
		has := core.NewMemo(cx, func() bool { _, ok := item(); return ok })
		cells = append(cells, core.Dynamic(func(cx *core.Scope) core.Node {
			if !has.Get() {
				return core.View{Style: cell}
			}
			return tap("话题", func() {
				if it, ok := item(); ok {
					a.openTopic(it.Title)
				}
			}, cell.Merge(core.Style{Gap: 6, AlignItems: core.AlignCenter, CornerRadius: 12, Overflow: core.Hidden}), "",
				a.clippedPicFrom(cx, func() string { it, _ := item(); return it.LogoURL }, 56, 56, topicThumbnailRadius),
				core.Text{ContentFunc: func() string { it, _ := item(); return it.Title }, MaxLines: 2, Class: "text-on-surface", Style: func() core.Style {
					s := textStyle(textSecondary, 500)
					s.TextAlign = core.TextAlignCenter
					return s
				}()},
				core.Text{ContentFunc: func() string { it, _ := item(); return it.Subtitle }, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)},
			)
		}))
	}
	return row(core.Style{Padding: core.Edges{Top: 12, Right: 8, Bottom: 4, Left: 8}, AlignItems: core.AlignStart}, "", cells...)
}
