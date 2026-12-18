package multi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
)

// ParsedPlaylistLink identifies the platform and playlist ID from a shared URL.
type ParsedPlaylistLink struct {
	Source      string // "netease" or "qq"
	SourceLabel string // "网易云音乐" or "QQ 音乐"
	PlaylistID  string
	RawURL      string
}

// ResolvedPlaylistImport holds the parsed metadata and tracks ready for user review before import.
type ResolvedPlaylistImport struct {
	Source      string
	SourceLabel string
	PlaylistID  string
	Name        string
	CoverURL    string
	Tracks      []ncm.Track
}

var (
	reURLInText       = regexp.MustCompile(`https?://[^\s\r\n"'<>]+`)
	rePlaylistPathID  = regexp.MustCompile(`(?i)/(?:playlist|details|taoge)(?:/|\.html)?(?:\?[^#]*)?`)
	rePathTrailingNum = regexp.MustCompile(`/playlist/(\d+)`)
	reDigitsOnly      = regexp.MustCompile(`^\d{5,}$`)
)

// ParsePlaylistLink extracts a NetEase or QQ Music playlist ID from a URL or share text.
// Short share links (e.g. 163cn.tv / c6.y.qq.com) are resolved by following HTTP redirects.
func ParsePlaylistLink(ctx context.Context, rawInput string) (ParsedPlaylistLink, error) {
	input := strings.TrimSpace(rawInput)
	if input == "" {
		return ParsedPlaylistLink{}, errors.New("请输入歌单链接")
	}
	candidate := input
	if m := reURLInText.FindString(input); m != "" {
		candidate = strings.TrimRight(m, ".,;!?)]}，。；！？）】》")
	}
	if parsed, ok := parseDirectPlaylistURL(candidate); ok {
		return parsed, nil
	}
	if strings.HasPrefix(strings.ToLower(candidate), "http://") || strings.HasPrefix(strings.ToLower(candidate), "https://") {
		if finalURL, err := resolveRedirectURL(ctx, candidate); err == nil && finalURL != "" && finalURL != candidate {
			if parsed, ok := parseDirectPlaylistURL(finalURL); ok {
				return parsed, nil
			}
		}
	}
	return ParsedPlaylistLink{}, errors.New("无法识别该歌单链接，目前支持网易云音乐与 QQ 音乐歌单链接")
}

func parseDirectPlaylistURL(raw string) (ParsedPlaylistLink, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ParsedPlaylistLink{}, false
	}
	host := strings.ToLower(u.Hostname())
	// Combine query from both URL query and hash fragment (NetEase uses /#/playlist?id=...).
	q := u.Query()
	fragPath := u.Fragment
	if idx := strings.IndexByte(fragPath, '?'); idx >= 0 {
		if fq, err := url.ParseQuery(fragPath[idx+1:]); err == nil {
			for k, vals := range fq {
				if q.Get(k) == "" && len(vals) > 0 {
					q.Set(k, vals[0])
				}
			}
		}
		fragPath = fragPath[:idx]
	}
	fullPath := u.Path + " " + fragPath

	switch {
	case strings.Contains(host, "163.com"):
		id := firstNumericParam(q, "id")
		if id == "" {
			if m := rePathTrailingNum.FindStringSubmatch(fullPath); len(m) == 2 {
				id = m[1]
			}
		}
		if id != "" && (strings.Contains(strings.ToLower(fullPath), "playlist") || q.Get("id") != "") {
			return ParsedPlaylistLink{
				Source:      "netease",
				SourceLabel: "网易云音乐",
				PlaylistID:  id,
				RawURL:      raw,
			}, true
		}
	case strings.Contains(host, "qq.com"):
		id := firstNumericParam(q, "id", "disstid", "tid")
		if id == "" {
			if m := rePathTrailingNum.FindStringSubmatch(fullPath); len(m) == 2 {
				id = m[1]
			}
		}
		if id == "" {
			// Also support /n/ryqq/playlist/<digits> or trailing numeric segment under /details/
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) >= 2 && reDigitsOnly.MatchString(parts[len(parts)-1]) {
				prev := strings.ToLower(parts[len(parts)-2])
				if prev == "playlist" || prev == "details" || prev == "taoge" {
					id = parts[len(parts)-1]
				}
			}
		}
		if id != "" {
			return ParsedPlaylistLink{
				Source:      "qq",
				SourceLabel: "QQ 音乐",
				PlaylistID:  id,
				RawURL:      raw,
			}, true
		}
	}
	return ParsedPlaylistLink{}, false
}

func firstNumericParam(q url.Values, keys ...string) string {
	for _, k := range keys {
		v := strings.TrimSpace(q.Get(k))
		if v != "" && reDigitsOnly.MatchString(v) {
			return v
		}
	}
	return ""
}

func resolveRedirectURL(ctx context.Context, raw string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, raw, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		return resp.Request.URL.String(), nil
	}
	return raw, nil
}

