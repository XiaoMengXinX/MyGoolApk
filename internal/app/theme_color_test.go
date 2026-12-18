package app

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestThemeColorUsesPlatformPersonalization(t *testing.T) {
	custom := core.RGB(0xD71955)
	system := []schemeRole{{"primary", core.RGB(0x175A85), core.RGB(0xA3CCED)}}
	local := localState{Monet: true, ThemeColor: custom}
	if got := colorTheme(core.OSAndroid, local, system).Light.Accent; got != system[0].light {
		t.Fatalf("Android system accent = %08X", got)
	}
	if got, want := colorTheme(core.OSAndroid, localState{}, nil), newTheme(); got.Light.Background != want.Light.Background || got.Dark.Background != want.Dark.Background {
		t.Fatal("Android default should use the Material palette")
	}
	local.Monet = false
	if got := colorTheme(core.OSAndroid, local, system).Light.Accent; got == system[0].light || got == newTheme().Light.Accent {
		t.Fatalf("Android custom accent = %08X", got)
	}
	for _, os := range []core.OS{core.OSIOS, core.OSMacOS} {
		theme := colorTheme(os, localState{Monet: true}, system)
		if theme.Light.Background != core.RGB(0xFFFFFF) || theme.Dark.Background != core.RGB(0) {
			t.Errorf("%s default backgrounds = %08X and %08X", os, theme.Light.Background, theme.Dark.Background)
		}
		mint := colorTheme(os, localState{ThemeColor: core.RGB(mintThemeRGB)}, nil)
		if theme.Light.Accent != mint.Light.Accent || theme.Dark.Accent != mint.Dark.Accent {
			t.Errorf("%s default accent does not match mint", os)
		}
	}
	for _, os := range []core.OS{core.OSIOS, core.OSMacOS, core.OSAndroid, core.OSWindows, core.OSLinux} {
		defaults := colorTheme(os, localState{}, nil)
		accent := colorTheme(os, localState{BackgroundMode: backgroundWhite, ThemeColor: custom}, nil)
		background := colorTheme(os, localState{BackgroundColor: custom}, nil)
		followsDefault := colorTheme(os, localState{BackgroundMode: backgroundAccent}, nil)
		followsCustom := colorTheme(os, localState{BackgroundMode: backgroundAccent, ThemeColor: custom}, nil)
		white := colorTheme(os, localState{BackgroundMode: backgroundWhite, BackgroundColor: custom}, nil)
		if white.Light.Background != core.RGB(0xFFFFFF) || white.Dark.Background != core.RGB(0) {
			t.Errorf("%s: white selected but page backgrounds are %08X and %08X", os, white.Light.Background, white.Dark.Background)
		}
		if followsDefault.Light.Background == white.Light.Background || followsCustom.Light.Background == followsDefault.Light.Background ||
			followsCustom.Light.Background != core.RGB(0xFFF8F7) || followsCustom.Dark.Background != core.RGB(0x181212) {
			t.Errorf("%s: background did not follow the selected accent", os)
		}
		for _, role := range []string{"surface-container-low", "surface-container", "surface-container-high", "surface-container-highest"} {
			for _, pair := range [][3]core.Palette{{followsCustom.Light, background.Light, white.Light}, {followsCustom.Dark, background.Dark, white.Dark}} {
				followed, _ := pair[0].Color(role)
				customized, _ := pair[1].Color(role)
				baseline, _ := pair[2].Color(role)
				if followed != customized || followed == baseline {
					t.Errorf("%s: %s should use the background seed in both modes", os, role)
				}
			}
		}
		if accent.Light.Background != white.Light.Background || accent.Dark.Background != white.Dark.Background {
			t.Errorf("%s: changing the accent altered the background", os)
		}
		if background.Light.Background == defaults.Light.Background || background.Dark.Background == defaults.Dark.Background ||
			background.Light.Accent != defaults.Light.Accent || background.Dark.Accent != defaults.Dark.Accent {
			t.Errorf("%s: changing the background should affect both appearances and preserve accent colors", os)
		}
	}
}

