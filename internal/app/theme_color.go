package app

import (
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/worldiety/material-color-utilities/hct"

	"app/internal/diaglog"
)

const mintThemeRGB = 0x159A6C

func (a *App) applyColorTheme() {
	a.cx.SetTheme(colorTheme(a.cx.Env().OS(), a.local, a.monetPalette))
}

type backgroundMode string

const (
	backgroundWhite  backgroundMode = "white"
	backgroundAccent backgroundMode = "accent"
	backgroundCustom backgroundMode = "custom"
)

var backgroundChoices = []option{
	{"跟随强调色", string(backgroundAccent)},
	{"白色", string(backgroundWhite)},
	{"自定义", string(backgroundCustom)},
}

func (local localState) backgroundChoice(os core.OS) backgroundMode {
	switch local.BackgroundMode {
	case backgroundWhite, backgroundAccent, backgroundCustom:
		return local.BackgroundMode
	}
	if local.BackgroundColor != 0 {
		return backgroundCustom
	}
	if os == core.OSIOS || os == core.OSMacOS {
		return backgroundWhite
	}
	return backgroundAccent
}

func colorTheme(os core.OS, local localState, system []schemeRole) *core.Theme {
	if os == core.OSAndroid && local.Monet && len(system) != 0 {
		// The system's palette gives the accent; the background follows it
		// unless the user chose white or a color of their own.
		roles := slices.Clone(system)
		switch local.backgroundChoice(os) {
		case backgroundWhite:
			roles = append(roles, schemeRole{"background", core.RGB(0xFFFFFF), core.RGB(0)}, schemeRole{"surface", core.RGB(0xFFFFFF), core.RGB(0)})
		case backgroundCustom:
			roles = append(roles, monetSurfaceRoles(local.BackgroundColor)...)
		}
		return themeWith(roles)
	}
	seed := local.ThemeColor
	surfaces := schemeRoles
	if os == core.OSIOS || os == core.OSMacOS {
		surfaces = neutralSurfaceRoles
		if seed == 0 {
			seed = core.RGB(mintThemeRGB)
		}
	}
	var overrides []schemeRole
	switch local.backgroundChoice(os) {
	case backgroundAccent:
		if seed != 0 {
			overrides = monetSurfaceRoles(seed)
		}
	case backgroundCustom:
		overrides = monetSurfaceRoles(local.BackgroundColor)
	default:
		if os == core.OSIOS || os == core.OSMacOS {
			overrides = slices.Clone(surfaces)
		}
		white, black := core.RGB(0xFFFFFF), core.RGB(0)
		overrides = append(overrides, schemeRole{"background", white, black}, schemeRole{"surface", white, black})
	}
	if seed != 0 {
		strongest := surfaces[slices.IndexFunc(surfaces, func(role schemeRole) bool {
			return role.name == "surface-container-highest"
		})]
		overrides = append(overrides, accentRoles(seed, strongest.light, strongest.dark)...)
	}
	return themeWith(overrides)
}

// Monet's neutral and neutral variant palettes share the seed hue.
func monetSurfaceRoles(seed core.Color) []schemeRole {
	source := hct.FromInt(int(uint32(seed)>>8 | 0xFF000000))
	hue := source.GetHue()
	roles := []struct {
		name        string
		chroma      float64
		light, dark float64
	}{
		{"background", 4, 98, 6},
		{"surface", 4, 98, 6},
		{"on-background", 4, 10, 90},
		{"on-surface", 4, 10, 90},
		{"surface-container-lowest", 4, 100, 4},
		{"surface-container-low", 4, 96, 10},
		{"surface-container", 4, 94, 12},
		{"surface-container-high", 4, 92, 17},
		{"surface-container-highest", 4, 90, 22},
		{"inverse-surface", 4, 20, 90},
		{"inverse-on-surface", 4, 95, 20},
		{"surface-variant", 8, 90, 30},
		{"on-surface-variant", 8, 30, 80},
		{"outline", 8, 50, 60},
		{"outline-variant", 8, 80, 30},
	}
	out := make([]schemeRole, len(roles))
	for i, role := range roles {
		light := hct.From(hue, role.chroma, role.light)
		dark := hct.From(hue, role.chroma, role.dark)
		out[i] = schemeRole{role.name, core.RGB(uint32(light.ToInt()) & 0xFFFFFF), core.RGB(uint32(dark.ToInt()) & 0xFFFFFF)}
	}
	return out
}

