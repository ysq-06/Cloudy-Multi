package app

import (
	"bytes"
	"crypto/rand"
	"image"
	"image/png"
	"testing"
)

func TestShrinkPluginCover(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1200, 1200))
	if _, err := rand.Read(src.Pix); err != nil {
		t.Fatal(err)
	}
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 255
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}
	if raw.Len() <= pluginCoverMaxBytes {
		t.Fatalf("expected test PNG > %d bytes, got %d", pluginCoverMaxBytes, raw.Len())
	}
	out := shrinkPluginCover(raw.Bytes())
	if len(out) >= raw.Len() {
		t.Fatalf("expected shrunk cover smaller than %d, got %d", raw.Len(), len(out))
	}
	cfg, fmtName, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if fmtName != "jpeg" || cfg.Width > pluginCoverMaxDim || cfg.Height > pluginCoverMaxDim {
		t.Fatalf("unexpected shrunk image: %s %dx%d", fmtName, cfg.Width, cfg.Height)
	}
	t.Logf("shrunk %d bytes -> %d bytes (%s %dx%d)", raw.Len(), len(out), fmtName, cfg.Width, cfg.Height)
}
