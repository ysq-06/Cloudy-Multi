package app

import (
	"syscall"
	"unsafe"

	"netease-music-mygo/internal/diag"
)

// Check fixed names in Cloudy's own process only. A module's presence
// does not establish that its overlay is visible or causing corruption.
var displayModuleHandle = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")

func overlayLoaded(name string) bool {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	h, _, _ := displayModuleHandle.Call(uintptr(unsafe.Pointer(p)))
	return h != 0
}

func logOverlayHints() {
	diag.Note("display: overlay-modules-loaded-only rtss=%t nvidiaCapture=%t steam=%t discord=%t",
		overlayLoaded("RTSSHooks64.dll"), overlayLoaded("nvspcap64.dll"), overlayLoaded("GameOverlayRenderer64.dll"), overlayLoaded("DiscordHook64.dll"))
}
