package app

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// userPageState keeps the profile shared by all of its tabs.
type userPageState struct {
	a          *App
	uid        string
	profile    *core.Signal[backend.UserProfile]
	loaded     *core.Signal[bool]
	err        *core.Signal[string]
	loading    bool
	followBusy bool
	home       *pager[backend.PageEntry]
}

var userTabs = []struct {
	title string
	kind  backend.UserFeedKind
}{
	{"动态", backend.UserFeedAll},
	{"回复", backend.UserFeedReplies},
	{"点评", backend.UserFeedRatings},
	{"图文", backend.UserFeedArticles},
	{"问答", backend.UserFeedQA},
	{"酷图", backend.UserFeedPictures},
	{"二手", backend.UserFeedTrades},
	{"收藏单", backend.UserFeedCollections},
}

func (a *App) userPage(cx *core.Scope, uid string) core.Node {
	u := &userPageState{
		a: a, uid: uid,
		profile: core.NewSignalFunc(cx, backend.UserProfile{Author: backend.Author{ID: uid}}, nil),
		loaded:  core.NewSignal(cx, false),
		err:     core.NewSignal(cx, ""),
	}
	cx.Effect(func() {
		edit := a.account.profileEdit.Get()
		if edit != nil && u.uid == a.account.uid.GetUntracked() {
			profile := u.profile.GetUntracked()
			edit(&profile)
			u.profile.Set(profile)
		}
	})
	u.load()
	link := profileLink(uid)
	share := newShareSheet(cx, a, link, func() backend.MessageDraft {
		return backend.MessageDraft{Text: link}
	})

	trailing := core.Show{When: u.loaded.Get, Then: func(cx *core.Scope) core.Node {
		return row(core.Style{AlignItems: core.AlignCenter, Gap: 8, FlexShrink: core.NoShrink}, "",
			iconAction(&symbols.Search, "搜索此用户的动态", func() { a.push(routeUserSearch, u.uid) }), u.menu(cx, share.open))
	}}
	warning := core.Show{When: func() bool { return u.loaded.Get() && u.err.Get() != "" }, Then: func(*core.Scope) core.Node {
		return errorBanner(u.err.Get(), u.load, func() { u.err.Set("") })
	}}
	title := func() string { return u.profile.Get().Author.Name }
	return a.glassScreen(cx, title, trailing, func(cx *core.Scope) core.Node {
		body := core.Dynamic(func(cx *core.Scope) core.Node {
			if u.loaded.Get() {
				return u.pages(cx)
			}
			if err := u.err.Get(); err != "" {
				return pageStatus(cx, "加载失败", err, "重试", func() { u.err.Set(""); u.load() })
			}
			return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
		})
		return core.View{Style: fill, Children: []core.Node{body, share.view()}}
	}, warning)
}

