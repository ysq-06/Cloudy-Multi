package qq

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"netease-music-mygo/internal/legacymusic"
)

// Kept independent of the authenticated QQ APIs.
var commentsURL = "https://u.y.qq.com/cgi-bin/musicu.fcg"

type Comment struct {
	ID       string `json:"CmId"`
	Sequence string `json:"SeqNo"`
	Nick     string `json:"Nick"`
	Avatar   string `json:"Avatar"`
	Content  string `json:"Content"`
	PubTime  int64  `json:"PubTime"` // Unix seconds
	Praise   int    `json:"PraiseNum"`
	Location string `json:"Location"`
}

type Comments struct {
	Latest []Comment
	Hot    []Comment
	Total  int // -1 when the total could not be established
	More   bool
	Cursor string // opaque sequence for the next page
}

const CommentPageSize = 10

// Comments reads the first public comment page for a QQ track.
func (c *Client) Comments(ctx context.Context, track music.Track, offset, limit int) (*Comments, error) {
	return c.CommentsPage(ctx, track, offset, limit, "")
}

// CommentsPage reads a single page using the preceding page's Cursor. PageNum
// without LastCommentSeqNo can successfully return the first page again. Only
// a confirmed numeric song ID is accepted by CommentRead.
func (c *Client) CommentsPage(ctx context.Context, track music.Track, offset, limit int, cursor string) (*Comments, error) {
	if track.Source != "qq" {
		return nil, music.ErrNotSupported
	}
	if limit <= 0 {
		limit = CommentPageSize
	}
	if limit > CommentPageSize {
		return nil, fmt.Errorf("qq: 评论每页最多 %d 条", CommentPageSize)
	}
	if offset < 0 || offset%limit != 0 {
		return nil, fmt.Errorf("qq: 评论偏移量必须是每页条数的非负整数倍")
	}
	previous := commentSequence(cursor)
	if (offset == 0 && cursor != "") || (offset > 0 && previous == 0) {
		return nil, fmt.Errorf("qq: 缺少有效的评论分页游标")
	}
	id, err := c.commentSongNumber(ctx, track)
	if err != nil {
		return nil, err
	}
	bizID := strconv.FormatInt(id, 10)
	payload := map[string]any{"req_0": commentListCall(bizID, offset/limit, limit, false, cursor)}
	if offset == 0 {
		payload["req_1"] = commentListCall(bizID, 0, limit, true, "")
	}
	reply, err := c.anonymousCommentRead(ctx, payload)
	if err != nil {
		return nil, err
	}
	latest, err := reply.Latest.list()
	if err != nil {
		return nil, fmt.Errorf("qq: 最新评论: %w", err)
	}
	if previous != 0 {
		// A default/repeated page can still have code 0. Do not append entries
		// whose sequence does not move backwards from the requested boundary.
		valid := latest.Comments[:0]
		for _, entry := range latest.Comments {
			if seq := commentSequence(entry.Sequence); seq > 0 && seq < previous {
				valid = append(valid, entry)
			}
		}
		latest.Comments = valid
	}
	out := &Comments{Latest: latest.Comments, Total: knownCommentCount(latest.Total)}
	if latest.more() && len(latest.Comments) != 0 {
		last := latest.Comments[len(latest.Comments)-1].Sequence
		if commentSequence(last) > 0 {
			out.More, out.Cursor = true, last
		}
	}
	if offset == 0 {
		hot, err := reply.Hot.list()
		if err != nil {
			return nil, fmt.Errorf("qq: 热门评论: %w", err)
		}
		out.Hot = hot.Comments
	}
	return out, nil
}

// CommentCount asks QQ for its smallest latest page and reads its total. The
// dedicated count RPC can report a default zero for valid anonymous requests.
func (c *Client) CommentCount(ctx context.Context, track music.Track) (int, error) {
	if track.Source != "qq" {
		return -1, music.ErrNotSupported
	}
	id, err := c.commentSongNumber(ctx, track)
	if err != nil {
		return -1, err
	}
	reply, err := c.anonymousCommentRead(ctx, map[string]any{"req_0": commentListCall(strconv.FormatInt(id, 10), 0, 1, false, "")})
	if err != nil {
		return -1, err
	}
	latest, err := reply.Latest.list()
	if err != nil {
		return -1, fmt.Errorf("qq: 评论总数: %w", err)
	}
	count := knownCommentCount(latest.Total)
	if count < 0 {
		return -1, fmt.Errorf("qq: 缺少已确认的评论总数")
	}
	return count, nil
}

func commentSequence(cursor string) uint64 {
	seq, err := strconv.ParseUint(cursor, 10, 64)
	if err != nil {
		return 0
	}
	return seq
}

