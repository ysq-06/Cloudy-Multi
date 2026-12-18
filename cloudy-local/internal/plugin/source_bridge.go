package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/legacymusic/lrc"
)

type searchFlight struct {
	done chan struct{}
	res  music.SearchPageResult
	err  error
}

type lyricsFlight struct {
	done chan struct{}
	res  *music.Lyrics
	err  error
}

// PluginMusicProvider bridges a JS plugin's source adapter object onto the
// host's standard `music.Provider` (+ optional `music.PlaylistSource`) interface.
type PluginMusicProvider struct {
	rt      *Runtime
	desc    SourceContribution
	adapter *goja.Object

	flightMu      sync.Mutex
	searchFlights map[string]*searchFlight
	lyricsFlights map[string]*lyricsFlight
}

func newPluginMusicProvider(rt *Runtime, desc SourceContribution, adapter *goja.Object) *PluginMusicProvider {
	return &PluginMusicProvider{
		rt:            rt,
		desc:          desc,
		adapter:       adapter,
		searchFlights: make(map[string]*searchFlight),
		lyricsFlights: make(map[string]*lyricsFlight),
	}
}

func (p *PluginMusicProvider) Name() music.Source { return music.Source(p.desc.ID) }

func (p *PluginMusicProvider) Descriptor() SourceContribution { return p.desc }

func (p *PluginMusicProvider) Search(ctx context.Context, query string, kind music.Kind, limit int) ([]music.Track, error) {
	res, err := p.SearchPaged(ctx, query, kind, limit, 0)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

func (p *PluginMusicProvider) SearchPaged(ctx context.Context, query string, kind music.Kind, limit, offset int) (music.SearchPageResult, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	key := fmt.Sprintf("%s\x00%d\x00%d\x00%d", query, kind, limit, offset)
	p.flightMu.Lock()
	if p.searchFlights == nil {
		p.searchFlights = make(map[string]*searchFlight)
	}
	fl, joined := p.searchFlights[key]
	if !joined {
		fl = &searchFlight{done: make(chan struct{})}
		p.searchFlights[key] = fl
		timeout := p.rt.callTimeout
		if timeout <= 0 {
			timeout = defaultCallTimeout
		}
		go func() {
			callCtx, cancel := context.WithTimeout(context.Background(), timeout)
			res, err := p.doSearchPaged(callCtx, query, kind, limit, offset)
			cancel()
			fl.res = res
			fl.err = err
			p.flightMu.Lock()
			if cur, ok := p.searchFlights[key]; ok && cur == fl {
				delete(p.searchFlights, key)
			}
			p.flightMu.Unlock()
			close(fl.done)
		}()
	}
	p.flightMu.Unlock()

	if ctx == nil {
		<-fl.done
		return fl.res, fl.err
	}
	select {
	case <-fl.done:
		return fl.res, fl.err
	case <-ctx.Done():
		return music.SearchPageResult{}, ctx.Err()
	}
}

func (p *PluginMusicProvider) doSearchPaged(ctx context.Context, query string, kind music.Kind, limit, offset int) (music.SearchPageResult, error) {
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, "search", query, kindString(kind), limit, offset)
	if err != nil {
		return music.SearchPageResult{}, err
	}
	if val == nil {
		return music.SearchPageResult{}, nil
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return music.SearchPageResult{}, err
	}

	var items []jsTrack
	var total int
	var hasMore bool
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") {
		var page jsSearchPage
		if err := json.Unmarshal(raw, &page); err != nil {
			return music.SearchPageResult{}, err
		}
		items = page.Items
		total = page.Total
		hasMore = page.HasMore
	} else {
		if err := json.Unmarshal(raw, &items); err != nil {
			return music.SearchPageResult{}, err
		}
	}
	return music.SearchPageResult{
		Items:   convertJSTracks(p.Name(), items),
		Total:   total,
		HasMore: hasMore,
	}, nil
}

func convertJSTracks(src music.Source, items []jsTrack) []music.Track {
	out := make([]music.Track, 0, len(items))
	for _, it := range items {
		id := strings.TrimSpace(it.ID)
		name := strings.TrimSpace(it.Name)
		if id == "" || name == "" {
			continue
		}
		out = append(out, music.Track{
			Source:   src,
			ID:       id,
			Name:     name,
			Artists:  it.Artists,
			Album:    strings.TrimSpace(it.Album),
			Duration: time.Duration(it.DurationMs) * time.Millisecond,
			Cover:    strings.TrimSpace(it.Cover),
			Extra:    it.Extra,
		})
	}
	return out
}

