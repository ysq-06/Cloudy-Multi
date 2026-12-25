package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Exercise the real appearance switch, a save, and two cold starts. A
// session-only override must not become a permanent setting on a later save.
func TestDisplayCompatPreference(t *testing.T) {
	a := newTestApp()
	s := defaultSettings()
	s.path = filepath.Join(t.TempDir(), "settings.json")
	s.GlobalGlass, s.IgnoreSystemTransparency = true, true
	s.startDisplay(nil)
	a.settings = s
	a.settingsView.open, a.settingsView.tab = true, settingsAppearance
	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	scrollAppearanceTo(t, tt, "切换显示兼容模式")
	if err := tt.Click("切换显示兼容模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settings.displayPreference() || a.settings.displayCompatActive || !a.settings.playerGlass() {
		t.Fatal("switch should apply on restart, not mid-frame")
	}
	s = loadSettingsFrom(s.path)
	s.startDisplay(nil)
	s.updateOpacity(false)
	if !s.displayPreference() || !s.displayCompatActive || s.mainWindowMaterial() != mygo.VibrancyNone {
		t.Fatal("compatibility mode did not suppress window translucency material")
	}
	if !s.playerGlass() || !s.glassIn(sceneDialog) || !s.mainGlass() || !s.sidebarGlass() {
		t.Fatal("compatibility mode should preserve in-app liquid glass and panel glass")
	}
	if !s.GlobalGlass || !s.IgnoreSystemTransparency || s.saving() {
		t.Fatal("compatibility mode changed unrelated preferences")
	}
	setBoolPtr(&s.DisplayCompat, false)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	s = loadSettingsFrom(s.path)
	s.startDisplay([]string{"--display-compat"})
	s.updateOpacity(false)
	if s.displayPreference() || !s.displayCompatActive || s.mainWindowMaterial() != mygo.VibrancyNone || !s.playerGlass() {
		t.Fatal("one-run override failed")
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	s = loadSettingsFrom(s.path)
	s.startDisplay(nil)
	s.updateOpacity(true)
	if s.displayCompatActive || !s.playerGlass() || !s.glassIn(sceneDialog) || !s.mainGlass() || !s.sidebarGlass() || s.mainWindowMaterial() != mygo.VibrancyGlassClear {
		t.Fatal("normal startup did not restore the user's glass settings")
	}
}

// The RC opts in on upgrade without overwriting an explicit opt-out.
func TestDisplayDiagnosticDefault(t *testing.T) {
	previous := displayBuild
	displayBuild = "test"
	defer func() { displayBuild = previous }()
	s := defaultSettings()
	s.path = filepath.Join(t.TempDir(), "settings.json")
	if reason := s.startDisplay(nil); reason != "diagnostic-default" || !s.displayCompatActive || s.DisplayCompat != nil {
		t.Fatal("missing preferences should use the diagnostic default without writing it")
	}
	setBoolPtr(&s.DisplayCompat, false)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	s = loadSettingsFrom(s.path)
	if reason := s.startDisplay(nil); reason != "saved-preference" || s.displayCompatActive {
		t.Fatal("explicit opt-out lost on restart")
	}
	if reason := s.startDisplay([]string{"--display-compat"}); reason != "command-line" || !s.displayCompatActive || s.displayPreference() {
		t.Fatal("command-line override must be temporary")
	}
}
