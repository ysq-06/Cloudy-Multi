package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
)

func TestTaskbarLyricsDefaultsAndHelpers(t *testing.T) {
	s := defaultSettings()
	if s.TaskbarLyrics {
		t.Fatal("expected TaskbarLyrics default false")
	}
	if !s.taskbarAutoSize() {
		t.Fatal("expected taskbarAutoSize default true")
	}
	if !s.taskbarTwoLine() || !s.taskbarKaraoke() || !s.taskbarShowArt() || !s.taskbarShowControls() {
		t.Fatal("expected pointer-bool taskbar defaults to be true")
	}
	if s.taskbarScale() != 1 {
		t.Fatalf("expected default scale 1, got %v", s.taskbarScale())
	}
	if s.taskbarTextWidth() != defaultTaskbarTextWidth || defaultTaskbarTextWidth >= 240 {
		t.Fatalf("expected compact default taskbarTextWidth < 240, got %d", s.taskbarTextWidth())
	}
	s.TaskbarTextWidth = 30
	if s.taskbarTextWidth() != 80 {
		t.Fatalf("expected taskbarTextWidth clamped to 80, got %d", s.taskbarTextWidth())
	}
	s.TaskbarTextWidth = 900
	if s.taskbarTextWidth() != 600 {
		t.Fatalf("expected taskbarTextWidth clamped to 600, got %d", s.taskbarTextWidth())
	}
	s.TaskbarTextWidth = 0
	oy, lg, ok := parsePairFloat("2.5，4.0")
	if !ok || oy != 2.5 || lg != 4.0 {
		t.Fatalf("parsePairFloat failed: (%v, %v, %v)", oy, lg, ok)
	}
	ml, mr, ok := parsePairInt("12, 24")
	if !ok || ml != 12 || mr != 24 {
		t.Fatalf("parsePairInt failed: (%v, %v, %v)", ml, mr, ok)
	}
	if appOrigin != "https://github.com/egoist/mygo-music" {
		t.Fatalf("expected updated appOrigin URL, got %q", appOrigin)
	}
	asciiW := taskbarTextEstimateDIP("Hello world!", 13)
	cjkW := taskbarTextEstimateDIP("你好世界今天天气真好", 13)
	if asciiW >= cjkW || asciiW > 110 {
		t.Fatalf("unexpected text width estimates: ascii=%v cjk=%v", asciiW, cjkW)
	}
	if sc, ok := parsePercentScale("85%"); !ok || sc != 0.85 {
		t.Fatalf("parsePercentScale(85%%) = (%v, %v)", sc, ok)
	}
	if sc, ok := parsePercentScale("250"); !ok || sc != 1.6 {
		t.Fatalf("parsePercentScale clamp failed: (%v, %v)", sc, ok)
	}
	// Marquee scroll behavior: no overflow, lead pause, forward scroll, tail pause, return.
	if off, sc := taskbarMarqueeOffset(120, 200, time.Second); off != 0 || sc {
		t.Fatalf("short line should not scroll: off=%v sc=%v", off, sc)
	}
	if off, sc := taskbarMarqueeOffset(300, 120, 300*time.Millisecond); off != 0 || !sc {
		t.Fatalf("lead pause should hold at 0: off=%v sc=%v", off, sc)
	}
	if off, sc := taskbarMarqueeOffset(300, 120, 1800*time.Millisecond); off <= 0 || off >= 180 || !sc {
		t.Fatalf("expected mid forward scroll in (0,180): off=%v sc=%v", off, sc)
	}
	// 180 / 36 = 5s forward + 0.8s lead = 5.8s..6.8s tail pause.
	if off, sc := taskbarMarqueeOffset(300, 120, 6200*time.Millisecond); off != 180 || !sc {
		t.Fatalf("expected tail pause at overflow 180: off=%v sc=%v", off, sc)
	}
	if off, sc := taskbarMarqueeOffset(300, 120, 8000*time.Millisecond); off <= 0 || off >= 180 || !sc {
		t.Fatalf("expected smooth return scroll in (0,180): off=%v sc=%v", off, sc)
	}
	// Leading credits detection skips long metadata blocks before first sung line.
	creditLines := []lyrics.Line{
		{At: 0, Text: "作词 : 林夕"},
		{At: time.Second, Text: "作曲：陈小霞"},
		{At: 2 * time.Second, Text: "统筹 : 某某"},
		{At: 3 * time.Second, Text: "Mixing: Studio A"},
		{At: 4 * time.Second, Text: ""},
		{At: 10 * time.Second, Text: "第一句真正唱出来的歌词"},
		{At: 14 * time.Second, Text: "第二句歌词"},
	}
	if got := taskbarFirstSungIndex(creditLines); got != 5 {
		t.Fatalf("expected first sung index 5, got %d", got)
	}
	if got := taskbarFirstSungIndex(creditLines[:4]); got != 4 {
		t.Fatalf("expected all-credit slice to return len=4, got %d", got)
	}
}

