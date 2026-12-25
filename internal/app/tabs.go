package app

import (
	"slices"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// tabKind is where the posts of a tab come from.
type tabKind int

const (
	tabTopics tabKind = iota
	tabFollow
	tabHeadline
	tabPage
	tabWeb
	// tabLocal shows the group's local view, the device's own list.
	tabLocal
)

// pageTab is a tab of the home, digital or discovery page. The lists are
// those of the official iOS client's tab configuration
// (mainpage_tab_config_*.json in the app bundle).
type pageTab struct {
	Title string
	Kind  tabKind
	URL   string
}

const homeHotURL = "/page?url=V9_HOME_TAB_RANKING"

func page(title, name string) pageTab {
	return pageTab{Title: title, Kind: tabPage, URL: "/page?url=" + name}
}

// The home tabs the iOS client fixes (话题, 关注, 头条) and offers, in its
// order.
var homeTabs = []pageTab{
	{Title: "话题", Kind: tabTopics},
	{Title: "关注", Kind: tabFollow},
	{Title: "头条", Kind: tabHeadline},
	{Title: "热榜", Kind: tabPage, URL: homeHotURL},
	page("快讯", "V11_HOME_TAB_NEWS"),
	page("新机", "V11_HOME_NEW"),
	page("汽车", "V11_HOME_CAR"),
	page("开箱", "V13_IOSHOME_OPENSHOW"),
	page("摄影", "V13_HOME_SHEYING"),
	page("游戏", "V15_YOUXI"),
	page("教程", "V11_HOME_TAB_JC"),
	page("外设", "V14_WAISHE"),
	page("视频", "V9_HOME_TAB_SHIPIN"),
	page("美化", "V11_HOME_MEIHUA"),
	page("问答", "V9_HOME_TAB_WENDA"),
}

var digitalTabs = []pageTab{
	{Title: "数码库", Kind: tabPage, URL: backend.ProductCategoriesURL},
	{Title: "数码", Kind: tabPage, URL: backend.DigitalHomeURL},
	{Title: "手机", Kind: tabPage, URL: backend.DigitalPhoneURL},
	{Title: "排行榜", Kind: tabPage, URL: backend.DigitalRankURL},
	page("系统", "V13_DIGITAL_ROM"),
	page("平板", "V15_PAD"),
	page("电脑", "V8_ZHUANTI_COMPUTER_20230413"),
}

// The discovery tabs, without the shop's 酷品 and 好物榜, which list goods.
var discoveryTabs = []pageTab{
	page("生活", "V15_ZHUANTI_SHENGHUO"),
	page("二手", "IOS_FIND_ERSHOU"),
	page("酷图", "V11_FIND_COOLPIC"),
	page("宠物", "V15_CHONGWU"),
	page("运动", "V15_YUNDONG"),
}

func entryKey(e backend.PageEntry) string {
	if e.ID == "" {
		return ""
	}
	return strconv.Itoa(int(e.Kind)) + ":" + e.ID
}

type webTabHooks struct {
	message func(string)
	loaded  func(*core.Ref)
}

// tabGroup is a row of tabs over pages that swipe, each tab with its own
// list.
type tabGroup struct {
	webTab func(*core.Scope, int, webTabHooks) core.Node
	a      *App
	tabs   []pageTab
	lists  []*pageList
	// local is the view of a tabLocal tab.
	local func(*core.Scope, int) core.Node
	// A search supplies its own lists and starts them when selected.
	newList  func(int) *pageList
	listView func(*core.Scope, int, listSpec) core.Node
	// pushed says the group is on a page pushed over the shell.
	pushed bool
	// head, when set, is above the tabs and scrolls away with the shown list.
	head         core.Node
	bindHeader   func(*headed)
	foldOnScroll bool
	// frosted draws the head and the tabs over a blur of the lists;
	// clearHead says the head has no background of its own.
	frosted, clearHead bool
	// liquidSort animates the handoff from a topic's sort chips to its tab bar.
	liquidSort bool
	selected   *core.Signal[int]
	// Preload the next neighbors only after the current swipe settles.
	rest    *core.Signal[int]
	width   *core.Signal[core.Points]
	slide   *pageSlide
	pages   core.Ref
	tabRefs []*core.Ref
	// jump shows page i, as the strip's taps and the back key do.
	jump func(i int, animated bool)
	// first is the tab the group opens on.
	first    int
	trailing core.Node
	// topBar, when set on iOS Liquid Glass, floats above the tab strip over the pager.
	topBar core.Node
	// wrapStrip lays out the strip and pager inside a page's own header.
	wrapStrip         func(cx *core.Scope, strip, pager core.Node) core.Node
	glassStripPadding *core.Edges
}

// scrollToTop shows the first row of the selected tab.
func (g *tabGroup) scrollToTop() {
	i := g.selected.GetUntracked()
	if g.tabs[i].Kind == tabTopics {
		return
	}
	if l := g.lists[i]; l != nil {
		if l.catalogSelection != nil {
			l = l.catalogSelection
		}
		l.p.list.ScrollTo(core.Point{}, true)
	}
}

// refresh loads the selected tab again, as a pull on its list does.
func (g *tabGroup) refresh() {
	i := g.selected.GetUntracked()
	if g.tabs[i].Kind == tabTopics {
		return
	}
	if l := g.lists[i]; l != nil {
		if l.catalogSelection != nil {
			l = l.catalogSelection
		}
		l.p.refresh(nil)
	}
}

func (g *tabGroup) refreshHeadline() {
	if l := g.lists[g.selected.GetUntracked()]; l != nil {
		l.p.refresh(nil)
		l.p.list.ScrollTo(core.Point{Y: -listRefreshRoom}, true)
	}
}

// home shows the tab the group opens on, at its first row.
func (g *tabGroup) home() {
	g.selectTab(g.first)
	g.scrollToTop()
}

// select shows tab i.
func (g *tabGroup) selectTab(i int) {
	if g.selected.GetUntracked() == i {
		return
	}
	g.selected.Set(i)
	if g.jump != nil {
		g.tabRefs[i].Reveal(core.RevealOptions{})
		g.jump(i, true)
	}
}

func (a *App) newTabGroup(cx *core.Scope, tabs []pageTab, selected int) *tabGroup {
	g := &tabGroup{
		a: a, tabs: tabs,
		lists:    make([]*pageList, len(tabs)),
		selected: core.NewSignal(cx, selected),
		first:    selected,
		rest:     core.NewSignal(cx, selected),
		width:    core.NewSignal(cx, core.Points(0)),
		tabRefs:  make([]*core.Ref, len(tabs)),
	}
	for i := range g.tabRefs {
		g.tabRefs[i] = new(core.Ref)
	}
	shown := selected
	cx.Effect(func() {
		if i := g.selected.Get(); i != shown {
			shown = i
			diaglog.Infof("nav: tab %s", g.tabs[i].Title)
			noteFrameActivity()
		}
	})
	return g
}

// list returns the list of tab i, made when first shown.
func (g *tabGroup) list(cx *core.Scope, i int) *pageList {
	if l := g.lists[i]; l != nil {
		return l
	}
	if g.newList != nil {
		l := g.newList(i)
		g.lists[i] = l
		return l
	}
	a, tab := g.a, g.tabs[i]
	var l *pageList
	switch tab.Kind {
	case tabHeadline:
		l = a.newPageList(cx, backend.HeadlineURL, tab.Title, nil, 0, "")
		if g == a.home.GetUntracked() {
			a.telemetry.watchHome(cx, l)
			logFirstContent(cx, l)
		}
	case tabFollow:
		// The follow tab leads with the server's own cards: the followed
		// accounts with news, over the groups that choose its posts.
		l = a.newPageList(cx, backend.FollowURL, tab.Title, nil, a.local.FollowGroup, "")
		l.onChoose = func(i int) {
			a.local.FollowGroup = i
			a.saveLocalState()
		}
	default:
		l = a.newPageList(cx, tab.URL, tab.Title, nil, 0, "")
	}
	// The home feed's block rules hide posts on the headline and hot tabs,
	// as the official client's do.
	if g == a.home.GetUntracked() && (tab.Kind == tabHeadline || tab.URL == homeHotURL) {
		l.homeBlocks = true
	}
	g.lists[i] = l
	return l
}

// reload fetches again the tabs of kind that were shown, as after signing in
// or out.
func (g *tabGroup) reload(kinds ...tabKind) {
	for i, tab := range g.tabs {
		for _, kind := range kinds {
			if l := g.lists[i]; tab.Kind == kind && l != nil {
				l.url, l.title, l.contentURL = "", "", ""
				l.head, l.inlineTab = nil, -1
				l.p.reset()
			}
		}
	}
}

// frostsTabs says the tabs of a page whose bar floats over a frost float
// with it, on Android's frosted bars.
func (a *App) frostsTabs(cx *core.Scope) bool {
	return !isGlassUI(cx) && a.frostedBars() && (navBackdropHostedKey.Use(cx) != nil || floatingTopInsetKey.Use(cx) != nil)
}

// view shows the tabs of g over its swiping pages.
func (g *tabGroup) view(cx *core.Scope, topics func(cx *core.Scope) core.Node) core.Node {
	var over *headed
	var listRefs []*core.Signal[*core.Ref]
	android := cx.Env().OS() == core.OSAndroid
	if g.a.frostsTabs(cx) {
		g.frosted = true
	}
	webScrolls := make(map[int]*core.Ref)
	if g.head != nil {
		listRefs = make([]*core.Signal[*core.Ref], len(g.tabs))
		for i, tab := range g.tabs {
			listRefs[i] = core.NewSignal[*core.Ref](cx, nil)
			if tab.Kind == tabWeb && !android {
				webScrolls[i] = new(core.Ref)
			}
		}
		over = newHeaded(cx, g.selected, len(g.tabs), g.foldOnScroll, func(i int) *core.Ref {
			if ref := webScrolls[i]; ref != nil {
				return ref
			}
			return listRefs[i].Get()
		})
		over.clearTabBackdrop = g.liquidSort
		over.frosted = g.frosted
		over.clearHead = g.clearHead
		over.unlisted = func(i int) bool {
			switch g.tabs[i].Kind {
			case tabTopics, tabLocal:
				return true
			case tabFollow:
				return core.Untracked(cx, g.a.usesLocalFollows)
			case tabWeb:
				return android
			}
			return false
		}
		if g.bindHeader != nil {
			g.bindHeader(over)
		}
	}
	var sorts []tabSort
	if over != nil && over.folds == nil && g.trailing == nil {
		sorts = make([]tabSort, len(g.tabs))
		for i := range sorts {
			sorts[i] = tabSort{card: core.NewSignal[*backend.Card](cx, nil), height: core.NewSignal(cx, core.Points(0))}
			if g.liquidSort {
				sorts[i].slot = core.NewSignal(cx, core.Bounds{})
				sorts[i].source = core.NewSignal[*topicSortSource](cx, nil)
				sorts[i].docked = core.NewSignal(cx, false)
				sorts[i].inBar = core.NewSignal(cx, false)
				if isMacGlass(cx) {
					sorts[i].menuOpen = core.NewSignal(cx, false)
				}
			}
		}
	}
	slide := newTabSlide(cx, g.width, len(g.tabs))
	g.slide = slide
	hasWidth := core.NewMemo(cx, func() bool { return g.width.Get() > 0 })
	pages := make([]core.Node, len(g.tabs))
	for i := range g.tabs {
		i := i
		built := false
		pages[i] = core.View{
			AccessibilityElementsHidden: func() bool { return g.selected.Get() != i },
			StyleFunc:                   slide.pageStyle(g.selected, i),
			Children: []core.Node{core.Show{
				When: func() bool {
					if !built && hasWidth.Get() {
						d := g.rest.Get() - i
						built = d >= -1 && d <= 1 || g.selected.Get() == i
					}
					return built
				},
				Then: func(cx *core.Scope) core.Node {
					navBarPageShown.Provide(cx, func() bool { return g.selected.Get() == i })
					switch g.tabs[i].Kind {
					case tabHeadline:
						scrollPage.Provide(cx, "headline")
					case tabFollow:
						scrollPage.Provide(cx, "follow")
					}
					fixedPage := func(content func(*core.Scope) core.Node) core.Node {
						if over == nil {
							return content(cx)
						}
						return column(fill, "", core.View{StyleFunc: func() core.Style {
							return core.Style{Height: core.Pt(over.totalHeight()), FlexShrink: core.NoShrink}
						}}, core.Func(func(cx *core.Scope) core.Node {
							// The room above already keeps the page under the bars.
							floatingTopInsetKey.Provide(cx, nil)
							return content(cx)
						}))
					}
					if g.tabs[i].Kind == tabTopics {
						return fixedPage(topics)
					}
					if g.tabs[i].Kind == tabLocal {
						return fixedPage(func(cx *core.Scope) core.Node { return g.local(cx, i) })
					}
					if g.tabs[i].Kind == tabWeb {
						if android && over != nil {
							hooks := over.androidWebHooks(cx, i, g.width.Get)
							return over.androidWebPage(g.webTab(cx, i, hooks))
						}
						if ref := webScrolls[i]; ref != nil {
							web := g.webTab(cx, i, webTabHooks{message: over.webScrolled(i, ref)})
							return over.webPage(i, ref, web)
						}
						return g.webTab(cx, i, webTabHooks{})
					}
					listScope := cx
					tabBody := func(cx *core.Scope) core.Node {
						l, spec := g.list(listScope, i), listSpec{pushed: g.pushed}
						if cx.Env().Desktop() {
							spec.offscreen = func() bool { return g.selected.GetUntracked() != i }
						}
						// Search and instant tabs start on selection. Sliding topics
						// also prepare neighbors once the visible list has loaded.
						if g.newList != nil || g.pushed && over != nil {
							spec.manualStart = true
							cx.Effect(func() {
								selected := g.selected.Get()
								if selected != i {
									if g.newList != nil || slide.instant() || i < selected-1 || i > selected+1 {
										return
									}
									if current := g.lists[selected]; current != nil && !current.p.loaded.Get() {
										return
									}
								}
								l.p.ensure()
							})
						}
						bind := func(scope *core.Scope, page *pageList) listSpec {
							if over == nil {
								return spec
							}
							listRefs[i].Set(&page.p.list)
							spec.hideIndicator = over.folds != nil
							return over.under(scope, i, spec, func() { page.p.items.Get(); page.p.loaded.Get() })
						}
						if g.tabs[i].URL == backend.ProductCategoriesURL {
							return g.a.productCatalog(cx, l, bind, over, i)
						}
						spec = bind(cx, l)
						if l.deviceEnvironment != nil {
							spec.header = core.Group{spec.header, g.a.currentDeviceRating(cx, l, func() bool { return g.selected.Get() == i })}
						}
						if g.listView != nil {
							return g.listView(cx, i, spec)
						}
						if sorts != nil {
							return g.sortedEntryList(cx, l, spec, over, i, sorts[i])
						}
						return g.a.entryList(cx, l, spec)
					}
					if g.tabs[i].Kind == tabFollow {
						return core.Show{When: g.a.usesLocalFollows, Then: func(cx *core.Scope) core.Node {
							if over != nil {
								listRefs[i].Set(nil)
								over.forget(i)
							}
							return fixedPage(func(cx *core.Scope) core.Node { return g.a.localFollowsList(cx, listSpec{pushed: g.pushed}) })
						}, Else: tabBody}
					}
					return tabBody(cx)
				},
			}},
		}
	}
	// The offset chooses the tab as the user drags the pages, except that
	// iOS sets the offset of a page another covers back to 0: an offset more
	// than half a page from the last one in a single report came from
	// elsewhere, and the pages go back to the selected tab. A tap's animated
	// jump (glide) moves the indicator without choosing on the way.
	last, glide := core.Points(-1), -1
	if slide.byPan {
		slide.onRest = func() { g.rest.Set(g.selected.GetUntracked()) }
		slide.onPanStart = func(float64) { slide.onRest() }
	}
	jump := func(i int, animated bool) {
		w := g.width.GetUntracked()
		if core.Untracked(cx, slide.instant) {
			animated = false
		}
		if slide.byPan {
			g.rest.Set(i)
			slide.show(&g.pages, i, animated)
			return
		}
		// A distant tab has no neighboring viewport to slide in from.
		if delta := i - g.rest.GetUntracked(); delta < -1 || delta > 1 {
			animated = false
		}
		if animated {
			glide = i
		} else {
			g.rest.Set(i)
			glide, last = -1, core.Points(i)*w
		}
		g.pages.ScrollTo(core.Point{X: core.Points(i) * w}, animated)
	}
	g.jump = jump
	placed := false
	row := slide.row(pages, func(i int) {
		if i != g.selected.GetUntracked() {
			g.selected.Set(i)
			g.tabRefs[i].Reveal(core.RevealOptions{})
		}
	})
	scroller := core.Scroll{
		TestID:     "pages",
		Horizontal: true, HideIndicator: true, Ref: &g.pages,
		Behavior:     core.ScrollBehavior{Paging: true, NoScroll: slide.byPan},
		OffsetValues: slide.scroll(),
		Style:        fill.Merge(core.Style{Direction: core.Row}),
		// A page a back gesture previews is laid out at 0 for a moment; its
		// pages keep the width they had, or they would empty and the offset
		// would shrink to the first page. A new pager, and a width that
		// really changes, as turning the phone does, are set to the selected
		// tab.
		OnLayout: func(b core.Bounds) {
			if b.Size.Width == 0 {
				placed = false // iOS moves the offset to 0 meanwhile
				return
			}
			w := b.Size.Width
			firstPlace := !placed
			if firstPlace || absPoints(w-g.width.GetUntracked()) >= 0.5 {
				placed = true
				g.width.Set(w)
				jump(g.selected.GetUntracked(), false)
				if firstPlace {
					g.tabRefs[g.selected.GetUntracked()].Reveal(core.RevealOptions{})
				}
			}
		},
		OnScrollDragStart: func(core.ScrollEvent) { glide = -1 }, // a drag takes over a glide
		OnScrollEnd: func(e core.ScrollEvent) {
			if !slide.byPan && !e.Stale && e.Size.Width > 0 {
				g.rest.Set(g.selected.GetUntracked())
			}
		},
		OnScroll: func(e core.ScrollEvent) {
			if e.Size.Width == 0 {
				placed = false
				return
			}
			if e.Stale {
				return
			}
			off, w := e.Offset.X, e.Size.Width
			pos := off / w
			if glide >= 0 {
				if d := pos - core.Points(glide); d > -0.01 && d < 0.01 {
					glide, last = -1, off
				}
				return
			}
			if last >= 0 && (off-last > w/2 || last-off > w/2) {
				jump(g.selected.GetUntracked(), false)
				return
			}
			last = off
			if i := int(pos + 0.5); i != g.selected.GetUntracked() {
				g.selected.Set(i)
				g.tabRefs[i].Reveal(core.RevealOptions{})
			}
		},
	}
	trailing := g.trailing
	if sorts != nil {
		trailing = g.foldedChips(cx, over, sorts)
	}
	strip := g.strip(cx, trailing)
	pager := edgeBackStrip(cx, fill, slide.tabs(g.selected, scroller, row))
	if over != nil {
		return over.view(cx, g.head, strip, pager)
	}
	if g.wrapStrip != nil {
		return g.wrapStrip(cx, strip, pager)
	}
	if isGlassUI(cx) || g.frosted {
		if g.topBar != nil {
			strip = through(column(core.Style{FlexShrink: core.NoShrink}, "", g.topBar, strip))
		}
		if hosted := navBackdropHostedKey.Use(cx); hosted != nil {
			hosted.Set(true)
			cx.Cleanup(func() { hosted.Set(false) })
			return glassHeader(cx, glassBackdropThroughTitle(cx), strip, func(*core.Scope) core.Node { return pager })
		}
		if g.topBar != nil || floatingTopInsetKey.Use(cx) != nil {
			return glassFloatingHeader(cx, strip, func(*core.Scope) core.Node { return pager })
		}
	}
	return column(fill, "", strip, pager)
}

const glassTabInset core.Points = 4

func glassTabCapsuleHeight(cx *core.Scope) core.Points {
	return scaledPillHeight(cx, lineHeight(textSecondary), 32, 12) + 2*glassTabInset
}

// strip is MD3 primary tabs: each as wide as its label, the selected one in
// primary, over an outline-variant rule. On Apple Liquid Glass it becomes a
// floating glass capsule strip.
func (g *tabGroup) strip(cx *core.Scope, trailing core.Node) core.Node {
	if isGlassUI(cx) {
		capsuleH := glassTabCapsuleHeight(cx)
		titles := make([]string, len(g.tabs))
		for i, tab := range g.tabs {
			titles[i] = tab.Title
		}
		capsule := glassTabLensCapsule(cx, glassTabLensOpts{
			titles:     titles,
			selected:   g.selected.Get,
			pageWidth:  g.width.Get,
			offset:     g.slide.offset,
			tabRefs:    g.tabRefs,
			capsuleH:   capsuleH,
			liquidSort: g.liquidSort,
			onSelect:   g.selectTab,
			onReselect: func(int) { g.scrollToTop() },
		})
		barChildren := []core.Node{capsule}
		if trailing != nil {
			barChildren = append(barChildren, trailing)
		}
		barStyle := core.Style{Padding: core.Edges{Left: glassBarGutter, Right: glassBarGutter, Top: glassTabTop, Bottom: glassTabBottom}, Gap: 8, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink}
		if padding := g.glassStripPadding; padding != nil {
			barStyle.Padding.Top, barStyle.Padding.Bottom = padding.Top, padding.Bottom
		} else if g.topBar != nil {
			barStyle.Padding.Top = glassChannelGap(cx)
		}
		if g.liquidSort && isIOSGlass(cx) {
			barStyle.MinHeight = core.Pt(max(optionMenuTouchHeight, capsuleH) + glassTabTop + glassTabBottom)
		}
		barRow := through(row(barStyle, "", barChildren...))
		if g.head != nil && !g.liquidSort && floatingTopInsetKey.Use(cx) == nil {
			return core.View{PointerEvents: core.PointerEventsBoxNone, Style: core.Style{FlexShrink: core.NoShrink},
				Children: []core.Node{glassTopBackdrop(cx), barRow}}
		}
		return barRow
	}
	// centers are the middles of the tabs in the strip, known once laid out.
	centers := make([]core.Points, len(g.tabs))
	laid := core.NewSignal(cx, 0)
	tabs := make([]core.Node, len(g.tabs), len(g.tabs)+1)
	for i, tab := range g.tabs {
		i := i
		tabStyle := core.Style{Height: core.Pct(100), Padding: core.Symmetric(0, 16),
			JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter, Overflow: core.Hidden}
		tabView := core.View{
			Ref: g.tabRefs[i], Role: core.RoleTab, Label: tab.Title,
			Style: tabStyle,
			OnLayout: func(b core.Bounds) {
				if c := b.Origin.X + b.Size.Width/2; absPoints(c-centers[i]) >= 0.5 {
					centers[i] = c
					laid.Set(laid.GetUntracked() + 1)
				}
			},
			OnPress: func(core.PressEvent) {
				if g.selected.GetUntracked() == i {
					g.scrollToTop()
					return
				}
				g.selectTab(i)
			},
			Children: []core.Node{
				core.Text{Content: tab.Title, MaxLines: 1, Style: textStyle(textSecondary, 500), Class: "text-on-surface-variant",
					ClassFunc: func() string {
						if g.selected.Get() == i {
							return "text-primary"
						}
						return "text-on-surface-variant"
					}},
			},
		}
		tabs[i] = pressable(tabView)
	}
	const bar = 32
	// The indicator goes from tab to tab as the pages' offset goes from page
	// to page, on the platform's main thread.
	move := core.NewMemoFunc(cx, func() core.AnimatedNode {
		laid.Get()
		w := float64(g.width.Get())
		if len(centers) < 2 || w <= 0 {
			return nil
		}
		in, out := make([]float64, len(centers)), make([]float64, len(centers))
		for i, c := range centers {
			in[i], out[i] = float64(i)*w, float64(c-bar/2)
		}
		return core.Interpolate(g.slide.offset, core.Interpolation{Input: in, Output: out, Extrapolate: core.ExtrapolateClamp})
	}, func(a, b core.AnimatedNode) bool { return false })
	tabs = append(tabs, core.View{
		PointerEvents: core.PointerEventsNone, Class: "bg-primary",
		Style: core.Style{Position: core.Absolute, Bottom: core.Pt(0), Left: core.Pt(0), Width: core.Pt(bar), Height: core.Pt(3), CornerRadii: core.Corners{TopLeft: 3, TopRight: 3}},
		StyleFunc: func() core.Style {
			if m := move.Get(); m != nil {
				return core.Style{Animated: &core.AnimatedStyle{TranslateX: m}}
			}
			return core.Style{Left: core.Pt(centers[0] - bar/2)}
		},
	})
	scroll := sideScroll{Style: core.Style{Height: core.Pt(48)},
		Children: []core.Node{row(core.Style{Height: core.Pct(100), Padding: core.Symmetric(0, 8)}, "", tabs...)}}
	var strip core.Node = scroll
	if trailing != nil {
		viewport := core.View{Style: fill, Children: []core.Node{scroll}, OnLayout: func(b core.Bounds) {
			if b.Size.Width > 0 {
				g.tabRefs[g.selected.GetUntracked()].Reveal(core.RevealOptions{})
			}
		}}
		strip = row(core.Style{Height: core.Pt(48), AlignItems: core.AlignCenter, Padding: core.Edges{Right: 4}}, "", viewport, trailing)
	}
	class := "bg-background"
	if g.frosted {
		class = ""
	}
	return column(core.Style{FlexShrink: core.NoShrink}, class, strip,
		core.View{Style: core.Style{Height: core.Pt(1)}, Class: "bg-outline-variant"},
	)
}

// postList keeps posts from profile and topic endpoints in sync with their detail pages.
func (a *App) postList(cx *core.Scope, p *pager[backend.PageEntry], spec listSpec) core.Node {
	l := &pageList{p: p, fullPosts: true}
	a.trackPageList(cx, l)
	return a.entryList(cx, l, spec)
}

func (a *App) entryList(cx *core.Scope, l *pageList, spec listSpec) core.Node {
	return a.entryRows(cx, l, spec, func(items []backend.PageEntry) []backend.PageEntry { return items })
}

func (a *App) entryRows(cx *core.Scope, l *pageList, spec listSpec, rows func([]backend.PageEntry) []backend.PageEntry) core.Node {
	if l.deviceEnvironment != nil && spec.header == nil {
		spec.header = a.currentDeviceRating(cx, l, func() bool { return true })
	}
	if spec.empty == "" {
		spec.empty, spec.emptyHint = "暂无内容", "这里还没有可显示的内容。"
	}
	spec.bottom, spec.skeleton = 24, skeletonCard
	spec.rowType = entryRowType
	firstRank := core.NewMemo(cx, func() int {
		return slices.IndexFunc(rows(l.p.items.Get()), func(e backend.PageEntry) bool { return e.Ranked })
	})
	// Cached rows can mount before the first measurement.
	width := core.NewSignal(cx, core.Untracked(cx, func() core.Points {
		w := cx.Env().Window().Width
		if multiColumn.Use(cx)() {
			return min(w-railWidth, wideFeedMaxWidth)
		}
		return w
	}))
	spec.width = width
	// Before measurement the outer list counts an entire run as one short
	// row. When the page ends in columns, let those lists request more.
	var lastColumns string
	loadAfter := func(key string) func() {
		if spec.singlePage {
			return nil
		}
		return func() {
			if lastColumns == key {
				l.p.loadMore()
			}
		}
	}
	lines := func(items []backend.PageEntry) []entryLine {
		cols := 1
		if multiColumn.Use(cx)() {
			cols = cardColumns(width.Get())
		}
		lastColumns = ""
		if cols == 1 && l.fullPosts {
			return singleEntryLines(rows(items))
		}
		out := entryLines(rows(items), width.Get(), l.p.loaded.Get() && !l.p.hasMore.Get(), cols)
		if n := len(out); n > 0 && out[n-1].virtual {
			lastColumns = out[n-1].key
		}
		return out
	}
	view := pagerRows(cx, l.p, lines, func(line entryLine) string { return line.key }, spec,
		func(cx *core.Scope, getLine func() entryLine, _ core.ListRow) core.Node {
			return dynamicShape(cx, func() string {
				if line := getLine(); line.entry == nil {
					return line.key
				}
				return ""
			}, func(cx *core.Scope, band string) core.Node {
				if band != "" {
					line := core.Untracked(cx, getLine)
					if line.sections != nil {
						return a.channelSections(cx, line.sections, getLine, l)
					}
					if line.virtual {
						return a.cardBand(cx, line, getLine, l, loadAfter(band), spec.offscreen)
					}
					current := core.NewMemoFunc(cx, getLine, sameBand)
					return core.Dynamic(func(cx *core.Scope) core.Node { return a.staggerBand(cx, current.Get()) })
				}
				// Appending a page replaces the row slice. Unchanged rows
				// keep their rich text, image sources and bindings.
				get := core.NewMemo(cx, func() backend.PageEntry {
					if e := getLine().entry; e != nil {
						return *e
					}
					return backend.PageEntry{}
				}).Get
				index := func() int { return getLine().index }
				return a.entryView(cx, get, l, func(cx *core.Scope) core.Node {
					item := func() backend.CardItem { return catalogItem(get()) }
					if get().Timeline {
						return a.timelineRow(cx, item, func() bool { return index() == 0 }, func() bool { return index() == len(rows(l.p.items.Get()))-1 })
					}
					return a.ratedItemRow(cx, item, func() int {
						if !get().Ranked {
							return 0
						}
						return index() - firstRank.Get() + 1
					})
				})
			})
		})
	view.list.OnLoadMore = loadAfter("")
	return view
}

// entryShape is what a server page's row builds its views from: the kind
// of entry, and for a post its body and media.
type entryShape struct {
	kind            backend.EntryKind
	rated, timeline bool
	post            feedShape
	media           mediaShape
}

// entryRowType sorts a server page's rows by the views they build, so a
// reused row takes over one of the same shape. Bands go in a pool of their
// own: they rebuild from their key whatever row they take.
func entryRowType(item any) any {
	e := item.(entryLine).entry
	if e == nil {
		return "band"
	}
	shape := entryShape{kind: e.Kind, rated: e.RatingRow, timeline: e.Timeline}
	if f := e.Feed; e.Kind == backend.EntryFeed && f != nil {
		shape.post = cardShape(*f)
		shape.media = mediaShape{images: min(len(f.Images), 2), cover: f.Cover != nil, video: f.Video != nil,
			link: f.Link != nil, vote: f.Vote != nil, fw: f.Forward != nil}
	}
	return shape
}

// entryView shows a row of a server page, rebuilt as it moves to a row of
// another kind.
func (a *App) entryView(cx *core.Scope, get func() backend.PageEntry, l *pageList, rated func(*core.Scope) core.Node) core.Node {
	type presentation struct {
		kind            backend.EntryKind
		rated, timeline bool
	}
	kind := core.NewMemo(cx, func() presentation {
		e := get()
		return presentation{e.Kind, e.RatingRow, e.Timeline}
	})
	return core.Dynamic(func(cx *core.Scope) core.Node {
		style := kind.Get()
		if rated != nil && (style.rated || style.timeline) {
			return readingRow(rated(cx))
		}
		switch style.kind {
		case backend.EntryCard:
			return a.cardView(cx, get, l)
		case backend.EntryNews:
			return a.newsCard(cx, get)
		case backend.EntryOfflineEvent:
			return readingRow(a.offlineEventCard(cx, get))
		case backend.EntryFeed:
			return a.feedEntryCard(cx, get, feedDivided)
		}
		return readingRow(a.entryRow(cx, get))
	})
}

// entryRow shows a product, a category or a link as a list row.
func (a *App) entryRow(cx *core.Scope, get func() backend.PageEntry) core.Node {
	return tap("条目", func() {
		e := get()
		switch e.Kind {
		case backend.EntryProduct:
			a.openTarget(&backend.Target{Title: e.Title, ID: e.ID, Product: true})
		case backend.EntryLink:
			a.openCardItem(backend.CardItem{Title: e.Title, URL: e.URL})
		default:
			a.openList(e.Title, e.URL)
		}
	}, core.Style{Direction: core.Row, Padding: core.Symmetric(12, 16), Gap: 16, AlignItems: core.AlignCenter}, "bg-background",
		core.View{
			Style: core.Style{Width: core.Pt(48), Height: core.Pt(48), Overflow: core.Hidden, FlexShrink: core.NoShrink},
			StyleFunc: func() core.Style {
				if get().Round {
					return core.Style{CornerRadius: 24}
				}
				return core.Style{CornerRadius: 8}
			},
			Children: []core.Node{a.pic(cx, func() string { return get().LogoURL }, core.Cover, "", fillAbs)}},
		column(fill.Merge(core.Style{Gap: 2}), "",
			core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 500)},
			heatLine(func() string { return get().Hot }, func() string {
				e := get()
				if e.Hot != "" && e.Kind == backend.EntryLink {
					return itemActivity(e.Hot, e.Discussions)
				}
				return e.Subtitle
			}, "text-on-surface-variant"),
		),
		icon(&symbols.ChevronRight, 24, "text-on-surface-variant"),
	)
}

