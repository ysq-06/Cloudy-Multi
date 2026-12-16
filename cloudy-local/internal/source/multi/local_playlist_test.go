package multi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
)

// Import accepts all three formats and preserves QQ provider metadata across restarts.
func TestLocalPlaylistJSONRoundTrip(t *testing.T) {
	b := New()
	path := filepath.Join(t.TempDir(), "lists.json")
	b.SetLocalPlaylistPath(path)
	track := ncm.Track{ID: 1, Name: "Song", Artists: []ncm.Artist{{Name: "A"}}}
	peer := track
	peer.ID = 2
	peer.Album.Name = "QQ"
	qq := localPlaylistEntry{Track: peer, Music: &music.Track{Source: "qq", ID: "mid", Extra: map[string]string{"number": "123"}}}
	version := track
	version.Name = "Song (Live)"
	version.ID = 3
	rec := localPlaylistRecord{Name: " Mix ", Entries: []localPlaylistEntry{qq, qq, {Track: track}, {Track: version}, {Track: ncm.Track{ID: 3, Name: "Other"}}}}
	check := func(v any, want int) {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if n, m, err := b.ImportLocalPlaylistsJSON(data); err != nil || n != 1 || m != want {
			t.Fatalf("import: %d %d %v", n, m, err)
		}
	}
	check(rec, 2)
	id := b.LocalPlaylists()[1].ID
	if id >= 0 || !b.IsQQTrack(synth("qq", "mid")) {
		t.Fatal("missing local or QQ ID")
	}
	rec.Name = "MIX"
	check([]localPlaylistRecord{rec, rec}, 0)
	check(localPlaylistRecord{ID: id, Name: "Changed", Entries: []localPlaylistEntry{{Track: ncm.Track{ID: 4, Name: "New"}, Music: &music.Track{Source: "netease"}}}}, 1)
	b = New()
	b.SetLocalPlaylistPath(path)
	data, err := b.ExportLocalPlaylistsJSON()
	if err != nil {
		t.Fatal(err)
	}
	var file localPlaylistFile
	if err := json.Unmarshal(data, &file); err != nil || file.SchemaVersion != localPlaylistSchemaVersion || len(file.Playlists) != 2 {
		t.Fatalf("export %s %v", data, err)
	}
	pl := file.Playlists[1]
	if pl.ID != id || pl.Name != "Mix" || len(pl.Entries) != 3 || pl.Entries[2].Music != nil {
		t.Fatal(pl)
	}
	other := New()
	if n, m, err := other.ImportLocalPlaylistsJSON(data); n != 2 || m != 3 || err != nil {
		t.Fatalf("restore: %d %d %v", n, m, err)
	}
	if mt, ok := other.Track(synth("qq", "mid")); !ok || mt.Extra["number"] != "123" {
		t.Fatal(mt)
	}
}

// Bad input or failed persistence cannot partially publish an import.
func TestLocalPlaylistImportFailure(t *testing.T) {
	b := New()
	for _, data := range []string{"{", `null`, `[]`, `{}`, `{"playlists":[]}`, `[{"name":"OK"},{"name":"  "}]`} {
		if _, _, err := b.ImportLocalPlaylistsJSON([]byte(data)); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
	b.SetLocalPlaylistPath(t.TempDir())
	if _, _, err := b.ImportLocalPlaylistsJSON([]byte(`{"name":"Mix","entries":[{"track":{"id":42,"name":"New"}}]}`)); err == nil {
		t.Fatal("saved to directory")
	}
	if _, ok := b.lookupNeteaseTrack(42); ok || len(b.LocalPlaylists()) != 1 {
		t.Fatal("failed import was published")
	}
}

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
