package app

import (
	"context"
	"testing"
	"time"

	"app/internal/backend"
)

type profileTabsBackend struct{ *fakeBackend }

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
	return b.fakeBackend.UserEntries(ctx, uid, kind, q)
}

func TestProfileShowsServerHomeAndReplies(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, profileTabsBackend{b})
	app.OpenLinks("coolmarket://u/9")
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
