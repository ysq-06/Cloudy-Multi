package plugin

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	legacymusic "netease-music-mygo/internal/legacymusic"
	refmusic "netease-music-mygo/internal/music"
)

const maxRefAdapterCachedTracks = 2048

// RefSourceAdapter exposes a legacy API v1.x/compat `legacymusic.Provider`
// as an upstream `refmusic.Source` so unified `refmusic.Sources` registries
// can dispatch Search/Stream/Lyrics/Playlists transparently across both plugin systems.
type RefSourceAdapter struct {
	refmusic.Unsupported
	prov legacymusic.Provider
	desc SourceContribution

	mu     sync.RWMutex
	tracks map[string]legacymusic.Track
}

// NewRefSourceAdapter wraps prov + desc as a native refmusic.Source.
func NewRefSourceAdapter(prov legacymusic.Provider, desc SourceContribution) *RefSourceAdapter {
	return &RefSourceAdapter{
		prov:   prov,
		desc:   desc,
		tracks: make(map[string]legacymusic.Track),
	}
}

func (a *RefSourceAdapter) Info() refmusic.Info {
	id := strings.TrimSpace(a.desc.ID)
	if id == "" && a.prov != nil {
		id = string(a.prov.Name())
	}
	name := strings.TrimSpace(a.desc.Name)
	if name == "" {
		name = id
	}
	qualities := make([]refmusic.Quality, 0, len(a.desc.Qualities))
	for _, q := range a.desc.Qualities {
		qualities = append(qualities, refmusic.Quality{
			ID:    q,
			Label: refQualityLabel(q),
		})
	}
	if len(qualities) == 0 {
		qualities = []refmusic.Quality{
			{ID: "standard", Label: "标准"},
			{ID: "high", Label: "极高"},
			{ID: "lossless", Label: "无损"},
		}
	}
	return refmusic.Info{
		ID:        id,
		Name:      name,
		Qualities: qualities,
	}
}

func (a *RefSourceAdapter) Can(what string) bool {
	if len(a.desc.Capabilities) > 0 {
		for _, c := range a.desc.Capabilities {
			if strings.EqualFold(c, what) {
				return true
			}
		}
	}
	switch what {
	case "search", "stream", "lyrics", "playlists", "playlist":
		return true
	default:
		return false
	}
}

func (a *RefSourceAdapter) Ext() *refmusic.Ext {
	return &refmusic.Ext{}
}

func (a *RefSourceAdapter) rememberTracks(items []legacymusic.Track) {
	if len(items) == 0 {
		return
	}
	a.mu.Lock()
	if a.tracks == nil {
		a.tracks = make(map[string]legacymusic.Track)
	}
	if len(a.tracks)+len(items) > maxRefAdapterCachedTracks {
		clear(a.tracks)
	}
	for _, tr := range items {
		if tr.ID != "" {
			a.tracks[tr.ID] = tr
		}
	}
	a.mu.Unlock()
}

func (a *RefSourceAdapter) lookupTrack(id string) legacymusic.Track {
	a.mu.RLock()
	tr, ok := a.tracks[id]
	a.mu.RUnlock()
	if ok {
		return tr
	}
	return legacymusic.Track{Source: legacymusic.Source(a.Info().ID), ID: id}
}

func (a *RefSourceAdapter) Search(ctx context.Context, query string, kind refmusic.SearchKind, limit, offset int) (*refmusic.SearchResult, error) {
	if a.prov == nil {
		return nil, refmusic.ErrNoSource
	}
	lk := legacymusic.KindSong
	switch kind {
	case refmusic.SearchTracks:
		lk = legacymusic.KindSong
	case refmusic.SearchAlbums:
		lk = legacymusic.KindAlbum
	case refmusic.SearchArtists:
		lk = legacymusic.KindArtist
	case refmusic.SearchPlaylists:
		lk = legacymusic.KindPlaylist
	default:
		return nil, refmusic.ErrUnsupported
	}
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	var items []legacymusic.Track
	var total int
	var hasMore bool
	if paged, ok := a.prov.(legacymusic.PagedSearchProvider); ok {
		res, err := paged.SearchPaged(ctx, query, lk, limit, offset)
		if err != nil {
			return nil, mapLegacyRefError(err)
		}
		items = res.Items
		total = res.Total
		hasMore = res.HasMore
	} else {
		if offset > 0 {
			return &refmusic.SearchResult{}, nil
		}
		res, err := a.prov.Search(ctx, query, lk, limit)
		if err != nil {
			return nil, mapLegacyRefError(err)
		}
		items = res
	}
	a.rememberTracks(items)
	return &refmusic.SearchResult{
		Tracks: convertLegacyTracksToRef(a.Info().ID, items),
		Total:  total,
		More:   hasMore,
	}, nil
}

