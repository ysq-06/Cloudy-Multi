package app

import (
	"unicode/utf16"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"netease-music-mygo/internal/furigana"
)

func overlayRubyBand(size float32) float32 {
	return min(16, max(8, size*0.47)) + 2
}

// A fallback Japanese font can have taller line metrics than its em size.
func fitOverlayReading(text string, font ui.Font, width, height float32) (*ui.TextLayout, float32, float32) {
	for attempt := 0; ; attempt++ {
		l := ui.ShapeText(text, font, 0)
		w, h := l.Size()
		if (w <= width && h <= height) || attempt == 3 {
			return l, w, h
		}
		font.Size *= min(width/w, height/h) * 0.98
	}
}

// Use the base glyphs' UTF-16 positions, including any surrogate pairs.
// Adjacent readings share the intervening whitespace without overlapping.
func overlayRubyLayouts(text string, font ui.Font, vertical bool, spans []furigana.Span) []furiganaRuby {
	if len(spans) == 0 {
		return nil
	}
	units := len(utf16.Encode([]rune(text)))
	var coord func(int) float32
	if vertical {
		chars := []rune(text)
		axis := make([]float32, units+1)
		i := 0
		for _, piece := range deskPieces(chars, font.Size, font.Weight, font.Family) {
			end := i + utf16.RuneLen(chars[piece.at])
			axis[end] = axis[i] + piece.h
			i = end
		}
		coord = func(i int) float32 { return axis[min(units, max(0, i))] }
	} else {
		lay := ui.ShapeText(text, font, 0)
		coord = func(i int) float32 { return lay.Caret(i).X }
	}
	band := overlayRubyBand(font.Size)
	var out []furiganaRuby
	for i, sp := range spans {
		start, end := coord(sp.UTF16Start), coord(sp.UTF16End)
		if end <= start || sp.Reading == "" {
			continue
		}
		mid := (start + end) / 2
		ruby := ui.Font{Family: font.Family, Size: band - 2, Weight: 600, LineHeight: 1}
		if vertical {
			count := float32(utf8.RuneCountInString(sp.Reading))
			step := min(ruby.Size+1, (end-start)/count)
			ruby.Size = min(ruby.Size, step)
			y := mid - count*step/2
			for _, ch := range sp.Reading {
				l, w, h := fitOverlayReading(string(ch), ruby, band, step)
				out = append(out, furiganaRuby{layout: l, x: (band - w) / 2, y: y + (step-h)/2})
				y += step
			}
			continue
		}
		left, right := float32(0), coord(units)
		if i > 0 {
			left = (coord(spans[i-1].UTF16End) + start) / 2
		}
		if i+1 < len(spans) {
			right = (end + coord(spans[i+1].UTF16Start)) / 2
		}
		room := right - left
		if room <= 0 {
			continue
		}
		l, w, h := fitOverlayReading(sp.Reading, ruby, room, band)
		out = append(out, furiganaRuby{layout: l, x: max(left, min(mid-w/2, right-w)), y: (band - h) / 2})
	}
	return out
}

func (a *app) overlayRubies(text string, font ui.Font, vertical bool) []furiganaRuby {
	// Negative word counts distinguish these single-line and column layouts
	// from the full player's wrapped sweep layouts in the same bounded cache.
	key := sweepKey{text: text, size: font.Size, weight: font.Weight, family: font.Family, n: -1}
	if vertical {
		key.n = -2
	}
	if cached, ok := a.furiganaCache[key]; ok {
		return cached
	}
	out := overlayRubyLayouts(text, font, vertical, furigana.AnnotateLine(text))
	if a.furiganaCache == nil {
		a.furiganaCache = make(map[sweepKey][]furiganaRuby)
	}
	if len(a.furiganaCache) >= 128 {
		clear(a.furiganaCache)
	}
	a.furiganaCache[key] = out
	return out
}

func paintOverlayRubies(p *ui.Painter, r ui.Rect, items []furiganaRuby, dx, dy float32, ink, shadow ui.Color) {
	for _, rb := range items {
		x, y := r.X+rb.x-dx, r.Y+rb.y-dy
		if shadow.A > 0 {
			p.TextLayout(rb.layout, x+0.6, y+0.8, shadow)
		}
		p.TextLayout(rb.layout, x, y, ink)
	}
}

func (a *app) deskRubyStrip(c *ui.Context, m deskMain, look deskLook, vertical bool, alpha float32, oldOffset *float32) {
	if !m.kana || !a.settings.LyricFurigana || !a.settings.DeskFurigana {
		return
	}
	font := ui.Font{Family: a.deskFamily(), Size: m.size, Weight: 800}
	items := a.overlayRubies(m.text, font, vertical)
	if len(items) == 0 {
		return
	}
	w, baseH := a.deskShape(m, look, 0, false).Size()
	w, h := min(w, float32(deskRoom)), overlayRubyBand(m.size)
	if vertical {
		var tall float32
		for _, p := range deskPieces([]rune(m.text), m.size, 800, font.Family) {
			tall += p.h
		}
		w, h = h, min(tall, a.deskStandRoom())
	}
	pixel := float32(1)
	if vertical && m.scroll {
		pixel = a.deskPixel(c)
	}
	strip := ui.Box(c.Key("kana")).Size(w, h).Shrink(0).PassThrough().Opacity(alpha).Clip()
	if !vertical {
		// Reclaim the column gap and unused leading above the main glyphs.
		leading := min(m.size*0.20, max(0, (baseH-m.size)/2))
		top := float32(0)
		if m.reading == "" && look.pill.A > 0 {
			top = -5
		}
		strip.Margin(top, 0, -3-leading, 0)
	}
	strip.Draw(func(p *ui.Painter, r ui.Rect) {
		var dx, dy float32
		if m.scroll {
			dx = a.deskSlider.off
			if oldOffset != nil {
				dx = *oldOffset
			}
			if vertical {
				dy, dx = deskSnap(dx, pixel), 0
			}
		}
		paintOverlayRubies(p, r, items, dx, dy, look.sung, look.edge)
	})
}
