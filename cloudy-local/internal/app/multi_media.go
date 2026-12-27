package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/source/lx"
)

// Tunable multi-source resolution budgets (overridden in unit tests).
var (
	primaryStreamTimeout   = 4 * time.Second
	soloPrimaryTimeout     = 10 * time.Second
	fallbackSearchTimeout  = 3 * time.Second
	fallbackStreamTimeout  = 4 * time.Second
	fallbackRaceBudget     = 8 * time.Second
	maxFallbackConcurrency = 3
	routeCacheTTL          = 30 * time.Minute
	routeCacheMaxEntries   = 256
	probeCacheMaxEntries   = 128
	sourceFailThreshold    = 2
	sourceCooldownDuration = 5 * time.Minute
)

type sourceHealth struct {
	fails      int
	openUntil  time.Time
	needsSetup bool
}

type cachedRoute struct {
	sourceID  string
	trackID   string
	level     string
	rawLevel  string
	updatedAt time.Time
}

type sourceRouteOverride struct {
	sourceID string
	trackID  string
	level    string
	rawLevel string
}

type sourceQualityOption struct {
	SourceID   string
	SourceName string
	TrackID    string
	Level      string
	RawLevel   string
	Format     string
	BitRate    int
	Verified   bool
}

type trackQualityProbe struct {
	probing   bool
	done      bool
	checkedAt time.Time
	options   []sourceQualityOption
}

// fallbackMedia wraps the global Ref sources registry for player.Media so that
// unplayable or missing streams on the primary source automatically fall back
// to other mounted searchable+streamable sources (QQ, v1.2 plugins, LX, etc.),
// and supports explicit user-pinned source/quality overrides and cross-source
// quality probing for the quality submenu.
type fallbackMedia struct {
	app *app

	mu         sync.RWMutex
	overrides  map[music.Ref]sourceRouteOverride
	skipped    map[music.Ref][]string
	probes     map[music.Ref]*trackQualityProbe
	routeCache map[music.Ref]cachedRoute
	health     map[string]sourceHealth
	extraMeta  map[music.Ref]music.Track

	preloadMu     sync.Mutex
	preloadRef    music.Ref
	preloadCancel context.CancelFunc
}

var _ player.Media = (*fallbackMedia)(nil)

func (m *fallbackMedia) Lyrics(ctx context.Context, ref music.Ref) (*music.Lyrics, error) {
	return fetchLyricsForRef(ctx, ref)
}

func (m *fallbackMedia) getCachedRoute(ref music.Ref) (cachedRoute, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.routeCache == nil {
		return cachedRoute{}, false
	}
	cr, ok := m.routeCache[ref]
	if !ok {
		return cachedRoute{}, false
	}
	if routeCacheTTL > 0 && time.Since(cr.updatedAt) > routeCacheTTL {
		return cachedRoute{}, false
	}
	return cr, true
}

func (m *fallbackMedia) setCachedRoute(ref music.Ref, cr cachedRoute) {
	if ref.IsZero() || cr.sourceID == "" || cr.trackID == "" {
		return
	}
	cr.updatedAt = time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.routeCache == nil {
		m.routeCache = make(map[music.Ref]cachedRoute)
	}
	if _, exists := m.routeCache[ref]; !exists && len(m.routeCache) >= routeCacheMaxEntries {
		// Evict the oldest entry to keep memory strictly bounded.
		var oldestKey music.Ref
		var oldestTime time.Time
		first := true
		for k, v := range m.routeCache {
			if first || v.updatedAt.Before(oldestTime) {
				oldestKey, oldestTime, first = k, v.updatedAt, false
			}
		}
		if !first {
			delete(m.routeCache, oldestKey)
		}
	}
	m.routeCache[ref] = cr
}

func (m *fallbackMedia) deleteCachedRoute(ref music.Ref) {
	m.mu.Lock()
	delete(m.routeCache, ref)
	m.mu.Unlock()
}

