package app

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

const (
	frameMetricsComponent = "frame-metrics"
	// frameBurstWindow is how long the cross-platform RequestAnimationFrame
	// sampler stays active after a scroll event, page transition or tab
	// switch: long enough for a page's transition, short enough that the
	// still frames after a scroll do not dilute its share of late ones.
	frameBurstWindow = 500 * time.Millisecond
)

// FrameMetricsComponent registers the Android native view that observes
// hardware rendering frames via Window.OnFrameMetricsAvailableListener.
func FrameMetricsComponent() nsgo.Option {
	return nsgo.Component(frameMetricsComponent, func(*core.NativeContext) core.NativeComponent {
		return androidFrameMetricsView{}
	})
}

type androidFrameMetricsView struct{}

func (androidFrameMetricsView) View() any           { return "com.lemonfish.mygoolapk.FrameMetricsView" }
func (androidFrameMetricsView) SetProp(string, any) {}
func (androidFrameMetricsView) Command(string, any) {}
func (androidFrameMetricsView) Close()              {}

// frameMetricsView mounts Android's hidden FrameMetrics observer only while
// the performance log is enabled and the app is active in the foreground.
func (a *App) frameMetricsView() core.Node {
	if a.cx.Env().OS() != core.OSAndroid {
		return core.Group{}
	}
	return core.Show{
		When: a.diagnostics.perfActive.Get,
		Then: func(*core.Scope) core.Node {
			return core.Native{
				Component: frameMetricsComponent,
				Style:     core.Style{Position: core.Absolute, Width: core.Pt(0), Height: core.Pt(0)},
				OnEvent: func(name string, payload any) {
					if name != "onFrames" {
						return
					}
					args, ok := payload.([]any)
					if !ok || len(args) != 1 {
						return
					}
					raw, ok := args[0].(string)
					if !ok {
						return
					}
					if batch, ok := parseAndroidFrameBatch(raw); ok {
						diaglog.ObserveFrameBatch(batch)
					}
				},
			}
		},
	}
}

// parseAndroidFrameBatch parses the compact payload emitted by
// FrameMetricsView.flushOnMetricsThread:
// count,jank,lost,hitchUs,activeSpanUs,activeIntervals,maxTotalUs,maxUiUs,maxSyncUs,maxGpuUs|totalTenths...|uiTenths...
func parseAndroidFrameBatch(raw string) (diaglog.FrameBatch, bool) {
	sections := strings.Split(raw, "|")
	if len(sections) != 3 {
		return diaglog.FrameBatch{}, false
	}
	head := strings.Split(sections[0], ",")
	if len(head) != 10 {
		return diaglog.FrameBatch{}, false
	}
	vals := make([]int64, 10)
	for i, part := range head {
		v, err := strconv.ParseInt(part, 10, 64)
		if err != nil || v < 0 {
			return diaglog.FrameBatch{}, false
		}
		vals[i] = v
	}
	if vals[0] == 0 {
		return diaglog.FrameBatch{}, false
	}
	parseTenths := func(s string) []time.Duration {
		if s == "" {
			return nil
		}
		parts := strings.Split(s, ",")
		out := make([]time.Duration, 0, len(parts))
		for _, p := range parts {
			v, err := strconv.ParseInt(p, 10, 64)
			if err == nil && v > 0 {
				out = append(out, time.Duration(v)*100*time.Microsecond)
			}
		}
		return out
	}
	return diaglog.FrameBatch{
		Count:           int(vals[0]),
		Jank:            int(vals[1]),
		Lost:            int(vals[2]),
		Hitch:           time.Duration(vals[3]) * time.Microsecond,
		ActiveSpan:      time.Duration(vals[4]) * time.Microsecond,
		ActiveIntervals: int(vals[5]),
		MaxDuration:     time.Duration(vals[6]) * time.Microsecond,
		MaxUI:           time.Duration(vals[7]) * time.Microsecond,
		MaxSync:         time.Duration(vals[8]) * time.Microsecond,
		MaxGPU:          time.Duration(vals[9]) * time.Microsecond,
		Durations:       parseTenths(sections[1]),
		UIs:             parseTenths(sections[2]),
	}, true
}

// displayFrameBudget returns one display frame's target duration based on the
// current display's refresh rate, falling back to 60 Hz when unreported.
func displayFrameBudget(d core.DisplayInfo) time.Duration {
	hz := d.RefreshRate
	if hz < 1 {
		hz = d.MaxRefreshRate
	}
	if hz < 1 {
		hz = 60
	}
	return time.Duration(float64(time.Second) / float64(hz))
}

