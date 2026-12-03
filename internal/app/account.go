package app

import (
	"context"
	"errors"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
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
	collections  *core.Signal[int]
	cards        *core.Signal[[]backend.AccountCard]
	cardLayout   *core.Signal[accountCardLayout]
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
		collections: core.NewSignal(cx, 0),
		cards:       core.NewSignalFunc(cx, []backend.AccountCard(nil), nil),
		cardLayout:  core.NewSignalFunc(cx, a.local.AccountCards[uid], nil),
	}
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
	if s.uid.GetUntracked() == "" {
		return
	}
	gen := s.gen
	s.unreadGen++
	unreadGen := s.unreadGen
	background(a, a.backend.UnreadCounts, func(unread backend.UnreadCounts, err error) {
		if err == nil && gen == s.gen && unreadGen == s.unreadGen {
			s.unread.Set(unread)
		}
	})
}

// resetAccount forgets the signed-in profile after signing in or out.
func (a *App) resetAccount() {
	s := &a.account
	s.gen++
	s.loading = false
	uid := a.backend.SessionUID()
	s.uid.Set(uid)
	s.cardsGen++
	s.cardsLoading = false
	s.cards.Set(nil)
	s.cardLayout.Set(a.local.AccountCards[uid])
	s.profile.Set(backend.UserProfile{})
	s.loaded.Set(false)
	s.err.Set("")
	s.unread.Set(backend.UnreadCounts{})
	a.messages.reset()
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

// refreshSession checks the saved session at launch, alongside the first
// pages, as the official clients do.
func (a *App) refreshSession() {
	if a.account.uid.GetUntracked() == "" {
		return
	}
	backgroundErr(a, a.backend.RefreshSession, func(err error) {
		if errors.Is(err, backend.ErrSignedOut) {
			a.signedOut()
			a.notice("登录已失效，请重新登录")
		}
	})
}

func (a *App) logout() {
	if err := a.backend.Logout(); err != nil {
		a.notice("退出失败：" + err.Error())
		return
	}
	a.signedOut()
}

// signedOut shows the app as a guest's after the session ended.
func (a *App) signedOut() {
	a.resetAccount()
	a.home.GetUntracked().reload(tabFollow, tabHeadline)
	a.cx.ClearWebsiteData(func(err error) {
		if err != nil {
			a.notice("清除网页登录状态失败：" + err.Error())
		}
	})
}

const meCardGap core.Points = 16

// mePage is the account tab: the profile, then the lists and settings.
func (a *App) mePage(cx *core.Scope) core.Node {
	s := &a.account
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
		if !signedIn() {
			return listGroup(listItem(&symbols.History, "浏览历史", nil, a.openHistory))
		}
		return a.myShortcuts()
	})
	messages := core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{
		iconAction(&symbols.Mail, "消息", func() { a.push(routeMessages, "") }),
		core.View{
			Style:         core.Style{Position: core.Absolute, Top: core.Pt(2), Right: core.Pt(2), Overflow: core.Hidden},
			PointerEvents: core.PointerEventsNone,
			Children:      []core.Node{badge(func() int { return s.unread.Get().Total() })},
		},
	}}
	return column(fill, "bg-background",
		a.topBar(
			core.Text{Content: "我的", Style: fill.Merge(textStyle(textTitle, 400)), Class: "text-on-surface"},
			core.Show{When: signedIn, Then: func(*core.Scope) core.Node { return messages }},
			iconAction(&symbols.Settings, "设置", a.openSettings)),
		core.Scroll{Style: fill, Children: []core.Node{
			column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Bottom: meCardGap, Left: 16}, Gap: meCardGap}, "",
				head, column(core.Style{}, "", shortcuts, a.accountCardSection())),
		}},
	)
}

