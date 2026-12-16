package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
)

// fetchArtistDetail and fetchArtistLatestSongs prefer legacy test mocks when
// set, route through artistDetailOf / artistLatestSongsOf otherwise, and
// refuse to call NetEase with negative synthetic QQ IDs when unbound.
func TestArtistBridgeReadersAndNegativeIDGuard(t *testing.T) {
	oldDetail, oldDetailOf := artistDetail, artistDetailOf
	oldLatest, oldLatestOf := artistLatestSongs, artistLatestSongsOf
	defer func() {
		artistDetail, artistDetailOf = oldDetail, oldDetailOf
		artistLatestSongs, artistLatestSongsOf = oldLatest, oldLatestOf
	}()

	// Default NetEase readers must reject negative QQ synthetic IDs without calling NetEase.
	artistDetail, artistDetailOf = netease.ArtistDetail, netease.ArtistDetail
	artistLatestSongs, artistLatestSongsOf = netease.ArtistLatestSongs, netease.ArtistLatestSongs
	if _, err := fetchArtistDetail(-99); err == nil {
		t.Fatal("fetchArtistDetail(-99) succeeded with default NetEase reader")
	}
	if _, _, _, err := fetchArtistLatestSongs(-99, 100, 0); err == nil {
		t.Fatal("fetchArtistLatestSongs(-99) succeeded with default NetEase reader")
	}

	// Bound bridge readers receive negative IDs when legacy mocks are untouched.
	var gotDetailOfID, gotLatestOfID int64
	artistDetailOf = func(id int64) (*netease.ArtistProfile, error) {
		gotDetailOfID = id
		return &netease.ArtistProfile{Artist: netease.Artist{ID: id, Name: "QQ 歌手"}}, nil
	}
	artistLatestSongsOf = func(id int64, limit, offset int) ([]netease.Track, bool, int, error) {
		gotLatestOfID = id
		return []netease.Track{{ID: -10, Name: "QQ 新歌"}}, true, 120, nil
	}
	ar, err := fetchArtistDetail(-99)
	if err != nil || ar == nil || gotDetailOfID != -99 {
		t.Fatalf("fetchArtistDetail(-99) = (%+v, %v), gotID=%d", ar, err, gotDetailOfID)
	}
	songs, more, total, err := fetchArtistLatestSongs(-99, 100, 0)
	if err != nil || len(songs) != 1 || !more || total != 120 || gotLatestOfID != -99 {
		t.Fatalf("fetchArtistLatestSongs(-99) = (%d, %v, %d, %v), gotID=%d", len(songs), more, total, err, gotLatestOfID)
	}

	// Legacy mocks on artistDetail / artistLatestSongs keep precedence over *Of bindings.
	var gotLegacyDetailID, gotLegacyLatestID int64
	artistDetail = func(id int64) (*netease.ArtistProfile, error) {
		gotLegacyDetailID = id
		return &netease.ArtistProfile{Artist: netease.Artist{ID: id, Name: "Mock 歌手"}}, nil
	}
	artistLatestSongs = func(id int64, _, _ int) ([]netease.Track, bool, int, error) {
		gotLegacyLatestID = id
		return nil, false, 0, errors.New("mock")
	}
	ar, err = fetchArtistDetail(12)
	if err != nil || ar == nil || gotLegacyDetailID != 12 {
		t.Fatalf("legacy artistDetail(12) = (%+v, %v), gotID=%d", ar, err, gotLegacyDetailID)
	}
	if _, _, _, err = fetchArtistLatestSongs(12, 100, 0); err == nil || gotLegacyLatestID != 12 {
		t.Fatalf("legacy artistLatestSongs(12) err=%v, gotID=%d", err, gotLegacyLatestID)
	}
}

