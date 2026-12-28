package app

import (
	"context"
	"errors"
	"log"
	"net"
	"runtime"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/updater"

	"app/internal/telemetry"
)

var posthogReleaseToken string // Set by the tagged release workflow.
var posthogIngestProxy string  // Optional HTTPS fallback set by the tagged release workflow.

type telemetryControl struct {
	client      *telemetry.Client
	master      *core.Signal[bool]
	homeStarted bool
}

func startTelemetry(cx *core.Scope) *telemetryControl {
	info, env := core.App(), cx.Env()
	os := env.OS()
	if !telemetry.Production(posthogReleaseToken, info.ID, string(os), info.Development) {
		return nil
	}
	m := telemetry.Metadata{Version: info.Version, Build: info.Build, Platform: string(os), CPUArch: runtime.GOARCH}
	var resolveOS func() string
	if os == core.OSAndroid {
		resolveOS = systemVersion
	} else if version := env.OSVersion(); version.Major != 0 {
		m.SystemVersion = version.String()
	}
	client, err := telemetry.Open(cx.DataDir(), posthogReleaseToken, posthogIngestProxy, m, resolveOS)
	if err != nil {
		log.Printf("telemetry: could not open local state: %v", err)
		return nil
	}
	bindTelemetryLifecycle(cx, client)
	t := &telemetryControl{client: client, master: core.NewSignal(cx, client.Enabled(telemetry.All))}
	if os == core.OSAndroid || os == core.OSMacOS {
		t.watchUpdater(cx)
	}
	return t
}

type telemetryLifecycle interface {
	Activity(active, online bool)
	Close()
	Wait(context.Context)
}

func bindTelemetryLifecycle(cx *core.Scope, client telemetryLifecycle) {
	env := cx.Env()
	cx.Cleanup(client.Close)
	// iOS also runs OnQuit when hiding. Activity pauses delivery there
	// while the worker journals events until the root is disposed.
	if env.OS() != core.OSIOS {
		cx.OnQuit(func(ctx context.Context) {
			client.Close()
			client.Wait(ctx)
		})
	}
	cx.Effect(func() {
		client.Activity(env.Lifecycle() == core.LifecycleActive, env.Network().Online)
	})
}

// telemetryOn reports whether the user allows sending anything: the
// telemetry master switch, which a build without statistics leaves off.
// Tests replace it, as their builds have no statistics.
var telemetryOn = func(a *App) bool {
	return a.telemetry != nil && a.telemetry.master.Get()
}

func (a *App) telemetryOptions(cx *core.Scope) core.Node {
	t := a.telemetry
	enabled := func(category telemetry.Category) bool {
		return t != nil && t.client.Enabled(category)
	}
	master := func() bool { return telemetryOn(a) }
	crashes := core.NewSignal(cx, a.local.AutoCrashReports)
	installation := core.NewSignal(cx, enabled(telemetry.Installation))
	experience := core.NewSignal(cx, enabled(telemetry.Experience))
	toggle := func(title, subtitle string, category telemetry.Category, selected, available func() bool) core.Node {
		return toggleOptionRow(title, subtitle, selected, available, func(on bool) {
			if category == telemetry.All && !on {
				a.diagnostics.stopUploads(false)
			}
			if err := t.client.SetEnabled(category, on); err != nil {
				a.notice("无法保存统计设置")
			}
			t.master.Set(enabled(telemetry.All))
			installation.Set(enabled(telemetry.Installation))
			experience.Set(enabled(telemetry.Experience))
		})
	}
	children := core.Group{
		listGroup(
			toggle("遥测数据", "匿名统计和诊断日志发送至 PostHog EU", telemetry.All, master, func() bool { return t != nil }),
			toggle("安装与活跃统计", "", telemetry.Installation, installation.Get, master),
			toggle("使用体验统计", "", telemetry.Experience, experience.Get, master),
			toggleOptionRowWithTitle(a.crashReportTitle(), "",
				func() bool { return master() && crashes.Get() }, master, func(on bool) {
					if !on {
						a.diagnostics.stopUploads(true)
					}
					a.local.AutoCrashReports = on
					if err := a.saveLocalState(); err != nil {
						a.local.AutoCrashReports = false
						a.notice("无法保存自动上传设置，本次已关闭自动上传")
					}
					crashes.Set(a.local.AutoCrashReports)
				}),
		),
	}
	if t == nil {
		children = append(children, core.Text{Content: "当前版本未启用统计。", Class: "text-on-surface-variant",
			Style: textStyle(textSecondary, 400).Merge(core.Style{Padding: core.Symmetric(0, 16)})})
	}
	return children
}

func (t *telemetryControl) begin(name telemetry.Operation) *telemetry.Attempt {
	if t == nil {
		return nil
	}
	return t.client.Begin(name)
}

func (t *telemetryControl) record(name telemetry.Operation, result telemetry.Result) {
	if t != nil {
		t.client.Record(name, result)
	}
}

func operationResult(err error) telemetry.Result {
	var networkError net.Error
	switch {
	case err == nil:
		return telemetry.Success
	case errors.Is(err, context.Canceled):
		return telemetry.Canceled
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkError) && networkError.Timeout():
		return telemetry.Timeout
	default:
		return telemetry.Failed
	}
}

func (t *telemetryControl) watchHome(cx *core.Scope, l *pageList) {
	if t != nil && !t.homeStarted {
		t.homeStarted = true
		watchInitialResults(cx, l, t.begin(telemetry.HomeInitialLoad))
	}
}

func watchInitialResults(cx *core.Scope, l *pageList, attempt *telemetry.Attempt) {
	if attempt == nil {
		return
	}
	p := l.p
	var finished bool
	cx.Effect(func() {
		if finished {
			return
		}
		var result telemetry.Result
		switch {
		case len(p.items.Get()) > 0:
			result = telemetry.Success
		case p.err.Get() != "", p.moreErr.Get() != "":
			result = telemetry.Failed
		case p.loaded.Get() && !p.hasMore.Get():
			result = telemetry.Empty
		default:
			return
		}
		finished = true
		attempt.Finish(result)
	})
}

func (t *telemetryControl) watchUpdater(cx *core.Scope) {
	var lastVersion string
	var lastPhase updater.Phase
	var download *telemetry.Attempt
	cx.Effect(func() {
		s := updater.Status(cx)
		if v := s.Available.Version; v != lastVersion && v != "" {
			t.record(telemetry.UpdateCheck, telemetry.Available)
		}
		lastVersion = s.Available.Version
		if s.Phase == lastPhase {
			return
		}
		switch s.Phase {
		case updater.PhaseDownloading:
			download = t.begin(telemetry.UpdateDownload)
		case updater.PhaseReady:
			download.Finish(telemetry.Success)
			download = nil
		case updater.PhaseInstalling:
			download.Finish(telemetry.Success)
			download = nil
			t.record(telemetry.UpdateInstall, telemetry.Requested)
		case updater.PhaseIdle:
			download.Finish(telemetry.Failed)
			download = nil
		}
		lastPhase = s.Phase
	})
}
