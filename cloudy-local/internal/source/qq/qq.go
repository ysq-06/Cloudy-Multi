package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/legacymusic"
)

// 端点做成变量，测试可以指向 httptest。
const (
	defaultProfileURL       = "https://c.y.qq.com/rsc/fcgi-bin/fcg_get_profile_homepage.fcg"
	defaultProfileMusicuURL = "https://u.y.qq.com/cgi-bin/musicu.fcg"
)

var (
	searchURL        = "https://u.y.qq.com/cgi-bin/musicu.fcg"
	streamURL        = "https://u6.y.qq.com/cgi-bin/musics.fcg"
	profileURL       = defaultProfileURL
	profileMusicuURL = defaultProfileMusicuURL
)

// Client 是 QQ 音乐源。零值时用默认 HTTP 客户端。
type Client struct {
	// Cookie 是网页登录后的 cookie 串，来自 MUSIC3_QQ_COOKIE。
	Cookie       string
	HTTP         *http.Client
	cookieMu     sync.RWMutex
	cookieExpiry time.Time
	nick         string
	avatarURL    string
}

// New 用一个 cookie 建源；cookie 可以为空，表示匿名。
func New(cookie string) *Client { return &Client{Cookie: cookie} }

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *Client) Name() music.Source { return "qq" }

func (c *Client) Search(ctx context.Context, query string, kind music.Kind, limit int) ([]music.Track, error) {
	return c.SearchPage(ctx, query, kind, limit, 0)
}

// SearchPage returns one page of song matches. offset is a zero-based result index.
func (c *Client) SearchPage(ctx context.Context, query string, kind music.Kind, limit, offset int) ([]music.Track, error) {
	if kind != music.KindSong {
		return nil, music.ErrNotSupported
	}
	if limit <= 0 {
		limit = 10
	}
	if offset < 0 {
		offset = 0
	}
	_, _, haveLogin := c.credentials()
	reqLimit := limit
	if !haveLogin && reqLimit > 30 {
		// Lite 搜索单页超过 30 条时服务端常直接截断返回空结果。
		reqLimit = 30
	}
	tracks, code, err := c.searchSongsOnce(ctx, query, reqLimit, offset, haveLogin)
	if err == nil && code == 0 && len(tracks) > 0 {
		return tracks, nil
	}
	// 匿名 Lite 偶发空结果或 2001 限流时，回退一次桌面端搜索（反之亦然）。
	if !haveLogin && (err == nil || code != 0) {
		if fbTracks, fbCode, fbErr := c.searchSongsOnce(ctx, query, min(reqLimit, 30), offset, true); fbErr == nil && fbCode == 0 && len(fbTracks) > 0 {
			return fbTracks, nil
		}
	} else if haveLogin && ((err == nil && len(tracks) == 0) || code == 2001) {
		if fbTracks, fbCode, fbErr := c.searchSongsOnce(ctx, query, min(reqLimit, 30), offset, false); fbErr == nil && fbCode == 0 && len(fbTracks) > 0 {
			return fbTracks, nil
		}
	}
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("qq: 搜索返回 code %d", code)
	}
	return tracks, nil
}

