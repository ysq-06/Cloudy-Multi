package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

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
