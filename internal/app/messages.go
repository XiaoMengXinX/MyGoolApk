package app

import (
	"context"
	"net/http"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// Lists of the message center opened from its entries, as the ids of
// routeNotices.
const (
	noticesLikes   = "likes"
	noticesFollows = "follows"
	noticesChats   = "chats"
	noticesService = "service"
)

// messageCenter is the notices and private messages of the account: what
// other accounts wrote to it, under the entries to its likes, new
// followers, private messages and service notices.
type messageCenter struct {
	notices, likes, follows *pager[backend.Notification]
	conversations           *pager[backend.Conversation]
	updating                *core.Signal[bool]
	// senders are the senders of service notices, sender the kind of the one
	// shown, and service its notices.
	senders *core.Signal[[]backend.NoticeSender]
	sender  *core.Signal[string]
	service *pager[backend.Notification]
}

func (a *App) newMessageCenter(cx *core.Scope) *messageCenter {
	notices := func(kind backend.NoticeKind) *pager[backend.Notification] {
		return newBatchPager(cx, func(page int) func(context.Context) (pageBatch[backend.Notification], error) {
			return func(ctx context.Context) (pageBatch[backend.Notification], error) {
				r, err := a.backend.Notifications(ctx, kind, page)
				batch := pageBatch[backend.Notification]{items: r.Items, hasMore: r.HasMore}
				// The server clears the list's unread count when serving its first page.
				if page == 1 {
					batch.apply = a.refreshUnread
				}
				return batch, err
			}
		}, func(n backend.Notification) string { return n.ID })
	}
	m := &messageCenter{
		notices:       notices(backend.NoticesAll),
		likes:         notices(backend.NoticesLikes),
		follows:       notices(backend.NoticesFollows),
		conversations: a.newConversationPager(cx),
		updating:      core.NewSignal(cx, false),
		senders:       core.NewSignalFunc(cx, []backend.NoticeSender(nil), nil),
		sender:        core.NewSignal(cx, ""),
	}
	m.service = newBatchPager(cx, func(page int) func(context.Context) (pageBatch[backend.Notification], error) {
		selected := m.sender.GetUntracked()
		return func(ctx context.Context) (pageBatch[backend.Notification], error) {
			sender := selected
			var senders []backend.NoticeSender
			if sender == "" {
				var err error
				senders, err = a.backend.NoticeSenders(ctx)
				if err != nil || len(senders) == 0 {
					return pageBatch[backend.Notification]{}, err
				}
				sender = senders[0].Kind
			}
			r, err := a.backend.ServiceNotices(ctx, sender, page)
			batch := pageBatch[backend.Notification]{items: r.Items, hasMore: r.HasMore}
			if page == 1 {
				batch.apply = func() {
					if senders != nil {
						m.senders.Set(senders)
						m.sender.Set(sender)
					}
					a.refreshUnread()
				}
			}
			return batch, err
		}
	}, func(n backend.Notification) string { return n.ID })
	return m
}

func (a *App) newConversationPager(cx *core.Scope) *pager[backend.Conversation] {
	return newPager(cx, func(ctx context.Context, page int) ([]backend.Conversation, bool, error) {
		r, err := a.backend.Conversations(ctx, page)
		return r.Items, r.HasMore, err
	}, func(m backend.Conversation) string { return m.Ukey })
}

// reset drops what the lists loaded, as after signing in or out.
func (m *messageCenter) reset() {
	m.updating.Set(false)
	m.senders.Set(nil)
	m.sender.Set("")
	for _, p := range []*pager[backend.Notification]{m.notices, m.likes, m.follows, m.service} {
		if p.started {
			p.reset()
		}
	}
	if m.conversations.started {
		m.conversations.reset()
	}
}

// messagesPage is the message center.
func (a *App) messagesPage(cx *core.Scope) core.Node {
	unread := a.account.unread.Get
	entry := func(glyph *symbol, title, id string, count func() int) core.Node {
		return tap(title, func() { a.push(routeNotices, id) }, fill.Merge(core.Style{Padding: core.Symmetric(8, 0), Gap: 6, AlignItems: core.AlignCenter, CornerRadius: 12}), "",
			core.View{Style: core.Style{Width: core.Pt(48), Height: core.Pt(48)}, Children: []core.Node{
				core.View{Class: "bg-secondary-container", Style: insetAbs(0).Merge(core.Style{CornerRadius: 16, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}),
					Children: []core.Node{icon(glyph, 24, "text-on-secondary-container")}},
				core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(-4), Right: core.Pt(-6)}, Children: []core.Node{badge(count)}},
			}},
			label(title, textSecondary, 400, "text-on-surface"))
	}
	entries := row(core.Style{Padding: core.Symmetric(8, 8)}, "",
		entry(&symbols.ThumbUp, "点赞", noticesLikes, func() int { return unread().Likes }),
		entry(&symbols.PersonFill, "关注", noticesFollows, func() int { return unread().Follows }),
		entry(&symbols.MailFill, "私信", noticesChats, func() int { return unread().Messages }),
		entry(&symbols.Campaign, "服务通知", noticesService, func() int { return unread().Service }))
	list := a.noticeList(cx, a.messages.notices, listSpec{pushed: true, empty: "暂无通知", header: core.Group{entries, a.replySubscription(cx)}})
	return a.screen(titled("通知中心"), a.notificationActions(cx), list)
}

