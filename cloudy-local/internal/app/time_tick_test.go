package app

import (
	"testing"
	"time"
)

func TestNextTimeTick(t *testing.T) {
	ms := time.Millisecond
	for _, tc := range []struct {
		pos, dur time.Duration
		speed    float64
		want     time.Duration
	}{
		{pos: 100 * ms, dur: 0, speed: 1, want: 400 * ms},
		{pos: 600 * ms, dur: 0, speed: 1, want: 900 * ms},
		{pos: 500 * ms, dur: 0, speed: 1, want: time.Second},
		{pos: 100 * ms, dur: 200*time.Second + 200*ms, speed: 1, want: 400 * ms},
		{pos: 600 * ms, dur: 200*time.Second + 200*ms, speed: 1, want: 100 * ms},
		{pos: 100 * ms, dur: 0, speed: 2, want: 200 * ms},
	} {
		if got := nextTimeTick(tc.pos, tc.dur, tc.speed) - 10*ms; got != tc.want {
			t.Errorf("nextTimeTick(%v, %v, %v) = %v, want %v", tc.pos, tc.dur, tc.speed, got, tc.want)
		}
	}
	dur := 200*time.Second + 200*ms
	for pos := time.Duration(0); pos < 5*time.Second; {
		next := pos + nextTimeTick(pos, dur, 1)
		before := next - 11*ms
		if clock(before) == clock(next) && clock(dur-before) == clock(dur-next) {
			t.Fatalf("tick at %v changes no time shown", next)
		}
		pos = next
	}
}
