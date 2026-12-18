package app

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type summaryCacheTestBackend struct {
	*fakeBackend
	settings chan bool
}

func (b summaryCacheTestBackend) SetSummaryCacheEnabled(enabled bool) error {
	b.settings <- enabled
	return nil
}

func TestCustomSummaryCacheSettingDisablesCache(t *testing.T) {
	b := summaryCacheTestBackend{newFakeBackend(), make(chan bool, 2)}
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return b, nil
	}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button AI 总结")
	app.Press("role:switch 使用自定义服务")
	const toggle = "role:switch 缓存AI总结"
	if !app.Find(toggle).Props.Checked {
		t.Fatal("the custom summary cache should start enabled")
	}
	app.Press(toggle)
	select {
	case enabled := <-b.settings:
		if enabled || loadLocalState(dir).CustomAICache {
			t.Fatal("disabling the cache should take effect and persist")
		}
	case <-time.After(time.Second):
		t.Fatal("the backend did not receive the cache setting")
	}
}

func TestPredictiveBackSettingsKeepOrdinaryBack(t *testing.T) {
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return newFakeBackend(), nil
	}), nsgotest.Environment(core.Environment{OS: core.OSAndroid, OSVersion: core.OSVersion{Major: 34}}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 偏好设置")

	const option = "role:switch 预测式返回手势"
	if !app.Find(option).Props.Checked {
		t.Fatal("predictive back should be enabled by default")
	}
	app.Press(option)
	if app.Find(option).Props.Checked || loadLocalState(dir).PredictiveBack {
		t.Fatal("predictive back should stay off when disabled")
	}
	app.Back()
	app.WaitFor("role:button 偏好设置", time.Second)
}

func TestPreferencesPersist(t *testing.T) {
	defer func(support func(*core.Scope) bool) { nativeHDRSupport = support }(nativeHDRSupport)
	nativeHDRSupport = func(*core.Scope) bool { return true }
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return newFakeBackend(), nil
	}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 偏好设置")
	if !app.Find("role:radio 原图").Props.Checked {
		t.Fatal("viewer should default to originals")
	}
	app.Press("role:radio 普清")
	const hdr, audio = "role:switch HDR显示", "role:switch 实况音频"
	const hot, news = "role:switch 隐藏热搜", "role:switch 隐藏资讯"
	if !app.Find(hdr).Props.Checked || app.Find(audio).Props.Checked {
		t.Fatal("HDR should start enabled and live photos should start muted")
	}
	app.Press(hdr)
	app.Press(audio)
	app.Press(news)
	if saved := loadLocalState(dir); saved.ViewerMode != viewerStandard || saved.HDRDisplay || !saved.LivePhotoAudio || saved.HideHotSearches || !saved.HideNews {
		t.Fatalf("saved viewer mode = %q, HDR = %v, live photo audio = %v, hide hot searches = %v, hide news = %v", saved.ViewerMode, saved.HDRDisplay, saved.LivePhotoAudio, saved.HideHotSearches, saved.HideNews)
	}
	app.Back()
	app.WaitForGone(hdr, time.Second)
	app.Press("role:button 偏好设置")
	if !app.Find("role:radio 普清").Props.Checked || app.Find(hdr).Props.Checked || !app.Find(audio).Props.Checked {
		t.Fatal("image settings changed after reopening")
	}
	if app.Find(hot).Props.Checked || !app.Find(news).Props.Checked {
		t.Fatal("hiding news should leave hot searches enabled")
	}
}

type headlineNewsBackend struct{ *fakeBackend }

func (b headlineNewsBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	page, err := b.fakeBackend.PageEntries(ctx, q)
	if q.URL == backend.HeadlineURL {
		page.Entries = append([]backend.PageEntry{{Kind: backend.EntryCard, ID: "daily-banner", Card: &backend.Card{
			Kind: backend.CardBanner, News: true, Items: []backend.CardItem{{Title: "今日酷安"}, {Title: "轮播活动"}},
		}}}, page.Entries...)
	}
	return page, err
}

func TestHideNewsRemovesTheWholeHeadlineCarousel(t *testing.T) {
	app := start(t, headlineNewsBackend{newFakeBackend()})
	app.WaitFor("role:button 今日酷安 >> nth=0", time.Second)
	app.WaitFor("role:button 轮播活动 >> nth=0", time.Second)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 偏好设置")
	app.Press("role:switch 隐藏资讯")
	app.Back()
	app.Back()
	app.Press("role:tab 首页")
	app.WaitForGone("role:button 今日酷安", time.Second)
	app.WaitForGone("role:button 轮播活动", time.Second)
	app.WaitFor("text:第一条 >> nth=0", time.Second)
}

