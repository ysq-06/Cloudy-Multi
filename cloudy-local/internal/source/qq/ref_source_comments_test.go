package qq

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRefSourceThreadsCommentsClampsLimitAndPaginatesWithCursor(t *testing.T) {
	oldURL := commentsURL
	commentsURL = "https://u.y.qq.com/cgi-bin/musicu.fcg"
	defer func() { commentsURL = oldURL }()

	type reqLog struct {
		pageSize int
		pageNum  int
		cursor   string
		hasHot   bool
	}
	var logs []reqLog

	c := &Client{
		HTTP: &http.Client{
			Transport: commentTestTransport(func(r *http.Request) (*http.Response, error) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("read body: %v", err)
				}
				var payload struct {
					Req0 struct {
						Method string `json:"method"`
						Param  struct {
							PageSize         int    `json:"PageSize"`
							PageNum          int    `json:"PageNum"`
							LastCommentSeqNo string `json:"LastCommentSeqNo"`
						} `json:"param"`
					} `json:"req_0"`
					Req1 *struct {
						Method string `json:"method"`
					} `json:"req_1"`
				}
				if err := json.Unmarshal(raw, &payload); err != nil {
					t.Fatalf("unmarshal payload: %v", err)
				}
				if payload.Req0.Method == "get_song_detail_yqq" {
					body := `{"code":0,"req_0":{"code":0,"data":{"track_info":{"id":97773,"mid":"0039MnYb0qxYhV"}}}}`
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				logs = append(logs, reqLog{
					pageSize: payload.Req0.Param.PageSize,
					pageNum:  payload.Req0.Param.PageNum,
					cursor:   payload.Req0.Param.LastCommentSeqNo,
					hasHot:   payload.Req1 != nil,
				})

				var body string
				switch payload.Req0.Param.LastCommentSeqNo {
				case "":
					body = `{"code":0,` +
						`"req_0":{"code":0,"data":{"CommentList":{"Total":25,"HasMore":1,"Comments":[` +
						`{"CmId":"c10","SeqNo":"100","Nick":"User10","Content":"latest 10","PubTime":1700000100,"PraiseNum":5},` +
						`{"CmId":"c9","SeqNo":"90","Nick":"User9","Content":"latest 9","PubTime":1700000090,"PraiseNum":3}` +
						`]}}},` +
						`"req_1":{"code":0,"data":{"CommentList":{"Total":25,"HasMore":0,"Comments":[` +
						`{"CmId":"h1","SeqNo":"500","Nick":"HotUser","Content":"hot 1","PubTime":1700000000,"PraiseNum":99}` +
						`]}}}}`
				case "90":
					body = `{"code":0,` +
						`"req_0":{"code":0,"data":{"CommentList":{"Total":-1,"HasMore":0,"Comments":[` +
						`{"CmId":"c8","SeqNo":"80","Nick":"User8","Content":"latest 8","PubTime":1700000080,"PraiseNum":1}` +
						`]}}}}`
				default:
					t.Fatalf("unexpected cursor %q", payload.Req0.Param.LastCommentSeqNo)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			}),
		},
	}

	rs := c.AsMusicSource()
	th := rs.Ext().Threads

	// First page with limit=30 (as ui_comments.go's commentPage) must clamp to 10 and succeed.
	page1, err := th.Comments(context.Background(), "0039MnYb0qxYhV", 0, 30)
	if err != nil {
		t.Fatalf("page 1 Comments(offset=0, limit=30) failed: %v", err)
	}
	if page1.Total != 25 || len(page1.Hot) != 1 || len(page1.Comments) != 2 || !page1.More {
		t.Fatalf("unexpected page 1 result: %+v", page1)
	}
	if len(logs) != 1 || logs[0].pageSize != CommentPageSize || logs[0].pageNum != 0 || logs[0].cursor != "" || !logs[0].hasHot {
		t.Fatalf("unexpected page 1 request params: %+v", logs)
	}

	// Second page with caller offset=len(cs.latest)=2 must advance using stored cursor "90" and pageNum=1.
	page2, err := th.Comments(context.Background(), "0039MnYb0qxYhV", 2, 30)
	if err != nil {
		t.Fatalf("page 2 Comments(offset=2, limit=30) failed: %v", err)
	}
	if len(page2.Comments) != 1 || page2.Comments[0].ID != "c8" || page2.More {
		t.Fatalf("unexpected page 2 result: %+v", page2)
	}
	if len(logs) != 2 || logs[1].pageSize != CommentPageSize || logs[1].pageNum != 1 || logs[1].cursor != "90" || logs[1].hasHot {
		t.Fatalf("unexpected page 2 request params: %+v", logs)
	}
}
