package app

import (
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

// Seeked to the start of a line, the player's position stands still a while
// before the output goes: the clock waits for it rather than running ahead
// and snapping back each time it was 60 ms off (#551). Sent back further,
// as by a seek, it follows.
func TestLyricClockNeverStepsBackAfterASeek(t *testing.T) {
	var k lyricClock
	song := music.TrackKey{Ref: music.Ref{Source: "netease", ID: "1"}}
	now := time.Unix(1000, 0)
	frame := 16 * time.Millisecond
	at := 30 * time.Second
	last := k.read(now, at, song, true, 1)
	for i := 1; i < 60; i++ {
		now = now.Add(frame)
		pos := at
		if gone := time.Duration(i)*frame - 300*time.Millisecond; gone > 0 {
			pos += gone
		}
		got := k.read(now, pos, song, true, 1)
		if got < last {
			t.Fatalf("frame %d: the lyrics went back from %v to %v", i, last, got)
		}
		if got-pos > 2*lyricClockJump {
			t.Fatalf("frame %d: %v ahead of the music at %v", i, got, pos)
		}
		last = got
	}
	now = now.Add(frame)
	if got := k.read(now, last-2*time.Second, song, true, 1); got != last-2*time.Second {
		t.Fatalf("after a seek back: %v, want %v", got, last-2*time.Second)
	}
}
