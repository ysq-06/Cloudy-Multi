package qq

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/legacymusic/lrc"
)

// lyricURL 是 QQ 的旧版歌词接口（仅作回退；目前服务端常省略 trans 翻译轨）。
// lyricMusicuURL 是 QQ 当前的 GetPlayLyricInfo 接口，可返回完整的 lyric 与 trans。
var (
	lyricURL       = "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg"
	lyricMusicuURL = "https://u.y.qq.com/cgi-bin/musicu.fcg"
)

type lyricResponse struct {
	RetCode int    `json:"retcode"`
	Code    int    `json:"code"`
	Lyric   string `json:"lyric"`
	Trans   string `json:"trans"`
}

type lyricMusicuResponse struct {
	Code  *int `json:"code"`
	Lyric struct {
		Code *int `json:"code"`
		Data struct {
			Lyric string `json:"lyric"`
			Trans string `json:"trans"`
		} `json:"data"`
	} `json:"lyric"`
}

// Lyrics 取一首歌的歌词。优先调用 musicu GetPlayLyricInfo（含完整翻译轨），
// 失败或主歌词为空时回退到旧版 fcg_query_lyric_new.fcg。返回的 lyric/trans 是 Base64 的 LRC。
func (c *Client) Lyrics(ctx context.Context, t music.Track) (*music.Lyrics, error) {
	if main, trans, err := c.fetchLyricsMusicu(ctx, t); err == nil && strings.TrimSpace(main) != "" {
		return buildLyrics(main, trans)
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	main, trans, err := c.fetchLyricsLegacy(ctx, t)
	if err != nil {
		return nil, err
	}
	return buildLyrics(main, trans)
}

func (c *Client) fetchLyricsMusicu(ctx context.Context, t music.Track) (string, string, error) {
	payload := map[string]any{
		"comm": map[string]any{"ct": 24, "cv": 0},
		"lyric": map[string]any{
			"module": "music.musichallSong.PlayLyricInfo",
			"method": "GetPlayLyricInfo",
			"param": map[string]any{
				"songID":  parseSongNumber(t.Extra[SongNumberKey]),
				"songMID": t.ID,
				"trans":   1,
				"roma":    0,
				"crypt":   0,
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, lyricMusicuURL, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://y.qq.com/")

	res, err := c.http().Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", "", fmt.Errorf("qq: 歌词 musicu HTTP %d", res.StatusCode)
	}
	var parsed lyricMusicuResponse
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return "", "", fmt.Errorf("qq: 歌词 musicu 返回不是 JSON（HTTP %d）", res.StatusCode)
	}
	if (parsed.Code != nil && *parsed.Code != 0) || parsed.Lyric.Code == nil || *parsed.Lyric.Code != 0 {
		top, code := 0, -1
		if parsed.Code != nil {
			top = *parsed.Code
		}
		if parsed.Lyric.Code != nil {
			code = *parsed.Lyric.Code
		}
		return "", "", fmt.Errorf("qq: 歌词 musicu code %d/%d", top, code)
	}
	main, err := decodeBase64Text(parsed.Lyric.Data.Lyric)
	if err != nil {
		return "", "", err
	}
	trans, err := decodeBase64Text(parsed.Lyric.Data.Trans)
	if err != nil {
		trans = ""
	}
	return main, trans, nil
}

func (c *Client) fetchLyricsLegacy(ctx context.Context, t music.Track) (string, string, error) {
	q := url.Values{
		"songmid":     {t.ID},
		"g_tk":        {"5381"},
		"format":      {"json"},
		"inCharset":   {"utf8"},
		"outCharset":  {"utf-8"},
		"nobase64":    {"0"},
		"platform":    {"yqq.json"},
		"needNewCode": {"0"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, lyricURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://y.qq.com/")

	res, err := c.http().Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", "", fmt.Errorf("qq: 歌词 HTTP %d", res.StatusCode)
	}
	var parsed lyricResponse
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return "", "", fmt.Errorf("qq: 歌词返回不是 JSON（HTTP %d）", res.StatusCode)
	}
	if parsed.RetCode != 0 || parsed.Code != 0 {
		return "", "", fmt.Errorf("qq: 歌词 code %d/%d", parsed.RetCode, parsed.Code)
	}
	main, err := decodeBase64Text(parsed.Lyric)
	if err != nil {
		return "", "", err
	}
	trans, err := decodeBase64Text(parsed.Trans)
	if err != nil {
		trans = ""
	}
	return main, trans, nil
}

func buildLyrics(main, trans string) (*music.Lyrics, error) {
	if strings.TrimSpace(main) == "" {
		return &music.Lyrics{}, nil
	}
	got, err := lrc.Parse(main)
	if err != nil {
		return nil, err
	}
	if cleaned := stripTranslationNotices(trans); strings.TrimSpace(cleaned) != "" {
		lrc.AttachTranslation(got, cleaned)
	}
	return got, nil
}

// stripTranslationNotices 去掉 QQ/TME 塞在翻译轨开头的著作权声明行，
// 避免它占用首句译文槽位并直接显示在播放页顶部。
func stripTranslationNotices(raw string) string {
	if !strings.Contains(raw, "享有本翻译作品的著作权") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if strings.Contains(line, "享有本翻译作品的著作权") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// decodeBase64Text 解 Base64 文本。空串直接返回空，不算错误。
func decodeBase64Text(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", fmt.Errorf("qq: 歌词 Base64 解码失败：%w", err)
	}
	return string(b), nil
}
