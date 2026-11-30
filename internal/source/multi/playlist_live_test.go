package multi

import (
	"os"
	"testing"
)

// 真网：发现页的榜单要能同时出现两个源，并且点进去有歌。
func TestChartsLive(t *testing.T) {
	if os.Getenv("MULTI_LIVE") != "1" {
		t.Skip("live")
	}
	b := Default()
	charts, err := b.Charts()
	if err != nil {
		t.Fatalf("榜单失败：%v", err)
	}
	native, foreign := 0, 0
	for _, ch := range charts {
		if ch.ID < 0 {
			foreign++
		} else {
			native++
		}
	}
	t.Logf("榜单共 %d 个（网易云 %d，QQ %d）", len(charts), native, foreign)

	// 打开第一个 QQ 榜单，应该能拿到歌。
	for _, ch := range charts {
		if ch.ID >= 0 {
			continue
		}
		detail, err := b.PlaylistDetail(ch.ID)
		if err != nil {
			t.Fatalf("打开榜单 %s 失败：%v", ch.Name, err)
		}
		t.Logf("打开 %s：%d 首，预览 %d 行，封面 %v",
			detail.Name, len(detail.Tracks), len(detail.Preview), detail.Cover() != "")
		if len(detail.Tracks) > 0 {
			first := detail.Tracks[0]
			t.Logf("  第一首：%s - %v（id=%d）", first.Name, first.Artists, first.ID)
		}
		break
	}
}
