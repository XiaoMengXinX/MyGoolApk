package app

import (
	"math"
	"time"
)

// flickSlow is the release speed, in points per millisecond, under which
// NSGo's Android paged scroll view settles on the nearest page rather than
// the next (ScrollPhysics.SLOW).
const flickSlow = 0.3

// flickPager keeps a flick that catches the pictures settling counting from
// the page they were on their way to. Android's paged scroll view snaps a
// released drag one page on from where it lets go, so a flick that catches
// a snap halfway lands on the page that snap was headed for, and the flick
// is lost. Positions are in pages.
type flickPager struct {
	heading  int // the page a settle is on its way to, -1 at rest
	from     int // the page the drag counts from
	dragging bool
	settling bool
	// last and prev are the drag's two newest samples, for its speed.
	last, prev flickSample
}

type flickSample struct {
	at  time.Time
	pos float64
}

func newFlickPager() *flickPager { return &flickPager{heading: -1} }

func (f *flickPager) dragStart(pos float64, now time.Time) {
	f.dragging = true
	f.settling = false
	f.from = int(math.Round(pos))
	if f.heading >= 0 && math.Abs(pos-math.Round(pos)) > 0.005 {
		f.from = f.heading
	}
	f.last = flickSample{now, pos}
	f.prev = f.last
}

func (f *flickPager) scrolled(pos float64, now time.Time) {
	if f.dragging {
		f.prev, f.last = f.last, flickSample{now, pos}
	}
}

// dragEnd returns the page the released drag should settle on and whether
// that differs from the page the platform settles it on.
func (f *flickPager) dragEnd(pos float64, now time.Time, width float64, count int) (int, bool) {
	f.dragging = false
	clamp := func(i int) int { return max(0, min(i, count-1)) }
	var speed float64 // points per millisecond
	if ms := float64(now.Sub(f.prev.at).Microseconds()) / 1000; ms > 0 {
		speed = (pos - f.prev.pos) * width / ms
	}
	half := 0.5 / width // the half point the platform's step allows
	native := clamp(int(math.Round(pos)))
	target := native
	switch {
	case speed > flickSlow:
		native = clamp(int(math.Floor(pos+half)) + 1)
		target = max(clamp(f.from+1), native)
	case speed < -flickSlow:
		native = clamp(int(math.Ceil(pos-half)) - 1)
		target = min(clamp(f.from-1), native)
	}
	f.heading = target
	return target, target != native
}

// A tap that brakes a snap starts another one toward the nearest page,
// without a drag between them. The previous flick no longer sets the target.
func (f *flickPager) momentumStart() {
	if f.settling {
		f.heading = -1
	}
	f.settling = true
}

// rest says the pictures stopped on a page.
func (f *flickPager) rest() {
	f.heading = -1
	f.settling = false
}
