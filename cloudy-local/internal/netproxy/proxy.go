package netproxy

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

const (
	ModeSystem = "system"
	ModeDirect = "direct"
	ModeCustom = "custom"
)

var (
	mu         sync.RWMutex
	curMode    = ModeSystem
	curURL     *url.URL
	curRootCAs *x509.CertPool
	transports []*http.Transport
)

func init() {
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		base.Proxy = ProxyFunc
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

// RegisterTransport ensures t tracks live proxy and root CA configuration
// changes and immediately inherits the active settings.
func RegisterTransport(t *http.Transport) *http.Transport {
	if t == nil {
		return nil
	}
	mu.Lock()
	for _, existing := range transports {
		if existing == t {
			t.Proxy = ProxyFunc
			applyRootCAsLocked(t, curRootCAs)
			mu.Unlock()
			return t
		}
	}
	t.Proxy = ProxyFunc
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
