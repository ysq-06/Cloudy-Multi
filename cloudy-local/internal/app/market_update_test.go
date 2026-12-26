package app

import (
	"context"
	"github.com/egoist/mygo/ui"
	"net/http"
	"net/http/httptest"
	v12plugin "netease-music-mygo/internal/plugin"
	plugin "netease-music-mygo/internal/sourceplugin"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// A repo-only listing must support updates without treating same or older releases as updates.
func TestMarketWallpaperUpdate(t *testing.T) {
	const id = "community.wallpaper-engine"
	a := newTestApp()
	entries := []v12RegistryItem{{Entry: v12plugin.RegistryEntry{ID: id, Repo: "ysq-06/cloudy-plugin-wallpaper-engine"}}, {Entry: v12plugin.RegistryEntry{ID: "other", Repo: "other/repo"}}}
	if n := resolveMarketVersions(context.Background(), entries, map[string]bool{id: true}, func(ctx context.Context, e v12plugin.RegistryEntry) (string, error) {
		if e.ID != id {
			t.Errorf("unexpected release lookup: %s", e.ID)
		}
		return "v1.4.0", nil
	}); n != 0 {
		t.Fatal(n)
	}
	a.v12UI.regEntries = entries
	u, ok := a.marketUpdate(id, "1.2.2")
	if !ok || u.Entry.Version != "1.4.0" || u.Entry.Repo != entries[0].Entry.Repo {
		t.Fatalf("missing release: %+v", u)
	}
	for _, version := range []string{"1.4.0", "1.10.0", "v2.0.0"} {
		if _, ok := a.marketUpdate(id, version); ok {
			t.Errorf("downgrade from %s", version)
		}
	}
	entries[0].Entry.Revoked = true
	if _, ok := a.marketUpdate(id, "1.2.2"); ok {
		t.Fatal("revoked release offered")
	}
}

// Selecting a known update opens the matching management tab for explicit installation.
func TestMarketUpdateOpensManagement(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.plugins.installed = map[string]*plugin.Plugin{}
	const id = "community.wallpaper-engine"
	dir := filepath.Join(a.v12PluginsDir(), id)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"manifest.json": `{"schemaVersion":1,"apiVersion":"1.3","id":"community.wallpaper-engine","name":"WallpaperTest","version":"1.2.2","main":"index.js"}`,
		"index.js":      "exports.onEnable=function(){}",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.initV12PluginsSync(); err != nil {
		t.Fatal(err)
	}
	defer a.stopV12Plugins()
	a.v12UI.regEntries = []v12RegistryItem{{Entry: v12plugin.RegistryEntry{ID: id, Version: "1.4.0"}}}
	a.settingsView.open = true
	a.settingsView.tab = settingsPlugins
	st := &a.v12UI.studio
	st.marketMode = true
	st.marketTab = 4
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	if _, ok := tt.Find("刷新"); !ok {
		t.Fatal("missing market refresh")
	}
	if err := tt.Click("WallpaperTest"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if st.marketMode || st.selectedKey != "v12:"+id || st.detailTab != 2 || a.v12UI.regInstalling != "" {
		t.Fatalf("wrong update target %s tab %d", st.selectedKey, st.detailTab)
	}
	if _, ok := tt.Find("更新到 1.4.0"); !ok {
		t.Fatal("missing update action")
	}
	if err := tt.Click("卸载插件"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if _, ok := tt.Find("确认卸载"); !ok {
		t.Fatal("missing confirmation")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if st.confirmRemove != "" {
		t.Fatal("cancel failed")
	}
	data := filepath.Join(a.v12PluginDataDir(), id)
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.v12Plugins.Uninstall(id); err != nil {
		t.Fatal(err)
	}
	if err := a.v12Plugins.ScanAndLoad(); err != nil {
		t.Fatal(err)
	}
	if len(a.v12Plugins.List()) != 0 {
		t.Fatal("uninstalled plugin returned")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("package remains")
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatal("data removed")
	}
}

func TestMarketFastMirrorDoesNotMaskRelease(t *testing.T) {
	serve := func(version string, delay time.Duration) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(delay)
			_, _ = w.Write([]byte(`{"schemaVersion":1,"plugins":[{"id":"community.wallpaper-engine","name":"Wallpaper","version":"` + version + `"}]}`))
		}))
	}
	primary := serve("1.4.0", 50*time.Millisecond)
	defer primary.Close()
	mirror := serve("1.2.2", 0)
	defer mirror.Close()
	_, idx, fallback, errs := fetchOfficialRegistryFast(t.Context(), primary.URL, mirror.URL)
	if fallback || idx == nil || len(idx.Plugins) != 1 || idx.Plugins[0].Version != "1.4.0" {
		t.Fatal(fallback, errs)
	}
}

