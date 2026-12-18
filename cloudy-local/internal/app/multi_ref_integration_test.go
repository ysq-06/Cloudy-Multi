package app

import (
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/netproxy"
	v12plugin "netease-music-mygo/internal/plugin"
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
