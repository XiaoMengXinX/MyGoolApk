package app

import (
	"testing"
	"time"
)

func TestFlickPager(t *testing.T) {
	const width, count = 400.0, 5
	start := time.Unix(0, 0)
	ms := func(n int) time.Time { return start.Add(time.Duration(n) * time.Millisecond) }
	// flick drags from a to b over 16ms and lets go there.
	flick := func(f *flickPager, a, b float64) (int, bool) {
		f.dragStart(a, ms(0))
		f.scrolled(a, ms(8))
		f.scrolled(b, ms(16))
		return f.dragEnd(b, ms(24), width, count)
	}
	for _, tc := range []struct {
		name      string
		heading   int
		from, to  float64
		want      int
		overrides bool
	}{
		{"a flick at rest pages on, as the platform does", -1, 2, 2.2, 3, false},
		{"a flick back at rest pages back", -1, 2, 1.8, 1, false},
		{"a slow drag settles on the nearest page", -1, 2, 2.001, 2, false},
		{"a flick that catches a settle back pages on from it", 3, 3.4, 3.3, 2, true},
		{"a flick that catches a settle forward pages on from it", 3, 2.6, 2.7, 4, true},
		{"a flick against a settle goes back where it came from", 3, 2.6, 2.5, 2, false},
		{"the last page stays the last", 4, 3.6, 3.7, 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFlickPager()
			f.heading = tc.heading
			got, overrides := flick(f, tc.from, tc.to)
			if got != tc.want || overrides != tc.overrides {
				t.Fatalf("flick %g→%g heading %d = %d (override %t), want %d (override %t)",
					tc.from, tc.to, tc.heading, got, overrides, tc.want, tc.overrides)
			}
			if f.heading != got {
				t.Fatalf("heading = %d after settling toward %d", f.heading, got)
			}
		})
	}
	for _, brake := range []bool{false, true} {
		f := newFlickPager()
		flick(f, 0, 0.2)
		f.momentumStart()
		want := 2
		if brake {
			f.momentumStart()
			want = 1
		}
		if got, _ := flick(f, 0.25, 0.35); got != want {
			t.Fatalf("next flick after braking=%t reached page %d, want %d", brake, got, want)
		}
	}
	f := newFlickPager()
	flick(f, 2, 2.2)
	f.rest()
	if got, _ := flick(f, 3.0, 3.2); got != 4 {
		t.Fatalf("a flick after resting counted from %d", got-1)
	}
}
