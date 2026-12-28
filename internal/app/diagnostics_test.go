package app

import (
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
	"app/internal/diaglog"
)

func openDiagnostics(t *testing.T) *nsgotest.App {
	t.Helper()
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 诊断与反馈")
	settle(app)
	return app
}

// withUpload gives the test a release token and an intake answering with
// status, and returns the bodies it received.
func withUpload(t *testing.T, status int) *[][]byte {
	return withUploadFunc(t, func([]byte) int { return status })
}

func withUploadFunc(t *testing.T, status func(body []byte) int) *[][]byte {
	t.Helper()
	var bodies [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(zr)
		if r.Header.Get("Authorization") != "Bearer phc_test" || r.Header.Get("Cookie") != "" {
			t.Errorf("upload headers = %v", r.Header)
		}
		bodies = append(bodies, b)
		w.WriteHeader(status(b))
	}))
	t.Cleanup(server.Close)
	token, endpoint := posthogReleaseToken, diagnosticsEndpoint
	posthogReleaseToken, diagnosticsEndpoint = "phc_test", server.URL
	t.Cleanup(func() { posthogReleaseToken, diagnosticsEndpoint = token, endpoint })
	withTelemetry(t, true)
	return &bodies
}

// withTelemetry sets the telemetry master switch, which test builds have no
// client for.
func withTelemetry(t *testing.T, on bool) {
	t.Helper()
	was := telemetryOn
	telemetryOn = func(*App) bool { return on }
	t.Cleanup(func() { telemetryOn = was })
}

// waitFor settles until sel shows, for the work a press starts off the graph.
func waitFor(t *testing.T, app *nsgotest.App, sel string) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		if shows(app, sel) {
			return
		}
		time.Sleep(20 * time.Millisecond)
		app.Settle()
	}
	t.Fatalf("%s did not show; texts: %q", sel, app.Texts())
}

func TestDiagnosticUploadSendsRedactedLog(t *testing.T) {
	bodies := withUpload(t, http.StatusOK)
	app := openDiagnostics(t)
	// Each start attaches the log to its own logs directory.
	diaglog.Infof("test: GET https://api.coolapk.com/v6/user/space?uid=1&token=secret")
	app.Press("role:button 上传诊断日志")
	settle(app)
	if !shows(app, "text:不含账号凭据") {
		t.Fatal("the sheet does not say what the upload leaves out")
	}
	app.Type("role:textbox 问题描述", "首页加载失败")
	app.Press(`role:button "上传"`)
	waitFor(t, app, "text:已上传")

	var receipt string
	for _, text := range app.Texts() {
		if regexp.MustCompile(`^MGA-[2-9A-HJ-NP-Z]{6}$`).MatchString(text) {
			receipt = text
		}
	}
	if receipt == "" {
		t.Fatalf("no receipt shown: %q", app.Texts())
	}
	if len(*bodies) != 1 {
		t.Fatalf("%d uploads", len(*bodies))
	}
	body := string((*bodies)[0])
	if !strings.Contains(body, receipt) || !strings.Contains(body, "首页加载失败") || !strings.Contains(body, "/v6/user/space") {
		t.Fatal("the upload lacks the receipt, the note or the log")
	}
	if strings.Contains(body, "secret") || strings.Contains(body, "uid=1") {
		t.Fatal("the upload carries a credential")
	}
	var doc map[string]any
	if err := json.Unmarshal((*bodies)[0], &doc); err != nil || len(body) > diaglog.UploadLimit {
		t.Fatalf("payload is not a bounded JSON document: %v, %d bytes", err, len(body))
	}

	app.Press("role:button 复制回执码")
	settle(app)
	if !shows(app, "text:已复制回执码") {
		t.Fatal("copying the receipt did not confirm")
	}

	// A second upload right after is held back.
	app.Press("role:button 完成")
	settle(app)
	app.Press("role:button 上传诊断日志")
	settle(app)
	app.Press(`role:button "上传"`)
	waitFor(t, app, "text:刚刚已上传")
	if len(*bodies) != 1 {
		t.Fatal("the cooldown let a second upload through")
	}
}

func TestPerformanceLogFlushesBeforeUpload(t *testing.T) {
	bodies := withUpload(t, http.StatusOK)
	app := openDiagnostics(t)
	app.Press("role:switch 性能记录")
	app.Press("role:button 上传诊断日志")
	settle(app)
	diaglog.Observe("upload_tail", time.Millisecond, true)
	app.Press(`role:button "上传"`)
	waitFor(t, app, "text:已上传")
	if len(*bodies) != 1 || !strings.Contains(string((*bodies)[0]), "upload_tail[n=1") {
		t.Fatal("the upload lacked the pending performance sample")
	}
}

