package app

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestFeedFooterWrapsCountsWhenTopicsDoNotFit(t *testing.T) {
	longTopic := strings.Repeat("很长的话题", 15)
	for _, tc := range []struct {
		name, topic, relation string
		wrap                  bool
	}{
		{name: "short topic", topic: "手机"},
		{name: "short pair", topic: "手机", relation: "评测"},
		{name: "long topic", topic: longTopic, wrap: true},
		{name: "long pair", topic: longTopic, relation: "评测", wrap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			feed := backend.Feed{Target: &backend.Target{Title: tc.topic},
				Stats: backend.Stats{Likes: 1000, Comments: 80, Forwards: 5}}
			if tc.relation != "" {
				feed.Relation = &backend.CardItem{Title: tc.relation}
			}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a := &App{}
				return a.feedFooter(cx, func() backend.Feed { return feed })
			})
			topic := app.Find("role:button " + tc.topic).Bounds()
			counts := app.Find("id:feed-counts").Bounds()
			if wrapped := counts.Origin.Y > topic.Origin.Y; wrapped != tc.wrap {
				t.Errorf("counts at %v, topic at %v, want wrapped = %v", counts, topic, tc.wrap)
			}
			if !tc.wrap && topic.Origin.X+topic.Size.Width > counts.Origin.X {
				t.Errorf("topic %v overlaps counts %v", topic, counts)
			}
			if tc.relation != "" {
				relation := app.Find("role:button " + tc.relation).Bounds()
				if relation.Origin.Y != topic.Origin.Y || relation.Origin.X+relation.Size.Width > counts.Origin.X+counts.Size.Width {
					t.Errorf("relation %v does not fit in the topic row beside %v", relation, topic)
				}
				if !tc.wrap && relation.Origin.X+relation.Size.Width > counts.Origin.X {
					t.Errorf("relation %v overlaps counts %v", relation, counts)
				}
			}
		})
	}
}

func TestThumbnailBadgesFollowTheReusedPicture(t *testing.T) {
	var picture *core.Signal[backend.Image]
	var hdr *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		picture = core.NewSignal(cx, backend.Image{})
		hdr = core.NewSignal(cx, true)
		a := &App{hdrDisplay: hdr, nativeHDR: true}
		return core.View{Children: []core.Node{a.thumbnailBadges(picture.Get)}}
	})
	for _, tc := range []struct {
		file    string
		height  int
		showHDR bool
		want    string
	}{
		{"a.jpg", 100, true, ""},
		{"a-livepic-uhdr.jpg", 100, true, "实况HDR"},
		{"a-livepic-uhdr.jpg", 100, false, "实况"},
		{"long.jpg", 400, false, "长图"},
		{"b.jpg", 100, true, ""},
	} {
		app.Post(func() {
			picture.Set(backend.Image{URL: "https://image.coolapk.com/" + tc.file, Width: 100, Height: tc.height})
			hdr.Set(tc.showHDR)
		})
		app.Settle()
		for _, badge := range []string{"实况", "HDR", "长图"} {
			if shows(app, "text:"+badge) != strings.Contains(tc.want, badge) {
				t.Fatalf("picture %s, showHDR=%v: want %q\n%s", tc.file, tc.showHDR, tc.want, app.Dump())
			}
		}
	}
}

func TestForwardOpensSourceFromCardAndDetail(t *testing.T) {
	b := newFakeBackend()
	b.feed.Forward = &backend.Forward{ID: "42", Author: backend.Author{ID: "2", Name: "原作者"}, Content: "原帖内容"}
	app := start(t, b)
	app.Press("role:button 查看原帖 >> nth=1")
	settle(app)
	app.Find("text:帖子 42")
	app.Back()
	app.FastForward(time.Second)
	settle(app)
	openCard(app)
	list := detailList(t, app.Find("text:帖子 1"))
	app.FastForward(time.Second)
	app.Press("view:" + strconv.Itoa(int(list.ID)) + " >> role:button 查看原帖")
	settle(app)
	app.Find("text:帖子 42")
}

type deferredTopicBackend struct {
	*fakeBackend
	neighbor atomic.Int32
}

func (*deferredTopicBackend) Topic(context.Context, string, string) (backend.TopicDetail, error) {
	return backend.TopicDetail{Title: "一加15", Tabs: []backend.TopicTab{{Title: "讨论", URL: "#/posts"}, {Title: "点评", URL: "#/ratings"}}}, nil
}

func (b *deferredTopicBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	f := b.feed
	switch q.URL {
	case "#/posts":
		f.Content = "话题下的讨论"
	case "#/ratings":
		b.neighbor.Add(1)
		f.Content = "话题下的点评"
	default:
		return b.fakeBackend.PageEntries(ctx, q)
	}
	return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: f.ID, Feed: &f}}}, nil
}

