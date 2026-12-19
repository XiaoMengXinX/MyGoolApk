package app

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeDevice = "device"
const routeList = "list"
const routeAppearanceSettings = "appearance-settings"
const routePreferences = "preferences"
const routeAISettings = "ai-settings"
const routeSummaryPrompt = "summary-prompt"
const routePrivacySettings = "privacy-settings"

func settingsLabel(text string) core.Node {
	return core.Text{Content: text, Class: "text-primary", Style: func() core.Style {
		s := textStyle(textSecondary, 500)
		s.Padding = core.Edges{Top: 16, Right: 16, Bottom: 4, Left: 16}
		return s
	}()}
}

// settingsNote explains a group of settings, in line with settingsLabel.
func settingsNote(text string) core.Node {
	return core.Text{Content: text, Class: "text-on-surface-variant", Style: func() core.Style {
		s := textStyle(textSecondary, 400)
		s.Padding = core.Symmetric(0, 16)
		return s
	}()}
}

func listGroup(items ...core.Node) core.Node {
	return column(core.Style{CornerRadius: 28, BorderCurve: cornerCurve, Overflow: core.Hidden}, "bg-surface-container-low", items...)
}

func (a *App) settingsPage(cx *core.Scope) core.Node {
	entry := func(glyph *symbol, title, route string) core.Node {
		return listItem(glyph, title, icon(&symbols.ChevronRight, 24, "text-on-surface-variant"), func() {
			a.push(route, "")
		})
	}
	body := func(cx *core.Scope) core.Node {
		return core.Scroll{HideIndicator: isGlassUI(cx), Style: fill, Children: []core.Node{glassTopSpacer(cx), column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(
				entry(&symbols.Palette, "外观", routeAppearanceSettings),
				entry(&symbols.Tune, "偏好设置", routePreferences),
				entry(&symbols.AutoAwesome, "AI 总结", routeAISettings),
			),
			listGroup(
				entry(&symbols.Block, "屏蔽规则", routeBlockRules),
				entry(&symbols.BookmarkOutline, "本地数据", routeLocalData),
				entry(&symbols.Upload, "备份与恢复", routeBackup),
			),
			listGroup(
				entry(&symbols.Lock, "隐私", routePrivacySettings),
				entry(&symbols.Devices, "设备信息", routeDevice),
				entry(&symbols.Settings, "高级", routeAdvancedSettings),
			),
			listGroup(
				entry(&symbols.BugReport, "诊断与反馈", routeDiagnostics),
				entry(&symbols.Article, "关于", routeAbout),
			),
			bottomSpace(24, true),
		)}}
	}
	if cx.Env().Desktop() {
		return a.screen(titled("设置"), nil, body(cx))
	}
	return a.glassScreen(cx, titled("设置"), nil, body)
}

func radioSetting(title string, selected func() bool, selectItem func()) core.Node {
	item := tap(title, selectItem, core.Style{Direction: core.Row, Height: core.Pt(56), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "",
		core.Text{Content: title, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 400))},
		core.Show{When: selected, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 24, "text-primary") }})
	item.Role, item.Checked = core.RoleRadio, selected
	return item
}

func segmentedSetting(cx *core.Scope, title string, names []string, selected func() int, choose func(int)) core.Node {
	var controls core.Node
	if isGlassUI(cx) {
		controls = glassSegmentedControl(cx, core.RoleRadio, names, selected, choose)
	} else {
		chips := make([]core.Node, len(names))
		for i, name := range names {
			chip := compactChip(name, func() bool { return selected() == i }, func() { choose(i) })
			chip.Role, chip.Checked = core.RoleRadio, chip.Selected
			chip.Style.Padding = core.Symmetric(0, 8)
			chips[i] = chip
		}
		controls = row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "", chips...)
	}
	// Under large text the choices wrap under the title.
	return listGroup(core.View{Role: core.RoleRadioGroup, Label: title,
		Style: core.Style{Direction: core.Row, Wrap: core.Wrap, MinHeight: core.Pt(56), Padding: core.Symmetric(8, 16), ColumnGap: 4, RowGap: 8,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
		Children: []core.Node{label(title, textBody, 400, "text-on-surface"), controls},
	})
}

