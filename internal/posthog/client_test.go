package posthog

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestIntakeProxy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		sent   bool
		retry  bool
	}{
		{name: "direct success", status: 200},
		{name: "block page", status: 403, retry: true},
		{name: "connection failure", retry: true},
		{name: "connection failed after sending", sent: true},
		{name: "unauthorized", status: 401},
		{name: "rate limited", status: 429},
		{name: "oversize", status: 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, "https://"+Host+"/i/v1/logs", strings.NewReader("payload"))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer phc_test")
			req.Header.Set("Content-Encoding", "gzip")
			attempts := 0
			tr := transport{proxy: "ingest.example.com", upstream: transportFunc(func(r *http.Request) (*http.Response, error) {
				attempts++
				body, err := io.ReadAll(r.Body)
				r.Body.Close()
				if err != nil || string(body) != "payload" || r.URL.Path != "/i/v1/logs" ||
					r.Header.Get("Authorization") != "Bearer phc_test" || r.Header.Get("Content-Encoding") != "gzip" {
					t.Fatalf("unexpected request on attempt %d", attempts)
				}
				if attempts > 1 {
					if r.URL.Host != "ingest.example.com" || r.Host != r.URL.Host {
						t.Errorf("incorrect proxy target: %s", r.URL)
					}
					return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
				}
				if tc.sent {
					httptrace.ContextClientTrace(r.Context()).WroteRequest(httptrace.WroteRequestInfo{})
				}
				if tc.status == 0 {
					return nil, errors.New("connection failure")
				}
				return &http.Response{StatusCode: tc.status, Body: http.NoBody}, nil
			})}
			resp, err := tr.RoundTrip(req)
			if tc.retry && (err != nil || resp.StatusCode != 200 || attempts != 2) {
				t.Fatalf("fallback: response=%v err=%v attempts=%d", resp, err, attempts)
			}
			if !tc.retry && attempts != 1 {
				t.Fatalf("unexpected fallback after %d attempts", attempts)
			}
		})
	}
}