func TestTaskbarLiveUIAProbe(t *testing.T) {
	l := probeTaskbarLayout("left")
	if !l.OK {
		t.Skip("no taskbar window in this environment")
	}
	t.Logf("bar=%+v dpi=%d aligned=%s uiaCount=%d iconsLeft=%d iconsRight=%d tray=%+v leftArea=%+v rightArea=%+v",
		l.Bar, l.DPI, l.Aligned, l.UIACount, l.IconsLeft, l.IconsRight, l.Tray, l.LeftArea, l.RightArea)
	if l.UIACount > 0 && l.Aligned == "left" && l.LeftArea.Left <= l.IconsRight {
		t.Fatalf("left area (%d) overlaps rightmost icon (%d)", l.LeftArea.Left, l.IconsRight)
	}
}

func TestTaskbarLyricsHoverAndSplitScales(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.TaskbarScale = 1.2
	a.settings.TaskbarArtScale = 0.8
	a.settings.TaskbarArea = "left"
	a.settings.TaskbarWinAlign = "auto"
	if !a.taskbarControlsOnLeft() {
		t.Fatal("expected controls on left when aligned left")
	}
	a.settings.TaskbarArea = "right"
	if a.taskbarControlsOnLeft() {
		t.Fatal("expected controls on right when aligned right")
	}
	layout := taskbarLayout{
		OK:         true,
		DPI:        120,
		Aligned:    "left",
		Bar:        taskbarRect{Left: 0, Top: 1380, Right: 2560, Bottom: 1440},
		ChosenArea: taskbarRect{Left: 684, Top: 1380, Right: 2234, Bottom: 1440},
	}
	a.taskbar.measuredW = 220
	a.taskbar.hovered = false
	xIdle, _, wIdle, _, ok1 := a.taskbarTargetRectPx(layout)
	a.taskbar.hovered = true
	xHov, _, wHov, _, ok2 := a.taskbarTargetRectPx(layout)
	if !ok1 || !ok2 || wHov != wIdle || xHov+wHov != xIdle+wIdle {
		t.Fatalf("expected stable right anchor: idle=(%d,%d) hov=(%d,%d)", xIdle, wIdle, xHov, wHov)
	}
	a.settings.TaskbarArea = "left"
	a.taskbar.hovered = false
	lxIdle, _, lwIdle, _, _ := a.taskbarTargetRectPx(layout)
	a.taskbar.hovered = true
	lxHov, _, lwHov, _, _ := a.taskbarTargetRectPx(layout)
	if lwHov != lwIdle || lxHov != lxIdle {
		t.Fatalf("expected stable left anchor: idle=(%d,%d) hov=(%d,%d)", lxIdle, lwIdle, lxHov, lwHov)
	}
	// The window remains the same size after the last collapse frame.
	a.taskbar.hovered = false
	_, _, lwCollapsing, _, _ := a.taskbarTargetRectPx(layout)
	if lwCollapsing != lwHov {
		t.Fatalf("expected window width kept expanded during collapse: collapsing=%d hov=%d", lwCollapsing, lwHov)
	}

	// Verify all (aligned, ctrlDir) placement rules including emerge-under override.
	cases := []struct {
		area, align, dir string
		wantLeft, emerge bool
	}{
		{"auto", "auto", "auto", true, false},
		{"auto", "auto", "right", false, true},
		{"auto", "left", "auto", true, false},
		{"auto", "right", "auto", false, false},
		{"auto", "left", "left", true, false},
		{"auto", "right", "right", false, false},
		{"auto", "left", "right", false, true},
		{"auto", "right", "left", true, true},
	}
	for _, tc := range cases {
		a.settings.TaskbarArea = tc.area
		a.settings.TaskbarWinAlign = tc.align
		a.settings.TaskbarCtrlDir = tc.dir
		gotLeft, gotEmerge := a.taskbarCtrlPlacement()
		if gotLeft != tc.wantLeft || gotEmerge != tc.emerge {
			t.Fatalf("ctrlPlacement(area=%s,align=%s,dir=%s) = (%v,%v), want (%v,%v)",
				tc.area, tc.align, tc.dir, gotLeft, gotEmerge, tc.wantLeft, tc.emerge)
		}
	}
	a.settings.TaskbarArea = "left"
	a.settings.TaskbarCtrlDir = "auto"
	a.settings.TaskbarWinAlign = "left"
	// Pinned controls (autoHideControls=false) always keep control width reserved.
	setBoolPtr(&a.settings.TaskbarAutoHideControls, false)
	a.taskbar.hovered = false
	_, _, lwPinned, _, _ := a.taskbarTargetRectPx(layout)
	if lwPinned != lwHov {
		t.Fatalf("expected pinned controls to reserve width: pinned=%d hov=%d", lwPinned, lwHov)
	}
	setBoolPtr(&a.settings.TaskbarAutoHideControls, true)

	// Verify shared custom lyric color presets resolve in both Now Playing and Taskbar Lyrics.
	a.settings.CustomLyricColors = []customColorPreset{{ID: "custom:mint", Name: "薄荷绿", Hex: "#34D399"}}
	found := false
	for _, p := range a.allLyricColorPresets() {
		if p.id == "custom:mint" && p.label == "薄荷绿" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected custom:mint in allLyricColorPresets")
	}
	a.settings.TaskbarColorMode = "custom:mint"
	fg, _, _ := a.taskbarColors()
	if fg.R != 0x34 || fg.G != 0xD3 || fg.B != 0x99 {
		t.Fatalf("expected custom:mint taskbar color #34D399, got %+v", fg)
	}
	a.openLyricColorPicker(true)
	dlg := ui.NewTester(a.lyricColorDialog, 640, 480)
	dlg.Frame()
	if !dlg.HasText("新增颜色预设") || !dlg.HasText("保存预设") {
		t.Fatal("lyricColorDialog missing expected title or save button")
	}
}

