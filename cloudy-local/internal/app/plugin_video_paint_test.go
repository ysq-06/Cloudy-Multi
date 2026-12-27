package app

import (
	"context"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	v12plugin "netease-music-mygo/internal/plugin"
)

// Contain and thumbnail decoding must use the dimensions of the actual
// raw RGBA output, including FFmpeg builds that print color metadata.
func TestPluginVideoRawFrameSize(t *testing.T) {
	header := "Input #0, mov\n  Stream #0:0: Video: rawvideo, rgba, 12x10\nOutput #0, rawvideo, to 'pipe:1':\n  Stream #0:0: Video: rawvideo (RGBA / 0x41424752), "
	for _, format := range []string{"rgba", "rgba(pc, gbr/unknown/unknown, progressive)"} {
		w, h, err := readRawFrameSize(strings.NewReader(header+format+", 270x480 [SAR 1:1 DAR 9:16], 60 fps\n"), 640, 480)
		if err != nil || w != 270 || h != 480 {
			t.Fatalf("size %dx%d: %v", w, h, err)
		}
	}
	for _, bad := range []string{"rgba, 640x481", "rgba, 0x12", "bgra, 8x8"} {
		if _, _, err := readRawFrameSize(strings.NewReader(header+bad), 640, 480); err == nil {
			t.Fatal(bad)
		}
	}
}

// Wallpaper delivery repaints without rebuilding the page. Even a forced
// paint while covered must preserve the last frame for the first Alt+Tab.
func TestPluginVideoRepaintAndResume(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	m := newPluginBackdropManager(func() {})
	e := &pluginBackdropEntry{mgr: m, effectiveKind: "video", videoEngine: "ffmpeg",
		spec: v12plugin.HostBackdropSpec{Kind: "video", Opacity: 1, FPS: 120}}
	defer e.stopVideo()
	send := func(channel int) {
		frame := e.takeRGBA(4, 4)
		clear(frame.Pix)
		for i := 0; i < len(frame.Pix); i += 4 {
			frame.Pix[i+channel], frame.Pix[i+3] = 255, 255
		}
		e.postRGBA(frame)
	}
	send(0)
	builds := 0
	var invalidate func()
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		invalidate = c.Invalidate
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			a.paintPluginBackdropEntry(p, r, e, ui.Transparent, ui.Transparent, 1, false)
		})
	}, 32, 32)
	tt.Frame()
	baseline := builds
	first := e.videoFrame
	if first == nil || tt.Image().RGBAAt(16, 16).R != 255 || tt.FramePending() {
		t.Fatal("initial video frame not stable")
	}
	send(1)
	send(2)
	tt.Advance(40 * time.Millisecond)
	if builds != baseline || e.videoFrame != first || tt.Image().RGBAAt(16, 16).B != 255 {
		t.Fatalf("video repaint rebuilt the view or lost latest frame: builds=%d, want %d", builds, baseline)
	}
	a.mainOccluded = true
	m.setHidden(true)
	tt.Frame()
	if tt.Image().RGBAAt(16, 16).B != 255 || tt.FramePending() {
		t.Fatal("covered frame blanked or scheduled animation")
	}
	a.mainOccluded = false
	m.setHidden(false)
	tt.Frame()
	if tt.Image().RGBAAt(16, 16).B != 255 {
		t.Fatal("first restored frame lost its backdrop")
	}
	baseline = builds
	invalidate()
	send(0)
	tt.Advance(40 * time.Millisecond)
	if builds <= baseline || tt.Image().RGBAAt(16, 16).R != 255 {
		t.Fatal("video wake swallowed a pending view change")
	}
}

// Only superseded software buffers may be recycled. A paused worker
// must remain cancellable without reading or publishing more pixels.
func TestPluginVideoBuffersAndPause(t *testing.T) {
	e := &pluginBackdropEntry{effectiveKind: "video", startedAt: time.Now()}
	a := e.takeRGBA(2, 2)
	e.postRGBA(a)
	e.currentBitmap(time.Now(), false)
	b := e.takeRGBA(2, 2)
	if a == b {
		t.Fatal("reused live bitmap")
	}
	e.postRGBA(b)
	e.currentBitmap(time.Now(), false)
	if e.takeRGBA(2, 2) != a {
		t.Fatal("old frame was not recycled")
	}
	e.audioPaused.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !e.isIdle(time.Now()) || e.waitVideoActive(ctx) {
		t.Fatal("paused decoder ran")
	}
	e.stopVideo()
	e.postRGBA(image.NewRGBA(image.Rect(0, 0, 2, 2)))
	if e.pendingRGBA != nil || e.videoFrame != nil {
		t.Fatal("late frame revived stopped decoder")
	}
}
