package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

// fakeBackend serves fixed content and counts what the pages ask for.
type fakeBackend struct {
	mu      sync.Mutex
	sorts   []backend.ReplySort
	details map[string]int
	uid     string
	feed    backend.Feed
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{details: map[string]int{}, feed: backend.Feed{
		ID: "1", Author: backend.Author{ID: "9", Name: "作者"}, Content: "第一条",
		Target: &backend.Target{Title: "一加15"}, Stats: backend.Stats{Likes: 3, Comments: 2},
	}}
}

func (b *fakeBackend) Feed(context.Context, backend.FeedQuery) (backend.FeedPage, error) {
	return backend.FeedPage{Feeds: []backend.Feed{b.feed}}, nil
}
func (b *fakeBackend) Event(context.Context, string) (backend.EventDetail, error) {
	return backend.EventDetail{}, nil
}

func (*fakeBackend) DeleteBrowseHistory(context.Context, string) error { return nil }
func (*fakeBackend) SetRecentVisitPinned(context.Context, backend.RecentVisit, bool) error {
	return nil
}
func (*fakeBackend) DeleteRecentVisit(context.Context, string) error { return nil }
func (*fakeBackend) ClearRecentVisits(context.Context) error         { return nil }

func (b *fakeBackend) BrowseHistory(context.Context, int) (backend.BrowseHistoryPage, error) {
	return backend.BrowseHistoryPage{}, nil
}

func (b *fakeBackend) FeedDetail(_ context.Context, query backend.FeedDetailQuery) (backend.Feed, error) {
	b.mu.Lock()
	b.details[query.ID]++
	b.mu.Unlock()
	f := b.feed
	f.ID, f.Content = query.ID, "帖子 "+query.ID
	return f, nil
}

func (b *fakeBackend) LivePhotoVideoURL(context.Context, string) (string, error) {
	return "", errors.ErrUnsupported
}
func (*fakeBackend) ResolveFeedVideo(_ context.Context, v backend.Video) (backend.Video, error) {
	return v, nil
}
func (b *fakeBackend) Replies(_ context.Context, q backend.ReplyQuery) (backend.ReplyPage, error) {
	b.mu.Lock()
	b.sorts = append(b.sorts, q.Sort)
	b.mu.Unlock()
	return backend.ReplyPage{Replies: []backend.Reply{{ID: "r1", Author: backend.Author{ID: "8", Name: "评论者"}, Content: "热评内容"}}}, nil
}
func (b *fakeBackend) ReplyDetail(context.Context, string) (backend.Reply, error) {
	return backend.Reply{}, errors.ErrUnsupported
}
func (b *fakeBackend) Search(_ context.Context, q backend.SearchQuery) (backend.SearchPage, error) {
	if q.Keyword == "" {
		return backend.SearchPage{HotSearches: []backend.CardItem{{Title: "新机资讯"}}}, nil
	}
	switch q.Kind {
	case backend.SearchAll:
		return backend.SearchPage{Entries: []backend.PageEntry{
			{Kind: backend.EntryCard, ID: "products", Card: &backend.Card{Kind: backend.CardList, Title: "数码", URL: "tab://product", More: "更多相关数码", Results: []backend.PageEntry{{Kind: backend.EntryProduct, ID: "1", Title: "预览产品", Hot: "1.7万", Discussions: "2400", Score: "8.6"}}}},
			{Kind: backend.EntryFeed, ID: b.feed.ID, Feed: &b.feed},
		}}, nil
	case backend.SearchProducts:
		return backend.SearchPage{Entries: []backend.PageEntry{{Kind: backend.EntryProduct, ID: "1", Title: "搜索到的手机", Hot: "1.7万", Discussions: "2400", Score: "8.6"}}}, nil
	case backend.SearchQuestions:
		question := backend.Feed{ID: "301", Kind: backend.PostQuestion, Title: "相机该怎么选"}
		answer := backend.Feed{ID: "302", Kind: backend.PostAnswer, Title: "相机该怎么选", Content: "先看拍摄需求"}
		entries := []backend.PageEntry{}
		if q.FeedType != "answer" {
			entries = append(entries, backend.PageEntry{Kind: backend.EntryFeed, ID: question.ID, Feed: &question})
		}
		if q.FeedType != "question" {
			entries = append(entries, backend.PageEntry{Kind: backend.EntryFeed, ID: answer.ID, Feed: &answer})
		}
		return backend.SearchPage{Entries: entries}, nil
	}
	return backend.SearchPage{}, nil
}
func (b *fakeBackend) MainConfig(context.Context) (backend.MainConfig, error) {
	return backend.MainConfig{SearchKeywords: []string{"户外兴趣小组"}}, nil
}
func (b *fakeBackend) AccountCards(context.Context) ([]backend.AccountCard, error) { return nil, nil }
func (b *fakeBackend) SearchSuggestions(context.Context, string) ([]string, error) { return nil, nil }
func (b *fakeBackend) User(_ context.Context, uid string) (backend.UserProfile, error) {
	return backend.UserProfile{Author: backend.Author{ID: uid, Name: "用户 " + uid}, FeedCount: 5}, nil
}
func (b *fakeBackend) CastVote(context.Context, string, []string) error         { return nil }
func (b *fakeBackend) PublishVoteOpinion(context.Context, string, string) error { return nil }
func (b *fakeBackend) DeleteReply(context.Context, string) error                { return nil }
func (b *fakeBackend) DeleteFeed(context.Context, string) error                 { return nil }
func (b *fakeBackend) FeedEdit(_ context.Context, id string) (backend.FeedDraft, error) {
	return backend.FeedDraft{EditID: id, Message: b.feed.Content}, nil
}
func (b *fakeBackend) FeedChanges(context.Context, string, int) ([]backend.FeedChange, error) {
	return nil, nil
}
func (b *fakeBackend) FeedChangeVersion(context.Context, string) (backend.Feed, error) {
	return b.feed, nil
}
func (b *fakeBackend) SetFeedPrivate(context.Context, string, bool) error { return nil }
func (b *fakeBackend) ProfilePinnedFeeds(context.Context, string) ([]string, error) {
	return nil, nil
}
func (b *fakeBackend) SetProfileFeedPinned(context.Context, string, string, bool) error {
	return nil
}
func (b *fakeBackend) SetFeedReplyPinned(context.Context, string, string, bool) error { return nil }
func (b *fakeBackend) UserEntries(context.Context, string, backend.UserFeedKind, backend.PageQuery) (backend.PageEntriesResult, error) {
	return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: b.feed.ID, Feed: &b.feed}}}, nil
}
func (b *fakeBackend) UserConnections(context.Context, string, backend.UserConnectionKind, int, backend.ListCursor) (backend.UserConnectionPage, error) {
	return backend.UserConnectionPage{}, nil
}
func (b *fakeBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL == backend.ProductCategoriesURL {
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryCategory, ID: "category:1000", Title: "手机分类", URL: "/page?url=cat"}}}, nil
	}
	f := b.feed
	switch q.URL {
	case "/page?url=V9_HOME_TAB_RANKING":
		selector := &backend.Card{Kind: backend.CardSelector, Items: []backend.CardItem{
			{Title: "今日热门", URL: "#/day"}, {Title: "手机榜", URL: "#/phone"}}}
		return backend.PageEntriesResult{Entries: []backend.PageEntry{
			{Kind: backend.EntryCard, ID: "card:selector", Card: selector},
			{Kind: backend.EntryFeed, ID: f.ID, Feed: &f}}}, nil
	case "#/phone":
		f = backend.Feed{ID: "2", Author: backend.Author{ID: "9", Name: "作者"}, Content: "手机的帖子"}
	}
	return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: f.ID, Feed: &f}}}, nil
}
func (b *fakeBackend) TopicCategories(context.Context) ([]backend.TopicCategory, error) {
	return []backend.TopicCategory{{Title: "推荐", URL: "u1"}, {Title: "摄影", URL: "u2"}}, nil
}
func (b *fakeBackend) TopicList(_ context.Context, c backend.TopicCategory, _ int, _ backend.ListCursor) (backend.TopicPage, error) {
	return backend.TopicPage{Items: []backend.TopicItem{{ID: "1", Title: c.Title + "话题", Subtitle: "1万热度"}}}, nil
}
func (b *fakeBackend) SessionUID() string { return b.uid }
func (b *fakeBackend) SessionCookie() string {
	if b.uid == "" {
		return ""
	}
	return "uid=" + b.uid + ";username=test;token=test"
}
func (b *fakeBackend) UserAgent() string               { return "" }
func (b *fakeBackend) SavedAccounts() []backend.Author { return nil }
func (b *fakeBackend) ImportSession(context.Context, string, string, string) (backend.Backend, error) {
	return b, nil
}
func (b *fakeBackend) SwitchAccount(string) (backend.Backend, error) { return b, nil }
func (b *fakeBackend) RemoveAccount(string) (backend.Backend, error) { return b, nil }
func (b *fakeBackend) RefreshSession(context.Context, bool) error    { return nil }
func (b *fakeBackend) OwnProfileDetails(context.Context) (backend.ProfileDetails, error) {
	return backend.ProfileDetails{}, nil
}
func (b *fakeBackend) UpdateProfileDetails(context.Context, backend.ProfileField, backend.ProfileDetails) error {
	return nil
}
func (b *fakeBackend) UpdateProfileImage(context.Context, backend.ProfileImage, backend.UploadImage) (string, error) {
	return "", nil
}

