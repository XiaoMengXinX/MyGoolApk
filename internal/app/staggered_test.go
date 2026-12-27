package app

import (
	"context"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func staggerPosts(kind backend.PostKind, n int) []backend.PageEntry {
	entries := make([]backend.PageEntry, n)
	for i := range entries {
		h := 600 + 300*(i%4)
		entries[i] = backend.PageEntry{Kind: backend.EntryFeed, ID: strconv.Itoa(i), Feed: &backend.Feed{
			ID: strconv.Itoa(i), Kind: kind, Title: "二手手机",
			Images: []backend.Image{{URL: "https://image.coolapk.com/a.jpg", Width: 900, Height: h}},
		}}
	}
	return entries
}

func TestEntryLinesStaggerTradesAndPictures(t *testing.T) {
	head := backend.PageEntry{Kind: backend.EntryCard, ID: "head", Card: &backend.Card{Kind: backend.CardNote}}
	for _, c := range []struct {
		kind backend.PostKind
		cols int
	}{{backend.PostTrade, 2}, {backend.PostPicture, 3}} {
		entries := append([]backend.PageEntry{head}, staggerPosts(c.kind, 30)...)
		lines := entryLines(entries, 412, true, 1)
		if lines[0].entry == nil || lines[0].entry.ID != "head" {
			t.Fatalf("kind %v: the card before the posts left its own row: %+v", c.kind, lines[0])
		}
		seen := 0
		for _, line := range lines[1:] {
			if line.entry != nil || len(line.columns) != c.cols {
				t.Fatalf("kind %v: line = %+v, want a band of %d columns", c.kind, line, c.cols)
			}
			// A band holds the posts that come next, whichever column each is in.
			for id := seen; ; id++ {
				if !inBand(line, strconv.Itoa(id)) {
					break
				}
				seen++
			}
		}
		if seen != 30 {
			t.Fatalf("kind %v: bands hold %d posts, want 30", c.kind, seen)
		}
	}
}

func inBand(line entryLine, id string) bool {
	for _, col := range line.columns {
		for _, t := range col {
			if t.entry.ID == id {
				return true
			}
		}
	}
	return false
}

func TestEntryLinesEvenEachBand(t *testing.T) {
	const width = 412
	for _, kind := range []backend.PostKind{backend.PostPicture, backend.PostTrade} {
		_, wide := staggerColumns(kind, width)
		lines := entryLines(staggerPosts(kind, 40), width, true, 1)
		// The list's last band ends as its columns do.
		for _, line := range lines[:len(lines)-1] {
			var heights []float64
			for _, col := range line.columns {
				h := 0.0
				for _, tile := range col {
					_, natural := staggerImage(*tile.entry.Feed)
					if change := tile.ratio / natural; change < 0.8 || change > 1.25 {
						t.Fatalf("kind %v: band %s reshapes a picture by %.2f", kind, line.key, change)
					}
					h += float64(staggerHeight(*tile.entry.Feed, wide) - wide/core.Points(natural) + wide/core.Points(tile.ratio))
				}
				heights = append(heights, h)
			}
			// A band that never evened out may keep a step of a few points.
			if lo, hi := slices.Min(heights), slices.Max(heights); hi-lo > 12 {
				t.Fatalf("kind %v: band %s columns end at %v", kind, line.key, heights)
			}
		}
	}
}

func TestEntryLinesHoldTheUnevenTailUntilComplete(t *testing.T) {
	entries := staggerPosts(backend.PostPicture, 31)
	held, complete := entryLines(entries, 412, false, 1), entryLines(entries, 412, true, 1)
	count := func(lines []entryLine) int {
		n := 0
		for _, line := range lines {
			for _, col := range line.columns {
				n += len(col)
			}
		}
		return n
	}
	if count(complete) != 31 || count(held) > 31 || count(held) == 0 {
		t.Fatalf("held %d, complete %d of 31 posts", count(held), count(complete))
	}
	for i, line := range held {
		if line.key != complete[i].key {
			t.Fatalf("band %d changed when the list completed: %q -> %q", i, line.key, complete[i].key)
		}
	}
}

func TestEntryLinesKeepMixedListsOneToARow(t *testing.T) {
	entries := append(staggerPosts(backend.PostTrade, 3), staggerPosts(backend.PostText, 1)...)
	lines := entryLines(entries, 412, true, 1)
	if len(lines) != len(entries) {
		t.Fatalf("got %d lines for %d entries", len(lines), len(entries))
	}
	for i, line := range lines {
		if line.entry == nil || line.index != i {
			t.Fatalf("line %d = %+v", i, line)
		}
	}
}

// Recommendations flow with the posts while section headers stay full width.
func TestEntryLinesPutPostsInCardColumns(t *testing.T) {
	head := backend.PageEntry{Kind: backend.EntryCard, ID: "head", Card: &backend.Card{Kind: backend.CardNote}}
	entries := append([]backend.PageEntry{head}, staggerPosts(backend.PostText, 30)...)
	entries = slices.Insert(entries, 11, backend.PageEntry{Kind: backend.EntryCard, ID: "articles",
		Card: &backend.Card{Kind: backend.CardEditorial, Title: "优质图文"}})
	width := core.Points(1200)
	cols := cardColumns(width)
	if cols != 3 {
		t.Fatalf("columns at %g = %d, want 3", width, cols)
	}
	lines := entryLines(entries, width, true, cols)
	if lines[0].entry == nil || lines[0].entry.ID != "head" {
		t.Fatalf("the card before the posts left its own row: %+v", lines[0])
	}
	if len(lines) != 2 || !lines[1].virtual || len(lines[1].columns) != cols {
		t.Fatalf("the header and continuous columns took %d rows", len(lines))
	}
	for _, entry := range entries[1:] {
		if !inBand(lines[1], entry.ID) {
			t.Fatalf("missing %q in the columns", entry.ID)
		}
	}
	if cardColumns(500) != 1 {
		t.Errorf("a phone-wide list splits into columns")
	}
}

func TestCardColumnsShowTheFirstPageWhileMoreAreAvailable(t *testing.T) {
	const width = 1200 - railWidth
	entries := staggerPosts(backend.PostText, 4)
	first := entryLines(entries[:3], width, false, cardColumns(width))
	if len(first) != 1 || len(first[0].columns) != 3 {
		t.Fatal("expected the first three posts in three columns")
	}
	next := entryLines(entries, width, false, cardColumns(width))
	if len(next) != 1 || next[0].key != first[0].key {
		t.Fatal("appending a post replaced the existing band")
	}
}

type columnPages struct {
	*fakeBackend
	headers  []backend.PageEntry
	requests atomic.Int32
}

func (b *columnPages) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != backend.HeadlineURL {
		return b.fakeBackend.PageEntries(ctx, q)
	}
	b.requests.Add(1)
	var entries []backend.PageEntry
	if q.Page == 1 {
		entries = b.headers
	}
	for i := range 60 {
		f := b.feed
		f.ID = strconv.Itoa(100*q.Page + i)
		f.Content = "动态" + f.ID
		entries = append(entries, backend.PageEntry{Kind: backend.EntryFeed, ID: f.ID, Feed: &f})
	}
	return backend.PageEntriesResult{Entries: entries, HasMore: q.Page < 3}, nil
}

