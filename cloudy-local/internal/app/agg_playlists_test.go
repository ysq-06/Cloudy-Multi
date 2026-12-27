package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

func TestAggPlaylistStoreLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "aggregated-playlists.json")
	store := &aggPlaylistStore{}
	store.SetPath(path)

	lists := store.List("")
	if len(lists) != 1 || lists[0].ID != defaultAggPlaylistID || lists[0].Name != defaultAggPlaylistName {
		t.Fatalf("unexpected default playlists: %+v", lists)
	}
	if !store.IsDefault(defaultAggPlaylistID) {
		t.Fatal("defaultAggPlaylistID should report IsDefault=true")
	}
	if err := store.Delete("", defaultAggPlaylistID); err == nil {
		t.Fatal("expected deleting default playlist to fail")
	}

	created, err := store.Create("", "多源通勤精选")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if created.ID == "" || created.Name != "多源通勤精选" || created.ImageURL != defaultAggregatedCoverURL {
		t.Fatalf("unexpected created summary: %+v", created)
	}

	if err := store.Rename("", created.ID, "夜间多源合集"); err != nil {
		t.Fatalf("Rename failed: %v", err)
	}

	reloaded := &aggPlaylistStore{}
	reloaded.SetPath(path)
	gotList := reloaded.List("")
	if len(gotList) != 2 || gotList[1].Name != "夜间多源合集" {
		t.Fatalf("reloaded list mismatch: %+v", gotList)
	}

	if err := reloaded.Delete("", created.ID); err != nil {
		t.Fatalf("Delete created playlist failed: %v", err)
	}
	if got := reloaded.List(""); len(got) != 1 {
		t.Fatalf("expected 1 playlist after delete, got %d", len(got))
	}
}

func TestAggPlaylistDefaultAndFirstTrackCover(t *testing.T) {
	art, err := loadArt(defaultAggregatedCoverURL, false, false, false)
	if err != nil || art == nil || art.bmp == nil {
		t.Fatalf("loadArt default aggregated cover failed: art=%v err=%v", art, err)
	}

	dir := t.TempDir()
	store := &aggPlaylistStore{}
	store.SetPath(filepath.Join(dir, "aggregated-playlists.json"))

	// Single track add updates empty default cover to the track's cover.
	t1 := music.Track{
		Source: "qq",
		ID:     "qq-001",
		Name:   "晴天",
		Album:  music.Album{Name: "叶惠美", ImageURL: "https://example.com/qq-cover-1.jpg"},
	}
	t2 := music.Track{
		Source: "kugou",
		ID:     "kg-002",
		Name:   "七里香",
		Album:  music.Album{Name: "七里香", ImageURL: "https://example.com/kg-cover-2.jpg"},
	}
	added, err := store.AddTracks("", defaultAggPlaylistID, t1)
	if err != nil || added != 1 {
		t.Fatalf("AddTracks(t1) = %d, %v", added, err)
	}
	pl, ok := store.Get("", defaultAggPlaylistID)
	if !ok || pl.ImageURL != "https://example.com/qq-cover-1.jpg" {
		t.Fatalf("expected first-track cover on default playlist, got %+v", pl)
	}

	// Re-adding the same single track returns music.ErrInPlaylist.
	if _, err := store.AddTracks("", defaultAggPlaylistID, t1); !errors.Is(err, music.ErrInPlaylist) {
		t.Fatalf("expected ErrInPlaylist on duplicate track, got %v", err)
	}

	// Adding another track does NOT overwrite the existing cover.
	added, err = store.AddTracks("", defaultAggPlaylistID, t2)
	if err != nil || added != 1 {
		t.Fatalf("AddTracks(t2) = %d, %v", added, err)
	}
	pl, _ = store.Get("", defaultAggPlaylistID)
	if pl.ImageURL != "https://example.com/qq-cover-1.jpg" || len(pl.Tracks) != 2 {
		t.Fatalf("unexpected playlist state after adding t2: %+v", pl)
	}

	// Batch adding to a fresh playlist chooses the first non-empty track cover.
	batchPl, err := store.Create("", "批量歌单")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	noCover := music.Track{Source: music.NetEase, ID: "1001", Name: "NoCover"}
	firstWithCover := music.Track{Source: "bodian", ID: "bd-1", Name: "WithCover1", Album: music.Album{ImageURL: "https://example.com/batch-first.jpg"}}
	secondWithCover := music.Track{Source: "bilibili", ID: "BV1xx", Name: "WithCover2", Album: music.Album{ImageURL: "https://example.com/batch-second.jpg"}}
	added, err = store.AddTracks("", batchPl.ID, noCover, firstWithCover, secondWithCover)
	if err != nil || added != 3 {
		t.Fatalf("batch AddTracks = %d, %v", added, err)
	}
	gotBatch, _ := store.Get("", batchPl.ID)
	if gotBatch.ImageURL != "https://example.com/batch-first.jpg" {
		t.Fatalf("expected batch first non-empty cover, got %q", gotBatch.ImageURL)
	}

	// Explicit custom cover is preserved even when adding tracks after clearing/replacing.
	customPl, err := store.Create("", "自定义封面歌单")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if err := store.SetCover("", customPl.ID, "https://example.com/custom.jpg"); err != nil {
		t.Fatalf("SetCover failed: %v", err)
	}
	if _, err := store.AddTracks("", customPl.ID, t1); err != nil {
		t.Fatalf("AddTracks to custom playlist failed: %v", err)
	}
	gotCustom, _ := store.Get("", customPl.ID)
	if gotCustom.ImageURL != "https://example.com/custom.jpg" {
		t.Fatalf("custom cover overwritten: got %q", gotCustom.ImageURL)
	}
}

