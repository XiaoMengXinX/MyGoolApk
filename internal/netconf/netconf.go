// Package netconf applies the user's network settings to every request the
// process sends through http.DefaultTransport: the API, the pictures and the
// telemetry. Install replaces http.DefaultTransport once; Apply swaps the
// transport behind it whenever the settings change.
package netconf

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// fallbackDNS answers when the system names no DNS server, as a VPN that
// offers only an HTTP proxy leaves Android.
const fallbackDNS = "223.5.5.5:53"

// Settings are the network settings.
type Settings struct {
	// Proxy is the proxy of every request, nil for the environment's
	// (ParseProxy).
	Proxy *url.URL
	// DNS are the servers that resolve names, empty for the system's
	// (ParseDNS).
	DNS []string
	// InsecureTLS accepts any certificate, for a capture proxy.
	InsecureTLS bool
}

type switcher struct {
	current atomic.Pointer[http.Transport]
}

func (s *switcher) RoundTrip(r *http.Request) (*http.Response, error) {
	return s.current.Load().RoundTrip(r)
}

func (s *switcher) CloseIdleConnections() { s.current.Load().CloseIdleConnections() }

var (
	installOnce sync.Once
	active      *switcher
	base        *http.Transport
)

// Install puts the settings' transport in place of http.DefaultTransport,
// with no settings. Call it before any request; Apply calls it too.
func Install() {
	installOnce.Do(func() {
		base = http.DefaultTransport.(*http.Transport).Clone()
		active = &switcher{}
		active.current.Store(transport(Settings{}))
		http.DefaultTransport = active
	})
}

// Apply makes the requests from now on follow s.
func Apply(s Settings) {
	Install()
	if old := active.current.Swap(transport(s)); old != nil {
		old.CloseIdleConnections()
	}
}

func transport(s Settings) *http.Transport {
	// Without a proxy of its own, a request keeps the environment's
	// (HTTP_PROXY and the like), as http.DefaultTransport does.
	t := base.Clone()
	if s.Proxy != nil {
		t.Proxy = http.ProxyURL(s.Proxy)
	}
	t.DialContext = dialer(s.DNS)
	if s.InsecureTLS {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return t
}

// dialer resolves with servers, or with the system's and then fallbackDNS
// when the system's fail for a reason other than the name being unknown.
func dialer(servers []string) func(context.Context, string, string) (net.Conn, error) {
	newDialer := func(r *net.Resolver) *net.Dialer {
		return &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Resolver: r}
	}
	if len(servers) > 0 {
		return newDialer(resolver(servers)).DialContext
	}
	system, fallback := newDialer(nil), newDialer(resolver([]string{fallbackDNS}))
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := system.DialContext(ctx, network, address)
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && !dnsErr.IsNotFound && ctx.Err() == nil {
			return fallback.DialContext(ctx, network, address)
		}
		return conn, err
	}
}

// resolver asks servers in turn, whatever servers the system would ask.
func resolver(servers []string) *net.Resolver {
	var next atomic.Uint32
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			server := servers[int(next.Add(1)-1)%len(servers)]
			var d net.Dialer
			return d.DialContext(ctx, network, server)
		},
	}
}

// ParseProxy reads a proxy: an http, https, socks5 or socks5h URL with a
// port, or a host and port for an HTTP proxy. Empty is no proxy.
func ParseProxy(text string) (*url.URL, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	if !strings.Contains(text, "://") {
		text = "http://" + text
	}
	u, err := url.Parse(text)
	if err != nil {
		return nil, errors.New("代理地址格式不正确")
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("不支持 %s 代理，请使用 http、https 或 socks5", u.Scheme)
	}
	if u.Hostname() == "" || !validPort(u.Port()) || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return nil, errors.New("代理地址需要包含主机和端口，例如 127.0.0.1:8080")
	}
	u.Path = ""
	return u, nil
}

// ParseDNS reads DNS servers: IP addresses, with or without a port,
// separated by commas or spaces. Empty is the system's.
func ParseDNS(text string) ([]string, error) {
	var servers []string
	for _, field := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == '\n' }) {
		if ip := net.ParseIP(strings.Trim(field, "[]")); ip != nil {
			servers = append(servers, net.JoinHostPort(ip.String(), "53"))
			continue
		}
		host, port, err := net.SplitHostPort(field)
		if err != nil || net.ParseIP(host) == nil || !validPort(port) {
			return nil, fmt.Errorf("%q 不是有效的 DNS 服务器地址", field)
		}
		servers = append(servers, net.JoinHostPort(host, port))
	}
	return servers, nil
}

func validPort(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n < 65536
}
