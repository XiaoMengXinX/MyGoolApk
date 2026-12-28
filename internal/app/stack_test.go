package app

import (
	"strconv"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPageStackIgnoresRepeatedCurrentTopic(t *testing.T) {
	for _, os := range []core.OS{core.OSIOS, core.OSAndroid} {
		t.Run(string(os), func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(newTheme())
				a := &App{size: core.NewMemo(cx, func() sizeClass { return compact })}
				a.wideLayout = core.NewSignal(cx, false)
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

func TestPageStackBlocksPressesDuringSlides(t *testing.T) {
	var stack *pageStack
	var shellPresses, settingsPresses, nestedPresses int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{size: core.NewMemo(cx, func() sizeClass { return compact })}
		a.wideLayout = core.NewSignal(cx, false)
		stack = a.newPageStack(cx)
		button := func(name string, count *int) core.Node {
			return tap(name, func() { (*count)++ }, fill, "", core.Text{Content: name})
		}
		return core.View{TestID: "root", Style: fill, Children: []core.Node{stack.view(cx, func(*core.Scope) core.Node {
			return button("profile", &shellPresses)
		}, func(_ *core.Scope, r route) core.Node {
			if r.kind == routeSettings {
				return button("settings", &settingsPresses)
			}
			return button("appearance", &nestedPresses)
		})}}
	}, nsgotest.Size(400, 700), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}))
	tapCenter := func() { app.Touch("id:root", core.Point{X: 200, Y: 65}).Lift() }
	app.Post(func() { stack.Push(route{kind: routeSettings}) })
	app.Settle()
	tapCenter()
	app.FastForward(100 * time.Millisecond)
	tapCenter()
	if shellPresses != 0 || settingsPresses != 0 {
		t.Fatal("press reached a page during the first push")
	}
	app.FastForward(pageMotion)
	tapCenter()
	app.Post(func() { stack.Push(route{kind: routeAppearanceSettings}) })
	app.Settle()
	app.FastForward(pageEntryDelay)
	tapCenter()
	if settingsPresses != 1 || nestedPresses != 0 {
		t.Fatal("press reached a page during the second push")
	}
	app.FastForward(pageMotion)
	tapCenter()
	app.Post(func() { stack.Pop() })
	app.Settle()
	app.FastForward(100 * time.Millisecond)
	tapCenter()
	if settingsPresses != 1 || nestedPresses != 1 {
		t.Fatal("press reached a page during pop")
	}
	app.FastForward(pageMotion)
	tapCenter()
	app.Post(func() { stack.Pop() })
	app.Settle()
	app.FastForward(100 * time.Millisecond)
	tapCenter()
	if settingsPresses != 2 || shellPresses != 0 {
		t.Fatalf("press counts during the last pop: shell=%d settings=%d nested=%d", shellPresses, settingsPresses, nestedPresses)
	}
	app.FastForward(pageMotion)
	tapCenter()
	if shellPresses != 1 {
		t.Fatal("the shell did not regain input")
	}
}