func TestAggPlaylistLegacyV11Migration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "aggregated-playlists.json")
	legacyJSON := `{
  "schemaVersion": 1,
  "playlists": [
    {
      "id": -778899,
      "name": "聚合收藏",
      "entries": [
        {
          "track": {
            "id": 1859245776,
            "name": "宝船",
            "ar": [{"id": 123, "name": "DOUDOU"}],
            "al": {"id": 456, "name": "天上掉下个大饼", "picUrl": "https://example.com/ncm.jpg"},
            "dt": 210000
          }
        },
        {
          "track": {"id": -111, "name": "稻香"},
          "music": {
            "id": "003aAYrm3GE0Ac",
            "source": "qq",
            "name": "稻香",
            "artists": [{"id": "0025NhlN2yWrP4", "name": "周杰伦"}],
            "album": {"id": "002eFUFm2Sec7z", "name": "魔杰座", "imageUrl": "https://example.com/qq.jpg"},
            "duration": 223000
          }
        }
      ]
    }
  ]
}`
	if err := os.WriteFile(path, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	store := &aggPlaylistStore{}
	store.SetPath(path)
	pl, ok := store.Get("", defaultAggPlaylistID)
	if !ok {
		t.Fatal("expected legacy default playlist to migrate to defaultAggPlaylistID")
	}
	if len(pl.Tracks) != 2 {
		t.Fatalf("expected 2 migrated tracks, got %d (%+v)", len(pl.Tracks), pl.Tracks)
	}
	if pl.Tracks[0].Source != music.NetEase || pl.Tracks[0].ID != "1859245776" || pl.Tracks[0].Album.ImageURL != "https://example.com/ncm.jpg" {
		t.Fatalf("unexpected migrated netease track: %+v", pl.Tracks[0])
	}
	if pl.Tracks[1].Source != "qq" || pl.Tracks[1].ID != "003aAYrm3GE0Ac" {
		t.Fatalf("unexpected migrated qq track: %+v", pl.Tracks[1])
	}
}

func TestParsePlaylistLink(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name       string
		input      string
		wantSource string
		wantID     string
		wantErr    bool
	}{
		{
			name:       "netease share text",
			input:      "分享歌单「深夜循环」 https://music.163.com/#/playlist?id=987654321&userid=1",
			wantSource: music.NetEase,
			wantID:     "987654321",
		},
		{
			name:       "netease path id",
			input:      "https://music.163.com/playlist/24681012",
			wantSource: music.NetEase,
			wantID:     "24681012",
		},
		{
			name:       "qq ryqq playlist",
			input:      "https://y.qq.com/n/ryqq/playlist/7654321098",
			wantSource: "qq",
			wantID:     "7654321098",
		},
		{
			name:       "qq details query",
			input:      "https://i.y.qq.com/n2/m/share/details/taoge.html?id=1122334455",
			wantSource: "qq",
			wantID:     "1122334455",
		},
		{
			name:       "bilibili video url",
			input:      "https://www.bilibili.com/video/BV1xx411c7mD/?p=1",
			wantSource: "bilibili",
			wantID:     "BV1xx411c7mD",
		},
		{
			name:       "raw bilibili BV",
			input:      "BV1GJ411x7h7",
			wantSource: "bilibili",
			wantID:     "BV1GJ411x7h7",
		},
		{
			name:    "empty",
			input:   "   ",
			wantErr: true,
		},
		{
			name:    "unknown text",
			input:   "not a valid playlist link",
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parsePlaylistLink(ctx, tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Source != tc.wantSource || got.PlaylistID != tc.wantID {
				t.Fatalf("got (%q, %q), want (%q, %q)", got.Source, got.PlaylistID, tc.wantSource, tc.wantID)
			}
		})
	}
}

