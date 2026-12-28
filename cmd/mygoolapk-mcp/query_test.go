package main

import (
	"context"
	"strings"
	"testing"

	"app/internal/backend"
)

type queryBackend struct {
	backend.Backend
	page    func(backend.PageQuery) backend.PageEntriesResult
	search  func(backend.SearchQuery) backend.SearchPage
	replies func(backend.ReplyQuery) backend.ReplyPage
}

func (b queryBackend) PageEntries(_ context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	return b.page(q), nil
}

func (b queryBackend) Search(_ context.Context, q backend.SearchQuery) (backend.SearchPage, error) {
	return b.search(q), nil
}

func (b queryBackend) Replies(_ context.Context, q backend.ReplyQuery) (backend.ReplyPage, error) {
	return b.replies(q), nil
}

func nextCursor(t *testing.T, text string) string {
	t.Helper()
	_, cursor, ok := strings.Cut(text, "下一页 cursor：")
	if !ok || cursor == "" {
		t.Fatalf("missing cursor: %s", text)
	}
	return cursor
}

func TestSearchPosts(t *testing.T) {
	post := func(id, uid, body string) backend.PageEntry {
		return backend.PageEntry{Kind: backend.EntryFeed, ID: id, Feed: &backend.Feed{
			ID: id, Author: backend.Author{ID: uid}, Title: "Ｐixel 9", Content: body,
		}}
	}
	b := queryBackend{search: func(q backend.SearchQuery) backend.SearchPage {
		if q.Keyword != "pixel9 续航" || q.ProductID != "18" || q.Sort != "hot" {
			t.Fatalf("lost search options: %+v", q)
		}
		return backend.SearchPage{Entries: []backend.PageEntry{
			post("1", "100", "续航体验"),
			post("2", "100", "续航体验"),
			post("3", "200", "续航体验"),
			post("4", "100", "拍照"),
			{Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardEntries, Results: []backend.PageEntry{
				post("1", "100", "续航"), post("5", "100", "续航 有偿刷机"),
			}}},
		}}
	}}
	in := searchIn{Query: "pixel9 续航", ProductID: "18", Sort: "hot", Strict: true, Compact: true}
	got, err := (tools{b}).search(t.Context(), in)
	if err != nil || strings.Count(got, "https://www.coolapk1s.com/feed/") != 3 ||
		!strings.Contains(got, "疑似广告") || !strings.Contains(got, "/feed/5") ||
		!strings.Contains(got, "/feed/3") || strings.Contains(got, "续航体验") {
		t.Fatalf("compact search: %v, %s", err, got)
	}
	in.Compact, in.Strict = false, false
	got, err = (tools{b}).search(t.Context(), in)
	if err != nil || !strings.Contains(got, "拍照") || !strings.Contains(got, "续航体验") {
		t.Fatalf("regular search: %v, %s", err, got)
	}
}

func TestFilteredPageKeepsCursor(t *testing.T) {
	b := queryBackend{search: func(q backend.SearchQuery) backend.SearchPage {
		if q.Page == 1 {
			return backend.SearchPage{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, Feed: &backend.Feed{
				ID: "1", Content: "刷机",
			}}}, HasMore: true, Cursor: backend.ListCursor{LastItem: "abc"}}
		}
		if q.Page != 2 || q.Cursor.LastItem != "abc" {
			t.Fatalf("wrong position: %+v", q)
		}
		return backend.SearchPage{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, Feed: &backend.Feed{
			ID: "2", Content: "刷机教程。更多内容",
		}}}}
	}}
	in := searchIn{Query: "刷机 教程", Strict: true, Compact: true}
	got, err := (tools{b}).search(t.Context(), in)
	if err != nil || !strings.Contains(got, "strict") || strings.Contains(got, "/feed/1") {
		t.Fatalf("%v, %s", err, got)
	}
	in.Cursor = nextCursor(t, got)
	got, err = (tools{b}).search(t.Context(), in)
	if err != nil || !strings.Contains(got, "刷机教程") || strings.Contains(got, "更多内容") {
		t.Fatalf("%v, %s", err, got)
	}
}

