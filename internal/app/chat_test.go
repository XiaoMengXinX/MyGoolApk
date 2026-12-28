package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type chatTestBackend struct {
	*fakeBackend
	sent chan backend.MessageDraft
}

func (b *chatTestBackend) Conversations(context.Context, int, backend.ListCursor) (backend.ConversationPage, error) {
	return backend.ConversationPage{Items: []backend.Conversation{{Ukey: "thread", UID: "12", Title: "酷友", Unread: 1}}}, nil
}

func (b *chatTestBackend) Chat(context.Context, backend.ChatQuery) (backend.ChatPage, error) {
	text, rich := backend.RichTextFromAPI("你好[滑稽]")
	return backend.ChatPage{Items: []backend.ChatMessage{{
		ID: "11", Author: backend.Author{ID: "12", Name: "酷友"}, Text: text, Rich: rich,
	}}, Read: true}, nil
}

func (b *chatTestBackend) SendMessage(_ context.Context, _ string, draft backend.MessageDraft) error {
	b.sent <- draft
	return nil
}

func openTestChat(app *nsgotest.App) {
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 消息")
	settle(app)
	app.Press("role:button 私信")
	settle(app)
	app.Press("text:酷友")
	settle(app)
}

func TestAndroidBackClosesChatPanelThenConversation(t *testing.T) {
	b := &chatTestBackend{fakeBackend: newFakeBackend()}
	b.uid = "10"
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil }),
		nsgotest.Environment(core.Environment{OS: core.OSAndroid, OSVersion: core.OSVersion{Major: 34}, Idiom: core.IdiomPhone}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 偏好设置")
	app.Press("role:switch 预测式返回手势")
	app.Back()
	app.Back()
	openTestChat(app)
	app.Press("role:button 表情")
	emoji := "role:button " + backend.EmojiChoices()[0].Text
	app.Find(emoji)
	app.Back()
	app.WaitForGone(emoji, time.Second)
	app.Find("role:button 表情")
	app.Back()
	app.WaitForGone("role:button 表情", time.Second)
	app.Find("text:酷友")
}

type profileChatBackend struct {
	*fakeBackend
	keys chan string
}

func (b *profileChatBackend) Chat(_ context.Context, q backend.ChatQuery) (backend.ChatPage, error) {
	b.keys <- q.Ukey
	return backend.ChatPage{}, nil
}

func TestProfileOpensPrivateChat(t *testing.T) {
	b := &profileChatBackend{fakeBackend: newFakeBackend(), keys: make(chan string, 1)}
	b.uid = "10"
	app := start(t, b)
	app.OpenLinks("https://www.coolapk.com/u/9")
	app.WaitFor("role:button 私信", time.Second)
	app.Press("role:button 私信")
	app.WaitFor("text:暂无消息", time.Second)
	if !shows(app, "role:button 表情") {
		t.Fatal("empty chat did not show the composer")
	}
	if key := <-b.keys; key != "9_10" {
		t.Fatalf("chat key = %q, want 9_10", key)
	}
}

