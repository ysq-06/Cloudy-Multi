package qq

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
)

const searchFixture = `{
 "req":{"code":0,"data":{"body":{"song":{"list":[
   {"mid":"0039MnYb0qxYhV","title":"晴天","interval":269,
    "singer":[{"name":"周杰伦"}],"album":{"name":"叶惠美","mid":"0024bjiL2aocxT"},
    "file":{"media_mid":"002A6j2q1tdUUP"}},
   {"mid":"","title":"没有 mid 的应被跳过","interval":0,"singer":[],"album":{"name":""}}
 ]}}}}
}`

func serve(t *testing.T, body string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// 搜索要把服务端结果翻成中性模型，Extra 里保留源私有字段。
// REQ-002 AC-2.1、AC-2.2。
func TestSearchParsesFixture(t *testing.T) {
	srv := serve(t, searchFixture, http.StatusOK)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	tracks, err := New("").Search(context.Background(), "晴天", music.KindSong, 5)
	if err != nil {
		t.Fatalf("搜索失败: %v", err)
	}
	if len(tracks) != 1 {
		t.Fatalf("想要 1 条（空 mid 的应跳过），得到 %d", len(tracks))
	}
	got := tracks[0]
	if got.Source != "qq" || got.ID != "0039MnYb0qxYhV" {
		t.Errorf("Source/ID 不对: %q %q", got.Source, got.ID)
	}
	if len(got.Artists) != 1 || got.Artists[0] != "周杰伦" {
		t.Errorf("歌手不对: %v", got.Artists)
	}
	// media_mid 要用响应里的真实值，不是 songmid（REQ-028）。
	if got.Extra["media_mid"] != "002A6j2q1tdUUP" {
		t.Errorf("Extra 的 media_mid 不是真实值: %v", got.Extra)
	}
	// 封面用专辑 mid 拼出，界面各行共用这个地址（REQ-026）。
	wantCover := "https://y.qq.com/music/photo_new/T002R800x800M0000024bjiL2aocxT.jpg"
	if got.Cover != wantCover {
		t.Errorf("封面地址不对：%q，想要 %q", got.Cover, wantCover)
	}
	if got.Extra["album_mid"] != "0024bjiL2aocxT" {
		t.Errorf("Extra 没留住专辑 mid: %v", got.Extra)
	}
}

// 没有专辑 mid 时封面留空，界面会画占位图，不能拼出一个坏地址。
func TestAlbumCoverEmpty(t *testing.T) {
	if got := albumCover(""); got != "" {
		t.Errorf("空 mid 应返回空封面，得到 %q", got)
	}
}

// 匿名搜索走 Lite + search_type=7，并解析 item_song（REQ-027）。
func TestSearchAnonymousUsesLite(t *testing.T) {
	var method, ua, cookie string
	var gotType int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Comm struct {
				App string `json:"tmeAppID"`
			} `json:"comm"`
			Req struct {
				Method string `json:"method"`
				Param  struct {
					SearchType int `json:"search_type"`
				} `json:"param"`
			} `json:"req"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		method, gotType = body.Req.Method, body.Req.Param.SearchType
		ua, cookie = r.Header.Get("User-Agent"), r.Header.Get("Cookie")
		_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"body":{"item_song":[{"mid":"abc","title":"晴天","interval":269,"singer":[{"name":"周杰伦"}],"album":{"name":"叶惠美","mid":"AMID"}}]}}}}`))
	}))
	t.Cleanup(srv.Close)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	tracks, err := New("").Search(context.Background(), "晴天", music.KindSong, 10)
	if err != nil {
		t.Fatal(err)
	}
	if method != "DoSearchForQQMusicLite" || gotType != 7 {
		t.Errorf("匿名应走 Lite + type=7，得到 %s / %d", method, gotType)
	}
	if ua != "okhttp/3.14.9" || cookie != "tmeLoginType=-1" {
		t.Errorf("匿名请求头不对：UA=%q Cookie=%q", ua, cookie)
	}
	if len(tracks) != 1 || tracks[0].Name != "晴天" {
		t.Fatalf("没解析到 item_song：%+v", tracks)
	}
}

// 2001 是短时限流，退避重试后应拿到结果，而不是让整个 QQ 源消失（REQ-022 AC-2）。
func TestSearchRetriesOnRateLimit(t *testing.T) {
	oldURL, oldDelay := searchURL, searchRetryDelay
	t.Cleanup(func() { searchURL, searchRetryDelay = oldURL, oldDelay })
	searchRetryDelay = time.Millisecond

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			_, _ = w.Write([]byte(`{"req":{"code":2001}}`))
			return
		}
		_, _ = w.Write([]byte(searchFixture))
	}))
	t.Cleanup(srv.Close)
	searchURL = srv.URL

	tracks, err := New("").Search(context.Background(), "晴天", music.KindSong, 5)
	if err != nil {
		t.Fatalf("重试后仍失败: %v", err)
	}
	if calls != 2 {
		t.Fatalf("应请求两次，得到 %d", calls)
	}
	if len(tracks) != 1 {
		t.Fatalf("应拿到 1 条曲目，得到 %d", len(tracks))
	}
}

