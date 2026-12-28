package app

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type editorTestBackend struct {
	*fakeBackend
	posts   chan backend.FeedDraft
	replies chan backend.ReplyDraft
	sent    chan backend.MessageDraft
}

func (b *editorTestBackend) CreateFeed(_ context.Context, draft backend.FeedDraft) (backend.Feed, error) {
	b.posts <- draft
	return backend.Feed{ID: "2", IsArticle: draft.Article != nil}, nil
}

func (b *editorTestBackend) CreateReply(_ context.Context, draft backend.ReplyDraft) (backend.Reply, error) {
	b.replies <- draft
	return backend.Reply{ID: "2", Content: draft.Message}, nil
}

func (b *editorTestBackend) UserConnections(context.Context, string, backend.UserConnectionKind, int, backend.ListCursor) (backend.UserConnectionPage, error) {
	return backend.UserConnectionPage{Users: []backend.UserConnection{{Author: backend.Author{ID: "12", Name: "测试关注"}}}}, nil
}

func (b *editorTestBackend) Search(ctx context.Context, q backend.SearchQuery) (backend.SearchPage, error) {
	if q.Kind == backend.SearchTopics && q.Keyword == "影像" {
		return backend.SearchPage{Entries: []backend.PageEntry{{Kind: backend.EntryLink, ID: "topic:测试影像", Title: "测试影像"}}}, nil
	}
	if q.Kind == backend.SearchUsers && q.Keyword == "新联系人" {
		return backend.SearchPage{Entries: []backend.PageEntry{
			{Kind: backend.EntryLink, ID: "user:16", Title: "新联系人"},
			{Kind: backend.EntryLink, ID: "user:12", Title: "测试关注"},
		}}, nil
	}
	return b.fakeBackend.Search(ctx, q)
}

func (b *editorTestBackend) SearchComposerTopics(ctx context.Context, keyword string, page int, _ backend.ListCursor) (backend.SearchPage, error) {
	return b.Search(ctx, backend.SearchQuery{Kind: backend.SearchTopics, Keyword: keyword, Page: page})
}

func (b *editorTestBackend) Topic(_ context.Context, _, product string) (backend.TopicDetail, error) {
	return backend.TopicDetail{ID: product, Title: "测试手机", RatingItems: []string{"续航", "影像"}}, nil
}

func (b *editorTestBackend) Conversations(context.Context, int, backend.ListCursor) (backend.ConversationPage, error) {
	return backend.ConversationPage{Items: []backend.Conversation{{UID: "12", Ukey: "10_12", Title: "测试联系人"}}}, nil
}

func (b *editorTestBackend) SendMessage(_ context.Context, _ string, draft backend.MessageDraft) error {
	b.sent <- draft
	return nil
}

func newEditorTestApp(t *testing.T, options ...nsgotest.Option) (*nsgotest.App, *editorTestBackend) {
	t.Helper()
	b := &editorTestBackend{fakeBackend: newFakeBackend(), posts: make(chan backend.FeedDraft, 1),
		replies: make(chan backend.ReplyDraft, 1), sent: make(chan backend.MessageDraft, 1)}
	b.uid = "10"
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil }),
		append([]nsgotest.Option{nsgotest.PendingAlerts()}, options...)...)
	settle(app)
	return app, b
}

func pickComposerPictures(t *testing.T, app *nsgotest.App, names ...string) {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		files := make([]core.PickedFile, len(names))
		for i, name := range names {
			files[i] = core.PickedFile{Name: name, MIME: "image/png", Data: data.Bytes(), Size: core.Size{Width: 2, Height: 3}}
		}
		return files
	}
	app.Press("role:button 添加图片")
	app.Find("role:button 查看第2张图片")
}

func TestComposePublishesPicturesInSelectedOrderAndKeepsEmoji(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 发动态")
	app.WaitFor("role:radio 大封面", time.Second)
	pickComposerPictures(t, app, "first.png", "second.png", "third.png", "fourth.png")
	app.FastForward(time.Second)
	const first, second = "role:button 查看第1张图片", "role:button 查看第2张图片"
	size := app.Find(first).Frame.Size
	start, neighbor := app.Find(first).WindowFrame().Origin, app.Find(second).WindowFrame().Origin
	drag := app.Touch(first, core.Point{X: size.Width / 2, Y: size.Height / 2})
	app.Advance(600 * time.Millisecond)
	drag.Move(core.Point{X: size.Width/2 + 12, Y: size.Height / 2})
	if got := app.Find(first).WindowFrame().Origin; got.X != start.X+12 || got.Y != start.Y {
		t.Fatalf("first picture did not follow the drag: %v", got)
	}
	drag.Move(core.Point{X: size.Width * 1.5, Y: size.Height / 2})
	app.FastForward(200 * time.Millisecond)
	if got := app.Find(second).WindowFrame().Origin; got != start {
		t.Fatalf("second picture is at %v during the drag, want %v", got, start)
	}
	drag.Move(core.Point{X: size.Width / 2, Y: size.Height / 2})
	app.FastForward(200 * time.Millisecond)
	if got := app.Find(second).WindowFrame().Origin; got != neighbor {
		t.Fatalf("second picture is at %v after the drag returned, want %v", got, neighbor)
	}
	third := app.Find("role:button 查看第3张图片").WindowFrame().Origin
	fourth := app.Find("role:button 查看第4张图片")
	last := fourth.WindowFrame().Origin
	if last.Y != start.Y {
		t.Fatalf("post pictures should be in one row: first at %v, fourth at %v", start, last)
	}
	drag.Move(core.Point{X: size.Width/2 + last.X - start.X, Y: size.Height / 2})
	app.FastForward(200 * time.Millisecond)
	if got := fourth.WindowFrame().Origin; got != third {
		t.Fatalf("fourth picture is at %v during the drag, want %v", got, third)
	}
	drag.Lift()
	app.Press("role:radio 九宫格")
	gridFirst, gridLast := app.Find(first).WindowFrame(), app.Find("role:button 查看第4张图片").WindowFrame()
	if gridLast.Origin.X != gridFirst.Origin.X || gridLast.Origin.Y <= gridFirst.Origin.Y || gridFirst.Size.Width != gridFirst.Size.Height {
		t.Fatalf("expected square thumbnails in a three-column grid, got first %v and fourth %v", gridFirst, gridLast)
	}
	app.Press("role:radio 大封面")
	app.Press("role:button 表情")
	emoji := backend.EmojiChoices()[0].Text
	app.Press("role:button " + emoji)
	app.Press("id:compose-publish")
	select {
	case draft := <-b.posts:
		var names []string
		for _, im := range draft.Images {
			names = append(names, im.Name)
		}
		if draft.Message != emoji || !draft.BigCover || !slices.Equal(names, []string{"second.png", "third.png", "fourth.png", "first.png"}) {
			t.Fatalf("post text = %q, pictures = %v", draft.Message, names)
		}
	case <-time.After(time.Second):
		t.Fatal("post draft was not submitted")
	}
}