func (b *fakeBackend) AccountPrivacy(context.Context) (backend.AccountPrivacy, error) {
	return backend.AccountPrivacy{}, nil
}
func (b *fakeBackend) SetAccountPrivacy(context.Context, backend.PrivacySetting, string) error {
	return nil
}
func (b *fakeBackend) Device() backend.DeviceInfo {
	return backend.DeviceInfo{ID: "ID-1", Model: "iPhone 16", HardwareID: "iPhone17,3", SystemVersion: "26.7", AppDevice: "dev", AppToken: "tok"}
}
func (b *fakeBackend) SetDeviceProfile(model, hardwareID, salesModel, systemVersion string) error {
	return nil
}
func (b *fakeBackend) RegenerateDeviceProfile() error          { return nil }
func (b *fakeBackend) ResetDeviceID(ctx context.Context) error { return nil }
func (b *fakeBackend) ExportIdentity(parts backend.IdentityParts) ([]byte, error) {
	return json.Marshal(map[string]any{"uid": b.uid, "parts": parts})
}
func (b *fakeBackend) RestoreIdentity([]byte, backend.IdentityParts) (backend.Backend, error) {
	return b, nil
}
func (b *fakeBackend) UnreadCounts(context.Context) (backend.UnreadCounts, error) {
	return backend.UnreadCounts{}, nil
}
func (b *fakeBackend) Notifications(context.Context, backend.NoticeKind, int, backend.ListCursor) (backend.NotificationPage, error) {
	return backend.NotificationPage{}, nil
}
func (b *fakeBackend) MarkNotificationsRead(context.Context) error                  { return nil }
func (b *fakeBackend) ReplyNotificationSubscription(context.Context) (bool, error)  { return false, nil }
func (b *fakeBackend) SetReplyNotificationSubscription(context.Context, bool) error { return nil }
func (b *fakeBackend) ClearNotifications(context.Context) error                     { return nil }
func (b *fakeBackend) NoticeSenders(context.Context) ([]backend.NoticeSender, error) {
	return nil, nil
}
func (b *fakeBackend) ServiceNotices(context.Context, string, int, backend.ListCursor) (backend.NotificationPage, error) {
	return backend.NotificationPage{}, nil
}
func (b *fakeBackend) Chat(context.Context, backend.ChatQuery) (backend.ChatPage, error) {
	return backend.ChatPage{}, nil
}
func (b *fakeBackend) ChatImage(context.Context, string, bool) ([]byte, error)         { return nil, nil }
func (b *fakeBackend) SendMessage(context.Context, string, backend.MessageDraft) error { return nil }
func (b *fakeBackend) Conversations(context.Context, int, backend.ListCursor) (backend.ConversationPage, error) {
	return backend.ConversationPage{}, nil
}
func (b *fakeBackend) DeleteConversations(_ context.Context, ukeys []string) ([]string, error) {
	return ukeys, nil
}
func (b *fakeBackend) SetFeedLike(_ context.Context, _ string, liked bool) (int, error) {
	if liked {
		return 4, nil
	}
	return 3, nil
}
func (b *fakeBackend) SetReplyLike(context.Context, string, bool) (int, error) { return 0, nil }
func (b *fakeBackend) SetUserFollow(context.Context, string, bool) error       { return nil }
func (b *fakeBackend) SetQuestionFollow(context.Context, string, bool) error   { return nil }
func (b *fakeBackend) SetUserBlocked(context.Context, string, bool) error      { return nil }
func (b *fakeBackend) BlockRules(context.Context) (backend.BlockConfig, error) {
	return backend.BlockConfig{}, nil
}
func (*fakeBackend) UploadCollectionCover(context.Context, backend.UploadImage) (string, error) {
	return "https://image.coolapk.com/feed/cover.jpg", nil
}
func (b *fakeBackend) SetBlockRule(context.Context, backend.BlockRule, bool) error { return nil }
func (b *fakeBackend) TopicRatingTrends(context.Context, backend.RatingScope) (backend.RatingTrends, error) {
	return backend.RatingTrends{}, nil
}

