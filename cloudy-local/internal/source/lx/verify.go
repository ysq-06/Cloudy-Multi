package lx

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/netproxy"
)

type streamFacts struct{ rate, bits int }
type factsKey struct{}

func audioFacts(head []byte) streamFacts {
	if len(head) < 42 || string(head[:4]) != "fLaC" || head[4]&127 != 0 || head[5] != 0 || head[6] != 0 || head[7] != 34 {
		return streamFacts{}
	}
	packed := binary.BigEndian.Uint64(head[18:26])
	rate, bits := int(packed>>44), int(packed>>36&31)+1
	if rate < 8000 || rate > 768000 || bits < 4 {
		return streamFacts{}
	}
	return streamFacts{rate, bits}
}
func recordFacts(ctx context.Context, f streamFacts) {
	if ctx != nil {
		if dst, ok := ctx.Value(factsKey{}).(*streamFacts); ok {
			*dst = f
		}
	}
}

type cachedVerifiedStream struct {
	facts    streamFacts
	at       time.Time
	finalURL string
	format   string
	size     int64
}

var (
	verifyHTTPClient = &http.Client{
		Timeout: 2500 * time.Millisecond,
		Transport: netproxy.RegisterTransport(&http.Transport{
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     60 * time.Second,
		}),
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return errors.New("lx: 重定向次数过多")
			}
			return nil
		},
	}
	verifyCacheMu sync.RWMutex
	verifyCache   = make(map[string]cachedVerifiedStream)
)

type bypassVerifyCacheCtxKey struct{}

// WithBypassVerifyCache returns a child context that bypasses verifyCache so
// stream health checks measure real remote latency instead of in-memory hits.
func WithBypassVerifyCache(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, bypassVerifyCacheCtxKey{}, true)
}

func bypassVerifyCacheFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	bypass, _ := ctx.Value(bypassVerifyCacheCtxKey{}).(bool)
	return bypass
}

// VerifyStreamURL probes a resolved audio stream URL with a tiny ranged GET to
// confirm the origin responds with HTTP 200/206, real audio payload, and
// optional total size rather than a dead link or HTML/JSON error page. Tests may
// override it for offline cdn.example fixtures.
var VerifyStreamURL = defaultVerifyStreamURL

func defaultVerifyStreamURL(ctx context.Context, rawURL string) (finalURL, detectedFormat string, totalSize int64, err error) {
	totalSize = -1
	if isEncryptedAudioURL(rawURL) {
		return "", "", -1, errors.New("lx: 检测到加密音频格式，已跳过")
	}
	now := time.Now()
	if !bypassVerifyCacheFromContext(ctx) {
		verifyCacheMu.RLock()
		if c, ok := verifyCache[rawURL]; ok && now.Sub(c.at) < 2*time.Minute {
			verifyCacheMu.RUnlock()
			recordFacts(ctx, c.facts)
			return c.finalURL, c.format, c.size, nil
		}
		verifyCacheMu.RUnlock()
	}

	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", -1, err
	}
	req.Header.Set("Range", "bytes=0-63")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := verifyHTTPClient.Do(req)
	if err != nil {
		return "", "", -1, fmt.Errorf("lx: 音频流不可播 (%w)", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", "", -1, fmt.Errorf("lx: 音频流不可播 (HTTP %d)", resp.StatusCode)
	}

	if resp.StatusCode == http.StatusPartialContent {
		if cr := resp.Header.Get("Content-Range"); cr != "" {
			if idx := strings.LastIndex(cr, "/"); idx >= 0 {
				if n, parseErr := strconv.ParseInt(strings.TrimSpace(cr[idx+1:]), 10, 64); parseErr == nil && n > 0 {
					totalSize = n
				}
			}
		}
	} else if resp.ContentLength > 0 {
		totalSize = resp.ContentLength
	}

	head, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return "", "", -1, fmt.Errorf("lx: 读取音频流失败 (%w)", err)
	}
	if len(head) < 4 {
		return "", "", -1, errors.New("lx: 返回内容过短，非有效音频流")
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	trimmed := strings.TrimSpace(strings.ToLower(string(head)))
	if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/json") ||
		strings.Contains(ct, "text/plain") || strings.Contains(ct, "xml") ||
		strings.HasPrefix(trimmed, "<") || strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return "", "", -1, errors.New("lx: 返回内容为网页或报错而非音频流")
	}

	finalURL = rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		if u := strings.TrimSpace(resp.Request.URL.String()); u != "" {
			finalURL = u
		}
	}

	facts := audioFacts(head)
	recordFacts(ctx, facts)
	saveVerify := func(fURL, fmtName string, sz int64) {
		verifyCacheMu.Lock()
		if len(verifyCache) >= 256 {
			clear(verifyCache)
		}
		verifyCache[rawURL] = cachedVerifiedStream{facts: facts, at: time.Now(), finalURL: fURL, format: fmtName, size: sz}
		verifyCacheMu.Unlock()
	}

	if isEncryptedAudioURL(finalURL) {
		return "", "", -1, errors.New("lx: 检测到加密音频格式，已跳过")
	}
	if fmtName := sniffAudioFormat(head); fmtName != "" {
		saveVerify(finalURL, fmtName, totalSize)
		return finalURL, fmtName, totalSize, nil
	}
	if strings.HasPrefix(ct, "audio/") {
		saveVerify(finalURL, "", totalSize)
		return finalURL, "", totalSize, nil
	}
	return "", "", -1, errors.New("lx: 返回内容非有效音频流")
}

