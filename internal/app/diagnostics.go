package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/updater"

	"app/internal/diaglog"
	"app/internal/netconf"
	"app/internal/posthog"
	"app/internal/telemetry"
)

const routeDiagnostics = "diagnostics"

const issueChooserURL = projectURL + "/issues/new/choose"

const (
	// uploadCooldown keeps an accidental second press from sending the same
	// log again.
	uploadCooldown = time.Minute
	uploadTimeout  = 2 * time.Minute
	// crashReportDelay keeps an automatic crash report out of the launch's
	// own requests.
	crashReportDelay = 10 * time.Second
	// automaticLogTail is how much of the log a crash report sends by itself.
	automaticLogTail = 64 << 10
	noteLimit        = 200
	exportsDir       = "exports"
)

// diagnosticsEndpoint is where uploads go; tests point it at a local server.
var diagnosticsEndpoint = diaglog.LogsEndpoint

// startDiagnostics moves the log kept since launch into the logs directory
// and records the launch.
func startDiagnostics(cx *core.Scope, local localState) {
	logs := diaglog.Default()
	if err := logs.Attach(cx.LogsDir()); err != nil {
		diaglog.Warnf("diaglog: %v", err)
	}
	logs.SetDebugUntil(local.DebugLogUntil)
	startMobileCrashCapture(cx)
	diaglog.Infof("perf: root built %dms after the Go runtime started", diaglog.SinceLaunch().Milliseconds())
	env := cx.Env()
	environment, reported := environmentFacts(cx, local, false), env.OSVersion()
	go func() {
		diaglog.Infof("launch: %s", fieldLine(withPlatformFacts(environment, reported)))
	}()
	var last core.Lifecycle
	cx.Effect(func() {
		if l := env.Lifecycle(); l != last {
			last = l
			diaglog.Infof("lifecycle: %s", l)
		}
	})
	cx.OnNetworkChange(func(n core.Network) {
		diaglog.Infof("network: online=%t metered=%t", n.Online, n.Expensive)
	})
	switch env.OS() {
	case core.OSAndroid, core.OSMacOS, core.OSWindows:
		logUpdater(cx)
	}
}

func fieldLine(fields []diaglog.Field) string {
	var s strings.Builder
	for i, f := range fields {
		if i > 0 {
			s.WriteString(" ")
		}
		s.WriteString(f.Key)
		s.WriteString("=")
		s.WriteString(strings.ReplaceAll(f.Value, " ", "_"))
	}
	return s.String()
}