func (b *fakeBackend) TopicNodeRatings(context.Context, backend.NodeRatingQuery) (backend.NodeRatingPage, error) {
	return backend.NodeRatingPage{}, nil
}

func (b *fakeBackend) Topic(context.Context, string, string) (backend.TopicDetail, error) {
	return backend.TopicDetail{}, nil
}
func (b *fakeBackend) SearchComposerTopics(ctx context.Context, keyword string, page int, _ backend.ListCursor) (backend.SearchPage, error) {
	return b.Search(ctx, backend.SearchQuery{Kind: backend.SearchTopics, Keyword: keyword, Page: page})
}
func (*fakeBackend) RecentPublishBoards(context.Context, int) ([]backend.PageEntry, error) {
	return nil, nil
}
func (*fakeBackend) PublishSections(context.Context, backend.LinkTarget) ([]backend.PublishSectionOption, error) {
	return nil, nil
}
func (*fakeBackend) PublishVideoInfo(_ context.Context, address string) (backend.PublishVideo, error) {
	return backend.PublishVideo{URL: address, Info: `{"name":"视频"}`, Title: "视频"}, nil
}
func (*fakeBackend) LoadFeedShareURL(_ context.Context, address string) (backend.Link, error) {
	return backend.Link{URL: address, Title: "链接标题"}, nil
}
func (b *fakeBackend) SetTopicFollow(context.Context, string, string, bool) error { return nil }
func (b *fakeBackend) Collections(context.Context, string, int, backend.ListCursor) (backend.CollectionPage, error) {
	return backend.CollectionPage{}, nil
}
func (b *fakeBackend) SetCollections(context.Context, string, []string, []string) (backend.FavoriteStatus, error) {
	return backend.FavoriteStatus{}, nil
}
func (b *fakeBackend) CollectionDetail(context.Context, string) (backend.CollectionDetail, error) {
	return backend.CollectionDetail{}, nil
}
func (b *fakeBackend) SetCollectionFollow(context.Context, string, bool) error { return nil }
func (b *fakeBackend) CheckCollectionCount(context.Context) error              { return nil }
func (b *fakeBackend) SaveCollection(_ context.Context, _ string, draft backend.CollectionDraft) (backend.CollectionDetail, error) {
	return backend.CollectionDetail{CollectionDraft: draft}, nil
}
func (b *fakeBackend) DeleteCollection(context.Context, string) error              { return nil }
func (b *fakeBackend) RemoveUnusableCollectionItems(context.Context, string) error { return nil }
func (b *fakeBackend) UserRatingTabs(context.Context, string) ([]backend.TopicTab, error) {
	return nil, nil
}
func (b *fakeBackend) CreateReply(context.Context, backend.ReplyDraft) (backend.Reply, error) {
	return backend.Reply{}, nil
}
func (b *fakeBackend) CreateFeed(context.Context, backend.FeedDraft) (backend.Feed, error) {
	return backend.Feed{}, nil
}
func (b *fakeBackend) FeedSummary(context.Context, backend.SummaryRequest, func(string)) (backend.FeedSummary, error) {
	return backend.FeedSummary{}, backend.ErrNoSummary
}

func (*fakeBackend) SetSummaryCacheEnabled(bool) error { return nil }

// start opens the app on b, in a phone-sized window, once what it asked the
// backend for has arrived.
func start(t *testing.T, b backend.Backend) *nsgotest.App {
	t.Helper()
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil }))
	settle(app)
	return app
}

// settle waits for the background requests of the page shown.
func settle(app *nsgotest.App) {
	for range 5 {
		time.Sleep(10 * time.Millisecond)
		app.Settle()
	}
}

// openCard presses the card of the headline tab; the neighbouring tabs the
// home page has built hold the same card.
func openCard(app *nsgotest.App) {
	app.Press("role:button 查看帖子 >> nth=1")
	settle(app)
}

// shows reports whether a view matches sel.
func shows(app *nsgotest.App, sel string) bool { return len(app.Query(sel)) > 0 }

func TestPhoneHomeSearchFoldsAboveTabs(t *testing.T) {
	for _, platform := range []core.OS{core.OSAndroid, core.OSIOS} {
		root := Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
			return &columnPages{fakeBackend: newFakeBackend()}, nil
		})
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			if err := writeLocalState(cx.DataDir(), localState{HomeChannelOrder: []string{"headline", "follow"}, DisableLiquidGlass: true}); err != nil {
				t.Fatal(err)
			}
			return root(cx)
		}, nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{
			OS: platform, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 44}, ReduceMotion: true,
		}))
		settle(app)
		post := app.WaitFor("text:动态100", time.Second)
		list := fmt.Sprintf("view:%d", detailList(t, post).ID)
		tabY := func() core.Points { return app.Find("role:tab 头条").WindowFrame().Origin.Y }
		startY := tabY()
		search := app.Find("role:button 搜索").WindowFrame()
		if startY != 44+48 || post.WindowFrame().Origin.Y < startY || search.Size.Height != 40 || search.Origin.X <= app.Find("role:button 账号").WindowFrame().Origin.X {
			t.Fatalf("%v: unexpected home header at %v", platform, startY)
		}
		checkBar := func() {
			bar := app.QueryMounted("id:channel-scrollbar")[0].WindowFrame()
			if bar.Origin.Y != tabY()+49 {
				t.Errorf("%v: scrollbar at %v, tabs at %v", platform, bar, tabY())
			}
		}
		checkBar()
		app.Scroll(list, 24)
		settle(app)
		checkBar()
		app.Scroll(list, 216)
		settle(app)
		checkBar()
		if tabY() != 44 {
			t.Errorf("%v: pinned tabs at %v", platform, tabY())
		}
		app.Scroll(list, -7)
		if tabY() != 44 {
			t.Errorf("%v: slight reversal exposed the search bar at %v", platform, tabY())
		}
		app.Scroll(list, 7)
		checkPicker := func() {
			y := tabY()
			app.Press("role:button 全部频道")
			app.FastForward(time.Second)
			if closeY := app.Find("role:button 关闭全部频道").WindowFrame().Origin.Y; closeY != y+4 {
				t.Errorf("%v: channel picker close button at %v, tabs at %v", platform, closeY, y)
			}
			app.Press("role:button 关闭全部频道")
			app.FastForward(time.Second)
		}
		checkPicker()
		app.Scroll(list, -64)
		settle(app)
		checkBar()
		if tabY() != startY {
			t.Errorf("%v: tabs returned to %v, want %v", platform, tabY(), startY)
		}
		app.Scroll(list, 7)
		if tabY() != startY {
			t.Errorf("%v: slight reversal folded the search bar to %v", platform, tabY())
		}
		app.Scroll(list, -7)
		checkPicker()
		app.Scroll(list, 200)
		settle(app)
		app.Press("role:tab 首页")
		app.FastForward(time.Second)
		settle(app)
		if tabY() != startY {
			t.Errorf("%v: header stayed folded after returning to top", platform)
		}
	}
}

