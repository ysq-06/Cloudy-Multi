package qq

import (
	"os"
	"path/filepath"
	"testing"
)

// 测试一律打到临时目录，不许碰真正的登录态。
func tempCookieFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "music3", "qq-cookie")
	old := cookieFile
	cookieFile = func() (string, error) { return p, nil }
	t.Cleanup(func() { cookieFile = old })
	return p
}

const sampleCookie = "uin=o0012345678; qm_keyst=ABCDEF0123456789; qqmusic_key=ABCDEF0123456789"

func TestSaveLoadClear(t *testing.T) {
	p := tempCookieFile(t)

	if got := LoadCookie(); got != "" {
		t.Fatalf("还没有文件时应返回空，得到 %q", got)
	}
	if err := SaveCookie(sampleCookie); err != nil {
		t.Fatal(err)
	}
	if got := LoadCookie(); got != sampleCookie {
		t.Fatalf("读回来的不一样：%q", got)
	}
	// 文件权限在 Windows 上由 ACL 决定，0600 不生效，这里只确认文件存在。
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("文件没写出来：%v", err)
	}
	if err := ClearCookie(); err != nil {
		t.Fatal(err)
	}
	if got := LoadCookie(); got != "" {
		t.Fatalf("退出后应为空，得到 %q", got)
	}
	// 重复删除不算错。
	if err := ClearCookie(); err != nil {
		t.Fatalf("文件不存在时不该报错：%v", err)
	}
}

func TestSaveEmptyRejected(t *testing.T) {
	tempCookieFile(t)
	if err := SaveCookie("   "); err == nil {
		t.Fatal("空串不该被写入")
	}
}

func TestUIN(t *testing.T) {
	cases := []struct{ cookie, want string }{
		{sampleCookie, "0012345678"},
		{"uin=123456; qm_keyst=x", "123456"},
		{"qm_keyst=x", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := UIN(c.cookie); got != c.want {
			t.Errorf("UIN(%q) = %q，想要 %q", c.cookie, got, c.want)
		}
	}
}
