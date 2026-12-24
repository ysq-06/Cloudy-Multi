package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/music"
)

// A change in membership can affect the options for every track, including
// cross-source matches. Old probes publish only if their pointer still matches.
func (a *app) resetPlaybackAccount(id string) {
	m := a.multiMedia
	if m == nil {
		return
	}
	m.mu.Lock()
	clear(m.probes)
	clear(m.routeCache)
	delete(m.health, id)
	for ref, ids := range m.skipped {
		for i, s := range ids {
			if s == id {
				m.skipped[ref] = append(ids[:i], ids[i+1:]...)
				break
			}
		}
	}
	m.mu.Unlock()
	diag.Note("quality-reset: account=%s", id)
}

// A plugin may ignore cancellation. Never let that pin the player or a probe.
func streamBeforeDeadline(ctx context.Context, src music.Source, id, q string) (*music.Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		st  *music.Stream
		err error
	}
	ch := make(chan result, 1)
	go func() { st, err := src.Stream(ctx, id, q); ch <- result{st, err} }()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.st, r.err
	}
}

// Automatic selection is a policy, never a literal level sent to a source.
// Leave room for lower tiers even when the top one times out.
func requestStream(ctx context.Context, src music.Source, id, q string, auto bool, meta music.Track) (*music.Stream, string, error) {
	if !auto {
		st, err := streamBeforeDeadline(ctx, src, id, q)
		return st, q, err
	}
	specs := declaredTiersForSource(src)
	last := error(music.ErrNoStream)
	for i, spec := range specs {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		timeout := 2 * time.Second
		if deadline, ok := ctx.Deadline(); ok {
			timeout = min(timeout, max(650*time.Millisecond, time.Until(deadline)/time.Duration(len(specs)-i)))
		}
		call, cancel := context.WithTimeout(ctx, timeout)
		st, err := streamBeforeDeadline(call, src, id, spec.rawID)
		cancel()
		if err == nil && st != nil && strings.TrimSpace(st.URL) != "" && !isLikelyPreviewStream(st, meta) {
			return st, spec.rawID, nil
		}
		if errors.Is(err, music.ErrSignIn) || errors.Is(err, music.ErrSetup) || errors.Is(err, context.Canceled) {
			return nil, spec.rawID, err
		}
		if err != nil {
			last = err
		} else {
			last = music.ErrNoStream
		}
	}
	return nil, "", last
}
