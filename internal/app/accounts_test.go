package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type switchingBackend struct {
	*fakeBackend
	other    *switchingBackend
	coldBoot atomic.Pointer[bool]
}

func (b *switchingBackend) RefreshSession(_ context.Context, coldBoot bool) error {
	b.coldBoot.Store(&coldBoot)
	return nil
}

func (b *switchingBackend) SavedAccounts() []backend.Author {
	return []backend.Author{{ID: b.uid, Name: "用户 " + b.uid}, {ID: b.other.uid, Name: "用户 " + b.other.uid}}
}

func (b *switchingBackend) SwitchAccount(uid string) (backend.Backend, error) {
	if uid == b.other.uid {
		return b.other, nil
	}
	return b, nil
}

func TestSwitchAccountRebuildsThePersonalPages(t *testing.T) {
	first := &switchingBackend{fakeBackend: newFakeBackend()}
	second := &switchingBackend{fakeBackend: newFakeBackend()}
	first.uid, second.uid = "10", "20"
	first.other, second.other = second, first
	app := start(t, first)
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 账号管理")
	settle(app)
	app.Press("role:button 切换到用户 20")
	settle(app)
	if launch, switched := first.coldBoot.Load(), second.coldBoot.Load(); launch == nil || !*launch || switched == nil || *switched {
		t.Fatal("only the initial account should request cold launch data")
	}
	if !shows(app, "text:用户 20") || shows(app, "text:用户 10") || shows(app, "text:账号管理") {
		t.Fatalf("switch should go to the new account's My page\n%s", app.Dump())
	}
	app.Press("role:button 我的主页")
	settle(app)
	app.Press("role:button 编辑资料")
	settle(app)
	if !shows(app, "text:个人签名") {
		t.Fatalf("edit button did not open profile settings\n%s", app.Dump())
	}
}

func TestProfileEditIsOnlyOnThePersonalPage(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, b)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	settle(app)
	if shows(app, "role:button 编辑资料") {
		t.Fatal("settings contains a profile edit button")
	}
	app.OpenLinks("coolmarket://u/9")
	settle(app)
	if shows(app, "role:button 编辑资料") || !shows(app, "role:button 更多") {
		t.Fatal("another user's profile should show the more menu and omit the edit action")
	}
}

func TestAccountShortcutsUpdateTheMyPage(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	app := start(t, b)
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 更多功能")
	app.Press("role:button 自定义")
	if !app.Find("role:button 添加我的装备").Props.Disabled {
		t.Fatal("adding a ninth shortcut should be disabled")
	}
	app.Press("role:button 移除我的赞")
	if app.Find("role:button 添加我的装备").Props.Disabled {
		t.Fatal("removing a shortcut should free a slot")
	}
	app.Press("role:button 添加我的装备")
	app.Press("role:button 完成")
	app.Back()
	app.FastForward(time.Second)
	settle(app)
	if shows(app, "role:button 我的赞") || !shows(app, "role:button 我的装备") {
		t.Fatal("replacing a shortcut did not update the My page")
	}
	app.Press("role:button 更多功能")
	if !shows(app, "role:button 我的赞") {
		t.Fatal("the shortcut should remain available in More")
	}
}

func TestProfileSharePrefillsAnUnsentLink(t *testing.T) {
	app, b := newEditorTestApp(t)
	app.OpenLinks("coolmarket://u/9")
	app.WaitFor("role:button 更多", time.Second)
	app.Press("role:button 更多")
	app.Press("role:button 分享")
	app.WaitFor("role:button 复制链接", time.Second)
	app.Press("role:button 私信分享")
	app.Press("role:button 测试联系人")
	app.WaitFor("role:textbox 私信", time.Second)
	select {
	case <-b.sent:
		t.Fatal("choosing a recipient sent the profile link")
	default:
	}
	app.Press("role:button 发送")
	select {
	case draft := <-b.sent:
		if draft.Text != "https://www.coolapk.com/u/9" || draft.SharedFeed != nil {
			t.Fatalf("unexpected profile draft: %+v", draft)
		}
	case <-time.After(time.Second):
		t.Fatal("the profile link draft was not sent")
	}
}

