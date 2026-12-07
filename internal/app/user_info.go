package app

import (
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
				if !a.localOn(localFollows) {
					return core.Group{}
				}
				glyph, title, follow := u.localFollowAction()
				return popupAction(glyph, title, follow)
			}),
			core.Dynamic(func(*core.Scope) core.Node {
				if u.uid == a.account.uid.Get() {
					return core.Group{}
				}
				title, block := u.blockAction()
				var blockItem core.Node = core.Group{}
				if block != nil {
					blockItem = popupAction(&symbols.Block, title, block)
				}
				return core.Group{
					blockItem,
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
			core.Dynamic(func(*core.Scope) core.Node {
				if !a.localOn(localFollows) {
					return core.Group{}
				}
				glyph, title, follow := u.localFollowAction()
				return item(title, glyph, follow)
			}),
			core.Show{When: func() bool { return u.uid != a.account.uid.Get() }, Then: func(cx *core.Scope) core.Node {
				return core.Group{
					core.Dynamic(func(*core.Scope) core.Node {
						title, block := u.blockAction()
						if block == nil {
							return core.Group{}
						}
						return item(title, &symbols.Block, block)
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

// localFollowAction names and runs the device's follow of the user, which
// is apart from the account's.
func (u *userPageState) localFollowAction() (*symbol, string, func()) {
	a := u.a
	if a.localFollowed(followUser, u.uid) {
		return &symbols.PersonRemove, "取消本地关注", func() { a.setLocalFollow(localFollow{Kind: followUser, ID: u.uid}, false) }
	}
	return &symbols.PersonAdd, "加入本地关注", func() {
		p := u.profile.GetUntracked().Author
		a.setLocalFollow(localFollow{Kind: followUser, ID: u.uid, Title: p.Name, LogoURL: p.AvatarURL}, true)
	}
}

// blockAction names and runs the menu's block: the block sheet, or, when a
// rule of the device or the account blocks the user, lifting every one. It
// runs nothing when there is nowhere to keep a rule.
func (u *userPageState) blockAction() (string, func()) {
	a := u.a
	a.blocks.local.Get()
	cloud := a.blocks.cloud.Get()
	p := u.profile.Get()
	rule := backend.BlockRule{Kind: backend.RuleUser, ID: u.uid, Title: p.Author.Name, LogoURL: p.Author.AvatarURL}
	profileBlocked := p.IsBlocked && !cloud.loaded && a.account.uid.Get() != ""
	if a.blockedAnywhere(rule) || profileBlocked {
		return "解除屏蔽", func() {
			a.unblockEverywhere(rule, profileBlocked, func(err error) {
				if err != nil {
					a.notice("解除屏蔽失败：" + err.Error())
					return
				}
				profile := u.profile.GetUntracked()
				profile.IsBlocked = false
				u.profile.Set(profile)
				a.notice("已解除屏蔽")
			})
		}
	}
	if !a.canBlock() {
		return "", nil
	}
	return "屏蔽", func() { a.openBlockSheet(blockOffer{choices: []backend.BlockRule{rule}}) }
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
