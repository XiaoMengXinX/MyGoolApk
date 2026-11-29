package app

import (
	"context"
	"testing"
	"time"

	"app/internal/backend"
)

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
	p.Home = []backend.PageEntry{{ID: "home-card", Kind: backend.EntryCard,
		Card: &backend.Card{Kind: backend.CardTitle, Title: "热门动态"}}}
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
