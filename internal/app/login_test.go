package app

import (
	"strings"
	"testing"
	"time"

	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestLoginWebViewAgent(t *testing.T) {
	iosUA := "Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 (#Build; Apple; iPhone15,4; iPhone 15; iOS_26.7; 26.7) +iCoolMarket/16.7.4-2611191"

	ua, suffix := loginWebViewAgent(false, iosUA)
	if ua != iosUA || suffix != "" {
		t.Fatalf("mobile = (%q, %q), want (%q, \"\")", ua, suffix, iosUA)
	}

	ua, suffix = loginWebViewAgent(true, iosUA)
	if ua != "" {
		t.Fatalf("desktop userAgent = %q, want empty so platform desktop UA is kept", ua)
	}
	if strings.Contains(suffix, "iPhone") || strings.Contains(suffix, "Mobile") {
		t.Fatalf("desktop suffix %q must not advertise iPhone/Mobile", suffix)
	}
	if !strings.Contains(suffix, "+iCoolMarket/16.7.4-2611191") {
		t.Fatalf("desktop suffix %q missing Coolapk client tag", suffix)
	}
}

func TestWindowsAccountWebDataRemovesCoolapkCookies(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.Group{}
	}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	app.WebCookies = []core.WebCookie{
		{Name: "token", Value: "test", Domain: ".coolapk.com", Path: "/", Secure: true, HTTPOnly: true},
		{Name: "uid", Value: "1", Domain: "account.coolapk.com", Path: "/login"},
		{Name: "other", Value: "test", Domain: "example.com"},
	}
	var done bool
	var err error
	app.Post(func() { clearAccountWebData(scope, func(e error) { done, err = true, e }) })
	app.Settle()
	if !done || err != nil {
		t.Fatalf("clearing Coolapk cookies completed=%v err=%v", done, err)
	}
	if len(app.WebCookies) != 1 || app.WebCookies[0].Domain != "example.com" {
		t.Fatal("expected to retain only the non-Coolapk cookie")
	}
}

func TestLoginRetriesFailedNavigation(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	app.Press("role:button 登录")
	const selector = "id:login-web"
	app.WaitFor(selector, time.Second)
	app.EndWebProcess(selector)
	app.Navigate(selector, core.WebNavigation{URL: coolapk.LoginURL})
	if shows(app, "text:加载失败") {
		t.Fatal("automatic recovery left the login page covered")
	}
	app.EndWebProcess(selector)
	app.EndWebProcess(selector)
	app.Press("role:button 重试")
	commands := app.Find(selector).WebCommands
	if len(commands) != 1 || commands[0].Command != nsgotest.WebLoad || commands[0].Data.(*core.WebSource).Src != coolapk.LoginURL {
		t.Fatalf("retry did not reload the login page: %+v", commands)
	}
	if shows(app, "text:加载失败") {
		t.Fatal("retry left the login page covered")
	}
}
