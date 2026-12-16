package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dop251/goja"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/music/lrc"
)

// PluginMusicProvider bridges a JS plugin's source adapter object onto the
// host's standard `music.Provider` (+ optional `music.PlaylistSource`) interface.
type PluginMusicProvider struct {
	rt      *Runtime
	desc    SourceContribution
	adapter *goja.Object
}

func newPluginMusicProvider(rt *Runtime, desc SourceContribution, adapter *goja.Object) *PluginMusicProvider {
	return &PluginMusicProvider{
		rt:      rt,
		desc:    desc,
		adapter: adapter,
	}
}

func (p *PluginMusicProvider) Name() music.Source { return music.Source(p.desc.ID) }

func (p *PluginMusicProvider) Descriptor() SourceContribution { return p.desc }

func (p *PluginMusicProvider) Search(ctx context.Context, query string, kind music.Kind, limit int) ([]music.Track, error) {
	if limit <= 0 {
		limit = 20
	}
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, "search", query, kindString(kind), limit)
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
		id := strings.TrimSpace(it.ID)
		name := strings.TrimSpace(it.Name)
		if id == "" || name == "" {
			continue
		}
		out = append(out, music.Track{
			Source:   p.Name(),
			ID:       id,
			Name:     name,
			Artists:  it.Artists,
			Album:    strings.TrimSpace(it.Album),
			Duration: time.Duration(it.DurationMs) * time.Millisecond,
			Cover:    strings.TrimSpace(it.Cover),
			Extra:    it.Extra,
		})
	}
	return out, nil
}

func (p *PluginMusicProvider) Stream(ctx context.Context, t music.Track, q music.Quality) (*music.Stream, error) {
	trackArg := map[string]any{
		"id":         t.ID,
		"source":     string(p.Name()),
		"name":       t.Name,
		"artists":    t.Artists,
		"album":      t.Album,
		"durationMs": t.Duration.Milliseconds(),
		"cover":      t.Cover,
		"extra":      t.Extra,
	}
	val, err := p.rt.CallObjectMethod(ctx, p.adapter, "getStream", trackArg, qualityString(q))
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
	return &music.Stream{
		URL:     streamURL,
		Format:  format,
		Quality: parseQualityString(js.Quality, q),
		Headers: js.Headers,
	}, nil
}

func (p *PluginMusicProvider) Lyrics(ctx context.Context, t music.Track) (*music.Lyrics, error) {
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
	var js jsLyrics
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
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
			out.Lines = append(out.Lines, music.LyricLine{
				At:    time.Duration(ln.AtMs) * time.Millisecond,
				Text:  ln.Text,
				Trans: ln.Trans,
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
	URL     string            `json:"url"`
	Format  string            `json:"format"`
	Quality string            `json:"quality"`
	Headers map[string]string `json:"headers"`
}

type jsLyrics struct {
	LRC   string `json:"lrc"`
	Trans string `json:"trans"`
	KRC   string `json:"krc"`
	Lines []struct {
		AtMs  int64  `json:"atMs"`
		Text  string `json:"text"`
		Trans string `json:"trans"`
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
			words = append(words, music.LyricWord{At: w.Start, Text: w.Text})
		}
		out.Lines = append(out.Lines, music.LyricLine{
			At:    ln.At,
			Text:  ln.Text,
			Trans: ln.Translation,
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
	case "lossless", "flac", "hires", "sq", "master":
		return music.QualityLossless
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
