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

func TestHistoryKeepsCloudTypeForLegacyLocalRecord(t *testing.T) {
	viewedAt := time.Now()
	item := backend.BrowseHistoryItem{Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: "1"},
		Title: "某人的图文", Subtitle: "图文标题", ViewedAt: viewedAt.Add(-time.Hour)}
	got := mergeHistory([]historyEntry{{FeedID: "1", Title: "图文标题", Author: "某人", ViewedAt: viewedAt}}, []backend.BrowseHistoryItem{item})
	if len(got) != 1 || got[0].Title != item.Title || !got[0].ViewedAt.Equal(viewedAt) {
		t.Fatalf("merged history = %+v, want the cloud title and the latest visit", got)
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
		a.local.HistoryEnabled = true
		a.history = core.NewSignalFunc[[]historyEntry](cx, nil, nil)
		a.account.uid = core.NewSignal(cx, "9")
		a.recordHistory(backend.Feed{ID: "2", Kind: backend.PostVideo, Author: backend.Author{Name: "某人"},
			Title: "某人的视频", Content: "视频正文摘要"})
		a.recordHistory(backend.Feed{ID: "3", HistoryLabel: "好物", Author: backend.Author{Name: "某人"}, Content: "好物正文摘要"})
		a.recordHistory(backend.Feed{ID: "1", Title: "同帖本机记录", Kind: backend.PostVote, Author: backend.Author{Name: "某人"}})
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
		{Target: backend.LinkTarget{Kind: backend.LinkTopic, Param: "话题"}, Title: "云端话题", KindLabel: "话题", ViewedAt: now.Add(time.Minute)},
		{Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: "1"}, Title: "某人的投票", Subtitle: "同帖旧记录", ViewedAt: now.Add(-time.Hour)},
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
	app.Find("text:/^某人的投票$/")
	app.Find("text:/^某人的视频$/")
	app.Find("text:/^某人的好物$/")
	app.Find("text:视频正文摘要")
	app.Find("text:好物正文摘要")
	if !shows(app, "text:/^话题$/") || shows(app, "text:/^投票$/") {
		t.Fatal("type badges should identify entities whose title does not already name the type")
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
