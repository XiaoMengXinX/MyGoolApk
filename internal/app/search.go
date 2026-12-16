package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/telemetry"
)

const searchTypingDelay = 250 * time.Millisecond

var searchTabs = [...]pageTab{
	backend.SearchAll:       {Title: "综合", Kind: tabPage},
	backend.SearchProducts:  {Title: "数码", Kind: tabPage, URL: "tab://product"},
	backend.SearchFeeds:     {Title: "动态", Kind: tabPage, URL: "tab://feed"},
	backend.SearchTopics:    {Title: "话题", Kind: tabPage, URL: "tab://feedTopic"},
	backend.SearchUsers:     {Title: "用户", Kind: tabPage, URL: "tab://user"},
	backend.SearchTrades:    {Title: "二手", Kind: tabPage, URL: "tab://ershou"},
	backend.SearchQuestions: {Title: "问答", Kind: tabPage},
	backend.SearchChannels:  {Title: "看看号", Kind: tabPage, URL: "tab://dyh"},
}

type searchSubmission struct {
	keyword string
	kind    backend.SearchKind
	attempt *telemetry.Attempt
}

type searchPageState struct {
	a         *App
	cx        *core.Scope
	scope     backend.SearchQuery
	field     core.Ref
	input     *core.Signal[string]
	submitted *core.Signal[searchSubmission]
	editing   *core.Signal[bool]
	board     *searchResultTab
	header    *core.Signal[*headed]

	hot         *core.Signal[backend.SearchPage]
	hotTab      *core.Signal[string]
	hotLoading  *core.Signal[bool]
	hotErr      *core.Signal[string]
	suggestions *core.Signal[[]string]
	suggestFor  string
	suggestGen  int
	stopTimer   func() bool
}

func (a *App) searchPlaceholder() string {
	if keyword := a.searchKeyword.Get(); keyword != "" && !a.hideHotSearches.Get() {
		return keyword
	}
	return "搜索酷安"
}

