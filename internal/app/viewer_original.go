package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"app/internal/backend"
	"app/internal/diaglog"
)

type viewerMode string

const (
	viewerStandard viewerMode = "standard"
	viewerFull     viewerMode = "original"
	viewerAdaptive viewerMode = "adaptive"
)

func (m viewerMode) effective() viewerMode {
	switch m {
	case viewerStandard, viewerAdaptive:
		return m
	}
	return viewerFull
}

// Keep the best available cached copy offline. Re-evaluate on reconnect.
func (a *App) viewerURL(cx *core.Scope, url string) string {
	if !cx.Env().Network().Online {
		if _, ok := a.images.cached(url); !ok {
			return ""
		}
	}
	return url
}

// viewerPreview is what a page shows until its original decodes: the best
// whole copy on disk, else one to download, which the pages beside the current
// one do before they are swiped to. The square the grids cache holds only the
// middle of a picture, so it stands in offline alone. A variant that resolves
// to the original belongs to the original layer only, and once the original is
// on disk nothing is downloaded to stand in for it.
func (a *App) viewerPreview(cx *core.Scope, im backend.Image, original *viewerOriginal) string {
	medium, small, square := thumbURL(im, thumbMedium), thumbURL(im, thumbSmall), thumbURL(im, thumbSquare)
	if isLongPhoto(im) && square != im.URL {
		// The small variant keeps only the top of a long picture. The medium
		// one is the whole of it, 2640px tall whatever the original's width.
		medium = im.URL + "." + thumbMedium + ".jpg"
		small = medium
	}
	if small == im.URL {
		return ""
	}
	for _, url := range [...]string{medium, small} {
		if _, ok := a.images.cached(url); ok && url != im.URL {
			return url
		}
	}
	if original.path() != "" {
		return ""
	}
	if cx.Env().Network().Online {
		return small
	}
	if _, ok := a.images.cached(square); ok {
		return square
	}
	return ""
}

type originalDecode uint8

const (
	originalPending originalDecode = iota
	originalReady
	originalFailed
)

// originalFrames is how many frames a decoded original takes to cover its
// preview. Android reports a picture before it shows: even the shortest fade
// starts transparent, and is opaque from its third frame on.
const originalFrames = 4

type viewerOriginal struct {
	cx      *core.Scope
	url     string
	store   *imageStore
	file    func() imageFileResult
	decoded *core.Signal[originalDecode]
	request *core.Signal[bool]
}

func (a *App) loadViewerOriginal(cx *core.Scope, url string, wanted, raw func() bool) *viewerOriginal {
	o := &viewerOriginal{cx: cx, url: url, store: a.images, decoded: core.NewSignal(cx, originalPending)}
	o.file = a.loadImageFile(cx, func() string {
		if wanted() {
			return a.viewerURL(cx, url)
		}
		return ""
	}, raw)
	cx.Effect(func() {
		if o.path() == "" {
			o.decoded.Set(originalPending)
		}
	})
	return o
}

func (o *viewerOriginal) path() string { return o.file().path }

func (o *viewerOriginal) picture() core.Image {
	picture := cachedPicture(o.path, core.Contain, "", fillAbs)
	picture.OnLoad = func(core.Size) {
		loaded := o.path()
		o.afterFrames(originalFrames, func() {
			if o.path() == loaded {
				o.decoded.Set(originalReady)
			}
		})
	}
	picture.OnError = func(err error) {
		diaglog.Warnf("viewer: original %s decode failed: %v", imageLabel(o.url), err)
		o.decoded.Set(originalFailed)
	}
	return picture
}

func (o *viewerOriginal) afterFrames(n int, fn func()) {
	o.cx.RequestAnimationFrame(func(time.Time) {
		if n > 1 {
			o.afterFrames(n-1, fn)
			return
		}
		fn()
	})
}

func (o *viewerOriginal) indicator(visible func() bool) core.Node {
	failed := func() bool { return o.file().failed || o.decoded.Get() == originalFailed }
	return core.Show{
		When: func() bool {
			return visible() && (failed() || o.decoded.Get() == originalPending && (o.file().loading || o.path() != ""))
		},
		Then: func(cx *core.Scope) core.Node {
			return core.View{PointerEvents: core.PointerEventsNone,
				Style: fillAbs.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}),
				Children: []core.Node{core.Show{
					When: failed,
					Then: func(*core.Scope) core.Node {
						return core.Text{Content: "原图加载失败", Class: "bg-black/60 text-white", Role: core.RoleStatus,
							Style: textStyle(textCaption, 500).Merge(core.Style{Padding: core.Symmetric(6, 12), CornerRadius: 16})}
					},
					Else: func(cx *core.Scope) core.Node {
						// Cached originals often decode within a few frames. Keep
						// one timer across the download and decode phases.
						show := core.NewSignal(cx, false)
						cx.AfterFunc(150*time.Millisecond, func() { show.Set(true) })
						return core.Show{When: show.Get, Then: o.progressRing}
					},
				}},
			}
		},
	}
}

func (o *viewerOriginal) progressRing(cx *core.Scope) core.Node {
	percent := core.NewSignal(cx, -1)
	var sample func()
	sample = func() {
		if o.file().loading {
			if value, ok := o.store.downloadPercent(o.url); ok && value >= 0 {
				percent.Set(value)
			}
			cx.AfterFunc(100*time.Millisecond, sample)
		}
	}
	sample()
	return core.View{Class: "bg-black/60", Style: core.Style{
		Width: core.Pt(48), Height: core.Pt(48), CornerRadius: 24,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
	}, Children: []core.Node{ui.ProgressRing{
		TestID: "viewer-original-progress", Label: "加载原图", Size: 28, LineWidth: 3, Tint: func() core.Color { return core.RGB(0xffffff) },
		// Keep the same ring through decoding. Once the byte total is
		// known, switching back to a spinner looks like another request.
		Value: func() float32 {
			if !o.file().loading {
				return 100
			}
			return float32(percent.Get())
		}, Indeterminate: func() bool { return percent.Get() < 0 },
	}}}
}
