package app

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// Routes are pages pushed over the tabs: kind names the page and id what it
// shows.
const (
	routeFeed         = "feed"
	routeEvent        = "event"
	routeUser         = "user"
	routeUserInfo     = "user-info"
	routeFollows      = "follows" // the accounts a user follows, by uid
	routeFans         = "fans"
	routeTopic        = "topic"
	routeTopicRatings = "topic-ratings"
	routeRatingData   = "rating-data"
	routeLogin        = "login"
	routeWeb          = "web" // a page of the site shown in the app, by base64url of "title\x00url"
	routeSearch       = "search"
	routeUserSearch   = "user-search"
	routeTopicSearch  = "topic-search"
	routeMessages     = "messages"
	routeNotices      = "notices" // a list of the message center, by its entry
	routeChat         = "chat"    // a private-message thread, by base64url of "ukey\x00uid\x00name"
	routeHistory      = "history"
	routeSettings     = "settings"
)

func (a *App) push(kind, id string) { a.nav.Push(route{kind: kind, id: id}) }

// openFeed shows a post, starting from what its card already shows. The card
// of a comment opens the post at the comment.
func (a *App) openFeed(f backend.Feed) { a.pushFeed(f, false) }

// openFeedComments shows a post at its comments.
func (a *App) openFeedComments(f backend.Feed) { a.pushFeed(f, true) }

// openFeedReply shows a post at one of its comments, as a notice's link does.
func (a *App) openFeedReply(f backend.Feed, replyID string) { a.pushFeedAt(f, true, replyID) }

func (a *App) pushFeed(f backend.Feed, comments bool) {
	a.pushFeedAt(f, comments || f.ReplyID != "", f.ReplyID)
}

func (a *App) pushFeedAt(f backend.Feed, comments bool, replyID string) {
	if f.ID == "" {
		return
	}
	if f.Author.ID != "" && f.Kind != backend.PostComment {
		a.seeds[f.ID] = f
	}
	a.nav.Push(route{kind: routeFeed, id: f.ID, comments: comments, replyID: replyID})
}

func (a *App) openUser(u backend.Author) {
	if u.ID != "" {
		a.push(routeUser, u.ID)
	}
}

func (a *App) openSearch() { a.push(routeSearch, "") }

// searchFor shows the results of a keyword.
func (a *App) searchFor(keyword string) { a.push(routeSearch, keyword) }

func (a *App) openHistory()  { a.push(routeHistory, "") }
func (a *App) openSettings() { a.push(routeSettings, "") }

// showsInApp reports whether raw is a page of the site itself, which the
// app shows in a web view as the official client does.
func showsInApp(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && backend.IsCoolapkHost(u.Hostname())
}

func externalWebPage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") && !backend.IsCoolapkHost(u.Hostname())
}

// openWebPage shows a page of the site in the app, under title, or under the
// page's own title without one.
func (a *App) openWebPage(title, raw string) {
	a.push(routeWeb, base64.RawURLEncoding.EncodeToString([]byte(title+"\x00"+raw)))
}

func (a *App) withWebSession(cx *core.Scope, host string, open func()) {
	header := a.backend.SessionCookie()
	if header == "" {
		a.openLogin()
		return
	}
	session, err := http.ParseCookie(header)
	if err != nil {
		diaglog.Warnf("web view: could not parse session cookies")
		a.notice("无法同步网页登录状态")
		return
	}
	cookies := make([]core.WebCookie, 0, len(session))
	for _, cookie := range session {
		cookies = append(cookies, core.WebCookie{
			Name: cookie.Name, Value: cookie.Value, Domain: host, Secure: true, HTTPOnly: true, Path: "/",
		})
	}
	cx.SetWebCookies(cookies, func(err error) {
		if err != nil {
			diaglog.Warnf("web view: could not set session cookies for %s", host)
			a.notice("无法同步网页登录状态")
			return
		}
		open()
	})
}

const accountAppealTitle = "账号申诉"

func isAccountAppealURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() == "m.coolapk.com" &&
		strings.TrimSuffix(u.Path, "/") == "/mp/do" && u.Query().Get("c") == "complaint"
}

// webPage is a page of the site in a web view that identifies as the app.
func (a *App) webPage(cx *core.Scope, param string) core.Node {
	raw, _ := base64.RawURLEncoding.DecodeString(param)
	named, src, _ := strings.Cut(string(raw), "\x00")
	title := core.NewSignal(cx, named)
	updateTitle := func(n core.WebNavigation) {
		switch {
		case isAccountAppealURL(n.URL):
			title.Set(accountAppealTitle)
		case named != "":
			title.Set(named)
		case !n.Loading && n.Title != "":
			title.Set(n.Title)
		}
	}
	updateTitle(core.WebNavigation{URL: src})
	body, back := a.siteContent(cx, src, updateTitle, nil, nil, nil)
	return a.screenBack(func() {
		if !back() {
			a.nav.Pop()
		}
	}, title.Get, nil, body)
}

