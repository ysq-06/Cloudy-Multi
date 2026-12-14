package multi

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

const (
	qualityProbeTimeout = 4 * time.Second
	qualityProbeTTL     = 2 * time.Minute
)

// SourceQualityOption describes one playable stream quality discovered on a
// source (NetEase, QQ Music, or an LX custom source) for a track.
type SourceQualityOption struct {
	SourceID   string
	SourceName string
	Level      string
	Format     string
	URL        string
	Available  bool
	Active     bool
}

type cachedQualityProbe struct {
	at      time.Time
	options []SourceQualityOption
}

type pinnedRoute struct {
	sourceID string
	level    string
}

type probedStream struct {
	option       SourceQualityOption
	stream       *ncm.Stream
	notifySource music.Source
}

// QualityRank returns an ordering rank for an app or LX quality string
// (jymaster=6, hires=5, lossless/sq/flac/flac24bit=4, exhigh/320k=3,
// higher/192k=2, standard/128k=1, else 0).
func QualityRank(level string) int {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "jymaster":
		return 6
	case "hires":
		return 5
	case "lossless", "sq", "flac", "flac24bit":
		return 4
	case "exhigh", "320k":
		return 3
	case "higher", "192k":
		return 2
	case "standard", "128k":
		return 1
	default:
		return 0
	}
}

// CachedTrackQualities returns cached aggregated quality options for track id
// when the entry is within its 2-minute TTL, refreshing Active against LastRoute.
func (b *Bridge) CachedTrackQualities(id int64) ([]SourceQualityOption, bool) {
	b.probeMu.RLock()
	entry, ok := b.probeCache[id]
	b.probeMu.RUnlock()
	if !ok || entry.at.IsZero() || b.now().Sub(entry.at) >= qualityProbeTTL {
		return nil, false
	}
	out := slices.Clone(entry.options)
	route, hasRoute := b.LastRoute(id)
	for i := range out {
		out[i].Active = hasRoute && route.SourceID == out[i].SourceID && strings.EqualFold(route.Level, out[i].Level)
	}
	return out, true
}

// PinTrackSource pins track id to play from sourceID at level until cleared.
func (b *Bridge) PinTrackSource(id int64, sourceID, level string) {
	b.probeMu.Lock()
	if b.pinnedRoutes == nil {
		b.pinnedRoutes = make(map[int64]pinnedRoute)
	}
	b.pinnedRoutes[id] = pinnedRoute{sourceID: sourceID, level: level}
	b.probeMu.Unlock()
}

// ClearPinnedSource clears the pinned source for track id, or all tracks if id == 0.
func (b *Bridge) ClearPinnedSource(id int64) {
	b.probeMu.Lock()
	if id == 0 {
		b.pinnedRoutes = make(map[int64]pinnedRoute)
	} else {
		delete(b.pinnedRoutes, id)
	}
	b.probeMu.Unlock()
}

func (b *Bridge) pinnedRouteFor(id int64) (pinnedRoute, bool) {
	b.probeMu.RLock()
	pin, ok := b.pinnedRoutes[id]
	b.probeMu.RUnlock()
	return pin, ok
}

func (b *Bridge) clearProbeCache(id int64) {
	b.probeMu.Lock()
	if id == 0 {
		b.probeCache = make(map[int64]cachedQualityProbe)
	} else {
		delete(b.probeCache, id)
	}
	b.probeMu.Unlock()
}

func (b *Bridge) storeProbeCache(id int64, options []SourceQualityOption) {
	b.probeMu.Lock()
	if b.probeCache == nil {
		b.probeCache = make(map[int64]cachedQualityProbe)
	}
	b.probeCache[id] = cachedQualityProbe{
		at:      b.now(),
		options: slices.Clone(options),
	}
	b.probeMu.Unlock()
}

// ProbeTrackQualities concurrently probes NetEase, QQ Music, and all enabled
// healthy LX sources (excluding skipped sources) with a 4s timeout, aggregates
// playable options sorted by QualityRank descending, caches them for 2 minutes,
// and returns them.
func (b *Bridge) ProbeTrackQualities(ctx context.Context, id int64, targetLevel string) []SourceQualityOption {
	if ctx == nil {
		ctx = context.Background()
	}
	policy := b.getSourcePolicy()
	skipped := b.skippedSourcesFor(id)
	probeLevel := strings.TrimSpace(targetLevel)
	if probeLevel == "" {
		probeLevel = "hires"
	}
	probed, _, _ := b.probeCrossSourceStreams(ctx, id, probeLevel, policy, skipped, true)
	opts := make([]SourceQualityOption, 0, len(probed))
	route, hasRoute := b.LastRoute(id)
	for _, p := range probed {
		opt := p.option
		opt.Active = hasRoute && route.SourceID == opt.SourceID && strings.EqualFold(route.Level, opt.Level)
		opts = append(opts, opt)
	}
	b.storeProbeCache(id, opts)
	return opts
}

