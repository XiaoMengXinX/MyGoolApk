package app

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestFollowSpringCurves(t *testing.T) {
	if got := followMorphSpring.progress(0); got != 0 {
		t.Fatalf("morph progress(0) = %v, want 0", got)
	}
	mid := followMorphSpring.progress(0.18)
	if mid <= 0.1 || mid >= 0.99 {
		t.Fatalf("morph progress(0.18) = %v, want strictly between 0.1 and 0.99", mid)
	}
	end := followMorphSpring.progress(followMorphSpring.settlingDuration())
	if math.Abs(end-1) > 0.02 {
		t.Fatalf("morph settle progress = %v, want ~1", end)
	}

	// Underdamped release spring should overshoot past 1.0 before settling.
	peak := 0.0
	for i := 1; i <= 100; i++ {
		if p := followPressUpSpring.progress(float64(i) * 0.01); p > peak {
			peak = p
		}
	}
	if peak <= 1.05 {
		t.Fatalf("press-up spring peak = %v, want underdamped overshoot > 1.05", peak)
	}
}

func TestFollowDyeAndShineSweep(t *testing.T) {
	// Following dissolves paint from 1 -> 0 while sweeping shine diagonally.
	start := followDyeAt(0, false)
	mid := followDyeAt(0.16, false)
	end := followDyeAt(followDyeDuration, false)
	if start.fill != 1 || end.fill != 0 {
		t.Fatalf("dissolve fill endpoints: start=%v end=%v, want 1 -> 0", start.fill, end.fill)
	}
	if mid.fill <= 0 || mid.fill >= 1 {
		t.Fatalf("dissolve mid fill = %v, want in (0, 1)", mid.fill)
	}
	if mid.shineAlpha <= 0.5 || start.shineAlpha != 0 || end.shineAlpha > 0.001 {
		t.Fatalf("shine alpha curve = start:%v mid:%v end:%v", start.shineAlpha, mid.shineAlpha, end.shineAlpha)
	}
	if !(start.shine < mid.shine && mid.shine < end.shine) {
		t.Fatalf("shine sweep not monotonic: %v -> %v -> %v", start.shine, mid.shine, end.shine)
	}

	// Unfollowing paints back in from 0 -> 1.
	reStart := followDyeAt(0, true)
	reEnd := followDyeAt(followDyeDuration, true)
	if reStart.fill != 0 || reEnd.fill != 1 {
		t.Fatalf("paint-in endpoints: start=%v end=%v, want 0 -> 1", reStart.fill, reEnd.fill)
	}
}

func TestFollowGlyphRoll(t *testing.T) {
	// Stagger makes later glyphs trail earlier ones.
	first := followRollLocal(0.4, 0, 3)
	last := followRollLocal(0.4, 2, 3)
	if !(first > last) {
		t.Fatalf("expected left-to-right stagger: first=%v last=%v", first, last)
	}
	outMid := followRollOutgoing(0.5)
	if outMid.dy >= 0 || outMid.blur <= 0 || outMid.alpha >= 1 {
		t.Fatalf("outgoing roll at 0.5 = %+v, want upward/blurred/fading", outMid)
	}
	inStart := followRollIncoming(0)
	inEnd := followRollIncoming(1)
	if inStart.dy <= 0 || inStart.alpha != 0 || math.Abs(inEnd.dy) > 1e-6 || inEnd.alpha != 1 || inEnd.blur != 0 {
		t.Fatalf("incoming roll endpoints: start=%+v end=%+v", inStart, inEnd)
	}
}

func TestFollowMotionLifecycle(t *testing.T) {
	var m followMotion
	if m.updateState(false, 68, 0, false) {
		t.Fatal("initial state should not trigger transition")
	}
	if m.isMoving(0) {
		t.Fatal("idle button should not report moving")
	}
	// Press down scales up.
	m.setPressed(true, 1.0, false)
	if s := m.scale(1.07); s <= 1.01 {
		t.Fatalf("pressed scale = %v, want > 1.01", s)
	}
	// Release and transition to followed.
	m.setPressed(false, 1.1, false)
	if !m.updateState(true, 84, 1.1, false) {
		t.Fatal("follow toggle should report stateChanged")
	}
	if !m.isMoving(1.2) {
		t.Fatal("transitioning button should report moving")
	}
	if w := m.width(1.25); w <= 68 || w >= 84 {
		t.Fatalf("mid-morph width = %v, want strictly between 68 and 84", w)
	}
	if m.isMoving(5.0) {
		t.Fatal("motion should settle and stop display link after animations finish")
	}
	if w := m.width(5.0); math.Abs(w-84) > 0.01 {
		t.Fatalf("settled width = %v, want 84", w)
	}
}

func TestGlassDetailFollowButtonPreservesNodeAcrossToggle(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  core.Environment
		w, h core.Points
	}{
		{"ios26", core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 26}}, 390, 844},
		{"macos26", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, OSVersion: core.OSVersion{Major: 26}}, 960, 760},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &authorFollowBackend{fakeBackend: newFakeBackend()}
			b.uid = "1"
			app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
				return b, nil
			}), nsgotest.Environment(tc.env), nsgotest.Size(tc.w, tc.h))
			settle(app)
			app.Press("role:button 搜索")
			app.Type("id:search-field", "https://www.coolapk.com/feed/1")
			app.Submit("id:search-field")
			settle(app)

			before := app.Find("id:list >> role:button 关注")
			beforeID := before.ID
			app.Press("id:list >> role:button 关注")
			settle(app)

			after := app.Find("id:list >> role:button 取消关注")
			if after.ID != beforeID {
				t.Fatalf("follow button node was destroyed and recreated across toggle: before=%d after=%d", beforeID, after.ID)
			}
			if !shows(app, "text:已关注") {
				t.Fatalf("expected 已关注 label after follow:\n%s", app.Dump())
			}
		})
	}
}
