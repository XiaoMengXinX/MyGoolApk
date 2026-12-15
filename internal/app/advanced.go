package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
	"app/internal/netconf"
)

const routeAdvancedSettings = "advanced-settings"

// insecureConfirmDelay is how long the warning holds its confirm button
// back, so that it is read before certificate checks go off.
const insecureConfirmDelay = 3 * time.Second

// applyNetwork sends the requests from now on through the saved proxy and
// DNS servers, which passed their parsers when they were saved.
// insecureTLS lives in memory only, so every launch checks certificates.
func applyNetwork(local localState, insecureTLS bool) {
	proxy, _ := netconf.ParseProxy(local.Proxy)
	dns, _ := netconf.ParseDNS(local.DNS)
	scheme := "none"
	if proxy != nil {
		scheme = proxy.Scheme
	}
	diaglog.Infof("network: proxy=%s custom_dns=%t insecure_tls=%t", scheme, len(dns) > 0, insecureTLS)
	netconf.Apply(netconf.Settings{Proxy: proxy, DNS: dns, InsecureTLS: insecureTLS})
}

// networkField is the setting a sheet of the advanced page edits.
type networkField int

const (
	editingNone networkField = iota
	editingProxy
	editingDNS
)

// NSGo reads its monitor option before the root scope has a DataDir.
// Use a device-local marker so startup need not parse the browsing history.
const monitorFile = "performance-monitor"

func PerformanceMonitorEnabled() bool {
	var dir string
	switch runtime.GOOS {
	case "android":
		dir = os.Getenv("NSGO_DATA_DIR")
	case "linux":
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(os.Getenv("HOME"), ".local", "share")
		}
		dir = filepath.Join(base, core.App().ID)
	default:
		base, err := os.UserConfigDir()
		if err != nil {
			return false
		}
		dir = filepath.Join(base, core.App().ID)
	}
	return monitorEnabled(dir)
}

func monitorEnabled(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, monitorFile))
	return err == nil
}

func (a *App) advancedSettingsPage(cx *core.Scope) core.Node {
	proxy, dns := core.NewSignal(cx, a.local.Proxy), core.NewSignal(cx, a.local.DNS)
	monitor := core.NewSignal(cx, monitorEnabled(a.dir))
	editing := core.NewSignal(cx, editingNone)
	warning := core.NewSignal(cx, false)
	valueRow := func(title string, value func() string, field networkField) core.Node {
		return tap(title, func() { editing.Set(field) },
			core.Style{Direction: core.Row, MinHeight: core.Pt(56), Padding: core.Symmetric(10, 16), Gap: 16, AlignItems: core.AlignCenter}, "",
			column(fill.Merge(core.Style{Gap: 2}), "",
				label(title, textBody, 400, "text-on-surface"),
				core.Text{ContentFunc: value, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}),
			icon(&symbols.ChevronRight, 24, "text-on-surface-variant"))
	}
	orDefault := func(v *core.Signal[string], fallback string) func() string {
		return func() string {
			if s := v.Get(); s != "" {
				return s
			}
			return fallback
		}
	}
	return a.screen(titled("高级"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			settingsLabel("网络"),
			listGroup(
				valueRow("代理", orDefault(proxy, "不使用代理"), editingProxy),
				valueRow("DNS", orDefault(dns, "系统 DNS"), editingDNS),
			),
			settingsLabel("调试"),
			listGroup(
				toggleOptionRow("性能面板", "显示实时帧率和性能数据，重启应用后生效。", monitor.Get, nil, func(on bool) {
					path := filepath.Join(a.dir, monitorFile)
					var err error
					if on {
						err = os.WriteFile(path, nil, 0600)
					} else {
						err = os.Remove(path)
					}
					if err != nil {
						a.notice("无法保存性能面板设置")
						return
					}
					monitor.Set(on)
				}),
				toggleOptionRow("关闭证书验证", "仅供抓包调试，重新打开 App 后自动恢复", a.insecureTLS.Get, nil, func(on bool) {
					if on {
						warning.Set(true)
						return
					}
					a.setInsecureTLS(false)
				}),
			),
			bottomSpace(24, true),
		)}},
		sheetFor(editing.Get, editingNone, func(cx *core.Scope, field networkField, open func() bool) core.Node {
			if field == editingProxy {
				return a.networkFieldSheet(cx, "代理", "http://127.0.0.1:8080 或 socks5://127.0.0.1:1080",
					"支持 http、https 和 socks5 代理，只填主机和端口时按 http 代理处理。", proxy,
					func(text string) error {
						_, err := netconf.ParseProxy(text)
						return err
					}, func(text string) { a.local.Proxy = text }, open, func() { editing.Set(editingNone) })
			}
			return a.networkFieldSheet(cx, "DNS", "223.5.5.5, 119.29.29.29",
				"留空使用系统 DNS；系统没有提供 DNS 时使用 223.5.5.5。多个地址用逗号分隔。", dns,
				func(text string) error {
					_, err := netconf.ParseDNS(text)
					return err
				}, func(text string) { a.local.DNS = text }, open, func() { editing.Set(editingNone) })
		}),
		core.Show{When: warning.Get, Then: func(cx *core.Scope) core.Node {
			return a.insecureTLSWarning(cx, func() { warning.Set(false) })
		}})
}

