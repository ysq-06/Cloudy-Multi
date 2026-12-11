package multi

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

// SourcePolicy describes the unified source priority order (including
// "netease", "qq", and LX entry IDs) together with enabled LX entries.
type SourcePolicy struct {
	Order              []string
	LXEnabled          bool
	LXQualityBestMatch bool
	LXSources          []lx.Entry
	Unavailable        map[string]bool
	ResolvedURLs       map[string]string
	SupportedPlatforms map[string][]string
}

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

// SetSourcePolicy registers a snapshot reader for unified source priority and
// multi-LX configuration.
func (b *Bridge) SetSourcePolicy(fn func() SourcePolicy) {
	b.mu.Lock()
	b.sourcePolicy = fn
	b.mu.Unlock()
}

// SetLXConfig registers a single-source LX config snapshot (compatibility helper).
func (b *Bridge) SetLXConfig(fn func() lx.Config) {
	if fn == nil {
		b.SetSourcePolicy(nil)
		return
	}
	b.SetSourcePolicy(func() SourcePolicy {
		cfg := fn()
		if strings.TrimSpace(cfg.BaseURL) == "" {
			return SourcePolicy{LXEnabled: cfg.Enabled}
		}
		entry := lx.Entry{
			ID:      "lx-default",
			Name:    cfg.ScriptName,
			BaseURL: cfg.BaseURL,
			APIKey:  cfg.APIKey,
			Enabled: true,
		}
		return SourcePolicy{
			Order:     []string{lx.SourceNetease, lx.SourceQQ, entry.ID},
			LXEnabled: cfg.Enabled,
			LXSources: []lx.Entry{entry},
		}
	})
}