func (a *App) appearanceSettingsPage(cx *core.Scope) core.Node {
	mode := core.NewSignal(cx, a.local.ThemeMode)
	setMode := func(i int) {
		mode.Set(i)
		a.local.ThemeMode = i
		a.applyAppearance()
		a.saveLocalState()
	}
	var glassSetting core.Node
	if supportsGlass(cx) {
		glassSetting = listGroup(toggleRow(nil, "启用液态玻璃", a.liquidGlass.Get, func(on bool) {
			a.local.DisableLiquidGlass = !on
			a.saveLocalState()
			diaglog.Infof("appearance: liquid_glass=%t", on)
			a.liquidGlass.Set(on)
		}))
	}
	var navBarSetting core.Node
	if env := cx.Env(); env.OS() == core.OSAndroid {
		rows := []core.Node{
			toggleOptionRow("悬浮底栏", "底栏浮在内容上方，列表可以滚动到它下面。", a.floatingNavBar.Get, nil, func(on bool) {
				a.local.FloatingNavBar = on
				a.saveLocalState()
				diaglog.Infof("appearance: floating_nav_bar=%t", on)
				a.floatingNavBar.Set(on)
			}),
			toggleOptionRow("自动隐藏底栏", "上滑时隐藏底部导航栏，下滑时显示。", a.autoHideNavBar.Get, nil, func(on bool) {
				a.local.AutoHideNavBar = on
				a.saveLocalState()
				a.autoHideNavBar.Set(on)
			}),
		}
		// Android draws a backdrop blur from Android 12.
		if env.OSVersion().AtLeast(31, 0) {
			rows = append(rows, toggleOptionRow("毛玻璃效果", "顶栏和底栏模糊显示背后的内容。", a.frostedGlass.Get, nil, func(on bool) {
				a.local.DisableFrostedGlass, a.local.FrostTransparency = !on, 0
				a.saveLocalState()
				diaglog.Infof("appearance: frosted_glass=%t", on)
				a.frostTransparency.Set(0)
				a.frostedGlass.Set(on)
			}), core.Show{When: a.frostedGlass.Get, Then: a.frostTransparencySetting})
		}
		navBarSetting = listGroup(rows...)
	}
	return a.screen(titled("外观"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			segmentedSetting(cx, "深色模式", []string{"系统", "浅色", "深色"}, mode.Get, setMode),
			a.monetSetting(),
			a.themeColorSetting(),
			a.backgroundColorSetting(cx),
			glassSetting,
			navBarSetting,
			settingsLabel("字体大小"),
			a.textSizeSetting(cx),
			bottomSpace(24, true),
		)}})
}

// authorPlaces is the order the preferences page offers a post's author in.
var authorPlaces = []detailAuthor{authorOverPost, authorScrollsToBar, authorInBar}