// environmentFacts is the build, device, display and settings summary at
// the head of a log export, read on the graph. It names whether the
// network settings are in use, never their values.
func environmentFacts(cx *core.Scope, local localState, insecureTLS bool) []diaglog.Field {
	info, env := core.App(), cx.Env()
	proxy := "none"
	if u, err := netconf.ParseProxy(local.Proxy); err == nil && u != nil {
		proxy = u.Scheme
	}
	model := strings.Join(strings.Fields(env.DeviceModel()), " ")
	if name := appleModelNames[model]; name != "" {
		model += " (" + name + ")"
	}
	window, display := env.Window(), env.Display()
	network := env.Network()
	textScale := "system"
	if local.TextScale > 0 {
		textScale = strconv.FormatFloat(float64(local.TextScale), 'g', 3, 32)
	}
	summary := "off"
	switch {
	case !local.AISummaryEnabled:
	case local.CustomAIEnabled:
		summary = "custom"
	case local.OfficialAISummary:
		summary = "official"
	default:
		summary = "coolapk1s"
	}
	now := time.Now()
	return []diaglog.Field{
		{Key: "version", Value: info.Version}, {Key: "build", Value: displayBuild(cx)}, {Key: "build_type", Value: buildVariant},
		{Key: "app_id", Value: info.ID}, {Key: "platform", Value: string(env.OS())}, {Key: "arch", Value: runtime.GOARCH},
		{Key: "device", Value: model},
		{Key: "idiom", Value: pick(env.Idiom(), "phone", "tablet", "desktop", "mac", "tv", "watch")},
		{Key: "window", Value: fmt.Sprintf("%.0fx%.0fdp", window.Width, window.Height)},
		{Key: "display", Value: fmt.Sprintf("%.0fx%.0fdp@%gx %s hdr=%t", display.Frame.Size.Width, display.Frame.Size.Height,
			display.Scale, displayRate(env.OS(), display), display.HDR)},
		{Key: "font_scale", Value: strconv.FormatFloat(float64(env.FontScale()), 'g', 3, 32)}, {Key: "text_scale", Value: textScale},
		{Key: "dark", Value: strconv.FormatBool(env.Dark())}, {Key: "theme_mode", Value: pick(local.ThemeMode, "system", "light", "dark")},
		{Key: "monet", Value: strconv.FormatBool(local.Monet)}, {Key: "reduce_motion", Value: strconv.FormatBool(env.ReduceMotion())},
		{Key: "locale", Value: env.Locale()}, {Key: "timezone", Value: now.Format("MST -0700")},
		{Key: "network", Value: fmt.Sprintf("online=%t metered=%t", network.Online, network.Expensive)},
		{Key: "power", Value: fmt.Sprintf("battery=%s low_power=%t thermal=%s", batteryLevel(env.Battery()), env.LowPowerMode() == core.LowPowerOn,
			pick(env.ThermalState(), "unknown", "nominal", "fair", "serious", "critical"))},
		{Key: "proxy", Value: proxy}, {Key: "custom_dns", Value: strconv.FormatBool(local.DNS != "")},
		{Key: "insecure_tls", Value: strconv.FormatBool(insecureTLS)},
		{Key: "hdr_display", Value: strconv.FormatBool(local.HDRDisplay)}, {Key: "live_photo_audio", Value: strconv.FormatBool(local.LivePhotoAudio)},
		{Key: "image_cache_limit", Value: fmt.Sprintf("%dMB", local.ImageCacheLimitMB)},
		{Key: "predictive_back", Value: strconv.FormatBool(local.PredictiveBack)}, {Key: "ai_summary", Value: summary},
		{Key: "random_device_model", Value: strconv.FormatBool(local.RandomDeviceModel)},
	}
}

// pick names the value v of an enumeration, or gives its number.
func pick[T ~int | ~uint8](v T, names ...string) string {
	if int(v) >= 0 && int(v) < len(names) {
		return names[v]
	}
	return strconv.Itoa(int(v))
}

// withPlatformFacts adds what is read off the graph: the system version,
// which may run a process on Android, the device's own facts and the
// toolchain. reported is the version the environment gave, read on the
// graph, as signals are.
func withPlatformFacts(fields []diaglog.Field, reported core.OSVersion) []diaglog.Field {
	osv := systemVersion()
	if osv == "" && reported.Major != 0 {
		osv = reported.String()
	}
	fields = append(slices.Clone(fields), diaglog.Field{Key: "os_version", Value: osv})
	fields = append(fields, deviceFacts()...)
	fields = append(fields, diaglog.Field{Key: "cpus", Value: strconv.Itoa(runtime.NumCPU())},
		diaglog.Field{Key: "go", Value: runtime.Version()}, diaglog.Field{Key: "nsgo", Value: nsgoVersion()})
	return fields
}

// nsgoVersion is the framework version the build links.
var nsgoVersion = sync.OnceValue(func() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/nsgo-dev/nsgo" {
				return dep.Version
			}
		}
	}
	return ""
})

func logUpdater(cx *core.Scope) {
	var phase updater.Phase
	var available string
	cx.Effect(func() {
		s := updater.Status(cx)
		if v := s.Available.Version; v != available && v != "" {
			diaglog.Infof("update: %s available", v)
		}
		available = s.Available.Version
		if s.Phase != phase {
			phase = s.Phase
			diaglog.Infof("update: %s", map[updater.Phase]string{
				updater.PhaseIdle: "idle", updater.PhaseDownloading: "downloading",
				updater.PhaseReady: "ready", updater.PhaseInstalling: "installing"}[phase])
		}
	})
}

type diagnosticFileAction uint8

const (
	diagnosticFilesIdle diagnosticFileAction = iota
	diagnosticExporting
	diagnosticClearing
)