func (b *Bridge) getSourcePolicy() SourcePolicy {
	b.mu.RLock()
	fn := b.sourcePolicy
	b.mu.RUnlock()
	if fn == nil {
		return SourcePolicy{}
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
	ownSrc := b.trackSource(id)
	policy := b.getSourcePolicy()
	order := lx.NormalizeSourceOrder(policy.Order, policy.LXSources)
	ownIdx := slices.Index(order, string(ownSrc))

	lxByID := make(map[string]lx.Entry, len(policy.LXSources))
	for _, entry := range policy.LXSources {
		if entry.ID != "" {
			lxByID[entry.ID] = entry
		}
	}

	tried := map[string]bool{string(ownSrc): true}
	var cachedMeta ncm.Track
	var cachedFrom music.Source
	var metaResolved, metaOK bool
	resolveMeta := func() (ncm.Track, music.Source, bool) {
		if !metaResolved {
			cachedMeta, cachedFrom, metaOK = b.trackForFallback(ctx, id)
			metaResolved = true
		}
		return cachedMeta, cachedFrom, metaOK
	}

	eligibleLXCandidate := func(entry lx.Entry) (lx.Candidate, bool) {
		if !policy.LXEnabled || !entry.Enabled || policy.Unavailable[entry.ID] {
			return lx.Candidate{}, false
		}
		script := strings.TrimSpace(entry.Script)
		baseURL := strings.TrimSpace(entry.BaseURL)
		if resolved := strings.TrimSpace(policy.ResolvedURLs[entry.ID]); resolved != "" {
			baseURL = resolved
		}
		if script == "" && baseURL == "" {
			return lx.Candidate{}, false
		}
		return lx.Candidate{
			ID:      entry.ID,
			Name:    entry.Name,
			BaseURL: baseURL,
			APIKey:  entry.APIKey,
			Script:  script,
		}, true
	}

	toLXMeta := func(tr ncm.Track) lx.TrackMeta {
		artists := make([]string, 0, len(tr.Artists))
		for _, ar := range tr.Artists {
			if s := strings.TrimSpace(ar.Name); s != "" {
				artists = append(artists, s)
			}
		}
		return lx.TrackMeta{
			Name:       tr.Name,
			Artist:     strings.Join(artists, " / "),
			Album:      tr.Album.Name,
			DurationMs: tr.Duration,
		}
	}

	var (
		altOnce     sync.Once
		altLXSrc    music.Source
		altLXSongID string
		altLXOK     bool
	)
	resolveAltLXIdentity := func(baseSrc music.Source, meta ncm.Track) (music.Source, string, bool) {
		altOnce.Do(func() {
			if meta.Name != "" {
				if alt, found := b.FindAlternative(ctx, meta); found {
					altSrc, altSongID, _, ok := b.lxTrackIdentity(alt.ID, alt, b.trackSource(alt.ID), true)
					if ok && altSrc != baseSrc && altSongID != "" {
						altLXSrc = altSrc
						altLXSongID = altSongID
						altLXOK = true
					}
				}
			}
		})
		return altLXSrc, altLXSongID, altLXOK
	}

	raceLXPlatforms := func(src music.Source, songID string, meta ncm.Track, query func(qCtx context.Context, s music.Source, id string) (*lx.StreamResult, error)) (*lx.StreamResult, error) {
		raceCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		type raceRes struct {
			res *lx.StreamResult
			err error
		}
		ch := make(chan raceRes, 2)
		primaryFailed := make(chan struct{})
		go func() {
			res, err := query(raceCtx, src, songID)
			if err != nil || res == nil {
				close(primaryFailed)
			}
			ch <- raceRes{res: res, err: err}
		}()
		go func() {
			timer := time.NewTimer(150 * time.Millisecond)
			select {
			case <-raceCtx.Done():
				timer.Stop()
				ch <- raceRes{err: raceCtx.Err()}
				return
			case <-primaryFailed:
				timer.Stop()
			case <-timer.C:
			}
			altSrc, altSongID, ok := resolveAltLXIdentity(src, meta)
			if !ok {
				ch <- raceRes{err: music.ErrNotSupported}
				return
			}
			res, err := query(raceCtx, altSrc, altSongID)
			ch <- raceRes{res: res, err: err}
		}()
		var lastErr error
		for range 2 {
			r := <-ch
			if r.err == nil && r.res != nil {
				cancel()
				return r.res, nil
			}
			if r.err != nil {
				lastErr = r.err
			}
		}
		return nil, lastErr
	}

	entryPlatforms := func(entry lx.Entry) []string {
		if ps := lx.NormalizePlatforms(policy.SupportedPlatforms[entry.ID]); len(ps) > 0 {
			return ps
		}
		return lx.NormalizePlatforms(entry.Platforms)
	}
	entrySupports := func(entry lx.Entry, s music.Source) bool {
		return lx.SupportsPlatform(entryPlatforms(entry), string(s))
	}
	oppositeSource := func(s music.Source) music.Source {
		switch s {
		case music.Source(lx.SourceNetease):
			return music.Source(lx.SourceQQ)
		case music.Source(lx.SourceQQ):
			return music.Source(lx.SourceNetease)
		default:
			return ""
		}
	}

	tryLX := func(entry lx.Entry) (*ncm.Stream, bool) {
		cand, ok := eligibleLXCandidate(entry)
		if !ok {
			return nil, false
		}
		tr, fromSrc, haveTrack := resolveMeta()
		src, songID, meta, ok := b.lxTrackIdentity(id, tr, fromSrc, haveTrack)
		if !ok {
			return nil, false
		}
		allowPrimary := entrySupports(entry, src)
		altTarget := oppositeSource(src)
		allowAlt := altTarget != "" && entrySupports(entry, altTarget)
		if !allowPrimary && !allowAlt {
			return nil, false
		}
		lxMeta := toLXMeta(meta)
		client := lx.New(lx.Config{
			Enabled:    true,
			BaseURL:    cand.BaseURL,
			APIKey:     cand.APIKey,
			ScriptName: cand.Name,
			Script:     cand.Script,
		})
		query := func(qCtx context.Context, s music.Source, sID string) (*lx.StreamResult, error) {
			return client.StreamURLWithMeta(qCtx, string(s), sID, b.levelFor(s, level), lxMeta)
		}
		var (
			res   *lx.StreamResult
			lxErr error
		)
		switch {
		case allowPrimary && allowAlt:
			res, lxErr = raceLXPlatforms(src, songID, meta, query)
		case allowPrimary:
			res, lxErr = query(ctx, src, songID)
		default:
			altSrc, altSongID, found := resolveAltLXIdentity(src, meta)
			if !found || !entrySupports(entry, altSrc) {
				return nil, false
			}
			res, lxErr = query(ctx, altSrc, altSongID)
		}
		if lxErr != nil || res == nil {
			return nil, false
		}
		b.notifyFallback(src, "lx", meta)
		return &ncm.Stream{URL: res.URL, Type: res.Format, Source: "lx", Level: res.Level}, true
	}

	tryLXBestMatch := func(entries []lx.Entry) (*ncm.Stream, bool) {
		tr, fromSrc, haveTrack := resolveMeta()
		src, songID, meta, ok := b.lxTrackIdentity(id, tr, fromSrc, haveTrack)
		if !ok {
			return nil, false
		}
		altTarget := oppositeSource(src)
		var primaryCands, altCands []lx.Candidate
		for _, entry := range entries {
			cand, ok := eligibleLXCandidate(entry)
			if !ok {
				continue
			}
			if entrySupports(entry, src) {
				primaryCands = append(primaryCands, cand)
			}
			if altTarget != "" && entrySupports(entry, altTarget) {
				altCands = append(altCands, cand)
			}
		}
		if len(primaryCands) == 0 && len(altCands) == 0 {
			return nil, false
		}
		lxMeta := toLXMeta(meta)
		var (
			res   *lx.StreamResult
			lxErr error
		)
		switch {
		case len(primaryCands) > 0 && len(altCands) > 0:
			res, lxErr = raceLXPlatforms(src, songID, meta, func(qCtx context.Context, s music.Source, sID string) (*lx.StreamResult, error) {
				cands := altCands
				if s == src {
					cands = primaryCands
				}
				r, _, err := lx.SelectBestStreamWithMeta(qCtx, cands, string(s), sID, b.levelFor(s, level), lxMeta)
				return r, err
			})
		case len(primaryCands) > 0:
			res, _, lxErr = lx.SelectBestStreamWithMeta(ctx, primaryCands, string(src), songID, b.levelFor(src, level), lxMeta)
		default:
			altSrc, altSongID, found := resolveAltLXIdentity(src, meta)
			if !found {
				return nil, false
			}
			res, _, lxErr = lx.SelectBestStreamWithMeta(ctx, altCands, string(altSrc), altSongID, b.levelFor(altSrc, level), lxMeta)
		}
		if lxErr != nil || res == nil {
			return nil, false
		}
		b.notifyFallback(src, "lx", meta)
		return &ncm.Stream{URL: res.URL, Type: res.Format, Source: "lx", Level: res.Level}, true
	}

	// If the user dragged any enabled LX custom source ahead of the track's own
	// official source, try those LX entries first.
	if policy.LXEnabled && ownIdx > 0 {
		if policy.LXQualityBestMatch {
			var preLX []lx.Entry
			for _, item := range order[:ownIdx] {
				if entry, ok := lxByID[item]; ok {
					tried[item] = true
					preLX = append(preLX, entry)
				}
			}
			if st, ok := tryLXBestMatch(preLX); ok {
				return st, nil
			}
		} else {
			for _, item := range order[:ownIdx] {
				if entry, ok := lxByID[item]; ok {
					tried[item] = true
					if st, ok := tryLX(entry); ok {
						return st, nil
					}
				}
			}
		}
	}

	st, err := b.streamDirect(ctx, id, level)
	if err == nil || !isFallbackEligible(err) {
		return st, err
	}

	// Walk all remaining sources in the user's configured priority order.
	for i := 0; i < len(order); i++ {
		item := order[i]
		if tried[item] {
			continue
		}
		tried[item] = true
		switch item {
		case lx.SourceNetease, lx.SourceQQ:
			if !b.isFallbackEnabled() {
				continue
			}
			tr, fromSrc, ok := resolveMeta()
			if !ok {
				continue
			}
			alt, found := b.FindAlternative(ctx, tr)
			if !found || b.trackSource(alt.ID) != music.Source(item) {
				continue
			}
			if altSt, altErr := b.streamDirect(ctx, alt.ID, level); altErr == nil {
				b.notifyFallback(fromSrc, music.Source(item), tr)
				return altSt, nil
			}
		default:
			if entry, ok := lxByID[item]; ok {
				if policy.LXQualityBestMatch {
					run := []lx.Entry{entry}
					for i+1 < len(order) {
						nextItem := order[i+1]
						if nextItem == lx.SourceNetease || nextItem == lx.SourceQQ || tried[nextItem] {
							break
						}
						nextEntry, ok := lxByID[nextItem]
						if !ok {
							break
						}
						i++
						tried[nextItem] = true
						run = append(run, nextEntry)
					}
					if st, ok := tryLXBestMatch(run); ok {
						return st, nil
					}
				} else if st, ok := tryLX(entry); ok {
					return st, nil
				}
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
