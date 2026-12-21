package qq

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

func TestGuessYouLikeUsesPagedRadioEndpoint(t *testing.T) {
	var gotParam struct {
		ID        int     `json:"id"`
		Num       int     `json:"num"`
		From      int     `json:"from"`
		Firstplay int     `json:"firstplay"`
		SongIDs   []int64 `json:"song_ids"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Req0 struct {
				Module string          `json:"module"`
				Method string          `json:"method"`
				Param  json.RawMessage `json:"param"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Req0.Module != "music.radioProxy.MbTrackRadioSvr" || req.Req0.Method != "get_radio_track" {
			t.Fatalf("unexpected endpoint %s/%s", req.Req0.Module, req.Req0.Method)
		}
		if err := json.Unmarshal(req.Req0.Param, &gotParam); err != nil {
			t.Fatalf("decode params: %v", err)
		}
		_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"code":0,"tracks":[
			{"id":101,"mid":"qq-mid-1","name":"推荐歌曲","interval":215,"singer":[{"name":"歌手"}]},
			{"id":102,"mid":"qq-mid-2","name":"另一首","interval":180}
		]}}}`))
	}))
	defer srv.Close()
	old := playlistURL
	playlistURL = srv.URL
	t.Cleanup(func() { playlistURL = old })

	tracks, err := New("uin=123456; qm_keyst=Q_H_L_testtoken").GuessYouLike(context.Background(), 40, 2, []string{"101", "bad", "102", "101"})
	if err != nil {
		t.Fatalf("GuessYouLike failed: %v", err)
	}
	if gotParam.ID != 99 || gotParam.Num != 2 || gotParam.From != 40 || gotParam.Firstplay != 0 {
		t.Fatalf("unexpected paging params: %+v", gotParam)
	}
	if len(gotParam.SongIDs) != 2 || gotParam.SongIDs[0] != 101 || gotParam.SongIDs[1] != 102 {
		t.Fatalf("unexpected seed IDs: %v", gotParam.SongIDs)
	}
	if len(tracks) != 2 || tracks[0].Source != "qq" || tracks[0].ID != "qq-mid-1" || tracks[0].Extra[SongNumberKey] != "101" {
		t.Fatalf("unexpected recommended tracks: %+v", tracks)
	}
}

func TestGuessYouLikeAllowsAnonymousFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Comm map[string]any `json:"comm"`
			Req0 struct {
				Param struct {
					Firstplay int `json:"firstplay"`
				} `json:"param"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Comm["uin"] != "0" || req.Comm["authst"] != nil {
			t.Fatalf("anonymous request unexpectedly included account credentials: %v", req.Comm)
		}
		if req.Req0.Param.Firstplay != 1 {
			t.Fatalf("anonymous first request has firstplay=%d", req.Req0.Param.Firstplay)
		}
		_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"tracks":[
			{"id":201,"mid":"qq-fallback-1","name":"替代推荐"}
		]}}}`))
	}))
	defer srv.Close()
	old := playlistURL
	playlistURL = srv.URL
	t.Cleanup(func() { playlistURL = old })
	tracks, err := New("").GuessYouLike(context.Background(), 0, 20, nil)
	if err != nil || len(tracks) != 1 || tracks[0].ID != "qq-fallback-1" {
		t.Fatalf("anonymous fallback = %+v, %v", tracks, err)
	}
}

func TestGuessYouLikeRefSourceCachesStreamMetadata(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"tracks":[
			{"id":301,"mid":"qq-stream-mid","name":"后续播放","singer":[{"name":"歌手","mid":"singer-mid"}],"album":{"name":"专辑","mid":"album-mid"}}
		]}}}`))
	}))
	defer srv.Close()
	old := playlistURL
	playlistURL = srv.URL
	t.Cleanup(func() { playlistURL = old })

	source := New("").AsMusicSource()
	tracks, err := source.GuessYouLike(context.Background(), 0, 20, nil)
	if err != nil || len(tracks) != 1 {
		t.Fatalf("GuessYouLike = %+v, %v", tracks, err)
	}
	cached := source.lookupTrack("qq-stream-mid")
	if cached.ID != "qq-stream-mid" || cached.Extra[SongNumberKey] != "301" || cached.Extra["album_mid"] != "album-mid" {
		t.Fatalf("stream metadata was not cached: %+v", cached)
	}
	if string(tracks[0].Extra) == "" {
		t.Fatal("the returned track lost its source metadata")
	}
}