func (a *App) replySubscription(cx *core.Scope) core.Node {
	ctx, gen := cx.Context(), a.account.gen
	active, loaded, failed, busy := core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, false)
	load := func() {
		failed.Set(false)
		go func() {
			on, err := a.backend.ReplyNotificationSubscription(ctx)
			cx.Post(func() {
				if a.account.gen != gen {
					return
				}
				if err != nil {
					failed.Set(true)
					return
				}
				active.Set(on)
				loaded.Set(true)
			})
		}()
	}
	load()
	return core.Dynamic(func(*core.Scope) core.Node {
		if failed.Get() {
			return row(core.Style{Padding: core.Symmetric(4, 12)}, "", textButton("重试加载回复提醒", load))
		}
		if !loaded.Get() {
			return nil
		}
		switcher := m3Switch(active.Get, func(on bool) {
			if a.account.gen != gen {
				return
			}
			busy.Set(true)
			go func() {
				err := a.backend.SetReplyNotificationSubscription(ctx, on)
				cx.Post(func() {
					if a.account.gen != gen {
						return
					}
					busy.Set(false)
					if err != nil {
						a.notice("设置回复提醒失败：" + err.Error())
						return
					}
					active.Set(on)
				})
			}()
		}, "订阅回复提醒")
		switcher.Disabled = busy.Get
		return row(core.Style{Padding: core.Symmetric(8, 16), AlignItems: core.AlignCenter, Gap: 12}, "bg-surface-container-low",
			core.Text{Content: "订阅回复提醒", Class: "text-on-surface", Style: fill.Merge(textStyle(textSecondary, 500))},
			switcher)
	})
}

func (a *App) notificationActions(cx *core.Scope) core.Node {
	button := func(glyph *symbol, title string, press func()) core.Node {
		view := iconAction(glyph, title, press)
		view.Disabled = a.messages.updating.Get
		view.Style.Disabled = &core.Style{Opacity: core.Alpha(0.4)}
		return view
	}
	return row(core.Style{AlignItems: core.AlignCenter, FlexShrink: core.NoShrink}, "",
		button(&symbols.DoneAll, "全部已读", func() { a.updateNotifications(false) }),
		button(&symbols.Delete, "清除通知", func() {
			cx.ShowAlert(core.AlertConfig{Title: "清除通知？", Message: "将删除通知中心的评论、回复和提及通知。", Cancelable: true,
				Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "清除", Role: core.AlertDestructive}},
			}, func(choice int) {
				if choice == 1 {
					a.updateNotifications(true)
				}
			})
		}))
}

func (a *App) updateNotifications(clear bool) {
	m := a.messages
	gen := a.account.gen
	if m.updating.GetUntracked() || a.account.uid.GetUntracked() == "" {
		return
	}
	work, title, success := a.backend.MarkNotificationsRead, "标记已读", "已全部标为已读"
	if clear {
		work, title, success = a.backend.ClearNotifications, "清除通知", "通知已清除"
	}
	m.updating.Set(true)
	backgroundErr(a, work, func(err error) {
		if a.account.gen != gen {
			return
		}
		m.updating.Set(false)
		if err != nil {
			a.notice(title + "失败：" + err.Error())
			return
		}
		if clear {
			m.notices.reset()
		} else {
			m.notices.restart()
		}
		a.refreshUnread()
		a.notice(success)
	})
}

// noticesPage is a list of the message center opened from its entries.
func (a *App) noticesPage(cx *core.Scope, id string) core.Node {
	m := a.messages
	switch id {
	case noticesLikes:
		return a.screen(titled("点赞"), nil, a.noticeList(cx, m.likes, listSpec{pushed: true, empty: "暂无点赞"}))
	case noticesFollows:
		return a.screen(titled("关注"), nil, a.noticeList(cx, m.follows, listSpec{pushed: true, empty: "暂无新关注"}))
	case noticesService:
		return a.screen(titled("服务通知"), nil, a.serviceNotices(cx))
	}
	return a.conversationsPage(cx)
}

func (a *App) noticeList(cx *core.Scope, p *pager[backend.Notification], spec listSpec) core.Node {
	if p.started {
		p.reload()
	}
	return pagerList(cx, p, spec, a.noticeRow)
}

// noticeRow is a notice of an account: who wrote, what, and when.
func (a *App) noticeRow(cx *core.Scope, get func() backend.Notification, _ core.ListRow) core.Node {
	return a.messageRow(cx,
		func() backend.Author { n := get(); return backend.Author{Name: n.Title, AvatarURL: n.AvatarURL} },
		func() string { return get().Title },
		core.Text{ContentFunc: func() string { return get().Summary }, MaxLines: 2, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)},
		func() string { return formatTime(time.Now(), get().CreatedAt) }, func() bool { return get().Unread },
		func() { a.openURL(get().URL) })
}

