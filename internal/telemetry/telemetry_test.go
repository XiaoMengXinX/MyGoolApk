package telemetry

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type captured struct {
	Header http.Header
	Batch  captureBatch
}

type requestLog struct {
	mu    sync.Mutex
	items []captured
}

func (l *requestLog) add(c captured) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.items = append(l.items, c)
	return len(l.items)
}

func (l *requestLog) snapshot() []captured {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.items)
}

func readCapture(t *testing.T, r *http.Request) captured {
	t.Helper()
	var body captureBatch
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Error(err)
	}
	return captured{Header: r.Header.Clone(), Batch: body}
}

func response(status int, results map[string]map[string]string) *http.Response {
	body, _ := json.Marshal(map[string]any{"results": results})
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}
}

func accepted(c captured) *http.Response {
	results := make(map[string]map[string]string)
	for _, item := range c.Batch.Events {
		results[item.ID] = map[string]string{"result": "ok"}
	}
	return response(http.StatusOK, results)
}

func runClient(t *testing.T, dir, version string, transport roundTrip) *Client {
	t.Helper()
	client, err := open(dir, captureClient{endpoint: endpoint, http: &http.Client{Transport: transport}},
		Metadata{Version: version, Build: "112", Platform: "android", SystemVersion: "16", CPUArch: "arm64"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func savedState(t *testing.T, dir string) state {
	t.Helper()
	s, err := load(filepath.Join(dir, "telemetry", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func stop(c *Client) {
	c.Close()
	c.Wait(context.Background())
}

func assertNames(t *testing.T, c captured, names ...string) {
	t.Helper()
	var got []string
	for _, event := range c.Batch.Events {
		got = append(got, event.Name)
	}
	if !slices.Equal(got, names) {
		t.Fatalf("events = %v, want %v", got, names)
	}
}

func TestForegroundCallsDuringJournalWrite(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		c := runClient(t, dir, "1.0", func(r *http.Request) (*http.Response, error) {
			got := readCapture(t, r)
			log.add(got)
			return accepted(got), nil
		})
		synctest.Wait()
		started, resume := make(chan struct{}), make(chan struct{})
		save := c.save
		c.save = func(s state) error {
			c.save = save
			close(started)
			<-resume
			return save(s)
		}
		c.Activity(true, true)
		<-started
		if !c.mu.TryLock() {
			close(resume)
			t.Fatal("journal write holds the foreground lock")
		}
		c.mu.Unlock()
		if !c.Enabled(Experience) {
			close(resume)
			t.Fatal("experience preference changed during save")
		}
		c.Begin(Search).Finish(Success)
		c.Record(Login, Failed)
		c.Activity(true, false)
		close(resume)
		synctest.Wait()
		if len(log.snapshot()) != 0 {
			t.Fatal("sent a planned batch after going offline during save")
		}
		s := savedState(t, dir)
		if len(s.Sending.Events) != 2 || len(s.Pending) != 2 ||
			s.Pending[0].Properties.Operation != Search || s.Pending[1].Properties.Operation != Login {
			t.Fatalf("journal after concurrent operations: %+v", s)
		}
		if s.Sending.Attempt != 0 || !s.Sending.RetryAt.IsZero() {
			t.Fatal("going offline during the save consumed an attempt")
		}
		c.Activity(true, true)
		synctest.Wait()
		requests := log.snapshot()
		if len(requests) != 2 || requests[0].Header.Get("PostHog-Request-Id") != s.Sending.ID {
			t.Fatalf("requests after reconnect: %+v", requests)
		}
		assertNames(t, requests[0], firstSeen, opened)
		assertNames(t, requests[1], operation, operation)
	})
}

func TestFailedJournalWriteDefersCaptureAndPreservesOptOut(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		c := runClient(t, dir, "1.0", func(r *http.Request) (*http.Response, error) {
			got := readCapture(t, r)
			if savedState(t, dir).Sending.ID != got.Header.Get("PostHog-Request-Id") {
				t.Error("capture started before persisting its batch")
			}
			log.add(got)
			return accepted(got), nil
		})
		c.Record(Search, Success)
		synctest.Wait()
		save := c.save
		c.save = func(state) error { return io.ErrShortWrite }
		c.Activity(true, true)
		synctest.Wait()
		if len(log.snapshot()) != 0 {
			t.Fatal("sent a batch after its save failed")
		}
		if err := c.SetEnabled(Experience, false); err != io.ErrShortWrite || c.Enabled(Experience) {
			t.Fatalf("opt-out after save failure: %v", err)
		}
		synctest.Wait()
		c.journalMu.Lock()
		c.save = save
		c.journalMu.Unlock()
		time.Sleep(ioBackoff)
		synctest.Wait()
		requests := log.snapshot()
		if len(requests) != 1 || requests[0].Header.Get("PostHog-Attempt") != "1" || *savedState(t, dir).ExperienceEnabled {
			t.Fatal("journal retry did not preserve the opt-out and remaining batch")
		}
		assertNames(t, requests[0], firstSeen, opened)
	})
}

func TestOfflineRestartUpdateAndDailyActivity(t *testing.T) {
	dir, cleared := t.TempDir(), t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		send := func(r *http.Request) (*http.Response, error) {
			c := readCapture(t, r)
			log.add(c)
			return accepted(c), nil
		}
		c := runClient(t, dir, "1.0", send)
		c.Activity(true, false)
		synctest.Wait()
		stop(c)
		if len(log.snapshot()) != 0 {
			t.Fatal("sent with an offline route")
		}
		before := savedState(t, dir)
		if len(before.Pending) != 2 || !before.Seen || before.ID[14] != '4' {
			t.Fatalf("offline journal: %+v", before)
		}

		c = runClient(t, dir, "2.0", send)
		c.Activity(true, true)
		synctest.Wait()
		if len(log.snapshot()) != 1 {
			t.Fatalf("requests = %d, want 1", len(log.snapshot()))
		}
		requests := log.snapshot()
		assertNames(t, requests[0], firstSeen, opened, updated, opened)
		received := requests[0].Batch.Events
		if received[0].event != before.Pending[0] || received[0].DistinctID != before.ID ||
			received[2].Properties.PreviousVersion != "1.0" || received[2].Properties.NewVersion != "2.0" {
			t.Fatalf("identity, offline event or version transition changed: %+v", received)
		}
		if s := savedState(t, dir); len(s.Sending.Events)+len(s.Pending) != 0 {
			t.Fatal("terminal results remained in the journal")
		}
		stop(c)

		c = runClient(t, dir, "2.0", send)
		c.Activity(true, true)
		synctest.Wait()
		c.Activity(false, true)
		synctest.Wait()
		c.Activity(true, true)
		synctest.Wait()
		if len(log.snapshot()) != 1 {
			t.Fatal("same-day restart or focus change repeated activity")
		}
		midnight := reportingDay(time.Now()).AddDate(0, 0, 1)
		time.Sleep(time.Until(midnight) - time.Second)
		synctest.Wait()
		if len(log.snapshot()) != 1 {
			t.Fatal("recorded the next day before UTC+8 midnight")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if len(log.snapshot()) != 2 {
			t.Fatalf("continuous activity produced %d requests overall, want 2", len(log.snapshot()))
		}
		requests = log.snapshot()
		assertNames(t, requests[1], opened)
		c.Activity(false, true)
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if len(log.snapshot()) != 2 {
			t.Fatal("recorded activity while inactive")
		}
		c.Activity(true, true)
		synctest.Wait()
		if len(log.snapshot()) != 3 {
			t.Fatalf("return to foreground produced %d requests overall, want 3", len(log.snapshot()))
		}
		requests = log.snapshot()
		assertNames(t, requests[2], opened)
		stop(c)

		c = runClient(t, cleared, "2.0", send)
		c.Activity(true, true)
		synctest.Wait()
		requests = log.snapshot()
		if len(log.snapshot()) != 4 || requests[3].Batch.Events[0].DistinctID == before.ID {
			t.Fatal("empty app data did not produce a new installation instance")
		}
		assertNames(t, requests[3], firstSeen, opened)
	})
}

func TestRetryOnlyRequestedEventsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		send := func(r *http.Request) (*http.Response, error) {
			c := readCapture(t, r)
			switch log.add(c) {
			case 1:
				return response(http.StatusOK, map[string]map[string]string{
					c.Batch.Events[0].ID: {"result": "warning"},
					c.Batch.Events[1].ID: {"result": "retry"},
				}), nil
			case 2:
				resp := response(http.StatusTooManyRequests, nil)
				resp.Header.Set("Retry-After", "240")
				return resp, nil
			default:
				return accepted(c), nil
			}
		}
		c := runClient(t, dir, "1.0", send)
		c.Activity(true, true)
		synctest.Wait()
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(log.snapshot()) != 2 {
			t.Fatalf("requests = %d, want 2", len(log.snapshot()))
		}
		stop(c)

		c = runClient(t, dir, "1.0", send)
		c.Activity(true, true)
		time.Sleep(time.Until(savedState(t, dir).Sending.RetryAt) - time.Second)
		synctest.Wait()
		if len(log.snapshot()) != 2 {
			t.Fatal("retried before Retry-After elapsed")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if len(log.snapshot()) != 3 {
			t.Fatalf("requests = %d, want 3", len(log.snapshot()))
		}
		requests := log.snapshot()
		for i, retry := range requests[1:] {
			assertNames(t, retry, opened)
			if retry.Batch.Events[0] != requests[0].Batch.Events[1] ||
				retry.Batch.Created != requests[0].Batch.Created ||
				retry.Header.Get("PostHog-Request-Id") != requests[0].Header.Get("PostHog-Request-Id") ||
				retry.Header.Get("PostHog-Request-Timestamp") == requests[i].Header.Get("PostHog-Request-Timestamp") {
				t.Fatalf("retry did not preserve event and request identity: %+v", retry)
			}
		}
		if requests[2].Header.Get("PostHog-Attempt") != "3" {
			t.Fatal("attempt number was reset on restart")
		}
		body, err := json.Marshal(requests[2].Batch.Events[0])
		if err != nil {
			t.Fatal(err)
		}
		var fields struct {
			Properties map[string]any
			Options    map[string]bool
		}
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(fields.Properties, map[string]any{
			"app_version": "1.0", "app_build": "112", "platform": "android",
			"os_version": "16", "cpu_arch": "arm64", "$geoip_disable": true,
		}) || !maps.Equal(fields.Options, map[string]bool{"process_person_profile": false, "disable_skew_correction": true}) {
			t.Fatalf("wire field allowlist: %s", body)
		}
	})
}