// siteContent is shared by standalone site pages and web tabs inside a topic.
func (a *App) siteContent(cx *core.Scope, src string, onNavigate func(core.WebNavigation), active func() bool,
	loaded func(string, *core.Ref), headerScroll func(string)) (core.Node, func() bool) {
	loading := core.NewSignal(cx, true)
	failed := core.NewSignal(cx, "")
	canGoBack := core.NewSignal(cx, false)
	var web core.Ref
	depth := a.nav.Depth()
	visible := func() bool {
		return a.nav.Depth() == depth && (active == nil || active())
	}
	// Back leaves the pages the view went on to before it leaves the view,
	// unless a page it opened covers it: that page takes back.
	back := onBackWhen(cx, func() bool { return canGoBack.Get() && visible() }, web.GoBack)
	// A link to a post, a product or another page the app has opens there,
	// as in the official client, and the view stays on its page.
	native := func(n core.WebNavigation) (backend.LinkTarget, bool) {
		t := backend.ResolveLink(n.URL)
		return t, n.URL != src && t.Kind != backend.LinkExternal && (t.Kind != backend.LinkDrawing || active != nil)
	}
	var handedOff string
	handoff := func(raw string) {
		loading.Set(false)
		if visible() && handedOff != raw {
			handedOff = raw
			a.openURL(raw)
		}
	}
	leave := func(n core.WebNavigation) {
		handedOff = ""
		if externalWebPage(n.URL) {
			web.StopLoading()
			handoff(n.URL)
			return
		}
		canGoBack.Set(n.CanGoBack)
		failed.Set("")
		t, ok := native(n)
		loading.Set(!ok)
		if ok && visible() {
			web.StopLoading()
			if t.Kind == backend.LinkDrawing {
				// Android may clear the inline document as the drawing starts to load.
				web.Load(core.WebSource{Src: src})
			}
			a.openInApp(t)
		} else if !ok && onNavigate != nil {
			onNavigate(n)
		}
	}
	// The view may have gone to the link by the time it hears of it; it
	// returns to the page that held the link.
	settle := func(n core.WebNavigation) {
		if externalWebPage(n.URL) {
			return
		}
		canGoBack.Set(n.CanGoBack)
		loading.Set(n.Loading)
		if _, ok := native(n); ok && n.CanGoBack {
			web.GoBack()
		} else if onNavigate != nil {
			onNavigate(n)
		}
	}
	script := secureImages
	if headerScroll != nil {
		if cx.Env().OS() == core.OSAndroid {
			script += androidWebHeader
		} else {
			script += webHeaderScroll
		}
	}
	return column(fill.Merge(core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}), "",
		core.WebView{Ref: &web, Source: core.WebSource{Src: src}, UserAgent: a.backend.UserAgent(), InjectedJavaScript: script, Style: fill,
			TestID: "site-web", InjectedJavaScriptBeforeContent: webAppLinks,
			// Coolapk may send the document to another of its hosts.
			MessageOrigins: []string{"*"},
			OnMessageFrom: func(m core.WebMessage) {
				if !showsInApp(m.Origin) {
					return
				}
				if raw, ok := strings.CutPrefix(m.Data, "external-link:"); ok {
					if visible() && externalWebPage(raw) {
						a.openURL(raw)
					}
				} else if raw, ok := strings.CutPrefix(m.Data, "app-link:"); ok {
					if visible() && !a.openInApp(backend.ResolveLink(raw)) {
						a.notice("此链接暂无对应页面")
					}
				} else if headerScroll != nil {
					headerScroll(m.Data)
				}
			},
			OnLoadStart: leave, OnLoad: func(n core.WebNavigation) {
				if externalWebPage(n.URL) {
					handoff(n.URL)
					if n.CanGoBack {
						web.GoBack()
					}
					return
				}
				diaglog.Debugf("web view: loaded %s", diaglog.URL(n.URL))
				settle(n)
				if _, opensNative := native(n); loaded != nil && !opensNative && showsInApp(n.URL) {
					loaded(n.URL, &web)
				}
			}, OnNavigationStateChange: settle,
			OnOpenWindow: func(req core.WebWindowRequest) { a.openURL(req.URL) },
			OnError: func(err error) {
				diaglog.Warnf("web view: %v", err)
				loading.Set(false)
				// A script can assign location directly, bypassing the click handler.
				if e, ok := err.(*core.WebError); ok {
					scheme, _, _ := strings.Cut(e.URL, "://")
					if backend.IsAppLinkScheme(scheme) {
						target := backend.ResolveLink(e.URL)
						if target.Kind != backend.LinkExternal {
							if visible() {
								a.openInApp(target)
							}
							return
						}
					}
				}
				failed.Set(err.Error())
			}},
		webRetry(failed, &web, src),
		// A page still on its way says so over its top edge.
		core.Dynamic(func(cx *core.Scope) core.Node {
			if !loading.Get() {
				return core.Group{}
			}
			return core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(16), Left: core.Pt(0), Right: core.Pt(0), AlignItems: core.AlignCenter},
				PointerEvents: core.PointerEventsNone, Children: []core.Node{spinner()}}
		})), back
}

