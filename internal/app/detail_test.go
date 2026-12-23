package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type postMenuBackend struct {
	*fakeBackend
	ready   chan struct{}
	private chan bool
}

func (b postMenuBackend) FeedEdit(ctx context.Context, id string) (backend.FeedDraft, error) {
	<-b.ready
	if err := ctx.Err(); err != nil {
		return backend.FeedDraft{}, err
	}
	return b.fakeBackend.FeedEdit(ctx, id)
}

func (b postMenuBackend) SetFeedPrivate(ctx context.Context, _ string, private bool) error {
	<-b.ready
	if err := ctx.Err(); err != nil {
		return err
	}
	b.private <- private
	return nil
}

func TestEditingFromThePostMenuSurvivesMenuDismissal(t *testing.T) {
	b := postMenuBackend{fakeBackend: newFakeBackend(), ready: make(chan struct{})}
	b.uid, b.feed.Editable = b.feed.Author.ID, true
	app := start(t, b)
	openCard(app)
	app.Press("label:帖子操作")
	app.Press("role:menuitem 编辑帖子")
	app.FastForward(time.Second)
	close(b.ready)
	app.WaitFor("id:compose-publish", time.Second)
}

func TestPostVisibilitySheetSavesAndShowsTheCurrentChoice(t *testing.T) {
	b := postMenuBackend{fakeBackend: newFakeBackend(), ready: make(chan struct{}), private: make(chan bool, 1)}
	b.uid = b.feed.Author.ID
	app := start(t, b)
	openCard(app)
	open := func() {
		app.Press("label:帖子操作")
		app.Press("role:menuitem 谁可以看")
		app.FastForward(time.Second)
	}
	open()
	if !app.Find("role:radio 公开").Props.Checked {
		t.Fatal("the public option should initially be checked")
	}
	app.Press("role:radio 仅自己可见")
	app.FastForward(time.Second)
	close(b.ready)
	app.WaitFor("text:已更新可见范围", time.Second)
	if !<-b.private {
		t.Fatal("the write should set the post to private")
	}
	open()
	if !app.Find("role:radio 仅自己可见").Props.Checked {
		t.Fatal("the sheet did not reflect the saved visibility")
	}
}

type delayedDetailBackend struct {
	*fakeBackend
	detail backend.Feed
	ready  chan struct{}
}

func (b *delayedDetailBackend) FeedDetail(context.Context, backend.FeedDetailQuery) (backend.Feed, error) {
	<-b.ready
	return b.detail, nil
}

func TestSeededPostShowsPinnedCommentsWithoutMovingThePost(t *testing.T) {
	b := &delayedDetailBackend{fakeBackend: newFakeBackend(), ready: make(chan struct{}, 1)}
	t.Cleanup(func() { close(b.ready) })
	b.detail = b.feed
	b.detail.Pinned = []backend.Reply{{ID: "pinned", Content: "置顶评论内容", Pinned: true}}
	app := start(t, b)
	openCard(app)
	list := detailList(t, app.Find("id:comments-start"))
	selector := fmt.Sprintf("view:%d", list.ID)
	app.Find(selector + " >> text:第一条")
	if shows(app, selector+" >> text:热评内容") {
		t.Error("the regular comment was shown before the pinned comments arrived")
	}
	b.ready <- struct{}{}
	app.WaitFor(selector+" >> text:置顶评论内容", time.Second)
	app.WaitFor(selector+" >> text:热评内容", time.Second)
	if offset := app.Find(selector).Offset.Y; offset != 0 {
		t.Errorf("the post moved to offset %v, want 0", offset)
	}
}

func detailList(t *testing.T, post *nsgotest.View) *nsgotest.View {
	t.Helper()
	for view := post.Parent; view != nil; view = view.Parent {
		if view.Props.TestID == "list" {
			return view
		}
	}
	t.Fatal("the post is outside its list")
	return nil
}

func TestPostBodyCopiesSelectedTextAcrossArticleBlocks(t *testing.T) {
	b := newFakeBackend()
	b.feed.Kind = backend.PostArticle
	b.feed.Blocks = []backend.Block{
		{Kind: backend.BlockText, Text: "开篇文字", Markup: "<b>开篇文字</b>"},
		{Kind: backend.BlockText, Text: "最后一段"},
	}
	app := start(t, b)
	openCard(app)
	app.WaitFor("id:post-body >> text:最后一段", time.Second)
	app.SelectTextRange("id:post-body", "text:开篇文字", 2, "text:最后一段", 2)
	app.Key("mod+c")
	if want := "文字\n最后"; app.Clipboard != want {
		t.Fatalf("clipboard = %q, want %q", app.Clipboard, want)
	}
}

func TestArticleWaitsForItsDetailBeforeShowingThePost(t *testing.T) {
	for _, distinctCover := range []bool{true, false} {
		name := "separate cover"
		if !distinctCover {
			name = "cover is a body image"
		}
		t.Run(name, func(t *testing.T) {
			b := &delayedDetailBackend{fakeBackend: newFakeBackend(), ready: make(chan struct{}, 1)}
			t.Cleanup(func() { close(b.ready) })
			cover := backend.Image{URL: "cover.jpg", Width: 1600, Height: 900}
			image := backend.Image{URL: "body.jpg", Width: 1206, Height: 6869}
			if !distinctCover {
				cover.URL = image.URL
			}
			b.feed.Kind, b.feed.Title, b.feed.Cover = backend.PostArticle, "图文标题", &cover
			b.feed.Content = "列表正文" + strings.Repeat("摘要", 170)
			b.detail = b.feed
			b.detail.Content = "引言\n正文第二段"
			b.detail.Blocks = []backend.Block{
				{Kind: backend.BlockText, Text: "引言"},
				{Kind: backend.BlockImage, Image: image},
				{Kind: backend.BlockText, Text: "正文第二段"},
			}
			b.detail.Pinned = []backend.Reply{{ID: "pinned", Content: "置顶评论内容", Pinned: true}}
			if !distinctCover {
				b.detail.Cover = nil
			}

			app := start(t, b)
			openCard(app)
			const coverButton = "role:button 查看封面"
			if len(app.QueryMounted(coverButton)) != 0 {
				t.Error("the article mounted its provisional cover before the detail arrived")
			}

			b.ready <- struct{}{}
			intro := app.WaitFor("text:引言", time.Second)
			settle(app)
			list := detailList(t, intro)
			if list.Offset.Y != 0 {
				t.Errorf("the article opened at offset %v, want 0", list.Offset.Y)
			}
			if got := len(app.QueryMounted("role:button 查看图片")); got != 1 {
				t.Errorf("mounted %d body pictures, want 1", got)
			}
			wantCovers := 0
			if distinctCover {
				wantCovers = 1
			}
			if got := len(app.QueryMounted(coverButton)); got != wantCovers {
				t.Errorf("mounted %d covers, want %d", got, wantCovers)
			}
			if distinctCover {
				frame := app.Find(coverButton).Frame.Size
				if wantHeight := list.Frame.Size.Width * 9 / 20; frame.Width != list.Frame.Size.Width || frame.Height < wantHeight-1 || frame.Height > wantHeight+1 {
					t.Errorf("article cover frame = %v, want full width at 20:9", frame)
				}
			}
			selector := fmt.Sprintf("view:%d", list.ID)
			app.ScrollTo(selector, core.Point{Y: list.Content.Height})
			position := func(view *nsgotest.View) core.Points {
				var top core.Points
				for ; view != list; view = view.Parent {
					top += view.Frame.Origin.Y
				}
				return top
			}
			pinned := app.Find(selector + " >> text:置顶评论内容")
			regular := app.Find(selector + " >> text:热评内容")
			if position(pinned) >= position(regular) {
				t.Error("the pinned comment is not above the regular comment")
			}
		})
	}
}

