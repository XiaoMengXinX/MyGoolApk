package app

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
)

const routeCompose = "compose"
const routeDevice = "device"
const routeList = "list"
const routeAppearanceSettings = "appearance-settings"
const routeAISettings = "ai-settings"
const routePrivacySettings = "privacy-settings"

func settingsLabel(text string) core.Node {
	return core.Text{Content: text, Class: "text-primary", Style: func() core.Style {
		s := textStyle(textSecondary, 500)
		s.Padding = core.Edges{Top: 16, Right: 16, Bottom: 4, Left: 16}
		return s
	}()}
}

func listGroup(items ...core.Node) core.Node {
	return column(core.Style{CornerRadius: 28, Overflow: core.Hidden}, "bg-surface-container-low", items...)
}

func (a *App) settingsPage(cx *core.Scope) core.Node {
	entry := func(glyph *symbol, title, route string) core.Node {
		return listItem(glyph, title, icon(&symbols.ChevronRight, 24, "text-on-surface-variant"), func() {
			a.push(route, "")
		})
	}
	return a.screen(titled("设置"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(
				entry(&symbols.Settings, "外观", routeAppearanceSettings),
				entry(&symbols.Folder, "隐私与存储", routePrivacySettings),
				entry(&symbols.AutoAwesome, "AI 总结", routeAISettings),
				entry(&symbols.Devices, "设备信息", routeDevice),
				entry(&symbols.Tune, "高级", routeAdvancedSettings),
			),
			listGroup(entry(&symbols.Article, "关于", routeAbout)),
			core.Show{
				When: func() bool { return a.account.uid.Get() != "" },
				Then: func(cx *core.Scope) core.Node {
					return listGroup(listItem(&symbols.Logout, "退出登录", nil, func() {
						cx.ShowAlert(core.AlertConfig{
							Title: "退出登录？", Cancelable: true,
							Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "退出登录", Role: core.AlertDestructive}},
						}, func(choice int) {
							if choice == 1 {
								a.logout()
							}
						})
					}))
				},
			},
			bottomSpace(24, true),
		)}})
}

func radioSetting(title string, selected func() bool, selectItem func()) core.Node {
	item := tap(title, selectItem, core.Style{Direction: core.Row, Height: core.Pt(56), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "",
		core.Text{Content: title, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 400))},
		core.Show{When: selected, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 24, "text-primary") }})
	item.Role, item.Checked = core.RoleRadio, selected
	return item
}

func (a *App) appearanceSettingsPage(cx *core.Scope) core.Node {
	mode := core.NewSignal(cx, a.local.ThemeMode)
	choice := func(name string, i int) core.Node {
		chip := compactChip(name, func() bool { return mode.Get() == i }, func() {
			mode.Set(i)
			a.local.ThemeMode = i
			a.applyAppearance()
			a.saveLocalState()
		})
		chip.Role, chip.Checked = core.RoleRadio, chip.Selected
		chip.Style.Padding = core.Symmetric(0, 8)
		return chip
	}
	return a.screen(titled("外观"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(core.View{Role: core.RoleRadioGroup, Label: "深色模式",
				Style: core.Style{Direction: core.Row, MinHeight: core.Pt(56), Padding: core.Symmetric(0, 16), Gap: 4,
					AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
				Children: []core.Node{
					label("深色模式", textBody, 400, "text-on-surface"),
					row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "",
						choice("系统", 0), choice("浅色", 1), choice("深色", 2)),
				},
			}),
			a.monetSetting(),
			a.predictiveBackSetting(),
			bottomSpace(24, true),
		)}})
}

func (a *App) predictiveBackSetting() core.Node {
	env := a.cx.Env()
	return core.Show{When: func() bool {
		return env.OS() == core.OSAndroid && env.OSVersion().AtLeast(34, 0)
	}, Then: func(cx *core.Scope) core.Node {
		enabled := core.NewSignal(cx, a.local.PredictiveBack)
		return listGroup(toggleRow("预测式返回手势", enabled.Get, func(on bool) {
			enabled.Set(on)
			a.local.PredictiveBack = on
			a.saveLocalState()
		}))
	}}
}

func (a *App) privacySettingsPage(cx *core.Scope) core.Node {
	history := core.NewSignal(cx, a.local.HistoryEnabled)
	return a.screen(titled("隐私与存储"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(
				toggleRow("保存本机浏览历史", history.Get, func(on bool) {
					history.Set(on)
					a.local.HistoryEnabled = on
					if on {
						a.saveLocalState()
					} else {
						a.clearLocalHistory()
					}
				}),
			),
			a.cacheSettings(cx),
			a.telemetryOptions(cx),
			bottomSpace(24, true),
		)}})
}

