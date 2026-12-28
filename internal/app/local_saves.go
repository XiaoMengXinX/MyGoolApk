package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeLocalFollows = "local-follows"

// Kinds of what the device follows.
const (
	followUser    = "user"
	followTopic   = "topic"
	followProduct = "product"
)

// localFollow is a user, topic or product followed on this device. ID is
// the UID, the topic's name or the product's ID.
type localFollow struct {
	Kind    string    `json:"kind"`
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	LogoURL string    `json:"logo,omitempty"`
	At      time.Time `json:"at"`
}

func (f localFollow) key() string { return f.Kind + ":" + f.ID }

func (f localFollow) kindLabel() string {
	switch f.Kind {
	case followUser:
		return "用户"
	case followProduct:
		return "数码"
	}
	return "话题"
}

// localFavorite is a post saved on this device: what opens it and what its
// row shows.
type localFavorite struct {
	FeedID      string    `json:"feedID"`
	Excerpt     string    `json:"excerpt,omitempty"`
	Author      string    `json:"author,omitempty"`
	AvatarURL   string    `json:"avatarURL,omitempty"`
	PostType    string    `json:"postType,omitempty"`
	SavedAt     time.Time `json:"savedAt"`
	Unavailable bool      `json:"unavailable,omitempty"`
}

// localFolder holds saved posts, the newest first.
type localFolder struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Items       []localFavorite `json:"items,omitempty"`
	Created     time.Time       `json:"created"`
}

func (f localFolder) has(feedID string) bool {
	return slices.ContainsFunc(f.Items, func(it localFavorite) bool { return it.FeedID == feedID })
}

// localSaves is what the device follows and saves, apart from any account.
type localSaves struct {
	follows *core.Signal[[]localFollow]
	folders *core.Signal[[]localFolder]
}

func (a *App) newLocalSaves(cx *core.Scope) {
	a.saves = localSaves{
		follows: core.NewSignalFunc(cx, a.local.LocalFollows, nil),
		folders: core.NewSignalFunc(cx, a.local.LocalFolders, nil),
	}
}

func (a *App) usesLocalFollows() bool {
	return a.localOn(localFollows) && (a.account.uid.Get() == "" || a.followOnDevice.Get())
}

// toggleLocalFollow follows f on the device, or leaves it.
func (a *App) toggleLocalFollow(f localFollow) {
	a.setLocalFollow(f, !a.localFollowed(f.Kind, f.ID))
}

func (a *App) localFollowed(kind, id string) bool {
	return slices.ContainsFunc(a.saves.follows.Get(), func(f localFollow) bool { return f.Kind == kind && f.ID == id })
}

// setLocalFollow follows f on this device, or leaves it.
func (a *App) setLocalFollow(f localFollow, follow bool) {
	next := slices.DeleteFunc(slices.Clone(a.saves.follows.GetUntracked()), func(x localFollow) bool { return x.key() == f.key() })
	if follow {
		f.At = time.Now()
		next = append([]localFollow{f}, next...)
		a.notice("已加入本地关注")
	} else {
		a.notice("已取消本地关注")
	}
	diaglog.Infof("local follows: %s (follow=%t), %d in all", f.Kind, follow, len(next))
	if f.Kind == followUser || f.Kind == followProduct {
		if id, err := strconv.ParseUint(f.ID, 10, 64); err == nil {
			diaglog.Debugf("local follow target: %s %d", f.Kind, id)
		}
	}
	a.local.LocalFollows = next
	a.saveLocalState()
	a.saves.follows.Set(next)
}

func (a *App) setLocalFolders(folders []localFolder) {
	a.local.LocalFolders = folders
	a.saveLocalState()
	a.saves.folders.Set(folders)
}

// defaultFolderKey stands for the folder a first save makes.
const (
	defaultFolderKey  = ""
	defaultFolderName = "默认收藏夹"
)

func newFolderID() string { return strconv.FormatInt(time.Now().UnixNano(), 36) }

func (a *App) createLocalFolder(name, description string) localFolder {
	folder := localFolder{ID: newFolderID(), Name: name, Description: description, Created: time.Now()}
	a.setLocalFolders(append(slices.Clone(a.saves.folders.GetUntracked()), folder))
	diaglog.Infof("local folders: created one, %d in all", len(a.local.LocalFolders))
	return folder
}

func (a *App) editLocalFolder(id, name, description string) {
	folders := slices.Clone(a.saves.folders.GetUntracked())
	for i := range folders {
		if folders[i].ID == id {
			folders[i].Name, folders[i].Description = name, description
		}
	}
	diaglog.Infof("local folders: edited one")
	a.setLocalFolders(folders)
}

