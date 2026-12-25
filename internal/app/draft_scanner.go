package app

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

type draftImport struct {
	cx        *core.Scope
	root      string
	importing *core.Signal[bool]
}

func (a *App) draftScanner(cx *core.Scope, dismiss func(), transfer *draftImport) core.Node {
	const title = "扫描草稿二维码"
	content := qrScanner(cx, title, dismiss, func(text string) error {
		pair, err := parseDraftPair(text)
		if err != nil {
			return err
		}
		dismiss()
		transfer.cx.Post(func() { a.importPairedDraft(transfer.cx, transfer.root, pair, transfer.importing) })
		return nil
	})
	if a.nav.native() {
		return content
	}
	return a.scannerModal(title, core.ModalSlide, dismiss, content)
}

func (a *App) scannerModal(title string, animation core.ModalAnimation, dismiss func(), content core.Node) core.Node {
	return core.Modal{Label: title, Presentation: core.ModalFullScreen, Animation: animation,
		Android: core.AndroidModalProps{StatusBarTranslucent: true}, StatusBar: core.StatusBarSetting{Foreground: core.StatusBarLight},
		OnRequestClose: func(string) { dismiss() }, Children: []core.Node{content, a.shownModalToasts()}}
}

func qrScanner(cx *core.Scope, title string, dismiss func(), receive func(string) error) core.Node {
	env := cx.Env()
	appleControls := env.OS() == core.OSIOS
	visible := pageVisible.Use(cx)
	permission := core.NewSignal(cx, core.PermissionUnknown)
	picking := core.NewSignal(cx, false)
	torch := core.NewSignal(cx, false)
	hasTorch := core.NewSignal(cx, false)
	cameraError := core.NewSignal(cx, false)
	hint := core.NewSignal(cx, "")
	var accepted bool
	accept := func(text string) {
		if accepted || !visible() {
			return
		}
		if err := receive(text); err != nil {
			hint.Set(err.Error())
			return
		}
		accepted = true
		diaglog.Infof("qr scan: code recognized")
	}
	diaglog.Infof("nav: open QR scanner")
	cx.Cleanup(func() { diaglog.Infof("nav: close QR scanner") })
	cx.Post(func() {
		cx.RequestPermission(core.PermissionCamera, func(status core.PermissionStatus) {
			diaglog.Infof("qr scan: camera permission %v", status)
			permission.Set(status)
		})
	})
	wasBackground := false
	cx.Effect(func() {
		background := cx.Env().Lifecycle() == core.LifecycleBackground
		if wasBackground && !background {
			cx.PermissionStatus(core.PermissionCamera, permission.Set)
		}
		wasBackground = background
	})
	pick := func() {
		if appleControls {
			torch.Set(false)
		} else {
			picking.Set(true)
		}
		hint.Set("")
		cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
			if cx.Disposed() {
				return
			}
			if len(files) == 0 {
				picking.Set(false)
				return
			}
			picking.Set(true)
			go func() {
				code, err := qrCodeFromImage(files[0].Data)
				cx.Post(func() {
					picking.Set(false)
					if err != nil {
						diaglog.Infof("qr scan: no code in the picked image: %v", err)
						hint.Set("这张图片里没有识别到二维码")
						return
					}
					accept(code)
				})
			}()
		})
	}
	button := func(glyph *symbol, name string, action func(), selected func() bool) core.Node {
		var v core.View
		if appleControls {
			v = scanCircle(glyph, name, 56, action)
		} else {
			v = iconButton(glyph, name, "text-white", action)
			v.Style = v.Style.Merge(core.Style{Width: core.Pt(56), Height: core.Pt(56), CornerRadius: 28})
			v.Class = "bg-white/15"
		}
		v.Selected = selected
		if selected == nil {
			v.Disabled = picking.Get
		} else {
			v.ClassFunc = func() string {
				if selected() {
					return "bg-white/40"
				}
				return "bg-white/15"
			}
		}
		if appleControls {
			return v
		}
		return column(core.Style{AlignItems: core.AlignCenter, Gap: 8, Width: core.Pt(112)}, "",
			v, label(name, textCaption, 400, "text-white"))
	}
	light := button(&symbols.Flashlight, "手电筒", func() { torch.Set(!torch.GetUntracked()) }, torch.Get)
	album := button(&symbols.Photo, "从相册读取", pick, nil)
	preview := core.Show{When: func() bool { return permission.Get().Allowed() && !cameraError.Get() },
		Then: func(*core.Scope) core.Node {
			return core.Native{
				Component: draftCameraComponent, Style: fillAbs.Merge(core.Style{PointerEvents: core.PointerEventsNone}),
				PropsFunc: func() map[string]any {
					// UIKit covers the capture view during picking. Keep its session running across that transition.
					return map[string]any{"active": visible() && (appleControls || !picking.Get()) && env.Lifecycle() != core.LifecycleBackground, "torch": torch.Get()}
				},
				OnEvent: func(event string, payload any) {
					// The Android bridge emits Java listener arguments as an array.
					if args, ok := payload.([]any); ok && len(args) > 0 {
						payload = args[0]
					}
					switch event {
					case "code", "onCode":
						if text, _ := payload.(string); text != "" && !picking.GetUntracked() {
							accept(text)
						}
					case "torchAvailable", "onTorchAvailable":
						on, _ := payload.(bool)
						hasTorch.Set(on)
					case "cameraError", "onCameraError":
						diaglog.Warnf("qr scan: camera error %v", payload)
						cameraError.Set(true)
						hasTorch.Set(false)
					}
				},
				OnError: func(err error) {
					diaglog.Warnf("qr scan: camera: %v", err)
					cameraError.Set(true)
					hasTorch.Set(false)
				},
			}
		}}
	var back core.View
	gutter := core.Points(8)
	if appleControls {
		back, gutter = scanCircle(&symbols.Back, "返回", 40, dismiss), 16
	} else {
		back = iconButton(&symbols.Back, "返回", "text-white", dismiss)
	}
	header := row(core.Style{Height: core.Pt(topBarHeight), AlignItems: core.AlignCenter, Gap: 8, Padding: core.Symmetric(0, gutter)}, "",
		back, label(title, textTitle, 500, "text-white"))
	stage := core.View{Style: fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden}),
		Children: []core.Node{preview, core.Dynamic(func(cx *core.Scope) core.Node {
			switch {
			case cameraError.Get():
				return label("暂时无法打开相机，可从相册选择二维码", textSecondary, 400, "text-white")
			case permission.Get().Allowed():
				return draftScanGuide(cx)
			case permission.Get() == core.PermissionDenied:
				return column(core.Style{AlignItems: core.AlignCenter, Gap: 12}, "",
					label("启用相机权限后即可扫码", textSecondary, 400, "text-white"),
					textButtonOn("打开设置", func() { cx.OpenPermissionSettings(core.PermissionCamera, nil) }, "text-white"))
			case permission.Get() == core.PermissionUnavailable:
				return label("可从相册选择二维码", textSecondary, 400, "text-white")
			default:
				return spinner()
			}
		})}}
	controlRow := core.Style{AlignItems: core.AlignCenter, Gap: 24, Wrap: core.Wrap, JustifyContent: core.JustifyCenter}
	if appleControls {
		controlRow.Width, controlRow.JustifyContent = core.Pct(100), core.JustifySpaceAround
	}
	controls := row(controlRow, "", core.Show{When: hasTorch.Get, Then: func(*core.Scope) core.Node { return light }}, album)
	footer := column(core.Style{AlignItems: core.AlignCenter, Gap: 20, Padding: core.Edges{Top: 8, Bottom: 24, Left: 24, Right: 24}}, "",
		core.Text{ContentFunc: func() string {
			if message := hint.Get(); message != "" {
				return message
			}
			if permission.Get().Allowed() && !cameraError.Get() {
				return "将二维码放入框内"
			}
			return ""
		}, Style: textStyle(textSecondary, 400).Merge(core.Style{TextAlign: core.TextAlignCenter}), Class: "text-white"},
		controls)
	if appleControls {
		return core.View{Class: "bg-black", Style: fill, Children: []core.Node{stage,
			core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0),
				PaddingEnv: core.EnvEdges{Top: core.EnvSafeArea}}, PointerEvents: core.PointerEventsBoxNone, Children: []core.Node{header}},
			core.View{Style: core.Style{Position: core.Absolute, Bottom: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0),
				PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, PointerEvents: core.PointerEventsBoxNone, Children: []core.Node{footer}},
		}}
	}
	return core.View{Class: "bg-black", Style: fill.Merge(core.Style{PaddingEnv: core.EnvEdges{Top: core.EnvSafeArea, Bottom: core.EnvSafeArea}}),
		Children: []core.Node{header, stage, footer}}
}

