//go:build windows

package app

import (
	"os/exec"
	"syscall"
	"unsafe"
)

var procEnumDisplaySettingsW = user32.NewProc("EnumDisplaySettingsW")

func configureHiddenExec(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// displaySizeForHWND returns the physical pixel dimensions of the monitor
// containing hwnd (or the primary monitor when hwnd is 0).
// It uses EnumDisplaySettingsW(ENUM_CURRENT_SETTINGS) via MONITORINFOEXW so the
// real hardware resolution is returned even under DPI scaling.
func displaySizeForHWND(hwnd uintptr) (int, int) {
	flag := uintptr(2) // MONITOR_DEFAULTTONEAREST
	if hwnd == 0 {
		flag = 1 // MONITOR_DEFAULTTOPRIMARY
	}
	mon, _, _ := procMonitorFromWindowDesk.Call(hwnd, flag)
	if mon != 0 {
		var miEx struct {
			size          uint32
			monitor, work trayRect
			flags         uint32
			device        [32]uint16
		}
		miEx.size = uint32(unsafe.Sizeof(miEx))
		if r, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&miEx))); r != 0 {
			// DEVMODEW is 220 bytes; dmSize at offset 68 (uint16), dmPelsWidth at 172 (uint32), dmPelsHeight at 176 (uint32).
			var dm [220]byte
			*(*uint16)(unsafe.Pointer(&dm[68])) = uint16(len(dm))
			const enumCurrentSettings = ^uint32(0) // -1
			if ok, _, _ := procEnumDisplaySettingsW.Call(
				uintptr(unsafe.Pointer(&miEx.device[0])),
				uintptr(enumCurrentSettings),
				uintptr(unsafe.Pointer(&dm[0])),
			); ok != 0 {
				pw := int(*(*uint32)(unsafe.Pointer(&dm[172])))
				ph := int(*(*uint32)(unsafe.Pointer(&dm[176])))
				if pw > 0 && ph > 0 {
					return pw, ph
				}
			}
			w := int(miEx.monitor.right - miEx.monitor.left)
			h := int(miEx.monitor.bottom - miEx.monitor.top)
			if w > 0 && h > 0 {
				return w, h
			}
		}
	}
	w, _, _ := procGetSystemMetricsMini.Call(0) // SM_CXSCREEN
	h, _, _ := procGetSystemMetricsMini.Call(1) // SM_CYSCREEN
	if int(w) > 0 && int(h) > 0 {
		return int(w), int(h)
	}
	return pluginVideoMaxW, pluginVideoMaxH
}
