//go:build windows

package app

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	dwmwaExtendedFrameBounds = 9
	dwmwaCloaked             = 14
)

var procGetLayeredWindowAttributes = user32.NewProc("GetLayeredWindowAttributes")

func windowRectDWM(hwnd uintptr) (trayRect, bool) {
	var r trayRect
	if procDwmGetWindowAttrTray.Find() == nil {
		if hr, _, _ := procDwmGetWindowAttrTray.Call(hwnd, dwmwaExtendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); hr == 0 {
			return r, true
		}
	}
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 {
		return r, true
	}
	return trayRect{}, false
}

// windowFullyOccluded reports whether the main window hwnd is minimized,
// hidden, or completely covered by an opaque foreground window from another
// process. Translucent overlays, tool windows, and cloaked UWP shells are
// ignored so visible side-by-side windows stay animated.
func windowFullyOccluded(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return true
	}
	if v, _, _ := procIsIconicDesk.Call(hwnd); v != 0 {
		return true
	}
	fg, _, _ := procGetForegroundWnd.Call()
	if fg == 0 || fg == hwnd {
		return false
	}
	var pid uint32
	procGetWindowThreadProcessIdDesk.Call(fg, uintptr(unsafe.Pointer(&pid)))
	if int(pid) == os.Getpid() {
		return false
	}
	if v, _, _ := procIsWindowVisible.Call(fg); v == 0 {
		return false
	}
	if v, _, _ := procIsIconicDesk.Call(fg); v != 0 {
		return false
	}
	var buf [64]uint16
	procGetClassNameW.Call(fg, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if shellWindowClass(syscall.UTF16ToString(buf[:])) {
		return false
	}
	if procDwmGetWindowAttrTray.Find() == nil {
		var cloaked uint32
		if hr, _, _ := procDwmGetWindowAttrTray.Call(fg, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked)); hr == 0 && cloaked != 0 {
			return false
		}
	}
	const (
		gwlExStyle      = ^uintptr(19) // -20
		wsExTransparent = 0x00000020
		wsExToolWindow  = 0x00000080
		wsExLayered     = 0x00080000
	)
	ex, _, _ := procGetWindowLongPtrDesk.Call(fg, gwlExStyle)
	if ex&(wsExToolWindow|wsExTransparent) != 0 {
		return false
	}
	if ex&wsExLayered != 0 && procGetLayeredWindowAttributes.Find() == nil {
		const (
			lwaColorKey = 0x1
			lwaAlpha    = 0x2
		)
		var crKey, flags uint32
		var alpha byte
		if ok, _, _ := procGetLayeredWindowAttributes.Call(
			fg,
			uintptr(unsafe.Pointer(&crKey)),
			uintptr(unsafe.Pointer(&alpha)),
			uintptr(unsafe.Pointer(&flags)),
		); ok != 0 && (flags&lwaColorKey != 0 || (flags&lwaAlpha != 0 && alpha < 245)) {
			return false
		}
	}
	mainRect, okMain := windowRectDWM(hwnd)
	fgRect, okFG := windowRectDWM(fg)
	if !okMain || !okFG || mainRect.right <= mainRect.left || mainRect.bottom <= mainRect.top {
		return false
	}
	return rectCovers(fgRect, mainRect)
}

func foregroundWindowHandle() uintptr {
	fg, _, _ := procGetForegroundWnd.Call()
	return fg
}

func rectCovers(outer, inner trayRect) bool {
	const slack = 2
	return outer.left <= inner.left+slack &&
		outer.top <= inner.top+slack &&
		outer.right >= inner.right-slack &&
		outer.bottom >= inner.bottom-slack
}
