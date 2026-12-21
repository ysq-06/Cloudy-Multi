package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

func buildTestPluginZip(t *testing.T, files map[string]string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestEd25519SignatureVerification(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	zipV1, shaV1 := buildTestPluginZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"apiVersion":"1.2","id":"test.sig.plugin","name":"Sig Plugin","version":"1.0.0","main":"index.js"}`,
		"index.js":      `exports.onEnable = function() {};`,
		"marker.txt":    `old-version`,
	})
	zipV2, shaV2 := buildTestPluginZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"apiVersion":"1.2","id":"test.sig.plugin","name":"Sig Plugin","version":"2.0.0","main":"index.js"}`,
		"index.js":      `exports.onEnable = function() {};`,
		"marker.txt":    `new-version`,
	})
	sigV1 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, zipV1))
	badSigV2 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, zipV1)) // signed over wrong bytes

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.zip":
			_, _ = w.Write(zipV1)
		case "/v2.zip":
			_, _ = w.Write(zipV2)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	targetRoot := filepath.Join(t.TempDir(), "plugins")
	dataDir := filepath.Join(t.TempDir(), "data")
	trusted := map[string]ed25519.PublicKey{"test-publisher": pub}

	// 1. Valid Ed25519 signature -> SignatureVerified & SignerID persisted.
	m1, err := InstallRegistryEntry(context.Background(), RegistryInstallOptions{
		RegistryURL:       srv.URL + "/registry.json",
		TargetRoot:        targetRoot,
		DataDir:           dataDir,
		HostVersion:       CurrentHostVersion,
		TrustedPublicKeys: trusted,
		RequireSignature:  true,
	}, RegistryEntry{
		ID:                  "test.sig.plugin",
		Name:                "Sig Plugin",
		Version:             "1.0.0",
		DownloadURL:         srv.URL + "/v1.zip",
		SHA256:              shaV1,
		UnverifiedSignature: sigV1,
	})
	if err != nil {
		t.Fatalf("InstallRegistryEntry v1: %v", err)
	}
	prov := resolveHostProvenance(dataDir, nil, m1)
	if prov.SignatureStatus != SignatureVerified || prov.SignerID != "test-publisher" {
		t.Fatalf("expected SignatureVerified by test-publisher, got %+v", prov)
	}

	// 2. Mismatched Ed25519 signature -> ErrInvalidSignature and existing v1 preserved.
	_, err = InstallRegistryEntry(context.Background(), RegistryInstallOptions{
		RegistryURL:       srv.URL + "/registry.json",
		TargetRoot:        targetRoot,
		DataDir:           dataDir,
		HostVersion:       CurrentHostVersion,
		TrustedPublicKeys: trusted,
		RequireSignature:  true,
	}, RegistryEntry{
		ID:                  "test.sig.plugin",
		Name:                "Sig Plugin",
		Version:             "2.0.0",
		DownloadURL:         srv.URL + "/v2.zip",
		SHA256:              shaV2,
		UnverifiedSignature: badSigV2,
	})
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature, got %v", err)
	}
	marker, err := os.ReadFile(filepath.Join(targetRoot, "test.sig.plugin", "marker.txt"))
	if err != nil || string(marker) != "old-version" {
		t.Fatalf("existing plugin was modified after signature failure: err=%v marker=%q", err, string(marker))
	}

	// 3. RequireSignature without signature -> ErrSignatureRequired.
	_, err = InstallRegistryEntry(context.Background(), RegistryInstallOptions{
		RegistryURL:       srv.URL + "/registry.json",
		TargetRoot:        targetRoot,
		DataDir:           dataDir,
		HostVersion:       CurrentHostVersion,
		TrustedPublicKeys: trusted,
		RequireSignature:  true,
	}, RegistryEntry{
		ID:          "test.sig.plugin",
		Name:        "Sig Plugin",
		Version:     "2.0.0",
		DownloadURL: srv.URL + "/v2.zip",
		SHA256:      shaV2,
	})
	if !errors.Is(err, ErrSignatureRequired) {
		t.Fatalf("expected ErrSignatureRequired, got %v", err)
	}
}

