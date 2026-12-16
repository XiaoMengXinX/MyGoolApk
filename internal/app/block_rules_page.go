package app

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

func (a *App) openBlockRules() { a.push(routeBlockRules, "") }

// blockRulesPage lists the device's and the account's rules, one store at a
// time, by kind. A rule can change its scope, move to the other store, or be
// lifted.
func (a *App) blockRulesPage(cx *core.Scope, preferLocal bool) core.Node {
	b := &a.blocks
	signedIn := func() bool { return a.account.uid.Get() != "" }
	if signedIn() {
		a.loadCloudBlocks()
	}
	initial := a.defaultStore(localBlocks)
	if preferLocal && a.localOn(localBlocks) {
		initial = blockLocal
	}
	store := core.NewSignal(cx, initial)
	ruleRow := func(r backend.BlockRule, s blockStore) core.Node {
		edit := func() { a.openRuleEditor(&r, placeOf(s, r.Global), false) }
		var picture core.Node
		switch {
		case r.LogoURL != "" && r.Kind == backend.RuleUser:
			picture = a.avatar(cx, func() backend.Author { return backend.Author{AvatarURL: r.LogoURL} }, 40)
		case r.LogoURL != "":
			picture = core.View{Class: "bg-surface-container-highest", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 8, Overflow: core.Hidden, FlexShrink: core.NoShrink},
				Children: []core.Node{a.pic(cx, func() string { return r.LogoURL }, core.Cover, "", fillAbs)}}
		default:
			glyph := &symbols.Tag
			switch r.Kind {
			case backend.RuleKeyword:
				glyph = &symbols.Article
			case backend.RuleUser:
				glyph = &symbols.Person
			}
			picture = column(core.Style{Width: core.Pt(40), Height: core.Pt(40), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}, "",
				icon(glyph, 24, "text-on-surface-variant"))
		}
		scope := scopeLabel(r.Global)
		return tap("编辑规则 "+r.Name(), edit, core.Style{Direction: core.Row, Height: core.Pt(64), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "",
			picture,
			row(fill.Merge(core.Style{Gap: 8, AlignItems: core.AlignCenter}), "",
				core.Text{Content: r.Name(), MaxLines: 1, Class: "text-on-surface",
					Style: textStyle(textBody, 400).Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})},
				pill(func() string { return scope }, "bg-surface-container-high text-on-surface-variant")),
			icon(&symbols.ChevronRight, 24, "text-on-surface-variant"))
	}
	// groups lists a store's rules by kind, keywords first as the official
	// page has them.
	groups := func(rules []backend.BlockRule, s blockStore) core.Node {
		var nodes []core.Node
		for _, kind := range []struct {
			kind  backend.RuleKind
			title string
		}{{backend.RuleKeyword, "关键词"}, {backend.RuleUser, "用户"}, {backend.RuleNode, "话题与数码"}, {backend.RuleTopicContains, "话题名包含"}, {backend.RuleNodeType, "节点类别"}} {
			var rows []core.Node
			for _, r := range rules {
				if r.Kind == kind.kind {
					rows = append(rows, ruleRow(r, s))
				}
			}
			if len(rows) > 0 {
				nodes = append(nodes, settingsLabel(kind.title), listGroup(rows...))
			}
		}
		if len(nodes) == 0 {
			return listGroup(row(core.Style{Height: core.Pt(56), Padding: core.Symmetric(0, 16), AlignItems: core.AlignCenter}, "",
				label("暂无屏蔽规则", textSecondary, 400, "text-on-surface-variant")))
		}
		return column(core.Style{Gap: 8}, "", nodes...)
	}
	local := func(cx *core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			if !a.localOn(localBlocks) {
				return settingsNote("本地屏蔽已关闭，规则保留但不生效。可以在「设置 → 本地数据」中开启。")
			}
			return groups(b.local.Get(), blockLocal)
		})
	}
	cloud := func(cx *core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			state := b.cloud.Get()
			switch {
			case state.err != "" && !state.loaded:
				return errorBanner(state.err, a.loadCloudBlocks, nil)
			case !state.loaded:
				return column(core.Style{Height: core.Pt(96), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "", spinner())
			}
			quota := fmt.Sprintf("首页屏蔽规则与官方客户端共用，已用 %d/%d，全局屏蔽的用户即账号黑名单。", state.homeRules(), state.config.Max)
			return column(core.Style{Gap: 8}, "", settingsNote(quota), groups(state.config.Rules, blockCloud))
		})
	}
	storeSetting := core.Show{When: func() bool { return signedIn() && a.localOn(localBlocks) }, Then: func(cx *core.Scope) core.Node {
		setting := segmentedSetting(cx, "规则来源", []string{blockLocal.label(), blockCloud.label()},
			func() int { return int(store.Get()) }, func(i int) {
				next := blockStore(i)
				if next != store.GetUntracked() {
					store.Set(next)
					diaglog.Infof("blocks: viewing %s rules", next.label())
				}
			})
		return column(core.Style{Gap: 8}, "", setting,
			settingsNote("本地和酷安账号的规则会同时生效，可在此切换查看。"))
	}}
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if store.Get() == blockCloud && signedIn() {
			return cloud(cx)
		}
		return local(cx)
	})
	add := iconAction(&symbols.Add, "添加屏蔽规则", func() {
		a.openRuleEditor(nil, 0, false)
	})
	return a.glassScreen(cx, titled("屏蔽规则"), add, func(cx *core.Scope) core.Node {
		return core.Scroll{Style: fill, Children: []core.Node{glassTopSpacer(cx), column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			settingsNote("「仅首页」在首页的头条和热榜中隐藏匹配的帖子，「全局」作用于所有帖子列表和评论，全局用户规则还会隐藏对方的通知与私信。"),
			storeSetting,
			body,
			bottomSpace(24, true),
		)}}
	})
}
