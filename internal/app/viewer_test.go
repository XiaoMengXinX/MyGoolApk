package app

import (
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestViewerOriginalProgressWaitsForHDRDecode(t *testing.T) {
	im := backend.Image{URL: "https://image.coolapk.com/feed/photo-uhdr@900x600.jpg", Width: 900, Height: 600}
	store := newImageStore(t.TempDir(), "")
	if err := os.WriteFile(store.pathOf(thumbURL(im, thumbSmall)), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	body, writer := io.Pipe()
	t.Cleanup(func() { body.Close(); writer.Close() })
	store.client.Transport = imageTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != im.URL {
			t.Errorf("unexpected image download %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: 256, Body: body}, nil
	})
	go func() { _, _ = writer.Write(make([]byte, 128)) }()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, viewerShown: core.NewSignal(cx, true), size: core.NewMemo(cx, func() sizeClass { return compact }), images: store,
			hdrDisplay: core.NewSignal(cx, true), nativeHDR: true}
		return a.viewerPage(cx, &viewer{images: []viewerImage{{Image: im}}})
	})
	const ring = "id:viewer-original-progress"
	if shows(app, ring) {
		t.Fatal("progress flashed before the original had time to decode")
	}
	app.WaitUntil(time.Second, func() bool {
		return shows(app, ring) && app.Find(ring).Props.Value.Now == 50
	})
	go func() {
		_, _ = writer.Write(make([]byte, 128))
		_ = writer.Close()
	}()
	var hdr *nsgotest.View
	app.WaitUntil(time.Second, func() bool {
		hdr = findViewerNode(app.Find("id:image-pager"), func(v *nsgotest.View) bool {
			return v.Component == hdrPhotoComponent && v.NativeProps["path"] == store.pathOf(im.URL)
		})
		return hdr != nil
	})
	if v := app.Find(ring).Props.Value; v.NoNow || v.Now != 100 {
		t.Fatalf("download restarted during HDR decode: %+v", v)
	}
	app.Report(nsgotest.Event{Kind: nsgotest.EventNative, ID: hdr.ID, Text: "decoded", Data: true})
	if shows(app, ring) {
		t.Fatal("progress ring stayed visible after HDR decode succeeded")
	}
}

func TestViewerOriginalFailureClearsProgress(t *testing.T) {
	im := backend.Image{URL: "https://image.coolapk.com/feed/photo-uhdr@900x600.jpg", Width: 900, Height: 600}
	store := newImageStore(t.TempDir(), "")
	preview := store.pathOf(thumbURL(im, thumbMedium))
	if err := os.WriteFile(preview, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store.client.Transport = imageTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != im.URL {
			t.Errorf("unexpected preview download %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, viewerShown: core.NewSignal(cx, true), size: core.NewMemo(cx, func() sizeClass { return compact }), images: store,
			hdrDisplay: core.NewSignal(cx, true), nativeHDR: true}
		return a.viewerPage(cx, &viewer{images: []viewerImage{{Image: im}}})
	})
	app.WaitFor("text:原图加载失败", time.Second)
	if shows(app, "id:viewer-original-progress") {
		t.Fatal("progress ring stayed visible after download failed")
	}
	app.WaitUntil(time.Second, func() bool {
		return findViewerNode(app.Find("id:image-pager"), func(v *nsgotest.View) bool { return v.Image.Source.URI == preview }) != nil
	})
}

func findViewerNode(view *nsgotest.View, match func(*nsgotest.View) bool) *nsgotest.View {
	if match(view) {
		return view
	}
	for _, child := range view.Children {
		if found := findViewerNode(child, match); found != nil {
			return found
		}
	}
	return nil
}

