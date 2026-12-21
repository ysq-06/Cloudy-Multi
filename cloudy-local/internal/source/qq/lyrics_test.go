package qq

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

// lyricStub 起一个假的旧版歌词接口，并让 musicu 接口返回失败以验证回退路径不碰外网。
func lyricStub(t *testing.T, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") == "" {
			t.Error("请求必须带 Referer（AC-13.1）")
		}
		if r.URL.Query().Get("songmid") == "" {
			t.Error("songmid 没带上")
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	musicuSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(musicuSrv.Close)
	old := lyricURL
	oldMusicu := lyricMusicuURL
	lyricURL = srv.URL
	lyricMusicuURL = musicuSrv.URL
	t.Cleanup(func() {
		lyricURL = old
		lyricMusicuURL = oldMusicu
	})
}

func lyricMusicuStub(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := lyricMusicuURL
	lyricMusicuURL = srv.URL
	t.Cleanup(func() { lyricMusicuURL = old })
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// REQ-013 AC-13.2：Base64 的 lyric 与 trans 都要解出来。
func TestLyricsDecodesBase64(t *testing.T) {
	body := `{"retcode":0,"code":0,"lyric":"` + b64("[00:01.00]第一句\n[00:02.00]第二句") +
		`","trans":"` + b64("[00:01.00]first\n[00:02.00]second") + `"}`
	lyricStub(t, body)

	got, err := New("").Lyrics(context.Background(), music.Track{ID: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 2 {
		t.Fatalf("想要 2 行，得到 %d", len(got.Lines))
	}
	if got.Lines[0].Text != "第一句" || got.Lines[0].Trans != "first" {
		t.Errorf("第一行不对：%+v", got.Lines[0])
	}
}

// 没有翻译轨时所有 Trans 为空。
func TestLyricsWithoutTranslation(t *testing.T) {
	lyricStub(t, `{"retcode":0,"code":0,"lyric":"`+b64("[00:01.00]只有主轨")+`"}`)
	got, err := New("").Lyrics(context.Background(), music.Track{ID: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 1 || got.Lines[0].Trans != "" {
		t.Errorf("不该有翻译：%+v", got.Lines)
	}
}

// 纯音乐：lyric 为空串，返回空结构而不是错误。
func TestLyricsEmptyIsNotAnError(t *testing.T) {
	lyricStub(t, `{"retcode":0,"code":0,"lyric":""}`)
	got, err := New("").Lyrics(context.Background(), music.Track{ID: "abc"})
	if err != nil {
		t.Fatalf("空歌词不该报错：%v", err)
	}
	if got == nil || len(got.Lines) != 0 {
		t.Fatalf("想要空歌词，得到 %+v", got)
	}
}

// AC-13.3：返回码非 0 要报错并带上码。
func TestLyricsBadRetcode(t *testing.T) {
	lyricStub(t, `{"retcode":-1901,"code":0}`)
	_, err := New("").Lyrics(context.Background(), music.Track{ID: "abc"})
	if err == nil || !strings.Contains(err.Error(), "-1901") {
		t.Fatalf("想要带返回码的错误，得到 %v", err)
	}
}

// Base64 坏了也要报错，不能静默当没有歌词。
func TestLyricsBrokenBase64(t *testing.T) {
	lyricStub(t, `{"retcode":0,"code":0,"lyric":"这不是base64!!"}`)
	_, err := New("").Lyrics(context.Background(), music.Track{ID: "abc"})
	if err == nil || !strings.Contains(err.Error(), "Base64") {
		t.Fatalf("想要 Base64 错误，得到 %v", err)
	}
}

// 优先走 musicu GetPlayLyricInfo 拉取主歌词与翻译轨，并剔除著作权声明行。
func TestLyricsMusicuDecodesTranslationAndStripsNotice(t *testing.T) {
	legacyCalled := false
	oldLegacy := lyricURL
	legacySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		legacyCalled = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(legacySrv.Close)
	lyricURL = legacySrv.URL
	t.Cleanup(func() { lyricURL = oldLegacy })

	lyricMusicuStub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("musicu 必须用 POST，得到 %s", r.Method)
		}
		if r.Header.Get("Referer") == "" {
			t.Error("musicu 请求必须带 Referer")
		}
		var req struct {
			Lyric struct {
				Module string `json:"module"`
				Method string `json:"method"`
				Param  struct {
					SongID  int64  `json:"songID"`
					SongMID string `json:"songMID"`
					Trans   int    `json:"trans"`
					Crypt   int    `json:"crypt"`
				} `json:"param"`
			} `json:"lyric"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("musicu 请求体不是 JSON: %v", err)
		}
		if req.Lyric.Module != "music.musichallSong.PlayLyricInfo" || req.Lyric.Method != "GetPlayLyricInfo" {
			t.Errorf("musicu 模块/方法不对: %+v", req.Lyric)
		}
		if req.Lyric.Param.SongID != 332026476 || req.Lyric.Param.SongMID != "000e1YOf3vlEC5" || req.Lyric.Param.Trans != 1 || req.Lyric.Param.Crypt != 0 {
			t.Errorf("musicu 参数不对: %+v", req.Lyric.Param)
		}
		main := "[00:00.00]君に夢中\n[00:13.16]君に夢中"
		trans := "[00:00.00]QQ音乐享有本翻译作品的著作权\n[00:13.14]为你痴迷"
		_, _ = w.Write([]byte(`{"code":0,"lyric":{"code":0,"data":{"lyric":"` + b64(main) + `","trans":"` + b64(trans) + `"}}}`))
	})

	got, err := New("").Lyrics(context.Background(), music.Track{
		ID:    "000e1YOf3vlEC5",
		Extra: map[string]string{SongNumberKey: "332026476"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if legacyCalled {
		t.Error("musicu 已返回主歌词时不应再请求旧接口")
	}
	if len(got.Lines) != 2 {
		t.Fatalf("想要 2 行，得到 %d: %+v", len(got.Lines), got.Lines)
	}
	if got.Lines[0].Trans != "" {
		t.Errorf("著作权声明应被剔除，得到 %q", got.Lines[0].Trans)
	}
	if got.Lines[1].Text != "君に夢中" || got.Lines[1].Trans != "为你痴迷" {
		t.Errorf("第二行不对: %+v", got.Lines[1])
	}
}