func TestHTTPAbortSignalCancelsInFlightRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(3 * time.Second):
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()

	pluginDir := filepath.Join(t.TempDir(), "abort.test")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), []byte(`{
  "schemaVersion": 1,
  "apiVersion": "1.2",
  "id": "test.abort.http",
  "name": "Abort Test",
  "version": "1.0.0",
  "main": "index.js",
  "activationEvents": ["onStartup"],
  "permissions": ["network:http", "storage:local"],
  "allowedHosts": ["127.0.0.1"]
}`), 0o644); err != nil {
		t.Fatal(err)
	}

	js := fmt.Sprintf(`
exports.onEnable = function() {};
exports.runAbort = async function() {
  var ac = new AbortController();
  cloudy.timers.setTimeout(function() { ac.abort("user cancel"); }, 60);
  try {
    await cloudy.http.request({ url: %q, timeoutMs: 5000, signal: ac.signal });
    return { aborted: false, code: "" };
  } catch (e) {
    return { aborted: !!ac.signal.aborted, code: String((e && e.code) || "") };
  }
};
`, srv.URL+"/slow")
	if err := os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := ParseManifest(filepath.Join(pluginDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(RuntimeOptions{
		Manifest:      m,
		Dir:           pluginDir,
		DataDir:       t.TempDir(),
		AllowLoopback: true,
		CallTimeout:   5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Close()

	start := time.Now()
	val, err := rt.CallExport(context.Background(), "runAbort")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("CallExport runAbort: %v", err)
	}
	resMap, ok := val.(map[string]any)
	if !ok {
		t.Fatalf("unexpected result type %T: %#v", val, val)
	}
	if resMap["aborted"] != true || resMap["code"] != string(ErrCodeAborted) {
		t.Fatalf("expected aborted=true & code=ABORTED, got %#v", resMap)
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("abort took too long (%v); request was not cancelled promptly", elapsed)
	}
}

func TestSourceBridgeSingleflightDeduplicatesConcurrentReads(t *testing.T) {
	pluginDir := filepath.Join(t.TempDir(), "singleflight.test")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), []byte(`{
  "schemaVersion": 1,
  "apiVersion": "1.2",
  "id": "test.singleflight",
  "name": "Singleflight Test",
  "version": "1.0.0",
  "main": "index.js",
  "activationEvents": ["onStartup"],
  "permissions": ["source:register", "storage:local"],
  "contributes": {
    "sources": [{"id": "sfsrc", "name": "SF Source", "label": "SF"}]
  }
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte(`
var searchHits = 0;
var lyricsHits = 0;
exports.onEnable = function(ctx) {
  ctx.subscriptions.push(cloudy.sources.register({ id: "sfsrc", name: "SF Source", label: "SF" }, {
    search: function(query) {
      searchHits++;
      return new Promise(function(resolve) {
        cloudy.timers.setTimeout(function() {
          resolve({ items: [{ id: "1", name: query, artists: ["Tester"] }], total: 1, hasMore: false });
        }, 120);
      });
    },
    getStream: function() { return null; },
    getLyrics: function(tr) {
      lyricsHits++;
      return new Promise(function(resolve) {
        cloudy.timers.setTimeout(function() {
          resolve({ lrc: "[00:00.00]" + tr.name });
        }, 120);
      });
    }
  }));
};
exports.stats = function() {
  return { searchHits: searchHits, lyricsHits: lyricsHits };
};
`), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := ParseManifest(filepath.Join(pluginDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mounted music.Provider
	rt, err := NewRuntime(RuntimeOptions{
		Manifest: m,
		Dir:      pluginDir,
		DataDir:  t.TempDir(),
		RegisterSrc: func(p music.Provider) Disposable {
			mounted = p
			return DisposableFunc(func() {})
		},
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Close()
	if err := rt.CallHook(context.Background(), "onEnable"); err != nil {
		t.Fatalf("onEnable: %v", err)
	}
	paged, ok := mounted.(music.PagedSearchProvider)
	if !ok {
		t.Fatalf("expected PagedSearchProvider")
	}

	const n = 5
	var wg sync.WaitGroup
	errs := make([]error, n)
	counts := make([]int, n)
	for i := 0; i < n; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := context.Background()
			if i == 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 20*time.Millisecond)
				defer cancel()
			}
			res, err := paged.SearchPaged(ctx, "hello", music.KindSong, 20, 0)
			errs[i] = err
			counts[i] = len(res.Items)
		}()
	}
	wg.Wait()

	if !errors.Is(errs[0], context.DeadlineExceeded) {
		t.Fatalf("expected waiter 0 to fail with DeadlineExceeded, got %v", errs[0])
	}
	for i := 1; i < n; i++ {
		if errs[i] != nil || counts[i] != 1 {
			t.Fatalf("waiter %d expected 1 track & nil err, got count=%d err=%v", i, counts[i], errs[i])
		}
	}

	// Same concurrent deduplication for Lyrics
	var lwg sync.WaitGroup
	lerrs := make([]error, n)
	lLines := make([]int, n)
	tr := music.Track{Source: "sfsrc", ID: "track-1", Name: "Song"}
	for i := 0; i < n; i++ {
		i := i
		lwg.Add(1)
		go func() {
			defer lwg.Done()
			ctx := context.Background()
			if i == 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 20*time.Millisecond)
				defer cancel()
			}
			ly, err := mounted.Lyrics(ctx, tr)
			lerrs[i] = err
			if ly != nil {
				lLines[i] = len(ly.Lines)
			}
		}()
	}
	lwg.Wait()
	if !errors.Is(lerrs[0], context.DeadlineExceeded) {
		t.Fatalf("expected lyrics waiter 0 to fail with DeadlineExceeded, got %v", lerrs[0])
	}
	for i := 1; i < n; i++ {
		if lerrs[i] != nil || lLines[i] != 1 {
			t.Fatalf("lyrics waiter %d expected 1 line & nil err, got lines=%d err=%v", i, lLines[i], lerrs[i])
		}
	}

	statsVal, err := rt.CallExport(context.Background(), "stats")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	stats := statsVal.(map[string]any)
	if fmt.Sprint(stats["searchHits"]) != "1" || fmt.Sprint(stats["lyricsHits"]) != "1" {
		t.Fatalf("expected searchHits=1 and lyricsHits=1, got %#v", stats)
	}
}

func TestGitHubRepoInstallAndVersionlessIndex(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkgZip, _ := buildTestPluginZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"apiVersion":"1.2","id":"test.gh.demo","name":"GH Demo","version":"1.2.3","main":"index.js"}`,
		"index.js":      `exports.onEnable = function() {};`,
	})
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, pkgZip))

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			_, _ = w.Write([]byte(`[{"id":"test.gh.demo","name":"GH Demo","repo":"testorg/demo-plugin","description":"no version index entry"}]`))
		case "/repos/testorg/demo-plugin/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.2.3",
				"assets": []map[string]string{
					{"name": "demo-plugin.zip", "browser_download_url": srv.URL + "/dl/demo-plugin.zip"},
					{"name": "cloudy.sig", "browser_download_url": srv.URL + "/dl/cloudy.sig"},
				},
			})
		case "/dl/demo-plugin.zip":
			_, _ = w.Write(pkgZip)
		case "/dl/cloudy.sig":
			_, _ = w.Write([]byte(sig))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevBase := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = prevBase })

	idx, err := FetchRegistry(context.Background(), srv.URL+"/index.json")
	if err != nil {
		t.Fatalf("FetchRegistry bare array: %v", err)
	}
	if len(idx.Plugins) != 1 || idx.Plugins[0].Repo != "testorg/demo-plugin" {
		t.Fatalf("unexpected parsed index: %+v", idx)
	}

	targetRoot := filepath.Join(t.TempDir(), "plugins")
	dataDir := filepath.Join(t.TempDir(), "data")
	trusted := map[string]ed25519.PublicKey{"testorg": pub}

	m, err := InstallRegistryEntry(context.Background(), RegistryInstallOptions{
		RegistryURL:       srv.URL + "/index.json",
		TargetRoot:        targetRoot,
		DataDir:           dataDir,
		HostVersion:       CurrentHostVersion,
		TrustedPublicKeys: trusted,
		RequireSignature:  true,
	}, idx.Plugins[0])
	if err != nil {
		t.Fatalf("InstallRegistryEntry from versionless repo index: %v", err)
	}
	prov := resolveHostProvenance(dataDir, nil, m)
	if prov.SignatureStatus != SignatureVerified || prov.SignerID != "testorg" || prov.Repo != "testorg/demo-plugin" {
		t.Fatalf("unexpected provenance after GitHub index install: %+v", prov)
	}

	// Direct InstallFromGitHubRepo URL
	targetRoot2 := filepath.Join(t.TempDir(), "plugins2")
	dataDir2 := filepath.Join(t.TempDir(), "data2")
	m2, err := InstallFromGitHubRepo(context.Background(), "https://github.com/testorg/demo-plugin.git", RegistryInstallOptions{
		TargetRoot:        targetRoot2,
		DataDir:           dataDir2,
		HostVersion:       CurrentHostVersion,
		TrustedPublicKeys: trusted,
		RequireSignature:  true,
	})
	if err != nil {
		t.Fatalf("InstallFromGitHubRepo: %v", err)
	}
	if m2.ID != "test.gh.demo" || m2.Version != "1.2.3" {
		t.Fatalf("unexpected manifest from direct GitHub install: %+v", m2)
	}
}

