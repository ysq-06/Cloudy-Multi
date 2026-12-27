package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

// Water scenes reuse their uniform buffers, and a departed leaf leaves no stale position.
func TestWaterBackdropReusesUniformBuffers(t *testing.T) {
	var beat beatState
	var leaves leafState
	beat.drops[0] = sceneDrop{x: 0.25, y: 0.5, at: 2, hard: 1}
	leaves.leaves[0] = poolLeaf{x: 1, y: 0.5, half: 0.05, alive: true}
	var drops, shapes []float32
	if got := testing.AllocsPerRun(20, func() {
		drops, shapes = beat.uniform(), leaves.uniform(2)
	}); got != 0 {
		t.Errorf("uniforms allocate %g times per paint", got)
	}
	if drops[0] != 0.25 || drops[3] != 1 || shapes[0] != 0.5 || shapes[3] != 0.05 {
		t.Fatal("the shader uniforms lost the drop or the leaf")
	}
	leaves.leaves[0].alive = false
	if got := leaves.uniform(2); got[0] != 0 || got[3] != 0 {
		t.Fatal("the shader kept a departed leaf")
	}
}

// The static preview reuses its canvas across unrelated frames and redraws on a changed selection.
func TestStaticBackdropPreviewRefreshesOnSelection(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(func(c *ui.Context) { a.nowPlayingPreview(c, false) }, 360, 240)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	p := &a.settingsView.preview
	original := p.at
	if original.IsZero() {
		t.Fatal("the initial preview did not draw")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if p.at != original {
		t.Error("an unrelated frame redrew the static background")
	}
	a.settings.Fog = true
	a.settings.FogStyle = "bokeh"
	tt.Frame()
	if p.at == original || p.shown.style != "bokeh" || p.shown.moving {
		t.Error("the preview did not paint the new scene as a still image")
	}
}

// When the main window is suspended, backdrop skips shader stepping and frame requests.
func TestBackdropSuspendedSkipsShaderAndTimer(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.Fog = true
	a.mainOccluded = true
	a.pl.Cue([]music.Track{namedSong(1, "suspended")})
	tt := ui.NewTester(func(c *ui.Context) {
		a.backdrop(c, nil, ui.RGB(80, 90, 105), 1)
	}, 400, 300)
	tt.Frame()
	if a.backdropCache.canvas != nil {
		t.Fatal("suspended backdrop rendered a new shader canvas")
	}
	if tt.FramePending() {
		t.Fatal("suspended backdrop scheduled another frame")
	}
}
