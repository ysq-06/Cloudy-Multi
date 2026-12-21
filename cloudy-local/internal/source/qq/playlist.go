package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"netease-music-mygo/internal/legacymusic"
)

// QQ 的歌单与榜单走两套不同的接口：
//   - 歌单详情：musicu.fcg 的 uniform_get_Dissinfo（POST，要 cookie）
//   - 榜单：老的 fcg_v8_toplist_cp.fcg（GET，只要 Referer）
// 榜单的模块化接口（musicToplist.ToplistInfoServer）已经不通，所以用老接口。

var (
	// playlistURL 是歌单详情。
	playlistURL = "https://u.y.qq.com/cgi-bin/musicu.fcg"
	// toplistURL 是榜单详情。
	toplistURL = "https://c.y.qq.com/v8/fcg-bin/fcg_v8_toplist_cp.fcg"
)

// chartIDs 是确认可用的榜单。名字以接口返回的 ListName 为准，
// 这里只是顺序，失败的直接跳过（QQ 时不时下线一个榜）。
var chartIDs = []int{26, 27, 62, 4, 5, 6, 16, 17, 58}

// looseInt 接受数字或字符串：QQ 的同一字段在接口之间两种都出现过
// （topinfo.topID 是字符串，total_song_num 是数字）。解析不了就当 0，
// 这些字段只用于展示，不值得为它整条失败。
type looseInt int

func (n *looseInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*n = 0
		return nil
	}
	*n = looseInt(v)
	return nil
}

// qqSong 兼容两个接口的字段差异：歌单用 name/mid，
// 榜单用 songname/songmid 并且多包一层 data。
type qqSong struct {
	ID       songNumber `json:"id"`
	SongID   songNumber `json:"songid"`
	Mid      string     `json:"mid"`
	SongMid  string     `json:"songmid"`
	Name     string     `json:"name"`
	SongName string     `json:"songname"`
	Title    string     `json:"title"`
	Interval looseInt   `json:"interval"`

	Singer []struct {
		Name string `json:"name"`
		Mid  string `json:"mid"`
	} `json:"singer"`

	Album struct {
		Name string `json:"name"`
		Mid  string `json:"mid"`
	} `json:"album"`
	AlbumName string `json:"albumname"`
	AlbumMid  string `json:"albummid"`

	// 榜单把歌曲包在 data 里，歌单是平的。
	Data *qqSong `json:"data"`
}

// mid 取得歌曲的 mid，两个接口字段不同。
func (s qqSong) mid() string {
	if s.Mid != "" {
		return s.Mid
	}
	return s.SongMid
}

func (s qqSong) name() string {
	switch {
	case s.Name != "":
		return s.Name
	case s.SongName != "":
		return s.SongName
	default:
		return s.Title
	}
}

func (s qqSong) album() string {
	if s.Album.Name != "" {
		return s.Album.Name
	}
	return s.AlbumName
}

// unwrap 把榜单的 data 层剥掉。
func (s qqSong) unwrap() qqSong {
	if s.Data != nil {
		return *s.Data
	}
	return s
}

func (s qqSong) track() music.Track {
	// 歌单用 album.mid，旧版榜单用 albummid。
	albumMid := s.Album.Mid
	if albumMid == "" {
		albumMid = s.AlbumMid
	}
	artists := make([]string, 0, len(s.Singer))
	mids := make([]string, 0, len(s.Singer))
	hasMid := false
	for _, a := range s.Singer {
		if a.Name != "" {
			artists = append(artists, a.Name)
			mid := strings.TrimSpace(a.Mid)
			mids = append(mids, mid)
			if mid != "" {
				hasMid = true
			}
		}
	}
	var extra map[string]string
	if albumMid != "" {
		extra = map[string]string{"album_mid": albumMid}
	}
	if hasMid {
		if extra == nil {
			extra = make(map[string]string)
		}
		extra["artist_mids"] = strings.Join(mids, "\x1f")
	}
	return music.Track{
		Source:   "qq",
		ID:       s.mid(),
		Name:     s.name(),
		Artists:  artists,
		Album:    s.album(),
		Duration: time.Duration(s.Interval) * time.Second,
		Cover:    albumCover(albumMid),
		Extra:    withSongNumber(extra, s.ID, s.SongID),
	}
}

// Playlist 取歌单信息与前 limit 首歌（music.PlaylistSource）。
func (c *Client) Playlist(ctx context.Context, id string, limit int) (*music.Playlist, []music.Track, error) {
	return c.playlistPage(ctx, id, 0, limit)
}