func TestComposeKeepsDraftWhenChangingLayoutAndVisibility(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 发动态")
	app.WaitFor("role:radio 大封面", time.Second)
	app.Press("role:button #推荐话题")
	app.Press("role:radio 九宫格")
	app.Focus("role:textbox 正文")
	app.Press("role:button 谁可以看")
	app.Press("role:radio 仅自己可见")
	if !app.Find("role:textbox 正文").Focused {
		t.Fatal("closing post visibility settings did not return focus to the editor")
	}
	app.Press("id:compose-publish")
	select {
	case draft := <-b.posts:
		if draft.BigCover || !draft.Private || draft.Message != "#推荐话题#" {
			t.Fatalf("unexpected draft: %+v", draft)
		}
	case <-time.After(time.Second):
		t.Fatal("post draft was not submitted")
	}
}

func TestComposeArticleUsesCoverAndInlineImage(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.WaitFor("text:发布图文", time.Second)
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 64, 384))); err != nil {
		t.Fatal(err)
	}
	name := "cover.png"
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		return []core.PickedFile{{Name: name, MIME: "image/png", Data: data.Bytes(), Size: core.Size{Width: 64, Height: 384}}}
	}
	app.Press("role:button 选择封面")
	app.Type("role:textbox 标题", "图文标题")
	app.Press("role:button 粗体")
	app.Type("label:图文正文", "正文段落")
	name = "inline.png"
	app.Press("role:button 插入正文图片")
	editorPicture := app.WaitFor("role:button 编辑图片说明", time.Second).Frame.Size
	if width := app.FindMounted("id:rich-editor-content").Frame.Size.Width; editorPicture.Width < width-32 {
		t.Fatalf("editor picture %v is too narrow for content width %v", editorPicture, width)
	}
	app.Press("role:button 编辑图片说明")
	app.Type("role:textbox 图片说明", "图片说明文字")
	app.Press("role:button 保存")
	app.Press("role:button 移除正文图片")
	if len(app.QueryMounted("role:button 编辑图片说明")) != 0 || len(app.QueryMounted("text:图片说明文字")) != 0 {
		t.Fatal("removed image or its caption is still in the document")
	}
	app.Press("role:button 撤销")
	app.FindMounted("text:图片说明文字")
	app.Press("role:button 预览")
	dialog := "role:dialog >> "
	checkPicture := func() {
		t.Helper()
		picture := app.FindMounted(dialog + "role:button 查看图片")
		// A long picture spans the body, cut at articleCropRatio over a prompt to see it all.
		app.FindMounted(dialog + "role:button 查看图片 >> text:点击查看长图")
		got, width := picture.Frame.Size, picture.Parent.Frame.Size.Width
		if diff := got.Width - width; diff < -1 || diff > 1 || got.Height > got.Width/articleCropRatio+1 {
			t.Fatalf("long picture %v in %v-wide article body", got, width)
		}
	}
	checkPublished := func() {
		t.Helper()
		cover := app.Find(dialog + "label:图文封面")
		title := app.FindMounted(dialog + "text:图文标题")
		body := app.FindMounted(dialog + "text:正文段落")
		if cover.Bounds().Size.Height <= 0 || cover.Bounds().Origin.Y >= title.Bounds().Origin.Y || title.Bounds().Origin.Y >= body.Bounds().Origin.Y {
			t.Fatal("published preview must show the cover above the title and body")
		}
		app.FindMounted(dialog + "text:图片说明文字")
		checkPicture()
	}
	checkPublished()
	app.Press("role:radio 正文预览")
	checkPicture()
	app.Press(dialog + "role:button 查看图片")
	app.WaitFor("id:image-viewer", time.Second)
	app.Back()
	app.FastForward(time.Second)
	app.FindMounted(dialog + "text:正文段落")
	app.FindMounted(dialog + "text:图片说明文字")
	if len(app.QueryMounted(dialog+"label:图文封面")) != 0 || len(app.QueryMounted(dialog+"text:图文标题")) != 0 {
		t.Fatal("body preview includes the publication header")
	}
	app.Press("role:radio 正文源码")
	app.FindMounted(dialog + "text:/\\*\\*正文段落\\*\\*/")
	app.Press("role:radio 发布预览")
	checkPublished()
	app.Press("label:图文预览 >> role:button 返回")
	app.Press("id:compose-publish")
	select {
	case draft := <-b.posts:
		article := draft.Article
		if article == nil || article.Title != "图文标题" || article.Cover.Name != "cover.png" ||
			len(article.Body) != 2 || article.Body[0].Text != "**正文段落**" ||
			article.Body[1].Image == nil || article.Body[1].Image.Name != "inline.png" || article.Body[1].Caption != "图片说明文字" {
			t.Fatalf("unexpected article draft: %+v", article)
		}
	case <-time.After(time.Second):
		t.Fatal("article draft was not submitted")
	}
}

func TestComposePublishesArticleWithoutCover(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Type("role:textbox 标题", "纯文字图文")
	app.Type("role:textbox 图文正文", "只需要标题和正文")
	app.Press("id:compose-publish")
	select {
	case draft := <-b.posts:
		if draft.Article == nil || draft.Article.Title != "纯文字图文" ||
			draft.Article.Cover.URL != "" || len(draft.Article.Cover.Data) != 0 || len(draft.Article.Body) != 1 {
			t.Fatalf("unexpected coverless article: %+v", draft.Article)
		}
	case <-time.After(time.Second):
		t.Fatal("coverless article did not publish")
	}
}

func TestArticleMarkdownToolsKeepDraftWhenHidden(t *testing.T) {
	app, _ := newEditorTestApp(t)
	openOptions := func() { app.Press("role:button 编辑选项") }
	const toggle = "role:menuitemcheckbox Markdown编辑工具"
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Type("role:textbox 标题", "编辑偏好检查")
	app.Press("role:radio Markdown")
	app.Type("label:Markdown正文", "# 标题\n\n**正文**")
	openOptions()
	app.Press(toggle)
	for _, control := range []string{"role:button 粗体", "role:radio 可视编辑", "role:radio Markdown"} {
		if len(app.QueryMounted(control)) != 0 {
			t.Fatalf("%s is visible with Markdown tools off", control)
		}
	}
	app.Press("role:button 预览")
	app.FindMounted("role:dialog >> text:编辑偏好检查")
	app.FindMounted("role:dialog >> role:header 标题")
	if len(app.QueryMounted("role:radio 正文源码")) != 0 {
		t.Fatal("source tab is visible with Markdown tools off")
	}
	app.Press("label:图文预览 >> role:button 返回")
	app.Press("role:button 关闭")
	app.FastForward(time.Second)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 草稿箱")
	app.Press("role:button 编辑偏好检查")
	app.FastForward(time.Second)
	openOptions()
	if len(app.QueryMounted("role:menuitem 导入Markdown文件")) != 0 || len(app.QueryMounted("role:menuitem 从Markdown链接导入")) != 0 {
		t.Fatal("reopening a draft lost the preference")
	}
	app.Press(toggle)
	app.Press("role:radio Markdown")
	app.FindMounted("text:**正文**")
}

