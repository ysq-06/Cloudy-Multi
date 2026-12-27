package app

import (
	"fmt"
	"math"
	"slices"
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
	metrics          [4]taskbarMeasure
	lastPaint        time.Time
	pendingPlacement bool

	win          *mygo.Window
	testWin      *mygo.Window
	scan         *tbScanner
	done         chan struct{}
	pollRate     string
	pollArea     string
	lastPlaying  bool
	layout       taskbarLayout
	through      bool
	hovered      bool
	ctrlFrom     float32 // reveal at the last pointer reversal
	hoverLostAt  time.Time
	ctrlReveal   float32
	ctrlAnimAt   time.Time
	lastKey      string
	lastSub      string
	lastMainW    float32
	lastSubW     float32
	swapAt       time.Time
	swapIsRoll   bool
	oldMain      string
	oldSub       string
	oldMainW     float32
	oldSubW      float32
	subSwapAt    time.Time
	lineElapsed  time.Duration
	lineStartAt  time.Time
	lastFrameAt  time.Time
	clock        lyricClock
	lastArtKey   string
	lastArtBmp   *ui.Bitmap
	lastPlacedOK bool
	lastPlacedX  int
	lastPlacedY  int
	lastPlacedW  int
	lastPlacedH  int
	songWKey     string // track+settings signature for per-song adaptive fixed width
	songTextW    int    // locked P75 lyric text width (DIP) for the current song
	songWLocked  bool   // true once measured from the song's real lyric lines
	measuredW    int    // last measured ideal window width in DIPs (excluding hidden controls)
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
	textWDraft   string
	margDraft    string
	draftsInit   bool
}

const (
	// defaultTaskbarTextWidth gives most lyric lines comfortable breathing room
	// while keeping the cover steady as line lengths change.
	defaultTaskbarTextWidth = 220

	taskbarMarqueeLeadPause = 800 * time.Millisecond
	taskbarMarqueeTailPause = 1000 * time.Millisecond
	taskbarMarqueeSpeed     = float32(36) // DIP/s forward scroll
	taskbarMarqueeBackSpeed = float32(54) // DIP/s return scroll
)

// followLyricFont is the taskbar lyrics' font choice that tracks the Now Playing lyric font.
const followLyricFont = "跟随歌词字体"

// taskbarMarqueeOffset returns the horizontal scroll offset (DIP) for a lyric
// line whose natural width exceeds availW. It holds briefly at both ends and
// glides smoothly back and forth without snapping.
func taskbarMarqueeOffset(textW, availW float32, elapsed time.Duration) (offset float32, scrolling bool) {
	overflow := textW - availW
	if overflow <= 1 || availW <= 0 {
		return 0, false
	}
	if elapsed < 0 {
		elapsed = 0
	}
	fwdDur := time.Duration(float64(overflow) / float64(taskbarMarqueeSpeed) * float64(time.Second))
	if fwdDur < 300*time.Millisecond {
		fwdDur = 300 * time.Millisecond
	}
	backDur := time.Duration(float64(overflow) / float64(taskbarMarqueeBackSpeed) * float64(time.Second))
	if backDur < 250*time.Millisecond {
		backDur = 250 * time.Millisecond
	}
	cycle := taskbarMarqueeLeadPause + fwdDur + taskbarMarqueeTailPause + backDur
	t := elapsed % cycle
	switch {
	case t < taskbarMarqueeLeadPause:
		return 0, true
	case t < taskbarMarqueeLeadPause+fwdDur:
		p := float32(t-taskbarMarqueeLeadPause) / float32(fwdDur)
		return overflow * p, true
	case t < taskbarMarqueeLeadPause+fwdDur+taskbarMarqueeTailPause:
		return overflow, true
	default:
		p := float32(t-(taskbarMarqueeLeadPause+fwdDur+taskbarMarqueeTailPause)) / float32(backDur)
		return overflow * (1 - p), true
	}
}

func sameTaskbarRectNear(a, b taskbarRect, tol int) bool {
	diff := func(x, y int) int {
		if x > y {
			return x - y
		}
		return y - x
	}
	return diff(a.Left, b.Left) <= tol &&
		diff(a.Top, b.Top) <= tol &&
		diff(a.Right, b.Right) <= tol &&
		diff(a.Bottom, b.Bottom) <= tol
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

func (s *settings) taskbarAutoSize() bool { return boolDefault(s.TaskbarAutoSize, true) }
func (s *settings) taskbarTextWidth() int {
	if s.TaskbarTextWidth <= 0 {
		return defaultTaskbarTextWidth
	}
	return max(80, min(600, s.TaskbarTextWidth))
}
func (s *settings) taskbarTwoLine() bool      { return boolDefault(s.TaskbarTwoLine, true) }
func (s *settings) taskbarKaraoke() bool      { return boolDefault(s.TaskbarKaraoke, true) }
func (s *settings) taskbarShowArt() bool      { return boolDefault(s.TaskbarShowArt, true) }
func (s *settings) taskbarShowControls() bool { return boolDefault(s.TaskbarShowControls, true) }
func (s *settings) taskbarAutoHideControls() bool {
	return boolDefault(s.TaskbarAutoHideControls, true)
}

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
	btnSz = float32(math.Round(float64(max(17, min(24, 19*sc)))))
	icSz = float32(math.Round(float64(max(10, min(16, 12*sc)))))
	totalW = btnSz*4 + 8 // adjacent, equally sized hit areas plus outer padding
	return btnSz, icSz, totalW
}

func (a *app) taskbarAlignedSide() string {
	area := a.settings.TaskbarArea
	switch area {
	case "right", "center", "left":
		return area
	}
	// Fallback for legacy configs/tests when TaskbarArea is empty/auto.
	switch a.settings.TaskbarWinAlign {
	case "right", "center", "left":
		return a.settings.TaskbarWinAlign
	default:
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

func (a *app) openTaskbarLyricsWindow(layout taskbarLayout) {
	if a.win == nil {
		return
	}
	w, h := 280, 48
	if !layout.ChosenArea.Empty() {
		w = min(max(96, pxToDIP(layout.ChosenArea.Width(), layout.DPI)), 480)
		h = max(32, pxToDIP(layout.ChosenArea.Height(), layout.DPI))
	}
	// Keep this a non-activating popup. Parenting it to Shell_TrayWnd
	// couples Explorer's input queue to the main window's UI thread.
	opts := mygo.FlyoutOptions{
		Focusable: false,
		Hidden:    true,
		Width:     w,
		Height:    h,
		Content:   ui.View(a.taskbarLyricsView),
	}
	if a.tray != nil {
		opts.Tray = a.tray
	} else {
		opts.Parent = a.win
	}
	win := mygo.NewFlyout(opts)
	win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
		}
	})
	win.OnClosed(func() {
		if a.taskbar.win == win {
			a.taskbar.win = nil
			a.taskbar.lastPlacedOK = false
			tbSetOwn(taskbarRect{})
		}
	})
	if opts.Parent != nil {
		off := a.win.OnMove(func() {
			a.taskbar.lastPlacedOK = false
			a.placeTaskbarLyricsLayout(a.taskbar.layout, true)
		})
		win.OnClosed(off)
	}
	a.taskbar.win = win
	a.taskbar.through = false
	a.taskbar.lastPlacedOK = false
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
	a.startTaskbarLyricsWatch(false)
	if a.taskbar.layout.OK {
		a.placeTaskbarLyricsLayout(a.taskbar.layout, true)
	}
	if a.taskbar.win != nil {
		a.taskbar.win.Invalidate()
	}
}

