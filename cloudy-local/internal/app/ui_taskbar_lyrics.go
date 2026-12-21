package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
)

// taskbarLyricsState holds the runtime state of the independent transparent
// taskbar lyrics overlay (scheme A: never injected into explorer.exe) and its
// dedicated settings subpage drafts.
type taskbarLyricsState struct {
	win          *mygo.Window
	testWin      *mygo.Window
	done         chan struct{}
	pollRate     string
	layout       taskbarLayout
	through      bool
	hovered      bool
	ctrlWinOpen  bool // stays true until collapse animation finishes, preventing ellipsis flash
	hoverLostAt  time.Time
	ctrlReveal   float32
	ctrlAnimAt   time.Time
	lastKey      string
	swapAt       time.Time
	oldMain      string
	oldSub       string
	measuredW    int // last measured ideal window width in DIPs (excluding hidden controls)
	ctrlRect     ui.Rect
	testing      bool
	subpage      bool // true when viewing Settings -> Lyrics -> Taskbar Lyrics detail page
	openOrig     bool // expand "原文位置"
	openTrans    bool // expand "歌词过渡"
	openTune     bool // expand "微调与诊断" (collapsed by default)
	fontScaleStr string
	artScaleStr  string
	vertDraft    string
	maxWDraft    string
	margDraft    string
	draftsInit   bool
}

// followLyricFont is the taskbar lyrics' font choice that tracks the Now Playing lyric font.
const followLyricFont = "跟随歌词字体"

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
func (s *settings) taskbarShowControls() bool     { return boolDefault(s.TaskbarShowControls, true) }
func (s *settings) taskbarAutoHideControls() bool { return boolDefault(s.TaskbarAutoHideControls, true) }

func (s *settings) taskbarScale() float32 {
	if s.TaskbarScale <= 0 {
		return 1
	}
	return float32(max(0.6, min(1.6, s.TaskbarScale)))
}

func (s *settings) taskbarArtScale() float32 {
	if s.TaskbarArtScale <= 0 {
		return 1
	}
	return float32(max(0.6, min(1.6, s.TaskbarArtScale)))
}

func (s *settings) taskbarControlSizes() (btnSz, icSz, totalW float32) {
	sc := s.taskbarArtScale()
	btnSz = float32(math.Round(float64(max(18, min(28, 22*sc)))))
	icSz = float32(math.Round(float64(max(10, min(16, 12*sc)))))
	totalW = btnSz*3 + 2*2 + 8 // 3 buttons + gaps + margin toward text
	return btnSz, icSz, totalW
}

func (a *app) taskbarAlignedSide() string {
	align := a.settings.TaskbarWinAlign
	if align == "" || align == "auto" {
		align = a.settings.TaskbarArea
	}
	switch align {
	case "right":
		return "right"
	case "center":
		return "center"
	default:
		// Single source of truth matching taskbarTargetRectPx (default anchors x = left).
		return "left"
	}
}

// taskbarCtrlPlacement determines which side controls appear on and whether they
// should emerge from beneath the lyrics/cover edge (when user overrides direction
// opposite to the window alignment) instead of pushing the lyrics aside.
func (a *app) taskbarCtrlPlacement() (ctrlOnLeft, emergeUnder bool) {
	aligned := a.taskbarAlignedSide()
	switch a.settings.TaskbarCtrlDir {
	case "left":
		return true, aligned == "right"
	case "right":
		return false, aligned == "left"
	default:
		return aligned == "left", false
	}
}

func (a *app) taskbarControlsOnLeft() bool {
	left, _ := a.taskbarCtrlPlacement()
	return left
}

func parsePercentScale(raw string) (float64, bool) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return max(0.6, min(1.6, math.Round(v)/100)), true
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

// taskbarFontFamily resolves settings.TaskbarFont, following the lyric font when empty
// and staying compatible with both uiFonts/picker IDs and legacy raw family names.
func (a *app) taskbarFontFamily() string {
	id := strings.TrimSpace(a.settings.TaskbarFont)
	if id == "" {
		return a.lyricFamily()
	}
	if id == "default" {
		return defaultFontFamily()
	}
	if f := fontOf(id); f.id != "" {
		return familyOf(id)
	}
	if def := defaultFontFamily(); def != "" {
		return id + ", " + def
	}
	return id
}

