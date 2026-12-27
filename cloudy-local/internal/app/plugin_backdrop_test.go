package app

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	v12plugin "netease-music-mygo/internal/plugin"
)

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 200, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestPluginBackdropManagerShaderImageVideoFallbackAndClear(t *testing.T) {
	m := newPluginBackdropManager(nil)
	defer m.StopAll()

	// 1. Valid shader compiles and activates for both home & nowplaying.
	validShader := `package main
var Time float
func Fragment(dst vec4, pos vec2) vec4 {
	return vec4(0.1, 0.2, 0.3, 1.0)
}`
	if err := m.Set("example.aurora", v12plugin.HostBackdropSpec{
		ID:           "aurora",
		Targets:      []string{"home", "nowplaying"},
		Kind:         "shader",
		ShaderSource: validShader,
		Opacity:      0.9,
	}); err != nil {
		t.Fatalf("valid shader Set failed: %v", err)
	}
	if !m.HasTarget("home") || !m.HasTarget("nowplaying") {
		t.Fatal("expected active shader backdrop for home and nowplaying")
	}

	// 2. Invalid shader is rejected.
	if err := m.Set("example.bad", v12plugin.HostBackdropSpec{
		ID:           "bad",
		Targets:      []string{"home"},
		Kind:         "shader",
		ShaderSource: "not valid shader code {{{",
	}); err == nil {
		t.Fatal("expected invalid shader compile error")
	}

	// 3. Static PNG image decodes and activates.
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "wall.png")
	writeTestPNG(t, imgPath)
	if err := m.Set("example.img", v12plugin.HostBackdropSpec{
		ID:      "wall",
		Targets: []string{"home"},
		Kind:    "image",
		Path:    imgPath,
		Opacity: 0.8,
		Fit:     "cover",
	}); err != nil {
		t.Fatalf("image Set failed: %v", err)
	}
	if ent := m.activeFor("home"); ent == nil || ent.pluginID != "example.img" || len(ent.frames) != 1 {
		t.Fatalf("expected example.img active for home, got %+v", ent)
	}

	// 4. Video without ffmpeg falls back cleanly to preview image.
	oldLook := lookPathFFmpeg
	lookPathFFmpeg = func(string) (string, error) { return "", errors.New("ffmpeg not found") }
	defer func() { lookPathFFmpeg = oldLook }()

	mp4Path := filepath.Join(dir, "loop.mp4")
	if err := os.WriteFile(mp4Path, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Set("example.video", v12plugin.HostBackdropSpec{
		ID:          "vid",
		Targets:     []string{"nowplaying"},
		Kind:        "video",
		Path:        mp4Path,
		PreviewPath: imgPath,
		Opacity:     0.85,
	}); err != nil {
		t.Fatalf("video fallback Set failed: %v", err)
	}
	ent := m.activeFor("nowplaying")
	if ent == nil || ent.pluginID != "example.video" || len(ent.frames) != 1 {
		t.Fatal("expected video with a preview image")
	}
	// Slow native initialization may still be in progress when Set returns.
	// The preview must be usable immediately and the failure must settle.
	if got, _, _, moving := ent.currentBitmap(time.Now(), false); got != ent.frames[0] || moving {
		t.Fatal("missing static preview during video initialization")
	}
	for deadline := time.Now().Add(8 * time.Second); ; {
		ent.mu.RLock()
		fallback := ent.videoFallback
		ent.mu.RUnlock()
		if fallback {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("decoder failure did not reach preview fallback")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 5. ClearPlugin removes only that plugin's backdrops.
	m.ClearPlugin("example.video")
	if ent := m.activeFor("nowplaying"); ent == nil || ent.pluginID != "example.aurora" {
		t.Fatalf("expected fallback to example.aurora after clearing example.video, got %+v", ent)
	}
	m.ClearPlugin("example.img")
	m.ClearPlugin("example.aurora")
	if m.HasTarget("home") || m.HasTarget("nowplaying") {
		t.Fatal("expected no active plugin backdrops after clearing all")
	}
}

func TestComputeBackdropVideoSizeMatchesDisplayCover(t *testing.T) {
	cases := []struct {
		name         string
		srcW, srcH   int
		dispW, dispH int
		fit          string
		wantW, wantH int
	}{
		{"4K 3:2 on 1440p cover -> 1:1 width", 3840, 2558, 2560, 1440, "cover", 2560, 1706},
		{"4K 3:2 on 1080p cover -> 1:1 width", 3840, 2558, 1920, 1080, "cover", 1920, 1280},
		{"4K 3:2 on 1080p contain", 3840, 2558, 1920, 1080, "contain", 1622, 1080},
		{"4K 16:9 on 1440p cover", 3840, 2160, 2560, 1440, "cover", 2560, 1440},
		{"1080p on 1440p cover never upscales", 1920, 1080, 2560, 1440, "cover", 1920, 1080},
		{"portrait 4K on 1440p cover keeps native width", 2160, 3840, 2560, 1440, "cover", 2160, 3840},
		{"extreme ultrawide capped at hard max", 7680, 1080, 2560, 1440, "cover", 4096, 576},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h := computeBackdropVideoSize(tc.srcW, tc.srcH, tc.dispW, tc.dispH, tc.fit)
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("got %dx%d, want %dx%d", w, h, tc.wantW, tc.wantH)
			}
			if w%2 != 0 || h%2 != 0 {
				t.Fatalf("expected even dimensions, got %dx%d", w, h)
			}
		})
	}
	if w, h := displaySizeForHWND(0); w <= 0 || h <= 0 {
		t.Fatalf("displaySizeForHWND(0) returned invalid size %dx%d", w, h)
	}
}