func TestTaskbarLyricsTargetRectAndSubpageControls(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	setBoolPtr(&a.settings.TaskbarShowControls, false)
	a.settings.TaskbarMaxWidth = 300
	a.settings.TaskbarMarginLeft = 10
	a.settings.TaskbarMarginRight = 10
	a.settings.TaskbarWinAlign = "right"
	layout := taskbarLayout{
		OK:         true,
		DPI:        96,
		Bar:        taskbarRect{Left: 0, Top: 1032, Right: 1920, Bottom: 1080},
		ChosenArea: taskbarRect{Left: 0, Top: 1032, Right: 600, Bottom: 1080},
	}
	x, y, w, h, vis := a.taskbarTargetRectPx(layout)
	if !vis || h != 48 || y != 1032 || w > 300 || x+w != 590 {
		t.Fatalf("unexpected target rect: x=%d y=%d w=%d h=%d vis=%v", x, y, w, h, vis)
	}

	// Verify 125% DPI scaling (dpi=120) keeps margins/caps properly scaled.
	a.settings.TaskbarMaxWidth = 240
	layout125 := taskbarLayout{
		OK:         true,
		DPI:        120,
		Bar:        taskbarRect{Left: 0, Top: 1104, Right: 2048, Bottom: 1152},
		ChosenArea: taskbarRect{Left: 327, Top: 1104, Right: 1788, Bottom: 1152},
	}
	x2, y2, w2, h2, vis2 := a.taskbarTargetRectPx(layout125)
	if !vis2 || y2 != 1104 || h2 != 48 || w2 > 300 || x2+w2 != 1788-dipToPx(10, 120) {
		t.Fatalf("unexpected 125%% DPI rect: x=%d y=%d w=%d h=%d vis=%v", x2, y2, w2, h2, vis2)
	}

	setBoolPtr(&a.settings.TaskbarShowControls, true)
	// Verify taskbar font selection helpers reuse lyric font semantics.
	a.settings.TaskbarFont = ""
	if a.taskbarFontLabel() != followLyricFont {
		t.Fatalf("expected %q, got %q", followLyricFont, a.taskbarFontLabel())
	}
	a.settings.TaskbarFont = "yahei"
	if a.taskbarFontLabel() != "微软雅黑" || a.taskbarFontFamily() != "Microsoft YaHei UI" {
		t.Fatalf("unexpected yahei font: label=%q fam=%q", a.taskbarFontLabel(), a.taskbarFontFamily())
	}
	a.settings.TaskbarFont = "Custom Raw Font"
	if a.taskbarFontLabel() != "Custom Raw Font" {
		t.Fatalf("expected raw font name preserved, got %q", a.taskbarFontLabel())
	}

	// Fixed width keeps right-aligned window left edge (cover) completely steady as lyric length changes.
	setBoolPtr(&a.settings.TaskbarAutoSize, false)
	a.settings.TaskbarArea = "right"
	a.settings.TaskbarWinAlign = "auto"
	a.taskbar.hovered = false
	a.taskbar.measuredW = 140
	fx1, _, fw1, _, _ := a.taskbarTargetRectPx(layout)
	a.taskbar.measuredW = 460
	fx2, _, fw2, _, _ := a.taskbarTargetRectPx(layout)
	if fx1 != fx2 || fw1 != fw2 {
		t.Fatalf("fixed-width mode jumped on lyric length change: (%d,%d) vs (%d,%d)", fx1, fw1, fx2, fw2)
	}
	// Adjusting TaskbarTextWidth directly resizes the fixed overlay width.
	a.settings.TaskbarMaxWidth = 0
	a.settings.TaskbarTextWidth = 140
	_, _, fwNarrow, _, _ := a.taskbarTargetRectPx(layout)
	a.settings.TaskbarTextWidth = 260
	_, _, fwWide, _, _ := a.taskbarTargetRectPx(layout)
	if fwWide <= fwNarrow {
		t.Fatalf("expected larger TaskbarTextWidth to widen overlay: narrow=%d wide=%d", fwNarrow, fwWide)
	}
	a.settings.TaskbarTextWidth = 0
	setBoolPtr(&a.settings.TaskbarAutoSize, true)

	// Render the taskbar lyrics overlay with karaoke/transition state.
	a.motion = motionFull
	a.taskbar.layout = layout125
	a.taskbar.lastKey = "上一句歌词"
	a.taskbar.oldMain = "上一句歌词"
	a.taskbar.oldSub = "下一句歌词"
	a.taskbar.swapAt = time.Now().Add(-50 * time.Millisecond)
	a.taskbar.subSwapAt = a.taskbar.swapAt
	tb := ui.NewTester(a.taskbarLyricsView, 320, 40)
	tb.Frame()
	if a.taskbar.measuredW <= 0 {
		t.Fatalf("expected measuredW > 0 after rendering taskbarLyricsView, got %d", a.taskbar.measuredW)
	}

	// Rolling two-line mode detects when the previous sub line promotes to main.
	a.taskbar.lastKey = "第一句歌词"
	a.taskbar.lastSub = "Cloudy Multi"
	a.taskbar.lastMainW = 90
	a.taskbar.lastSubW = 80
	a.taskbar.swapAt = time.Time{}
	a.taskbar.swapIsRoll = false
	a.settings.TaskbarTransition = "slide"
	setBoolPtr(&a.settings.TaskbarTwoLine, true)
	a.taskbar.layout = layout125
	a.settings.TaskbarSongInfoOnly = false
	tbRoll := ui.NewTester(a.taskbarLyricsView, 320, 40)
	tbRoll.Frame()
	if a.taskbar.oldSub != "Cloudy Multi" || a.taskbar.oldMain != "第一句歌词" {
		t.Fatalf("expected oldMain/oldSub preserved on line advance: oldMain=%q oldSub=%q", a.taskbar.oldMain, a.taskbar.oldSub)
	}
	a.settings.TaskbarTransition = ""

	// Verify deskSwept / karaoke word timing computes a valid sweep position.
	kw := lyrics.Line{
		Text:  "你好世界",
		Words: []lyrics.Word{{Text: "你好", Start: 0, End: 500 * time.Millisecond}, {Text: "世界", Start: 500 * time.Millisecond, End: 1000 * time.Millisecond}},
	}
	if at, _ := a.deskSweepX(kw.Words, ui.Font{Family: a.taskbarFontFamily(), Size: 13.5, Weight: 650}, 250*time.Millisecond); at < 0 {
		t.Fatalf("expected positive karaoke sweep x, got %v", at)
	}

	a.settings.TaskbarFont = ""
	a.settingsView.open = true
	a.settingsView.tab = settingsLyrics
	a.taskbar.subpage = true
	a.taskbar.openTune = false
	ttCollapsed := ui.NewTester(a.settingsPanel, 1024, 760)
	ttCollapsed.Frame()
	if ttCollapsed.HasText("窗口对齐") {
		t.Fatal("expected removed 窗口对齐 option not to be rendered")
	}
	if ttCollapsed.HasText("任务栏区域测试") {
		t.Fatal("expected 微调与诊断 rows hidden when collapsed by default")
	}
	for _, want := range []string{"自动隐藏控制按钮", "控制按钮展开方向", "微调与诊断"} {
		if !ttCollapsed.HasText(want) {
			t.Errorf("taskbar lyrics subpage missing %q", want)
		}
	}

	a.taskbar.openTune = true
	setBoolPtr(&a.settings.TaskbarAutoSize, false)
	tt := ui.NewTester(a.settingsPanel, 1024, 760)
	tt.Frame()
	for _, want := range []string{
		"轮询频率", "任务栏区域", "内容对齐", "专辑图片对齐",
		"原文位置", "自适应尺寸", "歌词宽度", "颜色模式", "双行模式", "卡拉 OK 模式",
		"隐藏翻译和音译", "仅显示歌曲信息", "自动隐藏", "字号缩放", "图标缩放", "字体家族",
		"跟随歌词字体", "歌词过渡", "专辑图片", "控制按钮", "自动隐藏控制按钮",
		"控制按钮展开方向", "纵向调整", "自定义最大宽度", "自定义边距", "任务栏区域测试",
	} {
		if !tt.HasText(want) {
			t.Errorf("taskbar lyrics settings subpage missing control %q", want)
		}
	}
}

