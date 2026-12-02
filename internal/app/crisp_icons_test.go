package app

import (
	"testing"
)

// The player bar's tools are 16 in a 2-point stroke: at 150 % a line of
// the subtitles' box is two whole pixels, nothing half lit beside it, as
// at 18 in 1.75 it was three, soft at both sides (2026-12-01).
func TestBarToolsCrisp(t *testing.T) {
	if crisp(iconSubtitles) == iconSubtitles || crisp(iconSubtitles) != crisp(iconSubtitles) {
		t.Fatal("crisp does not make one icon of its own, once")
	}
	if crisp(iconMore) != iconMore {
		t.Error("a filled icon changed")
	}
	a := playerBarLayoutApp()
	tt := playerBarTester(a, 1280)
	tt.SetScale(1.5)
	tt.Frame()
	l := barElement(t, tt, "桌面歌词")
	img := tt.Image()
	cx, cy := int((l.X+l.W/2)*1.5), int((l.Y+l.H/2)*1.5)
	// Along the middle row, the box's left and right sides: each pixel
	// is the stroke's or the bar's, none between.
	bg := img.At(cx-14, cy)
	full := 0
	for x := cx - 13; x <= cx+13; x++ {
		c := img.At(x, cy)
		r, g, b, _ := c.RGBA()
		br, bgG, bb, _ := bg.RGBA()
		d := int(r) - int(br) + int(g) - int(bgG) + int(b) - int(bb)
		if d < 0 {
			d = -d
		}
		switch {
		case d == 0:
		case d > 3*0xffff/2:
			full++
		default:
			t.Errorf("x %d: a pixel half lit, soft", x-cx)
		}
	}
	if full != 4 {
		t.Errorf("%d pixels of the box's sides, want 2 and 2", full)
	}
}
