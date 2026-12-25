package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"app/internal/backend"
)

type accountRepliesBackend struct {
	*fakeBackend
	opened, liked *string
}

func (b accountRepliesBackend) FeedDetail(ctx context.Context, q backend.FeedDetailQuery) (backend.Feed, error) {
	*b.opened = q.ID + "?rid=" + q.ReplyID
	return b.fakeBackend.FeedDetail(ctx, q)
}

func (b accountRepliesBackend) SetReplyLike(_ context.Context, id string, liked bool) (int, error) {
	*b.liked = id
	if liked {
		return 13, nil
	}
	return 12, nil
}

func (b accountRepliesBackend) Replies(context.Context, backend.ReplyQuery) (backend.ReplyPage, error) {
	return backend.ReplyPage{Replies: []backend.Reply{{ID: "101", Author: backend.Author{ID: "8", Name: "评论者"}, Content: "这是收到的回复", Liked: true, Likes: 13}}}, nil
}

func (b accountRepliesBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL == backend.RepliesToMeURL {
		f := backend.Feed{ID: "201", ReplyID: "101", Kind: backend.PostComment, Content: "这是收到的回复", Stats: backend.Stats{Likes: 12, Comments: 5}}
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryFeed, ID: "reply:101", Feed: &f}}}, nil
	}
	return b.fakeBackend.PageEntries(ctx, q)
}

func TestMyRepliesOpensReceivedRepliesTab(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	var opened, liked string
	app := start(t, accountRepliesBackend{b, &opened, &liked})
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 我的回复")
	settle(app)
	app.Press("role:tab 我收到的回复")
	settle(app)
	if !shows(app, "text:这是收到的回复") {
		t.Fatalf("received replies are missing:\n%s", app.Dump())
	}
	// The home page under this one holds cards too.
	press := func(button string) {
		app.Press(fmt.Sprintf("%s >> nth=%d", button, len(app.Query(button))-1))
		settle(app)
	}
	press("role:button 点赞")
	if liked != "101" || !shows(app, "text:13") || !shows(app, "text:5") {
		t.Fatalf("liked %q, want comment 101 with its new count:\n%s", liked, app.Dump())
	}
	press("role:button 查看帖子")
	if opened != "201?rid=101" {
		t.Fatalf("opened %q, want post 201 at comment 101", opened)
	}
	press("role:button 取消赞")
	app.Back()
	app.FastForward(time.Second)
	settle(app)
	if shows(app, "text:13") || !shows(app, "text:12") {
		t.Fatalf("the card kept the like taken back in its post:\n%s", app.Dump())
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
