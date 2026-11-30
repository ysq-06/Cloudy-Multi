package qq

import (
	"context"
	"os"
	"testing"
)

func TestLivePlaylistAndCharts(t *testing.T) {
	if os.Getenv("MULTI_LIVE") != "1" {
		t.Skip("live")
	}
	c := New(os.Getenv("MUSIC3_QQ_COOKIE"))
	ctx := context.Background()

	pl, tracks, err := c.Playlist(ctx, "7011264346", 5)
	if err != nil {
		t.Fatalf("歌单失败：%v", err)
	}
	t.Logf("歌单：%s（%d 首，作者 %s）", pl.Name, pl.Count, pl.Owner)
	for i, tr := range tracks {
		if i >= 3 {
			break
		}
		t.Logf("  %s - %v (%s)", tr.Name, tr.Artists, tr.ID)
	}

	charts, err := c.Charts(ctx)
	if err != nil {
		t.Fatalf("榜单失败：%v", err)
	}
	t.Logf("榜单 %d 个", len(charts))
	for i, ch := range charts {
		if i >= 4 {
			break
		}
		t.Logf("  %s（%d 首）预览 %d 行", ch.Name, ch.Count, len(ch.Preview))
		if len(ch.Preview) > 0 {
			t.Logf("    1. %s  %s", ch.Preview[0].Name, ch.Preview[0].Artist)
		}
	}
}