// diagnostics is the state the diagnostics page shares with the app.
type diagnostics struct {
	a               *App
	debugUntil      *core.Signal[time.Time]
	perfUntil       *core.Signal[time.Time]
	perfActive      *core.Signal[bool]
	feedPhase       *core.Signal[feedFramePhase]
	logSize         *core.Signal[int64]
	crashes         *core.Signal[int]
	fileAction      *core.Signal[diagnosticFileAction]
	lastUpload      time.Time
	manualUploads   map[context.Context]context.CancelFunc
	cancelAutomatic context.CancelFunc
	raf             rafFrameSampler
	samplePlatform  func()
	perfFlushMu     sync.Mutex
}

func (a *App) newDiagnostics(cx *core.Scope) *diagnostics {
	perfUntil := a.local.PerfLogUntil
	if !time.Now().Before(perfUntil) {
		perfUntil = time.Time{}
	}
	d := &diagnostics{a: a,
		debugUntil: core.NewSignal(cx, diaglog.Default().DebugUntil()),
		perfUntil:  core.NewSignal(cx, perfUntil),
		perfActive: core.NewSignal(cx, false),
		feedPhase:  core.NewSignal(cx, feedFramePhase{}),
		logSize:    core.NewSignal(cx, int64(0)),
		crashes:    core.NewSignal(cx, 0),
		fileAction: core.NewSignal(cx, diagnosticFilesIdle),
	}
	d.watchPerf(cx)
	d.reportCrashes(cx)
	return d
}

// measure reads the size of the log and the number of crash reports.
func (d *diagnostics) measure() {
	cx := d.a.cx
	go func() {
		size := diaglog.Default().Size()
		reports, err := cx.CrashReports()
		if err != nil {
			diaglog.Warnf("crash reports: %v", err)
		}
		cx.Post(func() {
			d.logSize.Set(size)
			d.crashes.Set(len(reports))
		})
	}()
}

func (d *diagnostics) setDebug(on bool) {
	var until time.Time
	if on {
		until = time.Now().Add(diaglog.DebugWindow)
	}
	diaglog.Default().SetDebugUntil(until)
	diaglog.Infof("diaglog: debug level %s", map[bool]string{true: "on", false: "off"}[on])
	d.debugUntil.Set(until)
	d.a.local.DebugLogUntil = until
	d.a.saveLocalState()
}

// debugLeft describes when the debug level turns itself off.
func debugLeft(until, now time.Time) string {
	left := until.Sub(now)
	if left >= time.Hour {
		return fmt.Sprintf("将于 %d 小时后自动关闭", int((left+time.Hour-1)/time.Hour))
	}
	return fmt.Sprintf("将于 %d 分钟后自动关闭", max(1, int((left+time.Minute-1)/time.Minute)))
}

// collect reads what an export or an upload holds. It runs off the graph;
// environment was read on it.
func (d *diagnostics) collect(environment []diaglog.Field, reportID, note string, automatic bool) (diaglog.Bundle, []core.CrashReport, error) {
	b := diaglog.Bundle{ReportID: reportID, Created: time.Now(), Note: note, Environment: environment}
	reports, err := d.a.cx.CrashReports()
	if err != nil || automatic && len(reports) == 0 {
		return b, nil, err
	}
	for _, r := range reports {
		text, err := readCrash(r, reportID != "")
		if err != nil {
			return b, nil, err
		}
		b.Crashes = append(b.Crashes, diaglog.Crash{Time: r.Time, Kind: r.Kind, Version: r.Version, Build: r.Build, Platform: r.Platform, Text: text})
	}
	if automatic {
		b.Log, err = diaglog.Default().DefaultLevelTail(automaticLogTail)
	} else {
		b.Log, err = diaglog.Default().Contents()
	}
	return b, reports, err
}

func readCrash(r core.CrashReport, uploading bool) (string, error) {
	f, err := r.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	var src io.Reader = f
	if uploading {
		// Send uses the extra byte to mark a truncated trace.
		src = io.LimitReader(f, diaglog.CrashUploadLimit+1)
	}
	b, err := io.ReadAll(src)
	return string(b), err
}

