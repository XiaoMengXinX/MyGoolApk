package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	_ "golang.org/x/image/webp"

	"app/internal/backend"
)

// The crop is stored in upright source pixels so rotating the device or resizing
// the editor doesn't change the part of the image being saved.
type coverCrop struct {
	center core.Point
	zoom   core.Points
}

const maxCoverZoom = 3

func (c coverCrop) region(photo core.Size) core.Bounds {
	w := min(photo.Width, photo.Height*articleCoverRatio) / c.zoom
	h := w / articleCoverRatio
	return core.Bounds{Origin: core.Point{X: max(0, min(c.center.X-w/2, photo.Width-w)), Y: max(0, min(c.center.Y-h/2, photo.Height-h))}, Size: core.Size{Width: w, Height: h}}
}

func (c coverCrop) move(photo core.Size, viewport core.Bounds, from, to core.Point, zoom core.Points) coverCrop {
	old := c.region(photo)
	c.zoom = min(maxCoverZoom, max(1, zoom))
	if viewport.Size.Width == 0 {
		return c
	}
	newSize := c.region(photo).Size
	oldScale, newScale := old.Size.Width/viewport.Size.Width, newSize.Width/viewport.Size.Width
	// Keep the source pixel under the initial touch under the moving fingers.
	c.center = core.Point{
		X: old.Origin.X + (from.X-viewport.Origin.X)*oldScale - (to.X-viewport.Origin.X)*newScale + newSize.Width/2,
		Y: old.Origin.Y + (from.Y-viewport.Origin.Y)*oldScale - (to.Y-viewport.Origin.Y)*newScale + newSize.Height/2,
	}
	return c
}

func coverCropWindow(stage core.Size) core.Bounds {
	w := max(0, min(stage.Width-32, (stage.Height-32)*articleCoverRatio))
	h := w / articleCoverRatio
	return core.Bounds{Origin: core.Point{X: (stage.Width - w) / 2, Y: (stage.Height - h) / 2}, Size: core.Size{Width: w, Height: h}}
}

func cropArticleCover(file backend.UploadImage, region core.Bounds) (backend.UploadImage, error) {
	source, _, err := image.Decode(bytes.NewReader(file.Data))
	if err != nil {
		return backend.UploadImage{}, err
	}
	w, h := max(1, int(region.Size.Width+.5)), max(1, int(region.Size.Height+.5))
	x := min(int(region.Origin.X+.5), source.Bounds().Dx()-w)
	y := min(int(region.Origin.Y+.5), source.Bounds().Dy()-h)
	origin := source.Bounds().Min.Add(image.Pt(x, y))
	area := image.Rectangle{Min: origin, Max: origin.Add(image.Pt(w, h))}
	result := image.NewRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
	draw.Draw(result, result.Bounds(), source, area.Min, draw.Src)
	return encodeArticleCover(file.Name, result)
}

func encodeArticleCover(name string, result image.Image) (backend.UploadImage, error) {
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, result, &jpeg.Options{Quality: 94}); err != nil {
		return backend.UploadImage{}, err
	}
	if ext := filepath.Ext(name); ext != "" {
		name = name[:len(name)-len(ext)]
	}
	return backend.UploadImage{Name: name + ".jpg", MIME: "image/jpeg", Data: encoded.Bytes(),
		Width: result.Bounds().Dx(), Height: result.Bounds().Dy()}, nil
}

func (a *articleComposer) prepareCrop(showError func(string)) {
	file := *a.cover.GetUntracked()
	a.cropLoading.Set(true)
	var ctx context.Context
	a.cx.Run(func() { ctx = a.cx.Context() })
	go func() {
		var err error
		if file.URL != "" {
			var path string
			path, err = a.app.images.fetch(ctx, file.URL)
			if err == nil {
				file.Data, err = os.ReadFile(path)
				file.Name = filepath.Base(imageURLPath(file.URL))
				file.URL = ""
			}
		}
		if err == nil {
			var cfg image.Config
			cfg, _, err = image.DecodeConfig(bytes.NewReader(file.Data))
			if err == nil {
				file.Width, file.Height = cfg.Width, cfg.Height
				if orientation := jpegOrientation(bytes.NewReader(file.Data)); orientation != 1 {
					var source image.Image
					source, err = jpeg.Decode(bytes.NewReader(file.Data))
					if err == nil {
						file, err = encodeArticleCover(file.Name, orient(source, orientation))
					}
				}
			}
		}
		a.cx.Post(func() {
			a.cropLoading.Set(false)
			if err != nil {
				showError("无法裁剪封面：" + err.Error())
			} else {
				a.cropSource.Set(&file)
			}
		})
	}()
}

