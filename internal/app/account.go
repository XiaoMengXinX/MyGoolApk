package app

import (
	"context"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const (
	accountFollows     = "account:follows"
	accountCollections = "account:collections"
	accountReplies     = "account:replies"
)

// accountState is the signed-in profile and the message-center badges. The
// session itself lives in the backend; uid mirrors it for the views.
type accountState struct {
	uid          *core.Signal[string]
	profile      *core.Signal[backend.UserProfile]
	loaded       *core.Signal[bool]
	err          *core.Signal[string]
	unread       *core.Signal[backend.UnreadCounts]
	loading      bool
	gen          int
	unreadGen    int
	profilePins  *core.Signal[int]
	profileEdit  *core.Signal[func(*backend.UserProfile)]
	collections  *core.Signal[int]
	cards        *core.Signal[[]backend.AccountCard]
	cardLayout   *core.Signal[accountCardLayout]
	shortcuts    *core.Signal[[]string]
	cardsLoading bool
	cardsGen     int
}

func (a *App) newAccountState(cx *core.Scope) {
	uid := a.backend.SessionUID()
	a.account = accountState{
		uid:         core.NewSignal(cx, uid),
		profile:     core.NewSignalFunc(cx, backend.UserProfile{}, nil),
		loaded:      core.NewSignal(cx, false),
		err:         core.NewSignal(cx, ""),
		unread:      core.NewSignal(cx, backend.UnreadCounts{}),
		profilePins: core.NewSignal(cx, 0),
		profileEdit: core.NewSignalFunc[func(*backend.UserProfile)](cx, nil, nil),
		collections: core.NewSignal(cx, 0),
		cards:       core.NewSignalFunc(cx, []backend.AccountCard(nil), nil),
		cardLayout:  core.NewSignalFunc(cx, a.local.AccountCards[uid], nil),
		shortcuts:   core.NewSignalFunc(cx, a.local.AccountShortcuts[uid], nil),
	}
}

func (a *App) applyProfileEdit(edit func(*backend.UserProfile)) {
	public := a.account.profile.GetUntracked()
	edit(&public)
	a.account.profile.Set(public)
	a.account.profileEdit.Set(edit)
}

// requireLogin sends a guest to the login page and reports whether a
// write may go ahead.
func (a *App) requireLogin() bool {
	if a.backend.SessionUID() != "" {
		return true
	}
	a.openLogin()
	return false
}

// ensureAccount loads the profile of a restored session once.
func (a *App) ensureAccount() {
	s := &a.account
	if s.uid.GetUntracked() == "" || s.loaded.GetUntracked() || s.loading || s.err.GetUntracked() != "" {
		return
	}
	a.loadAccount()
}

func (a *App) loadAccount() {
	s := &a.account
	uid := a.backend.SessionUID()
	s.uid.Set(uid)
	s.loading = true
	s.gen++
	gen := s.gen
	background(a, func(ctx context.Context) (backend.UserProfile, error) { return a.backend.User(ctx, uid) },
		func(profile backend.UserProfile, err error) {
			if gen != s.gen {
				return
			}
			s.loading = false
			if err != nil {
				s.err.Set(err.Error())
			} else {
				s.profile.Set(profile)
				s.loaded.Set(true)
				s.err.Set("")
			}
		})
	a.refreshUnread()
}

// refreshUnread reads the message-center badges again, as the account opens
// the places that show them.
func (a *App) refreshUnread() {
	s := &a.account
	uid := s.uid.GetUntracked()
	if uid == "" {
		return
	}
	gen := s.gen
	s.unreadGen++
	unreadGen := s.unreadGen
	hidden := a.local.HiddenServiceNotices[uid]
	background(a, func(ctx context.Context) (backend.UnreadCounts, error) {
		unread, err := a.backend.UnreadCounts(ctx)
		if err != nil || unread.Service <= 0 || len(hidden) == 0 {
			return unread, err
		}
		groups, err := a.backend.NoticeSenders(ctx)
		if err != nil {
			diaglog.Debugf("notifications: keeping server badges, service categories unavailable: %v", err)
			return unread, nil
		}
		return visibleUnread(unread, groups, hidden), nil
	}, func(unread backend.UnreadCounts, err error) {
		if err == nil && gen == s.gen && unreadGen == s.unreadGen {
			s.unread.Set(unread)
		}
	})
}

func visibleUnread(u backend.UnreadCounts, groups []backend.NoticeSender, hidden []string) backend.UnreadCounts {
	total, muted := 0, 0
	for _, g := range groups {
		total += g.Unread
		if slices.Contains(hidden, g.Kind) {
			muted += g.Unread
		}
	}
	if total != u.Service {
		diaglog.Debugf("notifications: service unread mismatch groups=%d service=%d", total, u.Service)
		return u
	}
	if u.Badge >= u.Service+u.Messages {
		u.Badge -= muted
	} else {
		diaglog.Debugf("notifications: badge mismatch badge=%d service=%d messages=%d", u.Badge, u.Service, u.Messages)
	}
	u.Service -= muted
	return u
}

// accountAvatar is the signed-in user's picture, or a gray disc for a guest.
func (a *App) accountAvatar(cx *core.Scope, size core.Points) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		a.ensureAccount()
		if !a.account.loaded.Get() {
			return guestAvatar(size)
		}
		return a.avatar(cx, func() backend.Author { return a.account.profile.Get().Author }, size)
	})
}

