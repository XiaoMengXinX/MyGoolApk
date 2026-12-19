package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
	"app/internal/diaglog"
)

func TestParseAndroidFrameBatch(t *testing.T) {
	raw := "comments_frost|4,2,1,14500,25000,3,22400,9100|41,50,82,224|0,25,40,91|sync,4,11600,11200|gpu,3,4800,3200|draw,4,8000,4000"
	batch, ok := parseAndroidFrameBatch(raw)
	if !ok {
		t.Fatalf("parseAndroidFrameBatch(%q) failed", raw)
	}
	if batch.Page != "comments_frost" || batch.Count != 4 || batch.Jank != 2 || batch.Lost != 1 || batch.ActiveIntervals != 3 {
		t.Fatalf("unexpected header: %+v", batch)
	}
	if batch.Hitch != 14500*time.Microsecond || batch.MaxDuration != 22400*time.Microsecond ||
		batch.MaxUI != 9100*time.Microsecond || batch.Stages["sync"].Max != 11200*time.Microsecond || batch.Stages["gpu"].Max != 3200*time.Microsecond {
		t.Fatalf("unexpected durations: %+v", batch)
	}
	if len(batch.Durations) != 4 || batch.Durations[0] != 4100*time.Microsecond || batch.Durations[3] != 22400*time.Microsecond {
		t.Fatalf("unexpected total samples: %+v", batch.Durations)
	}
	if len(batch.UIs) != 4 || batch.UIs[3] != 9100*time.Microsecond {
		t.Fatalf("unexpected ui samples: %+v", batch.UIs)
	}

	diaglog.SetPerf(true)
	t.Cleanup(func() { diaglog.SetPerf(false) })
	diaglog.ObserveFrameBatch(batch)
	got := diaglog.TakeTimings()
	for _, want := range []string{
		"frames[n=4 fps=120 jank=2(50.0%) unreported=1 hitch=14.5ms",
		"max=22.4ms",
		"ui_p95=9.1ms ui_max=9.1ms draw_avg=2.0ms draw_max=4.0ms",
		"gpu_avg=1.6ms gpu_max=3.2ms gpu_n=3 sync_avg=2.9ms sync_max=11.2ms]",
		"page_comments_frost[n=4 fps=120 jank=2(50.0%)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("TakeTimings = %q, missing %q", got, want)
		}
	}

	if b, ok := parseAndroidFrameBatch("feed|1,1,0,1000,0,0,18000,0|180|0"); !ok || b.Jank != 1 || len(b.Stages) != 0 {
		t.Fatal("missing stage metrics discarded the frame totals")
	}
	for _, bad := range []string{"", "1,2,3", "feed|1,0,0,0,0,0,1,0|1|0|gpu,0,0,0",
		"feed|2,0,0,0,0,0,1,0|1|0|draw,2,0,0", "feed|a,0,0,0,0,0,1,0|1|0|draw,1,0,0"} {
		if _, ok := parseAndroidFrameBatch(bad); ok {
			t.Fatalf("parseAndroidFrameBatch(%q) unexpectedly succeeded", bad)
		}
	}
}

func TestHeadlineScrollSamplesExcludeIdleAndProgrammaticMovement(t *testing.T) {
	root := Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
		return &columnPages{fakeBackend: newFakeBackend()}, nil
	})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{HomeChannelOrder: []string{"headline", "follow"}, PerfLogUntil: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		return root(cx)
	}, nsgotest.Size(390, 800), nsgotest.Environment(core.Environment{
		OS: core.OSIOS, Idiom: core.IdiomPhone, ReduceMotion: true,
	}))
	post := app.WaitFor("text:动态100", time.Second)
	list := fmt.Sprintf("view:%d", detailList(t, post).ID)
	if initial := diaglog.TakeTimings(); strings.Contains(initial, "scroll_") {
		t.Fatalf("initial layout counted as scrolling: %s", initial)
	}
	app.Scroll(list, 480)
	if dragged := diaglog.TakeTimings(); !strings.Contains(dragged, "scroll_headline[n=") {
		t.Fatalf("missing headline scroll: %s", dragged)
	}
	app.ScrollTo(list, core.Point{})
	app.Advance(50 * time.Millisecond)
	if after := diaglog.TakeTimings(); strings.Contains(after, "scroll_") {
		t.Fatalf("frames after scroll end attributed to the list: %s", after)
	}
}

