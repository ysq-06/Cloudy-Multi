package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestServer(t *testing.T) (*coreState, *httptest.Server, string, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := newCoreState(dir)
	if err != nil {
		t.Fatalf("newCoreState: %v", err)
	}
	const token = "test-mobile-token"
	srv := httptest.NewServer(s.handler(token))
	t.Cleanup(srv.Close)
	return s, srv, dir, token
}

func doReq(t *testing.T, srv *httptest.Server, method, path, token string, body any) *http.Response {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if token != "" {
		req.Header.Set("X-Auth-Token", token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do %s %s: %v", method, path, err)
	}
	return resp
}

// Both mobile import forms merge into the same downloadable JSON playlist.
func TestMobilePlaylistTransfer(t *testing.T) {
	_, srv, _, token := newTestServer(t)
	const raw = `{"playlists":[{"name":"Mix","entries":[{"track":{"id":123,"name":"Song"}}]}]}`
	for i, body := range []any{json.RawMessage(raw), object{"content": raw}} {
		resp := doReq(t, srv, "POST", "/api/local-playlists/import", token, body)
		defer resp.Body.Close()
		var got struct {
			ImportedPlaylists, ImportedTracks int
			Playlists                         []object
		}
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || resp.StatusCode != 200 || got.ImportedPlaylists != 1 || got.ImportedTracks != 1-i || len(got.Playlists) == 0 {
			t.Fatalf("import %d: %d %+v %v", i, resp.StatusCode, got, err)
		}
	}
	resp := doReq(t, srv, "GET", "/api/local-playlists/export", token, nil)
	defer resp.Body.Close()
	var file struct {
		Playlists []struct {
			Name    string
			Entries []object
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&file); err != nil || resp.Header.Get("Content-Disposition") != "attachment; filename=cloudy-aggregated-playlists.json" {
		t.Fatalf("export: %v %v", resp.Header, err)
	}
	for _, pl := range file.Playlists {
		if pl.Name == "Mix" && len(pl.Entries) == 1 {
			return
		}
	}
	t.Fatalf("missing imported song: %+v", file)
}

func TestMobileCoreAuthAndHealth(t *testing.T) {
	_, srv, _, token := newTestServer(t)

	// Missing token -> 401
	resp := doReq(t, srv, http.MethodGet, "/api/health", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", resp.StatusCode)
	}

	// Wrong token -> 401
	resp = doReq(t, srv, http.MethodGet, "/api/health", "wrong-token", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", resp.StatusCode)
	}

	// Valid token -> 200 ok + version
	resp = doReq(t, srv, http.MethodGet, "/api/health", token, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if payload["ok"] != true || payload["version"] != version {
		t.Fatalf("unexpected health payload: %#v", payload)
	}
}

func TestMobileCoreSettingsPersistenceAndBakRecovery(t *testing.T) {
	_, srv, dir, token := newTestServer(t)

	// First PUT creates settings.json
	first := mobileSettings{
		Quality:             "lossless",
		QQQuality:           "lossless",
		SearchSource:        "qq",
		CrossSourceFallback: false,
		DimVIPTracks:        false,
		LXSourceEnabled:     true,
		LXManualHealthCheck: true,
		LXQualityBestMatch:  true,
		LXMirrorURL:         "https://ghfast.top/",
	}
	resp := doReq(t, srv, http.MethodPut, "/api/settings", token, first)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first PUT settings status = %d, want 200", resp.StatusCode)
	}

	// Second PUT rotates valid settings.json into settings.json.bak
	second := first
	second.Quality = "hires"
	second.SearchSource = "all"
	resp = doReq(t, srv, http.MethodPut, "/api/settings", token, second)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second PUT settings status = %d, want 200", resp.StatusCode)
	}

	// Reload from clean disk state
	reloaded, err := newCoreState(dir)
	if err != nil {
		t.Fatalf("reload newCoreState: %v", err)
	}
	if reloaded.snapshot().Quality != "hires" {
		t.Fatalf("reloaded quality = %q, want hires", reloaded.snapshot().Quality)
	}

	// Corrupt primary settings.json -> should recover from settings.json.bak (which had Quality=lossless)
	settingsPath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte("{corrupted json"), 0o600); err != nil {
		t.Fatalf("corrupt settings.json: %v", err)
	}
	recovered, err := newCoreState(dir)
	if err != nil {
		t.Fatalf("newCoreState after corruption: %v", err)
	}
	if recovered.snapshot().Quality != "lossless" {
		t.Fatalf("recovered quality = %q, want lossless from .bak", recovered.snapshot().Quality)
	}
}

