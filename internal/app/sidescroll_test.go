package app

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestTopicChipsScrollHorizontallyWithWheel(t *testing.T) {
	old := hoverable
	hoverable = true
	t.Cleanup(func() { hoverable = old })
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{}
		return core.Scroll{TestID: "feed", Style: fill, Children: []core.Node{
			core.View{TestID: "topics", Children: []core.Node{a.chipsCard(cx, &backend.Card{Items: []backend.CardItem{
				{Title: "iPhone 15"}, {Title: "壁纸"}, {Title: "KernelSU模块"}, {Title: "数码日常"}, {Title: "AI兴趣小组"},
			}})}},
			core.View{Style: core.Style{Height: core.Pt(1000)}},
		}}
	}, nsgotest.Size(240, 400))
	wheel := func() (topics, feed core.Points) {
		app.Wheel("role:button iPhone 15", core.Point{Y: -40}, core.Modifiers{})
		app.Settle()
		return app.Find("topics").Children[0].Offset.X, app.Find("feed").Offset.Y
	}
	if topics, feed := wheel(); topics != 40 || feed != 0 {
		t.Errorf("overflowing topics moved to %g and the feed to %g, want 40 and 0", topics, feed)
	}
	app.Resize(650, 400)
	app.Settle()
	if _, feed := wheel(); feed != 40 {
		t.Errorf("feed moved to %g under topics that fit, want 40", feed)
	}
}
