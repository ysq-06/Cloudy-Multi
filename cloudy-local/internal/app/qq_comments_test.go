package app

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"netease-music-mygo/internal/netease"
)

func TestQQCommentReadRoutingAndPagination(t *testing.T) {
	flag, oldFetch := qqCommentsExperiment, fetchQQComments
	t.Cleanup(func() { qqCommentsExperiment, fetchQQComments = flag, oldFetch })
	qqCommentsExperiment = "on"
	tr := registerQQSocialTrack(t)
	type query struct {
		id            int64
		offset, limit int
		cursor        string
	}
	calls := make(chan query, 1)
	fetchQQComments = func(ctx context.Context, id int64, offset, limit int, cursor string) (*netease.Comments, string, error) {
		calls <- query{id, offset, limit, cursor}
		return nil, "", errors.New("fixture")
	}
	a := newTestApp()
	cs := a.commentsFor(&tr)
	if got := wait(t, calls, "查询第一页"); got != (query{tr.ID, 0, qqCommentPage, ""}) {
		t.Fatalf("错误的请求: %+v", got)
	}
	req := cs.qqRequest
	applyQQCommentPage(cs, req, &netease.Comments{Total: -1, More: true, Hot: []netease.Comment{{ID: 1, Content: "夹具热评"}}, Latest: []netease.Comment{{ID: 2, Content: "夹具新评"}}}, "123", nil)
	if !cs.loaded || cs.total != -1 || a.commentCount() != 0 || cs.qqOffset != qqCommentPage || !cs.more {
		t.Fatalf("第一页状态错误: %+v", cs)
	}
	tt := ui.NewTester(func(c *ui.Context) { a.commentsPane(c, cs) }, 400, 300)
	tt.Frame()
	if _, ok := tt.Find("夹具热评"); !ok {
		t.Fatal("热评未显示")
	}
	for _, label := range []string{"发表评论", "发送", "赞", "取消赞"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("只读评论显示了 %s", label)
		}
	}
	a.loadComments(cs)
	if got := wait(t, calls, "查询第二页"); got != (query{tr.ID, qqCommentPage, qqCommentPage, "123"}) {
		t.Fatalf("分页按评论数而不是页大小推进: %+v", got)
	}
	req = cs.qqRequest
	applyQQCommentPage(cs, req, &netease.Comments{Total: 29, Latest: []netease.Comment{{ID: 2}, {ID: 3}, {ID: 3}}}, "", nil)
	if len(cs.latest) != 2 || len(cs.hot) != 1 || a.commentCount() != 29 || cs.more {
		t.Fatalf("分页合并错误: %+v", cs)
	}
}

func TestQQCommentStaleAndError(t *testing.T) {
	old, newer := &qqCommentRequest{0}, &qqCommentRequest{0}
	cs := commentState{qq: true, track: -1, qqRequest: newer, loading: true}
	applyQQCommentPage(&cs, old, &netease.Comments{Total: 50}, "", nil)
	if cs.loaded || cs.qqRequest != newer || !cs.loading {
		t.Fatal("同曲目旧请求污染新状态")
	}
	applyQQCommentPage(&cs, newer, nil, "", errors.New("fixture"))
	if cs.loaded || cs.loading || cs.err == "" || cs.qqOffset != 0 {
		t.Fatal("失败被当成空列表或推进分页")
	}
	cs.qqRequest, cs.err = newer, ""
	applyQQCommentPage(&cs, newer, &netease.Comments{Total: 0}, "", nil)
	if !cs.loaded || cs.total != 0 || cs.err != "" {
		t.Fatal("明确的空列表未作为成功处理")
	}
}

func TestQQCommentRepeatedPageStopsLoading(t *testing.T) {
	req := &qqCommentRequest{offset: qqCommentPage}
	cs := commentState{qq: true, loaded: true, total: 50, latest: []netease.Comment{{ID: 1}}, qqRequest: req}
	applyQQCommentPage(&cs, req, &netease.Comments{Total: -1, More: true, Latest: []netease.Comment{{ID: 1}}}, "456", nil)
	if cs.more || len(cs.latest) != 1 || cs.total != 50 {
		t.Fatalf("重复页仍推进显示或覆盖已知总数：%+v", cs)
	}
}
