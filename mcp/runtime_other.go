//go:build !windows

package main

import "os/exec"

func startDetached(cmd *exec.Cmd) (*exec.Cmd, error) { return cmd, cmd.Start() }

// quiet leaves the command as it is: only Windows opens console windows.
func quiet(cmd *exec.Cmd) *exec.Cmd { return cmd }
