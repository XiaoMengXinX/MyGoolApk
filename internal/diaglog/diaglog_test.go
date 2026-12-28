package diaglog

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testLogger(t *testing.T, now *time.Time) *Logger {
	t.Helper()
	l := New(nil)
	l.now = func() time.Time { return *now }
	return l
}

func TestRotationKeepsTwoFiles(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	l := testLogger(t, &now)
	dir := t.TempDir()
	if err := l.Attach(dir); err != nil {
		t.Fatal(err)
	}
	msg := strings.Repeat("x", 1000)
	for i := range 5000 {
		l.Logf(LevelInfo, "%d %s", i, msg)
	}
	current, err := os.Stat(filepath.Join(dir, currentName))
	if err != nil {
		t.Fatal(err)
	}
	previous, err := os.Stat(filepath.Join(dir, previousName))
	if err != nil {
		t.Fatal(err)
	}
	if current.Size() > FileLimit || previous.Size() > FileLimit {
		t.Fatalf("files exceed the limit: %d, %d", current.Size(), previous.Size())
	}
	if got := l.Size(); got != current.Size()+previous.Size() || got > 2*FileLimit {
		t.Fatalf("Size = %d", got)
	}
	contents, err := l.Contents()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(contents, []byte(" 4999 ")) || bytes.Contains(contents, []byte(" 0 x")) {
		t.Fatal("contents do not hold the newest lines only")
	}
	if err := l.Clear(); err != nil {
		t.Fatal(err)
	}
	if l.Size() != 0 {
		t.Fatalf("Size after Clear = %d", l.Size())
	}
	l.Logf(LevelInfo, "after clear")
	contents, _ = l.Contents()
	if !bytes.HasSuffix(contents, []byte("INFO  after clear\n")) || bytes.Count(contents, []byte("\n")) != 1 {
		t.Fatalf("contents after Clear = %q", contents)
	}
}