// networkFieldSheet edits one network setting, saving it once check
// accepts it.
func (a *App) networkFieldSheet(cx *core.Scope, title, placeholder, hint string, value *core.Signal[string],
	check func(string) error, store func(string), open func() bool, close func()) core.Node {
	text := core.NewSignal(cx, value.GetUntracked())
	errText := core.NewSignal(cx, "")
	edit := func(v string) {
		text.Set(v)
		errText.Set("")
	}
	// The field's keyboard would stay up over the page after the sheet goes.
	dismiss := func() {
		cx.DismissKeyboard()
		close()
	}
	save := func() {
		v := strings.TrimSpace(text.GetUntracked())
		if err := check(v); err != nil {
			errText.Set(err.Error())
			return
		}
		value.Set(v)
		store(v)
		a.saveLocalState()
		applyNetwork(a.local, a.insecureTLS.GetUntracked())
		dismiss()
	}
	return a.bottomSheet(open, dismiss,
		label(title, textTitle, 500, "text-on-surface"),
		sheetTextField(cx, core.Input{
			Label: title, Placeholder: placeholder, Value: text.Get, OnChange: edit,
			OnSubmit: func(string) { save() },
			Class:    "bg-surface-container-high text-on-surface",
			Style:    textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(8, 12), CornerRadius: 12}),
		}),
		core.Dynamic(func(*core.Scope) core.Node {
			if e := errText.Get(); e != "" {
				return core.Text{Content: e, Style: textStyle(textSecondary, 400), Class: "text-error"}
			}
			return core.Text{Content: hint, Style: textStyle(textSecondary, 400), Class: "text-on-surface-variant"}
		}),
		row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "",
			textButton("恢复默认", func() { edit("") }), spacer,
			textButton("取消", dismiss), filledButton("保存", func() bool { return true }, save)),
	)
}

// insecureTLSWarning asks before certificate checks go off; its confirm
// button waits insecureConfirmDelay.
func (a *App) insecureTLSWarning(cx *core.Scope, close func()) core.Node {
	seconds := int(insecureConfirmDelay / time.Second)
	left := core.NewSignal(cx, seconds)
	for i := 1; i <= seconds; i++ {
		cx.AfterFunc(time.Duration(i)*time.Second, func() { left.Set(seconds - i) })
	}
	confirm := func() {
		a.setInsecureTLS(true)
		close()
	}
	return a.sheetDialog(cx, func() bool { return true }, close, nil, "bg-surface-container-high", dialogPadding,
		label("关闭证书验证？", textTitle, 500, "text-on-surface"),
		core.Text{Content: "关闭后，App 不再检查服务器证书，同一网络中的任何人都可能截获你的登录凭据和浏览内容。只在用自己的设备抓包调试时开启。重新打开 App 后会自动恢复验证。",
			Style: textStyle(textBody, 400), Class: "text-on-surface-variant"},
		row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", spacer,
			textButton("取消", close),
			filledButtonFunc(func() string {
				if n := left.Get(); n > 0 {
					return "关闭验证（" + strconv.Itoa(n) + "）"
				}
				return "关闭验证"
			}, func() bool { return left.Get() <= 0 }, confirm)),
	)
}

func (a *App) setInsecureTLS(on bool) {
	a.insecureTLS.Set(on)
	applyNetwork(a.local, on)
}
