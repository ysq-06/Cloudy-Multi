package app

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/wordlyrics"
)

// moreWordsOn / lyricAutoBilingualOn / lyricPriorityVal hold lyric settings for background goroutines.
var (
	moreWordsOn          atomic.Bool
	lyricAutoBilingualOn atomic.Bool
	lyricPriorityVal     atomic.Value // string
)

// findMoreWords is wordlyrics.Find; tests replace it.
var findMoreWords = wordlyrics.Find

// useMediaCover tells the player how large a cover the system's media
// controls get; again, it fetches the cover of what plays at that size.
func (a *app) useMediaCover(again bool) {
	n := a.settings.MediaCover
	switch {
	case n == 0:
		n = 600
	case n < 0:
		n = 0
	}
	if int(player.CoverSize.Load()) == n {
		return
	}
	player.CoverSize.Store(int32(n))
	if again && a.pl != nil {
		a.pl.RefreshCover()
	}
}

func (a *app) syncLyricEnhancementSettings() {
	moreWordsOn.Store(a.settings.MoreWords)
	lyricAutoBilingualOn.Store(a.settings.LyricAutoTranslateFetch)
	lyricPriorityVal.Store(string(wordlyrics.NormalizePriority(a.settings.LyricPriority)))
}

func currentLyricPriority() wordlyrics.Priority {
	if v, ok := lyricPriorityVal.Load().(string); ok {
		return wordlyrics.NormalizePriority(v)
	}
	return wordlyrics.PriorityBilingualWord
}

func crossFetchPeerLyrics(ctx context.Context, played music.Track, s *wordlyrics.Song) ([]lyrics.Line, string) {
	peerID := "qq"
	peerLabel := "QQ交叉"
	if played.Source == "qq" {
		peerID = music.NetEase
		peerLabel = "网易云交叉"
	}
	src, err := sources.Of(music.Ref{Source: peerID})
	if err != nil || !src.Can("search") || !src.Can("lyrics") {
		return nil, ""
	}
	q := strings.TrimSpace(played.Name)
	if len(played.Artists) > 0 && strings.TrimSpace(played.Artists[0].Name) != "" {
		q += " " + strings.TrimSpace(played.Artists[0].Name)
	}
	if q == "" {
		return nil, ""
	}
	res, err := src.Search(ctx, q, music.SearchTracks, 5, 0)
	if err != nil || res == nil || len(res.Tracks) == 0 {
		return nil, ""
	}
	wantName := strings.ToLower(strings.TrimSpace(played.Name))
	var best *music.Track
	for i := range res.Tracks {
		cand := &res.Tracks[i]
		if strings.EqualFold(strings.TrimSpace(cand.Name), wantName) || strings.Contains(strings.ToLower(cand.Name), wantName) {
			best = cand
			break
		}
	}
	if best == nil {
		best = &res.Tracks[0]
	}
	if s != nil {
		if peerID == "qq" && s.QQMid == "" {
			s.QQMid = best.ID
		}
		if peerID == music.NetEase && s.ID <= 0 {
			s.ID = neteaseNum(best.ID)
		}
	}
	ly, err := src.Lyrics(ctx, best.ID)
	if err != nil || ly == nil {
		return nil, ""
	}
	lines := lyrics.FromSource(ly)
	if len(lines) == 0 {
		return nil, ""
	}
	return lines, peerLabel
}

// useMoreWords has the player look for word-timed and bilingual lyrics across
// multiple sources while the corresponding settings are enabled.
func (a *app) useMoreWords() {
	a.syncLyricEnhancementSettings()
	buildSong := func(played music.Track) wordlyrics.Song {
		var artists []string
		for _, ar := range played.Artists {
			if name := strings.TrimSpace(ar.Name); name != "" {
				artists = append(artists, name)
			}
		}
		song := wordlyrics.Song{
			Name:    strings.TrimSpace(played.Name),
			Artists: artists,
			Length:  time.Duration(played.Duration) * time.Millisecond,
		}
		if played.Source == music.NetEase {
			song.ID = neteaseNum(played.ID)
		} else if played.Source == "qq" {
			song.QQMid = strings.TrimSpace(played.ID)
		}
		return song
	}

	player.MoreWords = func(played music.Track) []lyrics.Line {
		if !moreWordsOn.Load() {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		lines, _ := findMoreWords(ctx, buildSong(played))
		return lines
	}

	player.NeedsBilingualLyrics = func(lines []lyrics.Line) bool {
		if !lyricAutoBilingualOn.Load() {
			return false
		}
		return wordlyrics.NeedsBilingual(lines)
	}

	player.EnhanceLyrics = func(played music.Track, base []lyrics.Line) []lyrics.Line {
		more := moreWordsOn.Load()
		autoBi := lyricAutoBilingualOn.Load()
		prio := currentLyricPriority()
		if (!more && !autoBi) || prio == wordlyrics.PrioritySourceOnly {
			return nil
		}
		if !more && len(base) > 0 && !wordlyrics.NeedsBilingual(base) {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		song := buildSong(played)
		opts := wordlyrics.Options{
			Priority:      prio,
			AutoBilingual: autoBi,
			Base:          base,
			CrossFetch: func(cctx context.Context, s *wordlyrics.Song) ([]lyrics.Line, string) {
				return crossFetchPeerLyrics(cctx, played, s)
			},
		}
		lines, _ := wordlyrics.Enhance(ctx, song, opts)
		return lines
	}
}