func TestHomeHeaderFollowsNeighborAfterReversing(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{HomeChannelOrder: []string{"headline", homeHotURL}}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
			return &columnPages{fakeBackend: newFakeBackend()}, nil
		})(cx)
	}, nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 44}}))
	settle(app)
	list := fmt.Sprintf("view:%d", detailList(t, app.WaitFor("text:动态100", time.Second)).ID)
	press := func(title string) {
		app.Press("role:tab " + title)
		app.FastForward(time.Second)
		settle(app)
	}
	check := func(selector string, y, fold core.Points) {
		t.Helper()
		tabs := app.Find("role:tab 头条").WindowFrame().Origin.Y
		bar := app.QueryMounted("id:channel-scrollbar")[0].WindowFrame().Origin.Y
		if offset := app.Find(selector).Offset.Y; offset != y || tabs != 92-fold || bar != tabs+49 {
			t.Errorf("list at %v, tabs at %v, scrollbar at %v, want %v, %v, %v", offset, tabs, bar, y, 92-fold, 92-fold+49)
		}
	}
	app.ScrollTo(list, core.Point{Y: 240})
	settle(app)
	check(list, 240, 48)
	app.ScrollTo(list, core.Point{Y: 48})
	settle(app)
	check(list, 48, 0)
	press("热榜")
	hot := fmt.Sprintf("view:%d", detailList(t, app.Find("role:button 今日热门")).ID)
	check(hot, 0, 0)
	app.Scroll(hot, 24)
	settle(app)
	check(hot, 24, 24)
	press("头条")
	check(list, 24, 24)
	app.Scroll(list, 1)
	check(list, 25, 25)

	app.ScrollTo(list, core.Point{Y: 240})
	app.ScrollTo(list, core.Point{Y: 240 - core.DefaultPanSlop - 24})
	settle(app)
	press("热榜")
	check(hot, 24, 24)
	app.Scroll(hot, -24)
	settle(app)
	press("头条")
	check(list, 240-core.DefaultPanSlop-24, 24)
}

func TestTopicsTabKeepsTheHomeHeaderFold(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{HomeChannelOrder: []string{"headline", "topics"}}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
			return &columnPages{fakeBackend: newFakeBackend()}, nil
		})(cx)
	}, nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{OS: core.OSAndroid, OSVersion: core.OSVersion{Major: 35}, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 44}}))
	settle(app)
	tabY := func() core.Points { return app.Find("role:tab 头条").WindowFrame().Origin.Y }
	whole := tabY()
	list := fmt.Sprintf("view:%d", detailList(t, app.WaitFor("text:动态100", time.Second)).ID)
	press := func(title string) {
		app.Press("role:tab " + title)
		app.FastForward(time.Second)
		settle(app)
	}
	for _, tc := range []struct{ y, fold core.Points }{
		{240, 48}, {240 - core.DefaultPanSlop - 24, 24}, {48, 0}, {0, 0}, {24, 24},
	} {
		y, before := tc.y, whole-tc.fold
		app.ScrollTo(list, core.Point{Y: y})
		settle(app)
		if got := tabY(); got != before {
			t.Fatalf("headlines at %v: tabs at %v, want %v", y, got, before)
		}
		press("话题")
		if got := tabY(); got != before {
			t.Errorf("headlines at %v: tabs over topics at %v, want %v", y, got, before)
		}
		grid := detailList(t, app.FindMounted("text:推荐话题")).WindowFrame()
		if grid.Origin.X >= 390 || grid.Origin.X < 0 {
			t.Errorf("topic grid outside viewport: %v", grid)
		}
		if got, want := grid.Origin.Y, before+49; got != want {
			t.Errorf("headlines at %v: topic grid at %v, want %v", y, got, want)
		}
		press("头条")
		if got, offset := tabY(), app.Find(list).Offset.Y; got != before || offset != y {
			t.Errorf("returning to headlines: tabs at %v, list at %v, want %v and %v", got, offset, before, y)
		}
	}
}

func TestLocalFollowsShowTheWholeHomeHeader(t *testing.T) {
	b := &columnPages{fakeBackend: newFakeBackend()}
	b.uid = "1"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{HomeChannelOrder: []string{"headline", "follow"}}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 44}, ReduceMotion: true}))
	settle(app)
	tabY := func() core.Points { return app.Find("role:tab 头条").WindowFrame().Origin.Y }
	whole := tabY()
	press := func(selector string) {
		app.Press(selector)
		app.FastForward(time.Second)
		settle(app)
	}
	// The account's list, scrolled, gives way to the device's.
	press("role:tab 关注")
	press("role:tab 头条")
	press("role:tab 我的")
	press("role:button 设置")
	press("role:button 本地数据")
	press("role:switch 登录后也使用本地关注")
	for range 2 {
		app.Back()
		app.FastForward(time.Second)
		settle(app)
	}
	press("role:tab 首页")
	app.Scroll(fmt.Sprintf("view:%d", detailList(t, app.WaitFor("text:动态100", time.Second)).ID), 240)
	settle(app)
	if tabY() == whole {
		t.Fatal("scrolling the headlines did not fold the search bar")
	}
	press("role:tab 关注")
	if got := tabY(); got != whole {
		t.Fatalf("tabs over the local follows at %v, want %v", got, whole)
	}
}

func TestAndroidAutoHideNavBar(t *testing.T) {
	for _, floating := range []bool{false, true} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			state := localState{HomeChannelOrder: []string{"headline", "follow"}, FloatingNavBar: floating, AutoHideNavBar: true}
			if err := writeLocalState(cx.DataDir(), state); err != nil {
				t.Fatal(err)
			}
			return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
				return &columnPages{fakeBackend: newFakeBackend()}, nil
			})(cx)
		}, nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{
			OS: core.OSAndroid, Idiom: core.IdiomPhone, SafeArea: core.Edges{Bottom: 24}, ReduceMotion: true,
		}))
		settle(app)
		list := fmt.Sprintf("view:%d", detailList(t, app.WaitFor("text:动态100", time.Second)).ID)
		barY := func() core.Points { return app.QueryMounted("role:tab 首页")[0].WindowFrame().Origin.Y }
		shown := barY()
		app.Scroll(list, 24)
		if barY() != shown {
			t.Errorf("floating %v: bar moved before the search row collapsed", floating)
		}
		app.Scroll(list, 220)
		frame := app.Find(list).WindowFrame()
		if barY() < 800 || frame.Origin.Y+frame.Size.Height != 800 {
			t.Errorf("floating %v: hidden bar at %v, list at %v", floating, barY(), frame)
		}
		app.Scroll(list, -24)
		if barY() < 800 {
			t.Errorf("floating %v: bar returned before the search row expanded", floating)
		}
		app.Scroll(list, -64)
		if barY() != shown {
			t.Errorf("floating %v: bar returned to %v, want %v", floating, barY(), shown)
		}
		hide := func() {
			t.Helper()
			app.Scroll(list, 300)
			settle(app)
			if barY() < 800 {
				t.Fatalf("floating %v: bar did not hide", floating)
			}
		}
		hide()
		app.Press("role:tab 头条")
		settle(app)
		if barY() != shown {
			t.Errorf("floating %v: bar at %v after returning to the top, want %v", floating, barY(), shown)
		}
		hide()
		// A guest's follow tab is a short list with nothing to drag down.
		app.Press("role:tab 关注")
		settle(app)
		if barY() != shown {
			t.Errorf("floating %v: bar at %v over a list that fits, want %v", floating, barY(), shown)
		}
	}
}

