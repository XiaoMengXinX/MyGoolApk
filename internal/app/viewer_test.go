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

func TestViewerWaitsForScrollEndBeforeMountingHDR(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	hdr := backend.Image{URL: "https://image.coolapk.com/feed/photo-uhdr@900x600.jpg", Width: 900, Height: 600}
	original, preview := store.pathOf(hdr.URL), store.pathOf(thumbURL(hdr, thumbSmall))
	for _, file := range []string{original, preview} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, images: store, size: core.NewMemo(cx, func() sizeClass { return compact }),
			hdrDisplay: core.NewSignal(cx, true)}
		return a.viewerPage(cx, &viewer{images: []viewerImage{
			{Image: backend.Image{Width: 900, Height: 600}}, {Image: hdr},
		}})
	})
	const pager = "id:image-pager"
	width := app.Find(pager).Frame.Size.Width
	var contains func(*nsgotest.View, func(*nsgotest.View) bool) bool
	contains = func(view *nsgotest.View, match func(*nsgotest.View) bool) bool {
		if match(view) {
			return true
		}
		for _, child := range view.Children {
			if contains(child, match) {
				return true
			}
		}
		return false
	}
	hasHDR := func() bool {
		return contains(app.Find(pager), func(v *nsgotest.View) bool {
			return v.Component == hdrPhotoComponent || v.Image.Source.URI == original
		})
	}
	assertNoHDR := func() {
		t.Helper()
		if hasHDR() {
			t.Fatalf("HDR original is present during scrolling:\n%s", app.Dump())
		}
	}
	app.ScrollTo(pager, core.Point{X: width})
	app.WaitUntil(time.Second, func() bool {
		return contains(app.Find(pager), func(v *nsgotest.View) bool { return v.Image.Source.URI == preview })
	})
	assertNoHDR()
	app.ScrollTo(pager, core.Point{X: width / 2})
	app.Scroll(pager, width/2)
	app.WaitUntil(time.Second, hasHDR)
	app.ScrollTo(pager, core.Point{X: width / 2})
	assertNoHDR()
}

func TestViewerMountsOnlyTheSelectedAnimation(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	im := backend.Image{URL: "https://image.coolapk.com/feed/animation@496x200.gif", Width: 496, Height: 200}
	preview, original := store.pathOf(thumbURL(im, thumbSmall)), store.pathOf(im.URL)
	for _, file := range []string{preview, original} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		current := core.NewSignal(cx, false)
		a := &App{images: store}
		return core.View{TestID: "media", Style: fill, Children: append(a.viewerPictures(cx, viewerImage{Image: im}, current.Get, nil, nil),
			core.View{TestID: "select", Role: core.RoleButton, Style: core.Style{Height: core.Pt(48)}, OnPress: func(core.PressEvent) { current.Set(!current.Get()) }})}
	})
	var countImages func(*nsgotest.View, string) int
	countImages = func(view *nsgotest.View, path string) int {
		count := 0
		if view.Image.Source.URI == path {
			count++
		}
		for _, child := range view.Children {
			count += countImages(child, path)
		}
		return count
	}
	for step, want := range []int{0, 1, 0} {
		if got := countImages(app.Find("media"), original); got != want {
			t.Fatalf("viewer has %d original images, want %d:\n%s", got, want, app.Dump())
		}
		if want == 0 && countImages(app.Find("media"), preview) != 1 {
			t.Fatalf("adjacent page has no static preview:\n%s", app.Dump())
		}
		if step < 2 {
			app.Press("id:select")
		}
	}
}

func TestViewerLivePhotoAudioUsesPictureSetting(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	cover := "https://image.coolapk.com/feed/photo-livepic.jpg"
	if err := os.WriteFile(store.pathOf("live-video:"+cover)+".mp4", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, audio := range []bool{false, true} {
		t.Run(strconv.FormatBool(audio), func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a := &App{images: store, backend: newFakeBackend(), viewerShown: core.NewSignal(cx, true),
					local: localState{LivePhotoAudio: audio}}
				v := &viewer{images: []viewerImage{{Image: backend.Image{URL: cover}}}}
				inactive := func() bool { return false }
				video, _ := a.viewerLivePhoto(cx, v, func() int { return 0 }, inactive, inactive)
				return video(0)
			})
			if app.WaitFor("id:live-photo-video", time.Second).Video.Muted == audio {
				t.Fatalf("live photo mute state should be %v", !audio)
			}
		})
	}
}

func TestViewerShowsAdjacentWebPWithoutASeparateThumbnail(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	im := backend.Image{URL: "https://image.coolapk.com/feed/photo.webp", Width: 496, Height: 200}
	original := store.pathOf(im.URL)
	if err := os.WriteFile(original, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{images: store}
		inactive := func() bool { return false }
		return core.View{TestID: "adjacent", Style: fill, Children: a.viewerPictures(cx, viewerImage{Image: im}, inactive, inactive, nil)}
	})
	for _, child := range app.Find("adjacent").Children {
		if child.Image.Source.URI == original {
			return
		}
	}
	t.Fatalf("adjacent WebP has no image source:\n%s", app.Dump())
}

func TestImageSaveUsesEncodedFormat(t *testing.T) {
	for _, test := range []struct{ name, content, wantName, wantMIME string }{
		{"animation.jpg", "GIF89a", "animation.gif", "image/gif"},
		{"私信图片", "RIFF\x08\x00\x00\x00WEBPVP8X", "私信图片.webp", "image/webp"},
		{"image.APNG", "\x89PNG\r\n\x1a\n", "image.APNG", "image/png"},
		{"image", "\x00\x00\x00\x14ftypmif1\x00\x00\x00\x00avif", "image.avif", "image/avif"},
		{"image", "\x00\x00\x00\x14ftypmif1\x00\x00\x00\x00heic", "image.heic", "image/heic"},
	} {
		name, media := imageSaveInfo(test.name, []byte(test.content))
		if name != test.wantName || media != test.wantMIME {
			t.Errorf("imageSaveInfo(%q) = %q, %q, want %q, %q", test.name, name, media, test.wantName, test.wantMIME)
		}
	}
}

func TestViewerShowsLongOriginalAtDifferentWidths(t *testing.T) {
	for _, sample := range []struct {
		width int
		ext   string
	}{{798, ".jpg"}, {1088, ".jpg"}, {1206, ".jpg"}, {798, ".webp"}} {
		width := sample.width
		t.Run(strconv.Itoa(width)+sample.ext, func(t *testing.T) {
			im := backend.Image{URL: "https://image.coolapk.com/feed/long" + sample.ext, Width: width, Height: 7621}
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
