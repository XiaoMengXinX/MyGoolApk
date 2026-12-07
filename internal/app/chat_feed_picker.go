package app

import (
	"context"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (a *App) chatFeedPicker(cx *core.Scope, open func() bool, close func(), choose func(backend.SharedFeed)) core.Node {
	selected := core.NewSignal(cx, 0)
	width := core.NewSignal(cx, core.Points(0))
	slide := newPageSlide(cx, width, 3)
	uid := a.account.uid.GetUntracked()
	loadingPost := false
	return a.sheet(open, close, "bg-background", 0, sheetDragHandle, nil, core.View{
		Style: core.Style{Width: core.Pct(100)},
		StyleFunc: func() core.Style {
			return core.Style{Height: core.Pt(cx.Env().Window().Height * 0.65)}
		},
		OnLayout: func(b core.Bounds) { width.Set(b.Size.Width) },
		Children: []core.Node{
			simpleTabs(cx, selected, slide, "我的动态", "浏览历史", "收藏"),
			tabPages(cx, selected, slide, func(cx *core.Scope, i int) core.Node {
				switch i {
				case 0:
					keyword, query := core.NewSignal(cx, ""), core.NewSignal(cx, "")
					search := func(s string) { query.Set(strings.TrimSpace(s)) }
					return column(fill, "",
						row(core.Style{Padding: core.Symmetric(8, 12), AlignItems: core.AlignCenter}, "",
							sheetTextField(cx, core.Input{Label: "搜索我的动态", Placeholder: "搜索我的动态", Value: keyword.Get,
								OnChange: func(s string) {
									keyword.Set(s)
									if strings.TrimSpace(s) == "" {
										search("")
									}
								},
								ReturnKeyType: core.ReturnKeySearch, OnSubmit: search,
								Class: "bg-surface-container-high text-on-surface", Style: fill.Merge(textStyle(textBody, 400)).Merge(core.Style{Height: core.Pt(44), CornerRadius: 22, Padding: core.Symmetric(0, 16)})}),
							iconAction(&symbols.Search, "搜索", func() { search(keyword.GetUntracked()) })),
						core.Dynamic(func(cx *core.Scope) core.Node {
							term := query.Get()
							return a.chatFeedList(cx, "暂无动态", func(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
								if term == "" {
									return a.backend.UserEntries(ctx, uid, backend.UserFeedAll, q)
								}
								r, err := a.backend.Search(ctx, backend.SearchQuery{Kind: backend.SearchFeeds, Keyword: term, UserID: uid, Page: q.Page})
								return backend.PageEntriesResult{Entries: r.Entries, HasMore: r.HasMore}, err
							}, choose)
						}))
				case 1:
					return a.historyRows(cx, uid, listSpec{inSheet: true, empty: "暂无浏览记录"}, false, func(items []backend.BrowseHistoryItem) []backend.BrowseHistoryItem {
						return slices.DeleteFunc(items, func(item backend.BrowseHistoryItem) bool { return item.Target.Kind != backend.LinkFeed })
					}, func(item backend.BrowseHistoryItem) {
						if loadingPost {
							return
						}
						loadingPost = true
						ctx := cx.Context()
						go func() {
							feed, err := a.backend.FeedDetail(ctx, backend.FeedDetailQuery{ID: item.Target.Param})
							cx.Post(func() {
								loadingPost = false
								if !open() || a.account.uid.GetUntracked() != uid {
									return
								}
								if err != nil {
									a.notice("加载帖子失败：" + err.Error())
									return
								}
								choose(sharedFeedFromPost(feed))
							})
						}()
					})
				default:
					return a.chatCollectionPicker(cx, choose)
				}
			}),
		},
	})
}

func (a *App) chatFeedList(cx *core.Scope, empty string, fetch func(context.Context, backend.PageQuery) (backend.PageEntriesResult, error), choose func(backend.SharedFeed)) core.Node {
	p := chatEntryPager(cx, func(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
		r, err := fetch(ctx, q)
		r.Entries = slices.DeleteFunc(r.Entries, func(e backend.PageEntry) bool { return e.Feed == nil })
		return r, err
	})
	return pagerList(cx, p, listSpec{inSheet: true, empty: empty},
		func(cx *core.Scope, get func() backend.PageEntry, _ core.ListRow) core.Node {
			feed := core.NewMemoFunc(cx, func() *backend.SharedFeed {
				shared := sharedFeedFromPost(*get().Feed)
				return &shared
			}, nil)
			return a.chatFeedRow(cx, feed.Get, func() { choose(*feed.GetUntracked()) })
		})
}

func sharedFeedFromPost(f backend.Feed) backend.SharedFeed {
	label := f.ShareLabel()
	title, subtitle := f.Title, f.Content
	if title == "" && label != "图文" {
		title, subtitle = subtitle, ""
	}
	if title == "" {
		title = label
	}
	picture := f.Author.AvatarURL
	switch {
	case f.Cover != nil:
		picture = f.Cover.URL
	case f.Video != nil && f.Video.CoverURL != "":
		picture = f.Video.CoverURL
	case len(f.Images) != 0:
		picture = f.Images[0].URL
	}
	return backend.SharedFeed{ID: f.ID, Title: title, Subtitle: subtitle, Picture: picture, Author: f.Author, TypeLabel: label}
}

func chatEntryPager(cx *core.Scope, fetch func(context.Context, backend.PageQuery) (backend.PageEntriesResult, error)) *pager[backend.PageEntry] {
	var cursor backend.ListCursor
	return newBatchPager(cx, func(page int) func(context.Context) (pageBatch[backend.PageEntry], error) {
		q := backend.PageQuery{Page: page}
		if page > 1 {
			q.Cursor = cursor
		}
		return func(ctx context.Context) (pageBatch[backend.PageEntry], error) {
			r, err := fetch(ctx, q)
			return pageBatch[backend.PageEntry]{items: r.Entries, hasMore: r.HasMore, apply: func() { cursor = r.Cursor }}, err
		}
	}, func(e backend.PageEntry) string { return e.ID })
}

func (a *App) chatCollectionPicker(cx *core.Scope, choose func(backend.SharedFeed)) core.Node {
	folder := core.NewSignal(cx, "")
	p := chatEntryPager(cx, func(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
		q.URL = backend.MyCollectionsURL
		return a.backend.PageEntries(ctx, q)
	})
	p.ensure()
	return core.Dynamic(func(cx *core.Scope) core.Node {
		folders := p.items.Get()
		if len(folders) == 0 {
			if err := p.err.Get(); err != "" {
				return statusBlock("收藏单加载失败", err, "重试", p.reload)
			}
			if p.loaded.Get() {
				return statusBlock("暂无收藏单", "", "", nil)
			}
			return column(core.Style{Padding: core.All(16), AlignItems: core.AlignCenter}, "", spinner())
		}
		current := folder.GetUntracked()
		if current == "" {
			current = folders[0].URL
		}
		chips := make([]core.Node, 0, len(folders)+1)
		for _, entry := range folders {
			chips = append(chips, compactChip(entry.Title, func() bool {
				active := folder.Get()
				return entry.URL == active || active == "" && entry.URL == folders[0].URL
			}, func() { folder.Set(entry.URL) }))
		}
		if p.hasMore.Get() {
			chips = append(chips, textButton("更多收藏单", func() {
				if p.moreErr.GetUntracked() != "" {
					p.retryMore()
				} else {
					p.loadMore()
				}
			}))
		}
		return column(fill, "", sideScroll{Style: core.Style{Height: core.Pt(48), FlexShrink: core.NoShrink}, Children: []core.Node{
			row(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), Gap: 8, AlignItems: core.AlignCenter}, "", chips...),
		}}, core.Dynamic(func(cx *core.Scope) core.Node {
			url := folder.Get()
			if url == "" {
				url = current
			}
			return a.chatFeedList(cx, "收藏单里暂无动态", func(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
				q.URL = url
				return a.backend.PageEntries(ctx, q)
			}, choose)
		}))
	})
}

