package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"app/internal/backend"
	"github.com/nsgo-dev/nsgo/core"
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
	app.Press("id:list >> role:button 关注")
	settle(app)
	if !shows(app, "id:list >> role:button 取消关注") || !shows(app, "text:已关注") {
		t.Fatalf("the author is not shown as followed:\n%s", app.Dump())
	}
	app.Press("id:list >> role:button 取消关注")
	if alerts := app.Alerts(); len(alerts) != 1 || alerts[0].Title != "取消关注？" {
		t.Fatalf("unfollow confirmation = %+v", alerts)
	}
	app.Answer(0)
	settle(app)
	if !shows(app, "id:list >> role:button 取消关注") {
		t.Fatal("cancelling changed the follow state")
	}
	app.Press("id:list >> role:button 取消关注")
	app.Answer(1)
	settle(app)
	if !shows(app, "id:list >> role:button 关注") {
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
	app.Press("id:list >> role:button 关注")
	settle(app)
	if !shows(app, "id:list >> role:button 关注") || shows(app, "role:button 取消关注") {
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
	if shows(app, "id:list >> role:button 关注") || shows(app, "role:button 取消关注") {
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
	app.Press("id:list >> role:button 关注")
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

type longDetailBackend struct {
	*authorFollowBackend
	body string
}

func (b *longDetailBackend) FeedDetail(ctx context.Context, query backend.FeedDetailQuery) (backend.Feed, error) {
	f, err := b.authorFollowBackend.FeedDetail(ctx, query)
	f.Content = b.body
	return f, err
}

func TestDetailAuthorScrollsToBar(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  core.Environment
	}{
		{"android", core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}},
		{"ios26", core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 26}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &longDetailBackend{
				authorFollowBackend: &authorFollowBackend{fakeBackend: newFakeBackend()},
				body:                strings.Repeat("这是一段用于测试顶栏过渡的正文内容。\n\n", 24),
			}
			b.uid = "1"
			app := nsgotest.Start(t, Root(func(_, _ string, _ backend.DeviceProfile) (backend.Backend, error) {
				return b, nil
			}), nsgotest.Environment(tc.env), nsgotest.Size(390, 844))
			settle(app)
			app.Press("role:button 账号")
			app.Press("role:button 设置")
			app.Press("role:button 偏好设置")
			app.Press("role:radio 滚动切换")
			settle(app)
			app.OpenLinks("coolmarket://feed/1")
			settle(app)

			// The bar names the post's kind; a tab below may say it too.
			titles := app.Query("text:/^动态$/")
			title := titles[0]
			for _, v := range titles[1:] {
				if v.WindowFrame().Origin.Y < title.WindowFrame().Origin.Y {
					title = v
				}
			}
			// title -> titleSlot -> authorRising -> topBarRow
			barRow := title.Parent.Parent.Parent
			barScope := fmt.Sprintf("view:%d >> ", barRow.ID)
			barY := barRow.Bounds().Origin.Y + barRow.Bounds().Size.Height/2
			titleY := title.Bounds().Origin.Y + title.Bounds().Size.Height/2
			if d := titleY - barY; d < -4 || d > 4 {
				t.Errorf("title vertical center = %.1f, bar center = %.1f", titleY, barY)
			}

			findBarFollow := func(label string) *nsgotest.View {
				views := app.Query(barScope + "role:button /^" + label + "$/")
				if len(views) == 0 {
					return nil
				}
				return views[0]
			}
			// Before scrolling, the bar's follow wrapper must reject touches and hide from a11y.
			barFollow := findBarFollow("关注")
			if barFollow == nil {
				t.Fatalf("missing top-bar follow button node:\n%s", app.Dump())
			}
			trailingX := barFollow.Parent.Parent.Bounds().Origin.X
			if !barFollow.Parent.Props.ElementsHidden || barFollow.Parent.Props.PointerEvents != core.PointerEventsNone {
				t.Fatalf("top-bar follow wrapper should be hidden before scroll: hidden=%v pe=%v",
					barFollow.Parent.Props.ElementsHidden, barFollow.Parent.Props.PointerEvents)
			}

			list := detailList(t, app.Find("id:post-body"))
			listSel := fmt.Sprintf("view:%d", list.ID)
			app.Scroll(listSel, 160)
			settle(app)

			// Scrolled past the inline author row: the bar's follow button takes touches
			// without shifting the trailing row.
			barFollow = findBarFollow("关注")
			if barFollow == nil {
				t.Fatalf("missing top-bar follow button after scroll:\n%s", app.Dump())
			}
			if got := barFollow.Parent.Parent.Bounds().Origin.X; got != trailingX {
				t.Errorf("trailing row jumped horizontally: before=%.1f after=%.1f", trailingX, got)
			}
			if barFollow.Parent.Props.ElementsHidden || barFollow.Parent.Props.PointerEvents == core.PointerEventsNone {
				t.Fatalf("top-bar follow wrapper should be active after scroll: hidden=%v pe=%v",
					barFollow.Parent.Props.ElementsHidden, barFollow.Parent.Props.PointerEvents)
			}
			app.Press(fmt.Sprintf("view:%d", barFollow.ID))
			settle(app)
			if findBarFollow("取消关注") == nil {
				t.Fatalf("pressing top bar follow button did not follow author:\n%s", app.Dump())
			}

			// Scrolling back to the top restores the title and hides the bar's controls.
			app.Scroll(listSel, -160)
			settle(app)
			barFollow = findBarFollow("取消关注")
			if barFollow == nil {
				t.Fatalf("missing top-bar follow button after returning to top:\n%s", app.Dump())
			}
			if !barFollow.Parent.Props.ElementsHidden || barFollow.Parent.Props.PointerEvents != core.PointerEventsNone {
				t.Errorf("top-bar follow wrapper remained active after scrolling back to top: hidden=%v pe=%v",
					barFollow.Parent.Props.ElementsHidden, barFollow.Parent.Props.PointerEvents)
			}
		})
	}
}
