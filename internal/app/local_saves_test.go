package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"app/internal/backend"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestLocalFavoriteMakesTheDefaultFolderOnlyWhenKept(t *testing.T) {
	app := start(t, newFakeBackend())
	save := func() {
		app.Press("role:button 更多操作 >> nth=0")
		settle(app)
		app.Press("text:收藏")
		settle(app)
	}
	save()
	app.Press("role:button 取消")
	app.FastForward(time.Second)
	settle(app)
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 本地收藏")
	settle(app)
	if !shows(app, "text:暂无本地收藏夹") {
		t.Fatalf("a cancelled save left a folder:\n%s", app.Dump())
	}
	app.Press("role:button 返回")
	app.FastForward(time.Second)
	app.Press("role:tab 首页")
	settle(app)
	save()
	app.Press("role:button 完成")
	app.FastForward(time.Second)
	settle(app)
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 本地收藏")
	settle(app)
	app.Press("role:button 条目")
	settle(app)
	if !shows(app, "text:作者的动态") {
		t.Fatalf("the saved post is not in the default folder:\n%s", app.Dump())
	}
}

func TestCommentCardSavesItsPostLocally(t *testing.T) {
	var saved localFavorite
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, toasts: newNotices(cx)}
		a.saves.folders = core.NewSignalFunc(cx, []localFolder{{ID: "f"}}, nil)
		a.dir = t.TempDir()
		a.fileFavorite(backend.Feed{ID: "7", ReplyID: "70", Kind: backend.PostComment, Author: backend.Author{Name: "评论者"}, Content: "评论",
			Forward: &backend.Forward{ID: "7", Author: backend.Author{Name: "楼主"}, Content: "原帖"}}, map[string]bool{"f": true})
		saved = a.saves.folders.GetUntracked()[0].Items[0]
		return core.Group{}
	})
	if saved.FeedID != "7" || saved.Author != "楼主" || saved.Excerpt != "原帖" || saved.PostType != "动态" {
		t.Fatalf("saved %+v, want the post", saved)
	}
}

func TestFavoriteSheetKeepsOnlyTheFolderChosenAfterCreation(t *testing.T) {
	app := start(t, newFakeBackend())
	openCard(app)
	app.Press("role:button 收藏")
	app.WaitFor("role:checkbox 默认收藏夹", time.Second)
	app.Press("role:button 新建收藏单")
	app.Type("role:textbox 标题", "旅行")
	app.Press("role:button 完成创建")
	app.FastForward(time.Second)
	app.WaitFor("role:checkbox 旅行", time.Second)
	app.Press("role:checkbox 旅行")
	app.Press("role:button 完成")
	app.WaitForGone("role:button 完成", time.Second)
	app.Press("role:button 收藏")
	app.WaitFor("role:checkbox 旅行", time.Second)
	if !app.Find("role:checkbox 旅行").Props.Checked || shows(app, "role:checkbox 默认收藏夹") {
		t.Fatalf("unexpected folders after saving:\n%s", app.Dump())
	}
}

func TestSignedInFavoriteReopensInAccountCollections(t *testing.T) {
	b := &collectionBackend{fakeBackend: newFakeBackend()}
	b.uid = "42"
	app := start(t, b)
	openCard(app)
	app.Press("role:button 收藏")
	app.WaitFor("role:checkbox 收藏夹示例", time.Second)
	app.Press("role:radio 本地")
	app.WaitFor("role:checkbox 默认收藏夹", time.Second)
	app.Press("role:button 完成")
	app.FastForward(time.Second)
	app.Press("role:button 收藏")
	app.WaitFor("role:checkbox 收藏夹示例", time.Second)
}

type favoriteAvailabilityBackend struct{ *fakeBackend }

func (b favoriteAvailabilityBackend) FeedDetail(ctx context.Context, query backend.FeedDetailQuery) (backend.Feed, error) {
	switch query.ID {
	case "1":
		return backend.Feed{}, backend.ErrFeedUnavailable
	case "2":
		return backend.Feed{}, errors.New("temporary network error")
	}
	return b.fakeBackend.FeedDetail(ctx, query)
}

func TestLocalFavoriteCleanupKeepsUnverifiedPosts(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		b := favoriteAvailabilityBackend{newFakeBackend()}
		s := loadLocalState(cx.DataDir())
		s.LocalFolders = []localFolder{{ID: "folder", Name: "测试收藏夹", Items: []localFavorite{
			{FeedID: "1", Excerpt: "已删除的条目"}, {FeedID: "2", Excerpt: "暂时无法检查的条目"}, {FeedID: "3", Excerpt: "可打开的条目"},
		}}}
		if err := writeLocalState(cx.DataDir(), s); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.PendingAlerts())
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 本地收藏")
	app.Press("role:button 条目")
	app.Press("role:button 收藏夹操作")
	app.Press("text:检查失效内容")
	app.WaitFor("text:已删除或不存在", time.Second)
	app.Press("role:button 收藏夹操作")
	app.Press("text:清除失效内容")
	app.Answer(1)
	app.WaitForGone("text:已删除的条目", time.Second)
	app.Find("text:暂时无法检查的条目")
	app.Find("text:可打开的条目")
}
