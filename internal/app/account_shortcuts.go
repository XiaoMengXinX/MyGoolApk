package app

import (
	"net/url"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeAccountShortcuts = "account-shortcuts"

type accountShortcut struct {
	id, title string
	icon      *symbol
	open      func()
}

var defaultAccountShortcuts = []string{"likes", "replies", "articles", "history", "follows", "collections", "ratings", "blocks"}

func (a *App) myShortcutItems() []accountShortcut {
	list := func(title, source string) func() { return func() { a.openList(title, source) } }
	uid := a.account.uid.GetUntracked()
	return []accountShortcut{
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
		{"scan", "扫一扫", &symbols.QrCodeScanner, func() { a.push(routeQRScanner, "") }},
	}
}

func partitionShortcuts(all []accountShortcut, ids []string) (shown, hidden []accountShortcut) {
	if ids == nil {
		ids = defaultAccountShortcuts
	}
	for _, id := range ids {
		if i := slices.IndexFunc(all, func(item accountShortcut) bool { return item.id == id }); i >= 0 {
			shown = append(shown, all[i])
		}
	}
	for _, item := range all {
		if !slices.Contains(ids, item.id) {
			hidden = append(hidden, item)
		}
	}
	return shown, hidden
}

func (a *App) myShortcuts() core.Node {
	shown, _ := partitionShortcuts(a.myShortcutItems(), a.account.shortcuts.Get())
	more := textButton("更多功能", func() { a.push(routeAccountShortcuts, "") })
	more.Style.Height = core.Pt(36)
	header := row(core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Left: 16, Right: 4}}, "",
		core.Text{Content: "快捷入口", Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 600))}, more)
	rows := []core.Node{header}
	const columns = 4
	for start := 0; start < len(shown); start += columns {
		cells := make([]core.Node, 0, columns)
		for _, item := range shown[start:min(start+columns, len(shown))] {
			cells = append(cells, tap(item.title, item.open, fill.Merge(core.Style{
				AlignItems: core.AlignCenter, Gap: 8, Padding: core.Symmetric(12, 2), CornerRadius: 16,
			}), "", icon(item.icon, 24, "text-on-surface-variant"),
				core.Text{Content: item.title, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textCaption, 500)}))
		}
		for len(cells) < columns {
			cells = append(cells, spacer)
		}
		rows = append(rows, row(core.Style{Padding: core.Symmetric(0, 4)}, "", cells...))
	}
	return listGroup(rows...)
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
			nodes := []core.Node{settingsLabel("已添加")}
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
					items = append(items, accountCardEditRow(item.title, accountCardToggle(item.title, false,
						func() { a.saveAccountShortcuts(append(slices.Clone(ids), item.id)) })))
				}
				nodes = append(nodes, settingsLabel("未添加"), listGroup(items...))
			}
			return column(core.Style{Padding: core.Symmetric(0, 16), Gap: 8}, "", append(nodes, bottomSpace(24, true))...)
		}),
	}})
}
