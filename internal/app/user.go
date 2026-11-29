package app

import (
	"context"
	"net/url"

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
	u.load()

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if u.loaded.Get() {
			return u.pages(cx)
		}
		if err := u.err.Get(); err != "" {
			return statusBlock("加载失败", err, "重试", func() { u.err.Set(""); u.load() })
		}
		return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
	})
	return a.screen(func() string { return u.profile.Get().Author.Name },
		core.Dynamic(func(*core.Scope) core.Node {
			if !u.loaded.Get() {
				return core.Group{}
			}
			return iconAction(&symbols.Search, "搜索此用户的动态", func() { a.push(routeUserSearch, u.uid) })
		}),
		core.Dynamic(func(cx *core.Scope) core.Node {
			if u.loaded.Get() && u.err.Get() != "" {
				return errorBanner(u.err.Get(), u.load, func() { u.err.Set("") })
			}
			return core.Group{}
		}), body)
}

func (u *userPageState) pages(cx *core.Scope) core.Node {
	profile := u.profile.GetUntracked()
	selected := 0
	var titles []string
	var lists []*pager[backend.PageEntry]
	if len(profile.Home) > 0 {
		u.home = newQueryPager(cx, func() []backend.PageEntry { return u.profile.GetUntracked().Home },
			func(_ context.Context, entries []backend.PageEntry, _ int) ([]backend.PageEntry, bool, error) {
				return entries, false, nil
			}, func(e backend.PageEntry) string { return e.ID })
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
		var cursor backend.ListCursor
		var contentURL string
		lists = append(lists, newBatchPager(cx, func(page int) func(context.Context) (pageBatch[backend.PageEntry], error) {
			q := backend.PageQuery{Title: tab.title, Page: page, Cursor: cursor, ContentURL: contentURL}
			return func(ctx context.Context) (pageBatch[backend.PageEntry], error) {
				r, err := u.a.backend.UserEntries(ctx, u.uid, tab.kind, q)
				if err != nil {
					return pageBatch[backend.PageEntry]{}, err
				}
				return pageBatch[backend.PageEntry]{items: r.Entries, hasMore: r.HasMore,
					apply: func() { cursor, contentURL = r.Cursor, r.ContentURL }}, nil
			}
		}, func(e backend.PageEntry) string { return e.ID }))
	}
	tab := core.NewSignal(cx, selected)
	// The profile is over the tabs' lists and scrolls away with the shown one.
	over := newHeaded(cx, tab, len(lists), func(i int) *core.Ref { return &lists[i].list })
	slide := newPageSlide(cx, core.NewSignal(cx, core.Points(0)), len(lists))
	pages := tabPages(cx, tab, slide, func(cx *core.Scope, i int) core.Node {
		p := lists[i]
		spec := over.under(cx, i, listSpec{pushed: true, empty: "暂无内容", bottom: 24, skeleton: skeletonCard,
			onRefresh: func() {
				u.load()
				if p != u.home {
					p.reload()
				}
			}}, func() { p.items.Get(); p.loaded.Get() })
		return pagerList(cx, p, spec,
			func(cx *core.Scope, get func() backend.PageEntry, _ core.ListRow) core.Node {
				return u.a.entryView(cx, get, nil, nil)
			})
	})
	return over.view(u.header(cx), simpleTabs(cx, tab, slide, titles...), pages)
}

