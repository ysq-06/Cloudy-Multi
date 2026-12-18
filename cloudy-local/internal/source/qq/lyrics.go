package qq

import (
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

// lyricURL 是 QQ 的歌词接口。它只认 Referer，不需要 sign。
var lyricURL = "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg"

type lyricResponse struct {
	RetCode int    `json:"retcode"`
	Code    int    `json:"code"`
	Lyric   string `json:"lyric"`
	Trans   string `json:"trans"`
}

// Lyrics 取一首歌的歌词。返回的 lyric/trans 是 Base64 的 LRC。
func (c *Client) Lyrics(ctx context.Context, t music.Track) (*music.Lyrics, error) {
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
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://y.qq.com/")

	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("qq: 歌词 HTTP %d", res.StatusCode)
	}
	var parsed lyricResponse
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("qq: 歌词返回不是 JSON（HTTP %d）", res.StatusCode)
	}
	if parsed.RetCode != 0 || parsed.Code != 0 {
		return nil, fmt.Errorf("qq: 歌词 code %d/%d", parsed.RetCode, parsed.Code)
	}

	main, err := decodeBase64Text(parsed.Lyric)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(main) == "" {
		return &music.Lyrics{}, nil
	}
	got, err := lrc.Parse(main)
	if err != nil {
		return nil, err
	}
	if trans, err := decodeBase64Text(parsed.Trans); err == nil {
		lrc.AttachTranslation(got, trans)
	}
	return got, nil
}

// decodeBase64Text 解 Base64 文本。空串直接返回空，不算错误。
func decodeBase64Text(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", fmt.Errorf("qq: 歌词 Base64 解码失败：%w", err)
	}
	return string(b), nil
}