func TestCardColumnsScrollAndPageTogether(t *testing.T) {
	b := &columnPages{fakeBackend: newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1200, 760), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true}))
	settle(app)
	first := app.WaitFor("text:动态100", time.Second)
	list := detailList(t, first)
	if b.requests.Load() != 1 || len(app.QueryMounted("text:动态159")) != 0 {
		t.Fatalf("opening a long list made %d requests or mounted its last post", b.requests.Load())
	}
	selector := "view:" + strconv.Itoa(int(list.ID))
	// Stop with more than two screens of posts still ahead.
	height := list.Frame.Size.Height
	app.Scroll(selector, list.Content.Height-3.5*height)
	settle(app)
	if got := b.requests.Load(); got != 2 {
		t.Fatalf("with 2.5 screens remaining, made %d page requests, want 2", got)
	}
	list = app.Find(selector)
	app.ScrollTo(selector, core.Point{Y: list.Content.Height - 3.5*height})
	settle(app)
	if got := b.requests.Load(); got != 3 {
		t.Fatalf("after jumping near the end of page 2, made %d page requests, want 3", got)
	}
	app.ScrollTo(selector, core.Point{})
	settle(app)
	app.Resize(940, 760)
	settle(app)
	if app.Find("text:动态100").WindowFrame().Origin.X != app.Find("text:动态102").WindowFrame().Origin.X {
		t.Fatal("resizing to two columns did not reflow the third post")
	}
}

