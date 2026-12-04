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

// watchPerf runs the sampler while the performance log is on and the app
// is in the foreground.
func (d *diagnostics) watchPerf(cx *core.Scope) {
	env := cx.Env()
	var (
		stop         context.CancelFunc
		platformStop func()
	)
	stopAll := func() {
		if stop != nil {
			stop()
			stop = nil
		}
		if platformStop != nil {
			platformStop()
			platformStop = nil
		}
		d.raf.setActive(cx, false)
		setFrameActivityHook(nil)
	}
	cx.Cleanup(func() {
		stopAll()
		d.perfActive.Set(false)
	})
	var currentBudget time.Duration
	cx.Effect(func() {
		currentBudget = displayFrameBudget(env.Display())
		updatePlatformFrameBudget(currentBudget)
	})
	cx.Effect(func() {
		until := d.perfUntil.Get()
		active := env.Lifecycle() == core.LifecycleActive
		stopAll()
		on := !until.IsZero() && time.Now().Before(until)
		if on != diaglog.PerfEnabled() {
			diaglog.SetPerf(on)
		}
		d.perfActive.Set(on && active)
		if on && active {
			var samplePlatform func()
			platformStop, samplePlatform = startPlatformFrameMonitor(cx, currentBudget)
			if env.OS() != core.OSAndroid {
				d.raf.setActive(cx, true)
				setFrameActivityHook(d.raf.noteActivity)
			}
			ctx, cancel := context.WithDeadline(context.Background(), until)
			stop = cancel
			go d.samplePerf(ctx, samplePlatform)
		}
	})
}

func (d *diagnostics) samplePerf(ctx context.Context, samplePlatform func()) {
	cx := d.a.cx
	probe := time.NewTicker(perfProbeEvery)
	defer probe.Stop()
	next := time.Now().Add(perfSampleEvery)
	for {
		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				cx.Post(func() { d.setPerf(false) })
			}
			return
		case now := <-probe.C:
			cx.Post(func() { diaglog.Observe("graph_lag", time.Since(now), true) })
			if now.Before(next) {
				continue
			}
			next = now.Add(perfSampleEvery)
			if samplePlatform != nil {
				samplePlatform()
			}
			// ReadMemStats briefly stops the world; it stays off the graph.
			stats, timings := diaglog.RuntimeStats(), diaglog.TakeTimings()
			cx.Post(func() {
				env := cx.Env()
				battery := env.Battery()
				diaglog.Infof("perf: %s thermal=%s low_power=%t battery=%s display=%s %s", stats,
					pick(env.ThermalState(), "unknown", "nominal", "fair", "serious", "critical"),
					env.LowPowerMode() == core.LowPowerOn, batteryLevel(battery), displayRate(env.Display()), timings)
			})
		}
	}
}

// displayRate is the rate the display refreshes at now over the highest it
// can, which tells a display the system holds at a lower rate from frames
// the app renders late.
func displayRate(d core.DisplayInfo) string {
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