func TestPageStackKeepsSettledPredictiveBackStyle(t *testing.T) {
	var stack *pageStack
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{size: core.NewMemo(cx, func() sizeClass { return compact })}
		a.wideLayout = core.NewSignal(cx, false)
		stack = a.newPageStack(cx)
		return stack.view(cx, func(*core.Scope) core.Node { return core.Group{} },
			func(_ *core.Scope, r route) core.Node { return core.View{TestID: r.kind, Style: fill} })
	}, nsgotest.Size(400, 700), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}))
	push := func(kind string) {
		app.Post(func() { stack.Push(route{kind: kind}) })
		app.Settle()
		app.FastForward(pageEntryDelay)
	}
	layerStyle := func() nsgotest.ViewStyle {
		return app.Find("id:" + routeSettings).Parent.Parent.Style
	}
	push(routeSettings)
	app.FastForward(pageMotion)
	push(routeAppearanceSettings)
	app.FastForward(pageMotion)
	app.Post(stack.dropTop)
	app.Settle()
	settled := layerStyle()
	if settled.Transform.TranslateX != 0 || settled.Transition.Duration != 0 {
		t.Fatalf("revealed style: transform=%+v transition=%+v", settled.Transform, settled.Transition)
	}
	app.FastForward(time.Second)
	if got := layerStyle(); got.Transform != settled.Transform || got.Transition != settled.Transition {
		t.Fatalf("revealed style changed at rest: transform=%+v transition=%+v", got.Transform, got.Transition)
	}
	push(routeAppearanceSettings)
	if got := layerStyle(); got.Transform.TranslateX == 0 || got.Transition.Duration != pageMotion {
		t.Fatalf("covered style after push: transform=%+v transition=%+v", got.Transform, got.Transition)
	}
	app.Post(stack.dropTop)
	app.Settle()
	app.Post(func() { stack.Pop() })
	app.Settle()
	if got := layerStyle(); got.Transition.Duration != pageMotion {
		t.Fatalf("ordinary back transition = %s, want %s", got.Transition.Duration, pageMotion)
	}
}

func TestDesktopDetailPageUsesWideContent(t *testing.T) {
	for _, os := range []core.OS{core.OSMacOS, core.OSWindows, core.OSLinux} {
		t.Run(string(os), func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(newTheme())
				a := &App{size: core.NewMemo(cx, func() sizeClass { return expanded })}
				a.wideLayout = core.NewSignal(cx, false)
				a.nav = a.newPageStack(cx)
				a.nav.Push(route{kind: routeSettings})
				return a.nav.view(cx, func(*core.Scope) core.Node { return core.Group{} },
					func(*core.Scope, route) core.Node { return core.View{TestID: "settings-content", Style: fill} })
			}, nsgotest.Size(1650, 800), nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomDesktop}))
			app.FastForward(time.Second)
			if width := app.Find("settings-content").Frame.Size.Width; width != 960 {
				t.Errorf("detail content width = %g, want 960", width)
			}
		})
	}
}

func TestDesktopSplitterKeepsItsWidthWhenGlassChanges(t *testing.T) {
	dir := t.TempDir()
	var glass *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		glass = core.NewSignal(cx, true)
		liquidGlassKey.Provide(cx, glass)
		return core.Dynamic(func(cx *core.Scope) core.Node {
			glass.Get()
			a := &App{dir: dir, local: loadLocalState(dir), size: core.NewMemo(cx, func() sizeClass { return classOf(cx.Env().Window().Width) })}
			a.wideLayout = core.NewSignal(cx, false)
			a.nav = a.newPageStack(cx)
			return a.nav.view(cx, func(*core.Scope) core.Node { return core.View{TestID: "split-list", Style: fill} },
				func(*core.Scope, route) core.Node { return nil })
		})
	}, nsgotest.Size(1200, 800), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, OSVersion: core.OSVersion{Major: 27}}))
	const splitter = "id:desktop-splitter"
	left := func() core.Points { return app.Find(splitter).WindowFrame().Origin.X }
	initial := left()
	app.Resize(1100, 800)
	if got := left(); got != initial {
		t.Fatalf("default splitter width changed during resize: %g → %g", initial, got)
	}
	app.Resize(1200, 800)
	app.Post(func() { glass.Set(false) })
	app.Settle()
	if got := left(); got != initial {
		t.Fatalf("splitter moved on switching off glass: %g → %g", initial, got)
	}
	app.Pan(splitter, core.Point{X: 40}, core.Point{X: 70})
	if got := left(); got != initial+70 {
		t.Fatalf("splitter position after drag = %g, want %g\n%s", got, initial+70, app.Dump())
	}
	app.Post(func() { glass.Set(true) })
	app.Settle()
	if got := left(); got != initial+70 {
		t.Fatalf("splitter did not keep the saved width: %g", got)
	}
	app.Resize(900, 800)
	if got := left(); got > 900-railWidth-360 {
		t.Fatalf("splitter left less than 360pt for the detail pane: %g", got)
	}
	app.Resize(1200, 800)
	if got := left(); got != initial+70 {
		t.Fatalf("window resize overwrote the saved width: %g", got)
	}
}

