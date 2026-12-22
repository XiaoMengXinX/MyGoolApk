package app

import (
	"strconv"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

// An iPhone's window widens in iPhone Mirroring and as the device unfolds.
func TestIPhoneLayoutFollowsWindowWidth(t *testing.T) {
	for _, version := range []int{18, 27} {
		t.Run(strconv.Itoa(version), func(t *testing.T) { iPhoneLayoutFollowsWindowWidth(t, version) })
	}
}

func iPhoneLayoutFollowsWindowWidth(t *testing.T, version int) {
	root := Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return &columnPages{fakeBackend: newFakeBackend()}, nil
	})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{HomeChannelOrder: []string{"headline", "follow"}}); err != nil {
			t.Fatal(err)
		}
		return root(cx)
	}, nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{
		OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: version}, SafeArea: core.Edges{Top: 44}, ReduceMotion: true,
	}))
	settle(app)
	app.WaitFor("text:动态100", time.Second)
	// The destinations are a rail in a wide window, and a bar under a narrow one.
	rail := func() bool {
		bars := app.Query("role:tablist 酷安")
		return len(bars) == 1 && bars[0].WindowFrame().Size.Width <= railWidth
	}
	backX := func() core.Points { return app.Find("role:button 返回").WindowFrame().Origin.X }
	const card = "role:button 查看帖子"

	if rail() {
		t.Fatal("a narrow window shows the rail")
	}
	app.Press(card + " >> nth=0")
	settle(app)
	if backX() > 16 {
		t.Fatalf("a narrow window's page starts at %v", backX())
	}

	app.Resize(1000, 800)
	settle(app)
	list := app.Find(card + " >> nth=0").WindowFrame()
	if !rail() || list.Origin.X != railWidth {
		t.Fatalf("a wide window shows the rail: %v, its list at %v", rail(), list)
	}
	if edge := list.Origin.X + list.Size.Width; backX() < edge {
		t.Fatalf("the open page starts at %v, over the list ending at %v", backX(), edge)
	}
	app.Press(card + " >> nth=1")
	settle(app)
	if n := len(app.QueryMounted("role:button 返回")); n != 1 {
		t.Fatalf("a post opened from the list left %d pages", n)
	}

	app.Resize(700, 800)
	settle(app)
	if !rail() || backX() < railWidth || backX() > railWidth+16 {
		t.Fatalf("a medium window shows the rail: %v, its page at %v", rail(), backX())
	}
	app.Press("role:button 返回")
	settle(app)
	if n := len(app.QueryMounted("role:button 返回")); n != 0 {
		t.Fatalf("going back left %d pages", n)
	}
}

// A landscape iPhone has its sensor housing at the window's left.
func TestGlassRailClearsLeftSafeArea(t *testing.T) {
	app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return newFakeBackend(), nil
	}), nsgotest.Size(874, 402), nsgotest.Environment(core.Environment{
		OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 27}, SafeArea: core.Edges{Left: 62, Right: 62, Bottom: 20}, ReduceMotion: true,
	}))
	settle(app)
	if rail := app.Find("role:tablist 酷安").WindowFrame(); rail.Origin.X < 62 || rail.Size.Width != 68 {
		t.Fatalf("the rail is at %v", rail)
	}
}

// openLandscapePost opens a post on an iPhone, then turns it on its side.
func openLandscapePost(t *testing.T, width core.Points) (*nsgotest.App, core.Environment) {
	b := &columnPages{fakeBackend: newFakeBackend()}
	b.uid = "1"
	env := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 27}, ReduceMotion: true}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{HomeChannelOrder: []string{"headline", "follow"}}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(402, 874), nsgotest.Environment(env))
	settle(app)
	app.WaitFor("text:动态100", time.Second)
	app.Press("role:button 查看帖子 >> nth=0")
	settle(app)
	env.SafeArea = core.Edges{Left: 62, Right: 62, Bottom: 20}
	app.SetEnvironment(env)
	app.Resize(width, 402)
	settle(app)
	return app, env
}

// A landscape iPhone's keyboard leaves less than half of the window.
func TestLandscapeCommentStaysOverKeyboard(t *testing.T) {
	// The system's keyboard, and a taller one from another maker.
	for _, keyboard := range []core.Points{220, 242} {
		for _, width := range []core.Points{874, 667} {
			app, env := openLandscapePost(t, width)
			app.Press("role:button 写评论")
			settle(app)
			env.KeyboardHeight = keyboard
			app.SetEnvironment(env)
			settle(app)
			bottom := 402 - keyboard - 2*shortDialogPadding // the dialog's margin and padding
			for _, sel := range []string{"id:comment-editor", "role:button 发送"} {
				f := app.Find(sel).WindowFrame()
				if f.Origin.Y < 2*shortDialogPadding || f.Origin.Y+f.Size.Height > bottom {
					t.Errorf("keyboard %v, width %v: %s at %v ends past %v", keyboard, width, sel, f, bottom)
				}
			}
		}
	}
}

func TestLandscapePageClearsRightSafeArea(t *testing.T) {
	app, _ := openLandscapePost(t, 874)
	if x := app.Find("role:button 返回").WindowFrame().Origin.X; x < 62+railWidth+300 {
		t.Errorf("the page starts at %v, over the list", x)
	}
	more := app.Find("role:button 更多").WindowFrame()
	if edge := more.Origin.X + more.Size.Width; edge > 874-62 {
		t.Errorf("the page's last button ends at %v, in the right safe area", edge)
	}
}
