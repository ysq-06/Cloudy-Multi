package qq

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"netease-music-mygo/internal/legacymusic"
)

// LikedDirID is QQ Music's built-in "我喜欢" playlist directory ID.
const LikedDirID int64 = 201

// UserPlaylist describes a playlist owned by the signed-in QQ Music account.
type UserPlaylist struct {
	DirID   int64
	TID     int64
	Name    string
	Cover   string
	Count   int
	IsLiked bool
}

func (c *Client) musicuComm() (map[string]any, string, error) {
	uin, key, ok := c.credentials()
	if !ok {
		return nil, "", music.ErrNoPermission
	}
	return map[string]any{
		"uin":    uin,
		"authst": key,
		"format": "json",
		"ct":     24,
		"cv":     0,
	}, uin, nil
}

// UserPlaylists returns the signed-in QQ account's personal playlists
// ("我喜欢" first, followed by user-created playlists).
func (c *Client) UserPlaylists(ctx context.Context) ([]UserPlaylist, error) {
	comm, uin, err := c.musicuComm()
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.musicasset.PlaylistBaseRead",
			"method": "GetPlaylistByUin",
			"param":  map[string]any{"uin": uin},
		},
	}
	var res struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				Playlists []struct {
					DirID     int64  `json:"dirId"`
					TID       int64  `json:"tid"`
					DirName   string `json:"dirName"`
					SongNum   int    `json:"songNum"`
					PicURL    string `json:"picUrl"`
					BigPicURL string `json:"bigpicUrl"`
					Invalid   bool   `json:"invalid"`
				} `json:"v_playlist"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return nil, err
	}
	if res.Code != 0 || res.Req0.Code != 0 {
		return nil, fmt.Errorf("qq: 获取个人歌单失败 code %d/%d", res.Code, res.Req0.Code)
	}
	out := make([]UserPlaylist, 0, len(res.Req0.Data.Playlists))
	for _, item := range res.Req0.Data.Playlists {
		if item.Invalid || item.TID <= 0 || strings.TrimSpace(item.DirName) == "" {
			continue
		}
		cover := strings.TrimSpace(item.BigPicURL)
		if cover == "" {
			cover = strings.TrimSpace(item.PicURL)
		}
		out = append(out, UserPlaylist{
			DirID:   item.DirID,
			TID:     item.TID,
			Name:    strings.TrimSpace(item.DirName),
			Cover:   cover,
			Count:   item.SongNum,
			IsLiked: item.DirID == LikedDirID,
		})
	}
	// Keep "我喜欢" first if present.
	for i := 1; i < len(out); i++ {
		if out[i].IsLiked {
			liked := out[i]
			copy(out[1:i+1], out[0:i])
			out[0] = liked
			break
		}
	}
	return out, nil
}

// CreatePlaylist creates a new QQ Music playlist owned by the signed-in account.
func (c *Client) CreatePlaylist(ctx context.Context, name string) (UserPlaylist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return UserPlaylist{}, fmt.Errorf("qq: 歌单名称不能为空")
	}
	comm, _, err := c.musicuComm()
	if err != nil {
		return UserPlaylist{}, err
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.musicasset.PlaylistBaseWrite",
			"method": "AddPlaylist",
			"param":  map[string]any{"dirName": name},
		},
	}
	var res struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				Result struct {
					DirID int64 `json:"dirId"`
					TID   int64 `json:"tid"`
				} `json:"result"`
				DirID int64 `json:"dirId"`
				TID   int64 `json:"tid"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return UserPlaylist{}, err
	}
	if res.Code != 0 || res.Req0.Code != 0 {
		return UserPlaylist{}, fmt.Errorf("qq: 新建歌单失败 code %d/%d", res.Code, res.Req0.Code)
	}
	dirID := res.Req0.Data.Result.DirID
	if dirID == 0 {
		dirID = res.Req0.Data.DirID
	}
	tid := res.Req0.Data.Result.TID
	if tid == 0 {
		tid = res.Req0.Data.TID
	}
	if tid > 0 && dirID > 0 {
		return UserPlaylist{DirID: dirID, TID: tid, Name: name}, nil
	}
	if pls, err := c.UserPlaylists(ctx); err == nil {
		for _, pl := range pls {
			if (dirID > 0 && pl.DirID == dirID) || (dirID == 0 && pl.Name == name) {
				return pl, nil
			}
		}
	}
	return UserPlaylist{DirID: dirID, TID: tid, Name: name}, nil
}

// RenamePlaylist renames an owned QQ Music playlist (except "我喜欢").
func (c *Client) RenamePlaylist(ctx context.Context, dirID int64, name string) error {
	name = strings.TrimSpace(name)
	if dirID <= 0 || dirID == LikedDirID {
		return fmt.Errorf("qq: 该歌单不支持重命名")
	}
	if name == "" {
		return fmt.Errorf("qq: 歌单名称不能为空")
	}
	comm, _, err := c.musicuComm()
	if err != nil {
		return err
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.musicasset.PlaylistBaseWrite",
			"method": "EditPlaylist",
			"param": map[string]any{
				"dirId":   dirID,
				"dirName": name,
			},
		},
	}
	var res struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
		} `json:"req_0"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return err
	}
	if res.Code != 0 || res.Req0.Code != 0 {
		return fmt.Errorf("qq: 重命名歌单失败 code %d/%d", res.Code, res.Req0.Code)
	}
	return nil
}

// DeletePlaylist deletes an owned QQ Music playlist (except "我喜欢").
func (c *Client) DeletePlaylist(ctx context.Context, dirID int64) error {
	if dirID <= 0 || dirID == LikedDirID {
		return fmt.Errorf("qq: 该歌单不支持删除")
	}
	comm, _, err := c.musicuComm()
	if err != nil {
		return err
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.musicasset.PlaylistBaseWrite",
			"method": "DelPlaylist",
			"param": map[string]any{
				"dirId": dirID,
			},
		},
	}
	var res struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
		} `json:"req_0"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return err
	}
	if res.Code != 0 || res.Req0.Code != 0 {
		return fmt.Errorf("qq: 删除歌单失败 code %d/%d", res.Code, res.Req0.Code)
	}
	return nil
}

