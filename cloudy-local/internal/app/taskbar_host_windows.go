//go:build windows

package app

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The taskbar lyrics window lives inside Shell_TrayWnd as a child flyout
// (ported from upstream A14 / #377): clicks on the taskbar, tray or Start
// never push it behind, and it moves/hides with the taskbar without z-order
// polling. UI Automation probing runs on a dedicated COM MTA thread triggered
// by WinEvent show/hide notifications, taskbar moves/restarts, and a 10s
// safety sweep.

const tbHostSupported = true

var (
	procSetParentTb        = user32.NewProc("SetParent")
	procGetWindowLongPtrTb = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrTb = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPosTb     = user32.NewProc("SetWindowPos")
	procFindWindowTb       = user32.NewProc("FindWindowW")
	procGetParentTb        = user32.NewProc("GetParent")
	procGetWindowTb        = user32.NewProc("GetWindow")
	procPostThreadMsgTb    = user32.NewProc("PostThreadMessageW")
	procGetMessageTb       = user32.NewProc("GetMessageW")
	procSetTimerTb         = user32.NewProc("SetTimer")
	procKillTimerTb        = user32.NewProc("KillTimer")
	procUnhookWinEventTb   = user32.NewProc("UnhookWinEvent")
	procCurrentThreadTb    = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")
	procDispatchMsgTb      = user32.NewProc("DispatchMessageW")
)

// tbRelativeRect converts a screen-space rectangle into coordinates relative
// to layout.Bar (the parent Shell_TrayWnd).
func tbRelativeRect(layout taskbarLayout, x, y, w, h int) taskbarRect {
	l := x - layout.Bar.Left
	t := y - layout.Bar.Top
	return taskbarRect{Left: l, Top: t, Right: l + w, Bottom: t + h}
}

// tbAttach reparents hwnd as a child of Shell_TrayWnd, clearing popup and
// topmost flags so Explorer manages its z-order and lifetime.
func tbAttach(hwnd, taskbar uintptr) bool {
	if hwnd == 0 || taskbar == 0 {
		return false
	}
	const (
		gwlStyle, gwlExStyle = ^uintptr(15), ^uintptr(19) // -16, -20
		wsPopup              = 0x80000000
		wsChild              = 0x40000000
		wsClipSiblings       = 0x04000000
		wsExTopmost          = 0x00000008
	)
	style, _, _ := procGetWindowLongPtrTb.Call(hwnd, gwlStyle)
	procSetWindowLongPtrTb.Call(hwnd, gwlStyle, style&^wsPopup|wsChild|wsClipSiblings)
	ex, _, _ := procGetWindowLongPtrTb.Call(hwnd, gwlExStyle)
	procSetWindowLongPtrTb.Call(hwnd, gwlExStyle, ex&^wsExTopmost)
	procSetParentTb.Call(hwnd, taskbar)
	p, _, _ := procGetParentTb.Call(hwnd)
	return p == taskbar
}

func tbParent(hwnd uintptr) uintptr {
	if hwnd == 0 {
		return 0
	}
	p, _, _ := procGetParentTb.Call(hwnd)
	return p
}

// tbMove positions the child hwnd at taskbar-relative coordinates (x, y, w, h)
// without activating it.
func tbMove(hwnd uintptr, x, y, w, h int) {
	if hwnd == 0 || w <= 0 || h <= 0 {
		return
	}
	const swpNoActivate = 0x0010
	procSetWindowPosTb.Call(hwnd, 0 /* HWND_TOP */, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoActivate)
}

var (
	tbOwnMu   sync.Mutex
	tbOwnRect taskbarRect
)

func tbSetOwn(r taskbarRect) {
	tbOwnMu.Lock()
	tbOwnRect = r
	tbOwnMu.Unlock()
}

func tbOwn() taskbarRect {
	tbOwnMu.Lock()
	defer tbOwnMu.Unlock()
	return tbOwnRect
}

func tbBarHandle() (taskbarRect, uintptr) {
	name, err := syscall.UTF16PtrFromString("Shell_TrayWnd")
	if err != nil {
		return taskbarRect{}, 0
	}
	h, _, _ := procFindWindowTb.Call(uintptr(unsafe.Pointer(name)), 0)
	var tr trayRect
	if h != 0 {
		procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&tr)))
	}
	return rectFromTray(tr), h
}

