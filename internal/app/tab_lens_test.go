package app

import (
	"math"
	"testing"
)

func TestTabLensSlotWidthsFillAndOverflow(t *testing.T) {
	// Narrow tabs share remaining width evenly while a wide tab keeps its own width.
	slots := tabLensSlotWidths([]float64{56, 56, 140}, 300, 12)
	if len(slots) != 3 {
		t.Fatalf("slots = %v, want 3 entries", slots)
	}
	if slots[2] != 140 {
		t.Fatalf("wide tab slot = %v, want 140", slots[2])
	}
	if slots[0] != 80 || slots[1] != 80 {
		t.Fatalf("narrow tab slots = %v, want [80, 80, 140]", slots)
	}

	// Overflow returns nil so layout falls back to horizontal scrolling.
	if over := tabLensSlotWidths([]float64{100, 100, 100, 100}, 300, 12); over != nil {
		t.Fatalf("overflowing tabs should return nil, got %v", over)
	}
}

func TestTabLensInterpolateSpanMorphsWidthAndPosition(t *testing.T) {
	spans := []tabLensSpan{
		{x: 0, width: 60},
		{x: 60, width: 100},
		{x: 160, width: 70},
	}
	mid := tabLensInterpolateSpan(spans, 0.5)
	if math.Abs(mid.x-30) > 1e-6 || math.Abs(mid.width-80) > 1e-6 {
		t.Fatalf("mid span = %+v, want {x:30 width:80}", mid)
	}
	if clamped := tabLensInterpolateSpan(spans, -1); clamped != spans[0] {
		t.Fatalf("clamped left = %+v, want %+v", clamped, spans[0])
	}
	if clamped := tabLensInterpolateSpan(spans, 9); clamped != spans[2] {
		t.Fatalf("clamped right = %+v, want %+v", clamped, spans[2])
	}
}

func TestLiquidLensFlexIsMirrorSymmetric(t *testing.T) {
	right := liquidLensFlexTarget(80, 34, 600, 0, 1800, 0)
	left := liquidLensFlexTarget(80, 34, -600, 0, 1800, 0)
	if right.scaleX <= 1.0 || right.scaleY >= 1.0 {
		t.Fatalf("accelerating lens should stretch X and squash Y: %+v", right)
	}
	if math.Abs(right.scaleX-left.scaleX) > 1e-9 || math.Abs(right.scaleY-left.scaleY) > 1e-9 {
		t.Fatalf("scale not symmetric: right=%+v left=%+v", right, left)
	}
	if math.Abs(right.driftX+left.driftX) > 1e-9 || right.driftX == 0 {
		t.Fatalf("drift not mirror-symmetric: right=%+v left=%+v", right, left)
	}
}

func TestTabLensEngineTapLiftGlideAndSettle(t *testing.T) {
	spans := []tabLensSpan{
		{x: 0, width: 58},
		{x: 58, width: 72},
		{x: 130, width: 92},
	}
	eng := newTabLensEngine()
	eng.setLayout(spans, 0, 0)
	if eng.isMoving(0) {
		t.Fatal("initial idle engine should not be moving")
	}

	// Tap tab 2: lens lifts immediately and begins springing width & X.
	if !eng.selectTab(2, true, 1.0) {
		t.Fatal("selectTab(2) should report changed")
	}
	if !eng.lifted {
		t.Fatal("tap should lift the liquid lens")
	}

	// Step through 120Hz frames for 150ms: lens should be lifted, moving, and flexed.
	maxStretch := 1.0
	for step := 1; step <= 18; step++ {
		now := 1.0 + float64(step)/120.0
		eng.stepTo(now, 34)
		if eng.flexAnim.flex.scaleX > maxStretch {
			maxStretch = eng.flexAnim.flex.scaleX
		}
	}
	if !eng.lifted || eng.liftAmount < 0.5 {
		t.Fatalf("lens should remain lifted during hang time: lifted=%v liftAmount=%v", eng.lifted, eng.liftAmount)
	}
	if eng.curX <= 5 || eng.curX >= 125 {
		t.Fatalf("lens should be mid-glide at 150ms: curX=%v", eng.curX)
	}
	if maxStretch <= 1.01 {
		t.Fatalf("expected liquid flex stretch during glide, got maxStretch=%v", maxStretch)
	}

	// Step forward to settle completely.
	for step := 19; step <= 240; step++ {
		eng.stepTo(1.0+float64(step)/120.0, 34)
	}
	if eng.lifted || eng.liftAmount > 0.01 {
		t.Fatalf("lens should unlift after hang/tap hold: lifted=%v liftAmount=%v", eng.lifted, eng.liftAmount)
	}
	if math.Abs(eng.curX-130) > 0.2 || math.Abs(eng.curW-92) > 0.2 {
		t.Fatalf("lens did not settle on tab 2: curX=%v curW=%v", eng.curX, eng.curW)
	}
	if eng.isMoving(3.5) {
		t.Fatal("settled engine should stop ticking")
	}

	// After idling for several seconds, the first 120Hz frame of a new tap must
	// not leap forward using the stale idle timestamp.
	if !eng.selectTab(0, true, 10.0) {
		t.Fatal("selectTab(0) should report changed")
	}
	eng.stepTo(10.0+1.0/120.0, 34)
	if math.Abs(eng.curX-130) > 2.0 {
		t.Fatalf("first 120Hz tick after idle jumped too far: curX=%v (start=130)", eng.curX)
	}
}