func TestQRScannerOpensAnAccountFromAnAlbumImage(t *testing.T) {
	for _, os := range []core.OS{core.OSAndroid, core.OSIOS} {
		t.Run(string(os), func(t *testing.T) {
			b := newFakeBackend()
			b.uid = "10"
			app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
				return b, nil
			}), nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomPhone}))
			settle(app)
			app.Press("role:tab 我的")
			app.Press("role:button 扫一扫")

			png, err := qrCodePNG(profileLink("9"))
			if err != nil {
				t.Fatal(err)
			}
			app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
				return []core.PickedFile{{Name: "profile.png", MIME: "image/png", Data: png}}
			}
			app.Press("role:button 从相册读取")
			app.WaitFor("role:button 私信", time.Second)
			if shows(app, "role:button 从相册读取") {
				t.Fatal("the scanner remained visible after opening the profile")
			}
		})
	}
}

func TestIPhoneQRScannerUsesPageNavigation(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.Press("role:tab 我的")
	app.Press("role:button 扫一扫")
	app.Find("role:button 从相册读取")
	if shows(app, "role:dialog") || shows(app, "text:从相册读取") {
		t.Fatal("the iPhone scanner should be a page with an icon-only album button")
	}
	var picks int
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		picks++
		return nil
	}
	app.Press("role:button 从相册读取")
	app.Press("role:button 从相册读取")
	if picks != 2 {
		t.Fatalf("album opened %d times after cancelling twice", picks)
	}
	app.Back()
	app.Find("role:button 扫一扫")
	if shows(app, "role:button 从相册读取") {
		t.Fatal("the scanner remained visible after returning")
	}
}

func TestDesktopHidesScannerEntrypoints(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Press("role:tab 我的")
	if shows(app, "role:button 扫一扫") {
		t.Fatal("the desktop My page offers a scanner")
	}
	app.Press("role:button 更多功能")
	if shows(app, "role:button 扫一扫") {
		t.Fatal("the desktop shortcuts offer a scanner")
	}
	app.Press("role:button 自定义")
	if shows(app, "text:扫一扫") {
		t.Fatal("desktop users can add a scanner shortcut")
	}
}

type profileImageWrite struct {
	kind   backend.ProfileImage
	file   backend.UploadImage
	finish chan struct{}
}

type profileImageBackend struct {
	*fakeBackend
	writes chan profileImageWrite
}

func (b *profileImageBackend) UpdateProfileImage(ctx context.Context, kind backend.ProfileImage, file backend.UploadImage) (string, error) {
	finish := make(chan struct{})
	b.writes <- profileImageWrite{kind, file, finish}
	select {
	case <-finish:
		return "asset:emoji/微笑.png", ctx.Err()
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestProfileImagesUploadOnlyAfterApplyingTheCrop(t *testing.T) {
	b := &profileImageBackend{fakeBackend: newFakeBackend(), writes: make(chan profileImageWrite, 1)}
	b.uid = "10"
	app := start(t, b)
	app.OpenLinks("coolmarket://u/10")
	app.WaitFor("role:button 编辑资料", time.Second)
	app.Press("role:button 编辑资料")
	app.WaitFor("role:button 头像", time.Second)
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewGray(image.Rect(0, 112, 1180, 1312))); err != nil {
		t.Fatal(err)
	}
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		return []core.PickedFile{{Name: "large.png", MIME: "image/png", Data: data.Bytes()}}
	}
	for _, tc := range []struct {
		label string
		kind  backend.ProfileImage
		size  int
	}{{"头像", backend.ProfileAvatar, 600}, {"主页背景", backend.ProfileCover, 1080}} {
		app.Press("role:button " + tc.label)
		app.WaitFor("role:button 应用裁剪", time.Second)
		select {
		case <-b.writes:
			t.Fatal("selecting an image uploaded it before crop confirmation")
		default:
		}
		app.Press("role:button 应用裁剪")
		app.WaitForGone("role:button 应用裁剪", 2*time.Second)
		select {
		case write := <-b.writes:
			close(write.finish)
			file := write.file
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(file.Data))
			if err != nil || write.kind != tc.kind || cfg.Width != tc.size || cfg.Height != tc.size ||
				file.Width != cfg.Width || file.Height != cfg.Height || file.MIME != "image/jpeg" {
				t.Fatalf("invalid %s payload, dimensions=%dx%d, type=%s, error=%v", tc.label, file.Width, file.Height, file.MIME, err)
			}
		default:
			t.Fatalf("%s was not uploaded after applying crop", tc.label)
		}
		app.WaitFor("text:图片已更新", 2*time.Second)
		app.FastForward(noticeLifetime + time.Second)
	}
}

