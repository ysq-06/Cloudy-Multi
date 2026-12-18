package qq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

func TestUserPlaylistsReadWrite(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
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
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":  0,
				"req_0": map[string]any{"code": 0},
			})
		}
	}))
	defer srv.Close()

	origURL := playlistURL
	playlistURL = srv.URL
	defer func() { playlistURL = origURL }()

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
}
