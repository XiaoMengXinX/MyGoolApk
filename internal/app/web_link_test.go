package app

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSiteAppLinkKeepsTheWebPage(t *testing.T) {
	app := start(t, newFakeBackend())
	app.OpenLinks("coolapk://m.coolapk.com/mp/feedLotto/detail/?id=55")
	settle(app)
	web := app.Find("id:site-web")
	ev := nsgotest.Event{Kind: nsgotest.EventMessage, ID: web.ID, MainFrame: true,
		Text: "app-link:coolmarket://www.coolapk.com/feed/123", Origin: "https://coolapk.com.example.test"}
	app.Report(ev)
	if shows(app, "text:帖子 123") {
		t.Fatal("an unrelated website opened a native page")
	}
	ev.Origin = "https://www.coolapk.com"
	app.Report(ev)
	settle(app)
	if !shows(app, "text:帖子 123") {
		t.Fatal("the website's app link did not open its post")
	}
	app.Back()
	settle(app)
	if got := app.Find("id:site-web"); got.ID != web.ID {
		t.Fatal("back did not return to the same WebView")
	}

	app.Report(nsgotest.Event{Kind: nsgotest.EventError, ID: web.ID, Text: "unsupported URL",
		Navigation: &core.WebNavigation{URL: "coolmarket://feed/456"}})
	settle(app)
	if !shows(app, "text:帖子 456") {
		t.Fatal("an unsupported-scheme navigation did not open its post")
	}
}

func TestSystemCoolapkWebLinkOpensInApp(t *testing.T) {
	app := start(t, newFakeBackend())
	app.OpenLinks("https://www.coolapk.com/feed/123")
	settle(app)
	if !shows(app, "text:帖子 123") {
		t.Fatal("a system link did not open its native post")
	}
	app.Back()
	settle(app)

	const url = "https://m.coolapk.com/mp/productSelector/configSearch"
	app.OpenLinks(url)
	settle(app)
	if got := app.Find("id:site-web").Web.Source.Src; got != url {
		t.Fatalf("system web link opened %q, want %q", got, url)
	}
}