func (d *diagnostics) environment() []diaglog.Field {
	a := d.a
	stats := "unavailable"
	if a.telemetry != nil {
		stats = map[bool]string{true: "on", false: "off"}[a.telemetry.client.Enabled(telemetry.All)]
	}
	return append(environmentFacts(a.cx, a.local, a.insecureTLS.GetUntracked()),
		diaglog.Field{Key: "logged_in", Value: strconv.FormatBool(a.account.uid.GetUntracked() != "")},
		diaglog.Field{Key: "telemetry", Value: stats},
		diaglog.Field{Key: "debug_log", Value: strconv.FormatBool(diaglog.Default().DebugEnabled())},
		diaglog.Field{Key: "perf_log", Value: strconv.FormatBool(diaglog.PerfEnabled())})
}

// export writes the redacted log to a file of its own and hands it to the
// system: the share sheet on phones, a save dialog on desktops.
func (d *diagnostics) export() {
	if d.fileAction.GetUntracked() != diagnosticFilesIdle {
		return
	}
	a, cx := d.a, d.a.cx
	d.fileAction.Set(diagnosticExporting)
	environment, env := d.environment(), cx.Env()
	reported := env.OSVersion()
	dir := filepath.Join(cx.LogsDir(), exportsDir)
	flushPerf := d.preparePerfFlush("export")
	go func() {
		flushPerf()
		path, err := func() (string, error) {
			b, _, err := d.collect(withPlatformFacts(environment, reported), "", "", false)
			if err != nil {
				return "", err
			}
			// Only the newest export is kept: the share sheet reads it after
			// this returns.
			if err := os.RemoveAll(dir); err != nil {
				return "", err
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return "", err
			}
			name := "MyGoolApk-diagnostic-" + b.Created.Format("20060102-150405")
			path := filepath.Join(dir, name+".zip")
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return "", err
			}
			if err := b.WriteZip(f, name+".log"); err != nil {
				f.Close()
				return "", err
			}
			return path, f.Close()
		}()
		cx.Post(func() {
			d.fileAction.Set(diagnosticFilesIdle)
			if err != nil {
				diaglog.Warnf("diaglog: export: %v", err)
				a.notice("导出失败：" + err.Error())
				return
			}
			file := core.SharedFile{Path: path, Name: filepath.Base(path), MIME: "application/zip"}
			if platform := env.OS(); platform == core.OSAndroid || platform == core.OSIOS {
				cx.Share(core.ShareOptions{Files: []core.SharedFile{file}}, func(shown bool, err error) {
					if err != nil {
						a.notice("无法分享日志：" + err.Error())
					}
				})
				return
			}
			cx.SaveFile(core.SaveOptions{Path: path, Name: file.Name, MIME: file.MIME}, func(saved bool, _ string, err error) {
				switch {
				case err != nil:
					a.notice("保存失败：" + err.Error())
				case saved:
					a.notice("日志已保存")
				}
			})
		})
	}()
}

// clear removes the log, the exports and the crash reports.
func (d *diagnostics) clear() {
	if d.fileAction.GetUntracked() != diagnosticFilesIdle {
		return
	}
	a, cx := d.a, d.a.cx
	d.fileAction.Set(diagnosticClearing)
	dir := filepath.Join(cx.LogsDir(), exportsDir)
	go func() {
		err := diaglog.Default().Clear()
		err = errors.Join(err, os.RemoveAll(dir))
		reports, readErr := cx.CrashReports()
		err = errors.Join(err, readErr)
		for _, r := range reports {
			err = errors.Join(err, r.Acknowledge())
		}
		cx.Post(func() {
			d.fileAction.Set(diagnosticFilesIdle)
			d.measure()
			if err != nil {
				diaglog.Warnf("diaglog: clear: %v", err)
				a.notice("未能清空全部日志")
				return
			}
			a.notice("本地日志已清空")
		})
	}()
}

type uploadPhase uint8

const (
	uploadReady uploadPhase = iota
	uploadSending
	uploadDone
	uploadFailed
)

// upload is one run of the upload sheet.
type upload struct {
	ctx     context.Context // the sheet's, which stops a request when it closes
	phase   *core.Signal[uploadPhase]
	note    *core.Signal[string]
	receipt *core.Signal[string]
	failure *core.Signal[string]
}

func (d *diagnostics) stopUploads(automaticOnly bool) {
	if d.cancelAutomatic != nil {
		d.cancelAutomatic()
	}
	if !automaticOnly {
		for _, cancel := range d.manualUploads {
			cancel()
		}
	}
}

