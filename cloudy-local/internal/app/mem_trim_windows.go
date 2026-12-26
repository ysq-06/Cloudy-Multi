//go:build windows

package app

import (
	"syscall"
	"unsafe"
)

var (
	modKernel32Mem           = syscall.NewLazyDLL("kernel32.dll")
	procSetProcessWorkingSet = modKernel32Mem.NewProc("SetProcessWorkingSetSize")
	procGetProcessMemoryInfo = syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
)

type processMemoryCounters struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

// workingSet returns the current process resident working set in bytes, or 0 if unavailable.
func workingSet() uint64 {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	var c processMemoryCounters
	c.Cb = uint32(unsafe.Sizeof(c))
	ok, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.Cb))
	if ok == 0 {
		return 0
	}
	return uint64(c.WorkingSetSize)
}

// trimWorkingSetTo gently asks Windows to trim only excess pages above max
// (with a min bound of max/2) rather than emptying the entire working set.
func trimWorkingSetTo(max uint64) bool {
	if max == 0 {
		return false
	}
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return false
	}
	ok, _, _ := procSetProcessWorkingSet.Call(uintptr(h), uintptr(max/2), uintptr(max))
	return ok != 0
}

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
