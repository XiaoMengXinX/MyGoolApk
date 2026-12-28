package app

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// pageList is a server list whose selector card, where it has one, chooses
// what the rows after it show: the cards up to the selector stay, and the
// rest come from the chosen item's url.
type pageList struct {
	p                *pager[backend.PageEntry]
	chosen           *core.Signal[int]
	pageTitle        *core.Signal[string]
	catalogSelection *pageList
	// openCardTitle handles links that belong to the page holding this list.
	openCardTitle func(backend.CardItem)
	// onChoose, when set, hears the chosen item, as the follow tab keeps it.
	onChoose func(i int)

	// url and title name the selected child, if it has its own list.
	url, title        string
	contentURL        string
	deviceEnvironment *core.Signal[*backend.Card]
	// fab is the page's own ways to post (CardFab), nil when it has none.
	fab *core.Signal[*backend.Card]
	// split lets the caller display the tabs of a page as separate lists.
	split      bool
	head       []backend.PageEntry
	inlineTab  int
	homeBlocks bool
	fullPosts  bool // profile and topic timelines show full posts in a single column
}

// newPageList lists url and fetches a selector's child only when it has its own list.
func (a *App) newPageList(cx *core.Scope, url, title string, head []backend.PageEntry, chosen int, source string) *pageList {
	l := &pageList{chosen: core.NewSignal(cx, chosen), pageTitle: core.NewSignal(cx, title), head: head, url: source, inlineTab: -1,
		fab: core.NewSignal[*backend.Card](cx, nil)}
	if url == backend.DigitalPhoneURL && (cx.Env().OS() == core.OSIOS || cx.Env().OS() == core.OSAndroid) {
		l.deviceEnvironment = core.NewSignal[*backend.Card](cx, nil)
	}
	device := l.deviceEnvironment
	refreshWithCursor := url == backend.HeadlineURL || url == backend.DigitalHomeURL || url == backend.DigitalRankURL
	l.p = newBatchPager(cx, func(page int, cursor backend.ListCursor) func(context.Context) (pageBatch[backend.PageEntry], error) {
		q := backend.PageQuery{URL: url, Title: title, Page: page, Cursor: cursor}
		if page > 1 || refreshWithCursor {
			q.ContentURL = l.contentURL
		}
		src, named, head, inlineTab := l.url, l.title, l.head, l.inlineTab
		picked, remembered, split := l.chosen.GetUntracked(), l.onChoose != nil, l.split
		if src != "" {
			q.URL = src
			if named != "" {
				q.Title = named
			}
		}
		l.p.name = pageLogName(q.URL)
		return func(ctx context.Context) (pageBatch[backend.PageEntry], error) {
			r, err := a.backend.PageEntries(ctx, q)
			if err != nil {
				return pageBatch[backend.PageEntry]{}, err
			}
			if page == 1 && len(r.Entries) == 0 && q.Cursor.FirstItem != "" {
				return pageBatch[backend.PageEntry]{unchanged: true}, nil
			}
			var pageTitle string
			var fab *backend.Card
			readPage := page == 1 && src == ""
			if readPage {
				pageTitle = r.Title
				r.Entries = slices.DeleteFunc(r.Entries, func(e backend.PageEntry) bool {
					if e.Card != nil && e.Card.Kind == backend.CardFab {
						fab = e.Card
						return true
					}
					return false
				})
				for i, e := range r.Entries {
					c := e.Card
					if c == nil || !c.Chooses() {
						continue
					}
					if split && c.Kind == backend.CardTabs && i == len(r.Entries)-1 {
						r.HasMore = false
						break
					}
					if !remembered || picked < 0 || picked >= len(c.Items) {
						picked = c.DefaultTab
					}
					head = slices.Clone(r.Entries[:i+1])
					inlineTab = -1
					if i < len(r.Entries)-1 {
						inlineTab = c.DefaultTab
					}
					if picked != inlineTab {
						item := c.Items[picked]
						src, named = item.URL, item.Title
						r, err = a.backend.PageEntries(ctx, backend.PageQuery{URL: src, Title: named, Page: 1})
						if err != nil {
							return pageBatch[backend.PageEntry]{}, err
						}
					}
					break
				}
			}
			if page == 1 && src != "" {
				r.Entries = append(slices.Clone(head), belowHead(r.Entries, head)...)
			}
			var environment *backend.Card
			if device != nil {
				r.Entries = slices.DeleteFunc(r.Entries, func(e backend.PageEntry) bool {
					if e.Card != nil && e.Card.Kind == backend.CardDeviceEnvironment {
						environment = e.Card
						return true
					}
					return false
				})
			}
			return pageBatch[backend.PageEntry]{items: r.Entries, hasMore: r.HasMore, cursor: r.Cursor, apply: func() {
				l.contentURL = r.ContentURL
				if page == 1 {
					if device != nil {
						device.Set(environment)
					}
					l.url, l.title, l.head, l.inlineTab = src, named, head, inlineTab
					l.setChosen(picked)
					if pageTitle != "" {
						l.pageTitle.Set(pageTitle)
					}
					if readPage {
						l.fab.Set(fab)
					}
				}
			}}, nil
		}
	}, entryKey)
	l.p.refreshWithCursor = refreshWithCursor
	l.p.filter = func(rows []backend.PageEntry) []backend.PageEntry {
		rows = filterEntries(rows, a.blockFilter(l.homeBlocks))
		hideHotSearches, hideNews, hideVisits := a.hideHotSearches.GetUntracked(), a.hideNews.GetUntracked(), a.hideRecentVisits.GetUntracked()
		if hideHotSearches || hideNews || hideVisits {
			rows = slices.DeleteFunc(slices.Clone(rows), func(e backend.PageEntry) bool {
				return e.Card != nil && (hideHotSearches && e.Card.HotSearches || hideNews && e.Card.News || hideVisits && e.Card.RecentVisits)
			})
		}
		return rows
	}
	a.watchBlocks(cx, l.p.refilter)
	cx.Effect(func() {
		a.hideHotSearches.Get()
		a.hideNews.Get()
		a.hideRecentVisits.Get()
		cx.Untrack(l.p.refilter)
	})
	a.trackPageList(cx, l)
	return l
}

