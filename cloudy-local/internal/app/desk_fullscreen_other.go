//go:build !windows

package app

// fullscreenInFront reports whether another app is full screen in front:
// asked of Windows only.
func fullscreenInFront(desk uintptr) bool { return false }

// ownFullscreenInFront reports whether the app's own window, full screen,
// is in front on the lyrics' monitor: asked of Windows only.
func ownFullscreenInFront(main, desk uintptr) bool { return false }
