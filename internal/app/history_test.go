package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type historyTestBackend struct {
	*fakeBackend
	results <-chan historyTestResult
	done    <-chan struct{}
}

type historyTestResult struct {
	page backend.BrowseHistoryPage
	err  error
}

func (b *historyTestBackend) BrowseHistory(context.Context, int) (backend.BrowseHistoryPage, error) {
	select {
	case result := <-b.results:
		return result.page, result.err
	case <-b.done:
		return backend.BrowseHistoryPage{}, context.Canceled
	}
}

func TestHistoryWaitsForCloudBeforeShowingMergedRows(t *testing.T) {
	results := make(chan historyTestResult, 1)
	now := time.Now()
	b := &historyTestBackend{fakeBackend: newFakeBackend(), results: results, done: t.Context().Done()}
	dir := t.TempDir()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, backend: b, dir: dir}
		a.local.History = []historyEntry{{FeedID: "1", Title: "同帖本机记录", ViewedAt: now.Add(-time.Minute)}}
		a.history = core.NewSignalFunc(cx, a.local.History, nil)
		a.account.uid = core.NewSignal(cx, "9")
		return a.historyPage(cx)
	}, nsgotest.PendingAlerts())
	if shows(app, "text:同帖本机记录") {
		t.Fatal("local rows appeared before the first cloud response")
	}
	results <- historyTestResult{err: errors.New("云端暂不可用")}
	app.WaitFor("text:云端暂不可用", time.Second)
	app.WaitFor("text:同帖本机记录", time.Second)
	app.Press("role:button 关闭")
	app.WaitFor("text:同帖本机记录", time.Second)
	app.WaitFor("text:没有更多了", time.Second)
	app.PullToRefresh("id:list")
	results <- historyTestResult{page: backend.BrowseHistoryPage{Items: []backend.BrowseHistoryItem{
		{Target: backend.LinkTarget{Kind: backend.LinkTopic, Param: "话题"}, Title: "云端话题", ViewedAt: now},
		{Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: "1"}, Title: "同帖旧记录", ViewedAt: now.Add(-time.Hour)},
	}}}
	topic := app.WaitFor("text:云端话题", time.Second)
	post := app.WaitFor("text:同帖本机记录", time.Second)
	top := func(v *nsgotest.View) core.Points {
		var y core.Points
		for ; v != nil; v = v.Parent {
			y += v.Frame.Origin.Y
		}
		return y
	}
	if top(topic) >= top(post) || shows(app, "text:同帖旧记录") {
		t.Fatal("merged items must be unique and newest first")
	}
	app.Press("role:button 清空本机")
	app.Answer(0)
	app.WaitFor("text:同帖本机记录", time.Second)
	app.Press("role:button 清空本机")
	app.Answer(1)
	app.WaitForGone("text:同帖本机记录", time.Second)
	app.WaitFor("text:同帖旧记录", time.Second)
	app.WaitFor("text:云端话题", time.Second)
}
