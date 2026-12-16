package lx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// VerifyStreamURL probes a resolved audio stream URL with a tiny ranged GET to
// confirm the origin responds with HTTP 200/206, real audio payload, and
// optional total size rather than a dead link or HTML/JSON error page. Tests may
// override it for offline cdn.example fixtures.
var VerifyStreamURL = defaultVerifyStreamURL

func defaultVerifyStreamURL(ctx context.Context, rawURL string) (finalURL, detectedFormat string, totalSize int64, err error) {
	totalSize = -1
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

	redirects := 0
	client := &http.Client{
		Timeout: 2500 * time.Millisecond,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			redirects = len(via)
			if redirects > 5 {
				return errors.New("lx: 重定向次数过多")
			}
			return nil
		},
	}

	resp, err := client.Do(req)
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

	if fmtName := sniffAudioFormat(head); fmtName != "" {
		return finalURL, fmtName, totalSize, nil
	}
	if strings.HasPrefix(ct, "audio/") || strings.Contains(ct, "octet-stream") {
		return finalURL, "", totalSize, nil
	}
	return "", "", -1, errors.New("lx: 返回内容非有效音频流")
}

func isTrialURL(rawURL string) bool {
	upper := strings.ToUpper(rawURL)
	if strings.Contains(upper, "/RS02") || strings.Contains(upper, "/RS01") {
		return true
	}
	lower := strings.ToLower(rawURL)
	return strings.Contains(lower, "freetrial") ||
		strings.Contains(lower, "trial=") ||
		strings.Contains(lower, "audition")
}

func isTrialStream(rawURL, format, quality string, totalSize, durationMs int64) bool {
	if isTrialURL(rawURL) {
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
	case bytes.HasPrefix(head, []byte("ID3")) || (head[0] == 0xFF && head[1]&0xE0 == 0xE0):
		return "mp3"
	default:
		return ""
	}
}
