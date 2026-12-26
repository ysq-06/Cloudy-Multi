package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV13BackdropAndMediaFSPermissionsAndCleanup(t *testing.T) {
	// 1. Without ui:backdrop or fs:media.read, calls must be rejected with permission errors.
	_, rtNoPerm := v12Plugin(t, &HostBridge{}, `
exports.tryBd = () => cloudy.ui.setBackdrop({ id: "x", targets: ["home"], kind: "shader", shaderSource: "package main\nfunc Fragment(dst vec4, pos vec2) vec4 { return vec4(1) }" });
exports.tryClear = () => cloudy.ui.clearBackdrop("x");
exports.tryScan = () => cloudy.fs.scanWorkshop("C:/");
`)
	if _, err := rtNoPerm.CallExport(context.Background(), "tryBd"); err == nil || !strings.Contains(err.Error(), PermUIBackdrop) {
		t.Fatalf("expected %s error, got %v", PermUIBackdrop, err)
	}
	if _, err := rtNoPerm.CallExport(context.Background(), "tryClear"); err == nil || !strings.Contains(err.Error(), PermUIBackdrop) {
		t.Fatalf("expected %s error on clearBackdrop, got %v", PermUIBackdrop, err)
	}
	if _, err := rtNoPerm.CallExport(context.Background(), "tryScan"); err == nil || !strings.Contains(err.Error(), PermFSMediaRead) {
		t.Fatalf("expected %s error on scanWorkshop, got %v", PermFSMediaRead, err)
	}

	// 2. With ui:backdrop, setBackdrop registers and Runtime.Close() invokes ClearPluginBackdrops.
	var setCalls, clearPluginCalls int
	var lastSpec HostBackdropSpec
	host := &HostBridge{
		Backdrop: &HostBackdrop{
			SetBackdrop: func(pluginID string, spec HostBackdropSpec) error {
				if pluginID != "sample" {
					t.Errorf("pluginID = %q, want sample", pluginID)
				}
				setCalls++
				lastSpec = spec
				return nil
			},
			ClearPluginBackdrops: func(pluginID string) {
				if pluginID == "sample" {
					clearPluginCalls++
				}
			},
		},
	}
	mgr, rt := v12Plugin(t, host, `
exports.apply = () => {
  if (!cloudy.capabilities.has("api:1.3") || !cloudy.capabilities.has("ui:backdrop")) {
    throw new Error("missing v1.3 capabilities");
  }
  const h = cloudy.ui.setBackdrop({
    id: "aurora",
    targets: ["home", "nowplaying"],
    kind: "shader",
    shaderSource: "package main\nfunc Fragment(dst vec4, pos vec2) vec4 { return vec4(1) }",
    opacity: 2.0,
    dim: 0.3,
  });
  return typeof h.dispose === "function";
};
`, PermUIBackdrop)
	if got := v12Call(t, rt, "apply"); got != true {
		t.Fatalf("apply() = %v, want true", got)
	}
	if setCalls != 1 || lastSpec.Opacity != 1.0 || lastSpec.Dim != 0.3 || lastSpec.Fit != "cover" {
		t.Fatalf("unexpected normalized spec: calls=%d spec=%+v", setCalls, lastSpec)
	}
	mgr.UnloadAll()
	if clearPluginCalls == 0 {
		t.Fatal("expected ClearPluginBackdrops on Runtime.Close()")
	}
}

