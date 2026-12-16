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

func TestMobileDailyAndLikes(t *testing.T) {
	s, srv, _, token := newTestServer(t)

	oldDaily, oldLiked, oldSet := neteaseDailySongs, neteaseLikedIDs, neteaseSetLike
	t.Cleanup(func() { neteaseDailySongs, neteaseLikedIDs, neteaseSetLike = oldDaily, oldLiked, oldSet })
	neteaseDailySongs = func() ([]netease.Track, error) {
		t.Fatal("must not fetch daily while signed out")
		return nil, nil
	}
	neteaseLikedIDs = func(int64) ([]int64, error) {
		t.Fatal("must not fetch likes while signed out")
		return nil, nil
	}
	neteaseSetLike = func(int64, bool) error {
		t.Fatal("must not like while signed out")
		return nil
	}

	resp := doReq(t, srv, http.MethodGet, "/api/daily", token, nil)
	var daily struct {
		Tracks []struct {
			ID     int64  `json:"id"`
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"tracks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&daily); err != nil || resp.StatusCode != http.StatusOK || len(daily.Tracks) != 0 {
		t.Fatalf("signed-out daily: status=%d %+v err=%v", resp.StatusCode, daily, err)
	}
	resp.Body.Close()

	resp = doReq(t, srv, http.MethodGet, "/api/like/status", token, nil)
	var status struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil || resp.StatusCode != http.StatusOK || len(status.IDs) != 0 {
		t.Fatalf("signed-out like status: status=%d %+v err=%v", resp.StatusCode, status, err)
	}
	resp.Body.Close()

	resp = doReq(t, srv, http.MethodPost, "/api/like", token, object{"id": 101, "like": true})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("signed-out like status = %d, want 401", resp.StatusCode)
	}

	s.setProfile(&netease.Profile{UserID: 42, Nickname: "u"})
	neteaseDailySongs = func() ([]netease.Track, error) {
		return []netease.Track{{ID: 101, Name: "Daily"}}, nil
	}
	neteaseLikedIDs = func(uid int64) ([]int64, error) {
		if uid != 42 {
			t.Fatalf("liked ids uid = %d, want 42", uid)
		}
		return []int64{101, 102}, nil
	}

	resp = doReq(t, srv, http.MethodGet, "/api/daily", token, nil)
	if err := json.NewDecoder(resp.Body).Decode(&daily); err != nil || resp.StatusCode != http.StatusOK || len(daily.Tracks) != 1 || daily.Tracks[0].ID != 101 || daily.Tracks[0].Source != "netease" {
		t.Fatalf("signed-in daily: status=%d %+v err=%v", resp.StatusCode, daily, err)
	}
	resp.Body.Close()

	resp = doReq(t, srv, http.MethodGet, "/api/like/status", token, nil)
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil || resp.StatusCode != http.StatusOK || len(status.IDs) != 2 || status.IDs[0] != 101 || status.IDs[1] != 102 {
		t.Fatalf("signed-in like status: status=%d %+v err=%v", resp.StatusCode, status, err)
	}
	resp.Body.Close()

	var gotID int64
	var gotLike bool
	neteaseSetLike = func(id int64, like bool) error {
		gotID, gotLike = id, like
		return nil
	}
	resp = doReq(t, srv, http.MethodPost, "/api/like", token, object{"id": 101, "like": true})
	var liked struct {
		ID    int64 `json:"id"`
		Liked bool  `json:"liked"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&liked); err != nil || resp.StatusCode != http.StatusOK || !liked.Liked || liked.ID != 101 || gotID != 101 || !gotLike {
		t.Fatalf("like: status=%d %+v got=(%d,%v) err=%v", resp.StatusCode, liked, gotID, gotLike, err)
	}
	resp.Body.Close()

	resp = doReq(t, srv, http.MethodPost, "/api/like", token, object{"id": -1, "like": true})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid like id status = %d, want 400", resp.StatusCode)
	}
}

func TestMobileComments(t *testing.T) {
	_, srv, _, token := newTestServer(t)

	for _, path := range []string{"/api/comments?id=0", "/api/comments?id=1&limit=100", "/api/comments?id=1&offset=-1"} {
		resp := doReq(t, srv, http.MethodGet, path, token, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", path, resp.StatusCode)
		}
	}

	old := neteaseThreadComments
	t.Cleanup(func() { neteaseThreadComments = old })
	var gotThread string
	var gotOffset, gotLimit int
	neteaseThreadComments = func(thread string, offset, limit int) (*netease.Comments, error) {
		gotThread, gotOffset, gotLimit = thread, offset, limit
		c := netease.Comment{ID: 9, Content: "好听", Time: 1700000000000, LikedCount: 3, Liked: true}
		c.User.Nickname = "小明"
		c.User.AvatarURL = "https://example.com/a.png"
		c.IPLocation.Location = "广东"
		return &netease.Comments{
			Hot:    []netease.Comment{c},
			Latest: []netease.Comment{c},
			Total:  12,
			More:   true,
		}, nil
	}

	resp := doReq(t, srv, http.MethodGet, "/api/comments?id=186016&offset=20&limit=10", token, nil)
	var body struct {
		Hot      []map[string]any `json:"hot"`
		Comments []map[string]any `json:"comments"`
		Total    int              `json:"total"`
		More     bool             `json:"more"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("comments status=%d err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()
	if gotThread != "R_SO_4_186016" || gotOffset != 20 || gotLimit != 10 {
		t.Fatalf("thread args = %q %d %d", gotThread, gotOffset, gotLimit)
	}
	if len(body.Hot) != 1 || len(body.Comments) != 1 || body.Total != 12 || !body.More {
		t.Fatalf("unexpected comments payload: %+v", body)
	}
	c := body.Comments[0]
	if c["content"] != "好听" || c["nickname"] != "小明" || c["ipLocation"] != "广东" || c["likedCount"].(float64) != 3 || c["liked"] != true {
		t.Fatalf("unexpected comment view: %+v", c)
	}

	// A negative ID that the bridge has not registered is rejected as unsupported.
	resp = doReq(t, srv, http.MethodGet, "/api/comments?id=-999", token, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unregistered QQ comment status = %d, want 404", resp.StatusCode)
	}
}

func TestMobileNeteasePlaylistDetail(t *testing.T) {
	_, srv, _, token := newTestServer(t)
	old := neteasePlaylistDetail
	t.Cleanup(func() { neteasePlaylistDetail = old })

	var gotID int64
	neteasePlaylistDetail = func(id int64) (*netease.Playlist, error) {
		gotID = id
		return &netease.Playlist{
			ID: id, Name: "我喜欢的音乐", SpecialType: 5, TrackCount: 2,
			Tracks: []netease.Track{{ID: 100, Name: "A"}, {ID: 200, Name: "B"}},
		}, nil
	}
	resp := doReq(t, srv, http.MethodGet, "/api/netease/playlist?id=42", token, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body struct {
		ID         int64            `json:"id"`
		Name       string           `json:"name"`
		TrackCount int              `json:"trackCount"`
		Tracks     []map[string]any `json:"tracks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if gotID != 42 || body.ID != 42 || body.Name != "我喜欢的音乐" || body.TrackCount != 2 || len(body.Tracks) != 2 {
		t.Fatalf("detail = %+v (gotID=%d)", body, gotID)
	}
}
