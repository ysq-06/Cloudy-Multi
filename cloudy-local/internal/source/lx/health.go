package lx

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// HealthResult summarizes a single connectivity probe of an LX source entry.
type HealthResult struct {
	OK          bool
	Latency     time.Duration
	Label       string
	ResolvedURL string
	Platforms   []string
	Err         string
}

// CheckHealth probes entry's configured URL and returns its connectivity status.
func CheckHealth(ctx context.Context, entry Entry) HealthResult {
	return CheckHealthWithMirrors(ctx, entry, "")
}

func formatHealthLabel(platforms []string, latency time.Duration, mirror bool) string {
	ms := max(int64(1), latency.Milliseconds())
	norm := NormalizePlatforms(platforms)
	var scope string
	switch len(norm) {
	case 2:
		scope = "网易/QQ"
	case 1:
		if norm[0] == SourceNetease {
			scope = "网易"
		} else {
			scope = "QQ"
		}
	}
	if scope != "" && mirror {
		return fmt.Sprintf("畅通(%s·加速) %dms", scope, ms)
	}
	if scope != "" {
		return fmt.Sprintf("畅通(%s) %dms", scope, ms)
	}
	if mirror {
		return fmt.Sprintf("畅通(加速) %dms", ms)
	}
	return fmt.Sprintf("畅通 %dms", ms)
}

func probeBothPlatforms(ctx context.Context, cfg Config, quality string, timeout time.Duration, mirror bool) HealthResult {
	probeCtx, cancel := context.WithTimeout(WithBypassVerifyCache(ctx), timeout)
	defer cancel()

	meta := TrackMeta{Name: "晴天", Artist: "周杰伦", Album: "叶惠美", DurationMs: 269_000}
	targets := []struct {
		src string
		id  string
	}{
		{SourceNetease, "186016"},
		{SourceQQ, "0039MnYb0qxYhV"},
	}
	type probeRes struct {
		src     string
		latency time.Duration
		ok      bool
		err     error
	}
	ch := make(chan probeRes, len(targets))
	overallStart := time.Now()
	for _, tg := range targets {
		tg := tg
		go func() {
			start := time.Now()
			target := quality
			if cfg.Script != "" {
				bridge := NewRefSource(Entry{Enabled: true, Script: cfg.Script, Name: cfg.ScriptName})
				levels := bridge.Levels(probeCtx, PlatformTrack(tg.src, tg.id))
				if len(levels) > 0 {
					target = levels[0].ID
					for _, q := range levels {
						if mapQuality(q.ID) == mapQuality(quality) {
							target = q.ID
							break
						}
					}
				}
			}
			res, err := New(cfg).StreamURLWithMeta(probeCtx, tg.src, tg.id, target, meta)
			ch <- probeRes{
				src:     tg.src,
				latency: time.Since(start),
				ok:      err == nil && res != nil && res.URL != "",
				err:     err,
			}
		}()
	}

	var (
		rawPlatforms []string
		minLatency   time.Duration
		lastErr      string
	)
	for range targets {
		r := <-ch
		if r.ok {
			rawPlatforms = append(rawPlatforms, r.src)
			if minLatency == 0 || r.latency < minLatency {
				minLatency = r.latency
			}
			continue
		}
		if r.err != nil {
			lastErr = r.err.Error()
		}
	}
	platforms := NormalizePlatforms(rawPlatforms)
	if len(platforms) > 0 {
		return HealthResult{
			OK:        true,
			Latency:   minLatency,
			Label:     formatHealthLabel(platforms, minLatency, mirror),
			Platforms: platforms,
		}
	}
	if lastErr == "" {
		lastErr = "无返回地址"
	}
	return HealthResult{
		OK:      false,
		Latency: time.Since(overallStart),
		Label:   "不可用",
		Err:     lastErr,
	}
}

// CheckHealthWithMirrors probes entry's default URL first; if unreachable and
// entry.BaseURL points to a GitHub/proxy URL, it tries customMirror and
// DefaultMirrors in order, returning the first working route or marking the
// entry unavailable. Also detects NetEase / QQ platform support for auto-classification.
func CheckHealthWithMirrors(ctx context.Context, entry Entry, customMirror string) HealthResult {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(entry.Script) != "" {
		return probeBothPlatforms(ctx, Config{
			Enabled:    true,
			ScriptName: entry.Name,
			Script:     entry.Script,
		}, "exhigh", 10*time.Second, false)
	}
	candidates := CandidateImportURLs(entry.BaseURL, customMirror)
	if len(candidates) == 0 {
		return HealthResult{OK: false, Label: "不可用", Err: "未配置有效地址"}
	}

	var lastErr string
	var totalElapsed time.Duration
	for i, cand := range candidates {
		if ctx.Err() != nil {
			return HealthResult{OK: false, Latency: totalElapsed, Label: "不可用", Err: ctx.Err().Error()}
		}
		res := probeBothPlatforms(ctx, Config{
			Enabled:    true,
			BaseURL:    cand,
			APIKey:     entry.APIKey,
			ScriptName: entry.Name,
		}, "standard", 6*time.Second, i > 0)
		totalElapsed += res.Latency
		if res.OK {
			res.ResolvedURL = cand
			return res
		}
		if res.Err != "" {
			lastErr = res.Err
		} else {
			lastErr = "无返回地址"
		}
	}
	return HealthResult{
		OK:      false,
		Latency: totalElapsed,
		Label:   "不可用",
		Err:     lastErr,
	}
}