func TestViewerIOSDragMovesThePageBeforeRelease(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, viewerShown: core.NewSignal(cx, true), size: core.NewMemo(cx, func() sizeClass { return compact })}
		im := viewerImage{Image: backend.Image{Width: 900, Height: 600}}
		return a.viewerPage(cx, &viewer{images: []viewerImage{im, im, im}, index: 1})
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}), nsgotest.ManualFrames())
	pager := app.Find("id:image-pager")
	row := pager.Children[0]
	w := pager.Frame.Size.Width
	assertX := func(want core.Points) {
		t.Helper()
		if got := row.Animated.TranslateX; math.Abs(float64(got-want)) > 1 {
			t.Fatalf("pager translation = %v, want %v", got, want)
		}
	}
	assertX(-w)
	at := core.Point{X: w / 2, Y: pager.Frame.Size.Height / 2}
	finger := app.Touch("id:image-viewer", at)
	finger.Move(core.Point{X: at.X - 12, Y: at.Y})
	assertX(-w - 12)
	finger.Move(core.Point{X: at.X - 50, Y: at.Y})
	assertX(-w - 50)
	finger.Lift()
	app.Advance(300 * time.Millisecond)
	if row.Animated.TranslateX > -2*w+3 {
		t.Fatalf("flick is still more than 3pt from the next page: %v", row.Animated.TranslateX)
	}
	app.Advance(400 * time.Millisecond)
	assertX(-2 * w)
	if !shows(app, "text:3 / 3") || len(pager.Scrolls) != 0 {
		t.Fatalf("expected a native flick to the third page:\n%s", app.Dump())
	}

	zoom := row.Children[2].Children[0]
	zoom.ZoomScale = 2.5
	app.Report(nsgotest.Event{Kind: nsgotest.EventScroll, ID: zoom.ID, Value: zoom.ZoomScale})
	app.Advance(200 * time.Millisecond)
	if moved := zoom.WindowFrame().Origin.X; math.Abs(float64(moved)) > 1 {
		t.Fatalf("zoom changed page x=%v", moved)
	}
	finger = app.Touch("id:image-viewer", at)
	finger.Move(core.Point{X: at.X - 80, Y: at.Y})
	if moved := zoom.WindowFrame().Origin.X; math.Abs(float64(moved)) > 1 || zoom.Offset.X <= 0 {
		t.Fatalf("zoomed drag should pan inside the photo only, page x=%v, scroll x=%v", moved, zoom.Offset.X)
	}
	finger.Lift()
	if !shows(app, "text:3 / 3") {
		t.Fatal("zoomed drag changed pages")
	}
}

func TestViewerBackdropTapCloses(t *testing.T) {
	for _, os := range []core.OS{core.OSAndroid, core.OSIOS} {
		t.Run(string(os), func(t *testing.T) { checkViewerBackdropTap(t, os) })
	}
}

func checkViewerBackdropTap(t *testing.T, os core.OS) {
	t.Helper()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		im := viewerImage{Image: backend.Image{Width: 900, Height: 600}}
		a := &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }),
			viewing: core.NewSignal(cx, &viewer{images: []viewerImage{im, im}}), viewerShown: core.NewSignal(cx, true),
			toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
		return core.Group{core.View{Style: fill}, a.viewerLayer()}
	}, nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomPhone}))
	app.FastForward(time.Second)
	if app.StatusBar.Immersive != (os == core.OSAndroid) {
		t.Fatalf("viewer system bars on %v: %+v", os, app.StatusBar)
	}
	at := core.Point{X: 10, Y: 20}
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
	if app.StatusBar.Immersive {
		t.Fatal("closing the viewer left immersive mode active")
	}
}

