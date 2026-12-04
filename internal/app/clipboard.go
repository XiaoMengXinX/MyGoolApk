package app

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

var clipboardURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s\p{Z}<>"“”‘’《》【】，。；！？]+`)

func firstClipboardLink(text string) (string, backend.LinkTarget) {
	for _, match := range clipboardURL.FindAllString(text, -1) {
		raw := strings.TrimRight(match, ".,;!?)）]}")
		u, err := url.Parse(raw)
		if err != nil || u.User != nil {
			continue
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			continue
		}
		host := u.Hostname()
		if !strings.EqualFold(host, "www.coolapk.com") && !strings.EqualFold(host, "www.coolapk1s.com") {
			continue
		}
		if target := resolveAppLink(raw); target != (backend.LinkTarget{}) {
			return raw, target
		}
	}
	return "", backend.LinkTarget{}
}

func (a *App) handleIncomingLinks(cx *core.Scope, first bool) {
	foreground := 1
	var checkedForeground, systemLinkForeground int
	cx.OnOpenLinks(func(links []string) {
		for _, raw := range links {
			if target := resolveAppLink(raw); target != (backend.LinkTarget{}) {
				systemLinkForeground = foreground
				a.openAppLink(target)
			}
		}
	})

	env := cx.Env()
	skipStartupRead := !first || env.OS() == core.OSIOS
	var lastClipboardLink backend.LinkTarget
	promptOpen := false
	cx.Effect(func() {
		switch env.Lifecycle() {
		case core.LifecycleBackground:
			foreground++
			return
		case core.LifecycleInactive:
			return
		}
		if checkedForeground == foreground {
			return
		}
		firstForeground := checkedForeground == 0
		checkedForeground = foreground
		// iOS can ask for paste permission before the first UI batch finishes.
		if firstForeground && skipStartupRead {
			return
		}
		if !a.local.OpenClipboardLink || systemLinkForeground == foreground || promptOpen {
			return
		}
		readForeground := foreground
		cx.ReadClipboard(func(text string) {
			if readForeground != foreground || systemLinkForeground == readForeground {
				return
			}
			raw, target := firstClipboardLink(text)
			if raw == "" || target == lastClipboardLink {
				return
			}
			lastClipboardLink = target
			promptOpen = true
			cx.ShowAlert(core.AlertConfig{
				Title: "打开剪贴板里的酷安链接？", Message: raw, Cancelable: true,
				Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "打开"}},
			}, func(choice int) {
				promptOpen = false
				if choice == 1 && systemLinkForeground < readForeground {
					a.openAppLink(target)
				}
			})
		})
	})
}