func (c *Client) searchSongsOnce(ctx context.Context, query string, limit, offset int, useDesktop bool) ([]music.Track, int, error) {
	page := offset/limit + 1
	// 带登录态时走桌面版搜索；匿名时改用 Lite 客户端 + search_type=7。
	// Rhine 插件实测：匿名搜歌用桌面版常被 2001 拦，Lite 的 7 能绕过。
	// 注意匿名与登录的响应结构不同（song.list vs item_song），下面分别解析。
	uin, key, haveLogin := c.credentials()
	method := "DoSearchForQQMusicDesktop"
	comm := map[string]any{"ct": "19", "cv": "1859", "uin": "0"}
	searchType := 0
	param := map[string]any{
		"grp": 1, "num_per_page": limit, "page_num": page,
		"query": query, "search_type": 0,
	}
	if useDesktop {
		if haveLogin {
			comm["uin"] = uin
			comm["authst"] = key
		}
	} else {
		method = "DoSearchForQQMusicLite"
		searchType = 7
		comm = map[string]any{
			"ct": 11, "cv": "1003006", "v": "1003006",
			"tmeAppID": "qqmusiclight", "nettype": "NETWORK_WIFI",
			"udid": "0", "uid": "0",
		}
		param = map[string]any{
			"search_id": searchID(), "remoteplace": "search.android.keyboard",
			"query": query, "search_type": searchType,
			"num_per_page": limit, "page_num": page,
			"highlight": 0, "nqc_flag": 0, "page_id": 1, "grp": 1,
		}
	}
	body := map[string]any{
		"comm": comm,
		"req": map[string]any{
			"method": method,
			"module": "music.search.SearchCgiService",
			"param":  param,
		},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	type songItem struct {
		ID       songNumber `json:"id"`
		SongID   songNumber `json:"songid"`
		Mid      string     `json:"mid"`
		Title    string     `json:"title"`
		Interval int        `json:"interval"`
		Singer   []struct {
			Name string `json:"name"`
			Mid  string `json:"mid"`
		} `json:"singer"`
		Album struct {
			Name string `json:"name"`
			Mid  string `json:"mid"`
		} `json:"album"`
		File struct {
			MediaMid string `json:"media_mid"`
		} `json:"file"`
	}
	type searchReply struct {
		Req struct {
			Code int `json:"code"`
			Data struct {
				Body struct {
					Song struct {
						List []songItem `json:"list"`
					} `json:"song"`
					// Lite 搜索的结果在 item_song，桌面版在 song.list。
					ItemSong []songItem `json:"item_song"`
				} `json:"body"`
			} `json:"data"`
		} `json:"req"`
	}

	// 2001 是服务端按 IP 的限流，冷却通常比一次退避长：
	// 退避两次（约 1.5s + 3s），尽量在用户这一次搜索里等到恢复。
	var out searchReply
	const rateLimited = 2001
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchURL, strings.NewReader(string(raw)))
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		if useDesktop {
			req.Header.Set("Referer", "https://y.qq.com/n/ryqq/search")
			req.Header.Set("User-Agent", userAgent)
			if haveLogin {
				if cookie := c.requestCookie(); cookie != "" {
					req.Header.Set("Cookie", cookie)
				}
			}
		} else {
			// Lite 客户端的标识，Rhine 插件同款。
			req.Header.Set("User-Agent", "okhttp/3.14.9")
			req.Header.Set("Cookie", "tmeLoginType=-1")
		}
		resp, err := c.http().Do(req)
		if err != nil {
			return nil, 0, err
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return nil, 0, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, 0, fmt.Errorf("qq: 搜索返回 HTTP %d", resp.StatusCode)
		}
		out = searchReply{}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, 0, fmt.Errorf("qq: 搜索结果解析失败: %w", err)
		}
		if out.Req.Code == rateLimited && attempt < 2 {
			select {
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			case <-time.After(searchRetryDelay * time.Duration(1<<attempt)):
			}
			continue
		}
		break
	}
	if out.Req.Code != 0 {
		return nil, out.Req.Code, nil
	}

	list := out.Req.Data.Body.Song.List
	if len(list) == 0 {
		list = out.Req.Data.Body.ItemSong
	}
	tracks := make([]music.Track, 0, len(list))
	for _, s := range list {
		if s.Mid == "" {
			continue
		}
		names := make([]string, 0, len(s.Singer))
		mids := make([]string, 0, len(s.Singer))
		hasMid := false
		for _, g := range s.Singer {
			if g.Name != "" {
				names = append(names, g.Name)
				mid := strings.TrimSpace(g.Mid)
				mids = append(mids, mid)
				if mid != "" {
					hasMid = true
				}
			}
		}
		extra := withSongNumber(map[string]string{"media_mid": mediaMidOf(s.File.MediaMid, s.Mid), "album_mid": s.Album.Mid}, s.ID, s.SongID)
		if hasMid {
			extra["artist_mids"] = strings.Join(mids, "\x1f")
		}
		tracks = append(tracks, music.Track{
			Source:   "qq",
			ID:       s.Mid,
			Name:     s.Title,
			Artists:  names,
			Album:    s.Album.Name,
			Duration: time.Duration(s.Interval) * time.Second,
			Cover:    albumCover(s.Album.Mid),
			Extra:    extra,
		})
	}
	return tracks, 0, nil
}

// SearchAlbumItem represents one QQ album match returned by SearchAlbums.
type SearchAlbumItem struct {
	Mid        string
	Name       string
	Cover      string
	SingerName string
	SingerMid  string
	PublicTime string
}

