package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const composerPictureLimit = 9

type composerPictures struct {
	app      *App
	cx       *core.Scope
	items    *core.Signal[[]backend.UploadImage]
	disabled func() bool
}

func newComposerPictures(app *App, cx *core.Scope, disabled func() bool) composerPictures {
	return composerPictures{app, cx, core.NewSignalFunc[[]backend.UploadImage](cx, nil, nil), disabled}
}

func uploadImage(picked core.PickedFile) backend.UploadImage {
	return backend.UploadImage{Name: picked.Name, MIME: picked.MIME, Data: picked.Data,
		Width: int(picked.Size.Width), Height: int(picked.Size.Height)}
}

func (p composerPictures) draft() []backend.UploadImage {
	return p.items.GetUntracked()
}

func (p composerPictures) add(blur func()) {
	blur()
	remaining := composerPictureLimit - len(p.items.GetUntracked())
	p.cx.PickImages(core.PickOptions{Multiple: remaining > 1, Limit: remaining}, func(chosen []core.PickedFile) {
		if len(chosen) != 0 {
			items := slices.Clone(p.items.GetUntracked())
			for _, photo := range chosen {
				items = append(items, uploadImage(photo))
			}
			p.items.Set(items)
		}
	})
}

func (p composerPictures) button(blur func()) core.View {
	button := composeToolIcon(&symbols.Photo, "添加图片", func() { p.add(blur) })
	button.Disabled = p.addDisabled
	return button
}

func (p composerPictures) addDisabled() bool {
	return p.disabled() || len(p.items.Get()) >= composerPictureLimit
}

