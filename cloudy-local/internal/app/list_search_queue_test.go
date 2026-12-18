package app

import (
	"testing"

	"netease-music-mygo/internal/music"
)

// A song found by a search of the list plays among all of the list, sorted
// as it shows (#213); an album opened stays that album.
func TestSearchedSongPlaysInItsList(t *testing.T) {
	song := func(id int64, name, singer string, album int64, ms int64) music.Track {
		return fixtureTrack(id, music.Track{Name: name, Duration: ms, Artists: []music.Artist{{Name: singer}}, Album: music.Album{ID: fixtureID(album), Name: "专辑" + string(rune('A'+album)), Thread: "R_AL_3_" + fixtureID(album)}})
	}
	list := []music.Track{song(1, "晴天", "周杰伦", 1, 200000), song(2, "Anchor", "Novo Amor", 2, 300000),
		song(3, "稻香", "周杰伦", 1, 100000), song(3, "稻香", "周杰伦", 1, 100000),
	}
	ids := func(q []music.Track) (out []int64) {
		for _, tr := range q {
			out = append(out, trackNum(tr))
		}
		return
	}
	for _, tc := range []struct {
		name, query string
		sort        int
		album       bool
		pick, at    int
		want        []int64
	}{
		{"unsearched", "", 0, false, 1, 1, []int64{1, 2, 3, 3}},
		{"searched", "周杰伦", 0, false, 1, 2, []int64{1, 2, 3, 3}},
		{"the second of the same song", "稻香", 0, false, 1, 3, []int64{1, 2, 3, 3}},
		{"searched and sorted", "anchor", 3, false, 0, 0, []int64{2, 1, 3, 3}},
		{"searched in an album", "周杰伦", sortAlbum, true, 1, 1, []int64{1, 3, 3}},
	} {
		a := newTestApp()
		a.route = route{page: pagePlaylist, ref: neteaseRef(1)}
		a.plView = plView{route: a.route, query: tc.query, sort: tc.sort}
		if tc.album {
			a.plView.album = albumKey(&list[0])
		}
		shown := a.listShown(list)
		q, at := a.queueShown(shown, tc.pick)
		if got := ids(q); len(got) != len(tc.want) || at != tc.at {
			t.Errorf("%s: %v at %d, want %v at %d", tc.name, got, at, tc.want, tc.at)
			continue
		}
		for i := range tc.want {
			if trackNum(&q[i]) != tc.want[i] {
				t.Errorf("%s: %v, want %v", tc.name, ids(q), tc.want)
				break
			}
		}
	}
	if list[0].ID != "1" {
		t.Error("the list's own songs moved")
	}
}

// A click on a song found replaces the queue with the whole list, from it.
func TestClickOnSearchedSongQueuesTheList(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.route = route{page: pagePlaylist, ref: neteaseRef(1)}
	list := []music.Track{fixtureTrack(1, music.Track{Name: "晴天", LocalPath: "a"}), fixtureTrack(2, music.Track{Name: "稻香", LocalPath: "b"})}
	a.plView = plView{route: a.route, query: "稻香"}
	a.playPicked(a.queueShown(a.listShown(list), 0))
	if q := a.pl.Queue(); len(q) != 2 || a.pl.Current() == nil || a.pl.Current().ID != "2" {
		t.Errorf("queue of %d, playing %v", len(q), a.pl.Current())
	}
}
