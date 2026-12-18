package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/internal/wordlyrics"
)

func writePluginFiles(t *testing.T, root, id string, m Manifest, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), mb, 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Disposing a config subscription used to silence unrelated config and player listeners.
func TestConfigDisposeIsScoped(t *testing.T) {
	m := Manifest{ID: "listeners", Main: "index.js", APIVersion: "1.1", Permissions: []string{PermPlayerRead}}
	dir := writePluginFiles(t, t.TempDir(), m.ID, m, map[string]string{m.Main: `
var seen = '';
var first = cloudy.config.onChange(function() { seen += 'removed'; });
cloudy.config.onChange(function() { seen += 'config'; });
cloudy.player.onTrackChange(function() { seen += 'track'; });
first.dispose();
first.dispose();
exports.seen = function() { return seen; };
`})
	rt, err := NewRuntime(RuntimeOptions{Manifest: m, Dir: dir, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	rt.NotifyConfigChanged()
	rt.NotifyPlayerSnapshot(true, PlayerSnapshot{})
	if got, err := rt.CallExport(context.Background(), "seen"); err != nil || got != "configtrack" {
		t.Fatalf("callbacks = %v, err = %v", got, err)
	}
}

// Runtime shutdown used to unregister a manually disposed source a second time.
func TestSourceCleanupOnce(t *testing.T) {
	m := Manifest{
		ID: "cleanup", Main: "index.js", APIVersion: "1.1",
		Permissions: []string{PermSourceRegister},
		Contributes: Contributions{Sources: []SourceContribution{{ID: "demo"}}},
	}
	dir := writePluginFiles(t, t.TempDir(), m.ID, m, map[string]string{m.Main: `
cloudy.sources.register({id: 'demo'}, {}).dispose();
`})
	var calls atomic.Int32
	rt, err := NewRuntime(RuntimeOptions{Manifest: m, Dir: dir, DataDir: t.TempDir(), RegisterSrc: func(music.Provider) Disposable {
		return DisposableFunc(func() { calls.Add(1) })
	}})
	if err != nil {
		t.Fatal(err)
	}
	before := calls.Load()
	rt.Close()
	if before != 1 || calls.Load() != 1 {
		t.Fatalf("cleanup calls before close = %d, after = %d", before, calls.Load())
	}
}

func TestManifestValidationAndSemVer(t *testing.T) {
	okCases := []struct{ host, req string; want bool }{
		{"1.10.0", ">=1.10.0 <2.0.0", true},
		{"1.9.9", ">=1.10.0 <2.0.0", false},
		{"1.12.3", "^1.10.0", true},
		{"2.0.0", "^1.10.0", false},
		{"1.10.5", "~1.10.0", true},
		{"1.11.0", "~1.10.0", false},
	}
	for _, tc := range okCases {
		got, err := SatisfiesRange(tc.host, tc.req)
		if err != nil || got != tc.want {
			t.Errorf("SatisfiesRange(%q, %q) = (%v, %v), want %v", tc.host, tc.req, got, err, tc.want)
		}
	}

	if err := ValidateManifest(Manifest{SchemaVersion: 1, APIVersion: "1.0", ID: "../bad", Name: "x", Version: "1.0.0", Main: "index.js"}); err == nil {
		t.Fatal("expected invalid id rejection")
	}
	if err := ValidateManifest(Manifest{SchemaVersion: 1, APIVersion: "1.0", ID: "good.id", Name: "x", Version: "1.0.0", Main: "../escape.js"}); err == nil {
		t.Fatal("expected path traversal main rejection")
	}
	if err := ValidateManifest(Manifest{
		SchemaVersion: 1, APIVersion: "1.0", ID: "good.id", Name: "x", Version: "1.0.0", Main: "index.js",
		Contributes: Contributions{Sources: []SourceContribution{{ID: "qq", Name: "Shadow QQ"}}},
	}); err == nil {
		t.Fatal("expected built-in source collision rejection")
	}
}

func TestPluginLifecycleLazyActivationAndDisposableCleanup(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	bridge := multi.New()

	m := Manifest{
		SchemaVersion:    1,
		APIVersion:       "1.0",
		ID:               "test.lifecycle",
		Name:             "Lifecycle Test",
		Version:          "1.0.0",
		Engines:          Engines{Cloudy: ">=1.10.0 <2.0.0"},
		Main:             "index.js",
		ActivationEvents: []string{"onSearch"},
		Permissions:      []string{PermSourceRegister, PermStorageLocal, PermEventsSub},
		Contributes: Contributions{
			Sources: []SourceContribution{{ID: "mocksrc", Name: "Mock Source", Label: "MOCK"}},
		},
	}
	writePluginFiles(t, root, m.ID, m, map[string]string{
		"lib/helper.js": `exports.suffix = function(s) { return s + "!"; };`,
		"index.js": `
var helper = require('./lib/helper.js');
exports.onLoad = function() {
  cloudy.storage.set('stage', 'loaded');
};
exports.onEnable = function(ctx) {
  cloudy.storage.set('stage', 'enabled');
  var t = cloudy.timers.setInterval(function() {}, 100);
  var e = cloudy.events.on('custom:ping', function() {});
  var s = cloudy.sources.register({ id: 'mocksrc', name: 'Mock Source' }, {
    search: function(q) {
      return [{ id: 'm1', name: helper.suffix(q), artists: ['Tester'], durationMs: 120000 }];
    },
    getStream: function(tr) {
      return { url: 'https://cdn.example/' + tr.id + '.mp3', format: 'mp3', quality: 'high', headers: { Referer: 'https://ref.example/' } };
    },
    getLyrics: function() {
      return { lrc: '[00:01.00]hello' };
    }
  });
  ctx.subscriptions.push(t, e, s);
};
exports.onDisable = function() {
  cloudy.storage.set('stage', 'disabled');
};
exports.onUnload = function() {
  cloudy.storage.set('unloaded', true);
};
`,
	})

	mgr := NewManager(ManagerConfig{
		HostVersion: "1.10.0",
		PluginsDir:  root,
		DataDir:     dataDir,
		Bridge:      bridge,
	})
	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatal(err)
	}

	// Lazy activation: before search, plugin stays loaded and mocksrc is not mounted yet.
	list := mgr.List()
	if len(list) != 1 || list[0].Status != StatusLoaded {
		t.Fatalf("expected StatusLoaded before lazy trigger, got %+v", list)
	}
	if slices.Contains(bridge.Sources(), music.Source("mocksrc")) {
		t.Fatal("lazy plugin should not register source before activation event")
	}

	// Search triggers "onSearch" lazy activation transparently!
	res, err := bridge.SearchPage("Track", 1, 10, 0)
	if err != nil {
		t.Fatalf("SearchPage failed: %v", err)
	}
	if len(res.Songs) != 1 || res.Songs[0].Name != "Track!" {
		t.Fatalf("unexpected search songs: %+v", res.Songs)
	}
	if !slices.Contains(bridge.Sources(), music.Source("mocksrc")) {
		t.Fatal("expected mocksrc registered after lazy activation")
	}

	// Stream passes custom headers cleanly through public API.
	st, err := bridge.Stream(context.Background(), res.Songs[0].ID, "exhigh")
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if st.URL != "https://cdn.example/m1.mp3" || st.Headers["Referer"] != "https://ref.example/" {
		t.Fatalf("unexpected stream: %+v", st)
	}

	// Disabling tears down source, subscriptions, and persists onDisable/onUnload hooks.
	if err := mgr.Disable(m.ID); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(bridge.Sources(), music.Source("mocksrc")) {
		t.Fatal("expected mocksrc unregistered upon plugin disable")
	}
	store := newStorage(dataDir, m.ID)
	if store.Get("stage") != "disabled" || store.Get("unloaded") != true {
		t.Fatalf("expected onDisable/onUnload persisted state, got stage=%v unloaded=%v", store.Get("stage"), store.Get("unloaded"))
	}
}

func TestPluginErrorTimeoutAndCircuitBreakerIsolation(t *testing.T) {
	root := t.TempDir()
	bridge := multi.New()

	// Incompatible host version should mark StatusIncompatible without crashing.
	incompat := Manifest{
		SchemaVersion: 1, APIVersion: "1.0", ID: "test.incompat", Name: "Future", Version: "1.0.0",
		Engines: Engines{Cloudy: ">=99.0.0"}, Main: "index.js",
	}
	writePluginFiles(t, root, incompat.ID, incompat, map[string]string{"index.js": `exports.onEnable = function(){};`})

	// Infinite loop + async rejection plugin must be isolated and quarantined after repeated timeouts/crashes.
	hang := Manifest{
		SchemaVersion: 1, APIVersion: "1.0", ID: "test.faulty", Name: "Faulty", Version: "1.0.0",
		Main: "index.js", ActivationEvents: []string{"onStartup"},
		Permissions: []string{PermSourceRegister},
		Contributes: Contributions{Sources: []SourceContribution{{ID: "faultysrc", Name: "Faulty"}}},
	}
	writePluginFiles(t, root, hang.ID, hang, map[string]string{
		"index.js": `
exports.onEnable = function(ctx) {
  ctx.subscriptions.push(cloudy.sources.register({ id: 'faultysrc', name: 'Faulty' }, {
    search: function() { while (true) {} },
    getStream: function() { return Promise.reject(new Error('boom')); }
  }));
};
`,
	})

	mgr := NewManager(ManagerConfig{
		HostVersion: "1.10.0",
		PluginsDir:  root,
		DataDir:     t.TempDir(),
		Bridge:      bridge,
		CallTimeout: 120 * time.Millisecond,
	})
	_ = mgr.ScanAndLoad()
	defer mgr.UnloadAll()

	infoByID := func(id string) PluginInfo {
		for _, p := range mgr.List() {
			if p.Manifest.ID == id {
				return p
			}
		}
		return PluginInfo{}
	}
	if infoByID("test.incompat").Status != StatusIncompatible {
		t.Fatalf("expected StatusIncompatible, got %v", infoByID("test.incompat").Status)
	}
	if infoByID("test.faulty").Status != StatusEnabled {
		t.Fatalf("expected faulty plugin initially enabled, got %+v", infoByID("test.faulty"))
	}

	// Trigger infinite loop 3 times -> interrupted smoothly each time, then quarantined automatically!
	for i := 0; i < quarantineFailureLimit; i++ {
		_, err := bridge.SearchPage("q", 1, 5, 0)
		if err == nil {
			t.Fatalf("attempt %d: expected timeout error from infinite loop", i+1)
		}
	}
	if st := infoByID("test.faulty").Status; st != StatusQuarantined {
		t.Fatalf("expected StatusQuarantined after %d failures, got %v", quarantineFailureLimit, st)
	}
	if slices.Contains(bridge.Sources(), music.Source("faultysrc")) {
		t.Fatal("quarantined plugin source must be unregistered from Bridge")
	}
}

func TestControlledHTTPPermissionsAndWhitelist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	// Missing permission rejected.
	cNoPerm := NewControlledHTTP(Manifest{}, true)
	if _, err := cNoPerm.Do(context.Background(), HTTPRequest{URL: srv.URL}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied, got %v", err)
	}

	// Loopback blocked by default even with network:http when allowLoopback=false.
	cNoLoop := NewControlledHTTP(Manifest{
		Permissions:  []string{PermNetworkHTTP},
		AllowedHosts: []string{"127.0.0.1"},
	}, false)
	if _, err := cNoLoop.Do(context.Background(), HTTPRequest{URL: srv.URL}); !errors.Is(err, ErrHostNotAllowed) {
		t.Fatalf("expected SSRF loopback block, got %v", err)
	}

	// Non-whitelisted host blocked; whitelisted host allowed when allowLoopback=true (unit test mode).
	cBadHost := NewControlledHTTP(Manifest{
		Permissions:  []string{PermNetworkHTTP},
		AllowedHosts: []string{"api.kugou.com"},
	}, true)
	if _, err := cBadHost.Do(context.Background(), HTTPRequest{URL: srv.URL}); !errors.Is(err, ErrHostNotAllowed) {
		t.Fatalf("expected ErrHostNotAllowed, got %v", err)
	}

	cGood := NewControlledHTTP(Manifest{
		Permissions:  []string{PermNetworkHTTP},
		AllowedHosts: []string{"127.0.0.1"},
	}, true)
	resp, err := cGood.Do(context.Background(), HTTPRequest{URL: srv.URL})
	if err != nil || resp.Status != 200 || resp.Body != `{"ok":true}` {
		t.Fatalf("expected 200 OK, got resp=%+v err=%v", resp, err)
	}
}

