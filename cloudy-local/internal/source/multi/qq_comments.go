package multi

import (
	"context"
	"math"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

// QQComments resolves a registered QQ track and never falls back to NetEase.
// Total is -1 if the public API did not confirm a total.
func (b *Bridge) QQComments(ctx context.Context, id int64, offset, limit int) (*ncm.Comments, error) {
	page, _, err := b.QQCommentsPage(ctx, id, offset, limit, "")
	return page, err
}

// QQCommentsPage returns the next cursor separately from the common comment
// result. Callers pass it back for the next offset in the same comment view.
func (b *Bridge) QQCommentsPage(ctx context.Context, id int64, offset, limit int, cursor string) (*ncm.Comments, string, error) {
	t, registered := b.lookup(id)
	if !registered || t.Source != "qq" {
		return nil, "", music.ErrNotSupported
	}
	p, ok := b.providerOf("qq").(interface {
		CommentsPage(context.Context, music.Track, int, int, string) (*qq.Comments, error)
	})
	if !ok {
		return nil, "", music.ErrNotSupported
	}
	page, err := p.CommentsPage(ctx, t, offset, limit, cursor)
	if err != nil {
		return nil, "", err
	}
	if page == nil {
		return nil, "", ncm.ErrUnavailable
	}
	return &ncm.Comments{
		Hot: convertQQComments(page.Hot), Latest: convertQQComments(page.Latest),
		Total: page.Total, More: page.More,
	}, page.Cursor, nil
}

// QQCommentCount resolves a registered QQ track and only asks for the public count.
func (b *Bridge) QQCommentCount(ctx context.Context, id int64) (int, error) {
	t, registered := b.lookup(id)
	if !registered || t.Source != "qq" {
		return -1, music.ErrNotSupported
	}
	p, ok := b.providerOf("qq").(interface {
		CommentCount(context.Context, music.Track) (int, error)
	})
	if !ok {
		return -1, music.ErrNotSupported
	}
	return p.CommentCount(ctx, t)
}

func convertQQComments(in []qq.Comment) []ncm.Comment {
	out := make([]ncm.Comment, 0, len(in))
	for _, c := range in {
		// QQ comment IDs can be opaque strings; the drawer needs a stable key
		// across hot/latest/pages. Use a separate namespace from track IDs.
		comment := ncm.Comment{ID: synthID("qq-comment", c.ID), Content: c.Content, LikedCount: c.Praise}
		if c.PubTime > 0 && c.PubTime <= math.MaxInt64/1000 {
			comment.Time = c.PubTime * 1000
		}
		comment.User.Nickname = c.Nick
		comment.User.AvatarURL = c.Avatar
		comment.IPLocation.Location = c.Location
		out = append(out, comment)
	}
	return out
}