func (a *App) myShortcuts() core.Node {
	item := func(glyph *symbol, name string, open func()) core.Node {
		return tap(name, open, fill.Merge(core.Style{AlignItems: core.AlignCenter, Gap: 8, Padding: core.Symmetric(14, 2), CornerRadius: 16}), "",
			icon(glyph, 24, "text-on-surface-variant"),
			core.Text{Content: name, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textCaption, 500)})
	}
	list := func(title, url string) func() { return func() { a.openList(title, url) } }
	articles := func() { a.push(routeAccountArticles, a.account.uid.GetUntracked()) }
	return listGroup(
		row(core.Style{Padding: core.Edges{Top: 4, Left: 4, Right: 4}}, "",
			item(&symbols.FavoriteOutline, "我的赞", list("我的赞", backend.MyLikesURL)),
			item(&symbols.Comment, "我的回复", list("我的回复", accountReplies)),
			item(&symbols.Article, "我的图文", articles),
			item(&symbols.History, "浏览历史", a.openHistory)),
		row(core.Style{Padding: core.Edges{Bottom: 4, Left: 4, Right: 4}}, "",
			item(&symbols.Tag, "我的关注", list("我的关注", accountFollows)),
			item(&symbols.Folder, "我的收藏", list("我的收藏", accountCollections)),
			item(&symbols.Star, "我的点评", list("我的点评", accountRatings)),
			item(&symbols.Block, "黑名单", list("黑名单", backend.MyBlocksURL))))
}

const routeAccountArticles = "account-articles"

func (a *App) myArticlesPage(cx *core.Scope, uid string) core.Node {
	const title = "我的图文"
	p := a.userEntriesPager(cx, uid, title, backend.UserFeedArticles)
	return a.screen(titled(title), nil, pagerList(cx, p,
		listSpec{pushed: true, empty: "暂无图文", skeleton: skeletonCard, bottom: 24},
		func(cx *core.Scope, get func() backend.PageEntry, _ core.ListRow) core.Node {
			return a.entryView(cx, get, nil, nil)
		}))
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
			{Title: "我的", Kind: tabPage, URL: backend.MyCollectionsURL},
			{Title: "关注", Kind: tabPage, URL: backend.FollowedCollectionsURL},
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
	return a.screen(titled("我的点评"), nil, core.Dynamic(func(cx *core.Scope) core.Node {
		if err := errText.Get(); err != "" {
			return statusBlock("加载失败", err, "重试", load)
		}
		items := tabs.Get()
		if items == nil {
			return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
		}
		if len(items) == 0 {
			return statusBlock("暂无点评", "", "", nil)
		}
		pages := make([]pageTab, len(items))
		for i, item := range items {
			pages[i] = pageTab{Title: item.Title, Kind: tabPage, URL: item.URL}
		}
		g := a.newTabGroup(cx, pages, 0)
		g.pushed = true
		return g.view(cx, nil)
	}))
}

func (a *App) guestCard() core.Node {
	return row(core.Style{Padding: core.All(16), Gap: 16, AlignItems: core.AlignCenter, CornerRadius: 28}, "bg-surface-container-low",
		guestAvatar(56),
		column(fill, "", label("未登录", textBody, 500, "text-on-surface")),
		tonalButton("登录", a.openLogin),
	)
}

func (a *App) profileCard(cx *core.Scope) core.Node {
	profile := func() backend.UserProfile { return a.account.profile.Get() }
	author := func() backend.Author { return profile().Author }
	stat := func(n func() int, name string) core.Node {
		return column(fill.Merge(core.Style{Gap: 2, AlignItems: core.AlignCenter}), "",
			core.Text{ContentFunc: func() string { return formatCount(n()) }, Class: "text-on-surface", Style: textStyle(textBody, 600)},
			label(name, textCaption, 400, "text-on-surface-variant"))
	}
	return tap("我的主页", func() { a.openUser(author()) }, core.Style{Padding: core.All(16), Gap: 16, CornerRadius: 28, Overflow: core.Hidden}, "bg-surface-container-low",
		row(core.Style{Gap: 16, AlignItems: core.AlignCenter}, "",
			a.avatar(cx, author, 56),
			column(fill.Merge(core.Style{Gap: 4}), "",
				row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
					authorName(cx, author, textTitle),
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