func TestTaskbarHoverExit(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	_, _, strip := a.settings.taskbarControlSizes()
	if a.taskbarPointerInside(20, 12, int(strip)+59, 40) || a.settings.taskbarStripWidth(strip+60) != strip {
		t.Fatal("narrow taskbar must reserve at least 60 DIP for lyrics")
	}
	w := 200 + int(strip)
	for _, side := range []string{"left", "center", "right"} {
		a.settings.TaskbarArea = side
		for _, dir := range []string{"auto", "left", "right"} {
			a.settings.TaskbarCtrlDir = dir
			left, _ := a.taskbarCtrlPlacement()
			idle := taskbarBodyOffset(side, left, strip, 0)
			if !a.taskbarPointerInside(int(idle)+100, 12, w, 40) {
				t.Fatal("missing lyric hit area", side)
			}
			x := w - 5
			if side != "left" {
				x = 5
			}
			if a.taskbarPointerInside(x, 12, w, 40) {
				t.Fatal("invisible strip captured pointer", side)
			}
			st := &a.taskbar
			t0 := time.Now()
			st.updateHover(t0, true, true)
			st.stepControls(t0.Add(200*time.Millisecond), false, false)
			if !a.taskbarPointerInside(x, 12, w, 40) {
				t.Fatal("visible strip not interactive")
			}
			t1 := t0.Add(time.Second)
			st.updateHover(t1, false, true)
			if st.updateHover(t1.Add(179*time.Millisecond), false, true) {
				t.Fatal("left too early")
			}
			t2 := t1.Add(180 * time.Millisecond)
			if !st.updateHover(t2, false, true) {
				t.Fatal("did not collapse")
			}
			st.stepControls(t2.Add(80*time.Millisecond), false, false)
			partial := st.ctrlReveal
			if partial <= 0 || partial >= 1 {
				t.Fatal(partial)
			}
			t3 := t2.Add(90 * time.Millisecond)
			st.updateHover(t3, true, true)
			st.stepControls(t3, false, false)
			if st.ctrlReveal != partial {
				t.Fatal("jump on reversal")
			}
			st.updateHover(t3, false, true)
			st.updateHover(t3.Add(200*time.Millisecond), false, true)
			st.stepControls(t3.Add(400*time.Millisecond), false, false)
			if st.ctrlReveal != 0 || taskbarBodyOffset(side, left, strip, st.ctrlReveal) != idle || a.taskbarPointerInside(x, 12, w, 40) {
				t.Fatal("unstable idle", side, dir)
			}
		}
	}
}