// AddSongsToPlaylist adds one or more QQ tracks to playlist dirID.
func (c *Client) AddSongsToPlaylist(ctx context.Context, dirID int64, tracks []music.Track) error {
	return c.editPlaylistSongs(ctx, dirID, tracks, "AddSonglist")
}

// RemoveSongsFromPlaylist removes one or more QQ tracks from playlist dirID.
func (c *Client) RemoveSongsFromPlaylist(ctx context.Context, dirID int64, tracks []music.Track) error {
	return c.editPlaylistSongs(ctx, dirID, tracks, "DelSonglist")
}

func (c *Client) editPlaylistSongs(ctx context.Context, dirID int64, tracks []music.Track, method string) error {
	if dirID <= 0 {
		return fmt.Errorf("qq: 无效的歌单 dirId")
	}
	comm, _, err := c.musicuComm()
	if err != nil {
		return err
	}
	songInfos := make([]map[string]any, 0, len(tracks))
	for _, tr := range tracks {
		numID, err := c.resolveNumericSongID(ctx, tr)
		if err != nil {
			return fmt.Errorf("qq: 解析歌曲 %q 失败：%w", tr.ID, err)
		}
		if numID <= 0 {
			return fmt.Errorf("qq: 歌曲 %q 缺少有效数字 ID", tr.ID)
		}
		songInfos = append(songInfos, map[string]any{
			"songType": 0,
			"songId":   numID,
		})
	}
	if len(songInfos) == 0 {
		return fmt.Errorf("qq: 未找到有效的 QQ 歌曲 ID")
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.musicasset.PlaylistDetailWrite",
			"method": method,
			"param": map[string]any{
				"dirId":      dirID,
				"v_songInfo": songInfos,
			},
		},
	}
	var res struct {
		Code int `json:"code"`
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				Code    int    `json:"code"`
				RetCode int    `json:"retcode"`
				Message string `json:"msg"`
				ErrMsg  string `json:"errmsg"`
			} `json:"data"`
		} `json:"req_0"`
	}
	uin, key, ok := c.credentials()
	if !ok {
		return music.ErrNoPermission
	}
	hash := hash33(key, 5381)
	body["comm"] = map[string]any{
		"ct":                24,
		"cv":                4747474,
		"platform":          "yqq.json",
		"uin":               uin,
		"qq":                uin,
		"authst":            key,
		"g_tk":              hash,
		"g_tk_new_20200303": hash,
		"format":            "json",
		"inCharset":         "utf-8",
		"outCharset":        "utf-8",
		"notice":            0,
		"need_new_code":     1,
	}
	if loginType := qqLoginType(c.requestCookie()); loginType > 0 {
		body["comm"].(map[string]any)["tmeLoginType"] = loginType
	}
	postErr := c.postSignedMutation(ctx, body, &res)
	if postErr != nil {
		return postErr
	}
	if res.Code != 0 || res.Req0.Code != 0 || res.Req0.Data.Code != 0 || res.Req0.Data.RetCode != 0 {
		detail := strings.TrimSpace(res.Req0.Data.Message)
		if detail == "" {
			detail = strings.TrimSpace(res.Req0.Data.ErrMsg)
		}
		if detail != "" {
			return fmt.Errorf("qq: 歌单歌曲操作(%s)失败 code %d/%d/%d/%d：%s", method, res.Code, res.Req0.Code, res.Req0.Data.Code, res.Req0.Data.RetCode, detail)
		}
		return fmt.Errorf("qq: 歌单歌曲操作(%s)失败 code %d/%d/%d/%d", method, res.Code, res.Req0.Code, res.Req0.Data.Code, res.Req0.Data.RetCode)
	}
	return nil
}

func qqLoginType(cookie string) int {
	for _, part := range strings.Split(cookie, ";") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || (key != "tmeLoginType" && key != "login_type") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func (c *Client) resolveNumericSongID(ctx context.Context, tr music.Track) (int64, error) {
	if raw := strings.TrimSpace(tr.Extra[SongNumberKey]); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			return n, nil
		}
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(tr.ID), 10, 64); err == nil && n > 0 {
		return n, nil
	}
	mid := strings.TrimSpace(tr.ID)
	if mid == "" {
		return 0, fmt.Errorf("qq: 缺少歌曲 mid")
	}
	comm, _, err := c.musicuComm()
	if err != nil {
		return 0, err
	}
	body := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.pf_song_detail_svr",
			"method": "get_song_detail_yqq",
			"param": map[string]any{
				"song_mid": mid,
			},
		},
	}
	var res struct {
		Req0 struct {
			Code int `json:"code"`
			Data struct {
				TrackInfo struct {
					ID int64 `json:"id"`
				} `json:"track_info"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := c.postJSON(ctx, playlistURL, body, &res); err != nil {
		return 0, err
	}
	if res.Req0.Code != 0 || res.Req0.Data.TrackInfo.ID <= 0 {
		return 0, fmt.Errorf("qq: 无法解析歌曲 %q 的数字 ID", mid)
	}
	return res.Req0.Data.TrackInfo.ID, nil
}