func TestChatKeepsTextDraftWhileSendingPhoto(t *testing.T) {
	b := &chatTestBackend{fakeBackend: newFakeBackend(), sent: make(chan backend.MessageDraft, 1)}
	b.uid = "10"
	app := start(t, b)
	openTestChat(app)

	app.Press("id:rich-editor-content")
	app.Type("role:textbox", "甲😀乙")
	app.Key("left")
	app.Key("shift+left")
	app.Press("role:button 表情")
	if app.Find("role:textbox 私信").Focused {
		t.Fatal("opening the emoji picker left the chat editor focused")
	}
	emoji := backend.EmojiChoices()[0].Text
	app.Press("role:button " + emoji)
	app.Press("role:button 表情")
	if !app.Find("role:textbox 私信").Focused {
		t.Fatal("closing the emoji picker did not return focus to the chat editor")
	}

	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		return []core.PickedFile{{Name: "photo.png", MIME: "image/png", Data: data.Bytes(), Size: core.Size{Width: 2, Height: 3}}}
	}
	app.Press("role:button 更多私信操作")
	if app.Find("role:textbox 私信").Focused {
		t.Fatal("opening chat attachments left the chat editor focused")
	}
	app.WaitForGone("role:button "+emoji, time.Second)
	app.FastForward(chatPanelMotion.Duration)
	app.Press("role:button 选图片")
	app.Find("text:已选图片")
	select {
	case <-b.sent:
		t.Fatal("picking a photo sent it before the user pressed Send")
	default:
	}
	app.Press("role:button 发送图片")
	select {
	case draft := <-b.sent:
		if draft.Text != "" || draft.Image == nil || !bytes.Equal(draft.Image.Data, data.Bytes()) {
			t.Fatalf("unexpected draft: text=%q, image selected=%t", draft.Text, draft.Image != nil)
		}
	case <-time.After(time.Second):
		t.Fatal("the selected photo did not reach the backend")
	}
	app.WaitForGone("text:已选图片", time.Second)
	app.Press("role:button 发送")
	select {
	case draft := <-b.sent:
		if draft.Text != "甲"+emoji+"乙" || draft.Image != nil {
			t.Fatalf("text draft was lost or changed: %q", draft.Text)
		}
	case <-time.After(time.Second):
		t.Fatal("the text draft did not reach the backend")
	}
}

func TestChatBackspaceDeletesTextAndInlineEmoji(t *testing.T) {
	editor := newChatEditor()
	editor.TypeText("甲👩‍💻", nil)
	editor.HandleKey("Backspace")
	if got := editor.Text(); got != "甲" {
		t.Fatalf("after deleting a grapheme: %q", got)
	}
	state := editor.State()
	emoji := state.Schema.Nodes["emoji"].Create(richeditor.Attrs{"name": "huaji", "token": "[滑稽]"}, nil, nil)
	editor.Dispatch(state.Tr().ReplaceSelectionWith(emoji, false))
	editor.HandleKey("Backspace")
	if got := editor.Text(); got != "甲" {
		t.Fatalf("after deleting an inline emoji: %q", got)
	}
	editor.HandleKey("Backspace")
	if got := editor.Text(); got != "" {
		t.Fatalf("after deleting the last character: %q", got)
	}
}

type pollingChatBackend struct {
	*chatTestBackend
	cursors chan string
}

func (b *pollingChatBackend) Chat(ctx context.Context, q backend.ChatQuery) (backend.ChatPage, error) {
	if q.Newest == "" {
		return b.chatTestBackend.Chat(ctx, q)
	}
	b.cursors <- q.Newest
	if q.Newest == "11" {
		return backend.ChatPage{Items: []backend.ChatMessage{{ID: "12", Text: "新私信"}}, Read: true}, nil
	}
	return backend.ChatPage{}, nil
}

