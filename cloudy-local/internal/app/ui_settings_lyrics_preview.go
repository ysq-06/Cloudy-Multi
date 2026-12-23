package app

import (
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
)

// Interactive lyric placement hero card for Settings -> 歌词 (ported from
// upstream A16 #674). Preserves Cloudy Multi's full Taskbar Lyrics subpage
// and existing lyric rows beneath it.

type lyricPlace int

const (
	lyricsNowPlaying lyricPlace = iota
	lyricsDesk
	lyricsTaskbar
)

const lyricArtH = 264

var lyricDusk = themed(660, lyricArtH, func(bool) string {
	return `<path d="M0 162C90 128 170 154 250 140S430 112 520 144S620 156 660 146V264H0Z" fill="#6f5580"/><path d="M0 200C110 164 210 200 330 180S540 164 660 192V264H0Z" fill="#4a3f6b"/><path d="M0 234C120 212 260 242 400 220S590 216 660 230V264H0Z" fill="#2c2a4e"/>`
})

var previewSampleLyrics = []string{"城市慢慢安静", "你从街角走来", previewSampleSung + previewSampleRest, "让路灯先唱一句", "再说晚安"}

const previewSampleSung, previewSampleRest = "把晚风", "调小一点"

func (a *app) previewLines(c *ui.Context, size float32) ui.Element {
	s := &a.settings
	if s.LyricScale > 0 {
		size *= float32(s.LyricScale)
	}
	size = max(12, min(size, 22))
	lines := ui.Column(c.Key("lines")).MinWidth(0).Gap(size * 0.36).AlignItems(ui.Start).Justify(ui.Center).Font(a.lyricFamily())
	tilt := lines.AnimateTo("tilt", b2f(s.LyricPerspective)*2*clamp01(float32(s.LyricTilt)), ui.Animation{Duration: 260 * time.Millisecond})
	bend := func(line ui.Element, i int) {
		if tilt < 0.01 {
			return
		}
		r, dy := size*5, float32(i-2)*size*1.3
		if r*r <= dy*dy {
			return
		}
		dx := float32(math.Sqrt(float64(r*r - dy*dy)))
		angle := float32(math.Atan2(float64(dy), float64(dx))) * (0.45 * 180 / math.Pi)
		line.TransformOrigin(0, 0.5).Rotate(angle*tilt).Translate(-(r-dx)*tilt, 0)
	}
	if tilt > 0.01 {
		lines.Padding(0, 0, 0, size*0.6*tilt).TransformOrigin(0, 0.5).RotateY(-18 * tilt).Perspective(700)
	}
	glow := float32(0)
	if s.NpLight {
		glow = float32(0.35 + 0.65*s.GlowLevel)
	}
	return lines.Children(func() {
		for i, text := range previewSampleLyrics {
			d := float32(math.Abs(float64(i - 2)))
			if d == 0 {
				rest := white
				if !s.NpWholeLines {
					rest = white.Alpha(0.5)
				}
				ui.Box(c.Key(i)).Children(func() {
					if glow > 0 {
						ui.Text(c.Key("glow"), pick2(s.NpWholeLines, text, previewSampleSung)).FontSize(size).FontWeight(700).TextColor(white.Alpha(0.85 * glow)).SingleLine().
							Absolute().Left(0).Top(0).Blur(size * 0.28)
					}
					ui.Row(c).Children(func() {
						ui.Text(c, previewSampleSung).FontSize(size).FontWeight(700).TextColor(white).SingleLine()
						ui.Text(c, previewSampleRest).FontSize(size).FontWeight(700).TextColor(rest).SingleLine()
					})
				})
				continue
			}
			line := ui.Text(c.Key(i), text).FontSize(size * 0.72).FontWeight(500).TextColor(white.Alpha(0.9 - 0.24*d)).SingleLine()
			blur := float32(0)
			if s.LyricBlur || s.LyricPerspective {
				blur = d * float32(0.3+1.4*s.LyricBlurLevel)
			}
			bend(line, i)
			line.Blur(line.AnimateTo("blur", blur, ui.Animation{Duration: 260 * time.Millisecond}))
		}
	})
}