func TestCardColumnsKeepGridSlotsAcrossTextPosts(t *testing.T) {
	grid := backend.Feed{ID: "grid", Content: "多图动态", Images: make([]backend.Image, 4)}
	b := &columnPages{fakeBackend: newFakeBackend(), headers: []backend.PageEntry{
		{Kind: backend.EntryFeed, ID: grid.ID, Feed: &grid},
	}}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1000, 640), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomTablet}))
	settle(app)
	list := detailList(t, app.WaitFor("text:多图动态", time.Second))
	selector := "view:" + strconv.Itoa(int(list.ID))
	const image = "role:button 查看第 4 张图片"
	first := app.Find(image).ID
	app.Scroll(selector, 2500)
	settle(app)
	if shows(app, image) {
		t.Fatal("the grid is still visible among the text posts")
	}
	app.ScrollTo(selector, core.Point{})
	settle(app)
	if app.Find(image).ID != first {
		t.Fatal("scrolling through text posts rebuilt the grid")
	}
}

func TestCardColumnsResizeBelowWrappingSections(t *testing.T) {
	b := &columnPages{fakeBackend: newFakeBackend()}
	// At two columns the shortcuts wrap and push the first posts out of the list's active rows.
	for i := range 11 {
		title := "分区" + strconv.Itoa(i)
		card := &backend.Card{Kind: backend.CardPairs, Title: title, Items: make([]backend.CardItem, 10)}
		b.headers = append(b.headers, backend.PageEntry{ID: title, Kind: backend.EntryCard, Card: card})
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1302, 1000), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, OSVersion: core.OSVersion{Major: 27}, ReduceMotion: true}))
	settle(app)
	for _, w := range []core.Points{1650, 1290, 930} {
		app.Resize(w, 1000)
		app.Settle()
	}
	list := detailList(t, app.Find("text:分区0"))
	app.Scroll("view:"+strconv.Itoa(int(list.ID)), 1900)
	settle(app)
	if app.Find("text:动态100").WindowFrame().Origin.X != app.Find("text:动态102").WindowFrame().Origin.X {
		t.Fatal("third post should wrap into the first column")
	}
}

func TestCardColumnsAllowForForwardedPictures(t *testing.T) {
	entries := staggerPosts(backend.PostText, 3)
	for _, e := range entries {
		e.Feed.Images = nil
	}
	entries[0].Feed.Forward = &backend.Forward{ID: "source", Images: make([]backend.Image, 9)}
	line := entryLines(entries, 900, true, 2)[0]
	if len(line.columns[0]) != 1 || len(line.columns[1]) != 2 {
		t.Fatal("third post should fit below the shorter post, beside the forwarded pictures")
	}
}

func TestWideLayoutFillsColumnsOnWideIPhoneWindow(t *testing.T) {
	b := &columnPages{fakeBackend: newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true, HomeChannelOrder: []string{"headline", "follow"}}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(932, 800), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, ReduceMotion: true}))
	first := app.WaitFor("text:动态100", time.Second).WindowFrame()
	next := app.WaitFor("text:动态101", time.Second).WindowFrame()
	if first.Origin.Y != next.Origin.Y || next.Origin.X <= first.Origin.X {
		t.Fatalf("posts are not side by side: %v, %v", first, next)
	}
	app.Resize(390, 800)
	first = app.WaitFor("text:动态100", time.Second).WindowFrame()
	next = app.WaitFor("text:动态101", time.Second).WindowFrame()
	if first.Origin.X != next.Origin.X || next.Origin.Y <= first.Origin.Y {
		t.Fatalf("a narrow window's posts are not stacked: %v, %v", first, next)
	}
}