// 服务端出错时要带上状态码，不能只回一个空列表。
// REQ-002 AC-2.3。
func TestSearchHTTPError(t *testing.T) {
	srv := serve(t, "nope", http.StatusInternalServerError)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	_, err := New("").Search(context.Background(), "x", music.KindSong, 1)
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("想要带状态码的错误，得到 %v", err)
	}
}

// 没 cookie 时取流要说"要登录"，不是"没权限"。
// REQ-003 AC-3.4。
func TestStreamNeedsLogin(t *testing.T) {
	c := New("")
	_, err := c.Stream(context.Background(), music.Track{Source: "qq", ID: "x"}, music.QualityStandard)
	if !errors.Is(err, music.ErrNeedLogin) {
		t.Fatalf("想要 ErrNeedLogin，得到 %v", err)
	}
}

// purl 为空是"账号没权限"，不是"没登录"。
// REQ-003 AC-3.3。
func TestStreamNoPermission(t *testing.T) {
	srv := serve(t, `{"req_0":{"code":0,"data":{"midurlinfo":[{"purl":""}],"sip":["http://x/"]}}}`, http.StatusOK)
	old := streamURL
	streamURL = srv.URL
	t.Cleanup(func() { streamURL = old })

	c := New("uin=o123456; qm_keyst=ABCDEFGH1234")
	_, err := c.Stream(context.Background(), music.Track{Source: "qq", ID: "x"}, music.QualityStandard)
	if !errors.Is(err, music.ErrNoPermission) {
		t.Fatalf("想要 ErrNoPermission，得到 %v", err)
	}
}

// media_mid 缺失时回退到 songmid，保证 filename 两段不空（REQ-028）。
func TestMediaMidOf(t *testing.T) {
	if got := mediaMidOf("REAL123", "SONGMID"); got != "REAL123" {
		t.Errorf("有真实 media_mid 应优先，得到 %q", got)
	}
	if got := mediaMidOf("", "SONGMID"); got != "SONGMID" {
		t.Errorf("缺失应回退 songmid，得到 %q", got)
	}
}

// 取流 filename 要两段：前缀 + songmid + media_mid（REQ-027）。
// 只送一段虽能拿到 purl，但 CDN 会 403。
func TestStreamFilenameHasMediaID(t *testing.T) {
	var gotFilename, gotCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Req0 struct {
				Param struct {
					Filename []string `json:"filename"`
				} `json:"param"`
			} `json:"req_0"`
		}
		_ = json.Unmarshal([]byte(r.URL.Query().Get("data")), &payload)
		gotFilename = strings.Join(payload.Req0.Param.Filename, ",")
		gotCookie = r.Header.Get("Cookie")
		_, _ = w.Write([]byte(`{"req_0":{"code":0,"data":{"midurlinfo":[{"purl":"M500abc.mp3"}],"sip":["https://cdn/"]}}}`))
	}))
	t.Cleanup(srv.Close)
	old := streamURL
	streamURL = srv.URL
	t.Cleanup(func() { streamURL = old })

	c := New("uin=o123456; qm_keyst=ABCDEFGH1234")
	tr := music.Track{Source: "qq", ID: "abc", Extra: map[string]string{"media_mid": "MEDIA123"}}
	if _, err := c.Stream(context.Background(), tr, music.QualityStandard); err != nil {
		t.Fatal(err)
	}
	if gotFilename != "M500abcMEDIA123.mp3" {
		t.Errorf("filename 应是两段，得到 %q", gotFilename)
	}
	if !strings.Contains(gotCookie, "qqmusic_uin=o123456") {
		t.Errorf("cookie 应带 qqmusic_uin，得到 %q", gotCookie)
	}
}

// media_mid 缺失时用 songmid 补位，不能拼出空的一段。
func TestStreamFilenameFallback(t *testing.T) {
	var gotFilename string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Req0 struct {
				Param struct {
					Filename []string `json:"filename"`
				} `json:"param"`
			} `json:"req_0"`
		}
		_ = json.Unmarshal([]byte(r.URL.Query().Get("data")), &payload)
		gotFilename = strings.Join(payload.Req0.Param.Filename, ",")
		_, _ = w.Write([]byte(`{"req_0":{"code":0,"data":{"midurlinfo":[{"purl":"M500abc.mp3"}],"sip":["https://cdn/"]}}}`))
	}))
	t.Cleanup(srv.Close)
	old := streamURL
	streamURL = srv.URL
	t.Cleanup(func() { streamURL = old })

	c := New("uin=o123456; qm_keyst=ABCDEFGH1234")
	if _, err := c.Stream(context.Background(), music.Track{Source: "qq", ID: "abc"}, music.QualityStandard); err != nil {
		t.Fatal(err)
	}
	if gotFilename != "M500abcabc.mp3" {
		t.Errorf("缺失 media_mid 应用 songmid 补位，得到 %q", gotFilename)
	}
}

