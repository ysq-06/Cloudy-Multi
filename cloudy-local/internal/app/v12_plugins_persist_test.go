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
	if !a.isV12PluginDisabled(officialMultisourcePluginID) {
		t.Fatalf("expected %s disabled by default on first run", officialMultisourcePluginID)
	}

	a.setV12PluginDisabledSetting(officialMultisourcePluginID, false)
	if err := a.settings.save(); err != nil {
		t.Fatalf("save settings after enabling multisource failed: %v", err)
	}

	reloaded := loadSettingsFrom(path)
	if reloaded.DisabledV12Plugins == nil || len(reloaded.DisabledV12Plugins) != 0 {
		t.Fatalf("expected non-nil empty DisabledV12Plugins after reload, got %#v", reloaded.DisabledV12Plugins)
	}

	a2 := &app{settings: reloaded}
	a2.ensureV12Manager()
	if a2.isV12PluginDisabled(officialMultisourcePluginID) {
		t.Fatalf("expected %s to remain enabled across restart", officialMultisourcePluginID)
	}
}