func scanCircle(glyph *symbol, title string, size core.Points, action func()) core.View {
	return tap(title, action, core.Style{
		Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2, BorderCurve: cornerCurve,
		BorderWidth: 0.5, BorderColor: core.RGBA(0xffffff, 0.25), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
	}, "bg-white/15", icon(glyph, 24, "text-white"))
}

func draftScanGuide(cx *core.Scope) core.Node {
	sweep := core.NewAnimatedValue(cx, 0)
	cx.Effect(func() {
		if cx.Env().ReduceMotion() || cx.Env().Lifecycle() == core.LifecycleBackground {
			return
		}
		sweep.Set(0)
		run := cx.StartAnimation(core.AtFrameRate(core.Loop(core.Timing(sweep, 1, core.TimingConfig{
			Duration: 2300 * time.Millisecond,
			Easing:   core.BezierEasing(core.Linear),
		}), 0), 30), nil)
		cx.Cleanup(run.Stop)
	})
	return core.Canvas{Style: fillAbs, Draw: func(d *core.Drawing, size core.Size) {
		w, h := float32(size.Width), float32(size.Height)
		side := min(w*.72, h*.78, 300)
		x, y := (w-side)/2, (h-side)/2
		accent := core.RGBA(0xb9f1d4, 1)
		d.SetFillColor(core.RGBA(0, .58)).FillRect(0, 0, w, y).FillRect(0, y+side, w, y).
			FillRect(0, y, x, side).FillRect(x+side, y, x, side)
		d.SetStrokeColor(core.RGBA(0xffffff, .35)).SetLineWidth(1).StrokeRect(x, y, side, side)
		end := min(side/6, 24)
		d.BeginPath().SetStrokeColor(accent).SetLineWidth(3).
			MoveTo(x, y+end).LineTo(x, y).LineTo(x+end, y).
			MoveTo(x+side-end, y).LineTo(x+side, y).LineTo(x+side, y+end).
			MoveTo(x+side, y+side-end).LineTo(x+side, y+side).LineTo(x+side-end, y+side).
			MoveTo(x+end, y+side).LineTo(x, y+side).LineTo(x, y+side-end).Stroke()
		if cx.Env().ReduceMotion() {
			return
		}
		d.Save().Translate(x, y+5).Scale(1, max(1, side-10)).
			Translate(0, 0).Bind(core.ArgY, sweep)
		d.SetFillGradient(core.CanvasLinear(0, 0, side, 0,
			core.GradientStop{Offset: 0, Color: core.RGBA(0xb9f1d4, 0)},
			core.GradientStop{Offset: .5, Color: accent},
			core.GradientStop{Offset: 1, Color: core.RGBA(0xb9f1d4, 0)},
		)).FillRect(0, 0, side, 2/max(1, side-10)).Restore()
	}}
}