// ResolvedURLImport is returned by plugin URL importers when they match an input link.
type ResolvedURLImport struct {
	Source      string
	SourceLabel string
	PlaylistID  string
	Name        string
	CoverURL    string
	Tracks      []music.Track
}

// URLImporterFunc resolves a user-pasted URL/share text into importable tracks,
// returning (nil, false, nil) when the input does not belong to this importer.
type URLImporterFunc func(ctx context.Context, rawInput string) (*ResolvedURLImport, bool, error)

// RegisterURLImporter mounts a plugin playlist/track link importer under id.
func (b *Bridge) RegisterURLImporter(id string, fn URLImporterFunc) {
	if b == nil || id == "" || fn == nil {
		return
	}
	b.mu.Lock()
	if b.urlImporters == nil {
		b.urlImporters = make(map[string]URLImporterFunc)
	}
	b.urlImporters[id] = fn
	b.mu.Unlock()
}

// UnregisterURLImporter removes a previously registered URL importer.
func (b *Bridge) UnregisterURLImporter(id string) {
	if b == nil || id == "" {
		return
	}
	b.mu.Lock()
	delete(b.urlImporters, id)
	b.mu.Unlock()
}

func (b *Bridge) urlImportersSnapshot() []URLImporterFunc {
	b.mu.RLock()
	out := make([]URLImporterFunc, 0, len(b.urlImporters))
	for _, fn := range b.urlImporters {
		out = append(out, fn)
	}
	b.mu.RUnlock()
	return out
}

// ResolvePlaylistLink parses a shared NetEase, QQ Music, or plugin-supported URL and
// fetches its tracks without writing them to disk, so the user can review and
// fine-tune the track list before importing.
func (b *Bridge) ResolvePlaylistLink(ctx context.Context, rawInput string) (*ResolvedPlaylistImport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	parsed, err := ParsePlaylistLink(ctx, rawInput)
	if err != nil {
		for _, fn := range b.urlImportersSnapshot() {
			impRes, matched, impErr := fn(ctx, rawInput)
			if !matched {
				continue
			}
			if impErr != nil {
				return nil, impErr
			}
			if impRes == nil || len(impRes.Tracks) == 0 {
				return nil, errors.New("该链接未识别到可导入的歌曲")
			}
			converted := make([]ncm.Track, 0, len(impRes.Tracks))
			for _, tr := range impRes.Tracks {
				converted = append(converted, b.convert(tr))
			}
			return &ResolvedPlaylistImport{
				Source:      impRes.Source,
				SourceLabel: impRes.SourceLabel,
				PlaylistID:  impRes.PlaylistID,
				Name:        strings.TrimSpace(impRes.Name),
				CoverURL:    impRes.CoverURL,
				Tracks:      converted,
			}, nil
		}
		return nil, err
	}
	switch parsed.Source {
	case "netease":
		id, err := strconv.ParseInt(parsed.PlaylistID, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("无效的网易云歌单 ID：%q", parsed.PlaylistID)
		}
		pl, err := nativePlaylist(id)
		if err != nil {
			return nil, fmt.Errorf("获取网易云歌单失败：%w", err)
		}
		if pl == nil || len(pl.Tracks) == 0 {
			return nil, errors.New("该网易云歌单为空或无权访问")
		}
		b.RememberTracks(pl.Tracks...)
		return &ResolvedPlaylistImport{
			Source:      "netease",
			SourceLabel: "网易云音乐",
			PlaylistID:  parsed.PlaylistID,
			Name:        strings.TrimSpace(pl.Name),
			CoverURL:    pl.CoverURL,
			Tracks:      pl.Tracks,
		}, nil

	case "qq":
		p := b.providerOf("qq")
		ps, ok := p.(music.PlaylistSource)
		if !ok || ps == nil {
			return nil, errors.New("QQ 音乐源未启用，无法解析 QQ 歌单")
		}
		if ctx == nil {
			ctx = context.Background()
		}
		pl, tracks, err := ps.Playlist(ctx, parsed.PlaylistID, playlistTrackLimit)
		if err != nil {
			return nil, fmt.Errorf("获取 QQ 音乐歌单失败：%w", mapErr(err))
		}
		if pl == nil || len(tracks) == 0 {
			return nil, errors.New("该 QQ 音乐歌单为空或无权访问")
		}
		converted := make([]ncm.Track, 0, len(tracks))
		for _, tr := range tracks {
			converted = append(converted, b.convert(tr))
		}
		return &ResolvedPlaylistImport{
			Source:      "qq",
			SourceLabel: "QQ 音乐",
			PlaylistID:  parsed.PlaylistID,
			Name:        strings.TrimSpace(pl.Name),
			CoverURL:    pl.Cover,
			Tracks:      converted,
		}, nil
	default:
		return nil, errors.New("暂不支持该歌单来源")
	}
}
