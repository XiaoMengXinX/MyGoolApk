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
	a.push(routeChat, base64.RawURLEncoding.EncodeToString([]byte(ukey+"\x00"+uid+"\x00"+name)))
}

func (a *App) openProfileChat(author backend.Author) {
	if !a.requireLogin() {
		return
	}
	me, meErr := strconv.ParseInt(a.backend.SessionUID(), 10, 64)
	peer, peerErr := strconv.ParseInt(author.ID, 10, 64)
	if meErr != nil || peerErr != nil || me <= 0 || peer <= 0 {
		a.notice("无法打开私信：用户编号无效")
		return
	}
	// Coolapk joins the two numeric UIDs in ascending order.
	ukey := strconv.FormatInt(min(me, peer), 10) + "_" + strconv.FormatInt(max(me, peer), 10)
	a.openChat(ukey, author.ID, author.Name)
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
func (a *App) chatPage(cx *core.Scope, param string) core.Node {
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
	chat := newBatchPager(cx, func(page int) func(context.Context) (pageBatch[backend.ChatMessage], error) {
		return func(context.Context) (pageBatch[backend.ChatMessage], error) {
			r, err := a.backend.Chat(ctx, ukey, page)
			return pageBatch[backend.ChatMessage]{items: r.Items, hasMore: r.HasMore, apply: func() {
				if r.Read && a.account.gen == gen {
					syncConversation(true, nil)
				}
			}}, err
		}
	}, func(m backend.ChatMessage) string { return m.ID })
	chat.ensure()
	syncNow := a.pollChat(cx, chat, ukey, syncConversation)
	text, sending := core.NewSignal(cx, ""), core.NewSignal(cx, false)
	photo := core.NewSignal(cx, (*core.PickedFile)(nil))
	shared := core.NewSignal(cx, (*backend.SharedFeed)(nil))
	pickingFeed := core.NewSignal(cx, false)
	panel := core.NewSignal(cx, chatPanelClosed)
	panelContent := core.NewSignal(cx, chatPanelClosed)
	editor := newChatEditor()
	cx.Cleanup(onEditorText(editor, text.Set))
	canSend := func() bool {
		return a.account.gen == gen && !sending.Get() &&
			(strings.TrimSpace(text.Get()) != "" || photo.Get() != nil || shared.Get() != nil)
	}
	send := func() {
		sending.Set(true)
		editor.SetEditable(false)
		panel.Set(chatPanelClosed)
		draft := backend.MessageDraft{SharedFeed: shared.GetUntracked()}
		if picked := photo.GetUntracked(); picked != nil {
			draft.Image = &backend.MessageImage{Name: picked.Name, MIME: picked.MIME,
				Width: int(picked.Size.Width), Height: int(picked.Size.Height), Data: picked.Data}
		} else if draft.SharedFeed == nil {
			draft.Text = strings.TrimSpace(text.GetUntracked())
		}
		go func() {
			err := a.backend.SendMessage(ctx, uid, draft)
			cx.Post(func() {
				sending.Set(false)
				editor.SetEditable(true)
				if a.account.gen != gen {
					return
				}
				if err != nil {
					a.notice("发送失败：" + err.Error())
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
				a.messages.conversations.reload()
			})
		}()
	}
	pick := chatAttachmentAction(&symbols.Photo, "图片", "选图片", func() {
		panel.Set(chatPanelClosed)
		cx.PickImages(core.PickOptions{}, func(files []core.PickedFile) {
			if len(files) > 0 {
				photo.Set(&files[0])
			}
		})
	})
	pickFeed := chatAttachmentAction(&symbols.Article, "动态", "选取动态", func() {
		panel.Set(chatPanelClosed)
		pickingFeed.Set(true)
	})
	panelButton := func(glyph *symbol, name string, target chatPanel) core.View {
		button := tap(name, func() {
			if panel.GetUntracked() == target {
				panel.Set(chatPanelClosed)
				return
			}
			editor.Blur()
			panelContent.Set(target)
			panel.Set(target)
		}, core.Style{Width: core.Pt(48), Height: core.Pt(48), FlexShrink: 0, CornerRadius: 24,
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
				return "bg-secondary-container"
			}
			return ""
		}
		return button
	}
	field := emojiEditorView(editor, "私信", "发私信…", core.Edges{Top: 12, Bottom: 12, Right: 12})
	field.Style = fill.Merge(core.Style{Height: core.Pt(48)})
	field.OnFocus = func() { panel.Set(chatPanelClosed) }
	const composerHeight = 64
	composer := row(core.Style{Height: core.Pt(composerHeight), Padding: core.Symmetric(8, 12), Gap: 4, AlignItems: core.AlignEnd}, "",
		row(fill.Merge(core.Style{MinHeight: core.Pt(48), AlignItems: core.AlignCenter, CornerRadius: 24}), "bg-surface-container-highest",
			panelButton(&symbols.Mood, "表情", chatPanelEmoji), field),
		panelButton(&symbols.Add, "更多私信操作", chatPanelAttachments),
		core.Show{When: func() bool { return strings.TrimSpace(text.Get()) != "" }, Then: func(*core.Scope) core.Node {
			button := iconButton(&symbols.Send, "发送", "text-on-primary", send)
			button.Class = "bg-primary"
			button.Disabled = func() bool { return !canSend() }
			return button
		}})
	// The bar stands over the keyboard, or over the system's bar without one.
	env := a.cx.Env()
	bar := core.View{Class: "bg-surface-container",
		Style: core.Style{FlexShrink: 0, Overflow: core.Hidden, Transition: composerPanelMotion},
		StyleFunc: func() core.Style {
			return core.Style{Height: core.Pt(composerHeight + max(env.SafeArea().Bottom, env.KeyboardHeight()) + panel.Get().height())}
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
				remove := iconAction(&symbols.Close, "移除附件", func() { photo.Set(nil); shared.Set(nil) })
				remove.Disabled = sending.Get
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
	return a.screen(titled(displayName(name)), nil,
		core.Dynamic(func(cx *core.Scope) core.Node {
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
		}),
		bar,
		core.Show{When: pickingFeed.Get, Then: func(cx *core.Scope) core.Node {
			close := func() { pickingFeed.Set(false) }
			return a.chatFeedPicker(cx, pickingFeed.Get, close, func(feed backend.SharedFeed) {
				shared.Set(&feed)
				close()
			})
		}})
}

// Poll only while this conversation is on screen. The reply to each poll
// supplies the next cursor, without reloading the older messages.
func (a *App) pollChat(cx *core.Scope, chat *pager[backend.ChatMessage], ukey string, syncConversation func(bool, *backend.ChatMessage)) func() {
	const interval = 8 * time.Second
	visible, uid := pageVisible.Use(cx), a.account.uid.GetUntracked()
	var syncNow func()
	var sent, synced uint64
	cx.Effect(func() {
		if !visible() || cx.Env().Lifecycle() != core.LifecycleActive || uid == "" ||
			a.account.uid.Get() != uid || !chat.loaded.Get() {
			return
		}
		ctx := cx.Context()
		var stop func() bool
		var poll func()
		schedule := func(delay time.Duration) { stop = cx.AfterFunc(delay, poll) }
		poll = func() {
			stop = nil
			if ctx.Err() != nil {
				return
			}
			if chat.loading {
				schedule(interval)
				return
			}
			requested := sent
			afterSend := requested != synced
			var cursor string
			if items := chat.items.GetUntracked(); len(items) > 0 {
				cursor = items[0].ID
			}
			go func() {
				var result backend.ChatPage
				var err error
				// The history includes sent messages even when the receive
				// endpoint returns no new messages for this cursor.
				if afterSend || cursor == "" {
					result, err = a.backend.Chat(ctx, ukey, 1)
				} else {
					result, err = a.backend.ReceiveChatMessages(ctx, ukey, cursor)
				}
				cx.Post(func() {
					if ctx.Err() != nil {
						return
					}
					delay := interval
					if err != nil {
						delay = 3 * interval
					} else {
						synced = requested
					}
					if err == nil && len(result.Items) > 0 {
						merged := mergeByID(result.Items, chat.items.GetUntracked(), chat.id)
						chat.items.Set(merged)
						if cursor == "" {
							chat.hasMore.Set(result.HasMore)
						}
						syncConversation(result.Read, &merged[0])
						if afterSend {
							chat.list.ScrollToIndex(0, false)
						}
					}
					if sent != requested {
						poll()
					} else {
						schedule(delay)
					}
				})
			}()
		}
		syncNow = func() {
			if stop == nil {
				return
			}
			stop()
			poll()
		}
		if sent != synced {
			poll()
		} else {
			schedule(interval)
		}
		cx.Cleanup(func() {
			syncNow = nil
			if stop != nil {
				stop()
			}
		})
	})
	return func() {
		sent++
		if syncNow != nil {
			syncNow()
		} else if !chat.loaded.GetUntracked() {
			chat.reload()
		}
	}
}

func emojiPicker(insert func(backend.RichSpan)) core.Node {
	const columns = 6
	choices := backend.EmojiChoices()
	return core.List{
		Style:         fill,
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
		bubble := column(core.Style{FlexShrink: 1, Gap: 4, AlignItems: side}, "",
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
			tap("主页", func() { a.openUser(get().Author) }, core.Style{FlexShrink: 0, CornerRadius: chatAvatarSize / 2, AlignSelf: core.AlignStart}, "",
				a.avatar(cx, func() backend.Author { return get().Author }, chatAvatarSize)),
			bubble)
	})
}

func (a *App) sharedFeedCard(cx *core.Scope, get func() *backend.SharedFeed) core.Node {
	open := func() { a.push(routeFeed, get().ID) }
	return tap("打开分享的动态", open,
		core.Style{Width: core.Pt(256), MaxWidth: core.Pct(100), FlexShrink: 1, Padding: core.All(12), Gap: 8, CornerRadius: 12}, "bg-surface-container-low",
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
	load := func() {
		failed.Set(false)
		go func() {
			b, err := a.backend.ChatImage(ctx, id)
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
		return tap("查看私信图片", func() { a.openPicture(*src) }, core.Style{Width: core.Pt(size.Width), MaxWidth: core.Pct(100),
			AspectRatio: float32(size.Width / size.Height), CornerRadius: 8}, "",
			core.Image{Source: *src, ResizeMode: core.Contain, Style: fillAbs})
	})
}