func TestPreparePluginPathAutoDetectsV13BackdropPlugin(t *testing.T) {
	withSources(t)
	tmp := t.TempDir()
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")

	srcDir := filepath.Join(tmp, "community.wallpaper-engine")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schemaVersion": 1,
  "apiVersion": "1.3",
  "id": "community.wallpaper-engine",
  "name": "映幕 · Wallpaper Engine",
  "version": "1.1.0",
  "engines": { "cloudy": ">=1.13.0" },
  "main": "index.js",
  "activationEvents": ["onStartup"],
  "permissions": ["ui:backdrop", "fs:media.read", "ui:commands"],
  "contributes": {
    "backdrops": [{ "id": "workshop", "name": "工坊壁纸", "targets": ["home", "nowplaying"] }]
  }
}`
	indexJS := `
exports.onEnable = function(ctx) {
  ctx.subscriptions.push(cloudy.ui.registerCommand({ id: "ping", title: "测试命令" }, function() { return "ok"; }));
};
exports.onDisable = function() {};
`
	if err := os.WriteFile(filepath.Join(srcDir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "index.js"), []byte(indexJS), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := a.preparePluginPath(srcDir); err != nil {
		t.Fatalf("preparePluginPath(v1.3 backdrop dir): %v", err)
	}
	defer a.stopV12Plugins()

	var found bool
	for _, info := range a.v12Plugins.List() {
		if info.Manifest.ID == "community.wallpaper-engine" {
			found = info.Status == v12plugin.StatusEnabled
		}
	}
	if !found {
		t.Fatalf("expected community.wallpaper-engine enabled via preparePluginPath, got %+v", a.v12Plugins.List())
	}
	if len(a.v12Plugins.Commands()) == 0 {
		t.Fatal("expected registered command from auto-installed backdrop plugin")
	}
}

func TestPluginBackdropVideoFallbackAndStopClearFrame(t *testing.T) {
	poster := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 9)))
	video := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 18)))

	ent := &pluginBackdropEntry{
		spec:          v12plugin.HostBackdropSpec{Kind: "video"},
		effectiveKind: "video",
		frames:        []*ui.Bitmap{poster},
		frameDelays:   []time.Duration{0},
		frameW:        16,
		frameH:        9,
		videoFrame:    video,
		videoW:        32,
		videoH:        18,
		videoStarted:  true,
	}

	got, w, h, anim := ent.currentBitmap(time.Now(), false)
	if got != video || w != 32 || h != 18 || !anim {
		t.Fatalf("active video frame = (%p,%d,%d,%v), want video frame", got, w, h, anim)
	}

	// On decoder fallback, currentBitmap must serve the static poster rather than a stale video handle.
	ent.mu.Lock()
	ent.videoFallback = true
	ent.mu.Unlock()
	got, w, h, anim = ent.currentBitmap(time.Now(), false)
	if got != poster || w != 16 || h != 9 || anim {
		t.Fatalf("fallback frame = (%p,%d,%d,%v), want poster frame", got, w, h, anim)
	}

	// stopVideo must clear videoFrame/videoW/videoH/videoStarted even when fallback is cleared.
	ent.mu.Lock()
	ent.videoFallback = false
	ent.mu.Unlock()
	ent.stopVideo()
	if ent.videoFrame != nil || ent.videoW != 0 || ent.videoH != 0 || ent.videoStarted {
		t.Fatalf("stopVideo did not clear video state: frame=%v size=%dx%d started=%v", ent.videoFrame, ent.videoW, ent.videoH, ent.videoStarted)
	}
	got, w, h, _ = ent.currentBitmap(time.Now(), false)
	if got != poster || w != 16 || h != 9 {
		t.Fatalf("post-stop frame = (%p,%d,%d), want poster frame", got, w, h)
	}
}

func TestSharedPluginBackdropSinglePaintDuringNowPlayingTransition(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.nowPlaying = true
	m := newPluginBackdropManager(nil)
	defer m.StopAll()
	a.pluginBackdrops = m

	poster := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 9)))
	ent := &pluginBackdropEntry{
		mgr:           m,
		pluginID:      "community.wallpaper-engine",
		spec:          v12plugin.HostBackdropSpec{ID: "main", Kind: "image", Targets: []string{"home", "nowplaying"}, Opacity: 1},
		effectiveKind: "image",
		frames:        []*ui.Bitmap{poster},
		frameDelays:   []time.Duration{0},
		frameW:        16,
		frameH:        9,
	}
	m.entries = []*pluginBackdropEntry{ent}

	shared := a.sharedPluginBackdrop()
	if shared != ent {
		t.Fatalf("sharedPluginBackdrop() = %p, want %p", shared, ent)
	}

	// Render mid-transition (0 < npK < 1): shared root backdrop paints once,
	// Now Playing backdrop skips its duplicate pass.
	a.npK = 0.5
	tt := ui.NewTester(func(c *ui.Context) {
		root := ui.Box(c).Fill()
		a.paintSharedRootBackdrop(root, shared)
		a.backdrop(c, nil, ui.RGB(80, 90, 120), 1)
		if !a.pluginNowPlayingBackdrop(c, nil, ui.RGB(80, 90, 120), 1) {
			t.Error("pluginNowPlayingBackdrop should report handled when shared backdrop is active")
		}
	}, 640, 360)
	tt.Frame()
	if ent.lastPaintedNano.Load() == 0 {
		t.Fatal("shared root backdrop did not paint")
	}

	// When a separate entry overrides nowplaying, sharedPluginBackdrop must return nil.
	npOnly := &pluginBackdropEntry{
		mgr:           m,
		pluginID:      "other",
		spec:          v12plugin.HostBackdropSpec{ID: "np", Kind: "image", Targets: []string{"nowplaying"}, Opacity: 1},
		effectiveKind: "image",
		frames:        []*ui.Bitmap{poster},
		frameDelays:   []time.Duration{0},
		frameW:        16,
		frameH:        9,
	}
	m.entries = append(m.entries, npOnly)
	if a.sharedPluginBackdrop() != nil {
		t.Fatal("sharedPluginBackdrop() must return nil when home and nowplaying use different entries")
	}
}

func TestToggleEnableWallpaperPluginDoesNotDeadlockOrCallNativeHandle(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	tmp := t.TempDir()
	a.settings.path = filepath.Join(tmp, "settings.json")

	// 1. ensurePluginBackdrops picks up cached hostHWND without touching a.win / NativeHandle().
	atomic.StoreUintptr(&a.hostHWND, 0x1234)
	bdMgr := a.ensurePluginBackdrops()
	defer bdMgr.StopAll()
	bdMgr.mu.RLock()
	gotHWND := bdMgr.hostHWND
	bdMgr.mu.RUnlock()
	if gotHWND != 0x1234 {
		t.Fatalf("ensurePluginBackdrops hostHWND = 0x%x, want 0x1234", gotHWND)
	}

	// 2. Create a minimal wallpaper plugin that sets/clears a backdrop in onEnable/onDisable.
	const pluginID = "test.wallpaper.toggle"
	plugDir := filepath.Join(a.v12PluginsDir(), pluginID)
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(plugDir, "wp.png")
	writeTestPNG(t, imgPath)

	manifestBytes, err := json.Marshal(map[string]any{
		"schemaVersion":    1,
		"apiVersion":       "1.3",
		"id":               pluginID,
		"name":             "Test Wallpaper",
		"version":          "1.0.0",
		"main":             "index.js",
		"activationEvents": []string{"onStartup"},
		"permissions":      []string{v12plugin.PermUIBackdrop, v12plugin.PermFSMediaRead},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	imgPathJS, err := json.Marshal(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	indexJS := `exports.onEnable = function () {
  cloudy.ui.setBackdrop({
    id: "wp",
    targets: ["home", "nowplaying"],
    kind: "image",
    path: ` + string(imgPathJS) + `
  });
};
exports.onDisable = function () {
  cloudy.ui.clearBackdrop("wp");
};
`
	if err := os.WriteFile(filepath.Join(plugDir, "index.js"), []byte(indexJS), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Load disabled, then enable via toggleV12Plugin.
	a.settings.DisabledV12Plugins = []string{pluginID}
	mgr := a.ensureV12Manager()
	defer mgr.UnloadAll()
	if err := mgr.LoadDir(plugDir); err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	a.toggleV12Plugin(pluginID, true)
	infos := mgr.List()
	if len(infos) != 1 || infos[0].Status != v12plugin.StatusEnabled {
		t.Fatalf("expected plugin enabled, got %+v", infos)
	}
	if !a.hasPluginBackdrop("home") || !a.hasPluginBackdrop("nowplaying") {
		t.Fatal("expected home and nowplaying backdrops active after enabling")
	}
	if a.sharedPluginBackdrop() == nil {
		t.Fatal("expected sharedPluginBackdrop to be non-nil")
	}

	// 4. Disable clears both backdrops.
	a.toggleV12Plugin(pluginID, false)
	if a.hasPluginBackdrop("home") || a.hasPluginBackdrop("nowplaying") {
		t.Fatal("expected backdrops cleared after disabling")
	}

	// 5. Re-enable restores backdrops cleanly.
	a.toggleV12Plugin(pluginID, true)
	if !a.hasPluginBackdrop("home") || !a.hasPluginBackdrop("nowplaying") {
		t.Fatal("expected backdrops restored after re-enabling")
	}

	// 6. Reload keeps backdrops active cleanly.
	a.reloadV12Plugin(pluginID)
	if !a.hasPluginBackdrop("home") || !a.hasPluginBackdrop("nowplaying") {
		t.Fatal("expected backdrops active after reload")
	}

	// 7. While toggling, isV12PluginBusy is true and collectStudioPlugins keeps enabled == !disabled.
	a.v12UI.toggling = map[string]bool{pluginID: true}
	if !a.isV12PluginBusy(pluginID) {
		t.Fatal("expected isV12PluginBusy to be true")
	}
	foundBusy := false
	for _, it := range a.collectStudioPlugins() {
		if it.id == pluginID {
			foundBusy = true
			if it.enabled != !a.isV12PluginDisabled(pluginID) {
				t.Fatalf("studio item enabled=%v, want %v while busy", it.enabled, !a.isV12PluginDisabled(pluginID))
			}
		}
	}
	if !foundBusy {
		t.Fatal("plugin missing from collectStudioPlugins()")
	}
	delete(a.v12UI.toggling, pluginID)
}
