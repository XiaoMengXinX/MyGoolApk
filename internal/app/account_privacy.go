package app

import (
	"context"
	"maps"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeAccountPrivacy = "account-privacy"

type privacyOption struct{ value, label string }

func (a *App) accountPrivacyPage(cx *core.Scope) core.Node {
	settings := core.NewSignalFunc[backend.AccountPrivacy](cx, nil, nil)
	ready, saving := core.NewSignal(cx, false), core.NewSignal(cx, false)
	loadError := core.NewSignal(cx, "")
	uid := a.account.uid.GetUntracked()
	closed := false
	cx.Cleanup(func() { closed = true })
	active := func() bool { return !closed && a.account.uid.GetUntracked() == uid }
	load := func() {
		loadError.Set("")
		background(a, a.backend.AccountPrivacy, func(result backend.AccountPrivacy, err error) {
			if !active() {
				return
			}
			if err != nil {
				diaglog.Warnf("account privacy: load failed: %v", err)
				loadError.Set(err.Error())
				return
			}
			settings.Set(result)
			ready.Set(true)
		})
	}
	load()
	set := func(key backend.PrivacySetting, value string) {
		if !active() || saving.GetUntracked() || value == settings.GetUntracked()[key] {
			return
		}
		saving.Set(true)
		backgroundErr(a, func(ctx context.Context) error { return a.backend.SetAccountPrivacy(ctx, key, value) }, func(err error) {
			if !active() {
				return
			}
			saving.Set(false)
			if err != nil {
				diaglog.Warnf("account privacy: update %s failed: %v", key, err)
				a.notice("隐私设置保存失败：" + err.Error())
				return
			}
			next := maps.Clone(settings.GetUntracked())
			next[key] = value
			settings.Set(next)
			diaglog.Infof("account privacy: updated %s", key)
		})
	}
	enabled := func() bool { return !saving.Get() }
	scopeRow := func(key backend.PrivacySetting, title string, options ...privacyOption) core.Node {
		current := settings.Get()[key]
		if current == "" {
			return core.Group{}
		}
		summary := "请选择"
		actions := make([]core.AlertAction, len(options)+1)
		actions[0] = core.AlertAction{Label: "取消", Role: core.AlertCancel}
		for i, option := range options {
			if current == option.value {
				summary = option.label
			}
			actions[i+1] = core.AlertAction{Label: option.label}
		}
		return tap(title, func() {
			if saving.GetUntracked() {
				return
			}
			cx.ShowAlert(core.AlertConfig{Title: title, Actions: actions, Cancelable: true}, func(choice int) {
				if choice > 0 && choice <= len(options) {
					set(key, options[choice-1].value)
				}
			})
		}, core.Style{MinHeight: core.Pt(64), Padding: core.Symmetric(10, 16), Gap: 2, JustifyContent: core.JustifyCenter}, "",
			label(title, textBody, 400, "text-on-surface"),
			label(summary, textSecondary, 400, "text-on-surface-variant"))
	}
	toggle := func(key backend.PrivacySetting, title, subtitle string, confirm bool) core.Node {
		if settings.Get()[key] == "" {
			return core.Group{}
		}
		return toggleOptionRow(title, subtitle, func() bool { return settings.Get()[key] == "1" }, enabled, func(on bool) {
			if on && confirm {
				cx.ShowAlert(core.AlertConfig{Title: "开启一键防护？", Cancelable: true,
					Message: "开启后7天内将限制陌生人互动、禁止被关注，并暂停你的发布功能。",
					Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "开启"}}}, func(choice int) {
					if choice == 1 {
						set(key, "1")
					}
				})
				return
			}
			if on {
				set(key, "1")
			} else {
				set(key, "0")
			}
		})
	}
	body := core.Dynamic(func(*core.Scope) core.Node {
		if err := loadError.Get(); err != "" {
			return errorBanner(err, load, nil)
		}
		if !ready.Get() {
			return topLoading()
		}
		return column(core.Style{Gap: 8}, "",
			listGroup(
				toggle(backend.PrivacyGuard, "一键防护", "开启后7天内限制陌生人互动、禁止被关注，并暂停发布功能", true),
				scopeRow(backend.PrivacyReplies, "动态回复控制", privacyOption{"0", "所有人可回复"},
					privacyOption{"2", "仅我关注的人"}, privacyOption{"3", "仅关注我的人"}, privacyOption{"1", "关闭回复"}),
				scopeRow(backend.PrivacyMentions, "接收@消息", privacyOption{"0", "接受所有人@"},
					privacyOption{"1", "仅接收我关注的人"}, privacyOption{"-1", "不接收任何人@"}),
				scopeRow(backend.PrivacyMessages, "接受私信的范围", privacyOption{"0", "接收所有人私信"},
					privacyOption{"1", "仅接受我关注的人私信"}, privacyOption{"-1", "不接收任何人私信"}),
			),
			listGroup(
				toggle(backend.PrivacyLikes, "在个人主页显示我点赞过的内容", "", false),
				toggle(backend.PrivacyEquipment, "个人主页中我的装备对他人可见", "", false),
			))
	})
	return a.screen(titled("账号隐私"), nil, core.Scroll{Style: fill, Children: []core.Node{
		column(core.Style{Padding: core.All(16)}, "", body),
	}})
}
