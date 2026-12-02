package app

import (
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const monetComponent = "monet-palette"

func MonetComponent() nsgo.Option {
	return nsgo.Component(monetComponent, func(*core.NativeContext) core.NativeComponent { return monetView{} })
}

type monetView struct{}

func (monetView) View() any           { return "com.lemonfish.mygoolapk.MonetView" }
func (monetView) SetProp(string, any) {}
func (monetView) Command(string, any) {}
func (monetView) Close()              {}

func (a *App) monetReader() core.Node {
	if a.cx.Env().OS() != core.OSAndroid {
		return core.Group{}
	}
	return core.Native{
		Component: monetComponent, Style: core.Style{Position: core.Absolute, Width: core.Pt(0), Height: core.Pt(0)},
		OnEvent: func(name string, payload any) {
			if name != "onPalette" {
				return
			}
			args, ok := payload.([]any)
			if !ok || len(args) != 1 {
				return
			}
			raw, ok := args[0].(string)
			if !ok {
				return
			}
			a.monetAvailable.Set(true)
			if raw == a.local.MonetPalette {
				return
			}
			roles := monetRoles(raw)
			if roles == nil {
				return
			}
			a.monetPalette = roles
			a.local.MonetPalette = raw
			a.saveLocalState()
			if a.local.Monet {
				a.cx.SetTheme(themeWith(roles))
			}
		},
	}
}

func (a *App) monetSetting() core.Node {
	return core.Show{When: a.monetAvailable.Get, Then: func(cx *core.Scope) core.Node {
		enabled := core.NewSignal(cx, a.local.Monet)
		return listGroup(toggleRow(nil, "跟随系统主题色", enabled.Get, func(on bool) {
			enabled.Set(on)
			a.local.Monet = on
			if on {
				a.cx.SetTheme(themeWith(a.monetPalette))
			} else {
				a.cx.SetTheme(newTheme())
			}
			a.saveLocalState()
		}))
	}}
}

func monetRoles(raw string) []schemeRole {
	// The five palettes and their tonal order match MonetView.
	const (
		accent1 = iota
		accent2
		accent3
		neutral1
		neutral2
	)
	const (
		t100 = iota
		t99
		t95
		t90
		t80
		t70
		t60
		t50
		t40
		t30
		t20
		t10
		t0
		tones
	)
	parts := strings.Split(raw, ",")
	if len(parts) != 5*tones {
		return nil
	}
	var colors [5][tones]core.Color
	for i, value := range parts {
		color, err := strconv.ParseUint(value, 16, 24)
		if err != nil {
			return nil
		}
		colors[i/tones][i%tones] = core.RGB(uint32(color))
	}
	var roles []schemeRole
	add := func(name string, bank, light, dark int) {
		roles = append(roles, schemeRole{name, colors[bank][light], colors[bank][dark]})
	}
	for bank, name := range []string{"primary", "secondary", "tertiary"} {
		add(name, bank, t40, t80)
		add("on-"+name, bank, t100, t20)
		add(name+"-container", bank, t90, t30)
		add("on-"+name+"-container", bank, t10, t90)
	}
	add("inverse-primary", accent1, t80, t40)
	// Android's tonal palettes have fixed stops. Interpolate the intermediate
	// Material 3 surface tones so cards stay distinct from the page background.
	neutral := func(first, second int, mix float32) core.Color {
		return colors[neutral1][second].Faded(mix).Over(colors[neutral1][first])
	}
	lightSurface := neutral(t99, t95, 0.25) // T98
	darkSurface := neutral(t0, t10, 0.6)    // T6
	roles = append(roles,
		schemeRole{"background", lightSurface, darkSurface},
		schemeRole{"surface", lightSurface, darkSurface},
	)
	add("on-background", neutral1, t10, t90)
	add("on-surface", neutral1, t10, t90)
	add("surface-variant", neutral2, t90, t30)
	add("on-surface-variant", neutral2, t30, t80)
	add("outline", neutral2, t50, t60)
	add("outline-variant", neutral2, t80, t30)
	add("inverse-surface", neutral1, t20, t90)
	add("inverse-on-surface", neutral1, t95, t20)
	roles = append(roles,
		schemeRole{"surface-container-lowest", colors[neutral1][t100], neutral(t0, t10, 0.4)},
		schemeRole{"surface-container-low", neutral(t99, t95, 0.75), colors[neutral1][t10]},
		schemeRole{"surface-container", neutral(t95, t90, 0.2), neutral(t10, t20, 0.2)},
		schemeRole{"surface-container-high", neutral(t95, t90, 0.6), neutral(t10, t20, 0.7)},
		schemeRole{"surface-container-highest", colors[neutral1][t90], neutral(t20, t30, 0.2)},
	)
	return roles
}
