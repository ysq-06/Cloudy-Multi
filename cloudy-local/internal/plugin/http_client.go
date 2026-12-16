package plugin

import (
	"context"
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
)

var pluginHTTPTransport = netproxy.RegisterTransport(&http.Transport{
	MaxIdleConns:        64,
	MaxIdleConnsPerHost: 16,
	IdleConnTimeout:     90 * time.Second,
})

// HTTPRequest describes an outbound HTTP call requested by a plugin via `cloudy.http.request`.
type HTTPRequest struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Query     map[string]string `json:"query"`
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
	TimeoutMs int               `json:"timeoutMs"`
}

// HTTPResponse is returned to the plugin after a controlled HTTP request finishes.
type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	URL     string            `json:"url"`
}

// ControlledHTTP performs outbound HTTP requests on behalf of a single plugin,
// enforcing declared permissions, host globs, redirect validation, SSRF guards,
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
	c.client = &http.Client{
		Transport: pluginHTTPTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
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
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			hdrs[strings.ToLower(k)] = vals[0]
		}
	}
	return &HTTPResponse{
		Status:  resp.StatusCode,
		Headers: hdrs,
		Body:    string(limited),
		URL:     resp.Request.URL.String(),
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

func isPrivateOrLoopbackHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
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
