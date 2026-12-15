package app

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"app/internal/backend"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type serviceMessagesBackend struct{ *fakeBackend }

type readingNoticesBackend struct {
	*fakeBackend
	title string
	badge int
}

func (b *readingNoticesBackend) Notifications(_ context.Context, kind backend.NoticeKind, page int, _ backend.ListCursor) (backend.NotificationPage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if kind != backend.NoticesAll || page != 1 {
		return backend.NotificationPage{}, nil
	}
	b.badge = 0
	return backend.NotificationPage{Items: []backend.Notification{{ID: "1", Title: b.title}}}, nil
}

func (b *readingNoticesBackend) UnreadCounts(context.Context) (backend.UnreadCounts, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return backend.UnreadCounts{Badge: b.badge}, nil
}

func TestNotificationCenterReloadsAndUpdatesBadge(t *testing.T) {
	b := &readingNoticesBackend{fakeBackend: newFakeBackend(), title: "首次通知", badge: 72}
	b.uid = "10"
	app := start(t, b)
	app.Press("role:tab 我的")
	app.WaitFor("text:/^72$/ >> nth=0", time.Second)
	app.Press("role:button 消息")
	app.WaitFor("text:首次通知", time.Second)
	app.Back()
	app.WaitForGone("text:首次通知", time.Second)
	app.WaitForGone("text:/^72$/", time.Second)

	b.mu.Lock()
	b.title, b.badge = "新到通知", 1
	b.mu.Unlock()
	app.Press("role:button 消息")
	app.WaitFor("text:新到通知", time.Second)
}

func (serviceMessagesBackend) NoticeSenders(context.Context) ([]backend.NoticeSender, error) {
	return []backend.NoticeSender{
		{Kind: "notify_xms_v18", Name: "酷安小秘书"},
		{Kind: "notify_system", Name: "系统消息"},
		{Kind: "notify_activity", Name: "活动消息"},
	}, nil
}

type deletableConversationsBackend struct {
	*fakeBackend
	items []backend.Conversation
}

func (b *deletableConversationsBackend) Conversations(context.Context, int, backend.ListCursor) (backend.ConversationPage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return backend.ConversationPage{Items: slices.Clone(b.items)}, nil
}

func (b *deletableConversationsBackend) DeleteConversations(_ context.Context, keys []string) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.items = slices.DeleteFunc(b.items, func(c backend.Conversation) bool { return slices.Contains(keys, c.Ukey) })
	return keys, nil
}

func TestBatchDeleteOnlyRemovesSelectedConversationsAfterConfirmation(t *testing.T) {
	b := &deletableConversationsBackend{fakeBackend: newFakeBackend(), items: []backend.Conversation{
		{Ukey: "a", Title: "测试会话甲"}, {Ukey: "b", Title: "测试会话乙"}, {Ukey: "c", Title: "测试会话丙"},
	}}
	b.uid = "10"
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil }), nsgotest.PendingAlerts())
	settle(app)
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 消息")
	settle(app)
	app.Press("role:button 私信")
	app.WaitFor("role:button 批量删除", time.Second)
	app.Press("role:button 批量删除")
	app.Press("role:checkbox 测试会话甲")
	app.Press("role:checkbox 测试会话乙")
	app.Press("role:button 删除")
	app.Answer(0)
	app.Find("role:checkbox 测试会话甲")
	app.Press("role:button 删除")
	app.Answer(1)
	app.WaitForGone("text:测试会话甲", time.Second)
	app.WaitForGone("text:测试会话乙", time.Second)
	app.Find("text:测试会话丙")
}

func TestPagerCanLoadMoreAfterRefreshingToSameCount(t *testing.T) {
	var firstPages atomic.Int32
	finishPage := make(chan struct{})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p := newPager(cx, func(ctx context.Context, page int) ([]string, bool, error) {
			if page == 1 {
				firstPages.Add(1)
				return []string{"最新私信"}, true, nil
			}
			if firstPages.Load() > 1 {
				select {
				case <-finishPage:
				case <-t.Context().Done():
					return nil, false, t.Context().Err()
				}
			}
			return nil, false, ctx.Err()
		}, func(s string) string { return s })
		return pagerList(cx, p, listSpec{}, func(_ *core.Scope, get func() string, _ core.ListRow) core.Node {
			return labelFunc(get, textBody, 400, "text-on-surface")
		})
	})
	app.WaitFor("text:没有更多了", time.Second)
	app.PullToRefresh("id:list")
	app.WaitFor("role:button 加载更多", time.Second)
	app.Press("role:button 加载更多")
	app.WaitForGone("role:button 加载更多", time.Second)
	close(finishPage)
	app.WaitFor("text:没有更多了", time.Second)
}