func TestOptOutCancelsAndClearsWithoutResettingIdentity(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		var canceled atomic.Bool
		send := func(r *http.Request) (*http.Response, error) {
			c := readCapture(t, r)
			if log.add(c) == 1 {
				<-r.Context().Done()
				canceled.Store(true)
				return nil, r.Context().Err()
			}
			return accepted(c), nil
		}
		c := runClient(t, dir, "1.0", send)
		if !c.Enabled(Installation) {
			t.Fatal("first launch should default to enabled")
		}
		c.Activity(true, true)
		synctest.Wait()
		if len(log.snapshot()) != 1 {
			t.Fatalf("requests = %d, want 1", len(log.snapshot()))
		}
		requests := log.snapshot()
		id := requests[0].Batch.Events[0].DistinctID
		if err := c.SetEnabled(Installation, false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		s := savedState(t, dir)
		if !canceled.Load() || !s.Disabled || len(s.Pending)+len(s.Sending.Events) != 0 || s.ID != id {
			t.Fatalf("disabled journal: %+v, request canceled = %t", s, canceled.Load())
		}
		stop(c)

		c = runClient(t, dir, "1.0", send)
		c.Activity(true, true)
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if len(log.snapshot()) != 1 || c.Enabled(Installation) {
			t.Fatal("disabled client sent events after restart")
		}
		if err := c.SetEnabled(Installation, true); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		requests = log.snapshot()
		if len(log.snapshot()) != 2 || requests[1].Batch.Events[0].DistinctID != id {
			t.Fatal("enabling did not resume with the original UUID")
		}
		assertNames(t, requests[1], opened)
	})
}

