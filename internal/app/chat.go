package app

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (a *App) openChat(ukey, uid, name string) {
	a.nav.Push(chatRoute(ukey, uid, name))
}

func chatRoute(ukey, uid, name string) route {
	return route{kind: routeChat, id: base64.RawURLEncoding.EncodeToString([]byte(ukey + "\x00" + uid + "\x00" + name))}
}

func (a *App) openProfileChat(author backend.Author) {
	if !a.requireLogin() {
		return
	}
	if r, ok := a.profileChatRoute(author.ID, author.Name); ok {
		a.nav.Push(r)
	}
}

func (a *App) profileChatRoute(uid, name string) (route, bool) {
	me, meErr := strconv.ParseInt(a.backend.SessionUID(), 10, 64)
	peer, peerErr := strconv.ParseInt(uid, 10, 64)
	if meErr != nil || peerErr != nil || me <= 0 || peer <= 0 {
		a.notice("无法打开私信：用户编号无效")
		return route{}, false
	}
	// Coolapk joins the two numeric UIDs in ascending order.
	ukey := strconv.FormatInt(min(me, peer), 10) + "_" + strconv.FormatInt(max(me, peer), 10)
	return chatRoute(ukey, uid, name), true
}

type chatPanel uint8

const (
	chatPanelClosed chatPanel = iota
	chatPanelEmoji
	chatPanelAttachments
)

const (
	chatAvatarSize  = 36
	chatRowPaddingY = 6
)

func (p chatPanel) height() core.Points {
	switch p {
	case chatPanelEmoji:
		return 192
	case chatPanelAttachments:
		return 84
	default:
		return 0
	}
}

