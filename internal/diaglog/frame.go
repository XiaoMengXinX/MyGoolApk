package diaglog

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const frameSampleCap = 2048

// FrameSample is the interval between two display frames, as a platform
// without frame reports measures it while something moves.
type FrameSample struct {
	ScrollPage string
	Duration   time.Duration // from the frame before to this one
	Interval   time.Duration // Duration when the two frames belong to one run of motion
	Jank       bool          // the frame came later than its display interval allows
	Hitch      time.Duration // how much later
}

// FrameBatch merges a pre-aggregated slice of frames (for example from a
// platform callback running off the Go graph).
type FrameBatch struct {
	Page            string
	Count           int
	Jank            int
	Lost            int // frames the system rendered without reporting their metrics
	Hitch           time.Duration
	ActiveSpan      time.Duration
	ActiveIntervals int
	MaxDuration     time.Duration
	MaxUI           time.Duration
	Stages          map[string]FrameStage
	Durations       []time.Duration
	UIs             []time.Duration
}

// FrameStage counts only frames for which Android supplied this metric.
type FrameStage struct {
	Count      int
	Total, Max time.Duration
}

// DWMDelta records Windows DWM compositor counters accumulated since the
// previous sample. They describe the desktop's composition as a whole, as
// DwmGetCompositionTimingInfo no longer reports one window's.
type DWMDelta struct {
	RefreshHz int
	Displayed uint64
	Dropped   uint64
	Missed    uint64
	Late      uint64
}

type frameBucket struct {
	count           int
	jank            int
	lost            int
	hitch           time.Duration
	activeSpan      time.Duration
	activeIntervals int
	maxDuration     time.Duration
	maxUI           time.Duration
	stages          map[string]FrameStage
	durations       []time.Duration
	uis             []time.Duration
}

type mainLoopBucket struct {
	count     int
	jank      int
	hitch     time.Duration
	maxWork   time.Duration
	durations []time.Duration
}

func appendBounded(dst []time.Duration, seen int, d time.Duration) []time.Duration {
	if len(dst) < frameSampleCap {
		return append(dst, d)
	}
	// A ring: the quantiles describe the latest frameSampleCap frames of the
	// window, while its counts and maxima cover all of it.
	slot := seen % frameSampleCap
	dst[slot] = d
	return dst
}

// ObserveFrame records a frame while the performance log is on.
func ObserveFrame(f FrameSample) {
	batch := FrameBatch{Count: 1, Hitch: f.Hitch, MaxDuration: f.Duration, Durations: []time.Duration{f.Duration}}
	if f.Jank {
		batch.Jank = 1
	}
	if f.Interval > 0 {
		batch.ActiveSpan, batch.ActiveIntervals = f.Interval, 1
	}
	observeFrames(batch, "scroll_", f.ScrollPage)
}

// ObserveFrameBatch merges a batch of frames into the current performance
// window while the performance log is on.
func ObserveFrameBatch(batch FrameBatch) {
	observeFrames(batch, "page_", batch.Page)
}

func observeFrames(batch FrameBatch, prefix, page string) {
	if !perf.on.Load() || batch.Count <= 0 {
		return
	}
	perf.mu.Lock()
	defer perf.mu.Unlock()
	if perf.frames == nil {
		perf.frames = &frameBucket{}
	}
	perf.frames.add(batch)
	if page != "" {
		page = prefix + page
		if perf.frameGroups == nil {
			perf.frameGroups = make(map[string]*frameBucket)
		}
		if perf.frameGroups[page] == nil {
			perf.frameGroups[page] = &frameBucket{}
		}
		perf.frameGroups[page].add(batch)
	}
}

func (b *frameBucket) add(batch FrameBatch) {
	seen := b.count
	b.count += batch.Count
	b.jank += batch.Jank
	b.lost += batch.Lost
	b.hitch += batch.Hitch
	b.activeSpan += batch.ActiveSpan
	b.activeIntervals += batch.ActiveIntervals
	b.maxDuration = max(b.maxDuration, batch.MaxDuration)
	b.maxUI = max(b.maxUI, batch.MaxUI)
	if len(batch.Stages) > 0 && b.stages == nil {
		b.stages = make(map[string]FrameStage, len(batch.Stages))
	}
	for name, sample := range batch.Stages {
		stage := b.stages[name]
		stage.Count += sample.Count
		stage.Total += sample.Total
		stage.Max = max(stage.Max, sample.Max)
		b.stages[name] = stage
	}
	for i, d := range batch.Durations {
		b.durations = appendBounded(b.durations, seen+i, d)
	}
	for i, u := range batch.UIs {
		b.uis = appendBounded(b.uis, seen+i, u)
	}
}

