package app

import (
	"slices"
	"testing"
	"time"

	"app/internal/backend"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestHomeChannelsRestoreLegacyLayouts(t *testing.T) {
	first, second := homeTabs[headlineTab+2], homeTabs[headlineTab+1]
	for _, tc := range []struct {
		name  string
		local localState
		want  []pageTab
	}{
		{"default", localState{}, homeTabs},
		{"only built-ins", localState{HomeChannels: []string{}}, homeTabs[:builtInHomeChannels]},
		{"mixed legacy settings", localState{
			HomeChannels: []string{first.URL, second.URL}, HomeBuiltInOrder: []tabKind{tabHeadline, tabTopics, tabFollow},
		}, []pageTab{homeTabs[2], homeTabs[0], homeTabs[1], first, second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &App{dir: t.TempDir(), local: tc.local}
			a.saveLocalState()
			if got := defaultHomeChannelConfig().visible(loadLocalState(a.dir)); !slices.Equal(got, tc.want) {
				t.Fatalf("restored channels = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHomeChannelsUseServerCatalogWithLocalOrder(t *testing.T) {
	config := configuredHome(backend.TabConfig{Default: "VISIBLE", Tabs: []backend.ConfiguredTab{
		{Name: "V9_HOME_TAB_HEADLINE", Title: "头条新版", URL: "/main/headline", Fixed: true},
		{Name: "NEW_FIXED", Title: "固定频道", URL: "/page?url=NEW_FIXED", Fixed: true},
		{Name: "VISIBLE", Title: "可见频道", URL: "/page?url=VISIBLE"},
		{Name: "HIDDEN", Title: "隐藏频道", URL: "/page?url=HIDDEN", Hidden: true},
		{Name: "V16_SHENQUAN", Title: "神券", URL: "/page?url=V16_SHENQUAN"},
	}})
	defaults := config.visible(localState{})
	if len(defaults) != 5 || defaults[headlineTab].Title != "头条新版" || defaults[3].Title != "固定频道" {
		t.Fatalf("default home tabs = %v", defaults)
	}
	local := localState{HomeChannelOrder: []string{"/page?url=HIDDEN", "headline", "/page?url=REMOVED", "follow", "/page?url=VISIBLE"}}
	visible := config.visible(local)
	if len(visible) != 4 || visible[0].Title != "隐藏频道" || visible[2].Kind != tabFollow ||
		visible[3].Title != "可见频道" || homeHeadlineIndex(visible) != 1 {
		t.Fatalf("saved home tabs = %v", visible)
	}
}

func TestHomeChannelsCanMixAndHideBuiltInTabs(t *testing.T) {
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return newFakeBackend(), nil
	}))
	settle(app)
	app.Press("role:button 全部频道")
	app.FastForward(time.Second)
	app.Press("role:button 编辑")
	const headline, ranking = "role:button 调整头条", "role:button 调整热榜"
	move := app.Find(ranking).WindowFrame().Origin.X - app.Find(headline).WindowFrame().Origin.X
	app.Pan(headline, core.Point{X: move / 2}, core.Point{X: move})
	app.FastForward(time.Second)
	if shows(app, "role:button 隐藏头条") {
		t.Fatal("the editor offers to hide the headline")
	}
	app.Press("role:button 隐藏话题")
	app.Press("role:button 隐藏关注")
	app.Press("role:button 完成")
	want := []string{homeTabs[3].URL, "headline"}
	if got := loadLocalState(dir).HomeChannelOrder; len(got) != len(homeTabs)-2 || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("saved channel order = %v, want it to start with %v and omit topic and follow", got, want)
	}
	app.Press("role:button 编辑")
	app.ScrollIntoView("role:button 添加话题")
	app.Press("role:button 添加话题")
	app.Press("role:button 完成")
	if got := loadLocalState(dir).HomeChannelOrder; !slices.Contains(got, "topics") || slices.Contains(got, "follow") {
		t.Fatalf("saved channels after restoring topics = %v", got)
	}
}

func TestHomeChannelsKeepUnavailableSavedEntries(t *testing.T) {
	catalog := defaultHomeChannelConfig()
	ranking := homeChannelID(homeTabs[headlineTab+1])
	saved := []string{"topics", "/page?url=REMOTE_A", "/page?url=REMOTE_B", "headline", ranking}
	edited := []string{ranking, "headline"}
	want := []string{ranking, "/page?url=REMOTE_A", "/page?url=REMOTE_B", "headline"}
	if got := catalog.keepUnavailable(edited, saved); !slices.Equal(got, want) {
		t.Fatalf("saved order after editing before the catalog arrives = %v, want %v", got, want)
	}
}

func TestHomeChannelsStayInTheWindowsListPane(t *testing.T) {
	const width = 1200
	app := nsgotest.Start(t, Root(func(_, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		return newFakeBackend(), nil
	}), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}), nsgotest.Size(width, 800))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 外观")
	app.Press("role:tab 首页")
	app.Press("role:button 全部频道")
	app.FastForward(time.Second)
	app.Press("role:button 编辑")

	right := railWidth + desktopListWidth
	scrim := app.Find("id:home-channels-backdrop").WindowFrame()
	last := app.Find("role:button 调整热榜").WindowFrame()
	if scrim.Origin.X != railWidth || scrim.Origin.X+scrim.Size.Width != right || last.Origin.X+last.Size.Width > right {
		t.Fatalf("scrim %+v or rightmost tile %+v left Home's pane [%g, %g]", scrim, last, railWidth, right)
	}

	app.Press("role:button /^强调色$/")
	app.Find("role:radio 晴空蓝")
	dialog := app.Find("role:dialog").WindowFrame()
	if dialog.Origin.X != right || dialog.Size.Width != width-right {
		t.Fatalf("appearance dialog covers %+v, want only the detail pane [%g, %d]", dialog, right, width)
	}
	app.Press("role:button 取消")
	app.Key("escape")
	app.FastForward(time.Second)
	if app.Exists("id:home-channels-backdrop") {
		t.Fatal("Escape did not close the channel picker")
	}
}

