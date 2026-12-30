package app

import (
	"testing"
	"time"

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

func TestDrawingWriterKeepsTheTopicAndWebPage(t *testing.T) {
	b := newFakeBackend()
	b.uid = "9"
	app := start(t, b)
	app.OpenLinks("https://m.coolapk.com/mp/feedLotto/detail/?id=55&noMenu=1")
	settle(app)
	web := app.Find("id:site-web")
	app.Report(nsgotest.Event{
		Kind: nsgotest.EventMessage, ID: web.ID, MainFrame: true,
		Origin: "https://m.coolapk.com",
		Text:   "app-link:https://www.coolapk.com/feed/writer?type=feed&targetType=topic&tag=%E6%AF%8F%E6%97%A5%E4%B8%80%E5%82%AC%E5%B0%8F%E7%B1%B318%E5%8F%91%E5%B8%83&message=%23%E6%AF%8F%E6%97%A5%E4%B8%80%E5%82%AC%E5%B0%8F%E7%B1%B318%E5%8F%91%E5%B8%83%23",
	})
	settle(app)
	if got := app.Find("text:#每日一催小米18发布#").Text; got != "#每日一催小米18发布# " {
		t.Fatalf("composer text = %q", got)
	}
	app.Back()
	settle(app)
	if got := app.Find("id:site-web"); got.ID != web.ID {
		t.Fatal("back did not return to the drawing")
	}
}

func TestSystemCoolapkWebLinkOpensInApp(t *testing.T) {
	app := start(t, newFakeBackend())
	for _, link := range []string{"https://www.coolapk.com/feed/123", "https://www.coolapk1s.com/feed/123"} {
		app.OpenLinks(link)
		settle(app)
		if !shows(app, "text:帖子 123") {
			t.Fatalf("system link %q did not open its native post", link)
		}
		app.Back()
		settle(app)
	}

	const url = "https://m.coolapk.com/mp/productSelector/configSearch"
	app.OpenLinks(url)
	settle(app)
	if got := app.Find("id:site-web").Web.Source.Src; got != url {
		t.Fatalf("system web link opened %q, want %q", got, url)
	}
}

func TestSiteExternalLinksOpenInBrowser(t *testing.T) {
	app := start(t, newFakeBackend())
	const site = "https://m.coolapk.com/mp/do?c=help&m=list"
	const link = "https://example.org/article"
	app.OpenLinks(site)
	web := app.WaitFor("id:site-web", time.Second)
	msg := nsgotest.Event{Kind: nsgotest.EventMessage, ID: web.ID, MainFrame: true,
		Text: "external-link:" + link, Origin: "https://coolapk.com.example.org"}
	app.Report(msg)
	if len(app.OpenedURLs) != 0 {
		t.Fatalf("untrusted page opened %v", app.OpenedURLs)
	}
	msg.Origin = "https://m.coolapk.com"
	app.Report(msg)
	if len(app.OpenedURLs) != 1 || app.OpenedURLs[0] != link {
		t.Fatalf("link did not open in the browser: %v", app.OpenedURLs)
	}

	const direct = "https://example.org/direct"
	app.Report(nsgotest.Event{Kind: nsgotest.EventLoadStart, ID: web.ID,
		Navigation: &core.WebNavigation{URL: direct, Loading: true}})
	app.Report(nsgotest.Event{Kind: nsgotest.EventLoad, ID: web.ID,
		Navigation: &core.WebNavigation{URL: direct}})
	if len(app.OpenedURLs) != 2 || app.OpenedURLs[1] != direct {
		t.Fatalf("direct navigation did not open the browser exactly once: %v", app.OpenedURLs)
	}

	const redirect = "https://example.org/redirect"
	app.Report(nsgotest.Event{Kind: nsgotest.EventLoadStart, ID: web.ID,
		Navigation: &core.WebNavigation{URL: site, Loading: true}})
	app.Report(nsgotest.Event{Kind: nsgotest.EventLoad, ID: web.ID,
		Navigation: &core.WebNavigation{URL: redirect, CanGoBack: true}})
	if len(app.OpenedURLs) != 3 || app.OpenedURLs[2] != redirect {
		t.Fatalf("server redirect did not open the browser: %v", app.OpenedURLs)
	}
	if got := app.Find("id:site-web"); got.ID != web.ID || got.Web.Source.Src != site {
		t.Fatal("the original site view was replaced")
	}
}

func TestAccountAppealShowsItsTitleBeforeTheWebsiteLoads(t *testing.T) {
	app := start(t, newFakeBackend())
	const (
		appeal = "https://m.coolapk.com/mp/do?c=complaint"
		help   = "https://m.coolapk.com/mp/do?c=help&m=list"
	)
	app.OpenLinks(appeal)
	app.WaitFor("text:/^账号申诉$/", time.Second)
	app.Back()
	app.WaitForGone("id:site-web", time.Second)

	app.OpenLinks(help)
	web := app.WaitFor("id:site-web", time.Second)
	app.Report(nsgotest.Event{Kind: nsgotest.EventLoad, ID: web.ID,
		Navigation: &core.WebNavigation{URL: help, Title: "帮助与反馈"}})
	app.Find("text:/^帮助与反馈$/")
	app.Report(nsgotest.Event{Kind: nsgotest.EventLoadStart, ID: web.ID,
		Navigation: &core.WebNavigation{URL: appeal, Loading: true}})
	app.Find("text:/^账号申诉$/")
	app.Report(nsgotest.Event{Kind: nsgotest.EventLoad, ID: web.ID,
		Navigation: &core.WebNavigation{URL: help, Title: "帮助与反馈"}})
	app.Find("text:/^帮助与反馈$/")
}
