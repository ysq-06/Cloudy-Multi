package app

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	v12plugin "netease-music-mygo/internal/plugin"
)

func TestInferRegistryNameGitee(t *testing.T) {
	if got := inferRegistryName(defaultGiteePluginRegistry); got != "Cloudy Multi 官方插件源（Gitee 镜像）" {
		t.Fatalf("unexpected default Gitee registry name: %q", got)
	}
	if got := inferRegistryName("https://gitee.com/alice/my-plugins/raw/main/index.json"); got != "alice/my-plugins" {
		t.Fatalf("unexpected custom Gitee registry name: %q", got)
	}
	if got := inferRegistryName(defaultOfficialPluginRegistry); got != "Cloudy Multi 官方插件源" {
		t.Fatalf("unexpected default GitHub registry name: %q", got)
	}
}

func TestFetchV12RegistriesFallbackOnTimeoutAndDedup(t *testing.T) {
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(600 * time.Millisecond):
			http.Error(w, "slow", http.StatusGatewayTimeout)
		case <-r.Context().Done():
		}
	}))
	defer ghSrv.Close()

	gtSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schemaVersion": 1,
			"name":          "Gitee 镜像源",
			"plugins": []map[string]any{
				{"id": "qq", "name": "QQ 音乐", "version": "1.0.0", "author": "ysq-06"},
				{"id": "qq", "name": "QQ 音乐重复项", "version": "1.0.0", "author": "ysq-06"},
				{"id": "netease", "name": "网易云音乐", "version": "0.1.2", "author": "nya-owo"},
			},
		})
	}))
	defer gtSrv.Close()

	prevGH, prevGT := officialPluginRegistryURL, giteePluginRegistryURL
	prevPT, prevMT := primaryRegistryTimeout, mirrorRegistryTimeout
	officialPluginRegistryURL = ghSrv.URL + "/index.json"
	giteePluginRegistryURL = gtSrv.URL + "/index.json"
	primaryRegistryTimeout = 150 * time.Millisecond
	mirrorRegistryTimeout = 3 * time.Second
	t.Cleanup(func() {
		officialPluginRegistryURL, giteePluginRegistryURL = prevGH, prevGT
		primaryRegistryTimeout, mirrorRegistryTimeout = prevPT, prevMT
	})

	a := newTestApp()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	items, names, usedMirror, errs := a.fetchV12Registries(ctx, []string{officialPluginRegistryURL})
	if !usedMirror {
		t.Fatal("expected usedMirror=true when primary GitHub registry times out")
	}
	if len(errs) != 0 {
		t.Fatalf("expected no errs after successful mirror fallback, got %v", errs)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 deduplicated plugins (qq, netease), got %d: %+v", len(items), items)
	}
	if names[giteePluginRegistryURL] != "Gitee 镜像源" {
		t.Fatalf("expected mirror name recorded, got %+v", names)
	}
	if items[0].RegistryURL != giteePluginRegistryURL || items[0].Entry.ID != "qq" {
		t.Fatalf("unexpected first item: %+v", items[0])
	}
}

