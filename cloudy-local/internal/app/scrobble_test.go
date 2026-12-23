package app

import (
	"fmt"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
)

// Plays count on NetEase only when the listener turned it on, signed in,
// for NetEase songs heard to their end or for half a minute: a skip, an
// episode or a file of their own does not.
func TestScrobble(t *testing.T) {
	old := scrobbleEnd
	defer func() { scrobbleEnd = old }()
	defer func(works bool) { scrobbleWorks = works }(scrobbleWorks)
	scrobbleSource(t, true)
	got := make(chan [2]any, 8)
	scrobbleEnd = func(p music.ScrobblePlay, seconds int, ended bool) error {
		got <- [2]any{p.Track.ID, seconds}
		return nil
	}
	a := newTestApp()
	a.settings = defaultSettings()
	song := fixtureTrack(7, music.Track{Duration: 200000})
	a.profile = &music.Account{ID: "1"}
	a.listened(song, time.Minute, false)
	select {
	case <-got:
		t.Fatal("told NetEase with the setting off")
	case <-time.After(50 * time.Millisecond):
	}
	a.settings.Scrobble = true
	scrobbleWorks = false
	// Hidden: not told even when turned on.
	a.listened(song, time.Minute, true)
	select {
	case <-got:
		t.Fatal("told NetEase while the setting is hidden")
	case <-time.After(50 * time.Millisecond):
	}
	scrobbleWorks = true
	for _, c := range []struct {
		tr     music.Track
		played time.Duration
		ended  bool
	}{
		{song, 10 * time.Second, false},
		{fixtureTrack(8, music.Track{EpisodeID: "3"}), time.Minute, true},
		{fixtureTrack(-9, music.Track{LocalPath: "a.mp3"}), time.Minute, true},
	} {
		a.listened(c.tr, c.played, c.ended)
	}
	a.listened(song, 40*time.Second, false)
	a.listened(song, 150*time.Second, true)
	// Each goes on its own, in either order.
	want := map[[2]any]bool{{"7", 40}: true, {"7", 200}: true}
	for range len(want) {
		select {
		case g := <-got:
			if !want[g] {
				t.Errorf("told %v", g)
			}
			delete(want, g)
		case <-time.After(time.Second):
			t.Fatalf("not told %v", want)
		}
	}
	select {
	case g := <-got:
		t.Errorf("also told %v", g)
	case <-time.After(50 * time.Millisecond):
	}
}

