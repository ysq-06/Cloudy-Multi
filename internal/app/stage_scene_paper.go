package app

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func init() {
	sceneDraw[setNote] = (*sceneG).drawNote
	sceneDraw[setStrands] = (*sceneG).drawStrands
	sceneDraw[setClip] = (*sceneG).drawClip
}

type (
	sceneStrandsKey   float64
	sceneNewsprintKey struct{}
)

func (g *sceneG) doodle(kind int, x, y, size, q float64, c ui.Color) {
	var p ui.Path
	switch kind {
	case 0:
		p.MoveTo(0, f32(-size))
		for i := 1; float64(i) <= 10*q; i++ {
			a, r := -math.Pi/2+float64(i)*math.Pi*0.8, size
			if i%2 != 0 {
				r *= 0.4
			}
			p.LineTo(f32(math.Cos(a)*r), f32(math.Sin(a)*r))
		}
	case 1:
		p.MoveTo(f32(-size), 0).LineTo(f32(-size+size*2*q), 0)
		if q > 0.7 {
			p.MoveTo(f32(size), 0).LineTo(f32(size*0.55), f32(-size*0.4))
			p.MoveTo(f32(size), 0).LineTo(f32(size*0.55), f32(size*0.4))
		}
	default:
		ellipseArc(&p, size*1.3, size*0.7, math.Pi*2*q)
		g.in(sim{x: x, y: y, r: -0.2, s: 1}, func() { g.p.StrokePath(&p, 2.2, g.col(c)) })
		return
	}
	g.in(simT(x, y), func() { g.p.StrokePath(&p, 2.2, g.col(c)) })
}