func TestFrostedChannelsCoverHomeOnly(t *testing.T) {
	const width = 1200
	app := nsgotest.Start(t, Root(func(_, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		return newFakeBackend(), nil
	}), nsgotest.Environment(core.Environment{OS: core.OSAndroid, OSVersion: core.OSVersion{Major: 34}}), nsgotest.Size(width, 800))
	settle(app)
	app.Press("role:button 全部频道")
	app.FastForward(time.Second)
	scrim := app.Find("id:home-channels-backdrop").WindowFrame()
	if scrim.Origin.X != railWidth || scrim.Size.Width != listPaneWidth(width-railWidth) {
		t.Fatalf("backdrop outside Home: %+v", scrim)
	}
	app.PressAt("role:button 账号", core.Point{X: 20, Y: 20})
	if !app.Exists("id:home-channels-backdrop") || !app.Exists("role:button 全部频道") {
		t.Fatal("press reached the account button under the channel picker")
	}
	app.Press("role:button 关闭全部频道")
	app.PressAt("role:button 账号", core.Point{X: 20, Y: 20})
	settle(app)
	app.Find("role:button 设置")
}

func TestFrostedChannelsLeaveRailUsable(t *testing.T) {
	const inset = 24
	for _, tc := range []struct {
		name  string
		width core.Points
		wide  bool
	}{
		{"tablet", 720, false},
		{"multi-column", 1200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dir string
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				dir = cx.DataDir()
				if err := writeLocalState(dir, localState{WideLayout: tc.wide}); err != nil {
					t.Fatal(err)
				}
				return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
					return newFakeBackend(), nil
				})(cx)
			}, nsgotest.Size(tc.width, 800), nsgotest.Environment(core.Environment{
				OS: core.OSAndroid, OSVersion: core.OSVersion{Major: 34}, SafeArea: core.Edges{Left: inset}, ReduceMotion: true,
			}))
			settle(app)
			app.Press("role:button 全部频道")
			frame := app.Find("id:home-channels-backdrop").WindowFrame()
			if frame.Origin.X != railWidth+inset || frame.Origin.X+frame.Size.Width != tc.width {
				t.Fatalf("backdrop outside Home: %+v", frame)
			}
			app.Press("role:button 编辑")
			app.Press("role:button 隐藏话题")
			app.PressAt("role:tab 我的", core.Point{X: 32, Y: 18})
			settle(app)
			app.Find("role:button 设置")
			if saved := loadLocalState(dir).HomeChannelOrder; len(saved) == 0 || slices.Contains(saved, "topics") {
				t.Fatalf("channel changes lost on tab switch: %v", saved)
			}
			app.Press("role:tab 首页")
			settle(app)
			if app.Exists("id:home-channels-backdrop") {
				t.Fatal("channel picker reopened on return to Home")
			}
		})
	}
}
