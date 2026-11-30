package app

import (
	"slices"
	"testing"

	"app/internal/backend"
)

func TestHomeChannelsKeepOrderAndHiddenTabsOnDisk(t *testing.T) {
	first, second := homeTabs[headlineTab+2], homeTabs[headlineTab+1]
	for _, tc := range []struct {
		name  string
		saved []string
		want  []pageTab
	}{
		{"default", nil, homeTabs},
		{"only fixed channels", []string{}, homeTabs[:fixedHomeChannels]},
		{"reordered", []string{first.URL, second.URL}, append(slices.Clone(homeTabs[:fixedHomeChannels]), first, second)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &App{dir: t.TempDir(), local: localState{HomeChannels: tc.saved}}
			a.saveLocalState()
			if got := defaultHomeChannelConfig().visible(loadLocalState(a.dir).HomeChannels); !slices.Equal(got, tc.want) {
				t.Fatalf("restored channels = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHomeChannelsUseServerDefaultsAndSavedOrder(t *testing.T) {
	config := configuredHome(backend.TabConfig{Default: "VISIBLE", Tabs: []backend.ConfiguredTab{
		{Name: "V9_HOME_TAB_HEADLINE", Title: "头条", URL: "/main/headline", Fixed: true},
		{Name: "NEW_FIXED", Title: "固定频道", URL: "/page?url=NEW_FIXED", Fixed: true},
		{Name: "VISIBLE", Title: "可见频道", URL: "/page?url=VISIBLE"},
		{Name: "HIDDEN", Title: "隐藏频道", URL: "/page?url=HIDDEN", Hidden: true},
		{Name: "V16_SHENQUAN", Title: "神券", URL: "/page?url=V16_SHENQUAN"},
	}})
	defaults := config.visible(nil)
	if len(defaults) != 5 || defaults[headlineTab].Kind != tabHeadline || defaults[3].Title != "固定频道" ||
		config.defaultIndex(defaults) != 4 {
		t.Fatalf("default home tabs = %v", defaults)
	}
	visible := config.visible([]string{"/page?url=HIDDEN", "/page?url=REMOVED", "/page?url=VISIBLE"})
	if len(visible) != 6 || visible[4].Title != "隐藏频道" || visible[5].Title != "可见频道" ||
		config.defaultIndex(visible) != 5 || config.defaultIndex(config.visible([]string{})) != headlineTab {
		t.Fatalf("saved home tabs = %v", visible)
	}
}
