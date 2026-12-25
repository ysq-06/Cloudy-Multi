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
	"time"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/legacymusic/lrc"
	"netease-music-mygo/internal/lyrics"
)

// lyricURL 是 QQ 的旧版歌词接口（仅作回退；目前服务端常省略 trans 翻译轨）。
// lyricMusicuURL 是 QQ 当前的 GetPlayLyricInfo 接口，可返回 QRC 逐字歌词、翻译与音译。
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

type lyricMusicuData struct {
	QRC   int    `json:"qrc"`
	Crypt int    `json:"crypt"`
	Lyric string `json:"lyric"`
	Trans string `json:"trans"`
	Roma  string `json:"roma"`
}

type lyricMusicuResponse struct {
	Code  *int `json:"code"`
	Lyric struct {
		Code *int            `json:"code"`
		Data lyricMusicuData `json:"data"`
	} `json:"lyric"`
}

// Lyrics 取一首歌的歌词。优先调用 musicu GetPlayLyricInfo（请求 QRC 逐字歌词、翻译与音译），
// QRC 解密失败或为空时回退到普通 Base64 LRC，再不行回退到旧版 fcg_query_lyric_new.fcg。
func (c *Client) Lyrics(ctx context.Context, t music.Track) (*music.Lyrics, error) {
	if got, err := c.fetchLyricsMusicu(ctx, t); err == nil && got != nil && len(got.Lines) > 0 {
		return got, nil
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	main, trans, err := c.fetchLyricsLegacy(ctx, t)
	if err != nil {
		return nil, err
	}
	return buildLyrics(main, trans, "")
}

func cleanQQSongMid(id string) string {
	id = strings.TrimSpace(id)
	if mid, _, ok := strings.Cut(id, "|"); ok {
		return strings.TrimSpace(mid)
	}
	return id
}

func (c *Client) fetchLyricsMusicu(ctx context.Context, t music.Track) (*music.Lyrics, error) {
	songID := parseSongNumber(t.Extra[SongNumberKey])
	songMID := cleanQQSongMid(t.ID)

	data, err := c.fetchLyricsMusicuRaw(ctx, songID, songMID, true)
	if err == nil && strings.TrimSpace(data.Lyric) == "" && songID != 0 {
		data, err = c.fetchLyricsMusicuRaw(ctx, 0, songMID, true)
	}
	if err != nil {
		return nil, err
	}
	if got, ok := parseMusicuLyricsData(data); ok {
		return got, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// If QRC payload was unreadable or empty, ask musicu again for plain LRC.
	if data.QRC == 1 || lyrics.IsHexEncoded(data.Lyric) {
		plain, err := c.fetchLyricsMusicuRaw(ctx, songID, songMID, false)
		if err == nil && strings.TrimSpace(plain.Lyric) == "" && songID != 0 {
			plain, err = c.fetchLyricsMusicuRaw(ctx, 0, songMID, false)
		}
		if err != nil {
			return nil, err
		}
		if got, ok := parseMusicuLyricsData(plain); ok {
			return got, nil
		}
	}
	return &music.Lyrics{}, nil
}

func (c *Client) fetchLyricsMusicuRaw(ctx context.Context, songID int64, songMID string, wantQRC bool) (lyricMusicuData, error) {
	qrcFlag := 0
	if wantQRC {
		qrcFlag = 1
	}
	payload := map[string]any{
		"comm": map[string]any{"ct": 24, "cv": 0},
		"lyric": map[string]any{
			"module": "music.musichallSong.PlayLyricInfo",
			"method": "GetPlayLyricInfo",
			"param": map[string]any{
				"songID":  songID,
				"songMID": songMID,
				"qrc":     qrcFlag,
				"trans":   1,
				"roma":    1,
				"crypt":   0,
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return lyricMusicuData{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, lyricMusicuURL, bytes.NewReader(body))
	if err != nil {
		return lyricMusicuData{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://y.qq.com/")

	res, err := c.http().Do(req)
	if err != nil {
		return lyricMusicuData{}, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return lyricMusicuData{}, fmt.Errorf("qq: 歌词 musicu HTTP %d", res.StatusCode)
	}
	var parsed lyricMusicuResponse
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return lyricMusicuData{}, fmt.Errorf("qq: 歌词 musicu 返回不是 JSON（HTTP %d）", res.StatusCode)
	}
	if (parsed.Code != nil && *parsed.Code != 0) || parsed.Lyric.Code == nil || *parsed.Lyric.Code != 0 {
		top, code := 0, -1
		if parsed.Code != nil {
			top = *parsed.Code
		}
		if parsed.Lyric.Code != nil {
			code = *parsed.Lyric.Code
		}
		return lyricMusicuData{}, fmt.Errorf("qq: 歌词 musicu code %d/%d", top, code)
	}
	return parsed.Lyric.Data, nil
}

func decodeMusicuTrack(raw string) (text string, isQRC bool, err error) {
	if strings.TrimSpace(raw) == "" {
		return "", false, nil
	}
	if lyrics.IsHexEncoded(raw) {
		decoded, err := lyrics.DecodeQRCHex(raw)
		return decoded, true, err
	}
	decoded, err := decodeBase64Text(raw)
	return decoded, false, err
}

func parseMusicuLyricsData(data lyricMusicuData) (*music.Lyrics, bool) {
	mainRaw := strings.TrimSpace(data.Lyric)
	if mainRaw == "" {
		return nil, false
	}
	mainText, isQRC, err := decodeMusicuTrack(mainRaw)
	if err != nil || strings.TrimSpace(mainText) == "" {
		return nil, false
	}
	transText, _, err := decodeMusicuTrack(data.Trans)
	if err != nil {
		transText = ""
	}
	romaText, romaQRC, err := decodeMusicuTrack(data.Roma)
	if err != nil {
		romaText = ""
	} else if romaQRC {
		romaText = lyrics.ParseQRCRoman(romaText)
	}
	if isQRC || data.QRC == 1 {
		parsed := lyrics.ParseQRC(mainText)
		if len(parsed) == 0 {
			return nil, false
		}
		return buildQRCLyrics(parsed, transText, romaText), true
	}
	got, err := buildLyrics(mainText, transText, romaText)
	if err != nil || got == nil || len(got.Lines) == 0 {
		return nil, false
	}
	return got, true
}

func buildQRCLyrics(lines []lyrics.Line, trans, roma string) *music.Lyrics {
	out := &music.Lyrics{Lines: make([]music.LyricLine, 0, len(lines))}
	for _, ln := range lines {
		var words []music.LyricWord
		if ln.Timed && len(ln.Words) > 0 {
			words = make([]music.LyricWord, 0, len(ln.Words))
			for _, w := range ln.Words {
				dur := w.End - w.Start
				if dur < 0 {
					dur = 0
				}
				words = append(words, music.LyricWord{
					At:       w.Start,
					Duration: dur,
					Text:     w.Text,
				})
			}
		}
		out.Lines = append(out.Lines, music.LyricLine{
			At:    ln.At,
			Text:  ln.Text,
			Trans: ln.Translation,
			Roma:  ln.Roman,
			Words: words,
		})
	}
	if cleaned := stripTranslationNotices(trans); strings.TrimSpace(cleaned) != "" {
		lrc.AttachTranslation(out, cleaned)
	}
	if strings.TrimSpace(roma) != "" {
		attachRoman(out, roma)
	}
	return out
}

func (c *Client) fetchLyricsLegacy(ctx context.Context, t music.Track) (string, string, error) {
	songMID := cleanQQSongMid(t.ID)
	q := url.Values{
		"songmid":     {songMID},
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

func buildLyrics(main, trans, roma string) (*music.Lyrics, error) {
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
	if strings.TrimSpace(roma) != "" {
		attachRoman(got, roma)
	}
	return got, nil
}

// attachRoman 把音译轨按精确或 ±1500ms 模糊时间戳并入 Roma 字段。
func attachRoman(got *music.Lyrics, raw string) {
	if got == nil || len(got.Lines) == 0 || strings.TrimSpace(raw) == "" {
		return
	}
	parsed, err := lrc.Parse(raw)
	if err != nil || parsed == nil {
		return
	}
	filtered := make([]music.LyricLine, 0, len(parsed.Lines))
	for _, ln := range parsed.Lines {
		txt := strings.TrimSpace(ln.Text)
		if txt == "" || txt == "//" {
			continue
		}
		ln.Text = txt
		filtered = append(filtered, ln)
	}
	if len(filtered) == 0 {
		return
	}
	usedIdx := make([]bool, len(filtered))
	byAt := make(map[time.Duration][]int, len(filtered))
	for idx, ln := range filtered {
		byAt[ln.At] = append(byAt[ln.At], idx)
	}
	for i := range got.Lines {
		list, ok := byAt[got.Lines[i].At]
		if !ok {
			continue
		}
		for _, idx := range list {
			if !usedIdx[idx] {
				got.Lines[i].Roma = filtered[idx].Text
				usedIdx[idx] = true
				break
			}
		}
	}
	const maxDrift = 1500 * time.Millisecond
	for i := range got.Lines {
		if got.Lines[i].Roma != "" {
			continue
		}
		bestIdx := -1
		bestDiff := maxDrift + 1
		for idx, ln := range filtered {
			if usedIdx[idx] {
				continue
			}
			diff := ln.At - got.Lines[i].At
			if diff < 0 {
				diff = -diff
			}
			if diff <= maxDrift && diff < bestDiff {
				bestDiff = diff
				bestIdx = idx
			}
		}
		if bestIdx >= 0 {
			got.Lines[i].Roma = filtered[bestIdx].Text
			usedIdx[bestIdx] = true
		}
	}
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
