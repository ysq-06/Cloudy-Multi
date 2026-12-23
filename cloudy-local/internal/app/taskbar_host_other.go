//go:build !windows

package app

const tbHostSupported = false

type tbScanner struct{}

func startTaskbarScan(string, func(taskbarLayout)) *tbScanner { return nil }
func (*tbScanner) wake()                                        {}
func (*tbScanner) stop()                                        {}

func tbRelativeRect(layout taskbarLayout, x, y, w, h int) taskbarRect {
	l := x - layout.Bar.Left
	t := y - layout.Bar.Top
	return taskbarRect{Left: l, Top: t, Right: l + w, Bottom: t + h}
}

func tbAttach(uintptr, uintptr) bool   { return false }
func tbParent(uintptr) uintptr         { return 0 }
func tbMove(uintptr, int, int, int, int) {}
func tbSetOwn(taskbarRect)             {}
func tbOwn() taskbarRect               { return taskbarRect{} }
