package text

import (
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func TestTrimAtlasesShrinksAndKeepsLastFrame(t *testing.T) {
	s := newSystem()
	s.MaskAtlas = scene.NewAtlas(1, 4096, 4096)
	s.ColorAtlas = scene.NewAtlas(4, 2048, 2048)

	// Insert one glyph-sized rect in the color atlas marked as used on frame 0.
	x, y, ok := s.ColorAtlas.Alloc(16, 16)
	if !ok {
		t.Fatal("alloc failed")
	}
	pix := make([]byte, 16*16*4)
	pix[0], pix[1], pix[2], pix[3] = 9, 8, 7, 255
	s.ColorAtlas.Put(x, y, 16, 16, pix, 16*4)
	key := glyphKey{scale: 256, id: 1}
	s.glyphs[key] = &atlasEntry{
		GlyphImage: GlyphImage{OK: true, Colored: true, X: uint16(x), Y: uint16(y), W: 16, H: 16},
		used:       0,
	}
	s.EndFrame() // advances s.frame from 0 -> 1

	s.TrimAtlases()
	if s.ColorAtlas.W != 1024 || s.ColorAtlas.H != 1024 {
		t.Fatalf("ColorAtlas not shrunk: %dx%d", s.ColorAtlas.W, s.ColorAtlas.H)
	}
	if s.MaskAtlas.W != 2048 || s.MaskAtlas.H != 2048 {
		t.Fatalf("MaskAtlas not shrunk to 4 MiB floor: %dx%d", s.MaskAtlas.W, s.MaskAtlas.H)
	}
	e, ok := s.glyphs[key]
	if !ok {
		t.Fatal("last frame glyph was evicted during trim")
	}
	off := (int(e.Y)*s.ColorAtlas.W + int(e.X)) * 4
	if got := s.ColorAtlas.Pix[off : off+4]; got[0] != 9 || got[1] != 8 || got[2] != 7 || got[3] != 255 {
		t.Fatalf("moved glyph pixel = %v, want [9 8 7 255]", got)
	}
}