// guestAvatar stands for an account that is not signed in: a gray disc, not
// the theme's color, which an account's own picture would take the place of.
func guestAvatar(size core.Points) core.Node {
	return column(core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2, AlignItems: core.AlignCenter,
		JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}, "bg-surface-container-highest",
		icon(&symbols.Person, size*0.6, "text-on-surface-variant"))
}

const meCardGap core.Points = 16

// mePage is the account tab: the profile, then the lists and settings.
func (a *App) mePage(cx *core.Scope) core.Node {
	return centeredPage(a.accountContent(cx))
}

func (a *App) accountContent(cx *core.Scope) core.Node {
	s := &a.account
	var scroll core.Ref
	signedIn := func() bool { return s.uid.Get() != "" }
	// The cards load at launch and again each time the page is selected.
	cx.Effect(func() {
		if signedIn() && (a.tab.Get() == 3 || s.cards.GetUntracked() == nil) {
			a.loadAccountCards()
		}
	})
	head := core.Dynamic(func(cx *core.Scope) core.Node {
		a.ensureAccount()
		switch {
		case !signedIn():
			return a.guestCard()
		case s.loaded.Get():
			return a.profileCard(cx)
		case s.err.Get() != "":
			return errorBanner(s.err.Get(), func() { s.err.Set(""); a.loadAccount() }, nil)
		}
		return column(core.Style{Height: core.Pt(96), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "", spinner())
	})
	shortcuts := core.Dynamic(func(cx *core.Scope) core.Node {
		a.account.uid.Get()
		return a.myShortcuts(cx)
	})
	messages := core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{
		iconAction(&symbols.Mail, "消息", func() { a.push(routeMessages, "") }),
		core.View{
			Style:         core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Overflow: core.Hidden},
			PointerEvents: core.PointerEventsNone,
			Children:      []core.Node{badge(func() int { return s.unread.Get().Total() })},
		},
	}}
	var scan core.Node
	if !cx.Env().Desktop() {
		scan = iconAction(&symbols.QrCodeScanner, "扫一扫", func() { a.push(routeQRScanner, "") })
	}
	manage := iconAction(&symbols.Person, "账号管理", func() { a.push(routeAccounts, "") })
	settings := iconAction(&symbols.Settings, "设置", a.openSettings)
	if isGlassUI(cx) {
		env := a.cx.Env()
		header := core.View{
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{FlexShrink: core.NoShrink},
			StyleFunc:     func() core.Style { return core.Style{Padding: core.Edges{Top: max(env.SafeArea().Top, 8), Bottom: 6}} },
			Children: []core.Node{
				through(row(core.Style{Height: core.Pt(glassChannelBarHeight(cx)), Padding: core.Edges{Left: 16, Right: 12}, Gap: 8, AlignItems: core.AlignCenter}, "",
					core.Text{Content: "我的", Style: fill.Merge(core.Style{FontSize: zoomed(26), LineHeight: zoomed(32), FontWeight: 700}), Class: "text-on-surface"},
					scan, core.Show{When: signedIn, Then: func(*core.Scope) core.Node { return messages }}, manage, settings,
				)),
			},
		}
		return glassFloatingHeader(cx, header, func(cx *core.Scope) core.Node {
			return core.Scroll{Ref: &scroll, HideIndicator: true, Style: fill, Children: []core.Node{
				column(core.Style{Padding: core.Edges{Top: 4, Right: 16, Bottom: meCardGap, Left: 16}, Gap: meCardGap}, "",
					glassTopSpacer(cx),
					head,
					column(core.Style{}, "", shortcuts, a.accountCardSection(&scroll)),
					bottomSpace(8, false),
				),
			}}
		})
	}
	bar := a.topBar(
		core.Text{Content: "我的", Style: fill.Merge(textStyle(textTitle, 400)), Class: "text-on-surface"},
		scan, core.Show{When: signedIn, Then: func(*core.Scope) core.Node { return messages }}, manage, settings).(core.View)
	cards := func(cx *core.Scope) core.Node {
		return navBarScroller(cx, core.Scroll{Ref: &scroll, Style: fill, Children: []core.Node{
			glassTopSpacer(cx),
			column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Bottom: meCardGap, Left: 16}, Gap: meCardGap}, "",
				head, column(core.Style{}, "", shortcuts, a.accountCardSection(&scroll))),
			bottomSpace(0, false),
		}})
	}
	if a.frostedBars() {
		bar.Class = ""
		return glassFloatingHeader(cx, bar, cards)
	}
	return column(fill, "bg-background", bar, cards(cx))
}