func (p composerPictures) view(add func(), grid bool) core.Node {
	width, height := core.Points(72), core.Points(72)
	if add != nil {
		width, height = 80, 108
	}
	columns := composerPictureLimit
	cell := core.Style{Width: core.Pt(width), Height: core.Pt(height), FlexShrink: core.NoShrink}
	if grid {
		columns = 3
		cell = core.Style{Width: core.Pct(100.0 / 3), AspectRatio: 1, FlexShrink: core.NoShrink}
	}
	photos := core.Dynamic(func(cx *core.Scope) core.Node {
		items := p.items.Get()
		thumbs := make([]core.Node, 0, len(items)+1)
		idle := reorderDrag{from: -1, to: -1}
		drag := core.NewSignal(cx, idle)
		offset := core.NewSignal(cx, core.Point{})
		size := core.NewSignal(cx, core.Size{Width: width, Height: height})
		motion := core.Transition{Duration: 180 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionTransform}
		for i, file := range items {
			name := fmt.Sprintf("第%d张图片", i+1)
			thumb := thumbnailButton("查看"+name, func() { p.preview(i) },
				insetAbs(3).Merge(core.Style{CornerRadius: 12}), "bg-surface-container-highest",
				p.app.composerPicture(cx, file, core.Cover, fillAbs))
			thumb.Disabled = p.disabled
			if i > 0 {
				thumb.AccessibilityActions = append(thumb.AccessibilityActions, core.AccessibilityAction{Name: "move-earlier", Label: "向前移动"})
			}
			if i+1 < len(items) {
				thumb.AccessibilityActions = append(thumb.AccessibilityActions, core.AccessibilityAction{Name: "move-later", Label: "向后移动"})
			}
			thumb.OnAccessibilityAction = func(name string) {
				switch name {
				case "move-earlier":
					p.move(i, i-1)
				case "move-later":
					p.move(i, i+1)
				}
			}
			remove := removeBadge("移除"+name, 36, 18, 6, func() { p.items.Set(slices.Delete(slices.Clone(items), i, i+1)) })
			remove.Disabled = p.disabled
			// The picture and its button move as one while it is dragged.
			tile := core.View{Style: fillAbs, Children: []core.Node{thumb, remove}}
			tile.StyleFunc = func() core.Style {
				d := drag.Get()
				if d.from == i {
					at := offset.Get()
					return core.Style{Transform: core.Transform{TranslateX: at.X, TranslateY: at.Y}}
				}
				to, step := d.slot(i), size.Get()
				return core.Style{Transition: motion, Transform: core.Transform{
					TranslateX: core.Points(to%columns-i%columns) * step.Width,
					TranslateY: core.Points(to/columns-i/columns) * step.Height,
				}}
			}
			zone := core.View{Style: cell, Children: []core.Node{tile},
				StyleFunc: func() core.Style {
					if drag.Get().from == i {
						return core.Style{ZIndex: 1}
					}
					return core.Style{}
				}}
			if grid && i == 0 {
				zone.OnLayout = func(b core.Bounds) { size.Set(b.Size) }
			}
			if len(items) > 1 {
				p.pictureDrag(&zone, i, len(items), columns, size, drag, offset, idle)
			}
			thumbs = append(thumbs, zone)
		}
		if add != nil && len(items) < composerPictureLimit {
			tile := tap("选择照片", add, insetAbs(3).Merge(core.Style{CornerRadius: 12,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "bg-surface-container-high",
				icon(&symbols.Add, 32, "text-on-surface-variant"))
			tile.Disabled = p.disabled
			thumbs = append(thumbs, core.View{Style: cell, Children: []core.Node{tile}})
		}
		return core.Group(thumbs)
	})
	if grid {
		return core.View{
			Style: core.Style{Direction: core.Row, Width: core.Pct(100), Wrap: core.Wrap, FlexShrink: core.NoShrink},
			StyleFunc: func() core.Style {
				if multiColumn.Use(p.cx)() {
					return core.Style{MaxWidth: core.Pt(commentPicturesWidth)}
				}
				return core.Style{}
			},
			Children: []core.Node{photos},
		}
	}
	return core.Show{When: func() bool { return add != nil || len(p.items.Get()) > 0 }, Then: func(*core.Scope) core.Node {
		return sideScroll{Style: core.Style{Height: core.Pt(height), FlexShrink: core.NoShrink},
			Children: []core.Node{row(core.Style{}, "", photos)}}
	}}
}

func (a *App) composerPicture(cx *core.Scope, file backend.UploadImage, mode core.ResizeMode, style core.Style) core.Node {
	if file.URL != "" {
		url := inlineImageURL(backend.Image{URL: file.URL, Width: file.Width, Height: file.Height}, thumbSmall)
		return a.picOf(cx, url, mode, "", style)
	}
	return core.Image{Source: core.ImageSource{Data: file.Data}, ResizeMode: mode, Style: style}
}

func (p composerPictures) pictureDrag(view *core.View, from, count, columns int,
	size *core.Signal[core.Size], drag *core.Signal[reorderDrag], offset *core.Signal[core.Point], idle reorderDrag) {
	const hold = 500 * time.Millisecond
	const slop = 4
	var start core.Point
	var ready time.Duration
	view.OnTouchCapture = func(e core.TouchEvent) {
		switch e.Phase {
		case core.TouchStart:
			ready = 0
			if len(e.Touches) == 1 {
				start = e.Touches[0].PagePosition
				ready = e.Time + hold
			}
		case core.TouchMove:
			if len(e.Touches) == 1 && e.Time < ready {
				at := e.Touches[0].PagePosition
				dx, dy := at.X-start.X, at.Y-start.Y
				if dx*dx+dy*dy >= slop*slop {
					ready = 0
				}
			}
		}
	}
	col, row := from%columns, from/columns
	lastCol, lastRow := min(columns, count)-1, (count-1)/columns
	update := func(at core.Point) int {
		step := size.GetUntracked()
		delta := core.Point{
			X: min(max(at.X-start.X, -core.Points(col)*step.Width), core.Points(lastCol-col)*step.Width),
			Y: min(max(at.Y-start.Y, -core.Points(row)*step.Height), core.Points(lastRow-row)*step.Height),
		}
		x := col + int(math.Round(float64(delta.X/step.Width)))
		y := row + int(math.Round(float64(delta.Y/step.Height)))
		to := min(y*columns+x, count-1)
		offset.Set(delta)
		drag.Set(reorderDrag{from: from, to: to})
		return to
	}
	view.Responder = &core.Responder{Keep: true,
		Claims: []core.TouchClaim{{OnMove: true, Ask: func(e core.ResponderEvent) bool {
			dx := e.PagePosition.X - start.X
			dy := core.Points(0)
			if lastRow > 0 {
				dy = e.PagePosition.Y - start.Y
			}
			return !p.disabled() && e.Gesture.Touches == 1 && ready != 0 && e.Time >= ready && dx*dx+dy*dy >= slop*slop
		}}},
		OnGrant: func(e core.ResponderEvent) { update(e.PagePosition) },
		OnMove: func(e core.ResponderEvent) {
			if drag.GetUntracked().from == from {
				update(e.PagePosition)
			}
		},
		OnStart:     func(core.ResponderEvent) { drag.Set(idle) },
		OnTerminate: func(core.ResponderEvent) { drag.Set(idle) },
		OnRelease: func(e core.ResponderEvent) {
			if drag.GetUntracked().from == from {
				to := update(e.PagePosition)
				drag.Set(idle)
				if to != from {
					p.move(from, to)
				}
			}
		},
	}
}

func (p composerPictures) move(from, to int) {
	items := slices.Clone(p.items.GetUntracked())
	file := items[from]
	items = slices.Delete(items, from, from+1)
	p.items.Set(slices.Insert(items, to, file))
}

// preview opens the picked pictures in the viewer at the one at i.
func (p composerPictures) preview(i int) {
	picked := p.items.GetUntracked()
	images := make([]viewerImage, len(picked))
	for j, file := range picked {
		images[j] = draftPicture(file)
	}
	p.cx.DismissKeyboard()
	p.app.openViewer(images, i)
}

// removeBadge is the round close button in the top right corner of a
// picture being edited: a disc points wide, margin from the corner, in a
// press target that reaches the corner.
func removeBadge(label string, target, disc, margin core.Points, remove func()) core.View {
	return tap(label, remove, core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0),
		Width: core.Pt(target), Height: core.Pt(target), CornerRadius: target / 2,
		AlignItems: core.AlignEnd, Padding: core.Edges{Top: margin, Right: margin}}, "",
		core.View{Class: "bg-black/60", Style: core.Style{Width: core.Pt(disc), Height: core.Pt(disc), CornerRadius: disc / 2,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: []core.Node{icon(&symbols.Close, disc*2/3, "text-white")}})
}
