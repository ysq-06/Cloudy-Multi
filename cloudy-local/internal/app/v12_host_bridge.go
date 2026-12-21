package app

import (
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"

	"netease-music-mygo/internal/music"
	v12plugin "netease-music-mygo/internal/plugin"
)

func refHashID(ref music.Ref) int64 {
	if ref.Source == music.NetEase {
		if n := neteaseNum(ref.ID); n > 0 {
			return n
		}
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(ref.Key()))
	v := int64(h.Sum64() & ((1 << 62) - 1))
	if v == 0 {
		v = 1
	}
	return -v
}

func toHostTrack(tr music.Track) v12plugin.HostTrack {
	artists := make([]string, 0, len(tr.Artists))
	for _, ar := range tr.Artists {
		if strings.TrimSpace(ar.Name) != "" {
			artists = append(artists, ar.Name)
		}
	}
	id := refHashID(tr.Ref())
	return v12plugin.HostTrack{
		ID:            id,
		IDStr:         tr.Ref().Key(),
		Source:        tr.Source,
		SourceTrackID: tr.ID,
		Name:          tr.Name,
		Artists:       artists,
		Album:         tr.Album.Name,
		Cover:         tr.Album.ImageURL,
		DurationMs:    tr.Duration,
	}
}

func toHostPlaylist(pl music.Playlist, sourceID string, local bool) v12plugin.HostPlaylist {
	return v12plugin.HostPlaylist{
		ID:         refHashID(music.Ref{Source: sourceID, ID: pl.ID}),
		IDStr:      pl.ID,
		Source:     sourceID,
		SourceID:   pl.ID,
		Name:       pl.Name,
		Cover:      pl.ImageURL,
		TrackCount: pl.TrackCount,
		Owner:      pl.Owner,
		Local:      local,
	}
}

func hostTrackToMusic(ht v12plugin.HostTrack) (music.Track, bool) {
	if ref, err := music.ParseKey(strings.TrimSpace(ht.IDStr)); err == nil && !ref.IsZero() {
		artists := make([]music.Artist, 0, len(ht.Artists))
		for _, a := range ht.Artists {
			if strings.TrimSpace(a) != "" {
				artists = append(artists, music.Artist{Name: a})
			}
		}
		return music.Track{
			Source:   ref.Source,
			ID:       ref.ID,
			Name:     ht.Name,
			Artists:  artists,
			Album:    music.Album{Name: ht.Album, ImageURL: ht.Cover},
			Duration: ht.DurationMs,
		}, true
	}
	src := strings.TrimSpace(ht.Source)
	tid := strings.TrimSpace(ht.SourceTrackID)
	if src == "" || tid == "" {
		return music.Track{}, false
	}
	artists := make([]music.Artist, 0, len(ht.Artists))
	for _, a := range ht.Artists {
		if strings.TrimSpace(a) != "" {
			artists = append(artists, music.Artist{Name: a})
		}
	}
	return music.Track{
		Source:   src,
		ID:       tid,
		Name:     ht.Name,
		Artists:  artists,
		Album:    music.Album{Name: ht.Album, ImageURL: ht.Cover},
		Duration: ht.DurationMs,
	}, true
}

