//go:build !windows

package app

func systemPowerSaverActive() bool { return false }
