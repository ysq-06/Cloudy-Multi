package app

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
)

// fallbackMedia wraps the global Ref sources registry for player.Media so that
// unplayable or missing streams on the primary source automatically fall back
// to other mounted searchable+streamable sources (QQ, v1.2 plugins, LX, etc.).
type fallbackMedia struct {
	app *app
}

var _ player.Media = (*fallbackMedia)(nil)

func (m *fallbackMedia) Lyrics(ctx context.Context, ref music.Ref) (*music.Lyrics, error) {
	return sources.Lyrics(ctx, ref)
}

func (m *fallbackMedia) Stream(ctx context.Context, ref music.Ref, quality string) (*music.Stream, error) {
	st, primaryErr := sources.Stream(ctx, ref, quality)
	if primaryErr == nil && st != nil && st.URL != "" {
		return st, nil
	}
	if m.app == nil || !m.app.settings.CrossSourceFallback {
		return nil, primaryErr
	}
	meta, ok := m.trackMeta(ref)
	if !ok || strings.TrimSpace(meta.Name) == "" {
		return nil, primaryErr
	}
	q := buildFallbackQuery(meta)
	if q == "" {
		return nil, primaryErr
	}

	for _, src := range fallbackCandidateSources(ref.Source) {
		if ctx.Err() != nil {
			break
		}
		sctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		res, err := src.Search(sctx, q, music.SearchTracks, 8, 0)
		cancel()
		if err != nil || res == nil || len(res.Tracks) == 0 {
			continue
		}
		matches := rankFallbackMatches(meta, res.Tracks)
		for _, cand := range matches[:min(2, len(matches))] {
			st2, err2 := src.Stream(ctx, cand.ID, quality)
			if err2 == nil && st2 != nil && st2.URL != "" {
				return st2, nil
			}
		}
	}
	if primaryErr != nil {
		return nil, primaryErr
	}
	return nil, music.ErrNoStream
}

func (m *fallbackMedia) trackMeta(ref music.Ref) (music.Track, bool) {
	if m.app == nil || m.app.pl == nil {
		return music.Track{}, false
	}
	if cur := m.app.pl.Current(); cur != nil && cur.Ref() == ref {
		return *cur, true
	}
	for _, tr := range m.app.pl.Queue() {
		if tr.Ref() == ref {
			return tr, true
		}
	}
	return music.Track{}, false
}

func fallbackSourcePriority(id string) int {
	switch {
	case id == "qq":
		return 0
	case strings.HasPrefix(id, "lx."):
		return 2
	case id == music.NetEase:
		return 3
	default:
		return 1
	}
}

func fallbackCandidateSources(excludeID string) []music.Source {
	all := sources.All()
	out := make([]music.Source, 0, len(all))
	for _, s := range all {
		id := s.Info().ID
		if id == "" || id == excludeID || id == music.Local {
			continue
		}
		if s.Can("search") && s.Can("stream") {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b music.Source) int {
		if c := cmp.Compare(fallbackSourcePriority(a.Info().ID), fallbackSourcePriority(b.Info().ID)); c != 0 {
			return c
		}
		return cmp.Compare(a.Info().ID, b.Info().ID)
	})
	return out
}

func buildFallbackQuery(tr music.Track) string {
	title := strings.TrimSpace(tr.Name)
	if title == "" {
		return ""
	}
	if len(tr.Artists) > 0 && strings.TrimSpace(tr.Artists[0].Name) != "" {
		return title + " " + strings.TrimSpace(tr.Artists[0].Name)
	}
	return title
}

func normalizeMatchText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if idx := strings.IndexAny(s, "([（【"); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func rankFallbackMatches(want music.Track, candidates []music.Track) []music.Track {
	wantTitle := strings.ToLower(strings.TrimSpace(want.Name))
	wantBase := normalizeMatchText(want.Name)
	wantArtists := make([]string, 0, len(want.Artists))
	for _, ar := range want.Artists {
		if n := strings.ToLower(strings.TrimSpace(ar.Name)); n != "" {
			wantArtists = append(wantArtists, n)
		}
	}

	type scored struct {
		tr    music.Track
		score int
	}
	var good []scored
	for _, cand := range candidates {
		if strings.TrimSpace(cand.ID) == "" || cand.Unavailable {
			continue
		}
		if want.Duration > 0 && cand.Duration > 0 {
			diff := want.Duration - cand.Duration
			if diff < 0 {
				diff = -diff
			}
			if diff > 8000 {
				continue
			}
		}
		candTitle := strings.ToLower(strings.TrimSpace(cand.Name))
		candBase := normalizeMatchText(cand.Name)
		score := 0
		switch {
		case candTitle == wantTitle:
			score += 100
		case wantBase != "" && candBase == wantBase:
			score += 75
		case wantBase != "" && (strings.Contains(candTitle, wantBase) || strings.Contains(wantTitle, candBase)):
			score += 40
		default:
			continue
		}
		if len(wantArtists) > 0 {
			matchedArtist := false
			for _, car := range cand.Artists {
				cn := strings.ToLower(strings.TrimSpace(car.Name))
				if cn == "" {
					continue
				}
				for _, wn := range wantArtists {
					if cn == wn || strings.Contains(cn, wn) || strings.Contains(wn, cn) {
						matchedArtist = true
						break
					}
				}
				if matchedArtist {
					break
				}
			}
			if matchedArtist {
				score += 50
			} else {
				score -= 20
			}
		}
		if score > 0 {
			good = append(good, scored{tr: cand, score: score})
		}
	}
	slices.SortFunc(good, func(a, b scored) int {
		return cmp.Compare(b.score, a.score)
	})
	out := make([]music.Track, len(good))
	for i := range good {
		out[i] = good[i].tr
	}
	return out
}