func TestChatPollsWithTheLatestMessageAndStopsWhenClosed(t *testing.T) {
	b := &pollingChatBackend{chatTestBackend: &chatTestBackend{fakeBackend: newFakeBackend()}, cursors: make(chan string, 4)}
	b.uid = "10"
	app := start(t, b)
	openTestChat(app)
	app.FastForward(30 * time.Second)
	app.WaitFor("text:新私信", time.Second)
	previous := app.Find("text:你好").Bounds().Origin.Y
	if !slices.ContainsFunc(app.Query("text:新私信"), func(view *nsgotest.View) bool {
		return view.Bounds().Origin.Y > previous
	}) {
		t.Fatal("new message did not appear below the previous message")
	}
	app.FastForward(30 * time.Second)
	for _, want := range []string{"11", "12"} {
		select {
		case cursor := <-b.cursors:
			if cursor != want {
				t.Fatalf("poll cursor = %q, want %q", cursor, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("poll with cursor %q did not run", want)
		}
	}
	app.Back()
	// The conversation list under the chat shows the new message too.
	app.WaitFor("text:新私信", time.Second)
	app.FastForward(60 * time.Second)
	settle(app)
	select {
	case cursor := <-b.cursors:
		t.Fatalf("closed chat still polled with %q", cursor)
	default:
	}
}

type interruptedChatBackend struct {
	*chatTestBackend
	requests chan context.Context
	resume   chan struct{}
}

func (b *interruptedChatBackend) Chat(ctx context.Context, q backend.ChatQuery) (backend.ChatPage, error) {
	if q.Newest == "" {
		return b.chatTestBackend.Chat(ctx, q)
	}
	b.requests <- ctx
	select {
	case <-ctx.Done():
		return backend.ChatPage{}, ctx.Err()
	case <-b.resume:
		return backend.ChatPage{Items: []backend.ChatMessage{{ID: "12", Text: "同步完成", Mine: true}}}, nil
	}
}

func TestChatResumesPendingSendOnce(t *testing.T) {
	t.Run("during regular poll", func(t *testing.T) { checkChatResume(t, true) })
	t.Run("during sent message sync", func(t *testing.T) { checkChatResume(t, false) })
}

func checkChatResume(t *testing.T, pollBeforeSend bool) {
	b := &interruptedChatBackend{
		chatTestBackend: &chatTestBackend{fakeBackend: newFakeBackend(), sent: make(chan backend.MessageDraft, 1)},
		requests:        make(chan context.Context, 3), resume: make(chan struct{}),
	}
	b.uid = "10"
	app := start(t, b)
	openTestChat(app)
	if pollBeforeSend {
		app.FastForward(30 * time.Second)
		app.WaitUntil(time.Second, func() bool { return len(b.requests) > 0 })
	}
	app.Press("id:rich-editor-content")
	app.Type("role:textbox", "同步完成")
	app.Press("role:button 发送")
	app.WaitUntil(time.Second, func() bool { return len(b.sent) == 1 })
	settle(app)
	app.WaitUntil(time.Second, func() bool { return len(b.requests) > 0 })
	first := <-b.requests
	app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleBackground})
	if first.Err() != context.Canceled {
		t.Fatal("poll remained active in background")
	}
	close(b.resume)
	app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleActive})
	app.WaitUntil(time.Second, func() bool { return len(app.Query("id:list >> text:同步完成")) > 0 })
	settle(app)
	if n := len(b.requests); n != 1 {
		t.Fatalf("got %d polls on resume, want one", n)
	}
}

type pagingChatBackend struct {
	*chatTestBackend
	pages chan int
	first chan struct{}
	older chan struct{}
}

func (b *pagingChatBackend) Chat(ctx context.Context, q backend.ChatQuery) (backend.ChatPage, error) {
	page := q.Page
	b.pages <- page
	if page > 1 {
		select {
		case <-b.older:
			return backend.ChatPage{Items: []backend.ChatMessage{{ID: "0", Text: "更早的消息"}}}, nil
		case <-ctx.Done():
			return backend.ChatPage{}, ctx.Err()
		}
	}
	select {
	case <-b.first:
	case <-ctx.Done():
		return backend.ChatPage{}, ctx.Err()
	}
	items := make([]backend.ChatMessage, 0, 31)
	select {
	case sent := <-b.sent:
		items = append(items, backend.ChatMessage{ID: "31", Text: sent.Text, Mine: true})
	default:
	}
	for i := 30; i > 0; i-- {
		items = append(items, backend.ChatMessage{ID: fmt.Sprint(i), Text: fmt.Sprintf("聊天消息%d", i), Mine: true})
	}
	return backend.ChatPage{Items: items, HasMore: true}, nil
}