type fakeBuiltinNeteaseProvider struct {
	hits atomic.Int32
}

func (f *fakeBuiltinNeteaseProvider) Name() music.Source { return music.Source("netease") }
func (f *fakeBuiltinNeteaseProvider) Search(ctx context.Context, query string, kind music.Kind, limit int) ([]music.Track, error) {
	f.hits.Add(1)
	return []music.Track{{Source: music.Source("netease"), ID: "builtin-1", Name: "Builtin:" + query}}, nil
}
func (f *fakeBuiltinNeteaseProvider) Stream(context.Context, music.Track, music.Quality) (*music.Stream, error) {
	return &music.Stream{URL: "https://builtin.example/1.mp3", Format: "mp3"}, nil
}
func (f *fakeBuiltinNeteaseProvider) Lyrics(context.Context, music.Track) (*music.Lyrics, error) {
	return &music.Lyrics{}, nil
}
func (f *fakeBuiltinNeteaseProvider) Playlists(context.Context) ([]music.Playlist, error) {
	return nil, nil
}
func (f *fakeBuiltinNeteaseProvider) PlaylistTracks(context.Context, music.Playlist) ([]music.Track, error) {
	return nil, nil
}

func TestMyGoCompatPluginAndBuiltinNeteaseDecoupling(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/search"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tracks": []map[string]any{{
					"id":       "plugin-track-42",
					"name":     "PluginTrack:" + r.URL.Query().Get("q"),
					"artists":  []map[string]string{{"id": "a1", "name": "PluginArtist"}},
					"album":    map[string]string{"id": "al1", "name": "PluginAlbum", "imageUrl": "https://img.example/a.jpg"},
					"duration": 210000,
				}},
				"more":  false,
				"total": 1,
			})
		case strings.HasPrefix(r.URL.Path, "/stream"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":     "https://cdn.example/plugin-42.flac",
				"type":    "flac",
				"quality": "lossless",
				"bitRate": 900000,
			})
		case strings.HasPrefix(r.URL.Path, "/lyrics"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"lrc": "[00:01.00]Hello From MyGo Compat",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	pluginsDir := filepath.Join(t.TempDir(), "plugins")
	neteasePluginDir := filepath.Join(pluginsDir, "netease")
	if err := os.MkdirAll(neteasePluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neteasePluginDir, "plugin.json"), []byte(`{
  "id": "netease",
  "name": "网易云音乐 (plugin.json)",
  "version": "1.5.5",
  "main": "index.js",
  "playback": "stream",
  "permissions": { "network": ["127.0.0.1"] }
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	js := fmt.Sprintf(`
const base = %q;
export async function search({ query }) {
  const r = await fetch(base + "/search?q=" + encodeURIComponent(query));
  return await r.json();
}
export async function stream({ id }) {
  const r = await fetch(base + "/stream?id=" + encodeURIComponent(id));
  return await r.json();
}
export async function lyrics({ id }) {
  const r = await fetch(base + "/lyrics?id=" + encodeURIComponent(id));
  return await r.json();
}
export async function playlists() { return []; }
export async function playlist({ id }) { return { id, name: "P", tracks: [] }; }
`, apiSrv.URL)
	if err := os.WriteFile(filepath.Join(neteasePluginDir, "index.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}

	builtin := &fakeBuiltinNeteaseProvider{}
	bridge := multi.New(builtin)
	if !bridge.HasProvider("netease") {
		t.Fatal("expected built-in netease initially mounted")
	}

	// Decouple built-in NetEase
	bridge.SetBuiltinNeteaseEnabled(false)
	if bridge.HasProvider("netease") {
		t.Fatal("expected built-in netease detached after decoupling")
	}

	mgr := NewManager(ManagerConfig{
		HostVersion:   CurrentHostVersion,
		PluginsDir:    pluginsDir,
		DataDir:       t.TempDir(),
		Bridge:        bridge,
		AllowLoopback: true,
		CallTimeout:   5 * time.Second,
	})
	t.Cleanup(mgr.UnloadAll)

	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatalf("ScanAndLoad: %v", err)
	}
	infos := mgr.List()
	if len(infos) != 1 || infos[0].Status != StatusEnabled || infos[0].Manifest.ID != "netease" {
		t.Fatalf("expected enabled netease plugin.json, got %+v", infos)
	}
	if !bridge.HasProvider("netease") {
		t.Fatal("expected bridge to mount plugin netease provider")
	}

	// Re-enabling built-in must NOT clobber the active plugin provider.
	bridge.SetBuiltinNeteaseEnabled(true)

	res, err := bridge.SearchPage("Sakura", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatalf("bridge.SearchPage: %v", err)
	}
	if builtin.hits.Load() != 0 {
		t.Fatalf("expected plugin netease to handle search, but builtin was called %d times", builtin.hits.Load())
	}
	if len(res.Songs) != 1 || res.Songs[0].Name != "PluginTrack:Sakura" {
		t.Fatalf("unexpected search tracks from plugin.json: %+v", res.Songs)
	}

	tr := res.Songs[0]
	st, err := bridge.Stream(context.Background(), tr.ID, "lossless")
	if err != nil || st.URL != "https://cdn.example/plugin-42.flac" || st.Type != "flac" {
		t.Fatalf("unexpected stream from plugin.json: st=%+v err=%v", st, err)
	}
	ly, err := bridge.Lyrics(tr.ID)
	if err != nil || !strings.Contains(ly.LRC, "Hello From MyGo Compat") {
		t.Fatalf("unexpected lyrics from plugin.json: ly=%+v err=%v", ly, err)
	}

	// Disable plugin -> removes plugin netease; SetBuiltinNeteaseEnabled(true) restores built-in.
	if err := mgr.Disable("netease"); err != nil {
		t.Fatalf("Disable netease plugin: %v", err)
	}
	if bridge.HasProvider("netease") {
		t.Fatal("expected netease absent after disabling plugin while decoupled")
	}
	bridge.SetBuiltinNeteaseEnabled(true)
	if !bridge.HasProvider("netease") {
		t.Fatal("expected built-in netease restored after SetBuiltinNeteaseEnabled(true)")
	}
	res2, err := bridge.SearchPage("Sakura2", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatalf("bridge.SearchPage restored builtin: %v", err)
	}
	if builtin.hits.Load() != 1 || len(res2.Songs) != 1 || res2.Songs[0].Name != "Builtin:Sakura2" {
		t.Fatalf("expected restored builtin netease to handle search, hits=%d songs=%+v", builtin.hits.Load(), res2.Songs)
	}
}

func TestMyGoShortIDQualitiesAndClearData(t *testing.T) {
	for _, id := range []string{"qq", "lx"} {
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		raw := fmt.Sprintf(`{
			"id": %q,
			"name": %q,
			"version": "1.0.0",
			"main": "index.js",
			"permissions": {"network": ["api.example.com"]},
			"requestHeaders": [
				{"hosts": ["api.example.com"], "kinds": ["audio"], "headers": {"Referer": "https://audio.example/"}},
				{"hosts": ["api.example.com"], "headers": {"X-All": "yes"}}
			],
			"cloudy": {
				"api": 1,
				"qualities": [
					{"id": "standard", "label": "标准"},
					{"id": "hires", "label": "Hi-Res"}
				]
			}
		}`, id, "Plugin "+id)
		pj := filepath.Join(dir, "plugin.json")
		if err := os.WriteFile(pj, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		_, m, err := ParseMyGoManifest(pj)
		if err != nil {
			t.Fatalf("ParseMyGoManifest(%s): %v", id, err)
		}
		if len(m.Contributes.Sources) != 1 || len(m.Contributes.Sources[0].Qualities) != 2 || m.Contributes.Sources[0].Qualities[1] != "hires" {
			t.Fatalf("unexpected qualities for %s: %+v", id, m.Contributes.Sources)
		}

		dataDir := t.TempDir()
		if _, err := hostProvenancePath(dataDir, id); err != nil {
			t.Fatalf("hostProvenancePath(%s): %v", id, err)
		}
		mgr := NewManager(ManagerConfig{DataDir: dataDir})
		if err := mgr.ClearPluginData(id); err != nil {
			t.Fatalf("ClearPluginData(%s): %v", id, err)
		}
	}

	// Standard manifest.json IDs remain strict (>= 3 chars).
	if err := ValidateManifest(Manifest{SchemaVersion: 1, APIVersion: "1.2", ID: "qq", Name: "QQ", Version: "1.0.0", Main: "index.js"}); err == nil {
		t.Fatal("expected ValidateManifest to keep rejecting 2-char manifest.json id")
	}

	// Ensure mygoHeaderTransport skips image/audio-only rules on fetch requests.
	mr := &MyGoRuntime{
		mg: MyGoManifest{
			RequestHeaders: []MyGoRequestHeaders{
				{Hosts: []string{"api.example.com"}, Kinds: []string{"audio"}, Headers: map[string]string{"X-Audio-Only": "1"}},
				{Hosts: []string{"api.example.com"}, Headers: map[string]string{"X-All": "2"}},
			},
		},
	}
	var seenAudioOnly, seenAll string
	tr := &mygoHeaderTransport{
		mr: mr,
		base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seenAudioOnly = r.Header.Get("X-Audio-Only")
			seenAll = r.Header.Get("X-All")
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: make(http.Header)}, nil
		}),
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.example.com/search", nil)
	if _, err := tr.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	if seenAudioOnly != "" || seenAll != "2" {
		t.Fatalf("unexpected injected headers: audioOnly=%q all=%q", seenAudioOnly, seenAll)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
