package app

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/distprofile"
)

func prepareProfile() error {
	if !distprofile.Installed() {
		return prepareIsolatedProfile()
	}
	// Set the identity before taking the single-instance lock. Do not accept
	// worktree resource or MCP-profile overrides in this build.
	mygo.App.SetName(distprofile.AppName)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	mygo.App.SetPath(mygo.PathResources, filepath.Dir(exe))
	for name, sub := range map[mygo.PathName]string{
		mygo.PathUserData: "app", mygo.PathCache: "cache", mygo.PathLogs: "logs",
	} {
		path, err := distprofile.Path(sub)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(path, 0o700); err != nil {
			return err
		}
		mygo.App.SetPath(name, path)
	}
	return nil
}

func shouldMigrateFormerProfile() bool { return !isolatedProfile && !distprofile.Installed() }
