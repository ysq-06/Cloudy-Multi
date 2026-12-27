// Package lx implements a lightweight pure-Go client for LX Music
// (洛雪音乐) compatible custom audio source HTTP endpoints.
package lx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"netease-music-mygo/internal/legacymusic"
)

// Config configures an LX custom source endpoint or JS script runtime.
type Config struct {
	Enabled    bool
	BaseURL    string
	APIKey     string
	ScriptName string
	Script     string
}

// StreamResult describes a resolved playable stream URL from an LX endpoint.
type StreamResult struct {
	Size                          int64
	BitRate, SampleRate, BitDepth int
	URL                           string
	Format                        string
	Level                         string
	Quality                       string
}

// Client queries an LX-compatible HTTP endpoint for stream URLs.
type Client struct {
	cfg  Config
	http *http.Client
}

var apiHTTPClient = &http.Client{Timeout: 8 * time.Second}

// New creates an LX custom source client.
func New(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: apiHTTPClient,
	}
}

// StreamURL resolves a stream URL for source ("netease" or "qq"), songID, and quality level.
func (c *Client) StreamURL(ctx context.Context, source, songID, level string) (*StreamResult, error) {
	return c.StreamURLWithMeta(ctx, source, songID, level, TrackMeta{})
}

// StreamURLWithMeta resolves a stream URL while passing optional track
// metadata (song name, artist, album) for JS custom source scripts.
func (c *Client) StreamURLWithMeta(ctx context.Context, source, songID, level string, meta TrackMeta) (*StreamResult, error) {
	if !c.cfg.Enabled {
		return nil, music.ErrNotSupported
	}
	lxSource, ok := mapSource(source)
	if !ok {
		return nil, music.ErrNotSupported
	}
	songID = strings.TrimSpace(songID)
	if songID == "" {
		return nil, music.ErrNoPermission
	}
	lxQuality := mapQuality(level)
	if ctx != nil && ctx.Value(batchKey{}) != nil {
		ctx = context.WithValue(ctx, trackKey{}, requestTrack{lxSource, songID, lxQuality})
	}

	if script := strings.TrimSpace(c.cfg.Script); script != "" {
		res, err := ExecuteScriptStream(ctx, script, c.cfg.ScriptName, lxSource, songID, lxQuality, meta)
		if err != nil {
			return nil, c.redactErr(err)
		}
		return res, nil
	}

	base := strings.TrimSpace(c.cfg.BaseURL)
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return nil, errors.New("lx: 未配置有效的 HTTP(S) 接口地址或 JS 脚本")
	}
	if lxQuality == "master" {
		lxQuality = "flac24bit"
	}
	reqURL := buildRequestURL(base, lxSource, songID, lxQuality)

	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, c.redactErr(err)
	}
	req.Header.Set("User-Agent", "lx-music-request/2.0.0")
	req.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(c.cfg.APIKey); key != "" {
		req.Header.Set("X-Request-Key", key)
	}

	resp := batchRead(c.http, req, 1<<20)
	if resp.err != nil {
		return nil, c.redactErr(resp.err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, c.redactErr(fmt.Errorf("lx: HTTP %d", resp.StatusCode))
	}

	resolved, err := parseStreamResponse(resp.data)
	if err != nil {
		return nil, c.redactErr(err)
	}
	res, err := finalizeStreamResult(ctx, resolved, lxQuality, meta.DurationMs)
	if err != nil {
		return nil, c.redactErr(err)
	}
	return res, nil
}

type skipVerifyCtxKey struct{}

// WithSkipVerify returns a child context that bypasses VerifyStreamURL
// during background quality probing while retaining URL validation and trial checks.
func WithSkipVerify(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, skipVerifyCtxKey{}, true)
}

func skipVerifyFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	skip, _ := ctx.Value(skipVerifyCtxKey{}).(bool)
	return skip
}

