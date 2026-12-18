package multi

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/legacysongmatch"
	"netease-music-mygo/internal/source/lx"
)

const (
	lxCircuitThreshold = 3
	lxCircuitCooldown  = 10 * time.Minute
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

// SetOnRoute registers an optional callback invoked with the resolved playback
// source, level, and format after each successful stream resolution.
func (b *Bridge) SetOnRoute(fn func(PlaybackRoute)) {
	b.mu.Lock()
	b.onRoute = fn
	b.mu.Unlock()
}

// LastRoute returns the last resolved playback route for trackID, if any.
func (b *Bridge) LastRoute(trackID int64) (PlaybackRoute, bool) {
	b.mu.RLock()
	route, ok := b.lastRoute[trackID]
	b.mu.RUnlock()
	return route, ok
}

func sourceDisplayName(src music.Source) string {
	switch src {
	case music.Source(lx.SourceNetease):
		return "网易云音乐"
	case music.Source(lx.SourceQQ):
		return "QQ 音乐"
	case "kugou":
		return "酷狗音乐"
	case "bodian":
		return "波点音乐"
	case "bilibili":
		return "哔哩哔哩音乐"
	default:
		return string(src)
	}
}

// SkipCurrentSource records the last used source for trackID on its per-track
// skip list (resetting previous skip state if trackID changed) and returns the
// skipped source's display name.
func (b *Bridge) SkipCurrentSource(trackID int64) (skippedName string, reset bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.skipTrackID != trackID || b.skipSources == nil {
		b.skipTrackID = trackID
		b.skipSources = make(map[string]bool)
		reset = true
	}
	if route, ok := b.lastRoute[trackID]; ok && route.SourceID != "" {
		b.skipSources[route.SourceID] = true
		b.clearProbeCache(trackID)
		return route.SourceName, reset
	}
	own := b.trackSourceLocked(trackID)
	if own != "" {
		b.skipSources[string(own)] = true
		b.clearProbeCache(trackID)
		return sourceDisplayName(own), reset
	}
	return "", reset
}

// ClearSkippedSources clears manual source-skip state for trackID (or all if 0).
func (b *Bridge) ClearSkippedSources(trackID int64) {
	b.mu.Lock()
	if trackID == 0 || b.skipTrackID == trackID {
		b.skipTrackID = 0
		b.skipSources = nil
	}
	b.mu.Unlock()
	b.clearProbeCache(trackID)
}

func (b *Bridge) trackSourceLocked(id int64) music.Source {
	if mt, ok := b.tracks[id]; ok {
		return mt.Source
	}
	return music.Source(lx.SourceNetease)
}

func (b *Bridge) skippedSourcesFor(trackID int64) map[string]bool {
	b.mu.RLock()
	var out map[string]bool
	if b.skipTrackID == trackID && len(b.skipSources) > 0 {
		out = maps.Clone(b.skipSources)
	}
	b.mu.RUnlock()
	return out
}

func (b *Bridge) recordRoute(route PlaybackRoute) {
	b.mu.Lock()
	if b.lastRoute == nil {
		b.lastRoute = make(map[int64]PlaybackRoute)
	}
	b.lastRoute[route.TrackID] = route
	fn := b.onRoute
	b.mu.Unlock()
	if fn != nil {
		fn(route)
	}
}

func (b *Bridge) now() time.Time {
	if b.nowFunc != nil {
		return b.nowFunc()
	}
	return time.Now()
}

func (b *Bridge) isLXCircuitOpen(id string) bool {
	if id == "" {
		return false
	}
	b.lxFailMu.Lock()
	st, ok := b.lxFails[id]
	b.lxFailMu.Unlock()
	return ok && b.now().Before(st.openUntil)
}

func (b *Bridge) recordLXSuccess(id string) {
	if id == "" {
		return
	}
	b.lxFailMu.Lock()
	delete(b.lxFails, id)
	b.lxFailMu.Unlock()
}

func (b *Bridge) recordLXFailure(id string, err error) {
	if id == "" || errors.Is(err, context.Canceled) {
		return
	}
	b.lxFailMu.Lock()
	defer b.lxFailMu.Unlock()
	if b.lxFails == nil {
		b.lxFails = make(map[string]lxCircuitState)
	}
	st := b.lxFails[id]
	st.consecutive++
	if st.consecutive >= lxCircuitThreshold {
		st.openUntil = b.now().Add(lxCircuitCooldown)
	}
	b.lxFails[id] = st
}

// ResetLXCircuit clears runtime failure/circuit-breaker state for id (or all
// entries when id is empty).
func (b *Bridge) ResetLXCircuit(id string) {
	b.lxFailMu.Lock()
	if id == "" {
		b.lxFails = nil
	} else {
		delete(b.lxFails, id)
	}
	b.lxFailMu.Unlock()
}

// SetSourcePolicy registers a snapshot reader for unified source priority and
// multi-LX configuration.
func (b *Bridge) SetSourcePolicy(fn func() SourcePolicy) {
	b.mu.Lock()
	b.sourcePolicy = fn
	b.mu.Unlock()
	b.clearProbeCache(0)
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

func (b *Bridge) eligibleLXCandidate(policy SourcePolicy, entry lx.Entry, skipped map[string]bool) (lx.Candidate, bool) {
	if !policy.LXEnabled || !entry.Enabled || policy.Unavailable[entry.ID] || skipped[entry.ID] || b.isLXCircuitOpen(entry.ID) {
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

func toLXMeta(tr ncm.Track) lx.TrackMeta {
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

func entryPlatforms(policy SourcePolicy, entry lx.Entry) []string {
	if ps := lx.NormalizePlatforms(policy.SupportedPlatforms[entry.ID]); len(ps) > 0 {
		return ps
	}
	return lx.NormalizePlatforms(entry.Platforms)
}

func entrySupports(policy SourcePolicy, entry lx.Entry, s music.Source) bool {
	return lx.SupportsPlatform(entryPlatforms(policy, entry), string(s))
}

func oppositeSource(s music.Source) music.Source {
	switch s {
	case music.Source(lx.SourceNetease):
		return music.Source(lx.SourceQQ)
	case music.Source(lx.SourceQQ):
		return music.Source(lx.SourceNetease)
	default:
		return ""
	}
}

func raceLXPlatforms(
	ctx context.Context,
	src music.Source,
	songID string,
	resolveAlt func() (music.Source, string, bool),
	query func(qCtx context.Context, s music.Source, id string) (*lx.StreamResult, error),
) (*lx.StreamResult, error) {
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
		altSrc, altSongID, ok := resolveAlt()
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

func (b *Bridge) streamWithFallback(ctx context.Context, id int64, level string) (*ncm.Stream, error) {
	ownSrc := b.trackSource(id)
	policy := b.getSourcePolicy()
	order := lx.NormalizeSourceOrder(policy.Order, policy.LXSources)
	ownIdx := slices.Index(order, string(ownSrc))
	skipped := b.skippedSourcesFor(id)
	hasSkip := len(skipped) > 0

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

	var (
		altOnce     sync.Once
		altLXSrc    music.Source
		altLXSongID string
		altLXOK     bool
	)
	resolveAltLXIdentity := func(baseSrc music.Source, meta ncm.Track) (music.Source, string, bool) {
		altOnce.Do(func() {
			if altTarget := oppositeSource(baseSrc); altTarget != "" {
				if peerID, ok := b.MergedPeerFor(id, altTarget); ok {
					altSrc, altSongID, _, idOK := b.lxTrackIdentity(peerID, ncm.Track{}, b.trackSource(peerID), false)
					if idOK && altSrc != baseSrc && altSongID != "" {
						altLXSrc = altSrc
						altLXSongID = altSongID
						altLXOK = true
						return
					}
				}
			}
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

	tryLXAt := func(entry lx.Entry, reqLevel string) (*ncm.Stream, bool) {
		cand, ok := b.eligibleLXCandidate(policy, entry, skipped)
		if !ok {
			return nil, false
		}
		tr, fromSrc, haveTrack := resolveMeta()
		src, songID, meta, ok := b.lxTrackIdentity(id, tr, fromSrc, haveTrack)
		if !ok {
			return nil, false
		}
		allowPrimary := entrySupports(policy, entry, src)
		altTarget := oppositeSource(src)
		allowAlt := altTarget != "" && entrySupports(policy, entry, altTarget)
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
			qLvl := reqLevel
			if qLvl == "" {
				qLvl = b.levelFor(s, level)
			}
			return client.StreamURLWithMeta(qCtx, string(s), sID, qLvl, lxMeta)
		}
		var (
			res   *lx.StreamResult
			lxErr error
		)
		switch {
		case allowPrimary && allowAlt:
			res, lxErr = raceLXPlatforms(ctx, src, songID, func() (music.Source, string, bool) {
				return resolveAltLXIdentity(src, meta)
			}, query)
		case allowPrimary:
			res, lxErr = query(ctx, src, songID)
		default:
			altSrc, altSongID, found := resolveAltLXIdentity(src, meta)
			if !found || !entrySupports(policy, entry, altSrc) {
				return nil, false
			}
			res, lxErr = query(ctx, altSrc, altSongID)
		}
		if lxErr != nil || res == nil {
			b.recordLXFailure(entry.ID, lxErr)
			return nil, false
		}
		b.recordLXSuccess(entry.ID)
		b.recordRoute(PlaybackRoute{
			TrackID:    id,
			SourceID:   entry.ID,
			SourceName: entry.Name,
			Level:      res.Level,
			Format:     res.Format,
			Alternate:  true,
		})
		b.notifyFallback(src, "lx", meta)
		return &ncm.Stream{URL: res.URL, Type: res.Format, Source: "lx", Level: res.Level}, true
	}

	tryLX := func(entry lx.Entry) (*ncm.Stream, bool) {
		return tryLXAt(entry, "")
	}

	// Honor user-pinned (sourceID, level) for this track first unless skipped.
	if pin, hasPin := b.pinnedRouteFor(id); hasPin && pin.sourceID != "" && !skipped[pin.sourceID] {
		pinLevel := pin.level
		if pinLevel == "" {
			pinLevel = level
		}
		if cachedOpts, ok := b.CachedTrackQualities(id); ok {
			wantRank := QualityRank(pinLevel)
			for _, opt := range cachedOpts {
				if !opt.Available || opt.SourceID != pin.sourceID || QualityRank(opt.Level) != wantRank || strings.TrimSpace(opt.URL) == "" {
					continue
				}
				streamURL := strings.TrimSpace(opt.URL)
				fmtStr := opt.Format
				isLXSource := pin.sourceID != lx.SourceNetease && pin.sourceID != lx.SourceQQ
				if isLXSource && lx.VerifyStreamURL != nil {
					finalURL, detectedFmt, _, verifyErr := lx.VerifyStreamURL(ctx, streamURL)
					if verifyErr != nil {
						break
					}
					if finalURL != "" {
						streamURL = finalURL
					}
					if detectedFmt != "" {
						fmtStr = detectedFmt
					}
				}
				streamSrc := "lx"
				notifySrc := music.Source("lx")
				if pin.sourceID == lx.SourceNetease || pin.sourceID == lx.SourceQQ {
					streamSrc = pin.sourceID
					notifySrc = music.Source(pin.sourceID)
				}
				b.recordRoute(PlaybackRoute{
					TrackID:    id,
					SourceID:   pin.sourceID,
					SourceName: opt.SourceName,
					Level:      opt.Level,
					Format:     fmtStr,
					Alternate:  pin.sourceID != string(ownSrc) || hasSkip,
				})
				if pin.sourceID != string(ownSrc) {
					if tr, fromSrc, ok := resolveMeta(); ok {
						b.notifyFallback(fromSrc, notifySrc, tr)
					}
				}
				return &ncm.Stream{URL: streamURL, Type: fmtStr, Source: streamSrc, Level: opt.Level}, nil
			}
		}
		switch pin.sourceID {
		case string(ownSrc):
			var (
				st  *ncm.Stream
				err error
			)
			if pin.sourceID == lx.SourceQQ && (pinLevel == "lossless" || pinLevel == "sq") {
				st, err = b.SQStream(ctx, id)
			} else {
				st, err = b.streamDirect(ctx, id, pinLevel)
			}
			if err == nil && st != nil {
				b.recordRoute(PlaybackRoute{
					TrackID:    id,
					SourceID:   string(ownSrc),
					SourceName: sourceDisplayName(ownSrc),
					Level:      st.Level,
					Format:     st.Type,
					Alternate:  hasSkip,
				})
				return st, nil
			}
		case lx.SourceNetease, lx.SourceQQ:
			if tr, fromSrc, ok := resolveMeta(); ok {
				if alt, found := b.FindAlternative(ctx, tr); found && b.trackSource(alt.ID) == music.Source(pin.sourceID) {
					var (
						altSt  *ncm.Stream
						altErr error
					)
					if pin.sourceID == lx.SourceQQ && (pinLevel == "lossless" || pinLevel == "sq") {
						altSt, altErr = b.SQStream(ctx, alt.ID)
					} else {
						altSt, altErr = b.streamDirect(ctx, alt.ID, pinLevel)
					}
					if altErr == nil && altSt != nil {
						b.recordRoute(PlaybackRoute{
							TrackID:    id,
							SourceID:   pin.sourceID,
							SourceName: sourceDisplayName(music.Source(pin.sourceID)),
							Level:      altSt.Level,
							Format:     altSt.Type,
							Alternate:  true,
						})
						b.notifyFallback(fromSrc, music.Source(pin.sourceID), tr)
						return altSt, nil
					}
				}
			}
		default:
			if entry, ok := lxByID[pin.sourceID]; ok {
				if st, ok := tryLXAt(entry, pinLevel); ok {
					return st, nil
				}
			}
		}
	}

	// Cross-source quality probing and auto-best selection when enabled.
	if policy.LXQualityBestMatch {
		_, merged := b.MergedPeerFor(id, oppositeSource(ownSrc))
		allowOpposite := merged || b.isFallbackEnabled()
		probed, meta, _ := b.probeCrossSourceFast(ctx, id, level, policy, skipped, allowOpposite)
		if len(probed) > 0 {
			orderIdx := sourceOrderIndex(order)
			best := probed[0]
			for _, cand := range probed[1:] {
				if b.compareProbedForTarget(level, cand, best, orderIdx) < 0 {
					best = cand
				}
			}
			isAlt := best.option.SourceID != string(ownSrc) || hasSkip
			route := PlaybackRoute{
				TrackID:    id,
				SourceID:   best.option.SourceID,
				SourceName: best.option.SourceName,
				Level:      best.option.Level,
				Format:     best.option.Format,
				Alternate:  isAlt,
			}
			b.recordRoute(route)
			if !hasSkip && allowOpposite {
				opts := make([]SourceQualityOption, 0, len(probed))
				for _, p := range probed {
					opt := p.option
					opt.Active = opt.SourceID == route.SourceID && strings.EqualFold(opt.Level, route.Level)
					opts = append(opts, opt)
				}
				b.storeProbeCache(id, opts)
			}
			if best.option.SourceID != string(ownSrc) {
				b.notifyFallback(ownSrc, best.notifySource, meta)
			}
			return best.stream, nil
		}
	}

	tryLXBestMatch := func(entries []lx.Entry) (*ncm.Stream, bool) {
		tr, fromSrc, haveTrack := resolveMeta()
		src, songID, meta, ok := b.lxTrackIdentity(id, tr, fromSrc, haveTrack)
		if !ok {
			return nil, false
		}
		altTarget := oppositeSource(src)
		var primaryCands, altCands []lx.Candidate
		var probedIDs []string
		for _, entry := range entries {
			cand, ok := b.eligibleLXCandidate(policy, entry, skipped)
			if !ok {
				continue
			}
			supportsP := entrySupports(policy, entry, src)
			supportsA := altTarget != "" && entrySupports(policy, entry, altTarget)
			if supportsP {
				primaryCands = append(primaryCands, cand)
			}
			if supportsA {
				altCands = append(altCands, cand)
			}
			if supportsP || supportsA {
				probedIDs = append(probedIDs, cand.ID)
			}
		}
		if len(primaryCands) == 0 && len(altCands) == 0 {
			return nil, false
		}
		lxMeta := toLXMeta(meta)
		var (
			res    *lx.StreamResult
			winner lx.Candidate
			lxErr  error
			probed bool
		)
		switch {
		case len(primaryCands) > 0 && len(altCands) > 0:
			probed = true
			var wMu sync.Mutex
			res, lxErr = raceLXPlatforms(ctx, src, songID, func() (music.Source, string, bool) {
				return resolveAltLXIdentity(src, meta)
			}, func(qCtx context.Context, s music.Source, sID string) (*lx.StreamResult, error) {
				cands := altCands
				if s == src {
					cands = primaryCands
				}
				r, w, err := lx.SelectBestStreamWithMeta(qCtx, cands, string(s), sID, b.levelFor(s, level), lxMeta)
				if err == nil && r != nil {
					wMu.Lock()
					if winner.ID == "" {
						winner = w
					}
					wMu.Unlock()
				}
				return r, err
			})
		case len(primaryCands) > 0:
			probed = true
			res, winner, lxErr = lx.SelectBestStreamWithMeta(ctx, primaryCands, string(src), songID, b.levelFor(src, level), lxMeta)
		default:
			altSrc, altSongID, found := resolveAltLXIdentity(src, meta)
			if !found {
				return nil, false
			}
			probed = true
			res, winner, lxErr = lx.SelectBestStreamWithMeta(ctx, altCands, string(altSrc), altSongID, b.levelFor(altSrc, level), lxMeta)
		}
		if lxErr != nil || res == nil {
			if probed {
				for _, cid := range probedIDs {
					b.recordLXFailure(cid, lxErr)
				}
			}
			return nil, false
		}
		b.recordLXSuccess(winner.ID)
		name := winner.Name
		if name == "" {
			name = winner.ID
		}
		b.recordRoute(PlaybackRoute{
			TrackID:    id,
			SourceID:   winner.ID,
			SourceName: name,
			Level:      res.Level,
			Format:     res.Format,
			Alternate:  true,
		})
		b.notifyFallback(src, "lx", meta)
		return &ncm.Stream{URL: res.URL, Type: res.Format, Source: "lx", Level: res.Level}, true
	}

	// If the user dragged any enabled LX custom source ahead of the track's own
	// official source, try those LX entries first.
	if policy.LXEnabled && ownIdx > 0 {
		if policy.LXQualityBestMatch {
			var preLX []lx.Entry
			for _, item := range order[:ownIdx] {
				if skipped[item] {
					tried[item] = true
					continue
				}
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
				if skipped[item] {
					tried[item] = true
					continue
				}
				if entry, ok := lxByID[item]; ok {
					tried[item] = true
					if st, ok := tryLX(entry); ok {
						return st, nil
					}
				}
			}
		}
	}

	var (
		st              *ncm.Stream
		previewFallback *ncm.Stream
		err             error
	)
	if skipped[string(ownSrc)] || policy.Unavailable[string(ownSrc)] {
		err = music.ErrNoPermission
	} else {
		st, err = b.streamDirect(ctx, id, level)
		if err == nil && st != nil {
			if !st.IsPreview || !b.isFallbackEnabled() {
				b.recordRoute(PlaybackRoute{
					TrackID:    id,
					SourceID:   string(ownSrc),
					SourceName: sourceDisplayName(ownSrc),
					Level:      st.Level,
					Format:     st.Type,
					Alternate:  hasSkip,
				})
				return st, nil
			}
			previewFallback = st
			err = music.ErrNoPermission
		} else if err != nil && !isFallbackEligible(err) {
			return st, err
		}
	}

	// Walk all remaining sources in the user's configured priority order.
	for i := 0; i < len(order); i++ {
		item := order[i]
		if tried[item] || skipped[item] || policy.Unavailable[item] {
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
			if altSt, altErr := b.streamDirect(ctx, alt.ID, level); altErr == nil && altSt != nil {
				if altSt.IsPreview {
					if previewFallback == nil {
						previewFallback = altSt
					}
					continue
				}
				b.recordRoute(PlaybackRoute{
					TrackID:    id,
					SourceID:   item,
					SourceName: sourceDisplayName(music.Source(item)),
					Level:      altSt.Level,
					Format:     altSt.Type,
					Alternate:  true,
				})
				b.notifyFallback(fromSrc, music.Source(item), tr)
				return altSt, nil
			}
		default:
			if entry, ok := lxByID[item]; ok {
				if policy.LXQualityBestMatch {
					run := []lx.Entry{entry}
					for i+1 < len(order) {
						nextItem := order[i+1]
						if nextItem == lx.SourceNetease || nextItem == lx.SourceQQ || tried[nextItem] || skipped[nextItem] {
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
			} else if p := b.providerOf(music.Source(item)); p != nil {
				if !b.isFallbackEnabled() {
					continue
				}
				tr, fromSrc, ok := resolveMeta()
				if !ok || tr.Name == "" {
					continue
				}
				q := QueryFromTrack(tr)
				if q.Title == "" {
					continue
				}
				mCtx, mCancel := context.WithTimeout(ctx, 5*time.Second)
				m, mErr := b.MatchOnSource(mCtx, q, p.Name())
				mCancel()
				if mErr != nil || m.Track == nil {
					continue
				}
				if m.Confidence != songmatch.Sure && !SameSongAcrossSources(tr, *m.Track) {
					continue
				}
				if altSt, altErr := b.streamDirect(ctx, m.Track.ID, level); altErr == nil && altSt != nil {
					if altSt.IsPreview {
						if previewFallback == nil {
							previewFallback = altSt
						}
						continue
					}
					b.recordRoute(PlaybackRoute{
						TrackID:    id,
						SourceID:   item,
						SourceName: sourceDisplayName(p.Name()),
						Level:      altSt.Level,
						Format:     altSt.Type,
						Alternate:  true,
					})
					b.notifyFallback(fromSrc, p.Name(), tr)
					return altSt, nil
				}
			}
		}
	}
	// If primary / configured LX sources failed, also try any enabled external plugin providers
	// when cross-source fallback is enabled.
	if b.isFallbackEnabled() {
		tr, fromSrc, ok := resolveMeta()
		if ok && tr.Name != "" {
			q := QueryFromTrack(tr)
			if q.Title != "" {
				for _, p := range b.providersSnapshot() {
					src := string(p.Name())
					if src == "netease" || src == "qq" || tried[src] || skipped[src] || policy.Unavailable[src] {
						continue
					}
					tried[src] = true
					mCtx, mCancel := context.WithTimeout(ctx, 5*time.Second)
					m, mErr := b.MatchOnSource(mCtx, q, p.Name())
					mCancel()
					if mErr != nil || m.Track == nil {
						continue
					}
					if m.Confidence != songmatch.Sure && !SameSongAcrossSources(tr, *m.Track) {
						continue
					}
					if altSt, altErr := b.streamDirect(ctx, m.Track.ID, level); altErr == nil && altSt != nil {
						if altSt.IsPreview {
							if previewFallback == nil {
								previewFallback = altSt
							}
							continue
						}
						b.recordRoute(PlaybackRoute{
							TrackID:    id,
							SourceID:   src,
							SourceName: sourceDisplayName(p.Name()),
							Level:      altSt.Level,
							Format:     altSt.Type,
							Alternate:  true,
						})
						b.notifyFallback(fromSrc, p.Name(), tr)
						return altSt, nil
					}
				}
			}
		}
	}
	if previewFallback != nil {
		b.recordRoute(PlaybackRoute{
			TrackID:    id,
			SourceID:   string(ownSrc),
			SourceName: sourceDisplayName(ownSrc),
			Level:      previewFallback.Level,
			Format:     previewFallback.Type,
			Alternate:  hasSkip,
		})
		return previewFallback, nil
	}
	if hasSkip {
		b.ClearSkippedSources(id)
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
