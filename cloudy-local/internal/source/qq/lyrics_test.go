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
	"netease-music-mygo/internal/lyrics"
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

func TestLyricsStripsCompositeMidSuffix(t *testing.T) {
	lyricMusicuStub(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Lyric struct {
				Param struct {
					SongMID string `json:"songMID"`
				} `json:"param"`
			} `json:"lyric"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Lyric.Param.SongMID != "000GFGA02Syvxk" {
			t.Fatalf("songMID = %q, want 000GFGA02Syvxk", req.Lyric.Param.SongMID)
		}
		_, _ = w.Write([]byte(`{"code":0,"lyric":{"code":0,"data":{"lyric":"` + b64("[00:01.00]テスト") + `"}}}`))
	})
	got, err := New("").Lyrics(context.Background(), music.Track{ID: "000GFGA02Syvxk|003wgGRZ2YyY3q"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 1 || got.Lines[0].Text != "テスト" {
		t.Fatalf("unexpected lines: %+v", got.Lines)
	}
}

func TestLyricsMusicuDecodesQRCWithTransAndRoma(t *testing.T) {
	const (
		mainQRCHex = "57996F8F21D900E6FF94638FAC3EB6CB0315EFD05BDA18BDAC4A3B8C59F344BFE526895E55F886EADB5E8C3684191DEC0E60BD1C2AD5E58E47D0D5F221A6D0478DF74C0A1BB00D552C0AF789093C83ACA5FF3512C6F9907ABCDFC86D8B95FDA0507FB6EEED575DB698D44048CDFF99005E3A6058740727E50CF48D4F6F0CFD7299BA73CD59C7AC3CD4AF4155D49A8882EA5BAD22CF7BDFC70ADA2F9A9C98A46848CD3F524F7058BFABDF0ED838F3E151E0A389DA0A227688B30DF66F4D5BD38B0B67E20B57852D86"
		romaQRCHex = "5A1B39A529BB832F363DD80CE259F25E4C7A4A7059C7AED588F61760027DD6803CE5ACC7BAC91F9DD5162078FC512B792080D5FAD8A6BADEC226712B43C3236D8E3A009A3FA207087ECC4B87880875B269E6E12AA02392B634A6A443093AFDCBB59265986C23C51657C4E99D82F8CD8BB7A2498B63DFB560FB1F970066897B4247344BD7A5A01F7EE7C5F142850D23C900E09CCC1E1E6AE309D493196098DC339C4A5D42A2FD1111"
	)
	lyricMusicuStub(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Lyric struct {
				Param struct {
					QRC  int `json:"qrc"`
					Roma int `json:"roma"`
				} `json:"param"`
			} `json:"lyric"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Lyric.Param.QRC != 1 || req.Lyric.Param.Roma != 1 {
			t.Fatalf("expected qrc=1 roma=1, got %+v", req.Lyric.Param)
		}
		trans := "[00:01.00]TME享有本翻译作品的著作权\n[00:01.00]你是我的\n[00:04.00]天使"
		_, _ = w.Write([]byte(`{"code":0,"lyric":{"code":0,"data":{"qrc":1,"crypt":0,"lyric":"` + mainQRCHex + `","trans":"` + b64(trans) + `","roma":"` + romaQRCHex + `"}}}`))
	})

	rs := New("").AsMusicSource()
	refLy, err := rs.Lyrics(context.Background(), "004PjZLu3CjaYS")
	if err != nil {
		t.Fatal(err)
	}
	lines := lyrics.FromSource(refLy)
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %d: %+v", len(lines), lines)
	}
	if !lines[0].Timed || len(lines[0].Words) != 3 || lines[0].Text != "넌 나의" {
		t.Fatalf("unexpected line[0]: %+v", lines[0])
	}
	if lines[0].Translation != "你是我的" || lines[0].Roman != "neon na ui" {
		t.Fatalf("unexpected trans/roman on line[0]: %+v", lines[0])
	}
	if !lines[1].Timed || lines[1].Text != "Angel" || lines[1].Translation != "天使" || lines[1].Roman != "" {
		t.Fatalf("unexpected line[1]: %+v", lines[1])
	}
}

func TestLyricsMusicuRetriesWithZeroSongIDOnEmpty(t *testing.T) {
	var seenIDs []int64
	lyricMusicuStub(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Lyric struct {
				Param struct {
					SongID int64 `json:"songID"`
				} `json:"param"`
			} `json:"lyric"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		seenIDs = append(seenIDs, req.Lyric.Param.SongID)
		if req.Lyric.Param.SongID != 0 {
			_, _ = w.Write([]byte(`{"code":0,"lyric":{"code":0,"data":{"qrc":0,"lyric":""}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"lyric":{"code":0,"data":{"qrc":0,"lyric":"` + b64("[00:01.00]retried ok") + `"}}}`))
	})

	got, err := New("").Lyrics(context.Background(), music.Track{
		ID:    "004PjZLu3CjaYS",
		Extra: map[string]string{SongNumberKey: "101644886"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seenIDs) != 2 || seenIDs[0] != 101644886 || seenIDs[1] != 0 {
		t.Fatalf("expected retry with songID=0, got seenIDs=%v", seenIDs)
	}
	if len(got.Lines) != 1 || got.Lines[0].Text != "retried ok" {
		t.Fatalf("unexpected lines: %+v", got.Lines)
	}
}
