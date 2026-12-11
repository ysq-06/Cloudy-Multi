package app

import (
	"testing"

	"netease-music-mygo/internal/netease"
)

func TestQQQualityBadge(t *testing.T) {
	for level, want := range map[string]string{"standard": "128 kbps", "exhigh": "320 kbps", "lossless": ""} {
		got, _ := qualityTier(&netease.Stream{Source: "qq", Level: level}, 96000, 24)
		if got != want {
			t.Errorf("档位 %q 显示为 %q，预期 %q", level, got, want)
		}
	}
	if got, _ := qualityTier(&netease.Stream{Source: "qq", Level: "lossless", Type: "flac"}, 48000, 24); got != "SQ FLAC" {
		t.Fatalf("实际 QQ FLAC 未标为 SQ：%q", got)
	}
	previous := qqSQExperiment
	qqSQExperiment = "off"
	t.Cleanup(func() { qqSQExperiment = previous })
	a := &app{settings: settings{Quality: "hires", QQQuality: "standard"}}
	menu := a.qqQualityAction()
	if len(menu.sub) != 1 || len(menu.sub[0]) != 2 || !menu.sub[0][0].checked || menu.sub[0][1].checked {
		t.Fatalf("QQ 菜单未选中自己的标准档：%+v", menu)
	}
}

func TestQQFLACRequiresCurrentTrack(t *testing.T) {
	previous := qqSQExperiment
	t.Cleanup(func() { qqSQExperiment = previous })
	qqSQExperiment = "on"
	a := &app{settings: settings{QQQuality: "standard", Quality: "hires"}}
	menu := a.qqQualityAction()
	if len(menu.sub[0]) != 3 || menu.sub[0][2].label != "SQ 无损（实验）" {
		t.Fatal("实验版音质菜单缺少 SQ 或列出额外档位")
	}
	menu.sub[0][2].do()
	if a.settings.QQQuality != "standard" || a.settings.Quality != "hires" || a.toast != "请先播放一首 QQ 音乐曲目，再验证 SQ" {
		t.Fatalf("没有当前 QQ 曲目时的设置或提示不正确：%q", a.toast)
	}
}
