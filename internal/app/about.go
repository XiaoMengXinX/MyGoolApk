package app

import (
	"fmt"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/updater"

	"app/internal/telemetry"
)

const routeAbout = "about"
const projectURL = "https://github.com/XiaoMengXinX/MyGoolApk"

var (
	buildVariant   = "Debug"
	buildTimestamp string
)

func (a *App) aboutPage(cx *core.Scope) core.Node {
	info := core.App()
	build := displayBuild(cx)
	compiledAt := ""
	if t, err := time.Parse(time.RFC3339, buildTimestamp); err == nil {
		compiledAt = t.Local().Format("2006-01-02 15:04:05 -0700")
	}
	field := func(name, value string) core.Node {
		if value == "" {
			value = "未记录"
		}
		return row(core.Style{Gap: 12, AlignItems: core.AlignCenter}, "",
			label(name, textSecondary, 400, "text-on-surface-variant"),
			core.Text{Content: value, Class: "text-on-surface",
				Style: fill.Merge(textStyle(textSecondary, 400)).Merge(core.Style{TextAlign: core.TextAlignEnd})})
	}
	return a.screen(titled("关于"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(column(core.Style{Padding: core.All(16), Gap: 8}, "",
				core.Text{Content: "MyGoolApk", Class: "text-on-surface",
					Style: textStyle(textTitle, 500).Merge(core.Style{TextAlign: core.TextAlignCenter})},
				field("版本", info.Version),
				field("Build", build),
				field("构建类型", buildVariant),
				field("编译时间", compiledAt))),
			listGroup(listItem(&symbols.Link, "GitHub 仓库", icon(&symbols.OpenInNew, 20, "text-on-surface-variant"), func() {
				a.openWeb(projectURL)
			})),
			a.updateItem(cx),
			listGroup(listItem(&symbols.BugReport, "诊断与反馈", icon(&symbols.ChevronRight, 24, "text-on-surface-variant"), func() {
				a.push(routeDiagnostics, "")
			})),
			bottomSpace(24, true),
		)}})
}

// displayBuild is the build number the platform shows for this install.
func displayBuild(cx *core.Scope) string {
	info := core.App()
	if cx.Env().OS() == core.OSAndroid && info.Build != "" && info.Build == info.Version {
		return strconv.Itoa(apk.VersionCode(info.Version))
	}
	return info.Build
}

// updateItem exposes the framework's updater on platforms that use our appcasts.
func (a *App) updateItem(cx *core.Scope) core.Node {
	switch cx.Env().OS() {
	case core.OSAndroid, core.OSMacOS, core.OSWindows:
	default:
		return core.Group{}
	}
	progress := core.Dynamic(func(cx *core.Scope) core.Node {
		s := updater.Status(cx)
		switch s.Phase {
		case updater.PhaseDownloading:
			return label(fmt.Sprintf("下载中 %d%%", int(s.Fraction()*100)), textSecondary, 400, "text-on-surface-variant")
		case updater.PhaseInstalling:
			return label("正在安装", textSecondary, 400, "text-on-surface-variant")
		}
		return core.Group{}
	})
	automatic := core.Dynamic(func(cx *core.Scope) core.Node {
		capability := updater.CapabilityOf(cx)
		if capability.Managed != updater.ManagedSelf && capability.Managed != updater.ManagedPage {
			return core.Group{}
		}
		return toggleRow(nil, "自动检查更新", func() bool { return updater.Status(cx).AutomaticChecks }, func(on bool) {
			updater.SetAutomaticChecks(cx, on)
		})
	})
	return listGroup(automatic,
		listItem(&symbols.Download, "检查更新", progress, func() {
			a.telemetry.record(telemetry.UpdateCheck, telemetry.Requested)
			updater.Check(cx)
		}))
}