func TestArticleCoverCropExportsVisiblePixels(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	img := image.NewRGBA(image.Rect(0, 0, 400, 180))
	// After zooming to 2x and dragging to the lower right of the image,
	// only the original's top-left quarter should be inside the window.
	red := color.RGBA{R: 220, A: 255}
	blue := color.RGBA{B: 220, A: 255}
	for y := 0; y < 180; y++ {
		for x := 0; x < 400; x++ {
			if x < 200 && y < 90 {
				img.SetRGBA(x, y, red)
			} else {
				img.SetRGBA(x, y, blue)
			}
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		return []core.PickedFile{{Name: "quarters.png", MIME: "image/png", Data: data.Bytes(), Size: core.Size{Width: 400, Height: 180}}}
	}
	app.Press("role:button 选择封面")
	open := func() { app.Press("role:button 裁剪封面"); app.WaitFor("id:cover-crop-canvas", time.Second) }
	pinch := func(factor core.Points) {
		left := app.Touch("id:cover-crop-canvas", core.Point{X: 80, Y: 110})
		right := app.Touch("id:cover-crop-canvas", core.Point{X: 120, Y: 110})
		right.Move(core.Point{X: 80 + 40*factor, Y: 110})
		right.Lift()
		left.Lift()
	}
	open()
	pinch(2)
	app.Find("text:缩放 200%")
	app.Press("role:button 重置裁剪")
	app.Find("text:缩放 100%")
	pinch(3)
	app.Press("role:button 取消裁剪")
	open()
	app.Find("text:缩放 100%")
	pinch(2)
	drag := app.Touch("id:cover-crop-canvas", core.Point{X: 40, Y: 80})
	drag.Move(core.Point{X: 340, Y: 420})
	drag.Lift()
	app.Press("role:button 应用裁剪")
	app.WaitForGone("id:cover-crop-canvas", time.Second)
	app.Type("role:textbox 标题", "测试封面")
	app.Type("label:图文正文", "正文")
	app.Press("id:compose-publish")
	select {
	case draft := <-b.posts:
		got, _, err := image.Decode(bytes.NewReader(draft.Article.Cover.Data))
		if err != nil {
			t.Fatal(err)
		}
		if got.Bounds() != image.Rect(0, 0, 200, 90) {
			t.Fatalf("cropped dimensions: %v", got.Bounds())
		}
		for _, p := range []image.Point{{0, 0}, {199, 89}, {0, 89}, {199, 0}} {
			r, _, blue, _ := got.At(p.X, p.Y).RGBA()
			if r <= blue {
				t.Fatalf("pixel %v lies outside selected quarter", p)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("missing draft")
	}
}

func TestComposePublishesProductReviewWithAllScores(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.OpenLinks("coolmarket://product/123")
	app.WaitFor("发布", time.Second)
	app.Press("发布")
	app.Press("发表点评")
	const publish = "id:compose-publish"
	app.WaitFor(publish, time.Second)
	app.Press("role:radio 总体评分 5星")
	app.Press("role:radio 续航 4星")
	if !app.Find(publish).Props.Disabled {
		t.Fatal("all item scores should be required")
	}
	app.Press("role:radio 影像 3星")
	app.ScrollIntoView("role:textbox 优点")
	app.Type("role:textbox 优点", "续航稳定")
	app.ScrollIntoView("role:switch 已购买")
	app.Press("role:switch 已购买")
	app.Press("role:button 关闭")
	app.FastForward(time.Second)
	app.Back()
	app.Press("role:button 发帖")
	app.Press("role:menuitem 草稿箱")
	app.WaitFor("role:button 测试手机", time.Second)
	app.Press("role:button 测试手机")
	app.Press(publish)
	select {
	case draft := <-b.posts:
		review := draft.Review
		if draft.Board.Kind != backend.LinkProduct || draft.Board.Param != "123" || review == nil ||
			review.Stars != 5 || !slices.Equal(review.Items, []int{4, 3}) || review.Good != "续航稳定" || !review.Owner {
			t.Fatalf("unexpected review draft: %+v %+v", draft, review)
		}
	case <-time.After(time.Second):
		t.Fatal("review draft was not submitted")
	}
}

func TestComposerInsertsSelectedUsersAndTopicInReply(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.OpenLinks("coolmarket://feed/1")
	app.WaitFor("role:button 写评论", time.Second)
	app.Press("role:button 写评论")
	app.Type("role:textbox 内容", "前文")
	app.Press("role:button @用户")
	if app.Find("role:textbox 内容").Focused {
		t.Fatal("opening the mention picker left the comment focused")
	}
	app.WaitFor("role:checkbox 测试关注", time.Second)
	app.Press("role:checkbox 测试关注")
	app.Type("role:textbox 搜索用户", "新联系人")
	app.Press("role:button 搜索用户")
	app.WaitFor("role:checkbox 新联系人", time.Second)
	if !app.Find("role:checkbox 测试关注").Props.Checked {
		t.Fatal("the same user lost its selection in search results")
	}
	app.Press("role:checkbox 新联系人")
	app.FindMounted("text:已选2人")
	if app.Find("role:textbox 内容").Focused {
		t.Fatal("checking users dismissed the picker")
	}
	app.Press("role:button 确定")
	if !app.Find("role:textbox 内容").Focused {
		t.Fatal("confirming the selection did not return focus to the comment")
	}
	app.Press("role:button 选择话题")
	if app.Find("role:textbox 内容").Focused {
		t.Fatal("opening the topic picker left the comment focused")
	}
	app.Type("role:textbox 搜索话题", "影像")
	app.Press("role:button 搜索话题")
	app.WaitFor("role:button 测试影像", time.Second)
	app.Press("role:button 测试影像")
	if !app.Find("role:textbox 内容").Focused {
		t.Fatal("choosing a search result did not return the focus to the comment")
	}
	app.Key("Backspace")
	app.Press("role:button 选择话题")
	app.Type("role:textbox 搜索话题", "影像")
	app.Press("role:button 搜索话题")
	app.WaitFor("role:button 测试影像", time.Second)
	app.Press("role:button 测试影像")
	pickComposerPictures(t, app, "first.png", "second.png")
	app.FastForward(time.Second)
	first := app.Find("role:button 查看第1张图片")
	start := first.WindowFrame().Origin
	size := first.Frame.Size
	drag := app.Touch("role:button 查看第1张图片", core.Point{X: size.Width / 2, Y: size.Height / 2})
	app.Advance(600 * time.Millisecond)
	drag.Move(core.Point{X: size.Width * 1.5, Y: size.Height * 1.5})
	if moved := first.WindowFrame().Origin; moved.X <= start.X || moved.Y != start.Y {
		t.Fatalf("dragged comment picture at %v, want horizontal movement from %v", moved, start)
	}
	drag.Lift()
	app.Press("评论选项")
	app.Press("同时转发")
	app.Press("role:button 发送")
	select {
	case draft := <-b.replies:
		if draft.Message != "前文 @测试关注 @新联系人 #测试影像#" || len(draft.Images) != 2 || !draft.Forward ||
			draft.Images[0].Name != "second.png" || draft.Images[1].Name != "first.png" {
			t.Fatalf("unexpected comment draft: %+v", draft)
		}
	case <-time.After(time.Second):
		t.Fatal("reply draft was not submitted")
	}
}

func TestPostSharePrefillsChatDraft(t *testing.T) {
	app, b := newEditorTestApp(t)
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	picture := server.URL + "/sample.png"
	b.feed.Kind, b.feed.Rating = backend.PostRating, &backend.FeedRating{Stars: 5}
	b.feed.Images = []backend.Image{{URL: picture, Width: 100, Height: 100}}
	b.feed.Blocks = []backend.Block{{Kind: backend.BlockImage, Image: b.feed.Images[0]}}
	app.OpenLinks("coolmarket://feed/1")
	app.WaitFor("role:button 转发", time.Second)
	app.Press("role:button 转发")
	app.Press("私信分享")
	app.WaitFor("role:button 测试联系人", time.Second)
	app.Type("role:textbox 搜索用户", "新联系人")
	app.Press("role:button 搜索用户")
	app.WaitFor("role:button 新联系人", time.Second)
	app.Press("role:button 新联系人")
	app.WaitFor("role:button 发送动态", time.Second)
	select {
	case <-b.sent:
		t.Fatal("choosing a recipient sent the post")
	default:
	}
	app.Press("role:button 发送动态")
	select {
	case draft := <-b.sent:
		if draft.SharedFeed == nil || draft.SharedFeed.ID != "1" || draft.SharedFeed.Picture != picture {
			t.Fatalf("shared post = %+v, want post 1 with its inline picture", draft.SharedFeed)
		}
	case <-time.After(time.Second):
		t.Fatal("post draft was not sent")
	}
}

func TestPostEditorEmojiPanelAnimatesAndTakesAndroidBack(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Size(390, 760), nsgotest.ManualFrames(),
		nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}))
	app.Press("role:button 发帖")
	app.Advance(time.Second)
	app.Press("role:menuitem 写图文")
	app.Advance(time.Second)
	panel := app.FindMounted("id:composer-emoji-panel")
	checkBetween := func() {
		t.Helper()
		app.Advance(50 * time.Millisecond)
		if h := panel.ShownFrame.Size.Height; h <= 0 || h >= 192 {
			t.Fatalf("emoji panel skipped its intermediate height: %g", h)
		}
		app.Advance(200 * time.Millisecond)
	}
	app.Press("role:button 表情")
	checkBetween()
	app.Back()
	checkBetween()
	if h := panel.ShownFrame.Size.Height; h != 0 {
		t.Fatalf("closed emoji panel height = %g", h)
	}
	app.Find("text:发布图文")
	app.Back()
	app.Advance(time.Second)
	app.WaitForGone("text:发布图文", time.Second)
}

