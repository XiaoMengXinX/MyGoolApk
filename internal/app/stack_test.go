package app

import (
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPageStackIgnoresRepeatedCurrentTopic(t *testing.T) {
	for _, os := range []core.OS{core.OSIOS, core.OSAndroid} {
		t.Run(string(os), func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(newTheme())
				a := &App{size: core.NewMemo(cx, func() sizeClass { return compact })}
				a.nav = a.newPageStack(cx)
				return column(fill, "",
					tap("open topic", func() { a.openTopic("话题甲") }, core.Style{}, "", core.Text{Content: "话题甲"}),
					tap("open another topic", func() { a.openTopic("话题乙") }, core.Style{}, "", core.Text{Content: "话题乙"}),
					tap("go back", func() { a.nav.Pop() }, core.Style{}, "", core.Text{Content: "返回"}),
					core.Text{ContentFunc: func() string { return "Depth " + strconv.Itoa(a.nav.Depth()) }})
			}, nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomPhone}))
			app.Press("role:button open topic")
			app.Press("role:button open topic")
			app.Find("text:Depth 1")
			app.Press("role:button open another topic")
			app.Find("text:Depth 2")
			app.Press("role:button go back")
			app.Find("text:Depth 1")
			app.Press("role:button open another topic")
			app.Find("text:Depth 2")
		})
	}
}
