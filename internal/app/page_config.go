package app

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

type homeChannelConfig struct {
	defaults, available []pageTab
	legacyFixedCount    int
}

func defaultHomeChannelConfig() homeChannelConfig {
	return homeChannelConfig{defaults: homeTabs, available: homeTabs, legacyFixedCount: builtInHomeChannels}
}

func configuredHome(config backend.TabConfig) homeChannelConfig {
	if len(config.Tabs) == 0 {
		return defaultHomeChannelConfig()
	}

	builtIn := slices.Clone(homeTabs[:builtInHomeChannels])
	builtInNames := map[string]tabKind{
		"V11_VERTICAL_TOPIC":   tabTopics,
		"V15_HOME_TAB_FOLLOW":  tabFollow,
		"V9_HOME_TAB_HEADLINE": tabHeadline,
	}
	var fixed, shown, available []pageTab
	for _, item := range config.Tabs {
		if kind, ok := builtInNames[item.Name]; ok {
			builtIn[kind].Title = item.Title
			continue
		}
		tab, ok := rootPageTab(item)
		if !ok || tabIndex(available, tab) >= 0 {
			continue
		}
		available = append(available, tab)
		if item.Fixed {
			fixed = append(fixed, tab)
		} else if !item.Hidden {
			shown = append(shown, tab)
		}
	}
	return homeChannelConfig{
		defaults:         append(slices.Concat(builtIn, fixed), shown...),
		available:        append(builtIn, available...),
		legacyFixedCount: len(builtIn) + len(fixed),
	}
}

func rootPageTab(item backend.ConfiguredTab) (pageTab, bool) {
	switch item.Name {
	case "V16_SHENQUAN", "V11_FIND_GOODS", "V12_FIND_KUBANG", "V14_SALE":
		return pageTab{}, false
	}
	if !strings.HasPrefix(item.URL, "/page?url=") && !strings.HasPrefix(item.URL, "#/") && item.URL != backend.ProductCategoriesURL {
		return pageTab{}, false
	}
	return pageTab{Title: item.Title, URL: item.URL, Kind: tabPage}, true
}

func homeChannelID(tab pageTab) string {
	switch tab.Kind {
	case tabTopics:
		return "topics"
	case tabFollow:
		return "follow"
	case tabHeadline:
		return "headline"
	default:
		return tab.URL
	}
}

func (c homeChannelConfig) visible(local localState) []pageTab {
	if len(local.HomeChannelOrder) != 0 {
		tabs := c.ordered(nil, local.HomeChannelOrder)
		if homeHeadlineIndex(tabs) < 0 {
			tabs = slices.Insert(tabs, 0, c.defaults[headlineTab])
		}
		return tabs
	}
	tabs := slices.Clone(c.defaults)
	if len(local.HomeBuiltInOrder) == builtInHomeChannels {
		var used [builtInHomeChannels]bool
		for i, kind := range local.HomeBuiltInOrder {
			if kind < tabTopics || kind > tabHeadline || used[kind] {
				copy(tabs, c.defaults)
				break
			}
			used[kind] = true
			tabs[i] = c.defaults[kind]
		}
	}
	if local.HomeChannels != nil {
		return c.ordered(tabs[:c.legacyFixedCount], local.HomeChannels)
	}
	return tabs
}

func (c homeChannelConfig) ordered(tabs []pageTab, order []string) []pageTab {
	for _, id := range order {
		if i := slices.IndexFunc(c.available, func(t pageTab) bool { return homeChannelID(t) == id }); i >= 0 {
			tab := c.available[i]
			if tabIndex(tabs, tab) < 0 {
				tabs = append(tabs, tab)
			}
		}
	}
	return tabs
}

func (c homeChannelConfig) keepUnavailable(order, saved []string) []string {
	// The bundled catalog may be missing channels until main/init arrives.
	// Keep those saved entries before their next surviving neighbor.
	next := len(order)
	for _, id := range slices.Backward(saved) {
		if i := slices.Index(order, id); i >= 0 {
			next = i
		} else if !slices.ContainsFunc(c.available, func(tab pageTab) bool { return homeChannelID(tab) == id }) {
			order = slices.Insert(order, next, id)
		}
	}
	return order
}

func homeHeadlineIndex(tabs []pageTab) int {
	return tabIndex(tabs, homeTabs[headlineTab])
}

func tabIndex(tabs []pageTab, selected pageTab) int {
	return slices.IndexFunc(tabs, func(t pageTab) bool { return t.Kind == selected.Kind && t.URL == selected.URL })
}

func (a *App) loadMainConfig(cx *core.Scope) {
	var reloads *reloader
	load := func() {
		reloads.begin()
		background(a, a.backend.MainConfig, func(config backend.MainConfig, err error) {
			if err != nil {
				reloads.failed(err)
				return
			}
			if len(config.SearchKeywords) > 0 {
				a.searchKeyword.Set(config.SearchKeywords[rand.IntN(len(config.SearchKeywords))])
			}
			if len(config.Home.Tabs) > 0 {
				a.channels.configure(configuredHome(config.Home))
			}
			a.applyRootTabs(a.digital, config.Digital)
			a.applyRootTabs(a.discovery, config.Discovery)
		})
	}
	reloads = newReloader(cx, func() {
		// Other tabs build the home page again, under someone reading it.
		shown := func(l *pageList) bool { return l != nil && l.p.loaded.GetUntracked() }
		if !slices.ContainsFunc(a.home.GetUntracked().lists, shown) {
			load()
		}
	})
	load()
}

func (a *App) applyRootTabs(group *core.Signal[*tabGroup], config backend.TabConfig) {
	var tabs []pageTab
	first := -1
	for _, item := range config.Tabs {
		tab, ok := rootPageTab(item)
		if !ok || item.Hidden || tabIndex(tabs, tab) >= 0 {
			continue
		}
		if item.Name == config.Default {
			first = len(tabs)
		}
		tabs = append(tabs, tab)
	}
	if len(tabs) == 0 {
		return
	}
	g := group.GetUntracked()
	if first < 0 {
		first = max(0, tabIndex(tabs, g.tabs[g.first]))
	}
	a.replaceRootTabs(group, tabs, first)
}

func (a *App) replaceRootTabs(group *core.Signal[*tabGroup], tabs []pageTab, first int) {
	g := group.GetUntracked()
	selected := g.selected.GetUntracked()
	index := first
	if selected != g.first {
		if i := tabIndex(tabs, g.tabs[selected]); i >= 0 {
			index = i
		}
	}
	if slices.Equal(g.tabs, tabs) && g.first == first {
		g.selectTab(index)
		return
	}
	next := a.newTabGroup(a.cx, tabs, index)
	next.first = first
	group.Set(next)
}
