package netease

import (
	"context"
	"os"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

// 这个用例走真网，验证适配器确实能用 Cloudy 自己的包取到数据。
// 默认跳过：常规 go test 不该依赖网络。
func TestAdapterLive(t *testing.T) {
	if os.Getenv("MULTI_LIVE") != "1" {
		t.Skip("设置 MULTI_LIVE=1 才跑真网用例")
	}
	ctx := context.Background()
	c := New()

	tracks, err := c.Search(ctx, "晴天", music.KindSong, 3)
	if err != nil {
		t.Fatalf("搜索失败：%v", err)
	}
	if len(tracks) == 0 {
		t.Fatal("搜索没有结果")
	}
	first := tracks[0]
	t.Logf("搜索首条：%s - %v (id=%s, fee=%s)", first.Name, first.Artists, first.ID, first.Extra["fee"])
	if first.Source != "netease" || first.ID == "" {
		t.Fatalf("字段不对：%+v", first)
	}

	// 找一首能播的：付费曲目会返回 ErrNoPermission，那是正确行为，换下一首。
	var played *music.Stream
	for _, tr := range tracks {
		s, err := c.Stream(ctx, tr, music.QualityStandard)
		if err == nil {
			played = s
			t.Logf("取流成功：%s -> %s", tr.Name, s.URL[:min(60, len(s.URL))])
			break
		}
		t.Logf("取流跳过 %s：%v", tr.Name, err)
	}
	if played == nil {
		t.Log("三首都拿不到地址（可能都是付费曲目），不判失败")
	}

	ly, err := c.Lyrics(ctx, first)
	if err != nil {
		t.Fatalf("歌词失败：%v", err)
	}
	t.Logf("歌词行数：%d", len(ly.Lines))
	if len(ly.Lines) == 0 {
		t.Log("这首没有歌词，不判失败")
	}
}
