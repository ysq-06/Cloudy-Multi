package d3d11

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
)

// Compare an off-origin backdrop against the window's copy path without
// requiring an interactive desktop or creating a swap chain.
func TestCanvasDirectBackdrop(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const w, h = 320, 216
	r, err := New(hiddenWindow(t, w, h))
	if err != nil {
		t.Skip(err)
	}
	defer r.Release()
	r.w, r.h, r.bw, r.bh = w, h, w, h
	var c canvasTexture
	defer freeCanvas(&c)
	if err := r.newTarget(&c.texture, w, h, true); err != nil {
		t.Fatal(err)
	}
	s := &scene.Scene{Width: w, Height: h, Clear: scene.Color{R: 20, G: 40, A: 255}}
	s.Ops = []scene.Op{
		{Kind: scene.OpFill, Rect: scene.Rect{X: 108, Y: 70, W: 64, H: 89}, Color: scene.Color{B: 255, A: 255}},
		{Kind: scene.OpEffect, Rect: scene.Rect{X: 82, Y: 57, W: 140, H: 90}},
	}
	s.Effects = []scene.EffectOp{{Effect: gputest.LensEffect}}
	draw := func(srv uintptr) []byte {
		t.Helper()
		r.frame++
		if err := r.drawScene(s, &c.b, c.rtv, srv); err != nil {
			t.Fatal(err)
		}
		if r.canvasSource != 0 || len(c.b.Backdrops) == 0 || r.effectShader(gputest.LensEffect) == 0 {
			t.Fatal("missing effect or leaked source")
		}
		pix, _, err := r.readTexture(c.tex)
		if err != nil {
			t.Fatal(err)
		}
		return pix
	}
	for i, blur := range []float32{6, 0, 12} {
		s.Effects[0].Blur = blur
		got := draw(c.srv)
		if i == 0 && r.grab.tex != 0 {
			t.Fatal("direct path allocated a copy texture")
		}
		want := draw(0)
		if r.grab.tex == 0 || !bytes.Equal(got, want) {
			t.Fatalf("copy and direct backdrop differ at blur %v", blur)
		}
	}
}
