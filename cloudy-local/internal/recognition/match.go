package recognition

import (
	"context"
	"math"
	"time"

	"netease-music-mygo/internal/music"
)

// Result is a catalog track and where the captured clip starts in it, if known.
type Result struct {
	Track   music.Track
	Start   *time.Duration
	HeardAt time.Time // when the clip began to sound, if it was heard just now
}

// Position is where the song is at now, if it has gone on playing since it
// was heard; where it was heard once it would have ended.
func (r Result) Position(now time.Time) (time.Duration, bool) {
	if r.Start == nil {
		return 0, false
	}
	at := *r.Start
	if !r.HeardAt.IsZero() && now.After(r.HeardAt) {
		if on := at + now.Sub(r.HeardAt); r.Track.Duration <= 0 || on < r.Track.Length() {
			return on, true
		}
	}
	return at, true
}

// Matcher names what a clip may be of: the source's Recognize.
type Matcher func(ctx context.Context, pcm []float32, rate int) ([]music.Recognized, error)

// results are what a source answered, at most three songs, each once, each
// with where it was heard if that lies in it, and none of those if the
// candidates disagree.
func results(found []music.Recognized) []Result {
	var out []Result
	seen := make(map[music.Ref]bool)
	for _, f := range found {
		t := f.Track
		if t.ID == "" || t.Name == "" || seen[t.Ref()] {
			continue
		}
		seen[t.Ref()] = true
		r := Result{Track: t}
		if f.Start != nil {
			ms := max(0, *f.Start)
			if (t.Duration <= 0 || ms < t.Duration) && ms <= int64(math.MaxInt64/time.Millisecond) {
				start := time.Duration(ms) * time.Millisecond
				r.Start = &start
			}
		}
		out = append(out, r)
		if len(out) == 3 {
			break
		}
	}
	settleStarts(out)
	return out
}

// startsApart is how far the candidates' positions may lie apart and still
// be believed.
const startsApart = 2 * time.Second

// settleStarts forgets the positions of candidates that disagree: NetEase
// now and then gave one candidate's to another (measured 2026-11-28), and
// a wrong one is worse than playing from the start.
func settleStarts(results []Result) {
	var lo, hi time.Duration
	n := 0
	for _, r := range results {
		if r.Start == nil {
			continue
		}
		if n == 0 || *r.Start < lo {
			lo = *r.Start
		}
		if n == 0 || *r.Start > hi {
			hi = *r.Start
		}
		n++
	}
	if n < 2 || hi-lo <= startsApart {
		return
	}
	for i := range results {
		results[i].Start = nil
	}
}
