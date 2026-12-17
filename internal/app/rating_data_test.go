package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type topicRatingBackend struct {
	*fakeBackend
	ratings func(backend.NodeRatingQuery) backend.NodeRatingPage
}

func (b topicRatingBackend) TopicNodeRatings(_ context.Context, q backend.NodeRatingQuery) (backend.NodeRatingPage, error) {
	if b.ratings == nil {
		return backend.NodeRatingPage{}, nil
	}
	return b.ratings(q), nil
}

func (topicRatingBackend) TopicRatingTrends(context.Context, backend.RatingScope) (backend.RatingTrends, error) {
	return backend.RatingTrends{Day: backend.RatingTrend{
		ScoreCeiling: 10, CountCeiling: 10,
		Periods: []backend.RatingPeriod{{Date: "11-28", Score: 9.2, Count: 10}},
	}}, nil
}

func (topicRatingBackend) Topic(context.Context, string, string) (backend.TopicDetail, error) {
	return backend.TopicDetail{ID: "125029", Title: "HyperOS4", Tabs: []backend.TopicTab{
		{Title: "讨论", URL: "#/discussion"},
		{Title: "机型区", URL: "#/models"},
		{Title: "点评", URL: "#/reviews"},
	}, Rating: &backend.Rating{
		Score: "9.2", Users: 1280, Detailed: 1204,
		Stats: &backend.TopicRatingStats{Stars: [5]int{47, 12, 38, 163, 1020}, RecentScore: "9.2", RecentCount: 708, RecentPositive: "91"},
	}}, nil
}

func (b topicRatingBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL == "#/reviews" {
		f := backend.Feed{ID: "review", Content: "话题点评正文"}
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: f.ID, Feed: &f}}}, nil
	}
	return b.fakeBackend.PageEntries(ctx, q)
}

func TestTopicRatingCardShowsDistributionAndSwitchesTab(t *testing.T) {
	app := start(t, topicRatingBackend{fakeBackend: newFakeBackend()})
	app.Press("role:button 一加15 >> nth=1")
	settle(app)
	for _, text := range []string{"5星", "1020", "1星", "47"} {
		if !shows(app, "text:"+text) {
			t.Errorf("missing %q in the rating card", text)
		}
	}
	app.Press("role:button 查看点评")
	settle(app)
	if !shows(app, "role:tab 点评") || !shows(app, "text:话题点评正文") {
		t.Fatalf("the topic should switch to its reviews tab:\n%s", app.Dump())
	}
}

func TestTopicRatingMovesBesideTheOverviewOnlyInWideLayout(t *testing.T) {
	for _, wide := range []bool{false, true} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			if err := writeLocalState(cx.DataDir(), localState{WideLayout: wide}); err != nil {
				t.Fatal(err)
			}
			return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
				return topicRatingBackend{fakeBackend: newFakeBackend()}, nil
			})(cx)
		}, nsgotest.Size(1480, 900), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true}))
		settle(app)
		app.Press("role:button 一加15 >> nth=1")
		for _, w := range []core.Points{1480, 720, 1200} {
			app.Resize(w, 900)
			settle(app)
			title := app.Find("text:HyperOS4").WindowFrame()
			score := app.Find("text:酷安评分").WindowFrame()
			if beside := score.Origin.X > title.Origin.X+title.Size.Width; beside != (wide && w > 720) {
				t.Errorf("wide=%t width=%g: topic title %v, rating %v", wide, w, title, score)
			}
		}
	}
}

func TestTopicRatingDataOpensFromTopic(t *testing.T) {
	app := start(t, topicRatingBackend{fakeBackend: newFakeBackend()})
	app.Press("role:button 一加15 >> nth=1")
	settle(app)
	app.Press("role:button 详细数据")
	settle(app)
	for _, text := range []string{"评分详情", "全部用户评分", "1280名用户评分", "1020", "91%", "点评人数"} {
		if !shows(app, "text:"+text) {
			t.Errorf("missing %q in rating details", text)
		}
	}
}