// rafFrameSampler measures active frame intervals via RequestAnimationFrame on
// platforms without an on-demand hardware FrameMetrics callback (iOS, macOS,
// Windows). It runs only during short bursts triggered by user interaction so
// stationary screens stay completely idle.
type rafFrameSampler struct {
	cx         *core.Scope
	active     bool
	running    bool
	until      time.Time
	stopRAF    func()
	prevAt     time.Time
	hasPrev    bool
	scrolling  *core.Ref
	scrollPage string
	prevScroll *core.Ref
}

var frameSampler = core.NewKey[*rafFrameSampler]("frame-sampler", nil)
var scrollPage = core.NewKey("scroll-page", "")

func observeListScroll(cx *core.Scope, list *core.List, page string) {
	sampler := frameSampler.Use(cx)
	if sampler == nil || page == "" {
		return
	}
	ref := list.Ref
	start, end := list.OnScrollDragStart, list.OnScrollEnd
	list.OnScrollDragStart = func(event core.ScrollEvent) {
		if sampler.active {
			sampler.scrolling, sampler.scrollPage, sampler.prevScroll = ref, page, nil
			sampler.noteActivity()
		}
		if start != nil {
			start(event)
		}
	}
	finish := func() {
		if sampler.scrolling == ref {
			sampler.endScroll()
		}
	}
	list.OnScrollEnd = func(event core.ScrollEvent) {
		finish()
		if end != nil {
			end(event)
		}
	}
	cx.Cleanup(finish)
}

func (s *rafFrameSampler) endScroll() {
	s.scrolling, s.prevScroll = nil, nil
}

func (s *rafFrameSampler) setActive(cx *core.Scope, on bool) {
	s.cx = cx
	if on == s.active {
		return
	}
	s.active = on
	if !on {
		s.stop()
		return
	}
	// Sample an initial burst right after enabling so turning on the switch
	// immediately captures any ongoing interaction or transition.
	s.noteActivity()
}

func (s *rafFrameSampler) stop() {
	if s.stopRAF != nil {
		s.stopRAF()
		s.stopRAF = nil
	}
	s.running = false
	s.hasPrev = false
	s.endScroll()
}

func (s *rafFrameSampler) noteActivity() {
	if !s.active || s.cx == nil {
		return
	}
	s.until = time.Now().Add(frameBurstWindow)
	if s.running {
		return
	}
	s.running = true
	s.hasPrev = false
	s.cx.Run(s.schedule)
}

func (s *rafFrameSampler) schedule() {
	s.stopRAF = s.cx.RequestAnimationFrame(s.onFrame)
}

func (s *rafFrameSampler) onFrame(at time.Time) {
	s.stopRAF = nil
	if !s.active {
		s.running = false
		s.hasPrev = false
		return
	}
	// The frames' times are the display's, so their difference is how long
	// the frame before stayed on screen. Frames stop while the window is
	// hidden, which leaves a gap that is no frame.
	if dt := at.Sub(s.prevAt); s.hasPrev && dt > 0 && dt < 2*time.Second {
		budget := displayFrameBudget(s.cx.Env().Display())
		// Half a frame of room keeps the display's own jitter from counting.
		sample := diaglog.FrameSample{Duration: dt, Jank: dt > budget*3/2}
		if s.scrolling != nil && s.prevScroll == s.scrolling {
			sample.ScrollPage = s.scrollPage
		}
		if sample.Jank {
			sample.Hitch = dt - budget
		}
		if dt <= 500*time.Millisecond {
			sample.Interval = dt
		}
		diaglog.ObserveFrame(sample)
	}
	s.prevAt = at
	s.prevScroll = s.scrolling
	s.hasPrev = true
	if time.Now().Before(s.until) {
		s.schedule()
		return
	}
	s.running = false
	s.hasPrev = false
}

// frameActivityHub lets scroll handlers and navigation hooks notify the active
// diagnostics sampler without passing *App through every helper.
var frameActivityHub struct {
	mu sync.Mutex
	fn func()
}

func setFrameActivityHook(fn func()) {
	frameActivityHub.mu.Lock()
	frameActivityHub.fn = fn
	frameActivityHub.mu.Unlock()
}

// noteFrameActivity extends the active-burst frame sampler window while the
// performance log is enabled. When disabled it is a single atomic load.
func noteFrameActivity() {
	if !diaglog.PerfEnabled() {
		return
	}
	frameActivityHub.mu.Lock()
	fn := frameActivityHub.fn
	frameActivityHub.mu.Unlock()
	if fn != nil {
		fn()
	}
}