func TestPhoneCatalogHeaderTracksSelectedCategory(t *testing.T) {
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return catalogBackend{newFakeBackend()}, nil
	}), nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone, ReduceMotion: true}))
	settle(app)
	app.Press("role:tab 数码")
	settle(app)
	app.Press("role:tab 数码库")
	settle(app)
	tabY := func() core.Points { return app.Find("role:tab 数码库").WindowFrame().Origin.Y }
	railY := func() core.Points { return app.Find("role:tab 热门分类").WindowFrame().Origin.Y }
	startY, gap := tabY(), railY()-tabY()
	checkAlignment := func() {
		t.Helper()
		bar := app.Find("id:channel-scrollbar").WindowFrame()
		if railY()-tabY() != gap || bar.Origin.Y != tabY()+49 {
			t.Fatalf("tabs %v, category rail %v, scrollbar %v", tabY(), railY(), bar)
		}
	}
	list := detailList(t, app.Find("text:手机甲"))
	app.Scroll(fmt.Sprintf("view:%d", list.ID), 48)
	settle(app)
	if tabY() >= startY {
		t.Fatal("catalog header did not fold")
	}
	checkAlignment()
	app.Press("role:tab 平板分类")
	settle(app)
	checkAlignment()
	if app.Find("text:平板甲").WindowFrame().Origin.Y < tabY()+48 {
		t.Fatal("first product is behind the tabs after switching categories")
	}
}

func TestHomeShowsTheHeadlineFeed(t *testing.T) {
	app := start(t, newFakeBackend())
	if !shows(app, "text:第一条") {
		t.Fatal("the headline feed is not shown")
	}
}

func TestPressingACardOpensThePostAndItsComments(t *testing.T) {
	b := newFakeBackend()
	app := start(t, b)
	openCard(app)
	settle(app)
	if !shows(app, "text:帖子 1") || !shows(app, "text:热评内容") {
		t.Fatalf("the post page shows no post or comment:\n%s", app.Dump())
	}
	if b.details["1"] != 1 {
		t.Errorf("the post was asked for %d times, want 1", b.details["1"])
	}
}

func TestCommentSortSwitches(t *testing.T) {
	b := newFakeBackend()
	app := start(t, b)
	openCard(app)
	settle(app)
	app.Press("role:button 评论排序，默认")
	settle(app)
	app.Press("role:menuitemradio 最新")
	settle(app)
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := len(b.sorts); n < 2 || b.sorts[0] != backend.RepliesRecent || b.sorts[n-1] != backend.RepliesLatest {
		t.Errorf("reply sorts asked for: %v, want recent first and latest last", b.sorts)
	}
}

func TestTopicChipOpensTheTopicPage(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:button 一加15 >> nth=1")
	settle(app)
	if !shows(app, "text:一加15") {
		t.Fatalf("the topic page is not shown:\n%s", app.Dump())
	}
	app.Back()
	app.FastForward(time.Second)
	settle(app)
	if !shows(app, "text:第一条") {
		t.Error("back does not return to the home page")
	}
}

type discussionOnlyBackend struct{ *fakeBackend }

func (discussionOnlyBackend) Topic(context.Context, string, string) (backend.TopicDetail, error) {
	return backend.TopicDetail{Title: "一加15", Tabs: []backend.TopicTab{{Title: "讨论", URL: "#/discussion"}}}, nil
}

func (b discussionOnlyBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	switch q.URL {
	case "#/discussion":
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{
			Kind: backend.EntryCard, ID: "discussion-sort", Card: &backend.Card{Kind: backend.CardSelector,
				Items: []backend.CardItem{{Title: "默认", URL: "#/discussion"}, {Title: "最新", URL: "#/discussion/latest"}}},
		}}}, nil
	case "#/discussion/latest":
		feed := backend.Feed{ID: "51", Content: "最新话题动态"}
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: feed.ID, Feed: &feed}}}, nil
	default:
		return b.fakeBackend.PageEntries(ctx, q)
	}
}

func TestSingleTopicDiscussionKeepsItsTabAndSort(t *testing.T) {
	app := start(t, discussionOnlyBackend{newFakeBackend()})
	app.Press("role:button 一加15 >> nth=1")
	app.WaitFor("text:最新", time.Second)
	if !shows(app, "role:tab 讨论") {
		t.Fatalf("a topic with only discussion has no tab bar:\n%s", app.Dump())
	}
	app.Press("text:最新")
	app.WaitFor("text:最新话题动态", time.Second)
}

type scrollingSearchBackend struct{ *fakeBackend }

func (backendStub scrollingSearchBackend) Search(ctx context.Context, query backend.SearchQuery) (backend.SearchPage, error) {
	if query.Keyword == "" {
		return backendStub.fakeBackend.Search(ctx, query)
	}
	page := backend.SearchPage{}
	for index := range 20 {
		feed := backendStub.feed
		feed.ID = fmt.Sprint(index + 1)
		feed.Content = fmt.Sprintf("结果%d-%d", query.Kind, index)
		page.Entries = append(page.Entries, backend.PageEntry{Kind: backend.EntryFeed, ID: feed.ID, Feed: &feed})
	}
	return page, nil
}

