//go:build !windows

package app

import "os/exec"

func configureHiddenExec(*exec.Cmd) {}

func displaySizeForHWND(uintptr) (int, int) {
	return pluginVideoMaxW, pluginVideoMaxH
}
