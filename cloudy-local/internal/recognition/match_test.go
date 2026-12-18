package recognition

import (
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

func ms(n int64) *int64 { return &n }

func found(id, name string, start *int64) music.Recognized {
	return music.Recognized{Track: music.Track{Source: "netease", ID: id, Name: name, Duration: 200000}, Start: start}
}

// A source's answer comes as at most three songs, each once, those without
// an ID or a name left out, where each was heard kept if it lies in the
// song, a negative one taken as its start.
func TestResults(t *testing.T) {
	rs := results([]music.Recognized{
		found("19", "Test Song", ms(1020)),
		found("19", "Duplicate", nil),
		found("", "No catalog ID", nil),
		found("25", "Another candidate", nil),
		found("26", "At the beginning", ms(-180)),
		found("27", "A fourth", nil),
	})
	if len(rs) != 3 || rs[0].Track.ID != "19" || rs[1].Track.ID != "25" || rs[2].Track.ID != "26" {
		t.Fatalf("results=%+v", rs)
	}
	if at := rs[0].Start; at == nil || *at != 1020*time.Millisecond {
		t.Fatalf("expected a 1.020s match, got %v", at)
	}
	if rs[1].Start != nil {
		t.Fatal("a missing match position became an explicit seek")
	}
	if at := rs[2].Start; at == nil || *at != 0 {
		t.Fatalf("a negative position should seek to the beginning, got %v", at)
	}
	if rs := results([]music.Recognized{found("1", "Past its end", ms(300000))}); rs[0].Start != nil {
		t.Fatal("a position past the song's end was kept")
	}
	// The same ID of two sources is two songs.
	other := found("19", "Elsewhere", nil)
	other.Track.Source = "other"
	if rs := results([]music.Recognized{found("19", "Here", nil), other}); len(rs) != 2 {
		t.Fatalf("results=%+v", rs)
	}
}

// NetEase swapped the positions of two candidates now and then, and a song
// played from another's (2026-11-28): positions that disagree are dropped.
func TestDisagreeingPositionsDropped(t *testing.T) {
	a, b := found("1", "A", ms(123760)), found("2", "B", ms(60020))
	a.Track.Duration, b.Track.Duration = 0, 0
	rs := results([]music.Recognized{a, b})
	if len(rs) != 2 || rs[0].Start != nil || rs[1].Start != nil {
		t.Fatalf("results=%+v", rs)
	}
}