func coverCropGrid(d *core.Drawing, stage core.Size) {
	window := coverCropWindow(stage)
	x, y, w, h := float32(window.Origin.X), float32(window.Origin.Y), float32(window.Size.Width), float32(window.Size.Height)
	sw, sh := float32(stage.Width), float32(stage.Height)
	d.SetFillColor(core.RGBA(0, .58)).FillRect(0, 0, sw, y).FillRect(0, y+h, sw, sh-y-h).
		FillRect(0, y, x, h).FillRect(x+w, y, sw-x-w, h)
	d.SetStrokeColor(core.RGBA(0xffffff, .9)).SetLineWidth(1).StrokeRect(x, y, w, h)
	d.BeginPath().SetStrokeColor(core.RGBA(0xffffff, .5))
	for i := 1; i <= 2; i++ {
		u, v := x+w*float32(i)/3, y+h*float32(i)/3
		d.MoveTo(u, y).LineTo(u, y+h).MoveTo(x, v).LineTo(x+w, v)
	}
	d.Stroke()
}

func coverZoomRuler(cx *core.Scope, value func() float64, disabled func() bool, set func(float64)) core.Node {
	return base.Slider{Label: "封面缩放", Value: func() base.SliderValue { return base.SingleValue(value()) },
		Min: func() float64 { return 1 }, Max: func() float64 { return maxCoverZoom }, Step: func() float64 { return .01 },
		ValueText: func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }, Disabled: disabled,
		OnChange: func(v base.SliderValue) { set(v.End) },
		Style:    core.Style{Height: core.Pt(44)}, TrackStyle: core.Style{Height: core.Pct(100), JustifyContent: core.JustifyCenter},
		IndicatorStyle: core.Style{Height: core.Pt(24), Margin: core.Symmetric(0, 6)},
		ThumbStyle:     core.Style{Width: core.Pt(4), Height: core.Pt(24), CornerRadius: 2}, ThumbClass: "bg-primary",
		Marks: []core.Node{core.Canvas{Style: fillAbs, Draw: func(d *core.Drawing, size core.Size) {
			palette := cx.Palette()
			tick, _ := palette.Color("on-surface-variant")
			d.BeginPath().SetStrokeColor(tick).SetLineWidth(1)
			for i := 0; i <= 40; i++ {
				x, h := float32(i)*float32(size.Width)/40, float32(4)
				if i%5 == 0 {
					h = 8
				}
				d.MoveTo(x, 12-h).LineTo(x, 12+h)
			}
			d.Stroke()
		}}},
	}
}

// Rebase at each contact change: adding or lifting a finger must not move
// the image. Both scale and translation use the midpoint of the same pair.
func coverTouchGesture(move func(from, to core.Point, factor core.Points)) func(core.TouchEvent) {
	var previous core.Point
	var distance core.Points
	return func(e core.TouchEvent) {
		var points [2]core.Point
		n := 0
		for _, touch := range e.Touches {
			if (e.Phase == core.TouchEnd || e.Phase == core.TouchCancel) && touch.Changed {
				continue
			}
			points[n] = touch.Position
			n++
			if n == len(points) {
				break
			}
		}
		mid := points[0]
		var span core.Points
		if n == 2 {
			mid = core.Point{X: (points[0].X + points[1].X) / 2, Y: (points[0].Y + points[1].Y) / 2}
			span = core.Points(math.Hypot(float64(points[0].X-points[1].X), float64(points[0].Y-points[1].Y)))
		}
		if e.Phase == core.TouchMove && n > 0 {
			factor := core.Points(1)
			if distance > 0 && span > 0 {
				factor = span / distance
			}
			move(previous, mid, factor)
		}
		previous, distance = mid, span
	}
}