// chatPage is a private-message thread: its messages, the newest at the
// bottom, over the field that writes one.
func (a *App) chatPage(cx *core.Scope, param string, initialShare *backend.MessageDraft) core.Node {
	raw, _ := base64.RawURLEncoding.DecodeString(param)
	parts := strings.SplitN(string(raw), "\x00", 3)
	ukey, uid, name := parts[0], parts[1], parts[2]
	gen := a.account.gen
	ctx := cx.Context()
	syncConversation := func(read bool, latest *backend.ChatMessage) {
		a.messages.conversations.update(ukey, func(c backend.Conversation) backend.Conversation {
			if read {
				c.Unread = 0
			}
			if latest != nil && !latest.CreatedAt.Before(c.LastTime) {
				c.LastMessage, c.LastTime = latest.Text, latest.CreatedAt
				c.LastRich = latest.Rich
				if c.LastMessage == "" && latest.Picture {
					c.LastMessage = "[图片]"
				} else if latest.SharedFeed != nil {
					c.LastMessage, c.LastRich = "[动态]", nil
				}
			}
			return c
		})
		if read {
			a.refreshUnread()
		}
	}
	var chat *pager[backend.ChatMessage]
	chat = newBatchPager(cx, func(page int, _ backend.ListCursor) func(context.Context) (pageBatch[backend.ChatMessage], error) {
		q := backend.ChatQuery{Ukey: ukey, Page: page}
		if page > 1 {
			q = chatQueryAfter(ukey, chat.items.GetUntracked())
			q.Page = page
		}
		return func(context.Context) (pageBatch[backend.ChatMessage], error) {
			r, err := a.backend.Chat(ctx, q)
			return pageBatch[backend.ChatMessage]{items: r.Items, hasMore: r.HasMore, apply: func() {
				if r.Read && a.account.gen == gen {
					syncConversation(true, nil)
				}
			}}, err
		}
	}, func(m backend.ChatMessage) string { return m.ID })
	chat.ensure()
	text, sending := core.NewSignal(cx, ""), core.NewSignal(cx, false)
	syncNow := a.pollChat(cx, chat, ukey, sending.GetUntracked, syncConversation)
	photo := core.NewSignal(cx, (*core.PickedFile)(nil))
	if initialShare == nil {
		initialShare = &backend.MessageDraft{}
	}
	shared := core.NewSignal(cx, initialShare.SharedFeed)
	pickingFeed := core.NewSignal(cx, false)
	panel := core.NewSignal(cx, chatPanelClosed)
	panelContent := core.NewSignal(cx, chatPanelClosed)
	var focus composerFocus
	var barRef core.Ref
	// The messages move with the bar as a panel opens or closes.
	setPanel := func(p chatPanel) {
		if panel.GetUntracked() != p {
			barRef.AnimateLayout(core.LayoutAnimation{Update: composerPanelMotion.Layout()})
			panel.Set(p)
		}
	}
	if cx.Env().OS() == core.OSAndroid {
		onBackWhen(cx, func() bool { return panel.Get() != chatPanelClosed }, func() {
			focus.discard()
			setPanel(chatPanelClosed)
		})
	}
	editor := newChatEditor()
	cx.Cleanup(onEditorText(editor, text.Set))
	if initialShare.Text != "" {
		editor.Dispatch(editor.State().Tr().InsertText(initialShare.Text, -1, -1))
	}
	canSend := func() bool {
		return a.account.gen == gen && !sending.Get() &&
			(strings.TrimSpace(text.Get()) != "" || photo.Get() != nil || shared.Get() != nil)
	}
	send := func() {
		sending.Set(true)
		editor.SetEditable(false)
		setPanel(chatPanelClosed)
		focus.discard()
		draft := backend.MessageDraft{SharedFeed: shared.GetUntracked()}
		if picked := photo.GetUntracked(); picked != nil {
			image := uploadImage(*picked)
			draft.Image = &image
		} else if draft.SharedFeed == nil {
			draft.Text = strings.TrimSpace(text.GetUntracked())
		}
		// The message goes out even if the reader leaves the conversation.
		backgroundErr(a, func(ctx context.Context) error { return a.backend.SendMessage(ctx, uid, draft) }, func(err error) {
			if err != nil {
				a.notice("发送失败：" + err.Error())
			} else {
				a.messages.conversations.reload()
			}
			if cx.Disposed() {
				return
			}
			sending.Set(false)
			editor.SetEditable(true)
			if err != nil {
				return
			}
			if draft.Image != nil {
				photo.Set(nil)
			} else if draft.SharedFeed != nil {
				shared.Set(nil)
			} else {
				editor.SetContent(chatEditorSchema.TopNode.CreateAndFill(nil, nil, nil))
			}
			chat.list.ScrollToIndex(0, false)
			syncNow()
		})
	}
	pick := chatAttachmentAction(&symbols.Photo, "图片", "选图片", func() {
		setPanel(chatPanelClosed)
		cx.PickImages(core.PickOptions{}, func(files []core.PickedFile) {
			if len(files) > 0 {
				photo.Set(&files[0])
				focus.discard()
			} else {
				focus.restore()
			}
		})
	})
	pickFeed := chatAttachmentAction(&symbols.Article, "动态", "选取动态", func() {
		setPanel(chatPanelClosed)
		pickingFeed.Set(true)
	})
	panelButton := func(glyph *symbol, name string, target chatPanel) core.View {
		button := tap(name, func() {
			if panel.GetUntracked() == target {
				setPanel(chatPanelClosed)
				focus.restore()
				return
			}
			focus.suspend(cx)
			panelContent.Set(target)
			setPanel(target)
		}, core.Style{Width: core.Pt(48), Height: core.Pt(48), FlexShrink: core.NoShrink, CornerRadius: 24,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "",
			core.View{Style: core.Style{Transition: chatPanelMotion}, StyleFunc: func() core.Style {
				if target == chatPanelAttachments && panel.Get() == target {
					return core.Style{Transform: core.Transform{Rotate: 45}}
				}
				return core.Style{}
			}, Children: []core.Node{icon(glyph, 24, "text-on-surface-variant")}})
		button.Disabled = sending.Get
		button.ClassFunc = func() string {
			if target == chatPanelAttachments && panel.Get() == target {
				return "bg-primary-container"
			}
			return ""
		}
		return button
	}
	// The field reaches above the pill by what its text sits lower, to keep
	// the start handle's knob inside it; it lays out 48 high.
	const lift = editorKnobRoom - 12
	field := emojiEditorView(editor, "私信", "发私信…", core.Edges{Top: editorKnobRoom, Bottom: 12, Right: 12})
	field.Style = fill.Merge(core.Style{Height: core.Pt(48 + lift), Margin: core.Edges{Top: -lift}})
	field.OnFocus = func() {
		focus.discard()
		setPanel(chatPanelClosed)
	}
	const composerHeight = 64
	inputPillStyle := fill.Merge(core.Style{MinHeight: core.Pt(48), AlignItems: core.AlignCenter, CornerRadius: 24})
	inputPillClass := "bg-surface-container-highest"
	composerGap := core.Points(4)
	if isGlassUI(cx) {
		inputPillStyle = fill.Merge(core.Style{
			Direction: core.Row, MinHeight: core.Pt(44), AlignItems: core.AlignCenter,
			CornerRadius: 22, BorderCurve: cornerCurve,
			Padding: core.Edges{Left: 4, Right: 8}, Overflow: core.Hidden,
		})
		inputPillClass = ""
		composerGap = 8
	}
	inputPill := core.View{
		Class: inputPillClass,
		Style: inputPillStyle,
		Children: []core.Node{
			panelButton(&symbols.Mood, "表情", chatPanelEmoji), field,
		},
	}
	if isGlassUI(cx) {
		inputPill.StyleFunc = func() core.Style { return glassSurfaceStyle(cx, 22, false) }
	} else {
		inputPill.Style.Direction = core.Row
	}
	composer := row(core.Style{Height: core.Pt(composerHeight), Padding: core.Symmetric(8, 12), Gap: composerGap, AlignItems: core.AlignEnd}, "",
		inputPill,
		panelButton(&symbols.Add, "更多私信操作", chatPanelAttachments),
		core.Show{When: func() bool { return strings.TrimSpace(text.Get()) != "" }, Then: func(cx *core.Scope) core.Node {
			if isIOSGlass(cx) {
				return nativeGlassControl("发送", glassCircleStyle, func(cx *core.Scope) nativeMenuButtonSpec {
					return nativeMenuButtonSpec{Style: "prominent", Icon: "paperplane.fill",
						Tint: nativeGlassInk(cx, "text-primary"), Ink: nativeGlassInk(cx, "text-on-primary")}
				}, canSend, send)
			}
			if isMacGlass(cx) {
				button := tap("发送", send, glassClear(20, true).Merge(core.Style{
					Width: core.Pt(40), Height: core.Pt(40),
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden,
				}), "bg-primary", icon(&symbols.Send, 20, "text-on-primary"))
				button.Disabled = func() bool { return !canSend() }
				return button
			}
			button := iconButton(&symbols.Send, "发送", "text-on-primary", send)
			button.Class = "bg-primary"
			button.Disabled = func() bool { return !canSend() }
			return button
		}})
	// The bar stands over the keyboard, or over the system's bar without one.
	// Its keyboard inset is an env term, so the layout above it, the messages
	// included, moves on the keyboard's own curve.
	env := a.cx.Env()
	barClass := "bg-surface-container"
	if isGlassUI(cx) {
		barClass = "bg-background"
	}
	bar := core.View{Ref: &barRef, Class: barClass,
		Style: core.Style{FlexShrink: core.NoShrink, Overflow: core.Hidden, Transition: composerPanelMotion,
			PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard}},
		StyleFunc: func() core.Style {
			bottom := panel.Get().height()
			if env.KeyboardHeight() == 0 {
				bottom += env.SafeArea().Bottom
			}
			return core.Style{Padding: core.Edges{Bottom: bottom}}
		},
		OnTransitionEnd: func() {
			if panel.GetUntracked() == chatPanelClosed {
				panelContent.Set(chatPanelClosed)
			}
		},
		Children: []core.Node{
			core.Dynamic(func(*core.Scope) core.Node {
				p, f := photo.Get(), shared.Get()
				if p == nil && f == nil {
					return composer
				}
				var thumbnail core.Node
				title, action := "已选图片", "发送图片"
				if p != nil {
					thumbnail = clippedChatThumbnail(core.Image{Source: core.ImageSource{Data: p.Data}, ResizeMode: core.Cover, Style: fillAbs})
				} else {
					thumbnail = a.sharedFeedThumbnail(cx, func() *backend.SharedFeed { return f })
					title, action = f.Title, "发送动态"
				}
				remove := iconActionWithDisabled(&symbols.Close, "移除附件", func() { photo.Set(nil); shared.Set(nil) }, sending.Get)
				return row(core.Style{Height: core.Pt(composerHeight), Padding: core.Symmetric(8, 12), Gap: 8, AlignItems: core.AlignCenter}, "",
					thumbnail, core.Text{Content: title, MaxLines: 2, Class: "text-on-surface-variant", Style: fill.Merge(textStyle(textSecondary, 500))},
					remove, filledButton(action, canSend, send))
			}),
			// The bar reserves the panel's height. Keep the content at full size as the bar clips it during motion.
			core.Dynamic(func(*core.Scope) core.Node {
				content := panelContent.Get()
				var child core.Node
				switch content {
				case chatPanelAttachments:
					child = row(core.Style{Padding: core.Symmetric(0, 12), Gap: 8}, "", pick, pickFeed)
				case chatPanelEmoji:
					child = emojiPicker(func(emoji backend.RichSpan) { insertEditorEmoji(editor, emoji) })
				default:
					return nil
				}
				return core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(composerHeight), Left: core.Pt(0), Right: core.Pt(0),
					Height: core.Pt(content.height())}, Children: []core.Node{child}}
			}),
		}}
	// The messages keep their full height and rest on the bar, which the
	// view around them clips from the top as the bar grows. The list's own
	// viewport never changes, so its latest message stays on top of the bar
	// as the keyboard or a panel opens, moving with it.
	messages := core.Dynamic(func(cx *core.Scope) core.Node {
		// Mount the inverted list with its first page so it starts at its
		// end without carrying a gesture over from the loading state.
		if chat.loaded.Get() {
			// Use the minimum message height so measuring the rows grows
			// the initial scroll range instead of shrinking it.
			return pagerList(cx, chat, listSpec{inverted: true, estimatedSize: chatAvatarSize + 2*chatRowPaddingY,
				empty: "暂无消息", emptyHint: "发一条私信开始聊天。"},
				func(cx *core.Scope, get func() backend.ChatMessage, _ core.ListRow) core.Node {
					return a.chatRow(cx, get)
				})
		}
		var status core.Node = spinner()
		if err := chat.err.Get(); err != "" {
			status = statusBlock("加载失败", err, "重试", chat.retry)
		}
		return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", status)
	})
	raised := func() core.Points {
		lift := panel.Get().height()
		if k := env.KeyboardHeight(); k > 0 {
			lift += max(k-env.SafeArea().Bottom, 0)
		}
		return lift
	}
	return a.screen(titled(displayName(name)), nil,
		core.View{Style: fill.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{
			core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
				StyleFunc: func() core.Style { return core.Style{Top: core.Pt(-raised())} },
				Children:  []core.Node{messages}},
		}},
		bar,
		core.Show{When: pickingFeed.Get, Then: func(cx *core.Scope) core.Node {
			close := func() {
				pickingFeed.Set(false)
				focus.restore()
			}
			return a.chatFeedPicker(cx, pickingFeed.Get, close, func(feed backend.SharedFeed) {
				shared.Set(&feed)
				focus.discard()
				close()
			})
		}})
}