func (a *App) preferencesPage(cx *core.Scope) core.Node {
	audio := core.NewSignal(cx, a.local.LivePhotoAudio)
	mode := core.NewSignal(cx, a.local.ViewerMode.effective())
	modes := []viewerMode{viewerStandard, viewerFull, viewerAdaptive}
	clipboardLink := core.NewSignal(cx, a.local.OpenClipboardLink)
	// Only where the platform can show HDR photos does the choice exist.
	var hdrSetting core.Node = core.Group{}
	if a.nativeHDR {
		hdrSetting = toggleOptionRow("HDR显示", "关闭后以普通亮度显示，隐藏HDR标识。", a.hdrDisplay.Get, nil, func(on bool) {
			a.hdrDisplay.Set(on)
			a.local.HDRDisplay = on
			a.saveLocalState()
		})
	}
	return a.screen(titled("偏好设置"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			settingsLabel("内容显示"),
			listGroup(
				toggleOptionRow("隐藏热搜", "隐藏搜索推荐词、热门搜索和酷安热搜。", a.hideHotSearches.Get, nil, func(hide bool) {
					a.local.HideHotSearches = hide
					a.saveLocalState()
					a.hideHotSearches.Set(hide)
					diaglog.Infof("settings: hide_hot_searches=%t", hide)
				}),
				toggleOptionRow("隐藏资讯", "隐藏头条的轮播卡片、资讯热榜和发现页的热门专区。", a.hideNews.Get, nil, func(hide bool) {
					a.local.HideNews = hide
					a.saveLocalState()
					a.hideNews.Set(hide)
					diaglog.Infof("settings: hide_news=%t", hide)
				}),
				toggleOptionRow("隐藏常去", "隐藏头条顶部的本机机型和常去话题、数码。", a.hideRecentVisits.Get, nil, func(hide bool) {
					a.local.HideRecentVisits = hide
					a.saveLocalState()
					a.hideRecentVisits.Set(hide)
					diaglog.Infof("settings: hide_recent_visits=%t", hide)
				}),
			),
			settingsLabel("图片与实况"),
			segmentedSetting(cx, "图片浏览", []string{"普清", "原图", "网络自适应"},
				func() int { return slices.Index(modes, mode.Get()) }, func(i int) {
					mode.Set(modes[i])
					a.local.ViewerMode = modes[i]
					a.saveLocalState()
				}),
			listGroup(
				hdrSetting,
				toggleRow(nil, "实况音频", audio.Get, func(on bool) {
					audio.Set(on)
					a.local.LivePhotoAudio = on
					a.saveLocalState()
				}),
			),
			settingsLabel("帖子详情"),
			segmentedSetting(cx, "作者位置", []string{"正文上方", "滚动切换", "顶栏"},
				func() int { return slices.Index(authorPlaces, a.detailAuthor.Get()) }, func(i int) {
					a.local.DetailAuthor = authorPlaces[i]
					a.saveLocalState()
					a.detailAuthor.Set(authorPlaces[i])
					diaglog.Infof("settings: detail_author=%d", authorPlaces[i])
				}),
			core.Show{When: func() bool { return !a.nav.native() }, Then: func(*core.Scope) core.Node {
				return core.Group{
					settingsLabel("大屏"),
					listGroup(toggleOptionRow("多列布局", "宽窗口里首页按多列显示，帖子正文和评论左右分栏。", a.wideLayout.Get, nil, func(on bool) {
						a.local.WideLayout = on
						a.saveLocalState()
						a.wideLayout.Set(on)
						diaglog.Infof("settings: wide_layout=%t", on)
					})),
				}
			}},
			settingsLabel("交互"),
			listGroup(
				toggleRow(nil, "自动识别剪贴板链接", clipboardLink.Get, func(on bool) {
					clipboardLink.Set(on)
					a.local.OpenClipboardLink = on
					a.saveLocalState()
				}),
				a.predictiveBackSetting(),
			),
			bottomSpace(24, true),
		)}})
}

func (a *App) predictiveBackSetting() core.Node {
	env := a.cx.Env()
	return core.Show{When: func() bool {
		return env.OS() == core.OSAndroid && env.OSVersion().AtLeast(34, 0)
	}, Then: func(cx *core.Scope) core.Node {
		enabled := core.NewSignal(cx, a.local.PredictiveBack)
		return toggleRow(nil, "预测式返回手势", enabled.Get, func(on bool) {
			enabled.Set(on)
			a.local.PredictiveBack = on
			a.saveLocalState()
		})
	}}
}

func (a *App) privacySettingsPage(cx *core.Scope) core.Node {
	return a.screen(titled("隐私"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			core.Show{When: func() bool { return a.account.uid.Get() != "" }, Then: func(*core.Scope) core.Node {
				return listGroup(listItem(&symbols.Person, "账号隐私", icon(&symbols.ChevronRight, 24, "text-on-surface-variant"),
					func() { a.push(routeAccountPrivacy, "") }))
			}},
			a.telemetryOptions(cx),
			bottomSpace(24, true),
		)}})
}