type delayedSummaryBackend struct {
	*delayedDetailBackend
	summaryReady chan struct{}
}

func (b *delayedSummaryBackend) FeedSummary(context.Context, backend.SummaryRequest, func(string)) (backend.FeedSummary, error) {
	<-b.summaryReady
	return backend.FeedSummary{}, backend.ErrNoSummary
}

func TestArticleKeepsItsImagesWhenSummaryIsUnavailable(t *testing.T) {
	article := &delayedDetailBackend{fakeBackend: newFakeBackend(), ready: make(chan struct{})}
	close(article.ready)
	article.feed.Kind = backend.PostArticle
	article.detail = article.feed
	article.detail.Blocks = []backend.Block{
		{Kind: backend.BlockText, Text: "引言"},
		{Kind: backend.BlockImage, Image: backend.Image{Width: 1200, Height: 800}},
		{Kind: backend.BlockText, Text: strings.Repeat("正文", 400)},
	}
	b := &delayedSummaryBackend{delayedDetailBackend: article, summaryReady: make(chan struct{}, 1)}
	t.Cleanup(func() { close(b.summaryReady) })
	app := start(t, b)
	openCard(app)
	app.WaitFor("text:AI 总结", time.Second)
	const picture = "role:button 查看图片"
	before := app.FindMounted(picture).ID
	b.summaryReady <- struct{}{}
	app.WaitForGone("text:AI 总结", time.Second)
	if after := app.FindMounted(picture).ID; before != after {
		t.Errorf("article picture was replaced when the summary went away: %d -> %d", before, after)
	}
}

type streamingSummaryBackend struct {
	*delayedDetailBackend
	pieces chan string
	reqs   []backend.SummaryRequest
	model  string
}

func (b *streamingSummaryBackend) FeedSummary(ctx context.Context, req backend.SummaryRequest, delta func(string)) (backend.FeedSummary, error) {
	b.mu.Lock()
	b.reqs = append(b.reqs, req)
	model := b.model
	if model == "" {
		model = "test model"
	}
	b.mu.Unlock()
	var text string
	for {
		select {
		case piece, ok := <-b.pieces:
			if !ok {
				return backend.FeedSummary{Text: text, Model: model}, nil
			}
			text += piece
			delta(piece)
		case <-ctx.Done():
			return backend.FeedSummary{}, ctx.Err()
		}
	}
}

func TestSummaryStreamsInTheSameCard(t *testing.T) {
	detail := &delayedDetailBackend{fakeBackend: newFakeBackend(), ready: make(chan struct{})}
	close(detail.ready)
	detail.feed.Kind = backend.PostArticle
	detail.detail = detail.feed
	detail.detail.Blocks = []backend.Block{{Kind: backend.BlockText, Text: strings.Repeat("正文", 400)}}
	b := &streamingSummaryBackend{delayedDetailBackend: detail, pieces: make(chan string, 2)}
	app := start(t, b)
	openCard(app)
	heading := app.WaitFor("text:AI 总结", time.Second).ID
	body := app.Find("text:生成中…").ID
	b.pieces <- "摘要第一段"
	first := app.WaitFor("text:摘要第一段", time.Second)
	b.pieces <- "，以及第二段。"
	close(b.pieces)
	last := app.WaitFor("text:摘要第一段，以及第二段。", time.Second)
	app.WaitFor("text:test model", time.Second)
	if first.ID != body || last.ID != body || app.Find("text:AI 总结").ID != heading {
		t.Error("streaming replaced the summary card's views")
	}
}

type retrySummaryBackend struct {
	*delayedDetailBackend
	requests int
}

func (b *retrySummaryBackend) FeedSummary(_ context.Context, req backend.SummaryRequest, delta func(string)) (backend.FeedSummary, error) {
	if req.Mode != backend.SummaryCustom {
		return backend.FeedSummary{}, errors.New("unexpected summary provider")
	}
	b.requests++
	if b.requests == 1 {
		delta("未完成的摘要")
		return backend.FeedSummary{}, errors.New("HTTP 429 Too Many Requests：Rate limit exceeded for this model")
	}
	return backend.FeedSummary{Text: "重试后的摘要"}, nil
}

func TestCustomSummaryFailureStaysVisibleAndAllowsRetry(t *testing.T) {
	b := &retrySummaryBackend{delayedDetailBackend: newSummaryTestBackend("", true, false).delayedDetailBackend}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{dir: cx.DataDir(), local: loadLocalState(cx.DataDir())}
		a.local.CustomAIEnabled = true
		a.local.CustomAI.BaseURL = "https://example.test/v1"
		a.saveLocalState()
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(360, 760))
	settle(app)
	openCard(app)
	app.WaitFor("role:button 重试 AI 总结 >> text:/HTTP 429.*Rate limit exceeded/", time.Second)
	app.WaitForGone("text:未完成的摘要", time.Second)
	app.Press("role:button 重试 AI 总结")
	app.WaitFor("text:重试后的摘要", time.Second)
	app.WaitForGone("role:button 重试 AI 总结", time.Second)
}