func TestArticleSourceEmojiPickerInsertsTheToken(t *testing.T) {
	app, _ := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Press("label:Markdown")
	app.Press("role:button 表情")
	emoji := backend.EmojiChoices()[0].Text
	app.Press("role:button " + emoji)
	app.Find("id:rich-editor-content >> text:" + emoji)
}

func TestIPhoneDraftScannerReturnsToDrafts(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.Press("role:button 发帖")
	app.Press("role:menuitem 草稿箱")
	const importAction = "role:button 从桌面端导入"
	app.Press(importAction)
	app.Find("text:扫描草稿二维码")
	if shows(app, "role:dialog") {
		t.Fatal("the draft scanner is presented as a modal")
	}
	app.Back()
	app.Find("text:我的草稿箱")
	if shows(app, "text:扫描草稿二维码") {
		t.Fatal("the draft scanner remained visible after returning")
	}
	app.Press(importAction)
	app.Find("text:扫描草稿二维码")
}

func TestDraftCardOpensFromTimestampAndKeepsDeleteSeparate(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil }),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), nsgotest.Size(390, 760), nsgotest.PendingAlerts())
	settle(app)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Type("role:textbox 标题", "草稿行检查")
	app.Press("role:button 关闭")
	app.Press("role:button 发帖")
	app.Press("role:menuitem 草稿箱")
	const open = "role:button 草稿行检查"
	const metadata = "text:/^图文  [0-9]/"
	const remove = "role:button 删除草稿"
	app.WaitFor(open, time.Second)
	app.FastForward(time.Second)
	app.Hover(metadata)
	app.Settle()
	layer := func(selector string) *nsgotest.View {
		v := app.Find(selector)
		return v.Children[len(v.Children)-1]
	}
	if layer(open).Style.Opacity <= 0 || layer(open).Frame.Size != app.Find(open).Parent.Frame.Size {
		t.Fatalf("timestamp hover opacity=%g, layer=%+v, card=%+v", layer(open).Style.Opacity, layer(open).Frame, app.Find(open).Parent.Frame)
	}
	app.Hover(remove)
	app.Settle()
	if layer(open).Style.Opacity != 0 || layer(remove).Style.Opacity <= 0 {
		t.Fatal("hovering delete should highlight only the delete button")
	}
	app.PressAt(metadata, core.Point{X: 2, Y: 2})
	app.WaitFor("text:发布图文", time.Second)
	app.Press("role:button 关闭")
	app.FastForward(time.Second)
	app.Press(remove)
	if alerts := app.Alerts(); len(alerts) == 0 || alerts[len(alerts)-1].Title != "删除这篇草稿？" {
		t.Fatal("delete should open the draft confirmation")
	}
}

