package app

import (
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/lyrics"
)

// plainLyrics shows lyrics without times, as a file's tags may carry them
// (lyrics.IsPlain): all of them alike, to scroll through, none lit and
// none followed, at size, centered when center.
func (a *app) plainLyrics(c *ui.Context, key string, lines []lyrics.Line, size float32, center bool) {
	th := a.npLyricTheme(a.backdropCache.art)
	wgt := a.lyricWeight()
	lh := a.lyricLineHeight()
	kana := !a.settings.HideFurigana && a.canShowFurigana(lines)
	if kana {
		lh = max(lh, 1.55)
	}
	if a.settings.LyricAlign == "center" {
		center = true
	}
	scroll := ui.Scroll(c.Key(key)).Grow(1).Padding(24, 12, 48, 0)
	col := ui.Column(c).Gap(size * 0.55)
	if center {
		col.AlignItems(ui.Center)
	} else {
		col.AlignItems(ui.Start)
	}
	scroll.Children(func() {
		col.Children(func() {
			ui.Text(c.Key("note"), "歌词无时间轴，不随播放滚动").FontSize(13).TextColor(th.base.Alpha(0.45))
			for i, l := range lines {
				if l.Text == "" {
					ui.Box(c.Key(i)).Height(size * 0.6)
					continue
				}
				if kana {
					st := linesStyle{size: size, weight: wgt, lineHeight: lh, center: center, furigana: true}
					ui.Box(c.Key(i)).Draw(func(p *ui.Painter, r ui.Rect) { a.paintAnnotatedLine(p, r, l, st, th.base.Alpha(0.84)) }).Children(func() {
						t := ui.Text(c, l.Text).FontSize(size).FontWeight(wgt).LineHeight(lh).LetterSpacing(npLyricSpacing).Opacity(0)
						a.lyricFace(t)
						if center {
							t.TextAlign(ui.Center)
						}
					})
					continue
				}
				t := ui.Text(c.Key(i), l.Text).FontSize(size).FontWeight(wgt).LineHeight(lh).LetterSpacing(-0.3).TextColor(th.base.Alpha(0.84))
				a.lyricFace(t)
				if center {
					t.TextAlign(ui.Center)
				}
			}
		})
	})
}