// skeletonCard is a comment-shaped placeholder that keeps the list roughly
// as tall while its first page loads.
func skeletonCard() core.Node {
	bar := func(width float32) core.Node {
		return core.View{Class: "bg-surface-container-high", Style: core.Style{Width: core.Pct(width), Height: core.Pt(12), CornerRadius: 6}}
	}
	return row(core.Style{Padding: core.Edges{Top: 12, Right: 16, Bottom: 8, Left: 16}, Gap: 12}, "bg-background",
		core.View{Class: "bg-surface-container-high", Style: core.Style{Width: core.Pt(36), Height: core.Pt(36), CornerRadius: 18, FlexShrink: core.NoShrink}},
		column(fill.Merge(core.Style{Gap: 8}), "", bar(40), bar(100), bar(70)),
	)
}

// selectorHeight is a selector card's: 32dp chips, 12dp above and 8dp below.
const selectorHeight core.Points = 52

const glassTabBottom = 8

// Keep the visible gaps above and below the category capsule equal.
var topicSortPadding = core.Edges{Top: topicHeadBottom + glassTabTop - glassTabBottom, Bottom: 4}

type tabSort struct {
	card     *core.Signal[*backend.Card]
	height   *core.Signal[core.Points]
	slot     *core.Signal[core.Bounds]
	source   *core.Signal[*topicSortSource]
	docked   *core.Signal[bool]
	inBar    *core.Signal[bool]
	menuOpen *core.Signal[bool]
}

