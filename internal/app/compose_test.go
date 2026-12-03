package app

import (
	"bytes"
	"context"
	"image"
	"image/png"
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

func (b *editorTestBackend) UserConnections(context.Context, string, backend.UserConnectionKind, int) (backend.UserConnectionPage, error) {
	return backend.UserConnectionPage{Users: []backend.UserConnection{{Author: backend.Author{ID: "12", Name: "测试关注"}}}}, nil
}

func (b *editorTestBackend) Search(ctx context.Context, q backend.SearchQuery) (backend.SearchPage, error) {
	if q.Kind == backend.SearchTopics && q.Keyword == "影像" {
		return backend.SearchPage{Entries: []backend.PageEntry{{Kind: backend.EntryLink, ID: "topic:测试影像", Title: "测试影像"}}}, nil
	}
	if q.Kind == backend.SearchUsers && q.Keyword == "新联系人" {
		return backend.SearchPage{Entries: []backend.PageEntry{{Kind: backend.EntryLink, ID: "user:16", Title: "新联系人"}}}, nil
	}
	return b.fakeBackend.Search(ctx, q)
}

func (b *editorTestBackend) SearchComposerTopics(ctx context.Context, keyword string, page int) (backend.SearchPage, error) {
	return b.Search(ctx, backend.SearchQuery{Kind: backend.SearchTopics, Keyword: keyword, Page: page})
}

func (b *editorTestBackend) Topic(_ context.Context, _, product string) (backend.TopicDetail, error) {
	return backend.TopicDetail{ID: product, Title: "测试手机", RatingItems: []string{"续航", "影像"}}, nil
}

func (b *editorTestBackend) Conversations(context.Context, int) (backend.ConversationPage, error) {
	return backend.ConversationPage{Items: []backend.Conversation{{UID: "12", Ukey: "10_12", Title: "测试联系人"}}}, nil
}

func (b *editorTestBackend) SendMessage(_ context.Context, _ string, draft backend.MessageDraft) error {
	b.sent <- draft
	return nil
}

func newEditorTestApp(t *testing.T) (*nsgotest.App, *editorTestBackend) {
	t.Helper()
	b := &editorTestBackend{fakeBackend: newFakeBackend(), posts: make(chan backend.FeedDraft, 1),
		replies: make(chan backend.ReplyDraft, 1), sent: make(chan backend.MessageDraft, 1)}
	b.uid = "10"
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil }), nsgotest.PendingAlerts())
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
	app.Find("role:button 第2张图片")
}

func TestComposePublishesPicturesInSelectedOrderAndKeepsEmoji(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 发动态")
	app.WaitFor("role:radio 大封面", time.Second)
	pickComposerPictures(t, app, "first.png", "second.png", "third.png", "fourth.png")
	app.FastForward(time.Second)
	const first, second = "role:button 第1张图片", "role:button 第2张图片"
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
	third := app.Find("role:button 第3张图片").WindowFrame().Origin
	fourth := app.Find("role:button 第4张图片")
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
	gridFirst, gridLast := app.Find(first).WindowFrame(), app.Find("role:button 第4张图片").WindowFrame()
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
	app.Press("role:button 谁可以看")
	app.Press("role:radio 仅自己可见")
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
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	name := "cover.png"
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		return []core.PickedFile{{Name: name, MIME: "image/png", Data: data.Bytes(), Size: core.Size{Width: 2, Height: 3}}}
	}
	app.Press("role:button 选择封面")
	app.Type("role:textbox 标题", "图文标题")
	app.Press("role:button 粗体")
	app.Type("label:图文正文", "正文段落")
	name = "inline.png"
	app.Press("role:button 插入正文图片")
	app.WaitFor("role:button 编辑图片说明", time.Second)
	app.Press("role:button 编辑图片说明")
	app.Type("role:textbox 图片说明", "图片说明文字")
	app.Press("role:button 保存")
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

func TestComposerInsertsSelectedUserAndTopicInReply(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.OpenLinks("coolmarket://feed/1")
	app.WaitFor("role:button 写评论", time.Second)
	app.Press("role:button 写评论")
	app.Press("role:button @用户")
	app.WaitFor("role:button 测试关注", time.Second)
	app.Press("role:button 测试关注")
	app.Press("role:button 选择话题")
	app.Type("role:textbox 搜索话题", "影像")
	app.Press("role:button 搜索话题")
	app.WaitFor("role:button 测试影像", time.Second)
	app.Press("role:button 测试影像")
	pickComposerPictures(t, app, "first.png", "second.png")
	app.FastForward(time.Second)
	first := app.Find("role:button 第1张图片")
	start := first.WindowFrame().Origin
	size := first.Frame.Size
	drag := app.Touch("role:button 第1张图片", core.Point{X: size.Width / 2, Y: size.Height / 2})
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
		if draft.Message != "@测试关注 #测试影像#" || len(draft.Images) != 2 || !draft.Forward ||
			draft.Images[0].Name != "second.png" || draft.Images[1].Name != "first.png" {
			t.Fatalf("unexpected comment draft: %+v", draft)
		}
	case <-time.After(time.Second):
		t.Fatal("reply draft was not submitted")
	}
}

func TestPostSharePrefillsChatDraft(t *testing.T) {
	app, b := newEditorTestApp(t)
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
		if draft.SharedFeed == nil || draft.SharedFeed.ID != "1" {
			t.Fatalf("sent draft has the wrong post: %+v", draft)
		}
	case <-time.After(time.Second):
		t.Fatal("post draft was not sent")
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
	restored.Press("role:button 关闭预览")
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
