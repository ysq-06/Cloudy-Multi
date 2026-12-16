package lx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultMirrors lists fallback GitHub proxy prefixes tried when the user's
// primary URL or ghproxy.net link cannot be reached.
var DefaultMirrors = []string{
	"https://gh.llkk.cc/",
	"https://github.moeyy.xyz/",
	"https://ghproxy.cn/",
	"https://gh.api.99988866.xyz/",
	"https://ghp.ci/",
	"https://gh-proxy.org/",
}

// CandidateImportURLs expands a raw import URL into prioritized candidate URLs,
// applying customMirror and DefaultMirrors when the URL uses ghproxy.net (or
// another GitHub proxy / GitHub raw URL).
func CandidateImportURLs(rawURL, customMirror string) []string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil
	}
	target := extractGitHubTarget(rawURL)
	if target == "" {
		return []string{rawURL}
	}

	var out []string
	seen := make(map[string]bool)
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}

	if m := normalizeMirrorPrefix(customMirror); m != "" {
		add(m + target)
	}
	add(rawURL)
	for _, m := range DefaultMirrors {
		if norm := normalizeMirrorPrefix(m); norm != "" {
			add(norm + target)
		}
	}
	add(target)
	return out
}

// FetchImportContent fetches an online LX .js script or .json bundle, falling
// back through CandidateImportURLs when earlier mirrors fail.
func FetchImportContent(ctx context.Context, rawURL, customMirror string) (content, usedURL string, err error) {
	candidates := CandidateImportURLs(rawURL, customMirror)
	if len(candidates) == 0 {
		return "", "", errors.New("请输入有效的在线导入链接")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	client := &http.Client{Timeout: 8 * time.Second}
	var lastErr error
	for _, cand := range candidates {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, cand, nil)
		if reqErr != nil {
			cancel()
			lastErr = reqErr
			continue
		}
		req.Header.Set("User-Agent", "lx-music-request/2.0.0")
		resp, doErr := client.Do(req)
		if doErr != nil {
			cancel()
			lastErr = doErr
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		cancel()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		text := strings.TrimSpace(string(body))
		if text == "" {
			lastErr = errors.New("返回内容为空")
			continue
		}
		return string(body), cand, nil
	}
	if lastErr == nil {
		lastErr = errors.New("请求失败")
	}
	return "", "", fmt.Errorf("在线导入失败（已尝试 %d 个地址）：%w", len(candidates), lastErr)
}

func normalizeMirrorPrefix(mirror string) string {
	mirror = strings.TrimSpace(mirror)
	if !strings.HasPrefix(mirror, "http://") && !strings.HasPrefix(mirror, "https://") {
		return ""
	}
	return strings.TrimRight(mirror, "/") + "/"
}

func extractGitHubTarget(rawURL string) string {
	prefixes := make([]string, 0, 2+len(DefaultMirrors))
	prefixes = append(prefixes, "https://ghproxy.net/", "http://ghproxy.net/")
	for _, m := range DefaultMirrors {
		if norm := normalizeMirrorPrefix(m); norm != "" {
			prefixes = append(prefixes, norm)
		}
	}
	for _, p := range prefixes {
		if strings.HasPrefix(rawURL, p) {
			rest := strings.TrimPrefix(rawURL, p)
			if strings.HasPrefix(rest, "http://") || strings.HasPrefix(rest, "https://") {
				return rest
			}
		}
	}
	if strings.HasPrefix(rawURL, "https://raw.githubusercontent.com/") ||
		strings.HasPrefix(rawURL, "https://github.com/") ||
		strings.HasPrefix(rawURL, "https://gist.githubusercontent.com/") {
		return rawURL
	}
	return ""
}
