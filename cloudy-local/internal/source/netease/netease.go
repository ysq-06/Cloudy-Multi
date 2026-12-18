// Package netease 把 Cloudy 自己的 internal/netease 适配成 music.Provider。
//
// 它不重新实现 eapi，也不碰 cookie：加密、登录态、风控回退都沿用 Cloudy 的那一套，
// 这里只做三层翻译——搜索、取流、歌词。
package netease

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/legacymusic/lrc"
	ncm "netease-music-mygo/internal/netease"
)

// Client 是网易云源。它没有自己的会话：登录态在 internal/netease 里，
// 由 Cloudy 的登录流程维护。
type Client struct{}

// New 建一个网易云源。
func New() *Client { return &Client{} }

func (c *Client) Name() music.Source { return "netease" }

// Search 把 Cloudy 的 Track 翻成中性模型。
func (c *Client) Search(ctx context.Context, query string, kind music.Kind, limit int) ([]music.Track, error) {
	if kind != music.KindSong {
		return nil, music.ErrNotSupported
	}
	if limit <= 0 {
		limit = 10
	}
	tracks, err := ncm.Search(query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]music.Track, 0, len(tracks))
	for _, t := range tracks {
		artists := make([]string, 0, len(t.Artists))
		for _, a := range t.Artists {
			if a.Name != "" {
				artists = append(artists, a.Name)
			}
		}
		out = append(out, music.Track{
			Source:   "netease",
			ID:       strconv.FormatInt(t.ID, 10),
			Name:     t.Name,
			Artists:  artists,
			Album:    t.Album.Name,
			Cover:    t.Album.PicURL,
			Duration: time.Duration(t.Duration) * time.Millisecond,
			Extra: map[string]string{
				// fee 决定能不能播：0 免费，1 会员，8 低音质免费。
				"fee": strconv.Itoa(t.Fee),
			},
		})
	}
	return out, nil
}

// Stream 取播放地址。Cloudy 的 ErrUnavailable 表示这首歌听不了
// （没版权、或账号没权限），对应契约里的 ErrNoPermission。
func (c *Client) Stream(ctx context.Context, t music.Track, q music.Quality) (*music.Stream, error) {
	id, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("netease: 无法解析 ID %q", t.ID)
	}
	st, err := ncm.SongURLContext(ctx, id, level(q))
	if err != nil {
		if errors.Is(err, ncm.ErrUnavailable) {
			return nil, music.ErrNoPermission
		}
		return nil, err
	}
	if st == nil || strings.TrimSpace(st.URL) == "" {
		return nil, music.ErrNoPermission
	}
	return &music.Stream{URL: st.URL, Format: st.Type, Quality: q}, nil
}

// Lyrics 取歌词。Cloudy 直接给 LRC 与翻译两段文本，解析交给共用解析器。
func (c *Client) Lyrics(ctx context.Context, t music.Track) (*music.Lyrics, error) {
	id, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("netease: 无法解析 ID %q", t.ID)
	}
	main, trans, _, err := ncm.Lyrics(id)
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
	lrc.AttachTranslation(got, trans)
	return got, nil
}

// LyricTexts 取完整歌词原文（含 YRC 逐字与罗马音），供多源桥保留逐字时间轴。
func (c *Client) LyricTexts(_ context.Context, t music.Track) (ncm.LyricTexts, error) {
	id, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil {
		return ncm.LyricTexts{}, fmt.Errorf("netease: 无法解析 ID %q", t.ID)
	}
	return ncm.LyricsWithRoman(id)
}

// Playlists 需要用户 uid，属 M2/P1 范围。
func (c *Client) Playlists(context.Context) ([]music.Playlist, error) {
	return nil, music.ErrNotSupported
}

func (c *Client) PlaylistTracks(context.Context, music.Playlist) ([]music.Track, error) {
	return nil, music.ErrNotSupported
}

// level 把中性音质映射到 Cloudy 的 level 参数。
func level(q music.Quality) string {
	switch q {
	case music.QualityHigh:
		return "exhigh"
	case music.QualityLossless:
		return "lossless"
	default:
		return "standard"
	}
}

var _ music.Provider = (*Client)(nil)