func TestReplyEmojiPanelAnimatesTheSheet(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }), toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
		c := newComposer(a, cx)
		d := &detail{a: a, cx: cx, feed: core.NewSignalFunc(cx, backend.Feed{}, nil), composer: c}
		return column(fill, "bg-background", textButton("写评论", func() { c.isOpen.Set(true) }), c.sheet(d))
	}, nsgotest.Size(360, 760), nsgotest.ManualFrames())
	app.Press("role:button 写评论")
	app.Advance(400 * time.Millisecond)
	panel := app.Find("role:dialog")
	closed := panel.ShownFrame.Origin.Y
	app.Press("role:button 表情")
	if app.Find("role:textbox 内容").Focused {
		t.Fatal("opening the emoji picker left the comment focused")
	}
	open := panel.Frame.Origin.Y
	if open >= closed {
		t.Fatalf("opening did not grow the sheet: open=%v, closed=%v", open, closed)
	}
	app.Advance(50 * time.Millisecond)
	if y := panel.ShownFrame.Origin.Y; y <= open || y >= closed {
		t.Fatalf("opening skipped its intermediate position: open=%v, current=%v, closed=%v", open, y, closed)
	}
	app.Advance(200 * time.Millisecond)
	app.Press("role:button 表情")
	if !app.Find("role:textbox 内容").Focused {
		t.Fatal("closing the emoji picker did not return focus to the comment")
	}
	app.Advance(50 * time.Millisecond)
	if y := panel.ShownFrame.Origin.Y; y <= open || y >= closed {
		t.Fatalf("closing skipped its intermediate position: open=%v, current=%v, closed=%v", open, y, closed)
	}
	app.Advance(200 * time.Millisecond)
	if panel.ShownFrame.Origin.Y != closed {
		t.Fatalf("closing did not restore the sheet: got %v, want %v", panel.ShownFrame.Origin.Y, closed)
	}
}

func TestCommentEditorGrowsThenScrolls(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }), toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
		c := newComposer(a, cx)
		d := &detail{a: a, cx: cx, feed: core.NewSignalFunc(cx, backend.Feed{}, nil), composer: c}
		return column(fill, "bg-background", textButton("写评论", func() { c.isOpen.Set(true) }), c.sheet(d))
	}, nsgotest.Size(390, 844))
	app.Press("role:button 写评论")
	const field = "id:comment-editor"
	const input = "role:textbox 内容"
	initial := app.Find(field).Frame.Size.Height
	scroll := app.Find(field + " >> id:rich-editor-scroll")
	viewportHeight := scroll.Frame.Size.Height
	app.Type(input, strings.Repeat("一行评论\n", 5)+"最后一行")
	app.FastForward(time.Second)
	expanded := app.Find(field).Frame.Size.Height
	if expanded <= initial {
		t.Fatalf("comment editor height = %v, initial = %v", expanded, initial)
	}
	if scroll.Offset.Y != 0 {
		t.Fatalf("the editor scrolled to %v while its content still fit", scroll.Offset.Y)
	}
	if height := scroll.Frame.Size.Height; height != viewportHeight {
		t.Fatalf("scroll viewport resized during expansion: %v -> %v", viewportHeight, height)
	}
	app.Submit(input)
	app.FastForward(time.Second)
	if height := app.Find(field).Frame.Size.Height; height <= expanded {
		t.Fatalf("ending with an empty line left height %v, previously %v", height, expanded)
	}
	app.Type(input, strings.Repeat("\n新增一行评论", 16))
	app.FastForward(time.Second)
	limited := app.Find(field).Frame.Size.Height
	app.Type(input, strings.Repeat("\n更多评论", 8))
	app.FastForward(time.Second)
	if height := app.Find(field).Frame.Size.Height; height != limited || limited < expanded {
		t.Fatalf("editor heights initial=%v expanded=%v limited=%v final=%v", initial, expanded, limited, height)
	}
	for range 3 {
		previous := scroll.Offset.Y
		app.Submit(input)
		app.FastForward(time.Second)
		if offset := scroll.Offset.Y; offset <= previous {
			t.Fatalf("return at the bottom moved the scroll offset from %v to %v", previous, offset)
		}
	}
	caret := app.FindMounted("id:comment-editor >> id:rich-editor-caret").WindowFrame()
	viewport := app.Find(field).WindowFrame()
	if caret.Size.Height == 0 || caret.Origin.Y < viewport.Origin.Y || caret.Origin.Y+caret.Size.Height > viewport.Origin.Y+viewport.Size.Height {
		t.Fatalf("caret %v outside comment viewport %v", caret, viewport)
	}
	app.Key("mod+a")
	app.Key("backspace")
	app.FastForward(time.Second)
	if height := app.Find(field).Frame.Size.Height; height != initial {
		t.Fatalf("clearing the editor left height %v, want %v", height, initial)
	}
}

func TestAndroidBackClosesCommentEmojiBeforeTheSheet(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}))
	app.OpenLinks("coolmarket://feed/1")
	app.WaitFor("role:button 写评论", time.Second)
	app.Press("role:button 写评论")
	app.Press("role:button 表情")
	panel := app.Find("id:composer-emoji-panel")
	if panel.Frame.Size.Height <= 0 {
		t.Fatal("emoji panel did not open")
	}
	app.Back()
	app.Find("role:textbox 内容")
	if panel.Frame.Size.Height != 0 {
		t.Fatal("back left the emoji panel open")
	}
	app.Back()
	app.Find("role:button 写评论")
	if app.Exists("role:textbox 内容") {
		t.Fatal("back did not close the comment sheet")
	}
}

type collectionBackend struct {
	*fakeBackend
	writes chan [2][]string
}

func (b *collectionBackend) Collections(context.Context, string, int, backend.ListCursor) (backend.CollectionPage, error) {
	return backend.CollectionPage{Items: []backend.Collection{
		{ID: "folder1", Name: "收藏夹示例", Count: 3, Contains: true},
		{ID: "folder2", Name: "旅行", Count: 1, Contains: true},
		{ID: "folder3", Name: "摄影"},
	}}, nil
}

func (b *collectionBackend) SetCollections(_ context.Context, _ string, addIDs, removeIDs []string) (backend.FavoriteStatus, error) {
	b.writes <- [2][]string{addIDs, removeIDs}
	return backend.FavoriteStatus{Favorited: true, Count: 21}, nil
}

func (b *collectionBackend) FeedDetail(ctx context.Context, query backend.FeedDetailQuery) (backend.Feed, error) {
	f, err := b.fakeBackend.FeedDetail(ctx, query)
	f.Favorited = true
	f.Stats.Favorites = 23
	return f, err
}