func normalizeOfficialLevel(sourceID string, st *ncm.Stream, requestedLevel string, qqFallbackLevel string) string {
	if st != nil && strings.TrimSpace(st.Level) != "" {
		return strings.TrimSpace(st.Level)
	}
	if sourceID == lx.SourceQQ {
		if st != nil && strings.EqualFold(strings.TrimSpace(st.Type), "flac") {
			return "lossless"
		}
		if qqFallbackLevel != "" && qqFallbackLevel != "lossless" {
			return qqFallbackLevel
		}
		return "exhigh"
	}
	if requestedLevel != "" {
		return requestedLevel
	}
	return "exhigh"
}

func sourceOrderIndex(order []string) map[string]int {
	idx := make(map[string]int, len(order))
	for i, s := range order {
		if _, exists := idx[s]; !exists {
			idx[s] = i
		}
	}
	return idx
}

func compareOrderTie(aID, bID string, orderIdx map[string]int) int {
	aOrd, aOK := orderIdx[aID]
	bOrd, bOK := orderIdx[bID]
	switch {
	case aOK && bOK && aOrd != bOrd:
		return cmp.Compare(aOrd, bOrd)
	case aOK != bOK:
		if aOK {
			return -1
		}
		return 1
	default:
		return cmp.Compare(aID, bID)
	}
}

func compareProbedForTarget(target string, a, b probedStream, orderIdx map[string]int) int {
	tRank := QualityRank(target)
	if tRank == 0 {
		tRank = QualityRank("lossless")
	}
	aRank := QualityRank(a.option.Level)
	bRank := QualityRank(b.option.Level)

	if tRank >= 4 {
		if aRank != bRank {
			return cmp.Compare(bRank, aRank)
		}
		return compareOrderTie(a.option.SourceID, b.option.SourceID, orderIdx)
	}

	aMeets := aRank >= tRank
	bMeets := bRank >= tRank
	if aMeets != bMeets {
		if aMeets {
			return -1
		}
		return 1
	}
	if !aMeets {
		if aRank != bRank {
			return cmp.Compare(bRank, aRank)
		}
		return compareOrderTie(a.option.SourceID, b.option.SourceID, orderIdx)
	}
	aDist := aRank - tRank
	bDist := bRank - tRank
	if aDist != bDist {
		return cmp.Compare(aDist, bDist)
	}
	if aRank != bRank {
		return cmp.Compare(bRank, aRank)
	}
	return compareOrderTie(a.option.SourceID, b.option.SourceID, orderIdx)
}

