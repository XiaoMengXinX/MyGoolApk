package app

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNoticeKeepsNewestThreeAndCloses(t *testing.T) {
	var a *App
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a = &App{cx: cx, toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
		return core.Group{core.View{Style: fill}, a.rootToasts()}
	})
	app.Post(func() {
		for _, text := range []string{"第一条", "第二条", "第三条", "第四条", "第四条"} {
			a.notice(text)
		}
	})
	app.Settle()
	if shows(app, "text:第一条") || !shows(app, "text:第二条") || !shows(app, "text:第三条") || len(app.Query("text:第四条")) != 1 {
		t.Fatalf("notice stack does not contain the newest three distinct notices:\n%s", app.Dump())
	}
	notice := app.Find("role:alert 第四条")
	if notice.Style.Transition.Duration != noticeMotion.Duration {
		t.Fatal("notice is missing its entrance transition")
	}
	card := app.Find("text:第四条").Parent
	if card.Style.Effects == nil || len(card.Style.Effects.Shadows) == 0 {
		t.Fatal("notice is missing its shadow")
	}
	cardBounds, motionBounds := card.Bounds(), notice.Bounds()
	if cardBounds.Origin.Y <= motionBounds.Origin.Y || cardBounds.Origin.Y+cardBounds.Size.Height >= motionBounds.Origin.Y+motionBounds.Size.Height {
		t.Fatal("notice shadow has no room above or below the card during the transition")
	}
	app.Press("role:alert 第四条 >> role:button 关闭提示")
	if shows(app, "text:第四条") {
		t.Fatal("closing a notice left it visible")
	}
	app.Post(func() { a.notice("第五条") })
	app.Settle()
	app.FastForward(3 * time.Second)
	if got := app.Find("role:alert 第五条").Style.Transition.Duration; got != noticeMotion.ExitDuration {
		t.Fatalf("notice exit transition = %v, want %v", got, noticeMotion.ExitDuration)
	}
	app.Advance(noticeMotion.ExitDuration)
	if shows(app, "text:第五条") {
		t.Fatal("notice did not expire")
	}
}

// TestNoticeShowsOverTheOpenModal shows a notice raised in an open sheet in
// the sheet's layer, over it, and one raised as the sheet closes in the
// root's.
func TestNoticeShowsOverTheOpenModal(t *testing.T) {
	var a *App
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a = &App{cx: cx, toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
		open = core.NewSignal(cx, true)
		return core.Group{
			core.View{Style: fill},
			core.Modal{Children: []core.Node{core.View{TestID: "sheet", Style: fill}, a.modalToasts(open.Get)}},
			a.rootToasts(),
		}
	})
	layerOf := func(text string) *nsgotest.View { return modalAround(app.Find("text:" + text)) }
	app.Post(func() { a.notice("已复制回执码") })
	app.Settle()
	if layer := layerOf("已复制回执码"); layer == nil || layer != modalAround(app.Find("id:sheet")) {
		t.Fatalf("a notice in an open sheet shows in layer %v, want the sheet's", layer)
	}
	app.Post(func() {
		open.Set(false)
		a.notice("已删除")
	})
	app.Settle()
	if layer := layerOf("已删除"); layer != nil {
		t.Fatalf("a notice as the sheet closes shows in a modal, want the root")
	}
}

// modalAround is the modal layer v is in.
func modalAround(v *nsgotest.View) *nsgotest.View {
	for ; v != nil; v = v.Parent {
		if v.Kind == nsgotest.KindModal {
			return v
		}
	}
	return nil
}