func TestTopicPreloadsOnlyForSlidingTabs(t *testing.T) {
	for _, tc := range []struct {
		width    core.Points
		selector string
		preloads int32
	}{
		{390, "role:button 一加15 >> nth=1", 1},
		{1200, "role:button 一加15", 0},
	} {
		b := &deferredTopicBackend{fakeBackend: newFakeBackend()}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
				t.Fatal(err)
			}
			return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
		}, nsgotest.Size(tc.width, 800))
		settle(app)
		app.Press(tc.selector)
		app.WaitFor("text:话题下的讨论", time.Second)
		settle(app)
		if got := b.neighbor.Load(); got != tc.preloads {
			t.Fatalf("at width %g, neighbor loaded %d times before selection", tc.width, got)
		}
		app.Press("role:tab 点评")
		app.WaitFor("text:话题下的点评", time.Second)
		if b.neighbor.Load() != 1 {
			t.Fatalf("ratings loaded %d times", b.neighbor.Load())
		}
	}
}

func TestGridRebindsPictures(t *testing.T) {
	var feed *core.Signal[*backend.Feed]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, images: newImageStore(t.TempDir(), "")}
		feed = core.NewSignal(cx, &backend.Feed{})
		return a.feedCard(cx, func() backend.Feed { return *feed.Get() }, feedPlain, nil)
	}, nsgotest.Size(400, 850))
	for _, n := range []int{2, 9, 3, 1, 0, 4, 0} {
		text := "配图" + strconv.Itoa(n)
		if n == 9 {
			text = strings.Repeat("长正文", 60)
		}
		app.Post(func() { feed.Set(&backend.Feed{Content: text, Images: make([]backend.Image, n)}) })
		app.Settle()
		if shows(app, "role:button 查看更多") != (n == 9) {
			t.Fatalf("wrong expansion link for %d pictures", n)
		}
		if n > 1 {
			app.Find("role:button 查看第 " + strconv.Itoa(n) + " 张图片")
		}
		if shows(app, "role:button 查看图片") != (n == 1) {
			t.Fatalf("wrong single image state for %d pictures", n)
		}
		if n != 9 {
			app.Find("text:" + text)
		}
		if len(app.QueryMounted("role:button 查看第 "+strconv.Itoa(n+1)+" 张图片")) != 0 {
			t.Fatalf("previous thumbnail visible after switching to %d pictures", n)
		}
	}
}

func TestFeedCountsFollowAppearance(t *testing.T) {
	old := hoverable
	hoverable = true
	t.Cleanup(func() { hoverable = old })
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		return (&App{}).feedFooter(cx, func() backend.Feed { return backend.Feed{} })
	})
	const button = "role:button 查看评论"
	app.Hover(button)
	app.Settle()
	light := app.Find(button).Style.Background
	app.SetEnvironment(core.Environment{Dark: true})
	app.Hover(button)
	app.Settle()
	if dark := app.Find(button).Style.Background; dark == 0 || light == 0 || dark == light {
		t.Fatalf("count hover in light and dark themes: %x, %x", light, dark)
	}
}

// Where the platform shows HDR photos in standard range, they carry no HDR badge.
func TestHDRBadgeOnlyWhereHDRShows(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{hdrDisplay: core.NewSignal(cx, true)}
		picture := func() backend.Image {
			return backend.Image{URL: "https://image.coolapk.com/a-livepic-uhdr.jpg", Width: 100, Height: 100}
		}
		return core.View{Children: []core.Node{a.thumbnailBadges(picture)}}
	})
	app.Settle()
	if !shows(app, "text:实况") || shows(app, "text:HDR") {
		t.Fatalf("an HDR live photo where HDR cannot show: want only 实况\n%s", app.Dump())
	}
}

func TestPlainPostPreviewOpensPost(t *testing.T) {
	app := start(t, newFakeBackend())
	app.PressAt("text:第一条 >> nth=0", core.Point{X: 10, Y: 12})
	app.WaitFor("text:热评内容", time.Second)
}

func TestPostPreviewTextAndMentionOpenTheirTargets(t *testing.T) {
	for _, mention := range []bool{false, true} {
		b := newFakeBackend()
		b.feed.Rich = []backend.RichSpan{{Text: "点开正文"}, {Kind: backend.SpanUser, Text: "@示例", URL: "/u/23"}}
		app := start(t, b)
		if mention {
			app.Press("text:@示例 >> nth=0")
			app.WaitFor("text:用户 23 >> nth=0", time.Second)
		} else {
			app.PressAt("text:点开正文 >> nth=0", core.Point{X: 10, Y: 12})
			app.WaitFor("text:热评内容", time.Second)
		}
		b.mu.Lock()
		n := b.details["1"]
		b.mu.Unlock()
		if mention && n != 0 || !mention && n != 1 {
			t.Fatalf("mention=%t: opened post %d times", mention, n)
		}
	}
}

func TestFeedCountsFitNarrowCards(t *testing.T) {
	feed := backend.Feed{Stats: backend.Stats{Likes: 12345678, Comments: 12345678, Forwards: 12345678}}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		return (&App{}).feedFooter(cx, func() backend.Feed { return feed })
	}, nsgotest.Size(320, 640), nsgotest.Environment(core.Environment{FontScale: 1.45}))
	for _, label := range []string{"点赞", "查看评论", "分享帖子"} {
		b := app.Find("role:button " + label).WindowFrame()
		if b.Origin.X < 0 || b.Origin.X+b.Size.Width > 320 {
			t.Errorf("%s exceeds card: %v", label, b)
		}
	}
}
