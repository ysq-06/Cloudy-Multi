package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/plugins"
)

func setupAppWithOfficialPlugins(t *testing.T) *app {
	t.Helper()
	a := newTestApp()
	tmp := t.TempDir()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")

	pDir := a.pluginsRootDir()
	if err := plugins.EnsureOfficialPlugins(pDir); err != nil {
		t.Fatalf("EnsureOfficialPlugins: %v", err)
	}
	m := plugin.NewManager(plugin.ManagerConfig{
		HostVersion: plugin.CurrentHostVersion,
		PluginsDir:  pDir,
		DataDir:     a.pluginDataDir(),
		Bridge:      multiBridge,
		OnSourcesChanged: func() {
			a.onPluginSourcesChanged()
		},
	})
	if err := m.ScanAndLoad(); err != nil {
		t.Fatalf("ScanAndLoad: %v", err)
	}
	a.plugins = m
	t.Cleanup(func() {
		a.unloadPlugins()
		multiBridge.SetSearchMode(multi.ModeAll)
	})
	return a
}

func TestSettingsPluginsRendersSourceCardsAndPlugins(t *testing.T) {
	a := setupAppWithOfficialPlugins(t)
	a.settingsView.open = true
	a.settingsView.tab = settingsPlugins

	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	for _, want := range []string{"QQ 音乐", "本地音乐", "酷狗音乐", "波点音乐", "哔哩哔哩音乐", "Cloudy 官方多音源扩展（酷狗 / 波点 / B站）"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q to render on settingsPlugins page", want)
		}
	}
}

func TestActiveSearchSourcesAndTogglePersistence(t *testing.T) {
	a := setupAppWithOfficialPlugins(t)

	songSources := a.activeSearchSources(netease.SearchSongs)
	for _, wantID := range []string{multi.ModeAll, multi.ModeNetease, multi.ModeQQ, "kugou", "bodian", "bilibili"} {
		if !slices.ContainsFunc(songSources, func(o searchSourceOption) bool { return o.value == wantID }) {
			t.Fatalf("expected search source %q in song search tabs: %+v", wantID, songSources)
		}
	}

	artistSources := a.activeSearchSources(netease.SearchArtists)
	if slices.ContainsFunc(artistSources, func(o searchSourceOption) bool { return o.value == "kugou" }) {
		t.Fatalf("did not expect plugin source kugou in artist search tabs: %+v", artistSources)
	}

	// Activate first, pick kugou, then disable and verify cleanup + fallback.
	a.plugins.ActivateByEvent("onSearch")
	a.setSearchSource("kugou")

	a.togglePlugin("cloudy.official.multisource", false)
	if !a.isPluginDisabled("cloudy.official.multisource") {
		t.Fatal("expected disabled state recorded in settings")
	}
	saved := loadSettingsFrom(a.settings.path)
	if !slices.Contains(saved.DisabledPlugins, "cloudy.official.multisource") {
		t.Fatalf("expected DisabledPlugins persisted to disk, got %v", saved.DisabledPlugins)
	}
	if a.settings.SearchSource != multi.ModeAll {
		t.Fatalf("expected SearchSource reset to ModeAll after disabling plugin, got %q", a.settings.SearchSource)
	}
	afterDisable := a.activeSearchSources(netease.SearchSongs)
	for _, removed := range []string{"kugou", "bodian", "bilibili"} {
		if slices.ContainsFunc(afterDisable, func(o searchSourceOption) bool { return o.value == removed }) {
			t.Fatalf("expected %q removed after plugin disable, got %+v", removed, afterDisable)
		}
	}

	a.togglePlugin("cloudy.official.multisource", true)
	if a.isPluginDisabled("cloudy.official.multisource") {
		t.Fatal("expected re-enabled plugin removed from DisabledPlugins")
	}
	afterEnable := a.activeSearchSources(netease.SearchSongs)
	for _, restored := range []string{"kugou", "bodian", "bilibili"} {
		if !slices.ContainsFunc(afterEnable, func(o searchSourceOption) bool { return o.value == restored }) {
			t.Fatalf("expected %q restored after re-enable, got %+v", restored, afterEnable)
		}
	}
}