func TestPerformanceLogKeepsItsWindowAndFlushesOnBackgroundAndExport(t *testing.T) {
	app := openDiagnostics(t)
	app.Press("role:switch 性能记录")
	diaglog.Observe("periodic_tail", time.Millisecond, true)
	app.FastForward(perfSampleEvery - 2*time.Second)
	app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleInactive})
	app.FastForward(time.Second)
	app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleActive})
	app.FastForward(2 * time.Second)
	waitForPerfLog := func(mark string) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			log, err := diaglog.Default().Contents()
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(log), mark+"[n=1") {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("missing performance sample %s", mark)
	}
	waitForPerfLog("periodic_tail")
	diaglog.Observe("background_tail", time.Millisecond, true)
	app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleBackground})
	waitForPerfLog("background_tail")
	app.SetEnvironment(core.Environment{Lifecycle: core.LifecycleActive})
	// A busy window can exceed the log's single-line limit.
	stages := make(map[string]diaglog.FrameStage)
	for _, name := range []string{"delay", "input", "anim", "layout", "draw", "sync", "issue", "swap", "gpu"} {
		stages[name] = diaglog.FrameStage{Count: 1, Total: time.Millisecond, Max: time.Millisecond}
	}
	for i := range 16 {
		diaglog.ObserveFrameBatch(diaglog.FrameBatch{Page: fmt.Sprintf("test%d", i), Count: 1, Stages: stages})
	}
	diaglog.Observe("export_tail", time.Millisecond, true)
	app.Press("role:button 导出日志")
	for deadline := time.Now().Add(2 * time.Second); len(app.Saves) == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
		app.Settle()
	}
	if len(app.Saves) != 1 {
		t.Fatalf("%d save requests, want one", len(app.Saves))
	}
	z, err := zip.OpenReader(app.Saves[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 1 {
		t.Fatalf("%d exported files, want one log", len(z.File))
	}
	log, err := fs.ReadFile(&z.Reader, z.File[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	for _, mark := range []string{"periodic_tail", "background_tail", "page_test0", "page_test9", "export_tail"} {
		if n := strings.Count(string(log), mark+"[n=1"); n != 1 {
			t.Errorf("sample %s appears %d times in the export, want once", mark, n)
		}
	}
}

func TestDiagnosticUploadSendsTheWholeLogInParts(t *testing.T) {
	bodies := withUploadFunc(t, func(b []byte) int {
		if len(b) > diaglog.MinUploadLimit {
			return http.StatusRequestEntityTooLarge
		}
		return http.StatusOK
	})
	app := openDiagnostics(t)
	for i := range 20000 {
		diaglog.Infof("filler line %d %s", i, strings.Repeat("x", 80))
	}
	app.Press("role:button 上传诊断日志")
	settle(app)
	app.Press(`role:button "上传"`)
	waitFor(t, app, "text:已上传")
	var accepted []string
	for _, b := range *bodies {
		if len(b) <= diaglog.MinUploadLimit {
			accepted = append(accepted, string(b))
		}
	}
	all := strings.Join(accepted, "")
	if len(accepted) < 4 {
		t.Fatalf("%d requests accepted", len(accepted))
	}
	for _, i := range []int{0, 1, 9999, 19999} {
		if n := strings.Count(all, fmt.Sprintf("filler line %d x", i)); n != 1 {
			t.Fatalf("filler line %d sent %d times", i, n)
		}
	}
}

func TestDiagnosticUploadReportsRejection(t *testing.T) {
	bodies := withUpload(t, http.StatusInternalServerError)
	app := openDiagnostics(t)
	app.Press("role:button 上传诊断日志")
	settle(app)
	app.Press(`role:button "上传"`)
	waitFor(t, app, "text:HTTP 500")
	if !shows(app, "role:button 导出日志") || !shows(app, "role:button 重试") {
		t.Fatal("a failed upload offers no export or retry")
	}
	withTelemetry(t, false)
	app.Press("role:button 重试")
	waitFor(t, app, "text:遥测数据已关闭")
	if len(*bodies) != 1 {
		t.Fatal("retry sent after opt-out")
	}
}

func TestDiagnosticUploadNeedsTelemetry(t *testing.T) {
	bodies := withUpload(t, http.StatusOK)
	withTelemetry(t, false)
	app := openDiagnostics(t)
	app.Press("role:button 上传诊断日志")
	settle(app)
	if !shows(app, "text:遥测数据已关闭，诊断日志只能导出") || !shows(app, "role:button 导出日志") || shows(app, `role:button "上传"`) {
		t.Fatalf("texts: %q", app.Texts())
	}
	if len(*bodies) != 0 {
		t.Fatal("an upload went out with telemetry off")
	}
}

func TestCrashUploadReadsOnlyTheTraceHead(t *testing.T) {
	var scope *core.Scope
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	trace := strings.Repeat("goroutine 1 [running]:\n", 5000)
	if err := writeCrashReport(scope.LogsDir(), map[string]string{"kind": "go", "platform": "android"}, time.Now(), trace); err != nil {
		t.Fatal(err)
	}
	reports, err := scope.CrashReports()
	if err != nil || len(reports) != 1 {
		t.Fatalf("pending reports: %d, %v", len(reports), err)
	}
	if got, err := readCrash(reports[0], true); err != nil || got != trace[:diaglog.CrashUploadLimit+1] {
		t.Fatalf("upload read %d bytes, %v", len(got), err)
	}
	if got, err := readCrash(reports[0], false); err != nil || got != trace {
		t.Fatalf("export read %d bytes, %v", len(got), err)
	}
}

func blockedUpload(t *testing.T) (<-chan struct{}, <-chan struct{}) {
	t.Helper()
	started, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-release:
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })
	token, endpoint := posthogReleaseToken, diagnosticsEndpoint
	posthogReleaseToken, diagnosticsEndpoint = "phc_test", server.URL
	t.Cleanup(func() { posthogReleaseToken, diagnosticsEndpoint = token, endpoint })
	withTelemetry(t, true)
	return started, canceled
}

func TestDiagnosticUploadStopsWhenDisabled(t *testing.T) {
	started, canceled := blockedUpload(t)
	var master *core.Signal[bool]
	var d *diagnostics
	telemetryOn = func(a *App) bool {
		if master == nil {
			master = core.NewSignal(a.cx, true)
		}
		d = a.diagnostics
		return master.Get()
	}
	app := openDiagnostics(t)
	app.Press("role:button 上传诊断日志")
	settle(app)
	app.Press(`role:button "上传"`)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("manual upload did not start")
	}
	app.Post(func() {
		d.stopUploads(false)
		master.Set(false)
	})
	settle(app)
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("manual upload continued after opt-out")
	}
	if !shows(app, "text:遥测数据已关闭") || !shows(app, "role:button 导出日志") || shows(app, "role:button 重试") {
		t.Fatalf("sheet after opt-out: %q", app.Texts())
	}
}