// drawNote is 横线纸: ruled paper with pen marks and a strip of tape.
func (g *sceneG) drawNote(si int) {
	W, H, t := g.W, g.H, g.t
	txt, inv, tape := ui.Hex("#1f2a5a"), ui.Hex("#fffaf0"), g.pal.b.Mix(white, 0.12)
	g.fillBg(ui.Hex("#f6f3ea"))
	g.grain(0.05)
	g.drawShots(si, func(s *sceneShot, L *sceneLayout, xf shotXf, _ [2]float64) []scenePan {
		flow := g.fl(s, 1, xf)
		g.in(flow, func() {
			rh, e := max(28, H*0.075), g.stag(s, 0, 0.5)
			for y := -H * 0.2; y < H*1.2; y += rh {
				g.rect(-W*0.2, y, W*1.4*e, 1.2, ui.Hex("#8fa9d6").Alpha(0.55))
			}
			g.rect(W*0.12, -H*0.2, 1.5, H*1.4*e, ui.Hex("#d9534f").Alpha(0.6))
			for i := range 3 {
				g.circle(W*0.05, H*(0.22+float64(i)*0.28), max(7, H*0.018), ui.Hex("#ddd7c8"))
				q := g.stag(s, 0.15+float64(i)*0.12, 0.3)
				if q > 0 {
					r := func(o float64) float64 { return rnd(s.seed*3+float64(i), o) }
					g.doodle((s.idx+i)%3, W*(0.18+r(1)*0.72), H*(0.12+r(2)*0.76), min(W, H)*(0.035+r(3)*0.03), q, ui.Hex("#2f4ea8").Alpha(0.8))
				}
			}
			m := min(W, H)
			q := g.stag(s, 0.2, 0.4)
			g.withAlpha(clamp(q*3, 0, 1), func() {
				if s.idx%2 == 0 {
					x, y := g.aside(L, s, 60)
					g.coffeeRing(x, y, m*0.11, s.seed)
				}
				switch s.idx % 3 {
				case 1:
					g.paperclip(W*(0.7+rnd(s.seed, 62)*0.15), m*0.07, m*0.22, (rnd(s.seed, 63)-0.5)*0.3)
				case 2:
					x, y := g.aside(L, s, 64)
					g.correction(x, y, m*0.32, (rnd(s.seed, 66)-0.5)*0.12, q)
				}
				g.margin(W*0.9, H*0.08)
			})
		})
		e := g.stag(s, 0.03, 0.35)
		if L == nil || e <= 0 {
			return nil
		}
		ph, dr := rnd(s.seed, 54)*6, g.drift()
		var x, y, a, w, h float64
		switch s.idx % 3 {
		case 0:
			x = L.bcx() + L.bw()*0.18
			y = mix(L.y0, L.y1, 0.68) + math.Sin(t*0.6+ph)*L.bh()*0.08*dr
			a, w, h = -0.04, L.bw()*0.9*e, L.bh()*0.55
		case 1:
			x, y = L.bcx(), L.bcy()
			a = -0.5 + math.Sin(t*0.3+ph)*0.04*dr
			w, h = math.Hypot(L.bw(), L.bh())*1.1*e, max(L.f*1.1, L.bh()*0.5)
		default:
			x, y = L.x0+L.bw()*0.25, L.bcy()-L.bh()*0.1
			a, w, h = 0.08, L.bw()*0.7*e, L.bh()*0.6
		}
		f := flow.of(L.frame()).of(sim{x: x, y: y, r: a * s.lean, s: 1})
		// The tape is drawn whole and stretched out by e: a path that
		// keeps its shape is filled from a mask made once.
		w /= e
		edge := min(h*0.12, w/2)
		var path ui.Path
		path.MoveTo(f32(-w/2), f32(-h/2))
		for i := 1; i <= 6; i++ {
			path.LineTo(f32(-w/2+float64(i%2)*edge), f32(-h/2+h*float64(i)/6))
		}
		path.LineTo(f32(w/2), f32(h/2))
		for i := 1; i <= 6; i++ {
			path.LineTo(f32(w/2-float64(i%2)*edge), f32(h/2-h*float64(i)/6))
		}
		g.in(f, func() {
			g.p.Transform(ui.Scaling(f32(e), 1), 0, 0, func() { g.p.FillPath(path.Close(), g.col(tape)) })
		})
		w, edge = w*e, edge*e
		g.in(f, func() { g.staple(-w/2+edge*3, -h*0.1, min(h*0.45, 26), 1.4) })
		return []scenePan{pan(f, -w/2+edge, -h/2, w-2*edge, h, 0)}
	}, func(s *sceneShot, L *sceneLayout, inverse bool, par [2]float64) {
		c, accent := txt, g.pal.b
		if inverse {
			c, accent = inv, inv
		} else {
			g.misreg = penRed.Alpha(0.2)
		}
		g.drawLine(s, L, setNote, c, accent, accent, par)
		g.misreg = ui.Color{}
		// Over the words, in a panel too: the words there are drawn
		// again over the first marks.
		g.penMarks(s, L)
	}, txt)
	g.curl(min(W, H)*0.09, ui.Hex("#f6f3ea"))
	g.paperWear(0.35, 0.12)
	g.vignette(0.24, ui.Hex("#3a2a14"))
}

type sceneStrand struct {
	x, y, dx, dy, length, width float64
}

func (g *sceneG) strands(seed float64) *[10]sceneStrand {
	return sceneCached(g, sceneStrandsKey(seed), func() *[10]sceneStrand { return g.makeStrands(seed) })
}

func (g *sceneG) makeStrands(seed float64) *[10]sceneStrand {
	a := new([10]sceneStrand)
	length := math.Hypot(g.W, g.H)
	for i := range a {
		r := func(o float64) float64 { return rnd(seed*11+float64(i), o) }
		sn, cs := math.Sincos(r(1) * math.Pi)
		width := 0.9
		if r(4) < 0.25 {
			width = 2.4
		}
		a[i] = sceneStrand{
			x: r(2)*g.W - cs*length, y: r(3)*g.H - sn*length,
			dx: cs, dy: sn, length: length * 2, width: width,
		}
	}
	return a
}