func TestAttachAppendsEarlyLines(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	l := testLogger(t, &now)
	var stderr bytes.Buffer
	l.stderr = &stderr
	l.Write([]byte("core: first frame\n"))
	l.Logf(LevelWarn, "early warning")
	for range earlyLimit / 32 {
		l.Logf(LevelInfo, "filler")
	}
	l.Logf(LevelInfo, "last early")
	if len(l.early) > earlyLimit {
		t.Fatalf("early buffer holds %d bytes", len(l.early))
	}
	dir := t.TempDir()
	if err := l.Attach(dir); err != nil {
		t.Fatal(err)
	}
	l.Logf(LevelInfo, "attached")
	b, err := os.ReadFile(filepath.Join(dir, currentName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("INFO  last early\n")) || !bytes.HasSuffix(b, []byte("INFO  attached\n")) {
		t.Fatalf("file does not hold the early lines then the new one")
	}
	if !bytes.HasPrefix(b, []byte("2026-12-04 10:00:00.000 +0000 INFO  filler\n")) {
		t.Fatalf("file starts mid-line: %q", b[:60])
	}
	if !strings.Contains(stderr.String(), "INFO  core: first frame\n") {
		t.Fatal("stderr did not get the standard log line")
	}
}

func TestDebugWindowCloses(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	l := testLogger(t, &now)
	if err := l.Attach(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	l.Logf(LevelDebug, "hidden before")
	l.SetDebugUntil(now.Add(DebugWindow))
	if !l.DebugEnabled() {
		t.Fatal("debug is off after turning it on")
	}
	l.Logf(LevelDebug, "shown")
	now = now.Add(DebugWindow - time.Second)
	l.Logf(LevelDebug, "shown at the end")
	now = now.Add(time.Second)
	if l.DebugEnabled() || !l.DebugUntil().IsZero() {
		t.Fatal("debug is still on after its window")
	}
	l.Logf(LevelDebug, "hidden after")
	b, _ := l.Contents()
	s := string(b)
	if strings.Contains(s, "hidden") || !strings.Contains(s, "DEBUG shown\n") || !strings.Contains(s, "DEBUG shown at the end\n") {
		t.Fatalf("contents = %q", s)
	}
}

func TestRedact(t *testing.T) {
	for _, tc := range []struct{ in, leak string }{
		{`{"password":"p\"private"}`, "private"},
		{"http: TLS handshake error from 192.168.1.4:54321: EOF", "192.168."},
		{"local follows: topic private topic (follow=true), 2 in all", "private topic"},
		{"api: GET /page/dataList {url=#/topic/tagList?keywords=private title=private page=2} HTTP 200", "private"},
		{"notice: 导入失败：read tcp 192.168.1.4:1234->192.168.1.2:4567: timeout", "192.168."},
		{"draft transfer: receiving from 192.168.1.4:35812", "192.168."},
		{"draft transfer: sent a draft with 1 attachments to [fd12::2]:12345 in 10ms", "fd12"},
		{"Cookie: uid=123; username=abc; token=secret-token", "secret-token"},
		{"set-cookie=SESSID=abcdef", "abcdef"},
		{"Authorization: Bearer phc_projecttoken", "projecttoken"},
		{"X-App-Token: v2abcdef0123", "v2abcdef0123"},
		{`{"token":"tk-123","refreshToken":"rt-456"}`, "tk-123"},
		{`{"refreshToken":"rt-456"}`, "rt-456"},
		{"refresh with token=abc123&uid=42 failed", "abc123"},
		{"refresh with token=abc123&uid=42 failed", "uid=42"},
		{"custom summary key sk-abcdefghijklmnop rejected", "abcdefghijklmnop"},
		{"proxy socks5://alice:hunter2@10.0.0.1:1080 failed", "hunter2"},
		{"proxy http://alice@10.0.0.1:8080", "alice"},
		{"GET https://api.coolapk.com/v6/feed/detail?id=1&token=abc failed", "id=1"},
		{"image https://image.coolapk.com/feed/a.jpg?auth_key=xyz", "xyz"},
		{"api key: phc_AbC123_x", "AbC123"},
	} {
		if got := Redact(tc.in); strings.Contains(got, tc.leak) {
			t.Errorf("Redact(%q) = %q, still has %q", tc.in, got, tc.leak)
		}
	}
	if got := Redact("GET https://api.coolapk.com/v6/feed/detail?id=1"); got != "GET https://api.coolapk.com/v6/feed/detail" {
		t.Errorf("URL kept as %q", got)
	}
	if got := URL("https://user:pw@api.coolapk.com/v6/main/init?token=1#x"); got != "https://api.coolapk.com/v6/main/init" {
		t.Errorf("URL = %q", got)
	}
	if got := Redact("image decode failed: unexpected EOF"); got != "image decode failed: unexpected EOF" {
		t.Errorf("plain text changed to %q", got)
	}
}

func TestRedactKeepsListDiagnostics(t *testing.T) {
	const lines = "pager user list / 动态: load page 1\nlocal follows: user (follow=true), 1 in all\napi: GET /page/dataList {route=/topic/tagList page=2} HTTP 200"
	if got := Redact(lines); got != lines {
		t.Errorf("list diagnostics changed: %s", got)
	}
}

func TestLinesAreRedactedAtTheSource(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	l := testLogger(t, &now)
	l.Write([]byte("http: GET https://api.coolapk.com/v6/user/space?uid=1&token=abc\n"))
	if b, _ := l.Contents(); bytes.Contains(b, []byte("token")) || bytes.Contains(b, []byte("uid=1")) {
		t.Fatalf("line kept %q", b)
	}
}

func testBundle(lines int) Bundle {
	var log bytes.Buffer
	start := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	for i := range lines {
		log.WriteString(start.Add(time.Duration(i) * time.Second).Format(timeLayout))
		log.WriteString(" WARN  line ")
		log.WriteString(strings.Repeat("y", 100))
		log.WriteString(" #")
		log.WriteString(string(rune('a' + i%26)))
		log.WriteString("\n    continued\n")
	}
	return Bundle{
		ReportID: "MGA-ABCDEF", Created: start.Add(time.Hour),
		Environment: []Field{{"version", "0.1.11"}, {"proxy", "true"}},
		Note:        "列表加载失败 token=leak",
		Crashes:     []Crash{{Time: start, Kind: "go", Version: "0.1.11", Build: "113", Platform: "android", Text: "panic: boom\nCookie: uid=1"}},
		Log:         log.Bytes(),
	}
}

func TestBundleText(t *testing.T) {
	b := testBundle(50)
	text := b.Text()
	for _, want := range []string{"report_id: MGA-ABCDEF", "version: 0.1.11", "panic: boom", "== log ==",
		"2026-12-04 09:00:00.000 +0000 WARN", "2026-12-04 09:00:49.000 +0000 WARN"} {
		if !bytes.Contains(text, []byte(want)) {
			t.Errorf("text lacks %q", want)
		}
	}
	if bytes.Contains(text, []byte("leak")) || bytes.Contains(text, []byte("uid=1")) {
		t.Error("text is not redacted")
	}
}

func TestBundleZip(t *testing.T) {
	b := testBundle(2000)
	var out bytes.Buffer
	if err := b.WriteZip(&out, "diagnostic.log"); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "diagnostic.log" {
		t.Fatalf("archive holds %v", zr.File)
	}
	f, _ := zr.File[0].Open()
	text, _ := io.ReadAll(f)
	if !bytes.Equal(text, b.Text()) {
		t.Fatal("archived text differs")
	}
	if out.Len()*5 > len(text) {
		t.Fatalf("archive is %d bytes for %d of text", out.Len(), len(text))
	}
}

// intake is a test OTLP endpoint that keeps the records of each request it
// accepts and refuses those over tooLarge bytes with HTTP 413.
type intake struct {
	t        *testing.T
	tooLarge int
	sizes    []int
	docs     []otlpLogs
}

func (in *intake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	zr, err := gzip.NewReader(r.Body)
	if err != nil {
		in.t.Error(err)
		return
	}
	body, _ := io.ReadAll(zr)
	if in.tooLarge > 0 && len(body) > in.tooLarge {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	var doc otlpLogs
	if err := json.Unmarshal(body, &doc); err != nil {
		in.t.Error(err)
	}
	in.sizes = append(in.sizes, len(body))
	in.docs = append(in.docs, doc)
}

func (in *intake) records() []logRecord {
	var all []logRecord
	for _, d := range in.docs {
		all = append(all, d.ResourceLogs[0].ScopeLogs[0].LogRecords...)
	}
	return all
}

func TestSendUploadsTheWholeBundle(t *testing.T) {
	for _, tc := range []struct {
		name     string
		tooLarge int
	}{{"in parts", 0}, {"halving what is too large", MinUploadLimit}} {
		t.Run(tc.name, func(t *testing.T) {
			b := testBundle(30000)
			b.Crashes[0].Text += strings.Repeat("goroutine 1 [running]:\n", 4000)
			in := &intake{t: t, tooLarge: tc.tooLarge}
			server := httptest.NewServer(in)
			defer server.Close()
			sent, err := b.Send(context.Background(), server.Client(), server.URL, "phc_test",
				Resource{Version: "0.1.11", Build: "113", Platform: "android", OSVersion: "17", DebugEnabled: true})
			if err != nil {
				t.Fatal(err)
			}
			if sent != len(in.docs) || sent < 2 {
				t.Fatalf("%d requests sent, %d received", sent, len(in.docs))
			}
			limit := UploadLimit
			if tc.tooLarge > 0 {
				limit = tc.tooLarge
			}
			for _, size := range in.sizes {
				if size > limit {
					t.Fatalf("request sizes %v over %d", in.sizes, limit)
				}
			}
			records := in.records()
			if records[0].SeverityText != "INFO" || records[1].SeverityText != "FATAL" || len(records) != 2+30000 {
				t.Fatalf("%d records starting with %s %s", len(records), records[0].SeverityText, records[1].SeverityText)
			}
			if crash := *records[1].Body.String; len(crash) > CrashUploadLimit+200 || strings.Contains(crash, "uid=1") {
				t.Fatalf("crash record of %d bytes, redacted: %t", len(crash), !strings.Contains(crash, "uid=1"))
			}
			first, last := records[2], records[len(records)-1]
			if *first.Body.String != "line "+strings.Repeat("y", 100)+" #a\ncontinued" || first.SeverityNumber != 13 {
				t.Fatalf("first log record = %q", *first.Body.String)
			}
			if want := nanos(time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC).Add(29999 * time.Second)); last.Time != want {
				t.Fatalf("last record time = %s, want %s", last.Time, want)
			}
			for _, rec := range records {
				if rec.Attributes[0].Key != "report_id" || *rec.Attributes[0].Value.String != "MGA-ABCDEF" {
					t.Fatalf("record without report_id: %+v", rec)
				}
			}
			summary := map[string]anyValue{}
			for _, kv := range records[0].Attributes {
				summary[kv.Key] = kv.Value
			}
			if *summary["app.platform"].String != "android" || !*summary["has_crash_report"].Bool || *summary["auto_report"].Bool ||
				strings.Contains(*summary["user_note"].String, "leak") {
				t.Fatalf("summary attributes = %+v", records[0].Attributes)
			}
		})
	}
}

func TestAutomaticTail(t *testing.T) {
	var log strings.Builder
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC).Format(timeLayout)
	for i := range 100 {
		fmt.Fprintf(&log, "%s INFO  kept %d\n    detail %d\n%s DEBUG dropped %d\n    dropped detail\n", at, i, i, at, i)
	}
	tail := string(DefaultLevelTail([]byte(log.String()), 600))
	if strings.Contains(tail, "DEBUG") || strings.Contains(tail, "dropped") || len(tail) > 600 {
		t.Fatalf("tail = %q", tail)
	}
	if !strings.HasSuffix(tail, "kept 99\n    detail 99\n") || !strings.HasPrefix(tail, at) {
		t.Fatalf("tail = %q", tail)
	}
}

func TestReportID(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		id := NewReportID()
		if len(id) != 10 || !strings.HasPrefix(id, "MGA-") || strings.ContainsAny(id[4:], "0O1I") {
			t.Fatalf("report ID %q", id)
		}
		seen[id] = true
	}
	if len(seen) < 190 {
		t.Fatalf("only %d distinct IDs", len(seen))
	}
}

