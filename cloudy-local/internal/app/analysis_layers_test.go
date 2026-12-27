package app

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	v12plugin "netease-music-mygo/internal/plugin"
)

type countedGlass struct{ n int }

func (g *countedGlass) PaintMaterial(p *ui.Painter, r ui.Rect, radii [4]float32) {
	g.n++
	p.Fill(r, white.Alpha(0.1), radii[0])
}

func TestAnalysisGlassReuseAndInvalidation(t *testing.T) {
	var v anView
	var bd backdropCache
	g := &countedGlass{}
	bg := ui.NewCanvas(40, 25)
	key := anGlassKey{w: 160, h: 100}
	view := func(c *ui.Context) {
		ui.Box(c).Width(160).Height(100).Draw(func(p *ui.Painter, _ ui.Rect) {
			if bd.canvas == nil {
				bg.Draw(p, func(cp *ui.Painter) { cp.Fill(ui.Rect{W: 40, H: 25}, white, 0) })
				bd.canvas = bg
			}
			m := anGlassMaterial{base: g, layer: &v.infoGlass, bd: &bd, key: key}
			m.PaintMaterial(p, ui.Rect{X: 32, Y: 25, W: 92, H: 48}, [4]float32{4, 4, 4, 4})
		})
	}
	tt := ui.NewTester(view, 160, 100)
	tt.Frame()
	first := v.infoGlass.canvas
	for range 15 {
		tt.Frame()
	}
	if g.n != 1 || first == nil || first != v.infoGlass.canvas {
		t.Fatalf("steady glass repainted %d times", g.n)
	}
	bd.at = time.Now()
	tt.Frame()
	key.glass.bend = 0.25
	tt.Frame()
	if g.n != 3 {
		t.Fatalf("background/material changes: %d", g.n)
	}
	bd.before = bg
	tt.Frame()
	if v.infoGlass.canvas != nil {
		t.Fatal("cached a crossfade")
	}
	bd.before = nil
	tt.SetScale(2)
	tt.Frame()
	if w, h := v.infoGlass.canvas.Size(); w != 280 || h != 192 {
		t.Fatalf("high DPI size: %dx%d", w, h)
	}
	v.drop()
	if v.infoGlass.canvas != nil {
		t.Fatal("retained glass")
	}
}

func TestAnalysisHistoryAndDiscReuse(t *testing.T) {
	var v anView
	draws := 0
	view := func(c *ui.Context) {
		ui.Box(c).Width(128).Height(128).Draw(func(p *ui.Painter, r ui.Rect) {
			v.record(p, r, nil, true, false, false, 1)
			v.history.draw(p, r, anHistoryKey{i: v.loudI, n: v.loudN}, func(cp *ui.Painter, r ui.Rect) { draws++; cp.Fill(r, white, 0) })
		})
	}
	tt := ui.NewTester(view, 128, 128)
	tt.Frame()
	disc := v.disc.canvas
	for i := 1; i <= 30; i++ {
		if i%6 == 0 {
			v.loudI++
			v.loudN++
		}
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if disc == nil || disc != v.disc.canvas || draws != i/6+1 {
			t.Fatalf("frame %d: history draws %d", i, draws)
		}
	}
	v.drop()
	if v.disc.canvas != nil || v.history.canvas != nil {
		t.Fatal("retained analysis textures")
	}
}

func TestAnalysisTransportClockClearance(t *testing.T) {
	for _, size := range [][2]float32{{720, 480}, {880, 580}, {1180, 780}, {1600, 1000}, {2560, 1440}} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.npPane, a.npK = paneAnalysis, 1
		tr := namedSong(1, "analysis")
		a.pl.Cue([]music.Track{tr})
		w, h := size[0], size[1]
		var tw float32
		tt := ui.NewTester(func(c *ui.Context) {
			s, _ := analysisScale(w, h, topBar(c)+npTabsHeight+16)
			tw, _ = c.MeasureText(0, ui.Span{Text: "99:59", Size: 13 * max(s, anFloor(s)), Weight: 500, Features: "tnum"})
			a.analysisPane(c, &tr, nil, white, w, h, false, 0)
		}, int(w), int(h))
		tt.Frame()
		next, ok := tt.Find("下一首")
		bar, found := tt.Find("播放进度")
		if !ok || !found || bar.W < 40 || bar.X-next.X-next.W < tw+12 || abs32(next.Y+next.H/2-bar.Y-bar.H/2) > 1 {
			t.Errorf("size=%v next=%v bar=%v clock width=%v", size, next, bar, tw)
		}
	}
}

func TestAnalysisRealCardsFollowGlassSettings(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.npPane, a.npK = paneAnalysis, 1
	track := namedSong(1, "analysis")
	a.pl.Cue([]music.Track{track})
	tt := ui.NewTester(func(c *ui.Context) {
		tint := ui.RGB(80, 90, 105)
		a.backdrop(c, nil, tint, 1)
		a.analysisPane(c, &track, nil, tint, 900, 620, false, 0)
	}, 900, 620)
	tt.Frame()
	if a.an.cardGlass.canvas == nil || a.an.infoGlass.canvas == nil || a.an.history.canvas == nil {
		t.Fatal("real analysis pane did not populate its layers")
	}
	a.settings.AnalysisFrost = true
	tt.Frame()
	if !a.an.cardGlass.key.frosted || !a.an.infoGlass.key.frosted {
		t.Fatal("stale liquid glass")
	}
	a.settings.AnalysisPlain = true
	tt.Frame()
	if a.an.cardGlass.canvas != nil || a.an.infoGlass.canvas != nil {
		t.Fatal("opaque panels retained glass")
	}
}

