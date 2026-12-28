package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// Root builds the app: its backend, from newBackend, and its pages.
func Root(newBackend func(dataDir, cacheDir string, profile backend.DeviceProfile) (backend.Backend, error)) func(cx *core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		provideMacResizing(cx)
		hoverable = cx.Env().Desktop()
		cornerCurve = core.BorderCurveCircular
		if os := cx.Env().OS(); os == core.OSIOS || os == core.OSMacOS {
			cornerCurve = core.BorderCurveContinuous
		}
		local := loadLocalState(cx.DataDir())
		startDiagnostics(cx, local)
		applyNetwork(local, false)
		var profile backend.DeviceProfile
		if cx.Env().OS() == core.OSIOS && !local.RandomDeviceModel {
			profile = physicalDevice(cx.Env())
		}
		b, err := newBackend(cx.DataDir(), cx.CacheDir(), profile)
		if err != nil {
			panic(err)
		}
		if !local.CustomAICache {
			if err := b.SetSummaryCacheEnabled(false); err != nil {
				diaglog.Warnf("summary cache: %v", err)
			}
		}
		removeBackupTemps(cx.CacheDir())
		images := newImageStore(filepath.Join(cx.CacheDir(), "img"), b.UserAgent())
		images.cacheLimitMB.Store(local.ImageCacheLimitMB)
		go func() {
			if err := images.trimCache(); err != nil {
				diaglog.Warnf("image cache: %v", err)
			}
		}()
		telemetry := startTelemetry(cx)
		insecureTLS := core.NewSignal(cx, false)
		initial := appSession{backend: b, checkSession: true}
		session := core.NewSignalFunc(cx, initial, nil)
		first := true
		return core.Dynamic(func(cx *core.Scope) core.Node {
			active := session.Get()
			currentLocal := local
			if !first {
				currentLocal = loadLocalState(cx.DataDir())
				if active.keepCrashUploadsOff {
					currentLocal.AutoCrashReports = false
				}
				images.userAgent.Store(active.backend.UserAgent())
			}
			node := core.Untracked(cx, func() core.Node {
				return sessionView(cx, active, currentLocal, images, telemetry, insecureTLS, profile.HardwareID != "", first, session.Set)
			})
			first = false
			return node
		})
	}
}

