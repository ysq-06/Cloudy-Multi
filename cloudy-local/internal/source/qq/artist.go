package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"netease-music-mygo/internal/legacymusic"
)

// Artist 表示 QQ 音乐搜索返回的一位歌手。
type Artist struct {
	Mid     string
	Name    string
	PicURL  string
	SongNum int
	Works   []string
}

// maxSearchArtistsPerPage caps QQ's DoSearchForQQMusicDesktop(search_type=1) page size.
// Server requests with num_per_page >= 50 silently return an empty singer list.
const maxSearchArtistsPerPage = 30

type rawSingerEntry struct {
	SingerMID  string   `json:"singerMID"`
	SingerMidL string   `json:"singer_mid"`
	Mid        string   `json:"mid"`
	SingerName string   `json:"singerName"`
	SingerN_L  string   `json:"singer_name"`
	Name       string   `json:"name"`
	SingerPic  string   `json:"singerPic"`
	SingerP_L  string   `json:"singer_pic"`
	SongNum    looseInt `json:"songNum"`
	SongNumL   looseInt `json:"song_num"`
}

// SearchArtists 按关键字搜索 QQ 音乐歌手（search_type=1），兼容桌面端与 Lite 端返回并自动回退。
// offset 为零基结果下标，内部换算为 1 起算的 page_num。
func (c *Client) SearchArtists(ctx context.Context, query string, limit, offset int) ([]Artist, error) {
	if limit <= 0 {
		limit = 10
	} else if limit > maxSearchArtistsPerPage {
		limit = maxSearchArtistsPerPage
	}
	if offset < 0 {
		offset = 0
	}
	page := offset/limit + 1

	queryMode := func(useDesktop bool) ([]Artist, int, error) {
		var reply struct {
			Req struct {
				Code int `json:"code"`
				Data struct {
					Body struct {
						Singer json.RawMessage `json:"singer"`
					} `json:"body"`
				} `json:"data"`
			} `json:"req"`
		}
		if err := c.postSearchRaw(ctx, useDesktop, query, 1, limit, page, &reply); err != nil {
			return nil, 0, err
		}
		if reply.Req.Code != 0 {
			return nil, reply.Req.Code, nil
		}
		var list []rawSingerEntry
		var obj struct {
			List []rawSingerEntry `json:"list"`
		}
		if json.Unmarshal(reply.Req.Data.Body.Singer, &obj) == nil && len(obj.List) > 0 {
			list = obj.List
		} else {
			_ = json.Unmarshal(reply.Req.Data.Body.Singer, &list)
		}
		out := make([]Artist, 0, len(list))
		for _, s := range list {
			mid := firstNonEmpty(s.SingerMID, s.SingerMidL, s.Mid)
			name := firstNonEmpty(s.SingerName, s.SingerN_L, s.Name)
			if mid == "" || name == "" {
				continue
			}
			pic := firstNonEmpty(s.SingerPic, s.SingerP_L)
			if pic == "" {
				pic = artistCover(mid)
			}
			n := int(s.SongNum)
			if n == 0 {
				n = int(s.SongNumL)
			}
			out = append(out, Artist{
				Mid:     mid,
				Name:    name,
				PicURL:  pic,
				SongNum: n,
			})
		}
		return out, 0, nil
	}

	items, code, err := queryMode(true)
	if err == nil && code == 0 && len(items) > 0 {
		return items, nil
	}
	alt, altCode, altErr := queryMode(false)
	if altErr == nil && altCode == 0 && len(alt) > 0 {
		return alt, nil
	}
	if err == nil && code == 0 {
		return items, nil
	}
	if altErr == nil && altCode == 0 {
		return alt, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("qq: 歌手搜索返回 code %d", code)
}

// ArtistSongs 取一位歌手的歌曲分页，latest 为 true 时按最新排序，否则按热门排序。
func (c *Client) ArtistSongs(ctx context.Context, mid string, limit, offset int, latest bool) ([]music.Track, int, error) {
	mid = strings.TrimSpace(mid)
	if mid == "" {
		return nil, 0, fmt.Errorf("qq: 歌手 mid 为空")
	}
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	order := 1
	if latest {
		order = 2
	}

	comm := map[string]any{"ct": 24, "cv": 0}
	if uin, key, ok := c.credentials(); ok {
		comm["uin"] = uin
		comm["authst"] = key
	}
	body := map[string]any{
		"comm": comm,
		"req": map[string]any{
			"module": "musichall.song_list_server",
			"method": "GetSingerSongList",
			"param": map[string]any{
				"singerMid": mid,
				"order":     order,
				"num":       limit,
				"begin":     offset,
			},
		},
	}

	var reply struct {
		Req struct {
			Code int `json:"code"`
			Data struct {
				TotalNum looseInt `json:"totalNum"`
				SongList []struct {
					SongInfo qqSong `json:"songInfo"`
				} `json:"songList"`
			} `json:"data"`
		} `json:"req"`
	}
	if err := c.postJSON(ctx, searchURL, body, &reply); err != nil {
		return nil, 0, err
	}
	if reply.Req.Code != 0 {
		return nil, 0, fmt.Errorf("qq: 歌手歌曲返回 code %d", reply.Req.Code)
	}

	d := reply.Req.Data
	out := make([]music.Track, 0, len(d.SongList))
	for _, item := range d.SongList {
		if t := item.SongInfo.track(); t.ID != "" {
			out = append(out, t)
		}
	}
	return out, int(d.TotalNum), nil
}

// ArtistCover returns the canonical QQ Music portrait URL for an artist MID.
func ArtistCover(mid string) string {
	return artistCover(mid)
}

// SetSearchURLForTest swaps searchURL for cross-package unit tests and returns the old URL.
func SetSearchURLForTest(u string) string {
	old := searchURL
	searchURL = u
	return old
}

func artistCover(mid string) string {
	if mid == "" {
		return ""
	}
	return "https://y.gtimg.cn/music/photo_new/T001R500x500M000" + mid + ".jpg"
}
