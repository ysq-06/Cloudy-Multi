//go:build !windows

package app

func windowFullyOccluded(hwnd uintptr) bool { return false }

func foregroundWindowHandle() uintptr { return 0 }
