package app

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// favoriting is the post the favorite sheet is open for. onCloud hears the
// post's favorite state on the account after a save there. depth is the
// page stack's as it opened: a page pushed over it, as the one that makes a
// collection, hides the sheet until it is popped.
type favoriting struct {
	feed    backend.Feed
	onCloud func(backend.FavoriteStatus)
	depth   int
}

const favoriteFolderHeight core.Points = 64

// openFavorite opens the favorite sheet for a post.
func (a *App) openFavorite(f backend.Feed, onCloud func(backend.FavoriteStatus)) {
	if f.ID == "" {
		return
	}
	if !a.localOn(localFavorites) && !a.requireLogin() {
		return
	}
	diaglog.Infof("favorites: opened sheet")
	a.favoriting.Set(&favoriting{feed: f, onCloud: onCloud, depth: a.nav.Depth()})
}

func (a *App) closeFavorite() {
	if a.favoriting.GetUntracked() != nil {
		diaglog.Infof("favorites: closed sheet")
		a.favoriting.Set(nil)
	}
}

func (a *App) locallySaved(feedID string) bool {
	return a.localOn(localFavorites) && slices.ContainsFunc(a.saves.folders.Get(), func(f localFolder) bool { return f.has(feedID) })
}

// favoriteSheet chooses the folders a post is in, on the device or with the
// account, and leads to making a new one.
func (a *App) favoriteSheet() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		store := core.NewSignal(cx, blockLocal)
		saving := core.NewSignal(cx, false)
		// local holds the local folders chosen; cloud the collections changed.
		local := core.NewSignalFunc(cx, map[string]bool{}, nil)
		cloud := core.NewSignalFunc(cx, map[string]bool{}, nil)
		var cursor backend.ListCursor
		collections := newBatchPager(cx, func(page int) func(context.Context) (pageBatch[backend.Collection], error) {
			from := cursor
			if page == 1 {
				from = backend.ListCursor{}
			}
			id := ""
			if t := a.favoriting.GetUntracked(); t != nil {
				id = t.feed.ID
			}
			return func(ctx context.Context) (pageBatch[backend.Collection], error) {
				r, err := a.backend.Collections(ctx, id, page, from)
				return pageBatch[backend.Collection]{items: r.Items, hasMore: r.HasMore, apply: func() { cursor = r.Cursor }}, err
			}
		}, func(c backend.Collection) string { return c.ID })
		open := func() bool {
			t := a.favoriting.Get()
			return t != nil && a.nav.Depth() == t.depth
		}
		cx.Effect(func() {
			t := a.favoriting.Get()
			if t == nil {
				return
			}
			core.Untracked(cx, func() struct{} {
				in := map[string]bool{}
				for _, f := range a.saves.folders.GetUntracked() {
					if f.has(t.feed.ID) {
						in[f.ID] = true
					}
				}
				// A first save goes to a default folder, made once it is kept.
				if len(a.saves.folders.GetUntracked()) == 0 {
					in[defaultFolderKey] = true
				}
				local.Set(in)
				cloud.Set(map[string]bool{})
				saving.Set(false)
				store.Set(a.defaultStore(localFavorites))
				if collections.started {
					collections.reset()
				}
				return struct{}{}
			})
		})
		// A collection made while the sheet is open shows in its list.
		revision := a.account.collections.GetUntracked()
		cx.Effect(func() {
			if next := a.account.collections.Get(); next != revision {
				revision = next
				if collections.started {
					collections.reset()
				}
			}
		})
		close := func() {
			if !saving.GetUntracked() {
				a.closeFavorite()
			}
		}
		toggle := func(set *core.Signal[map[string]bool], id string, now bool) {
			next := maps.Clone(set.GetUntracked())
			next[id] = !now
			set.Set(next)
		}
		folderRow := func(name string, count func() string, checked func() bool, press func()) core.Node {
			item := tap(name, press, core.Style{Direction: core.Row, MinHeight: core.Pt(favoriteFolderHeight), Padding: core.Symmetric(8, 4), Gap: 16, AlignItems: core.AlignCenter}, "",
				icon(&symbols.Folder, 24, "text-on-surface-variant"),
				column(fill.Merge(core.Style{Gap: 2}), "",
					label(name, textBody, 400, "text-on-surface"),
					core.Text{ContentFunc: count, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}),
				core.Show{When: checked, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 24, "text-primary") }})
			item.Role, item.Checked = core.RoleCheckbox, checked
			item.Disabled = saving.Get
			return item
		}
		localRowsNode := core.Dynamic(func(cx *core.Scope) core.Node {
			folders := a.saves.folders.Get()
			if len(folders) == 0 {
				folders = []localFolder{{ID: defaultFolderKey, Name: defaultFolderName}}
			}
			items := make([]core.Node, len(folders))
			for i, f := range folders {
				id, n := f.ID, len(f.Items)
				checked := func() bool { return local.Get()[id] }
				items[i] = folderRow(f.Name, func() string { return strconv.Itoa(n) + "个内容" }, checked,
					func() { toggle(local, id, local.GetUntracked()[id]) })
			}
			return column(core.Style{}, "", items...)
		})
		cloudRowsNode := func(cx *core.Scope) core.Node {
			list := pagerList(cx, collections, listSpec{
				inSheet: true, noRefresh: true, quietPaging: true, estimatedSize: favoriteFolderHeight,
				empty: "暂无收藏单", emptyHint: "新建一个收藏单来收藏帖子。",
			}, func(cx *core.Scope, get func() backend.Collection, _ core.ListRow) core.Node {
				checked := func() bool {
					c := get()
					if next, changed := cloud.Get()[c.ID]; changed {
						return next
					}
					return c.Contains
				}
				item := tap("", func() {
					c := get()
					next := maps.Clone(cloud.GetUntracked())
					if _, changed := next[c.ID]; changed {
						delete(next, c.ID)
					} else {
						next[c.ID] = !c.Contains
					}
					cloud.Set(next)
				}, core.Style{Direction: core.Row, MinHeight: core.Pt(favoriteFolderHeight), Padding: core.Symmetric(8, 4), Gap: 16, AlignItems: core.AlignCenter}, "",
					icon(&symbols.Folder, 24, "text-on-surface-variant"),
					column(fill.Merge(core.Style{Gap: 2}), "",
						core.Text{ContentFunc: func() string { return get().Name }, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 400)},
						core.Text{ContentFunc: func() string { return formatCount(get().Count) + "个内容" }, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}),
					core.Show{When: checked, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 24, "text-primary") }})
				item.Role, item.Checked = core.RoleCheckbox, checked
				item.Disabled = saving.Get
				item.LabelFunc = func() string { return get().Name }
				return item
			}).list
			list.Viewport = core.ListViewportParent
			list.Style = core.Style{}
			list.Footer = nil
			return list
		}
		rows := core.Dynamic(func(cx *core.Scope) core.Node {
			if store.Get() == blockCloud && a.account.uid.Get() != "" {
				collections.ensure()
				return cloudRowsNode(cx)
			}
			return localRowsNode
		})
		create := func() {
			s := store.GetUntracked()
			if s == blockCloud {
				a.newCloudCollection()
				return
			}
			a.push(routeCollectionNew, "local")
		}
		done := func() {
			t := a.favoriting.GetUntracked()
			if t == nil {
				return
			}
			s := store.GetUntracked()
			if s == blockLocal {
				keep := local.GetUntracked()
				if keep[defaultFolderKey] && len(a.saves.folders.GetUntracked()) == 0 {
					keep = maps.Clone(keep)
					delete(keep, defaultFolderKey)
					keep[a.createLocalFolder(defaultFolderName, "").ID] = true
				}
				a.fileFavorite(t.feed, keep)
				a.closeFavorite()
				return
			}
			var add, remove []string
			changes := cloud.GetUntracked()
			for _, c := range collections.items.GetUntracked() {
				if next, changed := changes[c.ID]; changed {
					if next {
						add = append(add, c.ID)
					} else {
						remove = append(remove, c.ID)
					}
				}
			}
			if len(add)+len(remove) == 0 {
				a.closeFavorite()
				return
			}
			saving.Set(true)
			backgroundOn(a.cx, func(ctx context.Context) (backend.FavoriteStatus, error) {
				return a.backend.SetCollections(ctx, t.feed.ID, add, remove)
			}, func(status backend.FavoriteStatus, err error) {
				saving.Set(false)
				if err != nil {
					a.notice("收藏失败：" + err.Error())
					return
				}
				diaglog.Infof("favorites: account collections changed (+%d -%d)", len(add), len(remove))
				if t.onCloud != nil {
					t.onCloud(status)
				}
				a.collectionsChanged()
				a.closeFavorite()
				if status.Favorited {
					a.notice("已收藏")
				} else {
					a.notice("已取消收藏")
				}
			})
		}
		return a.bottomSheet(open, close,
			row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "",
				label("收藏到", textTitle, 500, "text-on-surface"), spacer,
				textButtonWithDisabled("新建收藏单", create, saving.Get)),
			a.storeChoice(cx, localFavorites, store, saving.Get),
			core.Scroll{TestID: "favorite-folders", StyleFunc: func() core.Style {
				return core.Style{MaxHeight: core.Pt(min(4.5*favoriteFolderHeight, cx.Env().Window().Height*0.42))}
			}, Children: []core.Node{rows}},
			row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", spacer,
				textButtonWithDisabled("取消", close, saving.Get), filledButton("完成", func() bool { return !saving.Get() }, done)),
		)
	})
}

// newCloudCollection opens the page that makes a collection on the account,
// once the server says there is room for one.
func (a *App) newCloudCollection() {
	if a.collectionCheck || !a.requireLogin() {
		return
	}
	a.collectionCheck = true
	backgroundErr(a, a.backend.CheckCollectionCount, func(err error) {
		a.collectionCheck = false
		if err != nil {
			a.notice(err.Error())
			return
		}
		a.push(routeCollectionNew, "cloud")
	})
}
