//go:build !mobile

package netease

import (
	"github.com/egoist/mygo"
	"netease-music-mygo/internal/distprofile"
)

func runtimeIsDev() bool { return mygo.IsDev() }

func runtimeUserDataDir() (string, error) { return mygo.App.Path(mygo.PathUserData) }

func runtimeSessionSecrets() secretStore { return mygo.Secrets }

func runtimeInstalledSessionSecrets() secretStore { return mygo.Secrets.Service(distprofile.ID) }
