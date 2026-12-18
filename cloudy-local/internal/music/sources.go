package music

import (
	"context"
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
