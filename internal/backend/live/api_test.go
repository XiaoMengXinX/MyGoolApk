package live

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"app/internal/backend"

	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestPublishPermissionAllowsAcknowledgmentsAndPreservesDenials(t *testing.T) {
	for _, data := range []string{"", "null", "1", "true", "{}", `""`} {
		if err := publishPermission(&coolapk.RawResponse{Data: json.RawMessage(data)}, nil); err != nil {
			t.Errorf("successful data %q rejected: %v", data, err)
		}
	}
	const denial = "发布受限"
	if err := publishPermission(&coolapk.RawResponse{Data: json.RawMessage(`"` + denial + `"`)}, nil); err == nil || err.Error() != denial {
		t.Fatalf("publishing restriction = %v", err)
	}
}

func TestDailyNoticeAndTopicDiscussions(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[
		{"entityType":"card","entityTemplate":"headCard","title":"注意事项","subTitle":"发布资讯前请注意阅读","description":"<a href=\"/t/今日热点\">#今日热点#</a>\n请注明来源。"},
		{"entityType":"card","entityTemplate":"refreshCard","title":"格式参考"},
		{"entityType":"topic","title":"资讯","hot_num_txt":"6.6万","commentnum_txt":"4","follownum":5},
		{"entityType":"topic","title":"新话题","hot_num_txt":"642","commentnum_txt":"0","follownum":0}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 4 {
		t.Fatalf("entries = %+v", entries)
	}
	notice := entries[0].Card
	if notice.Kind != backend.CardNote || notice.Title != "注意事项" || notice.Subtitle != "发布资讯前请注意阅读" || len(notice.Note) == 0 {
		t.Fatalf("notice = %+v", notice)
	}
	if entries[1].Card.Kind != backend.CardTitle || entries[1].Card.Title != "格式参考" {
		t.Fatalf("reference section = %+v", entries[1])
	}
	if got := entries[2].Subtitle; !strings.Contains(got, "6.6万热度") || !strings.Contains(got, "4讨论") || strings.Contains(got, "关注") {
		t.Errorf("topic counts = %q", got)
	}
	if got := entries[3].Subtitle; got != "642热度  0讨论" {
		t.Errorf("new topic counts = %q", got)
	}
}

func TestProfileHotFeedUsesAHeaderAndFooterLink(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[
		{"entityType":"card","entityTemplate":"titleCard","entityId":"homeTabUserHotFeedTitleCard","title":"他的热门动态","url":"#/feed/userHotFeedList?uid=42"},
		{"entityType":"card","entityTemplate":"refreshCard","entityId":"homeTabUserHotFeedMoreCard","title":"他的全部热门动态","url":"#/feed/userHotFeedList?uid=42"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 2 || entries[0].Card.Kind != backend.CardTitle || entries[1].Card.Kind != backend.CardFooterLink ||
		entries[0].Card.URL != "#/feed/userHotFeedList?uid=42" || entries[0].Card.URL != entries[1].Card.URL {
		t.Fatalf("profile hot feed cards = %+v", entries)
	}
}

func TestFeedPublishingLayouts(t *testing.T) {
	for _, mode := range []int{0, 1, 2} {
		feed := feedFromObject(map[string]any{"id": "75269467", "feedType": "feed", "is_html_article": float64(mode)})
		if feed.BigCover != (mode == 2) || feed.IsArticle != (mode == 1) {
			t.Errorf("publishing mode %d = %+v", mode, feed)
		}
	}
}

func TestFeedAuthorFollowState(t *testing.T) {
	for _, state := range []string{"-1", "0", "1"} {
		object, err := decodeAPIObject(json.RawMessage(`{"id":"1","userAction":{"followAuthor":` + state + `}}`))
		if err != nil {
			t.Fatal(err)
		}
		feed := feedFromObject(object)
		if feed.AuthorFollowed != (state == "1") {
			t.Errorf("followAuthor=%s: followed=%v", state, feed.AuthorFollowed)
		}
	}
}

func TestDailyNewsCarouselIsClassifiedAsOneCard(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[
		{"entityType":"card","entityTemplate":"imageCarouselCard_1","extraDataArr":{"cardPageName":"V8_APP_HEADLINE"},"entities":[{"entityType":"imageText","title":"活动","url":"/page?url=EVENT","pic":"https://image.coolapk.com/a.jpg"},{"entityType":"imageText","title":"兴趣小组","url":"/t/户外兴趣小组","pic":"https://image.coolapk.com/b.jpg"}]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 1 || entries[0].Card == nil || entries[0].Card.Kind != backend.CardBanner || !entries[0].Card.News || len(entries[0].Card.Items) != 2 {
		t.Fatalf("expected one news carousel with both items, got %+v", entries)
	}
}

func TestHeadlineRecentVisitsCardIsMarked(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[
		{"entityType":"card","entityTemplate":"iconMiniScrollCard","url":"#/member/userDeviceWithHitRecentList","extraDataArr":{"cardPageName":"V8_APP_HEADLINE"},"entities":[{"entityType":"topic","title":"OneUI9","url":"/t/OneUI9"}]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 1 || entries[0].Card == nil || !entries[0].Card.RecentVisits {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestFabCardOpensTopicWriters(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[
		{"entityType":"card","entityTemplate":"fabCard","entities":[
			{"entityType":"fab","title":"发布科技资讯→","url":"/feed/writer?type=topic&tag=今日热点&orderBy=lastupdate"},
			{"entityType":"fab","title":"无话题","url":"/feed/writer?type=topic"}
		]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 1 || entries[0].Card == nil || entries[0].Card.Kind != backend.CardFab {
		t.Fatalf("entries = %+v", entries)
	}
	items := entries[0].Card.Items
	if len(items) != 1 || items[0].Title != "发布科技资讯" {
		t.Fatalf("items = %+v", items)
	}
	if target := backend.ResolveLink(items[0].URL); target.Kind != backend.LinkTopicWriter || target.Param != "今日热点" {
		t.Errorf("link = %+v", target)
	}
}

func TestDailyNewsPresentation(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[
		{"entityType":"card","entityTemplate":"imageTextGridCard","entities":[{"entityType":"imageText","title":"芯片开售","url":"/feed/1","pic":"https://image.coolapk.com/a.jpg"},{"entityType":"imageText","title":"手机销量","url":"/feed/2","pic":"https://image.coolapk.com/b.jpg"}]},
		{"entityType":"card","entityTemplate":"imageTextGridCard","entities":[{"entityType":"imageText","title":"众测","url":"/page?url=A","pic":"https://image.coolapk.com/c.jpg"}]},
		{"entityType":"feed","entityTemplate":"articleNews","id":3,"editor_title":"编辑选用的标题","message":"帖子完整正文","picArr":["https://image.coolapk.com/c@800x600.jpg"]},
		{"entityType":"feed","id":4,"message":"普通动态"},
		{"entityType":"card","entityTemplate":"configCard","extraDataArr":{"pageTitle":"今日酷安:2026年11月27日"}}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 4 {
		t.Fatalf("got %d entries", len(entries))
	}
	if c := entries[0].Card; c == nil || c.Kind != backend.CardImageGrid || len(c.Items) != 2 {
		t.Fatalf("image grid = %+v", c)
	}
	if c := entries[1].Card; c == nil || c.Kind != backend.CardBanner || c.Title != "众测" || len(c.Items) != 1 {
		t.Fatalf("single image = %+v", c)
	}
	if e := entries[2]; e.Kind != backend.EntryNews || e.Title != "编辑选用的标题" || e.Feed.Content != "帖子完整正文" || len(e.Feed.Images) != 1 {
		t.Fatalf("news = %+v", e)
	}
	if entries[3].Kind != backend.EntryFeed {
		t.Error("the ordinary post did not keep its feed presentation")
	}
	if title := pageTitle(objects); title != "今日酷安:2026年11月27日" {
		t.Errorf("page title = %q", title)
	}
}

func TestMixedCardsAndFeedFields(t *testing.T) {
	data := json.RawMessage(`[
		{"entityType":"card","entities":[{"entityType":"feed","id":"41","feedType":"feedArticle","message_title":"Nested article","pic":"http://image.coolapk.com/feed/a@1200x600.jpg"}]},
		{"entityType":"feed","id":42,"username":"Coolapk user","userAvatar":"http://avatar.coolapk.com/a.jpg","message":"Hello <a href=\"/t/mygo\">#MyGo#</a><br>native UI","dateline":1700000000,"likenum":"12","commentnum":7,"favnum":3,"targetRow":{"title":"OPPO Reno17","targetType":"product","id":86},"relationRows":[{"title":"酷安图赏与评测","url":"/page?url=channel"}],"picArr":["http://image.coolapk.com/feed/b@800x800.jpg"]}
	]`)
	objects, err := decodeAPIObjects(data)
	if err != nil {
		t.Fatal(err)
	}
	feeds := feedsFromObjects(objects)
	if len(feeds) != 2 {
		t.Fatalf("got %d feeds, want 2", len(feeds))
	}
	if feeds[0].ID != "41" || feeds[0].Title != "Nested article" {
		t.Fatalf("nested feed was not preserved: %+v", feeds[0])
	}
	if got := feeds[1].Content; got != "Hello #MyGo#\nnative UI" {
		t.Errorf("content = %q", got)
	}
	if got := feeds[1].Images[0]; got.URL != "https://image.coolapk.com/feed/b@800x800.jpg" || got.Width != 800 || got.Height != 800 {
		t.Errorf("image = %+v", got)
	}
	if feeds[1].Stats.Likes != 12 || feeds[1].Stats.Comments != 7 || feeds[1].Stats.Favorites != 3 {
		t.Errorf("stats = %+v", feeds[1].Stats)
	}
	if got := feeds[1]; got.Target == nil || got.Target.ID != "86" || got.Relation == nil || got.Relation.URL != "/page?url=channel" {
		t.Errorf("feed links = target %+v, relation %+v", got.Target, got.Relation)
	}
}

func TestCleanAPITextWithoutMarkup(t *testing.T) {
	const text = "1 < 2, and this is plain text"
	if got := cleanAPIText(text); got != text {
		t.Fatalf("cleanAPIText changed plain text to %q", got)
	}
}

func TestCoverlessArticleKeepsItsPictures(t *testing.T) {
	o, err := decodeAPIObject(json.RawMessage(`{
		"entityType":"feed","id":1,"feedType":"feedArticle","message_cover":"",
		"pic":"http://image.coolapk.com/feed/a@800x1200.jpg",
		"picArr":["http://image.coolapk.com/feed/a@800x1200.jpg","http://image.coolapk.com/feed/b@800x1200.jpg"]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	f := feedFromObject(o)
	if f.Cover != nil || len(f.Images) != 2 || f.Images[0].URL != "https://image.coolapk.com/feed/a@800x1200.jpg" {
		t.Fatalf("cover = %v, pictures = %v", f.Cover, f.Images)
	}
}

func TestFeedKinds(t *testing.T) {
	data := json.RawMessage(`[
		{"entityType":"feed","id":1,"feedType":"feedArticle","message_title":"文章","message":"摘要","message_cover":"http://image.coolapk.com/feed_cover/a@1600x719.jpg","pic":"http://image.coolapk.com/feed_cover/a@1600x719.jpg","picArr":[]},
		{"entityType":"feed","id":2,"feedType":"video","message":"视频","media_url":"https://weibo.com/1","media_info":"{\"name\":\"片名\",\"cover\":\"https://wx4.sinaimg.cn/c.jpg\",\"duration\":\"34400\"}"},
		{"entityType":"feed","id":3,"feedType":"question","message_title":"问题","question_answer_num":4,"question_follow_num":2},
		{"entityType":"feed","id":4,"feedType":"answer","message_title":"问题","message":"回答"},
		{"entityType":"feed","id":5,"feedType":"picture","pic":"http://image.coolapk.com/picture/b@800x1200.jpg","picArr":["http://image.coolapk.com/picture/b@800x1200.jpg"]},
		{"entityType":"feed","id":6,"feedType":"feed","message":"文字","picArr":["http://image.coolapk.com/feed/c@100x100.jpg"]},
		{"entityType":"feed","id":7,"feedType":"ershou","title":"二手手机","ershou_info":{"product_price":"价格面议"},"picArr":["http://image.coolapk.com/feed/a.jpg","http://image.coolapk.com/feed/b.jpg"]}
	]`)
	objects, err := decodeAPIObjects(data)
	if err != nil {
		t.Fatal(err)
	}
	feeds := feedsFromObjects(objects)
	if len(feeds) != 7 {
		t.Fatalf("got %d feeds", len(feeds))
	}
	if f := feeds[0]; f.Kind != backend.PostArticle || f.Cover == nil || f.Cover.Width != 1600 || len(f.Images) != 0 {
		t.Errorf("article = %+v", f)
	}
	if f := feeds[1]; f.Kind != backend.PostVideo || f.Video == nil || f.Video.Duration != 34400*time.Millisecond || f.Video.CoverURL != "https://wx4.sinaimg.cn/c.jpg" || f.Video.URL != "https://weibo.com/1" || len(f.Images) != 0 {
		t.Errorf("video = %+v %+v", f, f.Video)
	}
	if f := feeds[2]; f.Kind != backend.PostQuestion || f.Answers != 4 || f.Followers != 2 {
		t.Errorf("question = %+v", f)
	}
	if f := feeds[3]; f.Kind != backend.PostAnswer || f.Title != "问题" || f.Content != "回答" {
		t.Errorf("answer = %+v", f)
	}
	if f := feeds[4]; f.Kind != backend.PostPicture || len(f.Images) != 1 || f.Images[0].Height != 1200 {
		t.Errorf("picture = %+v", f)
	}
	if f := feeds[5]; f.Kind != backend.PostText || len(f.Images) != 1 {
		t.Errorf("text = %+v", f)
	}
	if f := feeds[6]; f.Kind != backend.PostTrade || f.Price != "价格面议" || len(f.Images) != 2 {
		t.Errorf("trade = %+v", f)
	}
}

func TestSearchKeepsCommunityResults(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[
		{"entityType":"card","entityTemplate":"listCard","entityId":"card-app","title":"应用","url":"tab://app","entities":[{"entityType":"apk","id":10,"title":"An app"}]},
		{"entityType":"card","entityTemplate":"listCard","entityId":"card-product","title":"数码","url":"tab://product","description":"更多相关数码","entities":[{"entityType":"product","id":21,"title":"手机","hot_num_txt":"1.7万","feed_comment_num_txt":"2.4万","owner_star_average_score":"8.6","star_average_score":"7.6"},{"entityType":"apk","id":11,"title":"Another app"}]},
		{"entityType":"card","entityTemplate":"listCard","entityId":"card-topic","title":"话题","url":"tab://feedTopic","description":"更多相关话题","entities":[{"entityType":"topic","title":"iOS16","hot_num_txt":"7295","commentnum_txt":"10.8万","star_average_score":"6.6"}]},
		{"entityType":"dyh","entityId":"31","title":"看看号"},
		{"entityType":"goods","entityId":"41","title":"商品"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(searchObjects(objects))
	if len(entries) != 3 {
		t.Fatalf("got %d community results, want 3", len(entries))
	}
	if c := entries[0].Card; c == nil || c.URL != "tab://product" || c.More != "更多相关数码" || len(c.Results) != 1 || c.Results[0].ID != "21" || c.Results[0].Hot != "1.7万" || c.Results[0].Discussions != "2.4万" || c.Results[0].Score != "8.6" {
		t.Errorf("product preview = %+v", c)
	}
	if c := entries[1].Card; c == nil || len(c.Results) != 1 || c.Results[0].URL != "/t/iOS16" || c.Results[0].Hot != "7295" || c.Results[0].Discussions != "10.8万" || c.Results[0].Score != "6.6" {
		t.Errorf("topic preview = %+v", c)
	}
	if c := entries[2]; c.Title != "看看号" || c.URL != backend.ChannelURLPrefix+"31" {
		t.Errorf("channel = %+v", c)
	}
}

// An article's body is its message_raw_output blocks, in order.
func TestArticleBlocks(t *testing.T) {
	raw := `[{"type":"text","message":"开头<!--break-->第一段[欢呼]"},{"type":"image","url":"http://image.coolapk.com/feed/a@1206x6869.jpg","description":"说明"},{"type":"shareUrl","url":"https://example.com","title":"标题","subTitle":"副标题","logo":"http://image.coolapk.com/l.png"},{"type":"text","message":" "}]`
	data, _ := json.Marshal([]map[string]any{{"entityType": "feed", "id": 1, "feedType": "feedArticle", "message_raw_output": raw}})
	objects, err := decodeAPIObjects(data)
	if err != nil {
		t.Fatal(err)
	}
	blocks := feedsFromObjects(objects)[0].Blocks
	if len(blocks) != 3 {
		t.Fatalf("got %d blocks, want text, image and link: %+v", len(blocks), blocks)
	}
	if blocks[0].Kind != backend.BlockText || blocks[0].Text != "开头第一段[欢呼]" {
		t.Errorf("text block = %+v", blocks[0])
	}
	if b := blocks[1]; b.Kind != backend.BlockImage || b.Image.Width != 1206 || b.Image.Height != 6869 || b.Caption != "说明" {
		t.Errorf("image block = %+v", b)
	}
	if b := blocks[2]; b.Kind != backend.BlockLink || b.Link.URL != "https://example.com" || b.Link.Title != "标题" {
		t.Errorf("link block = %+v", b)
	}
}

// The follow tab asks for the entry its selector remembers, or the first.
func TestSelectorEntry(t *testing.T) {
	var objects []map[string]any
	data := `[{"entityType":"card","entityTemplate":"iconScrollCard"},
	{"entityType":"card","entityTemplate":"selectorLinkCard","entities":[
		{"title":"全部关注","url":"/page?url=A"},
		{"title":"话题关注","url":"/page?url=B","extraData":{"rememberSelected":1}}]}]`
	if err := json.Unmarshal([]byte(data), &objects); err != nil {
		t.Fatal(err)
	}
	if u, title := selectorEntry(objects); u != "/page?url=B" || title != "话题关注" {
		t.Errorf("remembered entry = %q %q", u, title)
	}
	objects[1]["entities"].([]any)[1].(map[string]any)["extraData"] = nil
	if u, title := selectorEntry(objects); u != "/page?url=A" || title != "全部关注" {
		t.Errorf("first entry = %q %q", u, title)
	}
	if u, _ := selectorEntry(objects[:1]); u != "" {
		t.Errorf("no selector gave %q", u)
	}
}

// A page that ends with its tabs lists them as the card that chooses the rows
// below, and the people and events a tab's list holds as links.
func TestTabPagesAndLinkRows(t *testing.T) {
	data := json.RawMessage(`[
		{"entityType":"card","entityTemplate":"messageCard","description":"读 <a href=\"t/今日热点\">#今日热点#</a>"},
		{"entityType":"card","entityTemplate":"iconTabLinkGridCard","entities":[
			{"entityType":"iconTabLink","title":"众测","url":"/page?url=V8_A"},
			{"entityType":"iconTabLink","title":"线下","url":"V8_B"},
			{"entityType":"iconTabLink","title":"投票","url":"#/feed/digestList?type=16"}]},
		{"entityType":"card","entityTemplate":"configCard","title":"默认配置"},
		{"entityType":"user","uid":12202,"username":"酷安小编","fans":140466},
		{"entityType":"pear_goods","id":7,"goods_title":"摄影活动","goods_promo_title":"2026年8月8日","goods_tags":"北京,8人","goods_url":"https://m.coolapk.com/activity/x"}
	]`)
	objects, err := decodeAPIObjects(data)
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 4 {
		t.Fatalf("got %d entries, want 4: %+v", len(entries), entries)
	}
	if c := entries[0].Card; c == nil || c.Kind != backend.CardNote || len(c.Note) == 0 {
		t.Errorf("note = %+v", entries[0].Card)
	}
	tabs := entries[1].Card
	if tabs == nil || !tabs.Chooses() || len(tabs.Items) != 3 {
		t.Fatalf("tabs = %+v", tabs)
	}
	for i, want := range []string{"/page?url=V8_A", "/page?url=V8_B", "#/feed/digestList?type=16"} {
		if got := tabs.Items[i].URL; got != want {
			t.Errorf("tab %d url = %q, want %q", i, got, want)
		}
	}
	if e := entries[2]; e.Kind != backend.EntryLink || e.URL != "/u/12202" || e.Title != "酷安小编" || !e.Round || e.Subtitle != "140466粉丝" {
		t.Errorf("user = %+v", e)
	}
	if e := entries[3]; e.Kind != backend.EntryOfflineEvent || e.URL != "https://m.coolapk.com/activity/x" || e.Event == nil ||
		e.Event.Date != "2026年8月8日" || !slices.Equal(e.Event.Tags, []string{"北京", "8人"}) {
		t.Errorf("event = %+v", e)
	}
}

func TestVoteBodyUsesMessage(t *testing.T) {
	object := map[string]any{"feedType": "vote", "message": "", "message_raw_output": "[]"}
	if f := feedFromObject(object); f.Content != "" || len(f.Rich) != 0 {
		t.Fatalf("empty vote body produced %q, %+v", f.Content, f.Rich)
	}
	object["message"] = "[]"
	if f := feedFromObject(object); f.Content != "[]" {
		t.Fatalf("literal brackets in the vote body became %q", f.Content)
	}
}

func TestVoteCounts(t *testing.T) {
	parse := func(src string) *backend.Vote {
		var o map[string]any
		if err := json.Unmarshal([]byte(src), &o); err != nil {
			t.Fatal(err)
		}
		return voteFromObject(o)
	}
	open := parse(`{"id":1,"type":0,"total_vote_num":6,"total_comment_num":2,"max_select_num":1,"options":[
		{"id":6337,"title":"A","total_select_num":-999,"color":"#F44336"},{"id":6338,"title":"B","total_select_num":-999,"color":"#2196F3"}]}`)
	if open.Counted || !open.Versus || open.Options[0].Votes != 0 || open.Options[0].Color != 0xF44336 || open.Voters != 6 || open.Opinions != 2 {
		t.Errorf("open versus vote = %+v", open)
	}
	if listed := parse(`{"id":2,"type":1,"options":[{"id":1,"title":"A"},{"id":2,"title":"B"}]}`); listed.Counted || listed.Versus {
		t.Errorf("listed vote = %+v", listed)
	}
	done := parse(`{"id":3,"type":1,"max_select_num":2,"user_selected_option":1,"user_vote_comment_status":1,"options":[{"id":1,"title":"A","total_select_num":3},{"id":2,"title":"B","total_select_num":0}]}`)
	if !done.Counted || done.Options[0].Votes != 3 || done.MaxSelect != 2 || !done.Options[0].Chosen || done.Options[1].Chosen || !done.OpinionPosted {
		t.Errorf("counted vote = %+v", done)
	}
}

func TestDigitalCardMetadata(t *testing.T) {
	objects, err := decodeAPIObjects([]byte(`[
	    {"entityType":"card","entityTemplate":"iconLinkGridCard","url":"#/product/categoryList?listType=grid","entities":[{"entityType":"iconLink","title":"手机","pic":"https://image.coolapk.com/phone.png"}]},
	    {"entityType":"card","entityTemplate":"iconLongTitleGridCard","title":"今日热门","extraDataArr":{"withRanking":"1"},"entities":[{"entityType":"product","id":11,"title":"手机甲","hot_num_txt":"61.0万","star_average_score":"9.3","rating_total_num_txt":"5828","owner_star_total_count":4873}]},
	    {"entityType":"card","entityTemplate":"productTimelineListCard","title":"发布日历","entities":[{"entityType":"product","id":12,"title":"手机乙","release_status":0,"release_time":"2026年12月"}]},
	    {"entityType":"card","entityTemplate":"iconListCard","title":"屏幕榜","entities":[{"entityType":"product","id":13,"title":"平板","feed_comment_num_txt":"599","owner_star_average_score":"9.6","extraData":"{\"rightStyle\":\"text\",\"rightTopText\":\"9.8\",\"rightBottomText\":\"屏幕分\"}"}]},
	    {"entityType":"card","entityTemplate":"feedListCard","title":"爆料站","url":"/page?url=V8_JINRI_NEWPHONE666","entities":[{"entityType":"feed","entityTemplate":"articleNews","id":14,"editor_title":"编辑标题"}]},
	    {"entityType":"card","entityTemplate":"iconListCard","title":"酷友点评","entities":[{"entityType":"feed","entityTemplate":"feed","id":15,"title":"千城一心的点评","feedType":"rating","picArr":[],"targetRow":{"title":"vivo S18 Pro","logo":"http://image.coolapk.com/device.png","star_average_score":"8.8","star_total_count":200}}]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	kinds := []backend.CardKind{backend.CardIcons, backend.CardRanking, backend.CardTimeline, backend.CardProductList, backend.CardEntries, backend.CardList}
	if len(entries) != len(kinds) {
		t.Fatalf("got %d cards, want %d", len(entries), len(kinds))
	}
	for i, want := range kinds {
		if c := entries[i].Card; c == nil || c.Kind != want {
			t.Fatalf("card %d = %+v, want kind %d", i, c, want)
		}
	}
	if c := entries[0].Card; c.Columns != 5 || !c.Items[0].Round {
		t.Errorf("category layout = %+v", c)
	}
	if item := entries[1].Card.Items[0]; item.Hot != "61.0万" || item.Rating.Count != "5828" || item.Rating.OwnerCount != "4873" {
		t.Errorf("ranked item metadata = %+v", item)
	}
	if rating := entries[2].Card.Items[0].Rating; rating.ReleaseDate != "2026年12月" || !rating.Unreleased {
		t.Errorf("timeline = %+v", rating)
	}
	if item := entries[3].Card.Items[0]; item.Discussions != "599" || item.Rating.Score != "9.8" || item.Rating.Label != "屏幕分" {
		t.Errorf("screen rating row = %+v", item)
	}
	if c := entries[4].Card; c.URL == "" || c.Results[0].Title != "编辑标题" || c.Results[0].Kind != backend.EntryNews {
		t.Errorf("news section = %+v", c)
	}
	if item := entries[5].Card.Items[0]; item.Pic != "https://image.coolapk.com/device.png" || item.Title != "千城一心的点评" || item.URL != "/feed/15" {
		t.Errorf("text review = %+v", item)
	}
}

func TestVideoChannelEntriesAndPreview(t *testing.T) {
	objects, err := decodeAPIObjects([]byte(`[
	    {"entityType":"card","entityTemplate":"iconMiniLinkGridCard","extraDataArr":{"cardPageName":"V9_HOME_TAB_SHIPIN"},"entities":[
	        {"entityType":"iconMiniLink","title":"最新发布","url":"#/feed/mediaList?filterRepeatUser=1&cacheExpires=60"},
	        {"entityType":"iconMiniLink","title":"热门视频","url":"#/feed/mediaList?filterRepeatUser=1&orderBy=rank_score&cacheExpires=60"},
	        {"entityType":"iconMiniLink","title":"发视频","url":"/feed/writer?type=share"}
	    ]},
	    {"entityType":"feed","entityTemplate":"feed","id":1,"feedType":"video","media_info":"{\"cover\":\"https://wx3.sinaimg.cn/orj480/example.jpg\"}"},
	    {"entityType":"feed","entityTemplate":"feed","id":2,"feedType":"video","picArr":["http://image.coolapk.com/preview.jpg"]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	card := entries[0].Card
	if card.Kind != backend.CardMiniLinks || len(card.Items) != 2 ||
		card.Items[0].URL != "#/feed/mediaList?filterRepeatUser=1&cacheExpires=60" ||
		card.Items[1].URL != "#/feed/mediaList?filterRepeatUser=1&orderBy=rank_score&cacheExpires=60" {
		t.Fatalf("video channel links = %+v", card)
	}
	for i, cover := range []string{"https://wx3.sinaimg.cn/orj480/example.jpg", "https://image.coolapk.com/preview.jpg"} {
		if v := entries[i+1].Feed.Video; v == nil || v.CoverURL != cover {
			t.Errorf("preview %d = %+v", i, v)
		}
	}
}

func TestTopicRatingAggregates(t *testing.T) {
	object, err := decodeAPIObject([]byte(`{
	    "star_average_score":"9.2","star_total_count":1280,"rating_total_num":0,
	    "v4_rating_total_count":1204,"rating_item_info":[{"name":"美观度","average_score":"9.3"}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	r := aggregateRating(object, false)
	if r == nil || r.Score != "9.2" || r.Users != 1280 || r.Detailed != 1204 ||
		len(r.Sides) != 1 || r.Sides[0] != (backend.RatingSide{Name: "美观度", Score: 9.3}) {
		t.Fatalf("topic rating = %+v", r)
	}
}

// The fields are those of /v6/product/detail for 小米18 (2026-12-17).
func TestProductRatingKeepsOwnersAndEveryone(t *testing.T) {
	object, err := decodeAPIObject([]byte(`{
	    "owner_star_average_score":"9.6","owner_star_total_count":1347,"v4_rating_owner_total_count":1329,
	    "owner_star_1_count":2,"owner_star_2_count":1,"owner_star_3_count":13,"owner_star_4_count":177,"owner_star_5_count":1154,
	    "recent_30_days_owner_star_average_score":"9.6","recent_30_days_owner_star_total_count":1347,"recent_30_days_owner_goods_percent":"98",
	    "ownerRatingChart":{"x":[{"datelineStr":"12.14","score":"9.6","count":648}]},
	    "star_average_score":"9.5","star_total_count":1828,"v4_rating_total_count":1772,
	    "star_1_count":43,"star_2_count":5,"star_3_count":23,"star_4_count":205,"star_5_count":1552,
	    "recent_30_days_star_average_score":9.5,"recent_30_days_star_total_count":1828,"recent_30_days_goods_percent":"96",
	    "ratingChart":{"x":[{"datelineStr":"12.14","score":"9.6","count":869}]},
	    "rating_item_info":[{"name":"续航","average_score":"9.5","owner_average_score":"9.6"}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	r := aggregateRating(object, true)
	if r == nil || !r.Owner || r.Score != "9.6" || r.Owners != 1347 || r.Detailed != 1329 || len(r.Sides) != 1 || r.Sides[0].Score != 9.6 ||
		r.Stats == nil || r.Stats.Stars != [5]int{2, 1, 13, 177, 1154} || r.Stats.RecentPositive != "98" || len(r.Stats.Weekly.Periods) != 1 || r.Stats.Weekly.Periods[0].Count != 648 {
		t.Fatalf("owners' rating = %+v", r)
	}
	e := r.Everyone
	if e == nil || e.Owner || e.Score != "9.5" || e.Users != 1828 || e.Detailed != 1772 || len(e.Sides) != 1 || e.Sides[0].Score != 9.5 ||
		e.Stats == nil || e.Stats.Stars[4] != 1552 || e.Stats.RecentScore != "9.5" || len(e.Stats.Weekly.Periods) != 1 || e.Stats.Weekly.Periods[0].Count != 869 {
		t.Fatalf("everyone's rating = %+v", e)
	}
	delete(object, "owner_star_average_score")
	if r := aggregateRating(object, true); r == nil || r.Owner || r.Users != 1828 {
		t.Fatalf("only overall rating = %+v", r)
	}
}

func TestReplyPreservesThreadTargetAndAuthorReplyFlag(t *testing.T) {
	obj, err := decodeAPIObject(json.RawMessage(`{"id":10,"isFeedAuthorReply":1,"replyRows":[{"id":16,"rid":14,"rrid":10,"ruid":77,"rusername":"层主"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	r := replyFromObject(obj)
	if !r.AuthorReplied || len(r.Children) != 1 || r.Children[0].ParentReplyID != "14" || r.Children[0].ReplyToID != "77" {
		t.Fatalf("thread relations: %+v", r)
	}
}

func TestPinnedProfileEntry(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[{"entityType":"feed","id":1},{"entityType":"feed","id":2,"isStickTop":1},{"entityType":"feed","id":3,"isStickTop":"0"}]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 3 || entries[0].Pinned || !entries[1].Pinned || entries[2].Pinned {
		t.Fatalf("incorrect pin badges: %+v", entries)
	}
}

func TestProfileLikedEntryKeepsTheOriginalAuthor(t *testing.T) {
	objects, err := decodeAPIObjects(json.RawMessage(`[
		{"entityType":"feed","id":75468225,"uid":10202420,"topInfo":{
			"message":"TA点赞了此内容，点击查看更多",
			"url":"/page/dataList?title=TA的赞&url=%2fmemberDoingRecent%2fmemberDoingFeedList%3ftype%3drecent_like_feed_list%26uid%3d44036038"
		}},
		{"entityType":"feed","id":75468000,"uid":44036038}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 2 || entries[0].Feed.Author.ID != "10202420" || entries[1].LikeActivity != nil {
		t.Fatalf("profile entries = %+v", entries)
	}
	want := backend.LinkTarget{Kind: backend.LinkPage, Title: "TA的赞", Param: "/memberDoingRecent/memberDoingFeedList?type=recent_like_feed_list&uid=44036038"}
	if activity := entries[0].LikeActivity; activity == nil || activity.Message != "TA点赞了此内容，点击查看更多" || activity.Target != want {
		t.Fatalf("profile like activity = %+v", activity)
	}
}
