package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

func TestRefSourceLikeResolvesMIDAndWritesLikedPlaylist(t *testing.T) {
	var calls []struct {
		Module string         `json:"module"`
		Method string         `json:"method"`
		Param  map[string]any `json:"param"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request: %v", err)
		}
		if r.URL.Query().Get("encoding") == "ag-1" {
			raw, err = decodeAG1Request(raw)
			if err != nil {
				t.Fatalf("decrypt request: %v", err)
			}
		}
		var body struct {
			Req0 struct {
				Module string         `json:"module"`
				Method string         `json:"method"`
				Param  map[string]any `json:"param"`
			} `json:"req_0"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		calls = append(calls, struct {
			Module string         `json:"module"`
			Method string         `json:"method"`
			Param  map[string]any `json:"param"`
		}{body.Req0.Module, body.Req0.Method, body.Req0.Param})
		switch body.Req0.Method {
		case "get_song_detail_yqq":
			_, _ = fmt.Fprint(w, `{"code":0,"req_0":{"code":0,"data":{"track_info":{"id":987654321}}}}`)
		case "AddSonglist":
			_, _ = w.Write(encodeAG1Response([]byte(`{"code":0,"req_0":{"code":0,"data":{"retCode":0}}}`)))
		default:
			t.Errorf("unexpected QQ method %q", body.Req0.Method)
			_, _ = fmt.Fprint(w, `{"code":0,"req_0":{"code":0}}`)
		}
	}))
	defer srv.Close()
	old := playlistURL
	playlistURL = srv.URL
	t.Cleanup(func() { playlistURL = old })
	oldSignedURL := signedMutationURL
	signedMutationURL = srv.URL
	t.Cleanup(func() { signedMutationURL = oldSignedURL })

	source := New("uin=123456; qm_keyst=test-key").AsMusicSource()
	if err := source.Like(context.Background(), "qq-track-mid", true); err != nil {
		t.Fatalf("Like by MID failed: %v", err)
	}
	if len(calls) != 2 || calls[0].Method != "get_song_detail_yqq" || calls[1].Method != "AddSonglist" {
		t.Fatalf("unexpected QQ like requests: %+v", calls)
	}
	if got := calls[1].Param["dirId"]; got != float64(LikedDirID) {
		t.Fatalf("like request dirId = %v, want %d", got, LikedDirID)
	}
	items, ok := calls[1].Param["v_songInfo"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("like request song info = %#v", calls[1].Param["v_songInfo"])
	}
	song, ok := items[0].(map[string]any)
	if !ok || song["songId"] != float64(987654321) || song["songType"] != float64(0) {
		t.Fatalf("like request song = %#v", items[0])
	}
}

func TestAddSongsToPlaylistReportsNestedQQError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(encodeAG1Response([]byte(`{"code":0,"req_0":{"code":0,"data":{"retCode":1001,"msg":"收藏失败"}}}`)))
	}))
	defer srv.Close()
	old := playlistURL
	playlistURL = srv.URL
	t.Cleanup(func() { playlistURL = old })
	oldSignedURL := signedMutationURL
	signedMutationURL = srv.URL
	t.Cleanup(func() { signedMutationURL = oldSignedURL })
	track := music.Track{ID: "qq-mid", Extra: map[string]string{SongNumberKey: "123"}}
	err := New("uin=123456; qm_keyst=test-key").AddSongsToPlaylist(context.Background(), LikedDirID, []music.Track{track})
	if err == nil || !strings.Contains(err.Error(), "收藏失败") {
		t.Fatalf("expected nested QQ error detail, got %v", err)
	}
}