func TestPageStackKeepsEmptySpaceInForeground(t *testing.T) {
	for _, os := range []core.OS{core.OSIOS, core.OSAndroid} {
		t.Run(string(os), func(t *testing.T) {
			var stack *pageStack
			var shellScope *core.Scope
			var profile, settings, nested int
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(newTheme())
				a := &App{
					size:    core.NewMemo(cx, func() sizeClass { return compact }),
					viewing: core.NewSignal[*viewer](cx, nil),
				}
				a.wideLayout = core.NewSignal(cx, false)
				stack = a.newPageStack(cx)
				return core.View{TestID: "root", Style: fill, Children: []core.Node{stack.view(cx, func(cx *core.Scope) core.Node {
					shellScope = cx
					button := tap("个人主页", func() { profile++ }, fill, "")
					button.PointerEvents = core.PointerEventsOn
					return button
				}, func(_ *core.Scope, r route) core.Node {
					if r.kind == routeAppearanceSettings {
						return tap("强调色", func() { nested++ }, core.Style{Width: core.Pct(100), Height: core.Pt(56)}, "")
					}
					rowStyle := core.Style{Width: core.Pct(100), Height: core.Pt(56)}
					appearance := tap("外观", func() { settings++ }, rowStyle, "")
					pictures := tap("图片设置", func() { settings++ }, rowStyle, "")
					appearance.PointerEvents, pictures.PointerEvents = core.PointerEventsOn, core.PointerEventsOn
					return column(fill.Merge(core.Style{Gap: 8}), "", appearance, pictures)
				})}}
			}, nsgotest.Size(400, 700), nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomPhone}))
			point := core.Point{X: 150, Y: 60}
			app.Touch("id:root", point).Lift()
			if profile != 1 {
				t.Fatalf("expected the tap to reach the profile before opening settings, got %d presses", profile)
			}
			app.Post(func() { stack.Push(route{kind: routeSettings}) })
			app.Settle()
			app.FastForward(time.Second)
			app.Settle()
			app.Post(func() {
				shellScope.Run(func() { stack.Push(route{kind: routeUser, id: "profile"}) })
			})
			app.Settle()
			if got := stack.currentRoute().kind; got != routeSettings {
				t.Fatalf("covered profile card replaced settings with %q", got)
			}
			app.Touch("id:root", point).Lift()
			if profile != 1 || settings != 0 {
				t.Fatalf("tap between settings triggered profile=%d, settings=%d", profile, settings)
			}
			app.Touch("id:root", core.Point{X: 150, Y: 32}).Lift()
			if settings != 1 {
				t.Fatal("foreground setting did not receive its own tap")
			}
			app.Post(func() { stack.Push(route{kind: routeAppearanceSettings}) })
			app.Settle()
			app.FastForward(time.Second)
			app.Settle()
			app.Touch("id:root", core.Point{X: 150, Y: 100}).Lift()
			if profile != 1 || settings != 1 || nested != 0 {
				t.Fatalf("blank tap in a nested page triggered profile=%d, settings=%d, appearance=%d", profile, settings, nested)
			}
		})
	}
}

func slidingStack(t *testing.T, size sizeClass) (*nsgotest.App, *pageStack) {
	width := core.Points(400)
	if size == expanded {
		width = 1000
	}
	var stack *pageStack
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{size: core.NewMemo(cx, func() sizeClass { return size })}
		a.wideLayout = core.NewSignal(cx, false)
		a.local.PredictiveBack = true
		stack = a.newPageStack(cx)
		return stack.view(cx, func(*core.Scope) core.Node { return core.View{TestID: "home", Style: fill} },
			func(_ *core.Scope, r route) core.Node { return core.View{TestID: r.kind, Style: fill} })
	}, nsgotest.Size(width, 700), nsgotest.ManualFrames(), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}))
	return app, stack
}