func TestPhoneSearchFoldsOnlyInput(t *testing.T) {
	for _, platform := range []core.OS{core.OSAndroid, core.OSIOS} {
		app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
			return scrollingSearchBackend{newFakeBackend()}, nil
		}), nsgotest.Offscreen(), nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{
			OS: platform, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 44}, ReduceMotion: true,
		}))
		settle(app)
		app.Press("role:button 搜索")
		const field = "id:search-field"
		app.Type(field, "相机")
		app.Submit(field)
		settle(app)
		tabY := func() core.Points { return app.Find("role:tab 综合").WindowFrame().Origin.Y }
		startY := tabY()
		post := app.WaitFor(fmt.Sprintf("text:结果%d-0", backend.SearchAll), time.Second)
		list := fmt.Sprintf("view:%d", detailList(t, post).ID)
		app.Scroll(list, 240)
		settle(app)
		if tabY() != startY-phoneRootBarHeight || tabY() != 44 {
			t.Fatalf("%v: tabs moved from %v to %v", platform, startY, tabY())
		}
		app.Scroll(list, -64)
		settle(app)
		if tabY() != startY || app.Find(field).Text != "相机" {
			t.Fatal("reverse scroll did not restore search")
		}
		app.Scroll(list, -240)
		settle(app)
		result := fmt.Sprintf("text:结果%d-0", backend.SearchAll)
		before := app.Find(result).WindowFrame().Origin.Y
		app.Press("role:tab 动态")
		app.FastForward(time.Second)
		settle(app)
		if after := app.QueryMounted(result)[0].WindowFrame().Origin.Y; before != after {
			t.Errorf("%v: switching to filtered results moved the previous list from %v to %v", platform, before, after)
		}
		filter := app.WaitFor("role:button 实时", time.Second).WindowFrame()
		if filter.Origin.X < 0 || filter.Origin.X+filter.Size.Width > 390 || filter.Origin.Y < tabY()+48 {
			t.Fatalf("filter overlaps tabs: %v", filter)
		}
		feed := app.WaitFor(fmt.Sprintf("text:结果%d-0", backend.SearchFeeds), time.Second)
		app.Scroll(fmt.Sprintf("view:%d", detailList(t, feed).ID), 240)
		settle(app)
		if got := app.Find("role:button 实时").WindowFrame().Origin.Y; got != filter.Origin.Y-phoneRootBarHeight {
			t.Fatalf("filter moved from %v to %v on scroll", filter.Origin.Y, got)
		}
		app.Focus(field)
		if !app.Find(field).Focused || tabY() != startY {
			t.Fatal("editing should keep search expanded")
		}
	}
}

func TestSearchShowsResults(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:button 搜索")
	settle(app)
	if !shows(app, "text:新机资讯") {
		t.Fatalf("the hot searches are not shown:\n%s", app.Dump())
	}
	app.Type("label:搜索", "iphone")
	app.Submit("label:搜索")
	settle(app)
	if !shows(app, "text:第一条") {
		t.Fatalf("the results are not shown:\n%s", app.Dump())
	}
	if !shows(app, "text:1.7万热度  2400讨论") || !shows(app, "text:8.6") {
		t.Fatalf("combined search preview metrics are missing:\n%s", app.Dump())
	}
	app.Press("role:button 更多相关数码")
	settle(app)
	if !shows(app, "text:搜索到的手机") {
		t.Fatalf("the product group did not switch to its tab:\n%s", app.Dump())
	}
	if !shows(app, "text:1.7万热度  2400讨论") || !shows(app, "text:8.6") {
		t.Fatalf("product search metrics are missing:\n%s", app.Dump())
	}
}

func TestSearchKeepsFocusWhenKeyboardAppears(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:button 搜索")
	const input = "id:search-field"
	app.Focus(input)
	app.SetEnvironment(core.Environment{KeyboardHeight: 300})
	if !app.Find(input).Focused {
		t.Fatal("search field lost focus when the keyboard appeared")
	}
}

func TestGlassSearchBackdropCoversInputTabsAndFilters(t *testing.T) {
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return newFakeBackend(), nil
	}), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 26}, SafeArea: core.Edges{Top: 62}}),
		nsgotest.Size(390, 844))
	settle(app)
	if search := app.Find("role:button 搜索").WindowFrame(); search.Origin.Y != 62 || search.Size.Height != 40 {
		t.Fatalf("home search outside safe area: %v", search)
	}
	homeTab := app.Find("role:tab 头条").WindowFrame()
	app.Press("role:button 搜索")
	app.Type("id:search-field", "markdown")
	app.Submit("id:search-field")
	const backdrop = "id:search-results-backdrop"
	withoutFilters := app.WaitFor(backdrop, time.Second).WindowFrame()
	app.Press("role:tab 动态")
	sort := app.WaitFor("role:button 实时", time.Second).WindowFrame()
	category := app.Find("role:tab 动态").WindowFrame()
	if homeTab.Origin.Y != category.Origin.Y {
		t.Fatalf("tab position changed during search navigation: home %v, results %v", homeTab, category)
	}
	back := app.Find("role:button 返回").WindowFrame()
	if category.Origin.Y-back.Origin.Y-back.Size.Height-glassTabInset != 10 || sort.Origin.Y-category.Origin.Y-category.Size.Height-glassTabInset != 10 {
		t.Fatalf("uneven search spacing: back %v, category %v, filter %v", back, category, sort)
	}
	bounds := app.Find(backdrop).WindowFrame()
	if bounds.Origin.Y != 0 || bounds.Size.Height <= withoutFilters.Size.Height || bounds.Size.Height < sort.Origin.Y+sort.Size.Height {
		t.Fatalf("search backdrop = %v, initial = %v, filter = %v", bounds, withoutFilters, sort)
	}
	if got := app.Find("id:search-field").Text; got != "markdown" {
		t.Fatalf("switching tabs changed the search input to %q", got)
	}
}

func TestEmptySearchSubmitsTheRecommendedKeyword(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:button 搜索")
	settle(app)
	field := app.Find("id:search-field")
	if field.Input.Placeholder != "户外兴趣小组" {
		t.Fatalf("search placeholder = %q", field.Input.Placeholder)
	}
	app.Submit("id:search-field")
	settle(app)
	if app.Find("id:search-field").Text != "户外兴趣小组" || !shows(app, "text:预览产品") {
		t.Fatalf("submitting an empty field did not search the recommended keyword:\n%s", app.Dump())
	}
}

type searchSuggestionsBackend struct{ *fakeBackend }

func (b searchSuggestionsBackend) SearchSuggestions(_ context.Context, keyword string) ([]string, error) {
	return []string{keyword + "教程"}, nil
}

func TestSearchShowsSuggestionsWhenRefocusingUnchangedKeyword(t *testing.T) {
	app := start(t, searchSuggestionsBackend{newFakeBackend()})
	const field = "id:search-field"
	const suggestion = "role:button 相机教程"
	app.Press("role:button 搜索")
	app.Type(field, "相机")
	app.Submit(field)
	settle(app)
	if !shows(app, "text:预览产品") || shows(app, suggestion) {
		t.Fatal("submitting should show results")
	}

	app.Focus(field)
	app.FastForward(searchTypingDelay)
	settle(app)
	if app.Find(field).Text != "相机" || !shows(app, suggestion) {
		t.Fatalf("refocusing the unchanged query did not show suggestions:\n%s", app.Dump())
	}

	app.Press(suggestion)
	settle(app)
	if app.Find(field).Text != "相机教程" || !shows(app, "text:预览产品") || shows(app, suggestion) {
		t.Fatalf("picking a suggestion did not submit it:\n%s", app.Dump())
	}
}

