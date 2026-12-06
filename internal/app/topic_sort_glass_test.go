package app

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestTopicSortGlassMergesWhileSlidingIntoTheTabBar(t *testing.T) {
	bounds := func(x, y, w, h core.Points) core.Bounds {
		return core.Bounds{Origin: core.Point{X: x, Y: y}, Size: core.Size{Width: w, Height: h}}
	}
	centerX := func(f sortLensFrame) float64 { return f.x + f.width/2 }
	centerY := func(f sortLensFrame) float64 { return f.y + f.height/2 }
	for _, tc := range []struct {
		name                 string
		slotX, slotW, height core.Points
		chipW                core.Points
	}{
		{"phone", 306, 84, 40, 52},
		{"narrow with large text", 212, 96, 48, 68},
		{"desktop", 905, 84, 40, 52},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slotY := 28.0
			chipH := tc.height - 8
			layout := sortGlassLayout{
				chips: []core.Bounds{
					bounds(16, topicSortPadding.Top, tc.chipW, chipH),
					bounds(24+tc.chipW, topicSortPadding.Top, tc.chipW, chipH),
					bounds(32+2*tc.chipW, topicSortPadding.Top, tc.chipW, chipH),
				},
				slot: bounds(tc.slotX, 0, tc.slotW, tc.height), slotY: slotY, end: 300,
				rowTop: 300 + slotY + float64(tc.height/2-chipH+glassTabBottom-topicSortPadding.Top-topicSortPadding.Bottom),
			}
			rowH := float64(chipH + topicSortPadding.Top + topicSortPadding.Bottom)
			layout.start = selectorDockStart(layout.end-rowH, layout.end, rowH)
			start := layout.start
			mid := (start + layout.end) / 2
			startGap := centerX(layout.frame(2, 0, start)) - centerX(layout.frame(0, 0, start))
			midGap := centerX(layout.frame(2, 0, mid)) - centerX(layout.frame(0, 0, mid))
			if midGap <= 0 || midGap >= startGap {
				t.Fatalf("lenses should already be converging at mid-scroll: initial gap %.2f, midway %.2f", startGap, midGap)
			}
			for selected := range layout.chips {
				layout.selected = selected
				a, b := layout.frame(selected, 0, start), layout.frame(selected, 0, mid)
				if centerY(b) >= centerY(a) || centerX(b) <= centerX(a) {
					t.Fatalf("lens %d has not moved up and right at mid-scroll", selected)
				}
				if a.menu != 0 || b.menu <= 0 || b.menu >= 1 || b.selected >= a.selected {
					t.Fatalf("menu appearance should change during the slide: start %+v, midway %+v", a, b)
				}
				for offset := start; offset < layout.end; offset++ {
					for i := range layout.chips {
						frame := layout.frame(i, 0, offset)
						tabBottom := slotY + float64(tc.height)/2
						tabRight := float64(tc.slotX) - 8
						if frame.width > 0 && frame.y < tabBottom && frame.x < tabRight {
							t.Fatalf("lens %d (selected %d) overlaps the tabs at scroll %.0f: %+v", i, selected, offset, frame)
						}
					}
				}
				frame := layout.frame(selected, 0, layout.end-0.1)
				if math.Abs(frame.x-float64(tc.slotX)) > 0.02 || math.Abs(frame.y-slotY+float64(tc.height)/2) > 0.02 ||
					math.Abs(frame.width-float64(tc.slotW)) > 0.02 || frame.text < 1 || frame.menu < 0.99 {
					t.Fatalf("selected lens misses the menu frame: %+v", frame)
				}
				if frame := layout.frame(selected, 0, layout.end); frame.width > 0 {
					t.Fatalf("glass still overlaps the native menu: %+v", frame)
				}
			}
		})
	}
}

func TestTopicSortGlassStaysInlineAtTheInheritedHeaderOffset(t *testing.T) {
	chip := core.Bounds{Origin: core.Point{X: 16}, Size: core.Size{Width: 52, Height: 32}}
	const head = 176
	layout := sortGlassLayout{
		chips: []core.Bounds{chip}, start: selectorDockStart(head, head+42, 42), end: head + 42,
		rowTop: 248, slotY: 72,
		slot: core.Bounds{Origin: core.Point{X: 306}, Size: core.Size{Width: 84, Height: 40}},
	}
	a := layout.frame(0, 0, head)
	layout.slot = core.Bounds{}
	if b := layout.frame(0, 0, head); a != b {
		t.Fatalf("inheriting the collapsed header moved the sort chip: got %+v, want %+v", a, b)
	}
}

func TestTopicSortGlassWaitsUntilPrefixCardsScrollPast(t *testing.T) {
	chip := core.Bounds{Origin: core.Point{X: 16, Y: topicSortPadding.Top}, Size: core.Size{Width: 52, Height: 32}}
	const (
		head    = 176.0
		bannerH = 72.0
		rowH    = 44.0
		barTop  = 112.0
		slotY   = 88.0
	)
	end := head + bannerH + rowH
	start := selectorDockStart(head, end, rowH)
	if start != head+bannerH {
		t.Fatalf("dock start should wait for prefix card: got %.1f, want %.1f", start, head+bannerH)
	}
	layout := sortGlassLayout{
		chips: []core.Bounds{chip}, start: start, end: end,
		rowTop: head + barTop + bannerH, slotY: slotY,
		slot: core.Bounds{Origin: core.Point{X: 306}, Size: core.Size{Width: 84, Height: 40}},
	}
	// While the prefix card is scrolling away, the chip stays inline and moves up with the list.
	atHead := layout.frame(0, 0, head)
	midBanner := layout.frame(0, 0, head+bannerH/2)
	atStart := layout.frame(0, 0, start)
	if midBanner.x != atHead.x || atStart.x != atHead.x {
		t.Fatalf("chip drifted horizontally while prefix card scrolled: head=%+v mid=%+v start=%+v", atHead, midBanner, atStart)
	}
	if math.Abs((atHead.y-midBanner.y)-bannerH/2) > 0.01 || math.Abs((atHead.y-atStart.y)-bannerH) > 0.01 {
		t.Fatalf("chip did not scroll with the list before docking: head=%+v mid=%+v start=%+v", atHead, midBanner, atStart)
	}
	if midBanner.menu != 0 || atStart.menu != 0 {
		t.Fatalf("chip started morphing before reaching the tab bar: mid=%+v start=%+v", midBanner, atStart)
	}
	// Once past start, the chip docks smoothly into the tab bar slot.
	almostEnd := layout.frame(0, 0, end-0.1)
	if math.Abs(almostEnd.x-306) > 0.02 || math.Abs(almostEnd.y-(slotY-20)) > 0.02 || almostEnd.menu < 0.99 {
		t.Fatalf("chip missed the slot at end of dock: %+v", almostEnd)
	}
}