func TestPluginConfigSchemaUIAndRegistryInstall(t *testing.T) {
	a := setupAppWithOfficialPlugins(t)
	a.settingsView.open = true
	a.settingsView.tab = settingsPlugins
	a.pluginUI.expandedConfigID = "cloudy.official.multisource"

	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	for _, want := range []string{"启用酷狗音乐", "扩展音源默认请求音质", "插件市场与远程订阅"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected configSchema/registry label %q in settingsPlugins UI", want)
		}
	}

	a.savePluginConfigField("cloudy.official.multisource", plugin.ConfigField{
		Key:   "preferredQuality",
		Label: "扩展音源默认请求音质",
		Type:  "select",
	}, "hires")
	saved := loadSettingsFrom(a.settings.path)
	if saved.PluginConfigs["cloudy.official.multisource"]["preferredQuality"] != "hires" {
		t.Fatalf("expected preferredQuality persisted, got %+v", saved.PluginConfigs)
	}

	// Build a minimal ZIP package and serve RegistryIndex over httptest.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw1, _ := zw.Create("manifest.json")
	_, _ = fw1.Write([]byte(`{
		"schemaVersion": 1,
		"apiVersion": "1.1",
		"id": "market.sample",
		"name": "Market Sample Plugin",
		"version": "1.0.0",
		"main": "index.js"
	}`))
	fw2, _ := zw.Create("index.js")
	_, _ = fw2.Write([]byte(`exports.onLoad = function() {};`))
	_ = zw.Close()
	zipBytes := zipBuf.Bytes()
	sum := sha256.Sum256(zipBytes)
	hexSum := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pkg.zip" {
			w.Write(zipBytes)
			return
		}
		json.NewEncoder(w).Encode(plugin.RegistryIndex{
			SchemaVersion: 1,
			Name:          "Test Market",
			Plugins: []plugin.RegistryEntry{{
				ID:          "market.sample",
				Name:        "Market Sample Plugin",
				Version:     "1.0.0",
				DownloadURL: "http://" + r.Host + "/pkg.zip",
				SHA256:      hexSum,
			}},
		})
	}))
	defer srv.Close()

	a.settings.PluginRegistries = []string{srv.URL + "/index.json"}
	a.refreshPluginRegistrySync(context.Background(), a.settings.PluginRegistries)
	idx := a.pluginUI.registryIndices[srv.URL+"/index.json"]
	if idx == nil || len(idx.Plugins) != 1 {
		t.Fatalf("expected fetched registry index, got %+v errs=%v", idx, a.pluginUI.registryErrors)
	}
	if err := a.installRegistryEntrySync(context.Background(), idx.Plugins[0]); err != nil {
		t.Fatalf("installRegistryEntrySync failed: %v", err)
	}
	if !slices.ContainsFunc(a.pluginInfos(), func(p plugin.PluginInfo) bool { return p.Manifest.ID == "market.sample" }) {
		t.Fatalf("expected market.sample mounted in plugin manager")
	}
}

func TestPluginQRLoginDialogRenders(t *testing.T) {
	a := setupAppWithOfficialPlugins(t)
	a.settingsView.open = true
	a.settingsView.tab = settingsPlugins
	a.refreshAllPluginAuthStatuses()

	code, err := qr.Encode("https://example.com/qr-demo", qr.M)
	if err != nil {
		t.Fatal(err)
	}
	a.pluginUI.qr = pluginQRState{
		open:       true,
		gen:        1,
		sourceID:   "kugou",
		sourceName: "酷狗音乐",
		ticket:     "t1",
		code:       code,
		status:     "waiting",
	}

	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	for _, want := range []string{"扫码登录", "酷狗音乐 扫码登录", "没有手机 App？使用 Cookie 登录"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected %q in rendered settings/QR UI", want)
		}
	}
}