func TestWideTilesFillColumnsAcrossPages(t *testing.T) {
	for _, kind := range []backend.PostKind{backend.PostPicture, backend.PostTrade} {
		t.Run(strconv.Itoa(int(kind)), func(t *testing.T) {
			entries := staggerPosts(kind, 83)
			const width = 1348
			first := entryLines(entries[:19], width, false, cardColumns(width))
			all := entryLines(entries, width, true, cardColumns(width))
			if len(first) != 1 || len(all) != 1 || first[0].key != all[0].key {
				t.Fatalf("adding tiles split the list into %d rows or replaced its first row", len(all))
			}
			if len(all[0].columns) != 7 {
				t.Fatalf("got %d columns", len(all[0].columns))
			}
			seen := make(map[string]bool)
			for c, col := range all[0].columns {
				if !slices.Equal(first[0].columns[c], col[:len(first[0].columns[c])]) {
					t.Fatalf("appending a page moved or resized tiles in column %d", c)
				}
				for _, tile := range col {
					seen[tile.entry.ID] = true
					if _, ratio := staggerImage(*tile.entry.Feed); ratio != tile.ratio {
						t.Fatalf("picture %s stretched to fit a row", tile.entry.ID)
					}
				}
			}
			if len(seen) != len(entries) {
				t.Fatalf("got %d of %d tiles", len(seen), len(entries))
			}
		})
	}
}

type swipePages struct {
	*fakeBackend
	news atomic.Int32
}

func (b *swipePages) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	switch q.URL {
	case homeHotURL:
	case "/page?url=V11_HOME_TAB_NEWS":
		b.news.Add(1)
	default:
		return b.fakeBackend.PageEntries(ctx, q)
	}
	var entries []backend.PageEntry
	for i := range 16 {
		f := b.feed
		f.ID = strconv.Itoa(200 + i)
		f.Content = "热榜动态" + f.ID
		if q.URL != homeHotURL {
			f.Content = "快讯动态" + f.ID
		}
		entries = append(entries, backend.PageEntry{Kind: backend.EntryFeed, ID: f.ID, Feed: &f})
	}
	return backend.PageEntriesResult{Entries: entries}, nil
}

func TestWideSwipePreparesNextChannelAfterSettling(t *testing.T) {
	b := &swipePages{fakeBackend: newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1200, 760), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true}))
	settle(app)
	const pages = "id:pages >> nth=0"
	w := app.Find(pages).Frame.Size.Width
	headlineX := app.Find("text:第一条").WindowFrame().Origin.X
	app.ScrollTo(pages, core.Point{X: 2.35 * w})
	if x := app.Find("text:第一条").WindowFrame().Origin.X; x != headlineX {
		t.Fatalf("headline moved from %g to %g during a wide swipe", headlineX, x)
	}
	app.ScrollTo(pages, core.Point{X: 2.7 * w})
	settle(app)
	if b.news.Load() != 0 {
		t.Fatal("preloaded news while still dragging from the headline to the hot tab")
	}
	hotX := app.WaitFor("text:热榜动态200", time.Second).WindowFrame().Origin.X
	app.Scroll(pages, 0.3*w)
	settle(app)
	if x := app.Find("text:热榜动态200").WindowFrame().Origin.X; x != hotX {
		t.Fatalf("hot tab moved from %g to %g while settling", hotX, x)
	}
	if b.news.Load() != 1 {
		t.Fatalf("news requested %d times after settling", b.news.Load())
	}
	// A keyboard page turn with reduced motion reports the full step at once.
	app.ScrollTo(pages, core.Point{X: 4 * w})
	app.WaitFor("text:快讯动态200", time.Second)
	app.Scroll(pages, -w)
	app.WaitFor("text:热榜动态200", time.Second)

	app.Resize(750, 760)
	settle(app)
	narrowX := app.Find("text:热榜动态200").WindowFrame().Origin.X
	narrowW := app.Find(pages).Frame.Size.Width
	app.ScrollTo(pages, core.Point{X: 3.25 * narrowW})
	if x := app.Find("text:热榜动态200").WindowFrame().Origin.X; x >= narrowX {
		t.Fatal("narrow tab did not follow the swipe")
	}
	app.Resize(1200, 760)
	settle(app)
	if x := app.Find("text:热榜动态200").WindowFrame().Origin.X; x != hotX {
		t.Fatalf("selected tab at %g after restoring wide layout, want %g", x, hotX)
	}
}