func (s tabSort) rowHeight() core.Points {
	if s.source == nil {
		return 0
	}
	if source := s.source.Get(); source != nil {
		return source.height.Get()
	}
	return 0
}

func (s tabSort) rowHeightUntracked() core.Points {
	if s.source == nil {
		return 0
	}
	if source := s.source.GetUntracked(); source != nil {
		return source.height.GetUntracked()
	}
	return 0
}

// The cards through the selector form the list header so its fold distance
// comes from layout, even after the cards scroll out of sight.
func (g *tabGroup) sortedEntryList(cx *core.Scope, l *pageList, spec listSpec, over *headed, i int, sort tabSort) core.Node {
	prefix := core.NewMemoFunc(cx, func() []backend.PageEntry {
		items := l.p.items.Get()
		if len(l.head) == 0 {
			return nil
		}
		selector := l.head[len(l.head)-1].Card
		if selector.Kind != backend.CardSelector {
			return nil
		}
		n := slices.IndexFunc(items, func(e backend.PageEntry) bool { return e.Card == selector })
		return items[:n+1]
	}, slices.Equal[[]backend.PageEntry])
	spec.header = core.Group{spec.header, core.View{
		OnLayout: func(b core.Bounds) {
			if b.Size.Height != sort.height.GetUntracked() {
				sort.height.Set(b.Size.Height)
				over.rowsChanged(i)
			}
		},
		Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
			entries := prefix.Get()
			var selector *backend.Card
			if len(entries) > 0 {
				selector = entries[len(entries)-1].Card
			}
			sort.card.Set(selector)
			cards := make(core.Group, len(entries))
			for j, entry := range entries {
				if sort.slot != nil && entry.Card == selector {
					cards[j] = core.Dynamic(func(cx *core.Scope) core.Node {
						if cx.Env().ReduceMotion() {
							return selectorRow(selector, l, topicSortPadding, nil, nil)
						}
						return sort.inlineChips(cx, selector, l)
					})
				} else {
					cards[j] = g.a.entryView(cx, func() backend.PageEntry { return entry }, l, nil)
				}
			}
			return cards
		})},
	}}
	list := g.a.entryRows(cx, l, spec, func(items []backend.PageEntry) []backend.PageEntry {
		return items[len(prefix.Get()):]
	})
	if sort.source == nil {
		return list
	}
	return core.View{Style: fill, Children: []core.Node{list, sort.glassLayer(over, i, l)}}
}

