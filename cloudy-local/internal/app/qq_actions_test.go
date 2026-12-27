package app

import (
	"context"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

func TestQQTrackShowsHeartAndEnablesCrossSourcePlaylists(t *testing.T) {
	a := newTestApp()
	a.profile = &music.Account{ID: "ne-1", Name: "网易云用户"}
	a.mine = []music.Playlist{
		{ID: "10", Name: "我喜欢的音乐", Fixed: true},
		{ID: "20", Name: "网易云常听"},
	}
	a.qqPlaylists = []music.Playlist{
		{ID: "30", Name: "QQ 收藏歌单"},
	}
	tr := &music.Track{Source: "qq", ID: "qq-song-1", Name: "测试 QQ 歌曲"}

	if heartless(tr) {
		t.Fatal("QQ track should display the heart button in Now Playing")
	}
	a.qqLiked = map[music.Ref]bool{tr.Ref(): true}
	if !a.isLiked(tr) {
		t.Fatal("QQ track should reflect a.qqLiked state")
	}

	acts := a.playlistActions(tr, music.Ref{})
	if len(acts) == 0 || len(acts[0].sub) == 0 {
		t.Fatal("expected add-to-playlist menu groups for QQ track")
	}
	var sawNetEaseEnabled, sawQQEnabled, sawNewAgg bool
	for _, group := range acts[0].sub {
		for _, item := range group {
			switch item.label {
			case "网易云常听":
				if item.locked != "" {
					t.Fatalf("NetEase playlist must be enabled for cross-source QQ track, got locked=%q", item.locked)
				}
				sawNetEaseEnabled = true
			case "QQ 收藏歌单":
				if item.locked != "" {
					t.Fatalf("QQ playlist must be enabled for QQ track, got locked=%q", item.locked)
				}
				sawQQEnabled = true
			case "新建聚合歌单…":
				if item.locked != "" {
					t.Fatalf("aggregated playlist creation must remain enabled: %q", item.locked)
				}
				sawNewAgg = true
			}
		}
	}
	if !sawNetEaseEnabled || !sawQQEnabled || !sawNewAgg {
		t.Fatalf("missing expected playlist groups: ne=%v qq=%v agg=%v", sawNetEaseEnabled, sawQQEnabled, sawNewAgg)
	}
}

func TestCrossSourceAddToNetEaseAndMarkAdded(t *testing.T) {
	oldResolve := resolveTrackForPlaylist
	oldAdd := addToPlaylist
	oldPost := postPlaylistAdd
	posted := make(chan func(), 4)
	postPlaylistAdd = func(_ *app, fn func()) { posted <- fn }
	t.Cleanup(func() {
		resolveTrackForPlaylist = oldResolve
		addToPlaylist = oldAdd
		postPlaylistAdd = oldPost
	})
	a := editTestApp()
	qqSong := music.Track{Source: "qq", ID: "001abc", Name: "花に亡霊", Artists: []music.Artist{{Name: "ヨルシカ"}}}
	neMatch := namedSong(888, "花に亡霊")

	// Cross-source menus unlock NetEase playlists for QQ tracks.
	acts := a.playlistActions(&qqSong, music.Ref{})
	for _, g := range acts[0].sub {
		for _, it := range g {
			if it.label == "睡前" && it.locked != "" {
				t.Fatalf("expected 睡前 unlocked, got %q", it.locked)
			}
		}
	}

	// Not-found path shows helpful Chinese toast.
	resolveTrackForPlaylist = func(*app, context.Context, music.Track, string) (music.Track, bool) {
		return music.Track{}, false
	}
	addToPlaylist = func(music.Ref, []music.Track) error {
		t.Error("addToPlaylist should not be called when no match exists")
		return nil
	}
	a.addTo(neteaseRef(10), &qqSong)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for not-found callback")
	}
	if a.toast != "在网易云音乐未找到对应歌曲，可添加到聚合歌单" {
		t.Fatalf("unexpected toast for not-found cross-source add: %q", a.toast)
	}

	// Matched path calls addToPlaylist with matched peer, caches it, and marks menu added.
	var added []music.Track
	resolveTrackForPlaylist = func(_ *app, _ context.Context, s music.Track, target string) (music.Track, bool) {
		if s.Source == "qq" && target == music.NetEase {
			return neMatch, true
		}
		return music.Track{}, false
	}
	addToPlaylist = func(_ music.Ref, songs []music.Track) error {
		added = append(added, songs...)
		return nil
	}
	a.addTo(neteaseRef(10), &qqSong)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cross-source addToPlaylist callback")
	}
	if len(added) != 1 || added[0].Source != music.NetEase || added[0].ID != neMatch.ID {
		t.Fatalf("unexpected added tracks: %+v", added)
	}
	if a.toast != "已匹配并添加到歌单" {
		t.Fatalf("unexpected success toast: %q", a.toast)
	}
	if _, ok := a.cachedPeerTrack(qqSong, music.NetEase); !ok {
		t.Fatal("expected matched peer cached")
	}
	// playlistChanged cleared a.playlists[neteaseRef(10)] to trigger reload.
	a.playlists[neteaseRef(10)] = &music.Playlist{ID: "10", Name: "通勤", Tracks: []music.Track{neMatch}}
	if !a.playlistContainsAll(neteaseRef(10), []music.Track{qqSong}) {
		t.Fatal("expected playlistContainsAll to match cached cross-source peer")
	}
	acts2 := a.playlistActions(&qqSong, music.Ref{})
	marked := false
	for _, g := range acts2[0].sub {
		for _, it := range g {
			if it.label == "通勤" && it.note == "已添加" && it.locked != "" {
				marked = true
			}
		}
	}
	if !marked {
		t.Fatal("expected 通勤 marked 已添加 once cross-source peer is cached in playlist")
	}
}
