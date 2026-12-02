package app

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTranslatedOptionMenuDismisses(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		category := core.NewSignal(cx, "")
		menu := optionMenu(cx, "动态类型", core.AlignEnd, feedSearchTypes, category.Get, category.Set)
		menu.TestID = "category"
		return core.View{Style: fill, Children: []core.Node{
			core.View{Style: core.Style{
				Position: core.Absolute, Top: core.Pt(24), Left: core.Pt(120),
				Animated: &core.AnimatedStyle{TranslateX: core.NewAnimatedValue(cx, -100)},
			}, Children: []core.Node{menu}},
			core.View{TestID: "outside", Style: core.Style{Position: core.Absolute, Top: core.Pt(24), Right: core.Pt(16),
				Width: core.Pt(48), Height: core.Pt(48)}, OnPress: func(core.PressEvent) {}},
		}}
	})
	const item = "label:酷图"
	open := func() {
		app.Press("id:category")
		app.FastForward(time.Second)
		app.Find(item)
	}
	closed := func() {
		app.FastForward(time.Second)
		if shows(app, item) {
			t.Fatal("the category menu remained open")
		}
	}
	open()
	app.Press("id:category")
	closed()
	open()
	app.Press("id:outside")
	closed()
	open()
	app.Press(item)
	closed()
	app.Find("label:动态类型，酷图")
}