func (s tabSort) inlineChips(cx *core.Scope, c *backend.Card, l *pageList) core.Node {
	source := &topicSortSource{
		bounds: make([]*core.Signal[core.Bounds], len(c.Items)),
		titles: make([]string, len(c.Items)),
		height: core.NewSignal(cx, core.Points(0)),
		x:      core.NewAnimatedValue(cx, 0),
	}
	row := selectorRow(c, l, topicSortPadding, source.x, func(i int, chip core.View) core.View {
		frame := core.NewSignal(cx, core.Bounds{})
		source.bounds[i], source.titles[i] = frame, c.Items[i].Title
		chip.OnLayout = frame.Set
		chip.Style.GlassEffect = core.GlassNone
		chip.Style.BackdropFilters = nil
		// The list still measures and handles presses for the chips. The native
		// layer above the list draws them so their glass can cross its edge.
		chip.Children = []core.Node{core.View{
			Style:                       core.Style{Direction: core.Row, Opacity: core.Alpha(0)},
			AccessibilityElementsHidden: func() bool { return true },
			Children:                    chip.Children,
		}}
		return chip
	})
	row.Class = ""
	row.OnLayout = func(b core.Bounds) { source.height.Set(b.Size.Height) }
	s.source.Set(source)
	cx.Cleanup(func() {
		if s.source.GetUntracked() == source {
			s.source.Set(nil)
			if s.docked != nil {
				s.docked.Set(false)
			}
			if s.inBar != nil {
				s.inBar.Set(false)
			}
		}
	})
	return row
}

