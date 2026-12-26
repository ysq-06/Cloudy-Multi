//go:build windows

package app

import (
	"os"
	"testing"

	v12plugin "netease-music-mygo/internal/plugin"
)

func TestMFDecoderOn3397124719ScenePkg(t *testing.T) {
	pkgPath := `D:\Steam\steamapps\workshop\content\431960\3397124719\scene.pkg`
	if _, err := os.Stat(pkgPath); err != nil {
		t.Skip("local workshop 3397124719 not present")
	}
	media, err := v12plugin.ExtractScenePkgMedia(pkgPath, t.TempDir())
	if err != nil {
		t.Fatalf("ExtractScenePkgMedia: %v", err)
	}
	if media.Kind != "video" {
		t.Fatalf("expected video, got %+v", media)
	}
	reader, err := openMFVideoReader(media.Path, pluginVideoMaxW, pluginVideoMaxH)
	if err != nil {
		t.Fatalf("openMFVideoReader: %v", err)
	}
	defer reader.close()

	img, eof, err := reader.nextFrame(pluginVideoMaxW, pluginVideoMaxH)
	if err != nil {
		t.Fatalf("nextFrame: %v", err)
	}
	if eof || img == nil {
		t.Fatalf("unexpected eof=%v img=%v", eof, img)
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > pluginVideoMaxW || b.Dy() > pluginVideoMaxH {
		t.Fatalf("unexpected frame bounds: %v", b)
	}
	var nonZero int
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 || img.Pix[i+1] != 0 || img.Pix[i+2] != 0 {
			nonZero++
		}
	}
	if nonZero == 0 {
		t.Fatalf("decoded frame is completely black")
	}
	t.Logf("MF decoded 3397124719 frame: src=%dx%d dst=%dx%d stride=%d fps=%.2f nonZero=%d",
		reader.srcW, reader.srcH, b.Dx(), b.Dy(), reader.stride, reader.fps, nonZero)
}

func TestDecodeVideoFirstFrameOnLocalE4Videos(t *testing.T) {
	items, err := v12plugin.ScanLocalMedia(`E:\4`, []string{`E:\4`})
	if err != nil {
		t.Skipf("local E:\\4 not present or unreadable: %v", err)
	}
	tested := 0
	for _, it := range items {
		if it.DirectMediaKind() != "video" {
			continue
		}
		if it.PreviewPath != "" {
			t.Fatalf("expected empty PreviewPath for standalone video %q, got %q", it.FilePath, it.PreviewPath)
		}
		img, w, h, err := decodeVideoFirstFrame(it.FilePath, "", 640, 480)
		if err != nil {
			t.Fatalf("decodeVideoFirstFrame(%q): %v", it.FilePath, err)
		}
		if img == nil || w <= 0 || h <= 0 || w > 640 || h > 480 {
			t.Fatalf("unexpected thumbnail size for %q: img=%v %dx%d", it.FilePath, img, w, h)
		}
		t.Logf("first-frame thumb for %q: %dx%d", it.Title, w, h)
		tested++
	}
	if tested == 0 {
		t.Skip("no local video files found under E:\\4")
	}
}

func TestMFVideoCapPreservesSpeed(t *testing.T) {
	path := `D:\Steam\steamapps\workshop\content\431960\3708869407\stormlight-over-fields.3840x2160.mp4`
	if _, err := os.Stat(path); err != nil {
		t.Skip("workshop video unavailable")
	}
	for _, capFPS := range []int{24, 60} {
		r, err := openMFVideoReader(path, 320, 180)
		if err != nil {
			t.Fatal(err)
		}
		defer r.close()
		c := newMFFrameClock(r.fps, capFPS)
		var first int64
		for i := 0; i <= min(30, capFPS); i++ {
			img, eof, err := r.nextCappedFrame(320, 180, &c)
			if err != nil || eof || img == nil {
				t.Fatalf("frame %d: eof=%v err=%v", i, eof, err)
			}
			if i == 0 {
				first = c.last
			}
		}
		if elapsed := c.last - first; elapsed < 9_990_000 || elapsed > 10_010_000 {
			t.Fatalf("cap %d: expected one second of source PTS, got %d ticks", capFPS, elapsed)
		}
	}
}
