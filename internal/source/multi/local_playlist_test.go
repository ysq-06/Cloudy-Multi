package multi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
)

func TestLocalAggregatedPlaylistPersistenceAndPlayback(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "aggregated-playlists.json")
	qqP := &fakeProvider{
		name: "qq",
		tracks: []music.Track{{
			Source: "qq",
			ID:     "0042rlGx2WHBrG",
			Name:   "晴天",
			Artists: []string{
				"周杰伦",
			},
			Album: "叶惠美",
			Cover: "https://y.qq.com/cover.jpg",
		}},
		streamURL:     "https://audio.example/qq-qt.mp3",
		servedQuality: music.QualityHigh,
	}
	ne := &fakeProvider{name: "netease"}

	b := New(ne, qqP)
	b.SetLocalPlaylistPath(storePath)

	pls := b.LocalPlaylists()
	if len(pls) != 1 || pls[0].Name != defaultLocalPlaylistName {
		t.Fatalf("expected seeded default local playlist, got %+v", pls)
	}
	pid := pls[0].ID
	if !b.IsLocalPlaylist(pid) {
		t.Fatalf("IsLocalPlaylist(%d) = false", pid)
	}

	res, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	qqTrack := res.Songs[0]
	neTrack := ncm.Track{ID: 186016, Name: "七里香", Artists: []ncm.Artist{{Name: "周杰伦"}}}

	added, err := b.AddToLocalPlaylist(pid, qqTrack, neTrack)
	if err != nil || added != 2 {
		t.Fatalf("AddToLocalPlaylist added=%d err=%v", added, err)
	}
	if _, err := b.AddToLocalPlaylist(pid, qqTrack); !errors.Is(err, ncm.ErrInPlaylist) {
		t.Fatalf("expected ErrInPlaylist for duplicate single track, got %v", err)
	}

	// Simulate app restart with a fresh Bridge pointing at the same JSON file.
	b2 := New(ne, qqP)
	b2.SetLocalPlaylistPath(storePath)

	detail, err := b2.PlaylistDetail(pid)
	if err != nil {
		t.Fatalf("PlaylistDetail error: %v", err)
	}
	if len(detail.Tracks) != 2 || detail.Tracks[0].ID != qqTrack.ID || detail.Tracks[1].ID != 186016 {
		t.Fatalf("reloaded tracks mismatch: %+v", detail.Tracks)
	}
	if !b2.IsQQTrack(qqTrack.ID) {
		t.Fatal("reloaded QQ track should be re-registered in Bridge")
	}
	st, err := b2.Stream(context.Background(), qqTrack.ID, "exhigh")
	if err != nil || st.URL != "https://audio.example/qq-qt.mp3" {
		t.Fatalf("reloaded QQ track stream failed: st=%+v err=%v", st, err)
	}

	if err := b2.RenameLocalPlaylist(pid, "我的跨源收藏"); err != nil {
		t.Fatal(err)
	}
	if err := b2.RemoveFromLocalPlaylist(pid, qqTrack.ID); err != nil {
		t.Fatal(err)
	}
	detail2, err := b2.PlaylistDetail(pid)
	if err != nil || detail2.Name != "我的跨源收藏" || len(detail2.Tracks) != 1 || detail2.Tracks[0].ID != 186016 {
		t.Fatalf("after rename/remove mismatch: detail=%+v err=%v", detail2, err)
	}
}

func TestLocalPlaylistBackupAndRecovery(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "aggregated-playlists.json")
	qqP := &fakeProvider{name: "qq"}
	ne := &fakeProvider{name: "netease"}

	b := New(ne, qqP)
	b.SetLocalPlaylistPath(storePath)
	pid := b.LocalPlaylists()[0].ID
	if _, err := b.AddToLocalPlaylist(pid, ncm.Track{ID: 1001, Name: "第一首"}); err != nil {
		t.Fatal(err)
	}
	// Second save writes the previous file (containing 1001) to .bak before updating main file.
	if _, err := b.AddToLocalPlaylist(pid, ncm.Track{ID: 1002, Name: "第二首"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storePath, []byte("{corrupt json"), 0o600); err != nil {
		t.Fatal(err)
	}

	bRecovered := New(ne, qqP)
	bRecovered.SetLocalPlaylistPath(storePath)
	detail, err := bRecovered.PlaylistDetail(pid)
	if err != nil || len(detail.Tracks) == 0 || detail.Tracks[0].ID != 1001 {
		t.Fatalf("expected recovery from .bak preserving track 1001, got detail=%+v err=%v", detail, err)
	}
}