func (a *App) sharedFeedThumbnail(cx *core.Scope, get func() *backend.SharedFeed) core.Node {
	return clippedChatThumbnail(core.Dynamic(func(cx *core.Scope) core.Node {
		src := get().Picture
		if src != "" {
			return a.pic(cx, func() string { return src }, core.Cover, "", fillAbs)
		}
		return column(fillAbs.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}),
			"bg-surface-container-highest", icon(&symbols.Article, 24, "text-on-surface-variant"))
	}))
}

func (a *App) chatFeedRow(cx *core.Scope, get func() *backend.SharedFeed, press func()) core.Node {
	return tap("动态", press, core.Style{Direction: core.Row, MinHeight: core.Pt(64), Padding: core.Symmetric(8, 12),
		Gap: 12, AlignItems: core.AlignCenter, CornerRadius: 12}, "",
		a.sharedFeedThumbnail(cx, get),
		column(fill.Merge(core.Style{Gap: 2}), "",
			core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 2, Class: "text-on-surface", Style: textStyle(textBody, 500)},
			core.Show{When: func() bool { return get().Subtitle != "" || get().Author.Name != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: func() string { return joinNonEmpty([]string{get().Author.Name, get().Subtitle}, "  ") }, MaxLines: 1,
					Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}
			}}))
}
