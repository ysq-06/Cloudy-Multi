package multi

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

const (
	qualityProbeTimeout = 4 * time.Second
	qualityProbeTTL     = 2 * time.Minute
	sourceStallCooldown = 10 * time.Minute
	smartLatencyGap     = 150 * time.Millisecond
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
	full    bool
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
	latency      time.Duration
}

// RecordSourceLatency updates the runtime EMA response latency for sourceID.
func (b *Bridge) RecordSourceLatency(sourceID string, d time.Duration) {
	if sourceID == "" || d < 0 {
		return
	}
	if d < time.Millisecond {
		d = time.Millisecond
	}
	b.qoeMu.Lock()
	if b.sourceQoE == nil {
		b.sourceQoE = make(map[string]sourceQoE)
	}
	st := b.sourceQoE[sourceID]
	if st.emaLatency <= 0 {
		st.emaLatency = d
	} else {
		st.emaLatency = (7*st.emaLatency + 3*d) / 10
	}
	b.sourceQoE[sourceID] = st
	b.qoeMu.Unlock()
}

// RecordSourceStall records a playback buffering stall on sourceID, demoting
// it behind healthy sources for 10 minutes.
func (b *Bridge) RecordSourceStall(sourceID string) {
	if sourceID == "" {
		return
	}
	now := b.now()
	b.qoeMu.Lock()
	if b.sourceQoE == nil {
		b.sourceQoE = make(map[string]sourceQoE)
	}
	st := b.sourceQoE[sourceID]
	if !now.Before(st.demoteUntil) {
		st.stallCount = 1
	} else {
		st.stallCount++
	}
	st.demoteUntil = now.Add(sourceStallCooldown)
	b.sourceQoE[sourceID] = st
	b.qoeMu.Unlock()
}

func (b *Bridge) sourceStallLevel(sourceID string) int {
	if sourceID == "" {
		return 0
	}
	now := b.now()
	b.qoeMu.Lock()
	st, ok := b.sourceQoE[sourceID]
	b.qoeMu.Unlock()
	if !ok || !now.Before(st.demoteUntil) {
		return 0
	}
	return st.stallCount
}

func (b *Bridge) sourceLatency(sourceID string) time.Duration {
	if sourceID == "" {
		return 0
	}
	b.qoeMu.Lock()
	st := b.sourceQoE[sourceID]
	b.qoeMu.Unlock()
	return st.emaLatency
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
	b.storeProbeCacheFull(id, options, false)
}

func (b *Bridge) storeProbeCacheFull(id int64, options []SourceQualityOption, full bool) {
	b.probeMu.Lock()
	if b.probeCache == nil {
		b.probeCache = make(map[int64]cachedQualityProbe)
	}
	if !full {
		if existing, ok := b.probeCache[id]; ok && existing.full && !existing.at.IsZero() && b.now().Sub(existing.at) < qualityProbeTTL {
			b.probeMu.Unlock()
			return
		}
	}
	b.probeCache[id] = cachedQualityProbe{
		at:      b.now(),
		full:    full,
		options: slices.Clone(options),
	}
	b.probeMu.Unlock()
}

// HasFullTrackQualityProbe reports whether track id already has a fresh
// full multi-tier probe result in cache.
func (b *Bridge) HasFullTrackQualityProbe(id int64) bool {
	b.probeMu.RLock()
	entry, ok := b.probeCache[id]
	b.probeMu.RUnlock()
	return ok && entry.full && !entry.at.IsZero() && b.now().Sub(entry.at) < qualityProbeTTL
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
	b.storeProbeCacheFull(id, opts, false)
	return opts
}

type streamProbeMode struct {
	recordLXFailures bool
	sem              chan struct{}
	fastEarlyReturn  bool
	directSingleTier bool
	officialOnly     bool
	onOption         func(SourceQualityOption)
	resolveMetaFn    func() (ncm.Track, music.Source, bool)
	resolveAltLXFn   func(music.Source, ncm.Track) (music.Source, string, bool)
	resolvePeerIDFn  func(string) (int64, bool)
}

// ProbeAllTrackQualities probes available sources across all canonical
// quality tiers (jymaster, hires, lossless, exhigh, higher, standard) with
// shared metadata, direct single-tier queries, and bounded concurrency so
// background probing never starves active audio playback.
func (b *Bridge) ProbeAllTrackQualities(ctx context.Context, id int64) []SourceQualityOption {
	return b.ProbeAllTrackQualitiesStream(ctx, id, nil)
}

