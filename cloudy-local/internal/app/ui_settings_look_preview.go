package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// Live mini-window preview cards for Settings -> 外观 and 首页与侧栏
// (ported from upstream A16 #674).

const lookArtH = 264

var lookPage = []struct{ name, from, to string }{
	{"晨间通勤", "#d98e73", "#7b4a69"},
	{"雨天书店", "#6c93b8", "#2f4a72"},
	{"深夜电台", "#7b6ac2", "#2e2759"},
	{"周末厨房", "#d9b466", "#8a5a34"},
}

var lookGlowOf struct {
	key lookGlowKey
	svg *ui.SVG
}

type lookGlowKey struct {
	tint ui.Color
	dark bool
}

func lookGlow(tint ui.Color, dark bool) *ui.SVG {
	k := lookGlowKey{tint, dark}
	if lookGlowOf.svg == nil || lookGlowOf.key != k {
		body := ""
		for i, l := range []struct {
			x, y, r int
			c       ui.Color
		}{
			{130, 60, 200, tint.Mix(white, 0.3)},
			{520, 50, 230, tint.Mix(ui.Hex("#6a4fb0"), 0.5)},
			{360, 240, 240, tint.Mix(ui.Hex("#3c4fa8"), 0.55)},
		} {
			hex := fmt.Sprintf("#%02x%02x%02x", l.c.R, l.c.G, l.c.B)
			body += fmt.Sprintf(`<radialGradient id="g%d" gradientUnits="userSpaceOnUse" cx="%d" cy="%d" r="%d"><stop offset="0" stop-color="%s" stop-opacity=".85"/><stop offset="1" stop-color="%s" stop-opacity="0"/></radialGradient><path d="M0 0H588V230H0Z" fill="url(#g%d)"/>`,
				i, l.x, l.y, l.r, hex, hex, i)
		}
		lookGlowOf.key, lookGlowOf.svg = k, artSVG(588, 230, body)
	}
	return lookGlowOf.svg
}

func (a *app) lookDisc(c *ui.Context, size float32) {
	var bmp *ui.Bitmap
	if _, _, url := a.sampleSong(); url != "" && a.art != nil {
		bmp = bitmap(a.art.get(sizedImage(url, 120), false))
	}
	spins := a.spins() && a.supportMoves()
	ui.Box(c.Key("disc")).Size(size, size).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		angle := float32(0)
		if spins {
			angle = 360 * wave(p, 9)
			p.After(50 * time.Millisecond)
		}
		p.Clip(r, size/2, func() {
			p.Transform(ui.Rotation(angle), r.X+size/2, r.Y+size/2, func() {
				if bmp != nil {
					p.Image(bmp, r, ui.Cover)
					return
				}
				p.Image(sampleArt(true), r, ui.Cover)
			})
		})
	})
}