func (a *app) stopTaskbarLyrics() {
	if a.taskbar.scan != nil {
		a.taskbar.scan.stop()
		a.taskbar.scan = nil
	}
	if a.taskbar.done != nil {
		close(a.taskbar.done)
		a.taskbar.done = nil
		a.taskbar.pollRate = ""
		a.taskbar.pollArea = ""
	}
	tbSetOwn(taskbarRect{})
	a.taskbar.layout = taskbarLayout{}
	if w := a.taskbar.win; w != nil {
		a.taskbar.win = nil
		w.Hide()
		w.Destroy()
	}
	a.taskbar.metrics = [4]taskbarMeasure{}
	a.taskbar.pendingPlacement = false
	a.taskbar.lastPaint = time.Time{}
	a.taskbar.measuredW = 0
	a.taskbar.hovered = false
	a.taskbar.ctrlFrom = 0
	a.taskbar.ctrlAnimAt = time.Time{}
	a.taskbar.hoverLostAt = time.Time{}
	a.taskbar.ctrlReveal = 0
	a.taskbar.ctrlRect = ui.Rect{}
	a.taskbar.lastKey = ""
	a.taskbar.lastSub = ""
	a.taskbar.lastMainW = 0
	a.taskbar.lastSubW = 0
	a.taskbar.oldMain = ""
	a.taskbar.oldSub = ""
	a.taskbar.oldMainW = 0
	a.taskbar.oldSubW = 0
	a.taskbar.swapAt = time.Time{}
	a.taskbar.swapIsRoll = false
	a.taskbar.subSwapAt = time.Time{}
	a.taskbar.lineElapsed = 0
	a.taskbar.lineStartAt = time.Time{}
	a.taskbar.lastFrameAt = time.Time{}
	a.taskbar.clock = lyricClock{}
	a.taskbar.lastArtKey = ""
	a.taskbar.lastArtBmp = nil
	a.taskbar.lastPlacedOK = false
	a.taskbar.songWKey = ""
	a.taskbar.songTextW = 0
	a.taskbar.songWLocked = false
	a.closeTaskbarTester()
}

