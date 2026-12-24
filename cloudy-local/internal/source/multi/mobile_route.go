package multi

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

// Android uses the same resolution budgets as internal/app/multi_media.go.
// Do not import the desktop UI or run its plugin host in the mobile binary.
const (
	mobileConcurrency   = 3
	mobileRaceBudget    = 8 * time.Second
	mobileStreamTimeout = 4 * time.Second
	mobileSearchTimeout = 3 * time.Second
	mobileSoloTimeout   = 10 * time.Second
	mobileCooldown      = 5 * time.Minute
)

type mobileResult struct {
	source string
	stream *ncm.Stream
	err    error
}

func (b *Bridge) MobileCooldownSeconds(id string) int {
	b.lxFailMu.Lock()
	defer b.lxFailMu.Unlock()
	return max(0, int(b.lxFails[id].openUntil.Sub(b.now()).Seconds()+0.999))
}

// Only completed playback attempts count. Background quality probes and
// candidates canceled by a winner never change the circuit.
func (b *Bridge) MobileFailure(id string, err error) {
	if id == "" || errors.Is(err, context.Canceled) || errors.Is(err, music.ErrNotSupported) {
		return
	}
	b.lxFailMu.Lock()
	defer b.lxFailMu.Unlock()
	if b.lxFails == nil {
		b.lxFails = make(map[string]lxCircuitState)
	}
	s := b.lxFails[id]
	now := b.now()
	if now.Before(s.openUntil) {
		return
	}
	if !s.openUntil.IsZero() {
		s = lxCircuitState{}
	}
	s.consecutive++
	if s.consecutive >= 2 {
		s.openUntil = now.Add(mobileCooldown)
	}
	b.lxFails[id] = s
}

// Launch in user order, admitting the next source only as a slot becomes free.
// The buffered channel lets late providers finish after cancellation.
func (b *Bridge) mobileRace(ctx context.Context, ids []string, want int, best mobileResult,
	resolve func(context.Context, string) mobileResult) mobileResult {
	race, cancel := context.WithTimeout(ctx, mobileRaceBudget)
	defer cancel()
	results := make(chan mobileResult, mobileConcurrency)
	running := 0
	for len(ids) > 0 || running > 0 {
		for running < mobileConcurrency && len(ids) > 0 && race.Err() == nil {
			sid := ids[0]
			ids = ids[1:]
			running++
			go func() {
				call, stop := context.WithTimeout(race, mobileStreamTimeout)
				defer stop()
				results <- resolve(call, sid)
			}()
		}
		select {
		case <-race.Done():
			return best
		case out := <-results:
			running--
			if race.Err() != nil {
				return best
			}
			if out.err != nil || out.stream == nil {
				b.MobileFailure(out.source, out.err)
				if best.err == nil && best.stream == nil {
					best.err = out.err
				}
				continue
			}
			b.recordLXSuccess(out.source)
			rank := QualityRank(out.stream.Level)
			if best.stream == nil || rank > QualityRank(best.stream.Level) {
				best = out
			}
			if rank >= want {
				return out
			}
		}
	}
	return best
}

func mobileLevel(level string) string {
	switch level {
	case "best", "master":
		return "jymaster"
	case "high", "320k":
		return "exhigh"
	case "128k":
		return "standard"
	case "192k":
		return "higher"
	case "sq", "flac":
		return "lossless"
	case "flac24bit":
		return "hires"
	}
	return level
}

// Map the preference onto the declared tiers of this specific platform.
func mobileLXLevel(ctx context.Context, entry lx.Entry, platform, target string) string {
	levels := lx.NewRefSource(entry).Levels(ctx, lx.PlatformTrack(platform, ""))
	var pick string
	want := QualityRank(target)
	for _, q := range levels {
		level := mobileLevel(q.ID)
		rank, prev := QualityRank(level), QualityRank(pick)
		if rank > 0 && (pick == "" || prev > want && rank < prev || rank <= want && rank > prev) {
			pick = level
		}
	}
	return cmp.Or(pick, target)
}