func TestProductionGate(t *testing.T) {
	for _, tc := range []struct {
		name, token, id, platform string
		development, enabled      bool
	}{
		{"Android release", "phc_example", "com.lemonfish.mycoolapkgo", "android", false, true},
		{"iOS release", "phc_example", "com.lemonfish.mycoolapkgo", "ios", false, true},
		{"macOS release", "phc_example", "com.lemonfish.mycoolapkgo", "macos", false, true},
		{"Windows release", "phc_example", "com.lemonfish.mycoolapkgo", "windows", false, true},
		{"unconfigured nsgo build", "", "com.lemonfish.mycoolapkgo", "android", false, false},
		{"development id", "phc_example", "com.lemonfish.mycoolapkgo.nsgo", "android", false, false},
		{"development runtime", "phc_example", "com.lemonfish.mycoolapkgo", "macos", true, false},
		{"personal key", "phx_example", "com.lemonfish.mycoolapkgo", "ios", false, false},
		{"unsupported platform", "phc_example", "com.lemonfish.mycoolapkgo", "linux", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Production(tc.token, tc.id, tc.platform, tc.development); got != tc.enabled {
				t.Fatalf("Production = %t, want %t", got, tc.enabled)
			}
		})
	}
}

func TestOfflineQueueKeepsFirstObservation(t *testing.T) {
	var s state
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for i := 0; i < maxQueued+10; i++ {
		s.observe(now.AddDate(0, 0, i), Metadata{Version: "1.0"})
	}
	if len(s.Pending) != maxQueued || s.Pending[0].Name != firstSeen ||
		s.Pending[0].Timestamp != stamp(now) ||
		s.Pending[maxQueued-1].Timestamp != stamp(now.AddDate(0, 0, maxQueued+9)) {
		t.Fatal("queue did not retain the first observation and most recent activity")
	}
}