func (d *diagnostics) send(cx *core.Scope, u *upload) {
	if u.phase.GetUntracked() == uploadSending {
		return
	}
	if !telemetryOn(d.a) {
		d.a.notice("遥测数据已关闭，诊断日志只能导出")
		return
	}
	if wait := uploadCooldown - time.Since(d.lastUpload); wait > 0 {
		u.failure.Set(fmt.Sprintf("刚刚已上传，请在 %d 秒后重试", int(wait.Seconds())+1))
		u.phase.Set(uploadFailed)
		return
	}
	cx.DismissKeyboard()
	u.phase.Set(uploadSending)
	note := strings.TrimSpace(u.note.GetUntracked())
	if r := []rune(note); len(r) > noteLimit {
		note = string(r[:noteLimit])
	}
	report := d.newReport(cx, note, false)
	ctx, cancel := context.WithTimeout(u.ctx, uploadTimeout)
	if d.manualUploads == nil {
		d.manualUploads = make(map[context.Context]context.CancelFunc)
	}
	d.manualUploads[ctx] = cancel
	go func() {
		defer cancel()
		id, err := report(ctx)
		d.a.cx.Post(func() {
			delete(d.manualUploads, ctx)
			if u.ctx.Err() != nil || cx.Disposed() {
				return // the sheet closed and stopped the upload
			}
			if err != nil {
				diaglog.Warnf("diaglog: upload: %v", err)
				u.failure.Set(uploadFailure(err))
				u.phase.Set(uploadFailed)
				return
			}
			d.lastUpload = time.Now()
			u.receipt.Set(id)
			u.phase.Set(uploadDone)
			d.measure()
		})
	}()
}

// newReport reads, on the graph, what a report says of the app, and
// returns the upload of it with its receipt, to run off the graph. An
// automatic report holds only the crash reports and the newest default
// level entries of the log. Crash reports it sends are acknowledged.
func (d *diagnostics) newReport(cx *core.Scope, note string, automatic bool) func(context.Context) (string, error) {
	environment, env := d.environment(), cx.Env()
	reported := env.OSVersion()
	resource := diaglog.Resource{Version: core.App().Version, Build: displayBuild(cx), Platform: string(env.OS()),
		DebugEnabled: diaglog.Default().DebugEnabled(), Automatic: automatic}
	var flushPerf func()
	if !automatic {
		flushPerf = d.preparePerfFlush("upload")
	}
	return func(ctx context.Context) (string, error) {
		if flushPerf != nil {
			flushPerf()
		}
		id := diaglog.NewReportID()
		b, reports, err := d.collect(environment, id, note, automatic)
		if err != nil {
			return id, err
		}
		if automatic && len(reports) == 0 {
			return "", nil
		}
		if err := ctx.Err(); err != nil {
			return id, err
		}
		b.Environment = withPlatformFacts(b.Environment, reported)
		for _, f := range b.Environment {
			if f.Key == "os_version" {
				resource.OSVersion = f.Value
			}
		}
		sent, err := b.Send(ctx, posthog.Client(posthogIngestProxy, 0), diagnosticsEndpoint, posthogReleaseToken, resource)
		if err != nil {
			return id, err
		}
		diaglog.Infof("diaglog: report %s sent in %d requests, automatic=%t", id, sent, automatic)
		for _, r := range reports {
			if err := r.Acknowledge(); err != nil {
				diaglog.Warnf("crash reports: %v", err)
			}
		}
		return id, nil
	}
}

// reportCrashes sends, a while after launch, the crash reports an earlier
// process left, when telemetry and automatic crash reports are on.
func (d *diagnostics) reportCrashes(cx *core.Scope) {
	a := d.a
	allowed := func() bool { return telemetryOn(a) && a.local.AutoCrashReports }
	if !allowed() || !diaglog.CanUpload(posthogReleaseToken) {
		return
	}
	session := cx.Context()
	cx.AfterFunc(crashReportDelay, func() {
		if !allowed() {
			return
		}
		report := d.newReport(cx, "", true)
		ctx, cancel := context.WithTimeout(session, uploadTimeout)
		d.cancelAutomatic = cancel
		go func() {
			defer cancel()
			if _, err := report(ctx); err != nil && !errors.Is(err, context.Canceled) {
				diaglog.Warnf("diaglog: crash report: %v", err)
			}
		}()
	})
}