func TestComposeDraftRestoresMarkdownAndRemovesItAfterPublish(t *testing.T) {
	var storageDir string
	b := &editorTestBackend{fakeBackend: newFakeBackend(), posts: make(chan backend.FeedDraft, 1)}
	b.uid = "10"
	start := func() *nsgotest.App {
		app := nsgotest.Start(t, Root(func(dir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
			if storageDir != "" {
				err := os.CopyFS(filepath.Join(dir, "compose-drafts"), os.DirFS(filepath.Join(storageDir, "compose-drafts")))
				if err != nil {
					t.Fatal(err)
				}
			}
			storageDir = dir
			return b, nil
		}))
		settle(app)
		return app
	}
	app := start()
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.WaitFor("text:发布图文", time.Second)
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		return []core.PickedFile{{Name: "cover.png", MIME: "image/png", Data: data.Bytes(), Size: core.Size{Width: 2, Height: 3}}}
	}
	app.Press("role:button 选择封面")
	app.Type("role:textbox 标题", "草稿恢复检查")
	app.Press("role:radio Markdown")
	app.Type("label:Markdown正文", "## 标题\n\n**加粗**和~~删除线~~\n\n| A | B |\n| --- | --- |\n| C | D |")
	app.Press("role:button 关闭")
	app.Press("role:button 发帖")
	app.Press("role:menuitem 草稿箱")
	app.WaitFor("role:button 草稿恢复检查", time.Second)

	restored := start()
	restored.Press("role:button 发帖")
	restored.Press("role:menuitem 草稿箱")
	restored.Press("role:button 草稿恢复检查")
	restored.WaitFor("text:## 标题", time.Second)
	restored.Press("role:button 预览")
	restored.FindMounted("role:header 标题")
	restored.Press("label:图文预览 >> role:button 返回")
	restored.Press("id:compose-publish")
	select {
	case draft := <-b.posts:
		article := draft.Article
		if article == nil || article.Cover.Name != "cover.png" || len(article.Body) != 1 {
			t.Fatalf("unexpected article: %+v", article)
		}
		for _, markup := range []string{"## 标题", "**加粗**", "~~删除线~~", "| --- | --- |"} {
			if !strings.Contains(article.Body[0].Text, markup) {
				t.Errorf("missing %q in %s", markup, article.Body[0].Text)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("restored draft was not submitted")
	}
	restored.Back()
	restored.WaitFor("text:还没有草稿", time.Second)
}

func TestArticleMarkdownKeepsFormattingAroundAttachments(t *testing.T) {
	source := "    indented code\n\n[链接][site]\n\n![正文附件](" + articleImagePrefix + "1)\n\n" +
		"[另一个链接][site]\n\n```md\n![](" + articleImagePrefix + "2)\n```\n\n[site]: https://example.org"
	parts := splitArticleMarkdown(source)
	if len(parts) != 3 || parts[1].image != "1" || parts[1].caption != "正文附件" {
		t.Fatalf("unexpected article parts: %+v", parts)
	}
	if !strings.HasPrefix(parts[0].text, "    indented code") || !strings.Contains(parts[0].text, "[site]:") ||
		!strings.Contains(parts[2].text, "![]("+articleImagePrefix+"2)") || containsNestedArticleImage(parts[2].text) {
		t.Fatalf("unexpected Markdown around the attachment: %+v", parts)
	}
}

func TestArticleImageCaptionRoundTripsThroughMarkdown(t *testing.T) {
	const caption = "a[b]c \\path a*b*c _x_ `code` &amp;"
	source := articleImageMarkdown(articleImagePrefix+"1", caption)
	parts := splitArticleMarkdown(source)
	if len(parts) != 1 || parts[0].image != "1" || parts[0].caption != caption {
		t.Fatalf("Markdown changed the image caption: %+v", parts)
	}
	session, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: richeditor.StarterKit(richeditor.StarterOptions{})})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := richeditor.ParseMarkdown(session.State().Schema, source)
	if err != nil {
		t.Fatal(err)
	}
	if got := restoreArticleCaptions(doc, source).FirstChild().AttrStr("alt"); got != caption {
		t.Fatalf("rich editor caption = %q, want %q", got, caption)
	}
}