func TestUserPlaylistsReadWrite(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request: %v", err)
		}
		signed := r.URL.Query().Get("encoding") == "ag-1"
		if signed {
			raw, err = decodeAG1Request(raw)
			if err != nil {
				t.Fatalf("decrypt request: %v", err)
			}
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decode req: %v", err)
		}
		req0, _ := body["req_0"].(map[string]any)
		method, _ := req0["method"].(string)
		methods = append(methods, method)
		switch method {
		case "GetPlaylistByUin":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"req_0": map[string]any{
					"code": 0,
					"data": map[string]any{
						"v_playlist": []map[string]any{
							{"dirId": 17, "tid": 8908191449, "dirName": "华语", "songNum": 26, "picUrl": "https://p/1.jpg"},
							{"dirId": 201, "tid": 2043527385, "dirName": "我喜欢", "songNum": 370, "picUrl": "https://p/like.jpg"},
						},
					},
				},
			})
		case "AddPlaylist":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"req_0": map[string]any{
					"code": 0,
					"data": map[string]any{
						"result": map[string]any{"dirId": 33, "tid": 99887766},
					},
				},
			})
		default:
			reply, _ := json.Marshal(map[string]any{
				"code":  0,
				"req_0": map[string]any{"code": 0},
			})
			if signed {
				reply = encodeAG1Response(reply)
			}
			_, _ = w.Write(reply)
		}
	}))
	defer srv.Close()

	origURL := playlistURL
	playlistURL = srv.URL
	defer func() { playlistURL = origURL }()
	oldSignedURL := signedMutationURL
	signedMutationURL = srv.URL
	defer func() { signedMutationURL = oldSignedURL }()

	c := New("uin=o123456; qm_keyst=testkey")
	pls, err := c.UserPlaylists(context.Background())
	if err != nil {
		t.Fatalf("UserPlaylists failed: %v", err)
	}
	if len(pls) != 2 || !pls[0].IsLiked || pls[0].DirID != LikedDirID || pls[1].Name != "华语" {
		t.Fatalf("unexpected playlists order/content: %+v", pls)
	}

	created, err := c.CreatePlaylist(context.Background(), "夜间电台")
	if err != nil || created.DirID != 33 || created.TID != 99887766 {
		t.Fatalf("CreatePlaylist failed: pl=%+v err=%v", created, err)
	}

	if err := c.RenamePlaylist(context.Background(), LikedDirID, "改名"); err == nil {
		t.Fatal("expected renaming liked playlist to fail")
	}
	if err := c.RenamePlaylist(context.Background(), 33, "清晨电台"); err != nil {
		t.Fatalf("RenamePlaylist failed: %v", err)
	}

	if err := c.DeletePlaylist(context.Background(), LikedDirID); err == nil {
		t.Fatal("expected deleting liked playlist to fail")
	}
	if err := c.DeletePlaylist(context.Background(), 33); err != nil {
		t.Fatalf("DeletePlaylist failed: %v", err)
	}

	tr := music.Track{Source: "qq", ID: "0039MnYb0qxYhV", Extra: map[string]string{SongNumberKey: "97773"}}
	if err := c.AddSongsToPlaylist(context.Background(), 17, []music.Track{tr}); err != nil {
		t.Fatalf("AddSongsToPlaylist failed: %v", err)
	}
	if err := c.RemoveSongsFromPlaylist(context.Background(), 17, []music.Track{tr}); err != nil {
		t.Fatalf("RemoveSongsFromPlaylist failed: %v", err)
	}
	ref := c.AsMusicSource()
	refPls, err := ref.Playlists(context.Background())
	if err != nil {
		t.Fatalf("QQ source Playlists failed: %v", err)
	}
	if len(refPls) != 2 || !refPls[0].Fixed || refPls[0].URL == "" || refPls[1].URL != "https://y.qq.com/n/ryqq/playlist/"+refPls[1].ID {
		t.Fatalf("unexpected QQ ref playlists: %+v", refPls)
	}
	if err := ref.RenamePlaylist(context.Background(), refPls[1].ID, "晚风歌单"); err != nil {
		t.Fatalf("QQ source RenamePlaylist failed: %v", err)
	}
	if err := ref.RenamePlaylist(context.Background(), refPls[0].ID, "改名"); err == nil {
		t.Fatal("expected QQ source RenamePlaylist on liked playlist to fail")
	}
	if err := ref.DeletePlaylist(context.Background(), refPls[1].ID); err != nil {
		t.Fatalf("QQ source DeletePlaylist failed: %v", err)
	}
	if err := ref.DeletePlaylist(context.Background(), refPls[0].ID); err == nil {
		t.Fatal("expected QQ source DeletePlaylist on liked playlist to fail")
	}
	if !ref.Can("like") {
		t.Fatal("QQ source must advertise song likes")
	}
	if err := ref.Like(context.Background(), "97773", true); err != nil {
		t.Fatalf("QQ source Like failed: %v", err)
	}
	if err := ref.Like(context.Background(), "97773", false); err != nil {
		t.Fatalf("QQ source Unlike failed: %v", err)
	}
}