func (a *RefSourceAdapter) Stream(ctx context.Context, id, quality string) (*refmusic.Stream, error) {
	if a.prov == nil {
		return nil, refmusic.ErrNoSource
	}
	tr := a.lookupTrack(id)
	q := parseQualityString(quality, legacymusic.QualityStandard)
	st, err := a.prov.Stream(ctx, tr, q)
	if err != nil {
		return nil, mapLegacyRefError(err)
	}
	return &refmusic.Stream{
		URL:     st.URL,
		Type:    st.Format,
		Quality: qualityString(st.Quality),
		BitRate: st.Bitrate,
		Size:    st.Size,
		Headers: st.Headers,
	}, nil
}

func (a *RefSourceAdapter) Lyrics(ctx context.Context, id string) (*refmusic.Lyrics, error) {
	if a.prov == nil {
		return nil, refmusic.ErrNoSource
	}
	tr := a.lookupTrack(id)
	ly, err := a.prov.Lyrics(ctx, tr)
	if err != nil {
		return nil, mapLegacyRefError(err)
	}
	return convertLegacyLyricsToRef(ly), nil
}

func (a *RefSourceAdapter) Playlists(ctx context.Context) ([]refmusic.Playlist, error) {
	if a.prov == nil {
		return nil, refmusic.ErrNoSource
	}
	pls, err := a.prov.Playlists(ctx)
	if err != nil {
		return nil, mapLegacyRefError(err)
	}
	out := make([]refmusic.Playlist, 0, len(pls))
	for _, pl := range pls {
		out = append(out, refmusic.Playlist{
			ID:         pl.ID,
			Name:       pl.Name,
			ImageURL:   pl.Cover,
			TrackCount: pl.Count,
			Owner:      pl.Owner,
		})
	}
	return out, nil
}

func (a *RefSourceAdapter) Playlist(ctx context.Context, id string) (*refmusic.Playlist, error) {
	if a.prov == nil {
		return nil, refmusic.ErrNoSource
	}
	var pl *legacymusic.Playlist
	var tracks []legacymusic.Track
	var err error
	if ps, ok := a.prov.(legacymusic.PlaylistSource); ok {
		pl, tracks, err = ps.Playlist(ctx, id, 0)
	} else {
		tracks, err = a.prov.PlaylistTracks(ctx, legacymusic.Playlist{Source: legacymusic.Source(a.Info().ID), ID: id})
	}
	if err != nil {
		return nil, mapLegacyRefError(err)
	}
	a.rememberTracks(tracks)
	out := &refmusic.Playlist{
		ID:         id,
		TrackCount: len(tracks),
		Tracks:     convertLegacyTracksToRef(a.Info().ID, tracks),
	}
	if pl != nil {
		if pl.ID != "" {
			out.ID = pl.ID
		}
		out.Name = pl.Name
		out.ImageURL = pl.Cover
		out.Owner = pl.Owner
		if pl.Count > 0 {
			out.TrackCount = pl.Count
		}
	}
	return out, nil
}

func refQualityLabel(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "hires", "jymaster":
		return "Hi-Res"
	case "lossless":
		return "无损 FLAC"
	case "high", "exhigh", "higher":
		return "极高"
	default:
		return "标准"
	}
}

func mapLegacyRefError(err error) error {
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
	for i, ln := range ly.Lines {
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
		startMs := ln.At.Milliseconds()
		endMs := startMs
		if n := len(words); n > 0 && words[n-1].End > startMs {
			endMs = words[n-1].End
		} else {
			end := ln.At + 6*time.Second
			if i+1 < len(ly.Lines) && ly.Lines[i+1].At > ln.At {
				end = min(end, ly.Lines[i+1].At)
			}
			endMs = end.Milliseconds()
		}
		lines = append(lines, refmusic.LyricLine{
			Start:       startMs,
			End:         endMs,
			Text:        ln.Text,
			Translation: ln.Trans,
			Words:       words,
		})
	}
	return &refmusic.Lyrics{Lines: lines}
}

var _ refmusic.Source = (*RefSourceAdapter)(nil)