func finalizeStreamResult(ctx context.Context, resolved, requestedQuality string, durationMs int64) (*StreamResult, error) {
	if IsTrialURL(resolved) {
		return nil, fmt.Errorf("lx: 检测到试听片段，已跳过 (%w)", music.ErrNoPermission)
	}
	if isEncryptedAudioURL(resolved) {
		return nil, fmt.Errorf("lx: 检测到加密音频格式，已跳过 (%w)", music.ErrNoPermission)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var facts streamFacts
	totalSize := int64(-1)
	actualQuality := inferActualQuality(resolved, requestedQuality)
	format := inferFormat(resolved, actualQuality)
	needVerify := VerifyStreamURL != nil && !skipVerifyFromContext(ctx)
	if !needVerify && VerifyStreamURL != nil && (requestedQuality == "master" || requestedQuality == "flac24bit" || strings.HasPrefix(actualQuality, "flac") && !hasExplicitLosslessHint(resolved)) {
		// Strict standard for lossless/Hi-Res: when a URL lacks an explicit FLAC
		// indicator during fast probing, sniff the header so lossy MP3/OGG streams
		// cannot masquerade as FLAC/Hi-Res.
		needVerify = true
	}
	if needVerify {
		finalURL, detectedFmt, sz, err := VerifyStreamURL(context.WithValue(ctx, factsKey{}, &facts), resolved)
		if err != nil {
			return nil, err
		}
		if finalURL != "" {
			resolved = finalURL
		}
		totalSize = sz
		actualQuality = inferActualQuality(resolved, requestedQuality)
		format = inferFormat(resolved, actualQuality)
		if detectedFmt != "" {
			format = detectedFmt
			if detectedFmt == "flac" && !strings.HasPrefix(actualQuality, "flac") {
				actualQuality = "flac"
			} else if detectedFmt != "flac" && strings.HasPrefix(actualQuality, "flac") {
				actualQuality = "320k"
			}
		}
	}
	if IsTrialURL(resolved) || isEncryptedAudioURL(resolved) {
		return nil, music.ErrNoPermission
	}
	bitrate := 0
	if totalSize > 0 && durationMs > 0 && totalSize < 1<<45 {
		bitrate = int(totalSize * 8000 / durationMs)
	}
	if format == "flac" && facts.rate > 0 {
		actualQuality = "flac"
		if facts.bits >= 24 || facts.rate > 48000 {
			actualQuality = "flac24bit"
			if requestedQuality == "master" {
				actualQuality = "master"
			}
		}
	} else if format == "flac" && needVerify && (actualQuality == "flac24bit" || actualQuality == "master") {
		actualQuality = "flac"
	} else if format != "flac" {
		if actualQuality == "master" {
			actualQuality = "320k"
		}
		if bitrate > 0 && bitrate < 160000 {
			actualQuality = "128k"
		} else if bitrate >= 160000 && bitrate < 240000 && actualQuality == "320k" {
			actualQuality = "192k"
		}
	}
	if isTrialStream(resolved, format, actualQuality, totalSize, durationMs) {
		return nil, fmt.Errorf("lx: 检测到试听片段，已跳过 (%w)", music.ErrNoPermission)
	}
	return &StreamResult{Size: totalSize, BitRate: bitrate, SampleRate: facts.rate, BitDepth: facts.bits,
		URL:     resolved,
		Format:  format,
		Level:   inferAppLevel(actualQuality, format),
		Quality: actualQuality,
	}, nil
}

func (c *Client) redactErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if key := strings.TrimSpace(c.cfg.APIKey); key != "" {
		msg = strings.ReplaceAll(msg, key, "***")
	}
	return errors.New(msg)
}

func mapSource(source string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(source))
	for _, p := range platformCodes {
		if key == p.id || key == p.code {
			return p.code, true
		}
	}
	return "", false
}

func mapQuality(level string) string {
	if q := canonicalQuality(level); q != "" {
		return q
	}
	return "320k"
}

func buildRequestURL(base, lxSource, songID, lxQuality string) string {
	escapedID := url.PathEscape(songID)
	if strings.Contains(base, "{source}") || strings.Contains(base, "{type}") ||
		strings.Contains(base, "{id}") || strings.Contains(base, "{quality}") {
		r := strings.NewReplacer(
			"{source}", lxSource,
			"{type}", lxSource,
			"{id}", escapedID,
			"{quality}", lxQuality,
		)
		return r.Replace(base)
	}
	return strings.TrimRight(base, "/") + "/url/" + lxSource + "/" + escapedID + "/" + lxQuality
}

