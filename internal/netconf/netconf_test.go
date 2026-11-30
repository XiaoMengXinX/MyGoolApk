package netconf

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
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
