package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

var (
	procGetDpiForWindow = user32.NewProc("GetDpiForWindow")
	procGetWindowLongW  = user32.NewProc("GetWindowLongW")
	procSetWindowLongW  = user32.NewProc("SetWindowLongW")
)

const (
	gwlExStyle      = ^uintptr(19) // -20 (GWL_EXSTYLE)
	wsExTransparent = 0x00000020
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000
)

type taskbarLayout struct {
	OK          bool         `json:"ok"`
	DPI         int          `json:"dpi"`
	Bar         taskbarRect  `json:"bar"`
	Start       taskbarRect  `json:"start"`
	Tray        taskbarRect  `json:"tray"`
	TaskList    taskbarRect  `json:"taskList"`
	LeftArea    taskbarRect  `json:"leftArea"`
	CenterArea  taskbarRect  `json:"centerArea"`
	RightArea   taskbarRect  `json:"rightArea"`
	ChosenArea  taskbarRect  `json:"chosenArea"`
	TaskbarDark bool         `json:"taskbarDark"`
	Children    []tbChildLog `json:"children,omitempty"`
}

type tbChildLog struct {
	Class string      `json:"class"`
	Rect  taskbarRect `json:"rect"`
}

type taskbarRect struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

func (r taskbarRect) Width() int  { return max(0, r.Right-r.Left) }
func (r taskbarRect) Height() int { return max(0, r.Bottom-r.Top) }
func (r taskbarRect) Empty() bool { return r.Width() <= 0 || r.Height() <= 0 }

func rectFromTray(t trayRect) taskbarRect {
	return taskbarRect{Left: int(t.left), Top: int(t.top), Right: int(t.right), Bottom: int(t.bottom)}
}

func pxToDIP(v, dpi int) int {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*96 + dpi/2) / dpi
}

func dipToPx(v, dpi int) int {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*dpi + 48) / 96
}

func findChildRect(parent uintptr, class string) (taskbarRect, bool) {
	name, err := syscall.UTF16PtrFromString(class)
	if err != nil {
		return taskbarRect{}, false
	}
	h, _, _ := procFindWindowExW.Call(parent, 0, uintptr(unsafe.Pointer(name)), 0)
	if h == 0 {
		return taskbarRect{}, false
	}
	var tr trayRect
	if ok, _, _ := procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&tr))); ok == 0 {
		return taskbarRect{}, false
	}
	r := rectFromTray(tr)
	return r, !r.Empty()
}

func systemTaskbarDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("SystemUsesLightTheme")
	if err != nil {
		return true
	}
	return v == 0
}