func (u *userPageState) pages(cx *core.Scope) core.Node {
	profile := u.profile.GetUntracked()
	selected := 0
	var titles []string
	var lists []*pager[backend.PageEntry]
	if len(profile.Home) > 0 {
		u.home = newQueryPager(cx, func() []backend.PageEntry { return u.profile.GetUntracked().Home },
			func(_ context.Context, entries []backend.PageEntry, _ int, _ backend.ListCursor) (pageBatch[backend.PageEntry], error) {
				return pageBatch[backend.PageEntry]{items: entries}, nil
			}, entryKey)
		u.a.filterProfileList(cx, u.uid, u.home)
		u.a.trackPageList(cx, &pageList{p: u.home})
		titles = append(titles, "主页")
		lists = append(lists, u.home)
		if !profile.HomeFirst {
			selected = 1
		}
	}
	sessionUID := u.a.backend.SessionUID()
	for _, tab := range userTabs {
		if tab.kind == backend.UserFeedReplies && (sessionUID == "" || sessionUID != u.uid) {
			continue
		}
		titles = append(titles, tab.title)
		p := u.a.userEntriesPager(cx, u.uid, tab.title, tab.kind)
		lists = append(lists, p)
		if tab.kind == backend.UserFeedAll && sessionUID == u.uid {
			revision := u.a.account.profilePins.GetUntracked()
			cx.Effect(func() {
				next := u.a.account.profilePins.Get()
				if revision != next {
					revision = next
					u.load()
					if p.started {
						p.restart()
					}
				}
			})
		}
	}
	tab := core.NewSignal(cx, selected)
	// The profile is over the tabs' lists and scrolls away with the shown one.
	over := newHeaded(cx, tab, len(lists), false, func(i int) *core.Ref { return &lists[i].list })
	slide := newTabSlide(cx, core.NewSignal(cx, core.Points(0)), len(lists))
	pages := tabPages(cx, tab, slide, func(cx *core.Scope, i int) core.Node {
		p := lists[i]
		isHome := p == u.home
		spec := listSpec{pushed: true, empty: "暂无内容", skeleton: skeletonCard, singlePage: isHome,
			onRefresh: func() {
				u.load()
				if !isHome {
					p.reload()
				}
			}}
		spec = over.under(cx, i, spec, func() { p.items.Get(); p.loaded.Get() })
		if !isHome {
			return u.a.postList(cx, p, spec)
		}
		spec.footerClass = func() string {
			items := p.items.Get()
			if len(items) > 0 {
				if last := items[len(items)-1].Card; last != nil && last.Kind == backend.CardFooterLink {
					return "bg-surface-container-low"
				}
			}
			return ""
		}
		return pagerList(cx, p, spec,
			func(cx *core.Scope, get func() backend.PageEntry, r core.ListRow) core.Node {
				return dynamicShape(cx, func() bool {
					items := p.items.Get()
					next := r.Index() + 1
					return get().Kind == backend.EntryFeed && next < len(items) &&
						items[next].Card != nil && items[next].Card.Kind == backend.CardFooterLink
				}, func(cx *core.Scope, beforeFooter bool) core.Node {
					if beforeFooter {
						return u.a.feedEntryCard(cx, get, feedPlain)
					}
					return u.a.entryView(cx, get, nil, nil)
				})
			})
	})
	bar := simpleTabs(cx, tab, slide, titles...).(core.View)
	if over.frosted = u.a.frostsTabs(cx); over.frosted {
		bar.Class = ""
	}
	return over.view(cx, u.header(cx), bar, pages)
}

func (a *App) userEntriesPager(cx *core.Scope, uid, title string, kind backend.UserFeedKind) *pager[backend.PageEntry] {
	var contentURL string
	p := newBatchPager(cx, func(page int, cursor backend.ListCursor) func(context.Context) (pageBatch[backend.PageEntry], error) {
		q := backend.PageQuery{Title: title, Page: page, Cursor: cursor}
		if page > 1 {
			q.ContentURL = contentURL
		}
		return func(ctx context.Context) (pageBatch[backend.PageEntry], error) {
			r, err := a.backend.UserEntries(ctx, uid, kind, q)
			if err != nil {
				return pageBatch[backend.PageEntry]{}, err
			}
			return pageBatch[backend.PageEntry]{items: r.Entries, hasMore: r.HasMore, cursor: r.Cursor,
				apply: func() { contentURL = r.ContentURL }}, nil
		}
	}, entryKey)
	a.filterProfileList(cx, uid, p)
	p.name = "user list / " + title
	return p
}

// filterProfileList keeps the profile owner's posts accessible from their profile.
func (a *App) filterProfileList(cx *core.Scope, uid string, p *pager[backend.PageEntry]) {
	if uid == a.backend.SessionUID() {
		return
	}
	p.filter = func(rows []backend.PageEntry) []backend.PageEntry {
		f := a.profileBlockFilter(uid)
		return filterEntries(rows, f)
	}
	a.watchBlocks(cx, p.refilter)
}

