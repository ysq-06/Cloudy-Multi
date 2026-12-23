package app

import (
	"testing"
	"time"
)

func TestPowerSaverSystemSyncAndBackdropOption(t *testing.T) {
	a := &app{settings: defaultSettings()}
	a.pluginBackdrops = newPluginBackdropManager(nil)

	if !a.settings.followSystemPowerSaver() {
		t.Fatal("expected FollowSystemPowerSaver to default to true")
	}
	if !a.settings.powerSaverPauseBackdrop() {
		t.Fatal("expected PowerSaverPauseBackdrop to default to true")
	}
	if a.powerSaving() || a.backdropPausedByPowerSaver() {
		t.Fatal("expected power saver inactive initially")
	}

	// Simulate OS entering power saver while user has not enabled manual PowerSaver.
	a.settings.sysPowerSaver = true
	if !a.powerSaving() {
		t.Fatal("expected powerSaving() true when OS power saver is active")
	}
	if !a.backdropPausedByPowerSaver() {
		t.Fatal("expected backdropPausedByPowerSaver() true by default")
	}
	if a.settings.PowerSaver {
		t.Fatal("OS power saver must not mutate persisted manual PowerSaver flag")
	}
	if a.settings.playerGlass() || a.settings.panelGlass() || a.settings.sidebarGlass() || a.settings.mainGlass() {
		t.Fatal("expected glass helpers to turn off while OS power saver is active")
	}

	// Disabling FollowSystemPowerSaver ignores OS flag.
	setBoolPtr(&a.settings.FollowSystemPowerSaver, false)
	if a.powerSaving() || a.backdropPausedByPowerSaver() {
		t.Fatal("expected OS power saver ignored when FollowSystemPowerSaver is false")
	}
	if !a.settings.playerGlass() {
		t.Fatal("expected glass restored when ignoring OS power saver")
	}

	// Re-enable FollowSystemPowerSaver, disable PowerSaverPauseBackdrop.
	setBoolPtr(&a.settings.FollowSystemPowerSaver, true)
	setBoolPtr(&a.settings.PowerSaverPauseBackdrop, false)
	if !a.powerSaving() {
		t.Fatal("expected powerSaving() true")
	}
	if a.backdropPausedByPowerSaver() {
		t.Fatal("expected backdrop not paused when PowerSaverPauseBackdrop is false")
	}

	// Backdrop entry idle check reflects manager powerPaused / hidden immediately.
	ent := &pluginBackdropEntry{mgr: a.pluginBackdrops, startedAt: time.Now()}
	ent.markPainted(time.Now())
	if ent.isIdle(time.Now()) {
		t.Fatal("expected freshly painted entry not idle")
	}
	a.pluginBackdrops.setHidden(true)
	if !ent.isIdle(time.Now()) {
		t.Fatal("expected hidden manager to mark entry idle immediately")
	}
	ent.markPainted(time.Now())
	if ent.isIdle(time.Now()) {
		t.Fatal("expected markPainted to clear hidden state")
	}
	a.pluginBackdrops.setPowerPaused(true)
	if !ent.isIdle(time.Now()) {
		t.Fatal("expected powerPaused manager to mark entry idle immediately")
	}
}