func TestComposeDraftFlushesWhenDesktopRequestsQuit(t *testing.T) {
	var dataDir string
	app := nsgotest.Start(t, Root(func(dir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dataDir = dir
		b := newFakeBackend()
		b.uid = "10"
		return b, nil
	}), nsgotest.Environment(core.Environment{OS: core.OSWindows}))
	settle(app)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 发动态")
	app.Press("role:radio 九宫格")
	app.Type("label:正文", "退出前保存的动态")
	app.RequestQuit(false)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for {
		drafts, _ := filepath.Glob(filepath.Join(dataDir, "compose-drafts", "*", "*", "draft.json"))
		if len(drafts) == 1 {
			data, err := os.ReadFile(drafts[0])
			if err != nil || !bytes.Contains(data, []byte("退出前保存的动态")) {
				t.Fatalf("unexpected saved draft: %s, %v", data, err)
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("quit did not save the draft")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestComposeTopicsAndInlineAttachments(t *testing.T) {
	editor := newPostTextEditor()
	editor.TypeText("🙂 ", nil)
	for _, tag := range []string{"谷歌相机", "Pixel 9", "摄影"} {
		if !toggleComposeTopic(editor, tag) {
			t.Fatal(tag)
		}
	}
	if toggleComposeTopic(editor, "第四个") {
		t.Fatal("accepted fourth topic")
	}
	if !editor.HandleKey("Backspace") || len(composeTopicRanges(editor.State().Doc)) != 2 {
		t.Fatal(editor.Text())
	}
	toggleComposeTopic(editor, "谷歌相机")
	if got := strings.TrimSpace(editor.Text()); got != "🙂 #Pixel 9#" {
		t.Fatal(got)
	}
	app, b := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 发动态")
	app.Press("role:button 更多")
	app.Press("role:button 添加链接")
	app.Type("role:textbox 链接地址", "https://example.org/a")
	app.Press("role:dialog >> role:button 添加")
	app.WaitFor("text:链接标题", time.Second)
	if !app.Find("id:compose-publish").Props.Disabled {
		t.Fatal("the server requires a message for a link card")
	}
	app.Type("label:正文", "附链接的动态")
	app.Press("role:button 更多")
	app.Press("role:button 内容声明")
	app.Press("role:radio 内容转载")
	app.Press("role:button 完成")
	app.Press("id:compose-publish")
	select {
	case draft := <-b.posts:
		if draft.OriginalType != 3 || draft.Link.URL != "https://example.org/a" || draft.Video.URL != "" || !draft.BigCover || draft.Message != "附链接的动态" {
			t.Fatal(draft)
		}
	case <-time.After(time.Second):
		t.Fatal("missing submission")
	}
}

func TestComposerTagsDeleteOnlyMenuEntries(t *testing.T) {
	editor := newPostTextEditor()
	editor.TypeText("🙂前文", nil)
	insertComposerTags(editor, "mention", "@测试关注")
	if got := editor.Text(); got != "🙂前文 @测试关注 " {
		t.Fatalf("inserting a mention after text: %q", got)
	}
	if !editor.HandleKey("Backspace") || editor.Text() != "🙂前文" {
		t.Fatalf("deleting a selected mention: %q", editor.Text())
	}
	editor.TypeText(" @测试关注", nil)
	editor.HandleKey("Backspace")
	if got := editor.Text(); got != "🙂前文 @测试关" {
		t.Fatalf("deleting from a typed mention: %q", got)
	}

	editor.Paste(" #测试影像#", "")
	editor.HandleKey("Backspace")
	if got := editor.Text(); got != "🙂前文 @测试关 #测试影像" {
		t.Fatalf("deleting from a pasted topic: %q", got)
	}

	editor = newPostTextEditor()
	editor.TypeText("前文 光标 后文", nil)
	state := editor.State()
	editor.Dispatch(state.Tr().SetSelection(richeditor.TextSelectionAt(state.Doc, 4, 6)))
	insertComposerTags(editor, "topic", "#测试影像#")
	if got := editor.Text(); got != "前文 #测试影像# 后文" {
		t.Fatalf("replacing a selection with existing separators: %q", got)
	}
	editor.HandleKey("Backspace")
	if got := editor.Text(); got != "前文 后文" {
		t.Fatalf("deleting the selected topic between words: %q", got)
	}
}

func TestArticleMarkdownKeepsChineseTextReadable(t *testing.T) {
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := newArticleComposer(&App{cx: cx}, cx)
		schema := a.editor.State().Schema
		p := schema.Nodes["paragraph"].Create(nil, richeditor.FragmentFrom(
			schema.Text(" 这是一个"),
			schema.Text("“重点”", schema.Mark("bold", nil)),
			schema.Text("测试，"),
			schema.Text("你好！", schema.Mark("italic", nil)),
			schema.Text("世界 "),
			schema.Text("&#19990;", schema.Mark("code", nil)),
			schema.Text("  "),
		), nil)
		a.editor.SetContent(schema.TopNode.Create(nil, richeditor.FragmentFrom(p), nil))
		const want = "这是一个**“重点”**测试，*你好！*世界 `&#19990;`"
		draft, err := a.draft()
		if err != nil {
			t.Fatal(err)
		}
		if got := draft.Body[0].Text; got != want {
			t.Errorf("published Markdown = %q, want %q", got, want)
		}
		if err := a.changeMode(true); err != nil {
			t.Fatal(err)
		}
		if got := a.sourceText(); got != want {
			t.Errorf("Markdown source = %q, want %q", got, want)
		}
		// Editing the source forces a fresh parse instead of reusing the visual document.
		a.setSource(want + "\n\n补充内容")
		if err := a.changeMode(false); err != nil {
			t.Fatal(err)
		}
		first := a.editor.State().Doc.FirstChild()
		if first.ChildCount() != 6 || !first.Child(1).Eq(p.Child(1)) || !first.Child(3).Eq(p.Child(3)) || !first.Child(5).Eq(p.Child(5)) {
			t.Errorf("formatting after editing Markdown: %s", a.editor.JSON())
		}
		return core.Group{}
	})
}

func TestArticleMarkdownAcrossMarkBoundaries(t *testing.T) {
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := newArticleComposer(&App{cx: cx}, cx)
		schema := a.editor.State().Schema
		bold := schema.Mark("bold", nil)
		p := schema.Nodes["paragraph"].Create(nil, richeditor.FragmentFrom(
			schema.Text(" ", bold), schema.Text(` 前文 \个`),
			schema.Text("“重点”", bold),
			schema.Text(" 结尾 "), schema.Text(" ", bold),
		), nil)
		a.editor.SetContent(schema.TopNode.Create(nil, richeditor.FragmentFrom(p), nil))
		if err := a.changeMode(true); err != nil {
			t.Fatal(err)
		}
		if got, want := a.sourceText(), `前文 \\个**“重点”** 结尾`; got != want {
			t.Fatalf("Markdown source = %q, want %q", got, want)
		}
		return core.Group{}
	})
}

func TestArticleMarkdownSlashesBeforeEmphasis(t *testing.T) {
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		schema := newArticleComposer(&App{cx: cx}, cx).editor.State().Schema
		for _, n := range []int{1, 2, 3, 4} {
			source := strings.Repeat("\\", n) + "中**“重点”**"
			doc, err := parseArticleMarkdown(schema, source)
			if err != nil {
				t.Fatal(err)
			}
			p := doc.FirstChild()
			want := strings.Repeat("\\", (n+1)/2) + "中"
			if p.ChildCount() != 2 || p.Child(0).Text != want || !p.Child(1).Eq(schema.Text("“重点”", schema.Mark("bold", nil))) {
				t.Errorf("parsed %q as %q", source, p.TextContent())
			}
			again, err := parseArticleMarkdown(schema, writeArticleMarkdown(doc))
			if err != nil || !again.Eq(doc) {
				t.Errorf("round trip changed %q: %v", source, err)
			}
		}
		return core.Group{}
	})
}

func TestArticleMarkdownEmphasisKeepsReferenceLinks(t *testing.T) {
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		schema := newArticleComposer(&App{cx: cx}, cx).editor.State().Schema
		for _, label := range []string{"中**重点**", "\\中**“重点”**文", "中**“重点”**\\]"} {
			for _, suffix := range []string{"", "[]", "[" + label + "]"} {
				source := "[" + label + "]" + suffix + " 后文\n\n[" + label + "]: https://example.org"
				doc, err := parseArticleMarkdown(schema, source)
				if err != nil {
					t.Fatal(err)
				}
				first := doc.FirstChild()
				link := schema.Marks["link"].IsInSet(first.FirstChild().Marks)
				if link == nil || link.Attrs["href"] != "https://example.org" || schema.Marks["bold"].IsInSet(first.Child(1).Marks) == nil || first.LastChild().Text != " 后文" {
					t.Errorf("reference lost in %q: %q", source, writeArticleMarkdown(doc))
				}
			}
		}
		const refs = "![图**一**][] [中**文**] [中**文**][] [外**链**](https://example.org/other)\n\n" +
			"[图**一**]: https://example.org/p.png\n[中**文**]: https://example.org/post"
		const inline = "![图**一**](https://example.org/p.png) [中**文**](https://example.org/post) " +
			"[中**文**](https://example.org/post) [外**链**](https://example.org/other)"
		got, err := parseArticleMarkdown(schema, refs)
		if err != nil {
			t.Fatal(err)
		}
		want, err := parseArticleMarkdown(schema, inline)
		if err != nil || !got.Eq(want) {
			t.Errorf("mixed references: %q, want inline links and image, error %v", writeArticleMarkdown(got), err)
		}
		return core.Group{}
	})
}