// serviceNotices are the notices of the site itself: a chip for each of
// their senders over the notices of the picked one.
func (a *App) serviceNotices(cx *core.Scope) core.Node {
	m := a.messages
	if m.service.started {
		m.service.reload()
	}
	chips := core.Dynamic(func(cx *core.Scope) core.Node {
		senders := m.senders.Get()
		if len(senders) == 0 {
			return core.Group{}
		}
		kids := make([]core.Node, len(senders))
		for i, sender := range senders {
			kids[i] = compactChip(sender.Name, func() bool { return m.sender.Get() == sender.Kind }, func() {
				if m.sender.GetUntracked() != sender.Kind {
					m.sender.Set(sender.Kind)
					m.service.reset()
				}
			})
		}
		return sideScroll{Style: core.Style{FlexGrow: 0}, Children: []core.Node{
			row(core.Style{Padding: core.Symmetric(8, 16), Gap: 8}, "", kids...)}}
	})
	return column(fill, "", chips,
		pagerList(cx, m.service, listSpec{empty: "暂无通知"},
			func(cx *core.Scope, get func() backend.Notification, _ core.ListRow) core.Node {
				body := column(core.Style{Padding: core.Symmetric(12, 16), Gap: 6}, "",
					row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
						core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 500))},
						labelFunc(func() string { return formatTime(time.Now(), get().CreatedAt) }, textCaption, 400, "text-on-surface-variant")),
					core.Text{ContentFunc: func() string { return get().Summary }, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)},
					core.Dynamic(func(cx *core.Scope) core.Node {
						if get().Action == "" {
							return core.Group{}
						}
						return row(core.Style{Padding: core.Edges{Top: 4}, AlignItems: core.AlignCenter}, "",
							core.Text{ContentFunc: func() string { return get().Action }, Class: "text-primary", Style: fill.Merge(textStyle(textSecondary, 500))},
							icon(&symbols.ChevronRight, 20, "text-on-surface-variant"))
					}))
				return column(core.Style{Padding: core.Symmetric(4, 16)}, "",
					tap("通知", func() { a.openURL(get().URL) }, core.Style{CornerRadius: 12}, "bg-surface-container-low", body))
			}),
		a.serviceNoticeActions())
}

func (a *App) serviceNoticeActions() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		var actions []core.Node
		switch a.messages.sender.Get() {
		case "notify_system":
			help := func(title, query string) core.Node {
				return textButton(title, func() { a.openServiceHelp(cx, title, query) })
			}
			actions = []core.Node{
				help("常见问题", "c=help&m=questionNew"),
				help(accountAppealTitle, "c=complaint"),
				help("帮助与反馈", "c=help&m=list"),
			}
		case "notify_activity":
			actions = []core.Node{textButton("最新活动", func() { a.openList("活动", "/page?url=V11_ACTIVITIES") })}
		}
		return column(core.Style{FlexShrink: core.NoShrink, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, "bg-surface-container-low",
			row(core.Style{JustifyContent: core.JustifySpaceEvenly, AlignItems: core.AlignCenter}, "", actions...))
	})
}

func (a *App) openServiceHelp(cx *core.Scope, title, query string) {
	const host = "m.coolapk.com"
	header := a.backend.SessionCookie()
	if header == "" {
		a.openLogin()
		return
	}
	session, err := http.ParseCookie(header)
	if err != nil {
		a.notice("无法同步网页登录状态")
		return
	}
	cookies := make([]core.WebCookie, 0, len(session))
	for _, cookie := range session {
		cookies = append(cookies, core.WebCookie{
			Name: cookie.Name, Value: cookie.Value, Domain: host, Secure: true, HTTPOnly: true,
		})
	}
	cx.SetWebCookies(cookies, func(err error) {
		if err != nil {
			a.notice("无法同步网页登录状态")
			return
		}
		a.openWebPage(title, "https://"+host+"/mp/do?"+query)
	})
}

// messageRow is a three-line Material 3 list item with an unread dot.
func (a *App) messageRow(cx *core.Scope, who func() backend.Author, title func() string, summary core.Node, when func() string, unread func() bool, open func()) core.Node {
	body := row(core.Style{Padding: core.Symmetric(12, 16), Gap: 16}, "bg-background",
		a.avatar(cx, who, 40),
		column(fill.Merge(core.Style{Gap: 4}), "",
			row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
				core.Text{ContentFunc: func() string { return displayName(title()) }, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 500))},
				core.Text{ContentFunc: when, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)},
				core.Dynamic(func(cx *core.Scope) core.Node {
					if !unread() {
						return core.Group{}
					}
					return core.View{Class: "bg-primary", Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4}}
				})),
			summary,
		),
	)
	if open == nil {
		return body
	}
	return tap("消息", open, core.Style{}, "", body)
}
