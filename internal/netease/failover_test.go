package netease

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestAPIHostFailoverAndStickyRouting(t *testing.T) {
	oldTransport := httpClient.Transport
	oldJar := httpClient.Jar
	oldTimeout := apiFailoverTimeout
	resetPreferredAPIHost()
	t.Cleanup(func() {
		httpClient.Transport = oldTransport
		httpClient.Jar = oldJar
		apiFailoverTimeout = oldTimeout
		resetPreferredAPIHost()
	})

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	// Host-only cookie on music.163.com (like ImportCookie sets) must be forwarded on failover.
	jar.SetCookies(siteURL, []*http.Cookie{{Name: "MUSIC_U", Value: "test-session", Path: "/"}})
	httpClient.Jar = jar

	var seenHosts []string
	var seenCookies []string
	httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seenHosts = append(seenHosts, r.URL.Host)
		seenCookies = append(seenCookies, r.Header.Get("Cookie"))
		if r.URL.Host == "music.163.com" {
			return nil, errors.New("dial tcp 144.7.107.246:443: i/o timeout")
		}
		if r.URL.Host == "interfacepc.music.163.com" {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"code":200,"result":[]}`)),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		}
		return nil, errors.New("unexpected host " + r.URL.Host)
	})

	// 1. Primary fails -> falls back to interfacepc.music.163.com with MUSIC_U cookie.
	if _, err := FeaturedPlaylists(5); err != nil {
		t.Fatalf("expected failover to interfacepc.music.163.com to succeed, got %v", err)
	}
	if len(seenHosts) != 2 || seenHosts[0] != "music.163.com" || seenHosts[1] != "interfacepc.music.163.com" {
		t.Fatalf("unexpected failover host sequence: %v", seenHosts)
	}
	if !strings.Contains(seenCookies[1], "MUSIC_U=test-session") {
		t.Fatalf("expected MUSIC_U forwarded to fallback host, got Cookie=%q", seenCookies[1])
	}

	// 2. Subsequent call uses sticky healthy host directly without hitting music.163.com again.
	seenHosts = nil
	if _, err := FeaturedPlaylists(5); err != nil {
		t.Fatalf("expected sticky failover host to succeed, got %v", err)
	}
	if len(seenHosts) != 1 || seenHosts[0] != "interfacepc.music.163.com" {
		t.Fatalf("expected direct hit on sticky interfacepc host, got %v", seenHosts)
	}

	// 3. Normal healthy primary works directly on music.163.com.
	resetPreferredAPIHost()
	seenHosts = nil
	httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seenHosts = append(seenHosts, r.URL.Host)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"code":200,"result":[]}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})
	if _, err := FeaturedPlaylists(5); err != nil {
		t.Fatalf("expected direct primary pass, got %v", err)
	}
	if len(seenHosts) != 1 || seenHosts[0] != "music.163.com" {
		t.Fatalf("expected direct music.163.com hit, got %v", seenHosts)
	}

	// 4. Caller-canceled context stops immediately without failing over.
	seenHosts = nil
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", apiBase+"/api/test", nil)
	if _, err := doWithFailover(req); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if len(seenHosts) != 0 {
		t.Fatalf("expected 0 requests on canceled context, got %v", seenHosts)
	}
}
