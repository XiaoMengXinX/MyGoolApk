package app

import (
	"context"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeLocalCollections = "local-collections"

func (a *App) collectionsChanged() {
	s := a.account.collections
	s.Set(s.GetUntracked() + 1)
}

// collectionsPage is the account's collections, the ones it follows, and
// the device's folders. A guest has the device's alone, without tabs.
func (a *App) collectionsPage(cx *core.Scope, preferLocal bool) core.Node {
	if a.account.uid.GetUntracked() == "" {
		add := iconAction(&symbols.Add, "新建收藏夹", func() { a.push(routeCollectionNew, "local") })
		return a.glassScreen(cx, titled("本地收藏"), add, func(cx *core.Scope) core.Node {
			return a.localFoldersList(cx, listSpec{pushed: true})
		})
	}
	tabs := accountTabs(accountCollections)
	selected := 0
	if !a.localOn(localFavorites) {
		tabs = tabs[:2]
	} else if preferLocal {
		selected = len(tabs) - 1
	}
	g := a.newTabGroup(cx, tabs, selected)
	g.pushed = true
	g.local = func(cx *core.Scope, _ int) core.Node { return a.localFoldersList(cx, listSpec{pushed: true}) }
	revision := a.account.collections.GetUntracked()
	cx.Effect(func() {
		next := a.account.collections.Get()
		if next != revision {
			revision = next
			g.reload(tabPage)
		}
	})
	add := core.Dynamic(func(*core.Scope) core.Node {
		switch {
		case g.tabs[g.selected.Get()].Kind == tabLocal:
			return iconAction(&symbols.Add, "新建收藏夹", func() { a.push(routeCollectionNew, "local") })
		case g.selected.Get() == 0:
			return iconAction(&symbols.Add, "新建收藏单", a.newCloudCollection)
		}
		return nil
	})
	return a.glassScreen(cx, titled("我的收藏"), add, func(cx *core.Scope) core.Node { return g.view(cx, nil) })
}

func (a *App) collectionPage(cx *core.Scope, title, id string) core.Node {
	detail := core.NewSignalFunc(cx, backend.CollectionDetail{CollectionDraft: backend.CollectionDraft{Title: title}}, nil)
	busy := core.NewSignal(cx, false)
	detailErr := core.NewSignal(cx, "")
	closed := false
	cx.Cleanup(func() { closed = true })
	owned := func() bool {
		d := detail.Get()
		return d.Author.ID != "" && d.Author.ID == a.account.uid.Get()
	}
	revision := 0
	load := func() {
		revision++
		request := revision
		background(a, func(ctx context.Context) (backend.CollectionDetail, error) {
			return a.backend.CollectionDetail(ctx, id)
		}, func(d backend.CollectionDetail, err error) {
			if request != revision {
				return
			}
			if err != nil {
				detailErr.Set(err.Error())
				return
			}
			detail.Set(d)
			detailErr.Set("")
		})
	}
	load()
	// The edit page saves to the server; the detail reads it again. Its own
	// changes it has applied already.
	seen := a.account.collections.GetUntracked()
	changed := func() {
		seen = a.account.collections.GetUntracked() + 1
		a.collectionsChanged()
	}
	follow := func() {
		if busy.GetUntracked() || !a.requireLogin() {
			return
		}
		next := !detail.GetUntracked().Followed
		busy.Set(true)
		a.changeFollow(next, detail.GetUntracked().Title, func(ctx context.Context) error {
			return a.backend.SetCollectionFollow(ctx, id, next)
		}, func(err error) {
			busy.Set(false)
			if err != nil {
				a.notice("未能更新关注状态：" + err.Error())
				return
			}
			revision++
			d := detail.GetUntracked()
			if d.Followed != next {
				if next {
					d.Followers++
				} else {
					d.Followers = max(0, d.Followers-1)
				}
				d.Followed = next
				detail.Set(d)
			}
			changed()
		}, func() { busy.Set(false) })
	}
	remove := func() {
		cx.ShowAlert(core.AlertConfig{
			Title: "删除收藏单？", Message: "此操作会删除收藏单及其中的收藏记录。", Cancelable: true,
			Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "删除", Role: core.AlertDestructive}},
		}, func(choice int) {
			if choice != 1 {
				return
			}
			pop := a.nav.popCurrent()
			busy.Set(true)
			// The alert's own scope ends with its callback; the app's keeps the request.
			backgroundOn(a.cx, func(ctx context.Context) (struct{}, error) { return struct{}{}, a.backend.DeleteCollection(ctx, id) }, func(_ struct{}, err error) {
				busy.Set(false)
				if err != nil {
					a.notice("删除失败：" + err.Error())
					return
				}
				changed()
				if !closed {
					pop()
				}
			})
		})
	}
	type collectionHeaderShape struct {
		errText     string
		loaded      bool
		canFollow   bool
		coverURL    string
		description string
	}
	header := dynamicShape(cx, func() collectionHeaderShape {
		d := detail.Get()
		return collectionHeaderShape{
			errText:     detailErr.Get(),
			loaded:      d.Author.ID != "",
			canFollow:   d.Public && d.Author.ID != a.account.uid.Get(),
			coverURL:    d.CoverURL,
			description: d.Description,
		}
	}, func(cx *core.Scope, shape collectionHeaderShape) core.Node {
		if shape.errText != "" {
			return errorBanner(shape.errText, load, func() { detailErr.Set("") })
		}
		if !shape.loaded {
			return core.Group{}
		}
		meta := func() string {
			d := detail.Get()
			visibility := "私密"
			if d.Public {
				visibility = "公开"
			}
			return joinNonEmpty([]string{visibility, formatCount(d.Items) + "个内容", formatCount(d.Followers) + "人关注"}, "  ")
		}
		var cover core.Node
		if shape.coverURL != "" {
			cover = a.clippedPic(cx, shape.coverURL, 72, 72, 12)
		}
		var action core.Node
		if shape.canFollow {
			action = followActionButton(cx, followButtonSpec{
				followed:           func() bool { return detail.Get().Followed },
				enabled:            func() bool { return !busy.Get() },
				onPress:            follow,
				height:             36,
				hPad:               18,
				followedText:       "取消关注",
				followedLabel:      "取消关注",
				glassFollowedClass: "text-primary",
			})
		}
		var description core.Node
		if shape.description != "" {
			description = label(shape.description, textBody, 400, "text-on-surface")
		}
		return column(core.Style{Padding: core.All(16), Gap: 12}, "bg-surface-container-low",
			row(core.Style{AlignItems: core.AlignCenter, Gap: 12}, "", cover,
				column(fill.Merge(core.Style{Gap: 4}), "",
					tap("收藏单作者", func() { a.openUser(detail.GetUntracked().Author) }, core.Style{AlignSelf: core.AlignStart},
						"", core.Text{ContentFunc: func() string { return displayName(detail.Get().Author.Name) }, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 500)}),
					core.Text{ContentFunc: meta, MaxLines: 2, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}), action),
			description)
	})
	l := a.newPageList(cx, backend.CollectionURLPrefix+id, title, nil, 0, "")
	cleanup := func() {
		cx.ShowAlert(core.AlertConfig{
			Title: "清除失效内容？", Message: "酷安会清除这个收藏单中已失效的内容。", Cancelable: true,
			Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "清除", Role: core.AlertDestructive}},
		}, func(choice int) {
			if choice != 1 || !owned() || busy.GetUntracked() {
				return
			}
			busy.Set(true)
			backgroundOn(cx, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, a.backend.RemoveUnusableCollectionItems(ctx, id)
			}, func(_ struct{}, err error) {
				busy.Set(false)
				if err != nil {
					diaglog.Warnf("collections: account cleanup failed: %v", err)
					a.notice("清除失败：" + err.Error())
					return
				}
				diaglog.Infof("collections: account cleanup requested")
				a.notice("酷安已开始清除，约5分钟后完成")
			})
		})
	}
	actions := core.Show{When: func() bool { return owned() && !busy.Get() }, Then: func(*core.Scope) core.Node {
		return row(core.Style{AlignItems: core.AlignCenter}, "",
			iconAction(&symbols.DoneAll, "清除失效内容", cleanup),
			core.Show{When: func() bool { return !detail.Get().Default }, Then: func(*core.Scope) core.Node {
				return row(core.Style{AlignItems: core.AlignCenter}, "",
					textButton("编辑", func() { a.push(routeCollectionEdit, "cloud:"+id) }),
					iconAction(&symbols.Delete, "删除收藏单", remove))
			}})
	}}
	cx.Effect(func() {
		if next := a.account.collections.Get(); next != seen {
			seen = next
			load()
		}
	})
	return a.glassScreen(cx, func() string { return detail.Get().Title }, actions, func(cx *core.Scope) core.Node {
		return a.entryList(cx, l, listSpec{pushed: true, header: header, onRefresh: func() { load(); l.p.reload() }})
	})
}
