package raster

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// At 1:1 sampling the direct copy must agree with the generic path,
// including translucent pixels, cropping and rounded corners.
func TestNativeImagePixels(t *testing.T) {
	pix := make([]byte, 40*28*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = byte(i%123), 100, 31, 255
		if i%12 == 0 {
			pix[i+3] = 128
		}
	}
	img := scene.NewImageRGBA(40, 28, pix)
	s := &scene.Scene{Width: 48, Height: 32, Clear: scene.Color{B: 173, A: 255}}
	s.Ops = []scene.Op{{Kind: scene.OpImage, Image: img, Rect: scene.Rect{X: 6, Y: 3, W: 30, H: 24}, Src: scene.Rect{X: 3, Y: 2, W: 30, H: 24}, Radii: [4]float32{5, 5, 5, 5}}}
	got, want := NewImage(48, 32), NewImage(48, 32)
	Render(got, s)
	s.Ops[0].Pixelated = true
	Render(want, s)
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("native pixels differ")
	}
}