func (a *app) v12HostBridge() *v12plugin.HostBridge {
	return &v12plugin.HostBridge{
		AppInfo: &v12plugin.HostAppInfo{
			Name:       "Cloudy Multi",
			Version:    v12plugin.CurrentHostVersion,
			APIVersion: v12plugin.CurrentAPIVersion,
		},
		Settings: &v12plugin.HostSettings{
			Snapshot: func() v12plugin.HostSettingsSnapshot {
				dark := a.win != nil && a.pal.bg.R < 128
				return v12plugin.HostSettingsSnapshot{
					Appearance:    a.settings.Appearance,
					Dark:          dark,
					Quality:       a.settings.Quality,
					SearchSource:  "all",
					LyricFurigana: a.settings.LyricFurigana,
				}
			},
		},
		UI: &v12plugin.HostUI{
			Toast: func(msg string) {
				if strings.TrimSpace(msg) == "" {
					return
				}
				a.toast = msg
				if a.win != nil {
					a.post(func() {
						a.toast = msg
						a.redraw()
					})
				}
			},
			GetRoute: func() v12plugin.HostRoute {
				name := "home"
				switch a.route.page {
				case pageDaily:
					name = "daily"
				case pageCharts:
					name = "charts"
				case pagePlaylist:
					name = "playlist"
				case pageSearch:
					name = "search"
				case pageArtist:
					name = "artist"
				case pageAlbum:
					name = "album"
				case pageDownloads:
					name = "downloads"
				case pageLocal:
					name = "local"
				case pageRecent:
					name = "recent"
				}
				return v12plugin.HostRoute{
					Page:  name,
					ID:    refHashID(a.route.ref),
					IDStr: a.route.ref.Key(),
					Query: a.route.query,
					Kind:  string(a.route.kind),
				}
			},
			Navigate: func(hr v12plugin.HostRoute) error {
				page := pageHome
				switch strings.ToLower(strings.TrimSpace(hr.Page)) {
				case "daily":
					page = pageDaily
				case "charts":
					page = pageCharts
				case "playlist":
					page = pagePlaylist
				case "search":
					page = pageSearch
				case "artist":
					page = pageArtist
				case "album":
					page = pageAlbum
				case "downloads":
					page = pageDownloads
				case "local":
					page = pageLocal
				case "recent":
					page = pageRecent
				}
				ref, _ := music.ParseKey(strings.TrimSpace(hr.IDStr))
				r := route{page: page, ref: ref, query: hr.Query, kind: music.SearchKind(hr.Kind)}
				a.post(func() { a.open(r) })
				return nil
			},
			SetNowPlaying: func(open bool) error {
				a.post(func() {
					a.nowPlaying = open
					a.redraw()
				})
				return nil
			},
		},
		PlayerControl: &v12plugin.HostPlayerControl{
			Play: func() error {
				if a.pl == nil {
					return nil
				}
				a.post(func() {
					if !a.pl.Playing() {
						a.pl.TogglePlay()
					}
				})
				return nil
			},
			Pause: func() error {
				if a.pl == nil {
					return nil
				}
				a.post(func() {
					if a.pl.Playing() {
						a.pl.TogglePlay()
					}
				})
				return nil
			},
			TogglePlay: func() error {
				if a.pl == nil {
					return nil
				}
				a.post(a.pl.TogglePlay)
				return nil
			},
			Next: func() error {
				if a.pl != nil {
					a.post(a.pl.Next)
				}
				return nil
			},
			Prev: func() error {
				if a.pl != nil {
					a.post(a.pl.Prev)
				}
				return nil
			},
			Queue: func() ([]v12plugin.HostTrack, int) {
				if a.pl == nil {
					return nil, -1
				}
				q := a.pl.Queue()
				out := make([]v12plugin.HostTrack, 0, len(q))
				for _, t := range q {
					out = append(out, toHostTrack(t))
				}
				return out, a.pl.Choice()
			},
			Volume: func() float64 {
				return a.volume
			},
			SetVolume: func(v float64) error {
				a.post(func() { a.nudgeVolume(v - a.volume) })
				return nil
			},
			CurrentLyrics: func() []v12plugin.HostLyricLine {
				if a.pl == nil {
					return nil
				}
				lines, ok := a.pl.Lyrics()
				if !ok {
					return nil
				}
				out := make([]v12plugin.HostLyricLine, 0, len(lines))
				for _, l := range lines {
					out = append(out, v12plugin.HostLyricLine{
						AtMs:  l.At.Milliseconds(),
						Text:  l.Text,
						Trans: l.Translation,
						Roma:  l.Roman,
					})
				}
				return out
			},
		},
		Library: &v12plugin.HostLibrary{
			Playlists: func() []v12plugin.HostPlaylist {
				var out []v12plugin.HostPlaylist
				for _, pl := range a.mine {
					out = append(out, toHostPlaylist(pl, accountSource, false))
				}
				for _, pl := range a.saved {
					out = append(out, toHostPlaylist(pl, accountSource, false))
				}
				return out
			},
			IsLiked: func(id int64) bool {
				for ref, liked := range a.liked {
					if liked && refHashID(ref) == id {
						return true
					}
				}
				return false
			},
		},
		Catalog: &v12plugin.HostCatalog{
			Sources: func() []v12plugin.HostSourceInfo {
				all := sources.All()
				out := make([]v12plugin.HostSourceInfo, 0, len(all)+1)
				for _, s := range all {
					info := s.Info()
					typ := "plugin"
					if strings.HasPrefix(info.ID, "lx.") {
						typ = "lx"
					} else if info.ID == "qq" || info.Official {
						typ = "builtin"
					}
					out = append(out, v12plugin.HostSourceInfo{
						ID:     info.ID,
						Name:   info.Name,
						Type:   typ,
						Active: true,
					})
				}
				return out
			},
			Search: func(ctx context.Context, query, source, kind string, limit, offset int) ([]v12plugin.HostTrack, int, error) {
				sk := music.SearchTracks
				switch strings.ToLower(strings.TrimSpace(kind)) {
				case "album", "albums":
					sk = music.SearchAlbums
				case "artist", "artists":
					sk = music.SearchArtists
				case "playlist", "playlists":
					sk = music.SearchPlaylists
				}
				var targets []music.Source
				if sID := strings.TrimSpace(source); sID != "" && sID != "all" {
					src, err := sources.Of(music.Ref{Source: sID})
					if err != nil {
						return nil, 0, err
					}
					targets = []music.Source{src}
				} else {
					targets = sources.All()
				}
				var out []v12plugin.HostTrack
				total := 0
				for _, src := range targets {
					if !src.Can("search") {
						continue
					}
					res, err := src.Search(ctx, query, sk, limit, offset)
					if err != nil || res == nil {
						continue
					}
					for _, t := range res.Tracks {
						out = append(out, toHostTrack(t))
					}
					total += max(res.Total, len(res.Tracks))
				}
				return out, total, nil
			},
			ResolveTrack: func(id int64) (v12plugin.HostTrack, bool) {
				if a.pl != nil {
					if cur := a.pl.Current(); cur != nil && refHashID(cur.Ref()) == id {
						return toHostTrack(*cur), true
					}
					if idx := slices.IndexFunc(a.pl.Queue(), func(t music.Track) bool { return refHashID(t.Ref()) == id }); idx >= 0 {
						return toHostTrack(a.pl.Queue()[idx]), true
					}
				}
				return v12plugin.HostTrack{}, false
			},
		},
		Backdrop: &v12plugin.HostBackdrop{
			SetBackdrop: func(pluginID string, spec v12plugin.HostBackdropSpec) error {
				return a.ensurePluginBackdrops().Set(pluginID, spec)
			},
			ClearBackdrop: func(pluginID, id string) {
				if a.pluginBackdrops != nil {
					a.pluginBackdrops.Clear(pluginID, id)
				}
			},
			ClearPluginBackdrops: func(pluginID string) {
				if a.pluginBackdrops != nil {
					a.pluginBackdrops.ClearPlugin(pluginID)
				}
			},
		},
		MediaFS: &v12plugin.HostMediaFS{
			AllowedRoots: func(pluginID string) []string {
				var roots []string
				if cfg := a.settings.V12PluginConfigs[pluginID]; len(cfg) > 0 {
					for _, k := range []string{"workshopDir", "mediaDir", "wallpaperDir"} {
						if s, ok := cfg[k].(string); ok && strings.TrimSpace(s) != "" {
							roots = append(roots, strings.TrimSpace(s))
						}
					}
					if arr, ok := cfg["allowedMediaDirs"].([]any); ok {
						for _, item := range arr {
							if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
								roots = append(roots, strings.TrimSpace(s))
							}
						}
					}
					if arr, ok := cfg["allowedMediaDirs"].([]string); ok {
						for _, s := range arr {
							if strings.TrimSpace(s) != "" {
								roots = append(roots, strings.TrimSpace(s))
							}
						}
					}
				}
				return roots
			},
		},
	}
}

var _ = fmt.Sprint
