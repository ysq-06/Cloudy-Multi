package app

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	v12plugin "netease-music-mygo/internal/plugin"
)

func TestWallpaperControls(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pluginBackdrops = &pluginBackdropManager{}
	if !a.settings.pauseBackdropOnBlur() {
		t.Fatal("legacy settings should pause by default")
	}
	cmds := []v12plugin.PluginCommand{{PluginID: "other", ID: "next", FullID: "other:next"}, {PluginID: wallpaperPluginID, ID: "extra", FullID: "wp:extra"}}
	for _, id := range []string{"apply", "clear", "next", "prev", "random", "scan"} {
		cmds = append(cmds, v12plugin.PluginCommand{PluginID: wallpaperPluginID, ID: id, FullID: "registered:" + id})
	}
	var calls []string
	tt := ui.NewTester(func(c *ui.Context) {
		k := &settingsKit{a: a, c: c, ink: a.inkOn(false), plain: true}
		ui.Column(c).Fill().Children(func() {
			rest := a.wallpaperControls(k, cmds, func(id, title string) { calls = append(calls, id) })
			if len(rest) != 2 || rest[0].FullID != "other:next" || rest[1].FullID != "wp:extra" {
				t.Fatal("lost unrelated commands")
			}
		})
	}, 320, 420)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	a.v12UI.studio.wpDir = "old"
	var last ui.Rect
	for i, action := range wallpaperActions {
		r, ok := tt.Find(action.label)
		if !ok || r.X < 0 || r.X+r.W > 321 || r.W < 76 || (i%3 != 0 && (r.X < last.X+last.W || r.Y != last.Y)) || (i == 3 && r.Y < last.Y+last.H) {
			t.Fatalf("layout %s %v after %v", action.label, r, last)
		}
		last = r
		if err := tt.Click(action.label); err != nil || len(calls) != i+1 || calls[i] != "registered:"+action.id {
			t.Fatalf("button %s: %v calls %v", action.id, err, calls)
		}
	}
	if a.v12UI.studio.wpDir != "" {
		t.Fatal("scan did not refresh preview")
	}
	e := &pluginBackdropEntry{mgr: a.pluginBackdrops, pluginID: wallpaperPluginID, effectiveKind: "video", startedAt: time.Now()}
	e.spec.Targets = []string{"nowplaying"}
	a.pluginBackdrops.entries = []*pluginBackdropEntry{e}
	tt.Frame()
	if err := tt.Click("暂停壁纸"); err != nil || !e.isIdle(time.Now()) || !a.pluginBackdropPaused(e) {
		t.Fatalf("manual pause failed: %v", err)
	}
	tt.Frame()
	a.pluginBackdrops.setBlurPaused(true)
	a.pluginBackdrops.setHidden(true)
	a.pluginBackdrops.setPowerPaused(true)
	a.blurBackdropTimer = time.NewTimer(time.Hour)
	defer a.cancelBlurBackdropPause()
	for _, want := range []bool{false, true} {
		if err := tt.Click("失焦时自动暂停壁纸开关"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.settings.pauseBackdropOnBlur() != want {
			t.Fatalf("switch did not toggle: want %v", want)
		}
		if loadSettingsFrom(a.settings.path).pauseBackdropOnBlur() != want {
			t.Fatalf("toggle not saved: want %v", want)
		}
		if a.blurBackdropTimer != nil || a.pluginBackdrops.blurPaused.Load() || !a.pluginBackdrops.hidden.Load() || !a.pluginBackdrops.powerPaused.Load() {
			t.Fatal("pause reasons mixed")
		}
	}
	a.pluginBackdrops.setHidden(false)
	a.pluginBackdrops.setPowerPaused(false)
	e.markPainted(time.Now())
	if !e.isIdle(time.Now()) {
		t.Fatal("focus change overrode manual pause")
	}
	if err := tt.Click("继续播放壁纸"); err != nil || e.isIdle(time.Now()) || a.pluginBackdropPaused(e) {
		t.Fatalf("manual resume failed: %v", err)
	}
	e.effectiveKind = "image"
	if a.pausableWallpaper() != nil {
		t.Fatal("static image should not enable pause")
	}
}

func TestWallpaperManualGIFPause(t *testing.T) {
	start := time.Unix(100, 0)
	e := &pluginBackdropEntry{startedAt: start, effectiveKind: "image", frames: []*ui.Bitmap{ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2))), ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2)))}, frameDelays: []time.Duration{50 * time.Millisecond, 50 * time.Millisecond}}
	check := func(ms int, idx int, playing bool) {
		t.Helper()
		b, _, _, moving := e.currentBitmap(start.Add(time.Duration(ms)*time.Millisecond), e.manualPaused.Load())
		if b != e.frames[idx] || moving != playing {
			t.Fatalf("at %dms expected frame %d playing=%v", ms, idx, playing)
		}
	}
	check(70, 1, true)
	e.manualPaused.Store(true)
	check(80, 1, false)
	check(1030, 1, false)
	e.manualPaused.Store(false)
	check(1120, 1, true)
	check(1160, 0, true)
}

