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
	local := []historyEntry{{FeedID: "1", Title: "图文标题", Author: "某人", ViewedAt: viewedAt}}
	got := mergeHistory(local, []backend.BrowseHistoryItem{item})
	if len(got) != 1 || got[0].Title != item.Title || !got[0].ViewedAt.Equal(viewedAt) {
		t.Fatalf("merged history = %+v, want the cloud title and the latest visit", got)
	}
}

func TestHistoryKeepsCloudRecordIDWhenLocalCopyIsNewer(t *testing.T) {
	viewedAt := time.Now()
	local := []historyEntry{{FeedID: "1", Title: "新摘要", PostType: "动态", ViewedAt: viewedAt}}
	cloud := []backend.BrowseHistoryItem{{CloudID: "feed:1", Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: "1"},
		Subtitle: "旧摘要", ViewedAt: viewedAt.Add(-time.Minute)}}
	rows := mergeHistory(local, cloud)
	if len(rows) != 1 || rows[0].Subtitle != "新摘要" || rows[0].CloudID != "feed:1" {
		t.Fatalf("merged history = %+v", rows)
	}
}

func TestLocalDataHistoryShowsOnlyLocalRecords(t *testing.T) {
	results := make(chan historyTestResult, 1)
	results <- historyTestResult{page: backend.BrowseHistoryPage{Items: []backend.BrowseHistoryItem{
		{Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: "2"}, Title: "仅云端浏览记录"},
	}}}
	b := &historyTestBackend{fakeBackend: newFakeBackend(), results: results, done: t.Context().Done()}
	b.uid = "9"
	root := Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		state := loadLocalState(cx.DataDir())
		state.History = []historyEntry{{FeedID: "1", Title: "仅本地浏览记录", ViewedAt: time.Now()}}
		if err := writeLocalState(cx.DataDir(), state); err != nil {
			t.Fatal(err)
		}
		return root(cx)
	})
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 本地数据")
	app.Press("role:button 查看本地浏览历史")
	app.WaitFor("text:仅本地浏览记录", time.Second)
	if shows(app, "text:仅云端浏览记录") || len(results) != 1 {
		t.Fatal("opening local history queried the account's browsing history")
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
		a.wideLayout = core.NewSignal(cx, false)
		a.nav = a.newPageStack(cx)

		a.size = a.newSize(cx)
		a.local.HistoryEnabled = true
		a.history = core.NewSignalFunc[[]historyEntry](cx, nil, nil)
		a.account.uid = core.NewSignal(cx, "9")
		a.recordHistory(backend.Feed{ID: "2", Kind: backend.PostVideo, Author: backend.Author{Name: "某人"},
			Title: "某人的视频", Content: "视频正文摘要"})
		a.recordHistory(backend.Feed{ID: "3", HistoryLabel: "好物", Author: backend.Author{Name: "某人"}, Content: "好物正文摘要"})
		a.recordHistory(backend.Feed{ID: "1", Title: "同帖本机记录", Kind: backend.PostVote, Author: backend.Author{Name: "某人"}})
		return a.historyPage(cx, false)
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
		{CloudID: "feed:1", Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: "1"}, Title: "某人的投票", Subtitle: "同帖旧记录", ViewedAt: now.Add(-time.Hour)},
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
	app.Press("role:button 清空本地")
	app.Answer(0)
	app.WaitFor("text:同帖本机记录", time.Second)
	app.Press("role:button 清空本地")
	app.Answer(1)
	app.WaitForGone("text:同帖本机记录", time.Second)
	app.WaitFor("text:同帖旧记录", time.Second)
	app.WaitFor("text:云端话题", time.Second)
}
