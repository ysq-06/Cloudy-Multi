package qq

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	legacymusic "netease-music-mygo/internal/legacymusic"
	refmusic "netease-music-mygo/internal/music"
)

const maxCachedRefTracks = 2048

// RefSource adapts a qq.Client onto the upstream v1.5.5 refmusic.Source interface.
type RefSource struct {
	refmusic.Unsupported
	client *Client

	mu     sync.RWMutex
	tracks map[string]legacymusic.Track
}

// NewRefSource wraps client as a native refmusic.Source.
func NewRefSource(client *Client) *RefSource {
	return &RefSource{
		client: client,
		tracks: make(map[string]legacymusic.Track),
	}
}

// AsMusicSource returns a refmusic.Source view backed by c.
func (c *Client) AsMusicSource() *RefSource {
	return NewRefSource(c)
}

func (r *RefSource) Info() refmusic.Info {
	return refmusic.Info{
		ID:   "qq",
		Name: "QQ 音乐",
		Qualities: []refmusic.Quality{
			{ID: "standard", Label: "标准"},
			{ID: "exhigh", Label: "极高 320k"},
			{ID: "lossless", Label: "无损 FLAC"},
			{ID: "hires", Label: "Hi-Res"},
		},
	}
}

func (r *RefSource) Can(what string) bool {
	switch what {
	case "search", "stream", "lyrics", "playlists", "playlist", "account", "signOut":
		return true
	default:
		return false
	}
}

func (r *RefSource) Ext() *refmusic.Ext {
	return &refmusic.Ext{}
}

func (r *RefSource) rememberTracks(items []legacymusic.Track) {
	if len(items) == 0 {
		return
	}
	r.mu.Lock()
	if r.tracks == nil {
		r.tracks = make(map[string]legacymusic.Track)
	}
	if len(r.tracks)+len(items) > maxCachedRefTracks {
		clear(r.tracks)
	}
	for _, tr := range items {
		if tr.ID != "" {
			r.tracks[tr.ID] = tr
		}
	}
	r.mu.Unlock()
}

func (r *RefSource) lookupTrack(id string) legacymusic.Track {
	r.mu.RLock()
	tr, ok := r.tracks[id]
	r.mu.RUnlock()
	if ok {
		return tr
	}
	return legacymusic.Track{Source: "qq", ID: id}
}

func (r *RefSource) Search(ctx context.Context, query string, kind refmusic.SearchKind, limit, offset int) (*refmusic.SearchResult, error) {
	if kind != refmusic.SearchTracks {
		return nil, refmusic.ErrUnsupported
	}
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	items, err := r.client.SearchPage(ctx, query, legacymusic.KindSong, limit, offset)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	r.rememberTracks(items)
	return &refmusic.SearchResult{
		Tracks: convertLegacyTracksToRef("qq", items),
		More:   len(items) >= limit,
	}, nil
}

func (r *RefSource) Stream(ctx context.Context, id, quality string) (*refmusic.Stream, error) {
	tr := r.lookupTrack(id)
	q := parseQQRefQuality(quality)
	st, err := r.client.Stream(ctx, tr, q)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	return &refmusic.Stream{
		URL:     st.URL,
		Type:    st.Format,
		Quality: formatQQRefQuality(st.Quality, quality),
		BitRate: st.Bitrate,
		Size:    st.Size,
		Headers: st.Headers,
	}, nil
}

func (r *RefSource) Lyrics(ctx context.Context, id string) (*refmusic.Lyrics, error) {
	tr := r.lookupTrack(id)
	ly, err := r.client.Lyrics(ctx, tr)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	return convertLegacyLyricsToRef(ly), nil
}

func (r *RefSource) Playlists(ctx context.Context) ([]refmusic.Playlist, error) {
	pls, err := r.client.UserPlaylists(ctx)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	out := make([]refmusic.Playlist, 0, len(pls))
	for _, pl := range pls {
		out = append(out, refmusic.Playlist{
			ID:         strconv.FormatInt(pl.TID, 10),
			Name:       pl.Name,
			ImageURL:   pl.Cover,
			TrackCount: pl.Count,
			Mine:       true,
			Fixed:      pl.IsLiked,
		})
	}
	return out, nil
}