func TestRunV12PluginScanInvalidatesWorkshopPreviewCache(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	mgr := a.ensureV12Manager()
	defer mgr.UnloadAll()

	a.v12UI.studio.wpDir = "\n" + t.TempDir()
	a.runV12PluginCommand(wallpaperPluginID+":scan", "重新扫描壁纸")
	if a.v12UI.studio.wpDir != "" {
		t.Fatalf("expected wpDir cleared by runV12PluginCommand scan, got %q", a.v12UI.studio.wpDir)
	}
}

func TestWallpaperPluginScanAndNextWithExactSelectedID(t *testing.T) {
	tmp := t.TempDir()
	mediaDir := filepath.Join(tmp, "wallpapers")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		writeTestPNG(t, filepath.Join(mediaDir, name))
	}

	plugDir := filepath.Join(tmp, wallpaperPluginID)
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join("..", "..", "plugins", "bundled", wallpaperPluginID)
	for _, name := range []string{"manifest.json", "index.js"} {
		data, err := os.ReadFile(filepath.Join(srcDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(plugDir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var (
		mu       sync.Mutex
		toasts   []string
		lastPath string
	)
	host := &v12plugin.HostBridge{
		UI: &v12plugin.HostUI{
			Toast: func(msg string) {
				mu.Lock()
				toasts = append(toasts, msg)
				mu.Unlock()
			},
		},
		Backdrop: &v12plugin.HostBackdrop{
			SetBackdrop: func(_ string, spec v12plugin.HostBackdropSpec) error {
				mu.Lock()
				lastPath = spec.Path
				mu.Unlock()
				return nil
			},
			ClearBackdrop:        func(string, string) {},
			ClearPluginBackdrops: func(string) {},
		},
		MediaFS: &v12plugin.HostMediaFS{
			AllowedRoots: func(string) []string { return []string{mediaDir} },
		},
	}
	mgr := v12plugin.NewManager(v12plugin.ManagerConfig{
		PluginsDir: tmp,
		DataDir:    filepath.Join(tmp, "data"),
		Host:       host,
		Configs: map[string]map[string]any{
			wallpaperPluginID: {
				"mediaDir":   mediaDir,
				"selectedId": "local:a.png",
				"filter":     "all",
			},
		},
	})
	defer mgr.UnloadAll()
	if err := mgr.LoadDir(plugDir); err != nil {
		t.Fatalf("LoadDir: %v", err)
	}

	mu.Lock()
	gotInit := filepath.Base(lastPath)
	toasts = nil
	mu.Unlock()
	if gotInit != "a.png" {
		t.Fatalf("initial backdrop = %q, want a.png", gotInit)
	}

	if err := mgr.RunCommand(context.Background(), wallpaperPluginID+":scan"); err != nil {
		t.Fatalf("scan command: %v", err)
	}
	mu.Lock()
	scanToasts := append([]string(nil), toasts...)
	mu.Unlock()
	const wantToast = "扫描到 3 项（本地 3），当前可选 3 项"
	if len(scanToasts) != 1 || scanToasts[0] != wantToast {
		t.Fatalf("scan toast = %q, want %q", scanToasts, wantToast)
	}

	if err := mgr.RunCommand(context.Background(), wallpaperPluginID+":next"); err != nil {
		t.Fatalf("next command: %v", err)
	}
	mu.Lock()
	gotNext := filepath.Base(lastPath)
	mu.Unlock()
	if gotNext != "b.png" {
		t.Fatalf("next backdrop = %q, want b.png", gotNext)
	}
}
