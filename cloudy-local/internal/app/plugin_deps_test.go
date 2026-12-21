package app

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	v12plugin "netease-music-mygo/internal/plugin"
)

func writeTestPluginZip(t *testing.T, zipPath, manifestJSON, indexJS string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip %s: %v", zipPath, err)
	}
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{"manifest.json": manifestJSON, "index.js": indexJS} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("file close: %v", err)
	}
}

func TestPluginRequiredDependencies(t *testing.T) {
	weLegacy := v12plugin.Manifest{ID: "community.wallpaper-engine"}
	got := pluginRequiredDependencies(weLegacy)
	if len(got) != 1 || got[0] != ffmpegCompanionPluginID {
		t.Fatalf("expected legacy wallpaper plugin to require %s, got %v", ffmpegCompanionPluginID, got)
	}

	explicit := v12plugin.Manifest{
		ID:           "example.custom",
		Dependencies: []string{"cloudy.media.ffmpeg", "cloudy.media.ffmpeg", "example.custom", "example.helper"},
	}
	got2 := pluginRequiredDependencies(explicit)
	if len(got2) != 2 || got2[0] != "cloudy.media.ffmpeg" || got2[1] != "example.helper" {
		t.Fatalf("unexpected deduped deps: %v", got2)
	}
}

func TestEnsureV12DependenciesInstallsSiblingFFmpegZip(t *testing.T) {
	withSources(t)
	tmp := t.TempDir()
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")
	mgr := a.ensureV12Manager()
	t.Cleanup(a.stopV12Plugins)

	dlDir := filepath.Join(tmp, "downloads")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mainZip := filepath.Join(dlDir, "community.wallpaper-engine-1.3.0.zip")
	ffmpegZip := filepath.Join(dlDir, "cloudy.media.ffmpeg-1.0.0-win-x64.zip")

	writeTestPluginZip(t, mainZip, `{
		"schemaVersion": 1,
		"apiVersion": "1.3",
		"id": "community.wallpaper-engine",
		"name": "映幕 · Wallpaper Engine",
		"version": "1.3.0",
		"author": "ysq-06",
		"main": "index.js",
		"activationEvents": ["onStartup"],
		"permissions": ["ui:backdrop"]
	}`, "export default { activate() {} };\n")

	writeTestPluginZip(t, ffmpegZip, `{
		"schemaVersion": 1,
		"apiVersion": "1.3",
		"id": "cloudy.media.ffmpeg",
		"name": "FFmpeg 精简解码组件",
		"version": "1.0.0",
		"author": "ysq-06",
		"main": "index.js",
		"activationEvents": ["onStartup"],
		"permissions": ["ui:commands"]
	}`, "export default { activate() {} };\n")

	m, err := v12plugin.InstallLocalPackage(mainZip, v12plugin.LocalInstallOptions{
		TargetRoot:  a.v12PluginsDir(),
		DataDir:     a.v12PluginDataDir(),
		HostVersion: v12plugin.CurrentHostVersion,
	})
	if err != nil {
		t.Fatalf("install main plugin: %v", err)
	}
	note, enableIDs := a.ensureV12Dependencies(context.Background(), mgr, m, mainZip)
	if !v12PluginInstalledOnDisk(a.v12PluginsDir(), ffmpegCompanionPluginID) {
		t.Fatalf("expected %s to be auto-installed into %s", ffmpegCompanionPluginID, a.v12PluginsDir())
	}
	if len(enableIDs) != 1 || enableIDs[0] != ffmpegCompanionPluginID {
		t.Fatalf("expected enableIDs=[%s], got %v", ffmpegCompanionPluginID, enableIDs)
	}
	if !strings.Contains(note, "FFmpeg") {
		t.Fatalf("expected toast note to mention FFmpeg, got %q", note)
	}
}
