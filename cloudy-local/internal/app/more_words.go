package app

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/netease"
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

// useMoreWords has the player look for word-timed and bilingual lyrics across
// multiple sources while the corresponding settings are enabled.
func (a *app) useMoreWords() {
	a.syncLyricEnhancementSettings()
	buildSong := func(t netease.Track) wordlyrics.Song {
		var artists []string
		for _, ar := range t.Artists {
			name := strings.TrimSpace(strings.TrimSuffix(ar.Name, " · QQ"))
			if name != "" {
				artists = append(artists, name)
			}
		}
		var qqMid string
		if multiBridge != nil {
			qqMid = multiBridge.QQMid(t.ID)
		}
		return wordlyrics.Song{
			ID:      t.ID,
			QQMid:   qqMid,
			Name:    strings.TrimSpace(t.Name),
			Artists: artists,
			Length:  t.Length(),
		}
	}

	player.MoreWords = func(t netease.Track) []lyrics.Line {
		if !moreWordsOn.Load() {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		lines, _ := findMoreWords(ctx, buildSong(t))
		return lines
	}

	player.NeedsBilingualLyrics = func(lines []lyrics.Line) bool {
		if !lyricAutoBilingualOn.Load() {
			return false
		}
		return wordlyrics.NeedsBilingual(lines)
	}

	player.EnhanceLyrics = func(t netease.Track, base []lyrics.Line) []lyrics.Line {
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
		song := buildSong(t)
		opts := wordlyrics.Options{
			Priority:      prio,
			AutoBilingual: autoBi,
			Base:          base,
			CrossFetch: func(cctx context.Context, s *wordlyrics.Song) ([]lyrics.Line, string) {
				if multiBridge == nil {
					return nil, ""
				}
				texts, peerNE, peerQQ, ok := multiBridge.CrossLyrics(cctx, t)
				if s != nil {
					if s.ID <= 0 && peerNE > 0 {
						s.ID = peerNE
					}
					if s.QQMid == "" && peerQQ != "" {
						s.QQMid = peerQQ
					}
				}
				if !ok {
					return nil, ""
				}
				lines := lyrics.AddRoman(lyrics.Build(texts.LRC, texts.Translation, texts.YRC), texts.Roman)
				if len(lines) == 0 {
					return nil, ""
				}
				if peerQQ != "" {
					return lines, "QQ交叉"
				}
				return lines, "网易云交叉"
			},
		}
		lines, _ := wordlyrics.Enhance(ctx, song, opts)
		return lines
	}
}
