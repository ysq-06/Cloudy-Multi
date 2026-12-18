package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

type fakeAppSource struct {
	name   music.Source
	tracks []music.Track
}

func (f *fakeAppSource) Name() music.Source { return f.name }
func (f *fakeAppSource) Search(context.Context, string, music.Kind, int) ([]music.Track, error) {
	return f.tracks, nil
}
func (f *fakeAppSource) Stream(context.Context, music.Track, music.Quality) (*music.Stream, error) {
	return nil, music.ErrNotSupported
}
func (f *fakeAppSource) Lyrics(context.Context, music.Track) (*music.Lyrics, error) {
	return &music.Lyrics{}, nil
}
func (f *fakeAppSource) Playlists(context.Context) ([]music.Playlist, error) {
	return nil, music.ErrNotSupported
}
func (f *fakeAppSource) PlaylistTracks(context.Context, music.Playlist) ([]music.Track, error) {
	return nil, music.ErrNotSupported
}

func TestLocalAggregatedPlaylistAndQQAddToPlaylist(t *testing.T) {
	oldBridge := multiBridge
	oldAdd := addToPlaylist
	oldPost := postPlaylistEdit
	t.Cleanup(func() {
		multiBridge = oldBridge
		addToPlaylist = oldAdd
		postPlaylistEdit = oldPost
	})
	posted := make(chan func(), 8)
	postPlaylistEdit = func(_ *app, fn func()) { posted <- fn }

	ne := &fakeAppSource{
		name: "netease",
		tracks: []music.Track{{
			Source:   "netease",
			ID:       "186016",
			Name:     "晴天",
			Artists:  []string{"周杰伦"},
			Duration: 269 * time.Second,
		}},
	}
	qqP := &fakeAppSource{
		name: "qq",
		tracks: []music.Track{{
			Source:   "qq",
			ID:       "0039MnYb0qxYhV",
			Name:     "晴天",
			Artists:  []string{"周杰伦"},
			Duration: 269 * time.Second,
		}},
	}

	b := multi.New(ne, qqP)
	b.SetLocalPlaylistPath(filepath.Join(t.TempDir(), "aggregated.json"))
	multiBridge = b

	res, err := b.SearchPage("晴天", netease.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var qqTrack netease.Track
	for _, s := range res.Songs {
		if b.IsQQTrack(s.ID) {
			qqTrack = s
			break
		}
	}
	if qqTrack.ID >= 0 {
		t.Fatalf("expected QQ track in search result, got %+v", res.Songs)
	}

	// Signed out of NetEase: local aggregated playlist is still available and writable.
	a := newTestApp()
	a.settings = defaultSettings()
	localPls := b.LocalPlaylists()
	if len(localPls) != 1 {
		t.Fatalf("expected 1 local playlist, got %+v", localPls)
	}
	acts := a.playlistActions(&qqTrack, 0)
	if len(acts) == 0 || len(acts[0].sub) == 0 {
		t.Fatalf("expected 添加到歌单 menu with local playlist when signed out, got %+v", acts)
	}
	a.addTo(localPls[0].ID, &qqTrack)
	if a.toast != "已添加到聚合歌单" {
		t.Fatalf("unexpected toast %q", a.toast)
	}
	detail, err := b.PlaylistDetail(localPls[0].ID)
	if err != nil || len(detail.Tracks) != 1 || detail.Tracks[0].ID != qqTrack.ID {
		t.Fatalf("expected QQ track saved in local playlist, got detail=%+v err=%v", detail, err)
	}

	// Remove QQ track from local playlist via removeChosen.
	a.playlists[localPls[0].ID] = detail
	a.deleting = deleteDialog{open: true, id: localPls[0].ID, songs: []int64{qqTrack.ID}}
	a.removeChosen()
	detail2, err := b.PlaylistDetail(localPls[0].ID)
	if err != nil || len(detail2.Tracks) != 0 {
		t.Fatalf("expected local playlist empty after removeChosen, got detail=%+v err=%v", detail2, err)
	}

	// Signed in to NetEase: adding QQ track to NetEase playlist maps via songmatch.
	a.profile = &netease.Profile{UserID: 1, Nickname: "测试"}
	a.mine = []netease.Playlist{{ID: 10, Name: "网易歌单"}}
	added := make(chan int64, 1)
	addToPlaylist = func(pid int64, songs ...int64) error {
		added <- songs[0]
		return nil
	}
	a.addTo(10, &qqTrack)
	select {
	case gotID := <-added:
		if gotID != 186016 {
			t.Fatalf("expected mapped NetEase ID 186016, got %d", gotID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cross-source addToPlaylist")
	}
	(<-posted)()
	if a.toast != "已匹配网易云同名曲并加入歌单" {
		t.Fatalf("unexpected toast %q", a.toast)
	}

	// No Sure match on NetEase: toast hints using 「聚合收藏」 without calling addToPlaylist.
	ne.tracks = []music.Track{{Source: "netease", ID: "999", Name: "无关歌曲", Artists: []string{"他人"}}}
	a.addTo(10, &qqTrack)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for no-match toast")
	}
	if a.toast != "网易云未找到同名曲，建议添加到「聚合收藏」" {
		t.Fatalf("expected hint toast, got %q", a.toast)
	}
}
