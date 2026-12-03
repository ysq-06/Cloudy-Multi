package app

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/netease"
)

// Lying lyrics line up as the listener chose: by the window's left, its
// middle or its right (#173), lyrics by a screen's edge growing away from it.
func TestDeskLinesAlign(t *testing.T) {
	for _, c := range []struct{ align, want string }{{"left", "left"}, {"", "middle"}, {"right", "right"}} {
		a := deskTestApp("夜空中最亮的星")
		a.settings.DeskLyrics, a.settings.DeskAlign, a.settings.DeskStill = true, c.align, true
		tt := ui.NewTester(a.deskView, deskW, a.deskLieH())
		tt.Frame()
		tt.Frame()
		r := a.deskLineAt
		if r.W <= 0 {
			t.Fatalf("%q: the line is not laid out", c.align)
		}
		left, right := r.X, float32(deskW)-(r.X+r.W)
		var ok bool
		switch c.want {
		case "left":
			ok = left < 60 && right > 200
		case "right":
			ok = right < 60 && left > 200
		default:
			ok = left-right < 4 && right-left < 4
		}
		if !ok {
			t.Errorf("%q: the line is %v from the left and %v from the right", c.align, left, right)
		}
	}
}

// The line changing rises in as the one before goes (#173): over a moment,
// not at once; at once with the switch off, or no motion.
func TestDeskLineSwaps(t *testing.T) {
	a := deskTestApp("夜空中最亮的星")
	a.motion = motionFull
	tt := ui.NewTester(func(c *ui.Context) {
		m, next := a.deskLines()
		in, out := a.deskSwapping(c, m, next, false)
		if in < 1 || out < 1 {
			ui.Text(c, "swapping")
		}
	}, 200, 100)
	tt.Frame()
	if tt.HasText("swapping") {
		t.Fatal("swaps as the first line shows")
	}
	a.pl.Hold(100*time.Second + time.Millisecond)
	tt.Frame()
	if !tt.HasText("swapping") {
		t.Fatal("the next line came at once")
	}
	in, out := a.desk.swap.at, a.desk.swap.old.text
	if in.IsZero() || out != "夜空中最亮的星" {
		t.Fatalf("swapping from %q at %v", out, in)
	}
	tt.Advance(deskSwapIn + 20*time.Millisecond)
	tt.Frame()
	if tt.HasText("swapping") {
		t.Error("still swapping after it should be in")
	}

	for name, set := range map[string]func(*app){
		"switch off": func(a *app) { a.settings.DeskStill = true },
		"no motion":  func(a *app) { a.motion = motionOff },
	} {
		a := deskTestApp("夜空中最亮的星")
		a.motion = motionFull
		set(a)
		tt := ui.NewTester(func(c *ui.Context) {
			m, next := a.deskLines()
			if in, out := a.deskSwapping(c, m, next, false); in < 1 || out < 1 {
				ui.Text(c, "swapping")
			}
		}, 200, 100)
		tt.Frame()
		a.pl.Hold(100*time.Second + time.Millisecond)
		tt.Frame()
		if tt.HasText("swapping") {
			t.Errorf("%s: the line swaps", name)
		}
	}
}

// The more panel turns on 固定在桌面 (#233) and hides the unlock button
// (#255), lines the lyrics up and makes them fainter (#173).
func TestDeskMoreOptions(t *testing.T) {
	a := deskTestApp("夜空中最亮的星")
	a.settings.DeskLyrics = true
	tt := ui.NewTester(a.deskMoreView, deskMoreW+2*deskMoreEdge, 1400)
	tt.Frame()
	tt.Frame()
	for _, c := range []struct {
		label string
		got   func() bool
	}{
		{"固定在桌面", func() bool { return a.settings.DeskDown }},
		{"锁定后隐藏解锁按钮", func() bool { return a.settings.DeskNoUnlock }},
		{"换句动画", func() bool { return a.settings.DeskStill }},
	} {
		if err := tt.Click(c.label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !c.got() {
			t.Errorf("clicked %s: not set", c.label)
		}
	}
	if err := tt.Click("靠右"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.DeskAlign != "right" {
		t.Errorf("clicked 靠右: aligned %q", a.settings.DeskAlign)
	}
	r, ok := tt.Find("歌词不透明度")
	if !ok {
		t.Fatal("no opacity slider")
	}
	tt.ClickAt(r.X+2, r.Y+r.H/2)
	tt.Frame()
	if o := a.deskOpacity(); o != deskOpacityMin {
		t.Errorf("the slider at its start: opacity %v", o)
	}
	tt.ClickAt(r.X+r.W-1, r.Y+r.H/2)
	tt.Frame()
	if a.settings.DeskOpacity != 0 || a.deskOpacity() != 1 {
		t.Errorf("the slider at its end: opacity %v (%v)", a.deskOpacity(), a.settings.DeskOpacity)
	}
	// Standing, the lines don't line up.
	a.settings.DeskVertical = true
	tt.Frame()
	if tt.HasText("靠右") {
		t.Error("offers lining up standing lyrics")
	}
}

// With NM_FRAMES set, saves the more panel, the lyrics lined up each way and
// fainter, and the line swapping frame by frame, for looking at them.
func TestDeskOptionsFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip("NM_FRAMES not set")
	}
	os.MkdirAll(dir, 0o755)
	save := func(name string, img image.Image) {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, img)
	}
	// On a backdrop, as on a desktop.
	onDesk := func(img image.Image) image.Image {
		b := img.Bounds()
		out := image.NewRGBA(b)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				k := float64(x) / float64(b.Dx())
				out.Set(x, y, color.RGBA{uint8(40 + 60*k), uint8(70 + 40*k), uint8(110 - 30*k), 255})
			}
		}
		draw.Draw(out, b, img, b.Min, draw.Over)
		return out
	}

	a := deskTestApp("夜空中最亮的星")
	a.settings.DeskLyrics = true
	panel := ui.NewTester(a.deskMoreView, deskMoreW+2*deskMoreEdge, 1300)
	panel.Frame()
	panel.Advance(time.Second)
	panel.Frame()
	save("panel.png", onDesk(panel.Image()))

	for _, c := range []struct {
		name, align string
		opacity     float64
	}{{"left", "left", 0}, {"middle", "", 0}, {"right", "right", 0}, {"faint-50", "", 0.5}} {
		a := deskTestApp("夜空中最亮的星")
		a.settings.DeskLyrics, a.settings.DeskAlign, a.settings.DeskOpacity = true, c.align, c.opacity
		tt := ui.NewTester(a.deskView, deskW, a.deskLieH())
		tt.Frame()
		tt.Frame()
		save("lyrics-"+c.name+".png", onDesk(tt.Image()))
	}

	// The line swapping, every 40 ms.
	a = newTestApp()
	a.settings = defaultSettings()
	a.settings.DeskLyrics = true
	a.motion = motionFull
	a.pl.Cue([]netease.Track{{ID: 7, Name: "x", Duration: 200000}})
	a.pl.SetLyrics([]lyrics.Line{
		{Text: "夜空中最亮的星", Translation: "The brightest star in the night sky"},
		{At: 10 * time.Second, Text: "能否听清", Translation: "Can you hear"},
	})
	tt := ui.NewTester(a.deskView, deskW, a.deskLieH())
	tt.Frame()
	a.pl.Hold(10*time.Second + time.Millisecond)
	for i := range 9 {
		tt.Frame()
		save("swap-"+string(rune('0'+i))+".png", onDesk(tt.Image()))
		tt.Advance(40 * time.Millisecond)
	}
}