// peoplePage lists the accounts a user follows, or their followers.
func (a *App) peoplePage(cx *core.Scope, uid string, kind backend.UserConnectionKind) core.Node {
	title, empty := "关注", "暂无关注"
	if kind == backend.UserFans {
		title, empty = "粉丝", "暂无粉丝"
	}
	people := newPager(cx, func(ctx context.Context, page int) ([]backend.Author, bool, error) {
		r, err := a.backend.UserConnections(ctx, uid, kind, page)
		return r.Users, r.HasMore, err
	}, func(p backend.Author) string { return p.ID })
	return a.screen(titled(title), nil,
		pagerList(cx, people, listSpec{pushed: true, empty: empty, bottom: 24},
			func(cx *core.Scope, get func() backend.Author, r core.ListRow) core.Node { return a.personRow(cx, get) }))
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

func coverText(get func() string, size core.Points, weight core.FontWeight, color core.Color, lines int) core.Node {
	return core.Text{ContentFunc: get, MaxLines: lines, Style: textStyle(size, weight).Merge(core.Style{Color: color, FlexShrink: 1})}
}

// header is the profile over the account's cover, laid out as the official
// client's: the avatar and the follow button, the name with the level, the
// verification, the bio, the counts, and where and when the account was seen.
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
		s := core.Style{Direction: core.Row, Gap: 4, AlignItems: core.AlignBaseline, Padding: core.Symmetric(6, 0)}
		if open == nil {
			return core.View{Style: s, Children: kids}
		}
		return tap(name, open, s, "", kids...)
	}
	chip := func(text func() string) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			if text() == "" {
				return core.Group{}
			}
			return core.View{Style: core.Style{Background: core.RGBA(0xFFFFFF, 0.2), CornerRadius: 8, Padding: core.Symmetric(2, 8)},
				Children: []core.Node{coverText(text, textCaption, 400, onCover, 1)}}
		})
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
	return column(core.Style{Background: core.RGB(0x2E312F), Overflow: core.Hidden}, "",
		cover,
		core.View{Style: fillAbs.Merge(core.Style{Background: core.RGBA(0x000000, 0.45)})},
		column(core.Style{Padding: core.Edges{Top: 16, Right: 16, Bottom: 12, Left: 16}, Gap: 12}, "",
			row(core.Style{AlignItems: core.AlignCenter}, "",
				column(core.Style{Width: core.Pt(76), Height: core.Pt(76), CornerRadius: 38, AlignItems: core.AlignCenter,
					JustifyContent: core.JustifyCenter, FlexShrink: 0, Background: core.RGBA(0xFFFFFF, 0.9)}, "", a.avatar(cx, author, 72)),
				spacer,
				core.Show{
					When: func() bool { return u.uid == a.account.uid.Get() },
					Then: func(*core.Scope) core.Node {
						return tonalButton("我的装备", func() {
							a.openWebPage("我的装备", "https://m.coolapk.com/myDevice/"+url.PathEscape(u.uid))
						})
					},
				},
				u.followButton(cx),
			),
			column(core.Style{Gap: 6}, "",
				row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
					coverText(func() string { return displayName(author().Name) }, textTitle, 500, onCover, 1),
					core.Dynamic(func(cx *core.Scope) core.Node {
						if p().Level <= 0 {
							return core.Group{}
						}
						return tonalPill(func() string { return "Lv." + formatCount(p().Level) })
					})),
				line(&symbols.Verified, func() string { return p().VerifyTitle }, 1),
				line(nil, func() string { return p().Bio }, 4),
			),
			core.Dynamic(func(cx *core.Scope) core.Node {
				if !u.loaded.Get() {
					return core.Group{}
				}
				return column(core.Style{Gap: 6}, "",
					row(core.Style{Gap: 20}, "",
						stat(func() int { return p().LikeCount }, "获赞", nil),
						stat(func() int { return p().FollowCount }, "关注", func() { a.push(routeFollows, u.uid) }),
						stat(func() int { return p().FansCount }, "粉丝", func() { a.push(routeFans, u.uid) })),
					row(core.Style{Gap: 8, Wrap: core.Wrap}, "",
						chip(func() string {
							switch p().Gender {
							case 1:
								return "♂"
							case 0:
								return "♀"
							}
							return ""
						}),
						chip(func() string { return p().Region }),
						chip(func() string {
							if t := p().LastActive; !t.IsZero() {
								return formatTimeNow(t) + "活跃"
							}
							return ""
						})))
			}),
		),
	)
}

func (u *userPageState) followButton(cx *core.Scope) core.Node {
	a := u.a
	followed := core.NewMemo(cx, func() bool { return u.profile.Get().IsFollowed })
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if !u.loaded.Get() || u.uid == a.backend.SessionUID() {
			return core.Group{}
		}
		if followed.Get() {
			return tap("取消关注", u.toggleFollow, core.Style{Padding: core.Symmetric(10, 24), CornerRadius: 20, BorderWidth: 1,
				BorderColor: onCoverDim}, "", coverText(func() string { return "已关注" }, textSecondary, 500, onCover, 1))
		}
		return tap("关注", u.toggleFollow, core.Style{Direction: core.Row, Padding: core.Symmetric(10, 24), CornerRadius: 20, Gap: 8, Overflow: core.Hidden}, "bg-primary",
			icon(&symbols.Add, 18, "text-on-primary"), label("关注", textSecondary, 500, "text-on-primary"))
	})
}

func (u *userPageState) toggleFollow() {
	a := u.a
	if u.followBusy || !a.requireLogin() {
		return
	}
	follow := !u.profile.GetUntracked().IsFollowed
	u.followBusy = true
	backgroundErr(a, func(ctx context.Context) error { return a.backend.SetUserFollow(ctx, u.uid, follow) },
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
		})
}

// personRow is a one-line Material 3 list item for an account.
func (a *App) personRow(cx *core.Scope, get func() backend.Author) core.Node {
	return tap("用户", func() { a.openUser(get()) }, core.Style{Direction: core.Row, Height: core.Pt(72), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "bg-background",
		a.avatar(cx, get, 40),
		column(fill, "", authorName(cx, get, textBody)),
		icon(&symbols.ChevronRight, 24, "text-on-surface-variant"),
	)
}