func TestPostSavesFolderChangesTogetherAndUsesServerFavoriteCount(t *testing.T) {
	b := &collectionBackend{fakeBackend: newFakeBackend(), writes: make(chan [2][]string, 2)}
	b.uid = "42"
	app := start(t, b)
	openCard(app)
	app.WaitFor("role:button 收藏 >> text:23", time.Second)
	app.Press("role:button 收藏")
	app.WaitFor("role:checkbox 收藏夹示例", time.Second)
	folders := app.Find("id:favorite-folders")
	if folders.Scroll.Refreshable {
		t.Fatal("the favorite picker enabled pull-to-refresh")
	}
	if height := folders.WindowFrame().Size.Height; height != 3*favoriteFolderHeight {
		t.Fatalf("three folders occupy %vdp, want %vdp", height, 3*favoriteFolderHeight)
	}
	if shows(app, "role:dialog >> text:没有更多了") {
		t.Fatal("the favorite picker shows a terminal paging row")
	}
	app.Press("role:checkbox 收藏夹示例")
	app.Press("role:checkbox 摄影")
	if app.Find("role:checkbox 收藏夹示例").Props.Checked || !app.Find("role:checkbox 摄影").Props.Checked {
		t.Fatal("picker did not reflect the selected folders")
	}
	select {
	case <-b.writes:
		t.Fatal("folder changes were sent before Save")
	default:
	}
	app.Press("role:button 完成")
	select {
	case changes := <-b.writes:
		if !slices.Equal(changes[0], []string{"folder3"}) || !slices.Equal(changes[1], []string{"folder1"}) {
			t.Fatalf("sent folder changes %v", changes)
		}
	case <-time.After(time.Second):
		t.Fatal("Save did not submit the folder changes")
	}
	app.WaitForGone("role:button 完成", time.Second)
	app.WaitFor("role:button 收藏 >> text:21", time.Second)
}

type pagedFavoriteBackend struct{ *fakeBackend }

func (pagedFavoriteBackend) Collections(_ context.Context, _ string, page int, _ backend.ListCursor) (backend.CollectionPage, error) {
	if page > 1 {
		return backend.CollectionPage{Items: []backend.Collection{{ID: "last", Name: "最后一个收藏单"}}}, nil
	}
	items := make([]backend.Collection, 12)
	for i := range items {
		id := fmt.Sprint(i + 1)
		items[i] = backend.Collection{ID: id, Name: "收藏单 " + id}
	}
	items[0].Name = "第一个收藏单"
	return backend.CollectionPage{Items: items, HasMore: true}, nil
}

func TestFavoritePickerScrollsLongListsWithoutMovingSave(t *testing.T) {
	b := pagedFavoriteBackend{newFakeBackend()}
	b.uid = "42"
	app := openFavoritePicker(t, b)
	app.WaitFor("role:checkbox 第一个收藏单", time.Second)
	app.FastForward(time.Second)
	save := app.Find("role:button 完成")
	before := save.WindowFrame()
	const folders = "id:favorite-folders"
	app.ScrollTo(folders, core.Point{Y: 12 * favoriteFolderHeight})
	last := app.WaitFor("role:checkbox 最后一个收藏单", time.Second)
	app.ScrollIntoView("role:checkbox 最后一个收藏单")
	if last.WindowFrame().Origin.Y >= save.WindowFrame().Origin.Y || save.WindowFrame() != before {
		t.Fatal("the list did not scroll independently of Save")
	}
}

type shortFavoriteBackend struct {
	*fakeBackend
	nextPage chan struct{}
}

func (b shortFavoriteBackend) Collections(ctx context.Context, _ string, page int, _ backend.ListCursor) (backend.CollectionPage, error) {
	if page == 1 {
		return backend.CollectionPage{Items: []backend.Collection{
			{ID: "one", Name: "默认收藏单"},
			{ID: "two", Name: "第二个收藏单"},
		}, HasMore: true}, nil
	}
	close(b.nextPage)
	<-ctx.Done()
	return backend.CollectionPage{}, ctx.Err()
}

func TestFavoritePickerDoesNotGrowWhileCheckingForMore(t *testing.T) {
	b := shortFavoriteBackend{fakeBackend: newFakeBackend(), nextPage: make(chan struct{})}
	b.uid = "42"
	app := openFavoritePicker(t, b)
	app.WaitFor("role:checkbox 第二个收藏单", time.Second)
	select {
	case <-b.nextPage:
	case <-time.After(time.Second):
		t.Fatal("the picker did not check for the next page")
	}
	app.FastForward(time.Second)
	folders := app.Find("id:favorite-folders")
	if height := folders.WindowFrame().Size.Height; height != 2*favoriteFolderHeight {
		t.Errorf("folder viewport height = %v, want %v while checking for more", height, 2*favoriteFolderHeight)
	}
}

// openFavoritePicker opens the favorite sheet of the first post, signed
// in, on the account's collections.
func openFavoritePicker(t *testing.T, b backend.Backend) *nsgotest.App {
	t.Helper()
	app := start(t, b)
	openCard(app)
	app.Press("role:button 收藏")
	settle(app)
	return app
}

func newSummaryTestBackend(uid string, longPost, showAI bool) *streamingSummaryBackend {
	detail := &delayedDetailBackend{fakeBackend: newFakeBackend(), ready: make(chan struct{})}
	close(detail.ready)
	detail.uid = uid
	detail.feed.Kind = backend.PostArticle
	detail.detail = detail.feed
	detail.detail.Title = "测试文章"
	detail.detail.ShowAIAssistant = showAI
	if showAI {
		detail.detail.AIAccessKey = "key-test"
	}
	if longPost {
		detail.detail.Blocks = []backend.Block{{Kind: backend.BlockText, Text: strings.Repeat("正文", 400)}}
	} else {
		detail.detail.Blocks = []backend.Block{{Kind: backend.BlockText, Text: "短文内容"}}
	}
	return &streamingSummaryBackend{delayedDetailBackend: detail, pieces: make(chan string, 4), model: "DeepSeek-R1"}
}