func (p *PluginMusicProvider) trackArg(t music.Track) map[string]any {
	return map[string]any{
		"id":         t.ID,
		"source":     string(p.Name()),
		"name":       t.Name,
		"artists":    t.Artists,
		"album":      t.Album,
		"durationMs": t.Duration.Milliseconds(),
		"cover":      t.Cover,
		"extra":      t.Extra,
	}
}

func (p *PluginMusicProvider) Stream(ctx context.Context, t music.Track, q music.Quality) (*music.Stream, error) {
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, "getStream", p.trackArg(t), qualityString(q))
	if err != nil {
		return nil, err
	}
	if val == nil {
		return nil, music.ErrNoPermission
	}
	var js jsStream
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &js); err != nil {
		return nil, err
	}
	streamURL := strings.TrimSpace(js.URL)
	if streamURL == "" {
		return nil, errors.New("plugin stream returned empty URL")
	}
	format := strings.ToLower(strings.TrimSpace(js.Format))
	if format == "" {
		format = "mp3"
	}
	var expires time.Time
	if js.ExpiresAt > 0 {
		expires = time.UnixMilli(js.ExpiresAt)
	}
	return &music.Stream{
		URL:       streamURL,
		Format:    format,
		Quality:   parseQualityString(js.Quality, q),
		Bitrate:   js.Bitrate,
		Size:      js.Size,
		Expires:   expires,
		IsPreview: js.IsPreview,
		Headers:   js.Headers,
	}, nil
}

func (p *PluginMusicProvider) Lyrics(ctx context.Context, t music.Track) (*music.Lyrics, error) {
	key := t.ID + "\x00" + t.Name + "\x00" + strings.Join(t.Artists, ",")
	p.flightMu.Lock()
	if p.lyricsFlights == nil {
		p.lyricsFlights = make(map[string]*lyricsFlight)
	}
	fl, joined := p.lyricsFlights[key]
	if !joined {
		fl = &lyricsFlight{done: make(chan struct{})}
		p.lyricsFlights[key] = fl
		timeout := p.rt.callTimeout
		if timeout <= 0 {
			timeout = defaultCallTimeout
		}
		go func() {
			callCtx, cancel := context.WithTimeout(context.Background(), timeout)
			res, err := p.doLyrics(callCtx, t)
			cancel()
			fl.res = res
			fl.err = err
			p.flightMu.Lock()
			if cur, ok := p.lyricsFlights[key]; ok && cur == fl {
				delete(p.lyricsFlights, key)
			}
			p.flightMu.Unlock()
			close(fl.done)
		}()
	}
	p.flightMu.Unlock()

	if ctx == nil {
		<-fl.done
		return fl.res, fl.err
	}
	select {
	case <-fl.done:
		return fl.res, fl.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *PluginMusicProvider) doLyrics(ctx context.Context, t music.Track) (*music.Lyrics, error) {
	trackArg := map[string]any{
		"id":         t.ID,
		"source":     string(p.Name()),
		"name":       t.Name,
		"artists":    t.Artists,
		"album":      t.Album,
		"durationMs": t.Duration.Milliseconds(),
		"extra":      t.Extra,
	}
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, "getLyrics", trackArg)
	if err != nil {
		if errors.Is(err, music.ErrNotSupported) {
			return &music.Lyrics{}, nil
		}
		return nil, err
	}
	if val == nil {
		return &music.Lyrics{}, nil
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	return parseJSLyricsPayload(raw)
}

func parseJSLyricsPayload(raw []byte) (*music.Lyrics, error) {
	var js jsLyrics
	if err := json.Unmarshal(raw, &js); err != nil {
		return nil, err
	}
	if js.KRC != "" {
		decoded := js.KRC
		if !strings.HasPrefix(strings.TrimSpace(decoded), "[") {
			if text, decErr := lyrics.DecodeKRC(decoded); decErr == nil {
				decoded = text
			}
		}
		if parsed := lyrics.ParseKRC(decoded); len(parsed) > 0 {
			return fromInternalLyrics(parsed), nil
		}
	}
	if len(js.Lines) > 0 {
		out := &music.Lyrics{Lines: make([]music.LyricLine, 0, len(js.Lines))}
		for _, ln := range js.Lines {
			var words []music.LyricWord
			if len(ln.Words) > 0 {
				words = make([]music.LyricWord, 0, len(ln.Words))
				for _, w := range ln.Words {
					words = append(words, music.LyricWord{
						At:       time.Duration(w.AtMs) * time.Millisecond,
						Duration: time.Duration(w.DurationMs) * time.Millisecond,
						Text:     w.Text,
					})
				}
			}
			out.Lines = append(out.Lines, music.LyricLine{
				At:    time.Duration(ln.AtMs) * time.Millisecond,
				Text:  ln.Text,
				Trans: ln.Trans,
				Roma:  ln.Roma,
				Words: words,
			})
		}
		return out, nil
	}
	if strings.TrimSpace(js.LRC) != "" {
		parsed, err := lrc.Parse(js.LRC)
		if err != nil {
			return &music.Lyrics{}, nil
		}
		if strings.TrimSpace(js.Trans) != "" {
			lrc.AttachTranslation(parsed, js.Trans)
		}
		return parsed, nil
	}
	return &music.Lyrics{}, nil
}

func (p *PluginMusicProvider) Playlists(ctx context.Context) ([]music.Playlist, error) {
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, "getUserPlaylists")
	if err != nil {
		return nil, err
	}
	if val == nil {
		return nil, nil
	}
	var items []jsPlaylist
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	out := make([]music.Playlist, 0, len(items))
	for _, it := range items {
		if it.ID == "" {
			continue
		}
		out = append(out, music.Playlist{
			Source: p.Name(),
			ID:     it.ID,
			Name:   it.Name,
			Cover:  it.Cover,
			Count:  it.Count,
			Owner:  it.Owner,
		})
	}
	return out, nil
}

