//go:build windows && (amd64 || arm64)

package text

import (
	"runtime"
	"testing"
)

// A stored lyric run may outlive several generations of the font cache.
func TestRetainedDirectWriteGlyph(t *testing.T) {
	s := newSystem()
	l := s.Shape(Params{Text: "A中", Style: Style{Size: 32}})
	e, ok := s.eng.(*dwrite)
	if !ok {
		t.Skip("DirectWrite unavailable")
	}
	g := l.Lines[0].Glyphs[0]
	for i := 0; i < 3; i++ {
		for j := 0; j <= maxFonts; j++ {
			e.fontOf(g.Font.native, float32(48+j))
		}
		s.EndFrame()
		if e.fontCount() != 0 {
			t.Fatal("font cache was not evicted")
		}
		runtime.GC()
		for _, glyph := range l.Lines[0].Glyphs {
			if !s.Glyph(glyph.Font, glyph.ID, 1, 0, 0, false).OK {
				t.Fatal("retained glyph lost after eviction")
			}
		}
	}
}
