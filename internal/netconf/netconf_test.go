package netconf

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseProxy(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		"127.0.0.1:9000":         "http://127.0.0.1:9000",
		" socks5://[::1]:1080/ ": "socks5://[::1]:1080",
		"https://proxy.lan:8443": "https://proxy.lan:8443",
	} {
		u, err := ParseProxy(in)
		got := ""
		if u != nil {
			got = u.String()
		}
		if err != nil || got != want {
			t.Errorf("ParseProxy(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"ftp://h:1", "127.0.0.1", "http://h:99999", "http://h:80/path"} {
		if _, err := ParseProxy(in); err == nil {
			t.Errorf("ParseProxy(%q) accepted", in)
		}
	}
}

func TestParseDNS(t *testing.T) {
	got, err := ParseDNS("223.5.5.5， 119.29.29.29:5353 2400:3200::1")
	want := []string{"223.5.5.5:53", "119.29.29.29:5353", "[2400:3200::1]:53"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("ParseDNS = %v, %v", got, err)
	}
	for _, in := range []string{"dns.google", "1.2.3.4:0"} {
		if _, err := ParseDNS(in); err == nil {
			t.Errorf("ParseDNS(%q) accepted", in)
		}
	}
}

func TestApplySendsRequestsThroughTheProxy(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "via proxy "+r.URL.String())
	}))
	defer proxy.Close()
	u, err := ParseProxy(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	Apply(Settings{Proxy: u})
	defer Apply(Settings{})
	resp, err := http.Get("http://example.invalid/page")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "via proxy http://example.invalid/page" {
		t.Fatalf("got %q", body)
	}
}

func TestGetRetriesOnceOnANewConnectionAfterTheConnectionBreaks(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		io.WriteString(w, "ok")
	}))
	defer server.Close()
	s := &switcher{}
	s.current.Store(transport(Settings{}))
	client := &http.Client{Transport: s}

	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "ok" || requests.Load() != 2 {
		t.Fatalf("GET = %q after %d requests", body, requests.Load())
	}

	requests.Store(0)
	if _, err := client.Post(server.URL, "text/plain", strings.NewReader("x")); err == nil || requests.Load() != 1 {
		t.Fatalf("POST = %v after %d requests, want one failed request", err, requests.Load())
	}
}

// Coolapk's picture CDN refuses a Go handshake that offers h2, so requests
// speak HTTP/1.1 even to a server that offers both.
func TestRequestsSpeakHTTP1(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Proto)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	Install()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	resp, err := transport(Settings{InsecureTLS: true}).pooled.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); string(body) != "HTTP/1.1" {
		t.Errorf("server saw %s", body)
	}
}