func TestCustomSummaryAPIKeyVisibility(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button AI 总结")
	settle(app)

	const key = "role:textbox API key"
	const show = "role:button 显示 API key"
	const hide = "role:button 隐藏 API key"
	const sample = "sample-key-A7"
	app.ScrollIntoView(key)
	if !app.Find(key).Input.Masked {
		t.Fatal("API key should start masked")
	}
	app.Type(key, sample)
	app.Press(show)
	if field := app.Find(key); field.Input.Masked || field.Text != sample {
		t.Fatal("displaying the key should reveal the current draft")
	}
	app.Press(hide)
	if !app.Find(key).Input.Masked {
		t.Fatal("API key should be masked again")
	}
	app.Press(show)
	if app.Find(key).Text != sample {
		t.Fatal("toggling the visibility should preserve the draft")
	}
	app.ScrollIntoView("role:button 清除")
	app.Press("role:button 清除")
	app.ScrollIntoView(key)
	if field := app.Find(key); !field.Input.Masked || field.Text != "" {
		t.Fatal("clearing custom settings should empty and mask the key")
	}
}

func TestCustomSummaryPromptAndTokenSettings(t *testing.T) {
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return newFakeBackend(), nil
	}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button AI 总结")
	const (
		promptLink = "role:button 自定义 Prompt"
		promptBox  = "role:textbox Prompt"
		promptSave = "role:button 保存 >> nth=1"
		tokenBox   = "role:textbox Max Tokens"
		prompt     = "请用三条要点总结。"
	)
	app.ScrollIntoView(tokenBox)
	if got := app.Find(tokenBox).Text; got != "8192" {
		t.Fatalf("default Max Tokens = %q", got)
	}
	app.Clear(tokenBox)
	app.Type(tokenBox, "3072")
	app.ScrollIntoView(promptLink)
	app.Press(promptLink)
	if app.Find(promptBox).Text != backend.DefaultSummaryPrompt {
		t.Fatal("editor should start with the default prompt")
	}
	app.Clear(promptBox)
	app.Type(promptBox, prompt)
	app.Press(promptSave)
	app.WaitForGone(promptBox, time.Second)
	app.ScrollIntoView("role:textbox Base URL (OpenAI Compatible API)")
	app.Type("role:textbox Base URL (OpenAI Compatible API)", "https://example.com/v1")
	app.Type("role:textbox Model", "test-model")
	app.ScrollIntoView("role:button 保存 >> nth=0")
	app.Press("role:button 保存 >> nth=0")
	if saved := loadLocalState(dir).CustomAI; saved.Prompt != prompt || saved.MaxTokens != 3072 {
		t.Fatal("saving the service should persist both the custom prompt and token limit")
	}
	app.ScrollIntoView(promptLink)
	app.Press(promptLink)
	app.Press("role:button 恢复默认")
	app.Press(promptSave)
	if saved := loadLocalState(dir).CustomAI; saved.Prompt != "" || saved.MaxTokens != 3072 {
		t.Fatal("resetting the prompt should restore its default and preserve the token limit")
	}
}

func TestPrivacySettingsShowDisabledStatisticsInDevelopment(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 外观")
	app.Find("text:深色模式")
	if !app.WaitFor(`role:radio "系统"`, time.Second).Props.Checked {
		t.Fatal("appearance should follow the system by default")
	}
	app.Press("role:radio 深色")
	if !app.Find("role:radio 深色").Props.Checked {
		t.Fatal("dark appearance should be selected")
	}
	app.Back()
	app.WaitFor("role:button 外观", time.Second)
	if shows(app, "role:switch 安装与活跃统计") {
		t.Fatal("statistics switch is visible on the main settings page")
	}
	app.Press("role:button 隐私")
	app.WaitFor("text:当前版本未启用统计。", time.Second)
	for _, name := range []string{"遥测数据", "安装与活跃统计", "使用体验统计", "自动上传崩溃日志"} {
		props := app.Find("role:switch " + name).Props
		if !props.Disabled || props.Checked {
			t.Fatalf("%s should be off and disabled in this build", name)
		}
	}
	app.Back()
	app.WaitFor("role:button 本地数据", time.Second)
	app.Press("role:button 本地数据")
	app.Find("role:button 清理图片缓存")
	app.WaitFor("text:0 B", time.Second)
	app.Press("role:button 图片缓存上限")
	if !app.WaitFor("role:radio 500 MB", time.Second).Props.Checked {
		t.Fatal("the default image cache limit should be 500 MB")
	}
	app.Press("role:radio 250 MB")
	app.WaitFor("text:250 MB", time.Second)
}