func (a *App) searchPage(cx *core.Scope, scope backend.SearchQuery) core.Node {
	s := &searchPageState{
		a: a, cx: cx, scope: scope,
		input:       core.NewSignal(cx, ""),
		submitted:   core.NewSignalFunc(cx, searchSubmission{}, nil),
		editing:     core.NewSignal(cx, false),
		hot:         core.NewSignalFunc(cx, backend.SearchPage{}, nil),
		hotTab:      core.NewSignal(cx, ""),
		hotLoading:  core.NewSignal(cx, false),
		hotErr:      core.NewSignal(cx, ""),
		suggestions: core.NewSignalFunc(cx, []string(nil), nil),
	}
	if scope.Keyword != "" {
		s.submitSearch(scope.Keyword, false)
	}
	placeholder := a.searchPlaceholder
	switch {
	case scope.Topic != "" || scope.ProductID != "":
		placeholder = titled("搜索此话题的内容")
		if scope.ProductID != "" {
			placeholder = titled("搜索此板块的内容")
		}
		tab := s.resultTab(cx, "", backend.SearchFeeds)
		s.board = &tab
	case scope.UserID != "":
		placeholder = titled("搜索此用户的动态")
	default:
		s.loadHot()
	}

	input := core.Input{
		Ref:    &s.field,
		TestID: "search-field",
		Value:  s.input.Get, PlaceholderFunc: placeholder, Label: "搜索", AutoFocus: scope.Keyword == "",
		ReturnKeyType: core.ReturnKeySearch,
		OnChange:      s.typed, OnSubmit: s.submit,
		OnFocus: func() {
			s.editing.Set(true)
			s.suggest(s.input.GetUntracked())
		},
		OnBlur: s.stopEditing,
		Class:  "text-on-surface",
		Style:  func() core.Style { st := textStyle(textBody, 400); st.FlexGrow, st.MinWidth = 1, core.Pt(0); return st }(),
	}
	barHeight, fieldHeight, radius := topBarHeight, core.Points(48), core.Points(12)
	if !isGlassUI(cx) && cx.Env().Idiom() == core.IdiomPhone {
		barHeight, fieldHeight, radius = phoneRootBarHeight, phoneSearchHeight, phoneSearchHeight/2
		if s.board == nil && scope.UserID == "" {
			s.header = core.NewSignal[*headed](cx, nil)
		}
	}
	frosted := s.header != nil && a.frostedBars()
	barClass := "bg-background"
	if frosted {
		barClass = ""
	}
	field := row(fill.Merge(core.Style{Height: core.Pt(fieldHeight), CornerRadius: radius, AlignItems: core.AlignCenter, Overflow: core.Hidden}), "",
		iconAction(&symbols.Back, "返回", func() {
			s.cx.DismissKeyboard()
			a.nav.Pop()
		}),
		input,
		core.Dynamic(func(cx *core.Scope) core.Node {
			if s.input.Get() == "" {
				return core.Group{}
			}
			return iconAction(&symbols.Close, "清除", s.clear)
		}),
		iconAction(&symbols.Search, "提交搜索", func() { s.submit(s.input.GetUntracked()) })).(core.View)
	barRow := row(core.Style{Height: core.Pt(barHeight), Padding: core.Symmetric(0, 16), AlignItems: core.AlignCenter}, barClass,
		fieldFill(cx, field, "surface-container-high", frosted))
	bar := a.underStatusBar(barRow)
	if isGlassUI(cx) {
		pillStyle := fill.Merge(core.Style{
			Direction: core.Row, Height: core.Pt(40), Padding: core.Edges{Left: 14, Right: 4}, Gap: 6,
			CornerRadius: 20, BorderCurve: cornerCurve, AlignItems: core.AlignCenter, Overflow: core.Hidden,
		})
		glassBar := through(a.underStatusBar(
			through(row(core.Style{Height: core.Pt(glassChannelBarHeight(cx)), Padding: core.Symmetric(0, 12), Gap: 10, AlignItems: core.AlignCenter}, "",
				glassCircleButton(&symbols.Back, "返回", "text-on-surface", func() {
					s.cx.DismissKeyboard()
					a.nav.Pop()
				}),
				core.View{
					Style:     pillStyle,
					StyleFunc: func() core.Style { return glassSurfaceStyle(cx, 20, false) },
					Children: []core.Node{
						icon(&symbols.Search, 20, "text-on-surface-variant"),
						input,
						core.Dynamic(func(cx *core.Scope) core.Node {
							if s.input.Get() == "" {
								return core.Group{}
							}
							return plainIconAction(&symbols.Close, "清除", s.clear)
						}),
					},
				},
			)))).(core.View)
		glassBar.Class = ""
		bar = glassBar
	}
	withBar := func(body core.Node, resultsVisible func() bool) core.Node {
		if isGlassUI(cx) {
			backdrop := core.Show{When: func() bool { return !resultsVisible() }, Then: func(cx *core.Scope) core.Node {
				return glassTopBackdrop(cx)
			}}
			return glassHeader(cx, backdrop, through(readingRow(bar)), func(*core.Scope) core.Node { return body })
		}
		if frosted {
			return s.frostedBar(barRow, body)
		}
		if s.header != nil {
			return column(fill, "bg-background", a.underStatusBar(), core.View{Style: fill.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{
				core.View{Style: core.Style{FlexShrink: core.NoShrink, ZIndex: 1}, StyleFunc: func() core.Style {
					if header := s.header.Get(); header != nil {
						return core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Animated: header.lift()}
					}
					return core.Style{}
				}, Children: []core.Node{barRow}}, body,
			}})
		}
		return column(fill, "bg-background", readingRow(bar), body)
	}
	if s.board != nil {
		hasQuery := core.NewMemo(cx, func() bool { return s.board.query.Get().Keyword != "" })
		return withBar(core.Show{When: hasQuery.Get, Then: func(cx *core.Scope) core.Node {
			return a.searchResultView(cx, *s.board, listSpec{pushed: true})
		}}, hasQuery.Get)
	}
	showSuggestions := core.NewMemo(cx, func() bool {
		if scope.UserID != "" {
			return false
		}
		query := strings.TrimSpace(s.input.Get())
		return s.editing.Get() && query != "" && (isNumericFeedID(query) || len(s.suggestions.Get()) > 0)
	})
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		search := s.submitted.Get()
		if scope.UserID != "" {
			if search.keyword == "" {
				return core.Group{}
			}
			tab := s.resultTab(cx, search.keyword, backend.SearchFeeds)
			watchInitialResults(cx, tab.list, search.attempt)
			return a.searchResultView(cx, tab, listSpec{pushed: true})
		}
		if search.keyword != "" {
			return s.searchResults(cx, search, showSuggestions.Get)
		}
		return centeredPage(core.Show{When: showSuggestions.Get, Then: s.suggestionList, Else: s.discovery})
	})
	return withBar(body, func() bool { return s.submitted.Get().keyword != "" && !showSuggestions.Get() })
}