// chatQueryAfter asks for the messages newer than those shown, newest first,
// as the official client's 30 second refresh does.
func chatQueryAfter(ukey string, shown []backend.ChatMessage) backend.ChatQuery {
	q := backend.ChatQuery{Ukey: ukey, Page: 1}
	if len(shown) > 0 {
		q.Newest, q.Oldest = shown[0].ID, shown[len(shown)-1].ID
	}
	return q
}

// pollChat asks for new messages every 30 seconds while the conversation is
// on screen, as the official iOS client does, skipping a turn while a
// message is sent or a request is on the way. The function it returns asks
// at once, after a message was sent.
func (a *App) pollChat(cx *core.Scope, chat *pager[backend.ChatMessage], ukey string, sending func() bool, syncConversation func(bool, *backend.ChatMessage)) func() {
	const interval = 30 * time.Second
	visible, uid := pageVisible.Use(cx), a.account.uid.GetUntracked()
	var poll func()
	// afterSend asks for the next answer to bring the sent message into view;
	// a send while a request is on the way asks again after it.
	afterSend := false
	cx.Effect(func() {
		if !visible() || cx.Env().Lifecycle() != core.LifecycleActive || uid == "" ||
			a.account.uid.Get() != uid || !chat.loaded.Get() {
			return
		}
		ctx := cx.Context()
		polling, syncingSend := false, false
		var stop func() bool
		poll = func() {
			if stop != nil {
				stop()
			}
			stop = cx.AfterFunc(interval, poll)
			if polling || chat.loading || sending() {
				return
			}
			polling, syncingSend = true, afterSend
			afterSend = false
			q := chatQueryAfter(ukey, chat.items.GetUntracked())
			go func() {
				result, err := a.backend.Chat(ctx, q)
				cx.Post(func() {
					polling = false
					if ctx.Err() != nil {
						return
					}
					if err == nil && len(result.Items) > 0 {
						merged := mergeByID(result.Items, chat.items.GetUntracked(), chat.id)
						chat.items.Set(merged)
						if q.Newest == "" {
							chat.hasMore.Set(result.HasMore)
						}
						syncConversation(result.Read, &merged[0])
						if syncingSend {
							chat.list.ScrollToIndex(0, false)
						}
					}
					if afterSend {
						poll()
					}
				})
			}()
		}
		if afterSend {
			poll()
		} else {
			stop = cx.AfterFunc(interval, poll)
		}
		cx.Cleanup(func() {
			if polling && syncingSend {
				afterSend = true
			}
			poll = nil
			if stop != nil {
				stop()
			}
		})
	})
	return func() {
		afterSend = true
		if poll != nil {
			poll()
		} else if !chat.loaded.GetUntracked() {
			chat.reload()
		}
	}
}