func (c *Client) playlistPage(ctx context.Context, id string, offset, limit int) (*music.Playlist, []music.Track, error) {
	disstid, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil, nil, fmt.Errorf("qq: 歌单 ID 不是数字：%q", id)
	}
	if limit <= 0 {
		limit = 100
	}
	// 榜单和歌单是两个接口：榜单用 topid，歌单用 disstid。
	// 榜单 id 都是两位数，歌单 id 是十位数，不会混。
	if isChartID(int(disstid)) {
		return c.chartDetail(ctx, int(disstid), limit)
	}
	body := map[string]any{
		"comm": map[string]any{"ct": 24, "cv": 0},
		"req_1": map[string]any{
			"module": "music.srfDissInfo.aiDissInfo",
			"method": "uniform_get_Dissinfo",
			"param": map[string]any{
				"disstid": disstid, "enc_host_uin": "", "tag": 1,
				"userinfo": 1, "song_begin": offset, "song_num": limit,
			},
		},
	}
	var res struct {
		Req1 struct {
			Code int `json:"code"`
			Data struct {
				Code    int `json:"code"`
				DirInfo struct {
					ID        int64   `json:"id"`
					Title     string  `json:"title"`
					PicURL    string  `json:"picurl"`
					Desc      string  `json:"desc"`
					SongNum   int     `json:"songnum"`
					ListenNum float64 `json:"listennum"`
					Creator   struct {
						Nick string `json:"nick"`
					} `json:"creator"`
				} `json:"dirinfo"`
				SongList []qqSong `json:"songlist"`
			} `json:"data"`
		} `json:"req_1"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return nil, nil, err
	}
	if res.Req1.Code != 0 || res.Req1.Data.Code != 0 {
		return nil, nil, fmt.Errorf("qq: 歌单 code %d/%d", res.Req1.Code, res.Req1.Data.Code)
	}
	d := res.Req1.Data.DirInfo
	pl := &music.Playlist{
		Source: "qq",
		ID:     strconv.FormatInt(d.ID, 10),
		Name:   d.Title,
		Cover:  d.PicURL,
		Count:  d.SongNum,
		Owner:  d.Creator.Nick,
	}
	tracks := make([]music.Track, 0, len(res.Req1.Data.SongList))
	for _, s := range res.Req1.Data.SongList {
		s = s.unwrap()
		if s.mid() == "" {
			continue
		}
		tracks = append(tracks, s.track())
	}
	return pl, tracks, nil
}

// Charts 返回可用的榜单，每个带前三首（music.ChartSource）。
func (c *Client) Charts(ctx context.Context) ([]music.Playlist, error) {
	out := make([]music.Playlist, 0, len(chartIDs))
	var firstErr error
	for _, id := range chartIDs {
		pl, _, err := c.chartDetail(ctx, id, 3)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue // 某个榜下线了不影响别的
		}
		if pl.Name == "" || pl.Count == 0 {
			continue
		}
		out = append(out, *pl)
	}
	if len(out) == 0 {
		if firstErr == nil {
			firstErr = fmt.Errorf("qq: 没有可用的榜单")
		}
		return nil, firstErr
	}
	return out, nil
}

// isChartID 判断一个 id 是不是榜单。
func isChartID(id int) bool {
	for _, c := range chartIDs {
		if c == id {
			return true
		}
	}
	return false
}

// chartDetail 取一个榜单的前 songNum 首。
// 传 3 时就是发现页卡片上的预览。
func (c *Client) chartDetail(ctx context.Context, topID, songNum int) (*music.Playlist, []music.Track, error) {
	q := url.Values{
		"topid":      {strconv.Itoa(topID)},
		"format":     {"json"},
		"page":       {"detail"},
		"tpl":        {"3"},
		"type":       {"top"},
		"song_begin": {"0"},
		"song_num":   {strconv.Itoa(songNum)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, toplistURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://y.qq.com/")
	if cookie := c.requestCookie(); cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	res, err := c.http().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("qq: 榜单 HTTP %d", res.StatusCode)
	}
	var parsed struct {
		Code    int `json:"code"`
		TopInfo struct {
			ListName string `json:"ListName"`
			Pic      string `json:"pic"`
		} `json:"topinfo"`
		TotalSongNum looseInt `json:"total_song_num"`
		SongList     []qqSong `json:"songlist"`
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		snippet := string(body)
		if len(snippet) > 120 {
			snippet = snippet[:120]
		}
		return nil, nil, fmt.Errorf("qq: 榜单解析失败（HTTP %d）：%v；正文 %q", res.StatusCode, err, snippet)
	}
	if parsed.Code != 0 {
		return nil, nil, fmt.Errorf("qq: 榜单 code %d", parsed.Code)
	}
	pl := &music.Playlist{
		Source: "qq",
		ID:     strconv.Itoa(topID),
		Name:   parsed.TopInfo.ListName,
		Cover:  parsed.TopInfo.Pic,
		Count:  int(parsed.TotalSongNum),
		Update: "每日更新",
	}
	tracks := make([]music.Track, 0, len(parsed.SongList))
	for _, s := range parsed.SongList {
		s = s.unwrap()
		if s.mid() == "" {
			continue
		}
		t := s.track()
		tracks = append(tracks, t)
		// 卡片上只放前三行；打开榜单时取的是整页，别把预览撑成几百行。
		if len(pl.Preview) < 3 {
			pl.Preview = append(pl.Preview, music.PreviewLine{
				Name:   t.Name,
				Artist: strings.Join(t.Artists, "/"),
			})
		}
	}
	return pl, tracks, nil
}

// postJSON 发一个 JSON POST 并解回。
func (c *Client) postJSON(ctx context.Context, rawURL string, body map[string]any, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("User-Agent", userAgent)
	if cookie := c.requestCookie(); cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	res, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("qq: HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("qq: 返回不是 JSON（HTTP %d）", res.StatusCode)
	}
	return nil
}

var (
	_ music.PlaylistSource = (*Client)(nil)
	_ music.ChartSource    = (*Client)(nil)
)
