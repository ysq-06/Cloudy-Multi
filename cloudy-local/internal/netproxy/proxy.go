package netproxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	ModeSystem = "system"
	ModeDirect = "direct"
	ModeCustom = "custom"
)

var (
	mu          sync.RWMutex
	curMode     = ModeSystem
	curURL      *url.URL
	curIPv6     = false
	curRootCAs  *x509.CertPool
	transports  []*http.Transport
	baseDialer  = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
)

func init() {
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		base.Proxy = ProxyFunc
		base.DialContext = DialContext
	}
}

func applyRootCAsLocked(t *http.Transport, pool *x509.CertPool) {
	if t == nil || pool == nil {
		return
	}
	if t.TLSClientConfig == nil {
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		t.TLSClientConfig = t.TLSClientConfig.Clone()
	}
	t.TLSClientConfig.RootCAs = pool
}

// RegisterTransport ensures t tracks live proxy, IPv6, and root CA
// configuration changes and immediately inherits the active settings.
// Existing custom DialContext implementations (e.g. SSRF-guarded dialers) are preserved.
func RegisterTransport(t *http.Transport) *http.Transport {
	if t == nil {
		return nil
	}
	mu.Lock()
	for _, existing := range transports {
		if existing == t {
			t.Proxy = ProxyFunc
			if t.DialContext == nil {
				t.DialContext = DialContext
			}
			applyRootCAsLocked(t, curRootCAs)
			mu.Unlock()
			return t
		}
	}
	t.Proxy = ProxyFunc
	if t.DialContext == nil {
		t.DialContext = DialContext
	}
	applyRootCAsLocked(t, curRootCAs)
	transports = append(transports, t)
	mu.Unlock()
	return t
}

// SetRootCAs applies pool to http.DefaultTransport (preserving its ProxyFunc)
// and all registered transports, closing idle connections so TLS uses pool.
func SetRootCAs(pool *x509.CertPool) {
	if pool == nil {
		return
	}
	mu.Lock()
	curRootCAs = pool
	list := make([]*http.Transport, len(transports))
	copy(list, transports)
	mu.Unlock()

	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		cloned := base.Clone()
		cloned.Proxy = ProxyFunc
		cloned.DialContext = DialContext
		if cloned.TLSClientConfig == nil {
			cloned.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		} else {
			cloned.TLSClientConfig = cloned.TLSClientConfig.Clone()
		}
		cloned.TLSClientConfig.RootCAs = pool
		http.DefaultTransport = cloned
		http.DefaultClient.Transport = cloned
		cloned.CloseIdleConnections()
	}
	for _, t := range list {
		applyRootCAsLocked(t, pool)
		t.CloseIdleConnections()
	}
}

// NormalizeMode coerces unknown or empty proxy modes to ModeSystem.
func NormalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeDirect:
		return ModeDirect
	case ModeCustom:
		return ModeCustom
	default:
		return ModeSystem
	}
}

// ParseProxyURL normalizes and validates a user-supplied proxy URL.
func ParseProxyURL(raw string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("请输入代理地址（如 http://127.0.0.1:7890 或 socks5://127.0.0.1:7890）")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("代理地址格式无效：%w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("不支持的代理协议 %q（仅支持 http/https/socks5/socks5h）", u.Scheme)
	}
	if strings.TrimSpace(u.Host) == "" || strings.TrimSpace(u.Hostname()) == "" {
		return nil, fmt.Errorf("代理地址缺少主机名或端口")
	}
	return u, nil
}

// Apply updates the active proxy mode and refreshes idle connections across
// http.DefaultTransport and all registered transports.
func Apply(mode, rawURL string) error {
	m := NormalizeMode(mode)
	var parsed *url.URL
	if m == ModeCustom {
		var err error
		parsed, err = ParseProxyURL(rawURL)
		if err != nil {
			return err
		}
	}

	mu.Lock()
	curMode = m
	curURL = parsed
	list := make([]*http.Transport, len(transports))
	copy(list, transports)
	mu.Unlock()

	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		base.Proxy = ProxyFunc
		base.CloseIdleConnections()
	}
	for _, t := range list {
		t.Proxy = ProxyFunc
		t.CloseIdleConnections()
	}
	return nil
}

// IPv6Enabled reports whether outbound connections may use IPv6 (default false).
func IPv6Enabled() bool {
	mu.RLock()
	v := curIPv6
	mu.RUnlock()
	return v
}

// SetIPv6 enables or disables IPv6 dialing and drops idle pooled connections
// so subsequent requests immediately follow the new setting.
func SetIPv6(enabled bool) {
	mu.Lock()
	curIPv6 = enabled
	list := make([]*http.Transport, len(transports))
	copy(list, transports)
	mu.Unlock()

	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		base.CloseIdleConnections()
	}
	for _, t := range list {
		t.CloseIdleConnections()
	}
}

// DialNetwork maps a dual-stack network ("tcp"/"udp"/"ip") to its IPv4-only
// variant when IPv6 is disabled.
func DialNetwork(network string) string {
	if IPv6Enabled() {
		return network
	}
	switch network {
	case "tcp":
		return "tcp4"
	case "udp":
		return "udp4"
	case "ip":
		return "ip4"
	default:
		return network
	}
}

// DialContext dials addr using IPv4-only when IPv6 is disabled (default),
// while still allowing explicit loopback literals such as [::1].
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if !IPv6Enabled() {
		if host, _, err := net.SplitHostPort(addr); err == nil && isLoopbackHost(host) {
			return baseDialer.DialContext(ctx, network, addr)
		}
		network = DialNetwork(network)
	}
	return baseDialer.DialContext(ctx, network, addr)
}

// Current returns the currently active proxy mode and normalized URL string.
func Current() (mode, rawURL string) {
	mu.RLock()
	defer mu.RUnlock()
	if curURL != nil {
		return curMode, curURL.String()
	}
	return curMode, ""
}

// ProxyFunc resolves the proxy for req according to the active mode, always
// bypassing loopback addresses.
func ProxyFunc(req *http.Request) (*url.URL, error) {
	if req != nil && req.URL != nil && isLoopbackHost(req.URL.Hostname()) {
		return nil, nil
	}
	mu.RLock()
	mode, u := curMode, curURL
	mu.RUnlock()

	switch mode {
	case ModeDirect:
		return nil, nil
	case ModeCustom:
		if u == nil {
			return nil, nil
		}
		cp := *u
		return &cp, nil
	default:
		return http.ProxyFromEnvironment(req)
	}
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if strings.EqualFold(h, "localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}