func webRetry(failed *core.Signal[string], web *core.Ref, src string) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if failed.Get() == "" {
			return core.Group{}
		}
		return core.View{Class: "bg-background", Style: fillAbs, Children: []core.Node{
			statusBlock("加载失败", failed.Get(), "重试", func() {
				failed.Set("")
				web.Load(core.WebSource{Src: src})
			}),
		}}
	})
}

// The site's open-in-app buttons may use an iframe or a cross-host redirect.
const webAppLinks = `
(() => {
  if (!/(^|\.)coolapk\.com$/i.test(location.hostname)) return;
  const drawing = location.hostname === "m.coolapk.com" && /^\/mp\/feedLotto\/detail\/?$/i.test(location.pathname);
  const drawingWriter = () => {
    // The drawing page assigns an HTTPS App Link from a script-bound button.
    const handler = /\$\(['"]#publishFeedBtn['"]\)\.on\(['"]click['"],\s*function\s*\(\)\s*\{\s*window\.location\.href\s*=\s*['"](https:\/\/www\.coolapk\.com\/feed\/writer\?[^'"]+)['"]/;
    for (const script of document.scripts) {
      const match = script.textContent.match(handler);
      if (match) return match[1];
    }
    return "";
  };
  document.addEventListener("click", event => {
    const link = event.target.closest("a, button, [onclick]");
    if (!link || !window.nsgo?.postMessage) return;
    const href = link.href || "";
    if (link.tagName === "A" && !link.hasAttribute("download") && /^https?:\/\//i.test(href)
        && !/(^|\.)coolapk\.com$/i.test(link.hostname)) {
      event.preventDefault();
      event.stopImmediatePropagation();
      window.nsgo.postMessage("external-link:" + href);
      return;
    }
    const handler = link.getAttribute("onclick") || "";
    const url = /^(coolmarket|coolapk|mygoolapk):\/\//i.test(href) ? href
      : link.matches(".app-open") || /^\s*(return\s+)?toApp\(\)\s*;?\s*$/.test(handler) ? location.href
      : drawing && link.id === "publishFeedBtn" ? drawingWriter() : "";
    if (!url) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    window.nsgo.postMessage("app-link:" + url);
  }, true);
})();`

// secureImages loads over https the pictures a page names by http, which a
// web view leaves out of an https page.
const secureImages = `(function(){
if(!/(^|\.)coolapk\.com$/i.test(location.hostname))return;
function fix(n){if(n.tagName==='IMG'&&n.src.indexOf('http://')===0){n.src='https://'+n.src.slice(7)}}
function all(r){if(r.querySelectorAll){fix(r);r.querySelectorAll('img').forEach(fix)}}
all(document);
new MutationObserver(function(ms){ms.forEach(function(m){m.addedNodes.forEach(all);if(m.type==='attributes'){fix(m.target)}})})
.observe(document,{subtree:true,childList:true,attributes:true,attributeFilter:['src']});
})();`

// The document scrolls independently of the native scroll that holds the header.
// Tell the host only when the document leaves or reaches the top.
const webHeaderScroll = `
(() => {
  let away;
  const report = () => {
    const next = window.scrollY > 0;
    if (away === next) return;
    away = next;
    window.nsgo.postMessage(away ? "header:away" : "header:top");
  };
  window.addEventListener("scroll", report, {passive: true});
})();
`

// openWeb opens a web page: the site's own in the app, others in the
// browser.
func (a *App) openWeb(raw string) {
	if showsInApp(raw) {
		a.openWebPage("", raw)
		return
	}
	a.cx.OpenURL(raw, nil)
}