func TestTaskbarLyricsP95WidthAndAsyncSubRemeasure(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	if defaultTaskbarTextWidth != 220 {
		t.Fatalf("expected defaultTaskbarTextWidth=220, got %d", defaultTaskbarTextWidth)
	}
	// Construct 20 lines: 15 short lines and 5 long lines (~2.5x longer).
	// P75 would pick a short line and clip 25%; P95 must cover the long lines too.
	lines := make([]lyrics.Line, 20)
	for i := range 15 {
		lines[i] = lyrics.Line{At: time.Duration(i) * time.Second, Text: "短句"}
	}
	for i := 15; i < 20; i++ {
		lines[i] = lyrics.Line{At: time.Duration(i) * time.Second, Text: "这是一句明显更长的歌词用来验证不会截断"}
	}
	a.pl.Cue([]music.Track{{Source: "qq", ID: "tb-p95", Name: "Test", Artists: []music.Artist{{Name: "Artist"}}}})
	a.pl.SetLyrics(lines)

	var p95W int
	tb := ui.NewTester(func(c *ui.Context) {
		p95W, _ = a.computeTaskbarSongTextWidth(c, "", 12, 10, true, 600)
	}, 400, 48)
	tb.Frame()

	shortLines := lines[:15]
	a.pl.SetLyrics(shortLines)
	var shortW int
	tb2 := ui.NewTester(func(c *ui.Context) {
		shortW, _ = a.computeTaskbarSongTextWidth(c, "", 12, 10, true, 600)
	}, 400, 48)
	tb2.Frame()
	if p95W <= shortW*2 {
		t.Fatalf("expected P95 width (%d) to cover long lines well above short width (%d)", p95W, shortW)
	}

	// Verify songWKey updates when async translation arrives on the same track (fixed-width mode).
	setBoolPtr(&a.settings.TaskbarAutoSize, false)
	a.pl.SetLyrics(shortLines)
	a.taskbar.songWKey = ""
	a.taskbar.songWLocked = false
	v := ui.NewTester(a.taskbarLyricsView, 400, 48)
	v.Frame()
	sigBefore := a.taskbar.songWKey

	withTrans := make([]lyrics.Line, len(shortLines))
	copy(withTrans, shortLines)
	withTrans[0].Translation = "Async translation arrived for this lyric line"
	a.pl.SetLyrics(withTrans)
	v.Frame()
	if a.taskbar.songWKey == sigBefore {
		t.Fatalf("expected songWKey to change when async translation arrives (still %q)", sigBefore)
	}
}

