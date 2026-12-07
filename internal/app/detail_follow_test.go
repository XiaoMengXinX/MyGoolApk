package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"app/internal/backend"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type authorFollowCall struct {
	uid    string
	follow bool
}

type authorFollowBackend struct {
	*fakeBackend
	calls   []authorFollowCall
	failure error
}

func (b *authorFollowBackend) SetUserFollow(_ context.Context, uid string, follow bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, authorFollowCall{uid, follow})
	return b.failure
}

func TestDetailAuthorFollow(t *testing.T) {
	b := &authorFollowBackend{fakeBackend: newFakeBackend()}
	b.uid = "1"
	app := start(t, b)
	openCard(app)
	settle(app)
	app.Press("role:button 关注")
	settle(app)
	if !shows(app, "role:button 取消关注") || !shows(app, "text:已关注") {
		t.Fatalf("the author is not shown as followed:\n%s", app.Dump())
	}
	app.Press("role:button 取消关注")
	if alerts := app.Alerts(); len(alerts) != 1 || alerts[0].Title != "取消关注？" {
		t.Fatalf("unfollow confirmation = %+v", alerts)
	}
	app.Answer(0)
	settle(app)
	if !shows(app, "role:button 取消关注") {
		t.Fatal("cancelling changed the follow state")
	}
	app.Press("role:button 取消关注")
	app.Answer(1)
	settle(app)
	if !shows(app, "role:button 关注") {
		t.Fatal("the author is still shown as followed")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if want := []authorFollowCall{{"9", true}, {"9", false}}; !slices.Equal(b.calls, want) {
		t.Errorf("follow requests = %+v, want %+v", b.calls, want)
	}
}

func TestDetailAuthorFollowFailure(t *testing.T) {
	b := &authorFollowBackend{fakeBackend: newFakeBackend(), failure: errors.New("request failed")}
	b.uid = "1"
	app := start(t, b)
	openCard(app)
	settle(app)
	app.Press("role:button 关注")
	settle(app)
	if !shows(app, "role:button 关注") || shows(app, "role:button 取消关注") {
		t.Fatal("a failed follow changed the button state")
	}
	if !shows(app, "text:关注失败：request failed") {
		t.Fatalf("the follow error is not shown:\n%s", app.Dump())
	}
}

func TestOwnPostAuthorHeader(t *testing.T) {
	b := newFakeBackend()
	b.uid = b.feed.Author.ID
	app := start(t, b)
	openCard(app)
	settle(app)
	if shows(app, "role:button 关注") || shows(app, "role:button 取消关注") {
		t.Fatal("own post offers an author follow action")
	}
}

func TestSignedInAuthorFollowCanUseLocalData(t *testing.T) {
	b := &authorFollowBackend{fakeBackend: newFakeBackend()}
	b.uid = "1"
	var dir string
	app := nsgotest.Start(t, Root(func(dataDir, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
		dir = dataDir
		return b, nil
	}))
	settle(app)
	app.Press("role:tab 我的")
	app.Press("role:button 设置")
	app.Press("role:button 本地数据")
	const option = "role:switch 登录后也使用本地关注"
	if app.Find(option).Props.Checked {
		t.Fatal("signed-in users should start with account follows")
	}
	app.Press(option)
	app.Back()
	app.WaitFor("role:button 本地数据", time.Second)
	app.Back()
	app.WaitFor("role:tab 首页", time.Second)
	app.Press("role:tab 首页")
	settle(app)
	openCard(app)
	app.Press("role:button 关注")
	app.WaitFor("text:已关注 >> nth=0", time.Second)
	if s := loadLocalState(dir); !s.FollowOnDevice || len(s.LocalFollows) != 1 || s.LocalFollows[0].ID != b.feed.Author.ID {
		t.Errorf("device follow = %+v", s.LocalFollows)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.calls) != 0 {
		t.Errorf("sent account follow requests: %+v", b.calls)
	}
}