// peoplePage lists the accounts a user follows, or their followers.
func (a *App) peoplePage(cx *core.Scope, uid, title string, kind backend.UserConnectionKind) core.Node {
	defaultTitle, empty := "关注的人", "暂无关注"
	if kind == backend.UserFans {
		defaultTitle, empty = "粉丝", "暂无粉丝"
	}
	if title == "" {
		title = defaultTitle
	}
	people := newCursorPager(cx, func(ctx context.Context, page int, cursor backend.ListCursor) (pageBatch[backend.UserConnection], error) {
		r, err := a.backend.UserConnections(ctx, uid, kind, page, cursor)
		return pageBatch[backend.UserConnection]{items: r.Users, hasMore: r.HasMore, cursor: r.Cursor}, err
	}, func(p backend.UserConnection) string { return p.Author.ID })
	return a.glassScreen(cx, titled(title), nil, func(cx *core.Scope) core.Node {
		return pagerList(cx, people, listSpec{pushed: true, empty: empty, bottom: 24},
			func(cx *core.Scope, get func() backend.UserConnection, _ core.ListRow) core.Node {
				return a.personRow(cx, get)
			})
	})
}

func (u *userPageState) load() {
	if u.loading {
		return
	}
	u.loading = true
	user := u.uid
	background(u.a, func(ctx context.Context) (backend.UserProfile, error) { return u.a.backend.User(ctx, user) },
		func(profile backend.UserProfile, err error) {
			u.loading = false
			if u.home != nil {
				u.home.refreshing.Set(false)
			}
			if err != nil {
				u.err.Set(err.Error())
				return
			}
			if !u.loaded.GetUntracked() {
				u.uid = profile.Author.ID
			}
			u.profile.Set(profile)
			u.loaded.Set(true)
			u.err.Set("")
			if u.home != nil && u.home.started {
				u.home.restart()
			}
		})
}

// The header's text is white over the cover under a scrim, whatever the
// appearance.
var (
	onCover    = core.RGB(0xFFFFFF)
	onCoverDim = core.RGBA(0xFFFFFF, 0.8)
)

const profileActionHeight core.Points = 40

func coverText(get func() string, size core.Points, weight core.FontWeight, color core.Color, lines int) core.Node {
	return core.Text{ContentFunc: get, MaxLines: lines, Style: textStyle(size, weight).Merge(core.Style{Color: color, FlexShrink: core.Shrink(1)})}
}

