package app

import (
	"image"
	"os"
	"testing"
)

func TestDecodePreviewPosterSkipsBlackFrame0On3400422354(t *testing.T) {
	p := `D:\Steam\steamapps\workshop\content\431960\3400422354\preview.gif`
	if _, err := os.Stat(p); err != nil {
		t.Skip("local workshop 3400422354 preview.gif not present")
	}
	img, w, h, err := decodePreviewPosterImage(p)
	if err != nil {
		t.Fatalf("decodePreviewPosterImage: %v", err)
	}
	rgba, ok := img.(*image.RGBA)
	if !ok {
		t.Fatalf("expected *image.RGBA, got %T", img)
	}
	luma := sampleRGBALuma(rgba)
	if luma < 18 {
		t.Fatalf("expected non-black poster frame, got luma=%.2f (%dx%d)", luma, w, h)
	}
	t.Logf("3400422354 poster picked lit frame: %dx%d luma=%.2f", w, h, luma)
}