func (g *sceneG) strandField(s *sceneShot, ink ui.Color) {
	a := g.strands(s.seed)
	speed := clamp(pace(s)*0.45, 0.5, 1.6)
	k := min(0.6, pace(s)*0.4) / float64(len(a))
	for i, ln := range a {
		p := 1.0
		if !g.still {
			p = eio((g.t - s.t0 - float64(i)*k) / speed)
		}
		if p <= 0 {
			continue
		}
		length := ln.length * p
		x0, y0 := ln.x, ln.y
		c, w := ink, ln.width
		if i < 2 {
			c, w = g.pal.b, 1.6
		}
		g.segment(x0, y0, x0+ln.dx*length, y0+ln.dy*length, w, c)
		if i < 2 {
			for d := 14.0; d < length; d += 30 {
				x, y := x0+ln.dx*d, y0+ln.dy*d
				g.segment(x-4.5, y-4.5, x+4.5, y+4.5, w, c)
				g.segment(x+4.5, y-4.5, x-4.5, y+4.5, w, c)
			}
		}
	}
}

// drawStrands is 线场: wires sweep over paper under a broad ink block.
func (g *sceneG) drawStrands(si int) {
	W, H, t := g.W, g.H, g.t
	txt, inv, ink := ui.Hex("#221e1a"), ui.Hex("#efe8d6"), ui.Hex("#2a2520")
	g.fillBg(ui.Hex("#ebe4d3"))
	g.grain(0.07)
	g.drawShots(si, func(s *sceneShot, L *sceneLayout, xf shotXf, _ [2]float64) []scenePan {
		if e := g.stag(s, 0, 0.6); e > 0 {
			text := s.wm
			if L != nil {
				text = strings.TrimSpace(s.words[s.hero].text)
			}
			r, _ := utf8.DecodeRuneInString(text)
			if text == "" {
				r = '信'
			}
			g.in(g.fl(s, e, xf), func() {
				g.word(g.plan.text(string(r)), H*1.15, W*(0.25+rnd(s.seed, 8)*0.5)+(t-s.t0)*6*g.drift(), H*0.5, 0, 1, ink.Alpha(f32(0.075*e)))
			})
		}
		flow := g.fl(s, 1, xf)
		g.in(flow, func() {
			g.strandField(s, ink)
			m, q := min(W, H), g.stag(s, 0.2, 0.4)
			x, y := g.aside(L, s, 70)
			g.withAlpha(clamp(q*3, 0, 1), func() {
				switch s.idx % 3 {
				case 0:
					g.polaroid(x, y, m*0.3, (rnd(s.seed, 72)-0.5)*0.3, q)
				case 2:
					g.sticky(x, y, m*0.2, (rnd(s.seed, 73)-0.5)*0.25, q)
				}
			})
		})
		e := g.stag(s, 0.04, 0.35)
		if L == nil || e <= 0 {
			return nil
		}
		ph, dr := rnd(s.seed, 26)*6, g.drift()
		f := flow.of(L.frame())
		var p scenePan
		switch s.idx % 3 {
		case 0:
			if L.column {
				x := L.bcx() + math.Sin(t*0.7+ph)*L.f*0.2*dr
				p = pan(f, x, L.y0-L.bh()*0.3, W*1.2*e, L.bh()*1.6, 0)
			} else {
				y := mix(L.y0, L.y1, 0.5+rnd(s.seed, 27)*0.12) + math.Sin(t*0.8+ph)*L.bh()*0.12*dr
				p = pan(f, L.x0-L.bw()*0.4, y, L.bw()*1.8, H*e, 0)
			}
		case 1:
			h := L.bh() * 0.6
			if L.column {
				h = L.bw() * 0.6
			}
			f = f.of(sim{x: L.bcx(), y: L.bcy(), r: s.lean * (-0.55 + rnd(s.seed, 28)*0.2), s: 1})
			p = pan(f, -W*0.9*e, h*0.25+math.Sin(t*0.6+ph)*h*0.25*dr, W*1.8*e, h, 0)
		default:
			p = pan(f, L.bcx()+math.Sin(t*0.5+ph)*L.f*0.25*dr, L.bcy(), W*e, H*e, 0)
		}
		g.fillPan(p, ink)
		return []scenePan{p}
	}, func(s *sceneShot, L *sceneLayout, inverse bool, par [2]float64) {
		c, hero := txt, g.pal.b
		if inverse {
			c, hero = inv, hero.Mix(white, 0.3)
		} else {
			g.misreg = penRed.Alpha(0.2)
		}
		g.drawLine(s, L, setStrands, c, hero, g.pal.b, par)
		g.misreg = ui.Color{}
		g.pinned(s, L)
	}, txt)
	g.paperWear(0.32, 0.18)
	g.vignette(0.4, ui.Hex("#3a2a14"))
}

