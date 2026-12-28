package app

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (a *App) bigCoverImages(cx *core.Scope, pictures pictureList, count int) core.Node {
	get := pictures.get
	env := cx.Env()
	desktop := env.Desktop()
	width := core.NewSignal(cx, core.Points(0))
	height := core.NewSignal(cx, core.Points(0))
	at := core.NewSignal(cx, 0)
	settledPage := core.NewSignal(cx, 0)
	var ref core.Ref
	// On a touch screen the pictures slide by a pan (pageSlide) in a scroll
	// view that does not scroll: a drag that starts on them going up or down
	// fails the pan at once and scrolls the post. A paged scroll view there
	// keeps iOS's list waiting for its pan until the finger lifts, so the
	// post only moves by the glide after it.
	var slide *pageSlide
	if count > 1 && swipesByPan(cx) {
		slide = newPageSlide(cx, width, count)
	}
	pageAt := func(e core.ScrollEvent) int {
		return max(0, min(int(e.Offset.X/e.Size.Width+0.5), count-1))
	}
	goTo := func(next int, animated bool) {
		if !animated {
			settledPage.Set(next)
		}
		if slide != nil {
			slide.show(&ref, next, animated)
			return
		}
		ref.ScrollTo(core.Point{X: core.Points(next) * width.GetUntracked()}, animated)
	}
	coverBadges := func(image func() backend.Image) core.View {
		badges := a.inlinePhotoBadges(image)
		badges.StyleFunc = func() core.Style {
			frame := core.Size{Width: width.Get(), Height: height.Get()}
			fitted := containedSize(image(), frame)
			x := core.Pt((frame.Width-fitted.Width)/2 + 6)
			return core.Style{Left: x, Right: x, Top: core.Pt((frame.Height-fitted.Height)/2 + 6)}
		}
		return badges
	}
	sharedBadges := slide != nil && env.OS() == core.OSIOS
	pages := make([]core.Node, count)
	for i := range pages {
		image := func() backend.Image { return get()[i] }
		var badges core.Node
		if !sharedBadges {
			badges = coverBadges(image)
		}
		pages[i] = core.View{
			StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(width.Get()), Height: core.Pct(100), FlexShrink: core.NoShrink}
			},
			Children: []core.Node{core.View{
				Role: core.RoleButton, Label: fmt.Sprintf("查看第 %d 张图片", i+1),
				OnPress: func(core.PressEvent) { pictures.open(i) },
				Style:   fillAbs.Merge(core.Style{Overflow: core.Hidden}), Class: "bg-background",
				Children: []core.Node{
					a.pic(cx, func() string {
						im := image()
						if at.Get() == i {
							return inlineImageURL(im, thumbMedium)
						}
						return thumbURL(im, thumbMedium)
					}, core.Contain, "", fillAbs),
					badges,
				},
			}},
		}
	}
	content := row(core.Style{Height: core.Pct(100)}, "", pages...)
	if slide != nil {
		content = slide.row(pages, func(i int) { at.Set(i) })
	}
	pager := core.Scroll{
		TestID:     "big-cover-gallery",
		Ref:        &ref,
		Horizontal: true, HideIndicator: true,
		Behavior: core.ScrollBehavior{Paging: true, NoScroll: count == 1 || slide != nil},
		Style:    core.Style{Overflow: core.Hidden},
		StyleFunc: func() core.Style {
			ratio := bigCoverRatio(get())
			if desktop {
				// Leave room for the author, gallery controls and post actions.
				h := env.Window().Height * 0.55
				if w := width.Get(); w > 0 {
					h = min(h, w/core.Points(ratio))
				}
				return core.Style{Width: core.Pct(100), Height: core.Pt(h)}
			}
			return core.Style{AspectRatio: ratio}
		},
		OnLayout: func(b core.Bounds) {
			height.Set(b.Size.Height)
			was := width.GetUntracked()
			if b.Size.Width > 0 && b.Size.Width != was {
				width.Set(b.Size.Width)
				if was > 0 && count > 1 {
					goTo(at.GetUntracked(), false)
				}
			}
		},
		OnScroll: func(e core.ScrollEvent) {
			if !e.Stale && e.Size.Width > 0 {
				at.Set(pageAt(e))
			}
		},
		Children: []core.Node{content},
	}
	if count == 1 {
		return pager
	}
	if !hoverable {
		var gallery core.Node = pager
		if sharedBadges {
			over := []core.Node{pager}
			for i := range count {
				badges := coverBadges(func() backend.Image { return get()[i] })
				place, follow := badges.StyleFunc, overPage(cx, width, i, slide.shift.Get)
				badges.StyleFunc = func() core.Style {
					style := place()
					style.Animated = &core.AnimatedStyle{TranslateX: follow()}
					return style
				}
				over = append(over, badges)
			}
			gallery = core.View{Style: core.Style{Overflow: core.Hidden}, Children: over}
		}
		return column(core.Style{Gap: 8}, "", edgeBackStrip(cx, core.Style{}, gallery), pageIndicators(at.Get, count, nil))
	}
	pager.OnScrollEnd = func(e core.ScrollEvent) {
		if !e.Stale && e.Size.Width > 0 {
			settledPage.Set(pageAt(e))
		}
	}
	turn := func(delta int) {
		goTo(max(0, min(at.GetUntracked()+delta, count-1)), true)
	}
	arrow := func(glyph *symbol, name string, delta, edge int) core.View {
		return pointing(core.View{
			Role: core.RoleButton, Label: name, Disabled: func() bool { return settledPage.Get() == edge },
			Class: "bg-secondary-container",
			Style: core.Style{Width: core.Pt(36), Height: core.Pt(36), FlexShrink: core.NoShrink, CornerRadius: 18,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				Disabled: &core.Style{Opacity: core.Alpha(0.4)}},
			OnPress:  func(core.PressEvent) { turn(delta) },
			Children: []core.Node{icon(glyph, 24, "text-on-secondary-container")},
		})
	}
	// Keep wheel capture on the controls so the native pager and detail list
	// route scrolling over the pictures by axis.
	controls := core.View{
		Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, AlignSelf: core.AlignCenter, MaxWidth: core.Pct(100), Gap: 6, Padding: core.Symmetric(4, 0)},
		OnWheel:  pagedWheel(ref.ScrollTo, width.GetUntracked, count, at.GetUntracked, turn),
		Children: []core.Node{arrow(&symbols.ChevronLeft, "上一张图片", -1, 0), pageIndicators(at.Get, count, goTo), arrow(&symbols.ChevronRight, "下一张图片", 1, count-1)},
	}
	return column(core.Style{}, "", pager, controls)
}