func TestPageStackMovesOnlyTheTwoSlidingPages(t *testing.T) {
	app, stack := slidingStack(t, compact)
	layer := func(id string) nsgotest.ViewStyle {
		return app.FindMounted("id:" + id).Parent.Parent.Style
	}
	push := func(kind string) {
		app.Post(func() { stack.Push(route{kind: kind}) })
		app.Advance(0)
	}
	push(routeFeed)
	app.FastForward(time.Second)
	push(routeUser)
	if old, next := layer(routeFeed), layer(routeUser); old.Transform.TranslateX != 0 || next.Transform.TranslateX != 400 {
		t.Errorf("before entrance: old=%v new=%v", old.Transform.TranslateX, next.Transform.TranslateX)
	}
	app.FastForward(50 * time.Millisecond)
	if !layer("home").Hidden {
		t.Error("push redrew the hidden home page")
	}
	if old, next := layer(routeFeed), layer(routeUser); old.Hidden || next.Hidden || old.Transform.TranslateX != -88 || next.Transform.TranslateX != 0 {
		t.Errorf("during entrance: old=%v new=%v", old.Transform.TranslateX, next.Transform.TranslateX)
	}
	app.FastForward(time.Second)
	if !layer(routeFeed).Hidden {
		t.Error("covered feed kept drawing")
	}
	app.Post(func() { stack.preview() })
	app.Advance(0)
	if !layer("home").Hidden || layer(routeFeed).Hidden || layer(routeFeed).Transition.Duration != 0 {
		t.Error("predictive back must reveal only the previous page without animating it")
	}
	app.Post(func() { stack.touched(core.TouchEvent{Phase: core.TouchStart}) })
	app.Advance(0)
	if !layer(routeFeed).Hidden {
		t.Error("touch after cancelled back kept the previous page visible")
	}
	app.Post(func() { stack.Pop() })
	app.FastForward(50 * time.Millisecond)
	if !layer("home").Hidden || layer(routeFeed).Hidden || layer(routeUser).Hidden {
		t.Error("pop should show just the user and feed pages")
	}
}

func TestPageStackKeepsBackgroundOnReplacement(t *testing.T) {
	for _, tc := range []struct {
		name  string
		size  sizeClass
		delay time.Duration
	}{
		{"immediate", compact, 0},
		{"mid-slide", compact, 100 * time.Millisecond},
		{"from-list", expanded, time.Second},
		{"pop-push", expanded, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, stack := slidingStack(t, tc.size)
			app.Post(func() { stack.Push(route{kind: routeFeed}) })
			app.Advance(0)
			app.FastForward(tc.delay)
			app.Post(func() {
				stack.fromList = tc.name == "from-list"
				if tc.name == "pop-push" {
					stack.Pop()
				}
				stack.Push(route{kind: routeUser})
			})
			app.Advance(0)
			feed := app.FindMounted("id:feed").Parent.Parent.Style
			if feed.Hidden || feed.Transform.TranslateX != 0 || feed.Transition.Duration != 0 {
				t.Errorf("background must fill the pane immediately: hidden=%v x=%v duration=%v", feed.Hidden, feed.Transform.TranslateX, feed.Transition.Duration)
			}
			if next := app.FindMounted("id:user").Parent.Parent.Style; next.Transform.TranslateX <= 0 {
				t.Errorf("new page entered too early")
			}
			if tc.size == expanded {
				if home := app.FindMounted("id:home").Parent.Parent.Style; home.Hidden || home.Transform.TranslateX != 0 {
					t.Error("replacement moved the list pane")
				}
				if stack.Depth() != 1 {
					t.Error("replacement kept the previous detail in the stack")
				}
			}
			app.FastForward(50 * time.Millisecond)
			if got := app.FindMounted("id:feed").Parent.Parent.Style; got.Hidden || got.Transform.TranslateX >= 0 || got.Transition.Duration != pageMotion {
				t.Error("previous detail did not move with its replacement")
			}
		})
	}
}
