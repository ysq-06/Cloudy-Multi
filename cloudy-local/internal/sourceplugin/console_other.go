// Ported from egoist/mygo-music, internal/plugin/console_other.go (AGPL-3.0).
//go:build !windows

package plugin

import "os/exec"

// hideConsole does nothing outside Windows, where programs open no window.
func hideConsole(*exec.Cmd) {}
