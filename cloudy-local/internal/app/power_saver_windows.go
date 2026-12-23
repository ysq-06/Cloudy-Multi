//go:build windows

package app

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modKernel32Power        = windows.NewLazySystemDLL("kernel32.dll")
	procGetSystemPowerState = modKernel32Power.NewProc("GetSystemPowerStatus")
)

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte // bit 0: battery saver / energy saver is on
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

// systemPowerSaverActive reports whether Windows Battery Saver / Energy Saver
// is currently enabled.
func systemPowerSaverActive() bool {
	var st systemPowerStatus
	r, _, _ := procGetSystemPowerState.Call(uintptr(unsafe.Pointer(&st)))
	if r == 0 {
		return false
	}
	return st.SystemStatusFlag&1 != 0
}