func TestViewerKeepsHDRViewWhilePaging(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	hdr := []backend.Image{
		{URL: "https://image.coolapk.com/feed/first-uhdr@900x600.jpg", Width: 900, Height: 600},
		{URL: "https://image.coolapk.com/feed/second-uhdr@900x600.jpg", Width: 900, Height: 600},
	}
	for _, im := range hdr {
		for _, url := range []string{im.URL, thumbURL(im, thumbSmall)} {
			if err := os.WriteFile(store.pathOf(url), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, viewerShown: core.NewSignal(cx, true), images: store, size: core.NewMemo(cx, func() sizeClass { return compact }),
			hdrDisplay: core.NewSignal(cx, true), nativeHDR: true}
		return a.viewerPage(cx, &viewer{images: []viewerImage{{Image: hdr[0]}, {Image: hdr[1]}}})
	})
	const pager = "id:image-pager"
	width := app.Find(pager).Frame.Size.Width
	findHDR := func(im backend.Image) *nsgotest.View {
		path := store.pathOf(im.URL)
		return findViewerNode(app.Find(pager), func(v *nsgotest.View) bool {
			return v.Component == hdrPhotoComponent && v.NativeProps["path"] == path
		})
	}
	app.WaitUntil(time.Second, func() bool { return findHDR(hdr[0]) != nil })
	first := findHDR(hdr[0]).ID
	assertFirst := func() {
		t.Helper()
		if view := findHDR(hdr[0]); view == nil || view.ID != first {
			t.Fatalf("first page lost its HDR view during paging:\n%s", app.Dump())
		}
	}
	app.ScrollTo(pager, core.Point{X: width / 2})
	assertFirst()
	app.Scroll(pager, width/2)
	app.WaitUntil(time.Second, func() bool { return findHDR(hdr[1]) != nil })
	second := findHDR(hdr[1]).ID
	assertFirst()
	app.ScrollTo(pager, core.Point{X: width / 2})
	if view := findHDR(hdr[1]); view == nil || view.ID != second {
		t.Fatalf("second page lost its HDR view on the return drag:\n%s", app.Dump())
	}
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
		pictures, _ := a.viewerPictures(cx, viewerImage{Image: im}, current.Get, nil, nil)
		return core.View{TestID: "media", Style: fill, Children: append(pictures,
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
			video := app.WaitFor("id:live-photo-video", time.Second).Video
			if video.Muted == audio {
				t.Fatalf("live photo mute state should be %v", !audio)
			}
			if mixes := video.AudioSession == core.AudioSessionMixWithOthers; mixes == audio {
				t.Fatalf("live photo mixes with other apps' audio: %v, want %v", mixes, !audio)
			}
		})
	}
}

func TestViewerPlaysSilentLivePhotoWithoutAudioOnAndroid(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	cover := "https://image.coolapk.com/feed/photo-livepic.jpg"
	file := store.pathOf("live-video:"+cover) + ".mp4"
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const video = "id:live-photo-video"
	for _, finish := range []struct {
		event string
		data  any
	}{{"onEnd", nil}, {"onPlaybackError", []any{"ERROR_CODE_DECODING_FAILED"}}} {
		t.Run(finish.event, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a := &App{images: store, backend: newFakeBackend(), viewerShown: core.NewSignal(cx, true)}
				v := &viewer{images: []viewerImage{{Image: backend.Image{URL: cover}}}}
				inactive := func() bool { return false }
				node, _ := a.viewerLivePhoto(cx, v, func() int { return 0 }, inactive, inactive)
				return node(0)
			}, nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}))
			view := app.WaitFor(video, time.Second)
			if view.Component != silentVideoComponent || view.NativeProps["path"] != file {
				t.Fatalf("live photo plays %q with %v, want the silent player with %s", view.Component, view.NativeProps, file)
			}
			app.Emit(video, "onFirstFrame", nil)
			if got := app.Find(video).Style.Opacity; got != 1 {
				t.Fatalf("live photo opacity after its first frame = %v, want 1", got)
			}
			app.Emit(video, finish.event, finish.data)
			app.WaitForGone(video, time.Second)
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
		pictures, _ := a.viewerPictures(cx, viewerImage{Image: im}, inactive, inactive, nil)
		return core.View{TestID: "adjacent", Style: fill, Children: pictures}
	})
	for _, child := range app.Find("adjacent").Children {
		if child.Image.Source.URI == original {
			return
		}
	}
	t.Fatalf("adjacent WebP has no image source:\n%s", app.Dump())
}

