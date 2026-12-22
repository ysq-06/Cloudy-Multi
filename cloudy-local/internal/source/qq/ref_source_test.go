package qq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"netease-music-mygo/internal/music"
)

func TestRefSourceAnonymousSearchAndKinds(t *testing.T) {
	var seenMethods []string
	var seenLimits []int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Req struct {
				Method string `json:"method"`
				Param  struct {
					NumPerPage int `json:"num_per_page"`
					SearchType int `json:"search_type"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		seenMethods = append(seenMethods, body.Req.Method)
		seenLimits = append(seenLimits, body.Req.Param.NumPerPage)

		switch body.Req.Param.SearchType {
		case 7, 0:
			// Anonymous Lite returns empty on first call to exercise Desktop fallback,
			// or returns item_song when Desktop isn't forced.
			if body.Req.Method == "DoSearchForQQMusicLite" {
				_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"body":{"item_song":[]}}}}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"req":{"code":0,"data":{"body":{"song":{"list":[
					{"mid":"0039MnYb0qxYhV","title":"晴天","interval":269,
					 "singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],
					 "album":{"name":"叶惠美","mid":"0024bjiL2aocxT"},
					 "file":{"media_mid":"002A6j2q1tdUUP"}}
				]}}}}
			}`))
		case 1:
			_, _ = w.Write([]byte(`{
				"req":{"code":0,"data":{"body":{"singer":{"list":[
					{"singerMID":"0025NhlN2yWrP4","singerName":"周杰伦","songNum":420}
				]}}}}
			}`))
		case 2:
			_, _ = w.Write([]byte(`{
				"req":{"code":0,"data":{"body":{"album":{"list":[
					{"albumMID":"0024bjiL2aocxT","albumName":"叶惠美","singerName":"周杰伦","singerMID":"0025NhlN2yWrP4","publicTime":"2003-07-31"}
				]}}}}
			}`))
		case 3:
			_, _ = w.Write([]byte(`{
				"req":{"code":0,"data":{"body":{"songlist":{"list":[
					{"dissid":"123456","dissname":"周杰伦精选","imgurl":"https://img/pl.jpg","song_count":"25","creator":{"name":"Cloudy"}}
				]}}}}
			}`))
		default:
			t.Fatalf("unexpected search_type: %d", body.Req.Param.SearchType)
		}
	}))
	t.Cleanup(srv.Close)

	oldURL := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = oldURL })

	ref := NewRefSource(New(""))
	res, err := ref.Search(context.Background(), "周杰伦", music.SearchTracks, 60, 0)
	if err != nil {
		t.Fatalf("RefSource.Search tracks: %v", err)
	}
	if len(res.Tracks) != 1 || res.Tracks[0].Name != "晴天" || res.Total == 0 {
		t.Fatalf("unexpected track search result: %+v", res)
	}
	if len(res.Tracks[0].Artists) == 0 || res.Tracks[0].Artists[0].ID != "0025NhlN2yWrP4" || res.Tracks[0].Album.ID != "0024bjiL2aocxT" {
		t.Fatalf("expected artist_mid and album_mid on QQ search track, got artists=%+v album=%+v", res.Tracks[0].Artists, res.Tracks[0].Album)
	}
	if len(seenMethods) < 2 || seenMethods[0] != "DoSearchForQQMusicLite" || seenMethods[1] != "DoSearchForQQMusicDesktop" {
		t.Fatalf("expected Lite -> Desktop fallback, got methods %v", seenMethods)
	}
	if seenLimits[0] > 30 {
		t.Fatalf("expected anonymous Lite limit <= 30, got %d", seenLimits[0])
	}

	artRes, err := ref.Search(context.Background(), "周杰伦", music.SearchArtists, 20, 0)
	if err != nil || len(artRes.Artists) != 1 || artRes.Artists[0].Name != "周杰伦" || artRes.Total == 0 {
		t.Fatalf("unexpected artist search result: err=%v res=%+v", err, artRes)
	}

	albRes, err := ref.Search(context.Background(), "叶惠美", music.SearchAlbums, 20, 0)
	if err != nil || len(albRes.Albums) != 1 || albRes.Albums[0].Name != "叶惠美" || albRes.Total == 0 {
		t.Fatalf("unexpected album search result: err=%v res=%+v", err, albRes)
	}

	plRes, err := ref.Search(context.Background(), "周杰伦", music.SearchPlaylists, 20, 0)
	if err != nil || len(plRes.Playlists) != 1 || plRes.Playlists[0].Name != "周杰伦精选" || plRes.Total == 0 {
		t.Fatalf("unexpected playlist search result: err=%v res=%+v", err, plRes)
	}
}

