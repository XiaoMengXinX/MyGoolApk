package app

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestAndroidSheetDragLeavesTheListScrollable(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		open := core.NewSignal(cx, true)
		a := &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }), toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
		return a.bottomSheetWithHeader(open.Get, func() { open.Set(false) },
			core.Text{TestID: "sheet-title", Content: "收藏到", Style: textStyle(textBody, 500)},
			core.Scroll{TestID: "sheet-list", Style: core.Style{Height: core.Pt(220)}, Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(600)}},
			}})
	}, nsgotest.Environment(core.Environment{OS: core.OSAndroid}), nsgotest.Size(360, 760))
	grip := app.WaitFor("id:sheet-grip", time.Second)
	list := app.Find("id:sheet-list")
	app.WaitUntil(time.Second, func() bool { return grip.WindowFrame().Origin.Y == grip.Bounds().Origin.Y })
	top := grip.WindowFrame().Origin.Y

	app.DragAt("id:sheet-list", core.Point{X: 140, Y: 150}, core.Point{Y: -100})
	if list.Offset.Y <= 0 || grip.WindowFrame().Origin.Y != top {
		t.Fatal("the list drag did not scroll independently of the sheet")
	}
	app.DragAt("id:sheet-title", core.Point{X: 20, Y: 12}, core.Point{Y: 34}, core.Point{Y: 150})
	app.WaitForGone("role:dialog", time.Second)
}

func TestAndroidActionSheetFollowsDragFromItsContent(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		open := core.NewSignal(cx, true)
		a := &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }), toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
		return a.sheet(open.Get, func() { open.Set(false) }, "bg-surface-container-low", sheetSidePadding, sheetDragSurface, nil,
			core.View{TestID: "action", Style: core.Style{Height: core.Pt(200)}})
	}, nsgotest.Environment(core.Environment{OS: core.OSAndroid}), nsgotest.Size(360, 760), nsgotest.ManualFrames())
	app.Advance(300 * time.Millisecond)
	panel := app.Find("role:dialog")
	start := panel.WindowFrame().Origin.Y
	finger := app.Touch("id:action", core.Point{X: 100, Y: 20})
	finger.Move(core.Point{X: 100, Y: 45})
	if moved := panel.WindowFrame().Origin.Y - start; moved != 25 {
		t.Fatalf("sheet followed by %vdp, want 25dp", moved)
	}
	finger.Move(core.Point{X: 100, Y: 45})
	finger.Lift()
	app.Advance(300 * time.Millisecond)
	if panel.WindowFrame().Origin.Y != start {
		t.Fatal("the sheet did not return after a short drag")
	}
	app.DragAt("id:action", core.Point{X: 100, Y: 20}, core.Point{Y: 35}, core.Point{Y: 100})
	app.Advance(300 * time.Millisecond)
	app.WaitForGone("role:dialog", time.Second)
}

func TestIOSSheetTracksDragAndRetainsItsExit(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		open := core.NewSignal(cx, true)
		closed := func() { open.Set(false) }
		return core.View{TestID: "host", Style: fill, Children: []core.Node{
			textButton("打开", func() { open.Set(true) }),
			bottomSheetOf(cx, open.Get, closed, nil, "bg-surface-container-low", sheetSidePadding, sheetDragHandle, nil,
				[]core.Node{core.View{TestID: "sheet-content", Style: core.Style{Height: core.Pt(200)}}}),
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS}), nsgotest.Size(360, 760), nsgotest.ManualFrames())
	app.Advance(350 * time.Millisecond)
	panel := app.Find("role:dialog")
	atRest := panel.WindowFrame().Origin.Y

	finger := app.Touch("id:sheet-content", core.Point{X: 80, Y: 40})
	finger.Move(core.Point{X: 80, Y: 67})
	if moved := panel.WindowFrame().Origin.Y - atRest; moved != 27 {
		t.Fatalf("sheet followed by %vdp, want 27dp", moved)
	}
	finger.Move(core.Point{X: 80, Y: 67})
	finger.Lift()
	app.Advance(250 * time.Millisecond)
	if panel.WindowFrame().Origin.Y != atRest {
		t.Fatal("sheet did not return after a short drag")
	}

	app.PressAt("id:host", core.Point{X: 180, Y: 250})
	if !shows(app, "role:dialog") {
		t.Fatal("sheet was removed before the exit animation")
	}
	app.Advance(250 * time.Millisecond)
	app.WaitForGone("role:dialog", time.Second)

	app.Press("role:button 打开")
	app.Advance(350 * time.Millisecond)
	app.DragAt("id:sheet-content", core.Point{X: 80, Y: 40}, core.Point{Y: 30}, core.Point{Y: 130})
	app.Advance(250 * time.Millisecond)
	app.WaitForGone("role:dialog", time.Second)
}
