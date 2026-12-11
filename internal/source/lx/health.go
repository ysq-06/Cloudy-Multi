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
		defer cancel()
		start := time.Now()
		meta := TrackMeta{Name: "晴天", Artist: "周杰伦", Album: "叶惠美"}
		type probeRes struct {
			plat string
			res  *StreamResult
			err  error
		}
		targets := []struct {
			src   string
			id    string
			label string
		}{
			{SourceNetease, "186016", "网易"},
			{SourceQQ, "0039MnYb0qxYhV", "QQ"},
		}
		ch := make(chan probeRes, len(targets))
		for _, tg := range targets {
			tg := tg
			go func() {
				res, err := New(Config{
					Enabled:    true,
					ScriptName: entry.Name,
					Script:     entry.Script,
				}).StreamURLWithMeta(probeCtx, tg.src, tg.id, "exhigh", meta)
				ch <- probeRes{plat: tg.label, res: res, err: err}
			}()
		}
		var lastErr string
		for range targets {
			r := <-ch
			if r.err == nil && r.res != nil && r.res.URL != "" {
				cancel()
				elapsed := time.Since(start)
				ms := max(int64(1), elapsed.Milliseconds())
				return HealthResult{
					OK:      true,
					Latency: elapsed,
					Label:   fmt.Sprintf("畅通(%s) %dms", r.plat, ms),
				}
			}
			if r.err != nil {
				lastErr = r.err.Error()
			}
		}
		elapsed := time.Since(start)
		if lastErr == "" {
			lastErr = "无返回地址"
		}
		return HealthResult{
			OK:      false,
			Latency: elapsed,
			Label:   "不可用",
			Err:     lastErr,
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
