package app

import (
	"net/url"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeProfileQR = "profile-qr"
const routeQRScanner = "qr-scanner"

func profileLink(uid string) string { return "https://www.coolapk.com/u/" + url.PathEscape(uid) }

func (a *App) profileQRPage(cx *core.Scope, uid string) core.Node {
	link := profileLink(uid)
	src, err := qrCodePNG(link)
	if err != nil {
		diaglog.Warnf("profile qr: generate code: %v", err)
		return a.screen(titled("二维码名片"), nil, statusBlock("无法生成二维码", "", "", nil))
	}
	save := func() {
		done := func(saved bool, _ string, err error) {
			if err != nil {
				diaglog.Warnf("profile qr: save failed: %v", err)
				a.notice("保存二维码失败")
			} else if saved {
				a.notice("二维码已保存")
			}
		}
		const name = "MyGoolApk-二维码名片.png"
		if cx.Env().OS() == core.OSIOS || cx.Env().OS() == core.OSAndroid {
			cx.SavePhoto(core.PhotoSaveOptions{Name: name, MIME: "image/png", Data: src}, done)
		} else {
			cx.SaveFile(core.SaveOptions{Name: name, MIME: "image/png", Data: src}, done)
		}
	}
	return a.screen(titled("二维码名片"), nil,
		core.Scroll{Style: fill, Children: []core.Node{
			column(core.Style{AlignItems: core.AlignCenter, Padding: core.All(24), Gap: 16}, "",
				a.accountAvatar(cx, 64),
				core.Text{ContentFunc: func() string { return a.account.profile.Get().Author.Name }, MaxLines: 1,
					Class: "text-on-surface", Style: textStyle(textTitle, 500)},
				core.Image{Source: core.ImageSource{Data: src}, ResizeMode: core.Contain,
					Style: core.Style{Width: core.Pt(248), Height: core.Pt(248), MaxWidth: core.Pct(100)}},
				row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
					textButton("复制链接", func() { cx.SetClipboard(link); a.notice("链接已复制") }),
					tonalButton("保存二维码", save))),
		}})
}

func (a *App) scannerPage(cx *core.Scope) core.Node {
	const title = "扫一扫"
	pop := a.nav.popCurrent()
	scanner := func(cx *core.Scope, close func()) core.Node {
		return qrScanner(cx, title, close, func(text string) error {
			text = strings.TrimSpace(text)
			close()
			if target := resolveAppLink(text); target != (backend.LinkTarget{}) {
				a.cx.Run(func() { a.openAppLink(target) })
				return nil
			}
			actions := []core.AlertAction{{Label: "关闭", Role: core.AlertCancel}, {Label: "复制"}}
			if link, err := url.Parse(text); err == nil && link.User == nil && link.Hostname() != "" &&
				(link.Scheme == "https" || link.Scheme == "http") {
				actions = append(actions, core.AlertAction{Label: "打开链接"})
			}
			a.cx.ShowAlert(core.AlertConfig{Title: "扫码结果", Message: truncateRunes(text, 240), Actions: actions, Cancelable: true},
				func(choice int) {
					switch choice {
					case 1:
						a.cx.SetClipboard(text)
						a.notice("已复制")
					case 2:
						a.openWeb(text)
					}
				})
			return nil
		})
	}
	if a.nav.native() {
		return scanner(cx, pop)
	}
	open := core.NewSignal(cx, true)
	close := func() {
		open.Set(false)
		pop()
	}
	return column(fill, "bg-background", core.Show{When: open.Get, Then: func(cx *core.Scope) core.Node {
		return a.scannerModal(title, core.ModalNone, close, scanner(cx, close))
	}})
}