func (a *App) deleteLocalFolder(id string) {
	diaglog.Infof("local folders: deleted one")
	a.setLocalFolders(slices.DeleteFunc(slices.Clone(a.saves.folders.GetUntracked()), func(f localFolder) bool { return f.ID == id }))
}

// fileFavorite puts a post into the folders in keep and takes it out of the
// others.
func (a *App) fileFavorite(f backend.Feed, keep map[string]bool) {
	if post := f.Forward; f.ReplyID != "" && post != nil {
		// A comment's card saves the post it is on.
		f = backend.Feed{ID: f.ID, Author: post.Author, Content: post.Content}
	}
	item := localFavorite{FeedID: f.ID, Author: f.Author.Name, AvatarURL: f.Author.AvatarURL,
		PostType: f.ShareLabel(), Excerpt: f.Title, SavedAt: time.Now()}
	if item.Excerpt == "" {
		item.Excerpt = truncateRunes(strings.TrimSpace(f.Content), 80)
	}
	folders := slices.Clone(a.saves.folders.GetUntracked())
	in := 0
	changed := false
	for i := range folders {
		folder := &folders[i]
		had := folder.has(f.ID)
		switch {
		case keep[folder.ID] && !had:
			changed = true
			folder.Items = append([]localFavorite{item}, folder.Items...)
		case !keep[folder.ID] && had:
			changed = true
			folder.Items = slices.DeleteFunc(slices.Clone(folder.Items), func(it localFavorite) bool { return it.FeedID == f.ID })
		}
		if keep[folder.ID] {
			in++
		}
	}
	if !changed {
		return
	}
	diaglog.Infof("local folders: post kept in %d folders", in)
	a.setLocalFolders(folders)
	if in > 0 {
		a.notice("已收藏到本地")
	} else {
		a.notice("已移出本地收藏夹")
	}
}

func (a *App) removeFavorite(folderID, feedID string) {
	folders := slices.Clone(a.saves.folders.GetUntracked())
	for i := range folders {
		if folders[i].ID == folderID {
			folders[i].Items = slices.DeleteFunc(slices.Clone(folders[i].Items), func(it localFavorite) bool { return it.FeedID == feedID })
		}
	}
	diaglog.Infof("local folders: removed a post")
	a.setLocalFolders(folders)
}

// localRows lists rows read from a signal, with the empty state of a list.
func localRows[R any](cx *core.Scope, rows func() []R, key func(R) string, spec listSpec, item func(cx *core.Scope, get func() R) core.Node) core.Node {
	p := newPager(cx, func(context.Context, int) ([]R, bool, error) { return nil, false, nil }, key)
	spec.noRefresh = true
	return pagerRows(cx, p, func([]R) []R { return rows() }, key, spec,
		func(cx *core.Scope, get func() R, _ core.ListRow) core.Node { return item(cx, get) })
}

// savedRow is a row of a local list: a picture, a title over a subtitle,
// and trailing actions.
func (a *App) savedRow(cx *core.Scope, name string, picture func() string, round bool, title, subtitle, kind func() string, open func(), trailing core.Node) core.Node {
	pic := a.avatar(cx, func() backend.Author { return backend.Author{AvatarURL: picture()} }, 40)
	if !round {
		pic = core.View{Class: "bg-surface-container-highest", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 8, Overflow: core.Hidden, FlexShrink: core.NoShrink},
			Children: []core.Node{a.pic(cx, picture, core.Cover, "", fillAbs)}}
	}
	body := tap(name, open, core.Style{Direction: core.Row, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Height: core.Pt(72), Gap: 16, AlignItems: core.AlignCenter}, "",
		pic,
		column(fill.Merge(core.Style{Gap: 2}), "",
			row(core.Style{Gap: 6, AlignItems: core.AlignCenter}, "",
				core.Text{ContentFunc: title, MaxLines: 1, Class: "text-on-surface",
					Style: textStyle(textBody, 400).Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})},
				core.Show{When: func() bool { return kind() != "" }, Then: func(*core.Scope) core.Node {
					return pill(kind, "bg-surface-container-high text-on-surface-variant")
				}}),
			core.Show{When: func() bool { return subtitle() != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: subtitle, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}
			}}))
	return row(core.Style{Padding: core.Edges{Left: 16, Right: 4}, Gap: 4, AlignItems: core.AlignCenter}, "bg-background", body, trailing)
}

func (a *App) openLocalFollow(f localFollow) {
	switch f.Kind {
	case followUser:
		a.openUser(backend.Author{ID: f.ID, Name: f.Title})
	case followProduct:
		a.openTarget(&backend.Target{ID: f.ID, Title: f.Title, Product: true})
	default:
		a.openTopic(f.ID)
	}
}

