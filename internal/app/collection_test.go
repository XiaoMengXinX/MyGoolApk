package app

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"app/internal/backend"
)

type collectionPageBackend struct{ *fakeBackend }

func (b collectionPageBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL == backend.MyCollectionsURL {
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{
			Kind: backend.EntryCategory, ID: "collection:8", Title: "好文收藏", URL: "collection:8",
		}}}, nil
	}
	if q.URL == "collection:8" || q.URL == backend.FollowedCollectionsURL {
		return backend.PageEntriesResult{}, nil
	}
	return b.fakeBackend.PageEntries(ctx, q)
}

func (b collectionPageBackend) CollectionDetail(context.Context, string) (backend.CollectionDetail, error) {
	return backend.CollectionDetail{
		CollectionDraft: backend.CollectionDraft{Title: "好文收藏", Description: "长文清单", Public: true},
		Author:          backend.Author{ID: "10", Name: "整理者"}, Followers: 2,
	}, nil
}

func TestCollectionShowsDetailsAndUpdatesFollow(t *testing.T) {
	b := newFakeBackend()
	b.uid = "9"
	app := start(t, collectionPageBackend{b})
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 我的收藏")
	settle(app)
	app.Press("text:好文收藏")
	settle(app)
	if !shows(app, "text:长文清单") || !shows(app, "text:整理者") {
		t.Fatal("collection details were missing")
	}
	app.Press(`role:button "关注"`)
	settle(app)
	if !shows(app, "role:button 取消关注") {
		t.Fatal("collection follow action did not update")
	}
}

type collectionRefreshBackend struct {
	collectionPageBackend
	loads atomic.Int32
}

func (b *collectionRefreshBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != "collection:8" {
		return b.collectionPageBackend.PageEntries(ctx, q)
	}
	if q.Page != 1 || q.Cursor != (backend.ListCursor{}) {
		return backend.PageEntriesResult{}, nil
	}
	post := b.fakeBackend.feed
	post.Content = fmt.Sprintf("收藏单第%d次加载", b.loads.Add(1))
	return backend.PageEntriesResult{
		Entries: []backend.PageEntry{{ID: post.ID, Kind: backend.EntryFeed, Feed: &post}},
		Cursor:  backend.ListCursor{FirstItem: post.ID, LastItem: post.ID},
	}, nil
}

func TestPullToRefreshReloadsCollectionEntries(t *testing.T) {
	b := &collectionRefreshBackend{collectionPageBackend: collectionPageBackend{newFakeBackend()}}
	b.uid = "9"
	app := start(t, b)
	app.Press("role:tab 我的")
	app.Press("role:button 我的收藏")
	app.Press("text:好文收藏")
	post := app.WaitFor("text:收藏单第1次加载", time.Second)
	app.PullToRefresh(fmt.Sprintf("view:%d", detailList(t, post).ID))
	app.WaitFor("text:收藏单第2次加载", time.Second)
}

type collectionCreationBackend struct {
	*fakeBackend
	created string
}

func (b *collectionCreationBackend) SaveCollection(_ context.Context, id string, draft backend.CollectionDraft) (backend.CollectionDetail, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if id == "" && !draft.Public {
		b.created = draft.Title
	}
	return backend.CollectionDetail{CollectionDraft: draft}, nil
}

func (b *collectionCreationBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	switch q.URL {
	case backend.MyCollectionsURL:
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.created != "" {
			return backend.PageEntriesResult{Entries: []backend.PageEntry{{
				Kind: backend.EntryCategory, ID: "collection:8", Title: b.created, URL: "collection:8",
			}}}, nil
		}
	case backend.FollowedCollectionsURL:
	default:
		return b.fakeBackend.PageEntries(ctx, q)
	}
	return backend.PageEntriesResult{}, nil
}

func TestCreatingACollectionRefreshesMyCollections(t *testing.T) {
	b := &collectionCreationBackend{fakeBackend: newFakeBackend()}
	b.uid = "9"
	app := start(t, b)
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 我的收藏")
	settle(app)
	app.Press("role:button 新建收藏单")
	settle(app)
	app.Type("label:标题", "新清单")
	app.Press("role:button 完成创建")
	settle(app)
	if !shows(app, "text:新清单") {
		t.Fatal("the new collection did not appear")
	}
}

type collectionDeletionBackend struct {
	collectionPageBackend
	finish <-chan struct{}
}

func (b collectionDeletionBackend) DeleteCollection(context.Context, string) error {
	<-b.finish
	return nil
}

func TestDeletingACollectionKeepsTheNextPageOpen(t *testing.T) {
	finish := make(chan struct{}, 1)
	defer close(finish)
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, collectionDeletionBackend{collectionPageBackend{b}, finish})
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 我的收藏")
	settle(app)
	app.Press("text:好文收藏")
	settle(app)
	app.Press("role:button 删除收藏单")
	app.Answer(1)
	app.Back()
	app.OpenLinks("coolmarket://u/9")
	settle(app)
	finish <- struct{}{}
	settle(app)
	app.FastForward(time.Second)
	settle(app)
	if !shows(app, "role:button 搜索此用户的动态") {
		t.Fatal("completing the deletion closed the next page")
	}
}
