package app

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type followListBackend struct{ *fakeBackend }

func TestProfileTagsFollowPublicFields(t *testing.T) {
	profile := func(p backend.UserProfile) *nsgotest.App {
		return nsgotest.Start(t, func(cx *core.Scope) core.Node {
			cx.SetTheme(newTheme())
			return core.View{Children: []core.Node{profileTags(p)}}
		})
	}
	app := profile(backend.UserProfile{Gender: -1, BirthYear: 2003, Region: "河北 唐山", Astro: "处女座", LastActive: time.Now().Add(-6*time.Hour - time.Minute)})
	var last core.Points = -1
	for _, tag := range []string{"00后", "河北 唐山", "处女座", "6小时前活跃"} {
		x := app.Find("text:" + tag).Bounds().Origin.X
		if x <= last {
			t.Fatalf("%s at %v after %v", tag, x, last)
		}
		last = x
	}
	profile(backend.UserProfile{Gender: 1, BirthYear: 2005}).Find("text:♂05后")
	if app := profile(backend.UserProfile{Gender: -1}); len(app.QueryMounted("role:text")) != 0 {
		t.Fatal("empty profile has visible tags")
	}
}

func (followListBackend) UserConnections(_ context.Context, _ string, _ backend.UserConnectionKind, page int, _ backend.ListCursor) (backend.UserConnectionPage, error) {
	if page > 1 {
		return backend.UserConnectionPage{}, nil
	}
	follow, fans := 18, 4
	return backend.UserConnectionPage{Users: []backend.UserConnection{
		{Author: backend.Author{ID: "12", Name: "摄影者"}, FollowCount: &follow, FansCount: &fans, Bio: "街头摄影"},
		{Author: backend.Author{ID: "13", Name: "旅行者"}},
	}, HasMore: true}, nil
}

func TestFollowingPageShowsPeopleAndProfileDetails(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, backend: followListBackend{newFakeBackend()}}
		a.wideLayout = core.NewSignal(cx, false)
		a.nav = a.newPageStack(cx)
		return a.peoplePage(cx, "10", "关注的人", backend.UserFollowing)
	}, nsgotest.Size(360, 760))
	app.WaitFor("text:没有更多了", time.Second)
	app.Find("role:button 摄影者")
	app.Find("role:button 旅行者")
	app.Find("text:18关注 4粉丝")
	app.Find("text:街头摄影")
}

type profileTabsBackend struct{ collectionPageBackend }

type usernameProfileBackend struct{ *fakeBackend }

func (b usernameProfileBackend) User(ctx context.Context, user string) (backend.UserProfile, error) {
	if user == "Ktwo2" {
		return b.fakeBackend.User(ctx, "31042873")
	}
	return b.fakeBackend.User(ctx, user)
}

func (b usernameProfileBackend) UserEntries(_ context.Context, uid string, _ backend.UserFeedKind, _ backend.PageQuery) (backend.PageEntriesResult, error) {
	return backend.PageEntriesResult{Entries: []backend.PageEntry{{ID: uid, Kind: backend.EntryCard,
		Card: &backend.Card{Kind: backend.CardTitle, Title: "UID " + uid}}}}, nil
}

func TestUsernameLinkUsesResolvedUIDForProfileTabs(t *testing.T) {
	app := start(t, usernameProfileBackend{newFakeBackend()})
	app.OpenLinks("https://www.coolapk.com/u/Ktwo2")
	settle(app)
	if !shows(app, "text:UID 31042873") {
		t.Fatal("opening a username link did not load the resolved user's timeline")
	}
}

type profileRefreshBackend struct {
	*fakeBackend
	loads atomic.Int32
}

func (b *profileRefreshBackend) UserEntries(_ context.Context, _ string, kind backend.UserFeedKind, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if kind != backend.UserFeedAll || q.Cursor != (backend.ListCursor{}) {
		return backend.PageEntriesResult{}, nil
	}
	post := b.feed
	post.Content = fmt.Sprintf("个人主页动态第%d次加载", b.loads.Add(1))
	return backend.PageEntriesResult{
		Entries: []backend.PageEntry{{ID: post.ID, Kind: backend.EntryFeed, Feed: &post}},
		Cursor:  backend.ListCursor{FirstItem: post.ID, LastItem: post.ID},
	}, nil
}

func TestProfilePullToRefreshReloadsTheTimeline(t *testing.T) {
	app := start(t, &profileRefreshBackend{fakeBackend: newFakeBackend()})
	app.OpenLinks("coolmarket://u/10")
	post := app.WaitFor("text:个人主页动态第1次加载", time.Second)
	list := fmt.Sprintf("view:%d", detailList(t, post).ID)
	app.PullToRefresh(list)
	app.WaitFor("text:个人主页动态第2次加载", time.Second)
}