func (u *userPageState) header(cx *core.Scope) core.Node {
	a := u.a
	p := func() backend.UserProfile { return u.profile.Get() }
	author := func() backend.Author { return p().Author }
	cover := a.pic(cx, func() string {
		if c := p().CoverURL; c != "" {
			return thumbURL(backend.Image{URL: c}, thumbMedium)
		}
		return ""
	}, core.Cover, "", fillAbs)
	stat := func(n func() int, name string, open func()) core.Node {
		kids := []core.Node{
			coverText(func() string { return formatCount(n()) }, textBody, 600, onCover, 1),
			coverText(func() string { return name }, textSecondary, 400, onCoverDim, 1),
		}
		s := core.Style{Direction: core.Row, Gap: 4, AlignItems: core.AlignCenter, Padding: core.Symmetric(6, 0)}
		if open == nil {
			return core.View{Style: s, Children: kids}
		}
		return tap(name, open, s, "", kids...)
	}
	line := func(glyph *symbol, text func() string, lines int) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			if text() == "" {
				return core.Group{}
			}
			kids := []core.Node{coverText(text, textSecondary, 400, onCoverDim, lines)}
			if glyph != nil {
				kids = []core.Node{core.View{Style: core.Style{Height: core.Pt(20), JustifyContent: core.JustifyCenter},
					Children: []core.Node{icon(glyph, 16, "text-white")}}, kids[0]}
			}
			return row(core.Style{Gap: 6, AlignItems: core.AlignStart}, "", kids...)
		})
	}
	edit := tonalButton("编辑资料", a.editOwnProfile)
	openQR := func() { a.push(routeProfileQR, u.uid) }
	qr := iconButton(&symbols.QrCode, "二维码名片", "text-white", openQR)
	actionGap := core.Points(4)
	if isGlassUI(cx) {
		style := glassClear(profileActionHeight/2, true).Merge(core.Style{
			Height:     core.Pt(profileActionHeight),
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink,
			Overflow: core.Visible,
		})
		editButton := tap("编辑资料", a.editOwnProfile, style.Merge(core.Style{Padding: core.Symmetric(0, 14)}), "bg-black/50", label("编辑资料", textSecondary, 600, "text-white"))
		qr = tap("二维码名片", openQR, style.Merge(core.Style{Width: core.Pt(profileActionHeight)}), "bg-black/50", icon(&symbols.QrCode, 20, "text-white"))
		editButton.HitSlop, qr.HitSlop = core.Symmetric(4, 0), core.All(4)
		edit = editButton
		if isIOSGlass(cx) {
			s := core.Style{Height: core.Pt(profileActionHeight), Padding: core.Symmetric(0, 14), FlexShrink: core.NoShrink,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Visible}
			edit = nativeGlassSizedControl("编辑资料", s, func(cx *core.Scope) nativeMenuButtonSpec {
				return nativeMenuButtonSpec{Style: "clear", Title: "编辑资料", FontSize: float64(textSecondary * effectiveTextScale(cx)), Ink: onCover}
			}, nil, a.editOwnProfile, label("编辑资料", textSecondary, 600, ""))
			qr = nativeCoverIcon("二维码名片", "qrcode", openQR)
		}
		actionGap = 8
	}
	avatar := dynamicShape(cx, func() bool { return author().AvatarURL != "" }, func(cx *core.Scope, available bool) core.Node {
		style := core.Style{Width: core.Pt(76), Height: core.Pt(76), CornerRadius: 38, AlignItems: core.AlignCenter,
			JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink, Background: core.RGBA(0xFFFFFF, 0.9)}
		picture := a.avatar(cx, author, 72)
		if !available {
			return column(style, "", picture)
		}
		return thumbnailButton("查看头像", func() {
			a.openImages([]backend.Image{{URL: author().AvatarURL}}, 0)
		}, style, "", picture)
	})
	actions := core.Group{core.Show{
		When: func() bool { return u.uid == a.account.uid.Get() },
		Then: func(*core.Scope) core.Node {
			return row(core.Style{Gap: actionGap, AlignItems: core.AlignCenter}, "", edit, qr)
		},
	},
		u.followButton(cx),
		core.Show{
			When: func() bool { return u.uid != a.account.uid.Get() },
			Then: func(cx *core.Scope) core.Node {
				if isIOSGlass(cx) {
					return nativeCoverIcon("私信", "envelope", func() { a.openProfileChat(author()) })
				}
				if isMacGlass(cx) {
					s := glassClear(profileActionHeight/2, true).Merge(core.Style{
						Width: core.Pt(profileActionHeight), Height: core.Pt(profileActionHeight),
						AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
						FlexShrink: core.NoShrink, Overflow: core.Visible,
					})
					return tap("私信", func() { a.openProfileChat(author()) }, s, "", icon(&symbols.Mail, 20, "text-white"))
				}
				return tap("私信", func() {
					a.openProfileChat(author())
				}, core.Style{Width: core.Pt(profileActionHeight), Height: core.Pt(profileActionHeight),
					CornerRadius: profileActionHeight / 2, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
					FlexShrink: core.NoShrink}, "bg-secondary-container", icon(&symbols.Mail, 24, "text-on-secondary-container"))
			},
		},
	}
	info := column(core.Style{Gap: 6}, "",
		row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
			coverText(func() string { return displayName(author().Name) }, textTitle, 500, onCover, 1),
			core.Dynamic(func(cx *core.Scope) core.Node {
				if p().Level <= 0 {
					return core.Group{}
				}
				if isGlassUI(cx) {
					return core.View{
						Style: core.Style{Background: core.RGBA(0xFFFFFF, 0.22), CornerRadius: 10, BorderCurve: cornerCurve, Padding: core.Symmetric(2, 7)},
						Children: []core.Node{core.Text{
							ContentFunc: func() string { return "Lv." + formatCount(p().Level) },
							MaxLines:    1,
							Style:       textStyle(textCaption, 600).Merge(core.Style{Color: onCover}),
						}},
					}
				}
				return tonalPill(func() string { return "Lv." + formatCount(p().Level) })
			})),
		line(&symbols.Verified, func() string { return p().VerifyTitle }, 1),
		line(nil, func() string { return p().Bio }, 4),
	)
	counts := core.Dynamic(func(cx *core.Scope) core.Node {
		if !u.loaded.Get() {
			return core.Group{}
		}
		return column(core.Style{Gap: 6}, "",
			row(core.Style{ColumnGap: 20, Wrap: core.Wrap}, "",
				stat(func() int { return p().LikeCount }, "获赞", nil),
				stat(func() int { return p().FollowCount }, "关注", func() {
					a.nav.Push(route{kind: routeFollows, id: u.uid, title: p().Author.Name + "关注的人"})
				}),
				stat(func() int { return p().FansCount }, "粉丝", func() {
					a.nav.Push(route{kind: routeFans, id: u.uid, title: p().Author.Name + "的粉丝"})
				})),
			profileTags(p()))
	})
	equipment := core.Show{When: func() bool { return u.uid == a.account.uid.Get() }, Then: func(*core.Scope) core.Node {
		return tap("我的装备", func() {
			a.openWebPage("我的装备", "https://m.coolapk.com/myDevice/"+url.PathEscape(u.uid))
		}, core.Style{
			Direction: core.Row, MinHeight: core.Pt(48), AlignItems: core.AlignCenter, Gap: 12,
			Padding: core.Symmetric(4, 12), CornerRadius: 16, Overflow: core.Hidden,
			Background: core.RGBA(0xFFFFFF, 0.14),
		}, "", icon(&symbols.Devices, 20, "text-white"),
			coverText(func() string { return "我的装备" }, textSecondary, 500, onCover, 1),
			spacer, icon(&symbols.ChevronRight, 20, "text-white"))
	}}
	return column(core.Style{Background: core.RGB(0x2E312F), Overflow: core.Hidden}, "",
		cover, core.View{Style: fillAbs.Merge(core.Style{Background: core.RGBA(0x000000, 0.45)})},
		dynamicShape(cx, multiColumn.Use(cx), func(cx *core.Scope, wide bool) core.Node {
			pad := core.Style{Padding: core.Edges{Top: 16, Right: 16, Bottom: 12, Left: 16}, Gap: 12}
			if wide {
				return column(pad, "", row(core.Style{Gap: 20, AlignItems: core.AlignCenter}, "", avatar,
					column(fill.Merge(core.Style{Gap: 6, MinWidth: core.Pt(0)}), "", info, counts), actions), equipment)
			}
			return column(pad, "", row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "", avatar, spacer, actions), info, counts, equipment)
		}))
}