func qrCodePNG(code string) ([]byte, error) {
	pixels, err := qrcode.NewQRCodeWriter().Encode(code, gozxing.BarcodeFormat_QR_CODE, 496, 496,
		map[gozxing.EncodeHintType]any{gozxing.EncodeHintType_ERROR_CORRECTION: "M"})
	if err != nil {
		return nil, err
	}
	picture := image.NewGray(image.Rect(0, 0, pixels.GetWidth(), pixels.GetHeight()))
	for y := range picture.Rect.Dy() {
		for x := range picture.Rect.Dx() {
			if !pixels.Get(x, y) {
				picture.Pix[y*picture.Stride+x] = 255
			}
		}
	}
	var out bytes.Buffer
	err = png.Encode(&out, picture)
	return out.Bytes(), err
}

func qrCodeFromImage(data []byte) (string, error) {
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	bitmap, err := gozxing.NewBinaryBitmapFromImage(picture)
	if err != nil {
		return "", err
	}
	result, err := qrcode.NewQRCodeReader().Decode(bitmap, map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true})
	if err != nil {
		// The detector misplaces the grid of about one clean code in a hundred, which this mode reads by its modules.
		result, err = qrcode.NewQRCodeReader().Decode(bitmap, map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_PURE_BARCODE: true})
	}
	if err != nil {
		return "", err
	}
	if result.GetText() == "" {
		return "", errors.New("空二维码")
	}
	return result.GetText(), nil
}