func TestMobileCoreLocalPlaylistsLXMirrorsAuthAndRouting(t *testing.T) {
	_, srv, _, token := newTestServer(t)

	// Local playlists includes default 聚合收藏
	resp := doReq(t, srv, http.MethodGet, "/api/local-playlists", token, nil)
	var pls struct {
		Playlists []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"playlists"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pls); err != nil {
		resp.Body.Close()
		t.Fatalf("decode local-playlists: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(pls.Playlists) == 0 || pls.Playlists[0].Name != "聚合收藏" {
		t.Fatalf("unexpected local playlists: status=%d %#v", resp.StatusCode, pls.Playlists)
	}

	// LX sources returns 6 mirrors
	resp = doReq(t, srv, http.MethodGet, "/api/lx/sources", token, nil)
	var lxResp struct {
		SourceOrder []string `json:"sourceOrder"`
		Mirrors     []any    `json:"mirrors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&lxResp); err != nil {
		resp.Body.Close()
		t.Fatalf("decode lx/sources: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(lxResp.Mirrors) != 6 || len(lxResp.SourceOrder) == 0 {
		t.Fatalf("unexpected lx/sources: status=%d mirrors=%d order=%v", resp.StatusCode, len(lxResp.Mirrors), lxResp.SourceOrder)
	}

	// Auth status returns expected fields
	resp = doReq(t, srv, http.MethodGet, "/api/auth/status", token, nil)
	var auth map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&auth); err != nil {
		resp.Body.Close()
		t.Fatalf("decode auth/status: %v", err)
	}
	resp.Body.Close()
	if _, ok := auth["neteaseSignedIn"]; !ok {
		t.Fatalf("missing neteaseSignedIn in auth/status: %#v", auth)
	}
	if _, ok := auth["qqSignedIn"]; !ok {
		t.Fatalf("missing qqSignedIn in auth/status: %#v", auth)
	}

	// Routing 404 / 405
	resp = doReq(t, srv, http.MethodGet, "/api/does-not-exist", token, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown path status = %d, want 404", resp.StatusCode)
	}

	resp = doReq(t, srv, http.MethodDelete, "/api/health", token, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d, want 405", resp.StatusCode)
	}
}

func TestParseDNSServers(t *testing.T) {
	got := parseDNSServers("172.16.206.116, 223.5.5.5:53, [2001:4860:4860::8888], 172.16.206.116")
	want := []string{
		"172.16.206.116:53",
		"223.5.5.5:53",
		"[2001:4860:4860::8888]:53",
		"119.29.29.29:53",
		"8.8.8.8:53",
	}
	if len(got) != len(want) {
		t.Fatalf("parseDNSServers len = %d (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parseDNSServers[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if r := buildDNSResolver(""); r == nil || !r.PreferGo || r.Dial == nil {
		t.Fatalf("buildDNSResolver returned invalid resolver: %#v", r)
	}
}

func TestLoadCertPoolFromAndroidDir(t *testing.T) {
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Cloudy Test Root"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(filepath.Join(dir, "test-ca.0"), pemBytes, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	pool := loadCertPoolFromPaths(filepath.Join(dir, "missing"), dir)
	if pool == nil {
		t.Fatal("expected non-nil CertPool when directory contains valid PEM cert")
	}
}
