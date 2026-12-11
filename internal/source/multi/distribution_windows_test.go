package multi

import (
	"os"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/distprofile"
	"netease-music-mygo/internal/source/qq"
)

func TestDistributionBridgeQQCredentialSelection(t *testing.T) {
	dev := t.TempDir()
	t.Setenv("APPDATA", dev)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	const devEnv = "uin=o1; qm_keyst=synthetic-env"
	const devFile = "uin=o2; qm_keyst=synthetic-dev-file"
	const own = "uin=o3; qm_keyst=synthetic-installed"
	t.Setenv("MUSIC3_QQ_COOKIE", devEnv)
	dir := filepath.Join(dev, "music3")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "qq-cookie"), []byte(devFile), 0o600); err != nil {
		t.Fatal(err)
	}
	initial, saved := devEnv, devEnv
	if distprofile.Installed() {
		initial, saved = "", own
	}
	if got := Default().providers[1].(*qq.Client).Cookie; got != initial {
		t.Fatal("fresh bridge did not use credentials from its selected profile")
	}
	if err := qq.SaveCookie(own); err != nil {
		t.Fatal(err)
	}
	if got := Default().providers[1].(*qq.Client).Cookie; got != saved {
		t.Fatal("new bridge did not honor profile-specific persisted login or env priority")
	}
}