func (a *App) aiSettingsPage(cx *core.Scope) core.Node {
	custom := core.NewSignal(cx, a.local.CustomAIEnabled)
	manual := core.NewSignal(cx, a.local.CustomAIManual)
	cache := core.NewSignal(cx, a.local.CustomAICache)
	setCache := func(on bool) {
		a.local.CustomAICache = on
		cache.Set(on)
		a.saveLocalState()
		a.summaryCacheBusy.Set(true)
		go func() {
			err := a.backend.SetSummaryCacheEnabled(on)
			a.cx.Post(func() {
				a.summaryCacheBusy.Set(false)
				if err != nil {
					a.notice("未能清理全部AI总结缓存")
				}
			})
		}()
	}
	short := core.NewSignal(cx, a.local.OfficialAIShortPosts)
	confirm := core.NewSignal(cx, !a.local.OfficialAIShortAuto)
	officialAvailable := func() bool { return a.aiSummaryEnabled.Get() && !custom.Get() }
	officialEnabled := func() bool { return officialAvailable() && a.officialAISummary.Get() }
	return a.screen(titled("AI 总结"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(toggleRow(nil, "启用 AI 总结", a.aiSummaryEnabled.Get, func(on bool) {
				a.aiSummaryEnabled.Set(on)
				a.local.AISummaryEnabled = on
				a.saveLocalState()
			})),
			settingsLabel("酷安 AI 助手"),
			listGroup(
				toggleOptionRow("优先使用酷安 AI", "登录后可用",
					a.officialAISummary.Get, officialAvailable, func(on bool) {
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
				toggleOptionRow("使用自定义服务", "开启后由自定义服务生成总结",
					custom.Get, a.aiSummaryEnabled.Get, func(on bool) {
						custom.Set(on)
						a.local.CustomAIEnabled = on
						a.saveLocalState()
					}),
				core.Show{When: custom.Get, Then: func(*core.Scope) core.Node {
					return core.Group{
						toggleOptionRow("缓存AI总结", "关闭时清空本地总结缓存", cache.Get,
							func() bool { return !a.summaryCacheBusy.Get() }, setCache),
						toggleOptionRow("手动触发总结", "关闭后自动总结达到字数阈值的帖子",
							manual.Get, a.aiSummaryEnabled.Get, func(on bool) {
								manual.Set(on)
								a.local.CustomAIManual = on
								a.saveLocalState()
							}),
					}
				}},
			),
			settingsLabel("自定义服务设置"),
			a.customAISettings(cx, custom, manual),
			bottomSpace(24, true),
		)}})
}

