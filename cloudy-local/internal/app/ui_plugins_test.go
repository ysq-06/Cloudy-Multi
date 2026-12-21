package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/sourceplugin"
)

// A plugin fetched from a link or the add dialog is installed only from the
// dialog that names it: cancelling it lets the proposal go and installs
// nothing.
func TestPluginInstallAsksFirst(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.plugins.installed = map[string]*plugin.Plugin{}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	p := &plugin.Pending{Manifest: plugin.Manifest{ID: "demo", Name: "Demo", Version: "1.2.0",
		Permissions: plugin.Permissions{Network: []string{"example.com"}}}, Release: plugin.Release{Repo: "someone/demo"}}
	a.plugins.pending = p
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("安装插件"); !ok {
		t.Fatal("no dialog asks before installing")
	}
	if _, ok := tt.Find("github.com/someone/demo"); !ok {
		t.Fatal("the dialog does not say where the plugin comes from")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.plugins.pending != nil || a.pluginUI.confirm || len(a.plugins.installed) != 0 {
		t.Fatalf("cancelling left pending %v, confirm %v, installed %d", a.plugins.pending, a.pluginUI.confirm, len(a.plugins.installed))
	}
	// The same proposal is not asked about again.
	tt.Frame()
	if a.pluginUI.confirm {
		t.Fatal("the dialog came back after it was answered")
	}
}

// A search restored without its source leads back to installation in one click.
func TestMissingSearchOpensHome(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.plugins.installed = map[string]*plugin.Plugin{}
	a.route = route{page: pageSearch, query: "test"}
	tt := ui.NewTester(a.view, 1100, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	if err := tt.Click("添加音源"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.route.page != pageHome || !a.noSource() {
		t.Fatal("missing source action did not reach setup")
	}
}

func TestPluginStudioMarketAndSettingsResize(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.plugins.installed = map[string]*plugin.Plugin{}
	// Seed a minimal v1.2 plugin fixture (the bundled multisource plugin was removed).
	fixtureDir := filepath.Join(a.v12PluginsDir(), "example.studio-fixture")
	if err := os.MkdirAll(fixtureDir, 0o755); err != nil {
		t.Fatalf("mkdir fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fixtureDir, "manifest.json"), []byte(`{
		"schemaVersion": 1,
		"apiVersion": "1.2",
		"id": "example.studio-fixture",
		"name": "测试插件",
		"version": "1.0.0",
		"author": "ysq-06",
		"main": "index.js",
		"activationEvents": ["onStartup"],
		"permissions": []
	}`), 0o644); err != nil {
		t.Fatalf("write fixture manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fixtureDir, "index.js"), []byte("export default { activate() {} };\n"), 0o644); err != nil {
		t.Fatalf("write fixture index: %v", err)
	}
	if err := a.initV12PluginsSync(); err != nil {
		t.Fatalf("initV12PluginsSync: %v", err)
	}
	defer a.stopV12Plugins()

	// 1. Settings panel size clamps safely and honors user dimensions.
	dw, dh := a.settingsPanelSize(1280, 800)
	if dw != 940 || dh != 728 {
		t.Fatalf("default settingsPanelSize = (%v, %v), want (940, 728)", dw, dh)
	}
	a.settings.SettingsWidth = 1120
	a.settings.SettingsHeight = 680
	pw, ph := a.settingsPanelSize(1280, 800)
	if pw != 1120 || ph != 680 {
		t.Fatalf("custom settingsPanelSize = (%v, %v), want (1120, 680)", pw, ph)
	}

	// 2. Render master-detail plugin studio and switch sub-tabs + market mode without panic.
	a.settingsView.open = true
	a.settingsView.tab = settingsPlugins
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	if _, ok := tt.Find("+ 添加插件"); !ok {
		t.Fatal("missing plugin studio + 添加插件 button")
	}
	if _, ok := tt.Find("插件市场"); !ok {
		t.Fatal("missing 插件市场 toggle button")
	}
	if err := tt.Click("权限与来源"); err != nil {
		t.Fatalf("click 权限与来源: %v", err)
	}
	settle(tt)
	if err := tt.Click("管理"); err != nil {
		t.Fatalf("click 管理: %v", err)
	}
	settle(tt)
	if err := tt.Click("插件市场"); err != nil {
		t.Fatalf("click 插件市场: %v", err)
	}
	settle(tt)
	if _, ok := tt.Find("全部"); !ok {
		t.Fatal("market tab 全部 not visible")
	}
	if _, ok := tt.Find("扩展"); !ok {
		t.Fatal("market tab 扩展 not visible")
	}
	if _, ok := tt.Find("主题"); !ok {
		t.Fatal("market tab 主题 not visible")
	}
	if a.v12UI.studio.marketTab != 0 {
		t.Fatalf("expected default marketTab=0 (全部), got %d", a.v12UI.studio.marketTab)
	}
	if _, ok := tt.Find("ysq-06 · v1.0.0"); !ok {
		t.Fatal("expected market card to display plugin author ysq-06")
	}
	// Verify registry source name displays and can be renamed.
	if err := tt.Click("源"); err != nil {
		t.Fatalf("click 源: %v", err)
	}
	settle(tt)
	if !tt.HasText("Cloudy Multi 官方插件源") {
		t.Fatal("expected default official plugin source name to be visible")
	}
	a.renameV12Registry(defaultOfficialPluginRegistry, "我的插件源")
	settle(tt)
	if !tt.HasText("我的插件源") {
		t.Fatal("expected renamed plugin source name to be visible")
	}
}