func TestAutomaticCrashReportStopsWhenDisabled(t *testing.T) {
	started, canceled := blockedUpload(t)
	root := Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return newFakeBackend(), nil })
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return root(cx)
	})
	if err := writeCrashReport(scope.LogsDir(), map[string]string{"kind": "go", "platform": "android"}, time.Now(), "test crash"); err != nil {
		t.Fatal(err)
	}
	settle(app)
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 隐私")
	settle(app)
	app.FastForward(crashReportDelay)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("automatic upload did not start")
	}
	app.Press("role:switch 自动上传崩溃日志")
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("automatic upload continued after opt-out")
	}
	if reports, err := scope.CrashReports(); err != nil || len(reports) != 1 {
		t.Fatalf("pending reports after cancellation: %d, %v", len(reports), err)
	}
}

func TestAutomaticCrashReportSwitch(t *testing.T) {
	withTelemetry(t, true)
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	settle(app)
	app.Press("role:button 设置")
	settle(app)
	app.Press("role:button 隐私")
	settle(app)
	sw := app.Find("role:switch 自动上传崩溃日志").Props
	if sw.Disabled || !sw.Checked {
		t.Fatalf("automatic crash reports should be on by default: %+v", sw)
	}
	app.Press("role:switch 自动上传崩溃日志")
	settle(app)
	if app.Find("role:switch 自动上传崩溃日志").Props.Checked {
		t.Fatal("the switch did not turn off")
	}
}