func (s *searchPageState) resultTab(cx *core.Scope, keyword string, kind backend.SearchKind) searchResultTab {
	initial := s.scope
	initial.Keyword, initial.Kind = keyword, kind
	query := core.NewSignal(cx, initial)
	l := &pageList{
		p: newQueryPager(cx, query.GetUntracked, func(ctx context.Context, q backend.SearchQuery, page int, cursor backend.ListCursor) (pageBatch[backend.PageEntry], error) {
			if q.Keyword == "" {
				return pageBatch[backend.PageEntry]{}, nil
			}
			q.Page, q.Cursor = page, cursor
			r, err := s.a.backend.Search(ctx, q)
			return pageBatch[backend.PageEntry]{items: r.Entries, hasMore: r.HasMore, cursor: r.Cursor}, err
		}, entryKey),
	}
	l.p.filter = func(rows []backend.PageEntry) []backend.PageEntry { return filterEntries(rows, s.a.blockFilter(false)) }
	s.a.watchBlocks(cx, l.p.refilter)
	s.a.trackPageList(cx, l)
	return searchResultTab{query: query, list: l}
}

func (s *searchPageState) searchResults(cx *core.Scope, search searchSubmission, suggesting func() bool) core.Node {
	a := s.a
	selected := int(search.kind)
	var tabs [len(searchTabs)]searchResultTab
	for i := range tabs {
		tabs[i] = s.resultTab(cx, search.keyword, backend.SearchKind(i))
	}
	watchInitialResults(cx, tabs[selected].list, search.attempt)
	return core.Show{When: suggesting, Then: func(cx *core.Scope) core.Node { return centeredPage(s.suggestionList(cx)) }, Else: func(cx *core.Scope) core.Node {
		g := a.newTabGroup(cx, searchTabs[:], selected)
		g.pushed = true
		glass := isGlassUI(cx)
		if s.header != nil {
			g.head = core.View{Style: core.Style{Height: core.Pt(phoneRootBarHeight)}}
			g.foldOnScroll = true
			g.frosted = a.frostedBars()
			g.clearHead = g.frosted
			g.bindHeader = func(header *headed) {
				header.editing = s.editing.Get
				s.header.Set(header)
				cx.Cleanup(func() { s.header.Set(nil) })
			}
		}
		if glass {
			if isIOSGlass(cx) && cx.Env().Idiom() == core.IdiomPhone {
				gap := glassChannelGap(cx)
				g.glassStripPadding = &core.Edges{Top: gap, Bottom: gap - searchFilterPadding(cx)}
			}
			g.wrapStrip = func(cx *core.Scope, strip, pages core.Node) core.Node {
				filters := core.Dynamic(func(cx *core.Scope) core.Node {
					controls := a.searchFilters(cx, tabs[g.selected.Get()])
					if g.glassStripPadding != nil && controls == nil {
						return core.View{Style: core.Style{Height: core.Pt(glassTabBottom - g.glassStripPadding.Bottom)}}
					}
					return controls
				})
				header := through(column(core.Style{}, "", strip, filters))
				return searchResultsHeader(cx, header, func(*core.Scope) core.Node { return pages })
			}
		}
		cx.Effect(func() { selected = g.selected.Get() })
		g.newList = func(i int) *pageList {
			l := tabs[i].list
			l.openCardTitle = func(item backend.CardItem) {
				for i, tab := range searchTabs {
					if tab.URL != "" && tab.URL == item.URL {
						g.selectTab(i)
						return
					}
				}
				a.openCardItem(item)
			}
			return l
		}
		g.listView = func(cx *core.Scope, i int, spec listSpec) core.Node {
			if s.header != nil {
				list := a.searchResultList(cx, tabs[i], spec)
				if filters := a.searchFilters(cx, tabs[i]); filters != nil {
					return s.header.GetUntracked().withFilters(cx, i, list, filters)
				}
				return list
			}
			if glass {
				return a.searchResultList(cx, tabs[i], spec)
			}
			return a.searchResultView(cx, tabs[i], spec)
		}
		return g.view(cx, nil)
	}}
}

