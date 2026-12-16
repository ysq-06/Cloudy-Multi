package qq

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestSessionPersistenceAndLegacy(t *testing.T) {
	p := tempCookieFile(t)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(sampleCookie), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadSession(); got.Cookie != sampleCookie || !got.ExpiresAt.IsZero() {
		t.Fatalf("legacy load: %#v", got)
	}
	expires := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	want := Session{Cookie: sampleCookie, ExpiresAt: expires}
	if err := SaveSession(want); err != nil {
		t.Fatal(err)
	}
	if got := LoadSession(); got != want {
		t.Fatalf("round trip: %#v", got)
	}
	if got := LoadCookie(); got != sampleCookie {
		t.Fatalf("legacy wrapper: %q", got)
	}
	if err := SaveCookie(sampleCookie); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != sampleCookie {
		t.Fatalf("expiry-free write should keep legacy format: %q", b)
	}
}

func TestSessionExpired(t *testing.T) {
	now := time.Now()
	if (Session{}).Expired(now) {
		t.Fatal("unknown expiry is not expired")
	}
	if !(Session{ExpiresAt: now}).Expired(now) {
		t.Fatal("expiry at now should be expired")
	}
	if (Session{ExpiresAt: now.Add(time.Second)}).Expired(now) {
		t.Fatal("future expiry is valid")
	}
}

func TestOfficialQQPageAndCDPExpirySentinels(t *testing.T) {
	for _, raw := range []string{"https://y.qq.com/", "https://Y.QQ.COM/path"} {
		if !officialQQPage(raw) {
			t.Errorf("expected official URL: %q", raw)
		}
	}
	for _, raw := range []string{"http://y.qq.com/", "https://evilqq.com/", "https://y.qq.com.evil.test/", "https://sub.y.qq.com/", "not a url"} {
		if officialQQPage(raw) {
			t.Errorf("accepted non-official URL: %q", raw)
		}
	}
	for _, seconds := range []float64{-1, 0, 253402300799, math.NaN(), math.Inf(1)} {
		if got := sessionExpiryFromCDP(seconds); !got.IsZero() {
			t.Errorf("sentinel %v produced expiry %v", seconds, got)
		}
	}
	if got := sessionExpiryFromCDP(1700000000); !got.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("valid expiry = %v", got)
	}
}
