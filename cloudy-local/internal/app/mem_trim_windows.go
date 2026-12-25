//go:build windows

package app

import "syscall"

var (
	modKernel32Mem            = syscall.NewLazyDLL("kernel32.dll")
	procSetProcessWorkingSet  = modKernel32Mem.NewProc("SetProcessWorkingSetSize")
)

// trimProcessWorkingSet asks Windows to move cold process pages out of the
// working set while the window is hidden to the tray or minimized for a while.
// Hot pages touched by audio playback remain resident or fault back silently.
func trimProcessWorkingSet() {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return
	}
	minusOne := ^uintptr(0)
	_, _, _ = procSetProcessWorkingSet.Call(uintptr(h), minusOne, minusOne)
}
