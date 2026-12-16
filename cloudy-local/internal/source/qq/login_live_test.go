package qq

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 真机验证：拿一个已经登录过的浏览器配置目录，看能不能从调试端口读回 cookie。
// 会短暂弹出一个浏览器窗口，跑完自己关掉。
func TestLoginLive(t *testing.T) {
	if os.Getenv("QQ_LOGIN_LIVE") != "1" {
		t.Skip("设置 QQ_LOGIN_LIVE=1 才跑")
	}
	profile, _ := filepath.Abs("../../../../qqmusic-spike/webprofile")
	if _, err := os.Stat(profile); err != nil {
		t.Skipf("没有可用的已登录配置：%v", err)
	}
	old := loginProfileDir
	loginProfileDir = func() (string, error) { return profile, nil }
	t.Cleanup(func() { loginProfileDir = old })

	start := time.Now()
	cookie, err := LoginWithBrowser(context.Background(), 40*time.Second)
	if err != nil {
		t.Fatalf("取登录态失败：%v", err)
	}
	uin, key, ok := parseCookie(cookie)
	if !ok || uin == "" || key == "" {
		t.Fatalf("cookie 不完整：%q", cookie)
	}
	t.Logf("用时 %v，uin 尾号 %s，key 长度 %d", time.Since(start).Round(time.Millisecond), uin[max(0, len(uin)-4):], len(key))
}
