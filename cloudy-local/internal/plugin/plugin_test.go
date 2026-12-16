package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/multi"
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
