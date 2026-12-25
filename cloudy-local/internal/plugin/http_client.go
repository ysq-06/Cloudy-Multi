package plugin

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"netease-music-mygo/internal/netproxy"
)

const (
	defaultHTTPTimeout = 10 * time.Second
	maxHTTPTimeout     = 20 * time.Second
	maxHTTPBodyBytes   = 4 << 20 // 4 MiB per plugin request
)

var (
	ErrPermissionDenied = errors.New("plugin: permission denied")
	ErrHostNotAllowed   = errors.New("plugin: host not in allowedHosts or blocked")
	ErrNetworkDisabled  = errors.New("plugin: outbound network disabled in offline/test mode")
)

// HTTPDoer executes controlled outbound HTTP requests for a plugin runtime.
type HTTPDoer interface {
	Do(ctx context.Context, req HTTPRequest) (*HTTPResponse, error)
}

type blockedHTTPClient struct{}

// NewBlockedHTTP returns an HTTPDoer that refuses every network request (used by offline tests).
func NewBlockedHTTP() HTTPDoer { return blockedHTTPClient{} }

func (blockedHTTPClient) Do(context.Context, HTTPRequest) (*HTTPResponse, error) {
	return nil, ErrNetworkDisabled
}

var pluginHTTPTransport = netproxy.RegisterTransport(&http.Transport{
	MaxIdleConns:        64,
	MaxIdleConnsPerHost: 16,
	IdleConnTimeout:     90 * time.Second,
})

var pluginSafeHTTPTransport = netproxy.RegisterTransport(&http.Transport{
	MaxIdleConns:        64,
	MaxIdleConnsPerHost: 16,
	IdleConnTimeout:     90 * time.Second,
	DialContext:         safeDialContext,
})

type noRedirectCtxKey struct{}

// HTTPRequest describes an outbound HTTP call requested by a plugin via `cloudy.http.request`.
type HTTPRequest struct {
	URL             string            `json:"url"`
	Method          string            `json:"method"`
	Query           map[string]string `json:"query"`
	Headers         map[string]string `json:"headers"`
	Body            string            `json:"body"`
	TimeoutMs       int               `json:"timeoutMs"`
	FollowRedirects *bool             `json:"followRedirects,omitempty"`
	ResponseType    string            `json:"responseType,omitempty"` // "text" (default) | "base64"
}

// HTTPResponse is returned to the plugin after a controlled HTTP request finishes.
type HTTPResponse struct {
	Status     int                 `json:"status"`
	Headers    map[string]string   `json:"headers"`
	RawHeaders map[string][]string `json:"rawHeaders,omitempty"`
	Cookies    []string            `json:"cookies,omitempty"`
	Body       string              `json:"body"`
	URL        string              `json:"url"`
}

// ControlledHTTP performs outbound HTTP requests on behalf of a single plugin,
// enforcing declared permissions, host globs, redirect validation, DNS-rebinding SSRF guards,
// and bounded timeouts/body sizes.
type ControlledHTTP struct {
	allowed       bool
	allowedHosts  []string
	allowLoopback bool // unit-test override for httptest.NewServer
	client        *http.Client
}

// NewControlledHTTP constructs a ControlledHTTP client scoped to manifest permissions and allowedHosts.
func NewControlledHTTP(m Manifest, allowLoopback bool) *ControlledHTTP {
	c := &ControlledHTTP{
		allowed:       m.HasPermission(PermNetworkHTTP),
		allowedHosts:  append([]string(nil), m.AllowedHosts...),
		allowLoopback: allowLoopback,
	}
	tr := pluginSafeHTTPTransport
	if allowLoopback {
		tr = pluginHTTPTransport
	}
	c.client = &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if noRedir, _ := req.Context().Value(noRedirectCtxKey{}).(bool); noRedir {
				return http.ErrUseLastResponse
			}
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return c.validateTargetURL(req.URL)
		},
	}
	return c
}

