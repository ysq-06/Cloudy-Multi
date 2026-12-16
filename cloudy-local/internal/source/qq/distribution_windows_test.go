package qq

import (
	"os"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/distprofile"
)

func TestDistributionQQCookieAndBrowserProfile(t *testing.T) {
	if !distprofile.Installed() {
		t.Skip("requires installed distribution linker flag")
	}
	dev, local := t.TempDir(), t.TempDir()
	t.Setenv("APPDATA", dev)
	t.Setenv("LOCALAPPDATA", local)
	oldDir := filepath.Join(dev, "music3")
	if err := os.MkdirAll(filepath.Join(oldDir, "qq-login"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(oldDir, "qq-cookie")
	const devCookie = "uin=o1; qm_keyst=synthetic-dev"
	if err := os.WriteFile(old, []byte(devCookie), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(local, "Cloudy-Installed", "qq")
	if path, err := loginProfileDir(); err != nil || path != filepath.Join(root, "qq-login") {
		t.Fatalf("login browser profile = %q, %v", path, err)
	}
	if path, err := CookieFile(); err != nil || path != filepath.Join(root, "qq-cookie") {
		t.Fatalf("cookie path = %q, %v", path, err)
	}
	if got := LoadCookie(); got != "" {
		t.Fatal("installed profile read the seeded development cookie")
	}
	const installedCookie = "uin=o2; qm_keyst=synthetic-installed"
	if err := SaveCookie(installedCookie); err != nil {
		t.Fatal(err)
	}
	if got := LoadCookie(); got != installedCookie {
		t.Fatal("installed profile did not restore its own persisted cookie")
	}
	if err := ClearCookie(); err != nil {
		t.Fatal(err)
	}
	if got := LoadCookie(); got != "" {
		t.Fatal("installed profile did not clear its own cookie")
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != devCookie {
		t.Fatal("synthetic development cookie was modified")
	}
	t.Setenv("LOCALAPPDATA", "relative-path")
	if _, err := CookieFile(); err == nil || LoadCookie() != "" {
		t.Fatal("missing installed profile must not fall back to development")
	}
}