// frostedBar lays the search bar over body under Android's frosted glass:
// the results run under the status bar and the bar, which fold away with
// them; the hot searches and suggestions start below the bar.
func (s *searchPageState) frostedBar(bar, body core.Node) core.Node {
	env := s.a.cx.Env()
	status := func() core.Points { return max(env.SafeArea().Top, 8) }
	content := core.Func(func(cx *core.Scope) core.Node {
		floatingTopInsetKey.Provide(cx, func() core.Points {
			if s.header.Get() == nil {
				return 0
			}
			return status()
		})
		return core.View{Style: fill, StyleFunc: func() core.Style {
			if s.header.Get() == nil {
				return core.Style{Padding: core.Edges{Top: status() + phoneRootBarHeight}}
			}
			return core.Style{}
		}, Children: []core.Node{body}}
	})
	// The bar folds away under the status bar, clipped at its edge.
	lane := core.View{PointerEvents: core.PointerEventsBoxNone, Style: fillAbs.Merge(core.Style{Overflow: core.Hidden, ZIndex: 1}),
		StyleFunc: func() core.Style { return core.Style{Top: core.Pt(status())} },
		Children: []core.Node{core.View{
			Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0)},
			StyleFunc: func() core.Style {
				if header := s.header.Get(); header != nil {
					return core.Style{Animated: header.lift()}
				}
				return core.Style{}
			},
			Children: []core.Node{bar},
		}}}
	return core.View{Class: "bg-background", Style: fill.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{content, lane}}
}

// The result controls sit below the input. Their backdrop extends above them
// through the status bar and the input, which are painted over it.
func searchResultsHeader(cx *core.Scope, header core.Node, content func(*core.Scope) core.Node) core.Node {
	backdrop := glassBackdropThroughTitle(cx)
	backdrop.TestID = "search-results-backdrop"
	return glassHeader(cx, backdrop, header, content)
}

func (s *searchPageState) loadHot() {
	if s.hotLoading.GetUntracked() {
		return
	}
	s.hotLoading.Set(true)
	s.hotErr.Set("")
	backgroundOn(s.cx, func(ctx context.Context) (backend.SearchPage, error) {
		return s.a.backend.Search(ctx, backend.SearchQuery{})
	},
		func(r backend.SearchPage, err error) {
			s.hotLoading.Set(false)
			if err != nil {
				s.hotErr.Set(err.Error())
				return
			}
			s.hot.Set(r)
		})
}

func (s *searchPageState) typed(text string) {
	s.input.Set(text)
	if s.board != nil {
		s.stopTypingTimer()
		keyword := strings.TrimSpace(text)
		if keyword == "" {
			s.searchBoard("")
		} else {
			s.stopTimer = s.cx.AfterFunc(searchTypingDelay, func() { s.searchBoard(keyword) })
		}
		return
	}
	s.suggest(text)
}