// As the desktop client, every song whose start was told has its end told,
// in order after it, however short; one whose start was not, as it was
// turned on while it played, is not told at all.
func TestScrobbleNCBLEnds(t *testing.T) {
	oldStart, oldEnd := scrobbleStart, scrobbleEnd
	defer func() { scrobbleStart, scrobbleEnd = oldStart, oldEnd }()
	scrobbleSource(t, false)
	got := make(chan string, 8)
	scrobbleStart = func(p music.ScrobblePlay) error {
		got <- fmt.Sprintf("start %s", p.Track.ID)
		return nil
	}
	scrobbleEnd = func(p music.ScrobblePlay, seconds int, ended bool) error {
		got <- fmt.Sprintf("end %s %d %v %s", p.Track.ID, seconds, ended, p.Quality)
		return nil
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.Scrobble = true
	a.profile = &music.Account{ID: "1"}
	song := fixtureTrack(7, music.Track{Duration: 200000})

	// Untold start: no end.
	a.listened(song, time.Minute, false)
	// Told start (as scrobbleStarted keeps it), then a skip at 3 s.
	a.scrobbleStart = scrobblePlayOf(song, "lossless")
	a.listened(song, 3*time.Second, false)
	if a.scrobbleStart.Track.ID != "" {
		t.Fatal("start kept after its end")
	}
	a.scrobbleStart = scrobblePlayOf(song, "")
	a.listened(song, 199*time.Second, true)
	// An episode is never told.
	episode := fixtureTrack(8, music.Track{EpisodeID: "3"})
	a.scrobbleStart = scrobblePlayOf(episode, "")
	a.listened(episode, time.Minute, true)
	for _, want := range []string{"end 7 3 false lossless", "end 7 200 true "} {
		select {
		case g := <-got:
			if g != want {
				t.Errorf("told %q, want %q", g, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("not told %q", want)
		}
	}
	select {
	case g := <-got:
		t.Errorf("also told %v", g)
	case <-time.After(50 * time.Millisecond):
	}
}

// A song's start is told once it plays, once however often the player
// changes, at the level it streams at; not while it waits to play.
func TestScrobbleNCBLStarts(t *testing.T) {
	oldStart, oldEnd := scrobbleStart, scrobbleEnd
	defer func() { scrobbleStart, scrobbleEnd = oldStart, oldEnd }()
	scrobbleEnd = func(music.ScrobblePlay, int, bool) error { return nil }
	scrobbleSource(t, false)
	got := make(chan music.ScrobblePlay, 8)
	scrobbleStart = func(p music.ScrobblePlay) error {
		got <- p
		return nil
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.Scrobble = true
	a.profile = &music.Account{ID: "1"}
	a.pl.Cue([]music.Track{withRights(fixtureTrack(7, music.Track{Duration: 200000}), 8, nil)})
	a.scrobbleStarted()
	if a.scrobbleStart.Track.ID != "" {
		t.Fatal("told before it plays")
	}
	a.pl.SetStream(&player.Stream{Level: "hires"})
	a.pl.Hold(0)
	a.scrobbleStarted()
	a.scrobbleStarted()
	select {
	case p := <-got:
		if p.Track.Ref() != neteaseRef(7) || p.Quality != "hires" || string(p.Track.Extra) != `{"fee":8}` || p.Duration != 200000 {
			t.Errorf("told %+v", p)
		}
	case <-time.After(time.Second):
		t.Fatal("not told")
	}
	select {
	case p := <-got:
		t.Errorf("told again %+v", p)
	case <-time.After(50 * time.Millisecond):
	}
	// Once its end is told, it starts again: repeated.
	a.listened(*a.pl.Current(), time.Second, false)
	a.scrobbleStarted()
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("repeat not told")
	}
}

// Only the desktop client's log counts as told to NetEase, the web log's
// plays being dropped within a day.
func TestScrobbleToldOnlyAsDesktopClient(t *testing.T) {
	old := scrobbleEnd
	told := make(chan struct{})
	scrobbleEnd = func(music.ScrobblePlay, int, bool) error { close(told); return nil }
	defer func() { scrobbleEnd = old }()
	scrobbleSource(t, true)
	a := newTestApp()
	a.profile = &music.Account{ID: "42"}
	a.settings.Scrobble = true
	if a.listened(fixtureTrack(7, music.Track{Duration: 200000}), time.Minute, false) {
		t.Fatal("a web log play counted as told")
	}
	<-told // it goes in the background: past the test, it would find the real scrobbleEnd
}

// A plugin's paired logs go as the plugin says, whatever came before.
func TestScrobbleUsesSourceMode(t *testing.T) {
	src := newDemoSource(accountSource)
	withSources(t, src)
	if pairedScrobble() {
		t.Fatal("reported a missing extension")
	}
	src.ext.Scrobble = struct{ music.Scrobble }{}
	if !pairedScrobble() {
		t.Fatal("plugin inherited web fallback")
	}
	src.ext.ScrobbleEndOnly = true
	if pairedScrobble() {
		t.Fatal("paired a source that only takes ends")
	}
}

// scrobbleSource stands in for the account's source, taking plays as the
// web log (end only) or as the desktop client (paired).
func scrobbleSource(t *testing.T, endOnly bool) {
	src := newDemoSource(accountSource)
	src.ext.Scrobble = struct{ music.Scrobble }{}
	src.ext.ScrobbleEndOnly = endOnly
	withSources(t, src)
}