func emojiPicker(insert func(backend.RichSpan)) core.Node {
	return emojiGrid(backend.EmojiChoices(), insert)
}

func emojiGrid(choices []backend.RichSpan, insert func(backend.RichSpan)) core.Node {
	const columns = 6
	return core.List{
		Style:         fill,
		Behavior:      core.ScrollBehavior{KeyboardShouldPersistTaps: core.KeyboardTapsAlways},
		Count:         func() int { return (len(choices) + columns - 1) / columns },
		EstimatedSize: 48,
		Row: func(cx *core.Scope, r core.ListRow) core.Node {
			return core.Dynamic(func(*core.Scope) core.Node {
				start := r.Index() * columns
				kids := make([]core.Node, 0, columns)
				for _, emoji := range choices[start:min(start+columns, len(choices))] {
					kids = append(kids, tap(emoji.Text, func() { insert(emoji) },
						fill.Merge(core.Style{Height: core.Pt(48), JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter, CornerRadius: 12}), "",
						core.Image{Source: core.Src("asset:emoji/" + emoji.Name + ".png"),
							Style: core.Style{Width: core.Pt(28), Height: core.Pt(28)}}))
				}
				for len(kids) < columns {
					kids = append(kids, core.View{Style: fill})
				}
				return row(core.Style{Padding: core.Symmetric(0, 12)}, "", kids...)
			})
		},
	}
}