func TestLoggedInSummaryRoutingAndManualTrigger(t *testing.T) {
	t.Run("logged in long post with assistant uses official concise", func(t *testing.T) {
		b := newSummaryTestBackend("42", true, true)
		b.pieces <- "精简摘要"
		close(b.pieces)
		app := start(t, b)
		openCard(app)
		app.WaitFor("text:精简摘要", time.Second)
		app.WaitFor("text:DeepSeek-R1", time.Second)
		if len(b.reqs) != 1 || b.reqs[0].Mode != backend.SummaryOfficialConcise || !b.reqs[0].HasTitle || b.reqs[0].AIAccessKey != "key-test" {
			t.Fatalf("unexpected summary requests: %+v", b.reqs)
		}
	})

	t.Run("logged in long post without assistant falls back to coolapk1s", func(t *testing.T) {
		b := newSummaryTestBackend("42", true, false)
		b.model = "Gemma 4 26B"
		b.pieces <- "镜像摘要"
		close(b.pieces)
		app := start(t, b)
		openCard(app)
		app.WaitFor("text:镜像摘要", time.Second)
		if len(b.reqs) != 1 || b.reqs[0].Mode != backend.SummaryCoolapk1s {
			t.Fatalf("unexpected summary requests: %+v", b.reqs)
		}
	})

	t.Run("logged in short post with assistant waits for tap", func(t *testing.T) {
		b := newSummaryTestBackend("42", false, true)
		app := start(t, b)
		openCard(app)
		if shows(app, "role:button 获取 AI 总结") || len(b.reqs) != 0 {
			t.Fatal("short-post summary should be off by default")
		}
		app.Back()
		settle(app)
		app.Press("role:tab 我的")
		settle(app)
		app.Press("role:button 设置")
		settle(app)
		app.Press("role:button AI 总结")
		app.WaitFor("role:switch 显示短文总结", time.Second)
		app.Press("role:switch 显示短文总结")
		settle(app)
		app.Back()
		settle(app)
		app.Back()
		settle(app)
		app.Press("role:tab 首页")
		settle(app)
		openCard(app)
		app.WaitFor("text:点击获取AI总结", time.Second)
		if len(b.reqs) != 0 {
			t.Fatalf("short post should not auto-request summary, got %+v", b.reqs)
		}
		b.pieces <- "手动触发的摘要"
		close(b.pieces)
		app.Press("role:button 获取 AI 总结")
		app.WaitFor("text:手动触发的摘要", time.Second)
		if len(b.reqs) != 1 || b.reqs[0].Mode != backend.SummaryOfficialConcise {
			t.Fatalf("unexpected summary requests: %+v", b.reqs)
		}
	})

	t.Run("disabling confirmation automatically requests an official concise summary", func(t *testing.T) {
		b := newSummaryTestBackend("42", false, true)
		b.pieces <- "自动生成的精简摘要"
		close(b.pieces)
		app := start(t, b)
		app.Press("role:tab 我的")
		settle(app)
		app.Press("role:button 设置")
		settle(app)
		app.Press("role:button AI 总结")
		confirm := "role:switch 短文总结二次确认"
		if props := app.WaitFor(confirm, time.Second).Props; !props.Checked || !props.Disabled {
			t.Fatal("confirmation should start on and depend on showing short summaries")
		}
		app.Press("role:switch 显示短文总结")
		settle(app)
		app.Press(confirm)
		settle(app)
		app.Back()
		settle(app)
		app.Back()
		settle(app)
		app.Press("role:tab 首页")
		settle(app)
		openCard(app)
		app.WaitFor("text:自动生成的精简摘要", time.Second)
		if len(b.reqs) != 1 || b.reqs[0].Mode != backend.SummaryOfficialConcise {
			t.Fatalf("unexpected automatic summary requests: %+v", b.reqs)
		}
	})

}

func TestAISummarySettingsMasterRawModeAndBigCoverOrder(t *testing.T) {
	t.Run("master switch disables sub-switches and suppresses summary", func(t *testing.T) {
		b := newSummaryTestBackend("42", true, true)
		app := start(t, b)

		app.Press("role:tab 我的")
		settle(app)
		app.Press("role:button 设置")
		settle(app)
		app.Press("role:button AI 总结")
		app.WaitFor("role:switch 启用 AI 总结", time.Second)

		// Turning off the master switch disables the official assistant settings.
		app.Press("role:switch 启用 AI 总结")
		settle(app)
		if props := app.Find("role:switch 优先使用酷安 AI").Props; !props.Disabled || !props.Checked {
			t.Fatal("official AI switch should stay locked while master switch is off")
		}
		if props := app.Find("role:switch 弹窗显示完整总结").Props; !props.Disabled || props.Checked {
			t.Fatal("raw mode switch should stay off while master switch is off")
		}
		if props := app.Find("role:switch 显示短文总结").Props; !props.Disabled || props.Checked {
			t.Fatal("short-post summaries should stay off while the master switch is off")
		}

		// The outgoing settings pages also contain “AI 总结”.
		app.Back()
		settle(app)
		app.Back()
		app.WaitForGone("text:AI 总结", time.Second)
		app.Press("role:tab 首页")
		settle(app)
		openCard(app)
		app.WaitFor("id:post-body", time.Second)
		if len(b.reqs) != 0 {
			t.Fatalf("master switch off should not request summary, got %+v", b.reqs)
		}
		if shows(app, "text:AI 总结") {
			t.Fatal("summary card should not appear when master switch is off")
		}
	})

	t.Run("raw mode opens markdown sheet and official toggle gates it", func(t *testing.T) {
		b := newSummaryTestBackend("42", false, true)
		app := start(t, b)

		app.Press("role:tab 我的")
		settle(app)
		app.Press("role:button 设置")
		settle(app)
		app.Press("role:button AI 总结")
		app.WaitFor("role:switch 启用 AI 总结", time.Second)

		// Turning off official AI disables the dependent raw-mode switch.
		app.Press("role:switch 优先使用酷安 AI")
		settle(app)
		if props := app.Find("role:switch 弹窗显示完整总结").Props; !props.Disabled || props.Checked {
			t.Fatal("raw mode switch should stay disabled when official AI is off")
		}

		// Re-enable official AI and enable raw mode.
		app.Press("role:switch 优先使用酷安 AI")
		settle(app)
		app.Press("role:switch 弹窗显示完整总结")
		app.Press("role:switch 显示短文总结")
		settle(app)
		if !app.Find("role:switch 弹窗显示完整总结").Props.Checked {
			t.Fatal("raw mode switch did not turn on")
		}

		// Go back to headline and open the short post: raw mode shows tap card and opens Markdown sheet.
		app.Back()
		settle(app)
		app.Back()
		settle(app)
		app.Press("role:tab 首页")
		settle(app)
		openCard(app)
		app.WaitFor("text:点击获取AI总结", time.Second)
		if len(b.reqs) != 0 {
			t.Fatalf("raw mode should wait for tap, got %+v", b.reqs)
		}

		app.Press("role:button 获取 AI 总结")
		app.WaitFor("text:生成中…", time.Second)
		b.pieces <- "## 核心结论\n\n第一点内容"
		app.WaitFor("role:dialog >> role:header 核心结论", time.Second)
		b.pieces <- "，以及补充说明。"
		close(b.pieces)
		app.WaitFor("role:dialog >> text:第一点内容，以及补充说明。", time.Second)
		app.WaitFor("role:dialog >> text:DeepSeek-R1", time.Second)
		if len(b.reqs) != 1 || b.reqs[0].Mode != backend.SummaryOfficialRaw {
			t.Fatalf("unexpected summary requests in raw mode: %+v", b.reqs)
		}
	})

	t.Run("big cover post places summary below cover images and above body text", func(t *testing.T) {
		detail := &delayedDetailBackend{fakeBackend: newFakeBackend(), ready: make(chan struct{})}
		close(detail.ready)
		detail.uid = "42"
		detail.feed.BigCover = true
		detail.feed.Images = []backend.Image{{URL: "big.jpg", Width: 1200, Height: 1600}}
		detail.feed.Content = "灯箱正文内容" + strings.Repeat("字", 800)
		detail.detail = detail.feed
		detail.detail.ShowAIAssistant = true
		detail.detail.AIAccessKey = "key-big"
		b := &streamingSummaryBackend{delayedDetailBackend: detail, pieces: make(chan string, 1), model: "DeepSeek-R1"}
		b.pieces <- "灯箱摘要"
		close(b.pieces)

		app := start(t, b)
		openCard(app)
		summaryView := app.WaitFor("text:灯箱摘要", time.Second)
		list := detailList(t, summaryView)
		scope := fmt.Sprintf("view:%d >> ", list.ID)
		picView := app.Find(scope + "role:button 查看第 1 张图片")
		bodyView := app.Find(scope + "text:灯箱正文内容")
		topInList := func(v *nsgotest.View) core.Points {
			var y core.Points
			for ; v != nil && v != list; v = v.Parent {
				y += v.Frame.Origin.Y
			}
			return y
		}
		if !(topInList(picView) < topInList(summaryView) && topInList(summaryView) < topInList(bodyView)) {
			t.Fatalf("want image (%v) < summary (%v) < body (%v)", topInList(picView), topInList(summaryView), topInList(bodyView))
		}
	})
}