func TestInstallV12EntryFallbackOnDownloadFailure(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "qq.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer f.Close()
		zw := zip.NewWriter(f)
		defer zw.Close()
		for name, body := range map[string]string{
			"plugin.json": `{"id":"qq","name":"QQ 音乐","version":"1.0.0","main":"index.js"}`,
			"index.js":    `exports.onEnable = function() {};`,
		} {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	}()
	rawZip, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(rawZip)
	shaHex := hex.EncodeToString(sum[:])

	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "github unreachable", http.StatusBadGateway)
	}))
	defer ghSrv.Close()

	var gtSrv *httptest.Server
	gtSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schemaVersion": 1,
				"name":          "Gitee 镜像源",
				"plugins": []map[string]any{
					{
						"id":          "qq",
						"name":        "QQ 音乐",
						"version":     "1.0.0",
						"author":      "ysq-06",
						"repo":        "https://gitee.com/shuoqi628/cloudy-plugin-qq",
						"downloadUrl": gtSrv.URL + "/dl/qq.zip",
						"sha256":      shaHex,
					},
				},
			})
		case "/dl/qq.zip":
			_, _ = w.Write(rawZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gtSrv.Close()

	prevGH, prevGT := officialPluginRegistryURL, giteePluginRegistryURL
	prevPIT, prevMIT := primaryInstallTimeout, mirrorInstallTimeout
	officialPluginRegistryURL = ghSrv.URL + "/index.json"
	giteePluginRegistryURL = gtSrv.URL + "/index.json"
	primaryInstallTimeout = 500 * time.Millisecond
	mirrorInstallTimeout = 5 * time.Second
	t.Cleanup(func() {
		officialPluginRegistryURL, giteePluginRegistryURL = prevGH, prevGT
		primaryInstallTimeout, mirrorInstallTimeout = prevPIT, prevMIT
	})

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")
	targetRoot, dataDir := a.v12PluginsDir(), a.v12PluginDataDir()

	ghItem := v12RegistryItem{
		RegistryURL: officialPluginRegistryURL,
		Entry: v12plugin.RegistryEntry{
			ID:          "qq",
			Name:        "QQ 音乐",
			Version:     "1.0.0",
			DownloadURL: ghSrv.URL + "/dl/qq.zip",
		},
	}
	m, usedMirror, err := a.installV12EntryWithFallback(context.Background(), ghItem, targetRoot, dataDir)
	if err != nil {
		t.Fatalf("expected fallback install to succeed, got err: %v", err)
	}
	if !usedMirror {
		t.Fatal("expected usedMirror=true after GitHub download failure")
	}
	if m.ID != "qq" || m.Version != "1.0.0" {
		t.Fatalf("unexpected installed manifest: %+v", m)
	}
	if !v12PluginInstalledOnDisk(targetRoot, "qq") {
		t.Fatal("expected qq plugin installed on disk")
	}
}

func TestEnsureV12DependenciesCompanionFallback(t *testing.T) {
	withSources(t)
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "ffmpeg.zip")
	writeTestPluginZip(t, zipPath, `{
		"schemaVersion": 1,
		"apiVersion": "1.3",
		"id": "cloudy.media.ffmpeg",
		"name": "FFmpeg 精简解码组件",
		"version": "1.0.0",
		"author": "ysq-06",
		"main": "index.js",
		"activationEvents": ["onStartup"],
		"permissions": ["ui:commands"]
	}`, "export default { activate() {} };\n")
	rawZip, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusBadGateway)
	}))
	defer failSrv.Close()

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(rawZip)
	}))
	defer okSrv.Close()

	prevPrimary := defaultCompanionPluginURLs[ffmpegCompanionPluginID]
	prevFallback := defaultCompanionPluginFallbackURLs[ffmpegCompanionPluginID]
	prevGH, prevGT := officialPluginRegistryURL, giteePluginRegistryURL
	defaultCompanionPluginURLs[ffmpegCompanionPluginID] = failSrv.URL + "/ffmpeg.zip"
	defaultCompanionPluginFallbackURLs[ffmpegCompanionPluginID] = []string{okSrv.URL + "/ffmpeg.zip"}
	officialPluginRegistryURL = failSrv.URL + "/index.json"
	giteePluginRegistryURL = failSrv.URL + "/gitee-index.json"
	t.Cleanup(func() {
		defaultCompanionPluginURLs[ffmpegCompanionPluginID] = prevPrimary
		defaultCompanionPluginFallbackURLs[ffmpegCompanionPluginID] = prevFallback
		officialPluginRegistryURL, giteePluginRegistryURL = prevGH, prevGT
	})

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")
	mgr := a.ensureV12Manager()
	t.Cleanup(a.stopV12Plugins)

	_, enableIDs := a.ensureV12Dependencies(context.Background(), mgr, v12plugin.Manifest{
		ID: "community.wallpaper-engine",
	}, "")
	if len(enableIDs) != 1 || enableIDs[0] != ffmpegCompanionPluginID {
		t.Fatalf("expected ffmpeg fallback installed, got enableIDs=%v", enableIDs)
	}
	if !v12PluginInstalledOnDisk(a.v12PluginsDir(), ffmpegCompanionPluginID) {
		t.Fatal("expected ffmpeg installed on disk via fallback URL")
	}
}
