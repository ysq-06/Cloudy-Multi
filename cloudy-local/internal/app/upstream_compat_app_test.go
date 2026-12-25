package app

import (
	"path/filepath"
	"slices"
	"testing"

	"netease-music-mygo/internal/source/lx"
	plugin "netease-music-mygo/internal/sourceplugin"
)

func TestUpstreamCompatSettingsPagesAndMountedPlugins(t *testing.T) {
	if got, ok := settingsPages["sources"]; !ok || got != settingsSources {
		t.Fatalf("settingsPages[\"sources\"] = (%v, %v), want (%v, true)", got, ok, settingsSources)
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.plugins.installed = map[string]*plugin.Plugin{}

	root := filepath.Join("..", "..", "plugins", "upstream-compat")
	for _, item := range []struct {
		dir string
		id  string
	}{
		{dir: "cloudy-plugin-kugou", id: "kugou"},
		{dir: "cloudy-plugin-bodian", id: "bodian"},
		{dir: "cloudy-plugin-bilibili", id: "bilibili"},
		{dir: "cloudy-plugin-lx", id: "lx"},
	} {
		id := item.id
		p, err := plugin.Load(filepath.Join(root, item.dir), t.TempDir(), plugin.Host{Sources: sources})
		if err != nil {
			t.Fatalf("Load(%s): %v", item.dir, err)
		}
		t.Cleanup(func() {
			sources.Remove(id)
			p.Close()
		})
		a.plugins.installed[id] = p
	}

	mounted := a.mountedPluginSourceIDs()
	for _, wantID := range []string{"kugou", "bodian", "bilibili", "lx"} {
		if !slices.Contains(mounted, wantID) {
			t.Fatalf("mountedPluginSourceIDs() = %v, missing %q", mounted, wantID)
		}
	}
}

func TestSourceOrderAndFilterHelpers(t *testing.T) {
	order := []string{"netease", "qq", "lx-1", "lx-2", "lx-3", "kugou"}
	visibleQQ := []string{"qq", "lx-1", "lx-3"}
	moved := reorderSourceOrder(order, visibleQQ, 2, 1) // move lx-3 before lx-1
	want := []string{"netease", "qq", "lx-3", "lx-2", "lx-1", "kugou"}
	if !slices.Equal(moved, want) {
		t.Fatalf("reorderSourceOrder filtered = %v, want %v", moved, want)
	}

	okFalse := false
	okTrue := true
	lxByID := map[string]lx.Entry{
		"lx-1": {ID: "lx-1", Platforms: []string{lx.SourceQQ}, LastHealthOK: &okTrue},
		"lx-2": {ID: "lx-2", Platforms: []string{lx.SourceNetease}, LastHealthOK: &okTrue},
		"lx-3": {ID: "lx-3", Platforms: []string{lx.SourceQQ}, LastHealthOK: &okFalse},
	}
	healthByID := map[string]lxHealthState{
		"lx-3": {has: true, ok: false, label: "不可用"},
	}
	plugins := []string{"kugou"}

	if !sourceMatchesFilter("netease", lx.SourceNetease, lxByID, healthByID, plugins) {
		t.Fatal("netease should match netease filter")
	}
	if !sourceMatchesFilter("lx-2", lx.SourceNetease, lxByID, healthByID, plugins) {
		t.Fatal("lx-2 should match netease filter")
	}
	if sourceMatchesFilter("lx-1", lx.SourceNetease, lxByID, healthByID, plugins) {
		t.Fatal("lx-1 (QQ only) should not match netease filter")
	}
	if !sourceMatchesFilter("kugou", "plugin", lxByID, healthByID, plugins) {
		t.Fatal("kugou should match plugin filter")
	}
	if !sourceMatchesFilter("lx-3", "unclassified", lxByID, healthByID, plugins) {
		t.Fatal("lx-3 with failed health should match unclassified filter")
	}
	if sourceMatchesFilter("lx-1", "unclassified", lxByID, healthByID, plugins) {
		t.Fatal("lx-1 healthy QQ should not match unclassified filter")
	}
}

func TestPluginFileSettingRoundTrip(t *testing.T) {
	raw := formatPluginFileSetting("test-source.js", "// @name TestSource\nconst API_URL = 'https://example.com';")
	name, content, ok := parsePluginFileSetting(raw)
	if !ok || name != "test-source.js" || content == "" {
		t.Fatalf("parsePluginFileSetting(%q) = (%q, %q, %v)", raw, name, content, ok)
	}
	if _, _, ok := parsePluginFileSetting("   "); ok {
		t.Fatal("blank file setting should return ok=false")
	}
}

func TestMountedPluginSourceIDsExcludesBuiltInQQAndNetease(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")

	root := filepath.Join("..", "..", "plugins", "upstream-compat")
	m := a.ensureV12Manager()
	if err := m.LoadDir(filepath.Join(root, "cloudy-plugin-qq")); err != nil {
		t.Fatalf("LoadDir(qq): %v", err)
	}
	if err := m.LoadDir(filepath.Join(root, "cloudy-plugin-kugou")); err != nil {
		t.Fatalf("LoadDir(kugou): %v", err)
	}
	m.ActivateByEvent("onStartup")
	defer a.stopV12Plugins()

	var rawIDs []string
	for _, sc := range a.v12Plugins.MountedSources() {
		rawIDs = append(rawIDs, sc.Source.ID)
	}
	if !slices.Contains(rawIDs, "qq") || !slices.Contains(rawIDs, "kugou") {
		t.Fatalf("expected raw MountedSources() to include qq and kugou, got %v (plugins=%+v)", rawIDs, a.v12Plugins.List())
	}

	mounted := a.mountedPluginSourceIDs()
	if slices.Contains(mounted, "qq") || slices.Contains(mounted, "netease") || slices.Contains(mounted, "local") {
		t.Fatalf("mountedPluginSourceIDs() must exclude built-in qq/netease/local, got %v", mounted)
	}
	if !slices.Contains(mounted, "kugou") {
		t.Fatalf("mountedPluginSourceIDs() = %v, expected kugou", mounted)
	}
}