func tbButtonWindow(hwnd uintptr) bool {
	if top, _, _ := procGetAncestor.Call(hwnd, 2 /* GA_ROOT */); top != hwnd {
		return false
	}
	if owner, _, _ := procGetWindowTb.Call(hwnd, 4 /* GW_OWNER */); owner != 0 {
		return false
	}
	ex, _, _ := procGetWindowLongPtrTb.Call(hwnd, ^uintptr(19))
	return ex&0x80 == 0 // WS_EX_TOOLWINDOW
}

type tbScanner struct {
	thread uint32
	area   string
	ready  chan struct{}
}

const (
	tbMsgWake = 0x8000 + 41 // WM_APP+41
	tbMsgQuit = 0x0012      // WM_QUIT
)

var (
	tbWinEventsOnce sync.Once
	tbWinEvents     uintptr
	tbDirtyAt       atomic.Int64
)

func startTaskbarScan(area string, got func(taskbarLayout)) *tbScanner {
	s := &tbScanner{area: area, ready: make(chan struct{})}
	go s.run(got)
	<-s.ready
	return s
}

func (s *tbScanner) wake() {
	if s != nil && s.thread != 0 {
		procPostThreadMsgTb.Call(uintptr(s.thread), tbMsgWake, 0, 0)
	}
}

func (s *tbScanner) stop() {
	if s != nil && s.thread != 0 {
		procPostThreadMsgTb.Call(uintptr(s.thread), tbMsgQuit, 0, 0)
	}
}

func taskbarLayoutsEqual(a, b taskbarLayout) bool {
	return a.OK == b.OK &&
		a.TaskbarHWND == b.TaskbarHWND &&
		a.DPI == b.DPI &&
		a.TaskbarDark == b.TaskbarDark &&
		a.Aligned == b.Aligned &&
		a.Bar == b.Bar &&
		a.ChosenArea == b.ChosenArea &&
		a.LeftArea == b.LeftArea &&
		a.RightArea == b.RightArea
}

func (s *tbScanner) run(got func(taskbarLayout)) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hrInit, _, _ := procUIACoInitEx.Call(0, uiaCoInitMultithreaded)
	if hrInit == 0 || hrInit == 1 {
		defer procUIACoUninit.Call()
	}

	tid, _, _ := procCurrentThreadTb.Call()
	s.thread = uint32(tid)

	tbWinEventsOnce.Do(func() {
		tbWinEvents = syscall.NewCallback(func(hook, event, hwnd, object, child, thread, at uintptr) uintptr {
			if object == 0 && child == 0 && hwnd != 0 && tbDirtyAt.Load() == 0 && tbButtonWindow(hwnd) {
				tbDirtyAt.CompareAndSwap(0, time.Now().UnixNano())
			}
			return 0
		})
	})
	// WINEVENT_SKIPOWNPROCESS (0x0002): ignore our own popup/child windows.
	hook, _, _ := procSetWinEventHook.Call(
		eventObjectShow, eventObjectHide, 0, tbWinEvents, 0, 0,
		wineventOutOfContext|0x0002,
	)
	if hook != 0 {
		defer procUnhookWinEventTb.Call(hook)
	}
	tick, _, _ := procSetTimerTb.Call(0, 0, 400, 0)
	if tick != 0 {
		defer procKillTimerTb.Call(0, tick)
	}
	close(s.ready)

	var last taskbarLayout
	var lastBar taskbarRect
	var lastTaskbar uintptr
	var lastLook time.Time
	hasLast := false
	look := func() {
		l := probeTaskbarLayout(s.area)
		lastLook = time.Now()
		lastBar = l.Bar
		lastTaskbar = l.TaskbarHWND
		if !hasLast || !taskbarLayoutsEqual(l, last) {
			hasLast = true
			last = l
			if got != nil {
				got(l)
			}
		}
	}
	look()

	var m struct {
		hwnd    uintptr
		message uint32
		wp, lp  uintptr
		time    uint32
		pt      [2]int32
		_       uint32
	}
	for {
		r, _, _ := procGetMessageTb.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		switch {
		case m.message == tbMsgWake:
			look()
		case m.message == 0x0113 /* WM_TIMER */ && m.hwnd == 0:
			bar, hwnd := tbBarHandle()
			dirty := tbDirtyAt.Load()
			switch {
			case bar != lastBar || hwnd != lastTaskbar:
				look()
			case dirty != 0 && time.Since(time.Unix(0, dirty)) > 300*time.Millisecond && tbDirtyAt.CompareAndSwap(dirty, 0):
				look()
			case time.Since(lastLook) > 10*time.Second:
				look()
			}
		default:
			procDispatchMsgTb.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}
