package qq

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Suggestions 匿名获取 QQ 搜索提示，不发送登录 Cookie，也不调用搜歌接口。
func (c *Client) Suggestions(ctx context.Context, query string) ([]string, error) {
	suggestions := []string{}
	query = strings.TrimSpace(query)
	if query == "" {
		return suggestions, nil
	}
	payload, err := json.Marshal(map[string]any{
		"comm": map[string]int{"ct": 24, "cv": 0},
		"req_0": map[string]any{
			"module": "music.smartboxCgi.SmartBoxCgi",
			"method": "GetSmartBoxResult",
			"param": map[string]any{
				"search_id": searchID(), "query": query, "num_per_page": 0, "page_idx": 0,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	// 保留调用者的 Transport 和超时，但不让 CookieJar 或重定向带来登录态。
	client := *c.http()
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("qq: 搜索提示请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qq: 搜索提示返回 HTTP %d", resp.StatusCode)
	}
	const maxBody = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("qq: 读取搜索提示失败: %w", err)
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("qq: 搜索提示响应过大")
	}
	var reply struct {
		Code *int `json:"code"`
		Req  *struct {
			Code    *int `json:"code"`
			Subcode int  `json:"subcode"`
			Data    *struct {
				Items []json.RawMessage `json:"items"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, fmt.Errorf("qq: 搜索提示解析失败: %w", err)
	}
	if reply.Code == nil {
		return nil, fmt.Errorf("qq: 搜索提示缺少网关 code")
	}
	if *reply.Code != 0 {
		return nil, fmt.Errorf("qq: 搜索提示网关返回 code %d", *reply.Code)
	}
	if reply.Req == nil || reply.Req.Code == nil {
		return nil, fmt.Errorf("qq: 搜索提示缺少 req_0.code")
	}
	if *reply.Req.Code != 0 || reply.Req.Subcode != 0 {
		return nil, fmt.Errorf("qq: 搜索提示返回 code %d (subcode %d)", *reply.Req.Code, reply.Req.Subcode)
	}
	if reply.Req.Data == nil {
		return nil, fmt.Errorf("qq: 搜索提示缺少 req_0.data")
	}
	seen := make(map[string]bool)
	for _, raw := range reply.Req.Data.Items {
		var item struct {
			Type *float64 `json:"type"`
			Hint string   `json:"hint"`
		}
		if err := json.Unmarshal(raw, &item); err != nil || item.Type == nil || *item.Type != 0 {
			continue
		}
		hint := strings.TrimSpace(item.Hint)
		if hint != "" && !seen[hint] {
			seen[hint] = true
			suggestions = append(suggestions, hint)
		}
	}
	return suggestions, nil
}
