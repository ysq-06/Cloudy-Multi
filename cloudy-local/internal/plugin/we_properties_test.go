package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeriveSceneMutePropertiesOn3397124719(t *testing.T) {
	pj := `D:\Steam\steamapps\workshop\content\431960\3397124719\project.json`
	if _, err := os.Stat(pj); err != nil {
		t.Skip("local workshop 3397124719 not present")
	}
	props := DeriveSceneMutePropertiesFromFile(pj)
	if props["volume"] != 0 {
		t.Fatalf("expected volume=0, got %+v", props)
	}
	if props["bgm"] != 0 {
		t.Fatalf("expected bgm=0 (壁纸音乐BGM音量), got %+v", props)
	}
	// Audio-reactive visualizer toggle (newproperty8 = 右侧音频轨迹开关) MUST NOT be muted.
	if _, muted := props["newproperty8"]; muted {
		t.Fatalf("visual-only audio property newproperty8 was wrongly muted: %+v", props)
	}
	t.Logf("3397124719 derived mute properties: %+v", props)
}

func TestScanWorkshopDirMineradioRules(t *testing.T) {
	root := t.TempDir()

	// 1. BOM-prefixed project.json with fallback cover.png and scene.pak.
	d1 := filepath.Join(root, "nested", "myscene")
	if err := os.MkdirAll(d1, 0o755); err != nil {
		t.Fatal(err)
	}
	bomJSON := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"title":"BOM Scene","type":"Scene","workshopurl":"https://steamcommunity.com/sharedfiles/filedetails/?id=99887766"}`)...)
	_ = os.WriteFile(filepath.Join(d1, "project.json"), bomJSON, 0o644)
	_ = os.WriteFile(filepath.Join(d1, "cover.png"), []byte("png"), 0o644)
	_ = os.WriteFile(filepath.Join(d1, "scene.pak"), append([]byte("PKGV0023"), make([]byte, 16)...), 0o644)

	// 2. Empty/broken project with no media, no preview, no scene package (must be skipped).
	d2 := filepath.Join(root, "broken")
	_ = os.MkdirAll(d2, 0o755)
	_ = os.WriteFile(filepath.Join(d2, "project.json"), []byte(`{"title":"Broken","type":"scene"}`), 0o644)

	items, err := ScanWorkshopDir(root, []string{root})
	if err != nil {
		t.Fatalf("ScanWorkshopDir: %v", err)
	}
	var gotValid, gotBroken bool
	for _, it := range items {
		if it.ID == "99887766" {
			gotValid = it.HasScenePkg && filepath.Base(it.PreviewPath) == "cover.png" && filepath.Base(it.ScenePkgPath) == "scene.pak"
		}
		if it.ID == "broken" {
			gotBroken = !it.HasScenePkg && it.FilePath == "" && it.PreviewPath == ""
		}
	}
	if !gotValid || !gotBroken {
		t.Fatalf("unexpected scanned items: %+v", items)
	}
}

func TestCommunityWallpaperEngineImageAndVideoOnly(t *testing.T) {
	workshop := t.TempDir()

	// 1. Direct MP4 video wallpaper (should be detected).
	vidDir := filepath.Join(workshop, "2001")
	_ = os.MkdirAll(vidDir, 0o755)
	_ = os.WriteFile(filepath.Join(vidDir, "loop.m4v"), []byte("m4v"), 0o644)
	_ = os.WriteFile(filepath.Join(vidDir, "preview.jpg"), []byte("jpg"), 0o644)
	_ = os.WriteFile(filepath.Join(vidDir, "project.json"), []byte(`{"title":"Dynamic M4V","type":"Video","file":"loop.m4v","preview":"preview.jpg"}`), 0o644)

	// 2. Direct GIF wallpaper (should be detected as animated image).
	gifDir := filepath.Join(workshop, "2002")
	_ = os.MkdirAll(gifDir, 0o755)
	_ = os.WriteFile(filepath.Join(gifDir, "anim.gif"), []byte("GIF89a"), 0o644)
	_ = os.WriteFile(filepath.Join(gifDir, "project.json"), []byte(`{"title":"Loop GIF","type":"gif","file":"anim.gif"}`), 0o644)

	// 3. Direct PNG image wallpaper (should be detected).
	imgDir := filepath.Join(workshop, "2003")
	_ = os.MkdirAll(imgDir, 0o755)
	_ = os.WriteFile(filepath.Join(imgDir, "bg.png"), []byte("png"), 0o644)
	_ = os.WriteFile(filepath.Join(imgDir, "project.json"), []byte(`{"title":"Static PNG","type":"image","file":"bg.png"}`), 0o644)

	// 4. Scene wallpaper with valid PKGV (must be skipped by community.wallpaper-engine).
	sceneDir := filepath.Join(workshop, "2004")
	_ = os.MkdirAll(sceneDir, 0o755)
	_ = os.WriteFile(filepath.Join(sceneDir, "scene.pkg"), []byte("PKGV0023extra"), 0o644)
	_ = os.WriteFile(filepath.Join(sceneDir, "preview.gif"), []byte("GIF89a"), 0o644)
	_ = os.WriteFile(filepath.Join(sceneDir, "project.json"), []byte(`{"title":"Ignored Scene","type":"Scene","file":"scene.json","preview":"preview.gif"}`), 0o644)

	// 5. Web wallpaper (must be skipped).
	webDir := filepath.Join(workshop, "2005")
	_ = os.MkdirAll(webDir, 0o755)
	_ = os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html></html>"), 0o644)
	_ = os.WriteFile(filepath.Join(webDir, "project.json"), []byte(`{"title":"Ignored Web","type":"web","file":"index.html"}`), 0o644)

	// Verify DirectMediaKind helper matches plugin rules.
	scanned, err := ScanWorkshopDir(workshop, []string{workshop})
	if err != nil {
		t.Fatalf("ScanWorkshopDir: %v", err)
	}
	kinds := map[string]string{}
	for _, it := range scanned {
		kinds[it.ID] = it.DirectMediaKind()
	}
	if kinds["2001"] != "video" || kinds["2002"] != "image" || kinds["2003"] != "image" || kinds["2004"] != "" || kinds["2005"] != "" {
		t.Fatalf("unexpected DirectMediaKind map: %+v", kinds)
	}

	var applied []HostBackdropSpec
	var toasts []string
	host := &HostBridge{
		Backdrop: &HostBackdrop{
			SetBackdrop: func(pluginID string, spec HostBackdropSpec) error {
				applied = append(applied, spec)
				return nil
			},
			ClearBackdrop:        func(string, string) {},
			ClearPluginBackdrops: func(string) {},
		},
		MediaFS: &HostMediaFS{
			AllowedRoots: func(string) []string { return []string{workshop} },
		},
		UI: &HostUI{
			Toast: func(msg string) { toasts = append(toasts, msg) },
		},
	}

	mgr := NewManager(ManagerConfig{
		Host:    host,
		DataDir: t.TempDir(),
		Configs: map[string]map[string]any{
			"community.wallpaper-engine": {
				"workshopDir": workshop,
				"target":      "both",
				"filter":      "all",
			},
		},
	})
	pluginDir := filepath.Join("..", "..", "plugins", "bundled", "community.wallpaper-engine")
	if err := mgr.LoadDir(pluginDir); err != nil {
		t.Fatalf("LoadDir community.wallpaper-engine: %v", err)
	}
	defer mgr.UnloadAll()

	// Startup picks 2001 (video m4v).
	if len(applied) == 0 || applied[len(applied)-1].Kind != "video" || filepath.Base(applied[len(applied)-1].Path) != "loop.m4v" {
		t.Fatalf("expected startup video loop.m4v, got %+v toasts=%v", applied, toasts)
	}
	// Next -> 2002 (gif as animated image).
	if err := mgr.RunCommand(t.Context(), "community.wallpaper-engine:next"); err != nil {
		t.Fatalf("next to 2002: %v", err)
	}
	if applied[len(applied)-1].Kind != "image" || filepath.Base(applied[len(applied)-1].Path) != "anim.gif" {
		t.Fatalf("expected 2002 anim.gif as image, got %+v", applied[len(applied)-1])
	}
	// Next -> 2003 (png image).
	if err := mgr.RunCommand(t.Context(), "community.wallpaper-engine:next"); err != nil {
		t.Fatalf("next to 2003: %v", err)
	}
	if applied[len(applied)-1].Kind != "image" || filepath.Base(applied[len(applied)-1].Path) != "bg.png" {
		t.Fatalf("expected 2003 bg.png as image, got %+v", applied[len(applied)-1])
	}
	// Next -> wraps back to 2001, skipping 2004 (scene) and 2005 (web).
	if err := mgr.RunCommand(t.Context(), "community.wallpaper-engine:next"); err != nil {
		t.Fatalf("next wrap to 2001: %v", err)
	}
	if applied[len(applied)-1].Kind != "video" || filepath.Base(applied[len(applied)-1].Path) != "loop.m4v" {
		t.Fatalf("expected wrap back to 2001 loop.m4v (skipping scene & web), got %+v", applied[len(applied)-1])
	}
	// The shipping JS used to clamp high rates to 30 even on a 120 Hz host.
	if got := applied[0].VideoFPS(); got != 60 {
		t.Fatalf("startup video cap = %d, want 60", got)
	}
	for _, tc := range []struct{ input, want int }{{30, 30}, {48, 48}, {60, 60}, {90, 90}, {120, 120}, {144, 120}, {1, 1}} {
		before := len(applied)
		mgr.SetPluginConfig("community.wallpaper-engine", map[string]any{"fps": tc.input})
		if len(applied) == before || applied[len(applied)-1].VideoFPS() != tc.want {
			t.Fatalf("setting %d fps: got %+v, want %d", tc.input, applied[len(applied)-1], tc.want)
		}
	}
}