// chatRow is a message in its bubble: the account's own at the right, the
// other's at the left beside its avatar.
func (a *App) chatRow(cx *core.Scope, get func() backend.ChatMessage) core.Node {
	return dynamicShape(cx, func() bool { return get().Mine }, func(cx *core.Scope, mine bool) core.Node {
		class, text, side := "bg-surface-container-high", "text-on-surface", core.AlignStart
		if mine {
			class, text, side = "bg-primary-container", "text-on-primary-container", core.AlignEnd
		}
		bubble := column(core.Style{FlexShrink: core.Shrink(1), Gap: 4, AlignItems: side}, "",
			core.Show{When: func() bool { return get().SharedFeed != nil }, Then: func(cx *core.Scope) core.Node {
				return a.sharedFeedCard(cx, func() *backend.SharedFeed { return get().SharedFeed })
			}},
			dynamicShape(cx, func() string {
				if m := get(); m.Picture {
					return m.ID
				}
				return ""
			}, func(cx *core.Scope, id string) core.Node {
				if id == "" {
					return nil
				}
				return a.chatPicture(cx, id)
			}),
			core.Show{When: func() bool { m := get(); return m.SharedFeed == nil && (!m.Picture || m.Text != "") }, Then: func(cx *core.Scope) core.Node {
				return core.View{Class: class, Style: core.Style{Padding: core.Symmetric(10, 14), CornerRadius: 20},
					Children: []core.Node{a.richText(cx, func() ([]backend.RichSpan, string) {
						m := get()
						return m.Rich, m.Text
					}, richOptions{size: textBody, class: text, selectable: true})}}
			}},
			core.Text{ContentFunc: func() string { return formatTimeNow(get().CreatedAt) }, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)})
		if mine {
			return row(core.Style{Padding: core.Edges{Top: chatRowPaddingY, Right: 16, Bottom: chatRowPaddingY, Left: 64}, Gap: 8, JustifyContent: core.JustifyEnd}, "", bubble,
				a.avatar(cx, func() backend.Author { return get().Author }, chatAvatarSize))
		}
		return row(core.Style{Padding: core.Edges{Top: chatRowPaddingY, Right: 64, Bottom: chatRowPaddingY, Left: 16}, Gap: 8}, "",
			tap("主页", func() { a.openUser(get().Author) }, core.Style{FlexShrink: core.NoShrink, CornerRadius: chatAvatarSize / 2, AlignSelf: core.AlignStart}, "",
				a.avatar(cx, func() backend.Author { return get().Author }, chatAvatarSize)),
			bubble)
	})
}