func previewEdged(c *ui.Context, s string, size float32, weight int, color, edge ui.Color) {
	ui.Box(c.Key(s)).Shrink(0).Children(func() {
		text := func(key any, col ui.Color) ui.Element {
			return ui.Text(c.Key(key), s).FontSize(size).FontWeight(weight).LineHeight(1.3).TextColor(col).SingleLine()
		}
		if edge.A == 0 {
			text("ink", color)
			return
		}
		text("room", ui.Transparent).Opacity(0)
		width := max(1, size*0.055)
		for i := range 8 {
			turn := float64(i) * math.Pi / 4
			text(i, edge).Absolute().Left(width * float32(math.Cos(turn))).Top(width * float32(math.Sin(turn)))
		}
		text("ink", color).Absolute().Left(0).Top(0)
	})
}

func (a *app) previewDeskSample(c *ui.Context, look deskLook) {
	s := &a.settings
	size := float32(18)
	if s.DeskScale > 0 {
		size = max(13, min(22, size*float32(s.DeskScale)))
	}
	rest := look.unsung
	if !s.DeskWords {
		rest = look.sung
	}
	if s.DeskVertical {
		size *= 0.78
		ui.Column(c).Padding(10, 8).AlignItems(ui.Center).Children(func() {
			for i, r := range previewSampleSung + previewSampleRest {
				previewEdged(c, string(r), size, 700, pick2(i < len(previewSampleSung), look.sung, rest), look.edge)
			}
		})
		return
	}
	ui.Column(c).Padding(7, 16).Gap(2).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Children(func() {
			previewEdged(c, previewSampleSung, size, 700, look.sung, look.edge)
			previewEdged(c, previewSampleRest, size, 700, rest, look.edge)
		})
		previewEdged(c, "Turn the evening wind down", 11, 500, look.second, look.edge)
	})
}

