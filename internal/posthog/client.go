package posthog

import (
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync/atomic"
	"time"
)

const Host = "eu.i.posthog.com"

// Client sends intake requests directly, with an optional HTTPS proxy for
// networks that block the PostHog hostname.
func Client(proxy string, timeout time.Duration) *http.Client {
	client := &http.Client{
		Transport:     http.DefaultTransport,
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	origin, err := url.Parse(proxy)
	if err == nil && origin.Scheme == "https" && origin.Hostname() != "" && origin.Hostname() != Host &&
		origin.User == nil && origin.RawQuery == "" && origin.Fragment == "" && (origin.Path == "" || origin.Path == "/") {
		client.Transport = transport{client.Transport, origin.Host}
	}
	return client
}

type transport struct {
	upstream http.RoundTripper
	proxy    string
}

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != Host || req.Method != http.MethodPost || req.GetBody == nil {
		return t.upstream.RoundTrip(req)
	}
	var wrote atomic.Bool
	trace := &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
		if info.Err == nil {
			wrote.Store(true)
		}
	}}
	resp, err := t.upstream.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if req.Context().Err() != nil || (err != nil && wrote.Load()) || (err == nil && !blocked(resp.StatusCode)) {
		return resp, err
	}
	body, bodyErr := req.GetBody()
	if bodyErr != nil {
		return resp, err
	}
	if resp != nil {
		resp.Body.Close()
	}
	retry := req.Clone(req.Context())
	retry.URL.Host = t.proxy
	retry.Host = t.proxy
	retry.Body = body
	return t.upstream.RoundTrip(retry)
}

func blocked(status int) bool {
	switch status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusUnavailableForLegalReasons, http.StatusBadGateway, http.StatusServiceUnavailable:
		return true
	}
	return false
}