func TestUpload(t *testing.T) {
	var got struct {
		auth, contentType string
		body              []byte
	}
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.auth, got.contentType = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		if r.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("Content-Encoding = %q", r.Header.Get("Content-Encoding"))
		}
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		got.body, _ = io.ReadAll(zr)
		w.WriteHeader(status)
	}))
	defer server.Close()
	ctx := context.Background()

	if err := upload(ctx, server.Client(), server.URL, "phc_test", []byte(`{"resourceLogs":[]}`)); err != nil {
		t.Fatal(err)
	}
	if got.auth != "Bearer phc_test" || got.contentType != "application/json" || string(got.body) != `{"resourceLogs":[]}` {
		t.Fatalf("request = %+v", got)
	}

	status = http.StatusUnauthorized
	var uploadErr *UploadError
	if err := upload(ctx, server.Client(), server.URL, "phc_test", nil); !errors.As(err, &uploadErr) || uploadErr.StatusCode != 401 {
		t.Fatalf("error = %v", err)
	}

	got.body = nil
	for _, token := range []string{"", "phc_", "phx_personal"} {
		if err := upload(ctx, server.Client(), server.URL, token, nil); !errors.Is(err, ErrNoToken) {
			t.Fatalf("token %q: error = %v", token, err)
		}
	}
	if got.body != nil {
		t.Fatal("a request went out without a token")
	}

	server.Close()
	if err := upload(ctx, server.Client(), server.URL, "phc_test", nil); err == nil {
		t.Fatal("an unreachable intake reported success")
	}
}