func (c *Client) postSearchRaw(ctx context.Context, useDesktop bool, query string, searchType, limit, page int, out any) error {
	var comm, reqParam map[string]any
	method := "DoSearchForQQMusicLite"
	if useDesktop {
		method = "DoSearchForQQMusicDesktop"
		comm = map[string]any{"ct": "19", "cv": "1859", "uin": "0"}
		if uin, key, ok := c.credentials(); ok {
			comm["uin"] = uin
			comm["authst"] = key
		}
		reqParam = map[string]any{
			"grp": 1, "num_per_page": limit, "page_num": page,
			"query": query, "search_type": searchType,
		}
	} else {
		comm = map[string]any{
			"ct": 11, "cv": "1003006", "v": "1003006",
			"tmeAppID": "qqmusiclight", "nettype": "NETWORK_WIFI",
			"udid": "0", "uid": "0",
		}
		reqParam = map[string]any{
			"search_id": searchID(), "remoteplace": "search.android.keyboard",
			"query": query, "search_type": searchType,
			"num_per_page": limit, "page_num": page,
			"highlight": 0, "nqc_flag": 0, "page_id": 1, "grp": 1,
		}
	}
	raw, err := json.Marshal(map[string]any{
		"comm": comm,
		"req": map[string]any{
			"module": "music.search.SearchCgiService",
			"method": method,
			"param":  reqParam,
		},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchURL, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if useDesktop {
		req.Header.Set("Referer", "https://y.qq.com/n/ryqq/search")
		req.Header.Set("User-Agent", userAgent)
		if cookie := c.requestCookie(); cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
	} else {
		req.Header.Set("User-Agent", "okhttp/3.14.9")
		req.Header.Set("Cookie", "tmeLoginType=-1")
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("qq: 搜索返回 HTTP %d", resp.StatusCode)
	}
	return json.Unmarshal(data, out)
}

type rawAlbumEntry struct {
	AlbumMID   string `json:"albumMID"`
	AlbumMidL  string `json:"album_mid"`
	Mid        string `json:"mid"`
	AlbumName  string `json:"albumName"`
	AlbumNameL string `json:"album_name"`
	Name       string `json:"name"`
	AlbumPic   string `json:"albumPic"`
	AlbumPicL  string `json:"album_pic"`
	PublicTime string `json:"publicTime"`
	PubTimeL   string `json:"public_time"`
	SingerName string `json:"singerName"`
	SingerN_L  string `json:"singer_name"`
	SingerMID  string `json:"singerMID"`
	SingerM_L  string `json:"singer_mid"`
	SingerList []struct {
		Name string `json:"name"`
		Mid  string `json:"mid"`
	} `json:"singer_list"`
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// SearchAlbums searches QQ Music albums (search_type=2), trying Desktop first
// (or Lite when anonymous/empty) and parsing both album.list and item_album.
func (c *Client) SearchAlbums(ctx context.Context, query string, limit, offset int) ([]SearchAlbumItem, error) {
	if limit <= 0 {
		limit = 20
	} else if limit > maxSearchArtistsPerPage {
		limit = maxSearchArtistsPerPage
	}
	if offset < 0 {
		offset = 0
	}
	page := offset/limit + 1
	queryMode := func(useDesktop bool) ([]SearchAlbumItem, int, error) {
		var reply struct {
			Req struct {
				Code int `json:"code"`
				Data struct {
					Body struct {
						Album struct {
							List []rawAlbumEntry `json:"list"`
						} `json:"album"`
						ItemAlbum []rawAlbumEntry `json:"item_album"`
					} `json:"body"`
				} `json:"data"`
			} `json:"req"`
		}
		if err := c.postSearchRaw(ctx, useDesktop, query, 2, limit, page, &reply); err != nil {
			return nil, 0, err
		}
		if reply.Req.Code != 0 {
			return nil, reply.Req.Code, nil
		}
		list := reply.Req.Data.Body.Album.List
		if len(list) == 0 {
			list = reply.Req.Data.Body.ItemAlbum
		}
		out := make([]SearchAlbumItem, 0, len(list))
		for _, a := range list {
			mid := firstNonEmpty(a.AlbumMID, a.AlbumMidL, a.Mid)
			name := firstNonEmpty(a.AlbumName, a.AlbumNameL, a.Name)
			if mid == "" || name == "" {
				continue
			}
			pic := firstNonEmpty(a.AlbumPic, a.AlbumPicL)
			if pic == "" {
				pic = albumCover(mid)
			}
			sName := firstNonEmpty(a.SingerName, a.SingerN_L)
			sMid := firstNonEmpty(a.SingerMID, a.SingerM_L)
			if sName == "" && len(a.SingerList) > 0 {
				sName = strings.TrimSpace(a.SingerList[0].Name)
				sMid = strings.TrimSpace(a.SingerList[0].Mid)
			}
			out = append(out, SearchAlbumItem{
				Mid:        mid,
				Name:       name,
				Cover:      pic,
				SingerName: sName,
				SingerMid:  sMid,
				PublicTime: firstNonEmpty(a.PublicTime, a.PubTimeL),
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
	return nil, fmt.Errorf("qq: 专辑搜索返回 code %d", code)
}

// SearchPlaylistItem represents one QQ playlist match returned by SearchPlaylists.
type SearchPlaylistItem struct {
	ID    string
	Name  string
	Cover string
	Count int
	Owner string
}

type rawPlaylistEntry struct {
	DissID   string   `json:"dissid"`
	ID       string   `json:"id"`
	DissName string   `json:"dissname"`
	Name     string   `json:"name"`
	ImgURL   string   `json:"imgurl"`
	PicURL   string   `json:"picurl"`
	SongNum  looseInt `json:"song_count"`
	SongCnt  looseInt `json:"songnum"`
	Creator  struct {
		Name string `json:"name"`
		Nick string `json:"nick"`
	} `json:"creator"`
}

// SearchPlaylists searches QQ Music playlists (search_type=3), trying Desktop
// and Lite so both signed-in and anonymous sessions work reliably.
func (c *Client) SearchPlaylists(ctx context.Context, query string, limit, offset int) ([]SearchPlaylistItem, error) {
	if limit <= 0 {
		limit = 20
	} else if limit > maxSearchArtistsPerPage {
		limit = maxSearchArtistsPerPage
	}
	if offset < 0 {
		offset = 0
	}
	page := offset/limit + 1
	queryMode := func(useDesktop bool) ([]SearchPlaylistItem, int, error) {
		var reply struct {
			Req struct {
				Code int `json:"code"`
				Data struct {
					Body struct {
						SongList struct {
							List []rawPlaylistEntry `json:"list"`
						} `json:"songlist"`
						ItemSongList []rawPlaylistEntry `json:"item_songlist"`
					} `json:"body"`
				} `json:"data"`
			} `json:"req"`
		}
		if err := c.postSearchRaw(ctx, useDesktop, query, 3, limit, page, &reply); err != nil {
			return nil, 0, err
		}
		if reply.Req.Code != 0 {
			return nil, reply.Req.Code, nil
		}
		list := reply.Req.Data.Body.SongList.List
		if len(list) == 0 {
			list = reply.Req.Data.Body.ItemSongList
		}
		out := make([]SearchPlaylistItem, 0, len(list))
		for _, s := range list {
			id := firstNonEmpty(s.DissID, s.ID)
			name := firstNonEmpty(s.DissName, s.Name)
			if id == "" || name == "" {
				continue
			}
			cnt := int(s.SongNum)
			if cnt == 0 {
				cnt = int(s.SongCnt)
			}
			out = append(out, SearchPlaylistItem{
				ID:    id,
				Name:  name,
				Cover: firstNonEmpty(s.ImgURL, s.PicURL),
				Count: cnt,
				Owner: firstNonEmpty(s.Creator.Name, s.Creator.Nick),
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
	return nil, fmt.Errorf("qq: 歌单搜索返回 code %d", code)
}

// AlbumSongs fetches an album's tracks and basic metadata by albumMid.
func (c *Client) AlbumSongs(ctx context.Context, albumMid string) (SearchAlbumItem, []music.Track, error) {
	mid := strings.TrimSpace(albumMid)
	if mid == "" {
		return SearchAlbumItem{}, nil, fmt.Errorf("qq: 专辑 mid 为空")
	}
	comm := map[string]any{"ct": 24, "cv": 0}
	if uin, key, ok := c.credentials(); ok {
		comm["uin"] = uin
		comm["authst"] = key
	}
	body := map[string]any{
		"comm": comm,
		"req": map[string]any{
			"module": "music.musichallAlbum.AlbumSongList",
			"method": "GetAlbumSongList",
			"param": map[string]any{
				"albumMid": mid,
				"begin":    0,
				"num":      100,
				"order":    2,
			},
		},
	}
	var reply struct {
		Req struct {
			Code int `json:"code"`
			Data struct {
				AlbumMid string `json:"albumMid"`
				SongList []struct {
					SongInfo qqSong `json:"songInfo"`
				} `json:"songList"`
			} `json:"data"`
		} `json:"req"`
	}
	if err := c.postJSON(ctx, searchURL, body, &reply); err != nil {
		return SearchAlbumItem{}, nil, err
	}
	if reply.Req.Code != 0 {
		return SearchAlbumItem{}, nil, fmt.Errorf("qq: 专辑详情返回 code %d", reply.Req.Code)
	}
	tracks := make([]music.Track, 0, len(reply.Req.Data.SongList))
	info := SearchAlbumItem{Mid: mid, Cover: albumCover(mid)}
	for _, entry := range reply.Req.Data.SongList {
		t := entry.SongInfo.track()
		if t.ID == "" {
			continue
		}
		if info.Name == "" {
			info.Name = t.Album
		}
		if info.SingerName == "" && len(t.Artists) > 0 {
			info.SingerName = t.Artists[0]
		}
		tracks = append(tracks, t)
	}
	return info, tracks, nil
}

func (c *Client) Stream(ctx context.Context, t music.Track, q music.Quality) (*music.Stream, error) {
	if t.Source != "" && t.Source != "qq" {
		return nil, fmt.Errorf("qq: 曲目属于 %s", t.Source)
	}
	uin, key, ok := c.credentials()
	if !ok {
		return nil, music.ErrNeedLogin
	}
	// 常规取流只提供 MP3。SQ 要先由播放器实际解码验证，走独立的 SQStream。
	// 播放器在新曲目无法验证 SQ 时仍可以从这里按从高到低取 MP3。
	// filename 要用两段：前缀 + songmid + media_mid。Rhine 插件注释说只送一段
	// 虽能拿到 purl，但 CDN 会 403；media_mid 缺失时用 songmid 补位。
	mediaID := t.ID
	if v := t.Extra["media_mid"]; v != "" {
		mediaID = v
	}
	var lastErr error
	for _, c := range candidates(q) {
		returned, sip, err := c.fetch(ctx, uin, key, t.ID, mediaID, c.prefix)
		if err != nil {
			lastErr = err
			continue
		}
		upperRet := strings.ToUpper(returned)
		if returned == "" || strings.Contains(upperRet, "RS02") || strings.Contains(upperRet, "RS01") {
			continue // 这一档没权限或仅返回试听片段，往下一档试
		}
		return &music.Stream{
			URL:     sip + returned,
			Format:  "mp3",
			Quality: c.quality,
		}, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	// 每一档都试过还是空的：账号没有这首歌的权限（会员曲）。
	return nil, music.ErrNoPermission
}

// qualityTry 是一档可尝试的音质：编码前缀与它实际代表的音质。
type qualityTry struct {
	prefix  string
	quality music.Quality
}

// candidates 返回可尝试的音质，按从高到低排列。
func candidates(q music.Quality) []qualityTry {
	switch q {
	case music.QualityHiRes, music.QualityLossless:
		// 常规取流拿不到 Hi-Res/无损，退到 320k，再退到 128k。
		return []qualityTry{
			{"M800", music.QualityHigh},
			{"M500", music.QualityStandard},
		}
	case music.QualityHigh:
		return []qualityTry{
			{"M800", music.QualityHigh},
			{"M500", music.QualityStandard},
		}
	default:
		return []qualityTry{{"M500", music.QualityStandard}}
	}
}

// streamRequest 是正常授权的取流请求，SQ 实验只改变请求文件名。
func streamRequest(ctx context.Context, uin, key, mid, filename string) (*http.Request, error) {
	payload := map[string]any{
		"comm": map[string]any{
			"uin": uin, "format": "json", "ct": 24, "cv": 0, "authst": key,
		},
		"req_0": map[string]any{
			"module": "vkey.GetVkeyServer",
			"method": "CgiGetVkey",
			"param": map[string]any{
				"guid": guid(), "songmid": []string{mid}, "songtype": []int{0},
				"uin": uin, "loginflag": 1, "platform": "20",
				// 两段识别值：前缀 + songmid + media_mid + 扩展名。
				// 只送一段在 vkey 仍能拿到 purl，但 CDN 会 403。
				"filename": []string{filename},
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(streamURL)
	if err != nil {
		return nil, err
	}
	qs := url.Values{}
	qs.Set("sign", sign(string(raw)))
	qs.Set("format", "json")
	qs.Set("inCharset", "utf8")
	qs.Set("outCharset", "utf-8")
	qs.Set("data", string(raw))
	u.RawQuery = qs.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("User-Agent", userAgent)
	// Rhine 的 credentialCookieHeader 同时带这四个键，服务端据此认账号。
	req.Header.Set("Cookie", fmt.Sprintf("uin=o%s; qqmusic_uin=o%s; qm_keyst=%s; qqmusic_key=%s", uin, uin, key, key))
	return req, nil
}

// fetch 用指定前缀取一次播放地址。purl 为空表示这一档没权限。
func (c *qualityTry) fetch(ctx context.Context, uin, key, mid, mediaID, prefix string) (purl, sip string, err error) {
	req, err := streamRequest(ctx, uin, key, mid, prefix+mid+mediaID+".mp3")
	if err != nil {
		return "", "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("qq: 取流返回 HTTP %d", resp.StatusCode)
	}

	var out struct {
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				Midurlinfo []struct {
					Purl string `json:"purl"`
				} `json:"midurlinfo"`
				Sip []string `json:"sip"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", "", fmt.Errorf("qq: 取流结果解析失败: %w", err)
	}
	if out.Req0.Code != 0 {
		return "", "", fmt.Errorf("qq: 取流返回 code %d", out.Req0.Code)
	}
	if len(out.Req0.Data.Midurlinfo) == 0 {
		return "", "", nil
	}
	if len(out.Req0.Data.Sip) > 0 {
		sip = out.Req0.Data.Sip[0]
	}
	return out.Req0.Data.Midurlinfo[0].Purl, sip, nil
}

func (c *Client) Playlists(context.Context) ([]music.Playlist, error) {
	return nil, music.ErrNotSupported
}

func (c *Client) PlaylistTracks(context.Context, music.Playlist) ([]music.Track, error) {
	return nil, music.ErrNotSupported
}

// credentials 从 cookie 串里取出 uin 与 qm_keyst。
func (c *Client) credentials() (uin, key string, ok bool) {
	return parseCookie(c.requestCookie())
}

// SetCookie 换掉当前登录态。登录成功后不必重建源。
func (c *Client) SetCookie(v string) { c.SetSession(Session{Cookie: v}) }

func (c *Client) SetSession(s Session) {
	c.cookieMu.Lock()
	c.Cookie, c.cookieExpiry = s.Cookie, s.ExpiresAt
	c.nick, c.avatarURL = strings.TrimSpace(s.Nick), strings.TrimSpace(s.AvatarURL)
	c.cookieMu.Unlock()
}

func (c *Client) Session() Session {
	c.cookieMu.RLock()
	defer c.cookieMu.RUnlock()
	if !c.cookieExpiry.IsZero() && !time.Now().Before(c.cookieExpiry) {
		return Session{}
	}
	return Session{
		Cookie:    c.Cookie,
		ExpiresAt: c.cookieExpiry,
		Nick:      c.nick,
		AvatarURL: c.avatarURL,
	}
}

// DefaultAvatarURL builds a public QQ avatar URL for standard numeric QQ UINs.
func DefaultAvatarURL(uin string) string {
	clean := strings.TrimLeft(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(uin), "o")), "0")
	if len(clean) < 5 || len(clean) > 11 {
		return ""
	}
	for _, r := range clean {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return "https://q1.qlogo.cn/g?b=qq&nk=" + clean + "&s=100"
}

func normalizeQQAvatar(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

func (c *Client) fetchProfileMusicu(ctx context.Context, uin, key string) (nick, avatar string, err error) {
	body := map[string]any{
		"comm": map[string]any{
			"uin":    uin,
			"authst": key,
			"format": "json",
			"ct":     24,
			"cv":     4747474,
			"g_tk":   hash33(key, 5381),
		},
		"req_0": map[string]any{
			"module": "music.UserInfo.userInfoServer",
			"method": "GetLoginUserInfo",
			"param":  map[string]any{},
		},
	}
	var res struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				Nick     string `json:"nick"`
				Nickname string `json:"nickname"`
				Logo     string `json:"logo"`
				HeadURL  string `json:"headurl"`
				HeadPic  string `json:"headpic"`
				Info     struct {
					Nick    string `json:"nick"`
					Logo    string `json:"logo"`
					HeadURL string `json:"headurl"`
					HeadPic string `json:"headpic"`
				} `json:"info"`
				Creator struct {
					Nick    string `json:"nick"`
					HeadPic string `json:"headpic"`
					HeadURL string `json:"headurl"`
				} `json:"creator"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := c.postJSON(ctx, profileMusicuURL, body, &res); err != nil {
		return "", "", err
	}
	if res.Code != 0 || res.Req0.Code != 0 {
		return "", "", fmt.Errorf("qq: GetLoginUserInfo code %d/%d", res.Code, res.Req0.Code)
	}
	d := res.Req0.Data
	nick = firstNonEmpty(d.Info.Nick, d.Nick, d.Nickname, d.Creator.Nick)
	if nick == uin {
		nick = ""
	}
	avatar = normalizeQQAvatar(firstNonEmpty(
		d.Info.Logo, d.Info.HeadURL, d.Info.HeadPic,
		d.Logo, d.HeadURL, d.HeadPic,
		d.Creator.HeadPic, d.Creator.HeadURL,
	))
	return nick, avatar, nil
}

func (c *Client) fetchProfileHomepage(ctx context.Context, uin, key, cookie string) (nick, avatar string, err error) {
	q := url.Values{
		"format":     {"json"},
		"inCharset":  {"utf8"},
		"outCharset": {"utf-8"},
		"cid":        {"205360838"},
		"reqfrom":    {"1"},
		"reqtype":    {"0"},
		"g_tk":       {fmt.Sprint(hash33(key, 5381))},
		"userid":     {uin},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, profileURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", "https://y.qq.com/")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	res, err := c.http().Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", "", err
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			Creator struct {
				Nick    string `json:"nick"`
				HeadPic string `json:"headpic"`
				HeadURL string `json:"headurl"`
			} `json:"creator"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", "", err
	}
	if out.Code != 0 {
		return "", "", fmt.Errorf("qq: profile homepage code %d", out.Code)
	}
	nick = strings.TrimSpace(out.Data.Creator.Nick)
	if nick == uin {
		nick = ""
	}
	avatar = normalizeQQAvatar(firstNonEmpty(out.Data.Creator.HeadPic, out.Data.Creator.HeadURL))
	return nick, avatar, nil
}

func (c *Client) fetchProfileFromOwnPlaylist(ctx context.Context, uin string) (nick, avatar string, err error) {
	pls, err := c.UserPlaylists(ctx)
	if err != nil {
		return "", "", err
	}
	var tid int64
	for _, pl := range pls {
		if pl.TID > 0 && (pl.IsLiked || pl.DirID == LikedDirID) {
			tid = pl.TID
			break
		}
	}
	if tid == 0 {
		for _, pl := range pls {
			if pl.TID > 0 {
				tid = pl.TID
				break
			}
		}
	}
	if tid == 0 {
		return "", "", fmt.Errorf("qq: no personal playlist for profile")
	}
	body := map[string]any{
		"comm": map[string]any{"ct": 24, "cv": 0},
		"req_1": map[string]any{
			"module": "music.srfDissInfo.aiDissInfo",
			"method": "uniform_get_Dissinfo",
			"param": map[string]any{
				"disstid":      tid,
				"enc_host_uin": "",
				"tag":          1,
				"userinfo":     1,
				"song_begin":   0,
				"song_num":     1,
			},
		},
	}
	var res struct {
		Req1 struct {
			Code int `json:"code"`
			Data struct {
				Code    int `json:"code"`
				DirInfo struct {
					Creator struct {
						Nick    string `json:"nick"`
						HeadURL string `json:"headurl"`
						HeadPic string `json:"headpic"`
					} `json:"creator"`
				} `json:"dirinfo"`
			} `json:"data"`
		} `json:"req_1"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return "", "", err
	}
	if res.Req1.Code != 0 || res.Req1.Data.Code != 0 {
		return "", "", fmt.Errorf("qq: playlist creator code %d/%d", res.Req1.Code, res.Req1.Data.Code)
	}
	nick = strings.TrimSpace(res.Req1.Data.DirInfo.Creator.Nick)
	if nick == uin {
		nick = ""
	}
	avatar = normalizeQQAvatar(firstNonEmpty(res.Req1.Data.DirInfo.Creator.HeadURL, res.Req1.Data.DirInfo.Creator.HeadPic))
	return nick, avatar, nil
}

// FetchUserProfile resolves the signed-in QQ Music account's nickname and avatar
// using a 3-tier fallback chain: musicu GetLoginUserInfo -> homepage CGI -> own playlist creator.
func (c *Client) FetchUserProfile(ctx context.Context) (nick, avatar string, err error) {
	uin, key, ok := c.credentials()
	if !ok || strings.TrimSpace(uin) == "" {
		return "", "", music.ErrNoPermission
	}
	cookie := c.requestCookie()

	homepageMocked := profileURL != defaultProfileURL && profileMusicuURL == defaultProfileMusicuURL
	var lastErr error
	merge := func(n, av string, e error) {
		if e != nil {
			lastErr = e
			return
		}
		if nick == "" && n != "" {
			nick = n
		}
		if avatar == "" && av != "" {
			avatar = av
		}
	}

	if homepageMocked {
		n, av, e := c.fetchProfileHomepage(ctx, uin, key, cookie)
		merge(n, av, e)
	} else {
		// Tier 1: modern musicu GetLoginUserInfo
		n, av, e := c.fetchProfileMusicu(ctx, uin, key)
		merge(n, av, e)
		// Tier 2: legacy profile homepage CGI with g_tk & reqfrom/reqtype
		if nick == "" || avatar == "" {
			n, av, e = c.fetchProfileHomepage(ctx, uin, key, cookie)
			merge(n, av, e)
		}
	}
	// Tier 3: creator info from the signed-in user's own playlist
	allowPlaylistFallback := profileURL == defaultProfileURL || playlistURL != defaultProfileMusicuURL
	if nick == "" && allowPlaylistFallback {
		n, av, e := c.fetchProfileFromOwnPlaylist(ctx, uin)
		merge(n, av, e)
	}

	if avatar == "" {
		avatar = DefaultAvatarURL(uin)
	}
	if nick == "" && avatar == "" && lastErr != nil {
		return "", "", lastErr
	}
	c.cookieMu.Lock()
	if c.Cookie == cookie {
		if nick != "" {
			c.nick = nick
		}
		if avatar != "" {
			c.avatarURL = avatar
		}
	}
	c.cookieMu.Unlock()
	return nick, avatar, nil
}

func (c *Client) requestCookie() string {
	c.cookieMu.RLock()
	defer c.cookieMu.RUnlock()
	if !c.cookieExpiry.IsZero() && !time.Now().Before(c.cookieExpiry) {
		return ""
	}
	return c.Cookie
}

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// searchRetryDelay 是 2001 限流后的退避时间，做成变量便于测试调小。
var searchRetryDelay = 1500 * time.Millisecond

// searchID 造一个 18 位的搜索 ID，Lite 搜索要带。Rhine 插件同款。
func searchID() string {
	var b strings.Builder
	b.WriteByte(byte('1' + rand.Intn(9)))
	for i := 0; i < 17; i++ {
		b.WriteByte(byte('0' + rand.Intn(10)))
	}
	return b.String()
}

// mediaMidOf 取真实的 media_mid，缺失时回退 songmid。
// 取流的 filename 要用这个值，只有 songmid 时 CDN 会 403（REQ-028）。
func mediaMidOf(real, songMID string) string {
	if real != "" {
		return real
	}
	return songMID
}

// albumCover 用 QQ 的专辑 mid 拼出封面地址。搜索结果自带 mid，
// 不必再问一个接口；没有 mid 时留空，界面会画占位图。
func albumCover(mid string) string {
	if mid == "" {
		return ""
	}
	return "https://y.qq.com/music/photo_new/T002R800x800M000" + mid + ".jpg"
}

// guid 是每次请求现造的 10 位设备号，服务端只要它格式对。
func guid() string {
	const digits = "0123456789"
	var b [10]byte
	n := time.Now().UnixNano()
	for i := range b {
		b[i] = digits[n%10]
		n /= 10
	}
	return string(b[:])
}

var _ music.Provider = (*Client)(nil)