// White and black base surfaces with the iOS system gray steps for grouped
// content. Semantic colors such as error and rating keep their own roles.
var neutralSurfaceRoles = []schemeRole{
	{"on-background", core.RGB(0x000000), core.RGB(0xFFFFFF)},
	{"on-surface", core.RGB(0x000000), core.RGB(0xFFFFFF)},
	{"surface-variant", core.RGB(0xE5E5EA), core.RGB(0x2C2C2E)},
	{"on-surface-variant", core.RGB(0x48484A), core.RGB(0xC7C7CC)},
	{"outline", core.RGB(0x6C6C70), core.RGB(0x8E8E93)},
	{"outline-variant", core.RGB(0xD1D1D6), core.RGB(0x3A3A3C)},
	{"inverse-surface", core.RGB(0x2C2C2E), core.RGB(0xE5E5EA)},
	{"inverse-on-surface", core.RGB(0xF2F2F7), core.RGB(0x1C1C1E)},
	{"surface-container-lowest", core.RGB(0xFFFFFF), core.RGB(0x0D0D0D)},
	{"surface-container-low", core.RGB(0xF7F7FA), core.RGB(0x1C1C1E)},
	{"surface-container", core.RGB(0xF2F2F7), core.RGB(0x242426)},
	{"surface-container-high", core.RGB(0xECECF1), core.RGB(0x2C2C2E)},
	{"surface-container-highest", core.RGB(0xE5E5EA), core.RGB(0x3A3A3C)},
}

func accentRoles(seed, lightSurface, darkSurface core.Color) []schemeRole {
	const black, white = core.Color(0x000000FF), core.Color(0xFFFFFFFF)
	light := contrastingAccent(seed, lightSurface, black)
	dark := contrastingAccent(seed, darkSurface, white)
	lightContainer := light.Faded(0.16).Over(white)
	darkContainer := dark.Faded(0.18).Over(darkSurface)
	onDarkContainer := contrastingAccent(dark, darkContainer, white)
	roles := []schemeRole{{"inverse-primary", dark, light}}
	for _, name := range []string{"primary", "secondary", "tertiary"} {
		roles = append(roles,
			schemeRole{name, light, dark},
			schemeRole{"on-" + name, white, black},
			schemeRole{name + "-container", lightContainer, darkContainer},
			schemeRole{"on-" + name + "-container", light, onDarkContainer},
		)
	}
	return roles
}

// Keep the chosen hue, moving it toward black or white only as far as needed
// for normal text to reach 4.5:1 on the strongest neutral surface.
func contrastingAccent(seed, background, toward core.Color) core.Color {
	backgroundLuma := colorLuminance(background)
	darker := toward == core.RGB(0)
	meetsContrast := func(color core.Color) bool {
		luma := colorLuminance(color)
		if darker {
			return (backgroundLuma+0.05)/(luma+0.05) >= 4.5
		}
		return (luma+0.05)/(backgroundLuma+0.05) >= 4.5
	}
	if meetsContrast(seed) {
		return seed
	}
	low, high := float32(0), float32(1)
	for range 8 {
		mid := (low + high) / 2
		color := toward.Faded(mid).Over(seed)
		if meetsContrast(color) {
			high = mid
		} else {
			low = mid
		}
	}
	return toward.Faded(high).Over(seed)
}

func colorLuminance(color core.Color) float64 {
	linear := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b, _ := color.Components()
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

var themePresets = []struct {
	name string
	seed core.Color
}{
	{"薄荷绿", core.RGB(mintThemeRGB)},
	{"晴空蓝", core.RGB(0x4C81BA)},
	{"薰衣草", core.RGB(0x846AB6)},
	{"珊瑚粉", core.RGB(0xCB6C82)},
	{"暖琥珀", core.RGB(0xBC843E)},
	{"石墨灰", core.RGB(0x686D76)},
}

func (a *App) canChooseColors() bool {
	return a.cx.Env().OS() != core.OSAndroid || !a.monetAvailable.Get() || !a.followSystemColor.Get()
}

func (a *App) themeColorSetting() core.Node {
	return core.Show{When: a.canChooseColors, Then: func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, false)
		value := func() string {
			color := a.themeColor.Get()
			if color == 0 {
				return "默认"
			}
			for _, preset := range themePresets {
				if preset.seed == color {
					return preset.name
				}
			}
			return fmt.Sprintf("#%06X", uint32(color)>>8)
		}
		entry := colorSettingRow("强调色", value, a.themeColor.Get, func() { open.Set(true) })
		return core.Group{entry, sheetFor(open.Get, false, func(cx *core.Scope, _ bool, shown func() bool) core.Node {
			return a.themeColorSheet(cx, shown, func() { open.Set(false) })
		})}
	}}
}

