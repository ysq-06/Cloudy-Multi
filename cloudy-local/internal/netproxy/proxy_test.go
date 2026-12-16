package netproxy

import (
	"crypto/x509"
	"net/http"
	"net/url"
	"testing"
)

func TestParseProxyURL(t *testing.T) {
	u, err := ParseProxyURL("127.0.0.1:7890")
	if err != nil || u.String() != "http://127.0.0.1:7890" {
		t.Fatalf("bare host:port -> (%v, %v)", u, err)
	}
	u, err = ParseProxyURL("socks5://127.0.0.1:1080")
	if err != nil || u.Scheme != "socks5" || u.Host != "127.0.0.1:1080" {
		t.Fatalf("socks5 -> (%v, %v)", u, err)
	}
	for _, bad := range []string{"", "   ", "ftp://127.0.0.1:21", "http://"} {
		if _, err := ParseProxyURL(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestApplyAndLoopbackBypass(t *testing.T) {
	t.Cleanup(func() { _ = Apply(ModeSystem, "") })
	tr := RegisterTransport(&http.Transport{})

	if err := Apply(ModeCustom, "127.0.0.1:7890"); err != nil {
		t.Fatalf("Apply custom: %v", err)
	}
	reqRemote, _ := http.NewRequest(http.MethodGet, "https://music.163.com/api", nil)
	got, err := tr.Proxy(reqRemote)
	if err != nil || got == nil || got.String() != "http://127.0.0.1:7890" {
		t.Fatalf("remote proxy = (%v, %v)", got, err)
	}
	for _, localURL := range []string{
		"http://127.0.0.1:18080/api/health",
		"http://localhost:18080/api/health",
		"http://[::1]:18080/api/health",
	} {
		reqLocal, _ := http.NewRequest(http.MethodGet, localURL, nil)
		gotLocal, err := tr.Proxy(reqLocal)
		if err != nil || gotLocal != nil {
			t.Fatalf("loopback %s should bypass proxy, got (%v, %v)", localURL, gotLocal, err)
		}
	}

	if err := Apply(ModeDirect, ""); err != nil {
		t.Fatalf("Apply direct: %v", err)
	}
	gotDirect, err := ProxyFunc(reqRemote)
	if err != nil || gotDirect != nil {
		t.Fatalf("direct should return nil, got (%v, %v)", gotDirect, err)
	}

	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:8888")
	if err := Apply(ModeSystem, ""); err != nil {
		t.Fatalf("Apply system: %v", err)
	}
	gotSys, err := ProxyFunc(reqRemote)
	if err != nil || gotSys == nil || gotSys.String() != (&url.URL{Scheme: "http", Host: "127.0.0.1:8888"}).String() {
		t.Fatalf("system proxy = (%v, %v)", gotSys, err)
	}
}

func TestSetRootCAsPropagatesToRegisteredTransports(t *testing.T) {
	oldDefault := http.DefaultTransport
	oldClientTr := http.DefaultClient.Transport
	t.Cleanup(func() {
		mu.Lock()
		curRootCAs = nil
		mu.Unlock()
		http.DefaultTransport = oldDefault
		http.DefaultClient.Transport = oldClientTr
	})

	pool := x509.NewCertPool()
	existing := RegisterTransport(&http.Transport{})
	SetRootCAs(pool)

	if existing.TLSClientConfig == nil || existing.TLSClientConfig.RootCAs != pool {
		t.Fatalf("existing transport did not receive RootCAs")
	}
	defTr, ok := http.DefaultTransport.(*http.Transport)
	if !ok || defTr.TLSClientConfig == nil || defTr.TLSClientConfig.RootCAs != pool {
		t.Fatalf("default transport did not receive RootCAs")
	}

	later := RegisterTransport(&http.Transport{})
	if later.TLSClientConfig == nil || later.TLSClientConfig.RootCAs != pool {
		t.Fatalf("late-registered transport did not inherit RootCAs")
	}
}