func TestRegistryInstallSHA256Verification(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mf, _ := zw.Create("manifest.json")
	_, _ = mf.Write([]byte(`{"schemaVersion":1,"apiVersion":"1.0","id":"reg.demo","name":"Reg Demo","version":"1.0.0","main":"index.js"}`))
	jf, _ := zw.Create("index.js")
	_, _ = jf.Write([]byte(`exports.onEnable = function(){};`))
	_ = zw.Close()

	archiveBytes := buf.Bytes()
	sum := sha256.Sum256(archiveBytes)
	hexSum := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pkg.zip" {
			w.Write(archiveBytes)
			return
		}
		json.NewEncoder(w).Encode(RegistryIndex{
			SchemaVersion: 1,
			Name:          "Test Registry",
			Plugins:       []RegistryEntry{{ID: "reg.demo", Name: "Reg Demo", Version: "1.0.0", DownloadURL: "http://" + r.Host + "/pkg.zip", SHA256: hexSum}},
		})
	}))
	defer srv.Close()

	// Allow loopback temporarily in registryHTTPClient via default transport (direct httptest).
	idx, err := FetchRegistry(context.Background(), srv.URL+"/index.json")
	if err != nil || len(idx.Plugins) != 1 || idx.Plugins[0].ID != "reg.demo" {
		t.Fatalf("FetchRegistry got idx=%+v err=%v", idx, err)
	}

	target := t.TempDir()
	// Bad SHA256 rejected cleanly.
	if _, err := InstallFromURL(context.Background(), srv.URL+"/pkg.zip", "deadbeef", target); err == nil {
		t.Fatal("expected sha256 verification failure")
	}

	m, err := InstallFromURL(context.Background(), srv.URL+"/pkg.zip", hexSum, target)
	if err != nil || m.ID != "reg.demo" {
		t.Fatalf("InstallFromURL failed: m=%+v err=%v", m, err)
	}
}