func TestMarketLiveWallpaper(t *testing.T) {
	if os.Getenv("CLOUDY_CHECK_WALLPAPER") != "1" {
		t.Skip("opt-in public release download")
	}
	a := newTestApp()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	const id = "community.wallpaper-engine"
	entries, _, mirror, errs := a.fetchV12Registries(ctx, []string{officialPluginRegistryURL})
	if mirror || len(errs) > 0 {
		t.Fatal("primary unavailable", mirror, errs)
	}
	if resolveMarketVersions(ctx, entries, map[string]bool{id: true}, latestMarketTag) != 0 {
		t.Fatal("release lookup failed")
	}
	a.v12UI.regEntries = entries
	item, ok := a.marketUpdate(id, "1.2.2")
	if !ok {
		t.Fatal("no update")
	}
	root := t.TempDir()
	dir := filepath.Join(root, id)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"id":"community.wallpaper-engine","version":"1.2.2"}`), 0600); err != nil {
		t.Fatal(err)
	}
	m, _, err := a.installV12EntryWithFallback(ctx, item, root, t.TempDir())
	if err != nil || m.ID != id || m.Version != item.Entry.Version {
		t.Fatalf("install %s: %v", item.Entry.Version, err)
	}
	t.Log("updated 1.2.2 to", m.Version)
}

func TestMarketUninstallScope(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	const id = "community.wallpaper-engine"
	path := filepath.Join(outside, "manifest.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"apiVersion":"1.3","id":"community.wallpaper-engine","name":"wall","version":"1.4.0","main":"index.js"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "index.js"), []byte("exports.onEnable=function(){}"), 0600); err != nil {
		t.Fatal(err)
	}
	m := v12plugin.NewManager(v12plugin.ManagerConfig{PluginsDir: root, DataDir: t.TempDir(), DisabledIDs: []string{id}})
	if err := m.LoadDir(outside); err != nil {
		t.Fatal(err)
	}
	if err := m.Uninstall(id); err == nil {
		t.Fatal("removed external directory")
	}
	if _, err := os.Stat(path); err != nil || len(m.List()) != 1 {
		t.Fatal("out of scope package changed")
	}
}

func TestMarketRetry502(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "gateway", 502)
			return
		}
		_, _ = w.Write([]byte(`[{"id":"community.wallpaper-engine","version":"1.4.0"}]`))
	}))
	defer srv.Close()
	idx, err := v12plugin.FetchRegistry(t.Context(), srv.URL)
	if err != nil || hits.Load() != 2 || len(idx.Plugins) != 1 {
		t.Fatal(err, hits.Load())
	}
}

func TestMarketLiveGitee(t *testing.T) {
	if os.Getenv("CLOUDY_CHECK_WALLPAPER") != "1" {
		t.Skip("opt-in mirror test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	for _, fetch := range []func(context.Context) (*v12plugin.RegistryIndex, error){
		func(ctx context.Context) (*v12plugin.RegistryIndex, error) {
			return v12plugin.FetchRegistry(ctx, defaultGiteePluginRegistry)
		},
		v12plugin.FetchGiteeMirrorIndex,
	} {
		idx, err := fetch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, entry := range idx.Plugins {
			if entry.ID != "community.wallpaper-engine" {
				continue
			}
			found = true
			a := newTestApp()
			a.v12UI.regEntries = []v12RegistryItem{{RegistryURL: defaultGiteePluginRegistry, Entry: entry}}
			update, ok := a.marketUpdate(entry.ID, "1.2.2")
			if !ok {
				t.Fatal("missing mirror update")
			}
			m, _, err := a.installV12EntryWithFallback(ctx, update, t.TempDir(), t.TempDir())
			if err != nil || m.Version != entry.Version {
				t.Fatal("mirror install", err)
			}
			t.Log("verified Gitee install", m.Version)
		}
		if !found {
			t.Fatal("missing wallpaper entry")
		}
	}
}

func TestMarketParallelRegistryOrder(t *testing.T) {
	second := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/first" {
			select {
			case <-second:
			case <-r.Context().Done():
				return
			}
		} else {
			close(second)
		}
		_, _ = w.Write([]byte(`{"schemaVersion":1,"plugins":[{"id":"same","name":"Test","version":"1.0.0"}]}`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	urls := []string{srv.URL + "/first", srv.URL + "/second"}
	items, _, _, errs := newTestApp().fetchV12Registries(ctx, urls)
	if len(errs) != 0 || len(items) != 1 || items[0].RegistryURL != urls[0] {
		t.Fatal(items, errs)
	}
}
