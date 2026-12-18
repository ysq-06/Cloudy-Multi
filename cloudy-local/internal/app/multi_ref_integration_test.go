package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"netease-music-mygo/internal/furigana"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/netproxy"
	v12plugin "netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/source/qq"
	"netease-music-mygo/internal/testmusic"
)

func TestMultiRefAppWiring(t *testing.T) {
	withSources(t)
	tmp := t.TempDir()

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")
	a.settings.ProxyMode = netproxy.ModeDirect
	a.settings.LyricFurigana = true

	// 1. Mount native QQ Music RefSource and verify sources.Of resolves it.
	a.initQQSource()
	src, err := sources.Of(music.Ref{Source: "qq", ID: "001"})
	if err != nil {
		t.Fatalf("sources.Of qq: %v", err)
	}
	if src.Info().ID != "qq" {
		t.Fatalf("unexpected qq source info: %+v", src.Info())
	}

	// 2. Verify proxy setting applies cleanly.
	if err := a.settings.applyProxy(); err != nil {
		t.Fatalf("applyProxy: %v", err)
	}
	if mode, _ := netproxy.Current(); mode != netproxy.ModeDirect {
		t.Fatalf("expected ModeDirect, got %q", mode)
	}
	t.Cleanup(func() {
		_ = netproxy.Apply(netproxy.ModeSystem, "")
	})

	// 3. Verify bundled official multisource API v1.2 plugin is extracted,
	// default-disabled, can be toggled on/off cleanly, and unloads cleanly.
	if err := a.initV12PluginsSync(); err != nil {
		t.Fatalf("initV12PluginsSync: %v", err)
	}
	t.Cleanup(a.stopV12Plugins)

	infos := a.v12Plugins.List()
	var found *v12plugin.PluginInfo
	for i := range infos {
		if infos[i].Manifest.ID == officialMultisourcePluginID {
			found = &infos[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected bundled %s to be discovered, got %+v", officialMultisourcePluginID, infos)
	}
	if found.Status != v12plugin.StatusDisabled {
		t.Fatalf("expected %s default status disabled, got %s", officialMultisourcePluginID, found.Status)
	}
	if found.Provenance.Basis != v12plugin.ProvenanceBasisBundled {
		t.Fatalf("expected bundled provenance, got %+v", found.Provenance)
	}

	a.toggleV12Plugin(officialMultisourcePluginID, true)
	infosAfterEnable := a.v12Plugins.List()
	if len(infosAfterEnable) == 0 || infosAfterEnable[0].Status != v12plugin.StatusEnabled {
		t.Fatalf("expected %s enabled after toggle, got %+v", officialMultisourcePluginID, infosAfterEnable)
	}

	a.toggleV12Plugin(officialMultisourcePluginID, false)
	infosAfterDisable := a.v12Plugins.List()
	if len(infosAfterDisable) == 0 || infosAfterDisable[0].Status != v12plugin.StatusDisabled {
		t.Fatalf("expected %s disabled after toggle off, got %+v", officialMultisourcePluginID, infosAfterDisable)
	}
}

func TestV12HostBridgeOnRefApp(t *testing.T) {
	withSources(t)
	tmp := t.TempDir()

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")
	a.settings.Appearance = "dark"
	a.settings.Quality = "lossless"
	a.settings.LyricFurigana = true
	a.initQQSource()

	pDir := filepath.Join(a.v12PluginsDir(), "test.bridge.v12")
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "manifest.json"), []byte(`{
  "schemaVersion": 1,
  "apiVersion": "1.2",
  "id": "test.bridge.v12",
  "name": "Bridge Probe",
  "version": "1.0.0",
  "main": "index.js",
  "activationEvents": ["onStartup"],
  "permissions": ["settings:read", "catalog:read", "ui:notify"]
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "index.js"), []byte(`
exports.onEnable = function() {
  var snap = cloudy.settings.getSnapshot();
  var srcs = cloudy.catalog.getSources();
  if (!snap || snap.quality !== "lossless" || snap.lyricFurigana !== true) {
    throw new Error("unexpected settings snapshot: " + JSON.stringify(snap));
  }
  var foundQQ = false;
  for (var i = 0; i < srcs.length; i++) {
    if (srcs[i].id === "qq") foundQQ = true;
  }
  if (!foundQQ) {
    throw new Error("expected qq in catalog.getSources()");
  }
  cloudy.ui.toast("bridge-ready:" + srcs.length);
};
`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := a.initV12PluginsSync(); err != nil {
		t.Fatalf("initV12PluginsSync: %v", err)
	}
	t.Cleanup(a.stopV12Plugins)

	var found *v12plugin.PluginInfo
	for _, info := range a.v12Plugins.List() {
		info := info
		if info.Manifest.ID == "test.bridge.v12" {
			found = &info
			break
		}
	}
	if found == nil || found.Status != v12plugin.StatusEnabled {
		t.Fatalf("expected test.bridge.v12 enabled, got %+v", found)
	}
	if a.toast != "bridge-ready:1" {
		t.Fatalf("expected toast bridge-ready:1, got %q", a.toast)
	}
}

func TestFuriganaAndLXRefWiring(t *testing.T) {
	withSources(t)
	tmp := t.TempDir()
	furigana.Init(filepath.Join(tmp, "ipa.dict"))

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")
	a.settings.LXSourceEnabled = true
	a.settings.LXSources = []lx.Entry{
		{
			ID:        "demo-lx",
			Name:      "Demo LX",
			BaseURL:   "https://example.invalid/url",
			Platforms: []string{"netease", "qq"},
			Enabled:   true,
		},
	}

	a.syncLXRefSources()
	src, err := sources.Of(music.Ref{Source: "lx.demo-lx", ID: "123"})
	if err != nil {
		t.Fatalf("expected lx.demo-lx in sources: %v", err)
	}
	if src.Info().Name != "Demo LX" || !src.Can("stream") {
		t.Fatalf("unexpected lx RefSource info/can: %+v", src.Info())
	}

	a.settings.LXSourceEnabled = false
	a.syncLXRefSources()
	if _, err := sources.Of(music.Ref{Source: "lx.demo-lx", ID: "123"}); err == nil {
		t.Fatal("expected lx.demo-lx removed when LXSourceEnabled=false")
	}

	// Ensure QR modal cleanup handles unstarted context cleanly.
	a.v12UI.qqQR.open = true
	a.closeQQQRLogin()
	if a.v12UI.qqQR.open {
		t.Fatal("expected qqQR closed")
	}
	_ = context.Background()
}

type slowDiscoverStub struct {
	music.Discover
	delay time.Duration
}

func (s slowDiscoverStub) Featured(ctx context.Context, limit int) ([]music.Playlist, error) {
	time.Sleep(s.delay)
	return []music.Playlist{{ID: "f1", Name: "Featured"}}, nil
}

func (s slowDiscoverStub) Charts(ctx context.Context) ([]music.Playlist, error) {
	time.Sleep(s.delay)
	return []music.Playlist{{ID: "c1", Name: "Charts"}}, nil
}

func (s slowDiscoverStub) Daily(ctx context.Context) ([]music.Track, error) {
	time.Sleep(s.delay)
	return []music.Track{{ID: "d1", Name: "Daily"}}, nil
}

func (s slowDiscoverStub) Recommended(ctx context.Context) ([]music.Playlist, error) {
	time.Sleep(s.delay)
	return []music.Playlist{{ID: "r1", Name: "Recommended"}}, nil
}

type slowHomeSource struct {
	accountStandIn
	delay time.Duration
}

func (s *slowHomeSource) Ext() *music.Ext {
	ext := testmusic.Ext()
	ext.Discover = slowDiscoverStub{Discover: ext.Discover, delay: s.delay}
	return &ext
}

func TestHomeFetchConcurrentAndV12InstallDir(t *testing.T) {
	withSources(t)
	sources.Set(&slowHomeSource{
		accountStandIn: accountStandIn{Source: testmusic.Source{ID: accountSource}},
		delay:          70 * time.Millisecond,
	})

	start := time.Now()
	reply := fetchHome(true)
	elapsed := time.Since(start)
	if reply.err != nil {
		t.Fatalf("fetchHome err: %v", reply.err)
	}
	if len(reply.featured) != 1 || len(reply.charts) != 1 || len(reply.daily) != 1 || len(reply.rec) != 1 {
		t.Fatalf("unexpected home reply counts: %+v", reply)
	}
	if elapsed >= 200*time.Millisecond {
		t.Fatalf("expected concurrent fetchHome (<200ms), took %v", elapsed)
	}

	// Verify v12PluginsDir() keeps temp test sandboxes isolated, and prefers <exeDir>/plugins otherwise.
	tmp := t.TempDir()
	a := newTestApp()
	a.settings.path = filepath.Join(tmp, "settings.json")
	if got, want := a.v12PluginsDir(), filepath.Join(tmp, "v12-plugins"); got != want {
		t.Fatalf("temp sandbox v12PluginsDir = %q, want %q", got, want)
	}

	installRoot := t.TempDir()
	oldExe := executablePath
	executablePath = func() (string, error) {
		return filepath.Join(installRoot, "Cloudy-Multi.exe"), nil
	}
	t.Cleanup(func() { executablePath = oldExe })

	a.settings.path = filepath.Join(string(filepath.Separator), "non-temp-app-dir", "settings.json")
	if got, want := a.v12PluginsDir(), filepath.Join(installRoot, "plugins"); got != want {
		t.Fatalf("install-dir v12PluginsDir = %q, want %q", got, want)
	}
	if got, want := a.v12PluginDataDir(), filepath.Join(string(filepath.Separator), "non-temp-app-dir", "v12-plugin-data"); got != want {
		t.Fatalf("v12PluginDataDir = %q, want %q", got, want)
	}
}

func TestV11QQLoginUIFlow(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settingsView.open = true
	a.settingsView.tab = settingsAccount

	tt := ui.NewTester(a.view, 1100, 760)
	tt.Advance(time.Second)

	for _, want := range []string{"QQ 音乐", "扫码登录", "浏览器登录（备用）"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in settingsAccount QQ 音乐 group", want)
		}
	}

	a.v12UI.qqQR = qqQRState{
		open:    true,
		gen:     1,
		channel: qq.QRChannelQQ,
		status:  qq.QRWaiting,
	}
	ttQR := ui.NewTester(a.view, 1100, 760)
	ttQR.Advance(time.Second)

	for _, want := range []string{"QQ 音乐扫码登录", "QQ 扫码", "微信扫码", "优先支持手机 QQ 与微信直接扫码", "使用浏览器 / WebView 登录（备用）"} {
		if !ttQR.HasText(want) {
			t.Fatalf("expected %q in qqQRDialog", want)
		}
	}
	if ttQR.HasText("改用手动输入 Cookie") {
		t.Fatal("unexpected manual cookie fallback link in qqQRDialog")
	}
}

func TestQRLoginFixesRegression(t *testing.T) {
	// 1. settingsAccount must stay selected even when NetEase is not installed.
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settingsView.open = true
	a.settingsView.tab = settingsAccount

	tt := ui.NewTester(a.view, 1100, 760)
	tt.Advance(time.Second)
	if a.settingsView.tab != settingsAccount {
		t.Fatalf("settingsAccount bounced to tab %v without netease installed", a.settingsView.tab)
	}
	if !tt.HasText("QQ 音乐") {
		t.Fatal("expected QQ 音乐 group in settingsAccount without netease installed")
	}

	// 2. setQQSession updates settings.QQCookie and qqLoggedIn() immediately.
	a.initQQSource()
	a.setQQSession(qq.Session{
		Cookie:    "uin=123456; qm_keyst=TEST_KEY_999; qqmusic_key=TEST_KEY_999",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if uin, ok := a.qqLoggedIn(); !ok || uin != "123456" {
		t.Fatalf("expected qqLoggedIn=(123456, true), got (%q, %v)", uin, ok)
	}
	if a.settings.QQCookie == "" {
		t.Fatal("expected settings.QQCookie populated")
	}

	// 3. NetEase SignInPrompt with both non-empty QR and Name (code 802) marks scanned.
	code, err := qr.Encode("https://music.163.com/login?codekey=test", qr.M)
	if err != nil {
		t.Fatalf("qr.Encode: %v", err)
	}
	st := &loginState{open: true, gen: 1}
	applySignInPrompt(st, music.SignInPrompt{QR: "https://music.163.com/login?codekey=test"}, code)
	if st.code == nil || st.scanned {
		t.Fatalf("expected QR set and scanned=false initially, got code=%v scanned=%v", st.code != nil, st.scanned)
	}
	applySignInPrompt(st, music.SignInPrompt{
		QR:     "https://music.163.com/login?codekey=test",
		Name:   "测试用户",
		Avatar: "https://example.com/avatar.jpg",
	}, code)
	if !st.scanned || st.scanner != "测试用户" || st.avatar == "" {
		t.Fatalf("expected scanned=true with scanner metadata on code 802 prompt, got %+v", st)
	}
}
