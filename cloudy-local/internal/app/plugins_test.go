package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/internal/source/qq"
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
		BundledIDs:  []string{officialMultisourcePluginID},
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
	if err := a.installRegistryEntrySync(context.Background(), srv.URL+"/index.json", idx.Plugins[0]); err != nil {
		t.Fatalf("installRegistryEntrySync failed: %v", err)
	}
	idxInfo := slices.IndexFunc(a.pluginInfos(), func(p plugin.PluginInfo) bool { return p.Manifest.ID == "market.sample" })
	if idxInfo < 0 {
		t.Fatalf("expected market.sample mounted in plugin manager")
	}
	prov := a.pluginInfos()[idxInfo].Provenance
	if prov.Origin != plugin.OriginRemote || prov.RegistryURL != srv.URL+"/index.json" {
		t.Fatalf("expected remote provenance recorded, got %+v", prov)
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

func TestOfficialPluginDisabledByDefaultAndPersistsEnable(t *testing.T) {
	a := newTestApp()
	tmp := t.TempDir()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")

	if !slices.Contains(a.settings.DisabledPlugins, officialMultisourcePluginID) {
		t.Fatalf("expected official plugin in default DisabledPlugins, got %v", a.settings.DisabledPlugins)
	}

	pDir := a.pluginsRootDir()
	if err := plugins.EnsureOfficialPlugins(pDir); err != nil {
		t.Fatalf("EnsureOfficialPlugins: %v", err)
	}
	m := plugin.NewManager(plugin.ManagerConfig{
		HostVersion: plugin.CurrentHostVersion,
		PluginsDir:  pDir,
		DataDir:     a.pluginDataDir(),
		Bridge:      multiBridge,
		BundledIDs:  []string{officialMultisourcePluginID},
		DisabledIDs: slices.Clone(a.settings.DisabledPlugins),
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

	infos := a.pluginInfos()
	idx := slices.IndexFunc(infos, func(p plugin.PluginInfo) bool { return p.Manifest.ID == officialMultisourcePluginID })
	if idx < 0 || infos[idx].Status != plugin.StatusDisabled {
		t.Fatalf("expected official plugin disabled by default, got infos=%+v", infos)
	}
	if len(m.MountedSources()) != 0 {
		t.Fatalf("expected zero mounted plugin sources while official plugin is disabled, got %+v", m.MountedSources())
	}

	// Enable official plugin and verify empty DisabledPlugins persists over default-off on reload.
	a.togglePlugin(officialMultisourcePluginID, true)
	reloaded := loadSettingsFrom(a.settings.path)
	if slices.Contains(reloaded.DisabledPlugins, officialMultisourcePluginID) {
		t.Fatalf("expected official plugin stay enabled after settings reload, got %v", reloaded.DisabledPlugins)
	}
	if len(m.MountedSources()) == 0 {
		t.Fatalf("expected official sources mounted after enabling plugin")
	}
}

func TestPluginsRootDirUsesInstallDirWithFallback(t *testing.T) {
	installDir := filepath.Join(t.TempDir(), "Cloudy-Multi-App")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldExe := executablePath
	executablePath = func() (string, error) {
		return filepath.Join(installDir, "Cloudy-Multi.exe"), nil
	}
	t.Cleanup(func() { executablePath = oldExe })

	a := newTestApp()
	a.settings = defaultSettings()
	// Without a temp settings path, pluginsRootDir uses <installDir>/plugins.
	got := a.pluginsRootDir()
	want := filepath.Join(installDir, "plugins")
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("pluginsRootDir()=%q, want install dir %q", got, want)
	}
	// If executable resolves inside a go-build temp binary dir, it must NOT use that temp exe dir as install dir.
	goBuildBin := filepath.Join(t.TempDir(), "go-build12345", "b001", "cloudy-local.test.exe")
	executablePath = func() (string, error) { return goBuildBin, nil }
	gotFallback := a.pluginsRootDir()
	if filepath.Clean(filepath.Dir(gotFallback)) == filepath.Clean(filepath.Dir(goBuildBin)) {
		t.Fatalf("pluginsRootDir() should skip go-build temp exe dir, got %q", gotFallback)
	}
}

func TestQQQRDialogRendersDualChannelsAndBrowserFallback(t *testing.T) {
	a := newTestApp()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(2, 2, color.Black)
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	oldStart := startQQQRLogin
	startQQQRLogin = func(_ context.Context, ch qq.QRChannel) (*qq.QRSession, error) {
		return &qq.QRSession{
			Channel:      ch,
			ImagePNG:     pngBuf.Bytes(),
			Token:        "tok-" + string(ch),
			PollInterval: 5 * time.Second,
		}, nil
	}
	t.Cleanup(func() { startQQQRLogin = oldStart })

	a.openQQQRLogin(qq.QRChannelQQ)
	tt := ui.NewTester(a.view, 900, 680)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for range 15 {
		tt.Advance(20 * time.Millisecond)
		if a.qqLogin.qr.bmp != nil {
			break
		}
	}
	tt.Frame()

	for _, want := range []string{"QQ 音乐扫码登录", "QQ 扫码", "微信扫码", "请使用手机 QQ 扫描二维码", "使用浏览器 / WebView 登录（备用）"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in QQ QR dialog", want)
		}
	}
	if err := tt.Click("微信扫码"); err != nil {
		t.Fatal(err)
	}
	for range 15 {
		tt.Advance(20 * time.Millisecond)
		if a.qqLogin.qr.channel == qq.QRChannelWeChat && a.qqLogin.qr.session != nil && a.qqLogin.qr.session.Token == "tok-wechat" {
			break
		}
	}
	tt.Frame()
	if !tt.HasText("请使用微信扫描二维码") {
		t.Fatalf("expected prompt to switch to WeChat QR scan instruction")
	}
}

func TestPluginHostBridgeV12EndToEnd(t *testing.T) {
	a := newTestApp()
	tmp := t.TempDir()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")
	a.settings.DisabledPlugins = nil

	multiBridge.SetLocalPlaylistPath(filepath.Join(tmp, "aggregated-playlists.json"))
	t.Cleanup(func() {
		multiBridge.SetLocalPlaylistPath("")
	})

	pDir := a.pluginsRootDir()
	pluginDir := filepath.Join(pDir, "test.v12.host")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"schemaVersion":    1,
		"id":               "test.v12.host",
		"name":             "V1.2 Host E2E",
		"version":          "1.0.0",
		"apiVersion":       "1.2",
		"main":             "index.js",
		"activationEvents": []string{"onStartup"},
		"permissions": []string{
			"storage:local",
			"secrets:local",
			"player:read",
			"player:control",
			"library:read",
			"library:write",
			"ui:notify",
			"ui:navigate",
			"ui:commands",
			"catalog:read",
			"settings:read",
		},
	}
	mBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), mBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	script := `
function step(name, fn) {
  try { return fn(); } catch (e) { throw new Error(name + ": " + (e && e.message ? e.message : e)); }
}
exports.onEnable = function () {
  var info = step("app.getInfo", function () { return cloudy.app.getInfo(); });
  if (!info || info.apiVersion !== "1.2") {
    throw new Error("unexpected apiVersion: " + JSON.stringify(info));
  }
  var snap = step("settings.getSnapshot", function () { return cloudy.settings.getSnapshot(); });
  if (!snap || snap.quality !== "exhigh") {
    throw new Error("unexpected settings snapshot: " + JSON.stringify(snap));
  }
  var srcs = step("catalog.getSources", function () { return cloudy.catalog.getSources(); });
  if (!Array.isArray(srcs) || srcs.length < 3) {
    throw new Error("expected builtin sources");
  }
  step("player.setVolume", function () { cloudy.player.setVolume(0.42); });
  if (Math.abs(step("player.getVolume", function () { return cloudy.player.getVolume(); }) - 0.42) > 0.01) {
    throw new Error("volume mismatch: " + cloudy.player.getVolume());
  }

  var pl = step("library.createLocalPlaylist", function () { return cloudy.library.createLocalPlaylist("V12 插件歌单"); });
  var locals = step("library.getLocalPlaylists", function () { return cloudy.library.getLocalPlaylists(); });
  var foundPl = locals.some(function (it) { return it.idStr === pl.idStr && it.name === "V12 插件歌单"; });
  if (!foundPl) {
    throw new Error("created local playlist missing");
  }
  step("library.deleteLocalPlaylist", function () { cloudy.library.deleteLocalPlaylist(pl.idStr); });

  step("ui.registerCommand", function () {
    cloudy.ui.registerCommand(
      { id: "go-recent", title: "跳转最近播放", description: "测试命令" },
      function () {
        cloudy.ui.navigate({ page: "recent" });
        cloudy.ui.setNowPlaying(true);
        cloudy.ui.toast("命令已执行");
        return "ok";
      }
    );
  });
  step("ui.registerTrackAction", function () {
    cloudy.ui.registerTrackAction(
      { id: "inspect-track", label: "插件检查曲目" },
      function (track) {
        cloudy.storage.set("lastInspected", track.name + "@" + track.source);
        cloudy.ui.toast("已检查：" + track.name);
      }
    );
  });
};
`
	if err := os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	m := plugin.NewManager(plugin.ManagerConfig{
		HostVersion: plugin.CurrentHostVersion,
		PluginsDir:  pDir,
		DataDir:     a.pluginDataDir(),
		Bridge:      multiBridge,
		Host:        a.pluginHostBridge(),
		OnSourcesChanged: func() {
			a.onPluginSourcesChanged()
		},
	})
	a.plugins = m
	t.Cleanup(func() { a.unloadPlugins() })
	if err := m.LoadDir(pluginDir); err != nil {
		t.Fatalf("LoadDir: %v", err)
	}

	cmds := m.Commands()
	if len(cmds) != 1 || cmds[0].FullID != "test.v12.host:go-recent" {
		t.Fatalf("unexpected registered commands: %+v (plugins: %+v)", cmds, m.List())
	}
	if err := m.RunCommand(context.Background(), cmds[0].FullID); err != nil {
		t.Fatalf("RunCommand failed: %v", err)
	}
	if a.route.page != pageRecent {
		t.Fatalf("expected route pageRecent, got %v", a.route.page)
	}
	if !a.nowPlaying {
		t.Fatal("expected nowPlaying to become true")
	}
	if a.toast != "命令已执行" {
		t.Fatalf("unexpected toast: %q", a.toast)
	}

	hasMenuAction := func(groups [][]menuAction, label string) bool {
		for _, grp := range groups {
			for _, act := range grp {
				if act.label == label {
					return true
				}
			}
		}
		return false
	}

	acts := m.TrackActions()
	if len(acts) != 1 || acts[0].FullID != "test.v12.host:inspect-track" {
		t.Fatalf("unexpected registered track actions: %+v", acts)
	}
	tr := netease.Track{ID: 12345, Name: "晴天"}
	if !hasMenuAction(a.songActions(&tr, 0), "插件检查曲目") {
		t.Fatal("expected plugin track action in songActions while enabled")
	}
	if err := m.RunTrackAction(context.Background(), acts[0].FullID, hostTrackFromNetease(tr)); err != nil {
		t.Fatalf("RunTrackAction failed: %v", err)
	}
	if a.toast != "已检查：晴天" {
		t.Fatalf("unexpected track action toast: %q", a.toast)
	}

	if err := m.Disable("test.v12.host"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	if len(m.Commands()) != 0 || len(m.TrackActions()) != 0 {
		t.Fatalf("expected commands and track actions cleared on disable, got %d cmds / %d acts", len(m.Commands()), len(m.TrackActions()))
	}
	if hasMenuAction(a.songActions(&tr, 0), "插件检查曲目") {
		t.Fatal("expected plugin track action removed from songActions after disable")
	}
}