func (a *app) lyricPicture(k *settingsKit) {
	if k.searching {
		return
	}
	c, ink, s, sv := k.c, k.ink, &a.settings, &a.settingsView
	windows := runtime.GOOS == "windows"
	cur := lyricPlace(sv.lyricPlace)
	k.lead("", func() {
		place := func(at lyricPlace, label string, radius float32) ui.Element {
			b := ui.ButtonBase(c.Key("place").Key(int(at))).Absolute().Radius(radius).FocusRing(false).Label("预览" + label + "歌词").
				Background(ui.Transparent).TextColor(white).Cursor(ui.CursorPointer)
			ring := b.AnimateTo("ring", pick2(cur == at, float32(1), pick2(b.Hovered(), float32(0.45), 0)), motionHover)
			b.DrawOver(func(p *ui.Painter, r ui.Rect) {
				if ring > 0.01 {
					p.Stroke(ui.Rect{X: r.X - 2, Y: r.Y - 2, W: r.W + 4, H: r.H + 4}, white.Alpha(ring), radius+2, 2)
				}
			})
			if b.Clicked() {
				sv.lyricPlace = int(at)
			}
			return b
		}
		shown := func(b ui.Element, on bool) ui.Element {
			return b.Opacity(b.AnimateTo("shown", pick2(on, float32(1), 0.35), motionHover))
		}
		ui.Box(c.Key("lyric-screen")).Height(lyricArtH).Label("歌词位置预览").Draw(func(p *ui.Painter, r ui.Rect) {
			clipTop(p, r, mainRadius, func() {
				p.FillGradient(r, stops(180, "#2b3a63", 0.0, "#a9718a", 0.62, "#f0a58c", 1.0), 0)
				p.Fill(ui.Rect{X: r.X + r.W*0.84 - 28, Y: r.Y + 86, W: 56, H: 56}, ui.Hex("#ffe0c2"), 28)
				p.Image(lyricDusk(true), r, ui.FillBox)
				if windows {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 36, W: r.W, H: 36}, ui.Hex("#1f1e2b"), 0)
				}
			})
		}).Children(func() {
			np := place(lyricsNowPlaying, "播放页", 14).Left(22).Top(18).Width(320).Height(168)
			np.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Shadow(r, 14, 0, 10, 26, -4, ui.RGBA(0, 0, 0, 0.4))
				p.FillGradient(r, stops(150, "#3a5877", 0.0, "#24314f", 1.0), 14)
			}).Children(func() {
				ui.Column(c).Absolute().Left(20).Top(34).Width(78).Gap(10).Children(func() {
					a.sampleCover(c, 78, 8)
					ui.Box(c).Height(3).Radius(3).Background(white.Alpha(0.3)).Children(func() {
						ui.Box(c).Size(34, 3).Radius(3).Background(white)
					})
				})
				ui.Column(c).Absolute().Left(116).Right(10).Top(0).Bottom(0).Justify(ui.Center).Children(func() {
					a.previewLines(c, 16)
				})
			})

			look := a.deskLookOf(s.DeskStyle)
			desk := shown(place(lyricsDesk, "桌面", 12), s.DeskLyrics)
			if s.DeskVertical {
				desk.Right(28).Top(20)
			} else {
				desk.Right(22).Bottom(48)
			}
			desk.Background(look.pill).Children(func() { a.previewDeskSample(c, look) })
			if !windows {
				return
			}
			ui.Row(c.Key("icons")).Absolute().Left(0).Right(0).Bottom(8).Gap(7).Justify(ui.Center).PassThrough().Children(func() {
				for i, col := range []string{"#5a86d8", "#d9d5e6", "#e2b45f", "#ef8d9c"} {
					ui.Box(c.Key(i)).Size(20, 20).Radius(4).Background(ui.Hex(col))
				}
			})
			ui.Text(c, c.Now().Format("15:04")).FontSize(11).FontFeatures("tnum").TextColor(ui.Hex("#d9d8e2")).Absolute().Right(12).Bottom(10)
			tb := shown(place(lyricsTaskbar, "任务栏", 8), s.TaskbarLyrics).Bottom(4).Width(174).Height(28).Background(ui.Hex("#302e42"))
			if a.taskbarAlignedSide() == "right" {
				tb.Right(54)
			} else {
				tb.Left(12)
			}
			tb.Children(func() {
				ui.Row(c).Grow(1).Padding(0, 8, 0, 6).Gap(6).AlignItems(ui.Center).Children(func() {
					a.sampleCover(c, 18, 4)
					ui.Text(c, previewSampleSung+previewSampleRest).FontSize(11.5).SingleLine()
				})
			})
		})
		ui.Row(c.Key("lyric-tabs")).AlignItems(ui.Stretch).Draw(func(p *ui.Painter, r ui.Rect) {
			a.barFill(p, r, ink, barLast)
		}).Children(func() {
			tab := func(at lyricPlace, name string, sw func()) {
				on := cur == at
				row := ui.Row(c.Key(int(at))).Grow(1).Basis(0).MinWidth(0).MinHeight(46).Padding(0, 10, 0, 0).AlignItems(ui.Stretch)
				lit := row.AnimateTo("lit", b2f(on), motionHover)
				row.Draw(func(p *ui.Painter, r ui.Rect) {
					if lit > 0.01 {
						p.Fill(r, ink.text.Alpha(pick2(a.pal.dark, float32(0.05), 0.07)*lit), 0)
					}
				})
				row.Children(func() {
					b := ui.ButtonBase(c.Key("tab")).Grow(1).MinWidth(0).Padding(0, 0, 0, 14).Justify(ui.Start).AlignItems(ui.Center).FocusRing(false).
						Label("歌词位置：" + name).Selected(on).Background(ui.Transparent).TextColor(pick2(on || row.Hovered(), ink.text, ink.muted))
					b.Children(func() { ui.Text(c, name).FontSize(13.5).FontWeight(600).SingleLine() })
					if b.Clicked() {
						sv.lyricPlace = int(at)
					}
					if sw != nil {
						ui.Row(c).AlignItems(ui.Center).Children(sw)
					}
				})
			}
			tab(lyricsNowPlaying, "播放页", nil)
			tab(lyricsDesk, "桌面", func() {
				k.toggle("lp-desk-sw", "桌面歌词", &s.DeskLyrics, false, func() {
					if s.DeskLyrics {
						sv.lyricPlace = int(lyricsDesk)
					}
					a.applyDeskLyrics()
				})
			})
			if windows {
				tab(lyricsTaskbar, "任务栏", func() {
					k.toggle("lp-tb-sw", "任务栏歌词", &s.TaskbarLyrics, false, func() {
						if s.TaskbarLyrics {
							sv.lyricPlace = int(lyricsTaskbar)
						}
						a.applyTaskbarLyrics()
					})
				})
			}
		})
	})
}