func TestViewerSharesSelectedOriginal(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	images := []viewerImage{
		{Image: backend.Image{Width: 200, Height: 200}, data: []byte("\x89PNG\r\n\x1a\n"), name: "私信图片"},
		{Image: backend.Image{URL: "https://image.coolapk.com/feed/animation.jpg", Width: 200, Height: 200}},
	}
	original := store.pathOf(images[1].URL)
	if err := os.WriteFile(original, []byte("GIF89a"), 0o600); err != nil {
		t.Fatal(err)
	}
	for index := range images {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			cx.SetTheme(newTheme())
			client := &App{cx: cx, viewerShown: core.NewSignal(cx, true), size: core.NewMemo(cx, func() sizeClass { return compact }), images: store,
				toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
			return client.viewerPage(cx, &viewer{images: images, index: index})
		}, nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}), nsgotest.Size(360, 540))
		app.FastForward(time.Second)
		app.LongPressAt("id:image-pager", core.Point{X: 180, Y: 270})
		app.FastForward(time.Second)
		app.Find("role:button 保存图片")
		app.Press("role:button 分享图片")
		app.WaitUntil(time.Second, func() bool { return len(app.Shares) > 0 })
		if len(app.Shares) != 1 || len(app.Shares[0].Files) != 1 {
			t.Fatalf("expected one shared file, got %+v", app.Shares)
		}
		file := app.Shares[0].Files[0]
		if index == 0 {
			if file.Name != "私信图片.png" || file.MIME != "image/png" || string(file.Data) != string(images[0].data) {
				t.Errorf("shared private picture: %+v", file)
			}
		} else if file.Name != "animation.gif" || file.MIME != "image/gif" || file.Path != original {
			t.Errorf("shared cached picture: %+v", file)
		}
	}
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
			store.client.Transport = imageTestTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
			})
			path := store.pathOf(im.URL)
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			var density core.Points
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				density = core.Points(max(cx.Env().PixelRatio(), 1))
				a := &App{cx: cx, viewerShown: core.NewSignal(cx, true), images: store, size: core.NewMemo(cx, func() sizeClass { return compact })}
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
					ratio := core.Points(im.Height) / core.Points(width)
					if want := min(v.Frame.Size.Width, postPicturesWidth); v.Content.Width != want || absPoints(v.Content.Height-want*ratio) > 1 {
						t.Errorf("long image does not fill the width: content=%+v viewport=%+v", v.Content, v.Frame.Size)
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

func TestViewerZoomsByDraggingAHeldSecondTap(t *testing.T) {
	for _, os := range []core.OS{core.OSAndroid, core.OSIOS} {
		t.Run(string(os), func(t *testing.T) {
			var a *App
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(newTheme())
				im := viewerImage{Image: backend.Image{Width: 600, Height: 900}}
				a = &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }),
					viewing: core.NewSignal(cx, &viewer{images: []viewerImage{im, im}}), viewerShown: core.NewSignal(cx, true),
					toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
				return core.Group{core.View{Style: fill}, a.viewerLayer()}
			}, nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomPhone}), nsgotest.Size(360, 720))
			app.FastForward(time.Second)
			zoom := func() *nsgotest.View {
				t.Helper()
				v := app.Find("image-pager")
				for v.Kind != nsgotest.KindScroll || v.Scroll.MaxZoomScale <= 1 {
					if len(v.Children) == 0 {
						t.Fatal("no picture")
					}
					v = v.Children[0]
				}
				return v
			}
			at := core.Point{X: 100, Y: 360}
			tap := func() { app.Touch("image-viewer", at).Lift() }
			tap()
			finger := app.Touch("image-viewer", at)
			// The hold outlasts the wait for a second tap.
			finger.Hold(tapWindow + 50*time.Millisecond)
			finger.Move(core.Point{X: at.X, Y: at.Y + tapSlop})
			finger.Move(core.Point{X: at.X, Y: at.Y + tapSlop + quickZoomDouble})
			if got := zoom().ZoomScale; math.Abs(float64(got-2)) > 0.01 {
				t.Fatalf("dragging down zoomed to %v, want 2", got)
			}
			finger.Move(core.Point{X: at.X, Y: at.Y + tapSlop + quickZoomDouble/2})
			finger.Lift()
			app.FastForward(time.Second)
			if got := float64(zoom().ZoomScale); math.Abs(got-math.Sqrt2) > 0.01 || !shows(app, "image-viewer") {
				t.Fatalf("zoom after the drag = %v, want it to stay at 1.41 with the viewer open", got)
			}
			tap()
			tap()
			app.FastForward(time.Second)
			if got := zoom().ZoomScale; got != 1 {
				t.Fatalf("a double tap left the zoom at %v, want 1", got)
			}
			tap()
			app.FastForward(time.Second)
			if a.viewerShown.GetUntracked() {
				t.Fatal("a tap left the viewer open")
			}
		})
	}
}