func TestDesktopProfileCropStaysInTheDetailPane(t *testing.T) {
	b := newFakeBackend()
	b.uid = "10"
	const width = 1200
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return b, nil
	}), nsgotest.Size(width, 800), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	settle(app)
	app.OpenLinks("coolmarket://u/10")
	app.FastForward(time.Second)
	app.Press("role:button 编辑资料")
	app.FastForward(time.Second)
	app.WaitFor("role:button 头像", time.Second)

	data, err := qrCodePNG(profileLink("10"))
	if err != nil {
		t.Fatal(err)
	}
	app.PickImages = func(nsgotest.ImagePick) []core.PickedFile {
		return []core.PickedFile{{Name: "profile.png", MIME: "image/png", Data: data}}
	}
	for _, tc := range []struct{ row, title string }{{"头像", "裁剪头像"}, {"主页背景", "裁剪主页背景"}} {
		app.Press("role:button " + tc.row)
		dialog := "role:dialog " + tc.title
		app.WaitFor(dialog, time.Second)
		bounds := app.Find(dialog).WindowFrame()
		paneLeft := railWidth + desktopListWidth
		if bounds.Origin.X != paneLeft || bounds.Size.Width != width-paneLeft {
			t.Fatalf("%s bounds = %+v, want the detail pane", tc.title, bounds)
		}
		app.Key("escape")
		app.WaitForGone(dialog, time.Second)
	}
}

type profileWithoutAccountCache struct {
	*fakeBackend
	userCalls atomic.Int32
}

func (b *profileWithoutAccountCache) User(ctx context.Context, uid string) (backend.UserProfile, error) {
	if b.userCalls.Add(1) == 1 {
		return backend.UserProfile{}, errors.New("account preload failed")
	}
	p, err := b.fakeBackend.User(ctx, uid)
	p.Bio = "已有个人签名"
	return p, err
}

func (b *profileWithoutAccountCache) OwnProfileDetails(context.Context) (backend.ProfileDetails, error) {
	return backend.ProfileDetails{Name: "用户 10", Bio: "已有个人签名"}, nil
}

func TestLoadingProfileEditorKeepsProfileWhenAccountPreloadFailed(t *testing.T) {
	b := &profileWithoutAccountCache{fakeBackend: newFakeBackend()}
	b.uid = "10"
	app := start(t, b)
	app.OpenLinks("coolmarket://u/10")
	app.WaitFor("role:button 编辑资料", time.Second)
	app.Press("role:button 编辑资料")
	app.WaitFor("role:button 个人签名", time.Second)
	app.Back()
	app.FastForward(time.Second)
	app.Find("text:已有个人签名")
}

type usernameReturnBackend struct {
	*fakeBackend
	profileReads atomic.Int32
}

func (b *usernameReturnBackend) OwnProfileDetails(context.Context) (backend.ProfileDetails, error) {
	switch b.profileReads.Add(1) {
	case 1:
		return backend.ProfileDetails{Name: "旧用户名", Bio: "原签名"}, nil
	case 2:
		return backend.ProfileDetails{}, errors.New("Get https://api.coolapk.com/v6/user/profile?uid=10: request failed")
	default:
		return backend.ProfileDetails{Name: "新用户名", Bio: "原签名"}, nil
	}
}

func TestProfileUsernameReturnKeepsDetailsWhenRefreshFails(t *testing.T) {
	b := &usernameReturnBackend{fakeBackend: newFakeBackend()}
	b.uid = "10"
	app := start(t, b)
	app.OpenLinks("coolmarket://u/10")
	app.WaitFor("role:button 编辑资料", time.Second)
	app.Press("role:button 编辑资料")
	app.WaitFor("role:button 用户名 >> text:旧用户名", time.Second)
	app.Press("role:button 用户名")
	app.WaitFor("id:site-web", time.Second)
	app.Back()
	app.WaitFor("text:无法加载个人资料", time.Second)
	app.Find("role:button 用户名 >> text:旧用户名")
	app.Find("role:button 个人签名 >> text:原签名")
	app.Press("role:button 重试")
	app.WaitFor("role:button 用户名 >> text:新用户名", time.Second)
}