func TestChatKeepsOlderPageAfterSending(t *testing.T) {
	b := &pagingChatBackend{
		chatTestBackend: &chatTestBackend{fakeBackend: newFakeBackend(), sent: make(chan backend.MessageDraft, 1)},
		pages:           make(chan int, 4),
		first:           make(chan struct{}),
		older:           make(chan struct{}),
	}
	b.uid = "10"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, backend: b, size: core.NewMemo(cx, func() sizeClass { return compact })}
		a.newAccountState(cx)
		a.newLocalFeatures(cx)
		a.newBlockRules(cx)
		a.messages = a.newMessageCenter(cx)
		return core.View{TestID: "conversation", Style: fill, Children: []core.Node{
			a.chatPage(cx, base64.RawURLEncoding.EncodeToString([]byte("thread\x0012\x00酷友")), nil),
		}}
	})
	checkPage := func(want int) {
		t.Helper()
		select {
		case got := <-b.pages:
			if got != want {
				t.Fatalf("requested page %d, want %d", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("page %d was not requested", want)
		}
	}
	checkPage(1)
	finger := app.Touch("id:conversation", core.Point{X: 150, Y: 200})
	if len(app.QueryMounted("id:list")) != 0 {
		t.Fatal("message list took input before the first page loaded")
	}
	close(b.first)
	app.WaitFor("text:聊天消息30", time.Second)
	finger.Move(core.Point{X: 150, Y: 270})
	finger.Lift()
	atBottom := func() bool {
		list := app.Find("id:list")
		return list.Offset.Y >= list.Content.Height-list.Bounds().Size.Height-1
	}
	if !atBottom() {
		t.Fatal("chat did not open at the newest message")
	}
	if app.Find("id:list").Scroll.Refreshable {
		t.Fatal("chat still enables pull-to-refresh at the older edge")
	}
	app.Scroll("id:list", -6000)
	checkPage(2)
	close(b.older)
	app.WaitFor("text:没有更多了", time.Second)
	app.Scroll("id:list", -6000)
	settle(app)
	select {
	case page := <-b.pages:
		t.Fatalf("scrolling at the end requested page %d", page)
	default:
	}
	if atBottom() {
		t.Fatal("chat did not scroll back to older messages")
	}
	app.Press("id:rich-editor-content")
	app.Type("role:textbox", "刚发送的消息")
	app.Press("role:button 发送")
	app.WaitFor("id:list >> text:刚发送的消息", time.Second)
	checkPage(1)
	app.WaitUntil(time.Second, atBottom)
	app.ScrollTo("id:list", core.Point{})
	app.Find("text:更早的消息")
	select {
	case page := <-b.pages:
		t.Fatalf("sending requested history page %d", page)
	default:
	}
}

type shareChatBackend struct{ *chatTestBackend }

func (b shareChatBackend) BrowseHistory(context.Context, int) (backend.BrowseHistoryPage, error) {
	return backend.BrowseHistoryPage{Items: []backend.BrowseHistoryItem{
		{Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: "24"}, Title: "看过的动态"},
		{Target: backend.LinkTarget{Kind: backend.LinkUser, Param: "25"}, Title: "看过的用户"},
	}}, nil
}

func (b shareChatBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	switch q.URL {
	case backend.MyCollectionsURL:
		return backend.PageEntriesResult{Entries: []backend.PageEntry{
			{ID: "collection:1", URL: "collection:1", Title: "默认收藏单"},
			{ID: "collection:2", URL: "collection:2", Title: "摄影收藏"},
		}}, nil
	case "collection:1":
		return backend.PageEntriesResult{}, nil
	case "collection:2":
		return backend.PageEntriesResult{Entries: []backend.PageEntry{{ID: "26", Feed: &backend.Feed{ID: "26", Title: "收藏的摄影动态"}}}}, nil
	}
	return b.fakeBackend.PageEntries(ctx, q)
}

