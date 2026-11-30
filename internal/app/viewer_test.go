package app

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestViewerBackdropTapCloses(t *testing.T) {
	b := newFakeBackend()
	b.feed.Images = []backend.Image{{Width: 120, Height: 650}, {Width: 120, Height: 650}}
	app := start(t, b)
	app.Press("role:button 查看第 1 张图片 >> nth=1")
	app.FastForward(time.Second)
	view := app.Find("image-viewer")
	at := core.Point{X: 10, Y: view.Frame.Size.Height / 2}
	drag := app.Touch("image-viewer", at)
	drag.Move(core.Point{X: 42, Y: at.Y})
	drag.Move(at)
	drag.Lift()
	app.FastForward(time.Second)
	if !shows(app, "image-viewer") {
		t.Fatal("dragging in the margin dismissed the viewer")
	}
	app.Touch("image-viewer", at).Lift()
	app.FastForward(time.Second)
	if shows(app, "image-viewer") {
		t.Fatal("tapping the margin left the viewer open")
	}
}

func TestViewerShowsLongOriginalAtDifferentWidths(t *testing.T) {
	for _, width := range []int{798, 1088, 1206} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			im := backend.Image{URL: "https://image.coolapk.com/feed/long.jpg", Width: width, Height: 7621}
			store := newImageStore(t.TempDir(), "")
			path := store.pathOf(im.URL)
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			var density core.Points
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				density = core.Points(max(cx.Env().PixelRatio(), 1))
				a := &App{cx: cx, images: store, size: core.NewMemo(cx, func() sizeClass { return compact })}
				return core.View{TestID: "viewer", Style: fill, Children: []core.Node{
					a.viewerPage(cx, &viewer{images: []viewerImage{{Image: im}}})}}
			})
			var zoomSelector string
			var original *nsgotest.View
			var checkBounds func(*nsgotest.View)
			checkBounds = func(v *nsgotest.View) {
				if strings.Contains(v.Image.Source.URI, path) {
					original = v
				}
				if v.Kind == nsgotest.KindScroll && v.Scroll.MaxZoomScale > 1 {
					zoomSelector = "view:" + strconv.FormatUint(uint64(v.ID), 10)
					if v.Content.Width >= v.Frame.Size.Width || v.Content.Height != v.Frame.Size.Height {
						t.Errorf("long image bounds include its side margins: content=%+v viewport=%+v", v.Content, v.Frame.Size)
					}
				}
				for _, child := range v.Children {
					checkBounds(child)
				}
			}
			checkBounds(app.Find("viewer"))
			if original == nil {
				t.Fatalf("the long picture has no original source:\n%s", app.Dump())
			}
			if size := original.Frame.Size; size.Width*density < core.Points(width)-1 || size.Height*density < core.Points(im.Height)-1 {
				t.Errorf("the original was laid out for downsizing: %+v at density %v", size, density)
			}
			if original.Image.Sampling != core.ImageSamplingSmooth {
				t.Error("the original does not use smooth scaling")
			}
			originalID := original.ID
			app.PinchZoom(zoomSelector, 2.5)
			original = nil
			checkBounds(app.Find("viewer"))
			if original == nil || original.ID != originalID || original.Image.Sampling != core.ImageSamplingSmooth {
				t.Fatal("zooming replaced the full-size image or changed its sampling")
			}
		})
	}
}