// preloadNext warms routeCache for the next queued track on a single low-priority
// background goroutine without downloading audio bytes.
func (m *fallbackMedia) preloadNext(track music.Track, quality string) {
	if m == nil || m.app == nil || !m.app.settings.CrossSourceFallback {
		return
	}
	ref := track.Ref()
	if ref.IsZero() || ref.Source == music.Local || strings.TrimSpace(track.Name) == "" {
		return
	}
	if _, ok := m.getCachedRoute(ref); ok {
		return
	}
	m.preloadMu.Lock()
	if m.preloadRef == ref {
		m.preloadMu.Unlock()
		return
	}
	if m.preloadCancel != nil {
		m.preloadCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	m.preloadRef = ref
	m.preloadCancel = cancel
	m.preloadMu.Unlock()

	go func() {
		defer func() {
			cancel()
			m.preloadMu.Lock()
			if m.preloadRef == ref {
				m.preloadRef = music.Ref{}
				m.preloadCancel = nil
			}
			m.preloadMu.Unlock()
		}()
		_, _ = m.resolveStream(ctx, ref, quality, true)
	}()
}

// preloadNextRoute schedules route discovery for the next song in queue once
// playback is active, keeping memory and bandwidth minimal.
func (a *app) preloadNextRoute() {
	if a == nil || a.multiMedia == nil || a.pl == nil || !a.pl.Playing() || !a.settings.CrossSourceFallback {
		return
	}
	cur := a.pl.Current()
	if cur == nil {
		return
	}
	q := a.pl.Queue()
	curRef := cur.Ref()
	for i, tr := range q {
		if tr.Ref() == curRef && i+1 < len(q) {
			next := q[i+1]
			a.multiMedia.preloadNext(next, a.rawQualityPrefFor(next.Source))
			return
		}
	}
}

func (m *fallbackMedia) Stream(ctx context.Context, ref music.Ref, quality string) (*music.Stream, error) {
	return m.resolveStream(ctx, ref, quality, false)
}

func (m *fallbackMedia) resolveStream(ctx context.Context, ref music.Ref, quality string, preload bool) (*music.Stream, error) {
	start := time.Now()
	ctx, stop := context.WithTimeout(ctx, 13*time.Second)
	defer stop()
	ctx = lx.WithRequestBatch(ctx)
	meta, hasMeta := m.trackMeta(ref)
	ctx = withLXTrack(ctx, meta)
	wantTier := normalizeQualityTier(quality)
	wantRank := tierRank(wantTier)
	auto := quality == qualityBest
	if !preload {
		diag.Note("stream-start: source=%s auto=%t target=%s", ref.Source, auto, wantTier)
	}
	logRoute := func(winner, got, route string, errs []string) {
		if preload {
			return
		}
		if len(errs) > 0 {
			diag.Note("stream-route: primary=%s auto=%t want=%s winner=%s got=%s route=%s elapsed=%dms failures=%d timeout=%t reasons=[%s]", ref.Source, auto, wantTier, winner, got, route, time.Since(start).Milliseconds(), len(errs), ctx.Err() == context.DeadlineExceeded, safeRouteReasons(errs))
			return
		}
		diag.Note("stream-route: primary=%s auto=%t want=%s winner=%s got=%s route=%s elapsed=%dms failures=%d timeout=%t", ref.Source, auto, wantTier, winner, got, route, time.Since(start).Milliseconds(), len(errs), ctx.Err() == context.DeadlineExceeded)
	}
	var routeErrs []string
	var (
		bestStream *music.Stream
		bestRank   int
		bestSource string
		bestTier   string
		primaryErr error
	)

	if ov, ok := m.getOverride(ref); ok && ov.sourceID != "" && ov.trackID != "" {
		if ov.level != "" {
			wantTier = normalizeQualityTier(ov.level)
			wantRank = tierRank(wantTier)
		}
		if src, err := sources.Of(music.Ref{Source: ov.sourceID}); err == nil && src != nil {
			q := ov.rawLevel
			if q == "" {
				q = ov.level
			}
			if q == "" {
				q = quality
			}
			sCtx, cancel := context.WithTimeout(ctx, soloPrimaryTimeout)
			st, err := streamBeforeDeadline(sCtx, src, ov.trackID, q)
			cancel()
			if err == nil && st != nil && st.URL != "" {
				if isLikelyPreviewStream(st, meta) {
					routeErrs = append(routeErrs, fmt.Sprintf("override:%s=preview", ov.sourceID))
				} else {
					got := actualTierFromStream(st, q)
					if tierRank(got) >= wantRank || m.app == nil || !m.app.settings.CrossSourceFallback || !m.app.settings.LXQualityBestMatch {
						logRoute(ov.sourceID, got, "override", nil)
						return st, nil
					}
					routeErrs = append(routeErrs, ov.sourceID+"=below-target")
					bestStream, bestRank, bestTier, bestSource = st, tierRank(got), got, ov.sourceID
				}
			}
			if err != nil {
				routeErrs = append(routeErrs, fmt.Sprintf("override:%s=%v", ov.sourceID, err))
			}
		}
	}

	skip := m.skippedFor(ref)
	canFallback := m.app != nil && m.app.settings.CrossSourceFallback

	// Try cached route first (warmed by previous play or queue preload) if it satisfies wantRank.
	if !preload && canFallback {
		if cr, ok := m.getCachedRoute(ref); ok && !slices.Contains(skip, cr.sourceID) && tierRank(cr.level) >= wantRank &&
			(cr.sourceID == ref.Source || (m.app != nil && m.app.settings.LXQualityBestMatch)) {
			if src, err := sources.Of(music.Ref{Source: cr.sourceID}); err == nil && src != nil && src.Can("stream") {
				reqQ := cr.rawLevel
				if reqQ == "" {
					reqQ = cr.level
				}
				cCtx, cancel := context.WithTimeout(ctx, primaryStreamTimeout)
				st, err := streamBeforeDeadline(cCtx, src, cr.trackID, reqQ)
				cancel()
				if err == nil && st != nil && st.URL != "" {
					preview := isLikelyPreviewStream(st, meta)
					gotTier := actualTierFromStream(st, reqQ)
					if !preview && tierRank(gotTier) >= wantRank {
						logRoute(cr.sourceID, gotTier, "cache", nil)
						return st, nil
					}
				}
				m.deleteCachedRoute(ref)
				if err != nil {
					routeErrs = append(routeErrs, fmt.Sprintf("cache:%s=%v", cr.sourceID, err))
				}
			}
		}
	}

	if !slices.Contains(skip, ref.Source) {
		pTimeout := soloPrimaryTimeout
		if canFallback {
			pTimeout = primaryStreamTimeout
		}
		pCtx, cancel := context.WithTimeout(ctx, pTimeout)
		src, err := sources.Of(ref)
		var st *music.Stream
		raw := quality
		if err == nil {
			st, raw, err = requestStream(pCtx, src, ref.ID, quality, auto, meta)
		}
		if !preload {
			diag.Note("stream-primary: source=%s request=%s error=%T elapsed=%dms", ref.Source, normalizeQualityTier(raw), err, time.Since(start).Milliseconds())
		}
		cancel()
		if err == nil && st != nil && st.URL != "" {
			if isLikelyPreviewStream(st, meta) {
				primaryErr = music.ErrNoStream
				routeErrs = append(routeErrs, ref.Source+"=preview")
			} else {
				gotTier := actualTierFromStream(st, raw)
				gotRank := tierRank(gotTier)
				if gotRank >= wantRank {
					m.setCachedRoute(ref, cachedRoute{sourceID: ref.Source, trackID: ref.ID, level: gotTier, rawLevel: raw})
					logRoute(ref.Source, gotTier, "direct", routeErrs)
					return st, nil
				}
				if m.app == nil || !m.app.settings.CrossSourceFallback || !m.app.settings.LXQualityBestMatch {
					logRoute(ref.Source, gotTier, "direct-partial", routeErrs)
					return st, nil
				}
				if bestStream == nil || gotRank > bestRank {
					bestStream, bestRank, bestSource, bestTier = st, gotRank, ref.Source, gotTier
				}
			}
		} else {
			primaryErr = err
			if err != nil {
				routeErrs = append(routeErrs, fmt.Sprintf("%s=%v", ref.Source, err))
			}
		}
	}
	if !canFallback || !hasMeta || strings.TrimSpace(meta.Name) == "" {
		if bestStream != nil {
			logRoute(bestSource, bestTier, "direct-only", routeErrs)
			return bestStream, nil
		}
		if primaryErr != nil {
			logRoute("none", "", "fail", routeErrs)
			return nil, primaryErr
		}
		logRoute("none", "", "fail", routeErrs)
		return nil, music.ErrNoStream
	}
	q := buildFallbackQuery(meta)
	if q == "" {
		if bestStream != nil {
			logRoute(bestSource, bestTier, "direct-only", routeErrs)
			return bestStream, nil
		}
		if primaryErr != nil {
			return nil, primaryErr
		}
		return nil, music.ErrNoStream
	}

	// Check already-probed quality options first (no search needed).
	if opts := m.probeOptionsFor(ref); len(opts) > 0 {
		// Keep source priority within the same tier. Try the requested tier
		// across sources before spending the deadline on a lower tier.
		opts = slices.Clone(opts)
		priority := func(o sourceQualityOption) int {
			rank := tierRank(o.Level)
			if rank == wantRank {
				return 0
			}
			if rank > wantRank {
				return 1
			}
			return 2 + wantRank - rank
		}
		slices.SortStableFunc(opts, func(a, b sourceQualityOption) int { return cmp.Compare(priority(a), priority(b)) })
		probeCtx, stopProbe := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer stopProbe()
		for _, opt := range opts {
			if probeCtx.Err() != nil || (auto && bestStream != nil) {
				break
			}
			if opt.SourceID == ref.Source || slices.Contains(skip, opt.SourceID) {
				continue
			}
			if bestStream != nil && tierRank(opt.Level) <= bestRank {
				continue
			}
			src, err := sources.Of(music.Ref{Source: opt.SourceID})
			if err != nil || src == nil || !src.Can("stream") {
				continue
			}
			reqQ := opt.RawLevel
			if reqQ == "" {
				reqQ = opt.Level
			}
			oCtx, cancel := context.WithTimeout(probeCtx, fallbackStreamTimeout)
			st2, err2 := streamBeforeDeadline(oCtx, src, opt.TrackID, reqQ)
			cancel()
			if err2 != nil || st2 == nil || st2.URL == "" {
				if err2 != nil {
					routeErrs = append(routeErrs, fmt.Sprintf("probe:%s=%v", opt.SourceID, err2))
				}
				continue
			}
			if isLikelyPreviewStream(st2, meta) {
				continue
			}
			t2 := actualTierFromStream(st2, reqQ)
			r2 := tierRank(t2)

			if bestStream == nil || r2 > bestRank {
				bestStream = st2
				bestRank = r2
				bestSource = opt.SourceID
				bestTier = t2
			}
			if r2 >= wantRank {
				m.setCachedRoute(ref, cachedRoute{sourceID: opt.SourceID, trackID: opt.TrackID, level: t2, rawLevel: reqQ})
				logRoute(opt.SourceID, t2, "probe", routeErrs)
				return bestStream, nil
			}
		}
	}

	// Bounded concurrent race across candidate sources: stops immediately once
	// any non-preview stream reaches >= wantRank without compromising quality.
	var candidates, cooled []music.Source
	for _, src := range m.candidateSources(ref.Source) {
		sid := src.Info().ID
		if slices.Contains(skip, sid) {
			continue
		}
		if m.isSourceCooling(sid) {
			cooled = append(cooled, src)
			continue
		}
		candidates = append(candidates, src)
	}
	// If every candidate is currently cooling down, still try them as a last resort.
	if len(candidates) == 0 && len(cooled) > 0 {
		candidates = cooled
	}
	if len(candidates) > 0 && ctx.Err() == nil {
		raceCtx, raceCancel := context.WithTimeout(ctx, fallbackRaceBudget)
		defer raceCancel()

		type raceOutcome struct {
			sourceID string
			trackID  string
			rawLevel string
			tier     string
			rank     int

			stream  *music.Stream
			errText string
		}

		maxConc := maxFallbackConcurrency
		if maxConc <= 0 {
			maxConc = 1
		}

		results := make(chan raceOutcome, len(candidates))
		resolver := &peerTrackResolver{ref: ref, song: meta, query: q}

		// Admit candidates in priority order, without racing goroutines for slots.
		startCandidate := func(src music.Source) {
			go func() {
				sid := src.Info().ID
				if raceCtx.Err() != nil {
					results <- raceOutcome{sourceID: sid}
					return
				}
				sq := ""
				if m.app != nil && sid != music.NetEase {
					sq = m.app.qualityFor(sid)
				}
				reqQ := mapQualityForSource(src, quality, sq)

				if strings.HasPrefix(sid, "lx.") {
					if m.app == nil {
						results <- raceOutcome{sourceID: sid}
						return
					}
					plats := m.app.lxEntryPlatforms(sid)
					if _, bridge := src.(*lx.RefSource); !bridge && len(plats) == 0 {
						results <- raceOutcome{sourceID: sid}
						return
					}
					targetID := resolver.lxTarget(raceCtx, src, plats)
					if targetID == "" {
						results <- raceOutcome{sourceID: sid}
						return
					}
					stCtx, stCancel := context.WithTimeout(raceCtx, fallbackStreamTimeout)
					levels := src.Info().Qualities
					if bridge, ok := src.(*lx.RefSource); ok {
						levels = bridge.Levels(stCtx, targetID)
						reqQ = pickSourceQuality(levels, quality, sq)
					}
					var firstErr string
					var sawPreview bool
					for _, qTry := range lxFallbackQualities(levels, reqQ) {
						if stCtx.Err() != nil {
							break
						}
						st2, err2 := streamBeforeDeadline(stCtx, src, targetID, qTry)
						if err2 == nil && st2 != nil && st2.URL != "" {
							if isLikelyPreviewStream(st2, meta) {
								sawPreview = true
								continue
							}
							stCancel()
							t2 := actualTierFromStream(st2, qTry)
							r2 := tierRank(t2)
							results <- raceOutcome{
								sourceID: sid, trackID: targetID, rawLevel: qTry,
								tier: t2, rank: r2, stream: st2,
							}
							return
						}
						if err2 != nil {
							if firstErr == "" {
								firstErr = fmt.Sprintf("%s=%v", sid, err2)
							}
							if errors.Is(err2, context.Canceled) ||
								errors.Is(err2, context.DeadlineExceeded) ||
								errors.Is(err2, music.ErrSetup) ||
								errors.Is(err2, music.ErrNoSource) ||
								isSetupErrorText(err2.Error()) {
								break
							}
						}
					}
					stErr := stCtx.Err()
					stCancel()
					if firstErr == "" {
						if sawPreview {
							firstErr = sid + "=preview"
						} else if stErr == context.DeadlineExceeded {
							firstErr = fmt.Sprintf("%s=%v", sid, stErr)
						}
					}
					results <- raceOutcome{sourceID: sid, errText: firstErr}
					return
				}

				if !src.Can("search") {
					results <- raceOutcome{sourceID: sid}
					return
				}
				sCtx, sCancel := context.WithTimeout(raceCtx, fallbackSearchTimeout)
				res, err := src.Search(sCtx, q, music.SearchTracks, 8, 0)
				sCancel()
				if err != nil || res == nil || len(res.Tracks) == 0 {
					msg := ""
					if err != nil {
						msg = fmt.Sprintf("%s:search=%v", sid, err)
					}
					results <- raceOutcome{sourceID: sid, errText: msg}
					return
				}
				matches := rankFallbackMatches(meta, res.Tracks)
				if len(matches) > 0 {
					switch sid {
					case "qq":
						resolver.seedQQ(matches[0].ID)
					case music.NetEase:
						resolver.seedNE(matches[0].ID)
					}
				}
				var bestLocal raceOutcome
				bestLocal.sourceID = sid
				for _, cand := range matches[:min(2, len(matches))] {
					if raceCtx.Err() != nil {
						break
					}
					stCtx, stCancel := context.WithTimeout(raceCtx, fallbackStreamTimeout)
					st2, usedQ, err2 := requestStream(stCtx, src, cand.ID, reqQ, auto, meta)
					stCancel()
					if err2 != nil || st2 == nil || st2.URL == "" {
						if err2 != nil && bestLocal.errText == "" {
							bestLocal.errText = fmt.Sprintf("%s=%v", sid, err2)
						}
						continue
					}
					if isLikelyPreviewStream(st2, meta) {
						continue
					}
					t2 := actualTierFromStream(st2, usedQ)
					r2 := tierRank(t2)

					if bestLocal.stream == nil || r2 > bestLocal.rank {
						bestLocal = raceOutcome{
							sourceID: sid, trackID: cand.ID, rawLevel: usedQ,
							tier: t2, rank: r2, stream: st2,
						}
					}
					if auto || r2 >= wantRank {
						break
					}
				}
				results <- bestLocal
			}()
		}

		// Once a usable automatic result exists, allow a short upgrade window.
		var upgrade <-chan time.Time
		if auto && bestStream != nil {
			upgrade = time.After(1500 * time.Millisecond)
		}
		var bestOut raceOutcome
		next, active := 0, 0
	raceLoop:
		for next < len(candidates) || active > 0 {
			for active < maxConc && next < len(candidates) && raceCtx.Err() == nil {
				startCandidate(candidates[next])
				next++
				active++
			}
			var out raceOutcome
			select {
			case <-upgrade:
				break raceLoop
			case <-raceCtx.Done():
				break raceLoop
			case out = <-results:
				active--
			}
			if out.errText != "" {
				routeErrs = append(routeErrs, out.errText)
				if isSetupErrorText(out.errText) {
					m.markSourceNeedsSetup(out.sourceID)
				} else if !strings.Contains(strings.ToLower(out.errText), "context canceled") {
					m.recordSourceFailure(out.sourceID)
				}
			}
			if out.stream == nil {
				continue
			}
			m.recordSourceSuccess(out.sourceID)
			if auto && upgrade == nil {
				upgrade = time.After(1500 * time.Millisecond)
			}
			if bestStream == nil || out.rank > bestRank {
				bestStream = out.stream
				bestRank = out.rank
				bestSource = out.sourceID
				bestTier = out.tier
				bestOut = out
			}
			if out.rank >= wantRank {
				m.setCachedRoute(ref, cachedRoute{
					sourceID: out.sourceID, trackID: out.trackID,
					level: out.tier, rawLevel: out.rawLevel,
				})
				raceCancel()
				logRoute(out.sourceID, out.tier, "race", routeErrs)
				return out.stream, nil
			}
		}
		if bestOut.stream != nil {
			m.setCachedRoute(ref, cachedRoute{
				sourceID: bestOut.sourceID, trackID: bestOut.trackID,
				level: bestOut.tier, rawLevel: bestOut.rawLevel,
			})
		}
	}

	if bestStream != nil {
		logRoute(bestSource, bestTier, "fallback-best", routeErrs)
		return bestStream, nil
	}
	if primaryErr != nil {
		logRoute("none", "", "fail", routeErrs)
		if errors.Is(primaryErr, music.ErrSignIn) && len(candidates) > 0 {
			if ref.Source == "qq" {
				return nil, music.Fail(music.ErrSignIn, "QQ 音乐未登录，且备用音源均不可用")
			}
			return nil, music.Fail(music.ErrSignIn, "主音源未登录，且备用音源均不可用")
		}
		return nil, primaryErr
	}
	logRoute("none", "", "fail", routeErrs)
	return nil, music.ErrNoStream
}

// PlaybackOverride is per track. The player must not use a cached file
// selected using the original source's default quality for an explicit pick.
func (m *fallbackMedia) PlaybackOverride(ref music.Ref) (string, bool) {
	ov, ok := m.getOverride(ref)
	if !ok || ov.sourceID == "" || ov.trackID == "" {
		return "", false
	}
	level := ov.level
	if level == "" {
		level = ov.rawLevel
	}
	return normalizeQualityTier(level), true
}

func (m *fallbackMedia) getOverride(ref music.Ref) (sourceRouteOverride, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.overrides == nil {
		return sourceRouteOverride{}, false
	}
	ov, ok := m.overrides[ref]
	return ov, ok
}

func (m *fallbackMedia) setOverride(ref music.Ref, ov sourceRouteOverride) {
	m.mu.Lock()
	if m.overrides == nil {
		m.overrides = make(map[music.Ref]sourceRouteOverride)
	}
	m.overrides[ref] = ov
	m.mu.Unlock()
}

func (m *fallbackMedia) clearOverride(ref music.Ref) {
	m.mu.Lock()
	if ref.IsZero() {
		clear(m.overrides)
	} else {
		delete(m.overrides, ref)
	}
	m.mu.Unlock()
}

func (m *fallbackMedia) isSourceCooling(sourceID string) bool {
	if sourceID == "" {
		return false
	}
	m.mu.RLock()
	h, ok := m.health[sourceID]
	m.mu.RUnlock()
	return ok && !h.openUntil.IsZero() && time.Now().Before(h.openUntil)
}

func (m *fallbackMedia) recordSourceFailure(sourceID string) {
	if sourceID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.health == nil {
		m.health = make(map[string]sourceHealth)
	}
	h := m.health[sourceID]
	h.fails++
	if sourceFailThreshold > 0 && h.fails >= sourceFailThreshold {
		h.openUntil = time.Now().Add(sourceCooldownDuration)
	}
	m.health[sourceID] = h
}

func (m *fallbackMedia) recordSourceSuccess(sourceID string) {
	if sourceID == "" {
		return
	}
	m.mu.Lock()
	delete(m.health, sourceID)
	m.mu.Unlock()
}

func (m *fallbackMedia) skippedFor(ref music.Ref) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.skipped == nil {
		return nil
	}
	return slices.Clone(m.skipped[ref])
}

