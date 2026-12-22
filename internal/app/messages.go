package app

import (
	"context"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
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
	sender                  *core.Signal[string]
}

func (a *App) newMessageCenter(cx *core.Scope) *messageCenter {
	notices := func(kind backend.NoticeKind) *pager[backend.Notification] {
		p := newBatchPager(cx, func(page int, cursor backend.ListCursor) func(context.Context) (pageBatch[backend.Notification], error) {
			return func(ctx context.Context) (pageBatch[backend.Notification], error) {
				r, err := a.backend.Notifications(ctx, kind, page, cursor)
				batch := pageBatch[backend.Notification]{items: r.Items, hasMore: r.HasMore, cursor: r.Cursor}
				// The server clears the list's unread count when serving its first page.
				if page == 1 {
					batch.apply = a.refreshUnread
				}
				return batch, err
			}
		}, func(n backend.Notification) string { return n.ID })
		p.filter = func(rows []backend.Notification) []backend.Notification {
			f := a.blockFilter(false)
			return slices.DeleteFunc(slices.Clone(rows), func(n backend.Notification) bool { return f.HidesUser(n.SenderUID) })
		}
		a.watchBlocks(cx, p.refilter)
		return p
	}
	return &messageCenter{
		notices:       notices(backend.NoticesAll),
		likes:         notices(backend.NoticesLikes),
		follows:       notices(backend.NoticesFollows),
		conversations: a.newConversationPager(cx),
		updating:      core.NewSignal(cx, false),
		sender:        core.NewSignal(cx, ""),
	}
}

func (a *App) newConversationPager(cx *core.Scope) *pager[backend.Conversation] {
	p := newCursorPager(cx, func(ctx context.Context, page int, cursor backend.ListCursor) (pageBatch[backend.Conversation], error) {
		r, err := a.backend.Conversations(ctx, page, cursor)
		return pageBatch[backend.Conversation]{items: r.Items, hasMore: r.HasMore, cursor: r.Cursor}, err
	}, func(m backend.Conversation) string { return m.Ukey })
	p.filter = func(rows []backend.Conversation) []backend.Conversation {
		f := a.blockFilter(false)
		return slices.DeleteFunc(slices.Clone(rows), func(c backend.Conversation) bool { return f.HidesUser(c.UID) })
	}
	a.watchBlocks(cx, p.refilter)
	return p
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
	return a.glassScreen(cx, titled("通知中心"), a.notificationActions(cx), func(cx *core.Scope) core.Node {
		return a.noticeList(cx, a.messages.notices, listSpec{pushed: true, empty: "暂无通知", header: core.Group{entries, a.replySubscription(cx)}})
	})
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
		switcher := appSwitch(active.Get, busy.Get, func(on bool) {
			if a.account.gen != gen {
				return
			}
			busy.Set(true)
			backgroundErr(a, func(ctx context.Context) error { return a.backend.SetReplyNotificationSubscription(ctx, on) }, func(err error) {
				if err != nil {
					a.notice("设置回复提醒失败：" + err.Error())
				}
				if cx.Disposed() {
					return
				}
				busy.Set(false)
				if err == nil {
					active.Set(on)
				}
			})
		}, "订阅回复提醒")
		return row(core.Style{Padding: core.Symmetric(8, 16), AlignItems: core.AlignCenter, Gap: 12}, "bg-surface-container-low",
			core.Text{Content: "订阅回复提醒", Class: "text-on-surface", Style: fill.Merge(textStyle(textSecondary, 500))},
			switcher)
	})
}