func (c *Client) commentSongNumber(ctx context.Context, track music.Track) (int64, error) {
	if id := parseSongNumber(track.Extra[SongNumberKey]); id > 0 {
		return id, nil
	}
	mid := track.ID
	if mid == "" || len(mid) > 64 || strings.IndexFunc(mid, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) >= 0 {
		return 0, fmt.Errorf("qq: 缺少可核对的歌曲 MID")
	}
	reply, err := c.anonymousCommentRead(ctx, map[string]any{"req_0": commentCall{
		Module: "music.pf_song_detail_svr",
		Method: "get_song_detail_yqq",
		Param:  map[string]any{"song_type": 0, "song_mid": mid, "song_id": ""},
	}})
	if err != nil {
		return 0, err
	}
	var data struct {
		Track struct {
			ID  songNumber `json:"id"`
			MID string     `json:"mid"`
		} `json:"track_info"`
	}
	if err := reply.Latest.decode(&data); err != nil {
		return 0, fmt.Errorf("qq: 歌曲详情: %w", err)
	}
	if data.Track.MID != mid || data.Track.ID <= 0 {
		return 0, fmt.Errorf("qq: 歌曲详情未返回同一 MID 的数字 ID")
	}
	return int64(data.Track.ID), nil
}

type commentCall struct {
	Module string         `json:"module"`
	Method string         `json:"method"`
	Param  map[string]any `json:"param"`
}

func commentListCall(id string, page, size int, hot bool, cursor string) commentCall {
	call := commentCall{
		Module: "music.globalComment.CommentRead",
		Method: "GetNewCommentList",
		Param: map[string]any{
			"BizType": 1, "BizId": id, "LastCommentSeqNo": cursor,
			"PageSize": size, "PageNum": page, "PicEnable": 1,
		},
	}
	if hot {
		call.Method = "GetHotCommentList"
		call.Param["HotType"] = 1
		call.Param["WithAirborne"] = 0
	} else {
		call.Param["FromCommentId"] = ""
		call.Param["WithHot"] = 0
	}
	return call
}

type commentReply struct {
	Code   *int        `json:"code"`
	Latest commentPart `json:"req_0"`
	Hot    commentPart `json:"req_1"`
}

type commentPart json.RawMessage

func (r *commentPart) UnmarshalJSON(data []byte) error {
	*r = append((*r)[:0], data...)
	return nil
}

func (r commentPart) decode(dst any) error {
	var part struct {
		Code    *int            `json:"code"`
		SubCode int             `json:"subcode"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r, &part); err != nil || part.Code == nil {
		return fmt.Errorf("返回缺少结果")
	}
	if *part.Code != 0 || part.SubCode != 0 {
		return fmt.Errorf("返回 code %d/%d", *part.Code, part.SubCode)
	}
	if len(part.Data) == 0 || part.Data[0] != '{' {
		return fmt.Errorf("返回缺少数据")
	}
	if err := json.Unmarshal(part.Data, dst); err != nil {
		return fmt.Errorf("响应格式无效: %w", err)
	}
	return nil
}

type commentList struct {
	Comments []Comment
	Total    json.RawMessage
	HasMore  json.RawMessage
}

func knownCommentCount(raw json.RawMessage) int {
	var value *int
	if json.Unmarshal(raw, &value) != nil || value == nil || *value < 0 {
		return -1
	}
	return *value
}

func (l commentList) more() bool {
	return string(l.HasMore) == "1" || string(l.HasMore) == "true"
}

func (r commentPart) list() (*commentList, error) {
	var data struct{ CommentList *commentList }
	if err := r.decode(&data); err != nil {
		return nil, err
	}
	list := data.CommentList
	if list == nil {
		return nil, fmt.Errorf("响应缺少评论列表")
	}
	if knownCommentCount(list.Total) == 0 && (len(list.Comments) != 0 || list.more()) {
		return nil, fmt.Errorf("响应的评论总数与列表不一致")
	}
	if list.Comments == nil && (knownCommentCount(list.Total) != 0 || list.more()) {
		return nil, fmt.Errorf("响应缺少评论条目")
	}
	valid := list.Comments[:0]
	for _, entry := range list.Comments {
		if entry.ID != "" {
			valid = append(valid, entry)
		}
	}
	if len(list.Comments) != 0 && len(valid) == 0 {
		return nil, fmt.Errorf("响应缺少评论 ID")
	}
	list.Comments = valid
	return list, nil
}

func (c *Client) anonymousCommentRead(ctx context.Context, payload map[string]any) (*commentReply, error) {
	payload["comm"] = map[string]int{"ct": 24, "cv": 0}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, commentsURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	// Do not use Client.Cookie or send cookies from an injected client's jar.
	client := *c.http()
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("qq: 评论请求失败: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qq: 评论请求返回 HTTP %d", res.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("qq: 读取评论响应: %w", err)
	}
	var reply commentReply
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, fmt.Errorf("qq: 评论响应格式无效: %w", err)
	}
	if reply.Code == nil {
		return nil, fmt.Errorf("qq: 评论响应缺少返回码")
	}
	if *reply.Code != 0 {
		return nil, fmt.Errorf("qq: 评论请求返回 code %d", *reply.Code)
	}
	return &reply, nil
}