func (r *RefSource) Playlist(ctx context.Context, id string) (*refmusic.Playlist, error) {
	pl, tracks, err := r.client.Playlist(ctx, id, 0)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	r.rememberTracks(tracks)
	out := &refmusic.Playlist{
		ID:         id,
		TrackCount: len(tracks),
		Tracks:     convertLegacyTracksToRef("qq", tracks),
	}
	if pl != nil {
		out.Name = pl.Name
		out.ImageURL = pl.Cover
		out.Owner = pl.Owner
		if pl.Count > 0 {
			out.TrackCount = pl.Count
		}
		if pl.ID != "" {
			out.ID = pl.ID
		}
	}
	return out, nil
}

func (r *RefSource) Account(context.Context) (*refmusic.Account, error) {
	uin, _, ok := r.client.credentials()
	if !ok || strings.TrimSpace(uin) == "" {
		return nil, refmusic.ErrSignIn
	}
	return &refmusic.Account{ID: uin, Name: uin}, nil
}

func (r *RefSource) SignOut(context.Context) error {
	r.client.SetSession(Session{})
	return nil
}

// DailyTracks returns QQ Music's daily recommended tracks adapted to refmusic.Track.
func (r *RefSource) DailyTracks(ctx context.Context) ([]refmusic.Track, error) {
	items, err := r.client.DailySongs(ctx)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	r.rememberTracks(items)
	return convertLegacyTracksToRef("qq", items), nil
}

// RecommendedPlaylists returns QQ Music's recommended playlists adapted to refmusic.Playlist.
func (r *RefSource) RecommendedPlaylists(ctx context.Context, limit int) ([]refmusic.Playlist, error) {
	pls, err := r.client.RecommendedPlaylists(ctx, limit)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	out := make([]refmusic.Playlist, 0, len(pls))
	for _, pl := range pls {
		out = append(out, refmusic.Playlist{
			ID:         pl.ID,
			Name:       pl.Name,
			ImageURL:   pl.Cover,
			TrackCount: pl.Count,
			Owner:      pl.Owner,
			Updates:    pl.Update,
		})
	}
	return out, nil
}

func parseQQRefQuality(quality string) legacymusic.Quality {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "hires", "jymaster":
		return legacymusic.QualityHiRes
	case "lossless":
		return legacymusic.QualityLossless
	case "higher", "exhigh", "high":
		return legacymusic.QualityHigh
	default:
		return legacymusic.QualityStandard
	}
}

func formatQQRefQuality(q legacymusic.Quality, fallback string) string {
	switch q {
	case legacymusic.QualityHiRes:
		return "hires"
	case legacymusic.QualityLossless:
		return "lossless"
	case legacymusic.QualityHigh:
		return "exhigh"
	case legacymusic.QualityStandard:
		return "standard"
	default:
		return fallback
	}
}

func mapQQRefError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, legacymusic.ErrNeedLogin):
		return refmusic.ErrSignIn
	case errors.Is(err, legacymusic.ErrNoPermission):
		return refmusic.ErrNoCopyright
	case errors.Is(err, legacymusic.ErrNotSupported):
		return refmusic.ErrUnsupported
	default:
		return err
	}
}

func convertLegacyTracksToRef(sourceID string, items []legacymusic.Track) []refmusic.Track {
	out := make([]refmusic.Track, 0, len(items))
	for _, t := range items {
		artists := make([]refmusic.Artist, 0, len(t.Artists))
		for _, a := range t.Artists {
			if strings.TrimSpace(a) != "" {
				artists = append(artists, refmusic.Artist{Name: a})
			}
		}
		out = append(out, refmusic.Track{
			Source:   sourceID,
			ID:       t.ID,
			Name:     t.Name,
			Artists:  artists,
			Album:    refmusic.Album{Name: t.Album, ImageURL: t.Cover},
			Duration: t.Duration.Milliseconds(),
		})
	}
	return out
}

func convertLegacyLyricsToRef(ly *legacymusic.Lyrics) *refmusic.Lyrics {
	if ly == nil {
		return &refmusic.Lyrics{}
	}
	lines := make([]refmusic.LyricLine, 0, len(ly.Lines))
	for _, ln := range ly.Lines {
		var words []refmusic.LyricWord
		for _, w := range ln.Words {
			start := w.At.Milliseconds()
			end := start + w.Duration.Milliseconds()
			words = append(words, refmusic.LyricWord{
				Start: start,
				End:   end,
				Text:  w.Text,
			})
		}
		lines = append(lines, refmusic.LyricLine{
			Start:       ln.At.Milliseconds(),
			Text:        ln.Text,
			Translation: ln.Trans,
			Words:       words,
		})
	}
	return &refmusic.Lyrics{Lines: lines}
}

var _ refmusic.Source = (*RefSource)(nil)
