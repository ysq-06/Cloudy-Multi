package multi

import (
	"os"
	"strings"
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
			if !strings.Contains(s.Album.PicURL, "y.qq.com") {
				t.Errorf("QQ 曲目应有封面：%s - %s", s.Name, s.Album.PicURL)
			}
		} else {
			ne++
		}
	}
	t.Logf("total=%d netease=%d qq=%d", len(r.Songs), ne, qq)
	if qq == 0 {
		t.Fatal("合并结果里没有 QQ 曲目")
	}
	// 2+2：第 3、4 条应该是 QQ。
	if len(r.Songs) >= 4 {
		if r.Songs[2].ID >= 0 || r.Songs[3].ID >= 0 {
			t.Errorf("第 3、4 条应是 QQ（2+2 交错），实际 %v %v", r.Songs[2].ID, r.Songs[3].ID)
		}
	}
}

// 真网用例：单源开关只返回对应源的曲目（REQ-025）。
func TestSearchLiveSourceModes(t *testing.T) {
	if os.Getenv("MULTI_LIVE") != "1" {
		t.Skip("设置 MULTI_LIVE=1 才跑真网用例")
	}
	for _, mode := range []string{ModeNetease, ModeQQ} {
		b := Default()
		b.SetSearchMode(mode)
		r, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)
		if err != nil {
			t.Fatalf("%s 模式搜索失败：%v", mode, err)
		}
		if len(r.Songs) == 0 {
			t.Fatalf("%s 模式没有结果", mode)
		}
		for _, s := range r.Songs {
			if mode == ModeNetease && s.ID < 0 {
				t.Fatal("只看网易云却出现 QQ 曲目")
			}
			if mode == ModeQQ && s.ID >= 0 {
				t.Fatal("只看 QQ 却出现网易云曲目")
			}
		}
		t.Logf("%s 模式 %d 条", mode, len(r.Songs))
	}
}