func TestSmartReplies(t *testing.T) {
	var calls []backend.ReplyQuery
	b := queryBackend{replies: func(q backend.ReplyQuery) backend.ReplyPage {
		calls = append(calls, q)
		if q.Page == 2 {
			return backend.ReplyPage{}
		}
		r := backend.Reply{ID: "10", Content: "更新说明", IsAuthor: true, ChildrenTotal: 2}
		if q.Sort == backend.RepliesAuthor {
			r.Children = []backend.Reply{{ID: "11", Content: "第一条"}}
			return backend.ReplyPage{Replies: []backend.Reply{r}}
		}
		r.Children = []backend.Reply{{ID: "12", Content: "第二条", Images: []backend.Image{{URL: "https://image.coolapk.com/test.jpg"}}}}
		return backend.ReplyPage{Replies: []backend.Reply{r, {ID: "20", Content: "高赞评论"}},
			HasMore: true, Cursor: backend.ListCursor{FirstItem: "a", LastItem: "b"}}
	}}
	in := repliesIn{ID: "42", Sort: "smart"}
	got, err := (tools{b}).getReplies(t.Context(), in)
	if err != nil || strings.Count(got, "更新说明") != 1 || !strings.Contains(got, "高赞评论") ||
		!strings.Contains(got, "第一条") || !strings.Contains(got, "第二条") || !strings.Contains(got, "https://image.coolapk.com/test.jpg") {
		t.Fatalf("merged replies: %v, %s", err, got)
	}
	in.Cursor = nextCursor(t, got)
	got, err = (tools{b}).getReplies(t.Context(), in)
	if err != nil || strings.Contains(got, "cursor") || len(calls) != 3 ||
		calls[2].Sort != backend.RepliesHot || calls[2].Page != 2 || calls[2].Cursor.LastItem != "b" || calls[2].Cursor.FirstItem != "a" {
		t.Fatalf("continuation: %v, %s, %+v", err, got, calls)
	}
}

func TestCommentKeywords(t *testing.T) {
	b := queryBackend{replies: func(q backend.ReplyQuery) backend.ReplyPage {
		if q.ParentID == "12" {
			return backend.ReplyPage{Replies: []backend.Reply{{ID: "13", Content: "新链接"}, {ID: "14", Content: "赞"}}}
		}
		return backend.ReplyPage{Replies: []backend.Reply{
			{ID: "10", Content: "父评论", Children: []backend.Reply{{ID: "11", Content: "更新 RＯＭ", IsAuthor: true}}},
			{ID: "12", Content: "无关内容", ChildrenHasMore: true},
		}, HasMore: true}
	}}
	got, err := (tools{b}).getReplies(t.Context(), repliesIn{ID: "42", Keyword: "链接 rom"})
	if err != nil || !strings.Contains(got, "父评论") || !strings.Contains(got, "[楼主]") || !strings.Contains(got, "更新 RＯＭ") ||
		strings.Contains(got, "无关内容") || !strings.Contains(got, "12") || !strings.Contains(got, "cursor") {
		t.Fatalf("keyword: %v, %s", err, got)
	}
	got, err = (tools{b}).getReplyThread(t.Context(), threadIn{ReplyID: "12", Keyword: "链接"})
	if err != nil || !strings.Contains(got, "新链接") || strings.Contains(got, "评论 14") {
		t.Fatalf("thread: %v, %s", err, got)
	}
	if _, err = (tools{b}).getReplies(t.Context(), repliesIn{ID: "42", Of: "answers", Sort: "smart"}); err == nil {
		t.Fatal("accepted smart for answers")
	}
}

func TestRatingBodyPictures(t *testing.T) {
	a, b := backend.Image{URL: "https://image.coolapk.com/a.jpg"}, backend.Image{URL: "https://image.coolapk.com/b.jpg"}
	f := backend.Feed{
		Kind: backend.PostRating, Rating: &backend.FeedRating{Stars: 5},
		Blocks: []backend.Block{{Kind: backend.BlockImage, Image: a, Caption: "样张"}},
		Images: []backend.Image{a, b},
	}
	got := renderFeed(f, "")
	if strings.Count(got, a.URL) != 1 || strings.Count(got, b.URL) != 1 ||
		!strings.Contains(got, "![样张]("+a.URL+")") || !strings.Contains(got, "![]("+b.URL+")") {
		t.Fatal(got)
	}
	f.Blocks = []backend.Block{{Kind: backend.BlockText, Text: "点评正文"}}
	got = renderFeed(f, "")
	if strings.Count(got, a.URL) != 1 || strings.Count(got, b.URL) != 1 || !strings.Contains(got, "点评正文") {
		t.Fatal(got)
	}
}

func TestProductPrices(t *testing.T) {
	f := backend.Feed{ID: "20", PurchasePrice: &backend.PurchasePrice{Amount: "¥3188", Configuration: "12+256GB"}}
	rows := []backend.PageEntry{{Kind: backend.EntryFeed, Feed: &f}}
	for _, got := range []string{renderFeed(f, ""), renderEntries(rows), renderSearch(rows, searchIn{Compact: true})} {
		if !strings.Contains(got, "到手价 ¥3188") || !strings.Contains(got, "12+256GB") {
			t.Fatal(got)
		}
	}
	got := renderEntries([]backend.PageEntry{
		{Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardLowestPrice, Price: "¥2800", Subtitle: "2026-12-17"}},
		{Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardConfigs, Items: []backend.CardItem{{Title: "16+512GB", Subtitle: "¥3999"}}}},
		{Kind: backend.EntryFeed, Feed: &backend.Feed{ID: "21", Price: "¥2000"}},
	})
	for _, want := range []string{"当前最低价 ¥2800", "2026-12-17", "16+512GB", "¥3999", "二手标价 ¥2000"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
}