func (m *fallbackMedia) skipSource(ref music.Ref, sourceID string) {
	if ref.IsZero() || sourceID == "" {
		return
	}
	m.mu.Lock()
	if m.skipped == nil {
		m.skipped = make(map[music.Ref][]string)
	}
	if !slices.Contains(m.skipped[ref], sourceID) {
		m.skipped[ref] = append(m.skipped[ref], sourceID)
	}
	if m.overrides != nil && m.overrides[ref].sourceID == sourceID {
		delete(m.overrides, ref)
	}
	m.mu.Unlock()
}

func (m *fallbackMedia) activeSourceFor(ref music.Ref) string {
	if ov, ok := m.getOverride(ref); ok && ov.sourceID != "" {
		return ov.sourceID
	}
	if cr, ok := m.getCachedRoute(ref); ok && cr.sourceID != "" {
		return cr.sourceID
	}
	return ref.Source
}

func isSetupErrorText(msg string) bool {
	if msg == "" {
		return false
	}
	return strings.Contains(msg, "请先在插件设置") ||
		strings.Contains(msg, music.ErrSetup.Error())
}

func settingPlaceholderKey(host string) (string, bool) {
	h := strings.TrimSpace(host)
	if strings.HasPrefix(h, "{setting:") && strings.HasSuffix(h, "}") {
		key := strings.TrimSpace(h[len("{setting:") : len(h)-1])
		return key, key != ""
	}
	return "", false
}

