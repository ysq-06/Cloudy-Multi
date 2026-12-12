//go:build mobile

package netease

import (
	"os"
	"path/filepath"
)

func runtimeIsDev() bool { return true }

func runtimeUserDataDir() (string, error) {
	if dir := os.Getenv("CLOUDY_DATA_DIR"); dir != "" {
		return dir, nil
	}
	return filepath.Join(os.TempDir(), "cloudy-mobile"), nil
}

func runtimeSessionSecrets() secretStore { return nil }

func runtimeInstalledSessionSecrets() secretStore { return nil }
