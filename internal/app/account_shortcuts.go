package app

import (
	"fmt"
	"net/url"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const (
	routeAccountShortcuts = "account-shortcuts"
	maxAccountShortcuts   = 8
)

type accountShortcut struct {
	id, title string
	icon      *symbol
	open      func()
}

var defaultAccountShortcuts = []string{"likes", "replies", "articles", "history", "follows", "collections", "ratings", "blocks"}

func (a *App) myShortcutItems() []accountShortcut {
	list := func(title, source string) func() { return func() { a.openList(title, source) } }
	uid := a.account.uid.GetUntracked()
	items := []accountShortcut{
		{"likes", "我的赞", &symbols.FavoriteOutline, list("我的赞", backend.MyLikesURL)},
		{"replies", "我的回复", &symbols.Comment, list("我的回复", accountReplies)},
		{"articles", "我的图文", &symbols.Article, func() { a.push(routeAccountArticles, uid) }},
		{"history", "浏览历史", &symbols.History, a.openHistory},
		{"follows", "我的关注", &symbols.Tag, list("我的关注", accountFollows)},
		{"collections", "我的收藏", &symbols.Folder, list("我的收藏", accountCollections)},
		{"ratings", "我的点评", &symbols.Star, list("我的点评", accountRatings)},
		{"blocks", "黑名单", &symbols.Block, list("黑名单", backend.MyBlocksURL)},
		{"equipment", "我的装备", &symbols.Devices, func() {
			a.openWebPage("我的装备", "https://m.coolapk.com/myDevice/"+url.PathEscape(uid))
		}},
		{"qr", "二维码名片", &symbols.QrCode, func() { a.push(routeProfileQR, uid) }},
	}
	if !a.cx.Env().Desktop() {
		items = append(items, accountShortcut{"scan", "扫一扫", &symbols.QrCodeScanner, func() { a.push(routeQRScanner, "") }})
	}
	return items
}

func partitionShortcuts(all []accountShortcut, ids []string) (shown, hidden []accountShortcut) {
	if ids == nil {
		ids = defaultAccountShortcuts
	}
	for _, id := range ids {
		if i := slices.IndexFunc(all, func(item accountShortcut) bool { return item.id == id }); i >= 0 {
			shown = append(shown, all[i])
			if len(shown) == maxAccountShortcuts {
				break
			}
		}
	}
	for _, item := range all {
		if !slices.ContainsFunc(shown, func(shortcut accountShortcut) bool { return shortcut.id == item.id }) {
			hidden = append(hidden, item)
		}
	}
	return shown, hidden
}

func (a *App) myShortcuts() core.Node {
	shown, _ := partitionShortcuts(a.myShortcutItems(), a.account.shortcuts.Get())
	header := accountSectionAction("快捷入口", "更多功能", &symbols.ChevronRight, func() { a.push(routeAccountShortcuts, "") })
	rows := []core.Node{header}
	const columns = 4
	cell := fill.Merge(core.Style{
		AlignItems: core.AlignCenter, Gap: 4, Padding: core.Symmetric(10, 2), CornerRadius: 16,
	})
	for start := 0; start < len(shown); start += columns {
		cells := make([]core.Node, 0, columns)
		for _, item := range shown[start:min(start+columns, len(shown))] {
			text := textStyle(textCaption, 500)
			text.Width, text.TextAlign = core.Pct(100), core.TextAlignCenter
			cells = append(cells, tap(item.title, item.open, cell, "", icon(item.icon, 24, "text-on-surface-variant"),
				core.Text{Content: item.title, MaxLines: 1, Class: "text-on-surface", Style: text}))
		}
		for len(cells) < columns {
			cells = append(cells, core.View{Style: cell})
		}
		padding := core.Symmetric(0, 4)
		if start+columns >= len(shown) {
			padding.Bottom = 6
		}
		rows = append(rows, row(core.Style{Padding: padding}, "", cells...))
	}
	return listGroup(rows...)
}

func accountSectionAction(title, action string, glyph *symbol, open func()) core.View {
	return tap(action, open, core.Style{
		Direction: core.Row, MinHeight: core.Pt(48), Padding: core.Symmetric(0, 16), Gap: 8, AlignItems: core.AlignCenter,
	}, "", core.Text{Content: title, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 600))},
		icon(glyph, 20, "text-on-surface-variant"))
}

func (a *App) saveAccountShortcuts(ids []string) {
	if a.local.AccountShortcuts == nil {
		a.local.AccountShortcuts = make(map[string][]string)
	}
	a.local.AccountShortcuts[a.account.uid.GetUntracked()] = ids
	a.account.shortcuts.Set(ids)
	a.saveLocalState()
	diaglog.Infof("account shortcuts: saved count=%d", len(ids))
}

func (a *App) accountShortcutsPage(cx *core.Scope) core.Node {
	all := a.myShortcutItems()
	editing := core.NewSignal(cx, false)
	return a.screen(func() string {
		if editing.Get() {
			return "自定义快捷入口"
		}
		return "更多功能"
	}, core.Dynamic(func(*core.Scope) core.Node {
		if editing.Get() {
			return textButton("完成", func() { editing.Set(false) })
		}
		return textButton("自定义", func() { editing.Set(true) })
	}), core.Scroll{Style: fill, Children: []core.Node{
		core.Dynamic(func(cx *core.Scope) core.Node {
			if !editing.Get() {
				items := make([]core.Node, 0, len(all))
				for _, item := range all {
					items = append(items, listItem(item.icon, item.title, nil, item.open))
				}
				return column(core.Style{Padding: core.All(16)}, "", listGroup(items...), bottomSpace(24, true))
			}

			shown, hidden := partitionShortcuts(all, a.account.shortcuts.Get())
			ids, titles := make([]string, len(shown)), make([]string, len(shown))
			for i, item := range shown {
				ids[i], titles[i] = item.id, item.title
			}
			full := len(shown) == maxAccountShortcuts
			nodes := []core.Node{settingsLabel(fmt.Sprintf("已添加（%d/%d）", len(shown), maxAccountShortcuts))}
			if len(shown) == 0 {
				nodes = append(nodes, cardTitle("暂无快捷入口", core.All(16)))
			} else {
				nodes = append(nodes, accountItemOrder(cx, titles, func(from, to int) {
					next := slices.Delete(slices.Clone(ids), from, from+1)
					a.saveAccountShortcuts(slices.Insert(next, to, ids[from]))
				}, func(i int) {
					a.saveAccountShortcuts(slices.Delete(slices.Clone(ids), i, i+1))
				}))
			}
			if len(hidden) > 0 {
				items := make([]core.Node, 0, len(hidden))
				for _, item := range hidden {
					add := accountCardToggle(item.title, false, func() {
						a.saveAccountShortcuts(append(slices.Clone(ids), item.id))
					})
					if full {
						add.Disabled = func() bool { return true }
						add.Style.Opacity = core.Alpha(0.38)
					}
					items = append(items, accountCardEditRow(item.title, add))
				}
				nodes = append(nodes, settingsLabel("未添加"), listGroup(items...))
			}
			return column(core.Style{Padding: core.Symmetric(0, 16), Gap: 8}, "", append(nodes, bottomSpace(24, true))...)
		}),
	}})
}
