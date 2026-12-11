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
	Err         string
}

// CheckHealth probes entry's configured URL and returns its connectivity status.
func CheckHealth(ctx context.Context, entry Entry) HealthResult {
	return CheckHealthWithMirrors(ctx, entry, "")
}

// CheckHealthWithMirrors probes entry's default URL first; if unreachable and
// entry.BaseURL points to a GitHub/proxy URL, it tries customMirror and
// DefaultMirrors in order, returning the first working route or marking the
// entry unavailable.
func CheckHealthWithMirrors(ctx context.Context, entry Entry, customMirror string) HealthResult {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(entry.Script) != "" {
		probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		start := time.Now()
		res, err := New(Config{
			Enabled:    true,
			ScriptName: entry.Name,
			Script:     entry.Script,
		}).StreamURLWithMeta(probeCtx, SourceNetease, "186016", "standard", TrackMeta{
			Name:   "晴天",
			Artist: "周杰伦",
			Album:  "叶惠美",
		})
		elapsed := time.Since(start)
		cancel()
		if err == nil && res != nil && res.URL != "" {
			ms := max(int64(1), elapsed.Milliseconds())
			return HealthResult{
				OK:      true,
				Latency: elapsed,
				Label:   fmt.Sprintf("畅通 %dms", ms),
			}
		}
		errMsg := "无返回地址"
		if err != nil {
			errMsg = err.Error()
		}
		return HealthResult{
			OK:      false,
			Latency: elapsed,
			Label:   "不可用",
			Err:     errMsg,
		}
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
		probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		start := time.Now()
		res, err := New(Config{
			Enabled:    true,
			BaseURL:    cand,
			APIKey:     entry.APIKey,
			ScriptName: entry.Name,
		}).StreamURL(probeCtx, SourceNetease, "186016", "standard")
		elapsed := time.Since(start)
		cancel()
		totalElapsed += elapsed

		if err == nil && res != nil && res.URL != "" {
			ms := max(int64(1), elapsed.Milliseconds())
			label := fmt.Sprintf("畅通 %dms", ms)
			if i > 0 {
				label = fmt.Sprintf("畅通(加速) %dms", ms)
			}
			return HealthResult{
				OK:          true,
				Latency:     elapsed,
				Label:       label,
				ResolvedURL: cand,
			}
		}
		if err != nil {
			lastErr = err.Error()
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
