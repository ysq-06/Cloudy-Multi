package app

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

var (
	procGetDpiForWindow = user32.NewProc("GetDpiForWindow")
)

type taskbarLayout struct {
	OK          bool         `json:"ok"`
	TaskbarHWND uintptr      `json:"-"`
	DPI         int          `json:"dpi"`
	Bar         taskbarRect  `json:"bar"`
	Start       taskbarRect  `json:"start"`
	Tray        taskbarRect  `json:"tray"`
	TaskList    taskbarRect  `json:"taskList"`
	IconsLeft   int          `json:"iconsLeft,omitempty"`
	IconsRight  int          `json:"iconsRight,omitempty"`
	UIACount    int          `json:"uiaCount,omitempty"`
	LeftArea    taskbarRect  `json:"leftArea"`
	CenterArea  taskbarRect  `json:"centerArea"`
	RightArea   taskbarRect  `json:"rightArea"`
	ChosenArea  taskbarRect  `json:"chosenArea"`
	TaskbarDark bool         `json:"taskbarDark"`
	Aligned     string       `json:"aligned,omitempty"` // "left" | "center"
	Children    []tbChildLog `json:"children,omitempty"`
}

type tbChildLog struct {
	Class   string      `json:"class"`
	Visible bool        `json:"visible"`
	Rect    taskbarRect `json:"rect"`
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

func findChildRect(parent uintptr, class string) (taskbarRect, bool, bool) {
	name, err := syscall.UTF16PtrFromString(class)
	if err != nil {
		return taskbarRect{}, false, false
	}
	h, _, _ := procFindWindowExW.Call(parent, 0, uintptr(unsafe.Pointer(name)), 0)
	if h == 0 {
		return taskbarRect{}, false, false
	}
	vis, _, _ := procIsWindowVisible.Call(h)
	var tr trayRect
	if ok, _, _ := procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&tr))); ok == 0 {
		return taskbarRect{}, vis != 0, false
	}
	r := rectFromTray(tr)
	return r, vis != 0, !r.Empty()
}

func systemTaskbarDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue("SystemUsesLightTheme"); err == nil {
		return v == 0
	}
	if v, _, err := k.GetIntegerValue("AppsUseLightTheme"); err == nil {
		return v == 0
	}
	return true
}

func systemTaskbarCentered() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("TaskbarAl")
	if err != nil {
		// Windows 11 defaults to centered; Windows 10 has no TaskbarAl key.
		return false
	}
	return v != 0
}