// Use catalog names for built-in tabs. A page title can be a private collection name.
func pageLogName(raw string) string {
	switch raw {
	case backend.HeadlineURL:
		return "头条"
	case backend.FollowURL:
		return "关注"
	case backend.MyLikesURL, backend.MyRepliesURL, backend.RepliesToMeURL, backend.MyBlocksURL,
		backend.MyCollectionsURL, backend.MyRecentVisitsURL, backend.MyHistoryURL:
		return raw
	}
	if strings.HasPrefix(raw, backend.CollectionURLPrefix) {
		return "collection"
	}
	if strings.HasPrefix(raw, backend.ChannelURLPrefix) {
		return "channel"
	}
	route := diaglog.PageRoute(raw)
	if route == "" {
		return "page"
	}
	for _, tabs := range [][]pageTab{homeTabs, digitalTabs, discoveryTabs} {
		for _, tab := range tabs {
			if tab.URL == raw {
				return tab.Title + " " + route
			}
		}
	}
	return route
}

func (a *App) trackPageList(cx *core.Scope, l *pageList) {
	a.lists = append(a.lists, l)
	cx.Cleanup(func() { a.lists = slices.DeleteFunc(a.lists, func(x *pageList) bool { return x == l }) })
}

// belowHead leaves out of a chosen item's rows the cards that lead the list
// already, which the server sends again above them.
func belowHead(entries, head []backend.PageEntry) []backend.PageEntry {
	if len(head) == 0 {
		return entries
	}
	last := entryKey(head[len(head)-1])
	for i, e := range entries {
		if entryKey(e) == last {
			return entries[i+1:]
		}
	}
	return entries
}

// commentLiked updates the like of a comment on its loaded cards.
func (a *App) commentLiked(id string, liked bool, likes int) {
	key := entryKey(backend.PageEntry{Kind: backend.EntryFeed, ID: backend.Feed{ReplyID: id}.EntryID()})
	for _, l := range a.lists {
		l.p.update(key, func(e backend.PageEntry) backend.PageEntry {
			f := *e.Feed
			f.Liked, f.Stats.Likes = liked, likes
			e.Feed = &f
			return e
		})
	}
}

// feedChanged updates the state and counts on loaded cards for a post.
func (a *App) feedChanged(f backend.Feed) {
	for _, p := range a.replyLists {
		p.update(f.ID, func(r backend.Reply) backend.Reply {
			if r.Answer != nil {
				g := *r.Answer
				g.Liked, g.Stats.Likes = f.Liked, f.Stats.Likes
				g.AuthorFollowed = f.AuthorFollowed
				r.Answer = &g
			}
			return r
		})
	}
	key := entryKey(backend.PageEntry{Kind: backend.EntryFeed, ID: f.ID})
	for _, l := range a.lists {
		l.p.update(key, func(e backend.PageEntry) backend.PageEntry {
			if e.Feed != nil {
				g := *e.Feed
				g.Liked, g.Stats.Likes = f.Liked, f.Stats.Likes
				g.AuthorFollowed = f.AuthorFollowed
				if g.Vote != nil && f.Vote != nil {
					vote := *g.Vote
					vote.Voters, vote.Opinions = f.Vote.Voters, f.Vote.Opinions
					g.Vote = &vote
				}
				e.Feed = &g
			}
			return e
		})
	}
}

func (l *pageList) setChosen(i int) {
	if i != l.chosen.GetUntracked() {
		l.chosen.Set(i)
		if l.onChoose != nil {
			l.onChoose(i)
		}
	}
}

// choose keeps the leading cards while the new selection loads.
func (l *pageList) choose(c *backend.Card, i int) {
	if i == l.chosen.GetUntracked() || i >= len(c.Items) {
		return
	}
	l.setChosen(i)
	l.url, l.title = "", ""
	if i != l.inlineTab {
		l.url, l.title = c.Items[i].URL, c.Items[i].Title
	}
	l.p.cursor, l.contentURL = backend.ListCursor{}, ""
	l.p.setItems(l.head)
	l.p.hasMore.Set(true)
	l.p.moreErr.Set("")
	l.p.restart()
}

// filterEntries leaves out the posts the rules hide.
func filterEntries(entries []backend.PageEntry, f *backend.BlockFilter) []backend.PageEntry {
	if f == nil {
		return entries
	}
	entries = slices.DeleteFunc(slices.Clone(entries), f.HidesEntry)
	for i, e := range entries {
		if e.Feed != nil && e.Feed.HotReply != nil && f.HidesReply(*e.Feed.HotReply) {
			feed := *e.Feed
			feed.HotReply = nil
			entries[i].Feed = &feed
		}
	}
	return entries
}

// openCardItem follows an item of a card: to its page in the app where it has
// one, to a web view for the site's own tools, else in the browser.
func (a *App) openCardItem(it backend.CardItem) {
	switch it.URL {
	case backend.MyHistoryURL:
		a.openHistory()
		return
	case backend.MyCollectionsURL, backend.MyRecentVisitsURL:
		a.openList(it.Title, it.URL)
		return
	}
	if link, err := url.Parse(it.URL); err == nil && link.Path == "/user/userFollowList" && (link.Host == "" || backend.IsCoolapkHost(link.Hostname())) {
		if uid := link.Query().Get("uid"); uid != "" {
			a.nav.Push(route{kind: routeFollows, id: uid, title: it.Title})
			return
		}
	}
	target := backend.ResolveLink(it.URL)
	if target.Title == "" {
		target.Title = it.Title
	}
	switch {
	case a.openInApp(target) || target.URL == "":
	case showsInApp(target.URL):
		a.openWebPage(it.Title, target.URL)
	default:
		a.openWeb(target.URL)
	}
}

// cardView shows a card of a server page, rebuilt as its row moves to
// another card.
func (a *App) cardView(cx *core.Scope, get func() backend.PageEntry, l *pageList) core.Node {
	return a.cardViewWithStyle(cx, get, l, cardFullWidth)
}

func channelRow(getLine func() entryLine, style core.Style, cells []core.Node) core.View {
	style.Direction, style.Gap = core.Row, staggerGap
	return core.View{Class: "bg-surface-container-low", Style: style, Children: cells, StyleFunc: func() core.Style {
		return core.Style{Padding: core.Edges{Top: getLine().topGap, Left: cardInset, Right: cardInset, Bottom: staggerGap}}
	}}
}