// Do executes req if permitted by the plugin's manifest and host security policy.
func (c *ControlledHTTP) Do(ctx context.Context, req HTTPRequest) (*HTTPResponse, error) {
	if !c.allowed {
		return nil, fmt.Errorf("%w: %s is required for http requests", ErrPermissionDenied, PermNetworkHTTP)
	}
	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		return nil, errors.New("plugin http: empty url")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("plugin http: invalid url: %w", err)
	}
	if len(req.Query) > 0 {
		q := parsed.Query()
		for k, v := range req.Query {
			if k != "" {
				q.Set(k, v)
			}
		}
		parsed.RawQuery = q.Encode()
	}
	if err := c.validateTargetURL(parsed); err != nil {
		return nil, err
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	timeout := defaultHTTPTimeout
	if req.TimeoutMs > 0 {
		timeout = min(max(time.Duration(req.TimeoutMs)*time.Millisecond, 500*time.Millisecond), maxHTTPTimeout)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if req.FollowRedirects != nil && !*req.FollowRedirects {
		reqCtx = context.WithValue(reqCtx, noRedirectCtxKey{}, true)
	}

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(reqCtx, method, parsed.String(), bodyReader)
	if err != nil {
		return nil, err
	}
	for k, v := range req.Headers {
		if k == "" {
			continue
		}
		if strings.EqualFold(k, "Host") {
			httpReq.Host = v
			continue
		}
		httpReq.Header.Set(k, v)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	limited, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(limited) > maxHTTPBodyBytes {
		return nil, errors.New("plugin http: response exceeds 4 MiB limit")
	}

	hdrs := make(map[string]string, len(resp.Header))
	rawHdrs := make(map[string][]string, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			lk := strings.ToLower(k)
			hdrs[lk] = vals[0]
			rawHdrs[lk] = append([]string(nil), vals...)
		}
	}
	cookies := append([]string(nil), resp.Header.Values("Set-Cookie")...)
	var bodyStr string
	if strings.EqualFold(strings.TrimSpace(req.ResponseType), "base64") {
		bodyStr = base64.StdEncoding.EncodeToString(limited)
	} else {
		bodyStr = string(limited)
	}
	finalURL := req.URL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return &HTTPResponse{
		Status:     resp.StatusCode,
		Headers:    hdrs,
		RawHeaders: rawHdrs,
		Cookies:    cookies,
		Body:       bodyStr,
		URL:        finalURL,
	}, nil
}

func (c *ControlledHTTP) validateTargetURL(u *url.URL) error {
	if u == nil {
		return errors.New("plugin http: nil url")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: unsupported scheme %q", ErrHostNotAllowed, u.Scheme)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return fmt.Errorf("%w: empty hostname", ErrHostNotAllowed)
	}
	if !c.allowLoopback && isPrivateOrLoopbackHost(host) {
		return fmt.Errorf("%w: private or loopback host %q blocked", ErrHostNotAllowed, host)
	}
	if len(c.allowedHosts) == 0 {
		return fmt.Errorf("%w: allowedHosts is empty", ErrHostNotAllowed)
	}
	for _, pat := range c.allowedHosts {
		if matchHostGlob(pat, host) {
			return nil
		}
	}
	return fmt.Errorf("%w: host %q is not permitted", ErrHostNotAllowed, host)
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func isPrivateOrLoopbackHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return isBlockedIP(ip)
}

func pickDialIP(ips []net.IPAddr, allowIPv6 bool) (net.IP, error) {
	if allowIPv6 {
		return ips[0].IP, nil
	}
	for _, entry := range ips {
		if entry.IP.To4() != nil {
			return entry.IP, nil
		}
	}
	return nil, errors.New("no IPv4 address resolved (IPv6 disabled)")
}

func safeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if isPrivateOrLoopbackHost(strings.ToLower(strings.TrimSuffix(host, "."))) {
		return nil, fmt.Errorf("%w: private or loopback host %q blocked", ErrHostNotAllowed, host)
	}
	allowIPv6 := netproxy.IPv6Enabled()
	dialNet := netproxy.DialNetwork(network)
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	if ip := net.ParseIP(host); ip != nil {
		if !allowIPv6 && ip.To4() == nil {
			return nil, fmt.Errorf("plugin http: IPv6 host %q blocked (IPv6 disabled)", host)
		}
		return dialer.DialContext(ctx, dialNet, addr)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, entry := range ips {
		if isBlockedIP(entry.IP) {
			return nil, fmt.Errorf("%w: resolved private/loopback IP %s for %q blocked", ErrHostNotAllowed, entry.IP.String(), host)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%w: no public IP resolved for %q", ErrHostNotAllowed, host)
	}
	targetIP, err := pickDialIP(ips, allowIPv6)
	if err != nil {
		return nil, fmt.Errorf("plugin http: %q: %w", host, err)
	}
	return dialer.DialContext(ctx, dialNet, net.JoinHostPort(targetIP.String(), port))
}

func matchHostGlob(pattern, host string) bool {
	pat := strings.ToLower(strings.TrimSpace(pattern))
	if pat == "" {
		return false
	}
	if pat == "*" {
		return true
	}
	if strings.HasPrefix(pat, "*.") {
		suffix := pat[1:] // ".example.com"
		base := pat[2:]   // "example.com"
		return host == base || strings.HasSuffix(host, suffix)
	}
	return host == pat
}