// mergeArtistTracks removes duplicate IDs and cross-source duplicates across
// hot tracks and paginated latest tracks while keeping distinct NetEase tracks.
func TestArtistTrackDedupAcrossPagesAndSources(t *testing.T) {
	neVIP := netease.Track{
		ID:       1001,
		Name:     "晴天",
		Artists:  []netease.Artist{{ID: 12, Name: "周杰伦"}},
		Album:    netease.Album{ID: 55, Name: "叶惠美"},
		Duration: 269000,
		Fee:      1,
	}
	qqPlayable := netease.Track{
		ID:       -8801,
		Name:     "晴天",
		Artists:  []netease.Artist{{ID: -2026, Name: "周杰伦"}},
		Album:    netease.Album{Name: "叶惠美 · QQ"},
		Duration: 269000,
	}
	neOther := netease.Track{
		ID:       1002,
		Name:     "晴天",
		Artists:  []netease.Artist{{ID: 12, Name: "周杰伦"}},
		Album:    netease.Album{ID: 56, Name: "演唱会"},
		Duration: 280000,
	}

	// Single-batch dedup prefers playable QQ track over unplayable NetEase VIP track,
	// drops exact ID duplicates, and keeps distinct NetEase tracks with the same title.
	hot, _ := mergeArtistTracks(nil, []netease.Track{neVIP, qqPlayable, qqPlayable, neOther}, true)
	if len(hot) != 2 || hot[0].ID != qqPlayable.ID || hot[1].ID != neOther.ID {
		t.Fatalf("hot dedup = %+v, want [%d, %d]", hot, qqPlayable.ID, neOther.ID)
	}

	// Cross-page latest dedup keeps page 1 intact and skips NetEase/QQ duplicates in page 2.
	page1 := []netease.Track{{
		ID:       2001,
		Name:     "稻香",
		Artists:  []netease.Artist{{ID: 12, Name: "周杰伦"}},
		Album:    netease.Album{ID: 60, Name: "魔杰座"},
		Duration: 223000,
	}}
	qqDupOfPage1 := netease.Track{
		ID:       -9901,
		Name:     "稻香",
		Artists:  []netease.Artist{{ID: -2026, Name: "周杰伦"}},
		Album:    netease.Album{Name: "魔杰座 · QQ"},
		Duration: 223000,
	}
	newSong := netease.Track{
		ID:       -9902,
		Name:     "兰亭序",
		Artists:  []netease.Artist{{ID: -2026, Name: "周杰伦"}},
		Album:    netease.Album{Name: "魔杰座 · QQ"},
		Duration: 253000,
	}
	merged, added := mergeArtistTracks(page1, []netease.Track{page1[0], qqDupOfPage1, newSong}, false)
	if added != 1 || len(merged) != 2 || merged[0].ID != 2001 || merged[1].ID != -9902 {
		t.Fatalf("cross-page dedup = (added=%d, %+v), want added=1 [2001, -9902]", added, merged)
	}
}