// channelSections shares one row between related cards. Only their kinds
// and count are fixed for the row key. Each card follows the current entry.
func (a *App) channelSections(cx *core.Scope, sections []backend.PageEntry, getLine func() entryLine, l *pageList) core.Node {
	first := sections[0].Card.Kind
	card := func(i int) core.Node {
		placement := cardInColumn
		if len(sections) == 1 {
			placement = cardPanel
		} else if first == backend.CardProductList && sections[i].Card.Kind == backend.CardIcons {
			placement = cardBesideProducts
		}
		return a.cardViewWithStyle(cx, func() backend.PageEntry { return getLine().sections[i] }, l, placement)
	}
	if first == backend.CardTitle {
		return readingRow(row(core.Style{AlignItems: core.AlignCenter, Gap: 16, Padding: core.Symmetric(0, 8)}, "bg-background",
			column(core.Style{Width: core.Pt(240)}, "", card(0)), column(fill, "", card(1))))
	}
	if len(sections) == 3 && sections[1].Card.Kind == backend.CardNote {
		return row(core.Style{AlignItems: core.AlignCenter}, "bg-background",
			column(core.Style{Width: core.Pct(55)}, "", card(2)),
			column(fill.Merge(core.Style{AlignItems: core.AlignEnd}), "", card(1)))
	}
	if hasChannelBanner(sections) {
		right := []core.Node{card(1)}
		if len(sections) == 3 {
			right = append(right, card(2))
		}
		return row(core.Style{AlignItems: core.AlignCenter, Padding: core.Symmetric(0, 4), Gap: staggerGap}, "bg-background",
			column(fill, "", card(0)), column(fill, "", right...))
	}
	panels := make([]core.Node, len(sections))
	for i := range sections {
		style := fill.Merge(core.Style{CornerRadius: 12, BorderCurve: cornerCurve, Overflow: core.Hidden})
		if sections[i].Card.Kind == backend.CardLogos {
			style.JustifyContent = core.JustifyCenter
		}
		panels[i] = column(style, "bg-background", card(i))
	}
	return channelRow(getLine, core.Style{}, panels)
}

type cardPlacement uint8

const (
	cardFullWidth cardPlacement = iota
	cardGrouped
	cardPanel
	cardInColumn
	cardBesideProducts
)

func (a *App) cardViewWithStyle(cx *core.Scope, get func() backend.PageEntry, l *pageList, placement cardPlacement) core.Node {
	grouped := placement == cardGrouped
	card := core.NewMemo(cx, func() *backend.Card { return get().Card })
	return core.Dynamic(func(cx *core.Scope) core.Node {
		c := card.Get()
		if c == nil {
			return core.Group{}
		}
		open := a.openCardItem
		if l != nil && l.openCardTitle != nil {
			open = l.openCardTitle
		}
		var body core.Node
		switch c.Kind {
		case backend.CardBanner:
			body = a.bannerCard(cx, c)
		case backend.CardImageGrid:
			body = a.imageGridCard(cx, c)
		case backend.CardIcons:
			body = a.iconsCard(cx, c, placement)
		case backend.CardChips:
			body = a.chipsCard(cx, c)
		case backend.CardList:
			if len(c.Results) > 0 {
				return a.searchPreview(cx, c, open)
			}
			body = a.listCard(cx, c, grouped)
		case backend.CardTimeline:
			body = a.timelineCard(cx, c)
		case backend.CardProductList:
			body = a.ratedListCard(cx, c, placement)
		case backend.CardProductHighlights:
			body = a.productHighlights(cx, c)
		case backend.CardLowestPrice:
			return lowestPriceCard(c)
		case backend.CardEntries:
			body = a.cardEntries(cx, c, placement)
		case backend.CardMiniLinks:
			body = a.miniLinksCard(cx, c)
		case backend.CardFollowedProducts:
			body = a.pairsCard(cx, c)
		case backend.CardDeviceEnvironment:
			return core.Group{}
		case backend.CardAvatars, backend.CardTopicStrip:
			if c.Kind == backend.CardTopicStrip && !grouped {
				if placement == cardInColumn || placement == cardPanel {
					body = a.rankingCard(cx, c)
				} else {
					body = a.topicStrip(cx, c)
				}
				break
			}
			body = a.avatarsCard(cx, c, open, grouped)
			if !c.Inset && !grouped {
				return column(core.Style{}, "bg-background", body)
			}
		case backend.CardPairs:
			body = a.pairsCard(cx, c)
		case backend.CardRanking:
			body = a.rankingCard(cx, c)
		case backend.CardTiles:
			body = a.tilesCard(cx, c)
			if c.Title == "" {
				return body
			}
		case backend.CardLogos:
			body = a.logosCard(cx, c)
		case backend.CardScroll, backend.CardEditorial:
			body = a.recommendationStrip(cx, c, placement)
		case backend.CardTitle:
			if c.Hint {
				return column(core.Style{AlignItems: core.AlignCenter, Padding: core.Symmetric(8, 16)}, "",
					column(core.Style{MaxWidth: core.Pct(100), Padding: core.Symmetric(6, 16), CornerRadius: 16}, "bg-primary/10",
						core.Text{Content: c.Title, Class: "text-primary", Style: textStyle(textSecondary, 500)}))
			}
			if c.URL == "" {
				return cardTitle(c.Title, core.Edges{Top: 16, Right: 16, Bottom: 4, Left: 16})
			}
			body = core.Group{}
		case backend.CardFooterLink:
			btnStyle := core.Style{MinHeight: core.Pt(36), MaxWidth: core.Pct(100), Padding: core.Symmetric(0, 16), CornerRadius: 18,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
			press := func() { open(backend.CardItem{Title: c.Title, URL: c.URL}) }
			if isIOSGlass(cx) {
				button := nativeGlassText(c.Title, c.Title, "text-primary", btnStyle, nil, press)
				return column(core.Style{AlignItems: core.AlignCenter, Padding: core.Symmetric(8, 16)}, "bg-surface-container-low", button)
			}
			btnClass := "bg-background"
			if isGlassUI(cx) {
				btnStyle = glassRegular(18, true).Merge(core.Style{
					MinHeight: core.Pt(36), MaxWidth: core.Pct(100), Padding: core.Symmetric(0, 16),
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
				})
				btnClass = ""
			}
			button := tap(c.Title, press, btnStyle, btnClass,
				core.Text{Content: c.Title, MaxLines: 1, Class: "text-primary", Style: textStyle(textSecondary, 500)})
			button.HitSlop = core.Edges{Top: 6, Bottom: 6}
			return column(core.Style{AlignItems: core.AlignCenter, Padding: core.Symmetric(8, 16)}, "bg-surface-container-low", button)
		case backend.CardSelector, backend.CardTabs:
			if l == nil || l.chosen == nil {
				return core.Group{}
			}
			if c.Kind == backend.CardSelector {
				return selectorCard(c, l)
			}
			return tabsCard(c, l)
		case backend.CardButtons:
			body = a.buttonsCard(cx, c)
		case backend.CardConfigs:
			body = a.configsCard(c)
		case backend.CardNote:
			var subtitle core.Node = core.Group{}
			if c.Subtitle != "" {
				subtitle = label(c.Subtitle, textSecondary, 400, "text-on-surface-variant")
			}
			options := richOptions{size: textBody, lineHeight: feedLineHeight, class: "text-on-surface"}
			if (placement == cardFullWidth || placement == cardInColumn) && c.Title == "" && c.Subtitle == "" && multiColumn.Use(cx)() {
				options = richOptions{size: textSecondary, class: "text-on-surface-variant"}
			}
			body = core.View{Style: core.Style{Padding: core.Symmetric(12, 16), Gap: 16}, Children: []core.Node{subtitle,
				a.richText(cx, func() ([]backend.RichSpan, string) { return c.Note, "" }, options)}}
		}
		headingClass := "bg-background"
		if grouped {
			headingClass = ""
		}
		parts := []core.Node{}
		switch {
		case c.Title != "" && c.URL != "":
			// The title leads to all of what the card shows a few of.
			heading := tap(c.Title, func() { open(backend.CardItem{Title: c.Title, URL: c.URL}) },
				core.Style{Direction: core.Row, MinHeight: core.Pt(44), Padding: core.Symmetric(0, 16), Gap: 4, AlignItems: core.AlignCenter}, headingClass,
				core.Text{Content: c.Title, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 600))},
				core.Text{Content: c.More, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)},
				icon(&symbols.ChevronRight, 20, "text-on-surface-variant"))
			if c.Kind == backend.CardTitle {
				return heading
			}
			parts = append(parts, heading)
		case c.Title != "":
			if grouped {
				parts = append(parts, column(core.Style{Padding: core.Edges{Top: 12, Right: 16, Left: 16}}, "",
					label(c.Title, textBody, 600, "text-on-surface")))
			} else {
				parts = append(parts, cardTitle(c.Title, core.Edges{Top: 12, Right: 16, Left: 16}))
			}
		}
		parts = append(parts, body)
		if grouped {
			return listGroup(column(core.Style{Padding: core.Edges{Bottom: 8}}, "", parts...))
		}
		if c.Inset && placement == cardFullWidth {
			return column(core.Style{Padding: core.All(8)}, "bg-surface-container-low",
				column(core.Style{CornerRadius: 16, Overflow: core.Hidden}, "bg-background", parts...))
		}
		if !c.Continues && placement == cardFullWidth {
			parts = append(parts, core.View{Style: core.Style{Height: core.Pt(8)}, Class: "bg-surface-container-low"})
		}
		return column(core.Style{}, "bg-background", parts...)
	})
}

