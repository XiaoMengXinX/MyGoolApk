package app

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestNoticeShowsOverTheOpenModal shows a notice raised in an open sheet in
// the sheet's layer, over it, and one raised as the sheet closes in the
// root's.
func TestNoticeShowsOverTheOpenModal(t *testing.T) {
	var a *App
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = &App{cx: cx, toasts: ui.NewToaster(cx), toastLayers: newToastLayers(cx)}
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
