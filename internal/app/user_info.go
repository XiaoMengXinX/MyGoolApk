package app

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (u *userPageState) menu(cx *core.Scope, share func()) core.Node {
	a := u.a
	infoLabel := "查看他的资料"
	if u.uid == a.account.uid.GetUntracked() {
		infoLabel = "查看资料"
	}
	if isGlassUI(cx) {
		return actionPopup(core.PlaceBottom, core.AlignEnd, "更多", menuIcon(&symbols.More, "text-on-surface"),
			popupAction(&symbols.Share, "分享", share),
			popupAction(&symbols.Person, infoLabel, func() {
				profile := u.profile.GetUntracked()
				a.nav.Push(route{kind: routeUserInfo, profile: &profile})
			}),
			core.Dynamic(func(*core.Scope) core.Node {
				if u.uid == a.account.uid.Get() {
					return core.Group{}
				}
				title := "加入黑名单"
				if u.profile.Get().IsBlocked {
					title = "移出黑名单"
				}
				return core.Group{
					popupAction(&symbols.Block, title, func() { u.confirmBlock(title) }),
					popupAction(&symbols.Flag, "举报", func() {
						if a.requireLogin() {
							a.openWebPage("举报用户", "https://m.coolapk.com/mp/do?c=user&m=report&id="+url.QueryEscape(u.uid))
						}
					}),
				}
			}),
		)
	}
	open := core.NewSignal(cx, false)
	center := core.Style{Width: core.Pt(48), Height: core.Pt(48), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
	hidden := core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.9}}
	item := func(name string, glyph *symbol, run func()) core.Node {
		return tap(name, func() {
			open.Set(false)
			run()
		}, core.Style{Direction: core.Row, MinHeight: core.Pt(48), Padding: core.Symmetric(0, 16), Gap: 12, AlignItems: core.AlignCenter}, "",
			icon(glyph, 20, "text-on-surface-variant"), label(name, textBody, 400, "text-on-surface"))
	}
	return base.Popover{
		Open: open.Get, OnOpenChange: func(value bool, _ base.Reason) { open.Set(value) },
		Label: "更多", Trigger: column(center, "", icon(&symbols.More, 24, "text-on-surface-variant")),
		Style: center, Placement: core.PlaceBottom, Align: core.AlignEnd, Offset: 4, Margin: 8,
		PopupClass: "bg-surface-container", PopupStyle: core.Style{
			Width: core.Pt(208), Padding: core.Symmetric(4, 0), CornerRadius: 8, Overflow: core.Hidden,
			TransformOrigin: core.ObjectPosition{X: core.PositionEnd, Y: core.PositionStart},
			Transition:      core.Transition{Duration: 180 * time.Millisecond, Easing: emphasized, Properties: core.TransitionOpacity | core.TransitionTransform},
		},
		StartingStyle: hidden, EndingStyle: hidden,
		Children: []core.Node{
			item("分享", &symbols.Share, share),
			item(infoLabel, &symbols.Person, func() {
				profile := u.profile.GetUntracked()
				a.nav.Push(route{kind: routeUserInfo, profile: &profile})
			}),
			core.Show{When: func() bool { return u.uid != a.account.uid.Get() }, Then: func(cx *core.Scope) core.Node {
				return core.Group{
					core.Dynamic(func(*core.Scope) core.Node {
						title := "加入黑名单"
						if u.profile.Get().IsBlocked {
							title = "移出黑名单"
						}
						return item(title, &symbols.Block, func() { u.confirmBlock(title) })
					}),
					item("举报", &symbols.Flag, func() {
						if a.requireLogin() {
							a.openWebPage("举报用户", "https://m.coolapk.com/mp/do?c=user&m=report&id="+url.QueryEscape(u.uid))
						}
					}),
				}
			}},
		},
	}
}

func (u *userPageState) confirmBlock(title string) {
	a := u.a
	if u.blockBusy || !a.requireLogin() {
		return
	}
	profile := u.profile.GetUntracked()
	blocked := !profile.IsBlocked
	gen := a.account.gen
	// The menu closes before the alert, so use the app's scope for its result.
	a.cx.ShowAlert(core.AlertConfig{Title: title + "？", Message: profile.Author.Name, Cancelable: true,
		Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: title}}}, func(choice int) {
		if choice != 1 || a.account.gen != gen || u.blockBusy {
			return
		}
		u.blockBusy = true
		backgroundErr(a, func(ctx context.Context) error { return a.backend.SetUserBlocked(ctx, u.uid, blocked) }, func(err error) {
			u.blockBusy = false
			if a.account.gen != gen {
				return
			}
			if err != nil {
				a.notice(title + "失败：" + err.Error())
				return
			}
			profile := u.profile.GetUntracked()
			profile.IsBlocked = blocked
			u.profile.Set(profile)
			a.notice("已" + title)
		})
	})
}

func (a *App) userInfoPage(cx *core.Scope, p backend.UserProfile) core.Node {
	section := func(title string, lines ...string) core.Node {
		children := []core.Node{label(title, textBody, 600, "text-on-surface")}
		for _, line := range lines {
			children = append(children, label(line, textBody, 400, "text-on-surface-variant"))
		}
		return column(core.Style{Gap: 8}, "", children...)
	}
	info := []string{fmt.Sprintf("等级：LV %d", p.Level)}
	switch p.Gender {
	case 1:
		info = append(info, "性别：男")
	case 0:
		info = append(info, "性别：女")
	}
	bio := p.Bio
	if bio == "" {
		bio = "暂无签名"
	}
	sections := []core.Node{section("信息资料", info...), section("个人签名", bio)}
	if !p.RegisteredAt.IsZero() {
		days := max(0, int(time.Since(p.RegisteredAt)/(24*time.Hour)))
		sections = append(sections, section("注册时长", fmt.Sprintf("他来到酷安已经%d天了", days)))
	}
	sections = append(sections, tap("复制用户UID", func() {
		cx.SetClipboard(p.Author.ID)
		a.notice("已复制UID")
	}, core.Style{}, "", section("用户UID", p.Author.ID)))
	return a.screen(titled("他的个人资料"), nil,
		core.Scroll{Style: fill, OnScroll: scrollReport(cx, listSpec{}), Children: []core.Node{
			column(core.Style{Padding: core.Symmetric(24, 16), Gap: 28}, "", sections...), bottomSpace(16, true),
		}})
}
