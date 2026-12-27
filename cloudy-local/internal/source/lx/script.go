package lx

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// ScriptMetadata holds comment header tags parsed from an LX custom source script.
type ScriptMetadata struct {
	Name        string
	Version     string
	Author      string
	Description string
	Homepage    string
	UpdateURL   string
}

// ParsedScript holds metadata and HTTP endpoint or JS runtime script
// details extracted from an LX Music (.js) custom source script.
type ParsedScript struct {
	Name        string
	Version     string
	Author      string
	Description string
	Homepage    string
	UpdateURL   string
	BaseURL     string
	APIKey      string
	RawScript   string
	IsJSBridge  bool
}

var (
	metaTagRe      = regexp.MustCompile(`(?im)^\s*(?://|\*+)?\s*@(name|version|author|description|homepage|updateurl|downloadurl|source)\s+(.+?)\s*$`)
	namedURLRe     = regexp.MustCompile(`(?i)\b(?:API_URL|api_url|apiUrl|BASE_URL|base_url|baseUrl|URL)\b\s*[:=]\s*['"` + "`" + `](https?://[^'"` + "`" + `\s]+)['"` + "`" + `]`)
	namedKeyRe     = regexp.MustCompile(`(?i)\b(?:API_KEY|api_key|apiKey|REQUEST_KEY|request_key|requestKey|X-Request-Key)\b\s*[:=]\s*['"` + "`" + `]([^'"` + "`" + `\s]+)['"` + "`" + `]`)
	headerKeyRe    = regexp.MustCompile(`(?i)['"]X-Request-Key['"]\s*:\s*['"` + "`" + `]([^'"` + "`" + `\s]+)['"` + "`" + `]`)
	anyQuotedURLRe = regexp.MustCompile(`['"` + "`" + `](https?://[^'"` + "`" + `\s]+)['"` + "`" + `]`)
	jsInterpRe     = regexp.MustCompile(`\$\{[^}]+\}`)
)

// HasJSBridge reports whether content implements the standard LX Music
// globalThis.lx / EVENT_NAMES JS runtime bridge.
func HasJSBridge(content string) bool {
	return strings.Contains(content, "globalThis.lx") ||
		strings.Contains(content, "window.lx") ||
		strings.Contains(content, "lx.EVENT_NAMES") ||
		strings.Contains(content, "lx.on(") ||
		strings.Contains(content, "EVENT_NAMES.request")
}

// NormalizeUpdateURL returns raw trimmed if it is a valid https:// URL, else "".
func NormalizeUpdateURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return ""
	}
	return raw
}

// ParseScriptMetadata extracts @name, @version, @author, @description,
// @homepage, and @updateUrl/@downloadUrl/@source header tags from an LX script.
func ParseScriptMetadata(content string) ScriptMetadata {
	var meta ScriptMetadata
	for _, m := range metaTagRe.FindAllStringSubmatch(content, -1) {
		val := strings.TrimSpace(m[2])
		switch strings.ToLower(m[1]) {
		case "name":
			if meta.Name == "" {
				meta.Name = val
			}
		case "version":
			if meta.Version == "" {
				meta.Version = val
			}
		case "author":
			if meta.Author == "" {
				meta.Author = val
			}
		case "description":
			if meta.Description == "" {
				meta.Description = val
			}
		case "homepage":
			if meta.Homepage == "" {
				meta.Homepage = val
			}
		case "updateurl", "downloadurl", "source":
			if meta.UpdateURL == "" {
				if norm := NormalizeUpdateURL(val); norm != "" {
					meta.UpdateURL = norm
				}
			}
		}
	}
	return meta
}

// ParseScript inspects a custom LX .js script and extracts its metadata,
// plaintext HTTP(S) endpoint, and optional request key, or flags it for
// pure-Go JS sandbox execution when it uses the globalThis.lx bridge.
func ParseScript(content string) (ParsedScript, error) {
	meta := ParseScriptMetadata(content)
	out := ParsedScript{
		Name:        meta.Name,
		Version:     meta.Version,
		Author:      meta.Author,
		Description: meta.Description,
		Homepage:    meta.Homepage,
		UpdateURL:   meta.UpdateURL,
	}

	if HasJSBridge(content) {
		out.IsJSBridge = true
		out.RawScript = content
		return out, nil
	}

	if m := namedURLRe.FindStringSubmatch(content); len(m) > 1 {
		out.BaseURL = normalizeExtractedURL(m[1])
	}
	if out.BaseURL == "" && out.Name != "" && looksLikeJSScript(content) {
		out.IsJSBridge = true
		out.RawScript = content
		return out, nil
	}
	if out.BaseURL == "" {
		var fallback string
		for _, m := range anyQuotedURLRe.FindAllStringSubmatch(content, -1) {
			candidate := m[1]
			lower := strings.ToLower(candidate)
			if strings.Contains(lower, "github.com") || strings.Contains(lower, "lxmusic.toside.cn") {
				continue
			}
			norm := normalizeExtractedURL(candidate)
			if strings.Contains(lower, "/url") || strings.Contains(candidate, "${") {
				out.BaseURL = norm
				break
			}
			if fallback == "" {
				fallback = norm
			}
		}
		if out.BaseURL == "" {
			out.BaseURL = fallback
		}
	}

	if m := namedKeyRe.FindStringSubmatch(content); len(m) > 1 {
		out.APIKey = strings.TrimSpace(m[1])
	} else if m := headerKeyRe.FindStringSubmatch(content); len(m) > 1 {
		out.APIKey = strings.TrimSpace(m[1])
	}

	if out.BaseURL == "" {
		return out, errors.New("无法从脚本提取明文接口地址（该脚本可能经过混淆或仅支持完整 JS 运行时），请直接填写兼容接口地址")
	}
	return out, nil
}

func looksLikeJSScript(content string) bool {
	return strings.Contains(content, "(function") ||
		strings.Contains(content, "function(") ||
		strings.Contains(content, "_0x") ||
		strings.Contains(content, "=>")
}

func normalizeExtractedURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "${") {
		replaced := jsInterpRe.ReplaceAllStringFunc(raw, func(tok string) string {
			low := strings.ToLower(tok)
			switch {
			case strings.Contains(low, "source") || strings.Contains(low, "site"):
				return "{source}"
			case strings.Contains(low, "quality") || strings.Contains(low, "type"):
				return "{quality}"
			case strings.Contains(low, "id") || strings.Contains(low, "mid"):
				return "{id}"
			default:
				return ""
			}
		})
		if strings.Contains(replaced, "{id}") {
			return strings.TrimRight(replaced, "/")
		}
		if idx := strings.Index(replaced, "/url/"); idx > 0 {
			return strings.TrimRight(replaced[:idx], "/")
		}
		return strings.TrimRight(replaced, "/")
	}
	return strings.TrimRight(raw, "/")
}
