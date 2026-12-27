package plugin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

var defaultNetEaseFallbackHosts = []string{
	"interfacepc.music.163.com",
	"interface.music.163.com",
}

const (
	defaultNetEaseAttemptTimeout = 4 * time.Second
	defaultNetEaseStickyTTL      = 5 * time.Minute
)

type neteaseFailoverTransport struct {
	base           http.RoundTripper
	allow          func(*http.Request) error
	fallbackHosts  []string
	attemptTimeout time.Duration
	stickyTTL      time.Duration

	mu             sync.Mutex
	preferredHost  string
	preferredUntil time.Time
}

func newNetEaseFailoverTransport(allow func(*http.Request) error) *neteaseFailoverTransport {
	return &neteaseFailoverTransport{
		allow:          allow,
		fallbackHosts:  defaultNetEaseFallbackHosts,
		attemptTimeout: defaultNetEaseAttemptTimeout,
		stickyTTL:      defaultNetEaseStickyTTL,
	}
}

func isNetEaseAPIPath(path string) bool {
	return strings.HasPrefix(path, "/api/") ||
		strings.HasPrefix(path, "/weapi/") ||
		strings.HasPrefix(path, "/eapi/")
}

func (t *neteaseFailoverTransport) baseTransport() http.RoundTripper {
	if t.base != nil {
		return t.base
	}
	return http.DefaultTransport
}

func (t *neteaseFailoverTransport) candidateHosts(req *http.Request) []string {
	t.mu.Lock()
	sticky := t.preferredHost
	valid := sticky != "" && time.Now().Before(t.preferredUntil)
	if !valid {
		t.preferredHost = ""
		t.preferredUntil = time.Time{}
	}
	t.mu.Unlock()

	fallbacks := t.fallbackHosts
	out := make([]string, 0, 1+len(fallbacks))
	seen := make(map[string]bool, 1+len(fallbacks))
	add := func(h string, checkAllow bool) {
		key := strings.ToLower(strings.TrimSpace(h))
		if key == "" || seen[key] {
			return
		}
		if checkAllow && t.allow != nil {
			u := *req.URL
			u.Host = key
			probe := &http.Request{Method: req.Method, URL: &u}
			if err := t.allow(probe); err != nil {
				return
			}
		}
		seen[key] = true
		out = append(out, key)
	}
	if valid {
		add(sticky, !strings.EqualFold(sticky, "music.163.com"))
	}
	add("music.163.com", false)
	for _, h := range fallbacks {
		add(h, true)
	}
	return out
}

func (t *neteaseFailoverTransport) rememberHost(host string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if strings.EqualFold(host, "music.163.com") {
		t.preferredHost = ""
		t.preferredUntil = time.Time{}
		return
	}
	if host != "" {
		ttl := t.stickyTTL
		if ttl <= 0 {
			ttl = defaultNetEaseStickyTTL
		}
		t.preferredHost = host
		t.preferredUntil = time.Now().Add(ttl)
	}
}

type cancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelReadCloser) Close() error {
	err := c.ReadCloser.Close()
	if c.cancel != nil {
		c.cancel()
	}
	return err
}

func (t *neteaseFailoverTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.baseTransport()
	if req.URL == nil ||
		!strings.EqualFold(req.URL.Scheme, "https") ||
		!strings.EqualFold(req.URL.Hostname(), "music.163.com") ||
		!isNetEaseAPIPath(req.URL.Path) ||
		len(t.fallbackHosts) == 0 {
		return base.RoundTrip(req)
	}

	hosts := t.candidateHosts(req)
	if len(hosts) <= 1 {
		return base.RoundTrip(req)
	}

	var bodyBytes []byte
	hasBody := req.Body != nil
	if hasBody {
		var err error
		bodyBytes, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
	}

	var lastErr error
	for i, host := range hosts {
		if req.Context().Err() != nil {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, req.Context().Err()
		}
		attemptCtx := req.Context()
		var attemptCancel context.CancelFunc
		if i < len(hosts)-1 && t.attemptTimeout > 0 {
			if deadline, ok := attemptCtx.Deadline(); !ok || time.Until(deadline) > t.attemptTimeout {
				attemptCtx, attemptCancel = context.WithTimeout(req.Context(), t.attemptTimeout)
			}
		}
		attempt := req.Clone(attemptCtx)
		u := *req.URL
		u.Host = host
		attempt.URL = &u
		attempt.Host = ""
		if hasBody {
			buf := bodyBytes
			attempt.Body = io.NopCloser(bytes.NewReader(buf))
			attempt.ContentLength = int64(len(buf))
			attempt.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(buf)), nil
			}
		}

		res, err := base.RoundTrip(attempt)
		if err == nil {
			if !strings.EqualFold(host, "music.163.com") {
				t.rememberHost(host)
			} else if i == 0 {
				t.rememberHost("music.163.com")
			}
			if attemptCancel != nil {
				if res.Body != nil {
					res.Body = &cancelReadCloser{ReadCloser: res.Body, cancel: attemptCancel}
				} else {
					attemptCancel()
				}
			}
			return res, nil
		}

		attemptTimedOut := attemptCancel != nil && errors.Is(attemptCtx.Err(), context.DeadlineExceeded)
		if attemptCancel != nil {
			attemptCancel()
		}
		lastErr = err
		if req.Context().Err() != nil || errors.Is(err, context.Canceled) {
			return nil, err
		}
		if errors.Is(err, context.DeadlineExceeded) && !attemptTimedOut {
			return nil, err
		}
	}
	return nil, lastErr
}