// The tallest picture sizes the pager; portraits stop at 4/3 of its width.
func bigCoverRatio(images []backend.Image) float32 {
	var height float32
	for _, im := range images {
		if im.Width > 0 && im.Height > 0 {
			height = max(height, float32(im.Height)/float32(im.Width))
		}
	}
	if height == 0 {
		return 1
	}
	return 1 / min(height, 4.0/3)
}

func pageIndicators(at func() int, count int, goTo func(int, bool)) core.Node {
	dots := make([]core.Node, count)
	size := core.Points(6)
	if goTo != nil {
		size = 8
	}
	for i := range dots {
		dot := core.View{
			Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2},
			ClassFunc: func() string {
				if at() == i {
					return "bg-primary"
				}
				return "bg-outline-variant"
			},
		}
		dots[i] = dot
		if goTo != nil {
			dots[i] = link(fmt.Sprintf("切换到第 %d 张图片", i+1), func() { goTo(i, true) },
				core.Style{Width: core.Pt(18), Height: core.Pt(36), FlexShrink: core.Shrink(1),
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, dot)
		}
	}
	if goTo == nil {
		if glassUI {
			return row(core.Style{JustifyContent: core.JustifyCenter}, "",
				row(glassRegular(11, false).Merge(core.Style{Padding: core.Symmetric(6, 10), Gap: 6, AlignItems: core.AlignCenter, Overflow: core.Hidden}), "", dots...))
		}
		return row(core.Style{JustifyContent: core.JustifyCenter, Gap: 6}, "", dots...)
	}
	var width core.Points
	return core.View{
		Style:         core.Style{Direction: core.Row, FlexShrink: core.Shrink(1)},
		Children:      dots,
		OnLayout:      func(b core.Bounds) { width = b.Size.Width },
		PanActivation: core.PanActivation{ActiveOffsetX: 4, FailOffsetY: 6},
		OnPan: func(e core.PanEvent) {
			if e.Phase != core.GestureCancelled {
				next := max(0, min(int(e.Position.X/width*core.Points(count)), count-1))
				if next != at() {
					goTo(next, false)
				}
			}
		},
	}
}
