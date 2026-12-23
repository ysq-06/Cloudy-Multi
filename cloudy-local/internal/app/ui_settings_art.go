package app

import (
	"fmt"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
)

// Shared illustration helpers ported from upstream A16 (#674) for the
// interactive preview hero cards on 播放, 歌词, 外观, 首页与侧栏, 下载与缓存,
// and 快捷键.

const mainRadius = 20

type themedArt struct{ dark, light *ui.SVG }

func themed(w, h int, src func(dark bool) string) func(dark bool) *ui.SVG {
	both := sync.OnceValue(func() themedArt {
		parse := func(dark bool) *ui.SVG { return artSVG(w, h, src(dark)) }
		return themedArt{parse(true), parse(false)}
	})
	return func(dark bool) *ui.SVG {
		if dark {
			return both().dark
		}
		return both().light
	}
}

func artSVG(w, h int, body string) *ui.SVG {
	return ui.MustParseSVG([]byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d">%s</svg>`, w, h, body)))
}

func pick2[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

func stops(angle float32, at ...any) ui.LinearGradient {
	g := ui.LinearGradient{Angle: angle}
	for i := 0; i+1 < len(at); i += 2 {
		g.Stops = append(g.Stops, ui.GradientStop{Color: ui.Hex(at[i].(string)), At: float32(at[i+1].(float64))})
	}
	return g
}

func clipTop(p *ui.Painter, r ui.Rect, radius float32, fn func()) {
	p.Clip(r, 0, func() {
		p.Clip(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H + radius}, radius, fn)
	})
}

type barAt int

const (
	barMiddle barAt = iota
	barFirst
	barLast
)

func (a *app) barFill(p *ui.Painter, r ui.Rect, ink paneInk, at barAt) {
	c := ink.text.Alpha(pick2(a.pal.dark, float32(0.05), 0.07))
	switch at {
	case barFirst:
		clipTop(p, r, mainRadius, func() { p.Fill(r, c, 0) })
	case barLast:
		p.Clip(r, 0, func() {
			p.Fill(ui.Rect{X: r.X, Y: r.Y - mainRadius, W: r.W, H: r.H + mainRadius}, c, mainRadius)
		})
	default:
		p.Fill(r, c, 0)
	}
}

func (a *app) previewAccent(c *ui.Context) ui.Color {
	if a.pal.accent.A > 0 {
		return a.pal.accent
	}
	return c.Theme().Accent
}

func (a *app) previewOnAccent(c *ui.Context) ui.Color {
	if a.pal.onAccent.A > 0 {
		return a.pal.onAccent
	}
	return white
}

func (k *settingsKit) lead(title string, rows func()) {
	k.group(title, rows)
}

func wave(p *ui.Painter, period float64) float32 {
	return float32(math.Mod(p.Now().Sub(supportEpoch).Seconds(), period) / period)
}

var sampleArt = themed(96, 96, func(bool) string {
	return `<defs><linearGradient id="sa" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#f2b28b"/><stop offset=".55" stop-color="#b56f8e"/><stop offset="1" stop-color="#3c4f7c"/></linearGradient></defs><rect width="96" height="96" rx="12" fill="url(#sa)"/><circle cx="64" cy="30" r="14" fill="#ffe7c7" fill-opacity=".85"/><path d="M0 66C20 52 44 74 68 58S88 52 96 58V96H0Z" fill="#2c3354" fill-opacity=".75"/>`
})

func (a *app) sampleSong() (name, artist, url string) {
	if a.pl != nil {
		if tr := a.pl.Current(); tr != nil {
			return tr.Name, tr.ArtistNames(), tr.Album.ImageURL
		}
	}
	return "晚风慢慢吹", "Cloudy Multi", ""
}

func (a *app) sampleCover(c *ui.Context, size, radius float32) {
	_, _, url := a.sampleSong()
	if url != "" && a.art != nil {
		if aw := a.art.get(sizedImage(url, int(size*2)), false); aw != nil && aw.bmp != nil {
			ui.Image(c, aw.bmp).Size(size, size).Radius(radius).Fit(ui.Cover).Shrink(0)
			return
		}
	}
	ui.Image(c, sampleArt(a.pal.dark)).Size(size, size).Radius(radius).Fit(ui.Cover).Shrink(0)
}