func TestAboutSettingsOpensGitHubRepository(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 关于")
	app.WaitFor("text:编译时间", time.Second)
	app.Find("text:Build")
	app.Find("text:构建类型")
	app.Press("role:button GitHub 仓库")
	if len(app.OpenedURLs) != 1 || app.OpenedURLs[0] != "https://github.com/XiaoMengXinX/MyGoolApk" {
		t.Fatalf("unexpected repository link: %v", app.OpenedURLs)
	}
}

func TestAboutSettingsChecksForUpdatesOnWindows(t *testing.T) {
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return newFakeBackend(), nil
	}), nsgotest.Environment(core.Environment{OS: core.OSWindows}),
		nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true, NativePreferences: true}))
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{Shown: true} }
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 关于")
	if !app.Find("role:switch 自动检查更新").Props.Checked {
		t.Fatal("automatic checks should be on")
	}
	before := len(app.UpdateChecks)
	app.Press("role:button 检查更新")
	if len(app.UpdateChecks) != before+1 || app.UpdateChecks[before] {
		t.Fatalf("expected a manual update check, got %v", app.UpdateChecks[before:])
	}
}

func TestPerformanceMonitorSettingPersists(t *testing.T) {
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	const monitor = "role:switch 性能面板"
	app.Press("role:button 高级")
	for i, want := range []bool{false, true, false} {
		if i > 0 {
			app.Press(monitor)
			app.Back()
			app.WaitForGone(monitor, time.Second)
			app.Press("role:button 高级")
		}
		if app.WaitFor(monitor, time.Second).Props.Checked != want {
			t.Fatalf("open %d: expected monitor enabled = %v", i, want)
		}
	}
}

func TestAdvancedSettingsSaveNetworkAndHoldBackInsecureTLS(t *testing.T) {
	first := &switchingBackend{fakeBackend: newFakeBackend()}
	second := &switchingBackend{fakeBackend: newFakeBackend()}
	first.uid, second.uid = "10", "20"
	first.other, second.other = second, first
	app := start(t, first)
	t.Cleanup(func() { applyNetwork(localState{}, false) })
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 高级")
	app.WaitFor("text:不使用代理", time.Second)

	app.Press("role:button 代理")
	app.Type("role:textbox 代理", "ftp://h:1")
	app.Press("role:button 保存")
	app.WaitFor("text:不支持 ftp 代理，请使用 http、https 或 socks5", time.Second)
	app.Press("role:button 取消")
	app.WaitFor("text:不使用代理", time.Second)
	app.Press("role:button 代理")
	app.Type("role:textbox 代理", "127.0.0.1:9000")
	app.Press("role:button 保存")
	app.WaitFor("text:127.0.0.1:9000", time.Second)
	app.Press("role:button 代理")
	app.Press("role:button 恢复默认")
	if app.Find("role:textbox 代理").Text != "" {
		t.Fatal("resetting the proxy should clear its draft")
	}
	app.Press("role:button 取消")
	app.WaitFor("text:127.0.0.1:9000", time.Second)
	app.Press("role:button 代理")
	app.Press("role:button 恢复默认")
	app.Press("role:button 保存")
	app.WaitFor("text:不使用代理", time.Second)

	app.Press("role:button DNS")
	app.Type("role:textbox DNS", "1.1.1.1")
	app.Press("role:button 保存")
	app.WaitFor("text:1.1.1.1", time.Second)
	app.Press("role:button DNS")
	app.Press("role:button 恢复默认")
	app.Press("role:button 保存")
	app.WaitFor("text:系统 DNS", time.Second)

	app.Press("role:switch 关闭证书验证")
	app.WaitFor("role:button 关闭验证（3）", time.Second)
	if !app.Find("role:button /^关闭验证（3）$/").Props.Disabled {
		t.Fatal("the confirmation should be disabled during the countdown")
	}
	if app.Find("role:switch 关闭证书验证").Props.Checked {
		t.Fatal("certificate checks went off before the delay")
	}
	app.FastForward(3 * time.Second)
	app.WaitForGone("role:button 关闭验证（1）", time.Second)
	app.Press("role:button /^关闭验证$/")
	app.WaitUntil(time.Second, func() bool { return app.Find("role:switch 关闭证书验证").Props.Checked })
	for range 2 {
		app.Back()
		app.FastForward(time.Second)
	}
	app.Press("role:button 账号管理")
	app.WaitFor("role:button 切换到用户 20", time.Second)
	app.Press("role:button 切换到用户 20")
	app.WaitFor("text:用户 20", time.Second)
	app.Press("role:button 设置")
	app.Press("role:button 高级")
	if !app.Find("role:switch 关闭证书验证").Props.Checked {
		t.Fatal("switching accounts reset the certificate check switch")
	}

	app.Press("role:switch 关闭证书验证")
	app.WaitUntil(time.Second, func() bool { return !app.Find("role:switch 关闭证书验证").Props.Checked })
}