func (b *Bridge) probeCrossSourceStreams(
	ctx context.Context,
	id int64,
	targetLevel string,
	policy SourcePolicy,
	skipped map[string]bool,
	includeOppositeOfficial bool,
) ([]probedStream, ncm.Track, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, qualityProbeTimeout)
	defer cancel()

	ownSrc := b.trackSource(id)
	order := lx.NormalizeSourceOrder(policy.Order, policy.LXSources)
	orderIdx := sourceOrderIndex(order)

	var (
		metaOnce     sync.Once
		cachedMeta   ncm.Track
		cachedFrom   music.Source
		metaOK       bool
	)
	resolveMeta := func() (ncm.Track, music.Source, bool) {
		metaOnce.Do(func() {
			cachedMeta, cachedFrom, metaOK = b.trackForFallback(probeCtx, id)
		})
		return cachedMeta, cachedFrom, metaOK
	}

	var (
		altOnce     sync.Once
		altLXSrc    music.Source
		altLXSongID string
		altLXOK     bool
	)
	resolveAltLX := func(baseSrc music.Source, meta ncm.Track) (music.Source, string, bool) {
		altOnce.Do(func() {
			if meta.Name != "" {
				if alt, found := b.FindAlternative(probeCtx, meta); found {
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

	var (
		mu      sync.Mutex
		results []probedStream
		ownErr  error
		wg      sync.WaitGroup
	)
	addResult := func(res probedStream) {
		mu.Lock()
		results = append(results, res)
		mu.Unlock()
	}

	probeOfficial := func(srcID string) {
		if skipped[srcID] {
			return
		}
		if srcID != string(ownSrc) && (!includeOppositeOfficial || b.providerOf(music.Source(srcID)) == nil) {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			var targetID int64
			if srcID == string(ownSrc) {
				targetID = id
			} else if peer, ok := b.MergedPeerFor(id, music.Source(srcID)); ok {
				targetID = peer
			} else {
				tr, _, ok := resolveMeta()
				if !ok {
					return
				}
				alt, found := b.FindAlternative(probeCtx, tr)
				if !found || b.trackSource(alt.ID) != music.Source(srcID) {
					return
				}
				targetID = alt.ID
			}
			st, err := b.streamDirect(probeCtx, targetID, targetLevel)
			if err != nil && srcID == lx.SourceNetease && QualityRank(targetLevel) > QualityRank("exhigh") && isFallbackEligible(err) {
				st, err = b.streamDirect(probeCtx, targetID, "exhigh")
			}
			if err != nil || st == nil || strings.TrimSpace(st.URL) == "" {
				if srcID == string(ownSrc) && err != nil {
					mu.Lock()
					ownErr = err
					mu.Unlock()
				}
				return
			}
			actualLevel := normalizeOfficialLevel(srcID, st, targetLevel, b.QQLevel())
			stCopy := *st
			if stCopy.Level == "" && srcID != lx.SourceQQ {
				stCopy.Level = actualLevel
			}
			if stCopy.Source == "" && srcID == lx.SourceQQ {
				stCopy.Source = lx.SourceQQ
			}
			addResult(probedStream{
				option: SourceQualityOption{
					SourceID:   srcID,
					SourceName: sourceDisplayName(music.Source(srcID)),
					Level:      actualLevel,
					Format:     stCopy.Type,
					URL:        stCopy.URL,
					Available:  true,
				},
				stream:       &stCopy,
				notifySource: music.Source(srcID),
			})
		}()
	}

	probeOfficial(lx.SourceNetease)
	probeOfficial(lx.SourceQQ)

	if policy.LXEnabled {
		for _, entry := range policy.LXSources {
			entry := entry
			cand, ok := b.eligibleLXCandidate(policy, entry, skipped)
			if !ok {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				tr, fromSrc, haveTrack := resolveMeta()
				src, songID, meta, ok := b.lxTrackIdentity(id, tr, fromSrc, haveTrack)
				if !ok {
					return
				}
				allowPrimary := entrySupports(policy, entry, src)
				altTarget := oppositeSource(src)
				allowAlt := altTarget != "" && entrySupports(policy, entry, altTarget)
				if !allowPrimary && !allowAlt {
					return
				}
				lxMeta := toLXMeta(meta)
				query := func(qCtx context.Context, s music.Source, sID string) (*lx.StreamResult, error) {
					r, _, err := lx.SelectBestStreamWithMeta(qCtx, []lx.Candidate{cand}, string(s), sID, targetLevel, lxMeta)
					return r, err
				}
				var (
					res   *lx.StreamResult
					lxErr error
				)
				switch {
				case allowPrimary && allowAlt:
					res, lxErr = raceLXPlatforms(probeCtx, src, songID, func() (music.Source, string, bool) {
						return resolveAltLX(src, meta)
					}, query)
				case allowPrimary:
					res, lxErr = query(probeCtx, src, songID)
				default:
					altSrc, altSongID, found := resolveAltLX(src, meta)
					if !found || !entrySupports(policy, entry, altSrc) {
						return
					}
					res, lxErr = query(probeCtx, altSrc, altSongID)
				}
				if lxErr != nil || res == nil || strings.TrimSpace(res.URL) == "" {
					b.recordLXFailure(entry.ID, lxErr)
					return
				}
				b.recordLXSuccess(entry.ID)
				name := entry.Name
				if name == "" {
					name = entry.ID
				}
				actualLevel := res.Level
				if actualLevel == "" {
					actualLevel = res.Quality
				}
				addResult(probedStream{
					option: SourceQualityOption{
						SourceID:   entry.ID,
						SourceName: name,
						Level:      actualLevel,
						Format:     res.Format,
						URL:        res.URL,
						Available:  true,
					},
					stream:       &ncm.Stream{URL: res.URL, Type: res.Format, Source: "lx", Level: actualLevel},
					notifySource: "lx",
				})
			}()
		}
	}

	wg.Wait()

	slices.SortStableFunc(results, func(a, b probedStream) int {
		if ar, br := QualityRank(a.option.Level), QualityRank(b.option.Level); ar != br {
			return cmp.Compare(br, ar)
		}
		return compareOrderTie(a.option.SourceID, b.option.SourceID, orderIdx)
	})

	meta, _, _ := resolveMeta()
	return results, meta, ownErr
}