func (s *searchPageState) suggest(text string) {
	if s.scope.UserID != "" || s.board != nil {
		return
	}
	query := strings.TrimSpace(text)
	if query == s.suggestFor {
		return
	}
	s.clearSuggestions()
	if query == "" {
		return
	}
	s.suggestFor = query
	gen := s.suggestGen
	s.stopTimer = s.cx.AfterFunc(searchTypingDelay, func() {
		background(s.a, func(ctx context.Context) ([]string, error) { return s.a.backend.SearchSuggestions(ctx, query) },
			func(items []string, err error) {
				if gen != s.suggestGen {
					return
				}
				if err != nil {
					s.suggestFor = ""
					return
				}
				s.suggestions.Set(items)
			})
	})
}

func (s *searchPageState) clear() {
	s.input.Set("")
	s.submitted.Set(searchSubmission{})
	s.clearSuggestions()
	if s.board != nil {
		s.searchBoard("")
	}
}

func (s *searchPageState) stopEditing() {
	s.editing.Set(false)
	if s.board == nil {
		s.clearSuggestions()
	}
}

func (s *searchPageState) clearSuggestions() {
	s.suggestions.Set(nil)
	s.suggestFor = ""
	s.suggestGen++ // drops suggestions still on the way
	s.stopTypingTimer()
}

func (s *searchPageState) stopTypingTimer() {
	if s.stopTimer != nil {
		s.stopTimer()
		s.stopTimer = nil
	}
}

func (s *searchPageState) submit(raw string) {
	if s.board != nil {
		s.stopTypingTimer()
		s.searchBoard(strings.TrimSpace(raw))
		s.cx.DismissKeyboard()
		return
	}
	s.submitSearch(raw, true)
}

func (s *searchPageState) searchBoard(keyword string) {
	s.board.apply(func(q *backend.SearchQuery) { q.Keyword = keyword })
}

func (s *searchPageState) submitSearch(raw string, measure bool) {
	if s.scope.UserID != "" {
		s.search(raw, backend.SearchFeeds, measure)
		return
	}
	if strings.TrimSpace(raw) == "" && !s.a.hideHotSearches.GetUntracked() {
		raw = s.a.searchKeyword.GetUntracked()
	}
	s.search(raw, backend.SearchAll, measure)
}

func (s *searchPageState) search(raw string, kind backend.SearchKind, measure bool) {
	q := strings.TrimSpace(raw)
	if q == "" {
		return
	}
	s.stopEditing()
	s.cx.DismissKeyboard()
	// A pasted link of the site opens the page it names.
	if s.scope.UserID == "" && (strings.HasPrefix(q, "http://") || strings.HasPrefix(q, "https://")) {
		if t := backend.ResolveLink(q); t.Kind != backend.LinkSearch && s.a.openInApp(t) {
			return
		}
	}
	s.input.Set(q)
	if prior := s.submitted.GetUntracked(); prior.keyword != q || prior.kind != kind {
		next := searchSubmission{keyword: q, kind: kind}
		if measure {
			next.attempt = s.a.telemetry.begin(telemetry.Search)
		}
		s.submitted.Set(next)
	}
	s.a.keepSearches(prependUnique(s.a.searchHistory.GetUntracked(), q, recentSearchLimit))
}

func isNumericFeedID(query string) bool {
	return query != "" && strings.Trim(query, "0123456789") == ""
}

