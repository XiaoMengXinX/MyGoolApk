package app

import (
	"context"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestTechCalendarShowsTimeOrYear(t *testing.T) {
	card := &backend.Card{Kind: backend.CardTimeline, Title: "🗓 科技日历", Items: []backend.CardItem{
		{Title: "PICOSpacePro新品发布会", Rating: backend.ItemRating{ReleaseDate: "2026年12月02日14:30"}},
		{Title: "鸿蒙星光盛典", Rating: backend.ItemRating{ReleaseDate: "2026年12月05日"}},
		{Title: "待发布", Rating: backend.ItemRating{ReleaseDate: "2027年上半年"}},
	}}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{images: newImageStore(t.TempDir(), "")}
		return a.timelineCard(cx, card)
	}, nsgotest.Size(360, 240))
	for _, pair := range [][2]string{{"12.02", "14:30"}, {"12.05", "2026"}, {"上半年", "2027"}} {
		date := app.Find("text:" + pair[0])
		detail := app.Find("text:" + pair[1])
		if date.Bounds().Origin.Y >= detail.Bounds().Origin.Y {
			t.Errorf("%q does not appear above %q", pair[0], pair[1])
		}
	}
}

func TestDigitalRankingAlignsHeat(t *testing.T) {
	card := &backend.Card{Kind: backend.CardRanking, Items: []backend.CardItem{
		{Title: "耳机", Hot: "3150"},
		{Title: "酷态科10号超级电能充Ultra", Hot: "1.2万"},
	}}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, images: newImageStore(t.TempDir(), "")}
		return a.rankingCard(cx, card)
	}, nsgotest.Size(400, 600))
	short := app.Find("text:3150").Bounds()
	long := app.Find("text:1.2万").Bounds()
	if short.Origin.X == long.Origin.X || short.Origin.Y != long.Origin.Y {
		t.Fatalf("heat positions are not on the same row: %v and %v", short, long)
	}
}

type catalogBackend struct{ *fakeBackend }

func (b catalogBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	switch q.URL {
	case backend.ProductCategoriesURL:
		return backend.PageEntriesResult{Entries: []backend.PageEntry{
			{Kind: backend.EntryCategory, ID: "hot", Title: "热门分类", URL: "/page?url=hot"},
			{Kind: backend.EntryCategory, ID: "tablet", Title: "平板分类", URL: "/page?url=tablet"},
		}}, nil
	case "/page?url=hot":
		return backend.PageEntriesResult{Entries: []backend.PageEntry{
			{Kind: backend.EntryProduct, ID: "1", Title: "手机甲", Hot: "3150"},
			{Kind: backend.EntryProduct, ID: "2", Title: "手机乙", Hot: "1.2万"},
			{Kind: backend.EntryProduct, ID: "3", Title: "手机丙", Hot: "1.3万"},
		}}, nil
	case "/page?url=tablet":
		return backend.PageEntriesResult{Entries: []backend.PageEntry{
			{Kind: backend.EntryProduct, ID: "4", Title: "平板甲", Hot: "4850"},
		}}, nil
	}
	return b.fakeBackend.PageEntries(ctx, q)
}

func TestProductCatalogSwitchesCategory(t *testing.T) {
	app := start(t, catalogBackend{newFakeBackend()})
	app.Press("role:tab 数码")
	settle(app)
	rail := app.Find("role:tab 平板分类").Bounds()
	left, middle, right := app.Find("text:手机甲").Bounds(), app.Find("text:手机乙").Bounds(), app.Find("text:手机丙").Bounds()
	if !(rail.Origin.X < left.Origin.X && left.Origin.X < middle.Origin.X &&
		middle.Origin.X < right.Origin.X && left.Origin.Y == right.Origin.Y) {
		t.Fatalf("product grid beside category rail:\n%s", app.Dump())
	}
	app.Press("role:tab 平板分类")
	settle(app)
	if !shows(app, "text:平板甲") || shows(app, "text:手机甲") {
		t.Fatalf("selected category did not replace the grid:\n%s", app.Dump())
	}
}

