package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"netease-music-mygo/internal/netease"
)

func TestMobileHeartMode(t *testing.T) {
	s, srv, _, token := newTestServer(t)

	oldPlaylists, oldLiked, oldHeart, oldDetail := neteaseUserPlaylists, neteaseLikedIDs, neteaseHeartMode, neteasePlaylistDetail
	t.Cleanup(func() {
		neteaseUserPlaylists, neteaseLikedIDs, neteaseHeartMode, neteasePlaylistDetail = oldPlaylists, oldLiked, oldHeart, oldDetail
	})
	neteaseUserPlaylists = func(int64) ([]netease.Playlist, []netease.Playlist, error) {
		return []netease.Playlist{{ID: 555, Name: "liked", SpecialType: 5}}, nil, nil
	}
	neteaseLikedIDs = func(int64) ([]int64, error) { return []int64{101}, nil }
	var gotSong, gotStart, gotPID int64
	neteaseHeartMode = func(song, start, pid int64) ([]netease.Track, error) {
		gotSong, gotStart, gotPID = song, start, pid
		return []netease.Track{{ID: 201, Name: "Similar"}}, nil
	}

	// Signed out: 401.
	resp := doReq(t, srv, http.MethodPost, "/api/heart-mode/start", token, object{})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("signed-out heart start status = %d, want 401", resp.StatusCode)
	}

	s.setProfile(&netease.Profile{UserID: 42, Nickname: "u"})

	// A liked seed is used as both song and start.
	resp = doReq(t, srv, http.MethodPost, "/api/heart-mode/start", token, object{
		"seed": object{"id": 101, "name": "Seed", "artists": "A", "source": "netease", "playable": true},
	})
	var started struct {
		Seed       map[string]any   `json:"seed"`
		Tracks     []map[string]any `json:"tracks"`
		StartID    int64            `json:"startId"`
		PlaylistID int64            `json:"playlistId"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("heart start: status=%d err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
	if gotSong != 101 || gotStart != 101 || gotPID != 555 {
		t.Fatalf("heart mode args = (%d,%d,%d), want (101,101,555)", gotSong, gotStart, gotPID)
	}
	if started.Seed["id"].(float64) != 101 || started.StartID != 101 || started.PlaylistID != 555 || len(started.Tracks) != 1 || started.Tracks[0]["id"].(float64) != 201 {
		t.Fatalf("unexpected heart start payload: %+v", started)
	}

	// More songs use the last queued song, keeping the original start.
	resp = doReq(t, srv, http.MethodPost, "/api/heart-mode/next", token, object{
		"startId": 101, "lastId": 201, "playlistId": 555,
	})
	var next struct {
		Tracks []map[string]any `json:"tracks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&next); err != nil || resp.StatusCode != http.StatusOK || len(next.Tracks) != 1 {
		t.Fatalf("heart next: status=%d payload=%+v err=%v", resp.StatusCode, next, err)
	}
	resp.Body.Close()
	if gotSong != 201 || gotStart != 101 || gotPID != 555 {
		t.Fatalf("heart next args = (%d,%d,%d), want (201,101,555)", gotSong, gotStart, gotPID)
	}

	// An unliked seed falls back to a random playable liked song.
	neteasePlaylistDetail = func(int64) (*netease.Playlist, error) {
		return &netease.Playlist{ID: 555, Tracks: []netease.Track{
			{ID: 303, Name: "Liked A", Fee: 0},
			{ID: 304, Name: "VIP", Fee: 1},
		}}, nil
	}
	resp = doReq(t, srv, http.MethodPost, "/api/heart-mode/start", token, object{
		"seed": object{"id": 999, "name": "Other", "source": "netease", "playable": true},
	})
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("fallback heart start: status=%d err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
	if gotSong != 303 || gotStart != 303 || started.Seed["id"].(float64) != 303 {
		t.Fatalf("fallback seed = (%d,%d), payload=%+v", gotSong, gotStart, started)
	}

	// Invalid next parameters and signed-out next.
	resp = doReq(t, srv, http.MethodPost, "/api/heart-mode/next", token, object{"startId": 0})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid heart next status = %d, want 400", resp.StatusCode)
	}
	s.setProfile(nil)
	resp = doReq(t, srv, http.MethodPost, "/api/heart-mode/next", token, object{"startId": 1, "lastId": 2, "playlistId": 3})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("signed-out heart next status = %d, want 401", resp.StatusCode)
	}
}
