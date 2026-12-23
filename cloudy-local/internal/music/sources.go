package music

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
)

// Sources are the sources Cloudy has, by their IDs: what a Ref is asked
// of. Sources come and go as plugins are installed, while what plays asks
// of them from other goroutines.
type Sources struct {
	mu sync.RWMutex
	by map[string]Source
}

// Set adds src, in place of a source of its ID.
func (s *Sources) Set(src Source) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.by == nil {
		s.by = map[string]Source{}
	}
	s.by[src.Info().ID] = src
}

// Remove takes the source of id away.
func (s *Sources) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.by, id)
}

// All are the sources, ordered by ID: a copy, which their methods may be
// called on without holding the others up.
func (s *Sources) All() []Source {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0, len(s.by))
	for id := range s.by {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]Source, len(ids))
	for i, id := range ids {
		out[i] = s.by[id]
	}
	return out
}

// Of returns the source ref is of, or ErrNoSource.
func (s *Sources) Of(ref Ref) (Source, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if src, ok := s.by[ref.Source]; ok {
		return src, nil
	}
	return nil, ErrNoSource
}

// Stream asks ref's source for its stream at quality.
func (s *Sources) Stream(ctx context.Context, ref Ref, quality string) (*Stream, error) {
	src, err := s.Of(ref)
	if err != nil {
		return nil, err
	}
	return src.Stream(ctx, ref.ID, quality)
}

// Lyrics asks ref's source for its lyrics.
func (s *Sources) Lyrics(ctx context.Context, ref Ref) (*Lyrics, error) {
	src, err := s.Of(ref)
	if err != nil {
		return nil, err
	}
	return src.Lyrics(ctx, ref.ID)
}

type extraKey struct{}

// WithTracks carries what their source keeps with tracks (Track.Extra) to a
// call that names them by ID, for the source to have it back.
func WithTracks(ctx context.Context, tracks ...Track) context.Context {
	extras := map[string]json.RawMessage{}
	for _, t := range tracks {
		if t.ID != "" && len(t.Extra) > 0 {
			extras[t.ID] = t.Extra
		}
	}
	if len(extras) == 0 {
		return ctx
	}
	return context.WithValue(ctx, extraKey{}, extras)
}

// ExtrasOf are the Extra that ctx carries of the tracks ids, by their ID:
// nil for none.
func ExtrasOf(ctx context.Context, ids ...string) map[string]json.RawMessage {
	extras, _ := ctx.Value(extraKey{}).(map[string]json.RawMessage)
	var out map[string]json.RawMessage
	for _, id := range ids {
		if x := extras[id]; len(x) > 0 {
			if out == nil {
				out = map[string]json.RawMessage{}
			}
			out[id] = x
		}
	}
	return out
}
