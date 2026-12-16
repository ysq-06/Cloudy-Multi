package app

import (
	"context"
	"time"

	"netease-music-mygo/internal/netease"
)

var qqCommentsExperiment = "off"

// QQ 实测 10 条返回真实评论，30 条返回未确认的业务状态。
const qqCommentPage = 10

func qqCommentsEnabled() bool { return qqCommentsExperiment == "on" }

var fetchQQComments = func(ctx context.Context, id int64, offset, limit int, cursor string) (*netease.Comments, string, error) {
	return multiBridge.QQCommentsPage(ctx, id, offset, limit, cursor)
}

// 单次请求的标识不能仅用曲目 ID：A→B→A 后旧的 A 也必须丢弃。
type qqCommentRequest struct{ offset int }

func (a *app) resetQQComments() {
	if a.comments.qq {
		a.comments = commentState{}
	}
	if a.more.social.cs.qq {
		a.more.social.cs = commentState{}
		if a.more.social.out && a.more.social.at == a.route {
			a.loadDrawerComments()
		}
	}
}

func (a *app) loadQQComments(cs *commentState) {
	if !qqCommentsEnabled() || cs.loading {
		return
	}
	req := &qqCommentRequest{offset: cs.qqOffset}
	cs.qqRequest, cs.loading, cs.err = req, true, ""
	id, fetch, cursor := cs.track, fetchQQComments, cs.qqCursor
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		page, next, err := fetch(ctx, id, req.offset, qqCommentPage, cursor)
		a.post(func() { applyQQCommentPage(cs, req, page, next, err) })
	}()
}

func applyQQCommentPage(cs *commentState, req *qqCommentRequest, page *netease.Comments, next string, err error) {
	if !cs.qq || cs.qqRequest != req {
		return
	}
	cs.qqRequest, cs.loading = nil, false
	if err != nil || page == nil {
		cs.err = "QQ 评论加载失败"
		return
	}
	cs.loaded = true
	if req.offset == 0 {
		cs.hot = appendUniqueComments(nil, page.Hot)
		cs.total = page.Total
	} else if page.Total >= 0 {
		cs.total = page.Total
	}
	previous := len(cs.latest)
	cs.latest = appendUniqueComments(cs.latest, page.Latest)
	cs.qqOffset = req.offset + qqCommentPage
	// 服务端若未推进分页，不让滚动触发重复请求。
	cs.more = page.More && next != "" && next != cs.qqCursor && (req.offset == 0 || len(cs.latest) > previous)
	cs.qqCursor = next
}

func appendUniqueComments(dst, src []netease.Comment) []netease.Comment {
	seen := make(map[int64]bool, len(dst)+len(src))
	for _, cm := range dst {
		seen[cm.ID] = true
	}
	for _, cm := range src {
		if !seen[cm.ID] {
			seen[cm.ID] = true
			dst = append(dst, cm)
		}
	}
	return dst
}