type ownReplyBackend struct {
	*fakeBackend
	deleted chan string
}

func (b *ownReplyBackend) DeleteReply(_ context.Context, id string) error {
	b.deleted <- id
	return nil
}

func TestDeletingAnOwnCommentAsksFirst(t *testing.T) {
	b := &ownReplyBackend{fakeBackend: newFakeBackend(), deleted: make(chan string, 1)}
	b.uid = "8"
	app := start(t, b)
	openCard(app)
	app.WaitFor("text:热评内容", time.Second)
	for _, answer := range []int{0, 1} {
		app.Press("role:button 更多 >> nth=0")
		app.WaitFor("role:button 删除", time.Second)
		app.Press("role:button 删除")
		app.Answer(answer)
		settle(app)
	}
	select {
	case id := <-b.deleted:
		if id != "r1" {
			t.Fatalf("deleted %q", id)
		}
	case <-time.After(time.Second):
		t.Fatal("confirming did not delete the comment")
	}
	select {
	case id := <-b.deleted:
		t.Fatalf("cancelling deleted %q too", id)
	default:
	}
}

func TestReplyImageFollowsReusedRow(t *testing.T) {
	var picture *core.Signal[backend.Image]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		picture = core.NewSignal(cx, backend.Image{})
		a := &App{}
		return column(fill, "", a.replyImage(cx, picture.Get, func() {}))
	}, nsgotest.Size(330, 600))
	for _, tc := range []struct {
		width, height int
		want          core.Size
	}{
		{400, 300, core.Size{Width: 220, Height: 165}},
		{300, 600, core.Size{Width: 110, Height: 220}},
		{300, 1200, core.Size{Width: 90, Height: 220}},
		{1200, 300, core.Size{Width: 220, Height: 90}},
	} {
		picture.Set(backend.Image{Width: tc.width, Height: tc.height})
		app.Settle()
		if got := app.Find("role:button 查看图片").Bounds().Size; got != tc.want {
			t.Errorf("%dx%d picture: got %v, want %v", tc.width, tc.height, got, tc.want)
		}
	}
}

func TestCommentListKeepsThreadPicturesAcrossScroll(t *testing.T) {
	items := make([]backend.Reply, 12)
	items[0].Children = []backend.Reply{{Author: backend.Author{Name: "甲"}, Images: []backend.Image{{}}}}
	items[len(items)-1].Children = []backend.Reply{{Author: backend.Author{Name: "乙"}, Content: "纯文字"}}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		d := &detail{a: &App{}, feed: core.NewSignalFunc(cx, backend.Feed{}, nil)}
		return core.List{
			TestID: "comments", Style: fill, EstimatedSize: 150,
			Count:   func() int { return len(items) },
			RowType: func(i int) any { return replyRowType(items[i]) },
			Row: func(cx *core.Scope, row core.ListRow) core.Node {
				get := func() backend.Reply { return items[row.Index()] }
				return column(core.Style{Height: core.Pt(150)}, "", d.threadBox(cx, get))
			},
		}
	}, nsgotest.Size(360, 300))
	picture := app.Find("role:button 查看图片").ID
	app.Scroll("id:comments", 1800)
	app.Settle()
	app.Find("text:乙：纯文字")
	app.Scroll("id:comments", -1800)
	app.Settle()
	if app.Find("role:button 查看图片").ID != picture {
		t.Error("scrolling past a text thread rebuilt the picture preview")
	}
}

func TestThreadPreviewNamesTheReplyTarget(t *testing.T) {
	root := backend.Author{ID: "u1", Name: "层主"}
	author := backend.Author{ID: "u2", Name: "发帖人"}
	for _, tc := range []struct {
		reply backend.Reply
		want  string
	}{
		{backend.Reply{Author: author, IsAuthor: true, ParentReplyID: "root", ReplyToID: root.ID, ReplyToName: root.Name}, "发帖人楼主："},
		{backend.Reply{Author: author, IsAuthor: true, ParentReplyID: "nested", ReplyToID: root.ID, ReplyToName: root.Name}, "发帖人楼主 回复 层主："},
		{backend.Reply{Author: root, ParentReplyID: "nested", ReplyToID: author.ID, ReplyToName: author.Name}, "层主 回复 发帖人楼主："},
	} {
		var text strings.Builder
		for _, span := range threadReplyLead("root", author.ID, tc.reply) {
			text.WriteString(span.Text)
		}
		if text.String() != tc.want {
			t.Errorf("parent %s: got %q, want %q", tc.reply.ParentReplyID, text.String(), tc.want)
		}
	}
}

