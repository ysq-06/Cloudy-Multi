package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

// taskbarLyricsState holds the runtime state of the independent transparent
// taskbar lyrics overlay (scheme A: never injected into explorer.exe) and its
// dedicated settings subpage drafts.
type taskbarLyricsState struct {
	win        *mygo.Window
	testWin    *mygo.Window
	done       chan struct{}
	layout     taskbarLayout
	through    bool
	lastKey    string
	swapAt     time.Time
	oldMain    string
	oldSub     string
	ctrlRect   ui.Rect
	testing    bool
	subpage    bool // true when viewing Settings -> Lyrics -> Taskbar Lyrics detail page
	openOrig   bool // expand "原文位置"
	openTrans  bool // expand "歌词过渡"
	fontDraft  string
	editingFnt bool
	vertDraft  string
	maxWDraft  string
	margDraft  string
	draftsInit bool
}

func boolDefault(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func setBoolPtr(p **bool, v bool) {
	b := v
	*p = &b
}

func (s *settings) taskbarAutoSize() bool     { return boolDefault(s.TaskbarAutoSize, true) }
func (s *settings) taskbarTwoLine() bool      { return boolDefault(s.TaskbarTwoLine, true) }
func (s *settings) taskbarKaraoke() bool      { return boolDefault(s.TaskbarKaraoke, true) }
func (s *settings) taskbarShowArt() bool      { return boolDefault(s.TaskbarShowArt, true) }
func (s *settings) taskbarShowControls() bool { return boolDefault(s.TaskbarShowControls, true) }

func (s *settings) taskbarScale() float32 {
	if s.TaskbarScale <= 0 {
		return 1
	}
	return float32(max(0.7, min(1.4, s.TaskbarScale)))
}

func (s *settings) taskbarPollInterval() time.Duration {
	switch s.TaskbarPollRate {
	case "low":
		return 1200 * time.Millisecond
	case "high":
		return 200 * time.Millisecond
	default:
		return 500 * time.Millisecond
	}
}

func (a *app) toggleTaskbarLyrics() {
	a.settings.TaskbarLyrics = !a.settings.TaskbarLyrics
	a.changed()
	a.applyTaskbarLyrics()
}

func (a *app) applyTaskbarLyrics() {
	if a.win == nil {
		return
	}
	if !a.settings.TaskbarLyrics {
		a.stopTaskbarLyrics()
		return
	}
	if a.taskbar.win == nil {
		layout := probeTaskbarLayout(a.settings.TaskbarArea)
		a.taskbar.layout = layout
		w, h := 360, 40
		if !layout.ChosenArea.Empty() {
			w = max(140, pxToDIP(layout.ChosenArea.Width(), layout.DPI))
			h = max(32, pxToDIP(layout.ChosenArea.Height(), layout.DPI))
		}
		win := a.floatWindow(" 任务栏歌词", 0, 0, w, h, a.taskbarLyricsView, func() {
			a.settings.TaskbarLyrics = false
			a.stopTaskbarLyrics()
		})
		a.taskbar.win = win
		a.taskbar.through = true
		win.Show()
		a.placeTaskbarLyrics()
		a.startTaskbarLyricsWatch()
		return
	}
	a.placeTaskbarLyrics()
	a.taskbar.win.Invalidate()
}

func (a *app) stopTaskbarLyrics() {
	if a.taskbar.done != nil {
		close(a.taskbar.done)
		a.taskbar.done = nil
	}
	if w := a.taskbar.win; w != nil {
		a.taskbar.win = nil
		w.Hide()
		w.Destroy()
	}
	a.closeTaskbarTester()
}

func (a *app) startTaskbarLyricsWatch() {
	if a.taskbar.done != nil {
		return
	}
	done := make(chan struct{})
	a.taskbar.done = done
	go func() {
		for {
			iv := a.settings.taskbarPollInterval()
			select {
			case <-done:
				return
			case <-time.After(iv):
				a.post(func() {
					if a.taskbar.win == nil || !a.settings.TaskbarLyrics {
						return
					}
					a.placeTaskbarLyrics()
					a.updateTaskbarClickThrough()
					a.taskbar.win.Invalidate()
				})
			}
		}
	}()
}

func (a *app) taskbarTargetRectPx(layout taskbarLayout) (x, y, w, h int, visible bool) {
	if !layout.OK || layout.ChosenArea.Empty() {
		return 0, 0, 0, 0, false
	}
	if a.settings.TaskbarAutoHide && (a.pl == nil || !a.pl.Playing()) {
		return 0, 0, 0, 0, false
	}
	var hwnd uintptr
	if a.taskbar.win != nil {
		hwnd = a.taskbar.win.NativeHandle()
	}
	if !a.settings.DeskOverFullscreen && fullscreenInFront(hwnd) {
		return 0, 0, 0, 0, false
	}
	dpi := layout.DPI
	avail := layout.ChosenArea
	mL := dipToPx(a.settings.TaskbarMarginLeft, dpi)
	mR := dipToPx(a.settings.TaskbarMarginRight, dpi)
	left := avail.Left + mL
	right := avail.Right - mR
	if right-left < dipToPx(80, dpi) {
		return 0, 0, 0, 0, false
	}
	w = right - left
	if a.settings.TaskbarMaxWidth > 0 {
		w = min(w, dipToPx(a.settings.TaskbarMaxWidth, dpi))
	}
	if a.settings.taskbarAutoSize() {
		mainLine, subLine := a.taskbarCurrentLines()
		longest := max(len([]rune(mainLine)), len([]rune(subLine)))
		scale := a.settings.taskbarScale()
		estDIP := 28 + int(float32(longest)*12*scale)
		if a.settings.taskbarShowArt() {
			estDIP += 36
		}
		if a.settings.taskbarShowControls() {
			estDIP += 88
		}
		estDIP = max(140, min(estDIP, 900))
		w = min(w, dipToPx(estDIP, dpi))
	}
	align := a.settings.TaskbarWinAlign
	if align == "" || align == "auto" {
		align = a.settings.TaskbarArea
	}
	switch align {
	case "right":
		x = right - w
	case "center":
		x = left + (right-left-w)/2
	default:
		x = left
	}
	h = layout.Bar.Height()
	y = layout.Bar.Top + dipToPx(int(math.Round(a.settings.TaskbarOffsetY)), dpi)
	return x, y, w, h, true
}

func (a *app) placeTaskbarLyrics() {
	win := a.taskbar.win
	if win == nil {
		return
	}
	layout := probeTaskbarLayout(a.settings.TaskbarArea)
	a.taskbar.layout = layout
	x, y, w, h, visible := a.taskbarTargetRectPx(layout)
	if !visible {
		if win.IsVisible() {
			win.Hide()
		}
		return
	}
	if !win.IsVisible() {
		win.Show()
	}
	placeTaskbarWindowPx(win.NativeHandle(), x, y, w, h)
	setTaskbarWindowClickThrough(win.NativeHandle(), a.taskbar.through)
}

func (a *app) updateTaskbarClickThrough() {
	win := a.taskbar.win
	if win == nil {
		return
	}
	wantThrough := true
	if a.settings.taskbarShowControls() && a.taskbar.ctrlRect.W > 0 && a.taskbar.ctrlRect.H > 0 {
		cur := mygo.Screen.CursorScreenPoint()
		b := win.Bounds()
		lx := float32(cur.X - b.X)
		ly := float32(cur.Y - b.Y)
		r := a.taskbar.ctrlRect
		if lx >= r.X-4 && lx <= r.X+r.W+4 && ly >= r.Y-4 && ly <= r.Y+r.H+4 {
			wantThrough = false
		}
	}
	if wantThrough != a.taskbar.through {
		a.taskbar.through = wantThrough
		setTaskbarWindowClickThrough(win.NativeHandle(), wantThrough)
	}
}

func taskbarArtistText(t *music.Track) string {
	if t == nil || len(t.Artists) == 0 {
		return ""
	}
	var names []string
	for _, ar := range t.Artists {
		if n := strings.TrimSpace(ar.Name); n != "" {
			names = append(names, n)
		}
	}
	return strings.Join(names, " / ")
}

func (a *app) taskbarCurrentLines() (mainText, subText string) {
	if a.pl == nil {
		return "Cloudy Multi", ""
	}
	cur := a.pl.Current()
	if cur == nil {
		return "Cloudy Multi", ""
	}
	if a.settings.TaskbarSongInfoOnly {
		return cur.Name, taskbarArtistText(cur)
	}
	lines, _ := a.pl.Lyrics()
	if len(lines) == 0 {
		return cur.Name, taskbarArtistText(cur)
	}
	at := a.pl.Position()
	idx := -1
	for i := range lines {
		if lines[i].At <= at {
			idx = i
		} else {
			break
		}
	}
	if idx < 0 {
		return cur.Name, taskbarArtistText(cur)
	}
	mainText = strings.TrimSpace(lines[idx].Text)
	if !a.settings.TaskbarHideSub {
		subText = strings.TrimSpace(lines[idx].Translation)
		if subText == "" {
			subText = strings.TrimSpace(lines[idx].Roman)
		}
	}
	if mainText == "" {
		mainText = cur.Name
	}
	return mainText, subText
}

func (a *app) taskbarColors() (fg, sub, bgDim ui.Color) {
	dark := a.taskbar.layout.TaskbarDark
	switch a.settings.TaskbarColorMode {
	case "light":
		dark = true
	case "dark":
		dark = false
	case "accent":
		return a.pal.accent, a.pal.accent.Alpha(0.76), ui.RGBA(0, 0, 0, 0.25)
	}
	if dark {
		return ui.RGBA(255, 255, 255, 0.96), ui.RGBA(225, 230, 240, 0.72), ui.RGBA(0, 0, 0, 0.35)
	}
	return ui.RGBA(24, 24, 28, 0.95), ui.RGBA(56, 56, 66, 0.72), ui.RGBA(255, 255, 255, 0.45)
}

func (a *app) taskbarLyricsView(c *ui.Context) {
	st := &a.taskbar
	s := &a.settings
	scale := s.taskbarScale()
	mainText, subText := a.taskbarCurrentLines()
	twoLine := s.taskbarTwoLine() && subText != ""
	fg, subFg, _ := a.taskbarColors()

	// Track transition animation on line change.
	now := c.Now()
	if mainText != st.lastKey {
		if st.lastKey != "" && s.TaskbarTransition != "none" && a.motion != motionOff {
			st.oldMain = st.lastKey
			st.swapAt = now
		}
		st.lastKey = mainText
	}
	var alpha float32 = 1
	var shiftY float32 = 0
	if !st.swapAt.IsZero() && s.TaskbarTransition != "none" && a.motion != motionOff {
		const dur = 240 * time.Millisecond
		p := clamp01(float32(now.Sub(st.swapAt)) / float32(dur))
		if p >= 1 {
			st.swapAt = time.Time{}
		} else {
			alpha = easeOutCubic(p)
			if s.TaskbarTransition == "" || s.TaskbarTransition == "slide" {
				shiftY = (1 - easeOutCubic(p)) * 7
			}
			c.AnimationFrame()
		}
	}

	contentAlign := ui.Start
	switch s.TaskbarContentAlign {
	case "center":
		contentAlign = ui.Center
	case "right":
		contentAlign = ui.End
	case "", "auto":
		if s.TaskbarWinAlign == "right" {
			contentAlign = ui.End
		} else if s.TaskbarWinAlign == "center" {
			contentAlign = ui.Center
		}
	}

	artOnRight := s.TaskbarArtAlign == "right" || (s.TaskbarArtAlign == "" || s.TaskbarArtAlign == "auto") && contentAlign == ui.End
	fontFam := strings.TrimSpace(s.TaskbarFont)

	renderArt := func() {
		if !s.taskbarShowArt() {
			return
		}
		sz := float32(math.Round(float64(28 * scale)))
		var bmp *ui.Bitmap
		if a.pl != nil && a.art != nil {
			if cur := a.pl.Current(); cur != nil && cur.Album.ImageURL != "" {
				if aw := a.art.get(sizedImage(cur.Album.ImageURL, 96), false); aw != nil {
					bmp = aw.bmp
				}
			}
		}
		ui.Box(c).Size(sz, sz).Radius(6).Shrink(0).Background(fg.Alpha(0.14)).Children(func() {
			if bmp != nil {
				artImage(c, bmp, 6, 1)
			} else {
				ui.Box(c).Fill().Center().Children(func() {
					ui.Icon(c, iconNote).Size(sz*0.52, sz*0.52).TextColor(subFg)
				})
			}
		})
	}

	renderControls := func() {
		if !s.taskbarShowControls() {
			st.ctrlRect = ui.Rect{}
			return
		}
		row := ui.Row(c.Key("tb-ctrls")).Gap(2).AlignItems(ui.Center).Shrink(0).Draw(func(_ *ui.Painter, r ui.Rect) {
			st.ctrlRect = r
		})
		btnSz := float32(22)
		icSz := float32(12)
		row.Children(func() {
			mkBtn := func(key, label string, icon *ui.SVG, fn func()) {
				b := ui.ButtonBase(c.Key(key)).Size(btnSz, btnSz).Radius(999).Center().FocusRing(false).Label(label).Cursor(ui.CursorPointer)
				if b.Hovered() {
					b.Background(fg.Alpha(0.16))
				}
				b.Children(func() { ui.Icon(c, icon).Size(icSz, icSz).TextColor(fg) })
				if b.Clicked() && a.pl != nil {
					fn()
				}
			}
			mkBtn("tb-prev", "上一首", iconPrev, func() { a.pl.Prev() })
			playIc := iconPlay
			if a.pl != nil && a.pl.Playing() {
				playIc = iconPause
			}
			mkBtn("tb-play", "播放或暂停", playIc, func() { a.pl.TogglePlay() })
			mkBtn("tb-next", "下一首", iconNext, func() { a.pl.Next() })
		})
	}

	renderText := func() {
		mainSz := float32(12.5) * scale
		subSz := float32(10.5) * scale
		if !twoLine {
			mainSz = float32(13.5) * scale
		}
		gap := float32(max(0, min(16, s.TaskbarLineGap)))
		col := ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(gap).AlignItems(contentAlign).Justify(ui.Center).Opacity(alpha).Translate(0, shiftY)
		col.Children(func() {
			drawLine := func(txt string, sz float32, weight int, colr ui.Color, karaoke bool) {
				t := ui.Text(c, txt).FontSize(sz).FontWeight(weight).TextColor(colr).SingleLine()
				if fontFam != "" {
					t.Font(fontFam)
				}
				if karaoke && s.taskbarKaraoke() && !s.TaskbarSongInfoOnly {
					t.TextColor(colr)
				}
			}
			origTop := s.TaskbarOrigPos != "bottom"
			if twoLine && !origTop {
				drawLine(subText, subSz, 450, subFg, false)
				drawLine(mainText, mainSz, 650, fg, true)
			} else if twoLine {
				drawLine(mainText, mainSz, 650, fg, true)
				drawLine(subText, subSz, 450, subFg, false)
			} else {
				drawLine(mainText, mainSz, 650, fg, true)
			}
		})
	}

	ui.Row(c.Key("tb-root")).Fill().Padding(0, 6).Gap(8).AlignItems(ui.Center).Children(func() {
		if !artOnRight {
			renderArt()
		}
		renderText()
		if artOnRight {
			renderArt()
		}
		renderControls()
	})
}

func (a *app) toggleTaskbarTester() {
	if a.taskbar.testing {
		a.closeTaskbarTester()
		a.redraw()
		return
	}
	layout := probeTaskbarLayout(a.settings.TaskbarArea)
	a.taskbar.layout = layout
	raw, path, err := exportTaskbarLayoutJSON(layout)
	if err == nil && raw != "" {
		mygo.Clipboard.WriteText(raw)
		if path != "" {
			a.toast = "任务栏布局已复制并导出：" + path
		} else {
			a.toast = "任务栏布局 JSON 已复制到剪贴板"
		}
	}
	if layout.OK && a.win != nil {
		a.taskbar.testing = true
		w := max(120, pxToDIP(layout.Bar.Width(), layout.DPI))
		h := max(32, pxToDIP(layout.Bar.Height(), layout.DPI))
		tw := a.floatWindow(" 任务栏区域预览", 0, 0, w, h, a.taskbarTesterView, func() {
			a.closeTaskbarTester()
		})
		a.taskbar.testWin = tw
		tw.Show()
		placeTaskbarWindowPx(tw.NativeHandle(), layout.Bar.Left, layout.Bar.Top, layout.Bar.Width(), layout.Bar.Height())
		setTaskbarWindowClickThrough(tw.NativeHandle(), true)
	}
	a.redraw()
}

func (a *app) closeTaskbarTester() {
	a.taskbar.testing = false
	if w := a.taskbar.testWin; w != nil {
		a.taskbar.testWin = nil
		w.Hide()
		w.Destroy()
	}
}

func (a *app) taskbarTesterView(c *ui.Context) {
	l := a.taskbar.layout
	if !l.OK || l.Bar.Empty() {
		return
	}
	barL := float32(l.Bar.Left)
	dpi := l.DPI
	drawBox := func(r taskbarRect, fill, border ui.Color, label string) {
		if r.Empty() {
			return
		}
		x := float32(pxToDIP(r.Left-int(barL), dpi))
		w := float32(pxToDIP(r.Width(), dpi))
		h := float32(pxToDIP(r.Height(), dpi))
		ui.Box(c).Absolute().Left(x).Top(2).Width(max(4, w)).Height(max(12, h-4)).Radius(4).
			Background(fill).Border(1, border).Center().Children(func() {
			if w >= 56 {
				ui.Text(c, label).FontSize(10).FontWeight(700).TextColor(white).SingleLine()
			}
		})
	}
	ui.Box(c).Fill().Children(func() {
		drawBox(l.LeftArea, ui.RGBA(59, 130, 246, 0.28), ui.RGBA(96, 165, 250, 0.9), "左区")
		drawBox(l.CenterArea, ui.RGBA(168, 85, 247, 0.22), ui.RGBA(192, 132, 252, 0.8), "中区")
		drawBox(l.RightArea, ui.RGBA(34, 197, 94, 0.28), ui.RGBA(74, 222, 128, 0.9), "右区")
		drawBox(l.ChosenArea, ui.RGBA(244, 63, 94, 0.25), ui.RGBA(251, 113, 133, 0.95), "当前使用")
	})
}

func (a *app) ensureTaskbarDrafts() {
	st := &a.taskbar
	if st.draftsInit {
		return
	}
	s := &a.settings
	st.draftsInit = true
	st.fontDraft = s.TaskbarFont
	st.vertDraft = fmt.Sprintf("%.1f, %.1f", s.TaskbarOffsetY, s.TaskbarLineGap)
	if s.TaskbarMaxWidth <= 0 {
		st.maxWDraft = "∞"
	} else {
		st.maxWDraft = strconv.Itoa(s.TaskbarMaxWidth)
	}
	st.margDraft = fmt.Sprintf("%d, %d", s.TaskbarMarginLeft, s.TaskbarMarginRight)
}

func parsePairFloat(raw string) (float64, float64, bool) {
	parts := strings.Split(strings.ReplaceAll(raw, "，", ","), ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	a, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	b, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return a, b, true
}

func parsePairInt(raw string) (int, int, bool) {
	parts := strings.Split(strings.ReplaceAll(raw, "，", ","), ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	a, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	b, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return a, b, true
}

func (a *app) settingsTaskbarLyricsPage(k *settingsKit) {
	c, ink, s := k.c, k.ink, &a.settings
	st := &a.taskbar
	a.ensureTaskbarDrafts()
	apply := func() {
		a.changed()
		a.applyTaskbarLyrics()
	}

	ui.Row(c.Key("tb-settings-head")).Gap(8).AlignItems(ui.Center).Margin(0, 0, 12, 0).Children(func() {
		if k.button("tb-back-lyrics", "返回歌词设置", iconBack, false, false).Clicked() {
			st.subpage = false
		}
		ui.Text(c, "任务栏歌词").FontSize(18).FontWeight(700).Margin(0, 0, 0, 4)
		ui.Spacer(c)
		k.toggle("tb-master-on", "开启任务栏歌词", &s.TaskbarLyrics, false, apply)
	})

	k.group("区域与对齐", func() {
		k.rowOf(settingRow{label: "轮询频率", desc: "选择任务栏区域检测的轮询频率，高轮询频率可带来更及时的位置更新，低轮询频率可带来更低的性能占用", keep: true}, func() {
			opts := []struct{ v, l string }{{"low", "低"}, {"medium", "中（默认）"}, {"high", "高"}}
			labels := []string{"低", "中（默认）", "高"}
			cur := opts[1].l
			for _, o := range opts {
				if o.v == s.TaskbarPollRate {
					cur = o.l
				}
			}
			k.choose("tb-poll", "轮询频率", cur, labels, func(i int) { s.TaskbarPollRate = opts[i].v; apply() })
		})
		k.row("任务栏区域", "自动识别任务栏空白区域，也可手动指定左侧、中间或右侧", func() {
			opts := []struct{ v, l string }{{"auto", "自动（默认）"}, {"left", "左侧"}, {"center", "中间"}, {"right", "右侧"}}
			labels := []string{"自动（默认）", "左侧", "中间", "右侧"}
			cur := opts[0].l
			for _, o := range opts {
				if o.v == s.TaskbarArea {
					cur = o.l
				}
			}
			k.choose("tb-area", "任务栏区域", cur, labels, func(i int) { s.TaskbarArea = opts[i].v; apply() })
		})
		k.row("窗口对齐", "歌词窗口在可用任务栏区域内的水平对齐方式", func() {
			opts := []struct{ v, l string }{{"auto", "自动（默认）"}, {"left", "靠左"}, {"center", "居中"}, {"right", "靠右"}}
			labels := []string{"自动（默认）", "靠左", "居中", "靠右"}
			cur := opts[0].l
			for _, o := range opts {
				if o.v == s.TaskbarWinAlign {
					cur = o.l
				}
			}
			k.choose("tb-winalign", "窗口对齐", cur, labels, func(i int) { s.TaskbarWinAlign = opts[i].v; apply() })
		})
		k.row("内容对齐", "歌词文字在任务栏窗口内部的对齐方式", func() {
			opts := []struct{ v, l string }{{"auto", "自动（默认）"}, {"left", "靠左"}, {"center", "居中"}, {"right", "靠右"}}
			labels := []string{"自动（默认）", "靠左", "居中", "靠右"}
			cur := opts[0].l
			for _, o := range opts {
				if o.v == s.TaskbarContentAlign {
					cur = o.l
				}
			}
			k.choose("tb-ctalign", "内容对齐", cur, labels, func(i int) { s.TaskbarContentAlign = opts[i].v; apply() })
		})
		k.row("专辑图片对齐", "设置专辑封面位于歌词左侧或右侧", func() {
			opts := []struct{ v, l string }{{"auto", "自动（默认）"}, {"left", "左侧"}, {"right", "右侧"}}
			labels := []string{"自动（默认）", "左侧", "右侧"}
			cur := opts[0].l
			for _, o := range opts {
				if o.v == s.TaskbarArtAlign {
					cur = o.l
				}
			}
			k.choose("tb-artalign", "专辑图片对齐", cur, labels, func(i int) { s.TaskbarArtAlign = opts[i].v; apply() })
		})
		origLabel := "展开"
		if st.openOrig {
			origLabel = "收起"
		}
		k.row("原文位置", "双行模式下设置原文位于上方或下方", func() {
			if k.button("tb-orig-toggle", origLabel, nil, false, false).Clicked() {
				st.openOrig = !st.openOrig
			}
		})
		if st.openOrig {
			k.sub("原文排列", "", true, func() {
				idx := 0
				if s.TaskbarOrigPos == "bottom" {
					idx = 1
				}
				a.segmentedControl(c.Key("tb-orig-pos"), &idx, []string{"原文在上", "原文在下"}, true, func(i int) {
					if i == 1 {
						s.TaskbarOrigPos = "bottom"
					} else {
						s.TaskbarOrigPos = "top"
					}
					apply()
				})
			})
		}
		k.row("自适应尺寸", "根据当前歌词长度自动调整窗口宽度", func() {
			v := s.taskbarAutoSize()
			k.toggle("tb-autosize", "自适应尺寸", &v, false, func() { setBoolPtr(&s.TaskbarAutoSize, v); apply() })
		})
	})

	k.group("显示与样式", func() {
		k.rowOf(settingRow{label: "颜色模式", desc: "选择颜色主题", keep: true}, func() {
			opts := []struct{ v, l string }{{"taskbar", "跟随任务栏（默认）"}, {"light", "浅色文字"}, {"dark", "深色文字"}, {"accent", "跟随主题色"}}
			labels := []string{"跟随任务栏（默认）", "浅色文字", "深色文字", "跟随主题色"}
			cur := opts[0].l
			for _, o := range opts {
				if o.v == s.TaskbarColorMode {
					cur = o.l
				}
			}
			k.choose("tb-color", "颜色模式", cur, labels, func(i int) { s.TaskbarColorMode = opts[i].v; apply() })
		})
		k.rowOf(settingRow{label: "双行模式", desc: "关闭后将只显示一行歌词", keep: true}, func() {
			v := s.taskbarTwoLine()
			k.toggle("tb-twoline", "双行模式", &v, false, func() { setBoolPtr(&s.TaskbarTwoLine, v); apply() })
		})
		k.rowOf(settingRow{label: "卡拉 OK 模式", desc: "在歌词包含逐字时间轴时，为任务栏歌词启用逐字进度效果", keep: true}, func() {
			v := s.taskbarKaraoke()
			k.toggle("tb-karaoke", "卡拉 OK 模式", &v, false, func() { setBoolPtr(&s.TaskbarKaraoke, v); apply() })
		})
		k.rowOf(settingRow{label: "隐藏翻译和音译", desc: "隐藏翻译和音译，在其可用时", keep: true}, func() {
			k.toggle("tb-hidesub", "隐藏翻译和音译", &s.TaskbarHideSub, false, apply)
		})
		k.rowOf(settingRow{label: "仅显示歌曲信息", desc: "开启后，任务栏歌词将只显示歌名和艺人名，不显示歌词", keep: true}, func() {
			k.toggle("tb-songonly", "仅显示歌曲信息", &s.TaskbarSongInfoOnly, false, apply)
		})
		k.rowOf(settingRow{label: "自动隐藏", desc: "开启后，任务栏歌词将在暂停时自动隐藏", keep: true}, func() {
			k.toggle("tb-autohide", "自动隐藏", &s.TaskbarAutoHide, false, apply)
		})
		k.rowOf(settingRow{label: "字号缩放", desc: "设置字体大小缩放", keep: true}, func() {
			val := float64(s.taskbarScale())
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("%d %%", int(math.Round(val*100)))).FontSize(12.5).TextColor(ink.muted).Width(42)
				if sl := ui.Slider(c.Key("tb-scale"), &val, 0.7, 1.4).Width(150); sl.Changed() {
					s.TaskbarScale = math.Round(val*100) / 100
					apply()
				}
			})
		})
		fontDesc := "当前字体家族：默认"
		if strings.TrimSpace(s.TaskbarFont) != "" {
			fontDesc = "当前字体家族：" + strings.TrimSpace(s.TaskbarFont)
		}
		k.rowOf(settingRow{label: "字体家族", desc: fontDesc, keep: true}, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if k.button("tb-font-reset", "恢复", nil, s.TaskbarFont == "", false).Clicked() {
					s.TaskbarFont = ""
					st.fontDraft = ""
					st.editingFnt = false
					apply()
				}
				if k.button("tb-font-custom", "自定义", nil, false, false).Clicked() {
					st.editingFnt = !st.editingFnt
					st.fontDraft = s.TaskbarFont
				}
			})
		})
		if st.editingFnt {
			k.sub("自定义字体名", "", true, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c.Key("tb-font-in"), &st.fontDraft).Placeholder("如 Microsoft YaHei UI").Width(180).FontSize(12.5)
					if k.button("tb-font-ok", "确定", nil, false, false).Clicked() {
						s.TaskbarFont = strings.TrimSpace(st.fontDraft)
						st.editingFnt = false
						apply()
					}
				})
			})
		}
		trLabel := "展开"
		if st.openTrans {
			trLabel = "收起"
		}
		k.rowOf(settingRow{label: "歌词过渡", desc: "选择歌词过渡动画", keep: true}, func() {
			if k.button("tb-tr-toggle", trLabel, nil, false, false).Clicked() {
				st.openTrans = !st.openTrans
			}
		})
		if st.openTrans {
			k.sub("过渡动画", "", true, func() {
				opts := []struct{ v, l string }{{"slide", "纵向滑入"}, {"fade", "淡入淡出"}, {"none", "无动画"}}
				idx := 0
				for i, o := range opts {
					if o.v == s.TaskbarTransition {
						idx = i
					}
				}
				a.segmentedControl(c.Key("tb-tr-seg"), &idx, []string{"纵向滑入", "淡入淡出", "无动画"}, true, func(i int) {
					s.TaskbarTransition = opts[i].v
					apply()
				})
			})
		}
		k.rowOf(settingRow{label: "专辑图片", desc: "显示专辑图片", keep: true}, func() {
			v := s.taskbarShowArt()
			k.toggle("tb-showart", "专辑图片", &v, false, func() { setBoolPtr(&s.TaskbarShowArt, v); apply() })
		})
		k.rowOf(settingRow{label: "控制按钮", desc: "显示播放控制按钮", keep: true}, func() {
			v := s.taskbarShowControls()
			k.toggle("tb-showctrl", "控制按钮", &v, false, func() { setBoolPtr(&s.TaskbarShowControls, v); apply() })
		})
	})

	k.group("微调与诊断", func() {
		k.rowOf(settingRow{label: "纵向调整", desc: "纵向微调任务栏歌词。第一个数值表示垂直偏移量，第二个数值表示歌词行间距", keep: true}, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("tb-vert-in"), &st.vertDraft).Placeholder("0.0, 0.0").Width(90).FontSize(12.5)
				if k.button("tb-vert-ok", "✓", nil, false, false).Clicked() {
					if oy, lg, ok := parsePairFloat(st.vertDraft); ok {
						s.TaskbarOffsetY = max(-20, min(20, oy))
						s.TaskbarLineGap = max(0, min(16, lg))
						st.vertDraft = fmt.Sprintf("%.1f, %.1f", s.TaskbarOffsetY, s.TaskbarLineGap)
						apply()
					} else {
						a.toast = "请输入格式：偏移量, 行间距（例如 0.0, 0.0）"
					}
				}
			})
		})
		k.rowOf(settingRow{label: "自定义最大宽度", desc: "如果你希望窗口宽度不超过某一值，则可以设置自定义最大宽度", keep: true}, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("tb-maxw-in"), &st.maxWDraft).Placeholder("∞").Width(72).FontSize(12.5)
				if k.button("tb-maxw-ok", "✓", nil, false, false).Clicked() {
					raw := strings.TrimSpace(st.maxWDraft)
					if raw == "" || raw == "∞" || raw == "0" {
						s.TaskbarMaxWidth = 0
						st.maxWDraft = "∞"
						apply()
					} else if n, err := strconv.Atoi(raw); err == nil && n > 0 {
						s.TaskbarMaxWidth = max(120, min(2000, n))
						st.maxWDraft = strconv.Itoa(s.TaskbarMaxWidth)
						apply()
					} else {
						a.toast = "请输入正整数宽度，或输入 ∞ / 0 表示不限制"
					}
				}
			})
		})
		k.rowOf(settingRow{label: "自定义边距", desc: "当窗口位置需要微调，或与其他任务栏工具产生遮挡时，可通过自定义边距进行调整（单位：像素）", keep: true}, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("tb-marg-in"), &st.margDraft).Placeholder("0, 0").Width(86).FontSize(12.5)
				if k.button("tb-marg-ok", "✓", nil, false, false).Clicked() {
					if ml, mr, ok := parsePairInt(st.margDraft); ok {
						s.TaskbarMarginLeft = max(-400, min(800, ml))
						s.TaskbarMarginRight = max(-400, min(800, mr))
						st.margDraft = fmt.Sprintf("%d, %d", s.TaskbarMarginLeft, s.TaskbarMarginRight)
						apply()
					} else {
						a.toast = "请输入格式：左边距, 右边距（例如 0, 0）"
					}
				}
			})
		})
		btnLbl := "打开"
		if st.testing {
			btnLbl = "关闭预览"
		}
		k.rowOf(settingRow{label: "任务栏区域测试", desc: "预览识别区域，导出任务栏控件布局以便排查问题", keep: true}, func() {
			if k.button("tb-tester", btnLbl, nil, false, false).Clicked() {
				a.toggleTaskbarTester()
			}
		})
	})
}
