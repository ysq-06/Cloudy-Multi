package app

import (
	"testing"
	"time"

	"netease-music-mygo/internal/netease"
)

// ← and → on Now Playing move 5 s, not before the song's start nor onto
// its very end (#118).
func TestSeekByKeepsWithinSong(t *testing.T) {
	a := newTestApp()
	a.seekBy(seekStep) // nothing plays: nothing happens
	a.pl.Cue([]netease.Track{{ID: 1, Name: "歌", Duration: 20000}})
	a.pl.Seek(10 * time.Second)
	for _, step := range []struct {
		by, want time.Duration
	}{
		{seekStep, 15 * time.Second},
		{seekStep, 19 * time.Second},
		{-seekStep, 14 * time.Second},
		{-seekStep, 9 * time.Second},
		{-seekStep, 4 * time.Second},
		{-seekStep, 0},
	} {
		a.seekBy(step.by)
		if got := a.pl.Position(); got != step.want {
			t.Fatalf("by %v: at %v, want %v", step.by, got, step.want)
		}
	}
}
