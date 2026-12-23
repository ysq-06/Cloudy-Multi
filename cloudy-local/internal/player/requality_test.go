package player

import (
	"context"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

// A level chosen while a song plays takes at once: the song loads again at
// it, from where it was, still playing, and the same song (#60).
func TestRequalityReloadsWhatPlaysAtOnce(t *testing.T) {
	quietNavigation(t)
	st := retryAudio(t)
	var asked []string
	songURL = func(ctx context.Context, id int64, level string) (*Stream, error) {
		asked = append(asked, level)
		s := *st
		s.Level = level
		return &s, nil
	}
	level := "exhigh"
	p, ch := navigationPlayer(t, []music.Track{{Source: "netease", ID: "1", Duration: 5000}, {Source: "netease", ID: "2"}})
	p.Quality = func(string) string { return level }
	p.Jump(0)
	finishNavigation(t, p, ch)
	p.Seek(1500 * time.Millisecond)
	level = "lossless"
	p.Requality()
	finishNavigation(t, p, ch)
	if len(asked) < 2 || asked[len(asked)-1] != "lossless" {
		t.Fatalf("levels asked: %v", asked)
	}
	if p.Current().ID != "1" || !p.Playing() || !p.Ready() {
		t.Fatalf("after the change: current=%v playing=%v ready=%v", p.Current().ID, p.Playing(), p.Ready())
	}
	if at := p.Position(); at < time.Second {
		t.Errorf("started over at %v, not from where it was", at)
	}
}

type pickedMedia struct {
	testMedia
	pick string
}

func (m *pickedMedia) PlaybackOverride(music.Ref) (string, bool) { return m.pick, m.pick != "" }

func TestRequalityPinnedSourceSkipsOldCopy(t *testing.T) {
	quietNavigation(t)
	tr := music.Track{Source: "netease", ID: "1", Duration: 5000}
	p, ch := navigationPlayer(t, []music.Track{tr})
	m := &pickedMedia{}
	p.Media = m
	p.Quality = func(string) string { return "standard" }
	cacheNavigationTrack(t, p, 1)
	p.Jump(0)
	finishNavigation(t, p, ch)
	p.Seek(1500 * time.Millisecond)
	st := retryAudio(t)
	asked := make(chan string, 2)
	songURL = func(ctx context.Context, id int64, level string) (*Stream, error) {
		asked <- level
		s := *st
		s.Level = level
		return &s, nil
	}
	p.LocalFile = func(music.Track) string { return "testdata/seek.mp3" }
	m.pick = "lossless"
	p.Requality()
	finishNavigation(t, p, ch)
	select {
	case got := <-asked:
		if got != "lossless" {
			t.Fatal(got)
		}
	default:
		t.Fatal("used downloaded or cached copy")
	}
	if p.Position() < time.Second || !p.Playing() {
		t.Fatal("lost playback state")
	}
	if dl, _, ok := p.Cache.lookup("1", "flac24bit"); ok {
		dl.Close()
		t.Fatal("unknown high tier reused low cache")
	}
}