func (s *searchPageState) suggestionList(cx *core.Scope) core.Node {
	return core.Scroll{Style: fill, Behavior: core.ScrollBehavior{KeyboardShouldPersistTaps: core.KeyboardTapsHandled}, Children: []core.Node{glassTopSpacer(cx), core.Dynamic(func(cx *core.Scope) core.Node {
		var rows []core.Node
		add := func(title string, open func()) {
			rows = append(rows, tap(title, open, core.Style{Direction: core.Row, Height: core.Pt(56), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "",
				icon(&symbols.Search, 24, "text-on-surface-variant"),
				core.Text{Content: title, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 400)}))
		}
		if id := strings.TrimSpace(s.input.Get()); isNumericFeedID(id) {
			add("动态ID："+id, func() {
				s.cx.DismissKeyboard()
				s.a.openFeed(backend.Feed{ID: id})
			})
		}
		for _, item := range s.suggestions.Get() {
			keyword, user := strings.CutPrefix(item, "搜索用户：")
			kind := backend.SearchAll
			if user {
				kind = backend.SearchUsers
			}
			add(item, func() { s.search(keyword, kind, true) })
		}
		return column(core.Style{}, "", rows...)
	})}}
}

const searchColumnGap core.Points = 32

func (s *searchPageState) discovery(cx *core.Scope) core.Node {
	return core.Scroll{Style: fill, Behavior: core.ScrollBehavior{KeyboardShouldPersistTaps: core.KeyboardTapsHandled}, Children: []core.Node{
		glassTopSpacer(cx),
		column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 24}, "",
			core.Dynamic(func(cx *core.Scope) core.Node {
				history := s.a.searchHistory.Get()
				hot := s.hot.Get()
				if s.a.hideHotSearches.Get() {
					hot.HotSearches = nil
				}
				if s.a.hideNews.Get() {
					hot.HotRanks = slices.DeleteFunc(slices.Clone(hot.HotRanks), func(rank backend.SearchRank) bool {
						return rank.Title == "资讯热榜"
					})
				}
				var recent core.Node = core.Group{}
				if len(history) > 0 {
					recent = s.historyChips(cx, history)
				}
				if len(hot.HotSearches) > 0 {
					popular := s.hotChips(cx, hot.HotSearches)
					rankings := s.rankings(hot.HotRanks)
					if len(history) > 0 && multiColumn.Use(cx)() {
						return core.Group{row(core.Style{Gap: searchColumnGap}, "",
							column(fill, "", recent), column(fill, "", popular)), rankings}
					}
					return core.Group{recent, column(core.Style{Gap: 20}, "", popular, rankings)}
				}
				switch {
				case len(hot.HotRanks) > 0:
					return core.Group{recent, s.rankings(hot.HotRanks)}
				case s.hotLoading.Get():
					return core.Group{recent, topLoading()}
				case s.hotErr.Get() != "":
					return core.Group{recent, row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
						core.Text{Content: "搜索推荐加载失败", Class: "text-on-surface-variant", Style: fill.Merge(textStyle(textSecondary, 400))},
						textButton("重试", s.loadHot))}
				}
				return recent
			})),
		bottomSpace(24, true),
	}}
}

func (s *searchPageState) historyChips(cx *core.Scope, h []string) core.Node {
	a := s.a
	chips := make([]core.Node, 0, len(h))
	for _, keyword := range h {
		chips = append(chips, searchChip(keyword, nil, func() { s.submit(keyword) }))
	}
	return searchChipSection("搜索历史", chips, iconAction(&symbols.Delete, "清空搜索历史", func() {
		cx.ShowAlert(core.AlertConfig{
			Title: "清空搜索历史？", Cancelable: true,
			Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "清空", Role: core.AlertDestructive}},
		}, func(choice int) {
			if choice == 1 {
				a.keepSearches(nil)
			}
		})
	}))
}

func (s *searchPageState) hotChips(cx *core.Scope, items []backend.CardItem) core.Node {
	a := s.a
	chips := make([]core.Node, 0, len(items))
	for _, item := range items {
		var pic core.Node
		if item.Pic != "" {
			pic = a.digitalPicture(cx, func() string { return item.Pic }, 16, 16)
		}
		chips = append(chips, searchChip(item.Title, pic, func() {
			switch target := backend.ResolveLink(item.URL); {
			case item.URL == "":
				s.submit(item.Title)
			case target.Kind == backend.LinkSearch:
				s.submit(target.Param)
			default:
				s.cx.DismissKeyboard()
				a.openCardItem(item)
			}
		}))
	}
	return searchChipSection("热门搜索", chips, iconAction(&symbols.Refresh, "刷新热门搜索", s.loadHot))
}

