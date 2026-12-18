package qq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"netease-music-mygo/internal/legacymusic"
)

var (
	ErrSQFormat   = errors.New("qq: SQ 档返回了非预期格式或降档")
	ErrSQNetwork  = errors.New("qq: SQ 取流网络或 HTTP 请求失败")
	ErrSQResponse = errors.New("qq: SQ 取流的服务响应无法确认")
)

// SQStream requests only the experimental SQ filename through the existing
// signed account route. It neither upgrades the session nor interprets unknown
// service codes as expired credentials. A matching URL is not proof that the
// bytes are plain FLAC: the caller must decode audio before using the result.
func (c *Client) SQStream(ctx context.Context, t music.Track) (*music.Stream, error) {
	if t.ID == "" || (t.Source != "" && t.Source != "qq") {
		return nil, music.ErrNotSupported
	}
	uin, key, ok := c.credentials()
	if !ok {
		return nil, music.ErrNeedLogin
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	filename := "F000" + t.ID + mediaMidOf(t.Extra["media_mid"], t.ID) + ".flac"
	req, err := streamRequest(ctx, uin, key, t.ID, filename)
	if err != nil {
		return nil, ErrSQNetwork
	}
	// Account credentials are in the signed query and cookie. Do not send them
	// to another location or let the response alter a persistent/shared jar.
	client := *c.http()
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, sqNetworkError(ctx)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrSQNetwork
	}
	const maxReply = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return nil, sqNetworkError(ctx)
	}
	var out struct {
		Code int `json:"code"`
		Req0 struct {
			Code *int `json:"code"`
			Data struct {
				Midurlinfo []struct {
					SongMID string  `json:"songmid"`
					Purl    *string `json:"purl"`
				} `json:"midurlinfo"`
				Sip []string `json:"sip"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if len(raw) > maxReply || json.Unmarshal(raw, &out) != nil || out.Code != 0 ||
		out.Req0.Code == nil || *out.Req0.Code != 0 || out.Req0.Data.Midurlinfo == nil {
		return nil, ErrSQResponse
	}
	info := out.Req0.Data.Midurlinfo
	if len(info) == 0 {
		return nil, music.ErrNoPermission
	}
	if len(info) != 1 || (info[0].SongMID != "" && info[0].SongMID != t.ID) || info[0].Purl == nil {
		return nil, ErrSQResponse
	}
	if *info[0].Purl == "" {
		return nil, music.ErrNoPermission
	}
	return sqURL(*info[0].Purl, out.Req0.Data.Sip)
}

// Never return a transport error that embeds the request URL or raw payload.
func sqNetworkError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return ErrSQNetwork
}

func sqURL(purl string, sip []string) (*music.Stream, error) {
	media, err := url.Parse(purl)
	if err != nil || media.IsAbs() || media.Host != "" || media.Fragment != "" {
		return nil, ErrSQResponse
	}
	name := path.Base(media.Path)
	if !strings.HasPrefix(name, "F000") || path.Ext(name) != ".flac" || len(name) <= len("F000.flac") {
		return nil, ErrSQFormat
	}
	for _, entry := range sip {
		base, err := url.Parse(entry)
		if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Hostname() == "" ||
			base.User != nil || base.RawQuery != "" || base.Fragment != "" {
			continue
		}
		return &music.Stream{
			URL:     base.ResolveReference(media).String(),
			Format:  "flac",
			Quality: music.QualityLossless,
		}, nil
	}
	return nil, ErrSQResponse
}
