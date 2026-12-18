package qq

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"netease-music-mygo/internal/legacymusic"
)

// DailySongs returns the signed-in QQ Music account's daily recommended songs
// (`dirid=202`, `optype=3`). Returns music.ErrNoPermission when unauthenticated.
func (c *Client) DailySongs(ctx context.Context) ([]music.Track, error) {
	comm, _, err := c.musicuComm()
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.srfDissInfo.aiDissInfo",
			"method": "uniform_get_Dissinfo",
			"param": map[string]any{
				"dirid":    202,
				"optype":   3,
				"tag":      1,
				"userinfo": 0,
				"pic_dpi":  300,
			},
		},
	}
	var res struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				Code     int      `json:"code"`
				SongList []qqSong `json:"songlist"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return nil, err
	}
	if res.Code != 0 || res.Req0.Code != 0 || res.Req0.Data.Code != 0 {
		return nil, fmt.Errorf("qq: 每日推荐 code %d/%d/%d", res.Code, res.Req0.Code, res.Req0.Data.Code)
	}
	tracks := make([]music.Track, 0, len(res.Req0.Data.SongList))
	for _, s := range res.Req0.Data.SongList {
		s = s.unwrap()
		if s.mid() == "" {
			continue
		}
		tracks = append(tracks, s.track())
	}
	return tracks, nil
}

// RecommendedPlaylists returns QQ Music PlaylistSquare recommended playlists
// (`GetRecommendFeed`). Attaches signed-in credentials when present and falls
// back to anonymous feed requests otherwise.
func (c *Client) RecommendedPlaylists(ctx context.Context, limit int) ([]music.Playlist, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 60 {
		limit = 60
	}
	comm, _, err := c.musicuComm()
	if err != nil {
		comm = map[string]any{"format": "json", "ct": 24, "cv": 0}
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.playlist.PlaylistSquare",
			"method": "GetRecommendFeed",
			"param": map[string]any{
				"From": 0,
				"Size": limit,
			},
		},
	}
	var res struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				List []struct {
					Playlist struct {
						Basic struct {
							TID     int64    `json:"tid"`
							Title   string   `json:"title"`
							Desc    string   `json:"desc"`
							SongCnt looseInt `json:"song_cnt"`
							Cover   struct {
								DefaultURL string `json:"default_url"`
								BigURL     string `json:"big_url"`
								MediumURL  string `json:"medium_url"`
								SmallURL   string `json:"small_url"`
							} `json:"cover"`
							Creator struct {
								Nick string `json:"nick"`
							} `json:"creator"`
						} `json:"basic"`
					} `json:"Playlist"`
				} `json:"List"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return nil, err
	}
	if res.Code != 0 || res.Req0.Code != 0 {
		return nil, fmt.Errorf("qq: 推荐歌单 code %d/%d", res.Code, res.Req0.Code)
	}
	out := make([]music.Playlist, 0, len(res.Req0.Data.List))
	for _, entry := range res.Req0.Data.List {
		b := entry.Playlist.Basic
		if b.TID <= 0 {
			continue
		}
		cover := firstNonEmptyTrimmed(b.Cover.DefaultURL, b.Cover.BigURL, b.Cover.MediumURL, b.Cover.SmallURL)
		out = append(out, music.Playlist{
			Source: "qq",
			ID:     strconv.FormatInt(b.TID, 10),
			Name:   strings.TrimSpace(b.Title),
			Cover:  cover,
			Count:  int(b.SongCnt),
			Owner:  strings.TrimSpace(b.Creator.Nick),
			Update: "QQ 音乐",
		})
	}
	return out, nil
}

func firstNonEmptyTrimmed(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