func TestWideTouchSwipeSwitchesOnRelease(t *testing.T) {
	b := &swipePages{fakeBackend: newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1200, 760), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomTablet}))
	settle(app)
	x := app.Find("text:第一条").WindowFrame().Origin.X
	finger := app.Touch("id:pages >> nth=0", core.Point{X: 950, Y: 200})
	finger.Move(core.Point{X: 900, Y: 200})
	finger.Move(core.Point{X: 150, Y: 200})
	if got := app.Find("text:第一条").WindowFrame().Origin.X; got != x {
		t.Fatalf("headline moved from %g to %g while dragging", x, got)
	}
	finger.Lift()
	app.WaitFor("text:热榜动态200", time.Second)
}

type tutorialChannel struct{ *fakeBackend }

func (b tutorialChannel) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	r, err := b.fakeBackend.PageEntries(ctx, q)
	if q.URL == backend.HeadlineURL {
		r.Entries = append([]backend.PageEntry{
			{ID: "banner", Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardBanner, Ratio: 3, Continues: true,
				Items: []backend.CardItem{{Title: "教程封面"}}}},
			{ID: "intro", Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardNote, Note: []backend.RichSpan{{Text: "教程简介"}}}},
			{ID: "categories", Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardSelector, Items: []backend.CardItem{
				{Title: "全部教程", URL: "#/day"}, {Title: "手机教程", URL: "#/phone"},
			}}},
		}, r.Entries...)
	}
	return r, err
}

func TestWideChannelIntroKeepsSelector(t *testing.T) {
	b := tutorialChannel{newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1302, 900))
	for _, w := range []core.Points{1302, 390, 840} {
		app.Resize(w, 900)
		settle(app)
		if shows(app, "role:button 教程封面") != (w == 390) {
			t.Errorf("unexpected banner visibility at %g", w)
		}
		chip := app.Find("role:button 手机教程").WindowFrame()
		intro := app.Find("text:教程简介").WindowFrame()
		if w != 390 && (intro.Origin.X < chip.Origin.X+chip.Size.Width || intro.Origin.Y >= chip.Origin.Y+chip.Size.Height) {
			t.Errorf("intro and categories at width %g: %v %v", w, intro, chip)
		}
	}
	app.Press("role:button 手机教程")
	settle(app)
	if !shows(app, "text:手机的帖子") || !shows(app, "text:教程简介") || !shows(app, "role:button 全部教程") {
		t.Fatal("changing categories lost the channel introduction or its posts")
	}
}

type homeShortcuts struct{ *fakeBackend }

func (b homeShortcuts) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	r, err := b.fakeBackend.PageEntries(ctx, q)
	if q.URL == backend.HeadlineURL {
		banner := &backend.Card{Kind: backend.CardBanner, Ratio: 3, Items: []backend.CardItem{{Title: "轮播图"}}}
		icons := &backend.Card{Kind: backend.CardIcons}
		for _, title := range []string{"值得看", "热闻", "活动", "AI", "人像摄影", "选机中心", "玩机大神", "投票", "头条榜", "官方频道"} {
			icons.Items = append(icons.Items, backend.CardItem{Title: title})
		}
		r.Entries = append([]backend.PageEntry{
			{ID: "banner", Kind: backend.EntryCard, Card: banner},
			{ID: "icons", Kind: backend.EntryCard, Card: icons},
		}, r.Entries...)
	}
	return r, err
}