// newsprint makes the columns and their rules once for the stage's size.
func (g *sceneG) newsprint() *ui.Bitmap {
	return sceneCached(g, sceneNewsprintKey{}, g.makeNewsprint)
}

func (g *sceneG) makeNewsprint() *ui.Bitmap {
	W, H := g.W, g.H
	img := image.NewNRGBA(image.Rect(0, 0, int(math.Ceil(W)), int(math.Ceil(H))))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{231, 227, 218, 255}), image.Point{}, draw.Src)
	ink := image.NewUniform(color.NRGBA{A: 0x18})
	rule := image.NewUniform(color.NRGBA{A: 0x2a})
	box := func(x, y, w, h float64) image.Rectangle {
		return image.Rect(int(math.Round(x)), int(math.Round(y)), int(math.Round(x+w)), int(math.Round(y+h)))
	}
	cols := max(3, int(math.Round(W/220)))
	cw := W / float64(cols)
	for col := range cols {
		for y, i := H*0.06, 0; y < H*0.96; y, i = y+9, i+1 {
			if rnd(float64(col*97+i), 1) < 0.06 {
				y += 14
				continue
			}
			w := max(0, cw-24)
			if rnd(float64(col*97+i), 2) < 0.15 {
				w *= rnd(float64(col), float64(i))*0.8 + 0.1
			}
			draw.Draw(img, box(float64(col)*cw+12, y, w, 3), ink, image.Point{}, draw.Over)
		}
	}
	for col := 1; col < cols; col++ {
		draw.Draw(img, box(float64(col)*cw, H*0.05, 1, H*0.9), rule, image.Point{}, draw.Over)
	}
	return ui.NewBitmap(img)
}

type (
	sceneTornKey  struct{ seed, w, h float64 }
	sceneTornsKey struct{}
)

func (g *sceneG) torn(w, h, seed float64) *ui.Path {
	torn := sceneCached(g, sceneTornsKey{}, func() map[sceneTornKey]*ui.Path { return map[sceneTornKey]*ui.Path{} })
	key := sceneTornKey{seed, w, h}
	if p := torn[key]; p != nil {
		return p
	}
	const n = 10
	p := new(ui.Path)
	for i := range n {
		x, y := -w/2+w*float64(i)/n, -h/2+(rnd(seed, float64(i))-0.5)*h*0.06
		if i == 0 {
			p.MoveTo(f32(x), f32(y))
		} else {
			p.LineTo(f32(x), f32(y))
		}
	}
	for i := range n {
		p.LineTo(f32(w/2+(rnd(seed, float64(i+20))-0.5)*w*0.04), f32(-h/2+h*float64(i)/n))
	}
	for i := range n {
		p.LineTo(f32(w/2-w*float64(i)/n), f32(h/2+(rnd(seed, float64(i+40))-0.5)*h*0.06))
	}
	for i := range n {
		p.LineTo(f32(-w/2+(rnd(seed, float64(i+60))-0.5)*w*0.04), f32(h/2-h*float64(i)/n))
	}
	if len(torn) >= 400 {
		clear(torn)
	}
	torn[key] = p.Close()
	return p
}