func TestStructuredBusinessErrorsDoNotQuarantine(t *testing.T) {
	pluginsDir := t.TempDir()
	writePluginFiles(t, pluginsDir, "biz.err", Manifest{
		SchemaVersion:    1,
		APIVersion:       "1.1",
		ID:               "biz.err",
		Name:             "Business Error Plugin",
		Version:          "1.0.0",
		Main:             "index.js",
		ActivationEvents: []string{"onStartup"},
		Permissions:      []string{PermSourceRegister},
		Contributes: Contributions{
			Sources: []SourceContribution{{ID: "bizsrc", Name: "BizSrc", Label: "BIZ"}},
		},
	}, map[string]string{
		"index.js": `
var calls = 0;
exports.onEnable = function(ctx) {
  cloudy.sources.register({ id: 'bizsrc', name: 'BizSrc' }, {
    search: function() { return []; },
    getStream: function(tr) {
      calls++;
      if (tr.id === 'rate') throw { code: 'RATE_LIMITED', message: 'slow down', retryAfterMs: 1500 };
      if (tr.id === 'vip') throw Object.assign(new Error('vip only'), { code: 'COPYRIGHT_RESTRICTED' });
      throw new Error('fatal bug without code');
    }
  });
};
`,
	})

	bridge := multi.New()
	mgr := NewManager(ManagerConfig{
		HostVersion: "1.10.0",
		PluginsDir:  pluginsDir,
		DataDir:     t.TempDir(),
		Bridge:      bridge,
	})
	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatal(err)
	}
	defer mgr.UnloadAll()

	providers := bridge.Sources()
	if !slices.Contains(providers, "bizsrc") {
		t.Fatalf("expected bizsrc mounted, got %v", providers)
	}
	var p music.Provider
	// Access via Runtime / isolated provider by calling bridge.Stream via registered track.
	bridge.RememberTracks()
	// Query directly through Manager list & Bridge.SearchPage after adding track? Even cleaner: register via Bridge search or call Stream through track registration.
	_ = p

	// Search wouldn't populate id='rate', so let's register a fake track id via a second method: adjust search to return rate/vip/crash!
	writePluginFiles(t, pluginsDir, "biz.err2", Manifest{
		SchemaVersion:    1,
		APIVersion:       "1.1",
		ID:               "biz.err2",
		Name:             "Biz2",
		Version:          "1.0.0",
		Main:             "index.js",
		ActivationEvents: []string{"onStartup"},
		Permissions:      []string{PermSourceRegister},
		Contributes: Contributions{
			Sources: []SourceContribution{{ID: "biz2", Name: "Biz2", Label: "B2"}},
		},
	}, map[string]string{
		"index.js": `
exports.onEnable = function() {
  cloudy.sources.register({ id: 'biz2', name: 'Biz2' }, {
    search: function() {
      return [
        { id: 'rate', name: 'RateSong', artists: ['A'] },
        { id: 'vip', name: 'VipSong', artists: ['A'] },
        { id: 'crash', name: 'CrashSong', artists: ['A'] }
      ];
    },
    getStream: function(tr) {
      if (tr.id === 'rate') throw { code: 'RATE_LIMITED', message: 'slow down', retryAfterMs: 1500 };
      if (tr.id === 'vip') throw Object.assign(new Error('vip only'), { code: 'COPYRIGHT_RESTRICTED' });
      throw new Error('fatal bug without code');
    }
  });
};
`,
	})
	if err := mgr.LoadDir(filepath.Join(pluginsDir, "biz.err2")); err != nil {
		t.Fatal(err)
	}
	bridge.SetSearchMode("biz2")
	res, err := bridge.SearchPage("RateSong", 1, 10, 0)
	if err != nil || len(res.Songs) != 3 {
		t.Fatalf("search failed: %+v err=%v", res, err)
	}
	var rateID, vipID, crashID int64
	for _, s := range res.Songs {
		switch s.Name {
		case "RateSong":
			rateID = s.ID
		case "VipSong":
			vipID = s.ID
		case "CrashSong":
			crashID = s.ID
		}
	}

	// Repeated RATE_LIMITED & COPYRIGHT_RESTRICTED errors must NOT trip quarantine!
	for range 5 {
		_, err := bridge.Stream(context.Background(), rateID, "standard")
		var pe *PluginError
		if !errors.As(err, &pe) || pe.Code != ErrCodeRateLimited || pe.RetryAfterMs != 1500 {
			t.Fatalf("expected RATE_LIMITED PluginError, got %v", err)
		}
		_, vipErr := bridge.Stream(context.Background(), vipID, "standard")
		if vipErr == nil {
			t.Fatal("expected copyright error")
		}
	}
	for _, info := range mgr.List() {
		if info.Manifest.ID == "biz.err2" && (info.Status != StatusEnabled || info.FailCount != 0) {
			t.Fatalf("business errors should not fail/quarantine plugin, got %+v", info)
		}
	}

	// Genuine uncaught crashes without structured ErrorCode still quarantine after 3 hits.
	for range quarantineFailureLimit {
		_, _ = bridge.Stream(context.Background(), crashID, "standard")
	}
	for _, info := range mgr.List() {
		if info.Manifest.ID == "biz.err2" && info.Status != StatusQuarantined {
			t.Fatalf("expected biz.err2 quarantined after 3 fatal crashes, got %+v", info)
		}
	}
}