func TestExperienceOptOutKeepsInstallationEvents(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		send := func(r *http.Request) (*http.Response, error) {
			got := readCapture(t, r)
			if log.add(got) == 1 {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			return accepted(got), nil
		}
		c := runClient(t, dir, "1.0", send)
		c.Activity(true, false)
		synctest.Wait()
		finished := c.Begin(HomeInitialLoad)
		inProgress := c.Begin(Search)
		time.Sleep(125 * time.Millisecond)
		finished.Finish(Success)
		finished.Finish(Failed)
		c.Activity(true, true)
		synctest.Wait()
		requests := log.snapshot()
		if len(requests) != 1 {
			t.Fatalf("requests = %d, want 1", len(requests))
		}
		assertNames(t, requests[0], firstSeen, opened, operation)
		p := requests[0].Batch.Events[2].Properties
		if p.Operation != HomeInitialLoad || p.Result != Success || p.DurationMS == nil || *p.DurationMS != 125 {
			t.Fatalf("unexpected operation properties: %+v", p)
		}

		if err := c.SetEnabled(Experience, false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if !c.Enabled(Installation) || c.Enabled(Experience) {
			t.Fatal("experience opt-out changed the installation preference")
		}
		stored := savedState(t, dir)
		if len(stored.Sending.Events) != 2 || len(stored.Pending) != 0 {
			t.Fatalf("mixed batch after opt-out: %+v", stored)
		}
		if err := c.SetEnabled(Experience, true); err != nil {
			t.Fatal(err)
		}
		inProgress.Finish(Success)
		time.Sleep(time.Minute)
		synctest.Wait()
		requests = log.snapshot()
		if len(requests) != 2 {
			t.Fatalf("requests = %d, want 2", len(requests))
		}
		assertNames(t, requests[1], firstSeen, opened)
		if requests[1].Header.Get("PostHog-Request-Id") != requests[0].Header.Get("PostHog-Request-Id") {
			t.Fatal("retained events lost their request identity")
		}
	})
}

