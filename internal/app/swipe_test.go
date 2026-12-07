package app

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestSwipeActivationForDiagonalAndVerticalDrags(t *testing.T) {
	ios := swipeActivationFor(core.OSIOS)
	android := swipeActivationFor(core.OSAndroid)

	// Keep ActiveOffsetX slightly above each platform's scroll slop (10pt iOS,
	// 8dp Android) so inner horizontal carousels still claim horizontal drags.
	if ios.ActiveOffsetX <= 10 {
		t.Fatalf("iOS ActiveOffsetX = %v, want > 10", ios.ActiveOffsetX)
	}
	if android.ActiveOffsetX <= 8 {
		t.Fatalf("Android ActiveOffsetX = %v, want > 8", android.ActiveOffsetX)
	}

	// Diagonal horizontal swipes (~35°) activate cleanly before vertical scroll slop.
	if got := ios.Decide(core.Point{X: -12, Y: 8.5}); got != 1 {
		t.Fatalf("iOS 35° diagonal swipe Decide = %d, want 1", got)
	}
	if got := android.Decide(core.Point{X: -10.5, Y: 7.4}); got != 1 {
		t.Fatalf("Android 35° diagonal swipe Decide = %d, want 1", got)
	}

	// Fast single-sample diagonal flick (~30°, dx=24, dy=14) activates instead of failing.
	if got := ios.Decide(core.Point{X: -24, Y: 14}); got != 1 {
		t.Fatalf("iOS fast diagonal flick Decide = %d, want 1", got)
	}
	if got := android.Decide(core.Point{X: -24, Y: 14}); got != 1 {
		t.Fatalf("Android fast diagonal flick Decide = %d, want 1", got)
	}

	// Vertical drags stay undecided below scroll slop and fail once past FailOffsetY.
	if got := ios.Decide(core.Point{X: 5, Y: 10}); got != 0 {
		t.Fatalf("iOS slanted vertical scroll Decide = %d, want 0", got)
	}
	if got := android.Decide(core.Point{X: 4, Y: 8}); got != 0 {
		t.Fatalf("Android slanted vertical scroll Decide = %d, want 0", got)
	}
	if got := ios.Decide(core.Point{X: 7, Y: 17}); got != -1 {
		t.Fatalf("iOS fast vertical flick Decide = %d, want -1", got)
	}
	if got := android.Decide(core.Point{X: 7, Y: 17}); got != -1 {
		t.Fatalf("Android fast vertical flick Decide = %d, want -1", got)
	}
}

func TestPageSlideTarget(t *testing.T) {
	const width = 400.0
	const count = 4

	cases := []struct {
		name      string
		from      float64
		current   float64
		velocity  float64
		cancelled bool
		want      int
	}{
		{"casual short flick left switches next", -400, -445, -420, false, 2},
		{"casual short flick right switches prev", -400, -355, 420, false, 0},
		{"slow partial drag snaps back", -400, -500, -50, false, 1},
		{"slow drag past halfway switches", -400, -620, 0, false, 2},
		{"drag past halfway then flick back cancels switch", -400, -620, 600, false, 1},
		{"tiny jitter with velocity does not switch", -400, -410, -400, false, 1},
		{"cancelled ignores velocity and settles to nearest", -400, -460, -1200, true, 1},
		{"clamps to single page step on huge flick", 0, -180, -4000, false, 1},
		{"clamps to first page boundary", 0, 80, 900, false, 0},
		{"clamps to last page boundary", -1200, -1280, -900, false, 3},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pageSlideTarget(tc.from, tc.current, tc.velocity, width, count, tc.cancelled); got != tc.want {
				t.Fatalf("pageSlideTarget(from=%.0f, cur=%.0f, v=%.0f, cancelled=%v) = %d, want %d",
					tc.from, tc.current, tc.velocity, tc.cancelled, got, tc.want)
			}
		})
	}
}
