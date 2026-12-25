package app

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const (
	maxViewerZoom = 4
	// quickZoomDouble is how far a finger moves to double a picture's size.
	quickZoomDouble core.Points = 120
	// tapSlop is how far a finger strays within a tap, and tapReach how far
	// from the first tap the second of a double tap lands.
	tapSlop  core.Points = 10
	tapReach core.Points = 48
)

// quickZoom is a second tap held down, whose finger then zooms the picture
// about where it landed: down magnifies, up shrinks.
type quickZoom struct {
	zp       *zoomPage
	viewport core.Size
	at       core.Point // where the finger landed, and content the point of the picture there
	content  core.Point
	from     float32
	origin   core.Points // the height the zoom is measured from
	moved    bool
}

// newQuickZoom is a quick zoom of im, shown on zp, from at in the viewport,
// nil beside the picture.
func newQuickZoom(zp *zoomPage, im backend.Image, viewport core.Size, at core.Point) *quickZoom {
	if zp == nil {
		return nil
	}
	size, scale := viewerImageSize(im, viewport), core.Points(zp.scale)
	// A picture smaller than the viewport is centered in it.
	place := func(at, offset, length, room core.Points) core.Points {
		if free := room - length*scale; free > 0 {
			return (at - free/2) / scale
		}
		return (at + offset) / scale
	}
	p := core.Point{X: place(at.X, zp.off.X, size.Width, viewport.Width), Y: place(at.Y, zp.off.Y, size.Height, viewport.Height)}
	if p.X < 0 || p.Y < 0 || p.X > size.Width || p.Y > size.Height {
		return nil
	}
	return &quickZoom{zp: zp, viewport: viewport, at: at, content: p, from: zp.scale}
}

// move follows the finger to p.
func (q *quickZoom) move(p core.Point) {
	if !q.moved {
		dx, dy := p.X-q.at.X, p.Y-q.at.Y
		if dx*dx+dy*dy < tapSlop*tapSlop {
			return
		}
		q.moved, q.origin = true, p.Y
	}
	scale := q.from * float32(math.Exp2(float64((p.Y-q.origin)/quickZoomDouble)))
	scale = max(1, min(scale, maxViewerZoom))
	// The point under the finger stays there as the middle of the view moves.
	q.zp.ref.ZoomTo(scale, &core.Point{
		X: q.content.X + (q.viewport.Width/2-q.at.X)/core.Points(scale),
		Y: q.content.Y + (q.viewport.Height/2-q.at.Y)/core.Points(scale),
	}, false)
}