var encryptedAudioExts = []string{
	".mgg", ".mgg0", ".mgg1", ".mflac", ".mflac0", ".mflac1",
	".qmc0", ".qmc2", ".qmc3", ".qmcflac", ".qmcogg",
	".ncm", ".kgm", ".kgma", ".kwm", ".vpr", ".tm0", ".tm2", ".tm3", ".tm6",
}

func isEncryptedAudioURL(rawURL string) bool {
	u := strings.ToLower(strings.TrimSpace(rawURL))
	if idx := strings.IndexAny(u, "?#"); idx >= 0 {
		u = u[:idx]
	}
	for _, ext := range encryptedAudioExts {
		if strings.HasSuffix(u, ext) {
			return true
		}
	}
	return false
}

// IsTrialURL recognizes trial paths and explicit flags without matching unrelated query values.
func IsTrialURL(rawURL string) bool {
	path, query, _ := strings.Cut(strings.TrimSpace(rawURL), "?")
	if u, err := url.Parse(rawURL); err == nil {
		path, query = u.Path, u.RawQuery
	}
	path = strings.ToLower(path)
	if strings.Contains(path, "/rs02") || strings.Contains(path, "/rs01") ||
		strings.Contains(path, "freetrial") || strings.Contains(path, "audition") || strings.Contains(path, "/preview/") {
		return true
	}
	params, _ := url.ParseQuery(query)
	for key, values := range params {
		switch strings.ToLower(key) {
		case "trial", "freetrial", "preview", "audition":
			for _, v := range values {
				switch strings.ToLower(strings.TrimSpace(v)) {
				case "0", "false", "no", "off":
					continue
				default:
					return true
				}
			}
		}
	}
	return false
}

func isTrialStream(rawURL, format, quality string, totalSize, durationMs int64) bool {
	if IsTrialURL(rawURL) {
		return true
	}
	if durationMs >= 90_000 && totalSize > 0 {
		secs := durationMs / 1000
		minBPS := int64(10_000)
		switch {
		case strings.HasPrefix(quality, "flac") || format == "flac":
			minBPS = 40_000
		case quality == "320k":
			minBPS = 14_000
		}
		if totalSize/secs < minBPS {
			return true
		}
	}
	return false
}

func sniffAudioFormat(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("fLaC")):
		return "flac"
	case bytes.HasPrefix(head, []byte("OggS")):
		return "ogg"
	case bytes.HasPrefix(head, []byte("RIFF")):
		return "wav"
	case len(head) >= 8 && string(head[4:8]) == "ftyp":
		return "m4a"
	case len(head) >= 2 && head[0] == 0xFF && head[1]&0xF6 == 0xF0:
		return "aac"
	case bytes.HasPrefix(head, []byte("ID3")) || (len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0 && (head[1]>>3)&3 >= 2 && (head[1]>>1)&3 == 1):
		return "mp3"
	default:
		return ""
	}
}
