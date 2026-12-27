package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/music"
)

type peerTrackKey struct {
	from         music.TrackKey
	targetSource string
}

type peerTrackCache struct {
	mu sync.RWMutex
	m  map[peerTrackKey]music.Track
}

var peerCacheInitMu sync.Mutex

func (a *app) getPeerCache() *peerTrackCache {
	peerCacheInitMu.Lock()
	defer peerCacheInitMu.Unlock()
	if a.peerTracks == nil {
		a.peerTracks = &peerTrackCache{m: make(map[peerTrackKey]music.Track)}
	}
	return a.peerTracks
}

func (a *app) cachedPeerTrack(song music.Track, targetSource string) (music.Track, bool) {
	if targetSource == "" || song.Source == "" || song.ID == "" {
		return music.Track{}, false
	}
	if song.Source == targetSource {
		return song, true
	}
	peerCacheInitMu.Lock()
	pc := a.peerTracks
	peerCacheInitMu.Unlock()
	if pc == nil {
		return music.Track{}, false
	}
	pc.mu.RLock()
	tr, ok := pc.m[peerTrackKey{from: song.Key(), targetSource: targetSource}]
	pc.mu.RUnlock()
	return tr, ok
}

func (a *app) rememberPeerTrack(from music.Track, targetSource string, matched music.Track) {
	if from.Source == "" || from.ID == "" || matched.ID == "" || targetSource == "" {
		return
	}
	if matched.Source == "" {
		matched.Source = targetSource
	}
	pc := a.getPeerCache()
	pc.mu.Lock()
	pc.m[peerTrackKey{from: from.Key(), targetSource: targetSource}] = matched
	pc.m[peerTrackKey{from: matched.Key(), targetSource: from.Source}] = from
	pc.mu.Unlock()
}

func playlistSourceName(source string) string {
	switch source {
	case "qq":
		return "QQ 音乐"
	case music.NetEase:
		return "网易云音乐"
	default:
		return source
	}
}

// postPlaylistAdd delivers playlist add results to the main thread; headless
// tests capture callbacks directly.
var postPlaylistAdd = (*app).post

// resolveTrackForPlaylist finds a matching track on targetSource for a song
// from another source. Tests override it for deterministic verification.
var resolveTrackForPlaylist = (*app).resolveTrackForSource

func (a *app) resolveTrackForSource(ctx context.Context, song music.Track, targetSource string) (music.Track, bool) {
	if targetSource == "" || song.IsEpisode() || strings.TrimSpace(song.Name) == "" {
		return music.Track{}, false
	}
	if song.Source == targetSource && song.ID != "" {
		return song, true
	}
	if cached, ok := a.cachedPeerTrack(song, targetSource); ok {
		return cached, true
	}
	src, err := sources.Of(music.Ref{Source: targetSource})
	if err != nil || src == nil || !src.Can("search") {
		return music.Track{}, false
	}
	q := strings.TrimSpace(song.Name + " " + song.ArtistNames())
	if q == "" {
		return music.Track{}, false
	}
	sCtx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	res, err := src.Search(sCtx, q, music.SearchTracks, 5, 0)
	cancel()
	if err != nil || res == nil || len(res.Tracks) == 0 {
		return music.Track{}, false
	}
	ranked := rankFallbackMatches(song, res.Tracks)
	if len(ranked) == 0 {
		return music.Track{}, false
	}
	matched := ranked[0]
	if matched.Source == "" {
		matched.Source = targetSource
	}
	a.rememberPeerTrack(song, targetSource, matched)
	return matched, true
}

func candidatePlaylistTracks(tracks []music.Track) []music.Track {
	var out []music.Track
	seen := map[music.TrackKey]bool{}
	for i := range tracks {
		t := &tracks[i]
		if t.IsEpisode() || strings.TrimSpace(t.Name) == "" {
			continue
		}
		k := t.Key()
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, *t)
	}
	return out
}

func (a *app) resolveBatchForSource(ctx context.Context, tracks []music.Track, targetSource string) (resolved []music.Track, missed int) {
	candidates := candidatePlaylistTracks(tracks)
	if len(candidates) == 0 {
		return nil, 0
	}
	type itemResult struct {
		song    music.Track
		matched music.Track
		ok      bool
	}
	results := make([]itemResult, len(candidates))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i, song := range candidates {
		if song.Source == targetSource && song.ID != "" {
			results[i] = itemResult{song: song, matched: song, ok: true}
			continue
		}
		wg.Add(1)
		go func(idx int, tr music.Track) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			m, ok := resolveTrackForPlaylist(a, ctx, tr, targetSource)
			results[idx] = itemResult{song: tr, matched: m, ok: ok}
		}(i, song)
	}
	wg.Wait()
	seen := map[music.Ref]bool{}
	for _, r := range results {
		if !r.ok {
			missed++
			continue
		}
		if r.matched.Source == "" {
			r.matched.Source = targetSource
		}
		if r.song.Source != targetSource {
			a.rememberPeerTrack(r.song, targetSource, r.matched)
		}
		ref := r.matched.Ref()
		if ref.ID != "" && !seen[ref] {
			seen[ref] = true
			resolved = append(resolved, r.matched)
		}
	}
	return resolved, missed
}
