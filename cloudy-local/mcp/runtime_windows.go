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

// createNoWindow is CREATE_NO_WINDOW: a console program started with it
// gets a console of its own that never shows.
const createNoWindow = 0x08000000

// quiet keeps a console program this server runs (go, git, tasklist) out
// of sight: started from a server with no console, as Claude Code's and
// Codex's are, each would open a console window of its own, which comes to
// the front, takes the keyboard and goes as the program ends.
func quiet(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
	return cmd
}
