package app

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/sourceplugin"
)

// A listener of 1.x, with no source, is offered the NetEase plugin once;
// a new listener, or one with NetEase installed, is not.
func TestNetEaseOfferedOnce(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.plugins.installed = map[string]*plugin.Plugin{}
	a.offerNetEase()
	if a.pluginUI.offer {
		t.Fatal("a new listener was offered NetEase")
	}
	a.settings.loaded = true
	a.offerNetEase()
	if !a.pluginUI.offer || !a.settings.NetEaseOffered {
		t.Fatal("the listener of 1.x was not offered NetEase")
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("网易云音乐改为插件"); !ok {
		t.Fatal("no dialog says where NetEase went")
	}
	if err := tt.Click("以后再说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pluginUI.offer {
		t.Fatal("以后再说 left the dialog open")
	}
	a.offerNetEase()
	if a.pluginUI.offer {
		t.Fatal("offered twice")
	}

	b := newTestApp()
	b.settings = defaultSettings()
	b.settings.loaded = true
	b.plugins.installed = map[string]*plugin.Plugin{}
	withSources(t, &accountStandIn{})
	b.offerNetEase()
	if b.pluginUI.offer {
		t.Fatal("offered NetEase with NetEase installed")
	}
}

// Without a source the home page offers the NetEase plugin. One click
// fetches it; only the official NetEase plugin installs without asking,
// anything else goes to the dialog that names it.
func TestAddSourceHome(t *testing.T) {
	withSources(t)
	fetched := make(chan struct{}, 1)
	old := fetchNetEase
	fetchNetEase = func(string) (*plugin.Pending, error) { fetched <- struct{}{}; return nil, errors.New("offline") }
	t.Cleanup(func() { fetchNetEase = old })
	a := newTestApp()
	a.settings = defaultSettings()
	a.plugins.installed = map[string]*plugin.Plugin{}
	a.open(route{page: pageHome})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if _, ok := tt.Find("添加音源"); !ok {
		t.Fatal("the home page does not offer a source")
	}
	if err := tt.Click("安装"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fetched:
	case <-time.After(3 * time.Second):
		t.Fatal("安装 did not fetch the plugin")
	}
	tt.Frame()
	if _, ok := tt.Find("正在安装…"); !ok || !a.pluginUI.oneClick {
		t.Fatal("the install under way is not shown")
	}

	// The download answers with a plugin that is not the official one.
	a.plugins.busy = false
	a.plugins.pending = &plugin.Pending{Manifest: plugin.Manifest{ID: accountSource, Name: "Other"}}
	tt.Frame()
	tt.Frame()
	if a.pluginUI.oneClick || !a.pluginUI.confirm {
		t.Fatal("an unsigned plugin was installed without asking")
	}
}

func TestAddSourceHomeOpensSourceManagementWithoutNetEase(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.plugins.installed = map[string]*plugin.Plugin{}
	a.open(route{page: pageHome})

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	if !a.noSource() {
		t.Fatal("test requires no installed account source")
	}
	if err := tt.Click("音源管理"); err != nil {
		t.Fatalf("open source management from setup page: %v", err)
	}
	settle(tt)
	if !a.settingsView.open || a.settingsView.tab != settingsSources {
		t.Fatalf("source management did not open: open=%v tab=%v", a.settingsView.open, a.settingsView.tab)
	}
	if _, ok := tt.Find("音源总览"); !ok {
		t.Fatal("source management overview was not rendered")
	}
}

func TestSourceManagementOpensWithoutNetEasePlugin(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.plugins.installed = map[string]*plugin.Plugin{}
	a.settingsView.open = true
	a.settingsView.tab = settingsPlugins

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	if err := tt.Click("设置分类：音源管理"); err != nil {
		t.Fatalf("open source settings: %v", err)
	}
	settle(tt)
	if a.settingsView.tab != settingsSources || !a.settingsView.open {
		t.Fatalf("source settings did not open: open=%v tab=%v", a.settingsView.open, a.settingsView.tab)
	}
	if _, ok := tt.Find("音源总览"); !ok {
		t.Fatal("source overview was not rendered without the NetEase plugin")
	}
	if _, ok := tt.Find("启用洛雪自定义音源（实验）"); !ok {
		t.Fatal("custom source management was not rendered without the NetEase plugin")
	}
}

func TestHomeAndSidebarEditorsRemainAvailableWithoutSources(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.plugins.installed = map[string]*plugin.Plugin{}
	a.settingsView.open = true
	a.settingsView.tab = settingsHome
	a.sideDrawer = true

	tt := ui.NewTester(a.view, 1280, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	if _, ok := tt.Find("台历内容"); !ok {
		t.Fatal("calendar editor is missing without a discover source")
	}
	if _, ok := tt.Find("播客"); !ok {
		t.Fatal("unavailable sidebar entry was omitted from its editor")
	}
	if _, ok := tt.Find("我的音乐云盘"); !ok {
		t.Fatal("account sidebar entry was omitted from its editor")
	}
	if _, ok := tt.Find("安装音源后可用"); !ok {
		t.Fatal("unavailable sidebar entries are not explained")
	}
	if err := tt.Click("设为隐藏 播客"); err != nil {
		t.Fatalf("set podcast sidebar entry hidden: %v", err)
	}
	settle(tt)
	if a.settings.sideOn("podcasts") {
		t.Fatal("podcast sidebar visibility preference was not saved")
	}
}