func TestPluginDynamicSourceMountOnConfigAndLogin(t *testing.T) {
	a := setupAppWithOfficialPlugins(t)
	ctx := context.Background()

	searchVals := func() []string {
		opts := a.activeSearchSources(netease.SearchSongs)
		out := make([]string, 0, len(opts))
		for _, opt := range opts {
			out = append(out, opt.value)
		}
		return out
	}

	// 1. Default config mounts all three sources in both 音源管理 and search tabs.
	order := a.normalizedSourceOrder()
	vals := searchVals()
	for _, id := range []string{"kugou", "bodian", "bilibili"} {
		if !slices.Contains(order, id) {
			t.Fatalf("expected %q in initial normalizedSourceOrder, got %v", id, order)
		}
		if !slices.Contains(vals, id) {
			t.Fatalf("expected %q in initial activeSearchSources, got %v", id, vals)
		}
	}

	// 2. Disabling Kugou in plugin config unmounts only kugou while plugin remains enabled.
	a.plugins.SetPluginConfig("cloudy.official.multisource", map[string]any{
		"enableKugou": false,
	})
	order = a.normalizedSourceOrder()
	vals = searchVals()
	if slices.Contains(order, "kugou") || slices.Contains(vals, "kugou") {
		t.Fatalf("expected kugou removed after enableKugou=false, order=%v search=%v", order, vals)
	}
	if !slices.Contains(order, "bodian") || !slices.Contains(order, "bilibili") {
		t.Fatalf("expected bodian and bilibili to stay mounted, order=%v", order)
	}
	var pluginStatus plugin.PluginStatus
	for _, info := range a.pluginInfos() {
		if info.Manifest.ID == "cloudy.official.multisource" {
			pluginStatus = info.Status
		}
	}
	if pluginStatus != plugin.StatusEnabled {
		t.Fatalf("expected official multisource plugin to remain StatusEnabled, got %q", pluginStatus)
	}

	// 3. Enabling requireLoginToEnable hides logged-out sources from 音源管理/search while preserving auth/overview card.
	a.plugins.SetPluginConfig("cloudy.official.multisource", map[string]any{
		"requireLoginToEnable": true,
	})
	order = a.normalizedSourceOrder()
	vals = searchVals()
	if slices.Contains(order, "bilibili") || slices.Contains(vals, "bilibili") {
		t.Fatalf("expected logged-out bilibili absent when requireLoginToEnable=true, order=%v search=%v", order, vals)
	}
	if !a.plugins.HasAuth("bilibili") {
		t.Fatalf("expected HasAuth(\"bilibili\") to remain true so user can log in before mounting")
	}
	if !slices.ContainsFunc(a.pluginSourceCards(), func(sc plugin.SourceCardInfo) bool {
		return sc.Source.ID == "bilibili" && sc.PluginStatus == plugin.StatusEnabled
	}) {
		t.Fatalf("expected bilibili card to stay visible in plugin overview cards")
	}

	// 4. Logging in to bilibili mounts it immediately via plugin onAuthChanged -> cloudy.sources.register.
	if err := a.plugins.SetAuthCookie(ctx, "bilibili", "SESSDATA=demo_sess; bili_jct=demo_jct"); err != nil {
		t.Fatalf("SetAuthCookie bilibili: %v", err)
	}
	order = a.normalizedSourceOrder()
	vals = searchVals()
	if !slices.Contains(order, "bilibili") || !slices.Contains(vals, "bilibili") {
		t.Fatalf("expected logged-in bilibili mounted automatically, order=%v search=%v", order, vals)
	}

	// 5. Reordering a mounted plugin source ahead of qq persists in 音源管理.
	reordered := append([]string{"netease", "bilibili"}, slices.DeleteFunc(slices.Clone(order), func(s string) bool {
		return s == "netease" || s == "bilibili"
	})...)
	a.reorderSources(reordered)
	order = a.normalizedSourceOrder()
	biliIdx := slices.Index(order, "bilibili")
	qqIdx := slices.Index(order, "qq")
	if biliIdx < 0 || qqIdx < 0 || biliIdx > qqIdx {
		t.Fatalf("expected bilibili ahead of qq after reorderSources, order=%v", order)
	}

	// 6. Selecting bilibili as SearchSource and then logging out unmounts it and resets SearchSource.
	a.setSearchSource("bilibili")
	if err := a.plugins.LogoutAuth(ctx, "bilibili"); err != nil {
		t.Fatalf("LogoutAuth bilibili: %v", err)
	}
	order = a.normalizedSourceOrder()
	vals = searchVals()
	if slices.Contains(order, "bilibili") || slices.Contains(vals, "bilibili") {
		t.Fatalf("expected bilibili unmounted after LogoutAuth, order=%v search=%v", order, vals)
	}
	if a.settings.SearchSource != multi.ModeAll {
		t.Fatalf("expected SearchSource reset to %q after active source unmount, got %q", multi.ModeAll, a.settings.SearchSource)
	}
}
