// Package distprofile identifies the separately distributed Windows Cloudy Multi build.
package distprofile

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// mode is set by the Windows handoff build with -X; an ordinary build stays unchanged.
var mode string

const (
	AppName = "Cloudy Multi"
	ID      = "cloudy.multi.installed"
)

// Installed reports whether to use the distribution profile, even during package init.
func Installed() bool { return runtime.GOOS == "windows" && mode == "installed" }

// Path resolves a name within the distribution profile. If LOCALAPPDATA is
// unusable, fail closed rather than falling back to any development paths.
func Path(parts ...string) (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("distribution profile: expected an absolute user cache directory, got %q", root)
	}
	return filepath.Join(append([]string{root, "Cloudy-Installed"}, parts...)...), nil
}