func (serviceMessagesBackend) ServiceNotices(context.Context, string, int, backend.ListCursor) (backend.NotificationPage, error) {
	return backend.NotificationPage{}, nil
}

func TestServiceNotificationActionsFollowSelectedGroup(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, serviceMessagesBackend{b})
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 消息")
	settle(app)
	app.Press("role:button 服务通知")
	app.WaitFor("role:button 系统消息", time.Second)
	if shows(app, "role:button 常见问题") {
		t.Fatal("the secretary group should not show system actions")
	}
	app.Press("role:button 系统消息")
	for _, entry := range []struct{ title, query string }{
		{"常见问题", "c=help&m=questionNew"},
		{"账号申诉", "c=complaint"},
		{"帮助与反馈", "c=help&m=list"},
	} {
		app.Press("role:button " + entry.title)
		web := app.WaitFor("id:site-web", time.Second)
		want := "https://m.coolapk.com/mp/do?" + entry.query
		if got := web.Web.Source.Src; got != want {
			t.Fatalf("%s opened %q, want %q", entry.title, got, want)
		}
		app.Back()
		app.WaitForGone("id:site-web", time.Second)
	}
	cookies := map[string]string{"uid": "10", "username": "test", "token": "test"}
	for _, cookie := range app.WebCookies {
		if want, ok := cookies[cookie.Name]; !ok || cookie.Value != want ||
			cookie.Domain != "m.coolapk.com" || !cookie.Secure || !cookie.HTTPOnly {
			t.Fatalf("unexpected website cookie: %s", cookie.Name)
		}
		delete(cookies, cookie.Name)
	}
	if len(cookies) != 0 {
		t.Fatal("the website did not receive the account session")
	}
	app.Press("role:button 活动消息")
	app.Find("role:button 最新活动")
	if shows(app, "role:button 常见问题") {
		t.Fatal("the previous group's actions are still visible")
	}
}

type filteredServiceBackend struct {
	serviceMessagesBackend
	secretaryRequests atomic.Int32
}

func (b *filteredServiceBackend) NoticeSenders(ctx context.Context) ([]backend.NoticeSender, error) {
	groups, err := b.serviceMessagesBackend.NoticeSenders(ctx)
	groups[0].Unread, groups[2].Unread = 7, 2
	return groups, err
}

func (b *filteredServiceBackend) UnreadCounts(context.Context) (backend.UnreadCounts, error) {
	return backend.UnreadCounts{Service: 9, Messages: 3, Badge: 12}, nil
}

func (b *filteredServiceBackend) ServiceNotices(_ context.Context, sender string, _ int, _ backend.ListCursor) (backend.NotificationPage, error) {
	if sender == "notify_xms_v18" {
		b.secretaryRequests.Add(1)
	}
	return backend.NotificationPage{Items: []backend.Notification{{ID: "1", Summary: "内容-" + sender}}}, nil
}

