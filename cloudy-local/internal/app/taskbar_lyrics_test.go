package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTaskbarLyricsDefaultsAndHelpers(t *testing.T) {
	s := defaultSettings()
	if s.TaskbarLyrics {
		t.Fatal("expected TaskbarLyrics default false")
	}
	if !s.taskbarAutoSize() || !s.taskbarTwoLine() || !s.taskbarKaraoke() || !s.taskbarShowArt() || !s.taskbarShowControls() {
		t.Fatal("expected pointer-bool taskbar defaults to be true")
	}
	if s.taskbarScale() != 1 {
		t.Fatalf("expected default scale 1, got %v", s.taskbarScale())
	}
	oy, lg, ok := parsePairFloat("2.5，4.0")
	if !ok || oy != 2.5 || lg != 4.0 {
		t.Fatalf("parsePairFloat failed: (%v, %v, %v)", oy, lg, ok)
	}
	ml, mr, ok := parsePairInt("12, 24")
	if !ok || ml != 12 || mr != 24 {
		t.Fatalf("parsePairInt failed: (%v, %v, %v)", ml, mr, ok)
	}
	if appOrigin != "https://github.com/egoist/mygo-music" {
		t.Fatalf("expected updated appOrigin URL, got %q", appOrigin)
	}
}

func TestTaskbarLyricsTargetRectAndSubpageControls(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.TaskbarMaxWidth = 300
	a.settings.TaskbarMarginLeft = 10
	a.settings.TaskbarMarginRight = 10
	a.settings.TaskbarWinAlign = "right"
	layout := taskbarLayout{
		OK:         true,
		DPI:        96,
		Bar:        taskbarRect{Left: 0, Top: 1032, Right: 1920, Bottom: 1080},
		ChosenArea: taskbarRect{Left: 0, Top: 1032, Right: 600, Bottom: 1080},
	}
	x, y, w, h, vis := a.taskbarTargetRectPx(layout)
	if !vis || h != 48 || y != 1032 || w > 300 || x+w != 590 {
		t.Fatalf("unexpected target rect: x=%d y=%d w=%d h=%d vis=%v", x, y, w, h, vis)
	}

	a.settingsView.open = true
	a.settingsView.tab = settingsLyrics
	a.taskbar.subpage = true
	tt := ui.NewTester(a.settingsPanel, 1024, 760)
	tt.Frame()
	for _, want := range []string{
		"轮询频率", "任务栏区域", "窗口对齐", "内容对齐", "专辑图片对齐",
		"原文位置", "自适应尺寸", "颜色模式", "双行模式", "卡拉 OK 模式",
		"隐藏翻译和音译", "仅显示歌曲信息", "自动隐藏", "字号缩放", "字体家族",
		"歌词过渡", "专辑图片", "控制按钮", "纵向调整", "自定义最大宽度",
		"自定义边距", "任务栏区域测试",
	} {
		if !tt.HasText(want) {
			t.Errorf("taskbar lyrics settings subpage missing control %q", want)
		}
	}
}