func (a *App) sharedFeedCard(cx *core.Scope, get func() *backend.SharedFeed) core.Node {
	open := func() { a.push(routeFeed, get().ID) }
	return tap("打开分享的动态", open,
		core.Style{Width: core.Pt(256), MaxWidth: core.Pct(100), FlexShrink: core.Shrink(1), Padding: core.All(12), Gap: 8, CornerRadius: 12}, "bg-surface-container-low",
		row(core.Style{Gap: 8, AlignItems: core.AlignStart}, "",
			core.Show{When: func() bool { return get().Picture != "" }, Then: func(cx *core.Scope) core.Node {
				return a.sharedFeedThumbnail(cx, get)
			}},
			column(fill.Merge(core.Style{Gap: 2}), "", dynamicShape(cx, func() bool { return get().TypeLabel == "图文" }, func(cx *core.Scope, article bool) core.Node {
				paragraph := func(read func() ([]backend.RichSpan, string), lines int, weight core.FontWeight, class string) core.Node {
					return a.richTextNode(cx, read, richOptions{size: textSecondary, class: class, maxLines: lines, preview: true, press: open},
						textStyle(textSecondary, weight))
				}
				if article {
					return core.Group{
						paragraph(func() ([]backend.RichSpan, string) { f := get(); return f.TitleRich, f.Title }, 1, 600, "text-on-surface"),
						core.Show{When: func() bool { return get().Subtitle != "" }, Then: func(*core.Scope) core.Node {
							return paragraph(func() ([]backend.RichSpan, string) { f := get(); return f.SubtitleRich, f.Subtitle }, 3, 400, "text-on-surface-variant")
						}},
					}
				}
				return paragraph(func() ([]backend.RichSpan, string) {
					f := get()
					if f.Subtitle == "" {
						return f.TitleRich, f.Title
					}
					spans := make([]backend.RichSpan, 0, len(f.TitleRich)+len(f.SubtitleRich)+3)
					spans = append(spans, chatPreviewSpans(f.TitleRich, f.Title)...)
					if f.Title != "" {
						spans = append(spans, backend.RichSpan{Text: "\n"})
					}
					return append(spans, chatPreviewSpans(f.SubtitleRich, f.Subtitle)...), ""
				}, 3, 400, "text-on-surface")
			}))),
		row(core.Style{Gap: 6, AlignItems: core.AlignCenter}, "",
			core.Show{When: func() bool { return get().Author.AvatarURL != "" }, Then: func(cx *core.Scope) core.Node {
				return a.avatar(cx, func() backend.Author { return get().Author }, 16)
			}},
			core.Text{ContentFunc: func() string { return get().DisplayCredit() }, MaxLines: 1, Class: "text-on-surface-variant", Style: fill.Merge(textStyle(textCaption, 400))}))
}