func TestPartialGridRowsKeepColumns(t *testing.T) {
	const cols = 8
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, images: newImageStore(t.TempDir(), ""), localOff: core.NewSignalFunc(cx, []localFeature{localFollows}, nil)}
		flags := core.NewSignalFunc(cx, map[string]bool{}, nil)
		var rows []core.Node
		for _, count := range []int{cols, 4} {
			products := catalogRow{entries: make([]backend.PageEntry, count)}
			topics := make([]backend.TopicItem, count)
			for i := range count {
				products.entries[i].Title = "产品"
				topics[i].Title = "话题"
			}
			rows = append(rows, a.catalogGridRow(cx, func() catalogRow { return products }, cols, flags, flags, nil),
				a.topicGridRow(cx, func() []backend.TopicItem { return topics }, cols))
		}
		for _, count := range []int{3, 2} {
			tiles := make([]tradeTile, count)
			for i := range tiles {
				tiles[i] = tradeTile{title: "手机", url: "/phone"}
			}
			rows = append(rows, a.tileRow(cx, func() []tradeTile { return tiles }))
		}
		return column(core.Style{}, "", rows...)
	}, nsgotest.Size(1260, 960))
	app.Settle()
	check := func(name string, cols, tail int) {
		t.Helper()
		items := app.Query("role:button " + name)
		if len(items) != cols+tail {
			t.Fatalf("%s: got %d cells", name, len(items))
		}
		for i, item := range items[cols:] {
			first, last := items[i].WindowFrame(), item.WindowFrame()
			if first.Origin.X != last.Origin.X || first.Size.Width != last.Size.Width {
				t.Errorf("%s column %d shifted from %v to %v", name, i, first, last)
			}
		}
	}
	check("产品", cols, 4)
	check("话题", cols, 4)
	check("条目", 3, 2)
}

type phoneRatingsBackend struct{ *fakeBackend }

func (b phoneRatingsBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != backend.DigitalPhoneURL {
		return b.fakeBackend.PageEntries(ctx, q)
	}
	return backend.PageEntriesResult{Entries: []backend.PageEntry{
		{Kind: backend.EntryCard, ID: "device-env", Card: &backend.Card{Kind: backend.CardDeviceEnvironment, Items: []backend.CardItem{
			{Title: "iPhone 15", URL: "/product/15", Rating: backend.ItemRating{Score: "7.3"}},
			{Title: "iOS27", URL: "/t/iOS27", Rating: backend.ItemRating{Score: "8.2", Count: "2986"}},
		}}},
		{Kind: backend.EntryFeed, ID: b.feed.ID, Feed: &b.feed},
	}}, nil
}

func (b phoneRatingsBackend) Search(ctx context.Context, q backend.SearchQuery) (backend.SearchPage, error) {
	if q.Kind == backend.SearchProducts && q.Keyword == "iPhone 17" {
		return backend.SearchPage{Entries: []backend.PageEntry{
			{Kind: backend.EntryProduct, ID: "4283", Title: q.Keyword, Rating: backend.ItemRating{Score: "9.1", Count: "5828", OwnerCount: "4873"}},
		}}, nil
	}
	return b.fakeBackend.Search(ctx, q)
}

func TestPhoneRatingsUseThePhysicalDevice(t *testing.T) {
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return phoneRatingsBackend{newFakeBackend()}, nil
	}), nsgotest.Size(400, 800), nsgotest.Environment(core.Environment{
		OS: core.OSIOS, Idiom: core.IdiomPhone, DeviceModel: "iPhone18,3", OSVersion: core.OSVersion{Major: 27},
	}))
	app.OpenLinks("coolmarket:/" + backend.DigitalPhoneURL)
	settle(app)
	for _, label := range []string{"我的机型", "我的系统", "iPhone 17", "iOS27", "9.1", "8.2", "4873机主点评", "2986人点评"} {
		if !shows(app, "text:"+label) {
			t.Errorf("missing %q", label)
		}
	}
	if shows(app, "text:iPhone 15") || shows(app, "text:7.3") {
		t.Error("showed the reported model's rating")
	}
	phone := app.Find("role:button 查看我的机型点评").Bounds()
	system := app.Find("role:button 查看我的系统点评").Bounds()
	if phone.Origin.X >= system.Origin.X || phone.Origin.Y != system.Origin.Y {
		t.Fatalf("review actions should share a row: phone %v, system %v", phone, system)
	}
}