func TestCrashOptOutSurvivesAccountChangeAfterSaveFailure(t *testing.T) {
	withTelemetry(t, true)
	var current *App
	telemetryOn = func(a *App) bool {
		current = a
		return true
	}
	app := start(t, newFakeBackend())
	app.Press("role:tab 我的")
	settle(app)
	openPrivacy := func() {
		app.Press("role:button 设置")
		settle(app)
		app.Press("role:button 隐私")
		settle(app)
	}
	openPrivacy()
	const toggle = "role:switch 自动上传崩溃日志"
	app.Post(func() { current.local.readErr = fs.ErrPermission })
	settle(app)
	app.Press(toggle)
	settle(app)
	if app.Find(toggle).Props.Checked || !loadLocalState(current.dir).AutoCrashReports {
		t.Fatal("expected a local opt-out with the previous setting still on disk")
	}
	switchAccount := func() {
		app.Post(func() { current.activateAccount(newFakeBackend(), false, "") })
		settle(app)
		openPrivacy()
	}
	switchAccount()
	if app.Find(toggle).Props.Checked {
		t.Fatal("switching accounts re-enabled crash uploads after a failed save")
	}
	app.Press(toggle)
	settle(app)
	switchAccount()
	if !app.Find(toggle).Props.Checked {
		t.Fatal("explicit opt-in did not persist")
	}
}

func TestDiagnosticUploadWithoutTokenOffersExport(t *testing.T) {
	token := posthogReleaseToken
	posthogReleaseToken = ""
	t.Cleanup(func() { posthogReleaseToken = token })
	app := openDiagnostics(t)
	app.Press("role:button 上传诊断日志")
	settle(app)
	if !shows(app, "text:当前开发构建未配置上报通道") || !shows(app, "role:button 导出日志") {
		t.Fatalf("texts: %q", app.Texts())
	}
}

func TestLocalFollowLogTargets(t *testing.T) {
	log := diaglog.Default()
	if err := log.Attach(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	previous := log.DebugUntil()
	t.Cleanup(func() { log.SetDebugUntil(previous) })
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, dir: t.TempDir(), toasts: newNotices(cx)}
		a.newLocalSaves(cx)
		log.SetDebugUntil(time.Time{})
		a.setLocalFollow(localFollow{Kind: followUser, ID: "543210"}, true)
		log.SetDebugUntil(time.Now().Add(time.Hour))
		a.setLocalFollow(localFollow{Kind: followUser, ID: "123456"}, true)
		a.setLocalFollow(localFollow{Kind: followProduct, ID: "654321"}, true)
		a.setLocalFollow(localFollow{Kind: followTopic, ID: "private-topic"}, true)
		return core.Group{}
	})
	data, err := log.Contents()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "local follow target: user 123456") ||
		!strings.Contains(string(data), "local follow target: product 654321") ||
		strings.Contains(string(data), "user 543210") || strings.Contains(string(data), "private-topic") {
		t.Errorf("unexpected local follow log: %s", data)
	}
	tail, err := log.DefaultLevelTail(64 << 10)
	if err != nil || strings.Contains(string(tail), "local follow target:") {
		t.Errorf("default log contains debug targets: %s, %v", tail, err)
	}
}

func TestDebugLogSwitchTurnsOnForAWindow(t *testing.T) {
	t.Cleanup(func() { diaglog.Default().SetDebugUntil(time.Time{}) })
	app := openDiagnostics(t)
	if !shows(app, "text:开启 24 小时后自动关闭") {
		t.Fatal("the switch does not say it turns itself off")
	}
	app.Press("role:switch 调试日志")
	settle(app)
	if !diaglog.Default().DebugEnabled() || !shows(app, "text:将于 24 小时后自动关闭") {
		t.Fatalf("debug level not on; texts: %q", app.Texts())
	}
	app.Press("role:switch 调试日志")
	settle(app)
	if diaglog.Default().DebugEnabled() {
		t.Fatal("debug level still on")
	}
}

func TestPerformanceLogSwitchTurnsOnForAWindow(t *testing.T) {
	t.Cleanup(func() { diaglog.SetPerf(false) })
	app := openDiagnostics(t)
	if !shows(app, "text:每 30 秒记录内存") {
		t.Fatal("the performance switch is missing")
	}
	app.Press("role:switch 性能记录")
	settle(app)
	if !diaglog.PerfEnabled() || len(app.Query("text:将于 24 小时后自动关闭")) != 1 {
		t.Fatalf("performance log not on; texts: %q", app.Texts())
	}
	app.Press("role:switch 性能记录")
	settle(app)
	if diaglog.PerfEnabled() {
		t.Fatal("performance log still on")
	}
}

func TestDebugLeft(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		left time.Duration
		want string
	}{
		{24 * time.Hour, "将于 24 小时后自动关闭"},
		{90 * time.Minute, "将于 2 小时后自动关闭"},
		{59 * time.Minute, "将于 59 分钟后自动关闭"},
		{10 * time.Second, "将于 1 分钟后自动关闭"},
	} {
		if got := debugLeft(now.Add(tc.left), now); got != tc.want {
			t.Errorf("debugLeft(%v) = %q, want %q", tc.left, got, tc.want)
		}
	}
}