func profileTags(p backend.UserProfile) core.Node {
	neutral := core.RGBA(0xFFFFFF, 0.24)
	color := neutral
	var age string
	switch p.Gender {
	case 1:
		age, color = "♂", core.RGBA(0x176996, 0.90)
	case 0:
		age, color = "♀", core.RGBA(0xA03B6B, 0.90)
	}
	if p.BirthYear > 0 {
		age += fmt.Sprintf("%02d后", p.BirthYear%100/5*5)
	}
	var tags []core.Node
	add := func(text string, bg core.Color) {
		if text != "" {
			tags = append(tags, core.View{Style: core.Style{Background: bg, CornerRadius: 12, Padding: core.Symmetric(2, 6)},
				Children: []core.Node{label(text, textCaption, 400, "text-white")}})
		}
	}
	add(age, color)
	add(p.Region, neutral)
	add(p.Astro, neutral)
	add(activeTime(p.LastActive), neutral)
	if len(tags) == 0 {
		return nil
	}
	return row(core.Style{Gap: 6, Wrap: core.Wrap}, "", tags...)
}

func activeTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	d := time.Since(at)
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%d天前活跃", d/(24*time.Hour))
	case d >= time.Hour:
		return fmt.Sprintf("%d小时前活跃", d/time.Hour)
	case d >= time.Minute:
		return fmt.Sprintf("%d分钟前活跃", d/time.Minute)
	default:
		return "刚刚活跃"
	}
}