func TestControlledHTTPExtensionsAndCancel(t *testing.T) {
	var aborted atomic.Bool
	entered := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cookies":
			w.Header().Add("Set-Cookie", "a=1; Path=/")
			w.Header().Add("Set-Cookie", "b=2; HttpOnly")
			w.Write([]byte("ok"))
		case "/redir":
			w.Header().Set("Location", "https://example.com/dest")
			w.WriteHeader(http.StatusFound)
		case "/bin":
			w.Write([]byte{0x01, 0x02, 0xfe, 0xff})
		case "/slow":
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				aborted.Store(true)
			case <-time.After(5 * time.Second):
			}
		}
	}))
	defer srv.Close()

	m := Manifest{
		SchemaVersion: 1,
		APIVersion:    "1.1",
		ID:            "http.ext",
		Name:          "HTTP Ext",
		Version:       "1.0.0",
		Main:          "index.js",
		Permissions:   []string{PermNetworkHTTP},
		AllowedHosts:  []string{"127.0.0.1"},
	}
	hc := NewControlledHTTP(m, true)

	// 1. Multiple Set-Cookie values preserved.
	resp, err := hc.Do(context.Background(), HTTPRequest{URL: srv.URL + "/cookies"})
	if err != nil || len(resp.Cookies) != 2 || len(resp.RawHeaders["set-cookie"]) != 2 {
		t.Fatalf("expected 2 cookies & rawHeaders, got %+v err=%v", resp, err)
	}

	// 2. followRedirects: false returns 302 directly.
	noFollow := false
	redirResp, err := hc.Do(context.Background(), HTTPRequest{URL: srv.URL + "/redir", FollowRedirects: &noFollow})
	if err != nil || redirResp.Status != http.StatusFound || redirResp.Headers["location"] != "https://example.com/dest" {
		t.Fatalf("expected raw 302 without following, got %+v err=%v", redirResp, err)
	}

	// 3. responseType: "base64" preserves arbitrary bytes cleanly.
	binResp, err := hc.Do(context.Background(), HTTPRequest{URL: srv.URL + "/bin", ResponseType: "base64"})
	if err != nil {
		t.Fatalf("base64 response failed: %v", err)
	}
	decoded, decErr := base64.StdEncoding.DecodeString(binResp.Body)
	if decErr != nil || !bytes.Equal(decoded, []byte{0x01, 0x02, 0xfe, 0xff}) {
		t.Fatalf("unexpected decoded binary payload: %x err=%v", decoded, decErr)
	}

	// 4. Runtime Close() cancels in-flight HTTP call promptly.
	pluginsDir := t.TempDir()
	writePluginFiles(t, pluginsDir, "http.cancel", Manifest{
		SchemaVersion:    1,
		APIVersion:       "1.1",
		ID:               "http.cancel",
		Name:             "Cancel",
		Version:          "1.0.0",
		Main:             "index.js",
		ActivationEvents: []string{"onStartup"},
		Permissions:      []string{PermNetworkHTTP},
		AllowedHosts:     []string{"127.0.0.1"},
	}, map[string]string{
		"index.js": `
exports.startSlow = function() {
  return cloudy.http.request({ url: '` + srv.URL + `/slow', timeoutMs: 10000 });
};
`,
	})
	rt, err := NewRuntime(RuntimeOptions{
		Manifest: Manifest{
			SchemaVersion: 1,
			APIVersion:    "1.1",
			ID:            "http.cancel",
			Name:          "Cancel",
			Version:       "1.0.0",
			Main:          "index.js",
			Permissions:   []string{PermNetworkHTTP},
			AllowedHosts:  []string{"127.0.0.1"},
		},
		Dir:           filepath.Join(pluginsDir, "http.cancel"),
		DataDir:       t.TempDir(),
		HostVersion:   "1.10.0",
		AllowLoopback: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	doneCh := make(chan error, 1)
	go func() {
		_, callErr := rt.CallExport(context.Background(), "startSlow")
		doneCh <- callErr
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for slow HTTP handler entry")
	}
	rt.Close()
	select {
	case callErr := <-doneCh:
		if !errors.Is(callErr, ErrPluginClosed) {
			t.Fatalf("expected ErrPluginClosed, got %v", callErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for CallExport to unblock after Close")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !aborted.Load() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !aborted.Load() {
		t.Fatal("expected Runtime.Close() to cancel in-flight HTTP request")
	}
}

func TestCryptoCacheSecretsAndExtensions(t *testing.T) {
	pluginsDir := t.TempDir()
	dataDir := t.TempDir()
	bridge := multi.New()

	writePluginFiles(t, pluginsDir, "eco.full", Manifest{
		SchemaVersion:    1,
		APIVersion:       "1.1",
		ID:               "eco.full",
		Name:             "Eco Full",
		Version:          "1.0.0",
		Main:             "index.js",
		ActivationEvents: []string{"onStartup"},
		Permissions: []string{
			PermSourceRegister,
			PermSecretsLocal,
			PermLyricsRegister,
			PermImporterRegister,
			PermAuthRegister,
			PermPlayerRead,
		},
		Contributes: Contributions{
			Sources:   []SourceContribution{{ID: "ecosrc", Name: "EcoSrc", Label: "ECO"}},
			Lyrics:    []LyricContribution{{ID: "ecolyr", Name: "EcoLyr"}},
			Importers: []ImporterContribution{{ID: "ecoimp", Name: "EcoImp"}},
		},
	}, map[string]string{
		"index.js": `
var lastPlayedTitle = '';
exports.onEnable = function(ctx) {
  // Crypto checks
  var c1 = cloudy.crypto.aesEncrypt('hello cloudy', '1234567890123456', 'abcdef1234567890', 'cbc');
  if (cloudy.crypto.aesDecrypt(c1, '1234567890123456', 'abcdef1234567890', 'cbc') !== 'hello cloudy') {
    throw new Error('aes cbc mismatch');
  }
  var c2 = cloudy.crypto.aesEncrypt('ecb check', '1234567890123456', '', 'ecb');
  if (cloudy.crypto.aesDecrypt(c2, '1234567890123456', '', 'ecb') !== 'ecb check') {
    throw new Error('aes ecb mismatch');
  }
  if (!cloudy.crypto.hmacSha256('k', 'msg')) throw new Error('hmac empty');
  if (cloudy.crypto.hexDecode(cloudy.crypto.hexEncode('abc')) !== 'abc') throw new Error('hex mismatch');

  // Secrets & TTL Cache checks
  cloudy.secrets.set('token', 'secret-val-123');
  cloudy.cache.set('short', 'v1', 60000);

  // Lyrics provider extension
  cloudy.lyrics.registerProvider({ id: 'ecolyr', name: 'EcoLyr' }, {
    getLyrics: function(song) {
      if (song.name !== 'SampleTrack') return null;
      return {
        lines: [
          {
            atMs: 1000,
            text: 'First word',
            trans: '第一词',
            roma: 'fa su to',
            words: [
              { atMs: 1000, durationMs: 400, text: 'First ' },
              { atMs: 1400, durationMs: 600, text: 'word' }
            ]
          },
          { atMs: 3000, text: 'Second line', trans: '第二行' }
        ]
      };
    }
  });

  // URL importer extension
  cloudy.importers.register({ id: 'ecoimp', name: 'EcoImp' }, {
    canHandle: function(raw) { return raw.indexOf('eco://list/') >= 0; },
    resolve: function(raw) {
      return {
        matched: true,
        source: 'ecosrc',
        sourceLabel: 'EcoSrc',
        playlistId: 'pl99',
        name: 'Eco Playlist',
        tracks: [{ id: 't1', name: 'Imported Track', artists: ['Artist X'], durationMs: 180000 }]
      };
    }
  });

  // Auth adapter extension
  cloudy.auth.register('ecosrc', {
    getStatus: function() {
      var ck = cloudy.secrets.get('cookie') || '';
      return { loggedIn: Boolean(ck), accountName: ck ? 'UserA' : '', supportsCookie: true };
    },
    setCookie: function(raw) { cloudy.secrets.set('cookie', raw); },
    logout: function() { cloudy.secrets.delete('cookie'); }
  });

  // Player read-only listener
  cloudy.player.onTrackChange(function(snap) {
    lastPlayedTitle = snap.title;
  });
};

exports.verifyState = function() {
  return {
    secret: cloudy.secrets.get('token'),
    cached: cloudy.cache.get('short'),
    current: cloudy.player.getCurrentTrack(),
    lastTitle: lastPlayedTitle
  };
};
`,
	})

	mgr := NewManager(ManagerConfig{
		HostVersion: "1.10.0",
		PluginsDir:  pluginsDir,
		DataDir:     dataDir,
		Bridge:      bridge,
	})
	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatal(err)
	}

	// 1. Test Lyrics extension feeding into wordlyrics.Enhance
	enhanced, srcName := wordlyrics.Enhance(context.Background(), wordlyrics.Song{
		Name:   "SampleTrack",
		Length: 10 * time.Second,
	}, wordlyrics.Options{
		Priority:      wordlyrics.PriorityBilingualWord,
		AutoBilingual: true,
	})
	if srcName != "EcoLyr" || len(enhanced) != 2 || !enhanced[0].Timed || enhanced[0].Roman != "fa su to" {
		t.Fatalf("expected external lyric provider in Enhance, src=%q lines=%+v", srcName, enhanced)
	}
	_ = lyrics.Line{}

	// 2. Test URL importer integration
	impRes, err := bridge.ResolvePlaylistLink(context.Background(), "eco://list/99")
	if err != nil || impRes.Name != "Eco Playlist" || len(impRes.Tracks) != 1 || impRes.Tracks[0].Name != "Imported Track" {
		t.Fatalf("expected plugin importer result, got %+v err=%v", impRes, err)
	}

	// 3. Test Auth status -> setCookie -> status -> logout
	if !mgr.HasAuth("ecosrc") {
		t.Fatal("expected ecosrc auth registered")
	}
	if err := mgr.SetAuthCookie(context.Background(), "ecosrc", "SESS=abc"); err != nil {
		t.Fatal(err)
	}
	st, err := mgr.AuthStatus(context.Background(), "ecosrc")
	if err != nil || !st.LoggedIn || st.AccountName != "UserA" {
		t.Fatalf("unexpected auth status: %+v err=%v", st, err)
	}

	// 4. Test PlayerSnapshot notification + secrets persistence across reload
	mgr.UpdatePlayerSnapshot(PlayerSnapshot{TrackID: 42, Title: "晴天", Artist: "Jay", Playing: true})
	time.Sleep(50 * time.Millisecond)

	mgr.mu.RLock()
	rt := mgr.plugins["eco.full"].rt
	mgr.mu.RUnlock()
	stVal, err := rt.CallExport(context.Background(), "verifyState")
	if err != nil {
		t.Fatal(err)
	}
	stMap := stVal.(map[string]any)
	if stMap["secret"] != "secret-val-123" || stMap["cached"] != "v1" || stMap["lastTitle"] != "晴天" {
		t.Fatalf("unexpected runtime extension state: %+v", stMap)
	}

	// Unload & verify cleanup
	mgr.UnloadAll()
	if _, err := bridge.ResolvePlaylistLink(context.Background(), "eco://list/99"); err == nil {
		t.Fatal("expected plugin importer disposed after UnloadAll")
	}
}

func TestMemoryCacheTTLExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	c := newMemoryCache()
	c.now = func() time.Time { return now }
	c.Set("k", "val", 5000)
	if v, ok := c.Get("k"); !ok || v != "val" {
		t.Fatalf("expected cache hit before TTL, got %v %v", v, ok)
	}
	now = now.Add(6 * time.Second)
	if _, ok := c.Get("k"); ok {
		t.Fatal("expected cache miss after TTL expiry")
	}
}