// TestPluginPermissionsPanelAndClearData checks permission/provenance disclosure and plugin data clearing.
func TestPluginPermissionsPanelAndClearData(t *testing.T) {
	a := setupAppWithOfficialPlugins(t)
	ctx := context.Background()
	if err := a.plugins.SetAuthCookie(ctx, "bilibili", "SESSDATA=demo_sess"); err != nil {
		t.Fatalf("SetAuthCookie: %v", err)
	}
	a.refreshAllPluginAuthStatuses()
	if st := a.pluginUI.authStatuses["bilibili"]; !st.LoggedIn {
		t.Fatalf("expected bilibili loggedIn before clearing data, got %+v", st)
	}

	a.settingsView.open = true
	a.settingsView.tab = settingsPlugins
	a.pluginUI.expandedPermsID = officialMultisourcePluginID
	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	for _, want := range []string{"来源与溯源", "随安装包内置", "网络域名白名单", "高风险", "清除数据"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in expanded plugin permissions view, texts=%q", want, tt.Texts())
		}
	}

	a.clearPluginData(officialMultisourcePluginID)
	if st := a.pluginUI.authStatuses["bilibili"]; st.LoggedIn {
		t.Fatalf("expected bilibili credentials cleared after clearPluginData, got %+v", st)
	}
	if !tt.HasText("整体授权") {
		// Re-render once to ensure permission scope disclosure row renders.
		tt.Frame()
		if !tt.HasText("整体授权") {
			t.Fatalf("expected all-or-nothing permission scope notice in UI")
		}
	}

	// Error during ClearPluginData must NOT report success toast.
	a.clearPluginData("INVALID ID WITH SPACES")
	if strings.Contains(a.toast, "已清除插件") {
		t.Fatalf("expected failure toast instead of success toast on invalid ClearPluginData, got %q", a.toast)
	}

	// Verify provenance display avoids trusting forged manifest.kind and marks signature unverified.
	lblFake, descFake := pluginProvenanceSummary(plugin.PluginInfo{
		Manifest:   plugin.Manifest{ID: "fake.id", Kind: "official"},
		Dir:        filepath.Join(t.TempDir(), "fake.id"),
		Provenance: plugin.PluginProvenance{Origin: plugin.OriginLocal, Basis: plugin.ProvenanceBasisPathInferred},
	})
	if !strings.Contains(lblFake, "路径推断") || !strings.Contains(descFake, "kind=official") {
		t.Fatalf("unexpected forged kind summary: %q %q", lblFake, descFake)
	}
	lblRem, descRem := pluginProvenanceSummary(plugin.PluginInfo{
		Manifest: plugin.Manifest{ID: "rem.id"},
		Provenance: plugin.PluginProvenance{
			Origin:              plugin.OriginRemote,
			Basis:               plugin.ProvenanceBasisRegistryRecord,
			RegistryURL:         "https://example.invalid/reg.json",
			SHA256:              "abcdef0123456789abcdef",
			UnverifiedSignature: "ed25519:raw",
			SignatureStatus:     plugin.SignatureUnverified,
		},
	})
	if !strings.Contains(lblRem, "未验签") || !strings.Contains(descRem, "未验证签名数据") {
		t.Fatalf("expected unverified signature disclosure, got %q %q", lblRem, descRem)
	}
}
