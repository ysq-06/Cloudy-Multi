package plugin

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallLocalPackageAllowsCodecBinaryOver8MiB(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "cloudy.media.ffmpeg-1.0.0-win-x64.zip")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	add("manifest.json", []byte(`{
		"schemaVersion": 1,
		"apiVersion": "1.3",
		"id": "cloudy.media.ffmpeg",
		"name": "FFmpeg 精简解码组件",
		"version": "1.0.0",
		"engines": { "cloudy": ">=1.13.0" },
		"main": "index.js",
		"permissions": ["ui:commands", "ui:notify"]
	}`))
	add("index.js", []byte(`exports.onEnable = function(){}; exports.onDisable = function(){};`))
	// 10 MiB dummy binary: exceeds remote 8 MiB single-file limit, allowed for local codec packs.
	add("bin/ffmpeg.exe", make([]byte, 10<<20))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(tmp, "plugins")
	dataDir := filepath.Join(tmp, "data")
	m, err := InstallLocalPackage(zipPath, LocalInstallOptions{
		TargetRoot:  target,
		DataDir:     dataDir,
		HostVersion: CurrentHostVersion,
	})
	if err != nil {
		t.Fatalf("InstallLocalPackage failed: %v", err)
	}
	if m.ID != "cloudy.media.ffmpeg" {
		t.Fatalf("got id %q, want cloudy.media.ffmpeg", m.ID)
	}
	st, err := os.Stat(filepath.Join(target, "cloudy.media.ffmpeg", "bin", "ffmpeg.exe"))
	if err != nil {
		t.Fatalf("expected installed bin/ffmpeg.exe: %v", err)
	}
	if st.Size() != 10<<20 {
		t.Fatalf("installed binary size = %d, want %d", st.Size(), 10<<20)
	}
}