func sessionView(cx *core.Scope, active appSession, local localState, images *imageStore, telemetry *telemetryControl, insecureTLS *core.Signal[bool], usesRealModel, first bool, setSession func(appSession)) core.Node {
	monetPalette := monetRoles(local.MonetPalette)
	a := &App{
		cx: cx, dir: cx.DataDir(), backend: active.backend, setSession: setSession,
		images:        images,
		seeds:         make(map[string]backend.Feed),
		local:         local,
		toasts:        newNotices(cx),
		toastLayers:   newToastLayers(cx),
		nativeHDR:     nativeHDRSupport(cx),
		usesRealModel: usesRealModel,
		monetPalette:  monetPalette,
	}
	a.sessionBusy = core.NewSignal(cx, false)
	a.tab = core.NewSignal(cx, active.tab)
	a.nav = a.newPageStack(cx)
	a.draftsChanged = core.NewSignal(cx, 0)
	a.draftWritesPending = core.NewSignal(cx, 0)
	cx.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), core.QuitTimeout)
		defer cancel()
		a.waitDraftWrites(ctx)
	})
	a.publishingDrafts = core.NewSignalFunc[map[string]bool](cx, nil, nil)
	a.wideLayout = core.NewSignal(cx, a.local.WideLayout)
	a.postWidth = core.NewSignal(cx, a.local.PostWidth)
	a.size = a.newSize(cx)
	if cx.Env().OS() == core.OSMacOS {
		// Each visible column adds a screen of pictures to decode again on the way back.
		columns := core.NewMemo(cx, func() int {
			if multiColumn.Use(cx)() {
				return cardColumns(cx.Env().Window().Width - railWidth)
			}
			return 1
		})
		cx.Effect(func() { cx.SetImageCacheLimit(int64(columns.Get()) * core.DefaultImageCacheLimit) })
	}
	a.viewing = core.NewSignalFunc(cx, (*viewer)(nil), nil)
	a.viewerShown = core.NewSignal(cx, false)
	a.searchHistory = core.NewSignalFunc(cx, a.local.Searches, nil)
	a.searchKeyword = core.NewSignal(cx, "")
	a.hideHotSearches = core.NewSignal(cx, a.local.HideHotSearches)
	a.hideNews = core.NewSignal(cx, a.local.HideNews)
	a.hideRecentVisits = core.NewSignal(cx, a.local.HideRecentVisits)
	a.detailAuthor = core.NewSignal(cx, a.local.DetailAuthor)
	a.history = core.NewSignalFunc(cx, a.local.History, nil)
	a.insecureTLS = insecureTLS
	a.aiSummaryEnabled = core.NewSignal(cx, a.local.AISummaryEnabled)
	a.officialAISummary = core.NewSignal(cx, a.local.OfficialAISummary)
	a.officialAIRawMode = core.NewSignal(cx, a.local.OfficialAIRawMode)
	a.topics = a.newTopicHome(cx)
	a.monetAvailable = core.NewSignal(cx, monetPalette != nil)
	a.followSystemColor = core.NewSignal(cx, a.local.Monet)
	a.themeColor = core.NewSignal(cx, a.local.ThemeColor)
	a.liquidGlass = core.NewSignal(cx, !a.local.DisableLiquidGlass)
	liquidGlassKey.Provide(cx, a.liquidGlass)
	a.floatingNavBar = core.NewSignal(cx, a.local.FloatingNavBar)
	a.autoHideNavBar = core.NewSignal(cx, a.local.AutoHideNavBar)
	a.frostedGlass = core.NewSignal(cx, !a.local.DisableFrostedGlass)
	a.frostTransparency = core.NewSignal(cx, a.local.FrostTransparency)
	frostTransparencyKey.Provide(cx, a.frostTransparency.Get)
	a.applyColorTheme()
	a.textScale = core.NewSignal(cx, a.local.TextScale)
	a.hdrDisplay = core.NewSignal(cx, a.local.HDRDisplay)
	a.summaryCacheBusy = core.NewSignal(cx, false)
	a.applyAppearance()
	a.holdAppearanceAway(cx)
	a.placeWindow(cx, first)
	a.telemetry = telemetry
	a.diagnostics = a.newDiagnostics(cx)
	a.handleIncomingLinks(cx, first)
	a.newAccountState(cx)
	a.newLocalFeatures(cx)
	a.newBlockRules(cx)
	a.newLocalSaves(cx)
	a.backupFlow = core.NewSignalFunc(cx, (*backupFlow)(nil), nil)
	a.favoriting = core.NewSignalFunc(cx, (*favoriting)(nil), nil)
	a.cardShare = newShareSheet(cx, a, "", nil)
	a.cardLiking = map[string]bool{}
	a.messages = a.newMessageCenter(cx)
	if active.checkSession {
		a.refreshSession(first)
	}
	if active.notice != "" {
		a.notice(active.notice)
	}
	if local.readErr != nil {
		a.notice("无法读取或保留本机数据，本次设置改动无法保存。可在「备份与恢复」中恢复数据。")
	}
	return a.textScaled(cx, a.view)
}

type appSession struct {
	backend             backend.Backend
	tab                 int
	notice              string
	checkSession        bool
	keepCrashUploadsOff bool
}