func TestGlassProfileTimelineExtendsBehindTheStatusBar(t *testing.T) {
	b := &profileRefreshBackend{fakeBackend: newFakeBackend()}
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return b, nil
	}), nsgotest.Size(402, 874), nsgotest.Environment(core.Environment{
		OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 27},
		SafeArea: core.Edges{Top: 62, Bottom: 34},
	}))
	app.OpenLinks("coolmarket://u/10")
	post := app.WaitFor("text:个人主页动态第1次加载", time.Second)
	list := detailList(t, post).Bounds()
	tab := app.Find("role:tab 动态").Bounds()
	if list.Origin.Y > 1 || post.Bounds().Origin.Y < tab.Origin.Y+tab.Size.Height {
		t.Fatalf("timeline should start at the top of the screen with its first post below the tabs: list %v, tabs %v, post %v", list, tab, post.Bounds())
	}
}

func (b profileTabsBackend) User(ctx context.Context, uid string) (backend.UserProfile, error) {
	p, err := b.fakeBackend.User(ctx, uid)
	p.HomeFirst = true
	p.Home = []backend.PageEntry{
		{ID: "home-card", Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardTitle, Title: "热门动态"}},
		{ID: "home-footer", Kind: backend.EntryCard,
			Card: &backend.Card{Kind: backend.CardFooterLink, Title: "全部热门动态", URL: "#/feed/userHotFeedList?uid=" + uid}},
	}
	return p, err
}

func (b profileTabsBackend) UserEntries(ctx context.Context, uid string, kind backend.UserFeedKind, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if kind == backend.UserFeedReplies {
		f := backend.Feed{ID: "4", Kind: backend.PostComment, ReplyID: "2", Content: "主页里的回复",
			Forward: &backend.Forward{ID: "7", Author: backend.Author{ID: "12", Name: "原帖作者"}, Content: "被回复的原帖"}}
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{ID: "reply:2", Kind: backend.EntryFeed, Feed: &f}}}, nil
	}
	if kind == backend.UserFeedCollections {
		return b.PageEntries(ctx, backend.PageQuery{URL: backend.MyCollectionsURL})
	}
	return b.fakeBackend.UserEntries(ctx, uid, kind, q)
}

func TestProfileShowsServerHomeAndReplies(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, profileTabsBackend{collectionPageBackend{b}})
	app.OpenLinks("coolmarket://u/10")
	settle(app)
	if !shows(app, "text:热门动态") {
		t.Fatal("the server-selected profile home did not open")
	}
	listOf := func(v *nsgotest.View) *nsgotest.View {
		for ; v != nil; v = v.Parent {
			if v.Props.TestID == "list" {
				return v
			}
		}
		return nil
	}
	home := listOf(app.Find("role:button 全部热门动态"))
	for _, note := range app.QueryMounted("text:没有更多了") {
		if listOf(note) == home {
			t.Fatal("the profile preview showed a paging footer")
		}
	}
	app.Press("role:tab 回复")
	app.FastForward(time.Second)
	settle(app)
	if !shows(app, "text:主页里的回复") {
		t.Fatal("the replies tab did not show the account's replies")
	}
	if !shows(app, "text:@原帖作者") || !shows(app, "text:被回复的原帖") {
		t.Fatalf("the reply does not quote its post:\n%s", app.Dump())
	}
}

func TestProfileHomeCardShowsItsLike(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	post := backend.Feed{ID: "777", Content: "主页里的动态", Stats: backend.Stats{Likes: 8}}
	app := start(t, homePostBackend{profileTabsBackend{collectionPageBackend{b}}, post})
	app.OpenLinks("coolmarket://u/10")
	settle(app)
	if !shows(app, "text:主页里的动态") || !shows(app, "text:8") {
		t.Fatalf("the home tab misses its post:\n%s", app.Dump())
	}
	button := func(name string) (id string) {
		for v := app.Find("text:主页里的动态"); v != nil && id == ""; v = v.Parent {
			if found := findViewerNode(v, func(v *nsgotest.View) bool { return v.Props.Label == name }); found != nil {
				id = fmt.Sprintf("view:%d", found.ID)
			}
		}
		return id
	}
	app.Press(button("点赞"))
	settle(app)
	if button("取消点赞") == "" || !shows(app, "text:9") {
		t.Fatalf("the card does not show its like:\n%s", app.Dump())
	}
}

type homePostBackend struct {
	profileTabsBackend
	post backend.Feed
}

func (homePostBackend) SetFeedLike(context.Context, string, bool) (int, error) { return 9, nil }

func (b homePostBackend) User(ctx context.Context, uid string) (backend.UserProfile, error) {
	p, err := b.profileTabsBackend.User(ctx, uid)
	p.Home = []backend.PageEntry{{ID: b.post.ID, Kind: backend.EntryFeed, Feed: &b.post}}
	return p, err
}

type longProfileBackend struct{ profileTabsBackend }

func (b longProfileBackend) UserEntries(ctx context.Context, uid string, kind backend.UserFeedKind, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if kind == backend.UserFeedAll {
		q.URL = backend.HeadlineURL
		return (&columnPages{fakeBackend: b.fakeBackend}).PageEntries(ctx, q)
	}
	return b.profileTabsBackend.UserEntries(ctx, uid, kind, q)
}

