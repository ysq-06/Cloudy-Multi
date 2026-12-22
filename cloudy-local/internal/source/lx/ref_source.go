package lx

import (
	"context"
	"strings"

	refmusic "netease-music-mygo/internal/music"
)

// RefSource exposes an enabled LX Music custom audio source Entry as an
// upstream refmusic.Source so it can participate directly in refmusic.Sources.
type RefSource struct {
	refmusic.Unsupported
	entry  Entry
	client *Client
}

// NewRefSource wraps entry as a refmusic.Source backed by lx.Client.
func NewRefSource(entry Entry) *RefSource {
	id := strings.TrimSpace(entry.ID)
	name := strings.TrimSpace(entry.Name)
	if name == "" {
		name = id
	}
	entry.ID = id
	entry.Name = name
	return &RefSource{
		entry: entry,
		client: New(Config{
			Enabled:    true,
			BaseURL:    entry.BaseURL,
			APIKey:     entry.APIKey,
			ScriptName: name,
			Script:     entry.Script,
		}),
	}
}

// SourceID returns the canonical source ID ("lx.<entryID>").
func (r *RefSource) SourceID() string {
	return "lx." + r.entry.ID
}

func (r *RefSource) Info() refmusic.Info {
	return refmusic.Info{
		ID:   r.SourceID(),
		Name: r.entry.Name,
		Qualities: []refmusic.Quality{
			{ID: "standard", Label: "标准"},
			{ID: "high", Label: "极高 320k"},
			{ID: "lossless", Label: "无损 FLAC"},
			{ID: "hires", Label: "Hi-Res"},
		},
	}
}

func (r *RefSource) Can(what string) bool {
	return what == "stream"
}

func (r *RefSource) Ext() *refmusic.Ext {
	return &refmusic.Ext{}
}

func (r *RefSource) Stream(ctx context.Context, id, quality string) (*refmusic.Stream, error) {
	if !r.entry.Enabled {
		return nil, refmusic.ErrNoSource
	}
	platforms := NormalizePlatforms(r.entry.Platforms)
	if len(platforms) == 0 {
		platforms = []string{SourceNetease, SourceQQ}
	}
	ordered := orderLXPlatformsForID(platforms, id)
	var lastErr error
	for _, plat := range ordered {
		res, err := r.client.StreamURL(ctx, plat, id, quality)
		if err == nil && res != nil && strings.TrimSpace(res.URL) != "" {
			format := strings.ToLower(strings.TrimSpace(res.Format))
			if format == "" {
				format = "mp3"
			}
			q := strings.TrimSpace(res.Quality)
			if q == "" {
				q = quality
			}
			return &refmusic.Stream{
				URL:     res.URL,
				Type:    format,
				Quality: q,
			}, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, refmusic.ErrNoStream
}

var _ refmusic.Source = (*RefSource)(nil)

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func orderLXPlatformsForID(platforms []string, id string) []string {
	if len(platforms) <= 1 {
		return platforms
	}
	clean, _ := splitQQSongID(id)
	prefer := SourceQQ
	if isDigitsOnly(clean) {
		prefer = SourceNetease
	}
	out := make([]string, 0, len(platforms))
	for _, p := range platforms {
		if p == prefer {
			out = append(out, p)
		}
	}
	for _, p := range platforms {
		if p != prefer {
			out = append(out, p)
		}
	}
	return out
}
