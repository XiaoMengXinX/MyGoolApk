package app

import (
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

// WebView2 can time out clearing the entire profile. Login and account
// changes only need the Coolapk session cookies removed.
func clearAccountWebData(cx *core.Scope, done func(error)) {
	cx.Run(func() {
		if cx.Env().OS() != core.OSWindows {
			cx.ClearWebsiteData(done)
			return
		}
		cx.WebCookies(core.WebCookieFilter{Domain: "coolapk.com"}, func(cookies []core.WebCookie, err error) {
			if err != nil {
				done(err)
				return
			}
			for i := range cookies {
				cookies[i].Value = ""
				cookies[i].Expires = time.Unix(1, 0)
			}
			cx.SetWebCookies(cookies, done)
		})
	})
}

// openLogin clears the cookies of an earlier attempt, which would read as
// this one's success, and shows the login page.
func (a *App) openLogin() {
	if a.sessionBusy.GetUntracked() || a.nav.currentRoute().kind == routeLogin {
		return
	}
	a.sessionBusy.Set(true)
	clearAccountWebData(a.cx, func(err error) {
		a.sessionBusy.Set(false)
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
	loginContext := cx.Context()
	cx.Cleanup(func() {
		closed = true
		attempt.Finish(telemetry.Canceled)
		a.cx.Post(func() {
			// A canceled web login may have written cookies for the account
			// the user tried to add.
			if a.nav.currentRoute().kind != routeLogin {
				clearAccountWebData(a.cx, func(err error) {
					if err != nil {
						diaglog.Warnf("login: clear abandoned website data: %v", err)
					}
				})
			}
		})
	})

	check := func() {
		if checking || failed || closed || a.sessionBusy.GetUntracked() {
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
			if closed || a.sessionBusy.GetUntracked() {
				checking = false
				return
			}
			a.sessionBusy.Set(true)
			importing.Set(true)
			go func() {
				next, err := a.backend.ImportSession(loginContext, uid, values["username"], token)
				a.cx.Post(func() {
					attempt.Finish(operationResult(err))
					if err != nil {
						a.sessionBusy.Set(false)
						if closed {
							return
						}
						importing.Set(false)
						diaglog.Warnf("login: import session: %v", err)
						checking, failed = false, true
						errText.Set("登录失败：" + err.Error())
						return
					}
					diaglog.Infof("login: account activated")
					a.activateAccount(next, false, "")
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
	var web core.Ref
	loadError := core.NewSignal(cx, "")
	ua, suffix := loginWebViewAgent(cx.Env().Desktop(), a.backend.UserAgent())
	return a.screen(titled("登录酷安"), nil,
		column(fill, "", banner, core.WebView{
			Ref: &web, TestID: "login-web",
			Source:          core.WebSource{Src: coolapk.LoginURL},
			UserAgent:       ua,
			UserAgentSuffix: suffix,
			// Android can finish loading its own error page after a failed navigation.
			OnLoadStart: func(core.WebNavigation) { loadError.Set("") },
			OnLoad: func(n core.WebNavigation) {
				diaglog.Debugf("login: loaded %s", diaglog.URL(n.URL))
				check()
			},
			OnError: func(err error) {
				diaglog.Warnf("login: web view: %v", err)
				loadError.Set("登录页无法打开，请重试。")
			},
			Style: fill,
		}, webRetry(loadError, &web, coolapk.LoginURL), progress))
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
