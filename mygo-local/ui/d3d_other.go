//go:build !windows

package ui

// EnableD3DCompatibility has no effect outside Windows.
func EnableD3DCompatibility() {}