func TestViewerClosesFromTheEndsOfATallPicture(t *testing.T) {
	for _, os := range []core.OS{core.OSAndroid, core.OSIOS} {
		for _, tc := range []struct {
			name     string
			from, by core.Points
			closes   bool
		}{
			{"down from the top", 0, 200, true},
			{"down to the top", 150, 400, false},
			{"up in the middle", 150, -200, false},
			{"up from the bottom", 1e6, -200, true},
			{"down and back up from the top", 0, 0, false},
		} {
			t.Run(string(os)+"/"+tc.name, func(t *testing.T) {
				var a *App
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					cx.SetTheme(newTheme())
					a = &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }),
						viewing: core.NewSignal(cx, &viewer{images: []viewerImage{{Image: backend.Image{Width: 360, Height: 1440}}}}), viewerShown: core.NewSignal(cx, true),
						toasts: newNotices(cx), toastLayers: newToastLayers(cx)}
					return core.Group{core.View{Style: fill}, a.viewerLayer()}
				}, nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomPhone}), nsgotest.Size(360, 720))
				app.FastForward(time.Second)
				zoom := app.Find("image-pager")
				for zoom.Kind != nsgotest.KindScroll || zoom.Scroll.MaxZoomScale <= 1 {
					zoom = zoom.Children[0]
				}
				app.ScrollTo("view:"+strconv.FormatUint(uint64(zoom.ID), 10), core.Point{Y: min(tc.from, 720)})
				at := core.Point{X: 180, Y: 300}
				path := []core.Points{tc.by}
				if tc.by == 0 {
					path = []core.Points{60, -200}
				}
				finger, last := app.Touch("image-viewer", at), core.Points(0)
				for _, to := range path {
					for step := range 20 {
						finger.Move(core.Point{X: at.X, Y: at.Y + last + (to-last)*core.Points(step+1)/20})
					}
					last = to
				}
				if tc.from < tc.by {
					// The drag that scrolled the picture to its top becomes the viewer's
					// there, as Android reports it: with all it moved since the finger landed.
					app.ScrollTo("view:"+strconv.FormatUint(uint64(zoom.ID), 10), core.Point{})
					viewer := app.Find("image-viewer").ID
					for _, phase := range []core.GesturePhase{core.GestureBegan, core.GestureChanged, core.GestureEnded} {
						app.Report(nsgotest.Event{Kind: nsgotest.EventPan, ID: viewer, Phase: phase, Point: core.Point{Y: tc.by}, PagePosition: core.Point{X: at.X, Y: at.Y + tc.by}})
					}
				}
				finger.Hold(200 * time.Millisecond)
				finger.Lift()
				if closed := !a.viewerShown.GetUntracked(); closed != tc.closes {
					t.Fatalf("closed = %v, want %v, picture at %v", closed, tc.closes, zoom.Offset)
				}
			})
		}
	}
}

// Android halves a picture while it still covers its box, and ends the app over
// 100 MiB. Windows draws none with a side over 16384 pixels.
func TestViewerDecodesHugeLongPicturesWithinTheBudget(t *testing.T) {
	for _, tc := range []struct {
		width, height, reduce int
		os                    core.OS
	}{
		{1080, 12000, 1, core.OSAndroid}, {1080, 24500, 2, core.OSAndroid}, {1440, 20000, 2, core.OSAndroid}, {1440, 60000, 4, core.OSAndroid},
		{720, 17000, 1, core.OSAndroid}, {720, 17000, 2, core.OSWindows}, {1080, 40000, 4, core.OSWindows},
	} {
		for _, density := range []float32{2, 2.625, 3, 3.5} {
			for _, url := range []string{"", "https://image.coolapk.com/feed/huge.jpg", "https://image.coolapk.com/feed/huge-uhdr.jpg", "https://image.coolapk.com/feed/huge-uhdr.heic"} {
				im := backend.Image{URL: url, Width: tc.width, Height: tc.height}
				store := newImageStore(t.TempDir(), "")
				item := viewerImage{Image: im}
				if url == "" {
					item.data = []byte("chat picture")
				} else if err := os.WriteFile(store.pathOf(url), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					active := func() bool { return true }
					fitted := func() core.Size { return viewerImageSize(im, core.Size{Width: 411, Height: 923}) }
					a := &App{cx: cx, images: store}
					pictures, _ := a.viewerPictures(cx, item, active, active, fitted)
					return core.View{TestID: "page", Style: fill, Children: pictures}
				}, nsgotest.Environment(core.Environment{OS: tc.os, PixelRatio: density}))
				var picture *nsgotest.View
				app.WaitUntil(time.Second, func() bool {
					picture = findViewerNode(app.Find("page"), func(v *nsgotest.View) bool {
						return len(v.Image.Source.Data) > 0 || url != "" && v.Image.Source.URI == store.pathOf(url)
					})
					return picture != nil
				})
				pixels := func(p core.Points) int { return int(math.Round(float64(p) * float64(density))) }
				if w, h := pixels(picture.Frame.Size.Width), pixels(picture.Frame.Size.Height); w != tc.width/tc.reduce || h != tc.height/tc.reduce {
					t.Errorf("%dx%d at %v %q is laid out at %dx%d pixels, want 1/%d", tc.width, tc.height, density, url, w, h, tc.reduce)
				}
			}
		}
	}
}

