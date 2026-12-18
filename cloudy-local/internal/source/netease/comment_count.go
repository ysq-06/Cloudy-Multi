package netease

import (
	"context"
	"strconv"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
)

// CommentCount implements the optional aggregate-song ranking capability.
func (c *Client) CommentCount(ctx context.Context, track music.Track) (int, error) {
	if track.Source != c.Name() {
		return -1, music.ErrNotSupported
	}
	id, err := strconv.ParseInt(track.ID, 10, 64)
	if err != nil {
		return -1, err
	}
	return ncm.SongCommentCount(ctx, id)
}
