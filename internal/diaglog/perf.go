package diaglog

import (
	"cmp"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// processStart approximates the launch: the package initializes before main.
var processStart = time.Now()

// SinceLaunch is the time since the process started.
func SinceLaunch() time.Duration { return time.Since(processStart) }

// timingCap bounds the durations kept per kind between two samples.
const timingCap = 1024

type timing struct {
	failed    int
	durations []time.Duration
	slowest   []slow // the slowest named operations, slowest first
}

type slow struct {
	name string
	d    time.Duration
}

// slowestKept is how many of the slowest operations of a kind a sample names.
const slowestKept = 3

var perf struct {
	on          atomic.Bool
	mu          sync.Mutex
	timings     map[string]*timing
	counters    map[string]int64
	frames      *frameBucket
	frameGroups map[string]*frameBucket
	mainLoop    *mainLoopBucket
	dwm         *DWMDelta
	gcCount     uint32
}

// SetPerf starts or stops collecting timings. Stopping drops those kept.
func SetPerf(on bool) {
	perf.on.Store(on)
	perf.mu.Lock()
	defer perf.mu.Unlock()
	perf.timings, perf.counters = nil, nil
	perf.frames, perf.frameGroups, perf.mainLoop, perf.dwm = nil, nil, nil, nil
}

func PerfEnabled() bool { return perf.on.Load() }

// Observe records how long one operation of kind took while the
// performance log is on.
func Observe(kind string, d time.Duration, ok bool) { ObserveNamed(kind, "", d, ok) }

// ObserveNamed is Observe for an operation a sample names among the
// slowest of its kind, such as a request by its path.
func ObserveNamed(kind, name string, d time.Duration, ok bool) {
	if !perf.on.Load() {
		return
	}
	perf.mu.Lock()
	defer perf.mu.Unlock()
	if perf.timings == nil {
		perf.timings = make(map[string]*timing)
	}
	t := perf.timings[kind]
	if t == nil {
		t = &timing{}
		perf.timings[kind] = t
	}
	if !ok {
		t.failed++
	}
	if len(t.durations) < timingCap {
		t.durations = append(t.durations, d)
	}
	if name != "" {
		i, _ := slices.BinarySearchFunc(t.slowest, d, func(s slow, d time.Duration) int { return cmp.Compare(d, s.d) })
		if i < slowestKept {
			t.slowest = slices.Insert(t.slowest, i, slow{name, d})
			t.slowest = t.slowest[:min(len(t.slowest), slowestKept)]
		}
	}
}

// Count adds n to a total, such as bytes downloaded, that the next sample
// reports.
func Count(kind string, n int64) {
	if !perf.on.Load() {
		return
	}
	perf.mu.Lock()
	defer perf.mu.Unlock()
	if perf.counters == nil {
		perf.counters = make(map[string]int64)
	}
	perf.counters[kind] += n
}

// TakeTimings summarizes the timings and totals since the last call, by
// kind, and starts over.
func TakeTimings() string {
	return strings.Join(takeTimingParts(), " ")
}

// LogPerformance keeps each page's metrics together when a sample spans lines.
func LogPerformance(reason, environment string) {
	parts := takeTimingParts()
	if len(parts) == 0 {
		return
	}
	var line strings.Builder
	fmt.Fprintf(&line, "perf: sample=%s %s %s", reason, RuntimeStats(), environment)
	for _, part := range parts {
		if line.Len()+1+len(part) > lineLimit {
			Infof("%s", line.String())
			line.Reset()
			fmt.Fprintf(&line, "perf: continued=%s", reason)
		}
		line.WriteByte(' ')
		line.WriteString(part)
	}
	Infof("%s", line.String())
}

func takeTimingParts() []string {
	perf.mu.Lock()
	timings, counters := perf.timings, perf.counters
	frames, frameGroups, mainLoop, dwm := perf.frames, perf.frameGroups, perf.mainLoop, perf.dwm
	perf.timings, perf.counters = nil, nil
	perf.frames, perf.frameGroups, perf.mainLoop, perf.dwm = nil, nil, nil, nil
	perf.mu.Unlock()
	var parts []string
	writePart := func(part string) {
		if part != "" {
			parts = append(parts, part)
		}
	}
	writePart(formatFrames("frames", frames))
	writePart(formatMainLoop(mainLoop))
	writePart(formatDWM(dwm))
	for _, page := range slices.Sorted(maps.Keys(frameGroups)) {
		writePart(formatFrames(page, frameGroups[page]))
	}
	for _, kind := range slices.Sorted(maps.Keys(timings)) {
		t := timings[kind]
		d := t.durations
		slices.Sort(d)
		var s strings.Builder
		fmt.Fprintf(&s, "%s[n=%d fail=%d p50=%s p95=%s max=%s", kind, len(d), t.failed,
			ms(quantile(d, 0.5)), ms(quantile(d, 0.95)), ms(d[len(d)-1]))
		if len(t.slowest) > 0 {
			s.WriteString(" slowest=")
			for i, o := range t.slowest {
				if i > 0 {
					s.WriteString(",")
				}
				fmt.Fprintf(&s, "%s:%s", o.name, ms(o.d))
			}
		}
		s.WriteString("]")
		writePart(s.String())
	}
	for _, name := range slices.Sorted(maps.Keys(counters)) {
		writePart(name + "=" + mb(uint64(counters[name])))
	}
	return parts
}

// quantile reads q of sorted, which is not empty.
func quantile(sorted []time.Duration, q float64) time.Duration {
	return sorted[int(q*float64(len(sorted)-1)+0.5)]
}

func ms(d time.Duration) string { return fmt.Sprintf("%dms", d.Milliseconds()) }

// RuntimeStats describes the process's memory and the collections since
// the last call.
func RuntimeStats() string {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	perf.mu.Lock()
	gcs := m.NumGC - perf.gcCount
	perf.gcCount = m.NumGC
	perf.mu.Unlock()
	var pause time.Duration
	for i := range min(gcs, uint32(len(m.PauseNs))) {
		pause = max(pause, time.Duration(m.PauseNs[(m.NumGC-1-i)%uint32(len(m.PauseNs))]))
	}
	s := fmt.Sprintf("heap=%s sys=%s goroutines=%d gc=+%d gc_pause_max=%s",
		mb(m.HeapAlloc), mb(m.Sys), runtime.NumGoroutine(), gcs, pause.Round(10*time.Microsecond))
	if name, bytes, ok := processMemory(); ok {
		s += fmt.Sprintf(" %s=%s", name, mb(bytes))
	}
	return s
}

func mb(b uint64) string { return fmt.Sprintf("%.1fMB", float64(b)/(1<<20)) }
