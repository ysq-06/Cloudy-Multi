package app

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestComputeNPLyricThemeAdaptiveContrast(t *testing.T) {
	// 1. Auto-contrast OFF keeps exact white preset with no shadow.
	off := computeNPLyricTheme("", false, 0.28, nil, white, 0.85)
	if off.base != ui.RGB(255, 255, 255) || off.shadowColor.A != 0 || off.adjusted {
		t.Fatalf("auto-contrast off altered lyric style: %+v", off)
	}

	// 2. Bright wallpaper (0.85) + white preset + auto-contrast ON switches to dark ink + white halo.
	bright := computeNPLyricTheme("white", true, 0.28, nil, white, 0.85)
	if !bright.onLight || !bright.adjusted || colorLuminance(bright.base) >= 0.2 || bright.shadowColor.A == 0 {
		t.Fatalf("bright backdrop should switch to dark ink with halo: %+v", bright)
	}

	// 3. Dark wallpaper (0.06) + ink preset + auto-contrast ON switches to light ink + dark shadow.
	dark := computeNPLyricTheme("ink", true, 0.28, nil, ui.RGB(10, 12, 16), 0.06)
	if dark.onLight || !dark.adjusted || colorLuminance(dark.base) <= 0.7 || dark.shadowColor.A == 0 {
		t.Fatalf("dark backdrop should switch ink preset to light ink with shadow: %+v", dark)
	}

	// 4. Mid-tone busy wallpaper (0.48) enforces a stronger soft shadow.
	mid := computeNPLyricTheme("white", true, 0.28, nil, ui.RGB(180, 180, 180), 0.48)
	if mid.shadowColor.A <= dark.shadowColor.A {
		t.Fatalf("mid-tone backdrop should add stronger contrast shadow: mid=%+v dark=%+v", mid, dark)
	}
}

func TestSampleImageRelativeLuma(t *testing.T) {
	whiteImg := image.NewRGBA(image.Rect(0, 0, 16, 16))
	blackImg := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			whiteImg.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			blackImg.Set(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
		}
	}
	if l := sampleImageRelativeLuma(whiteImg); l < 0.99 {
		t.Fatalf("white image luma = %.3f, want ~1.0", l)
	}
	if l := sampleImageRelativeLuma(blackImg); l > 0.01 {
		t.Fatalf("black image luma = %.3f, want ~0.0", l)
	}
}

func TestNowPlayingLyricSettingsVisible(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settingsView.open, a.settingsView.tab = true, settingsNowPlaying
	tt := ui.NewTester(a.view, 1100, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(time.Second)
	for _, label := range []string{"歌词智能反差", "歌词颜色", "歌词粗细", "歌词行距", "未唱歌词亮度", "歌词对齐"} {
		if !tt.HasText(label) {
			t.Errorf("missing Now Playing lyric setting %q", label)
		}
	}
}