func chatPreviewSpans(spans []backend.RichSpan, text string) []backend.RichSpan {
	if len(spans) == 0 && text != "" {
		return []backend.RichSpan{{Text: text}}
	}
	return spans
}

func (a *App) chatPicture(cx *core.Scope, id string) core.Node {
	photo := core.NewSignal(cx, (*core.ImageSource)(nil))
	failed := core.NewSignal(cx, false)
	ctx := cx.Context()
	// The thread shows the thumbnail, as the official client does, and the
	// viewer the full picture.
	openingFull := false
	openFull := func() {
		if openingFull {
			return
		}
		openingFull = true
		go func() {
			b, err := a.backend.ChatImage(ctx, id, true)
			cx.Post(func() {
				openingFull = false
				if err != nil {
					a.notice("加载图片失败：" + err.Error())
					return
				}
				source := core.ImageSource{Data: b}
				cx.ImageSize(source, func(size core.Size, err error) {
					if err != nil || size.Width <= 0 || size.Height <= 0 {
						a.notice("加载图片失败")
						return
					}
					source.Size = size
					a.openPicture(source)
				})
			})
		}()
	}
	load := func() {
		failed.Set(false)
		go func() {
			b, err := a.backend.ChatImage(ctx, id, false)
			cx.Post(func() {
				if err != nil {
					failed.Set(true)
					return
				}
				source := core.ImageSource{Data: b}
				cx.ImageSize(source, func(size core.Size, err error) {
					if err != nil || size.Width <= 0 || size.Height <= 0 {
						failed.Set(true)
						return
					}
					source.Size = size
					photo.Set(&source)
				})
			})
		}()
	}
	load()
	return core.Dynamic(func(*core.Scope) core.Node {
		if failed.Get() {
			return textButton("重试加载图片", load)
		}
		src := photo.Get()
		if src == nil {
			return column(core.Style{Width: core.Pt(72), Height: core.Pt(72), CornerRadius: 8,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "bg-surface-container-low", spinner())
		}
		size := core.ScaleDown.Fit(src.Size, core.Size{Width: 220, Height: 260}, core.ObjectPosition{}).Size
		return tap("查看私信图片", openFull, core.Style{Width: core.Pt(size.Width), MaxWidth: core.Pct(100),
			AspectRatio: float32(size.Width / size.Height), CornerRadius: 8}, "",
			core.Image{Source: *src, ResizeMode: core.Contain, Style: fillAbs})
	})
}