// ProbeAllTrackQualitiesStream incrementally probes available sources across
// distinct canonical quality tiers using fast URL/header probing (skipping
// redundant audio CDN byte probes) and invokes onProgress as each option is
// discovered so open quality menus update immediately.
func (b *Bridge) ProbeAllTrackQualitiesStream(ctx context.Context, id int64, onProgress func()) []SourceQualityOption {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(lx.WithSkipVerify(ctx), 10*time.Second)
	defer cancel()

	policy := b.getSourcePolicy()
	skipped := b.skippedSourcesFor(id)
	order := lx.NormalizeSourceOrder(policy.Order, policy.LXSources)
	orderIdx := sourceOrderIndex(order)

	var (
		metaOnce   sync.Once
		cachedMeta ncm.Track
		cachedFrom music.Source
		metaOK     bool
	)
	sharedResolveMeta := func() (ncm.Track, music.Source, bool) {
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
	sharedResolveAlt := func(baseSrc music.Source, meta ncm.Track) (music.Source, string, bool) {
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
		peerOnce   sync.Once
		peerAltID  int64
		peerAltSrc music.Source
		peerAltOK  bool
	)
	sharedResolvePeerID := func(srcID string) (int64, bool) {
		if peer, ok := b.MergedPeerFor(id, music.Source(srcID)); ok {
			return peer, true
		}
		peerOnce.Do(func() {
			tr, _, ok := sharedResolveMeta()
			if !ok {
				return
			}
			if alt, found := b.FindAlternative(probeCtx, tr); found {
				peerAltID = alt.ID
				peerAltSrc = b.trackSource(alt.ID)
				peerAltOK = true
			}
		})
		if peerAltOK && peerAltSrc == music.Source(srcID) {
			return peerAltID, true
		}
		return 0, false
	}

	type optKey struct {
		sourceID string
		rank     int
	}
	var mergeMu sync.Mutex
	byKey := make(map[optKey]SourceQualityOption)
	if existing, ok := b.CachedTrackQualities(id); ok {
		for _, opt := range existing {
			if !opt.Available {
				continue
			}
			k := optKey{sourceID: opt.SourceID, rank: QualityRank(opt.Level)}
			byKey[k] = opt
		}
	}
	buildSortedLocked := func() []SourceQualityOption {
		opts := make([]SourceQualityOption, 0, len(byKey))
		route, hasRoute := b.LastRoute(id)
		for _, opt := range byKey {
			opt.Active = hasRoute && route.SourceID == opt.SourceID && strings.EqualFold(route.Level, opt.Level)
			opts = append(opts, opt)
		}
		slices.SortStableFunc(opts, func(a, bOpt SourceQualityOption) int {
			if ar, br := QualityRank(a.Level), QualityRank(bOpt.Level); ar != br {
				return cmp.Compare(br, ar)
			}
			return b.compareSmartTie(a.SourceID, bOpt.SourceID, b.sourceLatency(a.SourceID), b.sourceLatency(bOpt.SourceID), orderIdx)
		})
		return opts
	}

	onOpt := func(opt SourceQualityOption) {
		if !opt.Available || ctx.Err() != nil {
			return
		}
		k := optKey{sourceID: opt.SourceID, rank: QualityRank(opt.Level)}
		mergeMu.Lock()
		if _, exists := byKey[k]; exists {
			mergeMu.Unlock()
			return
		}
		byKey[k] = opt
		snapshot := buildSortedLocked()
		b.storeProbeCacheFull(id, snapshot, false)
		mergeMu.Unlock()

		if onProgress != nil {
			onProgress()
		}
	}

	tiers := []string{"jymaster", "hires", "lossless", "exhigh", "higher", "standard"}
	sem := make(chan struct{}, mobileConcurrency)
	var wg sync.WaitGroup
	launchTier := func(tier string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.probeCrossSourceStreamsWithOpts(probeCtx, id, tier, policy, skipped, true, streamProbeMode{
				recordLXFailures: false,
				sem:              sem,
				directSingleTier: true,
				officialOnly:     false,
				onOption:         onOpt,
				resolveMetaFn:    sharedResolveMeta,
				resolveAltLXFn:   sharedResolveAlt,
				resolvePeerIDFn:  sharedResolvePeerID,
			})
		}()
	}
	for _, tier := range tiers {
		launchTier(tier)
	}

	wg.Wait()

	mergeMu.Lock()
	opts := buildSortedLocked()
	mergeMu.Unlock()
	if ctx.Err() == nil {
		b.storeProbeCacheFull(id, opts, true)
		if onProgress != nil {
			onProgress()
		}
	}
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

func isOfficialSource(id string) bool {
	return id == lx.SourceNetease || id == lx.SourceQQ
}

func (b *Bridge) compareSmartTie(aID, bID string, aLat, bLat time.Duration, orderIdx map[string]int) int {
	aStall, bStall := b.sourceStallLevel(aID), b.sourceStallLevel(bID)
	if aStall != bStall {
		return cmp.Compare(aStall, bStall)
	}
	if aStall == 0 {
		aOff, bOff := isOfficialSource(aID), isOfficialSource(bID)
		if aOff != bOff {
			if aOff {
				return -1
			}
			return 1
		}
	}
	aEff, bEff := b.sourceLatency(aID), b.sourceLatency(bID)
	if aEff <= 0 {
		aEff = aLat
	}
	if bEff <= 0 {
		bEff = bLat
	}
	if aEff > 0 && bEff > 0 {
		diff := aEff - bEff
		if diff < 0 {
			diff = -diff
		}
		if diff > smartLatencyGap {
			return cmp.Compare(aEff, bEff)
		}
	}
	return compareOrderTie(aID, bID, orderIdx)
}

func (b *Bridge) compareProbedForTarget(target string, a, bStream probedStream, orderIdx map[string]int) int {
	tRank := QualityRank(target)
	if tRank == 0 {
		tRank = QualityRank("lossless")
	}
	aRank := QualityRank(a.option.Level)
	bRank := QualityRank(bStream.option.Level)

	if tRank >= 4 {
		if aRank != bRank {
			return cmp.Compare(bRank, aRank)
		}
		return b.compareSmartTie(a.option.SourceID, bStream.option.SourceID, a.latency, bStream.latency, orderIdx)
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
		return b.compareSmartTie(a.option.SourceID, bStream.option.SourceID, a.latency, bStream.latency, orderIdx)
	}
	aDist := aRank - tRank
	bDist := bRank - tRank
	if aDist != bDist {
		return cmp.Compare(aDist, bDist)
	}
	if aRank != bRank {
		return cmp.Compare(bRank, aRank)
	}
	return b.compareSmartTie(a.option.SourceID, bStream.option.SourceID, a.latency, bStream.latency, orderIdx)
}

func (b *Bridge) probeCrossSourceStreams(
	ctx context.Context,
	id int64,
	targetLevel string,
	policy SourcePolicy,
	skipped map[string]bool,
	includeOppositeOfficial bool,
) ([]probedStream, ncm.Track, error) {
	return b.probeCrossSourceStreamsWithOpts(ctx, id, targetLevel, policy, skipped, includeOppositeOfficial, streamProbeMode{recordLXFailures: true})
}

func (b *Bridge) probeCrossSourceFast(
	ctx context.Context,
	id int64,
	targetLevel string,
	policy SourcePolicy,
	skipped map[string]bool,
	includeOppositeOfficial bool,
) ([]probedStream, ncm.Track, error) {
	return b.probeCrossSourceStreamsWithOpts(ctx, id, targetLevel, policy, skipped, includeOppositeOfficial, streamProbeMode{
		recordLXFailures: true,
		fastEarlyReturn:  true,
	})
}

func (b *Bridge) probeCrossSourceStreamsWithOpts(
	ctx context.Context,
	id int64,
	targetLevel string,
	policy SourcePolicy,
	skipped map[string]bool,
	includeOppositeOfficial bool,
	mode streamProbeMode,
) ([]probedStream, ncm.Track, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx := ctx
	var cancel context.CancelFunc = func() {}
	if !mode.directSingleTier {
		probeCtx, cancel = context.WithTimeout(ctx, qualityProbeTimeout)
	}
	defer cancel()

	ownSrc := b.trackSource(id)
	order := lx.NormalizeSourceOrder(policy.Order, policy.LXSources)
	orderIdx := sourceOrderIndex(order)

	var (
		metaOnce   sync.Once
		cachedMeta ncm.Track
		cachedFrom music.Source
		metaOK     bool
	)
	resolveMeta := mode.resolveMetaFn
	if resolveMeta == nil {
		resolveMeta = func() (ncm.Track, music.Source, bool) {
			metaOnce.Do(func() {
				cachedMeta, cachedFrom, metaOK = b.trackForFallback(probeCtx, id)
			})
			return cachedMeta, cachedFrom, metaOK
		}
	}

	var (
		altOnce     sync.Once
		altLXSrc    music.Source
		altLXSongID string
		altLXOK     bool
	)
	resolveAltLX := mode.resolveAltLXFn
	if resolveAltLX == nil {
		resolveAltLX = func(baseSrc music.Source, meta ncm.Track) (music.Source, string, bool) {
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
	}

	var (
		mu      sync.Mutex
		results []probedStream
		ownErr  error
		wg      sync.WaitGroup
		resCh   chan probedStream
	)
	if mode.fastEarlyReturn {
		resCh = make(chan probedStream, len(policy.LXSources)+4)
	}
	addResult := func(res probedStream) {
		if mode.onOption != nil && res.option.Available {
			mode.onOption(res.option)
		}
		if resCh != nil {
			resCh <- res
			return
		}
		mu.Lock()
		results = append(results, res)
		mu.Unlock()
	}

	sem := mode.sem
	probeOfficial := func(srcID string) {
		if mode.directSingleTier && srcID == lx.SourceQQ && targetLevel != "standard" && targetLevel != "exhigh" && targetLevel != "lossless" {
			return
		}
		if skipped[srcID] || policy.Unavailable[srcID] || b.isLXCircuitOpen(srcID) {
			return
		}
		if srcID != string(ownSrc) && (!includeOppositeOfficial || b.providerOf(music.Source(srcID)) == nil) {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if sem != nil {
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-probeCtx.Done():
					return
				}
			}
			callCtx := probeCtx
			var callCancel context.CancelFunc = func() {}
			if mode.directSingleTier {
				callCtx, callCancel = context.WithTimeout(probeCtx, 2500*time.Millisecond)
			}
			defer callCancel()
			var targetID int64
			if srcID == string(ownSrc) {
				targetID = id
			} else if mode.resolvePeerIDFn != nil {
				peer, ok := mode.resolvePeerIDFn(srcID)
				if !ok {
					return
				}
				targetID = peer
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
			callStart := time.Now()
			var (
				st  *ncm.Stream
				err error
			)
			if srcID == lx.SourceQQ && (targetLevel == "lossless" || targetLevel == "sq") {
				st, err = b.SQStream(callCtx, targetID)
				if err != nil && !mode.directSingleTier {
					st, err = b.streamDirect(callCtx, targetID, targetLevel)
				}
			} else {
				st, err = b.streamDirectLevel(callCtx, targetID, targetLevel, mode.directSingleTier)
			}
			if !mode.directSingleTier && err != nil && srcID == lx.SourceNetease && QualityRank(targetLevel) > QualityRank("exhigh") && isFallbackEligible(err) {
				st, err = b.streamDirect(callCtx, targetID, "exhigh")
			}
			if err != nil || st == nil || st.IsPreview || strings.TrimSpace(st.URL) == "" {
				if srcID == string(ownSrc) && err != nil {
					mu.Lock()
					ownErr = err
					mu.Unlock()
				}
				return
			}
			elapsed := time.Since(callStart)
			b.RecordSourceLatency(srcID, elapsed)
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
				latency:      elapsed,
			})
		}()
	}

	probeOfficial(lx.SourceNetease)
	if !mode.officialOnly {
		probeOfficial(lx.SourceQQ)
	}

	if policy.LXEnabled && !mode.officialOnly {
		type eligibleEntry struct {
			entry      lx.Entry
			cand       lx.Candidate
			classified bool
		}
		var eligibleLX []eligibleEntry
		for _, entry := range policy.LXSources {
			cand, ok := b.eligibleLXCandidate(policy, entry, skipped)
			if !ok {
				continue
			}
			eligibleLX = append(eligibleLX, eligibleEntry{
				entry:      entry,
				cand:       cand,
				classified: len(entryPlatforms(policy, entry)) > 0,
			})
		}
		slices.SortStableFunc(eligibleLX, func(a, b eligibleEntry) int {
			if a.classified != b.classified {
				if a.classified {
					return -1
				}
				return 1
			}
			return compareOrderTie(a.entry.ID, b.entry.ID, orderIdx)
		})
		hasClassifiedLX := len(eligibleLX) > 0 && eligibleLX[0].classified
		for _, item := range eligibleLX {
			if hasClassifiedLX && !item.classified && (mode.fastEarlyReturn || mode.directSingleTier) {
				continue
			}
			entry := item.entry
			cand := item.cand
			wg.Add(1)
			go func() {
				defer wg.Done()
				// Resolve track identity and (when needed) cross-platform alt ID
				// before acquiring sem and before starting the per-source timeout,
				// so cross-source search latency never starves LX source requests.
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
				var (
					altSrc    music.Source
					altSongID string
					altFound  bool
				)
				if !allowPrimary && allowAlt {
					altSrc, altSongID, altFound = resolveAltLX(src, meta)
					if !altFound || !entrySupports(policy, entry, altSrc) {
						return
					}
				}
				if sem != nil {
					select {
					case sem <- struct{}{}:
						defer func() { <-sem }()
					case <-probeCtx.Done():
						return
					}
				}
				callCtx := probeCtx
				var callCancel context.CancelFunc = func() {}
				if mode.directSingleTier {
					// Tiered timeout: lossless/Hi-Res endpoints and large scripts
					// need more headroom than lossy 320k/128k endpoints.
					perCallTimeout := 3000 * time.Millisecond
					if QualityRank(targetLevel) >= QualityRank("lossless") {
						perCallTimeout = 4500 * time.Millisecond
					}
					callCtx, callCancel = context.WithTimeout(probeCtx, perCallTimeout)
				}
				defer callCancel()
				lxMeta := toLXMeta(meta)
				query := func(qCtx context.Context, s music.Source, sID string) (*lx.StreamResult, error) {
					if mode.directSingleTier {
						if mobileLXLevel(qCtx, entry, string(s), targetLevel) != targetLevel {
							return nil, music.ErrNotSupported
						}
						return lx.New(lx.Config{
							Enabled:    true,
							BaseURL:    cand.BaseURL,
							APIKey:     cand.APIKey,
							ScriptName: cand.Name,
							Script:     cand.Script,
						}).StreamURLWithMeta(qCtx, string(s), sID, targetLevel, lxMeta)
					}
					r, _, err := lx.SelectBestStreamWithMeta(qCtx, []lx.Candidate{cand}, string(s), sID, targetLevel, lxMeta)
					return r, err
				}
				var (
					res   *lx.StreamResult
					lxErr error
				)
				callStart := time.Now()
				switch {
				case allowPrimary && allowAlt:
					res, lxErr = raceLXPlatforms(callCtx, src, songID, func() (music.Source, string, bool) {
						return resolveAltLX(src, meta)
					}, query)
				case allowPrimary:
					res, lxErr = query(callCtx, src, songID)
				default:
					res, lxErr = query(callCtx, altSrc, altSongID)
				}
				if lxErr != nil || res == nil || strings.TrimSpace(res.URL) == "" {
					if mode.recordLXFailures {
						b.recordLXFailure(entry.ID, lxErr)
					}
					return
				}
				elapsed := time.Since(callStart)
				b.RecordSourceLatency(entry.ID, elapsed)
				if mode.recordLXFailures {
					b.recordLXSuccess(entry.ID)
				}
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
					latency:      elapsed,
				})
			}()
		}
	}

	if mode.fastEarlyReturn {
		go func() {
			wg.Wait()
			close(resCh)
		}()
		tRank := QualityRank(targetLevel)
		if tRank == 0 {
			tRank = QualityRank("lossless")
		}
		var graceTimer *time.Timer
		var graceCh <-chan time.Time
		bestMeetOrd := math.MaxInt
	collectLoop:
		for {
			select {
			case res, ok := <-resCh:
				if !ok {
					break collectLoop
				}
				results = append(results, res)
				if QualityRank(res.option.Level) >= tRank {
					ord := math.MaxInt
					if o, exists := orderIdx[res.option.SourceID]; exists {
						ord = o
					}
					if ord < bestMeetOrd {
						bestMeetOrd = ord
					}
					if graceTimer == nil {
						graceTimer = time.NewTimer(250 * time.Millisecond)
						graceCh = graceTimer.C
					}
				}
			case <-graceCh:
				cancel()
				break collectLoop
			case <-probeCtx.Done():
				break collectLoop
			}
		}
		if graceTimer != nil {
			graceTimer.Stop()
		}
	} else {
		wg.Wait()
	}

	slices.SortStableFunc(results, func(a, b probedStream) int {
		if ar, br := QualityRank(a.option.Level), QualityRank(b.option.Level); ar != br {
			return cmp.Compare(br, ar)
		}
		return compareOrderTie(a.option.SourceID, b.option.SourceID, orderIdx)
	})

	meta, _, _ := resolveMeta()
	return results, meta, ownErr
}
