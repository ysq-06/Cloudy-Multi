package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestSessionNickAvatarPersistenceAndProfileFetch(t *testing.T) {
	tempCookieFile(t)
	want := Session{
		Cookie:    sampleCookie,
		Nick:      "听歌玩家",
		AvatarURL: "https://q1.qlogo.cn/g?b=qq&nk=12345678&s=100",
	}
	if err := SaveSession(want); err != nil {
		t.Fatal(err)
	}
	if got := LoadSession(); got != want {
		t.Fatalf("LoadSession() = %+v, want %+v", got, want)
	}

	if DefaultAvatarURL("o0012345678") != "https://q1.qlogo.cn/g?b=qq&nk=12345678&s=100" {
		t.Fatalf("unexpected default QQ avatar: %q", DefaultAvatarURL("o0012345678"))
	}
	if DefaultAvatarURL("1152921504606846976") != "" {
		t.Fatal("synthetic WeChat musicid should not generate qlogo QQ avatar")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":0,"data":{"creator":{"nick":"微信昵称","headpic":"http://thirdwx.qlogo.cn/mmopen/abc/132"}}}`))
	}))
	defer srv.Close()
	oldProfileURL := profileURL
	profileURL = srv.URL
	t.Cleanup(func() { profileURL = oldProfileURL })

	c := New("uin=1152921504606846976; qm_keyst=K123; qqmusic_key=K123")
	nick, avatar, err := c.FetchUserProfile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if nick != "微信昵称" || avatar != "https://thirdwx.qlogo.cn/mmopen/abc/132" {
		t.Fatalf("FetchUserProfile = (%q, %q), unexpected", nick, avatar)
	}
	acc, err := c.AsMusicSource().Account(context.Background())
	if err != nil || acc.Name != "微信昵称" || acc.ImageURL != "https://thirdwx.qlogo.cn/mmopen/abc/132" {
		t.Fatalf("Account() = %+v err=%v", acc, err)
	}
}

func TestFetchUserProfileThreeTierFallback(t *testing.T) {
	t.Run("tier1 musicu GetLoginUserInfo", func(t *testing.T) {
		var gotGTK float64
		var gotModule, gotMethod string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Comm struct {
					GTK float64 `json:"g_tk"`
				} `json:"comm"`
				Req0 struct {
					Module string `json:"module"`
					Method string `json:"method"`
				} `json:"req_0"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotGTK = body.Comm.GTK
			gotModule = body.Req0.Module
			gotMethod = body.Req0.Method
			w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"info":{"nick":"音乐玩家","logo":"http://thirdqq.qlogo.cn/g?b=sdk&k=xyz"}}}}`))
		}))
		defer srv.Close()
		oldMusicu := profileMusicuURL
		oldProfile := profileURL
		profileMusicuURL = srv.URL
		profileURL = srv.URL + "/unused"
		t.Cleanup(func() {
			profileMusicuURL = oldMusicu
			profileURL = oldProfile
		})

		c := New("uin=123456; qm_keyst=KEY12345; qqmusic_key=KEY12345")
		nick, avatar, err := c.FetchUserProfile(context.Background())
		if err != nil {
			t.Fatalf("FetchUserProfile: %v", err)
		}
		if gotModule != "music.UserInfo.userInfoServer" || gotMethod != "GetLoginUserInfo" {
			t.Fatalf("unexpected musicu call: %s.%s", gotModule, gotMethod)
		}
		if int(gotGTK) != hash33("KEY12345", 5381) {
			t.Fatalf("g_tk = %v, want %d", gotGTK, hash33("KEY12345", 5381))
		}
		if nick != "音乐玩家" || avatar != "https://thirdqq.qlogo.cn/g?b=sdk&k=xyz" {
			t.Fatalf("got (%q, %q)", nick, avatar)
		}
	})

	t.Run("tier2 homepage CGI with g_tk and reqfrom", func(t *testing.T) {
		var gotQuery url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				w.Write([]byte(`{"code":0,"req_0":{"code":1000,"data":{}}}`))
				return
			}
			gotQuery = r.URL.Query()
			w.Write([]byte(`{"code":0,"data":{"creator":{"nick":"主页昵称","headpic":"http://q1.qlogo.cn/g?b=qq&nk=123456&s=100"}}}`))
		}))
		defer srv.Close()
		oldMusicu := profileMusicuURL
		oldProfile := profileURL
		profileMusicuURL = srv.URL + "/musicu"
		profileURL = srv.URL + "/homepage"
		t.Cleanup(func() {
			profileMusicuURL = oldMusicu
			profileURL = oldProfile
		})

		c := New("uin=123456; qm_keyst=KEYHOME; qqmusic_key=KEYHOME")
		nick, avatar, err := c.FetchUserProfile(context.Background())
		if err != nil {
			t.Fatalf("FetchUserProfile: %v", err)
		}
		if gotQuery.Get("reqfrom") != "1" || gotQuery.Get("reqtype") != "0" || gotQuery.Get("g_tk") != fmt.Sprint(hash33("KEYHOME", 5381)) {
			t.Fatalf("unexpected homepage query: %v", gotQuery)
		}
		if nick != "主页昵称" || avatar != "https://q1.qlogo.cn/g?b=qq&nk=123456&s=100" {
			t.Fatalf("got (%q, %q)", nick, avatar)
		}
	})

	t.Run("tier3 own playlist creator fallback", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				w.Write([]byte(`{"code":1000,"data":{}}`))
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if r0, ok := body["req_0"].(map[string]any); ok {
				if r0["method"] == "GetLoginUserInfo" {
					w.Write([]byte(`{"code":0,"req_0":{"code":1000,"data":{}}}`))
					return
				}
				if r0["method"] == "GetPlaylistByUin" {
					w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"v_playlist":[{"dirId":201,"tid":987654321,"dirName":"我喜欢","songNum":10}]}}}`))
					return
				}
			}
			if r1, ok := body["req_1"].(map[string]any); ok && r1["method"] == "uniform_get_Dissinfo" {
				w.Write([]byte(`{"code":0,"req_1":{"code":0,"data":{"code":0,"dirinfo":{"creator":{"nick":"歌单昵称","headurl":"http://y.qq.com/avatar.jpg"}}}}}`))
				return
			}
			w.Write([]byte(`{"code":1000}`))
		}))
		defer srv.Close()
		oldMusicu := profileMusicuURL
		oldProfile := profileURL
		oldPlaylist := playlistURL
		profileMusicuURL = srv.URL + "/musicu"
		profileURL = srv.URL + "/homepage"
		playlistURL = srv.URL + "/playlist"
		t.Cleanup(func() {
			profileMusicuURL = oldMusicu
			profileURL = oldProfile
			playlistURL = oldPlaylist
		})

		c := New("uin=123456; qm_keyst=KEYPL; qqmusic_key=KEYPL")
		nick, avatar, err := c.FetchUserProfile(context.Background())
		if err != nil {
			t.Fatalf("FetchUserProfile: %v", err)
		}
		if nick != "歌单昵称" || avatar != "https://y.qq.com/avatar.jpg" {
			t.Fatalf("got (%q, %q)", nick, avatar)
		}
	})
}