func (g *sceneG) scraps(s *sceneShot, flow sim) {
	W, H := g.W, g.H
	cols := [5]ui.Color{white, ui.Hex("#cdb48a"), g.pal.a, white, ui.Hex("#efe8d8")}
	for i, c := range cols {
		q := g.stag(s, float64(i)*0.1, 0.12)
		if q <= 0 {
			continue
		}
		r := func(o float64) float64 { return rnd(s.seed*7+float64(i), o) }
		w := min(W, H) * mix(0.22, 0.42, r(1))
		h := w * mix(0.45, 0.9, r(2))
		f := flow.of(sim{
			x: W * (0.08 + r(3)*0.84), y: H * (0.1 + r(4)*0.8),
			r: (r(5) - 0.5) * 0.5, s: mix(1.25, 1, eoc(q*1.6)),
		})
		p := g.torn(w, h, s.seed+float64(i))
		g.withAlpha(clamp(q*6, 0, 1), func() {
			g.in(f, func() {
				g.in(simT(5, 7), func() { g.p.FillPath(p, g.col(black.Alpha(0.22))) })
				g.p.FillPath(p, g.col(c))
				if i%2 == 0 {
					ink := ui.Hex("#00000030")
					g.rect(-w*0.38, -h*0.3, w*0.76, h*0.1, ink)
					for j := 1; j < 4; j++ {
						g.rect(-w*0.38, -h*0.3+float64(j)*h*0.17, w*0.6, h*0.05, ink)
					}
				}
			})
		})
	}
}

// drawClip is 剪报拼贴: torn scraps fall over newsprint and cut across the words.
func (g *sceneG) drawClip(si int) {
	W, H, t := g.W, g.H, g.t
	ink := ui.Hex("#141414")
	g.image(g.newsprint(), ui.Rect{}, 0, 0, W, H, false, white)
	g.grain(0.1)
	g.drawShots(si, func(s *sceneShot, L *sceneLayout, xf shotXf, _ [2]float64) []scenePan {
		flow := g.fl(s, 1, xf)
		g.scraps(s, flow)
		if s.idx%3 != 0 {
			m, q := min(W, H), g.stag(s, 0.25, 0.3)
			x, y := g.aside(L, s, 80)
			g.in(flow, func() {
				g.withAlpha(clamp(q*3, 0, 1), func() {
					if s.idx%3 == 1 {
						g.halftone(x, y, m*0.42, m*0.32, (rnd(s.seed, 82)-0.5)*0.2, q)
					} else {
						g.stamp(x, y, m*0.2, (rnd(s.seed, 83)-0.5)*0.3, q, ui.Hex("#e7e3da"))
					}
				})
			})
		}
		q := g.stag(s, 0.02, 0.12)
		if L == nil || q <= 0 {
			return nil
		}
		dr, ph := g.drift(), rnd(s.seed, 55)*6
		kind := s.idx % 3
		var x, y, a, w, h float64
		switch kind {
		case 0:
			w, h = L.bw()*0.75, L.bh()*1.7
			x = L.x1 - w*0.32 + math.Sin(t*0.5+ph)*L.f*0.15*dr
			y, a = L.bcy()+L.bh()*0.1, 0.07
		case 1:
			w, h = L.bw()*1.4, L.bh()*0.62
			x = L.bcx()
			y = mix(L.y0, L.y1, 0.66) + math.Sin(t*0.6+ph)*L.bh()*0.08*dr
			a = -0.05
		default:
			w, h = L.bw()*0.6, L.bh()*1.6
			x = L.x0 + w*0.3 + math.Sin(t*0.5+ph)*L.f*0.15*dr
			y, a = L.bcy(), -0.1
		}
		f := flow.of(L.frame()).of(sim{x: x, y: y, r: a * s.lean, s: mix(1.2, 1, eoc(q*1.6))})
		p := g.torn(w, h, s.seed+71+float64(kind))
		g.in(simT(5, 7).of(f), func() { g.p.FillPath(p, g.col(black.Alpha(0.25))) })
		g.in(f, func() { g.p.FillPath(p, g.col(ink)) })
		return []scenePan{pan(f, -w*0.48, -h*0.47, w*0.96, h*0.94, 0)}
	}, func(s *sceneShot, L *sceneLayout, inverse bool, par [2]float64) {
		c, accent := ink, g.pal.b
		if inverse {
			c, accent = white, g.pal.a
		} else {
			g.misreg = ui.Hex("#1aa3c8").Alpha(0.22)
		}
		g.letters = g.ransom
		g.drawLine(s, L, setClip, c, accent, accent, par)
		g.letters, g.misreg = nil, ui.Color{}
		if s.idx%3 == 0 {
			g.rubberStamp(s, L)
		}
	}, ink)
	g.paperWear(0.3, 0.3)
	g.vignette(0.32, ui.Hex("#2a1e10"))
}
