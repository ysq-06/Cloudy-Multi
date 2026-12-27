package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

// Not into one of the day's songs, from its menu: it leaves the list, and
// the song NetEase gives for it takes its place.
func TestDailyDislike(t *testing.T) {
	asked := make(chan string, 1)
	old := dailyDislike
	dailyDislike = func(id string) (*music.Track, error) {
		asked <- id
		return new(namedSong(9, "新的一首")), nil
	}
	defer func() { dailyDislike = old }()
	a := editTestApp()
	a.daily = []music.Track{namedSong(1, "一"), namedSong(2, "二"), namedSong(3, "三")}
	label, do := a.dislikeKind(&a.daily[1])
	if label != "不感兴趣" || do == nil {
		t.Fatalf("a daily song's menu has no 不感兴趣: %q", label)
	}
	do()
	if id := <-asked; id != "2" {
		t.Fatalf("told NetEase of song %s", id)
	}
	if len(a.daily) != 2 {
		t.Fatalf("the song stayed: %d songs", len(a.daily))
	}
	// What the request posts, without a window to post it to.
	a.recommendationReplaced(&a.daily, 1, new(fixtureSong(9)), nil)
	var ids []int64
	for _, d := range a.daily {
		ids = append(ids, trackNum(&d))
	}
	if len(ids) != 3 || ids[0] != 1 || ids[1] != 9 || ids[2] != 3 {
		t.Fatalf("daily songs after: %v", ids)
	}
	if _, do := a.dislikeKind(new(fixtureSong(50))); do != nil {
		t.Fatal("a song of no recommendation offers 不感兴趣")
	}
	a.profile = nil
	if _, do := a.dislikeKind(&a.daily[0]); do != nil {
		t.Fatal("signed out, 不感兴趣 shows")
	}
}

// A style song's menu removes it from style picks even if it also occurs in Daily.
func TestStyleDislike(t *testing.T) {
	a := editTestApp()
	a.route.page = pageStyle
	a.daily = []music.Track{namedSong(1, "一")}
	a.style.songs.Tracks = []music.Track{a.daily[0], namedSong(2, "二")}
	if label, do := a.dislikeKind(&a.style.songs.Tracks[1]); label != "不感兴趣" || do == nil {
		t.Fatal("missing style action")
	}
	asked := make(chan string, 1)
	old := dailyDislike
	dailyDislike = func(id string) (*music.Track, error) { asked <- id; return nil, nil }
	defer func() { dailyDislike = old }()
	var action func()
	for _, group := range a.songActions(&a.style.songs.Tracks[0], music.Ref{}) {
		for _, item := range group {
			if item.label == "不感兴趣" {
				action = item.do
			}
		}
	}
	if action == nil {
		t.Fatal("missing song menu action")
	}
	a.route.page = pageDaily
	action()
	select {
	case id := <-asked:
		if id != "1" {
			t.Fatal(id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing feedback")
	}
	if len(a.daily) != 1 || len(a.style.songs.Tracks) != 1 || a.style.songs.Tracks[0].ID != "2" {
		t.Fatal("wrong recommendation removed")
	}
	a.recommendationReplaced(&a.style.songs.Tracks, 0, new(fixtureSong(9)), nil)
	if len(a.style.songs.Tracks) != 2 || a.style.songs.Tracks[0].ID != "9" || len(a.daily) != 1 {
		t.Fatal("wrong replacement")
	}
}

// By the heart in Now Playing, 添加到歌单 stands where 不感兴趣 did (#403),
// for a day's song as for any other, and opens the listener's playlists.
func TestNowPlayingAddToPlaylist(t *testing.T) {
	a := editTestApp()
	a.daily = []music.Track{fixtureTrack(1, music.Track{Name: "一张相片", Duration: 200000})}
	a.pl.Cue(a.daily)
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1100, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("不感兴趣"); ok {
		t.Fatal("不感兴趣 still stands by the heart")
	}
	if err := tt.Click("添加到歌单"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !a.menu.open || !tt.HasText("通勤") {
		t.Fatal("添加到歌单 opened no playlists")
	}
}
