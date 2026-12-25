//go:build windows

package app

import (
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type comVariant struct {
	VT         uint16
	Reserved1  uint16
	Reserved2  uint16
	Reserved3  uint16
	Val        uintptr
	ValPadding uintptr
}

var (
	uiaOle32                = syscall.NewLazyDLL("ole32.dll")
	uiaOleAut32             = syscall.NewLazyDLL("oleaut32.dll")
	uiaNtdll                = syscall.NewLazyDLL("ntdll.dll")
	procUIACoInitEx         = uiaOle32.NewProc("CoInitializeEx")
	procUIACoUninit         = uiaOle32.NewProc("CoUninitialize")
	procUIACoCreateInstance = uiaOle32.NewProc("CoCreateInstance")
	procUIASysFreeString    = uiaOleAut32.NewProc("SysFreeString")
	procUIASysStringLen     = uiaOleAut32.NewProc("SysStringLen")
	procUIARtlMoveMemory    = uiaNtdll.NewProc("RtlMoveMemory")

	clsidCUIAutomation = comGUID{0xff48dba4, 0x60ef, 0x4201, [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iidIUIAutomation   = comGUID{0x30cbe57d, 0xd9d0, 0x452a, [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
)

const (
	uiaControlTypePropertyID = 30003
	uiaButtonControlTypeID   = 50000
	uiaTreeScopeDescendants  = 4
	uiaVTI4                  = 3
	uiaClsCtxInprocServer    = 1
	uiaCoInitMultithreaded   = 0x0
	uiaRPCChangedMode        = 0x80010106
)

func uiaReadPtr(addr uintptr) uintptr {
	var v uintptr
	procUIARtlMoveMemory.Call(uintptr(unsafe.Pointer(&v)), addr, unsafe.Sizeof(v))
	return v
}

//go:uintptrescapes
func uiaCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := uiaReadPtr(obj)
	fn := uiaReadPtr(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0)))
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, obj)
	callArgs = append(callArgs, args...)
	r, _, _ := syscall.SyscallN(fn, callArgs...)
	return r
}

func uiaRelease(obj uintptr) {
	if obj != 0 {
		uiaCall(obj, 2)
	}
}

func uiaBSTRToString(bstr uintptr) string {
	if bstr == 0 {
		return ""
	}
	defer procUIASysFreeString.Call(bstr)
	nRet, _, _ := procUIASysStringLen.Call(bstr)
	n := int(nRet)
	if n <= 0 || n > 4096 {
		return ""
	}
	buf := make([]uint16, n)
	procUIARtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), bstr, uintptr(n)*2)
	return syscall.UTF16ToString(buf)
}

type taskbarUIABounds struct {
	OK          bool
	IconsLeft   int
	IconsRight  int
	TrayLeft    int
	StartLeft   int
	ButtonCount int
	Obstacles   []taskbarRect
}

// taskbarPartIgnored reports whether a UIA element belongs to our own
// embedded lyrics flyout (either by MyGo window class or by falling inside
// the last placed lyrics rectangle) so it never pushes itself away.
func taskbarPartIgnored(cls string, br, own taskbarRect) bool {
	if strings.HasPrefix(cls, "MyGo") {
		return true
	}
	if !own.Empty() && br.Left >= own.Left && br.Right <= own.Right && br.Top >= own.Top && br.Bottom <= own.Bottom {
		return true
	}
	return false
}