func (a *App) notificationActions(cx *core.Scope) core.Node {
	button := func(glyph *symbol, title string, press func()) core.Node {
		view := iconActionWithDisabled(glyph, title, press, a.messages.updating.Get)
		view.Style.Disabled = &core.Style{Opacity: core.Alpha(0.4)}
		return view
	}
	return row(core.Style{AlignItems: core.AlignCenter, Gap: 8, FlexShrink: core.NoShrink}, "",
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
		return a.glassScreen(cx, titled("点赞"), nil, func(cx *core.Scope) core.Node {
			return a.noticeList(cx, m.likes, listSpec{pushed: true, empty: "暂无点赞"})
		})
	case noticesFollows:
		return a.glassScreen(cx, titled("关注"), nil, func(cx *core.Scope) core.Node {
			return a.noticeList(cx, m.follows, listSpec{pushed: true, empty: "暂无新关注"})
		})
	case noticesService:
		return a.serviceNotices(cx)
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
	groups := core.NewResource(cx, nil, func(ctx context.Context, _ struct{}, _ core.ResourceInfo) ([]backend.NoticeSender, error) {
		return a.backend.NoticeSenders(ctx)
	})
	uid := a.account.uid.GetUntracked()
	hidden := core.NewSignalFunc(cx, a.local.HiddenServiceNotices[uid], nil)
	selected := a.messages.sender
	visible := core.NewMemoFunc(cx, func() []backend.NoticeSender {
		senders, _ := groups.Get()
		off := hidden.Get()
		return slices.DeleteFunc(slices.Clone(senders), func(g backend.NoticeSender) bool { return slices.Contains(off, g.Kind) })
	}, nil)
	current := core.NewMemo(cx, func() string {
		senders := visible.Get()
		if len(senders) == 0 {
			return ""
		}
		kind := selected.Get()
		if slices.ContainsFunc(senders, func(g backend.NoticeSender) bool { return g.Kind == kind }) {
			return kind
		}
		return senders[0].Kind
	})
	editing := core.NewSignal(cx, false)
	manage := func() {
		diaglog.Infof("notifications: opened service categories")
		editing.Set(true)
	}
	settings := core.Dynamic(func(*core.Scope) core.Node {
		senders, _ := groups.Get()
		if len(senders) == 0 {
			return nil
		}
		return iconAction(&symbols.Settings, "通知类别", manage)
	})
	sheet := sheetFor(editing.Get, false, func(cx *core.Scope, _ bool, open func() bool) core.Node {
		senders, _ := groups.Get()
		return a.serviceCategorySheet(cx, open, senders, hidden.GetUntracked(), func(next []string) {
			diaglog.Infof("notifications: closed service categories hidden=%d", len(next))
			editing.Set(false)
			if slices.Equal(next, hidden.GetUntracked()) {
				return
			}
			if a.local.HiddenServiceNotices == nil {
				a.local.HiddenServiceNotices = make(map[string][]string)
			}
			a.local.HiddenServiceNotices[uid] = next
			a.saveLocalState()
			selected.Set(current.GetUntracked())
			hidden.Set(next)
			a.refreshUnread()
		})
	})
	chips := core.Dynamic(func(cx *core.Scope) core.Node {
		senders := visible.Get()
		if len(senders) == 0 {
			return nil
		}
		kids := make([]core.Node, len(senders))
		for i, sender := range senders {
			kids[i] = compactChip(sender.Name, func() bool { return current.Get() == sender.Kind }, func() {
				diaglog.Infof("notifications: selected service category index=%d", i)
				selected.Set(sender.Kind)
			})
		}
		return sideScroll{Style: core.Style{FlexGrow: 0}, Children: []core.Node{
			row(core.Style{Padding: core.Symmetric(8, 16), Gap: 8}, "", kids...)}}
	})
	status := func(cx *core.Scope) core.Node {
		if groups.Loading() {
			return topLoading()
		}
		if err := groups.Err(); err != nil {
			return statusBlock("加载失败", err.Error(), "重试", groups.Refetch)
		}
		if senders, _ := groups.Get(); len(senders) == 0 {
			return statusBlock("暂无通知", "", "刷新", groups.Refetch)
		}
		if current.Get() == "" {
			return statusBlock("已隐藏所有通知类别", "", "管理通知类别", manage)
		}
		return nil
	}
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if node := status(cx); node != nil {
			return column(fill, "", glassTopSpacer(cx), node)
		}
		return a.serviceNoticeList(cx, current.Get())
	})
	return a.glassScreen(cx, titled("服务通知"), settings, func(*core.Scope) core.Node {
		return core.Group{body, sheet}
	}, chips)
}

func (a *App) serviceCategorySheet(cx *core.Scope, open func() bool, senders []backend.NoticeSender, hidden []string, save func([]string)) core.Node {
	draft := core.NewSignalFunc(cx, hidden, nil)
	close := func() { save(draft.GetUntracked()) }
	rows := make([]core.Node, 0, len(senders))
	for _, sender := range senders {
		rows = append(rows, toggleOptionRow(sender.Name, "", func() bool {
			return !slices.Contains(draft.Get(), sender.Kind)
		}, nil, func(on bool) {
			off := slices.DeleteFunc(slices.Clone(draft.GetUntracked()), func(kind string) bool { return kind == sender.Kind })
			if !on {
				off = append(off, sender.Kind)
			}
			draft.Set(off)
		}))
	}
	header := row(core.Style{AlignItems: core.AlignCenter}, "", label("通知类别", textTitle, 500, "text-on-surface"), spacer, textButton("完成", close))
	return a.bottomSheetWithHeader(open, close, header,
		label("仅在本机隐藏当前账号的通知，重新开启后可查看历史消息。", textSecondary, 400, "text-on-surface-variant"),
		sheetScroll(core.Scroll{StyleFunc: func() core.Style { return core.Style{MaxHeight: core.Pt(cx.Env().Window().Height / 2)} }, Children: []core.Node{sheetRows(rows...)}}))
}

func (a *App) serviceNoticeList(cx *core.Scope, sender string) core.Node {
	p := newCursorPager(cx, func(ctx context.Context, page int, cursor backend.ListCursor) (pageBatch[backend.Notification], error) {
		r, err := a.backend.ServiceNotices(ctx, sender, page, cursor)
		batch := pageBatch[backend.Notification]{items: r.Items, hasMore: r.HasMore, cursor: r.Cursor}
		if page == 1 {
			batch.apply = a.refreshUnread
		}
		return batch, err
	}, func(n backend.Notification) string { return n.ID })
	// On glass the help buttons float over the list's end, which leaves room for them.
	glass := isGlassUI(cx)
	spec := listSpec{empty: "暂无通知"}
	if glass {
		spec.bottom = 72
	}
	list := pagerList(cx, p, spec,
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
		})
	if glass {
		return core.View{Style: fill, Children: []core.Node{list, a.serviceNoticeActions(sender, true)}}
	}
	return column(fill, "", list, a.serviceNoticeActions(sender, false))
}

// serviceNoticeActions are a sender's help links: a bar under the list, or
// on glass, buttons floating over its end.
func (a *App) serviceNoticeActions(sender string, floating bool) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		var actions []core.Node
		switch sender {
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
		if floating {
			if len(actions) == 0 {
				return core.Group{}
			}
			return row(core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0),
				Padding: core.Edges{Bottom: 8}, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea},
				JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter, Gap: 12, PointerEvents: core.PointerEventsBoxNone}, "", actions...)
		}
		return column(core.Style{FlexShrink: core.NoShrink, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, "bg-surface-container-low",
			row(core.Style{JustifyContent: core.JustifySpaceEvenly, AlignItems: core.AlignCenter}, "", actions...))
	})
}

func (a *App) openServiceHelp(cx *core.Scope, title, query string) {
	const host = "m.coolapk.com"
	a.withWebSession(cx, host, func() { a.openWebPage(title, "https://"+host+"/mp/do?"+query) })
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