func (a *app) startTaskbarLyricsWatch(force bool) {
	rate := a.settings.TaskbarPollRate
	area := a.settings.TaskbarArea
	if !force && a.taskbar.done != nil && a.taskbar.scan != nil && a.taskbar.pollArea == area && a.taskbar.pollRate == rate {
		return
	}
	if a.taskbar.scan != nil {
		a.taskbar.scan.stop()
		a.taskbar.scan = nil
	}
	if a.taskbar.done != nil {
		close(a.taskbar.done)
		a.taskbar.done = nil
	}
	done := make(chan struct{})
	a.taskbar.done = done
	a.taskbar.pollRate = rate
	a.taskbar.pollArea = area
	a.taskbar.scan = startTaskbarScan(area, func(l taskbarLayout) {
		mygo.RunOnMain(func() {
			if a.taskbar.done != done || !a.settings.TaskbarLyrics || a.quitting {
				return
			}
			prev := a.taskbar.layout
			changed := l.OK != prev.OK ||
				l.TaskbarHWND != prev.TaskbarHWND ||
				l.DPI != prev.DPI ||
				l.TaskbarDark != prev.TaskbarDark ||
				!sameTaskbarRectNear(l.Bar, prev.Bar, 3) ||
				!sameTaskbarRectNear(l.ChosenArea, prev.ChosenArea, 3)
			a.taskbar.layout = l
			if changed || a.taskbar.win == nil {
				a.placeTaskbarLyricsLayout(l, changed)
			}
			if changed && a.taskbar.win != nil && a.taskbar.win.IsVisible() {
				a.taskbar.win.Invalidate()
			}
		})
	})
	go func() {
		// Sample the pointer independently of repainting. Paint-only karaoke and
		// marquee run via p.AnimationFrameRate(60); this loop only watches for
		// line changes, hover, and playback state changes.
		const (
			activeTick     = 60 * time.Millisecond
			playingTick    = 100 * time.Millisecond
			powerSaverTick = 250 * time.Millisecond
			idleTick       = 400 * time.Millisecond
		)
		delay := idleTick
		var lastCheck time.Time
		timer := time.NewTimer(delay)
		defer timer.Stop()
		for {
			select {
			case <-done:
				return
			case <-timer.C:
				next := make(chan time.Duration, 1)
				mygo.RunOnMain(func() {
					d := idleTick
					defer func() { next <- d }()
					if a.taskbar.done != done || !a.settings.TaskbarLyrics || a.quitting {
						return
					}
					playing := a.pl != nil && a.pl.Playing()
					animating := !a.taskbar.ctrlAnimAt.IsZero() || !a.taskbar.swapAt.IsZero() || !a.taskbar.subSwapAt.IsZero()
					// Explorer can raise the taskbar without moving it. Recheck
					// visibility and stacking on the existing timer, not per paint.
					check := a.taskbar.layout.OK && time.Since(lastCheck) >= 500*time.Millisecond
					if playing != a.taskbar.lastPlaying || check || (a.taskbar.win == nil && a.taskbar.layout.OK) {
						lastCheck = time.Now()
						a.taskbar.lastPlaying = playing
						a.placeTaskbarLyricsLayout(a.taskbar.layout, false)
					}
					if a.taskbar.win != nil && a.taskbar.win.IsVisible() {
						if animating {
							a.taskbar.win.Invalidate()
						} else if playing {
							mainNow, subNow, _, _ := a.taskbarCurrentState()
							if mainNow != a.taskbar.lastKey || subNow != a.taskbar.lastSub {
								a.taskbar.win.Invalidate()
							}
						}
					}
					// Hover must be sampled before it has started, including during pause.
					watching := a.taskbar.win != nil && a.taskbar.win.IsVisible() && a.watchTaskbarPointer()
					if watching {
						a.updateTaskbarClickThrough()
					}
					switch {
					case animating || watching && !a.powerSaving():
						d = activeTick
					case (playing || watching) && a.powerSaving():
						d = powerSaverTick
					case playing:
						d = playingTick
					default:
						d = idleTick
					}
				})
				select {
				case <-done:
					return
				case delay = <-next:
					timer.Reset(delay)
				}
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

const taskbarLayerOpacity = 0.999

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
	if hwnd != 0 && !a.settings.DeskOverFullscreen && fullscreenInFront(hwnd) {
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
	// Reserve the button strip once. Hover changes only the drawing, never
	// the native swap chain dimensions or the text measurement.
	if a.settings.taskbarShowControls() {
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
			extra := float32(24) // horizontal padding (12) + italic/CJK slack (12)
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
	} else {
		artMax := float32(34)
		if barH := pxToDIP(layout.Bar.Height(), dpi); barH > 12 {
			artMax = max(18, float32(barH)-6)
		}
		extra := float32(20) // padding (6*2) + slack (8)
		if a.settings.taskbarShowArt() {
			artSz := min(artMax, float32(math.Round(float64(28*a.settings.taskbarArtScale()))))
			extra += artSz + 8
		}
		baseTextW := a.settings.taskbarTextWidth()
		if a.taskbar.songTextW > 0 {
			baseTextW = a.taskbar.songTextW
		}
		baseDIP := baseTextW + int(math.Ceil(float64(extra)))
		if a.settings.TaskbarMaxWidth > 0 {
			baseDIP = min(baseDIP, a.settings.TaskbarMaxWidth)
		}
		w = min(right-left, dipToPx(baseDIP+ctrlExtra, dpi))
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
	if a.taskbar.scan != nil {
		a.taskbar.scan.wake()
	}
	if a.taskbar.win == nil {
		return
	}
	layout := probeTaskbarLayout(a.settings.TaskbarArea)
	a.taskbar.layout = layout
	a.placeTaskbarLyricsLayout(layout, forceZ)
}

func (a *app) placeTaskbarLyricsLayout(layout taskbarLayout, forceZ bool) {
	if !a.settings.TaskbarLyrics || a.quitting {
		return
	}
	x, y, w, h, visible := a.taskbarTargetRectPx(layout)
	if !visible {
		tbSetOwn(taskbarRect{})
		if a.taskbar.win != nil && a.taskbar.win.IsVisible() {
			a.taskbar.win.Hide()
		}
		return
	}
	if a.taskbar.win == nil {
		a.openTaskbarLyricsWindow(layout)
		if a.taskbar.win == nil {
			return
		}
	}
	win := a.taskbar.win
	st := &a.taskbar
	hwnd := win.NativeHandle()
	if !win.IsVisible() {
		win.ShowInactive()
		win.Invalidate()
		forceZ = true
		st.lastPlacedOK = false
	}
	if forceZ || !st.lastPlacedOK || st.lastPlacedX != x || st.lastPlacedY != y || st.lastPlacedW != w || st.lastPlacedH != h {
		placeTaskbarWindowPx(hwnd, x, y, w, h, forceZ)
		st.lastPlacedOK = true
		st.lastPlacedX, st.lastPlacedY, st.lastPlacedW, st.lastPlacedH = x, y, w, h
		tbSetOwn(taskbarRect{Left: x, Top: y, Right: x + w, Bottom: y + h})
	} else {
		keepOverTaskbar(hwnd)
	}
}

// taskbarBodyOffset anchors the resting lyrics within the transparent window.
func taskbarBodyOffset(side string, left bool, strip, reveal float32) float32 {
	var idle, open float32
	switch side {
	case "right":
		idle = strip
	case "center":
		idle = strip / 2
	}
	if left {
		open = strip
	}
	return idle + (open-idle)*reveal
}

func (s *settings) taskbarStripWidth(width float32) float32 {
	_, _, strip := s.taskbarControlSizes()
	if !s.taskbarShowControls() || width < strip+60 {
		return 0
	}
	return strip
}

func (a *app) taskbarPointerInside(x, y, width, height int) bool {
	if y < -1 || y > height+1 || x < -2 || x > width+2 {
		return false
	}
	strip := a.settings.taskbarStripWidth(float32(width))
	if strip == 0 {
		return false
	}
	if !a.settings.taskbarAutoHideControls() || a.taskbar.hovered {
		return true
	}

	left := taskbarBodyOffset(a.taskbarAlignedSide(), false, strip, 0)
	return float32(x) >= left-2 && float32(x) <= left+max(60, float32(width)-strip)+2
}

func (st *taskbarLyricsState) updateHover(now time.Time, inside, auto bool) bool {
	want := inside && auto
	if want || !auto {
		st.hoverLostAt = time.Time{}
	} else if st.hovered {
		if st.hoverLostAt.IsZero() {
			st.hoverLostAt = now
		}
		if now.Sub(st.hoverLostAt) < 180*time.Millisecond {
			return false
		}
		st.hoverLostAt = time.Time{}
	}
	if want == st.hovered {
		return false
	}
	st.hovered = want
	st.ctrlFrom, st.ctrlAnimAt = st.ctrlReveal, now
	return true
}

func (st *taskbarLyricsState) stepControls(now time.Time, pinned, noMotion bool) bool {
	target := float32(0)
	if pinned || st.hovered {
		target = 1
	}
	dt := clamp01(float32(now.Sub(st.ctrlAnimAt)) / float32(200*time.Millisecond))
	if pinned || noMotion || st.ctrlAnimAt.IsZero() || dt >= 1 {
		st.ctrlReveal = target
		st.ctrlAnimAt = time.Time{}
		return false
	}
	st.ctrlReveal = st.ctrlFrom + (target-st.ctrlFrom)*easeOutCubic(dt)
	return true
}

func (a *app) watchTaskbarPointer() bool {
	return a.taskbar.hovered || (a.settings.taskbarShowControls() && a.settings.taskbarAutoHideControls())
}

func (a *app) updateTaskbarClickThrough() {
	win := a.taskbar.win
	if win == nil || !win.IsVisible() {
		return
	}
	st := &a.taskbar
	cur := mygo.Screen.CursorScreenPoint()
	b := win.Bounds()
	inside := a.taskbarPointerInside(cur.X-b.X, cur.Y-b.Y, b.Width, b.Height)
	if st.updateHover(time.Now(), inside, a.settings.taskbarShowControls() && a.settings.taskbarAutoHideControls()) {
		win.Invalidate()
	}
	// Embedded Shell_TrayWnd child flyouts keep DirectComposition transparency
	// without toggling WS_EX_LAYERED / WS_EX_TRANSPARENT on hover transitions.
	st.through = !inside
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

var taskbarExtraCreditPrefixes = []string{
	"策划", "企划", "统筹", "营销", "推广", "宣传", "演唱", "原唱", "翻唱",
	"配唱", "缩混", "合声", "编写", "钢琴", "提琴", "管弦", "笛", "萧",
	"录音室", "混音室", "母带室", "录音棚", "混音棚", "版权", "文案", "封面",
	"设计", "鸣谢", "特别鸣谢", "制作团队", "出品方", "出品人", "发行方",
	"总监", "监制", "未经", "Vocal", "Mixing", "Mastering", "Recording",
	"Guitar", "Bass", "Drums", "Piano", "Strings",
}

func taskbarIsCredit(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	if lyrics.IsCredit(t) {
		return true
	}
	i := strings.IndexAny(t, ":：")
	if i <= 0 {
		return false
	}
	head := strings.TrimSpace(t[:i])
	if len([]rune(head)) > 12 {
		return false
	}
	for _, prefix := range taskbarExtraCreditPrefixes {
		if strings.HasPrefix(head, prefix) {
			return true
		}
	}
	return false
}

// taskbarFirstSungIndex skips leading credit/metadata lines so the taskbar
// shows song title & artist during the intro instead of a long credits list.
func taskbarFirstSungIndex(lines []lyrics.Line) int {
	for i, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t == "" || taskbarIsCredit(t) {
			continue
		}
		return i
	}
	return len(lines)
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
	firstSung := taskbarFirstSungIndex(lines)
	if firstSung >= len(lines) {
		return cur.Name, taskbarArtistText(cur), lyrics.Line{}, 0
	}
	pos = a.pl.Position()
	idx := -1
	for i := firstSung; i < len(lines); i++ {
		if lines[i].At <= pos {
			idx = i
		} else {
			break
		}
	}
	if idx < 0 {
		return cur.Name, taskbarArtistText(cur), lyrics.Line{}, pos
	}
	if a.settings.HideCredits && taskbarIsCredit(lines[idx].Text) {
		for j := idx + 1; j < len(lines); j++ {
			if t := strings.TrimSpace(lines[j].Text); t != "" && !taskbarIsCredit(t) {
				idx = j
				break
			}
		}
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
			next := strings.TrimSpace(lines[j].Text)
			if next == "" || (a.settings.HideCredits && taskbarIsCredit(next)) {
				continue
			}
			subText = next
			break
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

func (a *app) computeTaskbarSongTextWidth(c *ui.Context, fontFam string, mainSz, subSz float32, twoLine bool, capTextW int) (widthDIP int, locked bool) {
	if a.pl == nil {
		return 0, false
	}
	cur := a.pl.Current()
	if cur == nil {
		return 0, false
	}
	// If showing song info only, fit snugly to title & artist.
	if a.settings.TaskbarSongInfoOnly {
		titleW, _ := c.MeasureText(0, ui.Span{Text: cur.Name, Font: fontFam, Size: mainSz, Weight: 650})
		artistW := float32(0)
		if twoLine {
			if ar := taskbarArtistText(cur); ar != "" {
				artistW, _ = c.MeasureText(0, ui.Span{Text: ar, Font: fontFam, Size: subSz, Weight: 450})
			}
		}
		best := int(math.Ceil(float64(max(titleW, artistW)))) + 8
		return max(80, min(capTextW, best)), true
	}
	lines, _ := a.pl.Lyrics()
	if len(lines) == 0 {
		titleW, _ := c.MeasureText(0, ui.Span{Text: cur.Name, Font: fontFam, Size: mainSz, Weight: 650})
		best := int(math.Ceil(float64(titleW))) + 8
		// The song key includes lyricCount, so arriving lyrics invalidate this estimate.
		return max(80, min(capTextW, best)), true
	}
	firstSung := taskbarFirstSungIndex(lines)
	if firstSung >= len(lines) {
		titleW, _ := c.MeasureText(0, ui.Span{Text: cur.Name, Font: fontFam, Size: mainSz, Weight: 650})
		best := int(math.Ceil(float64(titleW))) + 8
		return max(80, min(capTextW, best)), true
	}
	widths := make([]float32, 0, min(len(lines)-firstSung, 80))
	for i := firstSung; i < len(lines) && len(widths) < 80; i++ {
		t := strings.TrimSpace(lines[i].Text)
		if t == "" || (a.settings.HideCredits && taskbarIsCredit(t)) {
			continue
		}
		w, _ := c.MeasureText(0, ui.Span{Text: t, Font: fontFam, Size: mainSz, Weight: 650})
		if twoLine && !a.settings.TaskbarHideSub {
			sub := strings.TrimSpace(lines[i].Translation)
			if sub == "" {
				sub = strings.TrimSpace(lines[i].Roman)
			}
			if sub != "" {
				sw, _ := c.MeasureText(0, ui.Span{Text: sub, Font: fontFam, Size: subSz, Weight: 450})
				w = max(w, sw)
			}
		}
		if w > 0 {
			widths = append(widths, w)
		}
	}
	if len(widths) == 0 {
		return 0, false
	}
	slices.Sort(widths)
	// P95 avoids clipping the majority of lines (and italic overhangs) while
	// letting rare ultra-long lines scroll smoothly via marquee.
	pIdx := (len(widths) - 1) * 19 / 20
	chosen := int(math.Ceil(float64(widths[pIdx]))) + 16
	return max(80, min(capTextW, chosen)), true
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

// Separate slots for the two lines before and after fitting a short bar.
type taskbarMeasure struct {
	text, font string
	size       float32
	weight     int
	dpi        int
	w, h       float32
}

func (m *taskbarMeasure) measure(c *ui.Context, span ui.Span, dpi int) (float32, float32) {
	if m.text != span.Text || m.font != span.Font || m.size != span.Size || m.dpi != dpi || m.weight != span.Weight {
		m.weight = span.Weight
		m.text, m.font, m.size, m.dpi = span.Text, span.Font, span.Size, dpi
		m.w, m.h = c.MeasureText(0, span)
	}
	return m.w, m.h
}

func (a *app) requestTaskbarPlacement() {
	st := &a.taskbar
	if st.win == nil || st.pendingPlacement {
		return
	}
	st.pendingPlacement = true
	win := st.win
	// A taskbar resize does not require redrawing the player and all other windows.
	win.Update(func() {
		st.pendingPlacement = false
		if st.win == win && a.settings.TaskbarLyrics && !a.quitting {
			a.placeTaskbarLyricsLayout(st.layout, false)
		}
	})
}

func (a *app) taskbarLyricsView(c *ui.Context) {
	a.taskbar.lastPaint = time.Now()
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
	lineMult := float32(1.28)
	if !twoLine {
		mainSz = float32(13.5) * scale
		lineMult = 1.34
	}

	gap := float32(max(0, min(16, s.TaskbarLineGap)))
	// Measure actual rendered text width and height (DirectWrite metrics can
	// exceed sz * lineMult for CJK / italic fonts and would clip the bottom line).
	mainW, mainMeasH := st.metrics[0].measure(c, ui.Span{Text: mainText, Font: fontFam, Size: mainSz, Weight: 650}, int(st.layout.DPI))
	subW, subMeasH := float32(0), float32(0)
	if twoLine {
		subW, subMeasH = st.metrics[1].measure(c, ui.Span{Text: subText, Font: fontFam, Size: subSz, Weight: 450}, int(st.layout.DPI))
	}
	mainLineH := max(mainSz*lineMult, mainMeasH+1.5)
	subLineH := float32(0)
	if twoLine {
		subLineH = max(subSz*lineMult, subMeasH+1.5)
		// Fit gently inside short taskbars (e.g. 40 DIP at high font scale).
		if winH > 0 && mainLineH+gap+subLineH > winH-2 {
			availH := max(16, winH-2-gap)
			fit := max(float32(0.65), availH/(mainLineH+subLineH))
			mainSz *= fit
			subSz *= fit
			mainW, mainMeasH = st.metrics[2].measure(c, ui.Span{Text: mainText, Font: fontFam, Size: mainSz, Weight: 650}, int(st.layout.DPI))
			subW, subMeasH = st.metrics[3].measure(c, ui.Span{Text: subText, Font: fontFam, Size: subSz, Weight: 450}, int(st.layout.DPI))
			mainLineH = max(mainSz*lineMult, mainMeasH+1.5)
			subLineH = max(subSz*lineMult, subMeasH+1.5)
		}
	}
	artMax := float32(34)
	if winH > 12 {
		artMax = max(18, winH-6)
	}
	artSz := min(artMax, float32(math.Round(float64(28*artScale))))
	btnSz, icSz, _ := s.taskbarControlSizes()
	ctrlTotalW := s.taskbarStripWidth(winW)
	extraW := float32(24) // padding (6*2) + italic/CJK overhang slack (12)
	if s.taskbarShowArt() {
		extraW += artSz + 8
	}
	// Per-song adaptive width: recompute ONCE when the track (or font/scale/width
	// cap) changes, using the P95 lyric line width so most lines sit snugly
	// against the anchored edge while rare long lines scroll smoothly.
	if !s.taskbarAutoSize() {
		capTextW := s.taskbarTextWidth()
		trackSig := ""
		lyricCount := 0
		hasSub := false
		if a.pl != nil {
			if cur := a.pl.Current(); cur != nil {
				trackSig = cur.Source + ":" + cur.ID + "|" + cur.LocalPath
			}
			if ls, _ := a.pl.Lyrics(); len(ls) > 0 {
				lyricCount = len(ls)
				for _, l := range ls {
					if strings.TrimSpace(l.Translation) != "" || strings.TrimSpace(l.Roman) != "" {
						hasSub = true
						break
					}
				}
			}
		}
		sig := fmt.Sprintf("%s|%s|%.2f|%t|%d|%t|%d|%t", trackSig, fontFam, scale, twoLine, capTextW, s.TaskbarSongInfoOnly, lyricCount, hasSub)
		if sig != st.songWKey {
			st.songWKey = sig
			st.songTextW = 0
			st.songWLocked = false
		}
		if !st.songWLocked {
			if wDIP, locked := a.computeTaskbarSongTextWidth(c, fontFam, mainSz, subSz, twoLine, capTextW); wDIP > 0 {
				if wDIP != st.songTextW {
					st.songTextW = wDIP
					if st.win != nil {
						a.requestTaskbarPlacement()
					}
				}
				st.songWLocked = locked
			}
		}
	}

	ctrlPinned := ctrlTotalW > 0 && !s.taskbarAutoHideControls()
	now := c.Now()
	if !st.lastFrameAt.IsZero() && (a.pl == nil || a.pl.Playing()) {
		if delta := now.Sub(st.lastFrameAt); delta > 0 && delta < 2*time.Second {
			st.lineElapsed += delta
		}
	}
	st.lastFrameAt = now

	if st.stepControls(now, ctrlPinned, a.motion == motionOff) {
		c.AnimationFrame()
	}
	showCtrls := ctrlTotalW > 0 && (ctrlPinned || st.hovered || st.ctrlReveal > 0.001)
	ctrlOnLeft, emergeUnder := a.taskbarCtrlPlacement()

	// Track transition animation on line change (both main and sub lines).
	origTop := s.TaskbarOrigPos != "bottom"
	if mainText != st.lastKey {
		if st.lastKey != "" && s.TaskbarTransition != "none" && a.motion != motionOff {
			st.oldMain = st.lastKey
			st.oldMainW = st.lastMainW
			st.oldSub = st.lastSub
			st.oldSubW = st.lastSubW
			st.swapIsRoll = twoLine && origTop && st.lastSub != "" && mainText == st.lastSub
			st.swapAt = now
			st.subSwapAt = now
		} else {
			st.oldMain = ""
			st.oldSub = ""
			st.swapIsRoll = false
			st.swapAt = time.Time{}
			st.subSwapAt = time.Time{}
		}
		st.lastKey = mainText
		st.lastSub = subText
		st.lastMainW = mainW
		st.lastSubW = subW
		st.lineElapsed = 0
		st.lineStartAt = now
	} else if st.lineStartAt.IsZero() {
		st.lineStartAt = now
	}
	if mainText == st.lastKey && subText != st.lastSub {
		if st.lastSub != "" && s.TaskbarTransition != "none" && a.motion != motionOff {
			st.oldSub = st.lastSub
			st.oldSubW = st.lastSubW
			st.subSwapAt = now
		} else {
			st.oldSub = ""
			st.subSwapAt = time.Time{}
		}
		st.lastSub = subText
		st.lastSubW = subW
	} else {
		st.lastMainW = mainW
		st.lastSubW = subW
	}
	var inAlpha float32 = 1
	var inShiftY float32
	var outAlpha float32
	var outShiftY float32
	var easeP float32 = 1
	transitioning := false
	if !st.swapAt.IsZero() && s.TaskbarTransition != "none" && a.motion != motionOff {
		const dur = 260 * time.Millisecond
		p := clamp01(float32(now.Sub(st.swapAt)) / float32(dur))
		if p >= 1 {
			st.swapAt = time.Time{}
			st.oldMain = ""
			st.oldMainW = 0
			st.swapIsRoll = false
			if !st.subSwapAt.IsZero() && now.Sub(st.subSwapAt) >= dur {
				st.subSwapAt = time.Time{}
				st.oldSub = ""
				st.oldSubW = 0
			}
		} else {
			transitioning = true
			e := easeOutCubic(p)
			easeP = e
			inAlpha = e
			outAlpha = 1 - e
			if s.TaskbarTransition == "" || s.TaskbarTransition == "slide" {
				inShiftY = (1 - e) * 10
				outShiftY = -e * 10
			}
			c.AnimationFrame()
		}
	}
	var subInAlpha float32 = 1
	var subInShiftY float32
	var subOutAlpha float32
	var subOutShiftY float32
	subTransitioning := false
	if !st.subSwapAt.IsZero() && s.TaskbarTransition != "none" && a.motion != motionOff {
		const dur = 260 * time.Millisecond
		p := clamp01(float32(now.Sub(st.subSwapAt)) / float32(dur))
		if p >= 1 {
			st.subSwapAt = time.Time{}
			st.oldSub = ""
			st.oldSubW = 0
		} else {
			subTransitioning = true
			e := easeOutCubic(p)
			subInAlpha = e
			subOutAlpha = 1 - e
			if s.TaskbarTransition == "" || s.TaskbarTransition == "slide" {
				subInShiftY = (1 - e) * 10
				subOutShiftY = -e * 10
			}
			c.AnimationFrame()
		}
	}

	// Update auto-size width after transition state is known: expand immediately
	// to fit both outgoing and incoming lines, and defer shrinking until the
	// transition finishes so the cover and outgoing text never clip mid-swap.
	maxLineW := max(mainW, subW)
	if transitioning || subTransitioning {
		maxLineW = max(maxLineW, max(st.oldMainW, st.oldSubW))
	}
	idealW := int(math.Ceil(float64(maxLineW + extraW)))
	if s.taskbarAutoSize() {
		if idealW > st.measuredW+2 || (!transitioning && !subTransitioning && st.measuredW-idealW > 6) {
			st.measuredW = idealW
			if st.win != nil {
				a.requestTaskbarPlacement()
			}
		}
	} else if st.measuredW == 0 {
		st.measuredW = idealW
	}

	aligned := a.taskbarAlignedSide()
	contentAlign := ui.Start
	switch s.TaskbarContentAlign {
	case "left":
		contentAlign = ui.Start
	case "center":
		contentAlign = ui.Center
	case "right":
		contentAlign = ui.End
	default: // "", "auto": mirror the taskbar area so text leans toward the open side.
		switch aligned {
		case "right":
			contentAlign = ui.Start
		case "left":
			contentAlign = ui.End
		default:
			contentAlign = ui.Center
		}
	}

	artOnRight := false
	switch s.TaskbarArtAlign {
	case "right":
		artOnRight = true
	case "left":
		artOnRight = false
	default: // "", "auto": mirror the taskbar area (right->left, left->right).
		switch aligned {
		case "right":
			artOnRight = false
		case "left":
			artOnRight = true
		default:
			artOnRight = contentAlign == ui.End
		}
	}

	renderArt := func() {
		if !s.taskbarShowArt() {
			return
		}
		var bmp *ui.Bitmap
		artKey := ""
		if a.pl != nil && a.art != nil {
			if cur := a.pl.Current(); cur != nil {
				artKey = cur.Source + ":" + cur.ID + "|" + cur.LocalPath + "|" + cur.Album.ImageURL
				if cur.Album.ImageURL != "" {
					if aw := a.art.get(sizedImage(cur.Album.ImageURL, 96), false); aw != nil && aw.bmp != nil {
						bmp = aw.bmp
						st.lastArtKey = artKey
						st.lastArtBmp = bmp
					} else if st.lastArtKey == artKey && st.lastArtBmp != nil {
						bmp = st.lastArtBmp
					}
				} else {
					st.lastArtKey = ""
					st.lastArtBmp = nil
				}
			}
		}
		ui.Box(c.Key("tb-art")).Size(artSz, artSz).Radius(6).Shrink(0).Background(fg.Alpha(0.14)).Children(func() {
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
		row := ui.Row(c.Key("tb-ctrls")).Gap(0).AlignItems(ui.Center).Shrink(0).
			Opacity(st.ctrlReveal).Translate(slideDir*(1-st.ctrlReveal), 0).
			Draw(func(_ *ui.Painter, r ui.Rect) {
				st.ctrlRect = r
			})
		row.Children(func() {
			if tr := func() *music.Track {
				if a.pl == nil {
					return nil
				}
				return a.pl.Current()
			}(); tr != nil && !heartless(tr) {
				a.sizedHeartButton(c.Key("tb-like"), tr, icSz, btnSz, fg, ui.Hex("#ff3b43"), iconHeart, iconHeartFill).Size(btnSz, btnSz)
			} else {
				ui.Box(c.Key("tb-like")).Size(btnSz, btnSz)
			}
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

	drawShadowedText := func(key any, txt string, sz, lineH float32, weight int, colr ui.Color) ui.Element {
		box := ui.Box(c.Key(key)).Height(lineH).Shrink(1).MinWidth(0)
		box.Children(func() {
			sh := ui.Text(c.Key("sh"), txt).FontSize(sz).FontWeight(weight).TextColor(shadowFg).SingleLine().Translate(0.6, 0.8)
			tx := ui.Text(c.Key("tx"), txt).FontSize(sz).FontWeight(weight).TextColor(colr).SingleLine().Absolute().Left(0).Top(0)
			if fontFam != "" {
				sh.Font(fontFam)
				tx.Font(fontFam)
			}
		})
		return box
	}

	bodyW := max(float32(0), winW-ctrlTotalW)
	availTextW := max(float32(40), bodyW-extraW+12)
	hasKaraoke := s.taskbarKaraoke() && !s.TaskbarSongInfoOnly && len(curLine.Words) > 0 && curLine.Text == mainText
	isPlaying := a.pl == nil || a.pl.Playing()
	animFPS := taskbarAnimFPS(a)

	drawMarqueeShadowed := func(key any, txt string, textW, sz, lineH float32, weight int, colr ui.Color, alpha, shiftY float32, allowScroll bool) {
		padX := max(float32(8), sz*0.35)
		if !allowScroll || textW <= availTextW+1 {
			el := drawShadowedText(key, txt, sz, lineH, weight, colr).Width(min(max(textW+padX, 1), availTextW)).Opacity(alpha).Translate(0, shiftY)
			el.MaxWidth(availTextW)
			return
		}
		laid := ui.ShapeText(txt, ui.Font{Family: fontFam, Size: sz, Weight: weight}, 0)
		_, lh := laid.Size()
		scaleAlpha := func(col ui.Color, factor float32) ui.Color {
			return col.Alpha(float32(col.A) / 255 * factor)
		}
		shCol := scaleAlpha(shadowFg, alpha)
		txCol := scaleAlpha(colr, alpha)
		clip := ui.Box(c.Key(key)).Width(availTextW).Height(lineH).Shrink(0).ClipX().Translate(0, shiftY)
		clip.Draw(func(p *ui.Painter, r ui.Rect) {
			elapsed := st.lineElapsed
			if isPlaying && !st.lineStartAt.IsZero() {
				elapsed = p.Now().Sub(st.lineStartAt)
			}
			scrollX, scrolling := taskbarMarqueeOffset(textW, availTextW, elapsed)
			if scrolling && isPlaying {
				p.AnimationFrameRate(animFPS)
			}
			yOff := r.Y + (r.H-lh)/2
			xOff := r.X - scrollX
			p.Clip(r, 0, func() {
				p.TextLayout(laid, xOff+0.6, yOff+0.8, shCol)
				p.TextLayout(laid, xOff, yOff, txCol)
			})
		})
	}

	drawKaraokeLine := func(key any, txt string, words []lyrics.Word, textW, sz, lineH float32, dimCol, brightCol ui.Color, alpha, shiftY float32, allowScroll bool) {
		padX := max(float32(8), sz*0.35)
		font := ui.Font{Family: fontFam, Size: sz, Weight: 650}
		l := a.sweepFor(words, font, 0, 0, false)
		outerW := min(max(max(textW, l.w)+padX, 1), availTextW)
		scaleAlpha := func(col ui.Color, factor float32) ui.Color {
			return col.Alpha(float32(col.A) / 255 * factor)
		}
		shCol := scaleAlpha(shadowFg, alpha)
		dimDraw := scaleAlpha(dimCol, alpha)
		brightDraw := scaleAlpha(brightCol, alpha)
		lineBox := ui.Box(c.Key(key)).Width(outerW).Height(lineH).Shrink(0).ClipX().Translate(0, shiftY)
		lineBox.Draw(func(p *ui.Painter, r ui.Rect) {
			if l == nil || l.layout == nil {
				return
			}
			pNow := p.Now()
			livePos := pos
			if a.pl != nil && a.pl.Playing() {
				livePos = a.lyricNowOn(&st.clock, pNow, a.pl)
				p.AnimationFrameRate(animFPS)
			}
			wi, wf := lyrics.SungAt(words, livePos)
			rowIdx, at := l.sweepTo(wi, wf)
			feather := float32(0)
			if rowIdx >= 0 {
				feather = sweepEdge(font.Size, l.edgeRoom(wi, rowIdx, at))
			}
			scrollX := float32(0)
			if allowScroll && textW > availTextW+1 {
				elapsed := st.lineElapsed
				if isPlaying && !st.lineStartAt.IsZero() {
					elapsed = pNow.Sub(st.lineStartAt)
				}
				scrollX, _ = taskbarMarqueeOffset(textW, availTextW, elapsed)
			}
			yOff := r.Y + (r.H-l.h)/2
			xOff := r.X - scrollX
			if p.Accelerated() || sweepShaderAlways {
				// Single-pass GPU sweepShader driven live in Draw: VSync-locked
				// 60 FPS with 1ms interpolated position and zero tree rebuilds.
				p.Clip(r, 0, func() {
					p.TextLayout(l.layout, xOff+0.6, yOff+0.8, shCol)
					paintSweep(p, l, ui.Point{X: xOff, Y: yOff}, rowIdx, at, sweepPaint{
						dim:     dimDraw,
						bright:  brightDraw,
						feather: feather,
					})
				})
				return
			}
			// Software fallback: snap the hard clip boundary to whole DIPs.
			p.Clip(r, 0, func() {
				p.TextLayout(l.layout, xOff+0.6, yOff+0.8, shCol)
				p.TextLayout(l.layout, xOff, yOff, dimDraw)
				if rowIdx >= 0 && at >= 0 {
					snapX := float32(math.Round(float64(xOff + at)))
					clipW := snapX - r.X
					if clipW > 0 {
						p.Clip(ui.Rect{X: r.X, Y: r.Y, W: min(clipW, r.W), H: r.H}, 0, func() {
							p.TextLayout(l.layout, xOff, yOff, brightDraw)
						})
					}
				}
			})
		})
	}

	drawMainLine := func(key any, txt string, textW float32, alpha, shiftY float32, allowKaraoke, allowScroll bool) {
		if allowKaraoke && hasKaraoke {
			drawKaraokeLine(key, txt, curLine.Words, textW, mainSz, mainLineH, fg.Alpha(0.50), fg, alpha, shiftY, allowScroll)
			return
		}
		drawMarqueeShadowed(key, txt, textW, mainSz, mainLineH, 650, fg, alpha, shiftY, allowScroll)
	}

	renderText := func() {
		col := ui.Column(c).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).Gap(gap).AlignItems(contentAlign).Justify(ui.Center).ClipY()
		col.Children(func() {
			// Continuous upward roll when the previous next-line promotes to main.
			if transitioning && st.swapIsRoll && twoLine && origTop && (s.TaskbarTransition == "" || s.TaskbarTransition == "slide") {
				mainH := mainLineH
				subH := subLineH
				subY := mainH + gap
				totalH := subY + subH
				promSz := subSz + (mainSz-subSz)*easeP
				promH := subH + (mainH-subH)*easeP
				promY := (subY+subH/2-promH/2)*(1-easeP) + (mainH/2-promH/2)*easeP
				promColr := subFg.Mix(fg, easeP)
				promW := st.oldSubW + (mainW-st.oldSubW)*easeP
				stage := ui.Box(c.Key("tb-roll")).Width(availTextW).Height(totalH).Shrink(0).Clip()
				stage.Children(func() {
					if st.oldMain != "" {
						oldBox := ui.Box(c.Key("roll-out")).Absolute().Top(0).Left(0).Width(availTextW).Height(mainH).Translate(0, -subY*easeP).Opacity(1 - easeP)
						oldBox.Children(func() {
							ui.Row(c).Fill().AlignItems(ui.Center).Justify(contentAlign).Children(func() {
								drawMarqueeShadowed("tx", st.oldMain, st.oldMainW, mainSz, mainH, 650, fg, 1, 0, false)
							})
						})
					}
					promBox := ui.Box(c.Key("roll-prom")).Absolute().Top(promY).Left(0).Width(availTextW).Height(promH)
					promBox.Children(func() {
						ui.Row(c).Fill().AlignItems(ui.Center).Justify(contentAlign).Children(func() {
							if hasKaraoke {
								drawKaraokeLine("tx", mainText, curLine.Words, promW, promSz, promH, subFg.Mix(fg.Alpha(0.50), easeP), promColr, 1, 0, false)
							} else {
								drawMarqueeShadowed("tx", mainText, promW, promSz, promH, 650, promColr, 1, 0, false)
							}
						})
					})
					if subText != "" {
						inBox := ui.Box(c.Key("roll-in")).Absolute().Top(subY).Left(0).Width(availTextW).Height(subH).Translate(0, subY*(1-easeP)).Opacity(easeP)
						inBox.Children(func() {
							ui.Row(c).Fill().AlignItems(ui.Center).Justify(contentAlign).Children(func() {
								drawMarqueeShadowed("tx", subText, subW, subSz, subH, 450, subFg, 1, 0, false)
							})
						})
					}
				})
				return
			}
			drawStack := func(stackKey string, txt string, textW float32, isMain bool) {
				lineH := subLineH
				if isMain {
					lineH = mainLineH
				}
				wrapAlign := func(childKey any, alpha, shiftY float32, draw func(any)) {
					layer := ui.Box(c.Key(childKey)).Absolute().Top(0).Left(0).Width(availTextW).Height(lineH).Opacity(alpha).Translate(0, shiftY)
					layer.Children(func() {
						ui.Row(c).Fill().AlignItems(ui.Center).Justify(contentAlign).Children(func() {
							draw("tx")
						})
					})
				}
				if isMain {
					if transitioning && st.oldMain != "" && st.oldMain != txt {
						ui.Box(c.Key(stackKey)).Width(availTextW).Height(mainLineH).Shrink(0).Clip().Children(func() {
							wrapAlign("out", outAlpha, outShiftY, func(k any) {
								drawMainLine(k, st.oldMain, st.oldMainW, 1, 0, false, false)
							})
							wrapAlign("in", inAlpha, inShiftY, func(k any) {
								drawMainLine(k, txt, textW, 1, 0, true, false)
							})
						})
						return
					}
					ui.Box(c.Key(stackKey)).Width(availTextW).Height(mainLineH).Shrink(0).Clip().Children(func() {
						wrapAlign("steady", inAlpha, inShiftY, func(k any) {
							drawMainLine(k, txt, textW, 1, 0, true, !transitioning)
						})
					})
					return
				}
				if subTransitioning && st.oldSub != "" && st.oldSub != txt {
					ui.Box(c.Key(stackKey)).Width(availTextW).Height(subLineH).Shrink(0).Clip().Children(func() {
						wrapAlign("out", subOutAlpha, subOutShiftY, func(k any) {
							drawMarqueeShadowed(k, st.oldSub, st.oldSubW, subSz, subLineH, 450, subFg, 1, 0, false)
						})
						wrapAlign("in", subInAlpha, subInShiftY, func(k any) {
							drawMarqueeShadowed(k, txt, textW, subSz, subLineH, 450, subFg, 1, 0, false)
						})
					})
					return
				}
				ui.Box(c.Key(stackKey)).Width(availTextW).Height(subLineH).Shrink(0).Clip().Children(func() {
					wrapAlign("steady", subInAlpha, subInShiftY, func(k any) {
						drawMarqueeShadowed(k, txt, textW, subSz, subLineH, 450, subFg, 1, 0, !subTransitioning)
					})
				})
			}
			if twoLine && !origTop {
				drawStack("tb-sub", subText, subW, false)
				drawStack("tb-main", mainText, mainW, true)
			} else if twoLine {
				drawStack("tb-main", mainText, mainW, true)
				drawStack("tb-sub", subText, subW, false)
			} else {
				drawStack("tb-main", mainText, mainW, true)
			}
		})
	}

	bodyShift := taskbarBodyOffset(a.taskbarAlignedSide(), ctrlOnLeft, ctrlTotalW, st.ctrlReveal)
	bodyShift = min(max(bodyShift, 0), max(0, winW-bodyW))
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
		body := ui.Row(c.Key("tb-body")).Absolute().Left(0).Top(0).Bottom(0).Width(bodyW).
			Padding(0, 6).Gap(8).AlignItems(ui.Center).Translate(bodyShift, 0)
		body.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown && ev.Button == 1 {
				if a.tray != nil {
					a.toggleTrayPopup()
				} else if win := a.taskbar.win; win != nil {
					a.post(func() { a.trayMenu().Popup(win) })
				}
				return true
			}
			return a.scrollVolume(ev)
		})
		body.Children(func() {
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
	if a.pl != nil && a.pl.Playing() && !transitioning && !subTransitioning {
		if ls, _ := a.pl.Lyrics(); len(ls) > 0 {
			c.After(taskbarNextLineWait(ls, pos, a.pl.Speed()))
		}
	}
}

func taskbarNextLineWait(lines []lyrics.Line, pos time.Duration, speed float64) time.Duration {
	const (
		minWait = 40 * time.Millisecond
		maxWait = time.Second
	)
	wait := maxWait
	cur := lyrics.Index(lines, pos)
	if cur+1 < len(lines) {
		if d := lines[cur+1].At - pos; d > 0 {
			wait = min(wait, d)
		} else {
			wait = 0
		}
	}
	if speed > 0 {
		wait = time.Duration(float64(wait) / speed)
	}
	return max(minWait, min(maxWait, wait+10*time.Millisecond))
}

func taskbarAnimFPS(a *app) float32 {
	if a.powerSaving() {
		return 30
	}
	return 60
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
	st.textWDraft = strconv.Itoa(s.taskbarTextWidth())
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
		k.row("自适应尺寸", "关闭时固定歌词显示宽度，过长歌词自动横向滚动", func() {
			v := s.taskbarAutoSize()
			k.toggle("tb-autosize", "自适应尺寸", &v, true, func() { setBoolPtr(&s.TaskbarAutoSize, v); apply() })
		})
		if !s.taskbarAutoSize() {
			k.sub("歌词宽度", "换歌时按歌词自适应，超出则滚动（默认 180）", true, func() {
				val := float64(min(480, s.taskbarTextWidth()))
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if sl := ui.Slider(c.Key("tb-textw"), &val, 80, 480).Width(96); sl.Changed() {
						s.TaskbarTextWidth = int(math.Round(val))
						st.textWDraft = strconv.Itoa(s.TaskbarTextWidth)
						apply()
					}
					in := ui.TextInput(c.Key("tb-textw-in"), &st.textWDraft).Placeholder("180").Width(54).FontSize(12.5)
					ui.Text(c, "px").FontSize(12).TextColor(ink.muted)
					if in.Submitted() || k.button("tb-textw-ok", "✓", nil, false, false).Clicked() {
						if n, err := strconv.Atoi(strings.TrimSpace(st.textWDraft)); err == nil && n > 0 {
							s.TaskbarTextWidth = max(80, min(600, n))
							st.textWDraft = strconv.Itoa(s.TaskbarTextWidth)
							apply()
						} else {
							a.toast = "请输入 80–600 之间的数字"
						}
					}
				})
			})
		}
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
		k.rowOf(settingRow{label: "自定义最大宽度", desc: "总窗口宽度上限（∞ 为不限）", keep: true}, func() {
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
