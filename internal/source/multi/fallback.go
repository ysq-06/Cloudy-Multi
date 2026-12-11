package multi

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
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

// SetLXConfig registers a snapshot reader for the experimental LX custom source.
func (b *Bridge) SetLXConfig(fn func() lx.Config) {
	b.mu.Lock()
	b.lxConfig = fn
	b.mu.Unlock()
}

func (b *Bridge) getLXConfig() lx.Config {
	b.mu.RLock()
	fn := b.lxConfig
	b.mu.RUnlock()
	if fn == nil {
		return lx.Config{}
	}
	return fn()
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
	if err == nil || !isFallbackEligible(err) {
		return st, err
	}
	tr, fromSrc, ok := b.trackForFallback(ctx, id)
	if ok && b.isFallbackEnabled() {
		if alt, found := b.FindAlternative(ctx, tr); found {
			if altSt, altErr := b.streamDirect(ctx, alt.ID, level); altErr == nil {
				b.notifyFallback(fromSrc, b.trackSource(alt.ID), tr)
				return altSt, nil
			}
		}
	}
	if lxCfg := b.getLXConfig(); lxCfg.Enabled && strings.TrimSpace(lxCfg.BaseURL) != "" {
		if src, songID, meta, resolved := b.lxTrackIdentity(id, tr, fromSrc, ok); resolved {
			if res, lxErr := lx.New(lxCfg).StreamURL(ctx, string(src), songID, b.levelFor(src, level)); lxErr == nil && res != nil {
				b.notifyFallback(src, "lx", meta)
				return &ncm.Stream{URL: res.URL, Type: res.Format, Source: "lx", Level: res.Level}, nil
			}
		}
	}
	return nil, err
}

func (b *Bridge) lxTrackIdentity(id int64, tr ncm.Track, fromSrc music.Source, haveTrack bool) (music.Source, string, ncm.Track, bool) {
	if mt, ok := b.lookup(id); ok {
		meta := tr
		if !haveTrack {
			meta = b.convert(mt)
			meta.Album.Name = StripSourceSuffix(meta.Album.Name, mt.Source)
		}
		return mt.Source, mt.ID, meta, true
	}
	if id > 0 {
		meta := tr
		if !haveTrack {
			if cached, ok := b.lookupNeteaseTrack(id); ok {
				meta = cached
			} else {
				meta = ncm.Track{ID: id}
			}
		}
		if fromSrc == "" {
			fromSrc = "netease"
		}
		return fromSrc, strconv.FormatInt(id, 10), meta, true
	}
	return "", "", ncm.Track{}, false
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