func TestRefSourceQQArtistAlbumDetailsAndLiteFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Req struct {
				Method string `json:"method"`
				Param  struct {
					SearchType int `json:"search_type"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		switch body.Req.Method {
		case "GetSingerSongList":
			_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"totalNum":1,"songList":[{"songInfo":{"mid":"0039MnYb0qxYhV","name":"晴天","interval":269,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"叶惠美","mid":"0024bjiL2aocxT"}}}]}}}`))
		case "GetAlbumSongList":
			_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"albumMid":"0024bjiL2aocxT","songList":[{"songInfo":{"mid":"0039MnYb0qxYhV","name":"晴天","interval":269,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"叶惠美","mid":"0024bjiL2aocxT"}}}]}}}`))
		case "DoSearchForQQMusicDesktop":
			// Return empty on Desktop to verify Lite fallback triggers for artists/albums/playlists.
			_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"body":{}}}}`))
		case "DoSearchForQQMusicLite":
			switch body.Req.Param.SearchType {
			case 1:
				_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"body":{"singer":[{"singerMID":"0025NhlN2yWrP4","singerName":"周杰伦","songNum":100}]}}}}`))
			case 2:
				_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"body":{"item_album":[{"album_mid":"0024bjiL2aocxT","album_name":"叶惠美","singer_name":"周杰伦","singer_mid":"0025NhlN2yWrP4"}]}}}}`))
			case 3:
				_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"body":{"item_songlist":[{"dissid":"9988","dissname":"周杰伦合集","songnum":12}]}}}}`))
			}
		}
	}))
	t.Cleanup(srv.Close)

	oldURL := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = oldURL })

	ref := NewRefSource(New(""))
	if !ref.Can("artist") || !ref.Can("album") {
		t.Fatal("expected RefSource to advertise artist and album support")
	}
	ar, err := ref.Search(context.Background(), "周杰伦", music.SearchArtists, 10, 0)
	if err != nil || len(ar.Artists) != 1 || ar.Artists[0].Name != "周杰伦" {
		t.Fatalf("artist Lite fallback failed: err=%v res=%+v", err, ar)
	}
	al, err := ref.Search(context.Background(), "叶惠美", music.SearchAlbums, 10, 0)
	if err != nil || len(al.Albums) != 1 || al.Albums[0].Name != "叶惠美" {
		t.Fatalf("album Lite fallback failed: err=%v res=%+v", err, al)
	}
	pl, err := ref.Search(context.Background(), "周杰伦", music.SearchPlaylists, 10, 0)
	if err != nil || len(pl.Playlists) != 1 || pl.Playlists[0].Name != "周杰伦合集" {
		t.Fatalf("playlist Lite fallback failed: err=%v res=%+v", err, pl)
	}

	ap, err := ref.Artist(context.Background(), "0025NhlN2yWrP4")
	if err != nil || ap.Artist.Name != "周杰伦" || len(ap.Tracks) != 1 {
		t.Fatalf("Artist detail failed: err=%v page=%+v", err, ap)
	}
	alp, err := ref.Album(context.Background(), "0024bjiL2aocxT")
	if err != nil || alp.Album.Name != "叶惠美" || len(alp.Tracks) != 1 {
		t.Fatalf("Album detail failed: err=%v page=%+v", err, alp)
	}
}

func TestLookupTrackSplitsPipeID(t *testing.T) {
	ref := New("").AsMusicSource()
	tr := ref.lookupTrack("0039MnYb0qxYhV|003Qui1q2u1Zho")
	if tr.ID != "0039MnYb0qxYhV" {
		t.Fatalf("expected songMid 0039MnYb0qxYhV, got %q", tr.ID)
	}
	if tr.Extra["media_mid"] != "003Qui1q2u1Zho" {
		t.Fatalf("expected media_mid 003Qui1q2u1Zho, got %q", tr.Extra["media_mid"])
	}
}