func (a *App) aiSettingsPage(cx *core.Scope) core.Node {
	short := core.NewSignal(cx, a.local.OfficialAIShortPosts)
	confirm := core.NewSignal(cx, !a.local.OfficialAIShortAuto)
	officialEnabled := func() bool { return a.aiSummaryEnabled.Get() && a.officialAISummary.Get() }
	return a.screen(titled("AI 总结"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(toggleRow("启用 AI 总结", a.aiSummaryEnabled.Get, func(on bool) {
				a.aiSummaryEnabled.Set(on)
				a.local.AISummaryEnabled = on
				a.saveLocalState()
			})),
			settingsLabel("酷安 AI 助手"),
			listGroup(
				toggleOptionRow("优先使用酷安 AI", "登录后可用",
					a.officialAISummary.Get, a.aiSummaryEnabled.Get, func(on bool) {
						a.officialAISummary.Set(on)
						a.local.OfficialAISummary = on
						a.saveLocalState()
					}),
				toggleOptionRow("显示短文总结", "少于 800 字的帖子",
					short.Get, officialEnabled, func(on bool) {
						short.Set(on)
						a.local.OfficialAIShortPosts = on
						a.saveLocalState()
					}),
				toggleOptionRow("短文总结二次确认", "关闭后自动生成短文精简总结",
					confirm.Get, func() bool { return officialEnabled() && short.Get() && !a.officialAIRawMode.Get() }, func(on bool) {
						confirm.Set(on)
						a.local.OfficialAIShortAuto = !on
						a.saveLocalState()
					}),
				toggleOptionRow("弹窗显示完整总结", "点击查看酷安 AI 的原始回答",
					a.officialAIRawMode.Get, officialEnabled, func(on bool) {
						a.officialAIRawMode.Set(on)
						a.local.OfficialAIRawMode = on
						a.saveLocalState()
					}),
			),
			bottomSpace(24, true),
		)}})
}

func (a *App) cacheSettings(cx *core.Scope) core.Node {
	size := core.NewSignal(cx, "正在计算")
	limit := core.NewSignal(cx, a.local.ImageCacheLimitMB)
	chooser := core.NewSignal(cx, false)
	busy := true
	measure := func(change func() error, failure, success string) {
		busy = true
		go func() {
			var changeErr error
			if change != nil {
				changeErr = change()
			}
			bytes, err := a.images.cacheSize()
			cx.Post(func() {
				busy = false
				if err != nil {
					size.Set("读取失败")
				} else {
					size.Set(cacheSizeLabel(bytes))
				}
				if changeErr != nil {
					a.notice(failure)
				} else if success != "" {
					a.notice(success)
				}
			})
		}()
	}
	measure(nil, "", "")
	clear := listItem(&symbols.Delete, "清理图片缓存",
		labelFunc(size.Get, textSecondary, 400, "text-on-surface-variant"), func() {
			if !busy {
				size.Set("正在清理")
				measure(a.images.clearCache, "未能清理全部图片缓存", "图片缓存已清理")
			}
		})
	labelMB := func(mb int64) string { return fmt.Sprintf("%d MB", mb) }
	closeChooser := func() { chooser.Set(false) }
	choices := []core.Node{label("图片缓存上限", textTitle, 500, "text-on-surface")}
	for _, mb := range []int64{100, 250, defaultImageCacheLimitMB, maxImageCacheLimitMB} {
		choices = append(choices, radioSetting(labelMB(mb), func() bool { return limit.Get() == mb }, func() {
			closeChooser()
			if mb == limit.Get() {
				return
			}
			limit.Set(mb)
			a.local.ImageCacheLimitMB = mb
			a.saveLocalState()
			a.images.cacheLimitMB.Store(mb)
			measure(a.images.trimCache, "未能清理超出上限的图片缓存", "")
		}))
	}
	return core.Group{
		listGroup(listItem(&symbols.Folder, "图片缓存上限",
			labelFunc(func() string { return labelMB(limit.Get()) }, textSecondary, 400, "text-on-surface-variant"), func() {
				if !busy {
					chooser.Set(true)
				}
			}), clear),
		a.bottomSheet(chooser.Get, closeChooser, choices...),
	}
}

func cacheSizeLabel(bytes int64) string {
	value := float64(bytes)
	for _, unit := range []string{"B", "KB", "MB", "GB"} {
		if value < 1024 {
			if unit == "B" {
				return fmt.Sprintf("%d B", bytes)
			}
			return fmt.Sprintf("%.1f %s", value, unit)
		}
		value /= 1024
	}
	return fmt.Sprintf("%.1f TB", value)
}

// applyAppearance follows the system's light or dark, or forces one.
func (a *App) applyAppearance() {
	switch a.local.ThemeMode {
	case 1:
		a.cx.SetAppearance(core.AppearanceLight)
	case 2:
		a.cx.SetAppearance(core.AppearanceDark)
	default:
		a.cx.SetAppearance(core.AppearanceSystem)
	}
}