func TestViewerPreviewsTheWholePictureAhead(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		variant       string
	}{
		{"screenshot", 1644, 3840, ".s.jpg"},
		{"long", 1428, 5806, ".m.jpg"},
		{"narrow long", 720, 7152, ".m.jpg"},
	} {
		im := backend.Image{URL: "https://image.coolapk.com/feed/tall.jpg", Width: tc.width, Height: tc.height}
		for _, online := range []bool{true, false} {
			t.Run(tc.name+" online="+strconv.FormatBool(online), func(t *testing.T) {
				store := newImageStore(t.TempDir(), "")
				square := im.URL + ".xs.jpg"
				if err := os.WriteFile(store.pathOf(square), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				store.client.Transport = imageTestTransport(func(req *http.Request) (*http.Response, error) {
					if want := im.URL + tc.variant; !online || req.URL.String() != want {
						t.Errorf("requested %s, want only %s online", req.URL, want)
					}
					return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
				})
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					inactive := func() bool { return false }
					fitted := func() core.Size { return viewerImageSize(im, core.Size{Width: 360, Height: 720}) }
					pictures, _ := (&App{images: store}).viewerPictures(cx, viewerImage{Image: im}, inactive, inactive, fitted)
					return core.View{TestID: "adjacent", Style: fill, Children: pictures}
				}, nsgotest.Environment(core.Environment{Network: &core.Network{Online: online}}))
				shown := func(url string) bool {
					return findViewerNode(app.Find("adjacent"), func(v *nsgotest.View) bool { return v.Image.Source.URI == store.pathOf(url) }) != nil
				}
				if shown(square) == online {
					t.Errorf("shows the cropped square: %t", online)
				}
				if online {
					app.WaitUntil(time.Second, func() bool { return shown(im.URL + tc.variant) })
				}
			})
		}
	}
}

func TestViewerPreviewStaysUntilTheOriginalShows(t *testing.T) {
	im := backend.Image{URL: "https://image.coolapk.com/feed/large.jpg", Width: 2000, Height: 1500}
	store := newImageStore(t.TempDir(), "")
	preview, original := store.pathOf(thumbURL(im, thumbSmall)), store.pathOf(im.URL)
	for _, file := range []string{preview, original} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		inactive, active := func() bool { return false }, func() bool { return true }
		pictures, _ := (&App{images: store}).viewerPictures(cx, viewerImage{Image: im}, active, inactive, nil)
		return core.View{TestID: "page", Style: fill, Children: pictures}
	}, nsgotest.ManualFrames())
	find := func(path string) *nsgotest.View {
		return findViewerNode(app.Find("page"), func(v *nsgotest.View) bool { return v.Image.Source.URI == path })
	}
	app.WaitUntil(time.Second, func() bool { return find(original) != nil })
	app.Report(nsgotest.Event{Kind: nsgotest.EventLoad, ID: find(original).ID})
	if find(preview) == nil {
		t.Fatal("the preview left as the original loaded, before it showed")
	}
	app.Advance(200 * time.Millisecond)
	if find(preview) != nil {
		t.Fatal("the preview stays under the original")
	}
}

