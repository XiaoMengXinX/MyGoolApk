package app

import (
	"context"
	"fmt"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

const (
	// perfProbeEvery is how often a probe measures how long the graph takes
	// to run posted work, which is how long a tap or a list update waits.
	perfProbeEvery = time.Second
	// perfSampleEvery is how often the memory, power and timings go to the
	// log.
	perfSampleEvery = 30 * time.Second
)

// watchPerf keeps one sampling window until the app goes into the background.
func (d *diagnostics) watchPerf(cx *core.Scope) {
	env := cx.Env()
	if env.OS() != core.OSAndroid {
		frameSampler.Provide(cx, &d.raf)
	}
	foreground := core.NewMemo(cx, func() bool { return env.Lifecycle() != core.LifecycleBackground })
	var currentBudget time.Duration
	cx.Effect(func() {
		currentBudget = displayFrameBudget(env.Display())
		updatePlatformFrameBudget(currentBudget)
	})
	cx.Effect(func() {
		until := d.perfUntil.Get()
		on := !until.IsZero() && time.Now().Before(until)
		if on != diaglog.PerfEnabled() {
			diaglog.SetPerf(on)
		}
		if on {
			cx.AfterFunc(time.Until(until), func() { d.setPerf(false) })
		}
	})
	cx.Cleanup(func() { diaglog.SetPerf(false) })

	var wasForeground bool
	cx.Effect(func() {
		until := d.perfUntil.Get()
		on := time.Now().Before(until)
		inForeground := foreground.Get()
		d.perfActive.Set(on && inForeground)
		if wasForeground && !inForeground && on {
			flush := core.Untracked(cx, func() func() { return d.preparePerfFlush("background") })
			go flush()
		}
		d.samplePlatform = nil
		wasForeground = on && inForeground
		if !wasForeground {
			return
		}
		platformStop, samplePlatform := startPlatformFrameMonitor(cx, currentBudget)
		d.samplePlatform = samplePlatform
		if env.OS() != core.OSAndroid {
			d.raf.setActive(cx, true)
			setFrameActivityHook(func() {
				d.raf.endScroll()
				d.raf.noteActivity()
			})
		}
		ctx, cancel := context.WithCancel(context.Background())
		cx.Cleanup(func() {
			cancel()
			if platformStop != nil {
				platformStop()
			}
			d.raf.setActive(cx, false)
			setFrameActivityHook(nil)
		})
		var sample func()
		sample = func() {
			flush := d.preparePerfFlush("periodic")
			go flush()
			cx.AfterFunc(perfSampleEvery, sample)
		}
		cx.AfterFunc(perfSampleEvery, sample)
		go probePerf(cx, ctx)
	})
}

func probePerf(cx *core.Scope, ctx context.Context) {
	probe := time.NewTicker(perfProbeEvery)
	defer probe.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-probe.C:
			cx.Post(func() {
				if ctx.Err() == nil {
					diaglog.Observe("graph_lag", time.Since(now), true)
				}
			})
		}
	}
}

// preparePerfFlush reads the environment on the graph. Run the returned work
// off the graph, before reading the log for a user-requested report.
func (d *diagnostics) preparePerfFlush(reason string) func() {
	if !diaglog.PerfEnabled() {
		return func() {}
	}
	env := d.a.cx.Env()
	thermal := pick(env.ThermalState(), "unknown", "nominal", "fair", "serious", "critical")
	lowPower := env.LowPowerMode() == core.LowPowerOn
	battery, display := batteryLevel(env.Battery()), displayRate(env.OS(), env.Display())
	samplePlatform := d.samplePlatform
	return func() {
		// Another flush may already have taken the timings. Wait until it has
		// written them so an export or upload still includes that window.
		d.perfFlushMu.Lock()
		defer d.perfFlushMu.Unlock()
		if !diaglog.PerfEnabled() {
			return
		}
		if samplePlatform != nil {
			samplePlatform()
		}
		if timings := diaglog.TakeTimings(); timings != "" {
			diaglog.Infof("perf: sample=%s %s thermal=%s low_power=%t battery=%s display=%s %s",
				reason, diaglog.RuntimeStats(), thermal, lowPower, battery, display, timings)
		}
	}
}

func displayRate(platform core.OS, d core.DisplayInfo) string {
	if platform == core.OSIOS && d.MaxRefreshRate > 0 {
		return fmt.Sprintf("max_%.0fhz", d.MaxRefreshRate)
	}
	if d.RefreshRate < 1 {
		return "unknown"
	}
	return fmt.Sprintf("%.0f/%.0fhz", d.RefreshRate, max(d.RefreshRate, d.MaxRefreshRate))
}

// batteryLevel describes the battery, or says it is unknown where the
// platform reports no state, whose level then reads 0.
func batteryLevel(b core.Battery) string {
	if b.State == core.BatteryUnknown || b.Level < 0 {
		return "unknown"
	}
	return fmt.Sprintf("%d%%_%s", int(b.Level*100+0.5), pick(b.State, "unknown", "unplugged", "charging", "full"))
}

func (d *diagnostics) setPerf(on bool) {
	var until time.Time
	if on {
		until = time.Now().Add(diaglog.DebugWindow)
	}
	diaglog.Infof("diaglog: performance log %s", map[bool]string{true: "on", false: "off"}[on])
	d.perfUntil.Set(until)
	d.a.local.PerfLogUntil = until
	d.a.saveLocalState()
}

// logFirstContent records how long after launch the home list first
// showed posts, or failed to.
func logFirstContent(cx *core.Scope, l *pageList) {
	p := l.p
	var done bool
	cx.Effect(func() {
		if done {
			return
		}
		result := ""
		switch {
		case len(p.items.Get()) > 0:
			result = "content"
		case p.err.Get() != "":
			result = "error"
		case p.loaded.Get() && !p.hasMore.Get():
			result = "empty"
		default:
			return
		}
		done = true
		diaglog.Infof("perf: first home %s %dms after the Go runtime started", result, diaglog.SinceLaunch().Milliseconds())
	})
}