type channelSectionsBackend struct{ *fakeBackend }

func (b channelSectionsBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != backend.HeadlineURL {
		return b.fakeBackend.PageEntries(ctx, q)
	}
	var entries []backend.PageEntry
	add := func(kind backend.CardKind, title string, items ...string) {
		c := &backend.Card{Kind: kind, Title: title}
		for _, name := range items {
			c.Items = append(c.Items, backend.CardItem{Title: name})
		}
		entries = append(entries, backend.PageEntry{Kind: backend.EntryCard, ID: title, Card: c})
	}
	add(backend.CardTimeline, "上市新机", "新机甲")
	add(backend.CardTimeline, "即将上市", "新机乙")
	add(backend.CardProductList, "屏幕榜", "屏幕甲", "屏幕乙")
	add(backend.CardProductList, "续航榜", "续航甲")
	add(backend.CardProductList, "音质榜", "音质甲")
	add(backend.CardProductList, "最新产品", "产品甲", "产品乙", "产品丙")
	add(backend.CardIcons, "产品分区", "入口甲", "入口乙", "入口丙", "入口丁")
	return backend.PageEntriesResult{Entries: entries}, nil
}

func (b channelSectionsBackend) Search(context.Context, backend.SearchQuery) (backend.SearchPage, error) {
	return backend.SearchPage{HotSearches: []backend.CardItem{{Title: "热搜样本"}}, HotRanks: []backend.SearchRank{{Title: "数码热榜", Items: []backend.CardItem{
		{Title: "联想拯救者平板超长产品名称与版本型号及规格说明", Hot: "125.8万"}, {Title: "下一项", Hot: "99万"},
	}}, {Title: "话题热榜", Items: []backend.CardItem{{Title: "热门话题"}}}}}, nil
}

func TestChannelSectionsAdaptToWindow(t *testing.T) {
	b := channelSectionsBackend{newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true, Searches: []string{"旧搜索"}}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1302, 1040), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	check := func(left, right string, beside bool) {
		t.Helper()
		a, b := app.Find("text:"+left).WindowFrame(), app.Find("text:"+right).WindowFrame()
		if beside && (b.Origin.X < a.Origin.X+a.Size.Width || b.Origin.Y != a.Origin.Y) || !beside && b.Origin.Y < a.Origin.Y+a.Size.Height {
			t.Errorf("positions of %s and %s (beside=%t): %v %v", left, right, beside, a, b)
		}
	}
	for _, w := range []core.Points{1302, 730, 1302} {
		app.Resize(w, 1040)
		settle(app)
		check("上市新机", "即将上市", w == 1302)
		check("屏幕榜", "音质榜", w == 1302)
		check("屏幕甲", "屏幕乙", false)
		if w == 1302 {
			check("最新产品", "产品分区", true)
			check("入口甲", "入口丙", false)
		}
	}
	app.Press("role:button 搜索")
	settle(app)
	check("搜索历史", "热门搜索", true)
	heat, next := app.Find("text:125.8万").WindowFrame(), app.Find("role:button 下一项").WindowFrame()
	if heat.Size.Width == 0 || next.Origin.X-heat.Origin.X-heat.Size.Width < 24 {
		t.Errorf("heat touches the next rank: %v %v", heat, next)
	}
	app.Resize(730, 1040)
	settle(app)
	check("搜索历史", "热门搜索", false)
	app.Press("role:tab 话题热榜")
	app.Press("role:button 清空搜索历史")
	app.Answer(1)
	app.Settle()
	app.Find("role:button 热门话题")
	if shows(app, "text:搜索历史") {
		t.Fatal("history remained after clearing it")
	}
}

type reviewChannel struct{ *fakeBackend }