func cardTitle(title string, pad core.Edges) core.Node {
	return core.View{Class: "bg-background", Style: core.Style{Padding: pad}, Children: []core.Node{
		label(title, textBody, 600, "text-on-surface")}}
}

func bannerRatio(c *backend.Card) float32 {
	ratio := c.Ratio
	if ratio <= 0 {
		ratio = c.Items[0].Ratio
	}
	if ratio <= 0 {
		ratio = 3
	}
	return ratio
}

// bannerCard pages through a loop at the card's aspect ratio.
func (a *App) bannerCard(cx *core.Scope, c *backend.Card) core.Node {
	const margin = 8
	ratio := bannerRatio(c)
	strip := ratio >= bannerStrip
	pos := core.NewSignal(cx, 0)
	width := core.NewSignal(cx, core.Points(0))
	var ref core.Ref
	count := len(c.Items)
	items := c.Items
	page := 0
	if count > 1 {
		// Each end has a copy of its neighbor across the seam. Once that
		// copy is fully visible, scroll back to the identical original.
		items = make([]backend.CardItem, 0, count+2)
		items = append(items, c.Items[count-1])
		items = append(items, c.Items...)
		items = append(items, c.Items[0])
		page = 1
	}
	scrollTo := func(i int, animated bool) {
		ref.ScrollTo(core.Point{X: core.Points(i) * width.GetUntracked()}, animated)
	}
	var wheel func(core.WheelEvent) bool
	// swiping is the strip following a touchpad, each step of which ends a
	// scroll: it goes over the seam once the fingers let go.
	swiping := false
	if count > 1 && hoverable {
		wheel = pagedWheel(func(to core.Point, animated bool) {
			swiping = !animated
			ref.ScrollTo(to, animated)
		}, width.GetUntracked, len(items), func() int { return page }, func(delta int) {
			swiping = false
			if next := max(0, min(page+delta, len(items)-1)); next != page {
				scrollTo(next, true)
			}
		})
	}
	frame := fill.Merge(core.Style{CornerRadius: 12})
	limit := core.Points(0)
	if strip {
		limit = bannerStripWidth
	} else if multiColumn.Use(cx)() {
		limit = bannerMaxWidth
	}
	if limit > 0 {
		frame.Width, frame.MaxWidth, frame.AlignSelf = core.Pct(100), core.Pt(limit), core.AlignCenter
	}
	pages := make([]core.Node, len(items))
	for i, it := range items {
		pages[i] = core.View{
			StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(width.Get()), Height: core.Pct(100), Padding: core.Symmetric(0, margin)}
			},
			Children: []core.Node{tap(it.Title, func() { a.openCardItem(it) },
				frame, "bg-surface-container-high",
				a.bannerPicture(cx, it.Pic))},
		}
	}
	pager := core.Scroll{
		Horizontal: true, HideIndicator: true, Ref: &ref,
		// A single picture leaves a sideways drag to the views around it.
		Behavior: core.ScrollBehavior{Paging: true, NoScroll: count == 1},
		Style:    core.Style{Direction: core.Row},
		// The pictures keep the shape between the margins.
		StyleFunc: func() core.Style {
			w := max(width.Get()-2*margin, 0)
			if limit > 0 {
				w = min(w, limit)
			}
			return core.Style{Height: core.Pt(w / core.Points(ratio))}
		},
		OnLayout: func(b core.Bounds) {
			if b.Size.Width > 0 && absPoints(b.Size.Width-width.GetUntracked()) >= 0.5 {
				width.Set(b.Size.Width)
				if count > 1 {
					scrollTo(page, false)
				}
			}
		},
		OnScroll: func(e core.ScrollEvent) {
			if count > 1 && !e.Stale && e.Size.Width > 0 {
				page = max(0, min(int(e.Offset.X/e.Size.Width+0.5), count+1))
				pos.Set((page + count - 1) % count)
			}
		},
		OnScrollEnd: func(e core.ScrollEvent) {
			if count == 1 || swiping || e.Stale || e.Size.Width <= 0 {
				return
			}
			switch {
			case e.Offset.X < 0.5:
				page = count
				scrollTo(page, false)
			case e.Offset.X >= core.Points(count+1)*e.Size.Width-0.5:
				page = 1
				scrollTo(page, false)
			}
		},
		Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Height: core.Pct(100)}, OnWheel: wheel, Children: pages}},
	}
	parts := []core.Node{pager}
	if count > 1 {
		dots := make([]core.Node, count)
		for i := range c.Items {
			dots[i] = core.View{
				Style: core.Style{Height: core.Pt(6), CornerRadius: 3, Transition: core.Transition{Duration: 200e6, Properties: core.TransitionLayout}},
				StyleFunc: func() core.Style {
					if pos.Get() == i {
						return core.Style{Width: core.Pt(16)}
					}
					return core.Style{Width: core.Pt(6)}
				},
				ClassFunc: func() string {
					if pos.Get() == i {
						return "bg-primary"
					}
					return "bg-outline-variant"
				},
			}
		}
		parts = append(parts, row(core.Style{JustifyContent: core.JustifyCenter, Gap: 6, Padding: core.Edges{Top: 8}}, "", dots...))
	}
	return column(core.Style{Padding: core.Symmetric(8, 0)}, "", parts...)
}