func parseStreamResponse(body []byte) (string, error) {
	var raw struct {
		Code *int            `json:"code"`
		Msg  string          `json:"msg"`
		URL  string          `json:"url"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("lx: 解析响应失败: %w", err)
	}
	if raw.Code != nil && *raw.Code != 0 && *raw.Code != 200 {
		if raw.Msg != "" {
			return "", fmt.Errorf("lx: 接口返回码 %d (%s)", *raw.Code, raw.Msg)
		}
		return "", fmt.Errorf("lx: 接口返回码 %d", *raw.Code)
	}
	streamURL := strings.TrimSpace(raw.URL)
	if streamURL == "" && len(raw.Data) > 0 {
		var str string
		if json.Unmarshal(raw.Data, &str) == nil && strings.TrimSpace(str) != "" {
			streamURL = strings.TrimSpace(str)
		} else {
			var obj struct {
				URL string `json:"url"`
			}
			if json.Unmarshal(raw.Data, &obj) == nil {
				streamURL = strings.TrimSpace(obj.URL)
			}
		}
	}
	if !strings.HasPrefix(streamURL, "http://") && !strings.HasPrefix(streamURL, "https://") {
		return "", music.ErrNoPermission
	}
	return streamURL, nil
}

func hasExplicitLosslessHint(streamURL string) bool {
	lower := strings.ToLower(streamURL)
	return strings.Contains(lower, ".flac") ||
		strings.Contains(lower, "type=flac") ||
		strings.Contains(lower, "/f000") ||
		strings.Contains(lower, "/rs01") ||
		strings.Contains(lower, "/a000")
}

func splitQQSongID(raw string) (songMid, mediaMid string) {
	raw = strings.TrimSpace(raw)
	if s, m, ok := strings.Cut(raw, "|"); ok {
		return strings.TrimSpace(s), strings.TrimSpace(m)
	}
	return raw, ""
}

func inferActualQuality(streamURL, requestedQuality string) string {
	lower := strings.ToLower(streamURL)
	if strings.Contains(lower, ".flac") || strings.Contains(lower, "type=flac") {
		switch {
		case strings.Contains(lower, "flac24bit") || strings.Contains(lower, "24bit") ||
			strings.Contains(lower, "hires") || strings.Contains(lower, "/ai00") ||
			strings.Contains(lower, "/q000"):
			return "flac24bit"
		case strings.Contains(lower, "/f000"):
			return "flac"
		case requestedQuality == "flac24bit":
			return "flac24bit"
		default:
			return "flac"
		}
	}
	if strings.Contains(lower, ".mp3") || strings.Contains(lower, ".m4a") ||
		strings.Contains(lower, ".ogg") || strings.Contains(lower, ".aac") {
		switch {
		case strings.Contains(lower, "/c400") || strings.Contains(lower, "/m500") ||
			strings.Contains(lower, "/o400") || strings.Contains(lower, "/c200") ||
			strings.Contains(lower, "128k"):
			return "128k"
		case strings.Contains(lower, "/c600") || strings.Contains(lower, "/o600") ||
			strings.Contains(lower, "192k"):
			return "192k"
		case strings.Contains(lower, "/m800") || strings.Contains(lower, "320k"):
			return "320k"
		case requestedQuality == "128k":
			return "128k"
		default:
			return "320k"
		}
	}
	return requestedQuality
}

func inferFormat(streamURL, lxQuality string) string {
	lower := strings.ToLower(streamURL)
	if strings.Contains(lower, ".flac") || strings.Contains(lower, "type=flac") {
		return "flac"
	}
	if strings.Contains(lower, ".ogg") {
		return "ogg"
	}
	if strings.Contains(lower, ".m4a") || strings.Contains(lower, ".aac") {
		return "aac"
	}
	if strings.Contains(lower, ".mp3") {
		return "mp3"
	}
	if strings.HasPrefix(lxQuality, "flac") {
		return "flac"
	}
	return "mp3"
}

func inferAppLevel(actualQuality, format string) string {
	if actualQuality == "master" {
		return "jymaster"
	}
	if actualQuality == "flac24bit" {
		return "hires"
	}
	if format == "flac" || strings.HasPrefix(actualQuality, "flac") {
		return "lossless"
	}
	if actualQuality == "128k" {
		return "standard"
	}
	if actualQuality == "192k" {
		return "higher"
	}
	return "exhigh"
}
