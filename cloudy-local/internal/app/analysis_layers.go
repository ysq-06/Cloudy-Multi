package app

import (
	"github.com/egoist/mygo/ui"
	"math"
	"time"
)

// Each layer owns a single texture, refreshed only when the data it shows
// changes. Position is independent of the texture for moving objects.
type anLayer[K comparable] struct {
	canvas      *ui.Canvas
	key         K
	w, h, scale float32
	bakedAt     time.Time
}

func (l *anLayer[K]) clear() { *l = anLayer[K]{} }

func (l *anLayer[K]) draw(p *ui.Painter, r ui.Rect, key K, paint func(*ui.Painter, ui.Rect)) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	scale := p.Scale()
	if l.canvas == nil || l.key != key || l.w != r.W || l.h != r.H || l.scale != scale {
		w, h := int(math.Ceil(float64(r.W*scale))), int(math.Ceil(float64(r.H*scale)))
		if l.canvas != nil {
			if oldW, oldH := l.canvas.Size(); oldW != w || oldH != h {
				l.clear()
			}
		}
		if l.canvas == nil {
			l.canvas = ui.NewCanvas(w, h)
		}
		l.key, l.w, l.h, l.scale = key, r.W, r.H, scale
		l.bakedAt = p.Now()
		l.canvas.DrawScaled(p, scale, func(cp *ui.Painter) { paint(cp, ui.Rect{W: r.W, H: r.H}) })
	}
	p.ImageRegion(l.canvas.Bitmap(), ui.Rect{W: r.W * scale, H: r.H * scale}, r, ui.ImageOptions{})
}

// anLiveGlassInterval caps re-baking of analysis glass cards over animated
// plugin backdrops (~25 FPS) while spectrum and VU meters keep running at 60 FPS.
const anLiveGlassInterval = 40 * time.Millisecond

type anHistoryKey struct {
	i, n   int
	at     time.Time
	songOK bool
	lufs   float64
	accent ui.Color
	s      float32
}

type anGlassKey struct {
	w, h                   float32
	rect                   ui.Rect
	radii                  [4]float32
	glass                  barGlass
	frosted, accelerated   bool
	background             *ui.Canvas
	at                     time.Time
	pluginEnt              *pluginBackdropEntry
	pluginBmp              *ui.Bitmap
	pluginSeq              uint64
	pluginAlpha, pluginDim float32
	pluginFit              string
}

func (a *app) anGlassCacheable(c *ui.Context) bool {
	if a.npPane != paneAnalysis || a.settings.GlobalGlass && c.Vibrancy() {
		return false
	}
	if ent := a.nowPlayingPluginBackdrop(); ent != nil {
		return ent.cacheableBitmap()
	}
	if a.settings.Fog {
		sc := backdropSceneOf(a.settings.FogStyle)
		if sc.over != nil || sc.stars != 0 {
			return false
		}
	}
	return true
}

type anGlassMaterial struct {
	base         ui.Material
	layer        *anLayer[anGlassKey]
	bd           *backdropCache
	key          anGlassKey
	moving       bool
	pluginEnt    *pluginBackdropEntry
	pluginPaused bool
	pluginBaseBg ui.Color
}