// App owns the state the pages share.
type App struct {
	cx             *core.Scope
	dir            string
	backend        backend.Backend
	setSession     func(appSession)
	sessionBusy    *core.Signal[bool]
	images         *imageStore
	nav            *pageStack
	tab            *core.Signal[int]
	size           *core.Memo[sizeClass]
	lists          []*pageList             // the server lists shown, which a post's page keeps current
	replyLists     []*pager[backend.Reply] // the comments and answers of posts shown, whose answers a post's page keeps current
	seeds          map[string]backend.Feed // posts a card shows, until the page loads the full post
	local          localState
	toasts         *core.Signal[[]*appNotice]
	nativeHDR      bool
	toastLayers    *core.Signal[[]*toastLayer] // the layers that can show toasts, oldest first
	account        accountState
	blocks         blockRules
	localOff       *core.Signal[[]localFeature]
	followOnDevice *core.Signal[bool]
	saves          localSaves
	backupFlow     *core.Signal[*backupFlow]
	favoriting     *core.Signal[*favoriting]
	// cardShare shares the post whose card's share button was pressed;
	// cardLiking holds the cards, by EntryID, whose like a card is sending.
	cardShare  *shareSheet
	cardLiking map[string]bool
	// collectionCheck is set while the server says whether there is
	// room for another collection.
	collectionCheck   bool
	messages          *messageCenter
	viewing           *core.Signal[*viewer] // the open viewer's pictures, nil when it is closed
	browser           core.Ref
	viewerShown       *core.Signal[bool]
	searchHistory     *core.Signal[[]string]
	searchKeyword     *core.Signal[string]
	hideHotSearches   *core.Signal[bool]
	hideNews          *core.Signal[bool]
	hideRecentVisits  *core.Signal[bool]
	detailAuthor      *core.Signal[detailAuthor]
	wideLayout        *core.Signal[bool]
	postWidth         *core.Signal[core.Points]
	history           *core.Signal[[]historyEntry]
	aiSummaryEnabled  *core.Signal[bool]
	officialAISummary *core.Signal[bool]
	officialAIRawMode *core.Signal[bool]
	hdrDisplay        *core.Signal[bool]
	summaryCacheBusy  *core.Signal[bool]
	telemetry         *telemetryControl
	diagnostics       *diagnostics
	insecureTLS       *core.Signal[bool] // certificate checks are off until the next launch
	topics            *topicHome
	usesRealModel     bool
	monetAvailable    *core.Signal[bool]
	followSystemColor *core.Signal[bool]
	themeColor        *core.Signal[core.Color]
	liquidGlass       *core.Signal[bool]
	floatingNavBar    *core.Signal[bool]
	autoHideNavBar    *core.Signal[bool]
	frostedGlass      *core.Signal[bool]
	frostTransparency *core.Signal[float32]
	textScale         *core.Signal[float32]
	monetPalette      []schemeRole
	// lastPress is the bar's last press on a destination, which a second
	// press soon after makes a double press.
	lastPress struct {
		dest int
		at   time.Time
	}

	home, digital, discovery *core.Signal[*tabGroup]
	channels                 *homeChannelPicker
	draftsChanged            *core.Signal[int]
	draftWritesPending       *core.Signal[int]
	draftWrite               chan struct{}
	publishingDrafts         *core.Signal[map[string]bool]
}

