package app

import (
	"context"
	"errors"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeAccounts = "accounts"

func (a *App) accountsPage(cx *core.Scope) core.Node {
	accounts := core.NewSignalFunc(cx, []backend.Author(nil), nil)
	loaded := core.NewSignal(cx, false)
	reload := func() {
		background(a, func(context.Context) ([]backend.Author, error) {
			return a.backend.SavedAccounts(), nil
		}, func(rows []backend.Author, _ error) {
			cx.Post(func() {
				accounts.Set(rows)
				loaded.Set(true)
			})
		})
	}
	reload()
	activeUID := a.account.uid.GetUntracked()
	remove := func(account backend.Author) {
		active := account.ID == activeUID
		title, message, action := "移除账号？", "再次使用此账号时需要重新登录。", "移除"
		if active {
			title, action = "退出登录？", "退出登录"
		}
		diaglog.Infof("account: opened removal confirmation active=%t", active)
		cx.ShowAlert(core.AlertConfig{
			Title: title, Message: message, Cancelable: true,
			Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: action, Role: core.AlertDestructive}},
		}, func(choice int) {
			if choice != 1 {
				return
			}
			a.changeAccount("remove", func() (backend.Backend, error) {
				return a.backend.RemoveAccount(account.ID)
			}, active, "", reload)
		})
	}
	return a.screen(titled("账号管理"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 12}, "",
			core.Dynamic(func(cx *core.Scope) core.Node {
				if !loaded.Get() {
					return row(core.Style{Height: core.Pt(64), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "", spinner())
				}
				rows := accounts.Get()
				items := make([]core.Node, 0, len(rows)+1)
				for _, account := range rows {
					active := account.ID == activeUID
					name := account.Name
					if name == "" {
						name = "UID " + account.ID
					}
					nameLines := []core.Node{
						core.Text{Content: name, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 500)},
					}
					if active {
						nameLines = append(nameLines, label("当前账号", textCaption, 400, "text-on-surface-variant"))
					}
					content := []core.Node{a.avatar(cx, func() backend.Author { return account }, 40), column(fill, "", nameLines...)}
					style := fill.Merge(core.Style{
						Direction: core.Row, MinHeight: core.Pt(64), Padding: core.Symmetric(8, 12), Gap: 12, AlignItems: core.AlignCenter,
					})
					var accountRow, action core.Node
					if active {
						accountRow = row(style, "", content...)
						action = row(core.Style{Width: core.Pt(48), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
							FlexShrink: core.NoShrink}, "", icon(&symbols.Check, 24, "text-primary"))
					} else {
						switchRow := tap("切换到"+name, func() {
							a.changeAccount("switch", func() (backend.Backend, error) {
								return a.backend.SwitchAccount(account.ID)
							}, true, "已切换账号", nil)
						}, style, "", content...)
						switchRow.Disabled = a.sessionBusy.Get
						removeButton := iconActionWithDisabled(&symbols.Close, "移除"+name, func() { remove(account) }, a.sessionBusy.Get)
						accountRow, action = switchRow, removeButton
					}
					items = append(items, row(core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Right: 4}}, "", accountRow, action))
				}
				return listGroup(append(items, a.guestAccountRow(activeUID == ""))...)
			}),
			core.Dynamic(func(*core.Scope) core.Node {
				if a.sessionBusy.Get() {
					return row(core.Style{Height: core.Pt(56), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "", spinner())
				}
				return listGroup(listItem(&symbols.Add, "添加账号", icon(&symbols.ChevronRight, 24, "text-on-surface-variant"), a.openLogin))
			}),
			core.Show{When: func() bool { return activeUID != "" && !a.sessionBusy.Get() }, Then: func(*core.Scope) core.Node {
				return listGroup(listItem(&symbols.Logout, "退出登录", nil, func() { remove(backend.Author{ID: activeUID}) }))
			}},
			bottomSpace(24, true),
		)}})
}

// guestAccountRow is the guest among the accounts: switching to it signs
// out and keeps every account saved, to switch back to.
func (a *App) guestAccountRow(active bool) core.Node {
	lines := []core.Node{core.Text{Content: "游客", MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 500)}}
	if active {
		lines = append(lines, label("当前身份", textCaption, 400, "text-on-surface-variant"))
	} else {
		lines = append(lines, label("不登录浏览，已保存的账号保留", textCaption, 400, "text-on-surface-variant"))
	}
	content := []core.Node{
		column(core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 20, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink},
			"bg-surface-container-highest", icon(&symbols.Person, 24, "text-on-surface-variant")),
		column(fill, "", lines...),
	}
	style := fill.Merge(core.Style{Direction: core.Row, MinHeight: core.Pt(64), Padding: core.Symmetric(8, 12), Gap: 12, AlignItems: core.AlignCenter})
	if active {
		return row(core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Right: 4}}, "", row(style, "", content...),
			row(core.Style{Width: core.Pt(48), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}, "",
				icon(&symbols.Check, 24, "text-primary")))
	}
	guest := tap("切换到游客", func() {
		a.changeAccount("guest", func() (backend.Backend, error) { return a.backend.SwitchAccount("") }, true, "已切换到游客", nil)
	}, style, "", content...)
	guest.Disabled = a.sessionBusy.Get
	return row(core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Right: 52}}, "", guest)
}

func (a *App) changeAccount(action string, work func() (backend.Backend, error), clearWebsite bool, notice string, unchanged func()) {
	if a.sessionBusy.GetUntracked() {
		return
	}
	a.sessionBusy.Set(true)
	finish := func(next backend.Backend, err error) {
		if err != nil {
			a.sessionBusy.Set(false)
			diaglog.Warnf("account: %s failed: %v", action, err)
			a.notice("账号操作失败，请重试")
			return
		}
		diaglog.Infof("account: %s completed", action)
		if next == a.backend {
			a.sessionBusy.Set(false)
			if unchanged != nil {
				unchanged()
			}
			return
		}
		a.activateAccount(next, next.SessionUID() != "", notice)
	}
	run := func() {
		background(a, func(context.Context) (backend.Backend, error) { return work() }, finish)
	}
	if clearWebsite && a.cx.Env().HasWebView() {
		clearAccountWebData(a.cx, func(err error) {
			if err != nil {
				finish(nil, err)
				return
			}
			run()
		})
		return
	}
	run()
}

func (a *App) activateAccount(next backend.Backend, checkSession bool, notice string) {
	a.setSession(appSession{
		backend: next, tab: a.tab.GetUntracked(), notice: notice, checkSession: checkSession,
		// The settings file can still say yes if saving an opt-out failed.
		keepCrashUploadsOff: !a.local.AutoCrashReports,
	})
}

func (a *App) refreshSession(coldBoot bool) {
	uid := a.backend.SessionUID()
	if uid == "" {
		return
	}
	backgroundErr(a, func(ctx context.Context) error {
		return a.backend.RefreshSession(ctx, coldBoot)
	}, func(err error) {
		if errors.Is(err, backend.ErrSignedOut) {
			a.changeAccount("expire", func() (backend.Backend, error) {
				return a.backend.RemoveAccount(uid)
			}, true, "登录已失效，请重新登录", nil)
		}
	})
}