func TestViewerQuality(t *testing.T) {
	const button = "role:button 查看原图"
	im := backend.Image{URL: "https://image.coolapk.com/feed/large@2000x1500.jpg", Width: 2000, Height: 1500}
	metered := core.Network{Online: true, Expensive: true}
	wifi := core.Network{Online: true}
	for _, tc := range []struct {
		name                      string
		mode                      viewerMode
		network                   core.Network
		desktop, cached, wantFull bool
	}{
		{"mobile wifi", "", wifi, false, false, true},
		{"mobile metered", "", metered, false, false, true},
		{"adaptive metered", viewerAdaptive, metered, false, false, false},
		{"desktop metered", "", metered, true, false, true},
		{"standard", viewerStandard, wifi, true, false, false},
		{"original", viewerFull, metered, false, false, true},
		{"cached offline", viewerStandard, core.Network{}, false, true, true},
		{"offline preview", "", core.Network{}, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newImageStore(t.TempDir(), "")
			medium := thumbURL(im, thumbMedium)
			cached := medium
			if tc.cached {
				cached = im.URL
			} else if tc.network.Online && !tc.wantFull {
				cached = thumbURL(im, thumbSmall)
			}
			if err := os.WriteFile(store.pathOf(cached), nil, 0600); err != nil {
				t.Fatal(err)
			}
			var expected atomic.Value
			switch {
			case !tc.network.Online:
				expected.Store("")
			case tc.wantFull:
				expected.Store(im.URL)
			default:
				expected.Store(medium)
			}
			store.client.Transport = imageTestTransport(func(req *http.Request) (*http.Response, error) {
				if want := expected.Load(); req.URL.String() != want {
					t.Errorf("requested %s, allowed %q", req.URL, want)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			})
			env := core.Environment{Network: &tc.network}
			if tc.desktop {
				env.Idiom = core.IdiomDesktop
			}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a := &App{cx: cx, viewerShown: core.NewSignal(cx, true), images: store, size: core.NewMemo(cx, func() sizeClass { return compact }), local: localState{ViewerMode: tc.mode}}
				return a.viewerPage(cx, &viewer{images: []viewerImage{{Image: im}}})
			}, nsgotest.Environment(env))
			shown := func(url string) bool {
				return findViewerNode(app.Find("id:image-pager"), func(v *nsgotest.View) bool { return v.Image.Source.URI == store.pathOf(url) }) != nil
			}
			if !tc.wantFull {
				app.WaitUntil(time.Second, func() bool { return shown(medium) })
				if shows(app, button) != tc.network.Online {
					t.Fatal("manual original availability does not match network")
				}
				expected.Store(im.URL)
				if tc.mode == viewerStandard {
					app.Press(button)
					app.FastForward(tapWindow + time.Millisecond)
				} else {
					app.SetEnvironment(core.Environment{Network: &wifi})
				}
			}
			app.WaitUntil(time.Second, func() bool { return shown(im.URL) })
			app.SetEnvironment(core.Environment{Network: &metered})
			if !shown(im.URL) || shows(app, button) {
				t.Fatal("viewer downgraded an original")
			}
		})
	}
}

func TestViewerStopsAutomaticDownloadOnMeteredNetwork(t *testing.T) {
	im := backend.Image{URL: "https://image.coolapk.com/feed/switch@2000x1500.jpg", Width: 2000, Height: 1500}
	store := newImageStore(t.TempDir(), "")
	for _, size := range []string{thumbSmall, thumbMedium} {
		if err := os.WriteFile(store.pathOf(thumbURL(im, size)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	started, stopped := make(chan struct{}), make(chan struct{})
	store.client.Transport = imageTestTransport(func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		close(stopped)
		return nil, req.Context().Err()
	})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, viewerShown: core.NewSignal(cx, true), images: store, size: core.NewMemo(cx, func() sizeClass { return compact }), local: localState{ViewerMode: viewerAdaptive}}
		return a.viewerPage(cx, &viewer{images: []viewerImage{{Image: im}}})
	}, nsgotest.Environment(core.Environment{Network: &core.Network{Online: true}}))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("automatic download did not start")
	}
	app.SetEnvironment(core.Environment{Network: &core.Network{Online: true, Expensive: true}})
	app.WaitFor("role:button 查看原图", time.Second)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("automatic download continued on a metered connection")
	}
}