func TestAggPlaylistSongMenuActions(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.aggStore().SetPath(filepath.Join(t.TempDir(), "aggregated-playlists.json"))

	hasLabel := func(groups [][]menuAction, want string) bool {
		for _, g := range groups {
			if slices.ContainsFunc(g, func(m menuAction) bool { return m.label == want }) {
				return true
			}
		}
		return false
	}

	hasFavorite := func(groups [][]menuAction) bool {
		for _, g := range groups {
			for _, m := range g {
				if (m.label == "添加到歌单" || m.label == "添加到聚合歌单") && hasLabel(m.sub, defaultAggPlaylistName) {
					return true
				}
			}
		}
		return false
	}
	ncmTrack := fixtureTrack(101, music.Track{Name: "宝船"})
	ncmGroups := a.songActions(&ncmTrack, music.Ref{})
	if !hasFavorite(ncmGroups) {
		t.Fatalf("expected 添加到聚合歌单 on netease track menu, got %+v", ncmGroups)
	}

	qqTrack := music.Track{Source: "qq", ID: "qq-9", Name: "反方向的钟"}
	qqGroups := a.songActions(&qqTrack, music.Ref{})
	if !hasFavorite(qqGroups) {
		t.Fatalf("expected 添加到聚合歌单 on qq track menu, got %+v", qqGroups)
	}

	insideAgg := a.songActions(&qqTrack, aggRef(defaultAggPlaylistID))
	if !hasLabel(insideAgg, "从聚合歌单移除") {
		t.Fatalf("expected 从聚合歌单移除 when opened inside agg playlist, got %+v", insideAgg)
	}
}

func TestAggPlaylistBatchImportAndRemove(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	storePath := filepath.Join(t.TempDir(), "aggregated-playlists.json")
	a.aggStore().SetPath(storePath)

	songs := []music.Track{
		{Source: "qq", ID: "qq-1", Name: "晴天"},
		{Source: "kugou", ID: "kg-2", Name: "花海"},
	}
	a.batch = batchSelection{
		on: true,
		selected: map[music.TrackKey]bool{
			songs[0].Key(): true,
			songs[1].Key(): true,
		},
	}

	// 1. Even with all-foreign selection and NetEase signed out, batch bar keeps "加入歌单".
	otherRef := music.Ref{Source: "qq", ID: "src-pl"}
	a.playlists[otherRef] = &music.Playlist{ID: "src-pl", Name: "QQ 列表", Tracks: songs}
	a.route = route{page: pagePlaylist, ref: otherRef}
	a.startBatch(otherRef)
	a.batch.selected[songs[0].Key()] = true
	a.batch.selected[songs[1].Key()] = true

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if !tt.HasText("加入歌单") {
		t.Fatalf("expected 加入歌单 in batch bar for foreign tracks, got %q", tt.Texts())
	}
	if err := tt.Click("加入歌单"); err != nil {
		t.Fatalf("click 加入歌单: %v", err)
	}
	tt.Frame()
	if !tt.HasText("新建聚合歌单…") || !tt.HasText(defaultAggPlaylistName) {
		t.Fatalf("expected aggregated playlist choices in batch add menu, got %q", tt.Texts())
	}
	// Trigger adding batch tracks to the default aggregated playlist.
	a.addAllToAgg(defaultAggPlaylistID, a.chosenOf(songs))
	pl, ok := a.aggStore().Get("", defaultAggPlaylistID)
	if !ok || len(pl.Tracks) != 2 {
		t.Fatalf("expected 2 batch-added tracks in default aggregated playlist, got ok=%v len=%d", ok, len(pl.Tracks))
	}

	// 2. Also allow creating a new aggregated playlist pre-populated with batch tracks.
	a.openNewAggPlaylist(nil, songs...)
	a.naming.name = "批量新建"
	a.submitName()
	lists := a.aggList()
	if len(lists) != 2 {
		t.Fatalf("expected newly created aggregated playlist, got %+v", lists)
	}
	created, ok := a.aggStore().Get("", lists[1].ID)
	if !ok || created.Name != "批量新建" || len(created.Tracks) != 2 {
		t.Fatalf("unexpected batch-created agg playlist: ok=%v pl=%+v", ok, created)
	}

	// 3. Inside an aggregated playlist, batch bar offers "移除" even for foreign tracks and without NetEase login.
	aggRefID := aggRef(defaultAggPlaylistID)
	a.playlists[aggRefID] = pl
	a.route = route{page: pagePlaylist, ref: aggRefID}
	a.startBatch(aggRefID)
	a.batch.selected[songs[0].Key()] = true
	ttAgg := ui.NewTester(a.view, 1200, 800)
	ttAgg.Frame()
	if !ttAgg.HasText("移除") {
		t.Fatalf("expected 移除 button in aggregated playlist batch bar, got %q", ttAgg.Texts())
	}
	a.deleting = deleteDialog{open: true, id: aggRefID, aggKeys: []music.TrackKey{songs[0].Key()}, gen: a.accountGen}
	a.removeChosen()
	after, _ := a.aggStore().Get("", defaultAggPlaylistID)
	if len(after.Tracks) != 1 || after.Tracks[0].ID != "kg-2" {
		t.Fatalf("expected qq-1 removed leaving kg-2, got %+v", after.Tracks)
	}
}
