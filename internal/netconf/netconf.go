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
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"app/internal/diaglog"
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
	current atomic.Pointer[transports]
}

// transports are the settings' transport and one like it that opens a new
// connection over IPv4 for every request, for a retry.
type transports struct {
	pooled, fresh *http.Transport
}

// RoundTrip sends a GET or HEAD again, once and on a new IPv4 connection, when
// the connection broke under it. Some networks corrupt part of the TLS traffic
// between the device and the server, which then fails the connection with an
// alert while other connections at the same moment go through; the failures
// were seen on an IPv6 path.
func (s *switcher) RoundTrip(r *http.Request) (*http.Response, error) {
	t := s.current.Load()
	resp, err := t.pooled.RoundTrip(r)
	if err == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.Body != nil && r.Body != http.NoBody ||
		r.Context().Err() != nil || !connectionBroke(err) {
		return resp, err
	}
	diaglog.Warnf("net: retrying %s %s on a new IPv4 connection after %v", r.Method, r.URL.Host, err)
	return t.fresh.RoundTrip(r)
}

func (s *switcher) CloseIdleConnections() { s.current.Load().pooled.CloseIdleConnections() }

// connectionBroke reports whether err is a connection that failed in transit:
// a TLS alert from the peer, a reset or an early end, rather than a response,
// a timeout, a name that did not resolve or a certificate that did not verify.
func connectionBroke(err error) bool {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "remote error" {
		return true
	}
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}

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
		old.pooled.CloseIdleConnections()
	}
}

func transport(s Settings) *transports {
	// Without a proxy of its own, a request keeps the environment's
	// (HTTP_PROXY and the like), as http.DefaultTransport does.
	t := base.Clone()
	if s.Proxy != nil {
		t.Proxy = http.ProxyURL(s.Proxy)
	}
	dial := dialer(s.DNS)
	t.DialContext = dial
	// The official client speaks HTTP/1.1 to every coolapk.com host, and
	// the picture CDN answers 567 to a Go handshake that offers h2.
	t.ForceAttemptHTTP2 = false
	t.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	t.TLSClientConfig = &tls.Config{NextProtos: []string{"http/1.1"}, InsecureSkipVerify: s.InsecureTLS,
		ClientSessionCache: tls.NewLRUClientSessionCache(64)}
	// HTTP/1.1 carries one request per connection: keep one for each of the
	// picture downloads that run at once and the API's, rather than shake
	// hands again for most of them after every burst.
	t.MaxIdleConnsPerHost = 16
	fresh := t.Clone()
	fresh.DisableKeepAlives = true
	fresh.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, "tcp4", address)
		var addrErr *net.AddrError
		if errors.As(err, &addrErr) && ctx.Err() == nil {
			// An IPv6-only network, as behind NAT64, has no IPv4 route.
			return dial(ctx, network, address)
		}
		return conn, err
	}
	return &transports{pooled: t, fresh: fresh}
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
