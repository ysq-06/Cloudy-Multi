package lx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// VerifyStreamURL probes a resolved audio stream URL with a tiny ranged GET to
// confirm the origin responds with HTTP 200/206 and real audio payload rather
// than a dead link, HTML error page, or JSON rejection. Tests may override it
// for offline cdn.example fixtures.
var VerifyStreamURL = defaultVerifyStreamURL

func defaultVerifyStreamURL(ctx context.Context, rawURL string) (finalURL, detectedFormat string, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", err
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
		return "", "", fmt.Errorf("lx: 音频流不可播 (%w)", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", "", fmt.Errorf("lx: 音频流不可播 (HTTP %d)", resp.StatusCode)
	}

	head, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return "", "", fmt.Errorf("lx: 读取音频流失败 (%w)", err)
	}
	if len(head) < 4 {
		return "", "", errors.New("lx: 返回内容过短，非有效音频流")
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	trimmed := strings.TrimSpace(strings.ToLower(string(head)))
	if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/json") ||
		strings.Contains(ct, "text/plain") || strings.Contains(ct, "xml") ||
		strings.HasPrefix(trimmed, "<") || strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return "", "", errors.New("lx: 返回内容为网页或报错而非音频流")
	}

	finalURL = rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		if u := strings.TrimSpace(resp.Request.URL.String()); u != "" {
			finalURL = u
		}
	}

	if fmtName := sniffAudioFormat(head); fmtName != "" {
		return finalURL, fmtName, nil
	}
	if strings.HasPrefix(ct, "audio/") || strings.Contains(ct, "octet-stream") {
		return finalURL, "", nil
	}
	return "", "", errors.New("lx: 返回内容非有效音频流")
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