func TestScrollFramesStayWithTheirList(t *testing.T) {
	diaglog.SetPerf(true)
	t.Cleanup(func() { diaglog.SetPerf(false) })
	var sampler rafFrameSampler
	headline := core.List{Ref: new(core.Ref)}
	product := core.List{Ref: new(core.Ref)}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sampler.setActive(cx, true)
		frameSampler.Provide(cx, &sampler)
		observeListScroll(cx, &headline, "headline")
		observeListScroll(cx, &product, "product")
		return core.View{}
	}, nsgotest.Environment(core.Environment{
		OS: core.OSIOS, DisplayID: "main", Displays: []core.DisplayInfo{{ID: "main", RefreshRate: 120, MaxRefreshRate: 120}},
	}), nsgotest.ManualFrames())
	headline.OnScrollDragStart(core.ScrollEvent{})
	app.Advance(8 * time.Millisecond)
	app.Advance(8 * time.Millisecond)
	product.OnScrollDragStart(core.ScrollEvent{})
	headline.OnScrollEnd(core.ScrollEvent{})
	app.Advance(16 * time.Millisecond)
	app.Advance(15 * time.Millisecond)
	product.OnScrollEnd(core.ScrollEvent{})
	app.Advance(16 * time.Millisecond)
	got := diaglog.TakeTimings()
	for _, want := range []string{"frames[n=4 ", "scroll_headline[n=1 jank=0", "scroll_product[n=1 jank=1", "max=15.0ms]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	if next := diaglog.TakeTimings(); next != "" {
		t.Fatalf("carried samples into the next window: %s", next)
	}
}

func TestRAFFrameSamplerRecordsJankAndStopsWhenIdle(t *testing.T) {
	diaglog.SetPerf(true)
	t.Cleanup(func() { diaglog.SetPerf(false) })

	var sampler rafFrameSampler
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sampler.setActive(cx, true)
		return core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}}
	}, nsgotest.Environment(core.Environment{
		OS:       core.OSMacOS,
		Displays: []core.DisplayInfo{{ID: "main", RefreshRate: 60}},
	}), nsgotest.ManualFrames())

	// Prime first frame and step smooth 60Hz frames via the test host.
	app.Advance(16 * time.Millisecond)
	for range 4 {
		app.Advance(16667 * time.Microsecond)
	}
	got := diaglog.TakeTimings()
	if !strings.Contains(got, "frames[n=4 ") || !strings.Contains(got, "jank=0(0.0%)") {
		t.Fatalf("unexpected smooth RAF timings: %q", got)
	}

	// Simulate a 45ms dropped-frame jump on the same sampler.
	jankAt := sampler.prevAt.Add(45 * time.Millisecond)
	sampler.onFrame(jankAt)
	got = diaglog.TakeTimings()
	if !strings.Contains(got, "frames[n=1 ") || !strings.Contains(got, "jank=1(100.0%)") || !strings.Contains(got, "max=45.0ms") {
		t.Fatalf("unexpected janky RAF timings: %q", got)
	}

	// Expire the burst window and verify the sampler stops requesting frames.
	sampler.until = time.Now().Add(-time.Second)
	app.Advance(16 * time.Millisecond)
	_ = diaglog.TakeTimings()
	app.Advance(16 * time.Millisecond)
	if idle := diaglog.TakeTimings(); idle != "" {
		t.Fatalf("sampler kept collecting while idle: %q", idle)
	}
}
