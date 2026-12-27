package d3d11

import (
	"bytes"
	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
	"runtime"
	"strings"
	"testing"
)

func TestBackBufferSampling(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("MYGO_D3D_COMPAT", "0")
	s := gputest.Scene()
	r, err := New(hiddenWindow(t, s.Width, s.Height))
	if err != nil {
		t.Skip(err)
	}
	defer r.Release()
	if err := r.resize(s.Width, s.Height); err != nil {
		if strings.Contains(err.Error(), "0x887a0022") {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	if r.backSource == 0 {
		t.Skip("driver requires copy")
	}
	if r.grab.tex != 0 || len(r.b.Backdrops) == 0 {
		t.Fatal("expected direct backdrop without copy texture")
	}
	direct, _ := r.readBack(t)
	free(&r.backSource)
	r.held = false
	if err := r.draw(s); err != nil {
		t.Fatal(err)
	}
	copied, _ := r.readBack(t)
	if r.grab.tex == 0 || !bytes.Equal(direct, copied) {
		t.Fatal("direct and copied pixels differ")
	}
}

func TestCachedBackdropPixels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gputest.Scene()
	r, err := New(hiddenWindow(t, s.Width, s.Height))
	if err != nil {
		t.Skip(err)
	}
	defer r.Release()
	r.w, r.h, r.bw, r.bh = s.Width, s.Height, s.Width, s.Height
	var c canvasTexture
	defer freeCanvas(&c)
	if err := r.newTarget(&c.texture, s.Width, s.Height, true); err != nil {
		t.Fatal(err)
	}
	if err := r.syncAtlas(&r.mask, s.MaskAtlas, formatR8Unorm); err != nil {
		t.Fatal(err)
	}
	if err := r.syncAtlas(&r.color, s.ColorAtlas, formatR8G8B8A8Unorm); err != nil {
		t.Fatal(err)
	}
	draw := func(src uintptr) []byte {
		t.Helper()
		r.frame++
		r.used = 0
		if err := r.drawScene(s, &c.b, c.rtv, src); err != nil {
			t.Fatal(err)
		}
		pix, _, err := r.readTexture(c.tex)
		if err != nil {
			t.Fatal(err)
		}
		return pix
	}
	want := draw(0)
	if r.used == 0 || r.grab.tex == 0 {
		t.Fatal("missing blur or backdrop")
	}
	if got := draw(c.srv); !bytes.Equal(want, got) {
		t.Fatal("reused frame differs from uncached copy path")
	}
	if r.blurTmp[0].lastFrame == r.frame {
		t.Fatal("repeated static blur")
	}
	gputest.Compare(t, "cached-backdrop", want, s.Width*4, s)
}

func TestStaticBlurReuse(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, err := New(hiddenWindow(t, 64, 64))
	if err != nil {
		t.Skip(err)
	}
	defer r.Release()
	img := scene.NewImageRGBA(64, 64, make([]byte, 64*64*4))
	draw := func(blur float32, hit bool) {
		t.Helper()
		r.frame++
		r.used = 0
		bk := scene.BackdropOf(scene.Rect{W: 64, H: 64}, blur, 64, 64)
		if r.blurImage(img, bk) == 0 || r.used != 1 || r.blurred[0].lastFrame != r.frame {
			t.Fatal("missing result")
		}
		if (r.blurTmp[0].lastFrame != r.frame) != hit {
			t.Fatalf("frame %d expected cache hit %v", r.frame, hit)
		}
	}
	draw(6, false)
	draw(6, true)
	img.Pix[3] = 255
	img.Changed()
	draw(6, false)
	draw(7, false)
	draw(7, true)
	img = scene.NewImageRGBA(64, 64, img.Pix)
	draw(7, false)
	r.Idle()
	draw(7, false)
}
