package multi

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

type coverFixtureTransport func(*http.Request) (*http.Response, error)

func (f coverFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// AC-29.1: exercise QQ's real decoders and the source bridge, up to the
// album picture and size helper used by the playback page.
func TestQQTrackCoverSources(t *testing.T) {
	const wantCover = "https://y.qq.com/music/photo_new/T002R800x800M0000024bjiL2aocxT.jpg"
	for _, tc := range []struct {
		name, id, cookie, method, path, body string
	}{
		{
			name: "desktop search", cookie: "uin=o12345; qm_keyst=fixture", method: http.MethodPost, path: "/cgi-bin/musicu.fcg",
			body: `{"req":{"code":0,"data":{"body":{"song":{"list":[
				{"mid":"covered","title":"Song","album":{"name":"Album","mid":"0024bjiL2aocxT"}},
				{"mid":"no-cover","title":"No cover","album":{"name":"Album alone"}}
			]}}}}}`,
		},
		{
			name: "lite search", method: http.MethodPost, path: "/cgi-bin/musicu.fcg",
			body: `{"req":{"code":0,"data":{"body":{"item_song":[
				{"mid":"covered","title":"Song","album":{"mid":"0024bjiL2aocxT"}},
				{"mid":"no-cover","title":"No cover"}
			]}}}}`,
		},
		{
			name: "playlist", id: "7011264346", method: http.MethodPost, path: "/cgi-bin/musicu.fcg",
			body: `{"req_1":{"code":0,"data":{"code":0,"dirinfo":{
				"id":7011264346,"title":"Playlist","picurl":"https://y.qq.com/playlist.jpg","songnum":2
			},"songlist":[
				{"mid":"covered","name":"Song","album":{"mid":"0024bjiL2aocxT"},"albummid":"differentLegacyMid"},
				{"mid":"no-cover","name":"No cover","album":{"mid":""}}
			]}}}`,
		},
		{
			name: "chart", id: "26", method: http.MethodGet, path: "/v8/fcg-bin/fcg_v8_toplist_cp.fcg",
			body: `{"code":0,"topinfo":{"ListName":"Chart","pic":"https://y.qq.com/chart.jpg"},"total_song_num":2,"songlist":[
				{"data":{"songmid":"covered","songname":"Song","albummid":"0024bjiL2aocxT"}},
				{"data":{"songmid":"no-cover","songname":"No cover","albummid":null}}
			]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := qq.New(tc.cookie)
			client.HTTP = &http.Client{Transport: coverFixtureTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != tc.method || req.URL.Path != tc.path {
					t.Errorf("unexpected fixture request: %s %s", req.Method, req.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			b := New(client)
			var tracks []ncm.Track
			if tc.id == "" {
				result, err := b.SearchPage("fixture", ncm.SearchSongs, 2, 0)
				if err != nil {
					t.Fatal(err)
				}
				tracks = result.Songs
			} else {
				playlist, err := b.PlaylistDetail(b.playlistID(music.Playlist{Source: "qq", ID: tc.id}))
				if err != nil {
					t.Fatal(err)
				}
				tracks = playlist.Tracks
			}
			if len(tracks) != 2 {
				t.Fatalf("got %d tracks, want 2", len(tracks))
			}
			for i, want := range []struct{ mid, cover string }{{"covered", wantCover}, {"no-cover", ""}} {
				tr := tracks[i]
				sourceTrack, ok := b.Track(tr.ID)
				if !ok || tr.ID >= 0 || sourceTrack.Source != "qq" || sourceTrack.ID != want.mid {
					t.Fatalf("unexpected source track for %d: %+v", tr.ID, sourceTrack)
				}
				if sourceTrack.Cover != want.cover || tr.Album.PicURL != want.cover || ncm.Sized(tr.Album.PicURL, 600) != want.cover {
					t.Errorf("source cover %q / UI cover %q / sized %q; want %q", sourceTrack.Cover, tr.Album.PicURL, ncm.Sized(tr.Album.PicURL, 600), want.cover)
				}
			}
		})
	}
}