func TestInstallationOptOutKeepsExperienceEvents(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		c := runClient(t, dir, "1.0", func(r *http.Request) (*http.Response, error) {
			got := readCapture(t, r)
			log.add(got)
			return accepted(got), nil
		})
		c.Activity(true, false)
		synctest.Wait()
		if err := c.SetEnabled(Installation, false); err != nil {
			t.Fatal(err)
		}
		c.Record(UpdateCheck, Available)
		c.Activity(true, true)
		synctest.Wait()
		requests := log.snapshot()
		if len(requests) != 1 {
			t.Fatalf("requests = %d, want 1", len(requests))
		}
		assertNames(t, requests[0], operation)
		if c.Enabled(Installation) || !c.Enabled(Experience) {
			t.Fatal("installation opt-out changed the experience preference")
		}
	})
}

func TestLegacyOptOutAppliesToBothCategories(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		c := runClient(t, dir, "1.0", func(r *http.Request) (*http.Response, error) {
			t.Error("disabled client sent telemetry")
			return response(400, nil), nil
		})
		stop(c)
		if err := c.save(state{ID: uuid(time.Time{}), Disabled: true}); err != nil {
			t.Fatal(err)
		}
		c = runClient(t, dir, "1.0", func(r *http.Request) (*http.Response, error) {
			t.Error("disabled client sent telemetry")
			return response(400, nil), nil
		})
		c.Activity(true, true)
		if c.Enabled(Installation) || c.Enabled(Experience) || c.Begin(Search) != nil {
			t.Fatal("legacy opt-out did not disable both categories")
		}
	})
}

func TestMasterOptOutCancelsAllTelemetryAndPreservesPreferences(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		requestCanceled := false
		send := func(r *http.Request) (*http.Response, error) {
			got := readCapture(t, r)
			if log.add(got) == 1 {
				<-r.Context().Done()
				requestCanceled = true
				return nil, r.Context().Err()
			}
			return accepted(got), nil
		}
		c := runClient(t, dir, "1.0", send)
		if !c.Enabled(All) || !c.Enabled(Installation) || !c.Enabled(Experience) {
			t.Fatal("statistics should be on by default")
		}
		c.Activity(true, false)
		synctest.Wait()
		attempt := c.Begin(Search)
		c.Record(Login, Success)
		c.Activity(true, true)
		synctest.Wait()
		requests := log.snapshot()
		if len(requests) != 1 {
			t.Fatalf("send attempts = %d, want 1", len(requests))
		}
		assertNames(t, requests[0], firstSeen, opened, operation)
		c.Record(Search, Failed)
		if err := c.SetEnabled(All, false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if !requestCanceled {
			t.Fatal("turning off telemetry did not cancel the in-flight request")
		}
		stored := savedState(t, dir)
		if len(stored.Pending) != 0 || len(stored.Sending.Events) != 0 || c.Begin(Login) != nil {
			t.Fatal("turning off telemetry did not clear both categories")
		}
		if err := c.SetEnabled(Installation, false); err != nil {
			t.Fatal(err)
		}
		stop(c)
		c = runClient(t, dir, "1.0", send)
		c.Activity(true, true)
		c.Record(Login, Success)
		synctest.Wait()
		if c.Enabled(All) || c.Enabled(Installation) || c.Enabled(Experience) || len(log.snapshot()) != 1 {
			t.Fatal("master opt-out did not survive restart")
		}
		if err := c.SetEnabled(All, true); err != nil {
			t.Fatal(err)
		}
		if !c.Enabled(All) || c.Enabled(Installation) || !c.Enabled(Experience) {
			t.Fatal("re-enabling telemetry did not restore the category preferences")
		}
		attempt.Finish(Success)
		c.Record(Login, Success)
		synctest.Wait()
		requests = log.snapshot()
		if len(requests) != 2 || savedState(t, dir).ID != stored.ID {
			t.Fatal("re-enabling telemetry did not resume with the same instance")
		}
		assertNames(t, requests[1], operation)
	})
}