func (a *App) view(cx *core.Scope) core.Node {
	tab := 0
	if a.tab != nil {
		tab = a.tab.GetUntracked()
	}
	a.tab = core.NewSignal(cx, tab)
	shown := tab
	cx.Effect(func() {
		if i := a.tab.Get(); i != shown {
			shown = i
			diaglog.Infof("nav: destination %s", pick(i, "首页", "数码", "发现", "我的"))
			noteFrameActivity()
		}
	})
	a.channels = newHomeChannelPicker(cx, a)
	tabs := a.channels.config.visible(a.local)
	a.home = core.NewSignal(cx, a.newTabGroup(cx, tabs, homeHeadlineIndex(tabs)))
	a.digital = core.NewSignal(cx, a.newTabGroup(cx, digitalTabs, 1))
	a.discovery = core.NewSignal(cx, a.newTabGroup(cx, discoveryTabs, 0))
	a.loadMainConfig(cx)
	topics := a.topics.view
	dests := []destination{
		{title: "首页", sfSymbol: "house", outline: &symbols.Home, filled: &symbols.HomeFill, content: a.homePage},
		{title: "数码", sfSymbol: "ipad.and.iphone", outline: &symbols.Devices, filled: &symbols.DevicesFill, content: func(cx *core.Scope) core.Node {
			if isGlassUI(cx) {
				return core.Dynamic(func(cx *core.Scope) core.Node {
					g := a.digital.Get()
					g.topBar = a.rootTopBar("数码")
					return g.view(cx, topics)
				})
			}
			return a.rootTabs(cx, a.digital, a.rootTopBar("数码"))
		}},
		{title: "发现", sfSymbol: "safari", outline: &symbols.Explore, filled: &symbols.ExploreFill, content: func(cx *core.Scope) core.Node {
			if isGlassUI(cx) {
				return core.Dynamic(func(cx *core.Scope) core.Node {
					g := a.discovery.Get()
					g.topBar = a.rootTopBar("发现")
					return g.view(cx, topics)
				})
			}
			return a.rootTabs(cx, a.discovery, a.rootTopBar("发现"))
		}},
		{title: "我的", sfSymbol: "person", outline: &symbols.Person, filled: &symbols.PersonFill, content: a.mePage,
			unread: func() int { return a.account.unread.Get().Total() }, eager: true},
	}
	stack := a.nav.view(cx, func(cx *core.Scope) core.Node { return a.shell(cx, dests) }, a.page)
	// A window wider than a phone's has the destinations on a rail at its left.
	body := row(fill.Merge(core.Style{PaddingEnv: core.EnvEdges{Right: core.EnvSafeArea}}), "bg-background",
		core.Show{When: a.wide, Then: func(cx *core.Scope) core.Node { return a.rail(dests) }},
		// The stack keeps to its room: a layer shifting under a page goes off
		// its left edge, which in a medium window is the rail's.
		core.View{Style: fill.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{stack}})
	return core.Group{a.rootBack(), body, a.monetReader(), a.exitReader(), a.frameMetricsView(), a.videoBrowser(), a.blockSheet(), a.blockRuleEditor(), a.wordSheet(), a.favoriteSheet(), a.cardShare.view(), a.backupSheet(), a.viewerLayer(), a.rootToasts()}
}