const routeAccountArticles = "account-articles"

func (a *App) myArticlesPage(cx *core.Scope, uid string) core.Node {
	const title = "我的图文"
	p := a.userEntriesPager(cx, uid, title, backend.UserFeedArticles)
	return a.screen(titled(title), nil, a.postList(cx, p, listSpec{pushed: true, empty: "暂无图文"}))
}

const accountRatings = "account:ratings"

func accountTabs(source string) []pageTab {
	switch source {
	case accountFollows:
		return []pageTab{
			{Title: "话题", Kind: tabPage, URL: backend.MyTopicsURL},
			{Title: "数码", Kind: tabPage, URL: backend.MyProductsURL},
		}
	case accountCollections:
		return []pageTab{
			{Title: "云端收藏", Kind: tabPage, URL: backend.MyCollectionsURL},
			{Title: "云端关注", Kind: tabPage, URL: backend.FollowedCollectionsURL},
			{Title: "本地收藏", Kind: tabLocal},
		}
	case accountReplies:
		return []pageTab{
			{Title: "我的回复", Kind: tabPage, URL: backend.MyRepliesURL},
			{Title: "我收到的回复", Kind: tabPage, URL: backend.RepliesToMeURL},
		}
	}
	return nil
}

func (a *App) myRatingsPage(cx *core.Scope) core.Node {
	tabs := core.NewSignalFunc(cx, []backend.TopicTab(nil), nil)
	errText := core.NewSignal(cx, "")
	uid := a.backend.SessionUID()
	load := func() {
		errText.Set("")
		background(a, func(ctx context.Context) ([]backend.TopicTab, error) {
			return a.backend.UserRatingTabs(ctx, uid)
		}, func(result []backend.TopicTab, err error) {
			if err != nil {
				errText.Set(err.Error())
				return
			}
			tabs.Set(append([]backend.TopicTab{}, result...))
		})
	}
	load()
	return a.glassScreen(cx, titled("我的点评"), nil, func(cx *core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			if err := errText.Get(); err != "" {
				return pageStatus(cx, "加载失败", err, "重试", load)
			}
			items := tabs.Get()
			if items == nil {
				return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
			}
			if len(items) == 0 {
				return pageStatus(cx, "暂无点评", "", "", nil)
			}
			pages := make([]pageTab, len(items))
			for i, item := range items {
				pages[i] = pageTab{Title: item.Title, Kind: tabPage, URL: item.URL}
			}
			g := a.newTabGroup(cx, pages, 0)
			g.pushed = true
			return g.view(cx, nil)
		})
	})
}

func (a *App) guestCard() core.Node {
	var action core.Node = tonalButton("登录", a.openLogin)
	if glassUI {
		action = filledButton("登录", func() bool { return true }, a.openLogin)
	}
	return row(core.Style{Padding: core.All(16), Gap: 16, AlignItems: core.AlignCenter, CornerRadius: 28, BorderCurve: cornerCurve}, "bg-surface-container-low",
		guestAvatar(56),
		column(fill, "", label("未登录", textBody, 500, "text-on-surface")),
		action,
	)
}

func (a *App) profileCard(cx *core.Scope) core.Node {
	profile := func() backend.UserProfile { return a.account.profile.Get() }
	author := func() backend.Author { return profile().Author }
	name := authorName(cx, author, textTitle)
	name.Style.FlexShrink, name.Style.MinWidth = core.Shrink(1), core.Pt(0)
	stat := func(n func() int, name string) core.Node {
		return column(fill.Merge(core.Style{Gap: 2, AlignItems: core.AlignCenter}), "",
			core.Text{ContentFunc: func() string { return formatCount(n()) }, Class: "text-on-surface", Style: textStyle(textBody, 600)},
			label(name, textCaption, 400, "text-on-surface-variant"))
	}
	return tap("我的主页", func() { a.openUser(author()) }, core.Style{Padding: core.All(16), Gap: 16, CornerRadius: 28, BorderCurve: cornerCurve, Overflow: core.Hidden}, "bg-surface-container-low",
		row(core.Style{Gap: 16, AlignItems: core.AlignCenter}, "",
			a.avatar(cx, author, 56),
			column(fill.Merge(core.Style{Gap: 4}), "",
				row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
					name,
					core.Dynamic(func(cx *core.Scope) core.Node {
						if profile().Level <= 0 {
							return core.Group{}
						}
						return tonalPill(func() string { return "Lv." + formatCount(profile().Level) })
					})),
				label("查看个人主页", textSecondary, 400, "text-on-surface-variant")),
			icon(&symbols.ChevronRight, 24, "text-on-surface-variant")),
		row(core.Style{}, "",
			stat(func() int { return profile().FeedCount }, "动态"),
			stat(func() int { return profile().FollowCount }, "关注"),
			stat(func() int { return profile().FansCount }, "粉丝")),
	)
}
