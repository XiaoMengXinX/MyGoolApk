package app

import (
	"context"
	"errors"
	"testing"

	"app/internal/backend"
)

type accountRepliesBackend struct{ *fakeBackend }

func (b accountRepliesBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL == backend.RepliesToMeURL {
		f := backend.Feed{ID: "201", Kind: backend.PostComment, Content: "这是收到的回复"}
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: "reply:101", Feed: &f}}}, nil
	}
	return b.fakeBackend.PageEntries(ctx, q)
}

func TestMyRepliesOpensReceivedRepliesTab(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, accountRepliesBackend{b})
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 我的回复")
	settle(app)
	app.Press("role:tab 我收到的回复")
	settle(app)
	if !shows(app, "text:这是收到的回复") {
		t.Fatalf("received replies are missing:\n%s", app.Dump())
	}
}

type flakyProfileBackend struct {
	*fakeBackend
	failed *bool
}

func (b flakyProfileBackend) User(ctx context.Context, uid string) (backend.UserProfile, error) {
	if !*b.failed {
		*b.failed = true
		return backend.UserProfile{}, errors.New("资料加载失败")
	}
	if err := ctx.Err(); err != nil {
		return backend.UserProfile{}, err
	}
	return b.fakeBackend.User(ctx, uid)
}

func TestAccountRetryLoadsTheProfileAfterAFailure(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, flakyProfileBackend{b, new(bool)})
	app.Press("role:tab 我的")
	settle(app)
	if !shows(app, "text:资料加载失败") {
		t.Fatalf("the failure is missing:\n%s", app.Dump())
	}
	app.Press("role:button 重试")
	settle(app)
	if !shows(app, "text:用户 10") {
		t.Fatalf("the profile did not load on retry:\n%s", app.Dump())
	}
}