func (a *app) taskbarFontLabel() string {
	id := strings.TrimSpace(a.settings.TaskbarFont)
	if id == "" {
		return followLyricFont
	}
	if id == "default" {
		return "默认"
	}
	if f := fontOf(id); f.id != "" {
		return f.label
	}
	return id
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
	if a.settings.TaskbarFont != "" {
		a.loadFontOf(a.settings.TaskbarFont)
	}
	if a.taskbar.win == nil {
		layout := probeTaskbarLayout(a.settings.TaskbarArea)
		a.taskbar.layout = layout
		w, h := 280, 40
		if !layout.ChosenArea.Empty() {
			w = min(max(96, pxToDIP(layout.ChosenArea.Width(), layout.DPI)), 480)
			h = max(32, pxToDIP(layout.ChosenArea.Height(), layout.DPI))
		}
		win := a.floatWindow(" 任务栏歌词", 0, 0, w, h, a.taskbarLyricsView, func() {
			a.settings.TaskbarLyrics = false
			a.stopTaskbarLyrics()
		})
		a.taskbar.win = win
		a.taskbar.through = true
		win.SetIgnoreMouseEvents(true)
		win.Show()
		a.placeTaskbarLyrics(true)
		a.startTaskbarLyricsWatch(true)
		return
	}
	a.placeTaskbarLyrics(true)
	a.startTaskbarLyricsWatch(false)
	a.taskbar.win.Invalidate()
}

func (a *app) stopTaskbarLyrics() {
	if a.taskbar.done != nil {
		close(a.taskbar.done)
		a.taskbar.done = nil
		a.taskbar.pollRate = ""
	}
	if w := a.taskbar.win; w != nil {
		a.taskbar.win = nil
		w.Hide()
		w.Destroy()
	}
	a.taskbar.measuredW = 0
	a.taskbar.hovered = false
	a.taskbar.ctrlWinOpen = false
	a.taskbar.hoverLostAt = time.Time{}
	a.taskbar.ctrlReveal = 0
	a.taskbar.ctrlRect = ui.Rect{}
	a.taskbar.lastKey = ""
	a.taskbar.oldMain = ""
	a.taskbar.oldSub = ""
	a.taskbar.swapAt = time.Time{}
	a.closeTaskbarTester()
}

func (a *app) startTaskbarLyricsWatch(force bool) {
	rate := a.settings.TaskbarPollRate
	if !force && a.taskbar.done != nil && a.taskbar.pollRate == rate {
		return
	}
	if a.taskbar.done != nil {
		close(a.taskbar.done)
		a.taskbar.done = nil
	}
	done := make(chan struct{})
	a.taskbar.done = done
	a.taskbar.pollRate = rate
	go func() {
		// Poll hover state briskly (60ms) while probing UIA taskbar layout on the
		// background goroutine so COM never stalls the UI main thread.
		const hoverTick = 60 * time.Millisecond
		pollEvery := a.settings.taskbarPollInterval()
		lastPoll := time.Now()
		ticker := time.NewTicker(hoverTick)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case now := <-ticker.C:
				doPoll := now.Sub(lastPoll) >= pollEvery
				var probed *taskbarLayout
				if doPoll {
					lastPoll = now
					area := a.settings.TaskbarArea
					l := probeTaskbarLayout(area)
					probed = &l
				}
				a.post(func() {
					if a.taskbar.win == nil || !a.settings.TaskbarLyrics {
						return
					}
					if probed != nil {
						a.taskbar.layout = *probed
						a.placeTaskbarLyricsLayout(*probed, false)
						a.taskbar.win.Invalidate()
					}
					a.updateTaskbarClickThrough()
				})
			}
		}
	}()
}