func (a *App) customAISettings(cx *core.Scope, enabled, manual *core.Signal[bool]) core.Node {
	config := a.local.CustomAI
	baseURL := core.NewSignal(cx, config.BaseURL)
	model := core.NewSignal(cx, config.Model)
	apiKey := core.NewSignal(cx, config.APIKey)
	thinking := core.NewSignal(cx, config.Thinking)
	defaultMaxTokens := strconv.Itoa(backend.DefaultSummaryMaxTokens)
	maxTokens := core.NewSignal(cx, strconv.Itoa(config.TokenLimit()))
	showKey := core.NewSignal(cx, false)
	minLength := core.NewSignal(cx, strconv.Itoa(a.local.customAIMinLength()))
	status := core.NewSignal(cx, "")
	testing := core.NewSignal(cx, false)
	var cancelTest context.CancelFunc
	stopTest := func() {
		if cancelTest != nil {
			cancelTest()
			cancelTest = nil
			testing.Set(false)
		}
	}
	input := func(title, placeholder string, value *core.Signal[string], keyboard core.KeyboardType) core.Input {
		return core.Input{
			Label: title, Placeholder: placeholder, KeyboardType: keyboard, Value: value.Get,
			OnChange: func(s string) {
				stopTest()
				value.Set(s)
				status.Set("")
			},
			Class: "bg-surface-container-high text-on-surface",
			Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(8, 12), CornerRadius: 12}),
		}
	}
	field := func(title, placeholder string, value *core.Signal[string], keyboard core.KeyboardType) core.Node {
		return column(core.Style{Gap: 4}, "",
			label(title, textSecondary, 500, "text-on-surface"),
			input(title, placeholder, value, keyboard))
	}
	keyField := column(core.Style{Gap: 4}, "",
		label("API key", textSecondary, 500, "text-on-surface"),
		core.Dynamic(func(cx *core.Scope) core.Node {
			visible := showKey.Get()
			palette := cx.Palette()
			// NSGo's Android input drops its password mask when a font scale
			// change restyles it. Reading the scale here rebuilds the masked
			// field on that change instead.
			if !visible && cx.Env().OS() == core.OSAndroid {
				_ = cx.Env().FontScale()
			}
			key := input("API key", "可选", apiKey, core.KeyboardDefault)
			key.Masked = !visible
			key.NoAutoCorrect = true
			key.AutoCapitalize = core.AutoCapitalizeNone
			key.AutoComplete = core.AutoCompleteOff
			key.Style = fill.Merge(textStyle(textBody, 400)).Merge(core.Style{
				Height: core.Pt(48), Padding: core.Symmetric(8, 12), Color: palette.Text, SelectionColor: palette.Accent,
			})
			key.Class = ""
			glyph, action := &symbols.Visibility, "显示 API key"
			if visible {
				glyph, action = &symbols.VisibilityOff, "隐藏 API key"
			}
			return row(core.Style{Height: core.Pt(48), CornerRadius: 12, Overflow: core.Hidden, AlignItems: core.AlignCenter},
				"bg-surface-container-high", key, func() core.Node {
					if isGlassUI(cx) {
						return plainIconAction(glyph, action, func() { showKey.Set(!visible) })
					}
					return iconAction(glyph, action, func() { showKey.Set(!visible) })
				}())
		}))
	readProvider := func() (backend.SummaryProvider, bool) {
		v := backend.SummaryProvider{
			BaseURL:  strings.TrimRight(strings.TrimSpace(baseURL.GetUntracked()), "/"),
			Model:    strings.TrimSpace(model.GetUntracked()),
			APIKey:   strings.TrimSpace(apiKey.GetUntracked()),
			Thinking: thinking.GetUntracked(),
			Prompt:   a.local.CustomAI.Prompt,
		}
		u, err := url.Parse(v.BaseURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
			(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()))) {
			status.Set("请输入有效的 HTTPS 服务地址，本机服务可用 HTTP")
			return v, false
		}
		if v.Model == "" {
			status.Set("请输入模型名称")
			return v, false
		}
		if value := strings.TrimSpace(maxTokens.GetUntracked()); value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n <= 0 {
				status.Set("Max Tokens 请输入正整数")
				return v, false
			}
			v.MaxTokens = n
		}
		return v, true
	}
	save := func() {
		v, ok := readProvider()
		if !ok {
			return
		}
		if enabled.GetUntracked() {
			n, err := strconv.Atoi(strings.TrimSpace(minLength.GetUntracked()))
			if err != nil || n <= 0 {
				status.Set("字数阈值请输入正整数")
				return
			}
			a.local.CustomAIMinLength = n
		}
		stopTest()
		a.local.CustomAI = v
		a.saveLocalState()
		cx.DismissKeyboard()
		status.Set("已保存")
	}
	clear := func() {
		stopTest()
		baseURL.Set("")
		model.Set("")
		apiKey.Set("")
		thinking.Set(false)
		maxTokens.Set(defaultMaxTokens)
		showKey.Set(false)
		minLength.Set(strconv.Itoa(defaultCustomAIMinLength))
		enabled.Set(false)
		manual.Set(false)
		a.local.CustomAI = backend.SummaryProvider{}
		a.local.CustomAIMinLength = 0
		a.local.CustomAIEnabled = false
		a.local.CustomAIManual = false
		a.saveLocalState()
		cx.DismissKeyboard()
		status.Set("已清除")
	}
	test := func() {
		v, ok := readProvider()
		if !ok || testing.GetUntracked() {
			return
		}
		cx.DismissKeyboard()
		ctx, cancel := context.WithCancel(cx.Context())
		cancelTest = cancel
		testing.Set(true)
		status.Set("正在测试…")
		req := backend.SummaryRequest{Mode: backend.SummaryCustom, Provider: v,
			Content: "这次更新为图片查看器增加了双向滑动关闭手势。放大图片后，可以继续拖动查看各个区域。"}
		go func() {
			_, err := a.backend.FeedSummary(ctx, req, nil)
			cx.Post(func() {
				if ctx.Err() != nil {
					return
				}
				stopTest()
				if err != nil {
					status.Set("测试失败：" + err.Error())
					return
				}
				status.Set("测试成功")
			})
		}()
	}
	return listGroup(column(core.Style{Padding: core.All(16), Gap: 12}, "",
		label("生成总结时会向该服务发送帖子正文和图文标题。测试只发送示例文字。", textSecondary, 400, "text-on-surface-variant"),
		field("Base URL (OpenAI Compatible API)", "https://api.openai.com/v1", baseURL, core.KeyboardURL),
		field("Model", "模型名称", model, core.KeyboardDefault),
		keyField,
		row(core.Style{MinHeight: core.Pt(48), Gap: 16, AlignItems: core.AlignCenter}, "",
			core.Text{Content: "开启思考", Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 400))},
			appSwitch(thinking.Get, nil, func(on bool) {
				stopTest()
				thinking.Set(on)
				status.Set("")
			}, "开启思考")),
		field("Max Tokens", defaultMaxTokens, maxTokens, core.KeyboardNumber),
		tap("自定义 Prompt", func() {
			stopTest()
			status.Set("")
			cx.DismissKeyboard()
			a.push(routeSummaryPrompt, "")
		}, core.Style{Direction: core.Row, Height: core.Pt(48), Gap: 8, AlignItems: core.AlignCenter}, "",
			core.Text{Content: "自定义 Prompt", Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 400))},
			icon(&symbols.ChevronRight, 24, "text-on-surface-variant")),
		core.Show{When: enabled.Get, Then: func(*core.Scope) core.Node {
			return field("字数阈值", strconv.Itoa(defaultCustomAIMinLength), minLength, core.KeyboardNumber)
		}},
		core.Show{When: func() bool { return status.Get() != "" }, Then: func(*core.Scope) core.Node {
			return labelFunc(status.Get, textSecondary, 400, "text-on-surface-variant")
		}},
		row(core.Style{JustifyContent: core.JustifyEnd, AlignItems: core.AlignCenter, Gap: 4, Wrap: core.Wrap}, "",
			textButton("清除", clear), textButton("测试", test), filledButton("保存", func() bool { return true }, save)),
	))
}