func TestTaskbarLyricsSecondLineNeverVerticallyClipped(t *testing.T) {
	for _, tc := range []struct {
		name  string
		winH  float32
		scale float64
	}{
		{"40dip-scale1.0", 40, 1.0},
		{"40dip-scale1.4", 40, 1.4},
		{"48dip-scale1.0", 48, 1.0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			a.settings.TaskbarScale = tc.scale
			a.pl.Cue([]music.Track{{Source: "qq", ID: "tb-vclip", Name: "Test", Artists: []music.Artist{{Name: "Artist"}}}})
			a.pl.SetLyrics([]lyrics.Line{{
				At:          0,
				Text:        "才能には副作用",
				Translation: "才能导致的副作用",
			}})
			a.motion = motionOff
			a.taskbar.layout = taskbarLayout{
				OK:         true,
				DPI:        96,
				Bar:        taskbarRect{Left: 0, Top: 1000, Right: 1920, Bottom: 1000 + int(tc.winH)},
				ChosenArea: taskbarRect{Left: 0, Top: 1000, Right: 500, Bottom: 1000 + int(tc.winH)},
			}
			var mainSz, subSz float32
			v := ui.NewTester(func(c *ui.Context) {
				a.floatTheme(c)
				sc := a.settings.taskbarScale()
				mainSz = 12 * sc
				subSz = 10 * sc
				a.taskbarLyricsView(c)
			}, 360, int(tc.winH))
			v.Frame()

			mainB, okMain := v.Find("才能には副作用")
			subB, okSub := v.Find("才能导致的副作用")
			if !okMain || !okSub {
				t.Fatalf("missing lyric boxes: main=%v sub=%v", okMain, okSub)
			}
			if mainB.Y < -0.5 {
				t.Fatalf("tb-main clipped at top: Y=%.2f", mainB.Y)
			}
			if subB.Y+subB.H > tc.winH+0.5 {
				t.Fatalf("tb-sub overflows bottom: Y=%.2f H=%.2f winH=%.2f", subB.Y, subB.H, tc.winH)
			}
			// Check there is no overlap slicing the second line off.
			if subB.Y+0.5 < mainB.Y+mainB.H {
				t.Fatalf("main overlaps sub: main=[%.2f,%.2f] sub=[%.2f,%.2f]", mainB.Y, mainB.Y+mainB.H, subB.Y, subB.Y+subB.H)
			}
			if mainB.H < mainSz*0.65 || subB.H < subSz*0.65 {
				t.Fatalf("lyric height shrunk below floor: main=%.2f (min %.2f) sub=%.2f (min %.2f)", mainB.H, mainSz*0.65, subB.H, subSz*0.65)
			}
			if tc.winH >= 48 && tc.scale <= 1.0 {
				if mainB.H < mainSz || subB.H < subSz {
					t.Fatalf("lyric height unexpectedly shrunk at 48dip: main=%.2f (font %.2f) sub=%.2f (font %.2f)", mainB.H, mainSz, subB.H, subSz)
				}
			}
		})
	}
}

