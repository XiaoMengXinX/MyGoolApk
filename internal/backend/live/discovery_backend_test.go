package live

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestVoteOpinionPages(t *testing.T) {
	const opinionJSON = `{"id":75285088,"entityType":"feed","feedType":"voteComment","message":"我的观点","extra_key":"6347,6348,6349","likenum":3,"replynum":4,"favnum":5,"forwardnum":6,"vote":{"id":75285075,"type":1,"total_vote_num":8,"total_comment_num":2,"options":[{"id":6347,"title":"甲"},{"id":6348,"title":"乙"},{"id":6349,"title":"丙"}]}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path == "/v6/feed/detail" && q.Get("id") == "75285088" {
			fmt.Fprint(w, `{"data":`+opinionJSON+`}`)
			return
		}
		if r.URL.Path != "/v6/vote/commentList" || q.Get("fid") != "75285075" || q.Get("extra_key") != "" {
			t.Errorf("unexpected opinion request: %s", r.URL)
		}
		if q.Get("page") == "1" {
			fmt.Fprint(w, `{"data":[`+opinionJSON+`]}`)
			return
		}
		if q.Get("page") != "2" || q.Get("firstItem") != "75285088" || q.Get("lastItem") != "75285088" {
			t.Errorf("unexpected opinion cursor: %s", q.Encode())
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c, feedTypes: make(map[string]string)}
	query := backend.ReplyQuery{FeedID: "75285075", Of: backend.RepliesOfVote, Page: 1}
	first, err := b.Replies(t.Context(), query)
	if err != nil || !first.HasMore || len(first.Replies) != 1 || first.Replies[0].Opinion == nil {
		t.Fatalf("first opinion page = %+v, %v", first, err)
	}
	if o := first.Replies[0].Opinion; o.ID != "75285088" || o.Content != "我的观点" || o.Stats.Likes != 3 || o.Vote != nil ||
		!slices.Equal(o.VoteChoiceIDs, []string{"6347", "6348", "6349"}) {
		t.Fatalf("opinion = %+v", o)
	}
	query.Page, query.Cursor = 2, first.Cursor
	next, err := b.Replies(t.Context(), query)
	if err != nil || next.HasMore || len(next.Replies) != 0 {
		t.Fatalf("last opinion page = %+v, %v", next, err)
	}
	opinion, err := b.FeedDetail(t.Context(), backend.FeedDetailQuery{ID: "75285088"})
	want := backend.Stats{Likes: 3, Comments: 4, Favorites: 5, Forwards: 6}
	if err != nil || opinion.HistoryLabel != "观点" || opinion.Kind != backend.PostText || opinion.Vote != nil || opinion.Stats != want {
		t.Fatalf("opinion detail = %+v, %v", opinion, err)
	}
}

func TestSearchDiscoveryAndRequestParameters(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/main/init", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"entityTemplate":"textCard","title":"热门搜索/社区版","entities":[{"title":"户外兴趣小组"}]}]}`)
	})
	mux.HandleFunc("GET /v6/search", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Encode() {
		case "refresh=0&returnType=all&type=hotSearch":
			fmt.Fprint(w, `{"data":[{"entityTemplate":"hotSearch","entities":[{"title":"新机资讯","url":"/page?url=NEWS","logo":"https://image.coolapk.com/icon.png"},{"title":"酷安优惠券","url":null}]},{"entityTemplate":"searchHotListCard","entities":[{"title":"品牌实时榜","entities":[{"title":"华为","hot_num":"3188413","brand_rank_url":"/t/华为"}]}]}]}`)
		case "page=1&searchValue=scene&type=all":
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Errorf("unexpected search parameters: %s", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	mux.HandleFunc("GET /v6/search/suggestSearchWordsNew", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Encode(); got != "searchValue=scene" {
			t.Errorf("suggestion parameters = %s", got)
		}
		fmt.Fprint(w, `{"data":[{"title":"scene"}]}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	if config, err := b.MainConfig(t.Context()); err != nil || len(config.SearchKeywords) != 1 || config.SearchKeywords[0] != "户外兴趣小组" {
		t.Fatalf("recommended keywords = %v, %v", config.SearchKeywords, err)
	}
	page, err := b.Search(t.Context(), backend.SearchQuery{})
	if err != nil || len(page.HotSearches) != 2 || page.HotSearches[0].URL != "/page?url=NEWS" || page.HotSearches[0].Pic == "" ||
		len(page.HotRanks) != 1 || len(page.HotRanks[0].Items) != 1 {
		t.Fatalf("search discovery = %+v, %v", page, err)
	}
	if brand := page.HotRanks[0].Items[0]; brand.Hot != "318.8万" || brand.URL != "/t/华为" {
		t.Fatalf("brand ranking = %+v", brand)
	}
	if _, err := b.Search(t.Context(), backend.SearchQuery{Keyword: "scene", Page: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SearchSuggestions(t.Context(), "scene"); err != nil {
		t.Fatal(err)
	}
}

func TestSearchKeepsFiltersAcrossPages(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("type") != "ershou" || q.Get("status") != "1" || q.Get("deal_type") != "0" ||
			q.Get("searchValue") != "相机" || q.Get("city_code") != "440300" || q.Get("sort") != "priceDown" {
			t.Errorf("wrong search query: %s", q.Encode())
		}
		switch q.Get("page") {
		case "1":
			if q.Has("firstItem") || q.Has("lastItem") {
				t.Errorf("first search page has cursors: %s", q.Encode())
			}
			fmt.Fprint(w, `{"data":[{"entityType":"feed","id":31},{"entityType":"feed","id":30}]}`)
		case "2":
			if q.Get("firstItem") != "31" || q.Get("lastItem") != "30" {
				t.Errorf("wrong search cursor: %s", q.Encode())
			}
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Errorf("unexpected search page: %s", q.Encode())
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	query := backend.SearchQuery{Kind: backend.SearchTrades, Keyword: " 相机 ", City: "440300", Sort: "priceDown"}
	for _, page := range []int{1, 2} {
		query.Page = page
		r, err := b.Search(t.Context(), query)
		if err != nil || r.HasMore != (page == 1) {
			t.Fatalf("search page %d = %+v, %v", page, r, err)
		}
		query.Cursor = r.Cursor
	}
}

func TestProfileSearchKeepsEachUsersCursor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/v6/search" || q.Get("type") != "feed" || q.Get("pageType") != "user" || q.Get("searchValue") != "相机" {
			t.Errorf("unexpected profile search: %s", r.URL)
		}
		if q.Get("page") == "1" {
			fmt.Fprintf(w, `{"data":[{"entityType":"feed","id":%s}]}`, q.Get("pageParam"))
			return
		}
		if q.Get("pageParam") != "31" || q.Get("firstItem") != "31" || q.Get("lastItem") != "31" {
			t.Errorf("wrong user or cursor: %s", r.URL)
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	cursors := make(map[string]backend.ListCursor)
	for _, q := range []backend.SearchQuery{
		{Kind: backend.SearchFeeds, Keyword: "相机", UserID: "31", Page: 1},
		{Kind: backend.SearchFeeds, Keyword: "相机", UserID: "32", Page: 1},
		{Kind: backend.SearchFeeds, Keyword: "相机", UserID: "31", Page: 2},
	} {
		key := q.UserID
		if q.Page > 1 {
			q.Cursor = cursors[key]
		}
		result, err := b.Search(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		cursors[key] = result.Cursor
	}
}

func TestBoardSearchKeepsEachCursor(t *testing.T) {
	type board struct{ pageType, pageParam string }
	boardIDs := map[board]string{
		{"tag", "小米手机"}:         "41",
		{"tag", "Android"}:      "42",
		{"product_phone", "31"}: "43",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id := boardIDs[board{q.Get("pageType"), q.Get("pageParam")}]
		if r.URL.Path != "/v6/search" || q.Get("type") != "feed" ||
			q.Get("searchValue") != "HyperOS" || id == "" {
			t.Errorf("unexpected topic search: %s", r.URL)
		}
		if q.Get("feedType") == "feedArticle" {
			if !q.Has("sort") || q.Get("sort") != "" || q.Get("isStrict") != "1" {
				t.Errorf("wrong strict topic filters: %s", r.URL)
			}
		} else {
			wantSort := "none"
			if q.Get("pageType") == "product_phone" {
				wantSort = "default"
			}
			if q.Get("sort") != wantSort || q.Get("isStrict") != "0" {
				t.Errorf("wrong default board filters: %s", r.URL)
			}
		}
		if q.Get("page") == "1" {
			fmt.Fprintf(w, `{"data":[{"entityType":"feed","id":%q}]}`, id)
			return
		}
		if q.Get("firstItem") != id || q.Get("lastItem") != id {
			t.Errorf("wrong topic or cursor: %s", r.URL)
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	cursors := make(map[backend.SearchQuery]backend.ListCursor)
	for _, q := range []backend.SearchQuery{
		{Kind: backend.SearchFeeds, Keyword: "HyperOS", Topic: "小米手机", Page: 1},
		{Kind: backend.SearchFeeds, Keyword: "HyperOS", Topic: "Android", Page: 1},
		{Kind: backend.SearchFeeds, Keyword: "HyperOS", ProductID: "31", Page: 1},
		{Kind: backend.SearchFeeds, Keyword: "HyperOS", Topic: "小米手机", Page: 2},
		{Kind: backend.SearchFeeds, Keyword: "HyperOS", ProductID: "31", Page: 2},
		{Kind: backend.SearchFeeds, Keyword: "HyperOS", Topic: "小米手机", Sort: "none", FeedType: "feedArticle", Page: 1},
	} {
		key := q
		key.Page = 0
		if q.Page > 1 {
			q.Cursor = cursors[key]
		}
		result, err := b.Search(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		cursors[key] = result.Cursor
	}
}

func TestCombinedSearchKeepsShortcutsAndResultGroups(t *testing.T) {
	const selector = "https://m.coolapk.com/mp/productSelector/configSearch?&callFunction=indexSearch"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/search", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[
			{"entityType":"card","entityTemplate":"imageScaleCard","entityId":1,"entities":[
				{"entityType":"imageScale","title":"选机中心","url":%q,"pic":"https://image.coolapk.com/banner@1080x240.jpg"},
				{"entityType":"imageScale","title":"广告","url":"/clickUrl/csjNewInterAction?posId=1","pic":"https://image.coolapk.com/ad.png"}]},
			{"entityType":"card","entityTemplate":"iconScrollCard","title":"用户","url":"tab://user","entities":[{"entityType":"user","uid":"7","username":"匹配用户"}]},
			{"entityType":"card","entityTemplate":"titleCard","title":"动态","subTitle":"更多排序选项","url":"tab://feed"},
			{"entityType":"feed","id":31},
			{"entityType":"card","entityTemplate":"sponsorForSearch"}]}`, selector)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	page, err := b.Search(t.Context(), backend.SearchQuery{Keyword: "选机中心", Page: 1})
	if err != nil || len(page.Entries) != 4 {
		t.Fatalf("combined results = %+v, %v", page, err)
	}
	banner, people, feeds := page.Entries[0].Card, page.Entries[1].Card, page.Entries[2].Card
	if banner == nil || banner.Kind != backend.CardBanner || len(banner.Items) != 1 || banner.Items[0].URL != selector {
		t.Fatalf("search banner = %+v", banner)
	}
	if people == nil || people.Kind != backend.CardAvatars || people.URL != "tab://user" ||
		len(people.Items) != 1 || people.Items[0].URL != "/u/7" {
		t.Fatalf("user group = %+v", people)
	}
	if feeds == nil || feeds.Kind != backend.CardTitle || feeds.URL != "tab://feed" || feeds.More != "更多排序选项" {
		t.Fatalf("feed group heading = %+v", feeds)
	}
}

func TestChannelArticlesUseTailCursor(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/dyhArticle/list", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Encode() {
		case "dyhId=12&page=1":
			fmt.Fprint(w, `{"data":[{"entityType":"feed","id":31},{"entityType":"feed","id":30}]}`)
		case "dyhId=12&lastItem=30&page=2":
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Errorf("wrong channel query: %s", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	var cursor backend.ListCursor
	for _, page := range []int{1, 2} {
		r, err := b.PageEntries(t.Context(), backend.PageQuery{URL: backend.ChannelURLPrefix + "12", Page: page, Cursor: cursor})
		if err != nil || r.HasMore != (page == 1) {
			t.Fatalf("channel page %d = %+v, %v", page, r, err)
		}
		cursor = r.Cursor
	}
}

func TestProfileCollectionListUsesOwnerAndCursor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v6/collection/list" {
			t.Errorf("unexpected collection request: %s %s", r.Method, r.URL)
		}
		switch r.URL.Query().Encode() {
		case "page=1&showDefault=0&uid=31":
			fmt.Fprint(w, `{"data":[{"entityType":"collection","id":101,"title":"公开收藏单"},{"entityType":"collection","id":102,"title":"另一张收藏单"}]}`)
		case "firstItem=101&lastItem=102&page=2&showDefault=0&uid=31":
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Errorf("unexpected collection parameters: %s", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	q := backend.PageQuery{Page: 1}
	first, err := b.UserEntries(t.Context(), "31", backend.UserFeedCollections, q)
	if err != nil || !first.HasMore || len(first.Entries) != 2 ||
		first.Entries[0].Kind != backend.EntryCategory || first.Entries[0].URL != "collection:101" {
		t.Fatalf("first collection page = %+v, %v", first, err)
	}
	q.Page, q.Cursor = 2, first.Cursor
	last, err := b.UserEntries(t.Context(), "31", backend.UserFeedCollections, q)
	if err != nil || last.HasMore || len(last.Entries) != 0 {
		t.Fatalf("last collection page = %+v, %v", last, err)
	}
}

func TestAccountListRequests(t *testing.T) {
	cases := []struct {
		query  backend.PageQuery
		path   string
		args   url.Values
		body   string
		id     string
		cursor backend.ListCursor
	}{
		{backend.PageQuery{URL: backend.MyCollectionsURL, Page: 1}, "/collection/list",
			url.Values{"uid": {""}, "showDefault": {"0"}, "page": {"1"}},
			`[{"entityType":"collection","id":101,"title":"默认收藏单","item_num":0,"is_open":0}]`, "collection:101", backend.ListCursor{FirstItem: "101", LastItem: "101"}},
		{backend.PageQuery{URL: backend.MyCollectionsURL, Page: 2, Cursor: backend.ListCursor{FirstItem: "101", LastItem: "101"}}, "/collection/list",
			url.Values{"uid": {""}, "showDefault": {"0"}, "page": {"2"}, "firstItem": {"101"}, "lastItem": {"101"}},
			`[]`, "", backend.ListCursor{FirstItem: "101", LastItem: "101"}},
		{backend.PageQuery{URL: backend.FollowedCollectionsURL, Title: "关注", Page: 2, Cursor: backend.ListCursor{FirstItem: "102", LastItem: "102"}}, "/page/dataList",
			url.Values{"url": {"#/collection/followList"}, "title": {"我关注的收藏单"}, "page": {"2"}, "firstItem": {"102"}, "lastItem": {"102"}},
			`[]`, "", backend.ListCursor{FirstItem: "102", LastItem: "102"}},
		{backend.PageQuery{URL: backend.MyRepliesURL, Page: 1}, "/user/replyList",
			url.Values{"uid": {"10"}, "page": {"1"}},
			`[{"entityType":"feed_reply","id":103,"fid":201,"message":"我的回复"}]`, "reply:103", backend.ListCursor{FirstItem: "103", LastItem: "103"}},
		{backend.PageQuery{URL: backend.MyRecentVisitsURL, Page: 1}, "/user/recentHistoryList",
			url.Values{"page": {"1"}},
			`[{"entityType":"recentHistory","id":107,"title":"相机","target_type":"topic","target_type_title":"话题","url":"/t/相机"}]`, "107", backend.ListCursor{FirstItem: "107", LastItem: "107"}},
		{backend.PageQuery{URL: backend.RepliesToMeURL, Page: 2, Cursor: backend.ListCursor{FirstItem: "104", LastItem: "105"}}, "/user/replyToMeList",
			url.Values{"uid": {"10"}, "page": {"2"}, "firstItem": {"104"}, "lastItem": {"105"}},
			`[{"entityType":"feed_reply","id":106,"fid":202,"message":"收到的回复"}]`, "reply:106", backend.ListCursor{FirstItem: "104", LastItem: "106"}},
	}
	for _, tc := range cases {
		t.Run(tc.query.URL, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v6"+tc.path || r.URL.Query().Encode() != tc.args.Encode() {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				fmt.Fprintf(w, `{"data":%s}`, tc.body)
			}))
			defer server.Close()
			c := coolapk.New()
			c.APIEndpoint = server.URL + "/v6"
			c.SetSession(coolapk.Session{UID: "10", Token: "test"})
			b := &coolapkBackend{client: c}
			got, err := b.PageEntries(t.Context(), tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if got.Cursor != tc.cursor {
				t.Fatalf("cursor = %+v, want %+v", got.Cursor, tc.cursor)
			}
			if tc.id == "" {
				if got.HasMore || len(got.Entries) != 0 {
					t.Fatalf("expected the end of the list, got %+v", got)
				}
				return
			}
			if len(got.Entries) != 1 || got.Entries[0].ID != tc.id {
				t.Fatalf("wrong entries: %+v", got.Entries)
			}
		})
	}
}

func TestRecentVisitDisplayFields(t *testing.T) {
	objects, err := decodeAPIObjects([]byte(`[
		{"entityType":"recentHistory","id":1,"url":"/product/14","target_type":"product","target_id":"14","target_type_title":"数码","is_top":1,"follow_num":80071,"comment_num":"337841"},
		{"entityType":"recentHistory","id":2,"url":"/t/手机摄影","target_type":"topic","target_type_title":"话题","follow_num":0,"comment_num":0},
		{"entityType":"recentHistory","id":3,"url":"/u/12","target_type":"user","target_type_title":"用户","follow_num":"483","fans_num":5413}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	want := []struct {
		kind, counts string
		pinned       bool
	}{
		{"数码", "80071关注 337841讨论", true},
		{"话题", "0关注 0讨论", false},
		{"用户", "483关注 5413粉丝", false},
	}
	if len(entries) != len(want) {
		t.Fatalf("got %d entries, want %d", len(entries), len(want))
	}
	if visit := entries[0].RecentVisit; visit == nil || visit.TargetID != "14" || visit.ID != "1" {
		t.Fatalf("pin target = %+v", visit)
	}
	for i, entry := range entries {
		if visit := entry.RecentVisit; visit == nil || visit.KindLabel != want[i].kind || visit.Pinned != want[i].pinned || entry.Subtitle != want[i].counts {
			t.Errorf("entry %d has visit %+v and subtitle %q, want %+v", i, visit, entry.Subtitle, want[i])
		}
	}
}

func TestPageTitleWithSeparateFeeds(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint("feed-error=", fail), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("url") {
				case "/page?url=daily":
					fmt.Fprint(w, `{"data":[{"entityType":"card","entityTemplate":"configCard","extraDataArr":{"pageTitle":"今日酷安:2026年11月27日","flexList":"feed","url":"#/feed/list"}}]}`)
				case "#/feed/list":
					if fail {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					fmt.Fprint(w, `{"data":[]}`)
				default:
					t.Errorf("unexpected page request: %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			c := coolapk.New()
			c.APIEndpoint = server.URL + "/v6"
			b := &coolapkBackend{client: c}
			page, err := b.PageEntries(t.Context(), backend.PageQuery{URL: "/page?url=daily", Page: 1})
			if (err != nil) != fail || page.Title != "今日酷安:2026年11月27日" {
				t.Fatalf("page title = %q, error = %v", page.Title, err)
			}
		})
	}
}

func TestServerPageKeepsTheFirstCursorAcrossPages(t *testing.T) {
	steps := []struct {
		page, first, last, body string
	}{
		{"1", "", "", `[{"entityType":"card","entityTemplate":"selectorLinkCard","entityId":15033,"entityFixed":1,"extraDataArr":{"selectedTab":"手机榜"},"entities":[{"title":"热度榜","url":"#/hot"},{"title":"手机榜","url":"#/phone"}]},{"entityType":"product","id":5134},{"entityType":"product","id":4350},{"entityType":"card","entityTemplate":"configCard","entityId":37371,"extraDataArr":{"withRanking":1}}]`},
		{"2", "5134", "4350", `[{"entityType":"product","id":5673},{"entityType":"product","id":5554}]`},
		{"3", "5134", "5554", `[{"entityType":"product","id":5799}]`},
		{"1", "5134", "5799", `[]`},
	}
	i := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		step := steps[i]
		q := r.URL.Query()
		if q.Get("url") != backend.DigitalRankURL || q.Get("page") != step.page ||
			q.Get("firstItem") != step.first || q.Get("lastItem") != step.last {
			t.Errorf("request %d: %v", i, q)
		}
		fmt.Fprintf(w, `{"data":%s}`, step.body)
		i++
	}))
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	q := backend.PageQuery{URL: backend.DigitalRankURL, Title: "排行榜", Page: 1}
	for _, page := range []int{1, 2, 3, 1} {
		q.Page = page
		result, err := b.PageEntries(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		q.Cursor = result.Cursor
		if page > 1 && (len(result.Entries) == 0 || !result.Entries[0].Ranked) {
			t.Fatalf("rank presentation for page %d: %+v", page, result.Entries)
		}
		if len(result.Entries) > 0 && page == 1 && result.Entries[0].Card.DefaultTab != 1 {
			t.Fatalf("default group: %+v", result.Entries[0].Card)
		}
	}
}

func TestSeparateContentPaginatesWithoutRefetchingHead(t *testing.T) {
	const parent = "/page?url=IOS_FIND_ERSHOU"
	const content = "#/feed/ershouList?dataListType=staggered"
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		q := r.URL.Query()
		if q.Get("url") == parent && requests == 1 {
			fmt.Fprintf(w, `{"data":[{"entityType":"card","entityTemplate":"configCard","extraDataArr":{"flexList":"1","url":%q}}]}`, content)
			return
		}
		if q.Get("url") != content || requests == 3 && (q.Get("page") != "2" || q.Get("firstItem") != "101" || q.Get("lastItem") != "99") {
			t.Errorf("request %d: %v", requests, q)
		}
		fmt.Fprint(w, `{"data":[{"entityType":"feed","id":101},{"entityType":"feed","id":99}]}`)
	}))
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	first, err := b.PageEntries(t.Context(), backend.PageQuery{URL: parent, Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.PageEntries(t.Context(), backend.PageQuery{URL: parent, Page: 2, ContentURL: first.ContentURL, Cursor: first.Cursor})
	if err != nil {
		t.Fatal(err)
	}
	if requests != 3 {
		t.Fatalf("got %d requests, want the parent and two content pages", requests)
	}
}

func TestReplyCardKeepsTheComment(t *testing.T) {
	entries := entriesFromObjects([]map[string]any{{
		"entityType": "feed_reply", "id": "103", "fid": "201", "message": "看图[图片]", "pic": "http://image.coolapk.com/feed/a.jpg",
		"likenum": "12", "replynum": "5", "userAction": map[string]any{"like": "1"},
	}})
	if len(entries) != 1 || entries[0].ID != "reply:103" {
		t.Fatalf("entries = %+v", entries)
	}
	f := entries[0].Feed
	if f.ID != "201" || f.ReplyID != "103" || !f.Liked || f.Stats.Likes != 12 || f.Stats.Comments != 5 || len(f.Images) != 1 || f.Content != "看图" {
		t.Errorf("card = %+v", f)
	}
}

func TestReplyQuotesItsPost(t *testing.T) {
	f := replyAsFeed(map[string]any{"entityType": "feed_reply", "id": "618", "fid": "744", "message": "测试", "feed": map[string]any{
		"id": "744", "uid": "19", "username": "作者", "message": "<a href=\"/t/话题\">#话题#</a> 原帖正文", "pic": "http://image.coolapk.com/feed/a.jpg", "url": "/feed/744"}})
	post := f.Forward
	if post == nil || post.ID != "744" || post.Author.ID != "19" || post.Author.Name != "作者" ||
		post.Content != "#话题# 原帖正文" || len(post.Images) != 1 {
		t.Fatalf("quoted post = %+v", post)
	}
	if f := replyAsFeed(map[string]any{"id": "618", "fid": "744", "message": "测试"}); f.Forward != nil {
		t.Fatalf("a reply without its post quotes %+v", f.Forward)
	}
}

func TestRequestLogOmitsPageSearchTerms(t *testing.T) {
	q := url.Values{"url": {coolapk.TopicTagListURL("private", "lastupdate")}, "title": {"private"}, "page": {"2"}}
	if got := queryOf(q); got != " {route=/topic/tagList page=2}" {
		t.Errorf("logged query = %q", got)
	}
}
