package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/source/lx"
)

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

	mu        sync.RWMutex
	overrides map[music.Ref]sourceRouteOverride
	skipped   map[music.Ref][]string
	probes    map[music.Ref]*trackQualityProbe
}

var _ player.Media = (*fallbackMedia)(nil)

func (m *fallbackMedia) Lyrics(ctx context.Context, ref music.Ref) (*music.Lyrics, error) {
	return sources.Lyrics(ctx, ref)
}

func (m *fallbackMedia) Stream(ctx context.Context, ref music.Ref, quality string) (*music.Stream, error) {
	if ov, ok := m.getOverride(ref); ok && ov.sourceID != "" && ov.trackID != "" {
		if src, err := sources.Of(music.Ref{Source: ov.sourceID}); err == nil && src != nil {
			q := ov.rawLevel
			if q == "" {
				q = ov.level
			}
			if q == "" {
				q = quality
			}
			if st, err := src.Stream(ctx, ov.trackID, q); err == nil && st != nil && st.URL != "" {
				return st, nil
			}
		}
	}

	skip := m.skippedFor(ref)
	meta, hasMeta := m.trackMeta(ref)
	wantTier := normalizeQualityTier(quality)
	wantRank := tierRank(wantTier)

	var (
		bestStream *music.Stream
		bestRank   int
		primaryErr error
	)
	if !slices.Contains(skip, ref.Source) {
		st, err := sources.Stream(ctx, ref, quality)
		if err == nil && st != nil && st.URL != "" {
			preview := hasMeta && isLikelyPreviewStream(st, meta)
			gotRank := tierRank(actualTierFromStream(st, quality))
			if preview {
				gotRank = 0
			}
			if !preview && gotRank >= wantRank {
				return st, nil
			}
			if m.app == nil || !m.app.settings.CrossSourceFallback || !m.app.settings.LXQualityBestMatch {
				return st, nil
			}
			bestStream = st
			bestRank = gotRank
		} else {
			primaryErr = err
		}
	}
	if m.app == nil || !m.app.settings.CrossSourceFallback {
		if bestStream != nil {
			return bestStream, nil
		}
		if primaryErr != nil {
			return nil, primaryErr
		}
		return nil, music.ErrNoStream
	}
	if !hasMeta || strings.TrimSpace(meta.Name) == "" {
		if bestStream != nil {
			return bestStream, nil
		}
		if primaryErr != nil {
			return nil, primaryErr
		}
		return nil, music.ErrNoStream
	}
	q := buildFallbackQuery(meta)
	if q == "" {
		if bestStream != nil {
			return bestStream, nil
		}
		if primaryErr != nil {
			return nil, primaryErr
		}
		return nil, music.ErrNoStream
	}

	if opts := m.probeOptionsFor(ref); len(opts) > 0 {
		for _, opt := range opts {
			if ctx.Err() != nil {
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
			st2, err2 := src.Stream(ctx, opt.TrackID, reqQ)
			if err2 != nil || st2 == nil || st2.URL == "" {
				continue
			}
			preview2 := isLikelyPreviewStream(st2, meta)
			r2 := tierRank(actualTierFromStream(st2, reqQ))
			if preview2 {
				r2 = 0
			}
			if bestStream == nil || r2 > bestRank {
				bestStream = st2
				bestRank = r2
			}
			if !preview2 && bestRank >= wantRank {
				return bestStream, nil
			}
		}
	}

	resolver := &peerTrackResolver{ref: ref, song: meta, query: q}
	for _, src := range m.candidateSources(ref.Source) {
		if ctx.Err() != nil {
			break
		}
		sid := src.Info().ID
		if slices.Contains(skip, sid) {
			continue
		}
		sq := ""
		if m.app != nil && sid != music.NetEase {
			sq = m.app.qualityFor(sid)
		}
		reqQ := mapQualityForSource(src, quality, sq)
		if strings.HasPrefix(sid, "lx.") {
			if m.app == nil {
				continue
			}
			plats := m.app.lxEntryPlatforms(sid)
			if len(plats) == 0 {
				continue
			}
			targetID := resolver.resolveLX(ctx, plats)
			if targetID == "" {
				continue
			}
			st2, err2 := src.Stream(ctx, targetID, reqQ)
			if err2 != nil || st2 == nil || st2.URL == "" {
				continue
			}
			preview2 := isLikelyPreviewStream(st2, meta)
			r2 := tierRank(actualTierFromStream(st2, reqQ))
			if preview2 {
				r2 = 0
			}
			if bestStream == nil || r2 > bestRank {
				bestStream = st2
				bestRank = r2
			}
			if !preview2 && bestRank >= wantRank {
				return bestStream, nil
			}
		} else if src.Can("search") {
			sctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			res, err := src.Search(sctx, q, music.SearchTracks, 8, 0)
			cancel()
			if err != nil || res == nil || len(res.Tracks) == 0 {
				continue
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
			for _, cand := range matches[:min(2, len(matches))] {
				st2, err2 := src.Stream(ctx, cand.ID, reqQ)
				if err2 != nil || st2 == nil || st2.URL == "" {
					continue
				}
				preview2 := isLikelyPreviewStream(st2, meta)
				r2 := tierRank(actualTierFromStream(st2, reqQ))
				if preview2 {
					r2 = 0
				}
				if bestStream == nil || r2 > bestRank {
					bestStream = st2
					bestRank = r2
				}
				if !preview2 && bestRank >= wantRank {
					return bestStream, nil
				}
			}
		}
	}
	if bestStream != nil {
		return bestStream, nil
	}
	if primaryErr != nil {
		return nil, primaryErr
	}
	return nil, music.ErrNoStream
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
	return ref.Source
}

func (m *fallbackMedia) candidateSources(excludeID string) []music.Source {
	order := []string(nil)
	if m.app != nil {
		order = m.app.settings.SourceOrder
	}
	return fallbackCandidateSourcesOrdered(excludeID, order)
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

func mapQualityForSource(src music.Source, requestedTier, sourceDefault string) string {
	wantRank := tierRank(requestedTier)
	if src != nil {
		qs := src.Info().Qualities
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
	if st == nil || meta.Duration < 90_000 || st.Size <= 0 || st.BitRate <= 0 {
		return false
	}
	br := st.BitRate
	if br < 10_000 {
		br *= 1000
	}
	estSec := float64(st.Size*8) / float64(br)
	trackSec := float64(meta.Duration) / 1000.0
	return estSec > 0 && estSec <= 45 && estSec < trackSec*0.45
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

func (r *peerTrackResolver) resolveLX(ctx context.Context, plats []string) string {
	switch {
	case slices.Contains(plats, r.ref.Source):
		return r.ref.ID
	case slices.Contains(plats, "qq"):
		if id, ok := r.resolveQQ(ctx); ok {
			return id
		}
	case slices.Contains(plats, music.NetEase):
		if id, ok := r.resolveNE(ctx); ok {
			return id
		}
	}
	return ""
}

func (m *fallbackMedia) trackMeta(ref music.Ref) (music.Track, bool) {
	if m.app == nil || m.app.pl == nil {
		return music.Track{}, false
	}
	if cur := m.app.pl.Current(); cur != nil && cur.Ref() == ref {
		return *cur, true
	}
	for _, tr := range m.app.pl.Queue() {
		if tr.Ref() == ref {
			return tr, true
		}
	}
	return music.Track{}, false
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
	case "jymaster", "master":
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
		if len(wantArtists) > 0 {
			matchedArtist := false
			for _, car := range cand.Artists {
				cn := strings.ToLower(strings.TrimSpace(car.Name))
				if cn == "" {
					continue
				}
				for _, wn := range wantArtists {
					if cn == wn || strings.Contains(cn, wn) || strings.Contains(wn, cn) {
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
				score -= 20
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

func probeSourceTiers(ctx context.Context, src music.Source, trackID string) []sourceQualityOption {
	if src == nil || strings.TrimSpace(trackID) == "" || !src.Can("stream") {
		return nil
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
	var verifiedTier string
	achievedFormats := make(map[string]string)
	for _, spec := range specs {
		if ctx.Err() != nil {
			break
		}
		if tierRank(spec.tier) <= achievedRank {
			break
		}
		callCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		st, err := src.Stream(callCtx, trackID, spec.rawID)
		cancel()
		if err != nil || st == nil || strings.TrimSpace(st.URL) == "" {
			continue
		}
		actual := actualTierFromStream(st, spec.tier)
		if rank := tierRank(actual); rank > achievedRank {
			achievedRank = rank
			verifiedTier = actual
			achievedFormats[actual] = st.Type
		}
		// One verified stream confirms every declared tier at or below achievedRank.
		break
	}
	if achievedRank == 0 {
		return nil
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
		out = append(out, sourceQualityOption{
			SourceID:   info.ID,
			SourceName: name,
			TrackID:    trackID,
			Level:      spec.tier,
			RawLevel:   spec.rawID,
			Format:     fmtLabel,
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
	if p != nil && (p.probing || (p.done && time.Since(p.checkedAt) < 5*time.Minute)) {
		m.mu.Unlock()
		return
	}
	var prevOpts []sourceQualityOption
	if p != nil && len(p.options) > 0 {
		prevOpts = slices.Clone(p.options)
	}
	p = &trackQualityProbe{probing: true, options: prevOpts}
	m.probes[ref] = p
	m.mu.Unlock()

	primarySrc, primaryErr := sources.Of(ref)
	query := buildFallbackQuery(*tr)
	cands := m.candidateSources(ref.Source)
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
		ctx, cancel := context.WithTimeout(lx.WithSkipVerify(context.Background()), 8*time.Second)
		defer cancel()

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
				if _, exists := byKey[k]; !exists {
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
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
				fn()
			}()
		}

		if primaryErr == nil && primarySrc != nil && primarySrc.Can("stream") {
			runTask(func() {
				publishOpts(probeSourceTiers(ctx, primarySrc, ref.ID))
			})
		}

		for _, src := range cands {
			sid := src.Info().ID
			src := src
			if strings.HasPrefix(sid, "lx.") {
				plats := a.lxEntryPlatforms(sid)
				if len(plats) == 0 {
					continue
				}
				runTask(func() {
					if targetID := resolver.resolveLX(ctx, plats); targetID != "" {
						publishOpts(probeSourceTiers(ctx, src, targetID))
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
					publishOpts(probeSourceTiers(ctx, src, targetID))
				}
			})
		}

		wg.Wait()
		m.mu.Lock()
		if cur := m.probes[ref]; cur == p {
			snapshot := make([]sourceQualityOption, 0, len(byKey))
			mergeMu.Lock()
			for _, o := range byKey {
				snapshot = append(snapshot, o)
			}
			mergeMu.Unlock()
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
	m.setOverride(ref, sourceRouteOverride{
		sourceID: opt.SourceID,
		trackID:  opt.TrackID,
		level:    opt.Level,
		rawLevel: opt.RawLevel,
	})
	a.toast = fmt.Sprintf("已切换为「%s」(%s)", opt.SourceName, formatLevelBadge(opt.Level, opt.Format))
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