func TestPlainBottomBarsAlign(t *testing.T) {
	for _, platform := range []core.OS{core.OSIOS, core.OSAndroid} {
		for _, scale := range []float32{1, 1.45} {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				if err := writeLocalState(cx.DataDir(), localState{DisableLiquidGlass: true, TextScale: scale}); err != nil {
					t.Fatal(err)
				}
				return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
					return newFakeBackend(), nil
				})(cx)
			}, nsgotest.Size(402, 874), nsgotest.Environment(core.Environment{
				OS: platform, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 26},
				SafeArea: core.Edges{Bottom: 34}, ReduceMotion: true,
			}))
			settle(app)
			homeY := app.Find("role:tab 首页").WindowFrame().Origin.Y
			if platform == core.OSIOS && scale == 1 && homeY != 874-34-54 {
				t.Errorf("iOS bottom bar height = %v, want 54", 874-34-homeY)
			}
			app.OpenLinks("coolmarket://feed/1")
			settle(app)
			postY := app.WaitFor("id:post-bar", time.Second).WindowFrame().Origin.Y
			if homeY != postY {
				t.Errorf("%v scale %v: home bar starts at %v, post bar at %v", platform, scale, homeY, postY)
			}
		}
	}
}

func TestIPhonePlainTabBarFitsLargestText(t *testing.T) {
	root := Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return newFakeBackend(), nil
	})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		state := filepath.Join(cx.DataDir(), "local-state.json")
		if err := os.WriteFile(state, []byte(`{"disableLiquidGlass":true,"textScale":1.45}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return root(cx)
	}, nsgotest.Size(402, 874), nsgotest.Environment(core.Environment{
		OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 26},
	}))
	settle(app)
	for _, label := range []string{"首页", "数码", "发现", "我的"} {
		tab := "role:tab " + label
		bounds := app.Find(tab).Bounds()
		text := app.Find(tab + " >> text:" + label)
		box := text.Bounds()
		if box.Size.Height+0.5 < text.TextStyle.LineHeight || box.Origin.Y+box.Size.Height > bounds.Origin.Y+bounds.Size.Height+0.5 {
			t.Errorf("%s label %v with line height %v is clipped by its tab %v", label, box, text.TextStyle.LineHeight, bounds)
		}
	}
}

func TestTextSizeSliderScalesTextAndPersists(t *testing.T) {
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return newFakeBackend(), nil
	}), nsgotest.Environment(core.Environment{OS: core.OSMacOS}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 外观")
	const follow, slider = `role:switch "跟随系统"`, "id:text-size"
	app.ScrollIntoView(slider)
	if !app.Find(follow).Props.Checked {
		t.Fatal("text size should follow the system by default")
	}
	before := app.Find("text:深色模式").TextStyle.Font.Size
	app.Press(follow)
	settle(app)
	app.ScrollIntoView(slider)
	app.Focus("role:adjustable 字体大小")
	app.Key("End")
	settle(app)
	if got, want := app.Find("text:深色模式").TextStyle.Font.Size, before*textScaleMax; math.Abs(float64(got-want)) > 0.01 {
		t.Fatalf("font size = %v, want %v", got, want)
	}
	if got := loadLocalState(dir).TextScale; math.Abs(float64(got-textScaleMax)) > 1e-4 {
		t.Fatalf("saved scale = %v", got)
	}
	app.ScrollIntoView(follow)
	app.Press(follow)
	settle(app)
	if got := app.Find("text:深色模式").TextStyle.Font.Size; got != before || loadLocalState(dir).TextScale != 0 {
		t.Fatalf("font size after following the system = %v, want %v", got, before)
	}
}

// Where the platform cannot show HDR photos, the preferences offer no choice
// about it.
func TestPreferencesOfferHDROnlyWhereItShows(t *testing.T) {
	defer func(support func(*core.Scope) bool) { nativeHDRSupport = support }(nativeHDRSupport)
	nativeHDRSupport = func(*core.Scope) bool { return false }
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return newFakeBackend(), nil
	}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 偏好设置")
	app.WaitFor("role:switch 实况音频", time.Second)
	if shows(app, "role:switch HDR显示") {
		t.Fatal("the HDR switch shows where HDR photos cannot")
	}
}
