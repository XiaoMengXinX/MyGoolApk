package app

import (
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func isLongPhoto(im backend.Image) bool {
	return im.Width > 0 && im.Height > 0 && float64(im.Width)/float64(im.Height) < longImageRatio
}

func photoBadge(name string, leading, trailing core.Node) core.View {
	if glassUI {
		return row(core.Style{
			CornerRadius: 12, BorderCurve: cornerCurve,
			Padding: core.Symmetric(3, 8), Gap: 3, MinHeight: core.Pt(24),
			AlignItems: core.AlignCenter, Overflow: core.Hidden,
		}, "",
			glassTintedFill("", core.RGBA(0, 0.30), 1, 12, true),
			leading, core.Text{Content: name, MaxLines: 1, Class: "text-white", Style: textStyle(textCaption, 600)}, trailing).(core.View)
	}
	return row(core.Style{Padding: core.Symmetric(2, 6), Gap: 3, MinHeight: core.Pt(24),
		AlignItems: core.AlignCenter, CornerRadius: 8}, "bg-black/60",
		leading, core.Text{Content: name, MaxLines: 1, Class: "text-white", Style: textStyle(textCaption, 500)}, trailing).(core.View)
}

func (a *App) photoBadges(get func() backend.Image, live core.Node) []core.Node {
	return []core.Node{
		core.Show{When: func() bool { return isLivePhoto(get().URL) }, Then: func(*core.Scope) core.Node { return live }},
		core.Show{When: func() bool { return isHDRPhoto(get().URL) && a.showsHDR() }, Then: func(*core.Scope) core.Node {
			return photoBadge("HDR", nil, nil)
		}},
	}
}

// Skip the overlay and its controls on ordinary thumbnails.
func (a *App) thumbnailBadges(get func() backend.Image) core.Node {
	return core.Show{When: func() bool {
		im := get()
		return isLongPhoto(im) || isLivePhoto(im.URL) || isHDRPhoto(im.URL) && a.showsHDR()
	}, Then: func(*core.Scope) core.Node { return a.inlinePhotoBadges(get) }}
}

func (a *App) inlinePhotoBadges(get func() backend.Image) core.View {
	return badgeRow(append(a.liveAndHDRBadges(get), core.Show{When: func() bool { return isLongPhoto(get()) }, Then: func(*core.Scope) core.Node {
		return photoBadge("长图", nil, nil)
	}}))
}

func (a *App) liveAndHDRBadges(get func() backend.Image) []core.Node {
	return a.photoBadges(get, photoBadge("实况", icon(&symbols.MotionPhotosOn, 14, "text-white"), nil))
}

// badgeRow lays badges along the top of a picture.
func badgeRow(badges []core.Node) core.View {
	return core.View{PointerEvents: core.PointerEventsNone,
		Style: core.Style{Position: core.Absolute, Top: core.Pt(6), Left: core.Pt(6), Right: core.Pt(6),
			Direction: core.Row, Gap: 4, Wrap: core.Wrap, AlignItems: core.AlignStart},
		Children: badges,
	}
}

// showsHDR reports whether HDR photos show in HDR, and so carry the badge:
// the platform can show them and the user has not turned it off.
func (a *App) showsHDR() bool {
	return a.nativeHDR && a.hdrDisplay.Get()
}