func (p *PluginMusicProvider) PlaylistTracks(ctx context.Context, pl music.Playlist) ([]music.Track, error) {
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, "getPlaylistTracks", map[string]any{
		"id":   pl.ID,
		"name": pl.Name,
	})
	if err != nil {
		return nil, err
	}
	if val == nil {
		return nil, nil
	}
	var items []jsTrack
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	out := make([]music.Track, 0, len(items))
	for _, it := range items {
		if it.ID == "" || it.Name == "" {
			continue
		}
		out = append(out, music.Track{
			Source:   p.Name(),
			ID:       it.ID,
			Name:     it.Name,
			Artists:  it.Artists,
			Album:    it.Album,
			Duration: time.Duration(it.DurationMs) * time.Millisecond,
			Cover:    it.Cover,
			Extra:    it.Extra,
		})
	}
	return out, nil
}

// Charts implements optional music.ChartSource for plugin adapters exposing `getCharts()`.
func (p *PluginMusicProvider) Charts(ctx context.Context) ([]music.Playlist, error) {
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, "getCharts")
	if err != nil {
		return nil, err
	}
	if val == nil {
		return nil, nil
	}
	var items []jsPlaylist
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	out := make([]music.Playlist, 0, len(items))
	for _, it := range items {
		if it.ID == "" {
			continue
		}
		out = append(out, music.Playlist{
			Source: p.Name(),
			ID:     it.ID,
			Name:   it.Name,
			Cover:  it.Cover,
			Count:  it.Count,
			Owner:  it.Owner,
		})
	}
	return out, nil
}

// PluginComment describes a comment returned by a plugin source.
type PluginComment struct {
	ID         string `json:"id"`
	User       string `json:"user"`
	Avatar     string `json:"avatar"`
	Content    string `json:"content"`
	Time       int64  `json:"time"`
	LikedCount int    `json:"likedCount"`
}

// Optional hooks accept either an array or an {items,total} page.
func sourceItems[T any](ctx context.Context, p *PluginMusicProvider, method string, args ...any) ([]T, int, error) {
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, method, args...)
	if err != nil || val == nil {
		return nil, 0, err
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, 0, err
	}
	var page struct {
		Items []T `json:"items"`
		Total int `json:"total"`
	}
	if raw[0] == '[' {
		err = json.Unmarshal(raw, &page.Items)
		page.Total = len(page.Items)
	} else {
		err = json.Unmarshal(raw, &page)
	}
	return page.Items, page.Total, err
}