func probeTaskbarLayout(area string) taskbarLayout {
	out := taskbarLayout{DPI: 96, TaskbarDark: systemTaskbarDark()}
	className, err := syscall.UTF16PtrFromString("Shell_TrayWnd")
	if err != nil {
		return out
	}
	barHWND, _, _ := procFindWindowExW.Call(0, 0, uintptr(unsafe.Pointer(className)), 0)
	if barHWND == 0 {
		return out
	}
	if d, _, _ := procGetDpiForWindow.Call(barHWND); d > 0 {
		out.DPI = int(d)
	}
	var tr trayRect
	if ok, _, _ := procGetWindowRect.Call(barHWND, uintptr(unsafe.Pointer(&tr))); ok == 0 {
		return out
	}
	bar := rectFromTray(tr)
	if bar.Empty() || bar.Width() < bar.Height() {
		// Vertical/collapsed taskbar: skip cleanly rather than overlapping icons.
		return out
	}
	out.OK = true
	out.Bar = bar

	for _, cls := range []string{"Start", "TrayNotifyWnd", "ReBarWindow32", "MSTaskSwWClass", "Windows.UI.Composition.DesktopWindowContentBridge"} {
		if r, ok := findChildRect(barHWND, cls); ok {
			out.Children = append(out.Children, tbChildLog{Class: cls, Rect: r})
		}
	}
	if r, ok := findChildRect(barHWND, "Start"); ok {
		out.Start = r
	}
	if r, ok := findChildRect(barHWND, "TrayNotifyWnd"); ok {
		out.Tray = r
	}
	rebar, hasRebar := findChildRect(barHWND, "ReBarWindow32")
	taskList, hasTaskList := findChildRect(barHWND, "MSTaskSwWClass")
	if hasTaskList {
		out.TaskList = taskList
	} else if hasRebar {
		out.TaskList = rebar
	}

	// Derive usable blank regions in screen pixels.
	pad := dipToPx(8, out.DPI)
	trayLeft := bar.Right - dipToPx(180, out.DPI)
	if !out.Tray.Empty() && out.Tray.Left > bar.Left {
		trayLeft = out.Tray.Left
	}
	startRight := bar.Left + dipToPx(56, out.DPI)
	if !out.Start.Empty() && out.Start.Right < bar.Right {
		startRight = out.Start.Right
	}

	// On Windows 11 centered taskbar, the Start button sits near center-left,
	// leaving a wide blank strip on the far left and another between icons and tray.
	if !out.Start.Empty() && out.Start.Left > bar.Left+bar.Width()/6 {
		out.LeftArea = taskbarRect{Left: bar.Left + pad, Top: bar.Top, Right: max(bar.Left+pad, out.Start.Left-pad), Bottom: bar.Bottom}
		out.CenterArea = taskbarRect{Left: startRight + pad, Top: bar.Top, Right: max(startRight+pad, trayLeft-pad), Bottom: bar.Bottom}
		rightStart := max(startRight+pad, (bar.Left+bar.Right)/2+dipToPx(120, out.DPI))
		if rightStart < trayLeft-pad {
			out.RightArea = taskbarRect{Left: rightStart, Top: bar.Top, Right: trayLeft - pad, Bottom: bar.Bottom}
		} else {
			out.RightArea = out.CenterArea
		}
	} else {
		// Left-aligned Windows 10/StartAllBack layout: free space sits to the right of icons.
		rightStart := startRight + pad
		if !out.TaskList.Empty() && out.TaskList.Right < trayLeft-dipToPx(120, out.DPI) {
			rightStart = out.TaskList.Right + pad
		} else {
			rightStart = max(rightStart, bar.Left+bar.Width()/3)
		}
		out.LeftArea = taskbarRect{Left: startRight + pad, Top: bar.Top, Right: max(startRight+pad, bar.Left+bar.Width()/2), Bottom: bar.Bottom}
		out.CenterArea = taskbarRect{Left: bar.Left + bar.Width()/4, Top: bar.Top, Right: max(bar.Left+bar.Width()/4, trayLeft-pad), Bottom: bar.Bottom}
		out.RightArea = taskbarRect{Left: rightStart, Top: bar.Top, Right: max(rightStart, trayLeft-pad), Bottom: bar.Bottom}
	}

	switch area {
	case "left":
		out.ChosenArea = out.LeftArea
	case "center":
		out.ChosenArea = out.CenterArea
	case "right":
		out.ChosenArea = out.RightArea
	default:
		if out.LeftArea.Width() >= dipToPx(240, out.DPI) && out.LeftArea.Width() >= out.RightArea.Width() {
			out.ChosenArea = out.LeftArea
		} else {
			out.ChosenArea = out.RightArea
		}
	}
	return out
}

func setTaskbarWindowClickThrough(hwnd uintptr, through bool) {
	if hwnd == 0 {
		return
	}
	ex, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	next := ex | wsExNoActivate | wsExLayered
	if through {
		next |= wsExTransparent
	} else {
		next &^= wsExTransparent
	}
	if next != ex {
		procSetWindowLongW.Call(hwnd, gwlExStyle, next)
	}
}

func placeTaskbarWindowPx(hwnd uintptr, x, y, w, h int) {
	if hwnd == 0 || w <= 0 || h <= 0 {
		return
	}
	const swpNoActivate, swpNoOwnerZOrder, swpShowWindow = 0x0010, 0x0200, 0x0040
	const hwndTopmost = ^uintptr(0)
	barAfter := hwndTopmost
	if bars := taskbars(); len(bars) > 0 {
		const gwHwndPrev = 3
		if prev, _, _ := procGetWindowZ.Call(bars[0], gwHwndPrev); prev != 0 {
			barAfter = prev
		}
	}
	procSetWindowPosMini.Call(hwnd, barAfter, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoActivate|swpNoOwnerZOrder|swpShowWindow)
}

func exportTaskbarLayoutJSON(layout taskbarLayout) (string, string, error) {
	b, err := json.MarshalIndent(layout, "", "  ")
	if err != nil {
		return "", "", err
	}
	p := filepath.Join(os.TempDir(), "cloudy-taskbar-layout.json")
	if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
		return string(b), "", err
	}
	return string(b), p, nil
}