// ObserveMainLoop records one main-thread RunLoop work turn against the
// display's frame budget (used on iOS and macOS).
func ObserveMainLoop(work, budget time.Duration) {
	if !perf.on.Load() || work < 0 {
		return
	}
	perf.mu.Lock()
	defer perf.mu.Unlock()
	if perf.mainLoop == nil {
		perf.mainLoop = &mainLoopBucket{}
	}
	m := perf.mainLoop
	m.count++
	if budget > 0 && work > budget {
		m.jank++
		m.hitch += work - budget
	}
	if work > m.maxWork {
		m.maxWork = work
	}
	m.durations = appendBounded(m.durations, m.count-1, work)
}

// ObserveDWM records Windows DWM compositor deltas for the current window.
func ObserveDWM(d DWMDelta) {
	if !perf.on.Load() {
		return
	}
	if d.Displayed == 0 && d.Dropped == 0 && d.Missed == 0 && d.Late == 0 {
		return
	}
	perf.mu.Lock()
	defer perf.mu.Unlock()
	if perf.dwm == nil {
		perf.dwm = &DWMDelta{}
	}
	if d.RefreshHz > 0 {
		perf.dwm.RefreshHz = d.RefreshHz
	}
	perf.dwm.Displayed += d.Displayed
	perf.dwm.Dropped += d.Dropped
	perf.dwm.Missed += d.Missed
	perf.dwm.Late += d.Late
}

func formatFrames(name string, b *frameBucket) string {
	if b == nil || b.count == 0 {
		return ""
	}
	var s strings.Builder
	fmt.Fprintf(&s, "%s[n=%d", name, b.count)
	if b.activeIntervals >= 3 && b.activeSpan > 0 {
		fps := float64(b.activeIntervals) / b.activeSpan.Seconds()
		fmt.Fprintf(&s, " fps=%.0f", fps)
	}
	jankPct := float64(b.jank) * 100 / float64(b.count)
	fmt.Fprintf(&s, " jank=%d(%.1f%%)", b.jank, jankPct)
	if b.lost > 0 {
		fmt.Fprintf(&s, " unreported=%d", b.lost)
	}
	if b.hitch > 0 {
		fmt.Fprintf(&s, " hitch=%s", msPrecise(b.hitch))
	}
	if len(b.durations) > 0 {
		slices.Sort(b.durations)
		fmt.Fprintf(&s, " p50=%s p95=%s", msPrecise(quantile(b.durations, 0.5)), msPrecise(quantile(b.durations, 0.95)))
	}
	fmt.Fprintf(&s, " max=%s", msPrecise(b.maxDuration))
	if len(b.uis) > 0 {
		slices.Sort(b.uis)
		fmt.Fprintf(&s, " ui_p95=%s", msPrecise(quantile(b.uis, 0.95)))
	}
	if b.maxUI > 0 {
		fmt.Fprintf(&s, " ui_max=%s", msPrecise(b.maxUI))
	}
	for _, name := range slices.Sorted(maps.Keys(b.stages)) {
		stage := b.stages[name]
		fmt.Fprintf(&s, " %s_avg=%s %s_max=%s", name, msPrecise(stage.Total/time.Duration(stage.Count)), name, msPrecise(stage.Max))
		if stage.Count != b.count {
			fmt.Fprintf(&s, " %s_n=%d", name, stage.Count)
		}
	}
	s.WriteByte(']')
	return s.String()
}

func formatMainLoop(m *mainLoopBucket) string {
	if m == nil || m.count == 0 {
		return ""
	}
	var s strings.Builder
	jankPct := float64(m.jank) * 100 / float64(m.count)
	fmt.Fprintf(&s, "main_loop[n=%d jank=%d(%.1f%%)", m.count, m.jank, jankPct)
	if m.hitch > 0 {
		fmt.Fprintf(&s, " hitch=%s", msPrecise(m.hitch))
	}
	slices.Sort(m.durations)
	fmt.Fprintf(&s, " p50=%s p95=%s max=%s", msPrecise(quantile(m.durations, 0.5)), msPrecise(quantile(m.durations, 0.95)), msPrecise(m.maxWork))
	s.WriteByte(']')
	return s.String()
}

func formatDWM(d *DWMDelta) string {
	if d == nil {
		return ""
	}
	var s strings.Builder
	s.WriteString("dwm_desktop[")
	if d.RefreshHz > 0 {
		fmt.Fprintf(&s, "hz=%d ", d.RefreshHz)
	}
	fmt.Fprintf(&s, "displayed=%d dropped=%d missed=%d late=%d]", d.Displayed, d.Dropped, d.Missed, d.Late)
	return s.String()
}

func msPrecise(d time.Duration) string {
	if d >= 100*time.Millisecond {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
}