// avatarsCard previews people or account shortcuts in a horizontal strip.
func (a *App) avatarsCard(cx *core.Scope, c *backend.Card, openMore func(backend.CardItem), grouped bool) core.Node {
	const size, radius = 48, 24
	width := 68 * max(1, effectiveTextScale(cx)) // names have room for as many letters at any text size
	cell := func(name string, open func(), pic core.Node) core.Node {
		return tap(name, open, core.Style{Width: core.Pt(width), FlexShrink: core.NoShrink, Gap: 6, Padding: core.Symmetric(4, 2), AlignItems: core.AlignCenter, CornerRadius: 12}, "", pic,
			tileName(name, "text-on-surface-variant", textCaption, 400))
	}
	var cells []core.Node
	items := c.Items
	if c.Kind == backend.CardAvatars {
		items = items[:min(10, len(items))]
	}
	for _, it := range items {
		var pic core.Node
		if c.Inset && !it.Round {
			pic = core.View{Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: 8, Overflow: core.Hidden},
				Children: []core.Node{a.picOf(cx, it.Pic, core.Contain, "", fillAbs)}}
		} else {
			pic = a.clippedPic(cx, it.Pic, size, size, radius)
		}
		cells = append(cells, cell(it.Title, func() { a.openCardItem(it) }, pic))
	}
	if !c.Inset && c.URL != "" {
		cells = append(cells, cell("查看更多", func() { openMore(backend.CardItem{Title: c.Title, URL: c.URL}) },
			core.View{Class: "bg-secondary-container", Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{icon(&symbols.ChevronRight, 24, "text-on-secondary-container")}}))
	}
	var viewport core.Style
	padding := core.Edges{Top: 8, Right: 8, Bottom: 4, Left: 8}
	if grouped {
		viewport = groupedCardStripStyle
		padding = groupedCardStripPadding
	}
	return sideScroll{Style: viewport, Children: []core.Node{row(core.Style{Padding: padding}, "", cells...)}}
}

var (
	groupedCardStripStyle   = core.Style{Margin: core.Symmetric(0, 12)}
	groupedCardStripPadding = core.Edges{Top: 6, Bottom: 4}
)

func (a *App) topicStrip(cx *core.Scope, c *backend.Card) core.Node {
	least := 64 * max(1, effectiveTextScale(cx))
	width := core.NewSignal(cx, core.Points(0))
	cells := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		cell := tap(it.Title, func() { a.openCardItem(it) },
			core.Style{MinWidth: core.Pt(least), FlexShrink: core.NoShrink, Gap: 6, Padding: core.Symmetric(4, 4),
				AlignItems: core.AlignCenter, CornerRadius: 12}, "",
			a.clippedPic(cx, it.Pic, 56, 56, 12),
			tileName(it.Title, "text-on-surface", textSecondary, 500))
		cell.StyleFunc = func() core.Style { return core.Style{Width: core.Pt(width.Get() / 4)} }
		cells[i] = cell
	}
	return core.View{OnLayout: func(b core.Bounds) {
		if absPoints(b.Size.Width-width.GetUntracked()) >= 0.5 {
			width.Set(b.Size.Width)
		}
	},
		Children: []core.Node{sideScroll{Children: []core.Node{
			row(core.Style{Padding: core.Symmetric(4, 0)}, "", cells...),
		}}}}
}

// Card grids follow their own container, including when the list is in a narrow pane.
func cardGrid(cx *core.Scope, cells []core.Node, padding core.Edges, base int, minWidth core.Points) core.View {
	width := core.NewSignal(cx, core.Points(0))
	return core.View{Children: cells, Style: core.Style{Display: core.DisplayGrid, Padding: padding},
		OnLayout: func(b core.Bounds) { width.Set(b.Size.Width) },
		StyleFunc: func() core.Style {
			cols := base
			if multiColumn.Use(cx)() && len(cells) > base {
				fit := max(base, int((width.Get()-padding.Left-padding.Right)/(minWidth*effectiveTextScale(cx))))
				// Spread a short last row over the preceding rows.
				rows := (len(cells) + fit - 1) / fit
				cols = max(base, (len(cells)+rows-1)/rows)
			}
			return core.Style{GridTemplateColumns: core.GridTracks(fmt.Sprintf("repeat(%d, 1fr)", cols))}
		}}
}

func (a *App) pairsCard(cx *core.Scope, c *backend.Card) core.Node {
	cells := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		cells[i] = tap(it.Title, func() { a.openCardItem(it) },
			core.Style{Direction: core.Row, MinWidth: core.Pt(0), Height: core.Pt(40), Padding: core.Symmetric(0, 8), Gap: 10, AlignItems: core.AlignCenter, CornerRadius: 8}, "",
			a.clippedPic(cx, it.Pic, 24, 24, 6),
			core.Text{Content: it.Title, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textSecondary, 400))})
	}
	return cardGrid(cx, cells, core.Edges{Top: 4, Right: 8, Bottom: 8, Left: 8}, 2, 220)
}

