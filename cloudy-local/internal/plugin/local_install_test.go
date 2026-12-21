package plugin

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func createTestZip(t *testing.T, zipPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDetectAndInstallLocalManifestPackages(t *testing.T) {
	manifestJSON := `{
  "schemaVersion": 1,
  "apiVersion": "1.3",
  "id": "community.wallpaper-engine",
  "name": "映幕 · Wallpaper Engine",
  "version": "1.1.0",
  "engines": { "cloudy": ">=1.13.0" },
  "main": "index.js",
  "permissions": ["ui:backdrop", "fs:media.read"],
  "contributes": {
    "backdrops": [{ "id": "workshop", "name": "工坊壁纸", "targets": ["home", "nowplaying"] }]
  }
}`
	indexJS := `exports.onEnable = function() {}; exports.onDisable = function() {};`

	// 1. Directory containing manifest.json (API v1.3 backdrop plugin).
	srcDir := filepath.Join(t.TempDir(), "community.wallpaper-engine")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "manifest.json"), []byte(manifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "index.js"), []byte(indexJS), 0o644); err != nil {
		t.Fatal(err)
	}
	ok, err := DetectLocalManifest(srcDir)
	if err != nil || !ok {
		t.Fatalf("DetectLocalManifest(dir) = (%v, %v), want (true, nil)", ok, err)
	}

	targetRoot := t.TempDir()
	dataDir := t.TempDir()
	m, err := InstallLocalPackage(srcDir, LocalInstallOptions{
		TargetRoot:  targetRoot,
		DataDir:     dataDir,
		HostVersion: CurrentHostVersion,
	})
	if err != nil || m.ID != "community.wallpaper-engine" || m.APIVersion != "1.3" {
		t.Fatalf("InstallLocalPackage(dir) = (%+v, %v)", m, err)
	}
	if !fileExistsRegular(filepath.Join(targetRoot, "community.wallpaper-engine", "manifest.json")) {
		t.Fatal("installed manifest.json missing")
	}

	// 2. Flat ZIP archive with manifest.json.
	flatZip := filepath.Join(t.TempDir(), "flat.zip")
	createTestZip(t, flatZip, map[string]string{
		"manifest.json": manifestJSON,
		"index.js":      indexJS,
	})
	if ok, err := DetectLocalManifest(flatZip); err != nil || !ok {
		t.Fatalf("DetectLocalManifest(flatZip) = (%v, %v), want (true, nil)", ok, err)
	}
	if _, err := InstallLocalPackage(flatZip, LocalInstallOptions{TargetRoot: t.TempDir(), DataDir: t.TempDir()}); err != nil {
		t.Fatalf("InstallLocalPackage(flatZip): %v", err)
	}

	// 3. Nested single-folder ZIP archive with manifest.json.
	nestedZip := filepath.Join(t.TempDir(), "nested.zip")
	createTestZip(t, nestedZip, map[string]string{
		"community.wallpaper-engine/manifest.json": manifestJSON,
		"community.wallpaper-engine/index.js":      indexJS,
	})
	if ok, err := DetectLocalManifest(nestedZip); err != nil || !ok {
		t.Fatalf("DetectLocalManifest(nestedZip) = (%v, %v), want (true, nil)", ok, err)
	}
	if _, err := InstallLocalPackage(nestedZip, LocalInstallOptions{TargetRoot: t.TempDir(), DataDir: t.TempDir()}); err != nil {
		t.Fatalf("InstallLocalPackage(nestedZip): %v", err)
	}

	// 4. Upstream plugin.json-only folder & zip return false.
	upstreamDir := filepath.Join(t.TempDir(), "qq")
	if err := os.MkdirAll(upstreamDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(upstreamDir, "plugin.json"), []byte(`{"id":"qq","name":"QQ"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := DetectLocalManifest(upstreamDir); err != nil || ok {
		t.Fatalf("DetectLocalManifest(upstreamDir) = (%v, %v), want (false, nil)", ok, err)
	}
	upstreamZip := filepath.Join(t.TempDir(), "qq.zip")
	createTestZip(t, upstreamZip, map[string]string{
		"plugin.json": `{"id":"qq","name":"QQ"}`,
		"index.js":    `export async function search() { return {}; }`,
	})
	if ok, err := DetectLocalManifest(upstreamZip); err != nil || ok {
		t.Fatalf("DetectLocalManifest(upstreamZip) = (%v, %v), want (false, nil)", ok, err)
	}

	// 5. ZIP with path traversal is rejected and preserves existing installation.
	badZip := filepath.Join(t.TempDir(), "bad.zip")
	createTestZip(t, badZip, map[string]string{
		"manifest.json": manifestJSON,
		"../evil.js":    "evil",
	})
	if _, err := InstallLocalPackage(badZip, LocalInstallOptions{TargetRoot: targetRoot, DataDir: dataDir}); err == nil {
		t.Fatal("expected traversal zip to be rejected")
	}
	if !fileExistsRegular(filepath.Join(targetRoot, "community.wallpaper-engine", "manifest.json")) {
		t.Fatal("existing install must be preserved after rejected zip")
	}

	// 6. Incompatible engines.cloudy is rejected.
	incompatZip := filepath.Join(t.TempDir(), "incompat.zip")
	createTestZip(t, incompatZip, map[string]string{
		"manifest.json": `{"schemaVersion":1,"apiVersion":"1.3","id":"community.future","name":"Future","version":"1.0.0","engines":{"cloudy":">=9.0.0"},"main":"index.js"}`,
		"index.js":      indexJS,
	})
	if _, err := InstallLocalPackage(incompatZip, LocalInstallOptions{TargetRoot: targetRoot, HostVersion: CurrentHostVersion}); err == nil {
		t.Fatal("expected incompatible host version to be rejected")
	}
}
