package app

import (
	"context"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestPagerRefreshDiscardsLatePageCursor(t *testing.T) {
	var firstPages atomic.Int32
	oldPageStarted := make(chan struct{})
	finishOldPage := make(chan struct{})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p := newCursorPager(cx, func(ctx context.Context, page int, cursor backend.ListCursor) (pageBatch[string], error) {
			if page == 1 {
				if cursor != (backend.ListCursor{}) {
					t.Errorf("first page received cursor %+v", cursor)
				}
				id := "original"
				if firstPages.Add(1) == 2 {
					id = "refreshed"
				}
				return pageBatch[string]{items: []string{id}, hasMore: true, cursor: backend.ListCursor{LastItem: id}}, nil
			}
			if cursor.LastItem == "original" {
				close(oldPageStarted)
				select {
				case <-finishOldPage:
				case <-ctx.Done():
					return pageBatch[string]{}, ctx.Err()
				}
				return pageBatch[string]{items: []string{"old-page"}, cursor: backend.ListCursor{LastItem: "wrong"}}, nil
			}
			if cursor.LastItem != "refreshed" || page != 2 {
				t.Errorf("next page received page=%d, cursor=%+v", page, cursor)
			}
			return pageBatch[string]{items: []string{"next-page"}}, nil
		}, func(s string) string { return s })
		p.ensure()
		return column(core.Style{}, "", textButton("更多", p.loadMore), textButton("刷新", p.restart),
			core.Text{ContentFunc: func() string {
				items := p.items.Get()
				if len(items) == 0 {
					return ""
				}
				return items[len(items)-1]
			}})
	})
	app.WaitFor("text:original", time.Second)
	app.Press("role:button 更多")
	select {
	case <-oldPageStarted:
	case <-time.After(time.Second):
		t.Fatal("original list did not start the next page")
	}
	app.Press("role:button 刷新")
	app.WaitFor("text:refreshed", time.Second)
	close(finishOldPage)
	settle(app)
	app.Press("role:button 更多")
	app.WaitFor("text:next-page", time.Second)
}

func TestPagerRetryEmptyAndRefresh(t *testing.T) {
	var requests atomic.Int32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p := newPager(cx, func(context.Context, int) ([]string, bool, error) {
			switch requests.Add(1) {
			case 1:
				return nil, false, fmt.Errorf("请求失败")
			case 2:
				return nil, false, nil
			default:
				return []string{"第一条"}, false, nil
			}
		}, func(string) string { return "first" })
		return pagerList(cx, p, listSpec{empty: "暂无内容", skeleton: skeletonCard},
			func(_ *core.Scope, get func() string, _ core.ListRow) core.Node {
				return core.Text{ContentFunc: get}
			})
	})
	app.WaitFor("text:加载失败", time.Second)
	app.Press("role:button 重试")
	app.WaitFor("text:暂无内容", time.Second)
	app.Press("role:button 刷新")
	app.WaitFor("text:第一条", time.Second)
	app.WaitFor("text:没有更多了", time.Second)
}

func TestPagerContinuesWhenPagesExtendOneRow(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p := newPager(cx, func(_ context.Context, page int) ([]int, bool, error) {
			return []int{page}, page < 3, nil
		}, func(n int) string { return strconv.Itoa(n) })
		return pagerRows(cx, p, func(items []int) [][]int {
			if len(items) == 0 {
				return nil
			}
			return [][]int{items}
		}, func([]int) string { return "band" }, listSpec{}, func(_ *core.Scope, get func() []int, _ core.ListRow) core.Node {
			return core.Text{ContentFunc: func() string { return fmt.Sprint(get()) }}
		})
	})
	app.WaitFor("text:[1 2 3]", time.Second)
}