func TestTimings(t *testing.T) {
	SetPerf(false)
	Observe("api", time.Second, true)
	if got := TakeTimings(); got != "" {
		t.Fatalf("timings kept while off: %q", got)
	}
	SetPerf(true)
	t.Cleanup(func() { SetPerf(false) })
	for i := 1; i <= 100; i++ {
		Observe("api", time.Duration(i)*time.Millisecond, i%10 != 0)
	}
	Observe("image", 7*time.Millisecond, true)
	ObserveNamed("page", "feed", 30*time.Millisecond, true)
	ObserveNamed("page", "user", 50*time.Millisecond, true)
	ObserveNamed("page", "topic", 10*time.Millisecond, true)
	ObserveNamed("page", "search", 40*time.Millisecond, true)
	Count("image_bytes", 3<<19)
	if got, want := TakeTimings(), "api[n=100 fail=10 p50=51ms p95=95ms max=100ms] image[n=1 fail=0 p50=7ms p95=7ms max=7ms] "+
		"page[n=4 fail=0 p50=40ms p95=50ms max=50ms slowest=user:50ms,search:40ms,feed:30ms] image_bytes=1.5MB"; got != want {
		t.Fatalf("TakeTimings = %q, want %q", got, want)
	}
	if got := TakeTimings(); got != "" {
		t.Fatalf("timings not reset: %q", got)
	}
	for range 2 * timingCap {
		Observe("list", time.Millisecond, true)
	}
	if got := TakeTimings(); !strings.HasPrefix(got, "list[n=1024 ") {
		t.Fatalf("timings beyond the cap: %q", got)
	}
	if stats := RuntimeStats(); !strings.Contains(stats, "heap=") || !strings.Contains(stats, "goroutines=") {
		t.Fatalf("RuntimeStats = %q", stats)
	}
}