var localFollowTabs = [...]struct{ title, kind string }{
	{"全部", ""}, {"用户", followUser}, {"话题", followTopic}, {"数码", followProduct},
}

func (a *App) localFollowsPage(cx *core.Scope) core.Node {
	tabs := make([]pageTab, len(localFollowTabs))
	for i, tab := range localFollowTabs {
		tabs[i] = pageTab{Title: tab.title, Kind: tabLocal}
	}
	g := a.newTabGroup(cx, tabs, 0)
	g.pushed = true
	g.local = func(cx *core.Scope, i int) core.Node {
		return a.localFollowRows(cx, listSpec{pushed: true}, func() string { return localFollowTabs[i].kind })
	}
	return a.glassScreen(cx, titled("本地关注"), nil, func(cx *core.Scope) core.Node { return g.view(cx, nil) })
}

// localFollowsList is the home 关注 tab when follows are stored on the device.
func (a *App) localFollowsList(cx *core.Scope, spec listSpec) core.Node {
	shown := core.NewSignal(cx, 0)
	filters := make([]core.Node, len(localFollowTabs))
	for i, tab := range localFollowTabs {
		chip := compactChip(tab.title, func() bool { return shown.Get() == i }, func() { shown.Set(i) })
		chip.Role, chip.Checked = core.RoleRadio, chip.Selected
		filters[i] = chip
	}
	spec.header = row(core.Style{Padding: core.Edges{Top: 8, Right: 16, Bottom: 8, Left: 16}, Gap: 8}, "", filters...)
	return a.localFollowRows(cx, spec, func() string { return localFollowTabs[shown.Get()].kind })
}

func (a *App) localFollowRows(cx *core.Scope, spec listSpec, selectedKind func() string) core.Node {
	rows := func() []localFollow {
		kind, follows := selectedKind(), a.saves.follows.Get()
		if kind == "" {
			return follows
		}
		return slices.DeleteFunc(slices.Clone(follows), func(f localFollow) bool { return f.Kind != kind })
	}
	spec.empty, spec.emptyHint, spec.bottom = "暂无本地关注", "在用户主页、话题或数码页的菜单里加入本地关注", 24
	return localRows(cx, rows, localFollow.key, spec,
		func(cx *core.Scope, get func() localFollow) core.Node {
			return a.savedRow(cx, "打开", func() string { return get().LogoURL }, get().Kind == followUser,
				func() string { return get().Title }, func() string { return "" }, func() string { return get().kindLabel() },
				func() { a.openLocalFollow(get()) },
				textButton("取消关注", func() { a.setLocalFollow(get(), false) }))
		})
}

func (a *App) confirmDeleteFolder(cx *core.Scope, f localFolder, after func()) {
	cx.ShowAlert(core.AlertConfig{
		Title: "删除收藏夹「" + f.Name + "」？", Message: "其中的" + strconv.Itoa(len(f.Items)) + "条本地收藏会一并删除。", Cancelable: true,
		Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "删除", Role: core.AlertDestructive}},
	}, func(choice int) {
		if choice == 1 {
			a.deleteLocalFolder(f.ID)
			if after != nil {
				after()
			}
		}
	})
}

// localFolderURL names a local folder for the list rows that open it.
const localFolderURL = "local-folder:"

// localFoldersList lists the device's folders in the rows the account's
// collections have.
func (a *App) localFoldersList(cx *core.Scope, spec listSpec) core.Node {
	spec.empty, spec.emptyHint, spec.bottom = "暂无本地收藏夹", "收藏帖子时选择保存到本地，或点右上角新建。", 24
	return localRows(cx, func() []backend.PageEntry {
		folders := a.saves.folders.Get()
		rows := make([]backend.PageEntry, len(folders))
		for i, f := range folders {
			var logo string
			if len(f.Items) > 0 {
				logo = f.Items[0].AvatarURL
			}
			rows[i] = backend.PageEntry{Kind: backend.EntryCategory, ID: f.ID, Title: f.Name, LogoURL: logo,
				Subtitle: joinNonEmpty([]string{strconv.Itoa(len(f.Items)) + "个内容", f.Description}, "  "), URL: localFolderURL + f.ID}
		}
		return rows
	}, func(e backend.PageEntry) string { return e.ID }, spec, func(cx *core.Scope, get func() backend.PageEntry) core.Node {
		return a.entryRow(cx, get)
	})
}