func uploadFailure(err error) string {
	var status *diaglog.UploadError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "上传超时，请检查网络后重试，或导出日志文件。"
	case errors.As(err, &status):
		return fmt.Sprintf("服务器拒绝了上传（HTTP %d），请稍后重试，或导出日志文件。", status.StatusCode)
	default:
		return "上传失败：" + err.Error() + "。可以稍后重试，或导出日志文件。"
	}
}

func (a *App) diagnosticsPage(cx *core.Scope) core.Node {
	d := a.diagnostics
	d.measure()
	now := core.NewSignal(cx, time.Now())
	// The remaining time and the switches follow the clock while the page is open.
	var tick func()
	tick = func() {
		cx.AfterFunc(time.Minute, func() {
			now.Set(time.Now())
			if until := d.debugUntil.GetUntracked(); !until.IsZero() && !now.GetUntracked().Before(until) {
				d.debugUntil.Set(time.Time{})
			}
			tick()
		})
	}
	tick()
	// windowed is a switch that turns itself off DebugWindow after it is
	// turned on, and says when.
	windowed := func(title, idle string, until *core.Signal[time.Time], set func(bool)) core.Node {
		return row(core.Style{MinHeight: core.Pt(64), Padding: core.Symmetric(10, 16), Gap: 16, AlignItems: core.AlignCenter}, "",
			column(fill.Merge(core.Style{Gap: 2}), "",
				label(title, textBody, 400, "text-on-surface"),
				core.Text{ContentFunc: func() string {
					if t := until.Get(); !t.IsZero() {
						return debugLeft(t, now.Get())
					}
					return idle
				}, Class: "text-on-surface-variant", MaxLines: 2, Style: textStyle(textSecondary, 400)}),
			appSwitch(func() bool { return !until.Get().IsZero() }, nil, func(on bool) {
				set(on)
				now.Set(time.Now())
			}, title))
	}
	sheetOpen := core.NewSignal(cx, false)
	confirmClear := func() {
		cx.ShowAlert(core.AlertConfig{
			Title: "清空本地日志？", Message: "将删除本地的诊断日志、导出文件和崩溃报告。", Cancelable: true,
			Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "清空", Role: core.AlertDestructive}},
		}, func(choice int) {
			if choice == 1 {
				d.clear()
			}
		})
	}
	busyLabel := func(action diagnosticFileAction) core.Node {
		return core.Dynamic(func(*core.Scope) core.Node {
			if d.fileAction.Get() == action {
				return label("处理中", textSecondary, 400, "text-on-surface-variant")
			}
			return core.Group{}
		})
	}
	summary := func() string {
		s := "本地日志 " + cacheSizeLabel(d.logSize.Get())
		if n := d.crashes.Get(); n > 0 {
			s += fmt.Sprintf("，%d 份崩溃报告", n)
		}
		return s + "。日志只保存在本地，上传和导出前会移除账号凭据、Cookie 和链接参数。"
	}
	return a.screen(titled("诊断与反馈"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(
				windowed("调试日志", "记录更详细的过程，开启 24 小时后自动关闭", d.debugUntil, d.setDebug),
				windowed("性能记录", "每 30 秒记录内存、帧率、界面响应和加载耗时，开启 24 小时后自动关闭", d.perfUntil, d.setPerf),
			),
			settingsLabel("反馈"),
			listGroup(
				listItem(&symbols.Upload, "上传诊断日志", nil, func() { sheetOpen.Set(true) }),
				listItem(&symbols.Share, "导出日志文件", busyLabel(diagnosticExporting), d.export),
				listItem(&symbols.Delete, "清空本地日志", busyLabel(diagnosticClearing), func() {
					if d.fileAction.GetUntracked() == diagnosticFilesIdle {
						confirmClear()
					}
				}),
				listItem(&symbols.BugReport, "提交 Issue", icon(&symbols.OpenInNew, 20, "text-on-surface-variant"), func() {
					a.openWeb(issueChooserURL)
				}),
			),
			core.Text{ContentFunc: summary, Class: "text-on-surface-variant",
				Style: textStyle(textSecondary, 400).Merge(core.Style{Padding: core.Symmetric(4, 16)})},
			bottomSpace(24, true),
		)}},
		sheetFor(sheetOpen.Get, false, func(cx *core.Scope, _ bool, open func() bool) core.Node {
			return a.uploadSheet(cx, open, func() { sheetOpen.Set(false) })
		}))
}

