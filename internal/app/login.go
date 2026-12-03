package app

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"

	"app/internal/diaglog"
	"app/internal/telemetry"
)

// Signing in works the way the Coolapk app does: its login page in a web
// view that identifies as the app, whose uid, username and token cookies
// become the session once the page sets them.
const loginPoll = time.Second

// openLogin clears the cookies of an earlier attempt, which would read as
// this one's success, and shows the login page.
func (a *App) openLogin() {
	if a.loginOpening {
		return
	}
	a.loginOpening = true
	a.cx.ClearWebsiteData(func(err error) {
		a.loginOpening = false
		if err != nil {
			diaglog.Warnf("login: clear website data: %v", err)
			a.notice("无法打开登录页：" + err.Error())
			return
		}
		a.push(routeLogin, "")
	})
}

// loginPage is the web view of the login page. It looks for the session's
// cookies after each page and every second, as some steps finish in the
// page's scripts without a navigation.
func (a *App) loginPage(cx *core.Scope) core.Node {
	// importing is true while the session found in the cookies is verified.
	importing := core.NewSignal(cx, false)
	checking, failed := false, false
	errText := core.NewSignal(cx, "")
	closed := false
	attempt := a.telemetry.begin(telemetry.Login)
	cx.Cleanup(func() {
		closed = true
		attempt.Finish(telemetry.Canceled)
	})

	check := func() {
		if checking || failed || closed {
			return
		}
		checking = true
		cx.WebCookies(core.WebCookieFilter{URL: "https://account.coolapk.com/"}, func(cookies []core.WebCookie, err error) {
			values := make(map[string]string)
			for _, ck := range cookies {
				if v, uerr := url.QueryUnescape(ck.Value); uerr == nil {
					values[ck.Name] = v
				}
			}
			uid, token := values["uid"], values["token"]
			if err != nil || uid == "" || token == "" {
				checking = false
				return
			}
			importing.Set(true)
			go func() {
				err := a.backend.ImportSession(context.Background(), uid, values["username"], token)
				cx.Post(func() {
					attempt.Finish(operationResult(err))
					importing.Set(false)
					if err != nil {
						diaglog.Warnf("login: import session: %v", err)
						checking, failed = false, true
						errText.Set("登录失败：" + err.Error())
						return
					}
					// The page is leaving: checking stays set, so the cookies
					// are not imported again while it slides out.
					a.resetAccount()
					a.loadAccount()
					a.home.GetUntracked().reload(tabFollow, tabHeadline)
					a.nav.Pop()
				})
			}()
		})
	}
	var poll func()
	poll = func() {
		cx.AfterFunc(loginPoll, func() {
			if closed {
				return
			}
			check()
			poll()
		})
	}
	poll()

	banner := core.Dynamic(func(cx *core.Scope) core.Node {
		if errText.Get() == "" {
			return core.Group{}
		}
		return errorBanner(errText.Get(), func() {
			attempt = a.telemetry.begin(telemetry.Login)
			errText.Set("")
			failed = false
		}, func() { errText.Set("") })
	})
	progress := core.Dynamic(func(cx *core.Scope) core.Node {
		if !importing.Get() {
			return core.Group{}
		}
		// Laid over the page: a row of its own would resize the web view.
		return core.View{Class: "bg-primary", Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Height: core.Pt(3)}}
	})
	ua, suffix := loginWebViewAgent(cx.Env().Desktop(), a.backend.UserAgent())
	return a.screen(titled("登录酷安"), nil,
		column(fill, "", banner, core.WebView{
			Source:          core.WebSource{Src: coolapk.LoginURL},
			UserAgent:       ua,
			UserAgentSuffix: suffix,
			OnLoad: func(n core.WebNavigation) {
				diaglog.Debugf("login: loaded %s", diaglog.URL(n.URL))
				check()
			},
			OnError: func(err error) { diaglog.Warnf("login: web view: %v", err) },
			Style:   fill,
		}, progress))
}

// loginWebViewAgent chooses the login WebView's user agent. Desktop keeps the
// platform's desktop user agent with Coolapk's client tag appended so mouse
// interactions such as slider CAPTCHAs do not switch to touch-only mode.
func loginWebViewAgent(desktop bool, backendUA string) (userAgent, suffix string) {
	if !desktop {
		return backendUA, ""
	}
	for _, token := range []string{"+iCoolMarket/", "+CoolMarket/"} {
		if i := strings.Index(backendUA, token); i >= 0 {
			appTag := strings.Fields(backendUA[i:])[0]
			return "", "Version/18.7 Safari/605.1.15 " + appTag
		}
	}
	return "", "Version/18.7 Safari/605.1.15"
}