func (b *Bridge) InvalidateMobileRoutes() {
	b.ClearPinnedSource(0)
	b.ClearSkippedSources(0)
}

// Failover must skip the source actually used by Media3, even if a prefetch
// has subsequently changed LastRoute for the same track.
func (b *Bridge) SkipMobileSource(id int64, sid string) {
	b.mu.Lock()
	if b.skipTrackID != id || b.skipSources == nil {
		b.skipTrackID = id
		b.skipSources = make(map[string]bool)
	}
	b.skipSources[sid] = true
	b.mu.Unlock()
	b.ClearPinnedSource(id)
	b.clearProbeCache(id)
}

func (b *Bridge) MobileStream(ctx context.Context, id int64, level string, prefs map[string]string) (*ncm.Stream, error) {
	policy := b.getSourcePolicy()
	own := b.trackSource(id)
	primary := string(own)
	if level == "" {
		level = prefs[primary]
	}
	level = mobileLevel(cmp.Or(level, "exhigh"))
	pin, pinned := b.pinnedRouteFor(id)
	skipped := b.skippedSourcesFor(id)
	if pinned && !skipped[pin.sourceID] {
		primary = pin.sourceID
		level = mobileLevel(cmp.Or(pin.level, level))
	}
	entries := make(map[string]lx.Entry)
	for _, entry := range policy.LXSources {
		if cand, ok := b.eligibleLXCandidate(policy, entry, skipped); ok {
			entry.BaseURL = cand.BaseURL
			entries[entry.ID] = entry
		}
	}
	eligible := func(sid string) bool {
		if skipped[sid] || policy.Unavailable[sid] || b.isLXCircuitOpen(sid) {
			return false
		}
		if isOfficialSource(sid) {
			return b.providerOf(music.Source(sid)) != nil
		}
		_, ok := entries[sid]
		return ok
	}
	var others []string
	// When the original platform is disabled the first enabled entry is
	// still usable even if the user has turned off automatic retries.
	allowFallback := b.isFallbackEnabled() || len(skipped) > 0
	if allowFallback || !eligible(primary) {
		for _, sid := range lx.NormalizeSourceOrder(policy.Order, policy.LXSources) {
			if sid != primary && eligible(sid) {
				others = append(others, sid)
			}
		}
	}
	if !allowFallback && len(others) > 0 {
		primary = others[0]
		level = mobileLevel(cmp.Or(prefs[primary], level))
		others = nil
	}
	if !eligible(primary) && len(others) == 0 {
		b.ClearSkippedSources(id)
		return nil, errors.New("没有可用音源，请检查音源开关、登录状态或冷却时间")
	}

	// Reuse the merged ID or one bounded metadata search across all rivals.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	peer := sync.OnceValues(func() (int64, bool) {
		target := oppositeSource(own)
		if alt, ok := b.MergedPeerFor(id, target); ok {
			return alt, true
		}
		search, stop := context.WithTimeout(ctx, mobileSearchTimeout)
		defer stop()
		tr, _, ok := b.trackForFallback(search, id)
		if !ok || search.Err() != nil {
			return 0, false
		}
		alt, ok := b.FindAlternative(search, tr)
		return alt.ID, ok && b.trackSource(alt.ID) == target
	})
	resolve := func(call context.Context, sid string) mobileResult {
		q := level
		if sid != primary && prefs[sid] != "" {
			q = mobileLevel(prefs[sid])
		}
		start := time.Now()
		st, err := b.mobileCandidate(call, id, own, sid, q, entries[sid], peer)
		if call.Err() != nil {
			err = call.Err()
		}
		if st != nil && st.IsPreview {
			// A track-specific restriction is not a source outage.
			return mobileResult{source: sid, err: music.ErrNotSupported}
		}
		if err == nil && (st == nil || strings.TrimSpace(st.URL) == "") {
			err = ncm.ErrUnavailable
		}
		if err != nil {
			return mobileResult{source: sid, err: err}
		}
		b.RecordSourceLatency(sid, time.Since(start))
		return mobileResult{source: sid, stream: st}
	}
	var best mobileResult
	if eligible(primary) {
		timeout := mobileStreamTimeout
		if len(others) == 0 {
			timeout = mobileSoloTimeout
		}
		call, stop := context.WithTimeout(ctx, timeout)
		ch := make(chan mobileResult, 1)
		go func() { ch <- resolve(call, primary) }()
		select {
		case best = <-ch:
		case <-call.Done():
			best = mobileResult{source: primary, err: call.Err()}
		}
		stop()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if best.stream == nil {
			b.MobileFailure(primary, best.err)
		} else {
			b.recordLXSuccess(primary)
			if pinned || !policy.LXQualityBestMatch || QualityRank(best.stream.Level) >= QualityRank(level) {
				others = nil
			}
		}
	}
	if len(others) > 0 {
		best = b.mobileRace(ctx, others, QualityRank(level), best, resolve)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	st := best.stream
	if st == nil {
		b.ClearSkippedSources(id)
		if best.err != nil && !errors.Is(best.err, music.ErrNotSupported) {
			return nil, best.err
		}
		return nil, ncm.ErrUnavailable
	}
	name := sourceDisplayName(music.Source(best.source))
	if e, ok := entries[best.source]; ok {
		name = cmp.Or(e.Name, e.ID)
	}
	b.recordRoute(PlaybackRoute{TrackID: id, SourceID: best.source, SourceName: name, Level: st.Level, Format: st.Type, Alternate: best.source != string(own)})
	return st, nil
}

