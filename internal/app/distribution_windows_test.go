package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"netease-music-mygo/internal/distprofile"
)

func TestDistributionAppProfile(t *testing.T) {
	if !distprofile.Installed() {
		t.Skip("requires installed distribution linker flag")
	}
	local, dev := t.TempDir(), t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("APPDATA", dev)
	t.Setenv("CLOUDY_RESOURCES", dev)
	t.Setenv("CLOUDY_MCP_PROFILE", dev) // would error without a session ID
	t.Setenv("CLOUDY_MCP_SESSION", "")
	t.Setenv("CLOUDY_AUTOMATION_SOCKET", filepath.Join(dev, "development.sock"))
	oldApp := mygo.App
	mygo.App = &mygo.Application{}
	t.Cleanup(func() { mygo.App = oldApp })
	if err := prepareProfile(); err != nil {
		t.Fatal(err)
	}
	if isolatedProfile || shouldMigrateFormerProfile() {
		t.Fatal("installed profile must keep login enabled and skip former profiles")
	}
	if mygo.App.Name() != "Cloudy Multi" || appProgID() != "cloudy.multi.installed" {
		t.Fatal("installed app identity overlaps the development app")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[mygo.PathName]string{
		mygo.PathUserData:  filepath.Join(local, "Cloudy-Installed", "app"),
		mygo.PathCache:     filepath.Join(local, "Cloudy-Installed", "cache"),
		mygo.PathLogs:      filepath.Join(local, "Cloudy-Installed", "logs"),
		mygo.PathResources: filepath.Dir(exe),
	} {
		if path, err := mygo.App.Path(name); path != want || err != nil {
			t.Fatalf("%s path = %q, %v; want %q", name, path, err, want)
		}
	}
	if sock, err := automationSocket(); err != nil || filepath.Base(sock) != "cloudy-multi-installed.sock" {
		t.Fatalf("installed automation socket = %q, %v", sock, err)
	}
	a := &app{}
	a.useUpdater()
	if a.updates {
		t.Fatal("upstream updater was enabled for the installed build")
	}
	// Even explicit entry points must not fetch or install upstream builds.
	a.settings.UpdateChecks = true
	a.update.up = &mygo.Update{}
	a.startCheck(false)
	a.autoCheckUpdates()
	a.installUpdate()
	if a.update.checking || a.update.downloading || a.update.open {
		t.Fatal("upstream updater started for the installed build")
	}
}
