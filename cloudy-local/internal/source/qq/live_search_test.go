package qq

import (
	"context"
	"os"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

// 真网用例：验证带上登录态之后搜索是否还会被 2001 拦。
func TestLiveSearch(t *testing.T) {
	if os.Getenv("MULTI_LIVE") != "1" {
		t.Skip("设置 MULTI_LIVE=1 才跑真网用例")
	}
	cookie := os.Getenv("MUSIC3_QQ_COOKIE")
	t.Logf("cookie 长度 %d", len(cookie))
	c := New(cookie)
	tracks, err := c.Search(context.Background(), "晴天", music.KindSong, 5)
	if err != nil {
		t.Fatalf("搜索失败：%v", err)
	}
	t.Logf("返回 %d 条", len(tracks))
	for i, tr := range tracks {
		if i >= 3 {
			break
		}
		t.Logf("  %s - %v (id=%s)", tr.Name, tr.Artists, tr.ID)
	}
}
