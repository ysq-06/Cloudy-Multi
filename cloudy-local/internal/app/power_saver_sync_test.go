package app

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	v12plugin "netease-music-mygo/internal/plugin"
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
	if !ent.isIdle(time.Now()) {
		t.Fatal("expected markPainted not to clear hidden state while suspended")
	}
	a.pluginBackdrops.setHidden(false)
	ent.markPainted(time.Now())
	if ent.isIdle(time.Now()) {
		t.Fatal("expected unhidden freshly painted entry to resume")
	}
	a.pluginBackdrops.setBlurPaused(true)
	if !ent.isIdle(time.Now()) {
		t.Fatal("expected blurPaused manager to mark entry idle immediately")
	}
	if a.pluginBackdrops.hidden.Load() || a.pluginBackdrops.powerPaused.Load() {
		t.Fatal("setBlurPaused must not disturb hidden or powerPaused")
	}
	a.pluginBackdrops.setBlurPaused(false)
	if ent.isIdle(time.Now()) {
		t.Fatal("expected clearing blurPaused to resume entry")
	}
	// Verify blurPaused keeps paintPluginBackdropEntry paused (frame stays frozen on frame1).
	solid := func(c color.RGBA) *ui.Bitmap {
		img := image.NewRGBA(image.Rect(0, 0, 4, 4))
		draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
		return ui.NewBitmap(img)
	}
	animEnt := &pluginBackdropEntry{
		mgr:           a.pluginBackdrops,
		effectiveKind: "image",
		spec:          v12plugin.HostBackdropSpec{Kind: "image", Opacity: 1, FPS: 30},
		frames:        []*ui.Bitmap{solid(color.RGBA{R: 255, A: 255}), solid(color.RGBA{B: 255, A: 255})},
		frameDelays:   []time.Duration{50 * time.Millisecond, 50 * time.Millisecond},
		frameW:        4,
		frameH:        4,
		startedAt:     time.Now(),
	}
	view := func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			a.paintPluginBackdropEntry(p, r, animEnt, ui.RGB(0, 0, 0), ui.RGB(255, 255, 255), 1, false)
		})
	}
	tt := ui.NewTester(view, 64, 64)
	animEnt.startedAt = tt.Now()
	tt.Frame()
	if px := tt.Image().RGBAAt(32, 32); px.R < 200 || px.B > 50 {
		t.Fatalf("expected initial frame1 (red), got %+v", px)
	}
	tt.Advance(70 * time.Millisecond)
	if px := tt.Image().RGBAAt(32, 32); px.B < 200 || px.R > 50 {
		t.Fatalf("expected animated backdrop entry to advance to frame2 (blue) while focused, got %+v", px)
	}
	a.pluginBackdrops.setBlurPaused(true)
	ttPaused := ui.NewTester(view, 64, 64)
	animEnt.startedAt = ttPaused.Now()
	ttPaused.Frame()
	ttPaused.Advance(70 * time.Millisecond)
	if px := ttPaused.Image().RGBAAt(32, 32); px.R < 200 || px.B > 50 {
		t.Fatalf("expected blurPaused to keep paintPluginBackdropEntry frozen on frame1 (red), got %+v", px)
	}
	a.pluginBackdrops.setBlurPaused(false)
	a.pluginBackdrops.setPowerPaused(true)
	if !ent.isIdle(time.Now()) {
		t.Fatal("expected powerPaused manager to mark entry idle immediately")
	}
	// Verify animatedBackdropActive switches liquid glass to lightweight 12-sample mode
	// and occluded main window defers redraws.
	a.settings.Fog = true
	if !a.floatGlass(true).analysisMotion || !a.paneGlass(true, 100, sceneDialog).analysisMotion {
		t.Fatal("expected animated backdrop to enable lightweight analysisMotion glass")
	}
	a.mainOccluded = true
	a.mainDirty = false
	a.redraw()
	if !a.mainDirty {
		t.Fatal("expected redraw on occluded main window to set mainDirty instead of waking GPU")
	}
}