const topicGridThumbnailSize core.Points = 48

// Keep the server's rank order as the grid wraps.
func (a *App) rankingCard(cx *core.Scope, c *backend.Card) core.Node {
	const size = 56
	wide := multiColumn.Use(cx)()
	cells := make([]core.Node, len(c.Items))
	for n, it := range c.Items {
		var picture core.Node
		if !wide && backend.ResolveLink(it.URL).Kind == backend.LinkTopic {
			badge := rankBadge(n + 1)
			badge.Style.AlignSelf = core.AlignStart
			badge.Style.Margin = core.Edges{Left: 4}
			picture = column(core.Style{AlignSelf: core.AlignStretch, AlignItems: core.AlignCenter, Gap: 2}, "",
				badge, a.clippedPic(cx, it.Pic, topicGridThumbnailSize, topicGridThumbnailSize, topicThumbnailRadius))
		} else {
			rank := n + 1
			if c.Kind == backend.CardTopicStrip {
				rank = 0
			}
			picture = a.rankedPicture(cx, func() backend.CardItem { return it }, size, func() int { return rank })
		}
		cells[n] = tap(it.Title, func() { a.openCardItem(it) },
			core.Style{MinWidth: core.Pt(0), AlignItems: core.AlignCenter, Gap: 6, Padding: core.Symmetric(8, 4), CornerRadius: 12}, "",
			picture,
			column(core.Style{Width: core.Pct(100), AlignItems: core.AlignCenter, Gap: 3}, "",
				wrapped(cx, tileName(it.Title, "text-on-surface", textCaption, 400)),
				heatCount(func() string { return it.Hot })))
	}
	columns := 4
	if c.Kind == backend.CardTopicStrip && len(c.Items) == 10 {
		// Two rows alongside the eight ranked games.
		columns = 5
	}
	return cardGrid(cx, cells, core.Edges{Top: 4, Right: 8, Bottom: 8, Left: 8}, columns, 136)
}

// Category tiles wrap in balanced rows. Banners with a supplied ratio keep their shape.
func (a *App) tilesCard(cx *core.Scope, c *backend.Card) core.Node {
	const size, maxHeight = 76, 112
	grid := c.Ratio == 0 && multiColumn.Use(cx)()
	style := core.Style{CornerRadius: 12, Width: core.Pt(size), Height: core.Pt(size), FlexShrink: core.NoShrink}
	shade := "bg-black/40"
	overlay := fillAbs.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(4)})
	if grid {
		style = core.Style{CornerRadius: 12, MinWidth: core.Pct(100), AspectRatio: 1.5, MinHeight: core.Pt(size), MaxHeight: core.Pt(maxHeight)}
		shade = ""
		overlay.JustifyContent = core.JustifyEnd
		overlay.Padding = core.Symmetric(8, 6)
		overlay.Gradients = []core.Gradient{{Kind: core.GradientLinear, Stops: []core.ColorStop{
			{Color: core.RGBA(0, 0.8), At: core.Pct(0)},
			{Color: core.RGBA(0, 0.4), At: core.Pct(45)},
			{Color: core.RGBA(0, 0), At: core.Pct(100)},
		}}}
	} else if c.Ratio > 0 {
		style.Width, style.Height = core.Pt(104), core.Pt(104/core.Points(c.Ratio))
	}
	tiles := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		tiles[i] = tap(it.Title, func() { a.openCardItem(it) },
			style, "bg-surface-container-high",
			a.picOf(cx, it.Pic, core.Cover, "", fillAbs),
			core.View{Class: shade, Style: overlay,
				PointerEvents: core.PointerEventsNone,
				Children: []core.Node{core.Text{Content: it.Title, MaxLines: 2, Class: "text-white",
					Style: textStyle(textSecondary, 600).Merge(core.Style{TextAlign: core.TextAlignCenter})}}})
	}
	if grid {
		// Keep even a short row within a 2:1 crop of the square artwork.
		width := core.Points(len(tiles))*(2*maxHeight+staggerGap) + staggerGap
		v := cardGrid(cx, tiles, core.All(staggerGap), min(4, len(tiles)), size+staggerGap)
		v.Class = "bg-background"
		v.Style.Gap = staggerGap
		v.Style.Width, v.Style.MaxWidth, v.Style.AlignSelf = core.Pct(100), core.Pt(width), core.AlignCenter
		return v
	}
	return column(core.Style{}, "bg-background", sideScroll{Children: []core.Node{
		row(core.Style{Gap: 8, Padding: core.Symmetric(8, 8)}, "", tiles...)}})
}

// Brand logos come with white backgrounds of their own (JPEGs and
// PNGs without alpha), so each sits on a white tile of its shape.
func (a *App) logosCard(cx *core.Scope, c *backend.Card) core.Node {
	const w, h = 64, 32
	wide := multiColumn.Use(cx)()
	style := core.Style{Gap: 4, Padding: core.Symmetric(4, 0), AlignItems: core.AlignCenter, CornerRadius: 8}
	if !wide {
		style.Width = core.Pt((w + 8) * max(1, effectiveTextScale(cx)))
	}
	cell := func(it backend.CardItem) core.Node {
		return tap(it.Title, func() { a.openCardItem(it) }, style, "",
			core.View{Class: "bg-white", Style: core.Style{Width: core.Pt(w), Height: core.Pt(h), CornerRadius: 8, Overflow: core.Hidden},
				Children: []core.Node{a.picOf(cx, it.Pic, core.Cover, "", fillAbs)}},
			tileName(it.Title, "text-on-surface-variant", textCaption, 400))
	}
	if wide {
		cells := make([]core.Node, len(c.Items))
		for i, it := range c.Items {
			cells[i] = cell(it)
		}
		return cardGrid(cx, cells, core.Symmetric(8, 12), 4, 132)
	}
	var cols []core.Node
	for i := 0; i < len(c.Items); i += 2 {
		kids := []core.Node{cell(c.Items[i])}
		if i+1 < len(c.Items) {
			kids = append(kids, cell(c.Items[i+1]))
		}
		cols = append(cols, column(core.Style{Gap: 4}, "", kids...))
	}
	return sideScroll{Children: []core.Node{
		row(core.Style{Gap: 4, Padding: core.Symmetric(4, 12)}, "", cols...)}}
}