func (a *app) lookPicture(k *settingsKit) {
	if k.searching {
		return
	}
	c, s, dark := k.c, &a.settings, a.pal.dark
	tint, accent := a.thumbTint(), a.previewAccent(c)
	base := ui.Hex(pick2(dark, "#17161a", "#fbfafc"))
	sideFlat := ui.Hex(pick2(dark, "#201f24", "#f0eff3"))
	colored := func(on bool, flat ui.Color) (from, to ui.Color) {
		switch {
		case !on:
			return flat, flat
		case dark:
			return base.Mix(tint, 0.42), base.Mix(tint, 0.12)
		}
		return base.Mix(tint, 0.36), base.Mix(tint, 0.1)
	}
	from, to := colored(s.mainGlass(), base)
	ink := ui.Hex(pick2(dark, "#f5f5f7", "#1d1d1f"))
	muted := ink.Alpha(0.6)
	const size = 11.5
	page := &a.pageImg
	image := a.pageImageOn() && page.bmp != nil
	glass := s.playerGlass()

	k.lead("", func() {
		ui.Box(c.Key("look")).Height(lookArtH).Label("窗口外观预览").Padding(18, 28).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, mainRadius, func() {
				if dark {
					p.FillGradient(r, stops(150, "#3a3942", 0.0, "#26252b", 1.0), 0)
				} else {
					p.FillGradient(r, stops(150, "#d6d3de", 0.0, "#e9e7ee", 1.0), 0)
				}
			})
		}).Children(func() {
			win := ui.Box(c.Key("window")).Height(lookArtH - 36).Radius(14).TextColor(ink).PassThrough()
			win.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Shadow(r, 14, 0, 14, 34, -6, ui.RGBA(0, 0, 0, pick2(dark, float32(0.5), 0.26)))
				p.Fill(r, base, 14)
				p.FillGradient(r, ui.LinearGradient{Angle: 150, Stops: []ui.GradientStop{{Color: from, At: 0}, {Color: to, At: 1}}}, 14)
				if s.GlobalGlass {
					p.Clip(r, 14, func() { p.Image(lookGlow(tint, dark), r, ui.FillBox) })
				}
			})
			win.Children(func() {
				if image {
					ui.Image(c.Key("page"), page.bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Radius(14).Opacity(s.pageImageShowOf())
				}
				side := ui.Column(c.Key("side")).Absolute().Left(0).Top(0).Bottom(0).Width(122).Padding(12, 8).Gap(2).Radius(14, 0, 0, 14)
				switch {
				case s.GlobalGlass || image:
					side.Background(base.Alpha(0.34))
				case s.sidebarGlass():
					side.Background(pick2(dark, ui.RGBA(0, 0, 0, 0.2), white.Alpha(0.4)))
				default:
					side.Background(sideFlat)
				}
				side.Children(func() {
					for i, name := range []string{"为你推荐", "私人 FM", "排行榜", "播客", "最近播放"} {
						row := ui.Row(c.Key(i)).Padding(5, 8).Gap(6).Radius(8).AlignItems(ui.Center)
						fg, dot, weight := ink, muted, 400
						if i == 0 {
							fg, dot, weight = accent, accent, 600
							row.Background(accent.Alpha(0.16))
						}
						row.Children(func() {
							ui.Box(c).Size(7, 7).Radius(3).Shrink(0).Background(dot)
							ui.Text(c, name).FontSize(size).FontWeight(weight).TextColor(fg).SingleLine().Shrink(1).MinWidth(0)
						})
					}
				})
				ui.Column(c.Key("main")).Absolute().Left(138).Right(14).Top(12).Gap(7).Children(func() {
					ui.Text(c, "为你推荐").FontSize(15.5).FontWeight(700).SingleLine()
					ui.Row(c).Gap(8).Children(func() {
						n := len(lookPage)
						if w := win.LayoutBounds().W; w > 0 {
							n = max(1, min(n, int((w-146)/78)))
						}
						for i, l := range lookPage[:n] {
							ui.Column(c.Key(i)).Grow(1).Basis(0).MinWidth(0).Gap(3).Children(func() {
								ui.Box(c).Height(68).Radius(8).Gradient(ui.Hex(l.from), ui.Hex(l.to), 140)
								ui.Text(c, l.name).FontSize(11).SingleLine()
							})
						}
					})
				})
				bar := ui.Row(c.Key("bar")).Absolute().Gap(8).AlignItems(ui.Center)
				round := float32(999)
				if s.BarDocked {
					round = 0
					bar.Left(122).Right(0).Bottom(0).Height(44).Padding(0, 12, 0, 10).Radius(0, 0, 14, 0)
				} else {
					bar.Left(134).Right(12).Bottom(10).Height(42).Padding(0, 10, 0, 6).Radius(999)
				}
				switch {
				case glass && !s.BarFrost && round > 0:
					bar.Shadow(0, 8, 20, -8, ui.RGBA(0, 0, 0, 0.3)).
						Material(barGlass{dark: dark, clear: s.glassClear(dark), bend: float32(s.GlassBend), surface: true, veil: [2]float32{0.05, 0.1}})
				case glass:
					bar.Background(ui.Hex(pick2(dark, "#2b2a30", "#ffffff")).Alpha(0.72))
				default:
					bar.Background(ui.Hex(pick2(dark, "#2b2a30", "#ffffff")))
					if round > 0 {
						bar.Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, 0.18))
					}
				}
				bar.Children(func() {
					a.lookDisc(c, 28)
					name, _, _ := a.sampleSong()
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, name).FontSize(11).FontWeight(600).LineHeight(1.25).SingleLine()
						ui.Box(c).Height(3).Draw(func(p *ui.Painter, r ui.Rect) {
							p.Fill(r, ink.Alpha(0.2), 1.5)
							p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * 0.44, H: r.H}, accent, 1.5)
						})
					})
					if w := win.LayoutBounds().W; w == 0 || w > 310 {
						ui.Icon(c.Key("prev"), iconPrev).Size(14, 14).Shrink(0)
					}
					ui.Box(c).Size(24, 24).Radius(999).Center().Shrink(0).Background(accent).Children(func() {
						ui.Icon(c, iconPause).Size(12, 12).TextColor(a.previewOnAccent(c))
					})
					ui.Icon(c.Key("next"), iconNext).Size(14, 14).Shrink(0)
				})
			})
		})
	})
}

