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

// defaultGuestShortcuts are a guest's: what the device keeps on its own.
var defaultGuestShortcuts = []string{"localFollows", "collections", "blocks", "history"}

func (a *App) defaultShortcuts() []string {
	if a.account.uid.GetUntracked() == "" {
		return defaultGuestShortcuts
	}
	return defaultAccountShortcuts
}

// myShortcutItems are the entries the 我的 page offers: the account's own
// lists when signed in, and the device's, which a guest has alone. The
// collections entry opens the account's and the device's folders together.
func (a *App) myShortcutItems() []accountShortcut {
	list := func(title, source string) func() { return func() { a.openList(title, source) } }
	uid := a.account.uid.GetUntracked()
	collections := "我的收藏"
	if uid == "" {
		collections = "本地收藏"
	}
	var items []accountShortcut
	if uid != "" {
		items = append(items,
			accountShortcut{"likes", "我的赞", &symbols.FavoriteOutline, list("我的赞", backend.MyLikesURL)},
			accountShortcut{"replies", "我的回复", &symbols.Comment, list("我的回复", accountReplies)},
			accountShortcut{"articles", "我的图文", &symbols.Article, func() { a.push(routeAccountArticles, uid) }})
	}
	items = append(items, accountShortcut{"history", "浏览历史", &symbols.History, a.openHistory})
	if uid != "" {
		items = append(items, accountShortcut{"follows", "我的关注", &symbols.Tag, list("我的关注", accountFollows)})
	}
	if a.localOn(localFollows) {
		items = append(items, accountShortcut{"localFollows", "本地关注", &symbols.Person, func() { a.push(routeLocalFollows, "") }})
	}
	if uid != "" || a.localOn(localFavorites) {
		items = append(items, accountShortcut{"collections", collections, &symbols.Folder, list(collections, accountCollections)})
	}
	if uid != "" {
		items = append(items, accountShortcut{"ratings", "我的点评", &symbols.Star, list("我的点评", accountRatings)})
	}
	if uid != "" || a.localOn(localBlocks) {
		items = append(items, accountShortcut{"blocks", "屏蔽规则", &symbols.Block, a.openBlockRules})
	}
	if uid != "" {
		items = append(items,
			accountShortcut{"equipment", "我的装备", &symbols.Devices, func() {
				a.openWebPage("我的装备", "https://m.coolapk.com/myDevice/"+url.PathEscape(uid))
			}},
			accountShortcut{"qr", "二维码名片", &symbols.QrCode, func() { a.push(routeProfileQR, uid) }})
	}
	if !a.cx.Env().Desktop() {
		items = append(items, accountShortcut{"scan", "扫一扫", &symbols.QrCodeScanner, func() { a.push(routeQRScanner, "") }})
	}
	return items
}

func partitionShortcuts(all []accountShortcut, ids, defaults []string) (shown, hidden []accountShortcut) {
	if ids == nil {
		ids = defaults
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
	a.localOff.Get()
	shown, _ := partitionShortcuts(a.myShortcutItems(), a.account.shortcuts.Get(), a.defaultShortcuts())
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
	}, textButtonFunc(func() string {
		if editing.Get() {
			return "完成"
		}
		return "自定义"
	}, func() {
		editing.Set(!editing.GetUntracked())
	}), core.Scroll{Style: fill, Children: []core.Node{
		core.Dynamic(func(cx *core.Scope) core.Node {
			if !editing.Get() {
				items := make([]core.Node, 0, len(all))
				for _, item := range all {
					items = append(items, listItem(item.icon, item.title, nil, item.open))
				}
				return column(core.Style{Padding: core.All(16)}, "", listGroup(items...), bottomSpace(24, true))
			}

			shown, hidden := partitionShortcuts(all, a.account.shortcuts.Get(), a.defaultShortcuts())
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