// Keep the widest clear interval, including padding around each isolated button.
func clearTaskbarSpan(area taskbarRect, obstacles []taskbarRect, pad int) taskbarRect {
	if area.Empty() || len(obstacles) == 0 {
		return area
	}
	slices.SortFunc(obstacles, func(a, b taskbarRect) int { return cmp.Compare(a.Left, b.Left) })
	cursor := area.Left
	best := area
	best.Right = best.Left
	for _, b := range obstacles {
		if b.Empty() || b.Bottom <= area.Top || b.Top >= area.Bottom || b.Right+pad <= cursor {
			continue
		}
		end := min(area.Right, b.Left-pad)
		if end-cursor > best.Width() {
			best.Left, best.Right = cursor, end
		}
		cursor = max(cursor, b.Right+pad)
		if cursor >= area.Right {
			return best
		}
	}
	if area.Right-cursor > best.Width() {
		best.Left, best.Right = cursor, area.Right
	}
	return best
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
	out.TaskbarHWND = barHWND
	out.Bar = bar

	for _, cls := range []string{"Start", "TrayNotifyWnd", "ReBarWindow32", "MSTaskSwWClass", "Windows.UI.Composition.DesktopWindowContentBridge"} {
		if r, vis, ok := findChildRect(barHWND, cls); ok {
			out.Children = append(out.Children, tbChildLog{Class: cls, Visible: vis, Rect: r})
		}
	}
	if r, _, ok := findChildRect(barHWND, "Start"); ok {
		out.Start = r
	}
	if r, _, ok := findChildRect(barHWND, "TrayNotifyWnd"); ok {
		out.Tray = r
	}
	rebar, rebarVis, hasRebar := findChildRect(barHWND, "ReBarWindow32")
	taskList, taskVis, hasTaskList := findChildRect(barHWND, "MSTaskSwWClass")
	if hasTaskList && taskVis {
		out.TaskList = taskList
	} else if hasRebar && rebarVis {
		out.TaskList = rebar
	} else if hasTaskList {
		out.TaskList = taskList
	} else if hasRebar {
		out.TaskList = rebar
	}

	// Query real Windows 11 XAML icon & tray button edges via UI Automation.
	uia := probeTaskbarUIABounds(barHWND, bar, tbOwn())
	pad := dipToPx(8, out.DPI)
	trayLeft := bar.Right - dipToPx(180, out.DPI)
	if uia.OK && uia.TrayLeft > bar.Left {
		trayLeft = uia.TrayLeft
	} else if !out.Tray.Empty() && out.Tray.Left > bar.Left {
		trayLeft = out.Tray.Left
	}
	startRight := bar.Left + dipToPx(56, out.DPI)
	if !out.Start.Empty() && out.Start.Right < bar.Right {
		startRight = out.Start.Right
	}
	iconsRight := startRight
	iconsLeft := bar.Left
	if uia.OK && uia.IconsRight > bar.Left {
		iconsRight = uia.IconsRight
		iconsLeft = uia.IconsLeft
		out.IconsLeft = uia.IconsLeft
		out.IconsRight = uia.IconsRight
		out.UIACount = uia.ButtonCount
	} else if !out.TaskList.Empty() && out.TaskList.Right > iconsRight {
		iconsRight = out.TaskList.Right
		iconsLeft = out.TaskList.Left
		out.IconsLeft = out.TaskList.Left
		out.IconsRight = out.TaskList.Right
	}

	centered := (uia.OK && uia.StartLeft > bar.Left+bar.Width()/6) ||
		(!out.Start.Empty() && out.Start.Left > bar.Left+bar.Width()/6) ||
		(!uia.OK && out.Start.Empty() && systemTaskbarCentered())
	if centered {
		out.Aligned = "center"
		leftEnd := iconsLeft - pad
		rightStart := iconsRight + pad
		if !uia.OK && (out.Start.Empty() || out.Start.Left <= bar.Left+bar.Width()/6) {
			mid := (bar.Left + bar.Right) / 2
			halfIcons := min(bar.Width()/5, dipToPx(240, out.DPI))
			leftEnd = mid - halfIcons
			rightStart = mid + halfIcons
		}
		out.LeftArea = taskbarRect{Left: bar.Left + pad, Top: bar.Top, Right: max(bar.Left+pad, leftEnd), Bottom: bar.Bottom}
		out.RightArea = taskbarRect{Left: rightStart, Top: bar.Top, Right: max(rightStart, trayLeft-pad), Bottom: bar.Bottom}
		out.LeftArea = clearTaskbarSpan(out.LeftArea, uia.Obstacles, pad)
		out.RightArea = clearTaskbarSpan(out.RightArea, uia.Obstacles, pad)
		if out.RightArea.Width() >= out.LeftArea.Width() {
			out.CenterArea = out.RightArea
		} else {
			out.CenterArea = out.LeftArea
		}
	} else {
		out.Aligned = "left"
		// Left-aligned taskbar: NEVER overlap icons — free space always starts strictly
		// to the right of the rightmost taskbar button edge.
		freeLeft := iconsRight + pad
		freeRight := max(freeLeft, trayLeft-pad)
		free := taskbarRect{Left: freeLeft, Top: bar.Top, Right: freeRight, Bottom: bar.Bottom}
		free = clearTaskbarSpan(free, uia.Obstacles, pad)
		out.LeftArea = free
		out.CenterArea = free
		out.RightArea = free
	}

	switch area {
	case "left":
		out.ChosenArea = out.LeftArea
	case "center":
		out.ChosenArea = out.CenterArea
	case "right":
		out.ChosenArea = out.RightArea
	default:
		if out.Aligned == "center" && out.LeftArea.Width() >= out.RightArea.Width() {
			out.ChosenArea = out.LeftArea
		} else {
			out.ChosenArea = out.RightArea
		}
	}
	return out
}

func taskbarRectChanged(hwnd uintptr, x, y, w, h int) bool {
	if hwnd == 0 {
		return false
	}
	var tr trayRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&tr))); ok == 0 {
		return true
	}
	return int(tr.left) != x || int(tr.top) != y || int(tr.right-tr.left) != w || int(tr.bottom-tr.top) != h
}

func placeTaskbarWindowPx(hwnd uintptr, x, y, w, h int, forceZ bool) {
	if hwnd == 0 || w <= 0 || h <= 0 {
		return
	}
	if !forceZ && !taskbarRectChanged(hwnd, x, y, w, h) {
		keepOverTaskbar(hwnd)
		return
	}
	const swpNoActivate, swpNoOwnerZOrder, swpShowWindow = 0x0010, 0x0200, 0x0040
	const hwndTopmost = ^uintptr(0)
	barAfter := hwndTopmost
	if bars := taskbars(); len(bars) > 0 {
		const gwHwndPrev = 3
		if prev, _, _ := procGetWindowZ.Call(bars[0], gwHwndPrev); prev != 0 && prev != hwnd {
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
