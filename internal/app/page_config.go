package app

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

type homeChannelConfig struct {
	fixed, available, defaults []pageTab
	first                      int
}

func defaultHomeChannelConfig() homeChannelConfig {
	return homeChannelConfig{fixed: homeTabs[:fixedHomeChannels], available: homeTabs[fixedHomeChannels:], defaults: homeTabs, first: headlineTab}
}

func configuredHome(config backend.TabConfig) homeChannelConfig {
	result := defaultHomeChannelConfig()
	if len(config.Tabs) == 0 {
		return result
	}

	result.fixed = slices.Clone(result.fixed)
	result.available = nil
	var shown []pageTab
	defaultURL := ""
	for _, item := range config.Tabs {
		switch item.Name {
		case "V11_VERTICAL_TOPIC", "V15_HOME_TAB_FOLLOW", "V9_HOME_TAB_HEADLINE":
			kind := map[string]tabKind{
				"V11_VERTICAL_TOPIC": tabTopics, "V15_HOME_TAB_FOLLOW": tabFollow, "V9_HOME_TAB_HEADLINE": tabHeadline,
			}[item.Name]
			result.fixed[kind].Title = item.Title
			if item.Name == config.Default {
				result.first = int(kind)
			}
			continue
		}
		tab, ok := rootPageTab(item)
		if !ok || slices.ContainsFunc(result.available, func(t pageTab) bool { return t.URL == tab.URL }) ||
			slices.ContainsFunc(result.fixed, func(t pageTab) bool { return t.URL == tab.URL }) {
			continue
		}
		if item.Fixed {
			result.fixed = append(result.fixed, tab)
		} else {
			result.available = append(result.available, tab)
			if !item.Hidden {
				shown = append(shown, tab)
			}
		}
		if item.Name == config.Default {
			defaultURL = tab.URL
		}
	}
	result.defaults = append(slices.Clone(result.fixed), shown...)
	if defaultURL != "" {
		if i := slices.IndexFunc(result.defaults, func(t pageTab) bool { return t.URL == defaultURL }); i >= 0 {
			result.first = i
		}
	}
	return result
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

func (c homeChannelConfig) visible(saved []string) []pageTab {
	if saved == nil {
		return c.defaults
	}
	tabs := slices.Clone(c.fixed)
	for _, url := range saved {
		for _, tab := range c.available {
			if tab.URL == url && !slices.Contains(tabs, tab) {
				tabs = append(tabs, tab)
				break
			}
		}
	}
	return tabs
}

func (c homeChannelConfig) defaultIndex(tabs []pageTab) int {
	if i := tabIndex(tabs, c.defaults[c.first]); i >= 0 {
		return i
	}
	return headlineTab
}

func tabIndex(tabs []pageTab, selected pageTab) int {
	return slices.IndexFunc(tabs, func(t pageTab) bool { return t.Kind == selected.Kind && t.URL == selected.URL })
}

func (a *App) loadMainConfig() {
	background(a, a.backend.MainConfig, func(config backend.MainConfig, err error) {
		if err != nil {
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
