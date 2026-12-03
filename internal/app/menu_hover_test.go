package app

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMenuTriggerShowsHover(t *testing.T) {
	old := hoverable
	hoverable = true
	t.Cleanup(func() { hoverable = old })
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		return actionPopup(core.PlaceBottom, core.AlignEnd, "发帖", menuIcon(&symbols.Add, "text-on-surface"),
			popupAction(&symbols.Comment, "发动态", func() {}))
	}, nsgotest.Size(360, 600))
	app.Hover("role:button 发帖")
	app.Settle()
	face := app.Find("role:button 发帖").Children[0]
	layer := face.Children[len(face.Children)-1]
	if layer.Style.Opacity <= 0 || layer.Style.CornerRadius != 24 || layer.Frame.Size != face.Frame.Size {
		t.Fatalf("menu trigger hover: radius=%g opacity=%g size=%+v, face=%+v\n%s",
			layer.Style.CornerRadius, layer.Style.Opacity, layer.Frame.Size, face.Frame.Size, app.Dump())
	}
}