const homeArtH = 264

func (a *app) homePicture(k *settingsKit) {
	if k.searching {
		return
	}
	c, ink, s, dark := k.c, k.ink, &a.settings, a.pal.dark
	accent := a.previewAccent(c)
	var side []string
	for _, id := range s.sideOrder() {
		if a.sideAvailable(id) && s.sideOn(id) {
			side = append(side, id)
		}
	}
	width, high, text := float32(138), float32(26), float32(12)
	switch s.SidebarSize {
	case "large":
		width, high, text = 156, 29, 13
	case "huge":
		width, high, text = 174, 32, 14
	}
	k.lead("", func() {
		ui.Row(c.Key("home-art")).Height(homeArtH).AlignItems(ui.Stretch).Label("首页与侧栏预览").Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, mainRadius, func() { p.Fill(r, ui.Hex(pick2(dark, "#151418", "#fbfafc")), 0) })
		}).Children(func() {
			sb := ui.Column(c.Key("side")).Width(width).Shrink(0).Padding(12, 8).Background(ui.Hex(pick2(dark, "#201f24", "#efeef2")))
			sb.Radius(mainRadius, 0, 0, mainRadius)
			sb.Children(func() {
				for i, id := range side[:min(len(side), int((homeArtH-20)/high))] {
					it, _ := sideItemOf(id)
					row := ui.Row(c.Key(id)).Height(high).Padding(0, 8).Gap(7).Radius(7).AlignItems(ui.Center)
					fg, dot, weight := ink.text, ink.faint, 400
					if i == 0 {
						fg, dot, weight = accent, accent, 600
						row.Background(accent.Alpha(0.14))
					}
					row.Children(func() {
						ui.Icon(c, it.icon).Size(high*0.48, high*0.48).TextColor(dot).Shrink(0)
						ui.Text(c, it.label).FontSize(text).FontWeight(weight).TextColor(fg).SingleLine().Shrink(1).MinWidth(0)
					})
				}
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(12).Gap(10).Children(func() {
				deckColors := []string{"#3f6a60", "#8a6a3c", "#4d6591", "#7a5488"}
				ui.Row(c.Key("deck")).Height(92).Gap(8).Children(func() {
					for i, col := range deckColors {
						ui.Box(c.Key(i)).Grow(1).Basis(0).Radius(10).Background(ui.Hex(col).Mix(ui.Hex("#17161a"), pick2(dark, float32(0.15), 0))).Padding(8).Children(func() {
							labels := []string{"每日推荐", "私人漫游", "雷达", "私人 FM"}
							ui.Text(c, labels[i]).FontSize(11).FontWeight(600).TextColor(white.Alpha(0.9)).SingleLine()
						})
					}
				})
				for rowIdx := range 2 {
					ui.Row(c.Key(rowIdx)).Gap(8).Children(func() {
						for j := range 5 {
							ui.Box(c.Key(j)).Grow(1).Basis(0).Height(58).Radius(8).
								Background(shelfTints[(rowIdx*3+j*5)%len(shelfTints)].Mix(ui.Hex("#17161a"), pick2(dark, float32(0.22), 0)))
						}
					})
				}
			})
		})
	})
}