func TestFrameStagesAcrossPages(t *testing.T) {
	SetPerf(true)
	t.Cleanup(func() { SetPerf(false) })
	ObserveFrameBatch(FrameBatch{Page: "comments", Count: 3, Stages: map[string]FrameStage{
		"gpu": {Count: 3, Total: 6 * time.Millisecond, Max: 4 * time.Millisecond},
	}})
	ObserveFrameBatch(FrameBatch{Page: "feed", Count: 2, Stages: map[string]FrameStage{
		"draw": {Count: 2, Total: 2 * time.Millisecond, Max: time.Millisecond},
	}})
	ObserveFrameBatch(FrameBatch{Page: "comments", Count: 1, Jank: 1, Stages: map[string]FrameStage{
		"gpu": {Count: 1, Total: 10 * time.Millisecond, Max: 10 * time.Millisecond},
	}})
	got := TakeTimings()
	for _, want := range []string{
		"frames[n=6 jank=1(16.7%)",
		"gpu_avg=4.0ms gpu_max=10.0ms gpu_n=4]",
		"page_comments[n=4 jank=1(25.0%) max=0.0ms gpu_avg=4.0ms gpu_max=10.0ms]",
		"page_feed[n=2 jank=0(0.0%) max=0.0ms draw_avg=1.0ms draw_max=1.0ms]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if next := TakeTimings(); next != "" {
		t.Fatalf("page data carried into the next window: %s", next)
	}
}