func TestProfileHeaderStaysWhereItIsAcrossTabs(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, longProfileBackend{profileTabsBackend{collectionPageBackend{b}}})
	app.OpenLinks("coolmarket://u/10")
	settle(app)
	tabs := []string{"主页", "动态", "回复", "点评", "图文", "问答", "酷图", "二手", "收藏单"}
	list := func(i int) *nsgotest.View {
		for _, v := range app.QueryMounted("id:list") {
			page := v
			for page.Parent != nil && len(page.Parent.Children) != len(tabs) {
				page = page.Parent
			}
			if page.Parent != nil && page.Parent.Children[i] == page {
				return v
			}
		}
		t.Fatalf("no list for %s", tabs[i])
		return nil
	}
	press := func(i int) {
		app.Press("role:tab " + tabs[i])
		app.FastForward(time.Second)
		settle(app)
	}
	lift := func(i int) (y core.Points) {
		for v := app.Find("role:tab " + tabs[i]); v != nil; v = v.Parent {
			y += v.Animated.TranslateY
		}
		return y
	}
	press(1)
	for _, scrolled := range []core.Points{100, 1000, 100, 1000, 0} {
		app.ScrollTo(fmt.Sprintf("view:%d", list(1).ID), core.Point{Y: scrolled})
		settle(app)
		up := lift(1)
		if scrolled == 1000 {
			press(2)
			app.ScrollTo(fmt.Sprintf("view:%d", list(2).ID), core.Point{})
			settle(app)
			if got := list(1).Offset.Y; got != scrolled {
				t.Errorf("expanding the header over replies moved the feed to %v, want %v", got, scrolled)
			}
			press(1)
		}
		if got := list(2).Offset.Y; absPoints(got+up) > 1 {
			t.Errorf("before switching, adjacent list at %v, want %v", got, -up)
		}
		// Tabs beside the shown one, away from it, first shown and shown before.
		for _, i := range []int{2, 8, 1, 5, 1} {
			press(i)
			want := -up
			if i == 1 {
				want = scrolled
			}
			if got := lift(i); absPoints(got-up) > 1 || absPoints(list(i).Offset.Y-want) > 1 {
				t.Errorf("scrolled %v, %s: header moved by %v over a list at %v, want %v over a list at %v", scrolled, tabs[i], got, list(i).Offset.Y, up, want)
			}
		}
	}
}

func TestOtherProfileShowsCollectionsAndHidesReplies(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, profileTabsBackend{collectionPageBackend{b}})
	app.OpenLinks("coolmarket://u/9")
	settle(app)
	if len(app.QueryMounted("role:tab 回复")) != 0 {
		t.Fatal("another account's profile exposed its replies")
	}
	app.ScrollIntoView("role:tab 收藏单")
	app.Press("role:tab 收藏单")
	app.FastForward(time.Second)
	settle(app)
	app.Press("text:好文收藏")
	settle(app)
	if !shows(app, "text:长文清单") {
		t.Fatal("the profile collection did not open its detail")
	}
}

type profilePinBackend struct {
	*fakeBackend
	pinned bool
}

func (b *profilePinBackend) UserEntries(ctx context.Context, uid string, kind backend.UserFeedKind, q backend.PageQuery) (backend.PageEntriesResult, error) {
	page, err := b.fakeBackend.UserEntries(ctx, uid, kind, q)
	if kind == backend.UserFeedAll {
		b.mu.Lock()
		page.Entries[0].Pinned = b.pinned
		b.mu.Unlock()
	}
	return page, err
}

func (b *profilePinBackend) ProfilePinnedFeeds(ctx context.Context, _ string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pinned {
		return []string{b.feed.ID}, nil
	}
	return nil, nil
}

func (b *profilePinBackend) SetProfileFeedPinned(_ context.Context, _, _ string, pinned bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pinned = pinned
	return nil
}

func TestProfileUnpinRefreshesTheBadge(t *testing.T) {
	b := &profilePinBackend{fakeBackend: newFakeBackend(), pinned: true}
	b.uid = b.feed.Author.ID
	app := start(t, b)
	app.OpenLinks("https://www.coolapk.com/u/" + b.uid)
	badge := app.WaitFor("text:/^置顶$/", time.Second)
	list := detailList(t, badge)
	app.Press(fmt.Sprintf("view:%d >> role:button 查看帖子 >> nth=0", list.ID))
	app.FastForward(time.Second)
	app.Press("label:帖子操作")
	app.Press("role:menuitem 置顶")
	settle(app)
	app.Answer(1)
	settle(app)
	app.FastForward(time.Second)
	app.Back()
	app.FastForward(time.Second)
	settle(app)
	if len(app.QueryMounted("text:/^置顶$/")) != 0 {
		t.Fatal("the profile kept the pin badge after removing the pin")
	}
}
