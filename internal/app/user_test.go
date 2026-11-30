package app

import (
	"context"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type followListBackend struct{ *fakeBackend }

func (followListBackend) UserConnections(_ context.Context, _ string, _ backend.UserConnectionKind, page int) (backend.UserConnectionPage, error) {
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
		f := backend.Feed{ID: "4", Kind: backend.PostComment, Content: "主页里的回复"}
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
