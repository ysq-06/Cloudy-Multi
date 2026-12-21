package app

import (
	"path/filepath"
	"testing"
)

func TestV12OfficialMultisourceEnablePersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")

	s := defaultSettings()
	s.path = path
	a := &app{settings: s}
	a.ensureV12Manager()
	if a.isV12PluginDisabled("example.plugin") {
		t.Fatalf("expected example.plugin enabled by default")
	}

	a.setV12PluginDisabledSetting("example.plugin", true)
	if err := a.settings.save(); err != nil {
		t.Fatalf("save settings after disabling plugin failed: %v", err)
	}

	reloaded := loadSettingsFrom(path)
	if len(reloaded.DisabledV12Plugins) != 1 || reloaded.DisabledV12Plugins[0] != "example.plugin" {
		t.Fatalf("expected example.plugin in DisabledV12Plugins after reload, got %#v", reloaded.DisabledV12Plugins)
	}

	a2 := &app{settings: reloaded}
	a2.ensureV12Manager()
	if !a2.isV12PluginDisabled("example.plugin") {
		t.Fatalf("expected example.plugin to remain disabled across restart")
	}
}