func TestChatSharesSelectedCollectionPost(t *testing.T) {
	b := shareChatBackend{&chatTestBackend{fakeBackend: newFakeBackend(), sent: make(chan backend.MessageDraft, 1)}}
	b.uid = "10"
	app := start(t, b)
	openTestChat(app)
	app.Press("role:button 更多私信操作")
	app.FastForward(chatPanelMotion.Duration)
	app.Press("role:button 选取动态")
	app.WaitFor("role:tab 我的动态", time.Second)
	app.Press("role:tab 浏览历史")
	app.FastForward(time.Second)
	app.WaitFor("text:看过的动态", time.Second)
	if shows(app, "text:看过的用户") {
		t.Fatal("the feed picker included a user profile")
	}
	app.Press("role:tab 收藏")
	app.FastForward(time.Second)
	app.WaitFor("role:button 摄影收藏", time.Second)
	app.Press("role:button 摄影收藏")
	app.WaitFor("text:收藏的摄影动态", time.Second)
	app.Press("text:收藏的摄影动态")
	app.WaitFor("role:button 发送动态", time.Second)
	select {
	case <-b.sent:
		t.Fatal("choosing a feed sent it before confirmation")
	default:
	}
	app.Press("role:button 发送动态")
	select {
	case draft := <-b.sent:
		if draft.SharedFeed == nil || draft.SharedFeed.ID != "26" {
			t.Fatalf("wrong draft: %+v", draft)
		}
	case <-time.After(time.Second):
		t.Fatal("the selected feed did not reach the backend")
	}
}

func TestEditorDraftPreservesLineBreaksAndEmoji(t *testing.T) {
	editor := newChatEditor()
	var text string
	stop := onEditorText(editor, func(s string) { text = s })
	defer stop()
	editor.TypeText("第一行", nil)
	editor.HandleKey("Enter")
	insertEditorEmoji(editor, backend.RichSpan{Name: "huaji", Text: "[滑稽]"})
	editor.TypeText("第二行", nil)
	if want := "第一行\n[滑稽]第二行"; text != want {
		t.Fatalf("draft = %q, want %q", text, want)
	}
}

type emptyChatBackend struct {
	*chatTestBackend
	calls int
}

func (b *emptyChatBackend) Chat(context.Context, backend.ChatQuery) (backend.ChatPage, error) {
	b.calls++
	if b.calls == 1 {
		return backend.ChatPage{}, nil
	}
	return backend.ChatPage{Items: []backend.ChatMessage{{ID: "11", Text: "第一条私信"}}, Read: true}, nil
}

func TestOpenEmptyChatReceivesFirstMessage(t *testing.T) {
	b := &emptyChatBackend{chatTestBackend: &chatTestBackend{fakeBackend: newFakeBackend()}}
	b.uid = "10"
	app := start(t, b)
	openTestChat(app)
	app.WaitFor("text:暂无消息", time.Second)
	app.FastForward(30 * time.Second)
	app.WaitFor("text:第一条私信", time.Second)
	app.Back()
	app.WaitFor("text:第一条私信", time.Second)
}

type slowSendBackend struct {
	*chatTestBackend
	started, finish chan struct{}
	result          chan error
}

func (b *slowSendBackend) SendMessage(ctx context.Context, _ string, _ backend.MessageDraft) error {
	close(b.started)
	select {
	case <-b.finish:
	case <-ctx.Done():
	}
	b.result <- ctx.Err()
	return ctx.Err()
}

func TestChatSendOutlivesTheConversationPage(t *testing.T) {
	b := &slowSendBackend{chatTestBackend: &chatTestBackend{fakeBackend: newFakeBackend()}, started: make(chan struct{}), finish: make(chan struct{}), result: make(chan error, 1)}
	b.uid = "10"
	app := start(t, b)
	openTestChat(app)
	app.FastForward(pageEntryDelay + pageMotion)
	app.Press("id:rich-editor-content")
	app.Type("role:textbox", "你好")
	app.Press("role:button 发送")
	<-b.started
	app.Press("role:button 返回")
	app.FastForward(time.Second)
	app.WaitForGone("role:textbox 私信", time.Second)
	app.Find("text:酷友")
	close(b.finish)
	if err := <-b.result; err != nil {
		t.Fatalf("leaving the conversation ended the send: %v", err)
	}
	settle(app)
}