func TestSearchNumericSuggestionOpensFeed(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:button 搜索")
	app.Type("label:搜索", "70035819x")
	settle(app)
	if shows(app, "role:button 动态ID：70035819x") {
		t.Fatal("a mixed keyword offered a feed ID shortcut")
	}
	app.Press("role:button 清除")
	app.Type("label:搜索", "70035819")
	settle(app)
	app.Press("role:button 动态ID：70035819")
	settle(app)
	if !shows(app, "text:帖子 70035819") {
		t.Fatalf("the numeric shortcut did not open the post:\n%s", app.Dump())
	}
}

func TestSearchQuestionFiltersIncludeAnswers(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:button 搜索")
	app.Type("label:搜索", "相机")
	app.Submit("label:搜索")
	settle(app)
	app.Press("role:tab 问答 >> nth=1")
	settle(app)
	if !shows(app, "text:先看拍摄需求") {
		t.Fatalf("all Q&A did not show an answer:\n%s", app.Dump())
	}
	app.Press("role:button 只看提问")
	settle(app)
	if shows(app, "text:先看拍摄需求") {
		t.Fatal("question-only results still show an answer")
	}
	app.Press("role:button 只看回答")
	settle(app)
	if !shows(app, "text:先看拍摄需求") {
		t.Fatalf("answer-only results did not show an answer:\n%s", app.Dump())
	}
}

func TestArticleShareCardOpensReferencedPost(t *testing.T) {
	b := newFakeBackend()
	b.feed.Kind = backend.PostArticle
	b.feed.Blocks = []backend.Block{{Kind: backend.BlockLink, Link: &backend.Link{
		Title: "引用的图文", URL: "https://www.coolapk.com/feed/62425872?s=share",
	}}}
	app := start(t, b)
	openCard(app)
	settle(app)
	app.Press("role:button 链接")
	settle(app)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.details["62425872"] == 0 {
		t.Fatal("the referenced post detail was not requested")
	}
}

func TestTheDigitalTabListsCategories(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 数码")
	settle(app)
	if !shows(app, "text:手机分类") {
		t.Fatalf("the product categories are not shown:\n%s", app.Dump())
	}
}

func TestTheDeviceIdentityShows(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 设备信息")
	settle(app)
	if !shows(app, "text:ID-1") {
		t.Fatalf("the device ID is not shown:\n%s", app.Dump())
	}
	app.Press("role:button 复制 设备 ID")
	if app.Clipboard != "ID-1" {
		t.Errorf("clipboard = %q, want ID-1", app.Clipboard)
	}
}

type resetDeviceBackend struct {
	*fakeBackend
	started chan struct{}
	finish  chan struct{}
	id      atomic.Bool
}

func (b *resetDeviceBackend) ResetDeviceID(ctx context.Context) error {
	close(b.started)
	<-b.finish
	if err := ctx.Err(); err != nil {
		return err
	}
	b.id.Store(true)
	return nil
}

func (b *resetDeviceBackend) Device() backend.DeviceInfo {
	d := b.fakeBackend.Device()
	if b.id.Load() {
		d.ID = "ID-2"
	}
	return d
}

func TestDeviceResetSurvivesDismissedConfirmation(t *testing.T) {
	b := &resetDeviceBackend{fakeBackend: newFakeBackend(), started: make(chan struct{}), finish: make(chan struct{})}
	finish := sync.OnceFunc(func() { close(b.finish) })
	defer finish()
	app := start(t, b)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 设备信息")
	settle(app)
	app.Press("role:button 重新生成设备 ID")
	app.Press("role:button 再点一次，确认换成新的设备")
	select {
	case <-b.started:
	case <-time.After(time.Second):
		t.Fatal("device reset did not start")
	}
	if shows(app, "role:button 再点一次，确认换成新的设备") {
		t.Fatal("confirmation still showing")
	}
	finish()
	app.WaitFor("text:ID-2", time.Second)
}

func TestAGuestIsSentToLoginToLike(t *testing.T) {
	b := newFakeBackend()
	app := start(t, b)
	openCard(app)
	settle(app)
	app.Press("id:post-bar >> role:button 点赞")
	settle(app)
	if shows(app, "text:4") {
		t.Error("a guest liked the post")
	}
}

func TestLikingAPostCountsIt(t *testing.T) {
	b := newFakeBackend()
	b.uid = "1"
	app := start(t, b)
	openCard(app)
	settle(app)
	app.Press("id:post-bar >> role:button 点赞")
	settle(app)
	if !shows(app, "text:4") {
		t.Fatalf("the like count did not change:\n%s", app.Dump())
	}
}

func TestPicturesOpenInTheViewer(t *testing.T) {
	b := newFakeBackend()
	b.feed.Images = []backend.Image{{URL: "http://127.0.0.1:1/a.jpg", Width: 100, Height: 100}, {URL: "http://127.0.0.1:1/b.jpg", Width: 100, Height: 100}}
	app := start(t, b)
	app.Press("role:button 查看第 2 张图片 >> nth=1")
	settle(app)
	if !shows(app, "text:2 / 2") {
		t.Fatalf("the viewer is not shown:\n%s", app.Dump())
	}
	app.Back()
	app.FastForward(time.Second)
	settle(app)
	if shows(app, "text:2 / 2") {
		t.Error("back does not close the viewer")
	}
}

func TestCoverlessArticleShowsOneRowOfPictures(t *testing.T) {
	b := newFakeBackend()
	b.feed.Kind = backend.PostArticle
	b.feed.Images = []backend.Image{
		{Width: 600, Height: 900}, {Width: 900, Height: 600},
		{Width: 600, Height: 900}, {Width: 900, Height: 600},
	}
	app := start(t, b)
	first := app.Find("role:button 查看第 1 张图片 >> nth=1").Bounds()
	third := app.Find("role:button 查看第 3 张图片 >> nth=1").Bounds()
	if first.Size.Width == 0 || first.Size.Width != first.Size.Height || first.Origin.Y != third.Origin.Y ||
		shows(app, "role:button 查看第 4 张图片") {
		t.Fatalf("article pictures should fit in one row of three squares, got %v and %v", first, third)
	}
	app.Press("role:button 查看第 3 张图片 >> nth=1")
	settle(app)
	if !shows(app, "text:3 / 4") {
		t.Fatal("the viewer should open the third picture and include all four")
	}
}