func (b reviewChannel) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != backend.HeadlineURL {
		return b.fakeBackend.PageEntries(ctx, q)
	}
	entries := []backend.PageEntry{}
	add := func(c *backend.Card) {
		entries = append(entries, backend.PageEntry{Kind: backend.EntryCard, ID: c.Title, Card: c})
	}
	add(&backend.Card{Kind: backend.CardRanking, Title: "游戏评分", Items: []backend.CardItem{{Title: "排名第一", URL: "/t/游戏"}}})
	add(&backend.Card{Kind: backend.CardTopicStrip, Title: "热议手游", Inset: true, Items: []backend.CardItem{{Title: "热门游戏"}}})
	reviews := &backend.Card{Kind: backend.CardEntries, Title: "最新点评"}
	for i, name := range []string{"游戏甲", "游戏乙", "游戏丙"} {
		text := "短评"
		if i == 0 {
			text = "第一行\n第二行\n第三行"
		}
		f := &backend.Feed{Kind: backend.PostRating, ID: name, Target: &backend.Target{Title: name}, Rating: &backend.FeedRating{Stars: 4, Sections: []backend.RatingSection{{Title: "点评", Text: text}}}}
		reviews.Results = append(reviews.Results, backend.PageEntry{Kind: backend.EntryFeed, ID: name, Feed: f})
	}
	add(reviews)
	add(&backend.Card{Kind: backend.CardSelector, Title: "讨论区", Items: []backend.CardItem{{Title: "最新回复"}, {Title: "最近热门"}}})
	entries = append(entries, backend.PageEntry{Kind: backend.EntryFeed, ID: "post", Feed: &backend.Feed{ID: "post", Content: "列表正文"}})
	return backend.PageEntriesResult{Entries: entries}, nil
}

func TestWideReviewRowsAlign(t *testing.T) {
	b := reviewChannel{newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1302, 1100), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	settle(app)
	panel := func(name string) *nsgotest.View {
		t.Helper()
		for v := app.Find("text:" + name); v != nil; v = v.Parent {
			if v.Style.CornerRadius == 12 && v.Style.Clip && v.WindowFrame().Size.Width > 300 {
				return v
			}
		}
		t.Fatalf("missing panel for %s", name)
		return nil
	}
	left, right := panel("游戏评分").WindowFrame(), panel("热议手游").WindowFrame()
	reviews := panel("最新点评").WindowFrame()
	if left.Origin.Y != right.Origin.Y || left.Size != right.Size || right.Origin.X-left.Origin.X-left.Size.Width != staggerGap || reviews.Origin.Y-left.Origin.Y-left.Size.Height != staggerGap {
		t.Fatalf("channel panels: %v %v %v", left, right, reviews)
	}
	next := app.Find("role:button 最新回复").WindowFrame()
	post := panel("列表正文").WindowFrame()
	if next.Origin.Y-reviews.Origin.Y-reviews.Size.Height != 12+staggerGap || post.Origin.Y-next.Origin.Y-next.Size.Height != 8+staggerGap {
		t.Errorf("gaps around selector: %v %v %v", reviews, next, post)
	}
	for _, row := range [][3]string{
		{"text:游戏甲", "text:游戏乙", "text:游戏丙"},
		{"id:feed-counts >> nth=0", "id:feed-counts >> nth=1", "id:feed-counts >> nth=2"},
	} {
		first := app.Find(row[0]).WindowFrame()
		for _, other := range row[1:] {
			f := app.Find(other).WindowFrame()
			if f.Origin.X <= first.Origin.X || f.Origin.Y != first.Origin.Y {
				t.Errorf("%s and %s not aligned: %v %v", row[0], other, first, f)
			}
		}
	}

	app.Resize(930, 1100)
	settle(app)
	first := app.Find("id:feed-counts >> nth=0").WindowFrame()
	second := app.Find("id:feed-counts >> nth=1").WindowFrame()
	last := app.Find("id:feed-counts >> nth=2").WindowFrame()
	if first.Origin.Y != second.Origin.Y || last.Origin.Y <= second.Origin.Y || last.Origin.X != second.Origin.X {
		t.Errorf("wrapped review actions: %v %v %v", first, second, last)
	}
}