func TestTaskbarCompactControlAlignment(t *testing.T) {
	for _, scale := range []float64{0.6, 1, 1.6} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.TaskbarArtScale = scale
		a.pl.Cue([]music.Track{namedSong(9, "row")})
		a.taskbar.hovered, a.taskbar.ctrlReveal = true, 1
		a.taskbar.layout = taskbarLayout{OK: true, DPI: 96}
		tt := ui.NewTester(a.taskbarLyricsView, 360, 48)
		tt.Frame()
		size, _, _ := a.settings.taskbarControlSizes()
		if scale == 1 && size > 19 {
			t.Fatal("default controls too far apart")
		}
		var first ui.Rect
		for i, label := range []string{"喜欢", "上一首", "播放或暂停", "下一首"} {
			r, ok := tt.Find(label)
			if i == 0 {
				first = r
			}
			if !ok || r.Y != first.Y || r.H != size || r.W != size || r.X != first.X+float32(i)*size {
				t.Fatalf("scale %v first=%+v %s=%+v expected size %v", scale, first, label, r, size)
			}
		}
	}
}

func TestTaskbarHoverFromRestShowsAllControls(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]music.Track{namedSong(9, "hover")})
	a.taskbar.layout = taskbarLayout{OK: true, DPI: 96}
	tt := ui.NewTester(a.taskbarLyricsView, 360, 48)
	tt.Frame()
	if !a.watchTaskbarPointer() || a.taskbar.hovered {
		t.Fatal("idle auto-hide must still sample the pointer")
	}
	now := time.Now()
	inside := a.taskbarPointerInside(180, 20, 360, 48)
	if !a.taskbar.updateHover(now, inside, true) {
		t.Fatal("first pointer entry ignored")
	}
	a.taskbar.stepControls(now.Add(time.Second), false, false)
	tt.Frame()
	for _, name := range []string{"喜欢", "上一首", "播放或暂停", "下一首"} {
		if _, ok := tt.Find(name); !ok {
			t.Errorf("missing %s", name)
		}
	}
	a.liked = map[music.Ref]bool{neteaseRef(9): true}
	tt.Frame()
	if _, ok := tt.Find("取消喜欢"); !ok {
		t.Fatal("liked track has no unlike control")
	}
}