func TestDailySongsAuthAndParse(t *testing.T) {
	if _, err := New("").DailySongs(context.Background()); !errors.Is(err, music.ErrNoPermission) {
		t.Fatalf("expected ErrNoPermission without credentials, got %v", err)
	}

	var gotMethod string
	var gotDirID int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Req0 struct {
				Method string `json:"method"`
				Param  struct {
					DirID int `json:"dirid"`
				} `json:"param"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode req: %v", err)
		}
		gotMethod = req.Req0.Method
		gotDirID = req.Req0.Param.DirID
		_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"code":0,"songlist":[
			{"mid":"001qqDaily01","name":"晴天","interval":269,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"叶惠美","mid":"000MkMni19ClKG"}},
			{"mid":"","name":"无MID跳过"}
		]}}}`))
	}))
	defer srv.Close()
	old := playlistURL
	playlistURL = srv.URL
	t.Cleanup(func() { playlistURL = old })

	c := New("uin=123456; qm_keyst=Q_H_L_testtoken")
	tracks, err := c.DailySongs(context.Background())
	if err != nil {
		t.Fatalf("DailySongs failed: %v", err)
	}
	if gotMethod != "uniform_get_Dissinfo" || gotDirID != 202 {
		t.Fatalf("unexpected request method=%q dirid=%d", gotMethod, gotDirID)
	}
	if len(tracks) != 1 {
		t.Fatalf("expected 1 valid daily track, got %d", len(tracks))
	}
	if tracks[0].Source != "qq" || tracks[0].ID != "001qqDaily01" || tracks[0].Name != "晴天" || tracks[0].Artists[0] != "周杰伦" {
		t.Fatalf("unexpected track: %+v", tracks[0])
	}
}

func TestRecommendedPlaylistsAnonymousAndSignedIn(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Comm map[string]any `json:"comm"`
			Req0 struct {
				Module string `json:"module"`
				Method string `json:"method"`
			} `json:"req_0"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode req: %v", err)
		}
		if req.Req0.Module != "music.playlist.PlaylistSquare" || req.Req0.Method != "GetRecommendFeed" {
			t.Fatalf("unexpected req0: %+v", req.Req0)
		}
		if calls == 2 && req.Comm["authst"] == "" {
			t.Fatalf("expected signed-in call to send authst, got comm=%v", req.Comm)
		}
		_, _ = w.Write([]byte(`{"code":0,"req_0":{"code":0,"data":{"List":[
			{"Playlist":{"basic":{"tid":9012345678,"title":"华语深夜循环","song_cnt":42,"cover":{"big_url":"http://p.qpic.cn/qqrec1.jpg"},"creator":{"nick":"QQ精选"}}}},
			{"Playlist":{"basic":{"tid":0,"title":"无效歌单"}}}
		]}}}`))
	}))
	defer srv.Close()
	old := playlistURL
	playlistURL = srv.URL
	t.Cleanup(func() { playlistURL = old })

	// Anonymous call
	pls, err := New("").RecommendedPlaylists(context.Background(), 20)
	if err != nil {
		t.Fatalf("anonymous RecommendedPlaylists failed: %v", err)
	}
	if len(pls) != 1 || pls[0].ID != "9012345678" || pls[0].Name != "华语深夜循环" || pls[0].Cover != "http://p.qpic.cn/qqrec1.jpg" || pls[0].Update != "QQ 音乐" {
		t.Fatalf("unexpected anonymous playlists: %+v", pls)
	}

	// Signed-in call
	pls2, err := New("uin=123456; qm_keyst=Q_H_L_testtoken").RecommendedPlaylists(context.Background(), 10)
	if err != nil {
		t.Fatalf("signed-in RecommendedPlaylists failed: %v", err)
	}
	if len(pls2) != 1 || pls2[0].Owner != "QQ精选" || pls2[0].Count != 42 {
		t.Fatalf("unexpected signed-in playlists: %+v", pls2)
	}
}