func TestOptOutDuringJournalWrite(t *testing.T) {
	dir := t.TempDir()

	var requests requestLog
	c := runClient(t, dir, "1.0", func(r *http.Request) (*http.Response, error) {
		got := readCapture(t, r)
		requests.add(got)
		return accepted(got), nil
	})
	c.journalMu.Lock()
	started, resume := make(chan struct{}), make(chan struct{})
	save := c.save
	c.save = func(s state) error {
		c.save = save
		close(started)
		<-resume
		return save(s)
	}
	c.journalMu.Unlock()
	c.Activity(true, true)
	<-started
	done := make(chan error, 1)
	go func() { done <- c.SetEnabled(All, false) }()
	for deadline := time.Now().Add(3 * time.Second); c.Enabled(All) && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if c.Enabled(All) || c.Begin(Search) != nil {
		t.Error("opt-out waited for a blocked write")
	}
	close(resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	stop(c)
	s := savedState(t, dir)
	if len(requests.snapshot()) != 0 || !s.MasterDisabled || len(s.Sending.Events)+len(s.Pending) != 0 {
		t.Fatal("disabled events were sent or kept")
	}
}

func TestRestartDuringCaptureKeepsAttempt(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var log requestLog
		send := func(r *http.Request) (*http.Response, error) {
			got := readCapture(t, r)
			if log.add(got) == 1 {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			return accepted(got), nil
		}
		c := runClient(t, dir, "1.0", send)
		c.Activity(true, true)
		synctest.Wait()
		stop(c)
		s := savedState(t, dir)
		if s.Sending.Attempt != 1 || !s.Sending.RetryAt.After(time.Now()) {
			t.Fatal("in-flight attempt and backoff were lost")
		}
		c = runClient(t, dir, "1.0", send)
		c.Activity(true, true)
		synctest.Wait()
		if len(log.snapshot()) != 1 {
			t.Fatal("restart skipped the backoff")
		}
		time.Sleep(time.Until(s.Sending.RetryAt))
		synctest.Wait()
		requests := log.snapshot()
		if len(requests) != 2 || requests[1].Header.Get("PostHog-Attempt") != "2" || requests[1].Header.Get("PostHog-Request-Id") != s.Sending.ID {
			t.Fatal("retry did not resume the interrupted batch")
		}
	})
}

func TestCloseDuringJournalWriteDoesNotChargeAttempt(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		c := runClient(t, dir, "1.0", func(*http.Request) (*http.Response, error) {
			t.Error("dispatched a request after close")
			return nil, context.Canceled
		})
		synctest.Wait()
		save := c.save
		c.save = func(s state) error {
			c.save = save
			c.Close()
			return save(s)
		}
		c.Activity(true, true)
		c.Wait(t.Context())
		s := savedState(t, dir)
		if len(s.Sending.Events) != 2 || s.Sending.Attempt != 0 || !s.Sending.RetryAt.IsZero() {
			t.Fatal("close before dispatch consumed an attempt or lost queued events")
		}
	})
}
