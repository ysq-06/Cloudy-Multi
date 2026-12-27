package app

import (
	"path/filepath"
	"strings"
	"time"
	"math"

	"github.com/egoist/mygo/ui"
)

// Visual cache shelves (record spines for song cache, cover grid for image
// cache) and download path chips ported from upstream A16 (#674).

var shelfTints = []ui.Color{
	ui.Hex("#e7a98b"), ui.Hex("#8f86d8"), ui.Hex("#6fa7c9"), ui.Hex("#e8c06a"),
	ui.Hex("#d9829a"), ui.Hex("#7fb893"), ui.Hex("#b98bd0"), ui.Hex("#d8936a"),
}

func shelfTint(i int) ui.Color { return shelfTints[(i*5+i/4)%len(shelfTints)] }

var iconShelfDir = strokeIcon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)

const (
	shelfRecords             = 48
	shelfCovers, shelfAcross = 54, 18
	shelfH                   = 100
)

// shelfRoom is how many megabytes a full shelf stands for: the limit, or, for
// a cache with none, the largest there is to choose, most. Without it the
// shelf of a cache of 31 GB stood empty.
func shelfRoom(limitMB, most int) int {
	if limitMB == cacheUnlimited {
		return most
	}
	return limitMB
}

func (k *settingsKit) shelf(key, label, tip string, used int64, roomMB int, records bool, limits []string, chosen int, pick func(i int), clear func()) {
	k.block(label+"上限 已用 清除 占用空间", func() {
		a, c, ink := k.a, k.c, k.ink
		first := k.rows == 1
		n := shelfCovers
		if records {
			n = shelfRecords
		}
		full := 0
		if used > 0 && roomMB > 0 {
			full = int(math.Ceil(float64(used) / float64(cacheLimitBytes(roomMB)) * float64(n)))
			full = max(1, min(full, n))
		}
		words := cacheAmount(max(used, 0))
		switch {
		case used < 0:
			words = "正在计算…"
		case roomMB == 0:
			words += "，已关闭"
		}
		line := ink.line.Alpha(0.75)
		dark := a.pal.dark
		col := ui.Column(c.Key(key)).Padding(14, 0, 6, 0).Draw(func(p *ui.Painter, r ui.Rect) {
			if !first {
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, line, 0)
			}
		})
		on := float32(full)
		if a.motion != motionOff {
			on = col.AnimateTo("full", on, ui.Animation{Duration: 420 * time.Millisecond, Ease: ui.EaseOut})
		}
		col.Children(func() {
			ui.Box(c).Height(shelfH + 7).Label(label + " " + words).Draw(func(p *ui.Painter, r ui.Rect) {
				edge := ink.line
				stand := func(b ui.Rect, i int, radius float32) {
					if float32(i) >= on {
						p.Stroke(b, edge, radius, 1)
						return
					}
					tint := shelfTint(i)
					p.Fill(b, tint, radius)
					if records {
						p.Fill(ui.Rect{X: b.X, Y: b.Y + radius, W: 1.5, H: b.H - radius}, white.Alpha(0.28), 0)
						p.Fill(ui.Rect{X: b.X + b.W - 1.5, Y: b.Y + radius, W: 1.5, H: b.H - radius}, ui.RGBA(0, 0, 0, 0.18), 0)
					}
				}
				x, w, base := r.X+16, r.W-32, r.Y+shelfH
				board := ui.Hex(pick2(dark, "#5b4a44", "#c9aa91"))
				p.Shadow(ui.Rect{X: r.X, Y: base, W: r.W, H: 7}, 0, 0, 5, 9, -2, ui.RGBA(0, 0, 0, 0.22))
				p.Clip(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: shelfH}, 0, func() {
					if records {
						each := w / shelfRecords
						for i := range n {
							h := float32(74 + i*37%5*5)
							stand(ui.Rect{X: x + float32(i)*each, Y: base - h, W: each - 2, H: h + 4}, i, 3)
						}
						return
					}
					each := (w + 4) / shelfAcross
					for i := range n {
						row, at := i/shelfAcross, i%shelfAcross
						stand(ui.Rect{X: x + float32(at)*each, Y: base - 4 - float32(row+1)*30 + 4, W: each - 4, H: 26}, i, 4)
					}
				})
				p.Fill(ui.Rect{X: r.X, Y: base, W: r.W, H: 7}, board, 0)
			})
			ui.Row(c).MinHeight(46).Margin(4, 0, 0, 0).Padding(0, 12, 0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(14).FontWeight(600).Shrink(0).Tooltip(tip)
				ui.Text(c, words).FontSize(13).FontFeatures("tnum").TextColor(ink.muted).SingleLine().Shrink(1).MinWidth(0)
				ui.Spacer(c)
				ui.Text(c, "上限").FontSize(13).TextColor(ink.muted).Shrink(0).Margin(0, -4, 0, 0)
				k.choose(key, label+"上限", limits[chosen], limits, pick)
				k.confirm(key+"-clear", "清除", used <= 0, clear)
			})
		})
	})
}