func TestTabLensSwipeDoesNotLiftGlass(t *testing.T) {
	spans := []tabLensSpan{
		{x: 0, width: 60},
		{x: 60, width: 80},
		{x: 140, width: 60},
	}
	eng := newTabLensEngine()
	eng.setLayout(spans, 0, 0)
	// First offset seeds lastOffset.
	eng.setPagerOffset(0, 400, 1.0)
	// Swiping halfway to tab 1 moves the resting pill smoothly without lifting glass.
	eng.setPagerOffset(200, 400, 1.05)
	if eng.lifted {
		t.Fatal("page swipe should not lift the liquid glass lens")
	}
	if math.Abs(eng.curX-30) > 1e-6 || math.Abs(eng.curW-70) > 1e-6 {
		t.Fatalf("unexpected interpolated swipe rect: curX=%v curW=%v", eng.curX, eng.curW)
	}
	if !eng.isTrackingSwipe(1.10) {
		t.Fatal("engine should report active swipe tracking right after pager offset")
	}
}

func TestTabLensResizeAfterSwipeRepositionsPill(t *testing.T) {
	eng := newTabLensEngine()
	wideSpans, _, _ := tabLensLayout([]float64{64, 64, 64}, 360)
	eng.setLayout(wideSpans, 0, 0)

	// Swipe to the last tab (index 2).
	eng.setPagerOffset(0, 390, 1.00)
	eng.setPagerOffset(390, 390, 1.05)
	eng.setPagerOffset(780, 390, 1.10)
	eng.syncSwipeSelected(2)

	// Shrink the tab bar (e.g. a trailing sort button docks right after a swipe).
	narrowSpans, _, _ := tabLensLayout([]float64{64, 64, 64}, 260)
	eng.setLayout(narrowSpans, 2, 1.15)
	if math.Abs(eng.curX-narrowSpans[2].x) > 0.01 || math.Abs(eng.curW-narrowSpans[2].width) > 0.01 {
		t.Fatalf("pill did not reposition on resize after swipe: got (%.2f, %.2f), want (%.2f, %.2f)",
			eng.curX, eng.curW, narrowSpans[2].x, narrowSpans[2].width)
	}

	// Also verify resizing while mid-swipe (trackingOffset still true) re-projects.
	eng.setPagerOffset(585, 390, 2.00) // pos = 1.5
	eng.setLayout(wideSpans, 2, 2.05)
	want := tabLensInterpolateSpan(wideSpans, 1.5)
	if math.Abs(eng.curX-want.x) > 0.01 || math.Abs(eng.curW-want.width) > 0.01 {
		t.Fatalf("pill did not re-project mid-swipe resize: got (%.2f, %.2f), want (%.2f, %.2f)",
			eng.curX, eng.curW, want.x, want.width)
	}
}