func TestPressingAnAuthorOpensTheirPage(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:button 作者主页 >> nth=1")
	app.FastForward(time.Second)
	settle(app)
	if !shows(app, "text:用户 9") {
		t.Fatalf("the author's page is not shown:\n%s", app.Dump())
	}
}

func TestPressingACommenterOpensTheirPage(t *testing.T) {
	app := start(t, newFakeBackend())
	openCard(app)
	// The commenter's avatar is the last of the page's.
	app.Press(fmt.Sprintf("role:button 作者主页 >> nth=%d", len(app.Query("role:button 作者主页"))-1))
	app.FastForward(time.Second)
	settle(app)
	if !shows(app, "text:用户 8") {
		t.Fatalf("the commenter's page is not shown:\n%s", app.Dump())
	}
}

// A selector's chip lists its own posts under the cards above it.
func TestASelectorChipSwapsTheListBelowIt(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 热榜")
	settle(app)
	app.Press("role:button 手机榜")
	settle(app)
	if !shows(app, "text:手机的帖子") {
		t.Fatalf("the chosen list is not shown:\n%s", app.Dump())
	}
	if !shows(app, "role:button 今日热门") {
		t.Error("the selector went with the list it replaced")
	}
}

type newsTabsBackend struct {
	*fakeBackend
	banner bool
}

func (b newsTabsBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	switch q.URL {
	case "/page?url=fixture_news":
		var entries []backend.PageEntry
		if b.banner {
			entries = append(entries, backend.PageEntry{Kind: backend.EntryCard, ID: "banner",
				Card: &backend.Card{Kind: backend.CardTitle, Title: "今日推荐"}})
		}
		entries = append(entries, backend.PageEntry{Kind: backend.EntryCard, ID: "tabs", Card: &backend.Card{
			Kind: backend.CardTabs, Items: []backend.CardItem{{Title: "全部", URL: "/page?url=fixture_news_all"}},
		}})
		return backend.PageEntriesResult{Title: "每日热闻", Entries: entries}, nil
	case "/page?url=fixture_news_all":
		feed := b.feed
		feed.Content = "热闻列表正文"
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: feed.ID, Feed: &feed}}}, nil
	}
	return b.fakeBackend.PageEntries(ctx, q)
}

func TestNewsListScrollsBehindTheTitleAndTabs(t *testing.T) {
	for _, banner := range []bool{false, true} {
		t.Run(fmt.Sprintf("banner=%t", banner), func(t *testing.T) {
			b := newsTabsBackend{fakeBackend: newFakeBackend(), banner: banner}
			app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
				return b, nil
			}), nsgotest.Size(402, 874), nsgotest.Environment(core.Environment{
				OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 27},
				SafeArea: core.Edges{Top: 62, Bottom: 34},
			}))
			app.OpenLinks("coolmarket://page?url=fixture_news")
			post := app.WaitFor("text:热闻列表正文", time.Second)
			tab := app.Find("role:tab 全部").Bounds()
			if list := detailList(t, post).Bounds(); list.Origin.Y > 1 || post.Bounds().Origin.Y < tab.Origin.Y+tab.Size.Height {
				t.Fatalf("news list should extend behind its title and tabs: list %v, tabs %v, post %v", list, tab, post.Bounds())
			}
		})
	}
}

func TestWideWindowShowsThePostBesideTheList(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Resize(1200, 800)
	settle(app)
	openCard(app)
	app.FastForward(time.Second)
	settle(app)
	if !shows(app, "text:帖子 1") || !shows(app, "text:第一条") {
		t.Fatalf("the post is not beside the list:\n%s", app.Dump())
	}
}

func TestDoublePressingTheBarGoesBackToTheHeadlineTab(t *testing.T) {
	app := start(t, newFakeBackend())
	// The headline tab is the home's third page.
	page := func() int {
		v := app.Find("id:pages >> nth=0")
		return int(v.Offset.X/v.Frame.Size.Width + 0.5)
	}
	app.Press("role:tab 热榜")
	app.FastForward(time.Second)
	settle(app)
	if page() == headlineTab {
		t.Fatal("the hot tab's press left the headline tab in sight")
	}
	app.Press("role:tab 首页")
	app.Press("role:tab 首页")
	app.FastForward(time.Second)
	settle(app)
	if got := page(); got != headlineTab {
		t.Errorf("a double press on 首页 shows page %d, want the headline tab's %d", got, headlineTab)
	}
}

type headlineRefreshBackend struct {
	*fakeBackend
	headlineLoads atomic.Int32
}

func (b *headlineRefreshBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != backend.HeadlineURL || q.Page != 1 {
		return b.fakeBackend.PageEntries(ctx, q)
	}
	f := b.feed
	cursor := backend.ListCursor{FirstItem: f.ID, LastItem: f.ID}
	load := b.headlineLoads.Add(1)
	if load > 1 && q.Cursor != cursor {
		return backend.PageEntriesResult{}, errors.New("headlines refresh needs a cursor")
	}
	f.Content = fmt.Sprintf("头条第%d次加载", load)
	return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: f.ID, Feed: &f}}, Cursor: cursor}, nil
}

func TestPressingHomeOnHeadlineRefreshesIt(t *testing.T) {
	b := &headlineRefreshBackend{fakeBackend: newFakeBackend()}
	app := start(t, b)
	app.WaitFor("text:头条第1次加载", time.Second)
	app.Press("role:tab 首页")
	app.WaitFor("text:头条第2次加载", time.Second)
}

type topicListRefreshBackend struct {
	*fakeBackend
	loads atomic.Int32
}

func (b *topicListRefreshBackend) TopicList(ctx context.Context, cat backend.TopicCategory, page int, cursor backend.ListCursor) (backend.TopicPage, error) {
	if cat.URL != "u1" {
		return b.fakeBackend.TopicList(ctx, cat, page, cursor)
	}
	if page != 1 || cursor != (backend.ListCursor{}) {
		return backend.TopicPage{}, nil
	}
	topic := backend.TopicItem{ID: "1", Title: fmt.Sprintf("推荐话题第%d次加载", b.loads.Add(1))}
	return backend.TopicPage{
		Items:  []backend.TopicItem{topic},
		Cursor: backend.ListCursor{FirstItem: topic.ID, LastItem: topic.ID},
	}, nil
}

func TestPullToRefreshReloadsTopicCategory(t *testing.T) {
	app := start(t, &topicListRefreshBackend{fakeBackend: newFakeBackend()})
	app.Press("role:tab 话题")
	topic := app.WaitFor("text:推荐话题第1次加载", time.Second)
	app.PullToRefresh(fmt.Sprintf("view:%d", detailList(t, topic).ID))
	app.WaitFor("text:推荐话题第2次加载", time.Second)
}
