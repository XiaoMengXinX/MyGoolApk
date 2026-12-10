package app

import (
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

// localFeature is a feature the device keeps on its own, apart from any
// account, which the 本地数据 settings switch off and on.
type localFeature string

const (
	localFollows   localFeature = "follows"
	localFavorites localFeature = "favorites"
	localBlocks    localFeature = "blocks"
)

func (a *App) newLocalFeatures(cx *core.Scope) {
	a.localOff = core.NewSignalFunc(cx, a.local.LocalOff, nil)
	a.followOnDevice = core.NewSignal(cx, a.local.FollowOnDevice)
}

// localOn reports whether a device feature is on. Off, its entries and
// choices are gone and its rules do not apply; its data stays.
func (a *App) localOn(f localFeature) bool {
	return !slices.Contains(a.localOff.Get(), f)
}

func (a *App) setLocalOn(f localFeature, on bool) {
	off := slices.DeleteFunc(slices.Clone(a.localOff.GetUntracked()), func(x localFeature) bool { return x == f })
	if !on {
		off = append(off, f)
	}
	diaglog.Infof("local data: %s on=%t", f, on)
	a.local.LocalOff = off
	a.saveLocalState()
	a.localOff.Set(off)
}

const routeLocalData = "local-data"

// localDataPage switches the device's own features on and off and leads to
// each. Off, a feature keeps its data.
func (a *App) localDataPage(cx *core.Scope) core.Node {
	feature := func(glyph *symbol, title string, f localFeature, count func() int, open func()) core.Node {
		return column(core.Style{}, "",
			toggleOptionRow(title, "", func() bool { return a.localOn(f) }, nil, func(on bool) { a.setLocalOn(f, on) }),
			core.Show{When: func() bool { return a.localOn(f) }, Then: func(*core.Scope) core.Node {
				return listItem(glyph, "查看"+title, row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "",
					core.Text{ContentFunc: func() string { return strconv.Itoa(count()) }, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)},
					icon(&symbols.ChevronRight, 24, "text-on-surface-variant")), open)
			}})
	}
	history := core.NewSignal(cx, a.local.HistoryEnabled)
	return a.screen(titled("本地数据"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			settingsNote("这些数据只保存在本地，登录、退出或切换账号后都会保留。关闭功能后入口和规则停用，已有数据不会删除。"),
			listGroup(feature(&symbols.Person, "本地关注", localFollows, func() int { return len(a.saves.follows.Get()) },
				func() { a.push(routeLocalFollows, "") }),
				core.Show{When: func() bool { return a.localOn(localFollows) }, Then: func(*core.Scope) core.Node {
					return toggleOptionRow("登录后也使用本地关注", "关注按钮和首页关注页使用本机数据", a.followOnDevice.Get, nil, func(on bool) {
						a.local.FollowOnDevice = on
						a.saveLocalState()
						a.followOnDevice.Set(on)
						diaglog.Infof("local follows: use while signed in=%t", on)
					})
				}}),
			listGroup(feature(&symbols.BookmarkOutline, "本地收藏", localFavorites, func() int {
				n := 0
				for _, f := range a.saves.folders.Get() {
					n += len(f.Items)
				}
				return n
			}, func() { a.push(routeLocalCollections, "") })),
			listGroup(feature(&symbols.Block, "本地屏蔽", localBlocks, func() int { return len(a.blocks.local.Get()) },
				func() { a.push(routeBlockRules, "local") })),
			listGroup(
				toggleOptionRow("浏览历史", "", history.Get, nil, func(on bool) {
					history.Set(on)
					a.local.HistoryEnabled = on
					a.saveLocalState()
				}),
				core.Show{When: history.Get, Then: func(*core.Scope) core.Node {
					return listItem(&symbols.History, "查看本地浏览历史", row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "",
						core.Text{ContentFunc: func() string { return strconv.Itoa(len(a.history.Get())) }, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)},
						icon(&symbols.ChevronRight, 24, "text-on-surface-variant")), func() { a.push(routeHistory, "local") })
				}}),
			settingsLabel("存储"),
			a.cacheSettings(cx),
			bottomSpace(24, true),
		)}})
}