func TestFrameStats(t *testing.T) {
	SetPerf(false)
	ObserveFrame(FrameSample{Duration: 10 * time.Millisecond, Jank: true, Hitch: 2 * time.Millisecond})
	ObserveMainLoop(20*time.Millisecond, 8*time.Millisecond)
	ObserveDWM(DWMDelta{RefreshHz: 60, Displayed: 60, Dropped: 1})
	if got := TakeTimings(); got != "" {
		t.Fatalf("frame stats kept while off: %q", got)
	}

	SetPerf(true)
	t.Cleanup(func() { SetPerf(false) })
	ObserveFrameBatch(FrameBatch{
		Count:           10,
		Jank:            2,
		Lost:            1,
		Hitch:           15 * time.Millisecond,
		ActiveSpan:      100 * time.Millisecond,
		ActiveIntervals: 10,
		MaxDuration:     24 * time.Millisecond,
		MaxUI:           9 * time.Millisecond,
		Stages: map[string]FrameStage{
			"sync": {Count: 10, Total: 20 * time.Millisecond, Max: 12 * time.Millisecond},
		},
		Durations: []time.Duration{
			4 * time.Millisecond, 5 * time.Millisecond, 6 * time.Millisecond,
			7 * time.Millisecond, 8 * time.Millisecond, 24 * time.Millisecond,
		},
		UIs: []time.Duration{
			2 * time.Millisecond, 3 * time.Millisecond, 9 * time.Millisecond,
		},
	})
	ObserveMainLoop(2*time.Millisecond, 8333*time.Microsecond)
	ObserveMainLoop(15*time.Millisecond, 8333*time.Microsecond)
	ObserveDWM(DWMDelta{RefreshHz: 120, Displayed: 300, Dropped: 2, Missed: 1, Late: 0})

	got := TakeTimings()
	for _, want := range []string{
		"frames[n=10 fps=100 jank=2(20.0%) unreported=1 hitch=15.0ms",
		"max=24.0ms",
		"ui_p95=9.0ms ui_max=9.0ms sync_avg=2.0ms sync_max=12.0ms]",
		"main_loop[n=2 jank=1(50.0%) hitch=6.7ms",
		"max=15.0ms]",
		"dwm_desktop[hz=120 displayed=300 dropped=2 missed=1 late=0]",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("TakeTimings = %q, missing %q", got, want)
		}
	}
	if after := TakeTimings(); after != "" {
		t.Fatalf("frame stats not reset: %q", after)
	}

	for i := range frameSampleCap + 200 {
		ObserveFrame(FrameSample{
			Duration: time.Duration(4+(i%5)) * time.Millisecond,
			Interval: 8333 * time.Microsecond,
		})
	}
	ObserveFrame(FrameSample{Duration: 150 * time.Millisecond, Jank: true, Hitch: 141 * time.Millisecond})
	got = TakeTimings()
	if !strings.Contains(got, fmt.Sprintf("frames[n=%d ", frameSampleCap+201)) || !strings.Contains(got, "max=150ms") {
		t.Fatalf("bounded frame stats lost count or max: %q", got)
	}
}

func TestRedactKeepsNextEntry(t *testing.T) {
	const next = "\n" + tailStamp + "INFO  next entry"
	for _, input := range []string{
		`{"password":"private\`, `{"accessToken":"private`,
		"api: GET /page/dataList {title=oops} HTTP 200 private\n    private} HTTP 500",
		"list private #/topic/tagList?keywords=private: page 1 failed",
		tailStamp + "INFO  list private\n    /page/dataList?title=private: retrying as the app is back online",
		"perf: sample=manual list[n=1 fail=0 p50=10ms slowest=private /feed/ershouList?cityId=private:10ms]",
		"http: panic serving 192.168.1.4:54321: private",
		"notice: 导入失败：open /Users/private/file",
	} {
		got := Redact(input + next)
		if strings.Contains(got, "private") || !strings.HasSuffix(got, next) {
			t.Errorf("redacted = %q", got)
		}
	}
}