func TestWideGlassHomeKeepsBannerBelowTabs(t *testing.T) {
	b := homeShortcuts{newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1302, 1023), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, OSVersion: core.OSVersion{Major: 26}}))
	for _, w := range []core.Points{1302, 730, 1200} {
		app.Resize(w, 1023)
		settle(app)
		button := app.Find("role:button 全部频道").WindowFrame()
		banner := app.Find("role:button 轮播图").WindowFrame()
		if gap := banner.Origin.Y - button.Origin.Y - button.Size.Height; gap < 0 || gap > 32 {
			t.Errorf("banner starts %gpt below the tabs at width %g", gap, w)
		}
		first := app.Find("role:button 值得看").WindowFrame()
		last := app.Find("role:button 官方频道").WindowFrame()
		if w >= 1200 {
			if first.Origin.X < banner.Origin.X+banner.Size.Width || first.Origin.Y >= banner.Origin.Y+banner.Size.Height {
				t.Errorf("shortcuts are not beside the banner at width %g: %v and %v", w, first, banner)
			}
		} else if first.Origin.Y < banner.Origin.Y+banner.Size.Height {
			t.Errorf("shortcuts overlap the narrow banner: %v and %v", first, banner)
		}
		if last.Origin.Y <= first.Origin.Y {
			t.Errorf("shortcut rows at width %g: %v and %v", w, first, last)
		}
	}
}

type pictureTopic struct {
	*fakeBackend
	calls atomic.Int32
}

func (b *pictureTopic) Feed(context.Context, backend.FeedQuery) (backend.FeedPage, error) {
	b.calls.Add(1)
	return backend.FeedPage{Feeds: []backend.Feed{
		{ID: "101", Kind: backend.PostPicture, Content: "话题图片正文"},
		{ID: "102", Kind: backend.PostPicture, Content: "第二张图片"},
	}}, nil
}

func TestTopicResizeKeepsFullPostsAndLoadedPage(t *testing.T) {
	b := &pictureTopic{fakeBackend: newFakeBackend()}
	app := start(t, b)
	app.Press("role:button 一加15 >> nth=1")
	settle(app)
	for _, width := range []core.Points{400, 720, 1200} {
		app.Resize(width, 900)
		settle(app)
		if !shows(app, "text:话题图片正文") {
			t.Errorf("missing full post at width %g", width)
		}
	}
	if n := b.calls.Load(); n != 1 {
		t.Errorf("resizing requested the topic %d times", n)
	}
}

func TestGalleryReplacesTilesOnRefresh(t *testing.T) {
	items := staggerPosts(backend.PostPicture, 6)
	for i, e := range items {
		e.Feed.Title = "图片" + strconv.Itoa(i)
		e.Feed.Images = nil
	}
	var p *pager[backend.PageEntry]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, images: newImageStore(t.TempDir(), "")}
		p = newBatchPager(cx, nil, entryKey)
		p.setItems(items)
		p.loaded.Set(true)
		return a.entryList(cx, &pageList{p: p}, listSpec{manualStart: true})
	}, nsgotest.Size(400, 800))
	app.Find("role:button 图片1")
	app.Post(func() {
		next := slices.Clone(items)
		next[1] = backend.PageEntry{ID: "new", Kind: backend.EntryFeed, Feed: &backend.Feed{ID: "new", Kind: backend.PostPicture, Title: "新图片"}}
		p.setItems(next)
	})
	app.Settle()
	if shows(app, "role:button 图片1") || !shows(app, "role:button 新图片") {
		t.Error("refresh kept the previous picture")
	}
}

type tradeChannel struct{ *fakeBackend }

func (b tradeChannel) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != backend.HeadlineURL {
		return b.fakeBackend.PageEntries(ctx, q)
	}
	items := staggerPosts(backend.PostTrade, 92)
	for _, e := range items {
		e.Feed.Images = nil
		e.Feed.Title = "商品" + e.ID
		e.Feed.Price = "¥" + e.ID
		e.Feed.Author.Name = "卖家" + e.ID
	}
	return backend.PageEntriesResult{Entries: items}, nil
}

func TestWideTradeTileOpensCurrentItemAfterScroll(t *testing.T) {
	b := tradeChannel{newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1428, 800), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true}))
	settle(app)
	list := detailList(t, app.WaitFor("role:button 商品0", time.Second))
	selector := "view:" + strconv.Itoa(int(list.ID))
	for _, y := range []core.Points{1100, 2200, list.Content.Height} {
		app.ScrollTo(selector, core.Point{Y: y})
		settle(app)
	}
	const last = "role:button 商品91"
	app.Find(last + " >> text:¥91")
	app.Find(last + " >> text:卖家91")
	app.Press(last)
	app.WaitFor("text:帖子 91", time.Second)
}