type manyRepliesBackend struct {
	*fakeBackend
	items []backend.Reply
}

type longReplyBackend struct {
	*fakeBackend
	target backend.Reply
}

func (b longReplyBackend) Replies(_ context.Context, q backend.ReplyQuery) (backend.ReplyPage, error) {
	if q.ParentID != "619900918" {
		return backend.ReplyPage{}, fmt.Errorf("unexpected thread %q", q.ParentID)
	}
	if q.Page == 1 {
		return backend.ReplyPage{Replies: []backend.Reply{{ID: "100", Content: "第一条回复"}}, HasMore: true}, nil
	}
	return backend.ReplyPage{Replies: []backend.Reply{b.target, {ID: "101", Content: "后续回复"}}}, nil
}

func (b longReplyBackend) ReplyDetail(_ context.Context, id string) (backend.Reply, error) {
	if id != b.target.ID {
		return backend.Reply{}, fmt.Errorf("unexpected reply %q", id)
	}
	return b.target, nil
}

func TestLongThreadReplyLoadsFullTextBeforeItsPage(t *testing.T) {
	full := backend.Reply{ID: "620074543", Content: "完整回复"}
	b := longReplyBackend{fakeBackend: newFakeBackend(), target: full}
	d := &detail{a: &App{backend: b}, id: "75443580"}
	parent := &backend.Reply{ID: "619900918", Children: []backend.Reply{{ID: full.ID,
		Content: "截断的预览", Rich: []backend.RichSpan{{Kind: backend.SpanLink, Text: "查看更多", URL: "/feed/replyList?id=619900918"}},
	}}}
	query := threadReplyQuery{parent: parent, targetID: full.ID}
	first, err := d.fetchNested(t.Context(), query, 1, backend.ListCursor{})
	if err != nil || !first.hasMore || len(first.items) != 2 || first.items[0].Content != full.Content {
		t.Fatalf("first page = %+v, more=%v, err=%v", first.items, first.hasMore, err)
	}
	second, err := d.fetchNested(t.Context(), query, 2, backend.ListCursor{})
	if err != nil || second.hasMore || len(second.items) != 2 || second.items[0].ID != full.ID || second.items[1].ID != "101" {
		t.Fatalf("second page = %+v, more=%v, err=%v", second.items, second.hasMore, err)
	}
}

func (b manyRepliesBackend) Replies(_ context.Context, q backend.ReplyQuery) (backend.ReplyPage, error) {
	if q.Page > 1 {
		return backend.ReplyPage{}, nil
	}
	return backend.ReplyPage{Replies: b.items}, nil
}

func TestPinnedCommentSortMenuAnchorsBelowCommentsBar(t *testing.T) {
	fb := newFakeBackend()
	fb.feed.Content = strings.Repeat("一段较长的帖子正文用于测试评论吸顶后展开排序菜单的位置。\n", 20)
	items := make([]backend.Reply, 15)
	for i := range items {
		items[i] = backend.Reply{
			ID:      fmt.Sprintf("r%d", i+1),
			Author:  backend.Author{ID: "8", Name: "路人"},
			Content: fmt.Sprintf("第 %d 条测试评论内容", i+1),
		}
	}
	app := start(t, manyRepliesBackend{fakeBackend: fb, items: items})
	openCard(app)
	app.WaitFor("text:第 1 条测试评论内容", time.Second)
	list := detailList(t, app.Find("id:comments-start"))
	app.Scroll(fmt.Sprintf("view:%d", list.ID), 600)
	settle(app)

	trigger := app.Find("label:评论排序，默认")
	triggerFrame := trigger.WindowFrame()
	app.Press("label:评论排序，默认")
	menu := app.WaitFor("role:menu", time.Second)
	menuFrame := menu.WindowFrame()
	// The popup should sit below the pinned comments header, not clamped up into the top bar.
	if menuFrame.Origin.Y < triggerFrame.Origin.Y+triggerFrame.Size.Height-16 {
		t.Fatalf("sort menu anchored above pinned comments header: trigger=%+v menu=%+v", triggerFrame, menuFrame)
	}
}

func TestCommentSortClosesOnDeepLink(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return newFakeBackend(), nil })(cx)
	}, nsgotest.Size(1280, 800), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomTablet}))
	settle(app)
	app.OpenLinks("mygoolapk://feed/1")
	app.WaitFor("text:帖子 1", time.Second)
	app.FastForward(time.Second)
	app.Press("label:评论排序，默认")
	app.WaitFor("role:menuitemradio 最新", time.Second)
	app.OpenLinks("mygoolapk://feed/2")
	app.FastForward(time.Second)
	settle(app)
	app.Find("text:帖子 2")
	if shows(app, "role:menu") {
		t.Fatal("the first post's sort menu covered the linked post")
	}
	app.Back()
	app.FastForward(time.Second)
	app.Find("text:帖子 1")
	if shows(app, "role:menu") {
		t.Fatal("the sort menu reopened on return")
	}
}