// taskbarTextEstimateDIP estimates single-line text width before live measurement runs.
func taskbarTextEstimateDIP(text string, fontSize float32) float32 {
	var width float32
	for _, r := range text {
		switch {
		case r <= 0x7f:
			if unicode.IsSpace(r) {
				width += fontSize * 0.30
			} else if unicode.IsUpper(r) || r == 'm' || r == 'w' {
				width += fontSize * 0.72
			} else {
				width += fontSize * 0.56
			}
		default:
			width += fontSize * 1.02
		}
	}
	return width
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
	ctrlExtra := 0
	ctrlPinned := a.settings.taskbarShowControls() && !a.settings.taskbarAutoHideControls()
	if a.settings.taskbarShowControls() && (ctrlPinned || a.taskbar.hovered || a.taskbar.ctrlWinOpen) {
		_, _, ctrlW := a.settings.taskbarControlSizes()
		ctrlExtra = int(math.Ceil(float64(ctrlW)))
	}
	if a.settings.taskbarAutoSize() {
		estDIP := a.taskbar.measuredW
		if estDIP <= 0 {
			mainLine, subLine, _, _ := a.taskbarCurrentState()
			scale := a.settings.taskbarScale()
			artSc := a.settings.taskbarArtScale()
			mainSz := float32(13.5) * scale
			subSz := float32(10.5) * scale
			if a.settings.taskbarTwoLine() && subLine != "" {
				mainSz = float32(12.5) * scale
			}
			textW := taskbarTextEstimateDIP(mainLine, mainSz)
			if a.settings.taskbarTwoLine() && subLine != "" {
				textW = max(textW, taskbarTextEstimateDIP(subLine, subSz))
			}
			extra := float32(20) // horizontal padding + slack
			if a.settings.taskbarShowArt() {
				extra += float32(math.Round(float64(28*artSc))) + 8
			}
			estDIP = int(math.Ceil(float64(textW + extra)))
		}
		capDIP := 720
		if a.settings.TaskbarMaxWidth > 0 {
			capDIP = a.settings.TaskbarMaxWidth
		}
		estDIP = max(84, min(estDIP, capDIP)) + ctrlExtra
		w = min(right-left, dipToPx(estDIP, dpi))
	} else if a.settings.TaskbarMaxWidth > 0 && ctrlExtra > 0 {
		w = min(right-left, dipToPx(a.settings.TaskbarMaxWidth+ctrlExtra, dpi))
	}
	switch a.taskbarAlignedSide() {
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

func (a *app) placeTaskbarLyrics(forceZ bool) {
	win := a.taskbar.win
	if win == nil {
		return
	}
	layout := probeTaskbarLayout(a.settings.TaskbarArea)
	a.taskbar.layout = layout
	a.placeTaskbarLyricsLayout(layout, forceZ)
}

func (a *app) placeTaskbarLyricsLayout(layout taskbarLayout, forceZ bool) {
	win := a.taskbar.win
	if win == nil {
		return
	}
	x, y, w, h, visible := a.taskbarTargetRectPx(layout)
	if !visible {
		if win.IsVisible() {
			win.Hide()
		}
		return
	}
	if !win.IsVisible() {
		win.Show()
		forceZ = true
	}
	placeTaskbarWindowPx(win.NativeHandle(), x, y, w, h, forceZ)
	win.SetIgnoreMouseEvents(a.taskbar.through)
}

func (a *app) updateTaskbarClickThrough() {
	win := a.taskbar.win
	if win == nil || !win.IsVisible() {
		return
	}
	st := &a.taskbar
	cur := mygo.Screen.CursorScreenPoint()
	b := win.Bounds()
	inside := cur.X >= b.X-2 && cur.X <= b.X+b.Width+2 && cur.Y >= b.Y-1 && cur.Y <= b.Y+b.Height+1
	now := time.Now()
	ctrlPinned := a.settings.taskbarShowControls() && !a.settings.taskbarAutoHideControls()
	wantHovered := st.hovered
	if a.settings.taskbarShowControls() && !ctrlPinned {
		if inside {
			wantHovered = true
			st.hoverLostAt = time.Time{}
		} else if st.hovered {
			if st.hoverLostAt.IsZero() {
				st.hoverLostAt = now
			} else if now.Sub(st.hoverLostAt) >= 180*time.Millisecond {
				wantHovered = false
				st.hoverLostAt = time.Time{}
			}
		}
	} else {
		wantHovered = false
		st.hoverLostAt = time.Time{}
	}
	if wantHovered != st.hovered {
		st.hovered = wantHovered
		st.ctrlAnimAt = now
		if wantHovered && !st.ctrlWinOpen {
			st.ctrlWinOpen = true
			a.placeTaskbarLyricsLayout(st.layout, false)
		}
		win.Invalidate()
	}
	if ctrlPinned && st.ctrlWinOpen {
		st.ctrlWinOpen = false
	}
	// Enable clicks whenever controls are shown (pinned or revealed) and cursor is inside.
	wantThrough := !((ctrlPinned || st.hovered) && inside && a.settings.taskbarShowControls())
	if wantThrough != st.through {
		st.through = wantThrough
		win.SetIgnoreMouseEvents(wantThrough)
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

func (a *app) taskbarCurrentState() (mainText, subText string, line lyrics.Line, pos time.Duration) {
	if a.pl == nil {
		return "Cloudy Multi", "", lyrics.Line{}, 0
	}
	cur := a.pl.Current()
	if cur == nil {
		return "Cloudy Multi", "", lyrics.Line{}, 0
	}
	if a.settings.TaskbarSongInfoOnly {
		return cur.Name, taskbarArtistText(cur), lyrics.Line{}, 0
	}
	lines, _ := a.pl.Lyrics()
	if len(lines) == 0 {
		return cur.Name, taskbarArtistText(cur), lyrics.Line{}, 0
	}
	pos = a.pl.Position()
	idx := -1
	for i := range lines {
		if lines[i].At <= pos {
			idx = i
		} else {
			break
		}
	}
	if idx < 0 {
		return cur.Name, taskbarArtistText(cur), lyrics.Line{}, pos
	}
	line = lines[idx]
	mainText = strings.TrimSpace(line.Text)
	if !a.settings.TaskbarHideSub {
		subText = strings.TrimSpace(line.Translation)
		if subText == "" {
			subText = strings.TrimSpace(line.Roman)
		}
	}
	// When two-line mode is on and there is no translation/romanization (e.g.
	// Chinese songs), fall back to the next lyric line like DeskNext.
	if a.settings.taskbarTwoLine() && subText == "" {
		for j := idx + 1; j < len(lines); j++ {
			if next := strings.TrimSpace(lines[j].Text); next != "" {
				subText = next
				break
			}
		}
	}
	if mainText == "" {
		mainText = cur.Name
	}
	return mainText, subText, line, pos
}

func (a *app) taskbarCurrentLines() (mainText, subText string) {
	mainText, subText, _, _ = a.taskbarCurrentState()
	return mainText, subText
}

func (a *app) taskbarColors() (fg, sub, shadow ui.Color) {
	dark := a.taskbar.layout.TaskbarDark
	mode := a.settings.TaskbarColorMode
	switch mode {
	case "", "taskbar":
		// Follow taskbar light/dark theme.
	case "light":
		dark = true
	case "dark":
		dark = false
	case "accent":
		return a.pal.accent, a.pal.accent.Alpha(0.82), ui.RGBA(0, 0, 0, 0.45)
	default:
		var art *artwork
		if a.pl != nil && a.art != nil {
			if cur := a.pl.Current(); cur != nil && cur.Album.ImageURL != "" {
				art = a.art.get(sizedImage(cur.Album.ImageURL, 96), false)
			}
		}
		c := a.resolveLyricPresetColorFor(mode, art, a.pal.accent)
		if colorLuminance(c) < 0.35 {
			return c, c.Alpha(0.78), ui.RGBA(255, 255, 255, 0.65)
		}
		return c, c.Alpha(0.80), ui.RGBA(0, 0, 0, 0.55)
	}
	if dark {
		return ui.RGBA(255, 255, 255, 0.96), ui.RGBA(230, 234, 244, 0.78), ui.RGBA(0, 0, 0, 0.55)
	}
	return ui.RGBA(20, 20, 24, 0.96), ui.RGBA(50, 50, 60, 0.78), ui.RGBA(255, 255, 255, 0.65)
}

func (a *app) taskbarLyricsView(c *ui.Context) {
	a.floatTheme(c)
	st := &a.taskbar
	s := &a.settings
	scale := s.taskbarScale()
	artScale := s.taskbarArtScale()
	mainText, subText, curLine, pos := a.taskbarCurrentState()
	twoLine := s.taskbarTwoLine() && subText != ""
	fg, subFg, shadowFg := a.taskbarColors()
	fontFam := a.taskbarFontFamily()
	winW, winH := c.Size()

	mainSz := float32(12.0) * scale
	subSz := float32(10.0) * scale
	lineMult := float32(1.16)
	if !twoLine {
		mainSz = float32(13.5) * scale
		lineMult = 1.24
	}

	// Measure actual rendered text width for compact autoSize (excluding hover controls).
	mainW, _ := c.MeasureText(0, ui.Span{Text: mainText, Font: fontFam, Size: mainSz, Weight: 650})
	subW := float32(0)
	if twoLine {
		subW, _ = c.MeasureText(0, ui.Span{Text: subText, Font: fontFam, Size: subSz, Weight: 450})
	}
	artMax := float32(34)
	if winH > 12 {
		artMax = max(18, winH-6)
	}
	artSz := min(artMax, float32(math.Round(float64(28*artScale))))
	btnSz, icSz, ctrlTotalW := s.taskbarControlSizes()
	extraW := float32(20) // padding (6*2) + slack (8)
	if s.taskbarShowArt() {
		extraW += artSz + 8
	}
	idealW := int(math.Ceil(float64(max(mainW, subW) + extraW)))
	if s.taskbarAutoSize() && (idealW-st.measuredW > 4 || st.measuredW-idealW > 4) {
		st.measuredW = idealW
		if st.win != nil {
			a.post(func() { a.placeTaskbarLyricsLayout(st.layout, false) })
		}
	}

	// Smooth directional reveal for auto-hidden hover controls (or steady 1 when pinned).
	// Keep ctrlWinOpen true throughout the entire collapse animation so the OS
	// window doesn't shrink early and cause a momentary ellipsis flash.
	ctrlPinned := s.taskbarShowControls() && !s.taskbarAutoHideControls()
	targetReveal := float32(0)
	if s.taskbarShowControls() && (ctrlPinned || st.hovered) {
		targetReveal = 1
	}
	now := c.Now()
	if ctrlPinned {
		st.ctrlReveal = 1
		st.ctrlAnimAt = time.Time{}
	} else if st.ctrlAnimAt.IsZero() {
		st.ctrlReveal = targetReveal
	} else {
		const animDur = 200 * time.Millisecond
		dt := clamp01(float32(time.Since(st.ctrlAnimAt)) / float32(animDur))
		if dt >= 1 || a.motion == motionOff {
			st.ctrlReveal = targetReveal
			st.ctrlAnimAt = time.Time{}
			if !st.hovered && st.ctrlWinOpen {
				st.ctrlWinOpen = false
				if st.win != nil {
					a.post(func() { a.placeTaskbarLyricsLayout(st.layout, false) })
				}
			}
		} else {
			e := easeOutCubic(dt)
			if targetReveal > 0 {
				st.ctrlReveal = e
			} else {
				st.ctrlReveal = 1 - e
			}
			c.AnimationFrame()
		}
	}
	ctrlOpen := ctrlPinned || st.ctrlWinOpen
	showCtrls := s.taskbarShowControls() && (ctrlPinned || st.hovered || st.ctrlWinOpen || st.ctrlReveal > 0.01)
	ctrlOnLeft, emergeUnder := a.taskbarCtrlPlacement()

	// Track transition animation on line change.
	if mainText != st.lastKey {
		if st.lastKey != "" && s.TaskbarTransition != "none" && a.motion != motionOff {
			st.oldMain = st.lastKey
			st.swapAt = now
		} else {
			st.oldMain = ""
			st.oldSub = ""
		}
		st.lastKey = mainText
	}
	var inAlpha float32 = 1
	var inShiftY float32
	var outAlpha float32
	var outShiftY float32
	transitioning := false
	if !st.swapAt.IsZero() && s.TaskbarTransition != "none" && a.motion != motionOff {
		const dur = 240 * time.Millisecond
		p := clamp01(float32(now.Sub(st.swapAt)) / float32(dur))
		if p >= 1 {
			st.swapAt = time.Time{}
			st.oldMain = ""
			st.oldSub = ""
		} else {
			transitioning = true
			e := easeOutCubic(p)
			inAlpha = e
			outAlpha = 1 - e
			if s.TaskbarTransition == "" || s.TaskbarTransition == "slide" {
				inShiftY = (1 - e) * 8
				outShiftY = -e * 8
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

	renderArt := func() {
		if !s.taskbarShowArt() {
			return
		}
		var bmp *ui.Bitmap
		if a.pl != nil && a.art != nil {
			if cur := a.pl.Current(); cur != nil && cur.Album.ImageURL != "" {
				if aw := a.art.get(sizedImage(cur.Album.ImageURL, 96), false); aw != nil {
					bmp = aw.bmp
				}
			}
		}
		ui.Box(c).Size(artSz, artSz).Radius(6).Shrink(0).Background(fg.Alpha(0.14)).Children(func() {
			if bmp != nil {
				artImage(c, bmp, 6, 1)
			} else {
				ui.Box(c).Fill().Center().Children(func() {
					ui.Icon(c, iconNote).Size(artSz*0.52, artSz*0.52).TextColor(subFg)
				})
			}
		})
	}

	renderControls := func() {
		if !showCtrls {
			st.ctrlRect = ui.Rect{}
			return
		}
		slideDist := ctrlTotalW * 0.35
		slideDir := slideDist
		if emergeUnder {
			// Emerge cleanly out from the adjacent lyrics/cover edge seam.
			slideDist = ctrlTotalW
			if ctrlOnLeft {
				slideDir = slideDist
			} else {
				slideDir = -slideDist
			}
		} else if ctrlOnLeft {
			slideDir = -slideDist
		}
		row := ui.Row(c.Key("tb-ctrls")).Gap(2).AlignItems(ui.Center).Shrink(0).
			Opacity(st.ctrlReveal).Translate(slideDir*(1-st.ctrlReveal), 0).
			Draw(func(_ *ui.Painter, r ui.Rect) {
				st.ctrlRect = r
			})
		row.Children(func() {
			mkBtn := func(key, label string, icon *ui.SVG, fn func()) {
				b := ui.ButtonBase(c.Key(key)).Size(btnSz, btnSz).Radius(999).Center().FocusRing(false).Label(label).Cursor(ui.CursorPointer)
				if b.Hovered() {
					b.Background(fg.Alpha(0.18))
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

	drawShadowedText := func(key any, txt string, sz float32, weight int, colr ui.Color) ui.Element {
		box := ui.Box(c.Key(key)).Height(sz * lineMult).Shrink(1).MinWidth(0)
		box.Children(func() {
			sh := ui.Text(c.Key("sh"), txt).FontSize(sz).FontWeight(weight).TextColor(shadowFg).SingleLine().Translate(0.6, 0.8)
			tx := ui.Text(c.Key("tx"), txt).FontSize(sz).FontWeight(weight).TextColor(colr).SingleLine().Absolute().Left(0).Top(0).Right(0)
			if fontFam != "" {
				sh.Font(fontFam)
				tx.Font(fontFam)
			}
		})
		return box
	}

	// Body ALWAYS keeps its full natural width (winW - ctrlTotalW when ctrlOpen)
	// and slides smoothly via Translate so lyrics NEVER squeeze or flash ellipses.
	bodyW := winW
	if ctrlOpen && s.taskbarShowControls() {
		bodyW = max(float32(60), winW-ctrlTotalW)
	}
	availTextW := max(float32(40), bodyW-extraW+8)
	hasKaraoke := s.taskbarKaraoke() && !s.TaskbarSongInfoOnly && len(curLine.Words) > 0 && curLine.Text == mainText && mainW <= availTextW+2

	drawMainLine := func(key any, txt string, alpha, shiftY float32, allowKaraoke bool) {
		if allowKaraoke && hasKaraoke {
			at, feather := a.deskSweepX(curLine.Words, ui.Font{Family: fontFam, Size: mainSz, Weight: 650}, pos)
			if a.pl != nil && a.pl.Playing() {
				c.AnimationFrame()
			}
			lineBox := ui.Box(c.Key(key)).Width(mainW).Height(mainSz*lineMult).Shrink(0).Clip().Opacity(alpha).Translate(0, shiftY)
			lineBox.Children(func() {
				// Subtle base shadow for contrast on translucent taskbars.
				sh := ui.Text(c.Key("ksh"), txt).FontSize(mainSz).FontWeight(650).TextColor(shadowFg).SingleLine().Absolute().Left(0.6).Top(0.8)
				if fontFam != "" {
					sh.Font(fontFam)
				}
				deskSwept(c, at, feather, 0, func(sk any, lit float32) ui.Element {
					colr := fg.Alpha(0.50).Mix(fg, lit)
					el := ui.Text(c.Key(sk), txt).FontSize(mainSz).FontWeight(650).TextColor(colr).SingleLine()
					if fontFam != "" {
						el.Font(fontFam)
					}
					return el
				})
			})
			return
		}
		el := drawShadowedText(key, txt, mainSz, 650, fg).Opacity(alpha).Translate(0, shiftY)
		el.MaxWidth(availTextW)
	}

	renderText := func() {
		gap := float32(max(0, min(16, s.TaskbarLineGap)))
		col := ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(gap).AlignItems(contentAlign).Justify(ui.Center).ClipY()
		col.Children(func() {
			drawStack := func(stackKey string, txt string, isMain bool) {
				if isMain {
					if transitioning && st.oldMain != "" && st.oldMain != txt {
						ui.Box(c.Key(stackKey)).Width(min(max(mainW, 80), availTextW)).Height(mainSz * lineMult).Shrink(0).ClipY().Children(func() {
							drawMainLine("out", st.oldMain, outAlpha, outShiftY, false)
							drawMainLine("in", txt, inAlpha, inShiftY, true)
						})
						return
					}
					drawMainLine(stackKey, txt, inAlpha, inShiftY, true)
					return
				}
				drawShadowedText(stackKey, txt, subSz, 450, subFg).MaxWidth(availTextW).Opacity(inAlpha).Translate(0, inShiftY)
			}
			origTop := s.TaskbarOrigPos != "bottom"
			if twoLine && !origTop {
				drawStack("tb-sub", subText, false)
				drawStack("tb-main", mainText, true)
			} else if twoLine {
				drawStack("tb-main", mainText, true)
				drawStack("tb-sub", subText, false)
			} else {
				drawStack("tb-main", mainText, true)
			}
		})
	}

	bodyShift := float32(0)
	if ctrlOpen && s.taskbarShowControls() {
		switch {
		case emergeUnder && ctrlOnLeft:
			// Right-aligned overlay with controls emerging to the left: keep body fixed on the right.
			bodyShift = ctrlTotalW
		case emergeUnder && !ctrlOnLeft:
			// Left-aligned overlay with controls emerging to the right: keep body fixed on the left.
			bodyShift = 0
		case ctrlOnLeft:
			// Anchor left: idle at 0, push smoothly right as controls enter from left.
			bodyShift = ctrlTotalW * st.ctrlReveal
		default:
			// Anchor right: idle at +ctrlTotalW, push smoothly left as controls enter from right.
			bodyShift = ctrlTotalW * (1 - st.ctrlReveal)
		}
	}

	drawCtrlsLayer := func() {
		if !showCtrls {
			return
		}
		ctrlWrap := ui.Row(c.Key("tb-ctrl-wrap")).Absolute().Top(0).Bottom(0).Width(ctrlTotalW).AlignItems(ui.Center).ClipX()
		if ctrlOnLeft {
			ctrlWrap.Left(0).Padding(0, 0, 0, 6)
		} else {
			ctrlWrap.Right(0).Padding(0, 6, 0, 0).Justify(ui.End)
		}
		ctrlWrap.Children(renderControls)
	}

	ui.Box(c.Key("tb-root")).Fill().Children(func() {
		if emergeUnder {
			drawCtrlsLayer()
		}
		ui.Row(c.Key("tb-body")).Absolute().Left(0).Top(0).Bottom(0).Width(bodyW).
			Padding(0, 6).Gap(8).AlignItems(ui.Center).Translate(bodyShift, 0).Children(func() {
			if !artOnRight {
				renderArt()
			}
			renderText()
			if artOnRight {
				renderArt()
			}
		})
		if !emergeUnder {
			drawCtrlsLayer()
		}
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
		tw.SetIgnoreMouseEvents(true)
		tw.Show()
		placeTaskbarWindowPx(tw.NativeHandle(), layout.Bar.Left, layout.Bar.Top, layout.Bar.Width(), layout.Bar.Height(), true)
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
	a.floatTheme(c)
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
	st.fontScaleStr = fmt.Sprintf("%d", int(math.Round(float64(s.taskbarScale()*100))))
	st.artScaleStr = fmt.Sprintf("%d", int(math.Round(float64(s.taskbarArtScale()*100))))
	st.vertDraft = fmt.Sprintf("%.1f, %.1f", s.TaskbarOffsetY, s.TaskbarLineGap)
	if s.TaskbarMaxWidth <= 0 {
		st.maxWDraft = "∞"
	} else {
		st.maxWDraft = strconv.Itoa(s.TaskbarMaxWidth)
	}
	st.margDraft = fmt.Sprintf("%d, %d", s.TaskbarMarginLeft, s.TaskbarMarginRight)
}

// taskbarFontSelect reuses the app's lyric font dropdown & system font picker dialog.
func (a *app) taskbarFontSelect(c *ui.Context, apply func()) {
	id := &a.settings.TaskbarFont
	fonts := a.fontChoices()
	if cur := fontOf(*id); cur.custom() {
		fonts = append(fonts[:len(fonts):len(fonts)], cur)
	}
	labels := make([]string, 0, len(fonts)+2)
	labels = append(labels, followLyricFont)
	chosen := a.taskbarFontLabel()
	for _, f := range fonts {
		labels = append(labels, f.label)
	}
	labels = append(labels, moreFonts)
	own := func(label string) string {
		if label == followLyricFont {
			return a.lyricFamily()
		}
		for _, f := range fonts {
			if f.label == label && f.id != "" && a.fontsLoaded[f.id] {
				return f.family
			}
		}
		return defaultFontFamily()
	}
	if !a.valueSelect(c.Key("tb-font"), "字体家族", &chosen, labels, own) {
		return
	}
	switch chosen {
	case moreFonts:
		a.openTaskbarFontPicker()
		return
	case followLyricFont:
		*id = ""
	default:
		for _, f := range fonts {
			if f.label == chosen {
				if f.id == "" {
					*id = "default"
				} else {
					*id = f.id
				}
				break
			}
		}
	}
	if *id != "" {
		a.loadFontOf(*id)
	}
	apply()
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
		k.rowOf(settingRow{label: "轮询频率", desc: "位置检测频率，低更省电", keep: true}, func() {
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
		k.rowOf(settingRow{label: "颜色模式", desc: "与播放页歌词共用预设，支持自定义保存", keep: true}, func() {
			presets := a.allLyricColorPresets()
			type colorOpt struct{ v, l string }
			opts := make([]colorOpt, 0, len(presets)+2)
			opts = append(opts, colorOpt{"taskbar", "跟随任务栏（默认）"}, colorOpt{"accent", "跟随主题色"})
			for _, p := range presets {
				opts = append(opts, colorOpt{p.id, p.label})
			}
			labels := make([]string, 0, len(opts)+1)
			cur := opts[0].l
			for _, o := range opts {
				labels = append(labels, o.l)
				if o.v == s.TaskbarColorMode || (s.TaskbarColorMode == "" && o.v == "taskbar") {
					cur = o.l
				}
			}
			if s.TaskbarColorMode == "light" {
				cur = "默认纯白"
			} else if s.TaskbarColorMode == "dark" {
				cur = "深墨"
			}
			labels = append(labels, addLyricColorPresetLabel)
			k.choose("tb-color", "颜色模式", cur, labels, func(i int) {
				if i == len(opts) {
					a.openLyricColorPicker(true)
					return
				}
				s.TaskbarColorMode = opts[i].v
				apply()
			})
		})
		k.rowOf(settingRow{label: "双行模式", desc: "关闭后只显示一行", keep: true}, func() {
			v := s.taskbarTwoLine()
			k.toggle("tb-twoline", "双行模式", &v, false, func() { setBoolPtr(&s.TaskbarTwoLine, v); apply() })
		})
		k.rowOf(settingRow{label: "卡拉 OK 模式", desc: "逐字时间轴扫光", keep: true}, func() {
			v := s.taskbarKaraoke()
			k.toggle("tb-karaoke", "卡拉 OK 模式", &v, false, func() { setBoolPtr(&s.TaskbarKaraoke, v); apply() })
		})
		k.rowOf(settingRow{label: "隐藏翻译和音译", desc: "有翻译/音译时隐藏", keep: true}, func() {
			k.toggle("tb-hidesub", "隐藏翻译和音译", &s.TaskbarHideSub, false, apply)
		})
		k.rowOf(settingRow{label: "仅显示歌曲信息", desc: "只显示歌名和艺人", keep: true}, func() {
			k.toggle("tb-songonly", "仅显示歌曲信息", &s.TaskbarSongInfoOnly, false, apply)
		})
		k.rowOf(settingRow{label: "自动隐藏", desc: "暂停时隐藏", keep: true}, func() {
			k.toggle("tb-autohide", "自动隐藏", &s.TaskbarAutoHide, false, apply)
		})
		k.rowOf(settingRow{label: "字号缩放", keep: true}, func() {
			val := float64(s.taskbarScale())
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if sl := ui.Slider(c.Key("tb-scale"), &val, 0.6, 1.6).Width(96); sl.Changed() {
					s.TaskbarScale = math.Round(val*100) / 100
					st.fontScaleStr = strconv.Itoa(int(math.Round(s.TaskbarScale * 100)))
					apply()
				}
				in := ui.TextInput(c.Key("tb-scale-in"), &st.fontScaleStr).Placeholder("100").Width(52).FontSize(12.5)
				ui.Text(c, "%").FontSize(12).TextColor(ink.muted)
				if in.Submitted() || k.button("tb-scale-ok", "✓", nil, false, false).Clicked() {
					if sc, ok := parsePercentScale(st.fontScaleStr); ok {
						s.TaskbarScale = sc
						st.fontScaleStr = strconv.Itoa(int(math.Round(sc * 100)))
						apply()
					} else {
						a.toast = "请输入 60–160 之间的百分比数字"
					}
				}
			})
		})
		k.rowOf(settingRow{label: "图标缩放", keep: true}, func() {
			val := float64(s.taskbarArtScale())
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if sl := ui.Slider(c.Key("tb-artscale"), &val, 0.6, 1.6).Width(96); sl.Changed() {
					s.TaskbarArtScale = math.Round(val*100) / 100
					st.artScaleStr = strconv.Itoa(int(math.Round(s.TaskbarArtScale * 100)))
					apply()
				}
				in := ui.TextInput(c.Key("tb-artscale-in"), &st.artScaleStr).Placeholder("100").Width(52).FontSize(12.5)
				ui.Text(c, "%").FontSize(12).TextColor(ink.muted)
				if in.Submitted() || k.button("tb-artscale-ok", "✓", nil, false, false).Clicked() {
					if sc, ok := parsePercentScale(st.artScaleStr); ok {
						s.TaskbarArtScale = sc
						st.artScaleStr = strconv.Itoa(int(math.Round(sc * 100)))
						apply()
					} else {
						a.toast = "请输入 60–160 之间的百分比数字"
					}
				}
			})
		})
		k.rowOf(settingRow{label: "字体家族", keep: true}, func() {
			a.taskbarFontSelect(c, apply)
		})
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
		k.rowOf(settingRow{label: "控制按钮", keep: true}, func() {
			v := s.taskbarShowControls()
			k.toggle("tb-showctrl", "控制按钮", &v, false, func() { setBoolPtr(&s.TaskbarShowControls, v); apply() })
		})
		if s.taskbarShowControls() {
			k.sub("自动隐藏控制按钮", "", true, func() {
				v := s.taskbarAutoHideControls()
				k.toggle("tb-ctrl-autohide", "自动隐藏控制按钮", &v, false, func() { setBoolPtr(&s.TaskbarAutoHideControls, v); apply() })
			})
			k.sub("控制按钮展开方向", "", true, func() {
				opts := []struct{ v, l string }{{"auto", "自动（默认）"}, {"left", "左侧出现"}, {"right", "右侧出现"}}
				labels := []string{"自动（默认）", "左侧出现", "右侧出现"}
				cur := opts[0].l
				for _, o := range opts {
					if o.v == s.TaskbarCtrlDir {
						cur = o.l
					}
				}
				k.choose("tb-ctrl-dir", "控制按钮展开方向", cur, labels, func(i int) { s.TaskbarCtrlDir = opts[i].v; apply() })
			})
		}
	})

	k.group("微调与诊断", func() {
		tuneLbl := "展开"
		if st.openTune {
			tuneLbl = "收起"
		}
		k.rowOf(settingRow{label: "微调与诊断", desc: "纵向调整、最大宽度、边距与区域测试", keep: true}, func() {
			if k.button("tb-tune-toggle", tuneLbl, nil, false, false).Clicked() {
				st.openTune = !st.openTune
			}
		})
		if !st.openTune {
			return
		}
		k.rowOf(settingRow{label: "纵向调整", desc: "垂直偏移量, 行间距", keep: true}, func() {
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
		k.rowOf(settingRow{label: "自定义最大宽度", desc: "窗口宽度上限（∞ 为不限）", keep: true}, func() {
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
		k.rowOf(settingRow{label: "自定义边距", desc: "左边距, 右边距（像素）", keep: true}, func() {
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
		k.rowOf(settingRow{label: "任务栏区域测试", desc: "预览识别区域并导出布局", keep: true}, func() {
			if k.button("tb-tester", btnLbl, nil, false, false).Clicked() {
				a.toggleTaskbarTester()
			}
		})
	})
}