func colorSettingRow(title string, value func() string, swatch func() core.Color, open func()) core.Node {
	return listGroup(tap(title, open,
		core.Style{Direction: core.Row, MinHeight: core.Pt(56), Padding: core.Symmetric(0, 16), AlignItems: core.AlignCenter, Gap: 8}, "",
		label(title, textBody, 400, "text-on-surface"), spacer,
		core.Show{When: func() bool { return swatch() != 0 }, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 9, BorderWidth: 1},
				Class: "border-outline-variant", StyleFunc: func() core.Style { return core.Style{Background: swatch()} }}
		}},
		labelFunc(value, textSecondary, 400, "text-on-surface-variant"),
		icon(&symbols.ChevronRight, 24, "text-on-surface-variant")))
}

func (a *App) backgroundColorSetting(cx *core.Scope) core.Node {
	mode := core.NewSignal(cx, a.local.backgroundChoice(cx.Env().OS()))
	custom := core.NewSignal(cx, false)
	save := func(choice backgroundMode) {
		a.local.BackgroundMode = choice
		mode.Set(choice)
		a.saveLocalState()
		a.applyColorTheme()
		diaglog.Infof("appearance: background_mode=%s", choice)
	}
	selectMode := func(value string) {
		choice := backgroundMode(value)
		if choice == backgroundCustom {
			diaglog.Infof("appearance: opened background color picker")
			custom.Set(true)
			return
		}
		save(choice)
	}
	var entry core.Node
	if cx.Env().Desktop() {
		menu := optionMenu(cx, "背景色", core.AlignEnd, backgroundChoices,
			func() string { return string(mode.Get()) }, selectMode)
		entry = listGroup(row(core.Style{MinHeight: core.Pt(56), Padding: core.Symmetric(0, 16), AlignItems: core.AlignCenter, Gap: 8}, "",
			label("背景色", textBody, 400, "text-on-surface"), spacer, menu))
	} else {
		open := core.NewSignal(cx, false)
		close := func() { open.Set(false) }
		rows := make([]core.Node, 0, len(backgroundChoices))
		for _, choice := range backgroundChoices {
			rows = append(rows, radioSetting(choice.label, func() bool { return string(mode.Get()) == choice.value }, func() {
				close()
				selectMode(choice.value)
			}))
		}
		entry = core.Group{
			colorSettingRow("背景色", func() string { return optionLabel(backgroundChoices, string(mode.Get())) },
				func() core.Color { return 0 }, func() { open.Set(true) }),
			a.bottomSheet(open.Get, close, label("背景色", textTitle, 500, "text-on-surface"),
				core.View{Role: core.RoleRadioGroup, Label: "背景色", Children: []core.Node{listGroup(rows...)}}),
		}
	}
	return core.Group{entry, sheetFor(custom.Get, false, func(cx *core.Scope, _ bool, open func() bool) core.Node {
		dismiss := func() {
			cx.DismissKeyboard()
			custom.Set(false)
			diaglog.Infof("appearance: closed background color picker")
		}
		start := a.local.BackgroundColor
		if start == 0 {
			start = core.RGB(mintThemeRGB)
		}
		return a.bottomSheet(open, dismiss, appearanceColorPicker(cx, "自定义背景色", start,
			textButton("取消", dismiss), func(color core.Color) {
				a.local.BackgroundColor = color
				save(backgroundCustom)
				dismiss()
			}))
	})}
}