// A QQ synthetic artist page hides NetEase-only tabs/follow controls, never
// calls NetEase album/event/follow endpoints, and loads latest songs via bridge.
func TestQQArtistPageUIAndGuards(t *testing.T) {
	oldLatestOf, oldAlbums, oldEvents, oldFollow := artistLatestSongsOf, albumsBy, accountEvents, followArtist
	defer func() {
		artistLatestSongsOf, albumsBy, accountEvents, followArtist = oldLatestOf, oldAlbums, oldEvents, oldFollow
	}()

	asked := make(chan int64, 4)
	artistLatestSongsOf = func(id int64, _, _ int) ([]netease.Track, bool, int, error) {
		asked <- id
		return nil, false, 0, errors.New("offline")
	}
	albumsBy = func(id int64, _, _ int) ([]netease.AlbumProfile, bool, error) {
		t.Fatalf("albumsBy called for QQ artist %d", id)
		return nil, false, nil
	}
	accountEvents = func(uid int64, _ int, _ int64) ([]netease.Event, int64, bool, error) {
		t.Fatalf("accountEvents called for %d", uid)
		return nil, 0, false, nil
	}
	followArtist = func(id int64, _ bool) error {
		t.Fatalf("followArtist called for QQ artist %d", id)
		return nil
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &netease.Profile{UserID: 1, Nickname: "Tester"}
	a.artists[-2026] = &artistData{
		profile: &netease.ArtistProfile{
			Artist:    netease.Artist{ID: -2026, Name: "QQ歌手"},
			BriefDesc: "来自 QQ 音乐的歌手",
			Songs: []netease.Track{{
				ID:       -3001,
				Name:     "QQ热门曲",
				Artists:  []netease.Artist{{ID: -2026, Name: "QQ歌手"}},
				Album:    netease.Album{Name: "QQ专辑 · QQ"},
				Duration: 210000,
			}},
		},
	}
	// Leaving artistTab on artistAlbums from a NetEase artist must reset cleanly on QQ artist open.
	a.artistTab = artistAlbums
	a.open(route{page: pageArtist, id: -2026})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if a.artistTab != artistHot {
		t.Fatalf("artistTab = %d, want artistHot", a.artistTab)
	}
	for _, hidden := range []string{"关注", "已关注", "专辑", "动态"} {
		if _, ok := tt.Find(hidden); ok {
			t.Errorf("QQ artist page unexpectedly shows %q", hidden)
		}
	}
	if !tt.HasText("QQ热门曲") {
		t.Fatalf("QQ artist hot song missing from texts: %q", tt.Texts())
	}

	// Direct toggleFollow / loadAlbums guards reject negative IDs.
	a.toggleFollow(-2026)
	a.loadAlbums(-2026)

	if err := tt.Click("最新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case id := <-asked:
		if id != -2026 {
			t.Fatalf("artistLatestSongsOf asked for %d, want -2026", id)
		}
	case <-time.After(time.Second):
		t.Fatal("artistLatestSongsOf was not called for QQ artist")
	}
}

// Clicking a QQ artist link in Now Playing opens the artist page with the
// negative synthetic ID and asks artistDetailOf rather than NetEase directly.
func TestQQArtistLinkNavigation(t *testing.T) {
	oldDetailOf := artistDetailOf
	defer func() { artistDetailOf = oldDetailOf }()

	asked := make(chan int64, 4)
	artistDetailOf = func(id int64) (*netease.ArtistProfile, error) {
		asked <- id
		return nil, errors.New("offline")
	}

	a := newTestApp()
	a.settings = defaultSettings()
	qqTrack := netease.Track{
		ID:       -4001,
		Name:     "跨源歌曲",
		Artists:  []netease.Artist{{ID: -777, Name: "QQ合作歌手"}},
		Album:    netease.Album{Name: "单曲 · QQ"},
		Duration: 200000,
	}
	a.pl.Cue([]netease.Track{qqTrack})
	a.pl.SetLyrics(nil)
	a.nowPlaying = true

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	if err := tt.Click("QQ合作歌手"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.nowPlaying || a.route != (route{page: pageArtist, id: -777}) {
		t.Fatalf("after click: nowPlaying=%v route=%+v", a.nowPlaying, a.route)
	}
	select {
	case id := <-asked:
		if id != -777 {
			t.Fatalf("artistDetailOf asked for %d, want -777", id)
		}
	case <-time.After(time.Second):
		t.Fatal("artistDetailOf was not called for -777")
	}
}

func TestLegacyQQTrackArtistNameFallbackNavigation(t *testing.T) {
	oldDetailOf, oldResolve := artistDetailOf, resolveArtistByName
	defer func() {
		artistDetailOf, resolveArtistByName = oldDetailOf, oldResolve
	}()

	resolved := make(chan string, 1)
	asked := make(chan int64, 1)
	resolveArtistByName = func(name string, preferQQ bool) int64 {
		if !preferQQ {
			t.Errorf("preferQQ = false, want true")
		}
		resolved <- name
		return -888
	}
	artistDetailOf = func(id int64) (*netease.ArtistProfile, error) {
		asked <- id
		return nil, errors.New("offline")
	}

	a := newTestApp()
	a.settings = defaultSettings()
	qqTrack := netease.Track{
		ID:       -4002,
		Name:     "旧缓存QQ歌曲",
		Artists:  []netease.Artist{{ID: 0, Name: "旧会话QQ歌手"}},
		Album:    netease.Album{Name: "单曲 · QQ"},
		Duration: 200000,
	}
	a.pl.Cue([]netease.Track{qqTrack})
	a.pl.SetLyrics(nil)
	a.nowPlaying = true

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	if err := tt.Click("旧会话QQ歌手"); err != nil {
		t.Fatal(err)
	}
	var gotName string
	select {
	case gotName = <-resolved:
		if gotName != "旧会话QQ歌手" {
			t.Fatalf("resolved name=%q", gotName)
		}
	case <-time.After(time.Second):
		t.Fatal("resolveArtistByName not called")
	}
	// a.post drops callbacks when a.win is nil in headless tests; drive the landing openArtist call directly.
	a.openArtist(-888)
	select {
	case id := <-asked:
		if id != -888 {
			t.Fatalf("artistDetailOf asked for %d, want -888", id)
		}
	case <-time.After(time.Second):
		t.Fatal("artistDetailOf not called for -888")
	}
}