func (a *App) localFolderPage(cx *core.Scope, id string) core.Node {
	folder := func() (localFolder, bool) {
		i := slices.IndexFunc(a.saves.folders.Get(), func(f localFolder) bool { return f.ID == id })
		if i < 0 {
			return localFolder{}, false
		}
		return a.saves.folders.Get()[i], true
	}
	title := func() string { f, _ := folder(); return f.Name }
	busy := core.NewSignal(cx, false)
	cleanup := func() {
		f, ok := folder()
		if !ok {
			return
		}
		a.confirmLocalFavoriteCleanup(cx, f, busy)
	}
	check := func() {
		f, ok := folder()
		if !ok {
			return
		}
		a.checkLocalFavorites(cx, f, busy)
	}
	menu := actionPopup(core.PlaceBottom, core.AlignEnd, "收藏夹操作", menuIcon(&symbols.More, "text-on-surface"),
		popupAction(&symbols.Article, "编辑", func() { a.push(routeCollectionEdit, "local:"+id) }),
		core.Dynamic(func(*core.Scope) core.Node {
			f, _ := folder()
			if len(f.Items) == 0 || busy.Get() {
				return nil
			}
			return popupAction(&symbols.Refresh, "检查失效内容", check)
		}),
		core.Dynamic(func(*core.Scope) core.Node {
			f, _ := folder()
			if busy.Get() || !slices.ContainsFunc(f.Items, func(it localFavorite) bool { return it.Unavailable }) {
				return nil
			}
			return popupAction(&symbols.DoneAll, "清除失效内容", cleanup)
		}),
		popupAction(&symbols.Delete, "删除收藏夹", func() {
			if f, ok := folder(); ok {
				a.confirmDeleteFolder(cx, f, a.nav.popCurrent())
			}
		}))
	header := core.Dynamic(func(cx *core.Scope) core.Node {
		f, _ := folder()
		var description core.Node
		if f.Description != "" {
			description = label(f.Description, textBody, 400, "text-on-surface")
		}
		return column(core.Style{Padding: core.All(16), Gap: 12}, "bg-surface-container-low",
			label("本地  "+strconv.Itoa(len(f.Items))+"个内容", textSecondary, 400, "text-on-surface-variant"),
			core.Show{When: busy.Get, Then: func(*core.Scope) core.Node {
				return label("正在检查失效内容…", textSecondary, 400, "text-on-surface-variant")
			}},
			description)
	})
	list := func(cx *core.Scope) core.Node {
		return localRows(cx, func() []localFavorite { f, _ := folder(); return f.Items }, func(f localFavorite) string { return f.FeedID },
			listSpec{pushed: true, empty: "收藏夹是空的", bottom: 24, header: header},
			func(cx *core.Scope, get func() localFavorite) core.Node {
				post := func() string {
					it := get()
					kind := it.PostType
					if kind == "" {
						kind = "动态"
					}
					return displayName(it.Author) + "的" + kind
				}
				return a.savedRow(cx, "打开帖子", func() string { return get().AvatarURL }, true,
					post, func() string { return get().Excerpt }, func() string {
						if get().Unavailable {
							return "已删除或不存在"
						}
						return ""
					},
					func() { a.push(routeFeed, get().FeedID) },
					actionPopup(core.PlaceBottom, core.AlignEnd, "收藏操作", menuIcon(&symbols.More, "text-on-surface-variant"),
						popupAction(&symbols.Delete, "移出收藏夹", func() { a.removeFavorite(id, get().FeedID) })))
			})
	}
	return a.glassScreen(cx, title, menu, list)
}

// postActions are the card's and the post menu's own: saving the post to a
// folder and blocking what it is filed under or its author.
func (a *App) postActions(get func() backend.Feed, favorite func()) []core.Node {
	return []core.Node{
		popupAction(&symbols.BookmarkOutline, "收藏", favorite),
		// A Dynamic, not a Show: iOS's system menu collects its items from
		// popup items, groups and dynamics only.
		core.Dynamic(func(*core.Scope) core.Node {
			if !a.canBlock() {
				return core.Group{}
			}
			return popupAction(&symbols.Block, "屏蔽", func() { a.openBlockSheet(postBlockOffer(get())) })
		}),
	}
}

// feedCardMenu is the menu at the top right of a post's card.
func (a *App) feedCardMenu(get func() backend.Feed) core.Node {
	face := core.View{
		Style: core.Style{Width: core.Pt(32), Height: core.Pt(32), CornerRadius: 16, Margin: core.Edges{Right: -6},
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden},
		Children: []core.Node{icon(&symbols.More, 20, "text-on-surface-variant")},
	}
	return core.Show{When: func() bool { return get().ID != "" }, Then: func(*core.Scope) core.Node {
		return actionPopup(core.PlaceBottom, core.AlignEnd, "更多操作", menuTrigger{face: face}, a.postActions(get, func() { a.openFavorite(get(), nil) })...)
	}}
}
