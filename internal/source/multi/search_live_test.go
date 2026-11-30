package multi

import (
	"os"
	"testing"

	ncm "netease-music-mygo/internal/netease"
)

// 真网用例：从应用入口确认 QQ 结果不会被限流静默吞掉（REQ-022 AC-4）。
func TestSearchLiveMergesQQ(t *testing.T) {
	if os.Getenv("MULTI_LIVE") != "1" {
		t.Skip("设置 MULTI_LIVE=1 才跑真网用例")
	}
	b := Default()
	r, err := b.SearchPage("周杰伦", ncm.SearchSongs, 30, 0)
	if err != nil {
		t.Fatalf("搜索失败：%v", err)
	}
	qq, ne := 0, 0
	for _, s := range r.Songs {
		if s.ID < 0 {
			qq++
		} else {
			ne++
		}
	}
	t.Logf("total=%d netease=%d qq=%d", len(r.Songs), ne, qq)
	if qq == 0 {
		t.Fatal("合并结果里没有 QQ 曲目")
	}
}