// 有地址时要拼成完整 URL。
// REQ-003 AC-3.1。
func TestStreamOK(t *testing.T) {
	srv := serve(t, `{"req_0":{"code":0,"data":{"midurlinfo":[{"purl":"M500abc.mp3?vkey=1"}],"sip":["https://cdn/"]}}}`, http.StatusOK)
	old := streamURL
	streamURL = srv.URL
	t.Cleanup(func() { streamURL = old })

	c := New("uin=o123456; qm_keyst=ABCDEFGH1234")
	s, err := c.Stream(context.Background(), music.Track{Source: "qq", ID: "abc"}, music.QualityStandard)
	if err != nil {
		t.Fatalf("取流失败: %v", err)
	}
	if s.URL != "https://cdn/M500abc.mp3?vkey=1" || s.Format != "mp3" {
		t.Errorf("URL/格式不对: %+v", s)
	}
}

// 选无损时必须降级到 mp3，而不是报错。
//
// QQ 的无损是 .mflac 加密容器，本项目不碰；但设置里选「无损」是很常见的，
// 如果直接返回 ErrNotSupported，界面上所有 QQ 曲目都会变成红字播不了。
func TestStreamLosslessFallsBackToMP3(t *testing.T) {
	var tried []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := r.URL.Query().Get("data")
		switch {
		case strings.Contains(data, "M800"):
			tried = append(tried, "M800")
			_, _ = w.Write([]byte(`{"req_0":{"code":0,"data":{"midurlinfo":[{"purl":""}],"sip":["https://cdn/"]}}}`))
		case strings.Contains(data, "M500"):
			tried = append(tried, "M500")
			_, _ = w.Write([]byte(`{"req_0":{"code":0,"data":{"midurlinfo":[{"purl":"M500abc.mp3"}],"sip":["https://cdn/"]}}}`))
		default:
			t.Errorf("请求里没带音质前缀：%s", data)
		}
	}))
	t.Cleanup(srv.Close)
	old := streamURL
	streamURL = srv.URL
	t.Cleanup(func() { streamURL = old })

	c := New("uin=o123456; qm_keyst=ABCDEFGH1234")
	s, err := c.Stream(context.Background(), music.Track{Source: "qq", ID: "abc"}, music.QualityLossless)
	if err != nil {
		t.Fatalf("无损应降级而不是失败：%v", err)
	}
	if s.Quality != music.QualityStandard {
		t.Errorf("降级后要如实报音质，得到 %v", s.Quality)
	}
	if s.URL != "https://cdn/M500abc.mp3" {
		t.Errorf("URL 不对：%s", s.URL)
	}
	if strings.Join(tried, ",") != "M800,M500" {
		t.Errorf("应先试 320k 再试 128k，实际 %v", tried)
	}
}

// 320k 拿得到时就用 320k，不要多问一次 128k。
func TestStreamHighStopsAt320(t *testing.T) {
	var count int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		_, _ = w.Write([]byte(`{"req_0":{"code":0,"data":{"midurlinfo":[{"purl":"M800abc.mp3"}],"sip":["https://cdn/"]}}}`))
	}))
	t.Cleanup(srv.Close)
	old := streamURL
	streamURL = srv.URL
	t.Cleanup(func() { streamURL = old })

	c := New("uin=o123456; qm_keyst=ABCDEFGH1234")
	s, err := c.Stream(context.Background(), music.Track{Source: "qq", ID: "abc"}, music.QualityHigh)
	if err != nil {
		t.Fatal(err)
	}
	if s.Quality != music.QualityHigh || count != 1 {
		t.Errorf("应在一次请求内拿到 320k，实际 quality=%v count=%d", s.Quality, count)
	}
}

func TestStreamHiResFallsBackTo320Then128(t *testing.T) {
	got := candidates(music.QualityHiRes)
	if len(got) != 2 || got[0].prefix != "M800" || got[0].quality != music.QualityHigh || got[1].prefix != "M500" || got[1].quality != music.QualityStandard {
		t.Fatalf("unexpected Hi-Res fallback candidates: %+v", got)
	}
	if q := parseQQRefQuality("flac"); q != music.QualityLossless {
		t.Fatalf("parseQQRefQuality(flac) = %v, want lossless", q)
	}
}
