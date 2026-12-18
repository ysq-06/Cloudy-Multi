package qq

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

// lyricStub 起一个假的歌词接口，回放给定的 JSON。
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
	old := lyricURL
	lyricURL = srv.URL
	t.Cleanup(func() { lyricURL = old })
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