func TestWideDetailKeepsPostAndCommentsIndependent(t *testing.T) {
	b := newFakeBackend()
	b.feed.Markup = strings.Repeat("**正文**\n\n", 50)
	for i := range 20 {
		b.feed.Pinned = append(b.feed.Pinned, backend.Reply{ID: fmt.Sprint(i), Content: fmt.Sprintf("置顶评论%02d", i), Pinned: true})
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1200, 760), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true}))
	settle(app)
	app.Press("role:button 查看帖子")
	settle(app)
	const chip = "role:button Markdown"
	const sort = "label:评论排序，默认"
	post := app.Find("id:post-column").WindowFrame()
	if bar := app.Find("id:post-bar").WindowFrame(); bar.Origin.X < post.Origin.X+post.Size.Width {
		t.Fatalf("discussion bar overlaps the post: %+v vs %+v", bar, post)
	}
	y := app.Find(sort).WindowFrame().Origin.Y
	list := detailList(t, app.Find("text:置顶评论00"))
	app.Scroll(fmt.Sprintf("view:%d", list.ID), 200)
	settle(app)
	if !shows(app, chip) || app.Find(sort).WindowFrame().Origin.Y != y {
		t.Fatal("scrolling comments moved the sort or the post toolbar")
	}
	app.Scroll("id:post-column", 150)
	settle(app)
	if !app.Find(chip).Parent.Props.ElementsHidden {
		t.Fatal("scrolling the post did not fold Markdown away")
	}
	app.Resize(750, 760)
	settle(app)
	if shows(app, "id:post-column") || !app.Find(chip).Parent.Props.ElementsHidden {
		t.Fatal("single-column post lost the reading position")
	}
	start := app.Find("id:comments-start")
	startY := start.WindowFrame().Origin.Y
	list = detailList(t, start)
	app.Scroll(fmt.Sprintf("view:%d", list.ID), -150)
	settle(app)
	if moved := app.Find("id:comments-start").WindowFrame().Origin.Y - startY; absPoints(moved-150) > 1 {
		t.Fatalf("post restored %g points from the top", moved)
	}
	if app.Find(chip).Parent.Props.ElementsHidden {
		t.Fatal("returning to the top did not reveal Markdown")
	}
	app.Resize(1200, 760)
	settle(app)
	app.Scroll("id:post-column", 120)
	settle(app)
	list = detailList(t, app.Find("text:置顶评论00"))
	app.Scroll(fmt.Sprintf("view:%d", list.ID), 440)
	settle(app)
	const anchor = "text:置顶评论08"
	before := app.Find(anchor).WindowFrame().Origin.Y
	for _, w := range []core.Points{750, 1200, 975, 1200} {
		app.Resize(w, 760)
		settle(app)
		if after := app.Find(anchor).WindowFrame().Origin.Y; absPoints(after-before) > 2 {
			t.Fatalf("at width %g the comment moved from %g to %g", w, before, after)
		}
	}
	list = detailList(t, app.Find(anchor))
	app.Scroll(fmt.Sprintf("view:%d", list.ID), 100)
	settle(app)
	app.Resize(1300, 760)
	settle(app)
	if after := app.Find(anchor).WindowFrame().Origin.Y; absPoints(after-(before-100)) > 2 {
		t.Fatalf("resizing within the split view reset the comment to %g", after)
	}
}

func TestWideDetailRemembersPostWidth(t *testing.T) {
	b := newFakeBackend()
	var dir string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		dir = cx.DataDir()
		if err := writeLocalState(dir, localState{WideLayout: true, DesktopListWidth: 430}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1200, 760), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true}))
	settle(app)
	app.Press("role:button 查看帖子")
	settle(app)
	const splitter = "id:post-splitter"
	width := func() core.Points { return app.Find("id:post-column").WindowFrame().Size.Width }
	check := func(want core.Points) {
		t.Helper()
		if got := width(); absPoints(got-want) > 1 {
			t.Fatalf("post width = %g, want %g", got, want)
		}
	}
	initial := width()
	app.Pan(splitter, core.Point{X: 40}, core.Point{X: 90})
	check(initial + 90)
	saved := loadLocalState(dir)
	if absPoints(saved.PostWidth-initial-90) > 1 || saved.DesktopListWidth != 430 {
		t.Fatalf("saved post width = %g, list width = %g", saved.PostWidth, saved.DesktopListWidth)
	}
	app.Resize(980, 760)
	check(980 - railWidth - 360)
	if got := app.Find("id:post-bar").WindowFrame().Size.Width; got < 359 {
		t.Fatalf("comment bar width = %g", got)
	}
	app.Resize(800, 760)
	if shows(app, splitter) {
		t.Fatal("single column still has a splitter")
	}
	app.Resize(1200, 760)
	check(saved.PostWidth)
	app.Back()
	settle(app)
	app.Press("role:button 查看帖子")
	settle(app)
	check(saved.PostWidth)
	app.Pan(splitter, core.Point{X: -500})
	check(360)
}

func TestFoldableDetailSplitsPostAndComments(t *testing.T) {
	const width = 840
	env := core.Environment{OS: core.OSAndroid, ReduceMotion: true}
	b := newFakeBackend()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(width, 700), nsgotest.Environment(env))
	settle(app)
	app.Press("role:button 查看帖子")
	settle(app)
	for _, left := range []core.Points{0, 24, 48, 0} {
		env.SafeArea.Left = left
		app.SetEnvironment(env)
		settle(app)
		if left == 48 {
			if shows(app, "id:post-column") || !shows(app, "id:comments-start") {
				t.Fatal("expected a single list when only 712dp remain beside the rail")
			}
			continue
		}
		post := app.Find("id:post-column").WindowFrame()
		comments := app.Find("id:post-bar").WindowFrame()
		if post.Size.Width < detailColumnWidth || comments.Size.Width < detailColumnWidth {
			t.Fatalf("left inset %v: post %v, comments %v, want both columns at least %v wide", left, post, comments, detailColumnWidth)
		}
	}
}

type unavailableFeedBackend struct{ *fakeBackend }

func (unavailableFeedBackend) FeedDetail(context.Context, backend.FeedDetailQuery) (backend.Feed, error) {
	return backend.Feed{}, backend.ErrFeedUnavailable
}

func TestUnavailablePostErrorClearsTheBar(t *testing.T) {
	top := func(v *nsgotest.View) (y core.Points) {
		for ; v != nil; v = v.Parent {
			y += v.Frame.Origin.Y
		}
		return y
	}
	for _, seeded := range []bool{false, true} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			if err := writeLocalState(cx.DataDir(), localState{HomeChannelOrder: []string{"headline", "follow"}}); err != nil {
				t.Fatal(err)
			}
			return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
				return unavailableFeedBackend{newFakeBackend()}, nil
			})(cx)
		}, nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{
			OS: core.OSAndroid, OSVersion: core.OSVersion{Major: 36}, Idiom: core.IdiomPhone, ReduceMotion: true,
		}))
		settle(app)
		if seeded {
			app.Press("role:button 查看帖子")
			settle(app)
		} else {
			app.OpenLinks("mygoolapk://feed/42?rid=7")
			settle(app)
		}
		text := app.Find("text:" + backend.ErrFeedUnavailable.Error())
		back := app.Find("role:button 返回")
		if bar := top(back) + back.Frame.Size.Height; top(text) < bar {
			t.Errorf("seeded=%t: the error starts at %v, under the bar that ends at %v", seeded, top(text), bar)
		}
	}
}