func TestServiceNoticeCategories(t *testing.T) {
	b := &filteredServiceBackend{serviceMessagesBackend: serviceMessagesBackend{newFakeBackend()}}
	b.uid = "10"
	var dir string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		dir = cx.DataDir()
		s := loadLocalState(dir)
		s.HiddenServiceNotices = map[string][]string{"10": {"notify_xms_v18"}, "11": {"notify_system"}}
		if err := writeLocalState(dir, s); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(360, 760), nsgotest.Environment(core.Environment{OS: core.OSAndroid}))
	settle(app)
	app.Press("role:tab 我的")
	app.WaitFor("text:/^5$/ >> nth=0", time.Second)
	app.Press("role:button 消息")
	app.WaitFor("role:button 服务通知 >> text:/^2$/", time.Second)
	app.Press("role:button 服务通知")
	app.WaitFor("text:内容-notify_system", time.Second)
	if shows(app, "role:button 酷安小秘书") || b.secretaryRequests.Load() != 0 {
		t.Fatal("opened a hidden category")
	}
	app.Press("role:button 通知类别")
	app.WaitFor("role:switch 系统消息", time.Second)
	if app.Find("role:switch 酷安小秘书").Props.Checked {
		t.Fatal("hidden category appears enabled")
	}
	app.Press("role:switch 酷安小秘书")
	app.Press("role:button 完成")
	app.WaitForGone("role:dialog", time.Second)
	app.Find("role:button 酷安小秘书")
	app.Find("text:内容-notify_system")
	if b.secretaryRequests.Load() != 0 {
		t.Fatal("re-enabling an earlier category opened its messages")
	}
	app.Press("role:button 通知类别")
	app.Press("role:switch 酷安小秘书")
	app.Press("role:switch 系统消息")
	app.Press("role:switch 活动消息")
	app.Press("role:button 完成")
	app.WaitFor("text:已隐藏所有通知类别", time.Second)
	app.WaitForGone("role:dialog", time.Second)
	if shows(app, "role:button 常见问题") || shows(app, "text:内容-notify_system") {
		t.Fatal("hidden category content or actions are still visible")
	}
	app.Press("role:button 管理通知类别")
	app.Press("role:switch 酷安小秘书")
	app.Press("role:button 完成")
	app.WaitFor("text:内容-notify_xms_v18", time.Second)
	if b.secretaryRequests.Load() != 1 {
		t.Fatal("expected one request when re-enabling a category")
	}
	got := loadLocalState(dir).HiddenServiceNotices
	if !slices.Equal(got["10"], []string{"notify_system", "notify_activity"}) || !slices.Equal(got["11"], []string{"notify_system"}) {
		t.Fatalf("saved categories = %v", got)
	}
}

func TestServiceNoticeBadgeKeepsOtherUnread(t *testing.T) {
	u := backend.UnreadCounts{Service: 3, Messages: 2, Likes: 4, Badge: 9}
	groups := []backend.NoticeSender{{Kind: "notify_xms_v18", Unread: 3}}
	hidden := []string{"notify_xms_v18"}
	if got := visibleUnread(u, groups, hidden); got.Service != 0 || got.Total() != 6 || got.Messages != 2 || got.Likes != 4 {
		t.Fatalf("unexpected badges: %+v", got)
	}
	u.Badge = 4
	if got := visibleUnread(u, groups, hidden); got.Service != 0 || got.Total() != u.Badge {
		t.Fatalf("inconsistent total affected other unread messages: %+v", got)
	}
	groups[0].Unread = 2
	if got := visibleUnread(u, groups, hidden); got != u {
		t.Fatalf("inconsistent counts changed the badges: %+v", got)
	}
}

type blockedMessagesBackend struct{ *fakeBackend }

func (b blockedMessagesBackend) BlockRules(context.Context) (backend.BlockConfig, error) {
	return backend.BlockConfig{Rules: []backend.BlockRule{{Kind: backend.RuleUser, ID: "7", Global: true}}}, nil
}

func (b blockedMessagesBackend) Notifications(_ context.Context, kind backend.NoticeKind, page int, _ backend.ListCursor) (backend.NotificationPage, error) {
	if kind != backend.NoticesAll {
		return backend.NotificationPage{}, nil
	}
	if page == 1 {
		return backend.NotificationPage{Items: []backend.Notification{{ID: "a", SenderUID: "7", Title: "已屏蔽通知"}}, HasMore: true}, nil
	}
	return backend.NotificationPage{Items: []backend.Notification{{ID: "b", SenderUID: "8", Title: "下一页通知"}}}, nil
}

func (b blockedMessagesBackend) Conversations(context.Context, int, backend.ListCursor) (backend.ConversationPage, error) {
	return backend.ConversationPage{Items: []backend.Conversation{
		{Ukey: "a", UID: "7", Title: "已屏蔽会话"}, {Ukey: "b", UID: "8", Title: "普通会话"},
	}}, nil
}

func TestGlobalBlockFiltersNotificationsAndConversations(t *testing.T) {
	b := blockedMessagesBackend{newFakeBackend()}
	b.uid = "10"
	app := start(t, b)
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 消息")
	app.WaitFor("text:下一页通知", time.Second)
	if shows(app, "text:已屏蔽通知") {
		t.Fatal("notification from a blocked user is visible")
	}
	app.Press("role:button 私信")
	app.WaitFor("text:普通会话", time.Second)
	if shows(app, "text:已屏蔽会话") {
		t.Fatal("conversation with a blocked user is visible")
	}
}