func TestV13ValidateBackdropSpecAndScanWorkshop(t *testing.T) {
	allowed := t.TempDir()
	outside := t.TempDir()

	// Create valid Wallpaper Engine video item.
	itemDir := filepath.Join(allowed, "123456")
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		t.Fatal(err)
	}
	videoFile := filepath.Join(itemDir, "loop.mp4")
	previewFile := filepath.Join(itemDir, "preview.jpg")
	outsideFile := filepath.Join(outside, "evil.mp4")
	for _, f := range []string{videoFile, previewFile, outsideFile} {
		if err := os.WriteFile(f, []byte("stub"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pj := `{"title":"Rainy Street","type":"video","file":"loop.mp4","preview":"preview.jpg","tags":["Anime"]}`
	if err := os.WriteFile(filepath.Join(itemDir, "project.json"), []byte(pj), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create item attempting path traversal in project.json.
	escapeDir := filepath.Join(allowed, "999999")
	if err := os.MkdirAll(escapeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pjEsc := `{"title":"Escape","type":"video","file":"../123456/loop.mp4","preview":"../../evil.jpg"}`
	if err := os.WriteFile(filepath.Join(escapeDir, "project.json"), []byte(pjEsc), 0o644); err != nil {
		t.Fatal(err)
	}

	items, err := ScanWorkshopDir(allowed, []string{allowed})
	if err != nil {
		t.Fatalf("ScanWorkshopDir: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 workshop items, got %d: %+v", len(items), items)
	}
	var foundValid, foundEsc bool
	for _, it := range items {
		if it.ID == "123456" {
			foundValid = it.Title == "Rainy Street" && it.Type == "video" && it.FilePath != "" && it.PreviewPath != ""
		}
		if it.ID == "999999" {
			foundEsc = it.FilePath == "" && it.PreviewPath == ""
		}
	}
	if !foundValid || !foundEsc {
		t.Fatalf("unexpected workshop items: %+v", items)
	}

	// Out-of-root scan must be rejected.
	if _, err := ScanWorkshopDir(outside, []string{allowed}); err == nil {
		t.Fatal("expected ScanWorkshopDir to reject directory outside allowedRoots")
	}

	// Out-of-root video path must be rejected.
	if _, err := ValidateBackdropSpec(HostBackdropSpec{
		ID:      "v1",
		Targets: []string{"home"},
		Kind:    "video",
		Path:    outsideFile,
	}, []string{allowed}); err == nil {
		t.Fatal("expected ValidateBackdropSpec to reject video outside allowedRoots")
	}

	// Oversized shader must be rejected.
	if _, err := ValidateBackdropSpec(HostBackdropSpec{
		ID:           "s1",
		Targets:      []string{"nowplaying"},
		Kind:         "shader",
		ShaderSource: strings.Repeat("a", maxBackdropShaderBytes+1),
	}, nil); err == nil {
		t.Fatal("expected ValidateBackdropSpec to reject oversized shaderSource")
	}

	// Valid video spec normalizes cleanly.
	spec, err := ValidateBackdropSpec(HostBackdropSpec{
		ID:          "v-ok",
		Targets:     []string{"home", "nowplaying"},
		Kind:        "video",
		Path:        videoFile,
		PreviewPath: previewFile,
		FPS:         120,
	}, []string{allowed})
	if err != nil {
		t.Fatalf("expected valid video spec, got %v", err)
	}
	if spec.FPS != 120 || spec.Fit != "cover" || spec.Opacity != 0.85 || spec.Dim != 0.2 {
		t.Fatalf("unexpected normalized video spec: %+v", spec)
	}

	for requested, want := range map[int]int{-1: 1, 0: 24, 1: 1, 24: 24, 48: 48, 60: 60, 90: 90, 120: 120, 144: 120} {
		input := spec
		input.FPS = requested
		got, err := ValidateBackdropSpec(input, []string{allowed})
		if err != nil || got.FPS != want {
			t.Fatalf("plugin fps %d: got %d, want %d (err=%v)", requested, got.FPS, want, err)
		}
	}

	// Manifest validation accepts valid v1.3 backdrop contribution and rejects invalid targets.
	m := Manifest{
		SchemaVersion: 1,
		APIVersion:    "1.3",
		ID:            "wp.test",
		Name:          "WP Test",
		Version:       "1.0.0",
		Main:          "index.js",
		Permissions:   []string{PermUIBackdrop, PermFSMediaRead},
		Contributes: Contributions{
			Backdrops: []BackdropContribution{{ID: "wp", Name: "Wall", Targets: []string{"home", "nowplaying"}}},
		},
	}
	if err := ValidateManifest(m); err != nil {
		t.Fatalf("valid v1.3 manifest rejected: %v", err)
	}
	m.Contributes.Backdrops[0].Targets = []string{"sidebar"}
	if err := ValidateManifest(m); err == nil {
		t.Fatal("expected invalid backdrop target to be rejected")
	}
}

func TestV13WallpaperEngineExamplePluginLifecycle(t *testing.T) {
	workshop := t.TempDir()

	// Item 1001: Video wallpaper.
	dir1 := filepath.Join(workshop, "1001")
	if err := os.MkdirAll(dir1, 0o755); err != nil {
		t.Fatal(err)
	}
	loopMP4 := filepath.Join(dir1, "loop.mp4")
	prevJPG := filepath.Join(dir1, "preview.jpg")
	if err := os.WriteFile(loopMP4, []byte("mp4-stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prevJPG, []byte("jpg-stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir1, "project.json"), []byte(`{"title":"Neon City","type":"video","file":"loop.mp4","preview":"preview.jpg"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Item 1002: Valid PKGV Scene wallpaper (PKGV0018 after 4-byte length prefix).
	dir2 := filepath.Join(workshop, "1002")
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatal(err)
	}
	scenePkg := filepath.Join(dir2, "scene.pkg")
	prevGIF := filepath.Join(dir2, "preview.gif")
	if err := os.WriteFile(scenePkg, []byte("\x08\x00\x00\x00PKGV0018extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prevGIF, []byte("GIF89a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, "project.json"), []byte(`{"title":"Cloudy Sky","type":"scene","file":"scene.pkg","preview":"preview.gif"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Item 1003: Invalid non-PKGV .pkg file.
	dir3 := filepath.Join(workshop, "1003")
	if err := os.MkdirAll(dir3, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir3, "scene.pkg"), []byte("NOPE_NOT_A_PKGV_HEADER"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir3, "project.json"), []byte(`{"title":"Fake Pkg","type":"scene","file":"scene.pkg"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Verify PKGV signature check directly via ScanWorkshopDir.
	scanned, err := ScanWorkshopDir(workshop, []string{workshop})
	if err != nil {
		t.Fatalf("ScanWorkshopDir: %v", err)
	}
	var got1002, got1003 bool
	for _, it := range scanned {
		if it.ID == "1002" {
			got1002 = it.HasScenePkg && strings.HasSuffix(it.ScenePkgPath, "scene.pkg")
		}
		if it.ID == "1003" {
			got1003 = !it.HasScenePkg && it.ScenePkgPath == ""
		}
	}
	if !got1002 || !got1003 {
		t.Fatalf("PKGV detection mismatch: %+v", scanned)
	}

	// Verify ScanLocalMedia handles single files, plain folders, skips project.json dirs, and enforces roots.
	localRoot := t.TempDir()
	singleMP4 := filepath.Join(localRoot, "rain.mp4")
	subDir := filepath.Join(localRoot, "pack")
	wsDir := filepath.Join(localRoot, "ws-item")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(singleMP4, []byte("mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "sunset.bmp"), []byte("bmp"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "ignore.txt"), []byte("txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "project.json"), []byte(`{"title":"WS","type":"video","file":"ws.mp4"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "ws.mp4"), []byte("mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	one, err := ScanLocalMedia(singleMP4, []string{singleMP4})
	if err != nil || len(one) != 1 || one[0].Type != "video" || one[0].Title != "rain" {
		t.Fatalf("single file ScanLocalMedia = (%+v, %v)", one, err)
	}
	allLocal, err := ScanLocalMedia(localRoot, []string{localRoot})
	if err != nil || len(allLocal) != 2 {
		t.Fatalf("folder ScanLocalMedia expected 2 standalone items (skipping ws-item), got (%+v, %v)", allLocal, err)
	}
	if _, err := ScanLocalMedia(localRoot, []string{workshop}); err == nil {
		t.Fatal("expected ScanLocalMedia outside allowedRoots to fail")
	}

	var (
		lastSpec         HostBackdropSpec
		setCount         int
		clearCount       int
		clearPluginCount int
		toasts           []string
	)
	host := &HostBridge{
		Backdrop: &HostBackdrop{
			SetBackdrop: func(pluginID string, spec HostBackdropSpec) error {
				setCount++
				lastSpec = spec
				return nil
			},
			ClearBackdrop: func(pluginID, id string) {
				clearCount++
			},
			ClearPluginBackdrops: func(pluginID string) {
				clearPluginCount++
			},
		},
		MediaFS: &HostMediaFS{
			AllowedRoots: func(pluginID string) []string {
				return []string{workshop}
			},
		},
		UI: &HostUI{
			Toast: func(msg string) {
				toasts = append(toasts, msg)
			},
		},
	}

	mgr := NewManager(ManagerConfig{
		Host:    host,
		DataDir: t.TempDir(),
		Configs: map[string]map[string]any{
			"example.wallpaper-engine-backdrop": {
				"workshopDir": workshop,
				"target":      "both",
			},
		},
	})
	pluginDir := filepath.Join("..", "..", "plugins", "examples", "wallpaper-engine-backdrop")
	if err := mgr.LoadDir(pluginDir); err != nil {
		t.Fatalf("LoadDir example plugin: %v", err)
	}

	// Startup should index and apply item 1001 (video).
	if setCount == 0 || lastSpec.Kind != "video" || !strings.HasSuffix(lastSpec.Path, "loop.mp4") || !strings.HasSuffix(lastSpec.PreviewPath, "preview.jpg") {
		t.Fatalf("expected startup video backdrop for 1001, got count=%d spec=%+v toasts=%v", setCount, lastSpec, toasts)
	}

	// Executing :next should switch to item 1002 (scene preview fallback).
	if err := mgr.RunCommand(context.Background(), "example.wallpaper-engine-backdrop:next"); err != nil {
		t.Fatalf("RunCommand next: %v", err)
	}
	if lastSpec.Kind != "image" || !strings.HasSuffix(lastSpec.Path, "preview.gif") {
		t.Fatalf("expected scene preview fallback image for 1002, got spec=%+v", lastSpec)
	}

	// Executing :clear should clear the backdrop.
	beforeClear := clearCount
	if err := mgr.RunCommand(context.Background(), "example.wallpaper-engine-backdrop:clear"); err != nil {
		t.Fatalf("RunCommand clear: %v", err)
	}
	if clearCount <= beforeClear {
		t.Fatalf("expected ClearBackdrop call on :clear command (before=%d after=%d)", beforeClear, clearCount)
	}

	mgr.UnloadAll()
	if clearPluginCount == 0 {
		t.Fatal("expected ClearPluginBackdrops on UnloadAll")
	}
}
