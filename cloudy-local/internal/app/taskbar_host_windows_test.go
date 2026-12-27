//go:build windows

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

func TestTaskbarPartIgnoredSelfExclusion(t *testing.T) {
	own := taskbarRect{Left: 240, Top: 1368, Right: 620, Bottom: 1440}
	if !taskbarPartIgnored("MyGoFlyout", taskbarRect{Left: 100, Top: 1368, Right: 200, Bottom: 1440}, taskbarRect{}) {
		t.Fatal("expected MyGo* class ignored")
	}
	if !taskbarPartIgnored("Button", taskbarRect{Left: 260, Top: 1380, Right: 300, Bottom: 1420}, own) {
		t.Fatal("expected button inside own lyrics rect ignored")
	}
	if taskbarPartIgnored("ToggleButton", taskbarRect{Left: 751, Top: 1368, Right: 819, Bottom: 1440}, own) {
		t.Fatal("expected StartButton outside own rect not ignored")
	}
	if taskbarPartIgnored("Button", taskbarRect{Left: 200, Top: 1380, Right: 260, Bottom: 1420}, own) {
		t.Fatal("expected partially overlapping external button not ignored")
	}
}

// A standalone lyrics popup uses screen pixels, even on a secondary monitor.
func TestTaskbarLyricsScreenPlacement(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.TaskbarAutoHide = false
	l := taskbarLayout{OK: true, DPI: 120, TaskbarHWND: 1234,
		Bar:        taskbarRect{Left: -1920, Top: 1380, Right: 0, Bottom: 1440},
		ChosenArea: taskbarRect{Left: -1900, Top: 1380, Right: -1220, Bottom: 1440}}
	x, y, w, h, show := a.taskbarTargetRectPx(l)
	if !show || x < l.ChosenArea.Left || x+w > l.ChosenArea.Right || w <= 0 || y != l.Bar.Top || h != l.Bar.Height() {
		t.Fatalf("lyrics popup: %d,%d %dx%d visible=%t", x, y, w, h, show)
	}
}

func TestTaskbarLayoutChange(t *testing.T) {
	layout := taskbarLayout{
		OK:          true,
		TaskbarHWND: 0x1001,
		DPI:         120,
		Bar:         taskbarRect{Left: 1920, Top: 1380, Right: 3840, Bottom: 1440},
		ChosenArea:  taskbarRect{Left: 1940, Top: 1380, Right: 2600, Bottom: 1440},
	}
	restarted := layout
	restarted.TaskbarHWND = 0x2002
	if taskbarLayoutsEqual(layout, restarted) {
		t.Fatal("expected TaskbarHWND change (Explorer restart) to trigger relayout")
	}
}

func TestTaskbarControlsIncludeHeartButton(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	btnSz, _, totalW := a.settings.taskbarControlSizes()
	if want := btnSz*4 + 8; totalW != want {
		t.Fatalf("expected 4-button strip width %v, got %v", want, totalW)
	}
	a.taskbar.hovered = true
	a.taskbar.ctrlReveal = 1
	a.taskbar.layout = taskbarLayout{
		OK:         true,
		DPI:        96,
		Bar:        taskbarRect{Left: 0, Top: 1032, Right: 1920, Bottom: 1080},
		ChosenArea: taskbarRect{Left: 0, Top: 1032, Right: 600, Bottom: 1080},
	}
	tr := &music.Track{ID: "123", Source: music.NetEase, Name: "测试歌曲"}
	a.pl.PlayQueue([]music.Track{*tr}, 0)

	tt := ui.NewTester(a.taskbarLyricsView, 360, 48)
	tt.Frame()
	if _, ok := tt.Find("喜欢"); !ok {
		if _, ok2 := tt.Find("取消喜欢"); !ok2 {
			t.Fatal("expected heart/like button rendered in taskbar controls")
		}
	}
	if _, ok := tt.Find("上一首"); !ok {
		t.Fatal("expected prev button rendered in taskbar controls")
	}
	if _, ok := tt.Find("播放或暂停"); !ok {
		t.Fatal("expected play/pause button rendered in taskbar controls")
	}
	if _, ok := tt.Find("下一首"); !ok {
		t.Fatal("expected next button rendered in taskbar controls")
	}
}