func TestTaskbarTransitionOverlapAndAutoSizeNoMidShrink(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.motion = motionFull
	a.settings.TaskbarTransition = "slide"
	setBoolPtr(&a.settings.TaskbarTwoLine, true)
	a.pl.Cue([]music.Track{{Source: "netease", ID: "1", Name: "花に亡霊", Artists: []music.Artist{{Name: "ヨルシカ"}}}})
	a.pl.SetLyrics([]lyrics.Line{
		{At: 0, Text: "オイルにまみれて泥だらけ", Translation: "满身油污泥泞不堪"},
	})
	a.taskbar.layout = taskbarLayout{
		OK:         true,
		DPI:        96,
		Bar:        taskbarRect{Left: 0, Top: 1032, Right: 1920, Bottom: 1080},
		ChosenArea: taskbarRect{Left: 0, Top: 1032, Right: 600, Bottom: 1080},
	}
	a.taskbar.lastKey = "这是一句非常非常长的上一句日语歌词用来测试宽度不会中途收缩"
	a.taskbar.lastSub = "这是对应的非常非常长的旧中文翻译文字"
	a.taskbar.lastMainW = 260
	a.taskbar.lastSubW = 190
	a.taskbar.measuredW = 310
	v := ui.NewTester(a.taskbarLyricsView, 360, 48)
	v.Frame()
	if a.taskbar.measuredW < 310 {
		t.Fatalf("auto-size shrank mid-transition: measuredW=%d", a.taskbar.measuredW)
	}
	oldMainB, okOld := v.Find("这是一句非常非常长的上一句日语歌词用来测试宽度不会中途收缩")
	newMainB, okNew := v.Find("オイルにまみれて泥だらけ")
	if !okOld || !okNew {
		t.Fatalf("expected both outgoing and incoming lines during transition: old=%v new=%v", okOld, okNew)
	}
	if oldMainB.X >= newMainB.X+newMainB.W-1 && newMainB.X >= oldMainB.X+oldMainB.W-1 {
		t.Fatalf("expected overlapping stack transition, got side-by-side old=%+v new=%+v", oldMainB, newMainB)
	}
	// The shell handle identifies the bar, not the parent of the lyrics.
	a.taskbar.layout.TaskbarHWND = 0x1234
	if _, _, _, _, vis := a.taskbarTargetRectPx(a.taskbar.layout); !vis {
		t.Fatal("taskbar layout should stay visible")
	}
	// Verify true 60 FPS taskbar cadence (30 FPS in power saver) and event-driven line wait.
	if got := taskbarAnimFPS(a); got != 60 {
		t.Fatalf("expected taskbarAnimFPS=60, got %v", got)
	}
	a.settings.PowerSaver = true
	if got := taskbarAnimFPS(a); got != 30 {
		t.Fatalf("expected power-saver taskbarAnimFPS=30, got %v", got)
	}
	a.settings.PowerSaver = false
	lines := []lyrics.Line{{At: 0, Text: "a"}, {At: 2 * time.Second, Text: "b"}}
	if w := taskbarNextLineWait(lines, 1500*time.Millisecond, 1); w < 500*time.Millisecond || w > 550*time.Millisecond {
		t.Fatalf("unexpected taskbarNextLineWait: %v", w)
	}
}