func (a *App) summaryPromptPage(cx *core.Scope) core.Node {
	initial := a.local.CustomAI.Prompt
	if initial == "" {
		initial = backend.DefaultSummaryPrompt
	}
	draft := core.NewSignal(cx, initial)
	save := func() {
		prompt := strings.TrimSpace(draft.GetUntracked())
		if prompt == backend.DefaultSummaryPrompt {
			prompt = ""
		}
		a.local.CustomAI.Prompt = prompt
		a.saveLocalState()
		cx.DismissKeyboard()
		a.nav.Pop()
	}
	return a.screen(titled("自定义 Prompt"), nil,
		column(fill.Merge(core.Style{Padding: core.Symmetric(8, 16)}), "",
			column(fill.Merge(core.Style{Overflow: core.Hidden, CornerRadius: 12}), "bg-surface-container-high",
				core.Input{
					Multiline: true, Label: "Prompt", Placeholder: "留空时使用默认 Prompt",
					Value: draft.Get, OnChange: draft.Set,
					Class: "text-on-surface",
					Style: fill.Merge(textStyle(textBody, 400)).Merge(core.Style{Padding: core.All(12)}),
				})),
		row(core.Style{Padding: core.Symmetric(8, 16), Gap: 8, AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd,
			PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, "",
			textButton("恢复默认", func() { draft.Set(backend.DefaultSummaryPrompt) }),
			filledButton("保存", func() bool { return true }, save)),
	)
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

// holdAppearanceAway keeps the appearance an iPhone shows while the app is
// out of the foreground. Leaving for the app switcher, iOS draws the app in
// the other appearance as well to snapshot both, and an app following the
// system shows that on screen for a moment; a forced appearance stays.
func (a *App) holdAppearanceAway(cx *core.Scope) {
	env := cx.Env()
	if env.OS() != core.OSIOS {
		return
	}
	cx.Effect(func() {
		active := env.Lifecycle() == core.LifecycleActive
		core.Untracked(cx, func() struct{} {
			switch {
			case a.local.ThemeMode != 0:
			case active:
				a.cx.SetAppearance(core.AppearanceSystem)
			case env.Dark():
				a.cx.SetAppearance(core.AppearanceDark)
			default:
				a.cx.SetAppearance(core.AppearanceLight)
			}
			return struct{}{}
		})
	})
}