// foldedChips folds the selector chips that lead the shown list, as they
// scroll under the strip, into a menu that takes space at its end while visible.
func (g *tabGroup) foldedChips(cx *core.Scope, over *headed, sorts []tabSort) core.Node {
	over.collapseExtra = func(i int) core.Points { return sorts[i].height.GetUntracked() }
	folded := core.NewSignal(cx, false)
	lastTab := -1
	fold := func(i int, y core.Points) {
		if i == g.selected.GetUntracked() {
			tabSwitched := lastTab != -1 && lastTab != i
			lastTab = i
			height := sorts[i].height.GetUntracked()
			head := over.head.GetUntracked()
			end := head + height
			liquid := g.liquidSort && !cx.Env().ReduceMotion()
			next := height > 0 && y >= end-selectorHeight/2
			if liquid {
				start := selectorDockStart(float64(head), float64(end), float64(sorts[i].rowHeightUntracked()))
				wantDock := height > 0 && float64(y) > start
				if tabSwitched {
					// Switching tabs horizontally into an already-scrolled list
					// mounts the docked menu immediately without a fly-in blink.
					alreadyDocked := height > 0 && float64(y) >= float64(end)
					if sorts[i].docked != nil {
						sorts[i].docked.Set(alreadyDocked)
					}
					if sorts[i].inBar != nil {
						sorts[i].inBar.Set(wantDock)
					}
				}
				next = wantDock || (height > 0 && sorts[i].inBar != nil && sorts[i].inBar.GetUntracked())
				if !wantDock && sorts[i].docked != nil && sorts[i].docked.GetUntracked() {
					sorts[i].docked.Set(false)
				}
			}
			if liquid && next != folded.GetUntracked() {
				cx.AnimateLayout(core.LayoutAnimation{Update: &core.LayoutTransition{
					Curve: core.LayoutSpring, Response: 360 * time.Millisecond, DampingRatio: 0.88,
				}})
				if !next && sorts[i].docked != nil {
					sorts[i].docked.Set(false)
				}
			}
			folded.Set(next)
		}
	}
	over.onScroll = fold
	cx.Effect(func() {
		i := g.selected.Get()
		over.head.Get()
		sorts[i].height.Get()
		sorts[i].rowHeight()
		if sorts[i].inBar != nil {
			sorts[i].inBar.Get()
		}
		fold(i, over.offsets[i])
	})
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if !folded.Get() {
			return nil
		}
		i := g.selected.Get()
		c := sorts[i].card.Get()
		if c == nil {
			return nil
		}
		end := float64(over.head.Get() + sorts[i].height.Get())
		l := g.lists[i]
		options := make([]option, len(c.Items))
		for k, it := range c.Items {
			options[k] = option{it.Title, strconv.Itoa(k)}
		}
		menu := optionMenuStyled(cx, "排序", core.AlignEnd, options, func() string { return strconv.Itoa(l.chosen.Get()) }, func(v string) {
			if k, err := strconv.Atoi(v); err == nil {
				l.choose(c, k)
			}
		}, optionMenuTabStrip)
		var motion *core.AnimatedStyle
		var triggerStyleFunc func() core.Style
		if g.liquidSort {
			if !cx.Env().ReduceMotion() {
				docked := sorts[i].docked
				if isIOSGlass(cx) {
					// Keep the trigger view at opacity 1 on iOS so UIButton's
					// glassButtonConfiguration initializes its material cleanly,
					// and toggle the UIButton's own hidden state on handoff.
					menu.Hidden = func() bool { return docked == nil || !docked.Get() }
				} else {
					// The native overlay keeps drawing the same capsule through docking.
					menu.menu.Style.GlassEffect = core.GlassNone
					menu.menu.Style.BackdropFilters = nil
					menu.menu.Trigger = core.View{Style: core.Style{Opacity: core.Alpha(0)}, Children: []core.Node{menu.menu.Trigger}}
					openChanged := menu.menu.OnOpenChange
					menu.menu.OnOpenChange = func(open bool, reason base.Reason) {
						openChanged(open, reason)
						sorts[i].menuOpen.Set(open)
					}
					cx.Cleanup(func() { sorts[i].menuOpen.Set(false) })
					triggerStyleFunc = func() core.Style {
						if !docked.Get() {
							return core.Style{PointerEvents: core.PointerEventsNone}
						}
						return core.Style{}
					}
				}
			}
		} else {
			in := []float64{end - float64(selectorHeight), end}
			at := func(from, to float64) core.AnimatedNode {
				return core.Interpolate(over.ys[i], core.Interpolation{Input: in, Output: []float64{from, to}, Extrapolate: core.ExtrapolateClamp})
			}
			motion = &core.AnimatedStyle{Opacity: at(0, 1), Scale: at(0.85, 1)}
		}
		trigger := core.View{
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{FlexShrink: core.NoShrink, Animated: motion},
			StyleFunc:     triggerStyleFunc,
			Children:      []core.Node{menu},
		}
		if slot := sorts[i].slot; slot != nil {
			trigger.OnLayout = func(b core.Bounds) { slot.Set(b) }
		}
		// Over glass or Android's frost the strip ends at the menu: a fade
		// would lay a lighter band over the material.
		if isGlassUI(cx) || frostedUI {
			return trigger
		}
		const fadeWidth = 16
		trigger.Style.Margin.Left = -fadeWidth
		trigger.Style.Padding.Left = fadeWidth
		trigger.StyleFunc = func() core.Style {
			palette := cx.Palette()
			background, _ := palette.Color("background")
			return core.Style{Gradients: []core.Gradient{{
				Kind: core.GradientLinear, Angle: 90,
				Stops: []core.ColorStop{
					{Color: background.Faded(0), At: core.Pt(0)},
					{Color: background, At: core.Pt(fadeWidth)},
				},
			}}}
		}
		return trigger
	})
}