func TestAnalysisGlassReusedWhileMoving(t *testing.T) {
	var v anView
	var bd backdropCache
	g := &countedGlass{}
	bg := ui.NewCanvas(40, 25)
	key := anGlassKey{w: 160, h: 100}
	moving := false
	view := func(c *ui.Context) {
		ui.Box(c).Width(160).Height(100).Draw(func(p *ui.Painter, _ ui.Rect) {
			if bd.canvas == nil {
				bg.Draw(p, func(cp *ui.Painter) { cp.Fill(ui.Rect{W: 40, H: 25}, white, 0) })
				bd.canvas = bg
			}
			m := anGlassMaterial{base: g, layer: &v.infoGlass, bd: &bd, key: key, moving: moving}
			m.PaintMaterial(p, ui.Rect{X: 32, Y: 25, W: 92, H: 48}, [4]float32{4, 4, 4, 4})
		})
	}
	tt := ui.NewTester(view, 160, 100)
	tt.Frame()
	cached := v.infoGlass.canvas
	if cached == nil || g.n != 1 {
		t.Fatalf("expected initial cache fill: canvas=%v n=%d", cached, g.n)
	}
	moving = true
	for range 5 {
		tt.Frame()
	}
	if g.n != 1 || v.infoGlass.canvas != cached {
		t.Fatalf("expected cached glass reused while moving: n=%d same=%v", g.n, v.infoGlass.canvas == cached)
	}
}

func TestAnalysisGlassCachesPluginImageAndThrottlesVideo(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.npPane = paneAnalysis
	bmp1 := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16)))
	bmp2 := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16)))
	imgEnt := &pluginBackdropEntry{
		effectiveKind: "image",
		spec:          v12plugin.HostBackdropSpec{Kind: "image", Opacity: 1, Targets: []string{"nowplaying"}},
		frames:        []*ui.Bitmap{bmp1},
		frameW:        16,
		frameH:        16,
	}
	a.pluginBackdrops = newPluginBackdropManager(nil)
	a.pluginBackdrops.entries = []*pluginBackdropEntry{imgEnt}

	var v anView
	g := &countedGlass{}
	ent := imgEnt
	key := anGlassKey{w: 160, h: 100}
	tt := ui.NewTester(func(c *ui.Context) {
		if !a.anGlassCacheable(c) {
			t.Fatal("plugin image backdrop should be cacheable")
		}
		ui.Box(c).Width(160).Height(100).Draw(func(p *ui.Painter, _ ui.Rect) {
			m := anGlassMaterial{base: g, layer: &v.infoGlass, bd: &a.backdropCache, key: key, pluginEnt: ent, pluginBaseBg: ui.RGB(10, 10, 12)}
			m.PaintMaterial(p, ui.Rect{X: 32, Y: 25, W: 92, H: 48}, [4]float32{4, 4, 4, 4})
		})
	}, 160, 100)
	for range 15 {
		tt.Frame()
	}
	if g.n != 1 || v.infoGlass.canvas == nil {
		t.Fatalf("static plugin image glass repainted %d times", g.n)
	}

	// Switch to a live video entry: same seq reuses cache, rapid seq bump within
	// anLiveGlassInterval reuses cache, and seq bump after interval re-bakes once.
	vidEnt := &pluginBackdropEntry{
		effectiveKind: "video",
		spec:          v12plugin.HostBackdropSpec{Kind: "video", Opacity: 1, Targets: []string{"nowplaying"}},
		videoFrame:    bmp1,
		videoW:        16,
		videoH:        16,
	}
	vidEnt.videoFrameSeq.Store(1)
	a.pluginBackdrops.entries = []*pluginBackdropEntry{vidEnt}
	ent = vidEnt
	tt.Frame()
	if g.n != 2 {
		t.Fatalf("switching to plugin video should bake once, got %d", g.n)
	}
	vidEnt.videoFrame = bmp2
	vidEnt.videoFrameSeq.Store(2)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if g.n != 2 {
		t.Fatalf("video update inside anLiveGlassInterval should reuse cache, got %d", g.n)
	}
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	if g.n != 3 {
		t.Fatalf("video update after anLiveGlassInterval should re-bake once, got %d", g.n)
	}
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	if g.n != 3 {
		t.Fatalf("same videoFrameSeq should reuse cache, got %d", g.n)
	}
}

func TestAnalysisRecordStopsFrameRequestsWhenSuspended(t *testing.T) {
	var v anView
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Width(128).Height(128).Draw(func(p *ui.Painter, r ui.Rect) {
			v.record(p, r, nil, true, false, true, 1)
		})
	}, 128, 128)
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("suspended record requested another animation frame")
	}
}