// Shortcuts share one row when they fit. Topics, products and people keep
// the server's columns for their longer names and subtitles.
func (a *App) iconsCard(cx *core.Scope, c *backend.Card, placement cardPlacement) core.Node {
	cols := c.Columns
	if cols == 0 {
		cols = 4
		if it := c.Items[0]; it.Subtitle == "" && it.Hot == "" && !it.Round {
			cols = 5
		}
	}
	if placement == cardFullWidth && c.Title == "" && len(c.Items) <= cols && multiColumn.Use(cx)() &&
		!slices.ContainsFunc(c.Items, func(it backend.CardItem) bool { return it.Subtitle != "" || it.Hot != "" || it.Round }) {
		return a.miniLinksCard(cx, c)
	}
	size := topicGridThumbnailSize
	if cols == 5 {
		size = 40
	}
	cells := make([]core.Node, len(c.Items))
	fit := wrapped
	if cols == 5 {
		fit = fitted // shortcuts have short names
	}
	for i, it := range c.Items {
		radius := size / 4
		if it.Round {
			radius = size / 2
		}
		parts := []core.Node{
			a.clippedPic(cx, it.Pic, size, size, radius),
			fit(cx, tileName(it.Title, "text-on-surface", textCaption, 500)),
		}
		if it.Hot != "" && it.Hot != "0" {
			parts = append(parts, heatCount(func() string { return it.Hot }))
		} else if it.Subtitle != "" {
			parts = append(parts, tileName(it.Subtitle, "text-on-surface-variant", textCaption, 400))
		}
		cells[i] = tap(it.Title, func() { a.openCardItem(it) },
			core.Style{AlignItems: core.AlignCenter, Gap: 6, Padding: core.Symmetric(8, 2), CornerRadius: 12, MinWidth: core.Pt(0)}, "", parts...)
	}
	if placement == cardBesideProducts {
		return core.View{Children: cells, Style: core.Style{Display: core.DisplayGrid, GridTemplateColumns: "1fr 1fr", Padding: core.All(8)}}
	}
	return cardGrid(cx, cells, core.Symmetric(4, 8), cols, 136)
}

// chipsCard is a row of assist chips that scrolls.
func (a *App) chipsCard(cx *core.Scope, c *backend.Card) core.Node {
	chips := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		var logo core.Node
		if it.Pic != "" {
			logo = a.clippedPic(cx, it.Pic, 18, 18, 5)
		}
		chips[i] = tap(it.Title, func() { a.openCardItem(it) },
			core.Style{Direction: core.Row, Height: core.Pt(32), Padding: core.Symmetric(0, 12), Gap: 6, CornerRadius: 8, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			"bg-surface-container-high", logo,
			core.Text{Content: it.Title, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 500)})
	}
	return sideScroll{Children: []core.Node{
		row(core.Style{Gap: 8, Padding: core.Symmetric(12, 16)}, "", chips...)}}
}

// listCard is a few rows with an icon, a name and a line under it.
func (a *App) listCard(cx *core.Scope, c *backend.Card, grouped bool) core.Node {
	thumbnails := slices.ContainsFunc(c.Items, func(item backend.CardItem) bool { return item.Pic != "" })
	rows := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		var thumbnail core.Node = core.Group{}
		if grouped && it.Pic != "" && it.Ratio > 1 {
			// A wide picture is a label, such as the answers' 96×48 badge:
			// near its own size, centered where an icon would be.
			const width = 32
			thumbnail = core.View{
				Style: core.Style{Width: core.Pt(40), Height: core.Pt(40), FlexShrink: core.NoShrink,
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{core.View{Style: core.Style{Width: core.Pt(width), Height: core.Pt(core.Points(width / it.Ratio))},
					Children: []core.Node{a.picOf(cx, it.Pic, core.Contain, "", fillAbs)}}},
			}
		} else if grouped && it.Pic != "" && !it.Round {
			thumbnail = core.View{
				Style:    core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 10, Overflow: core.Hidden, FlexShrink: core.NoShrink},
				Children: []core.Node{a.picOf(cx, it.Pic, core.Contain, "", fillAbs)},
			}
		} else if it.Pic != "" {
			radius := core.Points(10)
			if it.Round {
				radius = 20
			}
			thumbnail = a.clippedPic(cx, it.Pic, 40, 40, radius)
		} else if thumbnails {
			thumbnail = column(core.Style{Width: core.Pt(40), Height: core.Pt(40), FlexShrink: core.NoShrink, CornerRadius: 10,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "bg-surface-container-low",
				icon(&symbols.Article, 20, "text-on-surface-variant"))
		}
		lines := []core.Node{core.Text{Content: it.Title, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textSecondary, 500)}}
		if it.Subtitle != "" || !grouped {
			lines = append(lines, core.Text{Content: it.Subtitle, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)})
		}
		rows[i] = tap(it.Title, func() { a.openCardItem(it) },
			core.Style{Direction: core.Row, Padding: core.Symmetric(8, 16), Gap: 12, AlignItems: core.AlignCenter}, "",
			thumbnail, column(fill.Merge(core.Style{Gap: 2}), "", lines...))
	}
	return column(core.Style{Padding: core.Symmetric(4, 0)}, "", rows...)
}

// configsCard is the versions of a product: the name and price of each, and
// the page of its specifications.
func (a *App) configsCard(c *backend.Card) core.Node {
	rows := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		rows[i] = row(core.Style{Padding: core.Edges{Top: 12, Right: 12, Bottom: 12, Left: 16}, Gap: 12, AlignItems: core.AlignCenter, CornerRadius: 12, BorderWidth: 1}, "border-outline-variant",
			column(fill.Merge(core.Style{Gap: 2}), "",
				core.Text{Content: it.Title, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 500)},
				core.Text{Content: it.Subtitle, MaxLines: 1, Class: "text-error", Style: textStyle(textSecondary, 500)}),
			tonalButton("参数", func() { a.openCardItem(it) }))
	}
	return column(core.Style{Padding: core.Symmetric(12, 16), Gap: 8}, "", rows...)
}