func allDynamicHostsUnset(hosts []string, get func(key string) string) bool {
	if len(hosts) == 0 {
		return false
	}
	for _, h := range hosts {
		key, ok := settingPlaceholderKey(h)
		if !ok {
			return false
		}
		if get != nil && strings.TrimSpace(get(key)) != "" {
			return false
		}
	}
	return true
}

func (m *fallbackMedia) markSourceNeedsSetup(sourceID string) {
	if sourceID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.health == nil {
		m.health = make(map[string]sourceHealth)
	}
	h := m.health[sourceID]
	h.needsSetup = true
	m.health[sourceID] = h
}

func (m *fallbackMedia) clearSourceNeedsSetup(sourceID string) {
	if sourceID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.health == nil {
		return
	}
	if h, ok := m.health[sourceID]; ok && h.needsSetup {
		h.needsSetup = false
		h.fails = 0
		h.openUntil = time.Time{}
		m.health[sourceID] = h
	}
}

func (m *fallbackMedia) isSourceUnconfigured(sourceID string) bool {
	if sourceID == "" {
		return false
	}
	m.mu.RLock()
	h, ok := m.health[sourceID]
	m.mu.RUnlock()
	if ok && h.needsSetup {
		return true
	}
	if m.app == nil {
		return false
	}
	if p := m.app.plugins.installed[sourceID]; p != nil {
		if allDynamicHostsUnset(p.Manifest().Permissions.Network, p.Setting) {
			return true
		}
	}
	if info, ok := m.app.v12MyGoInfo(sourceID); ok {
		cfg := m.app.settings.V12PluginConfigs[sourceID]
		if allDynamicHostsUnset(info.Manifest.AllowedHosts, func(key string) string {
			if cfg == nil {
				return ""
			}
			if v, exists := cfg[key]; exists && v != nil {
				return fmt.Sprint(v)
			}
			return ""
		}) {
			return true
		}
	}
	return false
}