func (m anGlassMaterial) PaintMaterial(p *ui.Painter, r ui.Rect, radii [4]float32) {
	key, bd := m.key, m.bd
	scale := p.Scale()
	const pad = 24
	outer := ui.Rect{X: r.X - pad, Y: r.Y - pad, W: r.W + 2*pad, H: r.H + 2*pad}
	if m.pluginEnt != nil {
		now := p.Now()
		bmp, bw, bh, animate := m.pluginEnt.currentBitmap(now, m.pluginPaused)
		if animate {
			// Cached glass depends on the video even outside its Draw callback.
			p.RepaintOnDemand()
		}
		if bmp == nil || key.w <= 0 || key.h <= 0 {
			m.layer.clear()
			m.base.PaintMaterial(p, r, radii)
			return
		}
		key.pluginEnt = m.pluginEnt
		key.pluginBmp = bmp
		key.pluginSeq = m.pluginEnt.videoFrameSeq.Load()
		key.pluginAlpha = float32(m.pluginEnt.spec.Opacity)
		key.pluginDim = float32(m.pluginEnt.spec.Dim)
		key.pluginFit = m.pluginEnt.spec.Fit
		key.rect, key.radii, key.accelerated = r, radii, p.Accelerated()
		l := m.layer
		sameGeom := l.canvas != nil && l.key.pluginEnt == key.pluginEnt && l.key.w == key.w && l.key.h == key.h &&
			l.key.rect == r && l.key.radii == radii && l.key.frosted == key.frosted &&
			l.key.accelerated == key.accelerated && l.scale == scale
		if m.moving {
			if sameGeom {
				p.Clip(r, radii[0], func() {
					p.ImageRegion(l.canvas.Bitmap(), ui.Rect{W: outer.W * scale, H: outer.H * scale}, outer, ui.ImageOptions{})
				})
				return
			}
			m.base.PaintMaterial(p, r, radii)
			return
		}
		if animate && sameGeom && l.key.glass == key.glass && !l.bakedAt.IsZero() && now.Sub(l.bakedAt) < anLiveGlassInterval {
			p.Clip(r, radii[0], func() {
				p.ImageRegion(l.canvas.Bitmap(), ui.Rect{W: outer.W * scale, H: outer.H * scale}, outer, ui.ImageOptions{})
			})
			return
		}
		p.Clip(r, radii[0], func() {
			m.layer.draw(p, outer, key, func(cp *ui.Painter, box ui.Rect) {
				if key.pluginAlpha < 1 || m.pluginBaseBg.A > 0 {
					cp.Fill(box, m.pluginBaseBg, 0)
				}
				dst := coverRect(ui.Rect{W: key.w, H: key.h}, float32(bw), float32(bh))
				if key.pluginFit == "contain" {
					dst = containMediaRect(ui.Rect{W: key.w, H: key.h}, bw, bh)
				}
				shifted := ui.Rect{X: dst.X - outer.X, Y: dst.Y - outer.Y, W: dst.W, H: dst.H}
				cp.ImageRegion(bmp, ui.Rect{}, shifted, ui.ImageOptions{Tint: white.Alpha(key.pluginAlpha)})
				if key.pluginDim > 0 {
					cp.Fill(box, ui.RGBA(0, 0, 0, key.pluginDim*key.pluginAlpha), 0)
				}
				m.base.PaintMaterial(cp, ui.Rect{X: pad, Y: pad, W: r.W, H: r.H}, radii)
			})
		})
		return
	}
	if bd.canvas == nil || bd.before != nil || key.w <= 0 || key.h <= 0 {
		m.layer.clear()
		m.base.PaintMaterial(p, r, radii)
		return
	}
	key.background, key.at, key.rect, key.radii, key.accelerated = bd.canvas, bd.at, r, radii, p.Accelerated()
	// Keep a margin for the original material's blur and refraction. Never
	// bake a crossfade, a system background or live overlays into the card.
	if m.moving {
		l := m.layer
		if l.canvas != nil && l.key.background == bd.canvas && l.key.w == key.w && l.key.h == key.h &&
			l.key.rect == r && l.key.radii == radii && l.key.frosted == key.frosted &&
			l.key.accelerated == key.accelerated && l.scale == scale {
			p.Clip(r, radii[0], func() {
				p.ImageRegion(l.canvas.Bitmap(), ui.Rect{W: outer.W * scale, H: outer.H * scale}, outer, ui.ImageOptions{})
			})
			return
		}
		// Uncached while moving: paint the lightweight motion shader directly
		// instead of baking a lower-sample frame into the steady-state cache.
		m.base.PaintMaterial(p, r, radii)
		return
	}
	p.Clip(r, radii[0], func() {
		m.layer.draw(p, outer, key, func(cp *ui.Painter, box ui.Rect) {
			cw, ch := bd.canvas.Size()
			sx, sy := float32(cw)/key.w, float32(ch)/key.h
			src := ui.Rect{X: outer.X * sx, Y: outer.Y * sy, W: outer.W * sx, H: outer.H * sy}
			cp.ImageRegion(bd.canvas.Bitmap(), src, box, ui.ImageOptions{})
			m.base.PaintMaterial(cp, ui.Rect{X: pad, Y: pad, W: r.W, H: r.H}, radii)
		})
	})
}
