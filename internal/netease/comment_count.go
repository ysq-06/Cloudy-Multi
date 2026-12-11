package netease

import (
	"context"
	"errors"
	"net/url"
)

// SongCommentCount reads the song thread's reported total without requesting a
// page of latest comments. Missing or negative totals are not confirmed zeros.
func SongCommentCount(ctx context.Context, id int64) (int, error) {
	if id <= 0 {
		return -1, errors.New("netease: invalid song ID")
	}
	song := Track{ID: id}
	var res struct {
		Total *int `json:"total"`
	}
	if err := getContext(ctx, "/api/v1/resource/comments/"+song.Thread(), url.Values{"limit": {"0"}, "offset": {"0"}}, &res); err != nil {
		return -1, err
	}
	if res.Total == nil || *res.Total < 0 {
		return -1, errors.New("netease: missing or invalid comment total")
	}
	return *res.Total, nil
}