func (m *fallbackMedia) candidateSources(excludeID string) []music.Source {
	order := []string(nil)
	if m.app != nil {
		order = m.app.settings.SourceOrder
	}
	all := fallbackCandidateSourcesOrdered(excludeID, order)
	out := make([]music.Source, 0, len(all))
	for _, s := range all {
		if m.isSourceUnconfigured(s.Info().ID) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func fallbackCandidateSources(excludeID string) []music.Source {
	return fallbackCandidateSourcesOrdered(excludeID, nil)
}

func fallbackCandidateSourcesOrdered(excludeID string, sourceOrder []string) []music.Source {
	all := sources.All()
	out := make([]music.Source, 0, len(all))
	for _, s := range all {
		id := s.Info().ID
		if id == "" || id == excludeID || id == music.Local {
			continue
		}
		if s.Can("stream") && (s.Can("search") || strings.HasPrefix(id, "lx.")) {
			out = append(out, s)
		}
	}
	orderIndex := make(map[string]int, len(sourceOrder))
	for idx, rawID := range sourceOrder {
		norm := rawID
		if !strings.HasPrefix(norm, "lx.") && norm != music.NetEase && norm != "qq" && strings.HasPrefix(norm, "lx-") {
			norm = "lx." + norm
		}
		if _, exists := orderIndex[norm]; !exists {
			orderIndex[norm] = idx
		}
	}
	slices.SortFunc(out, func(a, b music.Source) int {
		aid, bid := a.Info().ID, b.Info().ID
		ao, aHas := orderIndex[aid]
		bo, bHas := orderIndex[bid]
		if aHas && bHas && ao != bo {
			return cmp.Compare(ao, bo)
		}
		if aHas != bHas {
			if aHas {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(fallbackSourcePriority(aid), fallbackSourcePriority(bid)); c != 0 {
			return c
		}
		return cmp.Compare(aid, bid)
	})
	return out
}

func lxFallbackQualities(qs []music.Quality, first string) []string {
	var out []string
	seen := make(map[string]bool, 3)
	if first != "" {
		out = append(out, first)
		seen[normalizeQualityTier(first)] = true
	}
	firstRank := tierRank(first)
	type cand struct {
		rank int
		tier string
		raw  string
	}
	var lower []cand
	for _, q := range qs {
		tier, ok := knownQualityTier(q.ID)
		if !ok {
			continue
		}
		r := tierRank(tier)
		if r < firstRank && !seen[tier] {
			lower = append(lower, cand{rank: r, tier: tier, raw: q.ID})
		}
	}
	if len(lower) > 0 {
		slices.SortStableFunc(lower, func(a, b cand) int { return cmp.Compare(b.rank, a.rank) })
		for _, c := range lower {
			if len(out) >= 3 {
				break
			}
			if seen[c.tier] {
				continue
			}
			seen[c.tier] = true
			out = append(out, c.raw)
		}
		return out
	}
	if len(qs) == 0 {
		for _, tier := range []string{"exhigh", "higher", "standard"} {
			if len(out) >= 3 {
				break
			}
			if tierRank(tier) < firstRank && !seen[tier] {
				seen[tier] = true
				out = append(out, tier)
			}
		}
	}
	return out
}

func safeRouteReasons(errs []string) string {
	if len(errs) == 0 {
		return ""
	}
	out := make([]string, 0, len(errs))
	for _, entry := range errs {
		src, msg, hasSep := strings.Cut(entry, "=")
		if !hasSep {
			src, msg = "", entry
		}
		cat := safeRouteCategory(msg)
		if src != "" {
			out = append(out, src+"="+cat)
		} else {
			out = append(out, cat)
		}
	}
	return strings.Join(out, "; ")
}

func safeRouteCategory(msg string) string {
	low := strings.ToLower(strings.TrimSpace(msg))
	switch {
	case low == "preview":
		return "preview"
	case strings.Contains(low, "试听"), strings.Contains(low, "trial"), strings.Contains(low, "audition"):
		return "trial"
	case strings.Contains(low, "sign in"), strings.Contains(low, "登录"):
		return "signIn"
	case isSetupErrorText(msg):
		return "setup"
	case strings.Contains(low, "context canceled"):
		return "canceled"
	case strings.Contains(low, "deadline exceeded"), strings.Contains(low, "timeout"), strings.Contains(low, "超时"):
		return "timeout"
	case strings.Contains(low, "未声明该档音质"), strings.Contains(low, "不支持该平台"):
		return "tierUnsupported"
	case strings.Contains(low, "no copyright"), strings.Contains(low, "版权"):
		return "noCopyright"
	case strings.Contains(low, "no stream"), strings.Contains(low, "无可用"):
		return "noStream"
	}
	if idx := strings.Index(low, "http "); idx >= 0 && idx+8 <= len(low) {
		code := low[idx+5 : idx+8]
		if code[0] >= '1' && code[0] <= '5' && code[1] >= '0' && code[1] <= '9' && code[2] >= '0' && code[2] <= '9' {
			return "http" + code
		}
	}
	return "error"
}

func mapQualityForSource(src music.Source, requestedTier, sourceDefault string) string {
	var qs []music.Quality
	if src != nil {
		qs = src.Info().Qualities
	}
	return pickSourceQuality(qs, requestedTier, sourceDefault)
}
func pickSourceQuality(qs []music.Quality, requestedTier, sourceDefault string) string {
	wantRank := tierRank(requestedTier)
	if len(qs) > 0 {
		type candidate struct {
			rank  int
			rawID string
		}
		var known []candidate
		for _, q := range qs {
			if tier, ok := knownQualityTier(q.ID); ok {
				known = append(known, candidate{rank: tierRank(tier), rawID: q.ID})
			}
		}
		if len(known) > 0 {
			bestIdx := -1
			for i, c := range known {
				if c.rank <= wantRank && (bestIdx < 0 || c.rank > known[bestIdx].rank) {
					bestIdx = i
				}
			}
			if bestIdx < 0 {
				bestIdx = 0
				for i := 1; i < len(known); i++ {
					if known[i].rank < known[bestIdx].rank {
						bestIdx = i
					}
				}
			}
			return known[bestIdx].rawID
		}
		if len(qs) > 0 {
			if sourceDefault != "" {
				return sourceDefault
			}
			return qs[len(qs)/2].ID
		}
	}
	if sourceDefault != "" {
		return sourceDefault
	}
	return normalizeQualityTier(requestedTier)
}

func isLikelyPreviewStream(st *music.Stream, meta music.Track) bool {
	if st == nil {
		return false
	}
	if lx.IsTrialURL(st.URL) {
		return true
	}
	if meta.Duration < 90_000 || st.Size <= 0 {
		return false
	}
	trackSec := float64(meta.Duration) / 1000.0
	if st.BitRate > 0 {
		br := st.BitRate
		if br < 10_000 {
			br *= 1000
		}
		estSec := float64(st.Size*8) / float64(br)
		if estSec > 0 && estSec <= 45 && estSec < trackSec*0.45 {
			return true
		}
	}
	// Fallback bytes-per-second check when source omits BitRate (common on FLAC/LX/Bodian).
	bps := float64(st.Size) / trackSec
	tier := normalizeQualityTier(st.Quality)
	typ := strings.ToLower(strings.TrimSpace(st.Type))
	minBPS := 7_500.0
	switch {
	case strings.Contains(typ, "flac") || tier == "lossless" || tier == "hires" || tier == "jymaster":
		minBPS = 40_000.0
	case tier == "exhigh":
		minBPS = 14_000.0
	case tier == "higher":
		minBPS = 10_000.0
	}
	return bps > 0 && bps < minBPS
}

type peerTrackResolver struct {
	ref   music.Ref
	song  music.Track
	query string

	qqOnce  sync.Once
	qqID    string
	qqFound bool

	neOnce  sync.Once
	neID    string
	neFound bool
}

func (r *peerTrackResolver) seedQQ(id string) {
	if id == "" {
		return
	}
	r.qqOnce.Do(func() {
		r.qqID = id
		r.qqFound = true
	})
}

func (r *peerTrackResolver) seedNE(id string) {
	if id == "" {
		return
	}
	r.neOnce.Do(func() {
		r.neID = id
		r.neFound = true
	})
}

func (r *peerTrackResolver) resolveQQ(ctx context.Context) (string, bool) {
	if r.ref.Source == "qq" {
		return r.ref.ID, true
	}
	r.qqOnce.Do(func() {
		if r.query == "" {
			return
		}
		qqSrc, err := sources.Of(music.Ref{Source: "qq"})
		if err != nil || qqSrc == nil || !qqSrc.Can("search") {
			return
		}
		sCtx, sCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		res, err := qqSrc.Search(sCtx, r.query, music.SearchTracks, 5, 0)
		sCancel()
		if err != nil || res == nil || len(res.Tracks) == 0 {
			return
		}
		if ranked := rankFallbackMatches(r.song, res.Tracks); len(ranked) > 0 {
			r.qqID = ranked[0].ID
			r.qqFound = true
		}
	})
	return r.qqID, r.qqFound
}

func (r *peerTrackResolver) resolveNE(ctx context.Context) (string, bool) {
	if r.ref.Source == music.NetEase {
		return r.ref.ID, true
	}
	r.neOnce.Do(func() {
		if r.query == "" {
			return
		}
		neSrc, err := sources.Of(music.Ref{Source: music.NetEase})
		if err != nil || neSrc == nil || !neSrc.Can("search") {
			return
		}
		sCtx, sCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		res, err := neSrc.Search(sCtx, r.query, music.SearchTracks, 5, 0)
		sCancel()
		if err != nil || res == nil || len(res.Tracks) == 0 {
			return
		}
		if ranked := rankFallbackMatches(r.song, res.Tracks); len(ranked) > 0 {
			r.neID = ranked[0].ID
			r.neFound = true
		}
	})
	return r.neID, r.neFound
}

// Both QQ adapters expect songmid|media_mid. Only LX peer lookups
// require the bare songmid.
func playbackTrackID(source, id string) string {
	if source == "qq" {
		return strings.TrimSpace(id)
	}
	return cleanPeerTrackID(source, id)
}

func cleanPeerTrackID(source, id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(source, "lx.") && strings.HasPrefix(id, "lx:") {
		return id
	}
	if source == "qq" || strings.HasPrefix(source, "lx.") {
		if s, _, ok := strings.Cut(id, "|"); ok {
			return strings.TrimSpace(s)
		}
	}
	return id
}

func withLXTrack(ctx context.Context, t music.Track) context.Context {
	return lx.WithTrackMeta(ctx, lx.TrackMeta{Name: t.Name, Artist: t.ArtistNames(), Album: t.Album.Name, DurationMs: int64(t.Duration)})
}

func (r *peerTrackResolver) lxTarget(ctx context.Context, src music.Source, configured []string) string {
	bridge, ok := src.(*lx.RefSource)
	if !ok {
		return r.resolveLX(ctx, configured)
	}
	platforms := bridge.AvailablePlatforms(ctx)
	if slices.Contains(platforms, r.ref.Source) {
		return lx.PlatformTrack(r.ref.Source, r.ref.ID)
	}
	for _, platform := range platforms {
		if ctx.Err() != nil {
			return ""
		}
		switch platform {
		case "qq":
			if id, ok := r.resolveQQ(ctx); ok {
				return lx.PlatformTrack(platform, id)
			}
		case music.NetEase:
			if id, ok := r.resolveNE(ctx); ok {
				return lx.PlatformTrack(platform, id)
			}
		default:
			peer, err := sources.Of(music.Ref{Source: platform})
			if err != nil || peer == nil || !peer.Can("search") || r.query == "" {
				continue
			}
			search, cancel := context.WithTimeout(ctx, fallbackSearchTimeout)
			result, err := peer.Search(search, r.query, music.SearchTracks, 5, 0)
			cancel()
			if err == nil && result != nil {
				if ranked := rankFallbackMatches(r.song, result.Tracks); len(ranked) > 0 {
					return lx.PlatformTrack(platform, ranked[0].ID)
				}
			}
		}
	}
	return ""
}

func (r *peerTrackResolver) resolveLX(ctx context.Context, plats []string) string {
	switch {
	case slices.Contains(plats, r.ref.Source):
		return cleanPeerTrackID(r.ref.Source, r.ref.ID)
	case slices.Contains(plats, "qq"):
		if id, ok := r.resolveQQ(ctx); ok {
			return cleanPeerTrackID("qq", id)
		}
	case slices.Contains(plats, music.NetEase):
		if id, ok := r.resolveNE(ctx); ok {
			return id
		}
	}
	return ""
}

func (m *fallbackMedia) rememberTracks(tracks []music.Track) {
	if len(tracks) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.extraMeta == nil {
		m.extraMeta = make(map[music.Ref]music.Track, len(tracks))
	}
	for _, tr := range tracks {
		ref := tr.Ref()
		if ref.IsZero() {
			continue
		}
		if len(m.extraMeta) >= routeCacheMaxEntries {
			clear(m.extraMeta)
		}
		m.extraMeta[ref] = tr
	}
}

func (m *fallbackMedia) trackMeta(ref music.Ref) (music.Track, bool) {
	if m.app != nil && m.app.pl != nil {
		if cur := m.app.pl.Current(); cur != nil && cur.Ref() == ref {
			return *cur, true
		}
		for _, tr := range m.app.pl.Queue() {
			if tr.Ref() == ref {
				return tr, true
			}
		}
	}
	m.mu.RLock()
	tr, ok := m.extraMeta[ref]
	m.mu.RUnlock()
	return tr, ok
}

func fallbackSourcePriority(id string) int {
	switch {
	case id == "qq":
		return 0
	case strings.HasPrefix(id, "lx."):
		return 2
	case id == music.NetEase:
		return 3
	default:
		return 1
	}
}

func knownQualityTier(level string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "standard", "128k", "128":
		return "standard", true
	case "higher", "192k", "192":
		return "higher", true
	case "high", "exhigh", "320k", "320":
		return "exhigh", true
	case "lossless", "flac", "sq":
		return "lossless", true
	case "hires", "flac24bit", "hr":
		return "hires", true
	case "jymaster", "master", qualityBest:
		return "jymaster", true
	default:
		return "", false
	}
}

func normalizeQualityTier(level string) string {
	if tier, ok := knownQualityTier(level); ok {
		return tier
	}
	return "exhigh"
}

func formatLevelBadge(level, format string) string {
	switch normalizeQualityTier(level) {
	case "jymaster":
		return "超清母带"
	case "hires":
		return "Hi-Res"
	case "lossless":
		return "FLAC"
	case "exhigh":
		return "320k"
	case "higher":
		return "192k"
	case "standard":
		return "128k"
	default:
		if f := strings.TrimSpace(format); f != "" {
			return strings.ToUpper(f)
		}
		return "标准"
	}
}

func buildFallbackQuery(tr music.Track) string {
	title := strings.TrimSpace(tr.Name)
	if title == "" {
		return ""
	}
	if len(tr.Artists) > 0 && strings.TrimSpace(tr.Artists[0].Name) != "" {
		return title + " " + strings.TrimSpace(tr.Artists[0].Name)
	}
	return title
}

func normalizeMatchText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if idx := strings.IndexAny(s, "([（【"); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func rankFallbackMatches(want music.Track, candidates []music.Track) []music.Track {
	wantTitle := strings.ToLower(strings.TrimSpace(want.Name))
	wantBase := normalizeMatchText(want.Name)
	wantArtists := make([]string, 0, len(want.Artists))
	for _, ar := range want.Artists {
		if n := strings.ToLower(strings.TrimSpace(ar.Name)); n != "" {
			wantArtists = append(wantArtists, n)
		}
	}

	type scored struct {
		tr    music.Track
		score int
	}
	var good []scored
	for _, cand := range candidates {
		if strings.TrimSpace(cand.ID) == "" || cand.Unavailable {
			continue
		}
		if want.Duration > 0 && cand.Duration > 0 {
			diff := want.Duration - cand.Duration
			if diff < 0 {
				diff = -diff
			}
			if diff > 8000 {
				continue
			}
		}
		if !isLikelyNonOriginalTrack(want) && isLikelyNonOriginalTrack(cand) {
			continue
		}
		candTitle := strings.ToLower(strings.TrimSpace(cand.Name))
		candBase := normalizeMatchText(cand.Name)
		score := 0
		switch {
		case candTitle == wantTitle:
			score += 100
		case wantBase != "" && candBase == wantBase:
			score += 75
		case wantBase != "" && (strings.Contains(candTitle, wantBase) || strings.Contains(wantTitle, candBase)):
			score += 40
		default:
			continue
		}
		hasCandArtist := false
		for _, car := range cand.Artists {
			if strings.TrimSpace(car.Name) != "" {
				hasCandArtist = true
				break
			}
		}
		if len(wantArtists) > 0 && hasCandArtist {
			matchedArtist := false
			for _, car := range cand.Artists {
				cn := strings.ToLower(strings.TrimSpace(car.Name))
				if cn == "" {
					continue
				}
				cnCompact := compactArtistText(cn)
				for _, wn := range wantArtists {
					wnCompact := compactArtistText(wn)
					if cn == wn || strings.Contains(cn, wn) || strings.Contains(wn, cn) ||
						(cnCompact != "" && wnCompact != "" && (cnCompact == wnCompact || strings.Contains(cnCompact, wnCompact) || strings.Contains(wnCompact, cnCompact))) {
						matchedArtist = true
						break
					}
				}
				if matchedArtist {
					break
				}
			}
			if matchedArtist {
				score += 50
			} else {
				continue
			}
		}
		if score > 0 {
			good = append(good, scored{tr: cand, score: score})
		}
	}
	slices.SortFunc(good, func(a, b scored) int {
		return cmp.Compare(b.score, a.score)
	})
	out := make([]music.Track, len(good))
	for i := range good {
		out[i] = good[i].tr
	}
	return out
}

func compactArtistText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch r {
		case ' ', '\t', '\u3000', '.', '·', '・', '-', '_', '/':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func safeProbeReason(err error) string {
	if err == nil {
		return "none"
	}
	switch {
	case errors.Is(err, music.ErrSignIn):
		return "signIn"
	case errors.Is(err, music.ErrNoCopyright):
		return "noCopyright"
	case errors.Is(err, music.ErrNoStream):
		return "noStream"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "vip"), strings.Contains(msg, "cookie"), strings.Contains(msg, "可播放音频地址"):
		return "vipOrNoURL"
	case strings.Contains(msg, "登录"), strings.Contains(msg, "sign in"):
		return "signIn"
	default:
		return "error"
	}
}

func (m *fallbackMedia) probeOptionsFor(ref music.Ref) []sourceQualityOption {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.probes == nil || m.probes[ref] == nil {
		return nil
	}
	return slices.Clone(m.probes[ref].options)
}

func (m *fallbackMedia) isProbingFor(ref music.Ref) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.probes != nil && m.probes[ref] != nil && m.probes[ref].probing
}

func (m *fallbackMedia) isProbeDoneFor(ref music.Ref) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.probes != nil && m.probes[ref] != nil && m.probes[ref].done
}

func (a *app) ensureMediaBridge() *fallbackMedia {
	if a.multiMedia == nil {
		a.multiMedia = &fallbackMedia{app: a}
	}
	return a.multiMedia
}

func tierRank(tier string) int {
	switch normalizeQualityTier(tier) {
	case "standard":
		return 1
	case "higher":
		return 2
	case "exhigh":
		return 3
	case "lossless":
		return 4
	case "hires":
		return 5
	case "jymaster":
		return 6
	default:
		return 0
	}
}

func actualTierFromStream(st *music.Stream, requestedTier string) string {
	if st == nil || strings.TrimSpace(st.URL) == "" {
		return ""
	}
	reqTier := normalizeQualityTier(requestedTier)
	if reqTier == "" {
		reqTier = "exhigh"
	}
	typ := strings.ToLower(strings.TrimSpace(st.Type))
	isLosslessType := strings.Contains(typ, "flac") || strings.Contains(typ, "wav") || strings.Contains(typ, "alac") || strings.Contains(typ, "ape")
	isLossyType := strings.Contains(typ, "mp3") || strings.Contains(typ, "m4a") || strings.Contains(typ, "aac") || strings.Contains(typ, "ogg")

	var actual string
	if strings.TrimSpace(st.Quality) != "" {
		actual = normalizeQualityTier(st.Quality)
	} else {
		actual = reqTier
		if isLossyType && tierRank(actual) > tierRank("exhigh") {
			actual = "exhigh"
		}
	}
	if isLosslessType && tierRank(actual) < tierRank("lossless") {
		actual = "lossless"
	} else if isLossyType && tierRank(actual) > tierRank("exhigh") {
		actual = "exhigh"
	}
	return actual
}

type declaredTierSpec struct {
	tier  string
	rawID string
}

func declaredTiersForSource(src music.Source) []declaredTierSpec {
	qs := src.Info().Qualities
	if len(qs) == 0 {
		if src.Info().ID == music.NetEase {
			return []declaredTierSpec{
				{tier: "jymaster", rawID: "jymaster"},
				{tier: "hires", rawID: "hires"},
				{tier: "lossless", rawID: "lossless"},
				{tier: "exhigh", rawID: "exhigh"},
				{tier: "standard", rawID: "standard"},
			}
		}
		return []declaredTierSpec{
			{tier: "lossless", rawID: "lossless"},
			{tier: "exhigh", rawID: "exhigh"},
			{tier: "standard", rawID: "standard"},
		}
	}
	seen := make(map[string]bool, len(qs))
	out := make([]declaredTierSpec, 0, len(qs))
	for _, q := range qs {
		tier := normalizeQualityTier(q.ID)
		if tier == "" || seen[tier] {
			continue
		}
		seen[tier] = true
		out = append(out, declaredTierSpec{tier: tier, rawID: q.ID})
	}
	slices.SortFunc(out, func(a, b declaredTierSpec) int {
		return cmp.Compare(tierRank(b.tier), tierRank(a.tier))
	})
	return out
}

func formatFlatQualitySpec(level, format string) string {
	norm := normalizeQualityTier(level)
	f := strings.ToUpper(strings.TrimSpace(format))
	switch f {
	case "MP3", "AAC", "OGG", "FLAC", "M4A", "WAV", "ALAC":
	default:
		f = ""
	}
	switch norm {
	case "jymaster":
		return "超清母带"
	case "hires":
		return "Hi-Res 24bit"
	case "lossless":
		return "FLAC 无损"
	case "exhigh":
		if f != "" {
			return f + " 320k"
		}
		return "MP3 320k"
	case "higher":
		if f != "" {
			return f + " 192k"
		}
		return "MP3 192k"
	case "standard":
		if f != "" {
			return f + " 128k"
		}
		return "MP3 128k"
	default:
		if f != "" {
			return f
		}
		return "标准"
	}
}

func formatFlatQualityLabel(opt sourceQualityOption) string {
	spec := formatFlatQualitySpec(opt.Level, opt.Format)
	name := strings.TrimSpace(opt.SourceName)
	if name == "" {
		name = sourceName(opt.SourceID)
	}
	if name == "" {
		return spec
	}
	return spec + " · " + name
}

func collapseBestSourceOptions(opts []sourceQualityOption, orderIndex map[string]int) []sourceQualityOption {
	if len(opts) == 0 {
		return nil
	}
	best := make(map[string]sourceQualityOption, len(opts))
	better := func(a, b sourceQualityOption) bool {
		if ra, rb := tierRank(a.Level), tierRank(b.Level); ra != rb {
			return ra > rb
		}
		if a.Verified != b.Verified {
			return a.Verified
		}
		if a.BitRate != b.BitRate {
			return a.BitRate > b.BitRate
		}
		return false
	}
	for _, o := range opts {
		if o.SourceID == "" {
			continue
		}
		cur, exists := best[o.SourceID]
		if !exists || better(o, cur) {
			best[o.SourceID] = o
		}
	}
	out := make([]sourceQualityOption, 0, len(best))
	for _, o := range best {
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(x, y sourceQualityOption) int {
		if c := cmp.Compare(tierRank(y.Level), tierRank(x.Level)); c != 0 {
			return c
		}
		if x.Verified != y.Verified {
			if x.Verified {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(y.BitRate, x.BitRate); c != 0 {
			return c
		}
		xo, xHas := orderIndex[x.SourceID]
		yo, yHas := orderIndex[y.SourceID]
		if xHas && yHas && xo != yo {
			return cmp.Compare(xo, yo)
		}
		if xHas != yHas {
			if xHas {
				return -1
			}
			return 1
		}
		return cmp.Compare(fallbackSourcePriority(x.SourceID), fallbackSourcePriority(y.SourceID))
	})
	return out
}

func (a *app) sourceOrderIndexMap() map[string]int {
	orderIndex := make(map[string]int, len(a.settings.SourceOrder))
	for idx, rawID := range a.settings.SourceOrder {
		norm := rawID
		if !strings.HasPrefix(norm, "lx.") && norm != music.NetEase && norm != "qq" && strings.HasPrefix(norm, "lx-") {
			norm = "lx." + norm
		}
		if _, exists := orderIndex[norm]; !exists {
			orderIndex[norm] = idx
		}
	}
	return orderIndex
}

func probeSourceTiers(ctx context.Context, src music.Source, trackID string) []sourceQualityOption {
	return probeSourceTiersForTrack(ctx, src, trackID, music.Track{})
}

// Each LX tier must resolve independently. Publish partial results before
// the shared deadline so a slow lower tier cannot hide a working higher one.
func probeLXLevels(ctx context.Context, src *lx.RefSource, id string, t music.Track, publish func([]sourceQualityOption)) {
	ctx = withLXTrack(ctx, t)
	levels := src.Levels(ctx, id)
	info := src.Info()
	exact := make(map[string]bool, len(levels))
	fallback := make(map[string]sourceQualityOption, len(levels))
	for i := len(levels) - 1; i >= 0 && ctx.Err() == nil; i-- {
		q := levels[i].ID
		call, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		st, err := src.Stream(call, id, q)
		cancel()
		if err != nil || st == nil || st.URL == "" || isLikelyPreviewStream(st, t) {
			continue
		}
		actual := actualTierFromStream(st, q)
		if actual == "" || exact[actual] {
			continue
		}
		opt := sourceQualityOption{SourceID: info.ID, SourceName: info.Name, TrackID: id, Level: actual, RawLevel: q, Format: st.Type, BitRate: st.BitRate, Verified: true}
		if actual == normalizeQualityTier(q) {
			exact[actual] = true
			delete(fallback, actual)
			publish([]sourceQualityOption{opt})
			continue
		}
		if _, exists := fallback[actual]; !exists {
			fallback[actual] = opt
		}
	}
	if len(fallback) == 0 || ctx.Err() != nil {
		return
	}
	extras := make([]sourceQualityOption, 0, len(fallback))
	for tier, opt := range fallback {
		if !exact[tier] {
			extras = append(extras, opt)
		}
	}
	if len(extras) > 0 {
		publish(extras)
	}
}

func probeSourceTiersForTrack(ctx context.Context, src music.Source, trackID string, meta music.Track) []sourceQualityOption {
	if src == nil || strings.TrimSpace(trackID) == "" || !src.Can("stream") {
		return nil
	}
	if bridge, ok := src.(*lx.RefSource); ok {
		var out []sourceQualityOption
		probeLXLevels(ctx, bridge, trackID, meta, func(batch []sourceQualityOption) { out = append(out, batch...) })
		return out
	}
	info := src.Info()
	name := strings.TrimSpace(info.Name)
	if name == "" {
		name = info.ID
	}
	specs := declaredTiersForSource(src)
	if len(specs) == 0 {
		return nil
	}

	var achievedRank int
	var achievedBitRate int
	var verifiedTier, verifiedRaw string
	var failures, previews, timeouts int
	var lastErr error
	achievedFormats := make(map[string]string)
	for _, spec := range specs {
		if ctx.Err() != nil {
			break
		}
		if tierRank(spec.tier) <= achievedRank {
			break
		}
		budget := 2500 * time.Millisecond
		if info.ID == "qq" || info.ID == music.NetEase {
			budget = 1400 * time.Millisecond
		}
		callCtx, cancel := context.WithTimeout(ctx, budget)
		st, err := streamBeforeDeadline(callCtx, src, trackID, spec.rawID)
		if callCtx.Err() == context.DeadlineExceeded {
			timeouts++
		}
		cancel()
		if err != nil || st == nil || strings.TrimSpace(st.URL) == "" {
			failures++
			if err != nil {
				lastErr = err
			}
			continue
		}
		if isLikelyPreviewStream(st, meta) {
			previews++
			continue
		}
		actual := actualTierFromStream(st, spec.tier)
		if rank := tierRank(actual); rank > achievedRank {
			achievedRank = rank
			verifiedTier = actual
			verifiedRaw = spec.rawID
			achievedFormats[actual] = st.Type
			achievedBitRate = st.BitRate
		}
		// One verified stream confirms every declared tier at or below achievedRank.
		break
	}
	if info.ID == "qq" || info.ID == music.NetEase {
		diag.Note("quality-probe: source=%s verified=%s failures=%d previews=%d timeouts=%d reason=%s", info.ID, verifiedTier, failures, previews, timeouts, safeProbeReason(lastErr))
	}
	if achievedRank == 0 {
		return nil
	}

	// A signed-in source can return a valid lower tier it did not declare.
	if !slices.ContainsFunc(specs, func(s declaredTierSpec) bool { return s.tier == verifiedTier }) {
		specs = append([]declaredTierSpec{{tier: verifiedTier, rawID: verifiedRaw}}, specs...)
	}
	out := make([]sourceQualityOption, 0, len(specs))
	for _, spec := range specs {
		if tierRank(spec.tier) > achievedRank {
			continue
		}
		fmtLabel := achievedFormats[spec.tier]
		if fmtLabel == "" {
			switch spec.tier {
			case "jymaster", "hires", "lossless":
				fmtLabel = "flac"
			default:
				fmtLabel = "mp3"
			}
		}
		br := 0
		if spec.tier == verifiedTier {
			br = achievedBitRate
		}
		out = append(out, sourceQualityOption{
			SourceID:   info.ID,
			SourceName: name,
			TrackID:    trackID,
			Level:      spec.tier,
			RawLevel:   spec.rawID,
			Format:     fmtLabel,
			BitRate:    br,
			Verified:   spec.tier == verifiedTier,
		})
	}
	return out
}

func sourceQualitiesForTrack(s music.Source, tr music.Track) []sourceQualityOption {
	info := s.Info()
	name := strings.TrimSpace(info.Name)
	if name == "" {
		name = info.ID
	}
	qs := info.Qualities
	if len(qs) == 0 {
		qs = []music.Quality{
			{ID: "standard", Label: "128k"},
			{ID: "exhigh", Label: "320k"},
			{ID: "lossless", Label: "FLAC"},
		}
	}
	out := make([]sourceQualityOption, 0, len(qs))
	seen := make(map[string]bool, len(qs))
	for _, q := range qs {
		tier := normalizeQualityTier(q.ID)
		if seen[tier] {
			continue
		}
		seen[tier] = true
		out = append(out, sourceQualityOption{
			SourceID:   info.ID,
			SourceName: name,
			TrackID:    tr.ID,
			Level:      tier,
			Format:     q.ID,
		})
	}
	return out
}

func (a *app) lxEntryPlatforms(sid string) []string {
	if !strings.HasPrefix(sid, "lx.") || !a.settings.LXSourceEnabled {
		return nil
	}
	rawID := strings.TrimPrefix(sid, "lx.")
	for _, ent := range a.settings.LXSources {
		if ent.ID == rawID && ent.Enabled {
			return lx.NormalizePlatforms(ent.Platforms)
		}
	}
	return nil
}

func (a *app) lxEntryEnabledForPlatform(sid, platform string) bool {
	if !strings.HasPrefix(sid, "lx.") {
		return true
	}
	return slices.Contains(a.lxEntryPlatforms(sid), platform)
}

func (a *app) sortSourceQualityOptions(opts []sourceQualityOption) {
	if len(opts) <= 1 {
		return
	}
	orderIndex := make(map[string]int, len(a.settings.SourceOrder))
	for idx, rawID := range a.settings.SourceOrder {
		norm := rawID
		if !strings.HasPrefix(norm, "lx.") && norm != music.NetEase && norm != "qq" && strings.HasPrefix(norm, "lx-") {
			norm = "lx." + norm
		}
		if _, exists := orderIndex[norm]; !exists {
			orderIndex[norm] = idx
		}
	}
	slices.SortStableFunc(opts, func(x, y sourceQualityOption) int {
		xo, xHas := orderIndex[x.SourceID]
		yo, yHas := orderIndex[y.SourceID]
		if xHas && yHas && xo != yo {
			return cmp.Compare(xo, yo)
		}
		if xHas != yHas {
			if xHas {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(fallbackSourcePriority(x.SourceID), fallbackSourcePriority(y.SourceID)); c != 0 {
			return c
		}
		return cmp.Compare(tierRank(y.Level), tierRank(x.Level))
	})
}

func (a *app) ensureTrackQualityProbe(tr *music.Track) {
	if tr == nil || tr.ID == "" || tr.IsEpisode() || tr.Source == music.Local {
		return
	}
	m := a.ensureMediaBridge()
	ref := tr.Ref()
	m.mu.Lock()
	if m.probes == nil {
		m.probes = make(map[music.Ref]*trackQualityProbe)
	}
	p := m.probes[ref]
	if p != nil && p.probing {
		m.mu.Unlock()
		return
	}
	if p != nil && p.done {
		ttl := 10 * time.Minute
		if len(p.options) == 0 {
			ttl = 2 * time.Minute
		}
		if time.Since(p.checkedAt) < ttl {
			m.mu.Unlock()
			return
		}
	}
	if len(m.probes) >= probeCacheMaxEntries {
		var oldestRef music.Ref
		var oldestAt time.Time
		for k, v := range m.probes {
			if v == nil || v.probing || k == ref {
				continue
			}
			if oldestRef.IsZero() || v.checkedAt.Before(oldestAt) {
				oldestRef, oldestAt = k, v.checkedAt
			}
		}
		if !oldestRef.IsZero() {
			delete(m.probes, oldestRef)
		}
	}
	var prevOpts []sourceQualityOption
	if p != nil && len(p.options) > 0 {
		prevOpts = slices.Clone(p.options)
	}
	// Seed immediately from cachedRoute / override so the menu shows the active source at 0ms.
	seedOpt := func(sid, tid, lvl, rawLvl string) {
		if sid == "" || tid == "" || lvl == "" {
			return
		}
		for _, o := range prevOpts {
			if o.SourceID == sid {
				return
			}
		}
		prevOpts = append(prevOpts, sourceQualityOption{
			SourceID:   sid,
			SourceName: sourceName(sid),
			TrackID:    playbackTrackID(sid, tid),
			Level:      normalizeQualityTier(lvl),
			RawLevel:   rawLvl,
			Verified:   true,
		})
	}
	if ov, ok := m.overrides[ref]; ok {
		seedOpt(ov.sourceID, ov.trackID, ov.level, ov.rawLevel)
	}
	if cr, ok := m.routeCache[ref]; ok && (routeCacheTTL <= 0 || time.Since(cr.updatedAt) <= routeCacheTTL) {
		seedOpt(cr.sourceID, cr.trackID, cr.level, cr.rawLevel)
	}
	p = &trackQualityProbe{probing: true, options: prevOpts}
	m.probes[ref] = p
	m.mu.Unlock()

	primarySrc, primaryErr := sources.Of(ref)
	query := buildFallbackQuery(*tr)
	allCands := m.candidateSources(ref.Source)
	for _, sid := range []string{music.NetEase, "qq"} {
		if sid != ref.Source && !slices.ContainsFunc(allCands, func(s music.Source) bool { return s.Info().ID == sid }) {
			src, err := sources.Of(music.Ref{Source: sid})
			diag.Note("quality-skip: source=%s installed=%t search=%t stream=%t", sid, err == nil, src != nil && src.Can("search"), src != nil && src.Can("stream"))
		}
	}
	var cands, cooled []music.Source
	for _, src := range allCands {
		if src.Info().ID != "qq" && src.Info().ID != music.NetEase && m.isSourceCooling(src.Info().ID) {
			cooled = append(cooled, src)
			continue
		}
		cands = append(cands, src)
	}
	// Admit official sources first, then other healthy sources, and keep
	// cooled sources at the tail so the explicit quality menu never hides them.
	official := func(s music.Source) bool { return s.Info().ID == "qq" || s.Info().ID == music.NetEase }
	slices.SortStableFunc(cands, func(l, r music.Source) int {
		if official(l) == official(r) {
			return 0
		}
		if official(l) {
			return -1
		}
		return 1
	})
	if len(cooled) > 0 {
		cands = append(cands, cooled...)
	}
	if (primaryErr != nil || primarySrc == nil || !primarySrc.Can("stream")) && (len(cands) == 0 || query == "") {
		m.mu.Lock()
		p.probing = false
		p.done = true
		p.checkedAt = time.Now()
		m.mu.Unlock()
		return
	}
	song := *tr
	go func() {
		ctx, cancel := context.WithTimeout(music.WithTracks(context.Background(), song), 10*time.Second)
		defer cancel()
		ctx = lx.WithRequestBatch(ctx)

		type optKey struct {
			sourceID string
			level    string
		}
		var mergeMu sync.Mutex
		byKey := make(map[optKey]sourceQualityOption)
		publishOpts := func(opts []sourceQualityOption) {
			if len(opts) == 0 || ctx.Err() != nil {
				return
			}
			mergeMu.Lock()
			changed := false
			for _, o := range opts {
				k := optKey{sourceID: o.SourceID, level: normalizeQualityTier(o.Level)}
				if prev, exists := byKey[k]; !exists || (!prev.Verified && o.Verified) {
					byKey[k] = o
					changed = true
				}
			}
			if !changed {
				mergeMu.Unlock()
				return
			}
			snapshot := make([]sourceQualityOption, 0, len(byKey))
			for _, o := range byKey {
				snapshot = append(snapshot, o)
			}
			a.sortSourceQualityOptions(snapshot)
			m.mu.Lock()
			if cur := m.probes[ref]; cur == p {
				cur.options = snapshot
			}
			m.mu.Unlock()
			mergeMu.Unlock()
			if a.win != nil {
				a.post(a.redraw)
			}
		}

		resolver := &peerTrackResolver{ref: ref, song: song, query: query}

		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		runTask := func(fn func()) {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				fn()
			}()
		}

		if primaryErr == nil && primarySrc != nil && primarySrc.Can("stream") {
			runTask(func() {
				publishOpts(probeSourceTiersForTrack(ctx, primarySrc, playbackTrackID(ref.Source, ref.ID), song))
			})
		}

		for _, src := range cands {
			sid := src.Info().ID
			src := src
			if strings.HasPrefix(sid, "lx.") {
				plats := a.lxEntryPlatforms(sid)
				if _, bridge := src.(*lx.RefSource); !bridge && len(plats) == 0 {
					continue
				}
				runTask(func() {
					if targetID := resolver.lxTarget(ctx, src, plats); targetID != "" {
						if bridge, ok := src.(*lx.RefSource); ok {
							probeLXLevels(ctx, bridge, targetID, song, publishOpts)
						} else {
							publishOpts(probeSourceTiersForTrack(ctx, src, targetID, song))
						}
					}
				})
				continue
			}
			if !src.Can("search") || query == "" {
				continue
			}
			runTask(func() {
				var targetID string
				switch sid {
				case "qq":
					targetID, _ = resolver.resolveQQ(ctx)
				case music.NetEase:
					targetID, _ = resolver.resolveNE(ctx)
				default:
					sCtx, sCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
					res, err := src.Search(sCtx, query, music.SearchTracks, 5, 0)
					sCancel()
					if err == nil && res != nil && len(res.Tracks) > 0 {
						if ranked := rankFallbackMatches(song, res.Tracks); len(ranked) > 0 {
							targetID = ranked[0].ID
						}
					}
				}
				if targetID != "" {
					publishOpts(probeSourceTiersForTrack(ctx, src, targetID, song))
				} else if official(src) {
					diag.Note("quality-probe: source=%s no-match timeout=%t", sid, ctx.Err() == context.DeadlineExceeded)
				}
			})
		}

		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-ctx.Done():
		case <-done:
		}
		mergeMu.Lock()
		defer mergeMu.Unlock()
		m.mu.Lock()
		if cur := m.probes[ref]; cur == p {
			snapshot := make([]sourceQualityOption, 0, len(byKey))
			for _, o := range byKey {
				snapshot = append(snapshot, o)
			}
			a.sortSourceQualityOptions(snapshot)
			cur.options = snapshot
			cur.probing = false
			cur.done = true
			cur.checkedAt = time.Now()
		}
		m.mu.Unlock()
		if a.win != nil {
			a.post(a.redraw)
		}
	}()
}

func (a *app) selectTrackSourceOption(tr music.Track, opt sourceQualityOption) {
	m := a.ensureMediaBridge()
	ref := tr.Ref()
	m.deleteCachedRoute(ref)
	m.setOverride(ref, sourceRouteOverride{
		sourceID: opt.SourceID,
		trackID:  playbackTrackID(opt.SourceID, opt.TrackID),
		level:    opt.Level,
		rawLevel: opt.RawLevel,
	})
	a.toast = fmt.Sprintf("正在切换到「%s」(%s)", opt.SourceName, formatLevelBadge(opt.Level, opt.Format))
	if a.pl == nil {
		a.redraw()
		return
	}
	a.redraw()
	if cur := a.pl.Current(); cur != nil && cur.Ref() == ref {
		a.pl.Requality()
		return
	}
	a.pl.PlayNow(tr)
}

func (a *app) switchTrackSource(song music.Track) {
	m := a.ensureMediaBridge()
	ref := song.Ref()
	curSrc := m.activeSourceFor(ref)
	m.skipSource(ref, curSrc)
	a.toast = "已跳过「" + sourceName(curSrc) + "」，正在切换下一音源…"
	a.redraw()
	if a.pl == nil {
		return
	}
	if cur := a.pl.Current(); cur != nil && cur.Ref() == ref {
		a.pl.Requality()
		return
	}
	a.pl.PlayNow(song)
}
