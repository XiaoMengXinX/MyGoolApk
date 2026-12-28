package diaglog

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type uploadTransport func(*http.Request) (*http.Response, error)

func (f uploadTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	return f(req)
}

func uploadResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSendPartialSuccess(t *testing.T) {
	for _, tc := range []struct {
		body     string
		rejected bool
	}{
		{"", false},
		{"OK", false},
		{"  <!doctype html><title>private</title>", true},
		{"<html>private</html>", true},
		{"\ufeff<html>private</html>", true},
		{`{"status":"Ok"}`, false},
		{`{"status":"error","message":"private"}`, true},
		{`{"partialSuccess":{"rejectedLogRecords":0,"errorMessage":"warning"}}`, false},
		{`{"partialSuccess":{"rejectedLogRecords":"0"}}`, false},
		{`{"partialSuccess":{"rejectedLogRecords":2}}`, true},
		{`{"partialSuccess":{"rejectedLogRecords":"1","errorMessage":"private"}}`, true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			client := &http.Client{Transport: uploadTransport(func(*http.Request) (*http.Response, error) {
				return uploadResponse(tc.body), nil
			})}
			sent, err := testBundle(1).Send(t.Context(), client, "https://logs.invalid", "phc_test", Resource{})
			if tc.rejected {
				if sent != 0 || err == nil || strings.Contains(err.Error(), "private") {
					t.Fatalf("sent %d, error %v", sent, err)
				}
			} else if sent != 1 || err != nil {
				t.Fatalf("sent %d, error %v", sent, err)
			}
		})
	}
}

func TestSendCanceledBeforePacking(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	bundle := Bundle{Log: bytes.Repeat([]byte("x"), UploadLimit)}
	sent, err := bundle.Send(ctx, nil, "https://logs.invalid", "phc_test", Resource{})
	if sent != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("sent %d, error %v", sent, err)
	}
}

func TestSendRetriesOnlyOutstandingRecords(t *testing.T) {
	bundle := testBundle(0)
	var log strings.Builder
	// Escaping '<' expands the JSON enough to span several requests.
	for i := range 13 {
		log.WriteString(strconv.Itoa(i) + " " + strings.Repeat("<", 64<<10) + "\n    token=private\n")
	}
	bundle.Log = []byte(log.String())
	in := &intake{t: t}
	client := &http.Client{Transport: uploadTransport(func(req *http.Request) (*http.Response, error) {
		if len(in.docs) == 1 {
			in.tooLarge = UploadLimit / 2
		}
		w := httptest.NewRecorder()
		in.ServeHTTP(w, req)
		return w.Result(), nil
	})}
	sent, err := bundle.Send(t.Context(), client, "https://logs.invalid", "phc_test", Resource{})
	if err != nil || sent != len(in.docs) || sent < 3 {
		t.Fatalf("sent %d, sizes %v, error %v", sent, in.sizes, err)
	}
	records := in.records()
	if len(records) != 2+13 {
		t.Fatalf("got %d records", len(records))
	}
	for i, rec := range records[2:] {
		body := *rec.Body.String
		if !strings.HasPrefix(body, strconv.Itoa(i)+" ") || !strings.HasSuffix(body, "\ntoken="+redacted) {
			t.Fatalf("unexpected log at position %d", i)
		}
	}
}

func TestSendStopsAfterCancellationOrRejection(t *testing.T) {
	bundle := testBundle(0)
	bundle.Log = bytes.Repeat([]byte(strings.Repeat("<", 64<<10)+"\n"), 13)
	for _, tc := range []struct {
		name      string
		cancel    bool
		wantCalls int
	}{
		{"cancel after acceptance", true, 1},
		{"partial rejection on second request", false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			client := &http.Client{Transport: uploadTransport(func(*http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					if tc.cancel {
						cancel()
					}
					return uploadResponse(""), nil
				}
				return uploadResponse(`{"partialSuccess":{"rejectedLogRecords":"1"}}`), nil
			})}
			sent, err := bundle.Send(ctx, client, "https://logs.invalid", "phc_test", Resource{})
			if calls != tc.wantCalls || sent != 1 || err == nil || errors.Is(err, context.Canceled) != tc.cancel {
				t.Fatalf("calls %d, sent %d, error %v", calls, sent, err)
			}
		})
	}
}

func BenchmarkSendShortLogs(b *testing.B) {
	line := []byte("2026-12-04 09:00:00.000 +0000 INFO  ok\n")
	bundle := Bundle{
		Created:  time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC),
		ReportID: "MGA-ABCDEF",
		Log:      bytes.Repeat(line, (4<<20)/len(line)),
	}
	client := &http.Client{Transport: uploadTransport(func(req *http.Request) (*http.Response, error) {
		_, err := io.Copy(io.Discard, req.Body)
		return uploadResponse(""), err
	})}
	b.SetBytes(int64(len(bundle.Log)))
	b.ReportAllocs()
	for b.Loop() {
		sent, err := bundle.Send(b.Context(), client, "https://logs.invalid", "phc_test", Resource{Platform: "android"})
		if err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(sent), "requests/op")
	}
}

func TestSendShrinksRejectedPayload(t *testing.T) {
	for _, tc := range []struct{ lines, calls int }{{1, 1}, {4, 2}} {
		b := testBundle(0)
		b.Log = bytes.Repeat([]byte(strings.Repeat("x", 100<<10)+"\n"), tc.lines)
		var sizes []int64
		client := &http.Client{Transport: uploadTransport(func(req *http.Request) (*http.Response, error) {
			z, err := gzip.NewReader(req.Body)
			if err != nil {
				return nil, err
			}
			defer z.Close()
			size, err := io.Copy(io.Discard, z)
			if err != nil {
				return nil, err
			}
			sizes = append(sizes, size)
			resp := uploadResponse("")
			resp.StatusCode = http.StatusRequestEntityTooLarge
			return resp, nil
		})}
		sent, err := b.Send(t.Context(), client, "https://logs.invalid", "phc_test", Resource{})
		var status *UploadError
		if sent != 0 || !errors.As(err, &status) || !status.TooLarge() || len(sizes) != tc.calls || len(sizes) == 2 && sizes[1] >= sizes[0] {
			t.Fatalf("requests %v, sent %d, err %v", sizes, sent, err)
		}
	}
}
