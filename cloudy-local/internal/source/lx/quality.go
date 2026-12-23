package lx

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/legacymusic"
)

var qualityOrder = []string{"128k", "192k", "320k", "flac", "flac24bit", "master"}

// Candidate represents an enabled, healthy LX source endpoint or JS script
// considered during concurrent quality selection.
type Candidate struct {
	ID      string
	Name    string
	BaseURL string
	APIKey  string
	Script  string
}

// QualityIndex returns the ordered tier index for an LX quality string
// Unknown values use the 320k rank.
func QualityIndex(q string) int {
	q = canonicalQuality(q)
	for i, tier := range qualityOrder {
		if q == tier {
			return i
		}
	}
	return 2
}

// CompareQuality returns <0 if a is preferable to b for target, >0 if b is
// preferable, and 0 if equivalent. Exact match and smaller tier distance win;
// on equal distance, higher quality wins.
func CompareQuality(target, a, b string) int {
	tIdx := QualityIndex(target)
	aIdx := QualityIndex(a)
	bIdx := QualityIndex(b)
	aDist := aIdx - tIdx
	if aDist < 0 {
		aDist = -aDist
	}
	bDist := bIdx - tIdx
	if bDist < 0 {
		bDist = -bDist
	}
	if aDist != bDist {
		if aDist < bDist {
			return -1
		}
		return 1
	}
	if aIdx != bIdx {
		if aIdx > bIdx {
			return -1
		}
		return 1
	}
	return 0
}

// FallbackQualities returns all quality tiers other than target sorted from
// closest to farthest relative to target.
func FallbackQualities(target string) []string {
	t := mapQuality(target)
	out := make([]string, 0, len(qualityOrder)-1)
	for _, q := range qualityOrder {
		if q != t {
			out = append(out, q)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int {
		return CompareQuality(t, a, b)
	})
	return out
}

type probeAttempt struct {
	idx      int
	res      *StreamResult
	err      error
	timedOut bool
}

func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func probeConcurrent(ctx context.Context, candidates []Candidate, indices []int, source, songID, quality string, meta TrackMeta, timeout time.Duration) <-chan probeAttempt {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	ch := make(chan probeAttempt, len(indices))
	var wg sync.WaitGroup
	for _, idx := range indices {
		idx := idx
		cand := candidates[idx]
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := New(Config{
				Enabled:    true,
				BaseURL:    cand.BaseURL,
				APIKey:     cand.APIKey,
				ScriptName: cand.Name,
				Script:     cand.Script,
			}).StreamURLWithMeta(probeCtx, source, songID, quality, meta)
			ch <- probeAttempt{
				idx:      idx,
				res:      res,
				err:      err,
				timedOut: isTimeoutErr(err),
			}
		}()
	}
	go func() {
		wg.Wait()
		cancel()
		close(ch)
	}()
	return ch
}

// SelectBestStream concurrently probes available LX candidates for the target
// quality and returns an exact match immediately if found, or the playable
// stream whose actual quality is closest to target.
func SelectBestStream(ctx context.Context, candidates []Candidate, source, songID, targetLevel string) (*StreamResult, Candidate, error) {
	return SelectBestStreamWithMeta(ctx, candidates, source, songID, targetLevel, TrackMeta{})
}

// SelectBestStreamWithMeta concurrently probes available LX candidates with
// optional track metadata for JS bridge scripts.
func SelectBestStreamWithMeta(ctx context.Context, candidates []Candidate, source, songID, targetLevel string, meta TrackMeta) (*StreamResult, Candidate, error) {
	if len(candidates) == 0 {
		return nil, Candidate{}, music.ErrNotSupported
	}
	if ctx == nil {
		ctx = context.Background()
	}
	target := mapQuality(targetLevel)
	p1Timeout := 2500 * time.Millisecond
	p2Timeout := 2000 * time.Millisecond
	for _, c := range candidates {
		if strings.TrimSpace(c.Script) != "" {
			p1Timeout = 3500 * time.Millisecond
			p2Timeout = 2500 * time.Millisecond
			break
		}
	}

	allIndices := make([]int, len(candidates))
	for i := range candidates {
		allIndices[i] = i
	}

	var (
		best     *StreamResult
		bestIdx  = -1
		lastErr  error
		timedOut = make([]bool, len(candidates))
	)
	record := func(idx int, res *StreamResult) {
		if res == nil {
			return
		}
		if best == nil {
			best = res
			bestIdx = idx
			return
		}
		cmp := CompareQuality(target, res.Quality, best.Quality)
		if cmp < 0 || (cmp == 0 && idx < bestIdx) {
			best = res
			bestIdx = idx
		}
	}

	// Phase 1: probe all candidates concurrently for the exact target quality.
	p1Ctx, p1Cancel := context.WithCancel(ctx)
	ch1 := probeConcurrent(p1Ctx, candidates, allIndices, source, songID, target, meta, p1Timeout)
	for att := range ch1 {
		if att.err == nil && att.res != nil {
			if att.res.Quality == target {
				p1Cancel()
				return att.res, candidates[att.idx], nil
			}
			record(att.idx, att.res)
			continue
		}
		if att.timedOut {
			timedOut[att.idx] = true
		}
		if att.err != nil {
			lastErr = att.err
		}
	}
	p1Cancel()

	// Collect responsive (non-timed-out) candidates for fallback probes.
	responsive := make([]int, 0, len(candidates))
	for i := range candidates {
		if !timedOut[i] {
			responsive = append(responsive, i)
		}
	}
	if len(responsive) == 0 {
		if best != nil {
			return best, candidates[bestIdx], nil
		}
		if lastErr == nil {
			lastErr = music.ErrNotSupported
		}
		return nil, Candidate{}, lastErr
	}

	// Phase 2: step through fallback qualities ordered closest to target.
	for _, q := range FallbackQualities(target) {
		if best != nil && CompareQuality(target, best.Quality, q) <= 0 {
			return best, candidates[bestIdx], nil
		}
		p2Ctx, p2Cancel := context.WithCancel(ctx)
		ch2 := probeConcurrent(p2Ctx, candidates, responsive, source, songID, q, meta, p2Timeout)
		matchedTier := false
		for att := range ch2 {
			if att.err == nil && att.res != nil {
				record(att.idx, att.res)
				if CompareQuality(target, att.res.Quality, q) <= 0 && !matchedTier {
					matchedTier = true
					p2Cancel()
				}
				continue
			}
			if att.err != nil {
				lastErr = att.err
			}
		}
		p2Cancel()
		if matchedTier && best != nil {
			return best, candidates[bestIdx], nil
		}
	}

	if best != nil {
		return best, candidates[bestIdx], nil
	}
	if lastErr == nil {
		lastErr = music.ErrNotSupported
	}
	return nil, Candidate{}, lastErr
}
