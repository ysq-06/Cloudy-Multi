package d3d11

import (
	"github.com/egoist/mygo/internal/gpu/gputest"
	"runtime"
	"testing"
)

// Force complete draws, with no present or vsync wait, using the same
// mixed text, glass and blurred image workload as the pixel tests.
func BenchmarkBackdropFrame(b *testing.B) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gputest.Scene()
	hwnd, err := newHiddenWindow(s.Width, s.Height)
	if err != nil {
		b.Fatal(err)
	}
	defer destroyWindow(hwnd)
	r, err := New(hwnd)
	if err != nil {
		b.Fatal(err)
	}
	defer r.Release()
	r.w, r.h, r.bw, r.bh = s.Width, s.Height, s.Width, s.Height
	var c canvasTexture
	defer freeCanvas(&c)
	if err := r.newTarget(&c.texture, s.Width, s.Height, true); err != nil {
		b.Fatal(err)
	}
	draw := func() {
		r.frame++
		r.used = 0
		if err := r.syncAtlas(&r.mask, s.MaskAtlas, formatR8Unorm); err != nil {
			b.Fatal(err)
		}
		if err := r.syncAtlas(&r.color, s.ColorAtlas, formatR8G8B8A8Unorm); err != nil {
			b.Fatal(err)
		}
		if err := r.drawScene(s, &c.b, c.rtv, c.srv); err != nil {
			b.Fatal(err)
		}
	}
	draw()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		draw()
	}
	b.StopTimer()
}
