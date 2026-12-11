package multi

import (
	"context"
	"errors"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
)

// SetCrossSourceFallback lets the app control whether unplayable/trial tracks
// quietly fall back to the opposite music source. Nil defaults to enabled.
func (b *Bridge) SetCrossSourceFallback(fn func() bool) {
	b.mu.Lock()
	b.fallbackEnabled = fn
	b.mu.Unlock()
}

// SetOnFallback registers an optional callback invoked when playback switches
// to an alternate source.
func (b *Bridge) SetOnFallback(fn func(from, to music.Source, tr ncm.Track)) {
	b.mu.Lock()
	b.onFallback = fn
	b.mu.Unlock()
}

func (b *Bridge) isFallbackEnabled() bool {
	b.mu.RLock()
	fn := b.fallbackEnabled
	b.mu.RUnlock()
	if fn == nil {
		return true
	}
	return fn()
}

func (b *Bridge) notifyFallback(from, to music.Source, tr ncm.Track) {
	b.mu.RLock()
	fn := b.onFallback
	b.mu.RUnlock()
	if fn != nil {
		fn(from, to, tr)
	}
}

func isFallbackEligible(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, ncm.ErrNotSignedIn) || errors.Is(err, music.ErrNeedLogin) {
		return false
	}
	return errors.Is(err, ncm.ErrUnavailable) || errors.Is(err, music.ErrNoPermission) || errors.Is(err, music.ErrNotSupported)
}

func (b *Bridge) streamWithFallback(ctx context.Context, id int64, level string) (*ncm.Stream, error) {
	st, err := b.streamDirect(ctx, id, level)
	if err == nil || !b.isFallbackEnabled() || !isFallbackEligible(err) {
		return st, err
	}
	tr, fromSrc, ok := b.trackForFallback(ctx, id)
	if !ok {
		return nil, err
	}
	alt, ok := b.FindAlternative(ctx, tr)
	if !ok {
		return nil, err
	}
	altSt, altErr := b.streamDirect(ctx, alt.ID, level)
	if altErr != nil {
		return nil, err
	}
	toSrc := b.trackSource(alt.ID)
	b.notifyFallback(fromSrc, toSrc, tr)
	return altSt, nil
}

func (b *Bridge) trackForFallback(ctx context.Context, id int64) (ncm.Track, music.Source, bool) {
	if mt, ok := b.lookup(id); ok {
		tr := b.convert(mt)
		tr.Album.Name = StripSourceSuffix(tr.Album.Name, mt.Source)
		return tr, mt.Source, true
	}
	if tr, ok := b.lookupNeteaseTrack(id); ok {
		return tr, "netease", true
	}
	if id > 0 && nativeSongDetails != nil && (ctx == nil || ctx.Err() == nil) {
		if found, err := nativeSongDetails([]int64{id}); err == nil && len(found) > 0 {
			b.rememberNeteaseTrack(found[0])
			return found[0], "netease", true
		}
	}
	return ncm.Track{}, "", false
}
