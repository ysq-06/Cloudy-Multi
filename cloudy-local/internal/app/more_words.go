package app

import (
	"context"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"netease-music-mygo/internal/diag"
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
	type peerSpec struct {
		id    string
		label string
	}
	var peers []peerSpec
	switch played.Source {
	case music.NetEase, "":
		peers = []peerSpec{{id: "qq", label: "QQ交叉"}}
	case "qq":
		peers = []peerSpec{{id: music.NetEase, label: "网易云交叉"}}
	default:
		peers = []peerSpec{
			{id: "qq", label: "QQ交叉"},
			{id: music.NetEase, label: "网易云交叉"},
		}
	}

	q := strings.TrimSpace(played.Name)
	if len(played.Artists) > 0 && strings.TrimSpace(played.Artists[0].Name) != "" {
		q += " " + strings.TrimSpace(played.Artists[0].Name)
	}
	if q == "" {
		return nil, ""
	}
	wantName := strings.ToLower(strings.TrimSpace(played.Name))
	wantArtist := ""
	if len(played.Artists) > 0 {
		wantArtist = strings.ToLower(strings.TrimSpace(played.Artists[0].Name))
	}

	var fallbackLines []lyrics.Line
	var fallbackLabel string
	for _, peer := range peers {
		src, err := sources.Of(music.Ref{Source: peer.id})
		if err != nil || !src.Can("search") || !src.Can("lyrics") {
			continue
		}
		pCtx, pCancel := context.WithTimeout(ctx, 5*time.Second)
		res, err := src.Search(pCtx, q, music.SearchTracks, 5, 0)
		if err != nil || res == nil || len(res.Tracks) == 0 {
			pCancel()
			continue
		}
		type scoredTrack struct {
			track music.Track
			score int
			order int
		}
		ranked := make([]scoredTrack, 0, len(res.Tracks))
		for i := range res.Tracks {
			cand := &res.Tracks[i]
			cName := strings.ToLower(strings.TrimSpace(cand.Name))
			sc := 0
			if cName == wantName {
				sc += 4
			} else if strings.Contains(cName, wantName) || strings.Contains(wantName, cName) {
				sc += 2
			}
			if wantArtist != "" {
				for _, ar := range cand.Artists {
					an := strings.ToLower(strings.TrimSpace(ar.Name))
					if an != "" && (strings.Contains(an, wantArtist) || strings.Contains(wantArtist, an)) {
						sc += 3
						break
					}
				}
			}
			if played.Duration > 0 && cand.Duration > 0 {
				diff := cand.Duration - played.Duration
				if diff < 0 {
					diff = -diff
				}
				if diff <= 3000 {
					sc += 3
				} else if diff <= 8000 {
					sc += 1
				}
			}
			ranked = append(ranked, scoredTrack{track: *cand, score: sc, order: i})
		}
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].score != ranked[j].score {
				return ranked[i].score > ranked[j].score
			}
			return ranked[i].order < ranked[j].order
		})
		var lines []lyrics.Line
		var selectedID string
		for _, candidate := range ranked {
			if pCtx.Err() != nil {
				break
			}
			ly, lyricErr := fetchLyricsForRef(pCtx, music.Ref{Source: peer.id, ID: candidate.track.ID})
			if lyricErr != nil || ly == nil {
				continue
			}
			lines = lyrics.FromSource(ly)
			if len(lines) == 0 {
				continue
			}
			selectedID = candidate.track.ID
			break
		}
		pCancel()
		if len(lines) == 0 {
			continue
		}
		if s != nil {
			if peer.id == "qq" && s.QQMid == "" {
				s.QQMid = selectedID
			}
			if peer.id == music.NetEase && s.ID <= 0 {
				s.ID = neteaseNum(selectedID)
			}
		}
		if fallbackLines == nil {
			fallbackLines, fallbackLabel = lines, peer.label
		}
		// If this peer already carries translations or it's the only peer, return immediately;
		// otherwise let the next peer try to provide a translated version too.
		if !wordlyrics.NeedsBilingual(lines) {
			return lines, peer.label
		}
	}
	return fallbackLines, fallbackLabel
}

// useMoreWords has the player look for word-timed and bilingual lyrics across
// multiple sources while the corresponding settings are enabled.
func (a *app) useMoreWords() {
	wordlyrics.DiagLog = diag.Note
	a.syncLyricEnhancementSettings()
	a.ensureLyricCache()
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
			song.QQMid = wordlyrics.CleanQQMid(played.ID)
		}
		return song
	}

	player.CachedLyrics = func(played music.Track) []lyrics.Line {
		return a.cachedLyrics(played)
	}

	player.MoreWordsContext = func(ctx context.Context, played music.Track) []lyrics.Line {
		if !moreWordsOn.Load() {
			return nil
		}
		if ctx == nil {
			ctx = context.Background()
		}
		mCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		lines, _ := findMoreWords(mCtx, buildSong(played))
		return lines
	}
	player.MoreWords = func(played music.Track) []lyrics.Line {
		return player.MoreWordsContext(context.Background(), played)
	}

	player.NeedsBilingualLyrics = func(lines []lyrics.Line) bool {
		if !lyricAutoBilingualOn.Load() {
			return false
		}
		return wordlyrics.NeedsBilingual(lines)
	}

	player.EnhanceLyricsContext = func(ctx context.Context, played music.Track, base []lyrics.Line) []lyrics.Line {
		more := moreWordsOn.Load()
		autoBi := lyricAutoBilingualOn.Load()
		prio := currentLyricPriority()
		if (!more && !autoBi) || prio == wordlyrics.PrioritySourceOnly {
			return nil
		}
		if cached := a.cachedLyrics(played); len(cached) > 0 {
			return cached
		}
		if !more && len(base) > 0 && !wordlyrics.NeedsBilingual(base) {
			return nil
		}
		if ctx == nil {
			ctx = context.Background()
		}
		eCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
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
		lines, src := wordlyrics.Enhance(eCtx, song, opts)
		if len(lines) > 0 && eCtx.Err() == nil {
			merged := lyrics.KeepTranslations(lines, base)
			a.saveCachedLyrics(played, merged, src)
			return merged
		}
		return lines
	}
	player.EnhanceLyrics = func(played music.Track, base []lyrics.Line) []lyrics.Line {
		return player.EnhanceLyricsContext(context.Background(), played, base)
	}
}
