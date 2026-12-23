package lx

import (
	"context"
	"errors"
	"github.com/dop251/goja"
	refmusic "netease-music-mygo/internal/music"
	"strconv"
	"strings"
	"time"
)

// Immutable after publication. Never retain JS values outside their VM.
type capabilities struct{ platforms map[string]map[string]string }

var platformCodes = []struct{ id, code string }{{"netease", "wy"}, {"qq", "tx"}, {"kugou", "kg"}, {"kuwo", "kw"}, {"migu", "mg"}}
var lxTiers = []struct{ level, label, code string }{
	{"standard", "标准", "128k"}, {"higher", "较高", "192k"}, {"high", "极高 320k", "320k"}, {"lossless", "无损 FLAC", "flac"}, {"hires", "Hi-Res", "flac24bit"}, {"jymaster", "母带", "master"},
}

func canonicalQuality(q string) string {
	switch strings.ToLower(strings.TrimSpace(q)) {
	case "standard", "128k", "128":
		return "128k"
	case "higher", "192k", "192":
		return "192k"
	case "high", "exhigh", "320k", "320":
		return "320k"
	case "lossless", "flac", "sq":
		return "flac"
	case "hires", "flac24bit", "hr":
		return "flac24bit"
	case "master", "jymaster":
		return "master"
	}
	return ""
}

func scriptList(v goja.Value) ([]string, bool) {
	a, ok := v.(*goja.Object)
	if !ok || a.ClassName() != "Array" {
		return nil, false
	}
	n := min(int64(32), a.Get("length").ToInteger())
	var out []string
	for i := int64(0); i < n; i++ {
		if x, ok := a.Get(strconv.FormatInt(i, 10)).(goja.String); ok && x.Length() <= 32 {
			out = append(out, x.String())
		}
	}
	return out, true
}

func parseCapabilities(v goja.Value) *capabilities {
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil
	}
	caps := &capabilities{platforms: map[string]map[string]string{}}
	if status := obj.Get("status"); status != nil && !status.ToBoolean() {
		return caps
	}
	sources, ok := obj.Get("sources").(*goja.Object)
	if !ok {
		return nil
	}
	for _, p := range platformCodes {
		item, ok := sources.Get(p.code).(*goja.Object)
		if !ok {
			continue
		}
		if actions, ok := scriptList(item.Get("actions")); ok {
			supported := false
			for _, a := range actions {
				if a == "musicUrl" {
					supported = true
				}
			}
			if !supported {
				continue
			}
		}
		qs, ok := scriptList(item.Get("qualitys"))
		if !ok {
			qs, ok = scriptList(item.Get("qualities"))
		}
		if !ok {
			caps.platforms[p.code] = nil
			continue
		}
		levels := map[string]string{}
		for _, q := range qs {
			if code := canonicalQuality(q); code != "" && (levels[code] == "" || code == q) {
				levels[code] = q
			}
		}
		if len(levels) > 0 {
			caps.platforms[p.code] = levels
		}
	}
	return caps
}

func (c *capabilities) wire(platform, q string) (string, error) {
	if c == nil {
		if q == "master" {
			return "flac24bit", nil
		}
		return q, nil
	}
	levels, ok := c.platforms[platform]
	if !ok {
		return "", errors.New("此脚本不支持该平台播放")
	}
	if levels == nil {
		return q, nil
	}
	if wire := levels[canonicalQuality(q)]; wire != "" {
		return wire, nil
	}
	return "", errors.New("此脚本未声明该档音质")
}

func (r *RefSource) capabilities(ctx context.Context) (*capabilities, error) {
	script := strings.TrimSpace(r.entry.Script)
	if script == "" {
		return nil, nil
	}
	if !r.entry.Enabled {
		return nil, refmusic.ErrNoSource
	}
	w := getOrStartScriptWorker(r.entry.Name, script)
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-w.ready:
		caps := w.caps.Load()
		r.known.Store(caps)
		return caps, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, context.DeadlineExceeded
	case <-w.stopCh:
		return nil, errors.New("洛雪脚本初始化失败")
	}
}

// AvailablePlatforms is called on a playback/probe worker, never while rendering UI.
func (r *RefSource) AvailablePlatforms(ctx context.Context) []string {
	c, err := r.capabilities(ctx)
	if err != nil {
		return nil
	}
	if c == nil {
		if ps := NormalizePlatforms(r.entry.Platforms); len(ps) > 0 {
			return ps
		}
		return []string{SourceNetease, SourceQQ}
	}
	var ps []string
	for _, p := range platformCodes {
		if _, ok := c.platforms[p.code]; ok {
			ps = append(ps, p.id)
		}
	}
	return ps
}

// Preserve the platform with the track ID across probes, cached routes and retries.
func PlatformTrack(platform, id string) string { return "lx:" + platform + ":" + id }
func splitPlatformTrack(id string) (string, string) {
	if tail, ok := strings.CutPrefix(id, "lx:"); ok {
		if p, raw, ok := strings.Cut(tail, ":"); ok {
			return p, raw
		}
	}
	return "", id
}
func (r *RefSource) Levels(ctx context.Context, id string) []refmusic.Quality {
	c, err := r.capabilities(ctx)
	if err != nil {
		return nil
	}
	if c == nil {
		return r.Info().Qualities
	}
	return c.levels(id)
}
func (c *capabilities) levels(id string) []refmusic.Quality {
	p, _ := splitPlatformTrack(id)
	code, _ := mapSource(p)
	var out []refmusic.Quality
	for _, tier := range lxTiers {
		for src, qs := range c.platforms {
			if code != "" && src != code {
				continue
			}
			if qs == nil && (tier.code == "master" || tier.code == "192k") {
				continue
			}
			if qs == nil || qs[tier.code] != "" {
				out = append(out, refmusic.Quality{ID: tier.level, Label: tier.label})
				break
			}
		}
	}
	return out
}

type trackMetaKey struct{}

func WithTrackMeta(ctx context.Context, meta TrackMeta) context.Context {
	return context.WithValue(ctx, trackMetaKey{}, meta)
}

// TierStats holds session-local observations, without song IDs or stream addresses.
type TierStats struct {
	Attempts, Matched uint64
	LastLatency       time.Duration
}

func (r *RefSource) recordTier(platform, quality string, latency time.Duration, matched bool) {
	key := platform + "/" + mapQuality(quality)
	r.statsMu.Lock()
	defer r.statsMu.Unlock()
	if r.stats == nil {
		r.stats = make(map[string]TierStats)
	}
	stat := r.stats[key]
	stat.Attempts++
	if matched {
		stat.Matched++
	}
	stat.LastLatency = latency
	r.stats[key] = stat
}
func (r *RefSource) TierStats(platform, quality string) TierStats {
	r.statsMu.Lock()
	defer r.statsMu.Unlock()
	return r.stats[platform+"/"+mapQuality(quality)]
}