func (a *articleComposer) cropView(showError func(string)) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		source := a.cropSource.Get()
		if source == nil {
			return nil
		}
		file := *source
		photo := core.Size{Width: core.Points(file.Width), Height: core.Points(file.Height)}
		initial := coverCrop{zoom: 1, center: core.Point{X: photo.Width / 2, Y: photo.Height / 2}}
		crop := core.NewSignal(cx, initial)
		stage := core.NewSignal(cx, core.Size{})
		busy := core.NewSignal(cx, false)
		picture := a.app.composerPicture(cx, file, core.Stretch, fillAbs)
		canvas := core.View{TestID: "cover-crop-canvas", Class: "bg-black", Style: fill.Merge(core.Style{Overflow: core.Hidden}),
			OnLayout: func(b core.Bounds) { stage.Set(b.Size) },
			Children: []core.Node{core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{Position: core.Absolute}, StyleFunc: func() core.Style {
				w := coverCropWindow(stage.Get())
				area := crop.Get().region(photo)
				scale := w.Size.Width / area.Size.Width
				return core.Style{Left: core.Pt(w.Origin.X - area.Origin.X*scale), Top: core.Pt(w.Origin.Y - area.Origin.Y*scale), Width: core.Pt(photo.Width * scale), Height: core.Pt(photo.Height * scale)}
			}, Children: []core.Node{picture}}, core.View{Style: fillAbs, PointerEvents: core.PointerEventsNone, Children: []core.Node{core.Canvas{Style: fillAbs, Draw: coverCropGrid}}}},
		}
		move := func(from, to core.Point, factor core.Points) {
			current := crop.GetUntracked()
			crop.Set(current.move(photo, coverCropWindow(stage.GetUntracked()), from, to, current.zoom*factor))
		}
		if cx.Env().Desktop() {
			var pan, focus core.Point
			var scale core.Points
			canvas.OnPan = func(e core.PanEvent) {
				if e.Phase == core.GestureBegan {
					pan = core.Point{}
				}
				if e.Phase != core.GestureCancelled {
					move(pan, e.Translation, 1)
				}
				pan = e.Translation
			}
			canvas.OnPinch = func(e core.GestureEvent) {
				switch e.Phase {
				case core.GestureBegan:
					scale, focus = 1, e.Position
				case core.GestureChanged:
					move(focus, e.Position, core.Points(e.Value)/scale)
					scale, focus = core.Points(e.Value), e.Position
				}
			}
		} else {
			canvas.OnTouch = coverTouchGesture(move)
		}
		close := func() { a.cropSource.Set(nil) }
		apply := iconAction(&symbols.Check, "应用裁剪", func() {
			area := crop.GetUntracked().region(photo)
			busy.Set(true)
			go func() {
				out, err := cropArticleCover(file, area)
				cx.Post(func() {
					if a.cropSource.GetUntracked() != source {
						return
					}
					close()
					if err != nil {
						showError("裁剪失败：" + err.Error())
						return
					}
					a.cover.Set(&out)
				})
			}()
		})
		apply.Disabled = busy.Get
		zoom := func() float64 { return float64(crop.Get().zoom) }
		setZoom := func(v float64) {
			s := stage.GetUntracked()
			center := core.Point{X: s.Width / 2, Y: s.Height / 2}
			crop.Set(crop.GetUntracked().move(photo, coverCropWindow(s), center, center, core.Points(v)))
		}
		reset := iconAction(&symbols.Refresh, "重置裁剪", func() { crop.Set(initial) })
		reset.Disabled = busy.Get
		header := a.app.underStatusBar(row(core.Style{Height: core.Pt(topBarHeight), Padding: core.Symmetric(0, 8), Gap: 8, AlignItems: core.AlignCenter}, "",
			iconAction(&symbols.Close, "取消裁剪", close),
			core.Text{Content: "裁剪封面", Class: "text-on-surface", Style: fill.Merge(textStyle(textTitle, 500))}, apply))
		percentage := core.Text{ContentFunc: func() string { return fmt.Sprintf("缩放 %.0f%%", 100*zoom()) }, Class: "text-primary",
			Style: fill.Merge(textStyle(textSecondary, 500)).Merge(core.Style{TextAlign: core.TextAlignCenter})}
		controls := column(core.Style{Padding: core.Symmetric(4, 16), PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}, FlexShrink: core.NoShrink}, "bg-surface-container",
			row(core.Style{AlignItems: core.AlignCenter}, "", core.View{Style: core.Style{Width: core.Pt(48)}}, percentage, reset),
			coverZoomRuler(cx, zoom, busy.Get, setZoom))
		return core.Modal{Label: "裁剪封面", Presentation: core.ModalFullScreen, Android: core.AndroidModalProps{StatusBarTranslucent: true},
			OnRequestClose: func(string) { close() }, Children: []core.Node{column(fill, "bg-background", header, canvas, controls), a.app.shownModalToasts()}}
	})
}