func TestArticleBlankParagraphBeforePicture(t *testing.T) {
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := newArticleComposer(&App{cx: cx}, cx)
		a.editor.TypeText(" ", nil)
		src := a.addPhoto(backend.UploadImage{Name: "cover.png"})
		a.editor.RunNamed("setImage", richeditor.Attrs{"src": src})
		draft, err := a.draft()
		if err != nil {
			t.Fatal(err)
		}
		if len(draft.Body) != 1 || draft.Body[0].Image == nil {
			t.Fatalf("expected only the picture, got %+v", draft.Body)
		}
		if err := a.changeMode(true); err != nil {
			t.Fatal(err)
		}
		if got := a.sourceText(); got != articleImageMarkdown(src, "") {
			t.Fatalf("Markdown source: %q", got)
		}
		return core.Group{}
	})
}

func TestArticlePickerTagSurvivesMarkdownAndDraft(t *testing.T) {
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := newArticleComposer(&App{cx: cx}, cx)
		a.editor.TypeText("🙂前文 @测试关注", nil)
		insertComposerTags(a.editor, "mention", "@测试关注")
		if err := a.changeMode(true); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(a.sourceText()); got != "🙂前文 @测试关注 @测试关注" {
			t.Fatalf("Markdown source: %q", got)
		}
		source := a.source.State()
		a.source.Dispatch(source.Tr().SetSelection(richeditor.SelectionAtEnd(source.Doc)))
		insertComposerTags(a.source, "topic", "#测试影像#")

		restored := newArticleComposer(&App{cx: cx}, cx)
		restored.editor.SetContent(a.editor.State().Doc)
		if err := restored.restoreState(t.TempDir(), a.saveState()); err != nil {
			t.Fatal(err)
		}
		if err := restored.changeMode(false); err != nil {
			t.Fatal(err)
		}
		visual := restored.editor
		if got := strings.TrimSpace(visual.Text()); got != "🙂前文 @测试关注 @测试关注 #测试影像#" {
			t.Fatalf("restored editor text: %q", got)
		}
		state := visual.State()
		visual.Dispatch(state.Tr().SetSelection(richeditor.SelectionAtEnd(state.Doc)))
		visual.HandleKey("Backspace")
		if got := strings.TrimSpace(visual.Text()); got != "🙂前文 @测试关注 @测试关注" {
			t.Fatalf("deleting the restored topic: %q", got)
		}
		visual.HandleKey("Backspace")
		if got := strings.TrimSpace(visual.Text()); got != "🙂前文 @测试关注" {
			t.Fatalf("deleting the restored mention: %q", got)
		}
		visual.HandleKey("Backspace")
		if got := visual.Text(); got != "🙂前文 @测试关" {
			t.Fatalf("deleting from the typed mention: %q", got)
		}
		return nil
	})
}

func TestArticleDetectsTrailingTopicsBeyondPickerLimit(t *testing.T) {
	app, _ := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Press("role:radio Markdown")
	body := "正文中的 #引用话题# 只是举例。🙂#Eta# #AI兴趣小组##薅羊毛小分队#\n\n#第四个话题# #Eta# #第五个话题#"
	app.Type("label:Markdown正文", body)

	checkTopics := func() {
		t.Helper()
		for _, name := range []string{"Eta", "AI兴趣小组", "薅羊毛小分队", "第四个话题", "第五个话题"} {
			chips := app.QueryMounted("role:button #" + name)
			if len(chips) != 1 || !chips[0].Props.Selected {
				t.Fatalf("expected one selected chip for %s, got %d", name, len(chips))
			}
		}
		if len(app.QueryMounted("role:button #引用话题")) != 0 {
			t.Fatal("a topic inside a sentence appeared as a trailing topic")
		}
	}
	checkTopics()
	app.Press("role:radio 可视编辑")
	checkTopics()
	app.Press("role:button #第四个话题")
	if len(app.QueryMounted("role:button #第四个话题")) != 0 {
		t.Fatal("removed topic still appears as selected")
	}
	app.Press("role:radio Markdown")
	if len(app.QueryMounted("id:rich-editor-content >> text:#第四个话题#")) != 0 {
		t.Fatal("the removed topic remains in Markdown")
	}
	app.FindMounted("id:rich-editor-content >> text:#第五个话题#")
	app.Type("label:Markdown正文", "\n\n```\n#代码中的话题#")
	if len(app.QueryMounted("role:button #代码中的话题")) != 0 {
		t.Fatal("a tag inside a Markdown code fence appeared as a topic")
	}
}

func TestArticleToolRowsShareAvailableWidth(t *testing.T) {
	const heading = "role:button /^标题$/"
	const table = "role:button /^表格$/"
	const topic = "role:button #推荐话题"
	for _, tc := range []struct {
		name string
		os   core.OS
	}{
		{"plain", core.OSWindows}, {"glass", core.OSMacOS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := newEditorTestApp(t, nsgotest.Size(1440, 760), nsgotest.Environment(core.Environment{
				OS: tc.os, Idiom: core.IdiomDesktop, OSVersion: core.OSVersion{Major: 27},
			}))
			app.Press("role:button 发帖")
			app.Press("role:menuitem 写图文")
			app.FastForward(time.Second)
			app.Type("label:图文正文", "#相机#")
			scrollFrame := func(selector string) core.Bounds {
				t.Helper()
				for view := app.Find(selector); view != nil; view = view.Parent {
					if view.Kind == nsgotest.KindScroll && view.Scroll.Horizontal {
						return view.WindowFrame()
					}
				}
				t.Fatalf("no horizontal scroll view for %s", selector)
				return core.Bounds{}
			}
			checkRows := func() core.Bounds {
				t.Helper()
				formats, topics := scrollFrame(heading), scrollFrame(topic)
				if formats.Origin.X != topics.Origin.X || formats.Size.Width != topics.Size.Width {
					t.Fatalf("format viewport %v, topic viewport %v", formats, topics)
				}
				first, last := app.Find("role:button #相机").WindowFrame(), app.Find(topic).WindowFrame()
				left := first.Origin.X - topics.Origin.X
				right := topics.Origin.X + topics.Size.Width - last.Origin.X - last.Size.Width
				if left <= 0 || absPoints(left-right) > 1 {
					t.Fatalf("topic group margins = %g, %g", left, right)
				}
				return formats
			}
			wide := checkRows()
			if tc.os == core.OSMacOS {
				dock := app.Find("id:compose-tools").WindowFrame()
				if wide.Size.Width != dock.Size.Width || wide.Size.Width >= app.Find("id:compose-form").Frame.Size.Width {
					t.Fatalf("format viewport %v, dock %v", wide, dock)
				}
			} else {
				if pane := app.Find("id:compose-form").WindowFrame(); wide.Size.Width != pane.Size.Width {
					t.Fatalf("format viewport %v, editor pane %v", wide, pane)
				}
				first, last := app.Find(heading).WindowFrame(), app.Find(table).WindowFrame()
				left := first.Origin.X - wide.Origin.X
				right := wide.Origin.X + wide.Size.Width - last.Origin.X - last.Size.Width
				if left <= 0 || absPoints(left-right) > 1 {
					t.Fatalf("format group margins = %g, %g", left, right)
				}
			}
			app.Resize(360, 760)
			app.FastForward(time.Second)
			narrow := checkRows()
			if first := app.Find(heading).WindowFrame(); first.Origin.X != narrow.Origin.X+12 {
				t.Fatalf("first format at %g in %v", first.Origin.X, narrow)
			}
			app.Type("label:图文正文", " #摄影记录与器材分享# #城市风光摄影作品交流# #镜头使用心得#")
			app.Scroll("role:button #相机", 1000)
			lastTopic := app.Find(topic).WindowFrame()
			if right := narrow.Origin.X + narrow.Size.Width - lastTopic.Origin.X - lastTopic.Size.Width; absPoints(right-12) > 1 {
				t.Fatalf("last topic has %g trailing space", right)
			}
			app.Scroll(heading, 1000)
			last := app.Find(table).WindowFrame()
			if right := narrow.Origin.X + narrow.Size.Width - last.Origin.X - last.Size.Width; absPoints(right-12) > 1 {
				t.Fatalf("last format has %g trailing space", right)
			}
			app.Press("role:button 全屏编辑")
			app.FastForward(time.Second)
			if full := scrollFrame(table); full.Size.Width != narrow.Size.Width || app.Exists(topic) {
				t.Fatalf("fullscreen format viewport %v, before fullscreen %v", full, narrow)
			}
		})
	}
}