func nativeCoverIcon(name, symbol string, press func()) core.View {
	style := glassCircleStyle.Merge(core.Style{Width: core.Pt(profileActionHeight), Height: core.Pt(profileActionHeight)})
	return nativeGlassControl(name, style, func(*core.Scope) nativeMenuButtonSpec {
		return nativeMenuButtonSpec{Style: "clear", Icon: symbol, Ink: onCover}
	}, nil, press)
}

func (u *userPageState) followButton(cx *core.Scope) core.Node {
	a := u.a
	followed := core.NewMemo(cx, func() bool {
		if a.usesLocalFollows() {
			return a.localFollowed(followUser, u.uid)
		}
		return u.profile.Get().IsFollowed
	})
	return dynamicShape(cx, func() bool {
		return u.loaded.Get() && u.uid != a.backend.SessionUID()
	}, func(cx *core.Scope, visible bool) core.Node {
		if !visible {
			return core.Group{}
		}
		return followActionButton(cx, followButtonSpec{
			followed:           followed.Get,
			onPress:            u.toggleFollow,
			height:             profileActionHeight,
			hPad:               16,
			clearGlass:         true,
			unfollowIcon:       &symbols.Add,
			unfollowSF:         "plus",
			glassFollowedColor: onCover,
			nonGlassOnCover:    true,
		})
	})
}

func (u *userPageState) toggleFollow() {
	a := u.a
	if a.usesLocalFollows() {
		p := u.profile.GetUntracked().Author
		a.toggleLocalFollow(localFollow{Kind: followUser, ID: u.uid, Title: p.Name, LogoURL: p.AvatarURL})
		return
	}
	if u.followBusy || !a.requireLogin() {
		return
	}
	follow := !u.profile.GetUntracked().IsFollowed
	u.followBusy = true
	a.changeFollow(follow, u.profile.GetUntracked().Author.Name, func(ctx context.Context) error { return a.backend.SetUserFollow(ctx, u.uid, follow) },
		func(err error) {
			u.followBusy = false
			if err != nil {
				a.notice("关注失败：" + err.Error())
				return
			}
			p := u.profile.GetUntracked()
			p.IsFollowed = follow
			if follow {
				p.FansCount++
			} else {
				p.FansCount--
			}
			u.profile.Set(p)
		}, func() { u.followBusy = false })
}

func (a *App) personRow(cx *core.Scope, get func() backend.UserConnection) core.Node {
	author := func() backend.Author { return get().Author }
	stats := func() string {
		p := get()
		var parts []string
		if p.FollowCount != nil {
			parts = append(parts, fmt.Sprintf("%d关注", *p.FollowCount))
		}
		if p.FansCount != nil {
			parts = append(parts, fmt.Sprintf("%d粉丝", *p.FansCount))
		}
		if active := activeTime(p.LastActive); active != "" {
			parts = append(parts, active)
		}
		return strings.Join(parts, " ")
	}
	secondary := func(text func() string) core.Text {
		return core.Text{ContentFunc: text, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}
	}
	v := tap("", func() { a.openUser(author()) }, core.Style{Direction: core.Row, Padding: core.Symmetric(12, 12), Gap: 12, AlignItems: core.AlignStart}, "bg-background",
		core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{
			a.avatar(cx, author, 44),
			core.Show{When: func() bool { return author().Verified }, Then: func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Position: core.Absolute, Right: core.Pt(0), Bottom: core.Pt(0)},
					Class: "bg-background", Children: []core.Node{icon(&symbols.Verified, 14, "text-primary")}}
			}},
		}},
		column(fill.Merge(core.Style{Gap: 3}), "",
			core.Text{ContentFunc: func() string { return displayName(author().Name) }, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 500)},
			core.Show{When: func() bool { return stats() != "" }, Then: func(*core.Scope) core.Node {
				return secondary(stats)
			}},
			core.Show{When: func() bool { return get().Bio != "" }, Then: func(*core.Scope) core.Node {
				return secondary(func() string { return get().Bio })
			}}))
	v.LabelFunc = func() string { return displayName(author().Name) }
	return v
}