func (a *app) pathChips(k *settingsKit) {
	if k.searching {
		return
	}
	c, ink := k.c, k.ink
	folders := strings.Split(shortPath(a.downloadFolder()), " › ")
	rel := strings.Split(filepath.ToSlash(a.downloadLayout().RelPathWithQuality(downloadLayoutSample, "flac", "FLAC")), "/")
	if len(rel) == 0 {
		return
	}
	folders = append(folders, rel[:len(rel)-1]...)
	file := rel[len(rel)-1]
	fill, _ := a.cardColors()
	ui.Row(c.Key("path-chips")).Wrap().GapX(6).GapY(6).Padding(12, 16).AlignItems(ui.Center).
		Label("新下载的歌会存成 " + strings.Join(rel, " / ")).
		Draw(func(p *ui.Painter, r ui.Rect) { a.barFill(p, r, ink, barFirst) }).Children(func() {
		chip := func(key any, icon *ui.SVG, tint, bg ui.Color, s string, weight int) {
			ui.Row(c.Key(key)).Height(32).Padding(0, 10, 0, 8).Gap(6).Radius(8).AlignItems(ui.Center).Background(bg).MaxWidth(260).Children(func() {
				ui.Icon(c, icon).Size(14, 14).Shrink(0).TextColor(tint)
				ui.Text(c, s).FontSize(12.5).FontWeight(weight).SingleLine().Shrink(1).MinWidth(0)
			})
		}
		for i, f := range folders {
			chip(i, iconShelfDir, ink.muted, fill, f, 400)
		}
		chip("file", iconNote, a.previewAccent(c), a.previewAccent(c).Alpha(pick2(a.pal.dark, float32(0.2), 0.12)), file, 600)
	})
}

func (a *app) storagePreviewGroup(k *settingsKit) {
	if k.searching {
		return
	}
	s := &a.settings
	k.lead("空间概览", func() {
		labels, chosen := make([]string, len(cacheLimits)), 2
		for i, l := range cacheLimits {
			labels[i] = l.label
			if l.mb == s.CacheMB {
				chosen = i
			}
		}
		k.shelf("shelf-cache", "歌曲缓存", "听过的歌保存在本机，再听不用等也不耗流量；满了先删最久没听的，下载的歌不算在里面", a.cacheUsed, shelfRoom(s.CacheMB, cacheMost), true, labels, chosen, func(i int) {
			s.CacheMB = cacheLimits[i].mb
			a.changed()
			a.applyCacheLimit()
		}, a.clearCache)
		if a.art.disk != nil {
			oLabels, oChosen := make([]string, len(otherCacheLimits)), 2
			for i, l := range otherCacheLimits {
				oLabels[i] = l.label
				if l.mb == s.OtherCacheMB {
					oChosen = i
				}
			}
			k.shelf("shelf-other-cache", "图片缓存", "专辑封面、头像等图片保存在本机，翻页和下次启动时不用重新下载", a.otherUsed, shelfRoom(s.OtherCacheMB, otherCacheMost), false, oLabels, oChosen, func(i int) {
				s.OtherCacheMB = otherCacheLimits[i].mb
				a.changed()
				a.applyOtherCacheLimit()
			}, a.clearOtherCache)
		}
	})
}