// probeTaskbarUIABounds uses Windows UI Automation COM directly to read the exact
// bounding rectangles of Windows 11 XAML taskbar icons and system tray buttons.
// Unlike Win32 MSTaskSwWClass (which lags behind dynamic/XAML icons on Win11 24H2+),
// UIA returns true physical pixel edges matching GetWindowRect in DPI-aware apps.
func probeTaskbarUIABounds(barHWND uintptr, bar, own taskbarRect) taskbarUIABounds {
	var out taskbarUIABounds
	if barHWND == 0 || bar.Empty() {
		return out
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hrInit, _, _ := procUIACoInitEx.Call(0, uiaCoInitMultithreaded)
	shouldUninit := hrInit == 0 || hrInit == 1 // S_OK or S_FALSE
	if hrInit != 0 && hrInit != 1 && uint32(hrInit) != uiaRPCChangedMode {
		return out
	}
	if shouldUninit {
		defer procUIACoUninit.Call()
	}

	var uia uintptr
	hr, _, _ := procUIACoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)),
		0,
		uiaClsCtxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)),
		uintptr(unsafe.Pointer(&uia)),
	)
	if hr != 0 || uia == 0 {
		return out
	}
	defer uiaRelease(uia)

	var root uintptr
	if uiaCall(uia, 6 /* ElementFromHandle */, barHWND, uintptr(unsafe.Pointer(&root))) != 0 || root == 0 {
		return out
	}
	defer uiaRelease(root)

	v := comVariant{VT: uiaVTI4, Val: uiaButtonControlTypeID}
	var cond uintptr
	if uiaCall(uia, 23 /* CreatePropertyCondition */, uiaControlTypePropertyID, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&cond))) != 0 || cond == 0 {
		return out
	}
	defer uiaRelease(cond)

	var arr uintptr
	if uiaCall(root, 6 /* FindAll */, uiaTreeScopeDescendants, cond, uintptr(unsafe.Pointer(&arr))) != 0 || arr == 0 {
		return out
	}
	defer uiaRelease(arr)

	var count int32
	if uiaCall(arr, 3 /* get_Length */, uintptr(unsafe.Pointer(&count))) != 0 || count <= 0 {
		return out
	}

	hasIcons := false
	hasTray := false
	iconsLeft, iconsRight := 0, 0
	trayLeft := 0
	startLeft := 0
	for i := int32(0); i < count; i++ {
		var el uintptr
		if uiaCall(arr, 4 /* GetElement */, uintptr(i), uintptr(unsafe.Pointer(&el))) != 0 || el == 0 {
			continue
		}
		var r trayRect
		hrRect := uiaCall(el, 43 /* get_CurrentBoundingRectangle */, uintptr(unsafe.Pointer(&r)))
		var clsBSTR, aidBSTR uintptr
		uiaCall(el, 30 /* get_CurrentClassName */, uintptr(unsafe.Pointer(&clsBSTR)))
		uiaCall(el, 29 /* get_CurrentAutomationId */, uintptr(unsafe.Pointer(&aidBSTR)))
		cls := uiaBSTRToString(clsBSTR)
		aid := uiaBSTRToString(aidBSTR)
		uiaRelease(el)
		if hrRect != 0 {
			continue
		}
		br := rectFromTray(r)
		if br.Empty() || br.Right <= bar.Left || br.Left >= bar.Right || taskbarPartIgnored(cls, br, own) {
			continue
		}

		isTray := strings.HasPrefix(cls, "SystemTray.") || aid == "SystemTrayIcon"
		if isTray {
			if !hasTray || br.Left < trayLeft {
				hasTray = true
				trayLeft = br.Left
			}
			continue
		}
		if aid == "StartButton" && startLeft == 0 {
			startLeft = br.Left
		}
		// Standalone toolbar buttons and widgets may be far from the task list.
		// They occupy their own intervals, not the entire gap between them.
		if cls == "Button" || strings.Contains(aid, "Widget") {
			out.Obstacles = append(out.Obstacles, br)
			continue
		}
		if !hasIcons || br.Left < iconsLeft {
			hasIcons = true
			iconsLeft = br.Left
		}
		if br.Right > iconsRight {
			iconsRight = br.Right
		}
		out.ButtonCount++
	}
	if hasIcons || hasTray {
		out.OK = true
		out.IconsLeft = iconsLeft
		out.IconsRight = iconsRight
		out.TrayLeft = trayLeft
		out.StartLeft = startLeft
	}
	return out
}