func (b *Bridge) mobileCandidate(ctx context.Context, id int64, own music.Source, sid, level string, e lx.Entry, peer func() (int64, bool)) (*ncm.Stream, error) {
	if isOfficialSource(sid) {
		if sid != string(own) {
			var ok bool
			id, ok = peer()
			if !ok {
				return nil, music.ErrNotSupported
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if sid == lx.SourceQQ {
			if QualityRank(level) >= QualityRank("lossless") {
				if st, err := b.SQStream(ctx, id); err == nil {
					return st, nil
				}
				level = "exhigh"
			}
			if level == "higher" {
				level = "standard"
			}
		}
		st, err := b.streamDirectLevel(ctx, id, level, true)
		if err != nil && ctx.Err() == nil && sid == lx.SourceNetease && QualityRank(level) > 3 && isFallbackEligible(err) {
			st, err = b.streamDirectLevel(ctx, id, "exhigh", true)
		}
		if st != nil {
			copy := *st
			st = &copy
			st.Level = normalizeOfficialLevel(sid, st, level, level)
		}
		return st, err
	}
	client := lx.New(lx.Config{Enabled: true, BaseURL: e.BaseURL, APIKey: e.APIKey, ScriptName: e.Name, Script: e.Script})
	platforms := lx.NewRefSource(e).AvailablePlatforms(ctx)
	if len(e.Platforms) > 0 {
		platforms = lx.NormalizePlatforms(e.Platforms)
	}
	if len(platforms) == 0 {
		return nil, music.ErrNotSupported
	}
	var last error
	for _, src := range []music.Source{own, oppositeSource(own)} {
		if !slices.Contains(platforms, string(src)) {
			continue
		}
		trackID := id
		if src != own {
			var ok bool
			trackID, ok = peer()
			if !ok {
				continue
			}
		}
		_, raw, meta, ok := b.lxTrackIdentity(trackID, ncm.Track{}, src, false)
		if !ok {
			continue
		}
		q := mobileLXLevel(ctx, e, string(src), level)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		res, err := client.StreamURLWithMeta(ctx, string(src), raw, q, toLXMeta(meta))
		if err == nil && res != nil {
			return &ncm.Stream{URL: res.URL, Type: res.Format, Level: mobileLevel(cmp.Or(res.Level, res.Quality, q)), Source: "lx"}, nil
		}
		last = err
	}
	if last == nil {
		last = music.ErrNotSupported
	}
	return nil, last
}
