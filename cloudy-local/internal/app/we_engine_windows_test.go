//go:build windows

package app

import (
	"os"
	"strings"
	"testing"
)

func TestDiscoverAndVerifyWallpaperEngineExe(t *testing.T) {
	ws := `D:\Steam\steamapps\workshop\content\431960\3397124719\scene.pkg`
	if _, err := os.Stat(ws); err != nil {
		t.Skip("local workshop 3397124719 not present")
	}
	exe := discoverWallpaperEngineExe(ws)
	if exe == "" {
		t.Fatalf("discoverWallpaperEngineExe returned empty (expected verified wallpaper64.exe/wallpaper32.exe)")
	}
	low := strings.ToLower(exe)
	if !strings.HasSuffix(low, "wallpaper64.exe") && !strings.HasSuffix(low, "wallpaper32.exe") {
		t.Fatalf("unexpected executable: %s", exe)
	}
	t.Logf("verified Wallpaper Engine executable: %s", exe)
}
