package plugin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func okResponse(req *http.Request, body string, setCookie string) *http.Response {
	h := make(http.Header)
	if setCookie != "" {
		h.Add("Set-Cookie", setCookie)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func TestNetEaseFailoverTransport(t *testing.T) {
	var seen []struct {
		host   string
		body   string
		cookie string
	}
	tr := newNetEaseFailoverTransport(func(req *http.Request) error {
		return nil
	})
	tr.base = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var b []byte
		if req.Body != nil {
			b, _ = io.ReadAll(req.Body)
		}
		seen = append(seen, struct {
			host   string
			body   string
			cookie string
		}{host: req.URL.Host, body: string(b), cookie: req.Header.Get("Cookie")})
		if req.URL.Host == "music.163.com" {
			return nil, errors.New("tls handshake timeout")
		}
		return okResponse(req, `{"code":200}`, "MUSIC_U=refreshed; Path=/"), nil
	})

	req, err := http.NewRequest("POST", "https://music.163.com/api/nuser/account/get", strings.NewReader("a=1&b=2"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", "MUSIC_U=old")
	res, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip failover failed: %v", err)
	}
	defer res.Body.Close()

	if len(seen) != 2 || seen[0].host != "music.163.com" || seen[1].host != "interfacepc.music.163.com" {
		t.Fatalf("unexpected failover hosts: %+v", seen)
	}
	if seen[1].body != "a=1&b=2" {
		t.Fatalf("fallback POST body = %q, want a=1&b=2", seen[1].body)
	}
	if seen[1].cookie != "MUSIC_U=old" {
		t.Fatalf("fallback Cookie = %q, want MUSIC_U=old", seen[1].cookie)
	}
	if got := res.Header.Get("Set-Cookie"); got != "MUSIC_U=refreshed; Path=/" {
		t.Fatalf("Set-Cookie = %q, want MUSIC_U=refreshed; Path=/", got)
	}

	// Next call uses sticky interfacepc directly.
	seen = nil
	req2, _ := http.NewRequest("GET", "https://music.163.com/api/nuser/account/get", nil)
	res2, err := tr.RoundTrip(req2)
	if err != nil {
		t.Fatalf("RoundTrip sticky failed: %v", err)
	}
	res2.Body.Close()
	if len(seen) != 1 || seen[0].host != "interfacepc.music.163.com" {
		t.Fatalf("expected direct sticky hit on interfacepc.music.163.com, got %+v", seen)
	}
}

func TestNetEaseFailoverAttemptTimeoutAndThirdHost(t *testing.T) {
	tr := newNetEaseFailoverTransport(nil)
	tr.attemptTimeout = 50 * time.Millisecond

	var hosts []string
	tr.base = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		if req.URL.Host == "music.163.com" {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}
		if req.URL.Host == "interfacepc.music.163.com" {
			return nil, errors.New("connection reset")
		}
		return okResponse(req, `{"code":200}`, ""), nil
	})

	req, _ := http.NewRequest("GET", "https://music.163.com/api/test", nil)
	res, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("expected failover to third host to succeed, got %v", err)
	}
	res.Body.Close()
	if len(hosts) != 3 || hosts[0] != "music.163.com" || hosts[1] != "interfacepc.music.163.com" || hosts[2] != "interface.music.163.com" {
		t.Fatalf("unexpected host sequence: %v", hosts)
	}
}

func TestNetEaseFailoverSkipsNonAPIAndDisallowedHostsAndCancel(t *testing.T) {
	// Non-API path should pass straight through.
	var hosts []string
	tr := newNetEaseFailoverTransport(nil)
	tr.base = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		return nil, errors.New("boom")
	})
	req, _ := http.NewRequest("GET", "https://music.163.com/login", nil)
	if _, err := tr.RoundTrip(req); err == nil {
		t.Fatal("expected error for non-API path")
	}
	if len(hosts) != 1 || hosts[0] != "music.163.com" {
		t.Fatalf("non-API path should not fail over, got %v", hosts)
	}

	// Disallowed fallback hosts should not be attempted.
	hosts = nil
	trAllow := newNetEaseFailoverTransport(func(req *http.Request) error {
		if req.URL.Hostname() == "music.163.com" {
			return nil
		}
		return errors.New("disallowed")
	})
	trAllow.base = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		return nil, errors.New("boom")
	})
	req2, _ := http.NewRequest("GET", "https://music.163.com/api/test", nil)
	if _, err := trAllow.RoundTrip(req2); err == nil {
		t.Fatal("expected error when fallbacks disallowed")
	}
	if len(hosts) != 1 || hosts[0] != "music.163.com" {
		t.Fatalf("disallowed fallbacks must not be tried, got %v", hosts)
	}

	// Already canceled caller context must stop immediately.
	hosts = nil
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req3, _ := http.NewRequestWithContext(ctx, "GET", "https://music.163.com/api/test", nil)
	if _, err := tr.RoundTrip(req3); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if len(hosts) != 0 {
		t.Fatalf("canceled request should not dial any host, got %v", hosts)
	}
}

func TestHelperBodyPreservesErrorCause(t *testing.T) {
	p := loadTest(t, `{"id":"cause-test"}`, `
export async function account() {
  throw new TypeError("fetch failed", { cause: new Error("tls handshake timeout") });
}`)
	_, err := p.Account(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	got := err.Error()
	if !strings.Contains(got, "fetch failed") || !strings.Contains(got, "tls handshake timeout") {
		t.Fatalf("error lost cause: %q", got)
	}
}
