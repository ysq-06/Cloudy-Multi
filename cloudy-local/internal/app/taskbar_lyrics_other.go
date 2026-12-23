//go:build !windows

package app

import "encoding/json"

type taskbarLayout struct {
	OK          bool        `json:"ok"`
	TaskbarHWND uintptr     `json:"-"`
	DPI         int         `json:"dpi"`
	Bar         taskbarRect `json:"bar"`
	Start       taskbarRect `json:"start"`
	Tray        taskbarRect `json:"tray"`
	TaskList    taskbarRect `json:"taskList"`
	IconsLeft   int         `json:"iconsLeft,omitempty"`
	IconsRight  int         `json:"iconsRight,omitempty"`
	UIACount    int         `json:"uiaCount,omitempty"`
	LeftArea    taskbarRect `json:"leftArea"`
	CenterArea  taskbarRect `json:"centerArea"`
	RightArea   taskbarRect `json:"rightArea"`
	ChosenArea  taskbarRect `json:"chosenArea"`
	TaskbarDark bool        `json:"taskbarDark"`
	Aligned     string      `json:"aligned,omitempty"`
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

func pxToDIP(v, dpi int) int                  { return v }
func dipToPx(v, dpi int) int                  { return v }
func systemTaskbarDark() bool                 { return true }
func probeTaskbarLayout(string) taskbarLayout { return taskbarLayout{DPI: 96, TaskbarDark: true} }
func placeTaskbarWindowPx(uintptr, int, int, int, int, bool) {
}
func exportTaskbarLayoutJSON(l taskbarLayout) (string, string, error) {
	b, err := json.MarshalIndent(l, "", "  ")
	return string(b), "", err
}
