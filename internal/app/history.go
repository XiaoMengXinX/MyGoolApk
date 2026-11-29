package app

import (
	"context"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (a *App) historyPage(cx *core.Scope) core.Node {
	clear := core.Show{
		When: func() bool { return len(a.history.Get()) != 0 },
		Then: func(cx *core.Scope) core.Node {
			return textButton("清空本机", func() {
				cx.ShowAlert(core.AlertConfig{
					Title: "清空本机浏览历史？", Message: "只删除本机的浏览记录，云端记录会保留。", Cancelable: true,
					Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "清空", Role: core.AlertDestructive}},
				}, func(choice int) {
					if choice == 1 {
						a.clearLocalHistory()
					}
				})
			})
		},
	}
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		uid := a.account.uid.Get()
		p := newPager(cx, func(ctx context.Context, page int) ([]backend.BrowseHistoryItem, bool, error) {
			if uid == "" {
				return nil, false, nil
			}
			history, err := a.backend.BrowseHistory(ctx, page)
			return history.Items, history.HasMore, err
		}, historyKey)
		return pagerRows(cx, p, func(cloud []backend.BrowseHistoryItem) []backend.BrowseHistoryItem {
			if uid != "" && !p.loaded.Get() && p.err.Get() == "" && p.loading {
				return nil
			}
			return mergeHistory(a.history.Get(), cloud)
		}, historyKey, listSpec{empty: "暂无浏览记录", pushed: true},
			func(cx *core.Scope, entry func() backend.BrowseHistoryItem, _ core.ListRow) core.Node {
				return tap("打开浏览记录", func() { a.openInApp(entry().Target) },
					core.Style{Direction: core.Row, Height: core.Pt(72), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "bg-background",
					a.avatar(cx, func() backend.Author {
						e := entry()
						return backend.Author{Name: e.Title, AvatarURL: e.LogoURL}
					}, 40),
					column(fill.Merge(core.Style{Gap: 2}), "",
						core.Text{ContentFunc: func() string { return entry().Title }, MaxLines: 1,
							Class: "text-on-surface", Style: textStyle(textBody, 400)},
						core.Text{ContentFunc: func() string {
							e := entry()
							return joinNonEmpty([]string{e.Subtitle, formatTimeNow(e.ViewedAt)}, "  ")
						}, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}))
			})
	})
	return a.screen(titled("浏览历史"), clear, body)
}

func historyKey(item backend.BrowseHistoryItem) string {
	return strconv.Itoa(int(item.Target.Kind)) + ":" + item.Target.Param
}

func mergeHistory(local []historyEntry, cloud []backend.BrowseHistoryItem) []backend.BrowseHistoryItem {
	index := make(map[string]int, len(local)+len(cloud))
	items := make([]backend.BrowseHistoryItem, 0, len(local)+len(cloud))
	add := func(item backend.BrowseHistoryItem) {
		key := historyKey(item)
		if i, ok := index[key]; ok {
			if item.ViewedAt.After(items[i].ViewedAt) {
				items[i] = item
			}
			return
		}
		index[key] = len(items)
		items = append(items, item)
	}
	for _, item := range local {
		add(backend.BrowseHistoryItem{
			Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: item.FeedID},
			Title:  item.Title, Subtitle: item.Author, LogoURL: item.AvatarURL, ViewedAt: item.ViewedAt,
		})
	}
	for _, item := range cloud {
		add(item)
	}
	slices.SortStableFunc(items, func(a, b backend.BrowseHistoryItem) int {
		return b.ViewedAt.Compare(a.ViewedAt)
	})
	return items
}
