package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	procSHQueryUserNotificationState = syscall.NewLazyDLL("shell32.dll").NewProc("SHQueryUserNotificationState")
	procGetWindowThreadProcessIdDesk = user32.NewProc("GetWindowThreadProcessId")
	procMonitorFromWindowDesk        = user32.NewProc("MonitorFromWindow")
	procIsIconicDesk                 = user32.NewProc("IsIconic")
	procGetWindowLongPtrDesk         = user32.NewProc("GetWindowLongPtrW")
	kernel32Desk                     = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcessDesk              = kernel32Desk.NewProc("OpenProcess")
	procQueryFullProcessImageDesk    = kernel32Desk.NewProc("QueryFullProcessImageNameW")
	procCloseHandleDesk              = kernel32Desk.NewProc("CloseHandle")
)

const fullscreenConfirmDelay = 350 * time.Millisecond

var fullscreenDebounce struct {
	mu    sync.Mutex
	since time.Time
}

// fullscreenInFront reports whether another app is full screen in front: a
// game, in a full-screen mode of its own or in a window as large as the
// screen, a video played full screen, or a presentation. Transient screenshot
// overlays are ignored and positive readings are debounced by 350ms so
// quick captures never make desktop lyrics flicker.
func fullscreenInFront(desk uintptr) bool {
	raw := rawFullscreenInFront(desk)
	fullscreenDebounce.mu.Lock()
	defer fullscreenDebounce.mu.Unlock()
	if !raw {
		fullscreenDebounce.since = time.Time{}
		return false
	}
	now := time.Now()
	if fullscreenDebounce.since.IsZero() {
		fullscreenDebounce.since = now
		return false
	}
	return now.Sub(fullscreenDebounce.since) >= fullscreenConfirmDelay
}

func rawFullscreenInFront(desk uintptr) bool {
	if procSHQueryUserNotificationState.Find() != nil {
		return false
	}
	var state int32
	if hr, _, _ := procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&state))); hr != 0 {
		return false
	}
	const (
		qunsBusy             = 2 // a full-screen app
		qunsRunningD3DFull   = 3 // a full-screen Direct3D app, a game
		qunsPresentationMode = 4
	)
	if state != qunsBusy && state != qunsRunningD3DFull && state != qunsPresentationMode {
		return false
	}
	hwnd, _, _ := procGetForegroundWnd.Call()
	if hwnd == 0 {
		return false
	}
	var pid uint32
	procGetWindowThreadProcessIdDesk.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if int(pid) == os.Getpid() {
		return false
	}
	if v, _, _ := procIsIconicDesk.Call(hwnd); v != 0 {
		return false
	}
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return false
	}
	var buf [64]uint16
	procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if shellWindowClass(syscall.UTF16ToString(buf[:])) {
		return false
	}
	const (
		gwlExStyle      = ^uintptr(19) // -20
		wsExToolWindow  = 0x00000080
		wsExLayered     = 0x00080000
	)
	ex, _, _ := procGetWindowLongPtrDesk.Call(hwnd, gwlExStyle)
	if ex&(wsExToolWindow|wsExLayered) == (wsExToolWindow | wsExLayered) {
		return false
	}
	if screenshotOverlayProcess(pid) {
		return false
	}
	var win trayRect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&win))); r == 0 {
		return false
	}
	mon, _, _ := procMonitorFromWindowDesk.Call(hwnd, 2 /* nearest */)
	if desk != 0 {
		if own, _, _ := procMonitorFromWindowDesk.Call(desk, 2 /* nearest */); own != 0 && own != mon {
			return false
		}
	}
	var mi struct {
		size          uint32
		monitor, work trayRect
		flags         uint32
	}
	mi.size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return false
	}
	return coversMonitor(win, mi.monitor)
}

func screenshotOverlayProcess(pid uint32) bool {
	if pid == 0 {
		return false
	}
	const processQueryLimitedInformation = 0x1000
	h, _, _ := procOpenProcessDesk.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return false
	}
	defer procCloseHandleDesk.Call(h)
	var pathBuf [512]uint16
	size := uint32(len(pathBuf))
	r, _, _ := procQueryFullProcessImageDesk.Call(h, 0, uintptr(unsafe.Pointer(&pathBuf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 {
		return false
	}
	name := strings.ToLower(filepath.Base(syscall.UTF16ToString(pathBuf[:size])))
	switch name {
	case "screenclippinghost.exe", "snippingtool.exe", "snipaste.exe", "pixpin.exe", "sharex.exe", "fscapture.exe":
		return true
	}
	return false
}

// ownFullscreenInFront reports whether the app's own window main, full
// screen, is in front on the lyrics' monitor (desk; 0: any) (#594).
func ownFullscreenInFront(main, desk uintptr) bool {
	if main == 0 {
		return false
	}
	hwnd, _, _ := procGetForegroundWnd.Call()
	if hwnd == 0 {
		return false
	}
	var pid uint32
	procGetWindowThreadProcessIdDesk.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if int(pid) != os.Getpid() {
		return false
	}
	if v, _, _ := procIsIconicDesk.Call(main); v != 0 {
		return false
	}
	if desk != 0 {
		mon, _, _ := procMonitorFromWindowDesk.Call(main, 2 /* nearest */)
		if own, _, _ := procMonitorFromWindowDesk.Call(desk, 2 /* nearest */); own != 0 && own != mon {
			return false
		}
	}
	return true
}

// shellWindowClass reports whether a window of class name is the shell's:
// the desktop, or a taskbar.
func shellWindowClass(name string) bool {
	switch name {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
		return true
	}
	return false
}

// coversMonitor reports whether a window at win covers all of a monitor at
// mon, give or take a pixel at an edge, as a full-screen one does: a
// window maximized leaves the taskbar clear.
func coversMonitor(win, mon trayRect) bool {
	const slack = 2
	return win.left <= mon.left+slack && win.top <= mon.top+slack &&
		win.right >= mon.right-slack && win.bottom >= mon.bottom-slack
}
