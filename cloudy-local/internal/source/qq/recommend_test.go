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