func searchChip(title string, pic core.Node, pick func()) core.Node {
	children := []core.Node{core.Text{Content: title, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textSecondary, 400)}}
	if pic != nil {
		children = append([]core.Node{pic}, children...)
	}
	return tap(title, pick, core.Style{Direction: core.Row, Gap: 4, Height: core.Pt(34), Padding: core.Symmetric(0, 12), CornerRadius: 17,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "bg-surface-container-high", children...)
}

func searchChipSection(title string, chips []core.Node, action core.Node) core.Node {
	return column(core.Style{Gap: 8}, "",
		row(core.Style{Height: core.Pt(40), AlignItems: core.AlignCenter}, "",
			core.Text{Content: title, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 600))}, action),
		core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8}, Children: chips})
}

func (s *searchPageState) rankings(ranks []backend.SearchRank) core.Node {
	if len(ranks) == 0 {
		return core.Group{}
	}
	selected := func() int {
		title := s.hotTab.Get()
		return max(0, slices.IndexFunc(ranks, func(rank backend.SearchRank) bool { return rank.Title == title }))
	}
	tabs := make([]core.Node, 0, len(ranks))
	for i, rank := range ranks {
		tabs = append(tabs, pressable(core.View{Role: core.RoleTab, Label: rank.Title,
			Style:   core.Style{Padding: core.Symmetric(0, 6), Height: core.Pt(44), FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			OnPress: func(core.PressEvent) { s.hotTab.Set(rank.Title) },
			Children: []core.Node{core.Text{Content: rank.Title, MaxLines: 1, Style: textStyle(textSecondary, 600), ClassFunc: func() string {
				if selected() == i {
					return "text-primary"
				}
				return "text-on-surface-variant"
			}}, core.Show{
				When: func() bool { return selected() == i },
				Then: func(*core.Scope) core.Node {
					return core.View{Class: "bg-primary", PointerEvents: core.PointerEventsNone,
						Style: core.Style{Position: core.Absolute, Left: core.Pt(6), Right: core.Pt(6), Bottom: core.Pt(3), Height: core.Pt(3), CornerRadius: 2}}
				},
			}}}))
	}
	return column(core.Style{}, "",
		sideScroll{Style: core.Style{Height: core.Pt(44), FlexGrow: 0}, Children: []core.Node{row(core.Style{Gap: 4}, "", tabs...)}},
		core.Dynamic(func(cx *core.Scope) core.Node {
			rank := ranks[selected()]
			rows := make([]core.Node, 0, len(rank.Items))
			for i, item := range rank.Items {
				open := func() { s.cx.DismissKeyboard(); s.a.openCardItem(item) }
				rows = append(rows, tap(item.Title, open, core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Height: core.Pt(42), Gap: 8}, "",
					core.View{Style: core.Style{Width: core.Pt(28), Height: core.Pt(18), FlexShrink: core.NoShrink}, Children: []core.Node{rankBadge(i + 1)}},
					core.Text{Content: item.Title, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 400))},
					heatLine(func() string { return item.Hot }, func() string { return item.Hot }, "text-error")))
			}
			grid := cardGrid(cx, rows, core.Edges{}, 1, cardMinWidth)
			grid.Style.ColumnGap = searchColumnGap
			return grid
		}))
}

const recentSearchLimit = 10

// prependUnique moves s to the front of list, keeping at most n entries.
func prependUnique(list []string, s string, n int) []string {
	out := []string{s}
	for _, item := range list {
		if item != s && len(out) < n {
			out = append(out, item)
		}
	}
	return out
}