// The horizontal list follows sideScroll so the same track handles
// pointer dragging and wheel routing. In a column, mount only nearby items.
func (a *App) recommendationStrip(cx *core.Scope, c *backend.Card, placement cardPlacement) core.Node {
	editorial := c.Kind == backend.CardEditorial
	width, gap, pad := core.Points(148), core.Points(12), core.Points(16)
	if editorial {
		width, gap, pad = 216, 10, 8
	}
	card := func(cx *core.Scope, item func() backend.CardItem) core.Node {
		title := func() string { return item().Title }
		pic := func() string { return item().Pic }
		open := func() { a.openCardItem(item()) }
		var v core.View
		if editorial {
			v = tap("", open, core.Style{Width: core.Pt(width), CornerRadius: 12, FlexShrink: core.NoShrink}, "bg-surface-container-high",
				a.clippedPicFrom(cx, pic, width, width*0.45, 0),
				core.Text{ContentFunc: title, MaxLines: 2, Class: "text-on-surface", Style: textStyle(textSecondary, 600).Merge(core.Style{Padding: core.Symmetric(8, 12), MinHeight: core.Pt(52)})})
		} else {
			v = tap("", open, core.Style{Width: core.Pt(width), Gap: 6, CornerRadius: 12}, "",
				a.clippedPicFrom(cx, pic, width, width*3/4, 12),
				core.Text{ContentFunc: title, MaxLines: 2, Class: "text-on-surface", Style: textStyle(textCaption, 500)},
				core.Text{ContentFunc: func() string { return item().Subtitle }, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)})
		}
		v.LabelFunc = title
		return v
	}
	padding := core.Symmetric(12, pad)
	if placement != cardInColumn {
		items := make([]core.Node, len(c.Items))
		for i, it := range c.Items {
			items[i] = card(cx, func() backend.CardItem { return it })
		}
		return sideScroll{Children: []core.Node{row(core.Style{Gap: gap, Padding: padding}, "", items...)}}
	}
	scale := effectiveTextScale(cx)
	height := width*3/4 + 12 + 3*lineHeight(textCaption)*scale
	if editorial {
		height = width*0.45 + max(52, 16+2*lineHeight(textSecondary)*scale)
	}
	list := core.List{
		Horizontal: true, Viewport: core.ListViewportParent,
		EstimatedSize: width, Gap: gap, Style: core.Style{Height: core.Pt(height + 24), Padding: padding, FlexShrink: core.NoShrink},
		Count: func() int { return len(c.Items) },
		Row: func(cx *core.Scope, r core.ListRow) core.Node {
			return card(cx, func() backend.CardItem { return c.Items[r.Index()] })
		},
	}
	return sideScroll{
		NativeWheel: true,
		Style:       core.Style{Height: core.Pt(height + 24)},
		Children:    []core.Node{list},
	}
}

// selectorCard is filter chips over the list they choose.
func selectorCard(c *backend.Card, l *pageList) core.Node {
	return selectorRow(c, l, core.Edges{Top: 12, Bottom: 8}, nil, nil)
}

func selectorRow(c *backend.Card, l *pageList, padding core.Edges, offset *core.AnimatedValue, decorate func(int, core.View) core.View) core.View {
	chips := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		on := func() bool { return l != nil && l.chosen.Get() == i }
		press := func() {
			if l != nil {
				l.choose(c, i)
			}
		}
		if decorate != nil {
			chips[i] = decorate(i, chip(it.Title, on, press, false))
		} else {
			chips[i] = compactChip(it.Title, on, press)
		}
	}
	padding.Left, padding.Right = 16, 16
	return core.View{Class: "bg-background", Children: []core.Node{
		sideScroll{OffsetValues: core.AnimatedXY{X: offset}, Children: []core.Node{
			row(core.Style{Gap: 8, Padding: padding}, "", chips...)}},
	}}
}

// tabsCard is the tabs of a page: MD3 primary tabs as the home's, which
// choose the list below them.
func tabsCard(c *backend.Card, l *pageList) core.Node {
	tabs := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		on := func() bool { return l != nil && l.chosen.Get() == i }
		tabs[i] = pressable(core.View{
			Role: core.RoleTab, Label: it.Title,
			Style: core.Style{Height: core.Pct(100), Padding: core.Symmetric(0, 16), JustifyContent: core.JustifyEnd, AlignItems: core.AlignCenter, Overflow: core.Hidden},
			OnPress: func(core.PressEvent) {
				if l != nil {
					l.choose(c, i)
				}
			},
			Children: []core.Node{
				column(core.Style{Gap: 12, AlignItems: core.AlignCenter}, "",
					core.Text{Content: it.Title, MaxLines: 1, Style: textStyle(textSecondary, 500),
						ClassFunc: func() string {
							if on() {
								return "text-primary"
							}
							return "text-on-surface-variant"
						}},
					core.View{Class: "bg-primary", Style: core.Style{Height: core.Pt(3), Width: core.Pct(100), CornerRadii: core.Corners{TopLeft: 3, TopRight: 3}},
						StyleFunc: func() core.Style {
							if on() {
								return core.Style{Opacity: core.Alpha(1)}
							}
							return core.Style{Opacity: core.Alpha(0)}
						}},
				),
			},
		})
	}
	return column(core.Style{}, "bg-background",
		sideScroll{Style: core.Style{Height: core.Pt(48), FlexGrow: 0},
			Children: []core.Node{row(core.Style{Height: core.Pct(100), Padding: core.Symmetric(0, 8)}, "", tabs...)}},
		core.View{Style: core.Style{Height: core.Pt(1)}, Class: "bg-outline-variant"},
	)
}

// buttonsCard is pictures side by side, each as wide as the others and as
// tall as its shape.
func (a *App) buttonsCard(cx *core.Scope, c *backend.Card) core.Node {
	cells := make([]core.Node, len(c.Items))
	for i, it := range c.Items {
		ratio := it.Ratio
		if ratio <= 0 {
			ratio = 2.4
		}
		// The shape is on a child of the cell: a cell that grows along the row
		// with a shape of its own came out with no height.
		cells[i] = column(fill, "", tap(it.Title, func() { a.openCardItem(it) },
			core.Style{AspectRatio: ratio, CornerRadius: 12}, "bg-surface-container-high",
			a.picOf(cx, it.Pic, core.Cover, "", fillAbs)))
	}
	return row(core.Style{Gap: 8, Padding: core.Symmetric(12, 16)}, "", cells...)
}

func (a *App) clippedPic(cx *core.Scope, url string, w, h, radius core.Points) core.Node {
	return a.clippedPicFrom(cx, func() string { return url }, w, h, radius)
}

// An image's own corner radius does not clip what it draws, the view around it does.
func (a *App) clippedPicFrom(cx *core.Scope, url func() string, w, h, radius core.Points) core.View {
	return core.View{
		Style:    core.Style{Width: core.Pt(w), Height: core.Pt(h), CornerRadius: radius, Overflow: core.Hidden, FlexShrink: core.NoShrink},
		Children: []core.Node{a.pic(cx, url, core.Cover, "", fillAbs)}}
}