// page builds the page of a route pushed over the tabs.
func (a *App) page(cx *core.Scope, r route) core.Node {
	scrolledUnder.Provide(cx, core.NewSignal(cx, false))
	scrollPage.Provide(cx, r.kind)
	switch r.kind {
	case routeFeed:
		return a.detailPage(cx, r.id, r.replyID, r.comments)
	case routeEvent:
		return a.eventPage(cx, r.id)
	case routeLogin:
		return a.loginPage(cx)
	case routeWeb:
		return a.webPage(cx, r.id)
	case routeUser:
		return a.userPage(cx, r.id)
	case routeUserInfo:
		return a.userInfoPage(cx, *r.profile)
	case routeAccountShortcuts:
		return a.accountShortcutsPage(cx)
	case routeAccounts:
		return a.accountsPage(cx)
	case routeProfileQR:
		return a.profileQRPage(cx, r.id)
	case routeQRScanner:
		if r.draftImport != nil {
			return a.draftScanner(cx, a.nav.popCurrent(), r.draftImport)
		}
		return a.scannerPage(cx)
	case routeProfileEdit:
		return a.profileEditPage(cx)
	case routeAccountPrivacy:
		return a.accountPrivacyPage(cx)
	case routeFollows:
		return a.peoplePage(cx, r.id, r.title, backend.UserFollowing)
	case routeFans:
		return a.peoplePage(cx, r.id, r.title, backend.UserFans)
	case routeTopic, routeTopicRatings:
		return a.topicPage(cx, r.id, r.kind == routeTopicRatings)
	case routeRatingData:
		return a.ratingDataPage(cx, r.topic)
	case routeList:
		return a.listPage(cx, r.id)
	case routeCompose, routeComposeArticle, routeComposeReview, routeComposeAnswer:
		return a.composePage(cx, r)
	case routeComposeDrafts:
		return a.draftListPage(cx)
	case routeArticlePreview:
		return a.screen(titled("预览"), nil, r.article.preview(cx))
	case routeArticleFullscreen:
		return r.fullEditor.render(cx)
	case routePostHistory:
		return a.postHistoryPage(cx, r.id)
	case routePostVersion:
		return a.postVersionPage(cx, r.id)
	case routeHistory:
		return a.historyPage(cx, r.id == "local")
	case routeBlockRules:
		return a.blockRulesPage(cx, r.id == "local")
	case routeLocalFollows:
		return a.localFollowsPage(cx)
	case routeLocalCollections:
		return a.collectionsPage(cx, true)
	case routeLocalData:
		return a.localDataPage(cx)
	case routeBackup:
		return a.backupPage(cx)
	case routeCollectionNew, routeCollectionEdit:
		return a.collectionFormPage(cx, r)
	case routeAccountArticles:
		return a.myArticlesPage(cx, r.id)
	case routeAccountCards:
		return a.accountCardsPage()
	case routeSettings:
		return a.settingsPage(cx)
	case routeAppearanceSettings:
		return a.appearanceSettingsPage(cx)
	case routePreferences:
		return a.preferencesPage(cx)
	case routeAbout:
		return a.aboutPage(cx)
	case routePrivacySettings:
		return a.privacySettingsPage(cx)
	case routeAISettings:
		return a.aiSettingsPage(cx)
	case routeSummaryPrompt:
		return a.summaryPromptPage(cx)
	case routeAdvancedSettings:
		return a.advancedSettingsPage(cx)
	case routeDiagnostics:
		return a.diagnosticsPage(cx)
	case routeDevice:
		return a.devicePage(cx)
	case routeSearch:
		return a.searchPage(cx, backend.SearchQuery{Keyword: r.id})
	case routeUserSearch:
		return a.searchPage(cx, backend.SearchQuery{UserID: r.id})
	case routeTopicSearch:
		productID, name := topicIdentity(r.id)
		return a.searchPage(cx, backend.SearchQuery{Topic: name, ProductID: productID})
	case routeChat:
		return a.chatPage(cx, r.id, r.share)
	case routeMessages:
		return a.messagesPage(cx)
	case routeNotices:
		return a.noticesPage(cx, r.id)
	}
	return a.screen(titled(r.kind), nil)
}

// rootBack takes back while no page is pushed, and for the pages too where
// they are the app's own layers. An iPhone's stack pops its pages itself.
func (a *App) rootBack() core.Node {
	return core.Show{
		When: func() bool { return !a.nav.native() || a.nav.Depth() == 0 },
		Then: func(cx *core.Scope) core.Node {
			// A predictive back gesture moves the page back pops; from the
			// headline tab back leaves the app, which Android previews.
			cx.OnBackPressWith(a.backFromRoot, core.BackOptions{Preview: a.nav.preview, Previewed: a.nav.dropTop, Takes: a.takesBack})
			return core.Group{}
		},
	}
}

// takesBack reports whether backFromRoot takes back now: a page to pop, or
// another tab or destination to go to.
func (a *App) takesBack() bool {
	return a.desktopChannelsOpen() || a.nav.Depth() > 0 || a.tab.Get() != 0 || a.home.Get().selected.Get() != a.home.Get().first
}

func (a *App) desktopChannelsOpen() bool {
	return a.cx.Env().Desktop() && a.size.Get() == expanded && a.tab.Get() == 0 && a.channels.open.Get()
}

// headlineTab indexes the headline in the bundled and server default layouts.
const headlineTab = int(tabHeadline)

// backFromRoot returns to the default home tab before leaving the app.
func (a *App) backFromRoot() bool {
	if a.desktopChannelsOpen() {
		a.channels.close()
		return true
	}
	if a.nav.Depth() > 0 {
		return a.nav.Pop()
	}
	home := a.home.GetUntracked()
	if a.tab.GetUntracked() != 0 {
		a.tab.Set(0)
		home.selectTab(home.first)
		return true
	}
	if home.selected.GetUntracked() != home.first {
		home.selectTab(home.first)
		return true
	}
	return false
}