func TestThemeColorPickerPersistsAndResets(t *testing.T) {
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return newFakeBackend(), nil
	}), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 外观")
	app.Press("role:button /^强调色$/")
	app.Press("role:radio 晴空蓝")
	app.WaitFor("text:晴空蓝", time.Second)
	if got := loadLocalState(dir).ThemeColor; got != core.RGB(0x4C81BA) {
		t.Fatalf("saved preset color = %08X", got)
	}
	app.Press("role:button /^强调色$/")
	app.Press("role:button 自定义色板")
	app.Clear("role:textbox 十六进制色值")
	app.Type("role:textbox 十六进制色值", "D71955")
	app.Press("role:button 保存")
	app.WaitFor("text:#D71955", time.Second)
	if got := loadLocalState(dir).ThemeColor; got != core.RGB(0xD71955) {
		t.Fatalf("saved theme color = %08X", got)
	}
	app.Press("role:button /^强调色$/")
	app.Press("role:radio 薰衣草")
	app.WaitFor("text:薰衣草", time.Second)
	app.Press("role:button /^强调色$/")
	app.Press("role:button 自定义色板")
	if got := app.Find("role:textbox 十六进制色值").Text; got != "D71955" {
		t.Fatalf("custom color after choosing a preset = %q", got)
	}
	app.Press("role:button 返回色板")
	app.Press("role:button 恢复默认")
	app.WaitFor("role:button /^强调色$/ >> text:默认", time.Second)
	if loadLocalState(dir).ThemeColor != 0 {
		t.Fatal("restoring the default should clear the saved theme color")
	}
	app.Press("role:button 背景色")
	app.Press("role:radio 跟随强调色")
	app.WaitFor("role:button 背景色 >> text:跟随强调色", time.Second)
	if local := loadLocalState(dir); local.BackgroundMode != backgroundAccent || local.ThemeColor != 0 {
		t.Fatalf("saved background mode = %q, accent = %08X", local.BackgroundMode, local.ThemeColor)
	}
	app.Press("role:button 背景色")
	app.Press("role:radio 自定义")
	app.Clear("role:textbox 十六进制色值")
	app.Type("role:textbox 十六进制色值", "AD68BE")
	app.Press("role:button 保存")
	app.WaitFor("role:button 背景色 >> text:自定义", time.Second)
	if local := loadLocalState(dir); local.BackgroundMode != backgroundCustom || local.BackgroundColor != core.RGB(0xAD68BE) {
		t.Fatalf("saved background mode = %q, color = %08X", local.BackgroundMode, local.BackgroundColor)
	}
	app.Press("role:button 背景色")
	app.Press("role:radio 白色")
	app.WaitFor("role:button 背景色 >> text:白色", time.Second)
	if loadLocalState(dir).BackgroundMode != backgroundWhite {
		t.Fatal("expected the white background selection to persist")
	}
	app.Press("role:button 背景色")
	app.Press("role:radio 自定义")
	if got := app.Find("role:textbox 十六进制色值").Text; got != "AD68BE" {
		t.Fatalf("custom background after switching to white = %q", got)
	}
	app.Press("role:dialog >> role:button 取消")
	if loadLocalState(dir).BackgroundMode != backgroundWhite {
		t.Fatal("leaving the custom color picker changed the selected background")
	}
}

func TestThemeColorKeepsDarkSelectionVisible(t *testing.T) {
	for _, preset := range themePresets {
		palette := colorTheme(core.OSIOS, localState{ThemeColor: preset.seed}, nil).Dark
		surface, _ := palette.Color("surface-container-high")
		selected, _ := palette.Color("secondary-container")
		text, _ := palette.Color("on-secondary-container")
		selectedLuma := colorLuminance(selected)
		if selectedLuma <= colorLuminance(surface) {
			t.Errorf("%s dark selection is dimmer than its surroundings", preset.name)
		}
		if contrast := (colorLuminance(text) + 0.05) / (selectedLuma + 0.05); contrast < 4.5 {
			t.Errorf("%s dark selection text contrast = %.2f, want at least 4.5", preset.name, contrast)
		}
	}
}

func TestLiquidGlassSwitchKeepsAppearanceSettingsOpen(t *testing.T) {
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return newFakeBackend(), nil
	}), nsgotest.Environment(core.Environment{
		OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 26},
	}))
	settle(app)
	wantTint := colorTheme(core.OSIOS, localState{}, nil).Light.Accent
	if got := app.FindMounted("id:tab-bar").NativeProps["tint"]; got != float64(wantTint) {
		t.Fatalf("native tab bar tint = %v, want %08X", got, wantTint)
	}
	app.Press("role:button 账号")
	app.Press("role:button 设置")
	app.Press("role:button 外观")
	const option = `label:"启用液态玻璃"`
	if app.FindMounted(option).NativeProps["checked"] != true {
		t.Fatal("Liquid Glass should start enabled when supported")
	}
	app.Press(option)
	settle(app)
	if app.Find(option).Props.Checked || !loadLocalState(dir).DisableLiquidGlass || glassUI {
		t.Fatal("disabling Liquid Glass should update the UI and persist the setting")
	}
	app.Press(option)
	settle(app)
	if app.FindMounted(option).NativeProps["checked"] != true || loadLocalState(dir).DisableLiquidGlass || !glassUI {
		t.Fatal("re-enabling Liquid Glass should restore the glass UI")
	}
}

// With the system's colors, the accent stays the system's and the background
// follows the choice: the system's, white, or a color of the user's own.
func TestSystemColorsKeepTheBackgroundChoice(t *testing.T) {
	system := []schemeRole{{"primary", core.RGB(0x175A85), core.RGB(0xA3CCED)}, {"surface", core.RGB(0xF3F7FB), core.RGB(0x101418)}}
	follows := colorTheme(core.OSAndroid, localState{Monet: true}, system)
	if follows.Light.Background != core.RGB(0xF3F7FB) {
		t.Fatalf("followed background = %08X, want the system's", follows.Light.Background)
	}
	white := colorTheme(core.OSAndroid, localState{Monet: true, BackgroundMode: backgroundWhite}, system)
	if white.Light.Background != core.RGB(0xFFFFFF) || white.Dark.Background != core.RGB(0) || white.Light.Accent != system[0].light {
		t.Fatalf("white background with system colors = %08X/%08X, accent %08X", white.Light.Background, white.Dark.Background, white.Light.Accent)
	}
	custom := colorTheme(core.OSAndroid, localState{Monet: true, BackgroundMode: backgroundCustom, BackgroundColor: core.RGB(0xD71955)}, system)
	if custom.Light.Background == follows.Light.Background || custom.Light.Accent != system[0].light {
		t.Fatal("a custom background with system colors does not tint the surfaces or loses the system accent")
	}
}
