//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

const (
	createBreakawayFromJob = 0x01000000
	detachedProcess        = 0x00000008
)

// startDetached starts the command out of this process's job, when the job
// lets it: Claude Code and Codex may end the jobs of their MCP servers with
// them, and the listener's Cloudy stays.
func startDetached(cmd *exec.Cmd) (*exec.Cmd, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createBreakawayFromJob | detachedProcess}
	if err := cmd.Start(); err == nil {
		return cmd, nil
	}
	again := exec.Command(cmd.Path, cmd.Args[1:]...)
	again.Dir, again.Env = cmd.Dir, cmd.Env
	again.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess}
	return again, again.Start()
}
