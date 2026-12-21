package app

import (
	"testing"

	"netease-music-mygo/internal/music"
)

func TestQQTrackShowsHeartAndLocksNetEasePlaylists(t *testing.T) {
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
	var sawNetEaseLocked, sawQQEnabled, sawNewAgg bool
	for _, group := range acts[0].sub {
		for _, item := range group {
			switch item.label {
			case "网易云常听":
				if item.locked == "" {
					t.Fatal("NetEase playlist must be locked for un-aggregated QQ track")
				}
				sawNetEaseLocked = true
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
	if !sawNetEaseLocked || !sawQQEnabled || !sawNewAgg {
		t.Fatalf("missing expected playlist groups: ne=%v qq=%v agg=%v", sawNetEaseLocked, sawQQEnabled, sawNewAgg)
	}
}