func TestTopicRatingFiltersReloadTheList(t *testing.T) {
	requests := make(chan backend.NodeRatingQuery, 8)
	b := topicRatingBackend{fakeBackend: newFakeBackend(), ratings: func(q backend.NodeRatingQuery) backend.NodeRatingPage {
		requests <- q
		if q.Filter.Comment == backend.RatingWithComment {
			return backend.NodeRatingPage{}
		}
		id, name := "3-125029-1", "全部列表酷友"
		if q.Filter.Star == 5 {
			id, name = "3-125029-2", "五星列表酷友"
		}
		return backend.NodeRatingPage{
			Items:  []backend.NodeRating{{ID: id, Author: backend.Author{Name: name}, Stars: 5}},
			Cursor: backend.ListCursor{FirstItem: id, LastItem: id},
		}
	}}
	app := start(t, b)
	app.Press("role:button 一加15 >> nth=1")
	settle(app)
	app.Press("role:button 详细数据")
	settle(app)
	check := func(filter backend.NodeRatingFilter, from string) {
		t.Helper()
		select {
		case q := <-requests:
			if q.Scope != (backend.RatingScope{ID: "125029"}) || q.Page != 1 || q.Filter != filter ||
				q.Cursor != (backend.ListCursor{FirstItem: from, LastItem: from}) {
				t.Fatalf("unexpected ratings request: %+v", q)
			}
		default:
			t.Fatal("rating list did not load")
		}
	}
	check(backend.NodeRatingFilter{}, "")
	app.Press("role:button 5星")
	settle(app)
	check(backend.NodeRatingFilter{Star: 5}, "3-125029-1")
	if !shows(app, "text:五星列表酷友") || shows(app, "text:全部列表酷友") {
		t.Fatalf("previous rows were not replaced:\n%s", app.Dump())
	}
	app.Press("role:button 只看详细打分")
	settle(app)
	check(backend.NodeRatingFilter{Star: 5, Detail: backend.RatingDetailOnly}, "3-125029-2")
	app.Press("role:button 只看详细打分")
	settle(app)
	check(backend.NodeRatingFilter{Star: 5, Detail: backend.RatingDetailOff}, "3-125029-2")
	app.Press("role:button 只看有评语")
	settle(app)
	check(backend.NodeRatingFilter{Star: 5, Detail: backend.RatingDetailOff, Comment: backend.RatingWithComment}, "3-125029-2")
	app.Press("role:button 只看无评语")
	settle(app)
	check(backend.NodeRatingFilter{Star: 5, Detail: backend.RatingDetailOff, Comment: backend.RatingWithoutComment}, "")
	app.Press("role:button 只看无评语")
	settle(app)
	filter := backend.NodeRatingFilter{Star: 5, Detail: backend.RatingDetailOff, Comment: backend.RatingCommentAll}
	check(filter, "3-125029-2")
	post := app.WaitFor("text:五星列表酷友", time.Second)
	app.PullToRefresh(fmt.Sprintf("view:%d", detailList(t, post).ID))
	settle(app)
	check(filter, "")
	app.WaitFor("text:五星列表酷友", time.Second)
}

type productRatingBackend struct {
	topicRatingBackend
	scopes chan backend.RatingScope
}

func (b productRatingBackend) Topic(context.Context, string, string) (backend.TopicDetail, error) {
	owners := &backend.Rating{
		Score: "9.6", Owners: 1347, Detailed: 1329, Owner: true,
		Sides: []backend.RatingSide{{Name: "续航", Score: 9.6}},
		Stats: &backend.TopicRatingStats{Stars: [5]int{2, 1, 13, 177, 1154}, RecentScore: "9.6", RecentCount: 1347, RecentPositive: "98"},
		Everyone: &backend.Rating{
			Score: "9.5", Users: 1828, Detailed: 1772,
			Stats: &backend.TopicRatingStats{Stars: [5]int{43, 5, 23, 205, 1552}, RecentScore: "9.5", RecentCount: 1828, RecentPositive: "96"},
		},
	}
	return backend.TopicDetail{ID: "5754", Title: "小米18", Product: true, Rating: owners}, nil
}

func (b productRatingBackend) TopicRatingTrends(_ context.Context, scope backend.RatingScope) (backend.RatingTrends, error) {
	b.scopes <- scope
	return backend.RatingTrends{}, nil
}

func TestProductRatingDataSwitchesBetweenOwnersAndEveryone(t *testing.T) {
	lists := make(chan backend.RatingScope, 8)
	b := productRatingBackend{scopes: make(chan backend.RatingScope, 8), topicRatingBackend: topicRatingBackend{fakeBackend: newFakeBackend(),
		ratings: func(q backend.NodeRatingQuery) backend.NodeRatingPage {
			lists <- q.Scope
			return backend.NodeRatingPage{Items: []backend.NodeRating{{ID: "7-5754-1", Author: backend.Author{Name: "机主酷友"}, Stars: 5, Owner: true}}}
		}}}
	app := start(t, b)
	app.Press("role:button 一加15 >> nth=1")
	settle(app)
	app.Press("role:button 详细数据")
	settle(app)
	expect := func(owners bool) {
		t.Helper()
		want := backend.RatingScope{ID: "5754", Product: true, Owners: owners}
		for name, ch := range map[string]chan backend.RatingScope{"list": lists, "trends": b.scopes} {
			select {
			case got := <-ch:
				if got != want {
					t.Errorf("%s scope = %+v, want %+v", name, got, want)
				}
			default:
				t.Errorf("the %s of owners=%v did not load", name, owners)
			}
		}
	}
	expect(true)
	for _, text := range []string{"机主评分", "1347名机主评分", "最近30天机主评分", "1154", "机主"} {
		if !shows(app, "text:"+text) {
			t.Errorf("missing %q in the owners' tab", text)
		}
	}
	app.Press("role:tab 全部用户评分")
	settle(app)
	expect(false)
	for _, text := range []string{"1828名用户评分", "最近30天全部用户评分", "1552", "全部用户评分趋势"} {
		if !shows(app, "text:"+text) {
			t.Errorf("missing %q in everyone's tab:\n%s", text, app.Dump())
		}
	}
}
