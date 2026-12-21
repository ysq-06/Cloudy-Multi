package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveFFmpegPathPriority(t *testing.T) {
	tmp := t.TempDir()
	exeName := "ffmpeg"
	if runtime.GOOS == "windows" {
		exeName = "ffmpeg.exe"
	}

	// Isolate settings path into tmp so v12PluginsDir() resolves to tmp/v12-plugins.
	a := &app{settings: defaultSettings()}
	a.settings.path = filepath.Join(tmp, "settings.json")

	// Mock executablePath to tmp/bin/Cloudy-Multi.exe.
	origExe := executablePath
	origLook := lookPathFFmpeg
	t.Cleanup(func() {
		executablePath = origExe
		lookPathFFmpeg = origLook
	})
	fakeExe := filepath.Join(tmp, "appbin", "Cloudy-Multi.exe")
	_ = os.MkdirAll(filepath.Dir(fakeExe), 0o755)
	_ = os.WriteFile(fakeExe, []byte("exe"), 0o644)
	executablePath = func() (string, error) { return fakeExe, nil }

	pathFallback := filepath.Join(tmp, "sys", exeName)
	lookPathFFmpeg = func(string) (string, error) { return pathFallback, nil }

	// 1. Nothing in plugin or exe dir -> falls back to PATH.
	if got := a.resolveFFmpegPath(); got != pathFallback {
		t.Fatalf("step 1: got %q, want %q", got, pathFallback)
	}

	// 2. Exe dir ffmpeg beats PATH.
	exeFF := filepath.Join(filepath.Dir(fakeExe), exeName)
	_ = os.WriteFile(exeFF, []byte("exe-ff"), 0o644)
	if got := a.resolveFFmpegPath(); got != exeFF {
		t.Fatalf("step 2: got %q, want %q", got, exeFF)
	}

	// 3. Enabled companion plugin ffmpeg beats exe dir.
	plugDir := filepath.Join(a.v12PluginsDir(), "cloudy.media.ffmpeg")
	_ = os.MkdirAll(filepath.Join(plugDir, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(plugDir, "manifest.json"), []byte(`{"id":"cloudy.media.ffmpeg"}`), 0o644)
	plugFF := filepath.Join(plugDir, "bin", exeName)
	_ = os.WriteFile(plugFF, []byte("plug-ff"), 0o644)
	if got := a.resolveFFmpegPath(); got != plugFF {
		t.Fatalf("step 3: got %q, want %q", got, plugFF)
	}

	// 4. Disabled companion plugin is skipped -> falls back to exe dir.
	a.settings.DisabledV12Plugins = []string{"cloudy.media.ffmpeg"}
	if got := a.resolveFFmpegPath(); got != exeFF {
		t.Fatalf("step 4: got %q, want %q", got, exeFF)
	}
}
