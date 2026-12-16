package app

import (
	"context"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

func (a *App) historyPage(cx *core.Scope, localOnly bool) core.Node {
	clear := core.Show{
		When: func() bool { return len(a.history.Get()) != 0 },
		Then: func(cx *core.Scope) core.Node {
			return textButton("清空本地", func() {
				cx.ShowAlert(core.AlertConfig{
					Title: "清空本地浏览历史？", Message: "只删除本地的浏览记录，云端记录会保留。", Cancelable: true,
					Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "清空", Role: core.AlertDestructive}},
				}, func(choice int) {
					if choice == 1 {
						a.clearLocalHistory()
					}
				})
			})
		},
	}
	title := "浏览历史"
	if localOnly {
		title = "本地浏览历史"
	}
	return a.glassScreen(cx, titled(title), clear, func(cx *core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			uid := ""
			if !localOnly {
				uid = a.account.uid.Get()
			}
			return a.historyRows(cx, uid, listSpec{empty: "暂无浏览记录", pushed: true}, true, nil,
				func(item backend.BrowseHistoryItem) { a.openInApp(item.Target) })
		})
	})
}

func (a *App) historyRows(cx *core.Scope, uid string, spec listSpec, manage bool, filter func([]backend.BrowseHistoryItem) []backend.BrowseHistoryItem, choose func(backend.BrowseHistoryItem)) core.Node {
	p := newPager(cx, func(ctx context.Context, page int) ([]backend.BrowseHistoryItem, bool, error) {
		if uid == "" {
			return nil, false, nil
		}
		history, err := a.backend.BrowseHistory(ctx, page)
		return history.Items, history.HasMore, err
	}, historyKey)
	p.name = "browse history"
	var menu recordMenu
	if manage {
		menu = newRecordMenu(cx)
	}
	deleting := make(map[string]bool)
	remove := func(item backend.BrowseHistoryItem) {
		key := historyKey(item)
		if deleting[key] {
			return
		}
		deleteLocal := func() {
			if item.Target.Kind == backend.LinkFeed {
				a.removeLocalHistory(item.Target.Param)
			}
		}
		if item.CloudID == "" {
			deleteLocal()
			return
		}
		deleting[key] = true
		a.cx.Run(func() {
			backgroundErr(a, func(ctx context.Context) error {
				return a.backend.DeleteBrowseHistory(ctx, item.CloudID)
			}, func(err error) {
				delete(deleting, key)
				if err != nil {
					diaglog.Warnf("browse history: delete failed: %v", err)
					a.notice("删除浏览记录失败")
					return
				}
				deleteLocal()
				if !cx.Disposed() {
					p.setItems(slices.DeleteFunc(slices.Clone(p.sourceItems()), func(row backend.BrowseHistoryItem) bool {
						return historyKey(row) == key
					}))
				}
				a.loadAccountCards()
				diaglog.Infof("browse history: deleted account record")
			})
		})
	}
	rows := pagerRows(cx, p, func(cloud []backend.BrowseHistoryItem) []backend.BrowseHistoryItem {
		if uid != "" && !p.loaded.Get() && p.err.Get() == "" && p.loading {
			return nil
		}
		items := mergeHistory(a.history.Get(), cloud)
		if filter != nil {
			items = filter(items)
		}
		return items
	}, historyKey, spec,
		func(cx *core.Scope, entry func() backend.BrowseHistoryItem, _ core.ListRow) core.Node {
			item := a.historyRow(cx, entry, func() { choose(entry()) })
			if spec.inSheet && isGlassUI(cx) {
				item.Class = ""
			}
			if manage {
				return menu.row(cx, item, func() []popupItem {
					current := entry()
					return []popupItem{popupAction(&symbols.Delete, "删除", func() { remove(current) })}
				})
			}
			return item
		})
	return core.Group{rows, menu.sheet(a)}
}

func (a *App) historyRow(cx *core.Scope, entry func() backend.BrowseHistoryItem, press func()) core.View {
	kind := func() string { return entry().KindLabel }
	return tap("打开浏览记录", press,
		core.Style{Direction: core.Row, Height: core.Pt(72), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "bg-background",
		a.avatar(cx, func() backend.Author { return backend.Author{AvatarURL: entry().LogoURL} }, 40),
		column(fill.Merge(core.Style{Gap: 2}), "",
			row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
				row(fill.Merge(core.Style{Gap: 6, AlignItems: core.AlignCenter}), "",
					core.Text{ContentFunc: func() string { return entry().Title }, MaxLines: 1,
						Class: "text-on-surface", Style: textStyle(textBody, 400).Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})},
					core.Show{When: func() bool { return kind() != "" }, Then: func(*core.Scope) core.Node {
						return pill(kind, "bg-surface-container-high text-on-surface-variant")
					}}),
				core.Text{ContentFunc: func() string {
					if viewed := entry().ViewedAt; !viewed.IsZero() {
						return formatTimeNow(viewed)
					}
					return ""
				}, MaxLines: 1,
					Class: "text-on-surface-variant", Style: textStyle(textCaption, 400).Merge(core.Style{FlexShrink: core.NoShrink})}),
			core.Show{When: func() bool { return entry().Subtitle != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: func() string { return entry().Subtitle }, MaxLines: 1,
					Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}
			}}))
}

func historyKey(item backend.BrowseHistoryItem) string {
	return strconv.Itoa(int(item.Target.Kind)) + ":" + item.Target.Param
}

func mergeHistory(local []historyEntry, cloud []backend.BrowseHistoryItem) []backend.BrowseHistoryItem {
	index := make(map[string]int, len(local)+len(cloud))
	items := make([]backend.BrowseHistoryItem, 0, len(local)+len(cloud))
	add := func(item backend.BrowseHistoryItem, legacy bool) {
		key := historyKey(item)
		if i, ok := index[key]; ok {
			if item.ViewedAt.After(items[i].ViewedAt) {
				if legacy {
					// Older local records lack a post type; keep the cloud description.
					items[i].ViewedAt = item.ViewedAt
				} else {
					item.CloudID = items[i].CloudID
					items[i] = item
				}
			}
			return
		}
		index[key] = len(items)
		items = append(items, item)
	}
	for _, item := range cloud {
		add(item, false)
	}
	for _, item := range local {
		add(backend.BrowseHistoryItem{
			Target: backend.LinkTarget{Kind: backend.LinkFeed, Param: item.FeedID},
			Title:  item.postTitle(), Subtitle: item.Title,
			LogoURL: item.AvatarURL, ViewedAt: item.ViewedAt,
		}, item.PostType == "")
	}
	slices.SortStableFunc(items, func(a, b backend.BrowseHistoryItem) int {
		return b.ViewedAt.Compare(a.ViewedAt)
	})
	return items
}