func (a *App) themeColorSheet(cx *core.Scope, open func() bool, close func()) core.Node {
	custom := core.NewSignal(cx, false)
	dismiss := func() {
		cx.DismissKeyboard()
		close()
		diaglog.Infof("appearance: closed theme color picker")
	}
	save := func(value core.Color, source string) {
		if source == "custom" {
			a.local.CustomThemeColor = value
		}
		a.local.ThemeColor = value
		a.themeColor.Set(value)
		a.saveLocalState()
		a.applyColorTheme()
		diaglog.Infof("appearance: theme_color_source=%s", source)
		dismiss()
	}
	diaglog.Infof("appearance: opened theme color picker")
	return a.bottomSheet(open, dismiss, core.Dynamic(func(cx *core.Scope) core.Node {
		if custom.Get() {
			start := a.local.CustomThemeColor
			if start == 0 {
				start = a.themeColor.Get()
			}
			if start == 0 {
				start = core.RGB(mintThemeRGB)
			}
			return appearanceColorPicker(cx, "自定义色板", start, textButton("返回色板", func() {
				cx.DismissKeyboard()
				custom.Set(false)
			}), func(value core.Color) { save(value, "custom") })
		}
		options := make([]core.Node, 0, len(themePresets))
		for _, preset := range themePresets {
			on := func() bool { return a.themeColor.Get() == preset.seed }
			options = append(options, themePresetTile(preset.name, preset.seed, on, func() { save(preset.seed, "preset") }))
		}
		customRow := tap("自定义色板", func() { custom.Set(true) },
			core.Style{Direction: core.Row, MinHeight: core.Pt(52), AlignItems: core.AlignCenter, Gap: 8}, "",
			label("自定义色板", textBody, 400, "text-on-surface"), spacer,
			icon(&symbols.ChevronRight, 24, "text-on-surface-variant"))
		return column(core.Style{Gap: 12}, "",
			label("强调色", textTitle, 500, "text-on-surface"),
			core.View{Role: core.RoleRadioGroup, Label: "预设色板", Style: core.Style{Gap: 8}, Children: []core.Node{
				row(core.Style{Gap: 8}, "", options[:3]...),
				row(core.Style{Gap: 8}, "", options[3:]...),
			}},
			customRow,
			row(core.Style{JustifyContent: core.JustifySpaceBetween}, "",
				textButton("恢复默认", func() { save(0, "default") }), textButton("取消", dismiss)))
	}))
}

func themePresetTile(name string, seed core.Color, on func() bool, press func()) core.Node {
	swatches := row(core.Style{Height: core.Pt(24), CornerRadius: 12, Overflow: core.Hidden}, "",
		core.View{Style: core.Style{Width: core.Pt(16), Background: seed.Faded(0.3).Over(core.RGB(0xFFFFFF))}},
		core.View{Style: core.Style{Width: core.Pt(16), Background: seed}},
		core.View{Style: core.Style{Width: core.Pt(16), Background: core.RGB(0).Faded(0.37).Over(seed)}})
	tile := tap(name, press, fill.Merge(core.Style{MinHeight: core.Pt(68), Padding: core.Symmetric(8, 4),
		CornerRadius: 16, Direction: core.Column, JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter, Gap: 4}), "",
		swatches, core.Text{Content: name, Class: "text-on-surface", MaxLines: 1, Style: textStyle(textSecondary, 500)})
	tile.Role, tile.Checked = core.RoleRadio, on
	tile.ClassFunc = func() string {
		if on() {
			return "bg-primary-container"
		}
		return "bg-surface-container-high"
	}
	return tile
}

func appearanceColorPicker(cx *core.Scope, title string, start core.Color, actions core.Node, save func(core.Color)) core.Node {
	color := core.NewSignal(cx, start)
	thumb := core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 10, BorderWidth: 2, BorderColor: core.RGB(0xFFFFFF)}
	return column(core.Style{Gap: 12}, "",
		label(title, textTitle, 500, "text-on-surface"),
		base.ColorPicker{DefaultValue: start, NoAlpha: true, OnChange: func(v core.Color, _ string) {
			color.Set(core.RGB(uint32(v) >> 8))
		}, Style: core.Style{Gap: 12}, Children: []core.Node{
			base.ColorArea{Label: "饱和度和亮度", Style: core.Style{Height: core.Pt(140), Margin: core.Symmetric(0, 10)},
				PanelStyle: fillAbs.Merge(core.Style{CornerRadius: 12, Overflow: core.Hidden}), FillThumb: true, ThumbStyle: thumb},
			base.ColorSlider{Label: "色相", ColorSpace: base.ColorHSB, Channel: base.ChannelHue,
				Style:      core.Style{Height: core.Pt(32), Margin: core.Symmetric(0, 10)},
				TrackStyle: fillAbs.Merge(core.Style{Top: core.Pt(6), Bottom: core.Pt(6), CornerRadius: 10}),
				ThumbStyle: thumb, FillThumb: true},
			base.ColorField{Label: "十六进制色值", Digits: true, Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(44), Padding: core.Symmetric(6, 12), CornerRadius: 12}),
				Field: func(field core.Input) core.Node { return sheetTextField(cx, field) }},
		}},
		row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "",
			actions, spacer, filledButton("保存", func() bool { return true }, func() { save(color.GetUntracked()) })),
	)
}
