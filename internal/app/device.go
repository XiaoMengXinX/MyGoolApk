package app

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func physicalDevice(env *core.Env) backend.DeviceProfile {
	hardware := strings.Join(strings.Fields(env.DeviceModel()), " ")
	model := hardware
	if name := appleModelNames[hardware]; name != "" {
		model = name
	}
	version := systemVersion()
	if version == "" && env.OS() == core.OSIOS && env.OSVersion().Major != 0 {
		version = env.OSVersion().String()
	}
	return backend.DeviceProfile{Model: model, HardwareID: hardware, SystemVersion: version}
}

// devicePage edits the identity requests carry: the model fields and the
// two-step confirmation of a new device ID.
func (a *App) devicePage(cx *core.Scope) core.Node {
	// info is the identity as of the last load: X-App-Token is made from the
	// clock, so reading it on every frame would have it change at the frame
	// rate.
	info := core.NewSignalFunc(cx, a.backend.Device(), nil)
	model, hardware := core.NewSignal(cx, info.GetUntracked().Model), core.NewSignal(cx, info.GetUntracked().HardwareID)
	sales, system := core.NewSignal(cx, info.GetUntracked().SalesModel), core.NewSignal(cx, info.GetUntracked().SystemVersion)
	confirm := core.NewSignal(cx, false)
	resetting := core.NewSignal(cx, false)
	reload := func() {
		d := a.backend.Device()
		info.Set(d)
		model.Set(d.Model)
		hardware.Set(d.HardwareID)
		sales.Set(d.SalesModel)
		system.Set(d.SystemVersion)
	}
	save := func() {
		if err := a.backend.SetDeviceProfile(model.GetUntracked(), hardware.GetUntracked(), sales.GetUntracked(), system.GetUntracked()); err != nil {
			a.notice("保存失败：" + err.Error())
			return
		}
		reload()
		a.notice("机型已保存")
	}
	regenerate := func() {
		if err := a.backend.RegenerateDeviceProfile(); err != nil {
			a.notice("保存失败：" + err.Error())
			return
		}
		reload()
		a.notice("已换一个机型，设备 ID 不变")
	}
	resetID := func() {
		if !confirm.GetUntracked() {
			confirm.Set(true)
			return
		}
		confirm.Set(false)
		resetting.Set(true)
		backgroundErr(a, a.backend.ResetDeviceID, func(err error) {
			resetting.Set(false)
			reload()
			if err != nil {
				a.notice("设备 ID 已更换，CDID 申请失败：" + err.Error())
			} else {
				a.notice("设备 ID 已更换")
			}
		})
	}
	value := func(name string, get func(backend.DeviceInfo) string) core.Node {
		return column(core.Style{Padding: core.Symmetric(12, 16), Gap: 2}, "",
			core.Text{Content: name, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)},
			core.Text{ContentFunc: func() string { return get(info.Get()) }, Selectable: core.SelectableOn, Class: "text-on-surface", Style: textStyle(textBody, 400)})
	}
	identifier := func(name string, get func(backend.DeviceInfo) string) core.Node {
		return column(core.Style{Padding: core.Edges{Right: 16, Bottom: 8, Left: 16}}, "",
			row(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween}, "",
				label(name, textSecondary, 400, "text-on-surface-variant"),
				iconAction(&symbols.Copy, "复制 "+name, func() {
					a.cx.SetClipboard(get(info.GetUntracked()))
					a.notice("已复制")
				})),
			core.Text{ContentFunc: func() string { return get(info.Get()) }, Class: "text-on-surface",
				Style: textStyle(textSecondary, 400).Merge(core.Style{FontFamily: core.FontMonospace})})
	}
	field := func(name string, v *core.Signal[string]) core.Node {
		return row(core.Style{Gap: 12, AlignItems: core.AlignCenter}, "",
			core.Text{Content: name, Class: "text-on-surface-variant",
				Style: textStyle(textSecondary, 400).Merge(core.Style{Width: core.Pt(76), FlexShrink: core.NoShrink})},
			core.Input{Value: v.Get, OnChange: v.Set, Label: name, Disabled: resetting.Get, Class: "text-on-surface border-outline",
				Style: fill.Merge(textStyle(textBody, 400)).Merge(core.Style{
					BorderWidth: 1, CornerRadius: 8, Padding: core.Symmetric(0, 12), Height: core.Pt(48),
				})})
	}
	outlined := func(text string, fn func()) core.Node {
		return tap(text, fn, core.Style{Height: core.Pt(40), Padding: core.Symmetric(0, 24), CornerRadius: 20, BorderWidth: 1, AlignSelf: core.AlignStart, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "border-outline",
			label(text, textSecondary, 500, "text-primary"))
	}
	var profile core.Node
	var regenerateAction core.Node = core.Group{}
	if a.usesRealModel {
		profile = listGroup(
			value("机型", func(d backend.DeviceInfo) string { return d.Model }),
			value("硬件标识", func(d backend.DeviceInfo) string { return d.HardwareID }),
			value("系统版本", func(d backend.DeviceInfo) string { return d.SystemVersion }),
		)
	} else {
		profile = listGroup(
			column(core.Style{Gap: 8, Padding: core.Symmetric(12, 16)}, "",
				field("机型", model), field("硬件标识", hardware), field("销售型号", sales), field("系统版本", system),
				row(core.Style{JustifyContent: core.JustifyEnd}, "", filledButton("保存机型", func() bool { return !resetting.Get() }, save))))
		regenerateAction = outlined("重新生成机型", regenerate)
	}
	if cx.Env().OS() == core.OSIOS {
		random := core.NewSignal(cx, a.local.RandomDeviceModel)
		profile = column(core.Style{Gap: 8}, "",
			listGroup(toggleOptionRow("随机机型", "重启后应用", random.Get, nil, func(on bool) {
				random.Set(on)
				a.local.RandomDeviceModel = on
				a.saveLocalState()
			})),
			profile)
	}
	return a.screen(titled("设备信息"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8,
			Width: core.Pct(100), MaxWidth: core.Pt(520), AlignSelf: core.AlignCenter}, "",
			settingsLabel("设备标识"),
			listGroup(
				identifier("设备 ID", func(d backend.DeviceInfo) string { return d.ID }),
				identifier("X-App-Device", func(d backend.DeviceInfo) string { return d.AppDevice }),
				identifier("X-App-Token", func(d backend.DeviceInfo) string { return d.AppToken }),
			),
			settingsLabel("请求机型"),
			profile,
			settingsLabel("重置"),
			column(core.Style{Padding: core.Symmetric(0, 16), Gap: 8}, "",
				regenerateAction,
				core.Dynamic(func(cx *core.Scope) core.Node {
					text := "重新生成设备 ID"
					if confirm.Get() {
						text = "再点一次，确认换成新的设备"
					}
					return outlined(text, resetID)
				}),
				label("登录状态下，新设备 ID 会向酷安设备服务申请 CDID；申请失败时设备保持随机 ID，之后的写操作可能被拒绝。",
					textSecondary, 400, "text-on-surface-variant")),
			bottomSpace(24, true),
		)}})
}
