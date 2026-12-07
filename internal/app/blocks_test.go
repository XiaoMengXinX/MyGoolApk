package app

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"app/internal/backend"
)

// blockedPagesBackend serves headlines whose first pages are all by an
// author the account blocks.
type blockedPagesBackend struct {
	*fakeBackend
	mu      sync.Mutex
	queries []backend.PageQuery
}

func (b *blockedPagesBackend) BlockRules(context.Context) (backend.BlockConfig, error) {
	return backend.BlockConfig{Max: 20, Rules: []backend.BlockRule{{Kind: backend.RuleUser, ID: "66", Title: "刷屏的人"}}}, nil
}

func (b *blockedPagesBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != backend.HeadlineURL {
		return b.fakeBackend.PageEntries(ctx, q)
	}
	b.mu.Lock()
	b.queries = append(b.queries, q)
	b.mu.Unlock()
	author, text := backend.Author{ID: "66", Name: "刷屏的人"}, "刷屏"
	if q.Page >= 3 {
		author, text = backend.Author{ID: "7", Name: "别人"}, "第三页的帖子"
	}
	var entries []backend.PageEntry
	for i := range 3 {
		id := strconv.Itoa(q.Page*10 + i)
		f := backend.Feed{ID: id, Author: author, Content: text + id}
		entries = append(entries, backend.PageEntry{Kind: backend.EntryFeed, ID: id, Feed: &f})
	}
	last := entries[len(entries)-1].ID
	return backend.PageEntriesResult{Entries: entries, HasMore: q.Page < 4,
		Cursor: backend.ListCursor{FirstItem: "10", LastItem: last}}, nil
}

func TestHeadlinePagesPastBlockedPosts(t *testing.T) {
	fake := newFakeBackend()
	fake.uid = "1"
	b := &blockedPagesBackend{fakeBackend: fake}
	app := start(t, b)
	app.WaitFor("text:第三页的帖子30", 2*time.Second)
	if shows(app, "text:刷屏10") || shows(app, "text:刷屏20") {
		t.Fatalf("blocked posts are shown:\n%s", app.Dump())
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var pages []int
	for _, q := range b.queries {
		pages = append(pages, q.Page)
		// Each next page goes on from the last post loaded, shown or not.
		if q.Page > 1 && q.Cursor.LastItem != strconv.Itoa((q.Page-1)*10+2) {
			t.Errorf("page %d asked after %q", q.Page, q.Cursor.LastItem)
		}
	}
	if !containsPage(pages, 3) {
		t.Errorf("pages asked for: %v, want up to 3", pages)
	}
}

func containsPage(pages []int, n int) bool {
	for _, p := range pages {
		if p == n {
			return true
		}
	}
	return false
}

func TestBlockingFromACardHidesAndLiftingShowsAgain(t *testing.T) {
	app := start(t, newFakeBackend())
	// The post shows on more than one of the home tabs.
	before := len(app.Query("text:第一条"))
	if before == 0 {
		t.Fatal("the headline feed is not shown")
	}
	app.Press("role:button 更多操作 >> nth=0")
	settle(app)
	app.Press("text:屏蔽")
	settle(app)
	app.Press("role:checkbox 仅首页")
	app.Press("role:button 「用户」作者")
	settle(app)
	app.Press("role:button 屏蔽")
	settle(app)
	if n := len(app.Query("text:第一条")); n >= before {
		t.Fatalf("the blocked author's post is shown %d times, as before:\n%s", n, app.Dump())
	}
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 屏蔽规则")
	settle(app)
	app.Press("role:button 编辑规则 作者")
	settle(app)
	app.Press("role:button 解除屏蔽")
	settle(app)
	app.Press("role:button 返回")
	app.FastForward(time.Second)
	settle(app)
	app.Press("role:tab 首页")
	settle(app)
	if n := len(app.Query("text:第一条")); n != before {
		t.Fatalf("the post is shown %d times after lifting the rule, want %d:\n%s", n, before, app.Dump())
	}
}