func TestShareLinks(t *testing.T) {
	text := "原帖：https://www.coolapk.com/feed/12?rid=34 https://example.com/?link=https://coolapk.com/feed/12 https://image.coolapk.com/abc.jpg"
	want := "原帖：https://www.coolapk1s.com/feed/12?rid=34 https://example.com/?link=https://coolapk.com/feed/12 https://image.coolapk.com/abc.jpg"
	if got := richMarkdown(nil, text); got != want {
		t.Errorf("plain links = %q, want %q", got, want)
	}
	if got := renderFeed(backend.Feed{ID: "12"}, "34"); !strings.Contains(got, "https://www.coolapk1s.com/feed/12?rid=34") {
		t.Errorf("reply link missing: %s", got)
	}
	for raw, want := range map[string]string{
		"https://www.coolapk.com/feed/12?rid=34":              "https://www.coolapk1s.com/feed/12?rid=34",
		"coolmarket://picture/12":                             "https://www.coolapk1s.com/feed/12",
		"https://coolapk.com/t/Pixel%209":                     "https://www.coolapk1s.com/t/Pixel%209",
		"/u/42":                                               "https://www.coolapk1s.com/u/42",
		"/product/5754":                                       "https://www.coolapk1s.com/product/5754",
		"https://image.coolapk.com/abc.jpg":                   "https://image.coolapk.com/abc.jpg",
		"https://example.com/?to=https://coolapk.com/feed/12": "https://example.com/?to=https://coolapk.com/feed/12",
	} {
		got := richMarkdown([]backend.RichSpan{{Kind: backend.SpanLink, Text: raw, URL: raw}}, "")
		if got != want {
			t.Errorf("link %q = %q, want %q", raw, got, want)
		}
	}
}

type ratingsBackend struct {
	backend.Backend
	detail backend.TopicDetail
}

func (b ratingsBackend) Topic(context.Context, string, string) (backend.TopicDetail, error) {
	return b.detail, nil
}

func (b ratingsBackend) TopicNodeRatings(context.Context, backend.NodeRatingQuery) (backend.NodeRatingPage, error) {
	return backend.NodeRatingPage{}, nil
}

func (b ratingsBackend) TopicRatingTrends(context.Context, backend.RatingScope) (backend.RatingTrends, error) {
	return backend.RatingTrends{}, nil
}

func TestRatingAudience(t *testing.T) {
	all := &backend.Rating{Score: "8.2", Stats: &backend.TopicRatingStats{}}
	owners := &backend.Rating{Owner: true, Score: "9.4", Stats: &backend.TopicRatingStats{}, Everyone: all}
	b := &ratingsBackend{detail: backend.TopicDetail{ID: "5754", Product: true, Rating: owners}}
	client := tools{b}
	in := ratingsIn{ProductID: "5754"}
	got, err := client.getRatings(t.Context(), in)
	if err != nil || !strings.Contains(got, "机主评分 9.4") || strings.Contains(got, "8.2") {
		t.Fatalf("owners: %v, %s", err, got)
	}
	in.Audience = "everyone"
	got, err = client.getRatings(t.Context(), in)
	if err != nil || !strings.Contains(got, "全部用户评分 8.2") || strings.Contains(got, "9.4") {
		t.Fatalf("everyone: %v, %s", err, got)
	}
	owners.Everyone = nil
	if _, err := client.getRatings(t.Context(), in); err == nil {
		t.Fatal("returned owners for missing overall rating")
	}
	b.detail.Rating = all
	in.Audience = "owners"
	if _, err := client.getRatings(t.Context(), in); err == nil {
		t.Fatal("returned overall rating for missing owners")
	}
}

func TestOpenLinkContinuation(t *testing.T) {
	cursor := encodeCursor(listPosition{Page: 2, Last: "last", Content: "/feed/list"})
	b := queryBackend{
		search: func(q backend.SearchQuery) backend.SearchPage {
			if q.Page != 2 || q.Cursor.LastItem != "last" || q.Keyword != "酷安" {
				t.Fatalf("search continuation: %+v", q)
			}
			return backend.SearchPage{}
		},
		page: func(q backend.PageQuery) backend.PageEntriesResult {
			if q.Page != 2 || q.Cursor.LastItem != "last" || q.ContentURL != "/feed/list" {
				t.Fatalf("list continuation: %+v", q)
			}
			return backend.PageEntriesResult{}
		},
	}
	for _, url := range []string{"searchTab://all?keyword=酷安", "/page?url=V9_HOME_TAB_RANKING"} {
		if _, err := (tools{b}).openLink(t.Context(), linkIn{URL: url, Cursor: cursor}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpinionsUseDefaultOrder(t *testing.T) {
	b := queryBackend{replies: func(q backend.ReplyQuery) backend.ReplyPage { return backend.ReplyPage{} }}
	for _, sort := range []string{"", "recent", "hot", "latest"} {
		_, err := (tools{b}).getReplies(t.Context(), repliesIn{ID: "42", Of: "opinions", Sort: sort})
		if (err == nil) != (sort == "" || sort == "recent") {
			t.Errorf("sort %q: %v", sort, err)
		}
	}
}