func TestComposeFieldFollowsWrappedText(t *testing.T) {
	app, _ := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 发动态")
	app.FastForward(time.Second)
	before := app.Find("label:正文 >> id:rich-editor-content").Frame.Size.Height
	app.Type("role:textbox 正文", strings.Repeat("测试正文随换行增长。\n", 16))
	app.FastForward(time.Second)
	after := app.FindMounted("label:正文 >> id:rich-editor-content").Frame.Size.Height
	if after <= before {
		t.Fatalf("editor height %v -> %v", before, after)
	}
}

func TestArticleKeyboardRevealsCurrentLine(t *testing.T) {
	app, _ := newEditorTestApp(t)
	env := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}
	app.SetEnvironment(env)
	app.Resize(390, 760)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.FastForward(time.Second)
	for _, field := range []string{"图文正文", "Markdown正文"} {
		if field == "Markdown正文" {
			app.Press("role:radio Markdown")
		}
		input := "role:textbox " + field
		app.Focus(input)
		app.Type(input, "正在编辑的段落")
		env.KeyboardHeight = 310
		app.SetEnvironment(env)
		checkCaret := func() {
			form := app.FindMounted("id:compose-form").Bounds()
			caret := app.FindMounted("id:rich-editor-caret").Bounds()
			if caret.Size.Height == 0 || caret.Origin.Y < form.Origin.Y || caret.Origin.Y+caret.Size.Height > form.Origin.Y+form.Size.Height {
				t.Fatalf("%s caret %v outside visible form %v", field, caret, form)
			}
		}
		checkCaret()
		app.Type(input, strings.Repeat("\n新增一段正文", 15))
		checkCaret()
		app.Key("enter")
		checkCaret()
		app.Type(input, strings.Repeat("连续输入并自动折行", 12))
		checkCaret()
		env.KeyboardHeight = 0
		app.SetEnvironment(env)
	}
}

func TestArticleFollowsCaretWithoutSoftwareKeyboard(t *testing.T) {
	for _, platform := range []struct {
		name  string
		os    core.OS
		idiom core.Idiom
	}{
		{"macOS", core.OSMacOS, core.IdiomDesktop},
		{"Windows", core.OSWindows, core.IdiomDesktop},
		{"iOS", core.OSIOS, core.IdiomPhone},
		{"Android", core.OSAndroid, core.IdiomPhone},
	} {
		t.Run(platform.name, func(t *testing.T) {
			app, _ := newEditorTestApp(t, nsgotest.Size(390, 575),
				nsgotest.Environment(core.Environment{OS: platform.os, Idiom: platform.idiom}))
			app.Press("role:button 发帖")
			app.Press("role:menuitem 写图文")
			app.FastForward(time.Second)
			checkCaret := func(scroll string) {
				t.Helper()
				form := app.FindMounted(scroll).Bounds()
				caret := app.FindMounted("id:rich-editor-caret").Bounds()
				if caret.Size.Height == 0 || caret.Origin.Y < form.Origin.Y || caret.Origin.Y+caret.Size.Height > form.Origin.Y+form.Size.Height {
					t.Fatalf("caret %v outside %s %v", caret, scroll, form)
				}
			}
			const lines = "Line\n"
			app.Type("role:textbox 图文正文", strings.Repeat(lines, 22)+"End of article")
			app.Key("enter")
			checkCaret("id:compose-form")

			app.Scroll("id:compose-form", -10000)
			app.Press("role:button 全屏编辑")
			app.FastForward(pageMotion + nativePageMotion)
			app.Press("role:radio Markdown")
			form := app.FindMounted("id:fullscreen-body").Bounds()
			line := app.FindMounted("id:fullscreen-body >> id:rich-editor-content >> text:End of article").Bounds()
			if line.Origin.Y < form.Origin.Y || line.Origin.Y+line.Size.Height > form.Origin.Y+form.Size.Height {
				t.Fatalf("converted Markdown did not show the current line: %v outside %v", line, form)
			}
			app.Type("role:textbox Markdown正文", strings.Repeat("word ", 34))
			app.Key("enter")
			checkCaret("id:fullscreen-body")
		})
	}
}

func TestFullscreenKeyboardKeepsSelectedLine(t *testing.T) {
	app, _ := newEditorTestApp(t)
	env := core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}
	app.SetEnvironment(env)
	app.Resize(390, 760)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Press("role:button 全屏编辑")
	app.FastForward(time.Second)
	app.Type("role:textbox 图文正文", strings.Repeat("一行正文\n", 18)+"当前行\n下一行")
	app.Press("id:rich-editor-content >> text:当前行")
	env.KeyboardHeight = 310
	app.SetEnvironment(env)
	visible := app.FindMounted("id:fullscreen-body").Bounds()
	caret := app.FindMounted("id:rich-editor-caret").Bounds()
	if caret.Size.Height == 0 || caret.Origin.Y < visible.Origin.Y || caret.Origin.Y+caret.Size.Height > visible.Origin.Y+visible.Size.Height {
		t.Fatalf("caret %v outside fullscreen editor %v", caret, visible)
	}
}