// Liquid Glass draws nothing under an ancestor that has faded.
func TestViewerKeepsGlassOutOfItsFade(t *testing.T) {
	im := viewerImage{Image: backend.Image{URL: "https://image.coolapk.com/feed/photo-livepic.jpg", Width: 200, Height: 200}}
	var a *App
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		liquidGlassKey.Provide(cx, core.NewSignal(cx, true))
		a = &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }), images: newImageStore(t.TempDir(), ""), backend: newFakeBackend(),
			toasts: newNotices(cx), toastLayers: newToastLayers(cx),
			viewing: core.NewSignal(cx, &viewer{images: []viewerImage{im, im}}), viewerShown: core.NewSignal(cx, true)}
		return a.viewerLayer()
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 27}}), nsgotest.Size(360, 540))
	app.FastForward(time.Second)
	for _, sel := range []string{"text:1 / 2", "text:实况"} {
		views := app.QueryMounted(sel)
		if len(views) == 0 {
			t.Errorf("%s is missing", sel)
		}
		for _, v := range views {
			for ; v != nil; v = v.Parent {
				if v.Style.Transition.Properties&core.TransitionOpacity != 0 {
					t.Errorf("%s is under a view that fades", sel)
				}
			}
		}
	}
	app.Post(func() { a.viewerShown.Set(false) })
	app.Settle()
	if shows(app, "text:1 / 2") {
		t.Error("the counter stays over the closing viewer")
	}
}

// The badges lie over the pager, so they have to move with their picture.
func TestViewerBadgesFollowTheirPicture(t *testing.T) {
	images := []viewerImage{
		{Image: backend.Image{URL: "https://image.coolapk.com/feed/a-livepic.jpg", Width: 900, Height: 600}},
		{Image: backend.Image{URL: "https://image.coolapk.com/feed/b-livepic.jpg", Width: 600, Height: 900}},
		{Image: backend.Image{URL: "https://image.coolapk.com/feed/c.jpg", Width: 600, Height: 900}},
	}
	for _, tc := range []struct {
		name   string
		os     core.OS
		images []viewerImage
		badges int
	}{
		{"android", core.OSAndroid, images, 2},
		{"ios", core.OSIOS, images, 2},
		{"ios one picture", core.OSIOS, images[:1], 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newImageStore(t.TempDir(), "")
			store.client.Transport = imageTestTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
			})
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a := &App{cx: cx, viewerShown: core.NewSignal(cx, true), images: store, backend: newFakeBackend(),
					size: core.NewMemo(cx, func() sizeClass { return compact })}
				return a.viewerPage(cx, &viewer{images: tc.images})
			}, nsgotest.Environment(core.Environment{OS: tc.os, Idiom: core.IdiomPhone}), nsgotest.Size(360, 720), nsgotest.ManualFrames())
			const pager = "id:image-pager"
			width := app.Find(pager).Frame.Size.Width
			check := func(moved core.Points) {
				t.Helper()
				badges := app.QueryMounted("text:实况")
				if len(badges) != tc.badges {
					t.Fatalf("%d live badges, want %d:\n%s", len(badges), tc.badges, app.Dump())
				}
				for i, badge := range badges {
					if x, want := translation(badge), core.Points(i)*width-moved; absPoints(x-want) > 1 {
						t.Errorf("badge %d moved by %v, want %v", i, x, want)
					}
				}
			}
			check(0)
			if tc.os == core.OSAndroid {
				app.ScrollTo(pager, core.Point{X: width / 4})
				check(width / 4)
				return
			}
			at := core.Point{X: width / 2, Y: 360}
			finger := app.Touch("id:image-viewer", at)
			finger.Move(core.Point{X: at.X - 12, Y: at.Y})
			finger.Move(core.Point{X: at.X - 90, Y: at.Y})
			if len(tc.images) == 1 {
				check(0)
			} else {
				check(90)
			}
			finger.Lift()
		})
	}
}