func (p *PluginMusicProvider) optionalTracks(ctx context.Context, method string, args ...any) ([]music.Track, error) {
	items, _, err := sourceItems[jsTrack](ctx, p, method, args...)
	if err != nil {
		return nil, err
	}
	return convertJSTracks(p.Name(), items), nil
}

func (p *PluginMusicProvider) DailySongs(ctx context.Context) ([]music.Track, error) {
	return p.optionalTracks(ctx, "getDailySongs")
}

func (p *PluginMusicProvider) ArtistSongs(ctx context.Context, artistID string, limit, offset int) ([]music.Track, error) {
	return p.optionalTracks(ctx, "getArtistSongs", artistID, limit, offset)
}

func (p *PluginMusicProvider) AlbumTracks(ctx context.Context, albumID string) ([]music.Track, error) {
	return p.optionalTracks(ctx, "getAlbumTracks", albumID)
}

func (p *PluginMusicProvider) Comments(ctx context.Context, t music.Track, offset, limit int) ([]PluginComment, int, error) {
	return sourceItems[PluginComment](ctx, p, "getComments", p.trackArg(t), offset, limit)
}

type jsSearchPage struct {
	Items   []jsTrack `json:"items"`
	Total   int       `json:"total"`
	HasMore bool      `json:"hasMore"`
}

type jsTrack struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Artists    []string          `json:"artists"`
	Album      string            `json:"album"`
	DurationMs int64             `json:"durationMs"`
	Cover      string            `json:"cover"`
	Extra      map[string]string `json:"extra"`
}

type jsStream struct {
	URL       string            `json:"url"`
	Format    string            `json:"format"`
	Quality   string            `json:"quality"`
	Bitrate   int               `json:"bitrate"`
	Size      int64             `json:"size"`
	ExpiresAt int64             `json:"expiresAt"`
	IsPreview bool              `json:"isPreview"`
	Headers   map[string]string `json:"headers"`
}

type jsLyricWord struct {
	AtMs       int64  `json:"atMs"`
	DurationMs int64  `json:"durationMs"`
	Text       string `json:"text"`
}

type jsLyrics struct {
	LRC   string `json:"lrc"`
	Trans string `json:"trans"`
	KRC   string `json:"krc"`
	Lines []struct {
		AtMs  int64         `json:"atMs"`
		Text  string        `json:"text"`
		Trans string        `json:"trans"`
		Roma  string        `json:"roma"`
		Words []jsLyricWord `json:"words"`
	} `json:"lines"`
}

type jsPlaylist struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Cover string `json:"cover"`
	Count int    `json:"count"`
	Owner string `json:"owner"`
}

func fromInternalLyrics(lines []lyrics.Line) *music.Lyrics {
	out := &music.Lyrics{Lines: make([]music.LyricLine, 0, len(lines))}
	for _, ln := range lines {
		words := make([]music.LyricWord, 0, len(ln.Words))
		for _, w := range ln.Words {
			var dur time.Duration
			if w.End > w.Start {
				dur = w.End - w.Start
			}
			words = append(words, music.LyricWord{At: w.Start, Duration: dur, Text: w.Text})
		}
		out.Lines = append(out.Lines, music.LyricLine{
			At:    ln.At,
			Text:  ln.Text,
			Trans: ln.Translation,
			Roma:  ln.Roman,
			Words: words,
		})
	}
	return out
}

func kindString(k music.Kind) string {
	switch k {
	case music.KindAlbum:
		return "album"
	case music.KindArtist:
		return "artist"
	case music.KindPlaylist:
		return "playlist"
	default:
		return "song"
	}
}

func qualityString(q music.Quality) string {
	switch q {
	case music.QualityHigh:
		return "high"
	case music.QualityLossless:
		return "lossless"
	case music.QualityHiRes:
		return "hires"
	default:
		return "standard"
	}
}

func parseQualityString(raw string, fallback music.Quality) music.Quality {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "standard", "128":
		return music.QualityStandard
	case "high", "exhigh", "320":
		return music.QualityHigh
	case "lossless", "flac", "sq":
		return music.QualityLossless
	case "hires", "hi-res", "master", "jymaster":
		return music.QualityHiRes
	default:
		return fallback
	}
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
