package app

import (
	"context"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

type recordMenu struct {
	items *core.Signal[[]popupItem]
}

func newRecordMenu(cx *core.Scope) recordMenu {
	if cx.Env().Desktop() {
		return recordMenu{}
	}
	return recordMenu{items: core.NewSignalFunc(cx, []popupItem(nil), nil)}
}

func (m recordMenu) row(cx *core.Scope, row core.View, actions func() []popupItem) core.Node {
	if m.items == nil {
		class, style := desktopMenuPanel(cx)
		return base.ContextMenu{
			Trigger: row, Offset: 4, Margin: 8, PopupClass: class, PopupStyle: style,
			OnOpenChange: focusPopupOnOpen(cx),
			Children: []core.Node{core.Dynamic(func(*core.Scope) core.Node {
				var items core.Group
				for _, action := range actions() {
					items = append(items, action)
				}
				return items
			})},
		}
	}
	show := func() {
		if items := actions(); len(items) > 0 {
			diaglog.Infof("records: opened context menu")
			m.items.Set(items)
		}
	}
	row.OnLongPress = func(core.PressEvent) { show() }
	row.OnContextMenu = func(core.ContextMenuEvent) { show() }
	return row
}

func (m recordMenu) sheet(a *App) core.Node {
	if m.items == nil {
		return nil
	}
	close := func() {
		m.items.Set(nil)
		diaglog.Infof("records: closed context menu")
	}
	return sheetFor(func() bool { return len(m.items.Get()) > 0 }, false, func(cx *core.Scope, _ bool, open func() bool) core.Node {
		var items core.Group
		for _, action := range m.items.GetUntracked() {
			items = append(items, tap(action.Label, func() {
				close()
				action.OnSelect()
			}, action.Style, "", action.Children...))
		}
		return a.sheet(open, close, "bg-surface-container-low", sheetSidePadding, sheetDragSurface, nil, items)
	})
}

func (a *App) recentVisitsPage(cx *core.Scope, title string) core.Node {
	list := a.newPageList(cx, backend.MyRecentVisitsURL, title, nil, 0, "")
	p := list.p
	busy := false
	write := func(action string, request func(context.Context) error) {
		if busy {
			return
		}
		busy = true
		a.cx.Run(func() {
			backgroundErr(a, request, func(err error) {
				busy = false
				if err != nil {
					diaglog.Warnf("recent visits: %s failed: %v", action, err)
					a.notice(action + "失败")
					return
				}
				diaglog.Infof("recent visits: %s succeeded", action)
				if !cx.Disposed() {
					p.restart()
				}
				a.loadAccountCards()
			})
		})
	}
	return a.glassScreen(cx, titled(title), nil, func(cx *core.Scope) core.Node {
		menu := newRecordMenu(cx)
		rows := pagerRows(cx, p, func(rows []backend.PageEntry) []backend.PageEntry { return rows }, entryKey,
			listSpec{pushed: true, empty: "暂无常去记录"},
			func(cx *core.Scope, get func() backend.PageEntry, _ core.ListRow) core.Node {
				return menu.row(cx, a.recentVisitRow(cx, get), func() []popupItem {
					visit := get().RecentVisit
					if visit == nil || visit.ID == "" {
						return nil
					}
					action := "置顶"
					if visit.Pinned {
						action = "取消置顶"
					}
					return []popupItem{
						popupAction(&symbols.Star, action, func() {
							write(action, func(ctx context.Context) error { return a.backend.SetRecentVisitPinned(ctx, *visit, !visit.Pinned) })
						}),
						popupAction(&symbols.Delete, "删除", func() {
							write("删除", func(ctx context.Context) error { return a.backend.DeleteRecentVisit(ctx, visit.ID) })
						}),
						popupAction(&symbols.Delete, "清空全部", func() {
							diaglog.Infof("recent visits: opened clear confirmation")
							cx.ShowAlert(core.AlertConfig{
								Title: "清空我的常去？", Message: "将删除酷安账号的全部常去记录。", Cancelable: true,
								Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "确定清空", Role: core.AlertDestructive}},
							}, func(choice int) {
								if choice == 1 {
									write("清空", a.backend.ClearRecentVisits)
								}
							})
						}),
					}
				})
			})
		return core.Group{rows, menu.sheet(a)}
	})
}

func (a *App) recentVisitRow(cx *core.Scope, get func() backend.PageEntry) core.View {
	kind := func() string {
		if visit := get().RecentVisit; visit != nil {
			return visit.KindLabel
		}
		return ""
	}
	item := tap("", func() {
		e := get()
		a.openCardItem(backend.CardItem{Title: e.Title, URL: e.URL})
	}, core.Style{Direction: core.Row, Padding: core.Symmetric(10, 16), Gap: 12, AlignItems: core.AlignCenter}, "",
		a.clippedPicFrom(cx, func() string { return get().LogoURL }, 48, 48, 8),
		column(fill.Merge(core.Style{Gap: 2, MinWidth: core.Pt(0)}), "",
			row(core.Style{Gap: 6, AlignItems: core.AlignCenter}, "",
				core.Show{When: func() bool { return kind() != "" }, Then: func(*core.Scope) core.Node {
					return pill(kind, "bg-primary-container text-on-primary-container")
				}},
				core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 1, Class: "text-on-surface",
					Style: textStyle(textBody, 500).Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})}),
			core.Show{When: func() bool { return get().Subtitle != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: func() string { return get().Subtitle }, MaxLines: 1,
					Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}
			}}),
		icon(&symbols.ChevronRight, 20, "text-on-surface-variant"))
	item.LabelFunc = func() string { return get().Title }
	item.ClassFunc = func() string {
		if visit := get().RecentVisit; visit != nil && visit.Pinned {
			return "bg-primary/12"
		}
		return "bg-background"
	}
	return item
}
