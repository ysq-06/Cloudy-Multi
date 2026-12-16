package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"netease-music-mygo/internal/netease"
)

func TestMobileNeteasePlaylists(t *testing.T) {
	s, srv, _, token := newTestServer(t)

	read := func() (made, saved, all int) {
		resp := doReq(t, srv, http.MethodGet, "/api/netease/playlists", token, nil)
		defer resp.Body.Close()
		var body struct {
			Made      []map[string]any `json:"made"`
			Saved     []map[string]any `json:"saved"`
			Playlists []map[string]any `json:"playlists"`
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return len(body.Made), len(body.Saved), len(body.Playlists)
	}

	// Signed out: empty, no upstream call.
	old := neteaseUserPlaylists
	t.Cleanup(func() { neteaseUserPlaylists = old })
	neteaseUserPlaylists = func(int64) ([]netease.Playlist, []netease.Playlist, error) {
		t.Fatal("must not fetch while signed out")
		return nil, nil, nil
	}
	if m, sv, a := read(); m+sv+a != 0 {
		t.Fatalf("signed out should be empty: %d %d %d", m, sv, a)
	}

	// Signed in: made + saved, in that order.
	s.setProfile(&netease.Profile{UserID: 42, Nickname: "u"})
	var gotUID int64
	neteaseUserPlaylists = func(uid int64) ([]netease.Playlist, []netease.Playlist, error) {
		gotUID = uid
		return []netease.Playlist{{ID: 1, Name: "liked", SpecialType: 5}, {ID: 2, Name: "mine"}},
			[]netease.Playlist{{ID: 3, Name: "saved", Subscribed: true}}, nil
	}
	if m, sv, a := read(); m != 2 || sv != 1 || a != 3 || gotUID != 42 {
		t.Fatalf("got made=%d saved=%d all=%d uid=%d", m, sv, a, gotUID)
	}
}