func (a *App) uploadSheet(cx *core.Scope, open func() bool, close func()) core.Node {
	d := a.diagnostics
	// The sheet outlives its closing to animate out; the upload stops when
	// it closes.
	ctx, cancel := context.WithCancel(cx.Context())
	u := &upload{ctx: ctx,
		phase: core.NewSignal(cx, uploadReady), note: core.NewSignal(cx, ""),
		receipt: core.NewSignal(cx, ""), failure: core.NewSignal(cx, ""),
	}
	dismiss := func() {
		cancel()
		cx.DismissKeyboard()
		close()
	}
	exportInstead := func() {
		dismiss()
		d.export()
	}
	body := func(text string) core.Node {
		return core.Text{Content: text, Class: "text-on-surface-variant", Style: textStyle(textBody, 400)}
	}
	buttons := func(children ...core.Node) core.Node {
		return row(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd, Gap: 8, Wrap: core.Wrap}, "", children...)
	}
	// The content is rebuilt on each phase; the upload belongs to the sheet.
	content := core.Dynamic(func(*core.Scope) core.Node {
		exportOnly := func(reason string) core.Node {
			return core.Group{
				body(reason),
				buttons(textButton("取消", dismiss), filledButton("导出日志", func() bool { return true }, exportInstead)),
			}
		}
		switch {
		case !diaglog.CanUpload(posthogReleaseToken):
			return exportOnly("当前开发构建未配置上报通道，请使用导出日志。")
		case !telemetryOn(a):
			return exportOnly("遥测数据已关闭，诊断日志只能导出。在「隐私」中开启遥测数据后可以上传。")
		}
		switch u.phase.Get() {
		case uploadDone:
			receipt := u.receipt.GetUntracked()
			return core.Group{
				body("已上传。提交 Issue 时请填写这个回执码，回执码 14 天内有效。"),
				core.Text{Content: receipt, Class: "text-on-surface",
					Style: textStyle(textTitle, 500).Merge(core.Style{TextAlign: core.TextAlignCenter, Padding: core.Symmetric(8, 0)})},
				buttons(textButton("完成", dismiss), textButton("复制回执码", func() {
					cx.SetClipboard(receipt)
					a.notice("已复制回执码")
				}), filledButton("提交 Issue", func() bool { return true }, func() {
					dismiss()
					a.openWeb(issueChooserURL)
				})),
			}
		case uploadFailed:
			return core.Group{
				body(u.failure.GetUntracked()),
				buttons(textButton("关闭", dismiss), textButton("导出日志", exportInstead),
					filledButton("重试", func() bool { return true }, func() { d.send(cx, u) })),
			}
		}
		sending := u.phase.Get() == uploadSending
		return core.Group{
			core.Text{ContentFunc: func() string {
				crashes := "不含崩溃报告"
				if n := d.crashes.Get(); n > 0 {
					crashes = fmt.Sprintf("包含 %d 份崩溃报告", n)
				}
				return fmt.Sprintf("将上传本地日志（%s，%s）和运行环境摘要，压缩后上传。内容不含账号凭据、Cookie、私信、动态和评论正文，链接只保留域名和路径。",
					cacheSizeLabel(d.logSize.Get()), crashes)
			}, Class: "text-on-surface-variant", Style: textStyle(textBody, 400)},
			sheetTextField(cx, core.Input{
				Label: "问题描述", Placeholder: "简单描述问题（可选）", Value: u.note.Get, OnChange: u.note.Set,
				MaxLength: noteLimit, Disabled: func() bool { return sending },
				Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(8, 12), CornerRadius: 12}),
			}),
			buttons(textButton("取消", dismiss), filledButton(map[bool]string{false: "上传", true: "上传中…"}[sending],
				func() bool { return !sending }, func() { d.send(cx, u) })),
		}
	})
	return a.bottomSheet(open, dismiss,
		label("上传诊断日志", textTitle, 500, "text-on-surface"), content)
}
