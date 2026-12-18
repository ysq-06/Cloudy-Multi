package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/multi"
)

func (a *app) runHost(fn func()) {
	if a == nil || a.win == nil {
		fn()
		return
	}
	mygo.RunOnMain(fn)
}

func (a *app) runHostMutate(fn func()) {
	a.runHost(func() {
		fn()
		if a != nil && a.win != nil {
			a.syncThumbs()
			a.redraw()
		}
	})
}

func hostTrackSource(tr netease.Track) (source, sourceID string) {
	if tr.LocalPath != "" {
		return "local", tr.LocalPath
	}
	if tr.ID < 0 {
		if mt, ok := multiBridge.Track(tr.ID); ok && mt.Source != "" {
			return string(mt.Source), mt.ID
		}
		if route, ok := multiBridge.LastRoute(tr.ID); ok && route.SourceID != "" {
			return route.SourceID, ""
		}
		if multiBridge.IsQQTrack(tr.ID) {
			return "qq", ""
		}
		return "external", ""
	}
	if tr.ID > 0 {
		return "netease", fmt.Sprintf("%d", tr.ID)
	}
	return "", ""
}

func hostTrackFromNetease(tr netease.Track) plugin.HostTrack {
	artists := make([]string, 0, len(tr.Artists))
	for _, ar := range tr.Artists {
		if s := strings.TrimSpace(ar.Name); s != "" {
			artists = append(artists, s)
		}
	}
	src, srcID := hostTrackSource(tr)
	var extra map[string]string
	if tr.LocalPath != "" {
		extra = map[string]string{"localPath": tr.LocalPath}
	}
	return plugin.HostTrack{
		ID:            tr.ID,
		IDStr:         strconv.FormatInt(tr.ID, 10),
		Source:        src,
		SourceTrackID: srcID,
		Name:          tr.Name,
		Artists:       artists,
		Album:         tr.Album.Name,
		Cover:         tr.Album.PicURL,
		DurationMs:    tr.Duration,
		Extra:         extra,
	}
}

func hostTracksFromNetease(tracks []netease.Track) []plugin.HostTrack {
	out := make([]plugin.HostTrack, 0, len(tracks))
	for _, tr := range tracks {
		out = append(out, hostTrackFromNetease(tr))
	}
	return out
}

func neteaseTrackFromHost(ht plugin.HostTrack) netease.Track {
	if ht.ID < 0 {
		if mt, ok := multiBridge.Track(ht.ID); ok {
			artists := make([]netease.Artist, 0, len(mt.Artists))
			for _, name := range mt.Artists {
				artists = append(artists, netease.Artist{Name: name})
			}
			return netease.Track{
				ID:       ht.ID,
				Name:     mt.Name,
				Artists:  artists,
				Album:    netease.Album{Name: mt.Album, PicURL: mt.Cover},
				Duration: mt.Duration.Milliseconds(),
			}
		}
	}
	artists := make([]netease.Artist, 0, len(ht.Artists))
	for _, name := range ht.Artists {
		if s := strings.TrimSpace(name); s != "" {
			artists = append(artists, netease.Artist{Name: s})
		}
	}
	localPath := ""
	if ht.Extra != nil {
		localPath = ht.Extra["localPath"]
	}
	return netease.Track{
		ID:        ht.ID,
		Name:      ht.Name,
		Artists:   artists,
		Album:     netease.Album{Name: ht.Album, PicURL: ht.Cover},
		Duration:  ht.DurationMs,
		LocalPath: localPath,
	}
}

func hostPlaylistFromNetease(pl netease.Playlist, src string, local bool) plugin.HostPlaylist {
	return plugin.HostPlaylist{
		ID:         pl.ID,
		IDStr:      strconv.FormatInt(pl.ID, 10),
		Source:     src,
		SourceID:   fmt.Sprintf("%d", pl.ID),
		Name:       pl.Name,
		Cover:      pl.CoverURL,
		TrackCount: pl.TrackCount,
		Owner:      pl.Creator.Nickname,
		Local:      local,
	}
}

func hostPlayModeString(m player.PlayMode) string {
	switch m {
	case player.ModeLoop:
		return "loop"
	case player.ModeOne:
		return "one"
	case player.ModeShuffle:
		return "shuffle"
	default:
		return "order"
	}
}

func searchKindString(k netease.SearchType) string {
	switch k {
	case netease.SearchAlbums:
		return "album"
	case netease.SearchArtists:
		return "artist"
	case netease.SearchPlaylists:
		return "playlist"
	case netease.SearchUsers:
		return "user"
	case netease.SearchPodcasts:
		return "podcast"
	default:
		return "song"
	}
}

func parseSearchKindString(kind string) netease.SearchType {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "album":
		return netease.SearchAlbums
	case "artist":
		return netease.SearchArtists
	case "playlist":
		return netease.SearchPlaylists
	case "user":
		return netease.SearchUsers
	case "podcast":
		return netease.SearchPodcasts
	default:
		return netease.SearchSongs
	}
}

func hostRouteFromApp(r route) plugin.HostRoute {
	page := "unknown"
	if r.page >= 0 && int(r.page) < len(automationPages) {
		page = automationPages[r.page]
	}
	kind := ""
	if r.page == pageSearch {
		kind = searchKindString(r.kind)
	}
	return plugin.HostRoute{
		Page:  page,
		ID:    r.id,
		IDStr: idStrOrEmpty(r.id),
		Query: r.query,
		Kind:  kind,
	}
}

func idStrOrEmpty(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

func appRouteFromHost(hr plugin.HostRoute) (route, error) {
	page := strings.TrimSpace(hr.Page)
	for i, name := range automationPages {
		if name != page {
			continue
		}
		r := route{page: pageKind(i), id: hr.ID, query: strings.TrimSpace(hr.Query)}
		switch r.page {
		case pagePlaylist, pageAlbum, pageArtist, pageUser, pagePodcast:
			if r.id == 0 {
				return route{}, errors.New("this page requires a non-zero id")
			}
		case pageSearch:
			if r.query == "" {
				return route{}, errors.New("search requires a query")
			}
			r.kind = parseSearchKindString(hr.Kind)
		}
		return r, nil
	}
	return route{}, fmt.Errorf("unknown Cloudy page %q", hr.Page)
}

func (a *app) pluginHostBridge() *plugin.HostBridge {
	playerCtrl := &plugin.HostPlayerControl{
		Play: func() error {
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				if a.pl.Playing() {
					return
				}
				if a.pl.Current() != nil {
					a.pl.TogglePlay()
					return
				}
				if q := a.pl.Queue(); len(q) > 0 {
					a.pl.Jump(0)
					return
				}
				err = errors.New("queue is empty")
			})
			return err
		},
		Pause: func() error {
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				if a.pl.Playing() {
					a.pl.TogglePlay()
				}
			})
			return err
		},
		TogglePlay: func() error {
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				a.pl.TogglePlay()
			})
			return err
		},
		Next: func() error {
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				a.pl.Next()
			})
			return err
		},
		Prev: func() error {
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				a.pl.Prev()
			})
			return err
		},
		Seek: func(ms int64) error {
			if ms < 0 {
				return errors.New("seek position must be non-negative")
			}
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				a.pl.Seek(time.Duration(ms) * time.Millisecond)
			})
			return err
		},
		SetVolume: func(v float64) error {
			if math.IsNaN(v) || v < 0 || v > 1 {
				return errors.New("volume must be from 0 through 1")
			}
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				a.volume = math.Max(0, math.Min(v, 1))
				a.pl.SetVolume(a.volume)
				if a.win != nil {
					a.keepVolume()
				}
			})
			return err
		},
		SetShuffle: func(on bool) error {
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				if a.pl.Shuffle() != on {
					a.pl.ToggleShuffle()
				}
			})
			return err
		},
		CycleRepeat: func() error {
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				a.pl.CycleRepeat()
			})
			return err
		},
		JumpTo: func(index int) error {
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				q := a.pl.Queue()
				if index < 0 || index >= len(q) {
					err = fmt.Errorf("queue index %d out of range", index)
					return
				}
				a.pl.Jump(index)
			})
			return err
		},
		PlayTracks: func(tracks []plugin.HostTrack, start int) error {
			if len(tracks) == 0 {
				return errors.New("tracks must not be empty")
			}
			converted := make([]netease.Track, 0, len(tracks))
			for _, tr := range tracks {
				converted = append(converted, neteaseTrackFromHost(tr))
			}
			if start < 0 {
				start = 0
			} else if start >= len(converted) {
				start = len(converted) - 1
			}
			var err error
			var qLen int
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				a.pl.PlayQueue(converted, start)
				qLen = len(a.pl.Queue())
			})
			if err == nil && a.plugins != nil {
				a.plugins.NotifyQueueChanged(qLen)
			}
			return err
		},
		AddToQueue: func(tracks []plugin.HostTrack) (int, error) {
			if len(tracks) == 0 {
				return 0, nil
			}
			converted := make([]netease.Track, 0, len(tracks))
			for _, tr := range tracks {
				converted = append(converted, neteaseTrackFromHost(tr))
			}
			var added, qLen int
			var err error
			a.runHostMutate(func() {
				if a.pl == nil {
					err = music.ErrNotSupported
					return
				}
				added = a.pl.AddToQueue(converted)
				qLen = len(a.pl.Queue())
			})
			if err == nil && added > 0 && a.plugins != nil {
				a.plugins.NotifyQueueChanged(qLen)
			}
			return added, err
		},
		Queue: func() ([]plugin.HostTrack, int) {
			var items []plugin.HostTrack
			idx := -1
			a.runHost(func() {
				if a.pl == nil {
					return
				}
				q := a.pl.Queue()
				items = hostTracksFromNetease(q)
				order, at := a.pl.PlayOrder()
				if at >= 0 && at < len(order) {
					idx = order[at]
				}
			})
			return items, idx
		},
		Volume: func() float64 {
			var v float64
			a.runHost(func() {
				v = a.volume
			})
			return v
		},
		PlayMode: func() string {
			var mode string
			a.runHost(func() {
				if a.pl == nil {
					mode = "order"
					return
				}
				mode = hostPlayModeString(a.pl.Mode())
			})
			return mode
		},
		CurrentLyrics: func() []plugin.HostLyricLine {
			var out []plugin.HostLyricLine
			a.runHost(func() {
				if a.pl == nil {
					return
				}
				lines, ok := a.pl.Lyrics()
				if !ok || len(lines) == 0 {
					return
				}
				out = make([]plugin.HostLyricLine, 0, len(lines))
				for _, ln := range lines {
					out = append(out, plugin.HostLyricLine{
						AtMs:  ln.At.Milliseconds(),
						Text:  ln.Text,
						Trans: ln.Translation,
						Roma:  ln.Roman,
					})
				}
			})
			return out
		},
	}

	library := &plugin.HostLibrary{
		Playlists: func() []plugin.HostPlaylist {
			var out []plugin.HostPlaylist
			for _, pl := range multiBridge.LocalPlaylists() {
				out = append(out, hostPlaylistFromNetease(pl, "local", true))
			}
			a.runHost(func() {
				for _, pl := range a.mine {
					out = append(out, hostPlaylistFromNetease(pl, "netease", false))
				}
				for _, pl := range a.saved {
					out = append(out, hostPlaylistFromNetease(pl, "netease", false))
				}
				for _, pl := range a.qqPlaylists {
					out = append(out, hostPlaylistFromNetease(pl, "qq", false))
				}
			})
			return out
		},
		LocalPlaylists: func() []plugin.HostPlaylist {
			local := multiBridge.LocalPlaylists()
			out := make([]plugin.HostPlaylist, 0, len(local))
			for _, pl := range local {
				out = append(out, hostPlaylistFromNetease(pl, "local", true))
			}
			return out
		},
		LocalPlaylistTracks: func(id int64) []plugin.HostTrack {
			if !multiBridge.IsLocalPlaylist(id) {
				return []plugin.HostTrack{}
			}
			detail, err := multiBridge.PlaylistDetail(id)
			if err != nil || detail == nil {
				return []plugin.HostTrack{}
			}
			return hostTracksFromNetease(detail.Tracks)
		},
		RecentTracks: func(limit int) []plugin.HostTrack {
			if limit <= 0 {
				limit = 50
			}
			var tracks []netease.Track
			a.runHost(func() {
				tracks = a.recentSongs()
			})
			if len(tracks) > limit {
				tracks = tracks[:limit]
			}
			return hostTracksFromNetease(tracks)
		},
		IsLiked: func(trackID int64) bool {
			var liked bool
			a.runHost(func() {
				liked = a.liked[trackID]
			})
			return liked
		},
		CreateLocalPlaylist: func(name string) (plugin.HostPlaylist, error) {
			pl, err := multiBridge.CreateLocalPlaylist(name)
			if err != nil {
				return plugin.HostPlaylist{}, err
			}
			a.post(func() { a.redraw() })
			return hostPlaylistFromNetease(pl, "local", true), nil
		},
		AddTracksToLocalPlaylist: func(playlistID int64, tracks []plugin.HostTrack) (int, error) {
			converted := make([]netease.Track, 0, len(tracks))
			for _, tr := range tracks {
				converted = append(converted, neteaseTrackFromHost(tr))
			}
			added, err := multiBridge.AddToLocalPlaylist(playlistID, converted...)
			if err == nil {
				a.post(func() { a.redraw() })
			}
			return added, err
		},
		RemoveTracksFromLocalPlaylist: func(playlistID int64, trackIDs []int64) (int, error) {
			if err := multiBridge.RemoveFromLocalPlaylist(playlistID, trackIDs...); err != nil {
				return 0, err
			}
			a.post(func() { a.redraw() })
			return len(trackIDs), nil
		},
		DeleteLocalPlaylist: func(playlistID int64) error {
			if err := multiBridge.DeleteLocalPlaylist(playlistID); err != nil {
				return err
			}
			a.post(func() { a.redraw() })
			return nil
		},
	}

	catalog := &plugin.HostCatalog{
		Sources: func() []plugin.HostSourceInfo {
			out := []plugin.HostSourceInfo{
				{ID: "netease", Name: "网易云音乐", Type: "builtin", Active: true},
				{ID: "qq", Name: "QQ 音乐", Type: "builtin", Active: true},
			}
			var localActive bool
			a.runHost(func() {
				localActive = len(a.settings.LocalFolders) > 0
			})
			out = append(out, plugin.HostSourceInfo{ID: "local", Name: "本地音乐", Type: "builtin", Active: localActive})
			seen := map[string]bool{"netease": true, "qq": true, "local": true}
			if a.plugins != nil {
				for _, sc := range a.plugins.Sources() {
					id := strings.TrimSpace(sc.Source.ID)
					if id == "" || seen[id] {
						continue
					}
					seen[id] = true
					name := strings.TrimSpace(sc.Source.Name)
					if name == "" {
						name = id
					}
					out = append(out, plugin.HostSourceInfo{
						ID:     id,
						Name:   name,
						Type:   "plugin",
						Active: sc.Active,
					})
				}
			}
			for _, src := range multiBridge.Sources() {
				id := strings.TrimSpace(string(src))
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				kind := "plugin"
				if strings.HasPrefix(id, "lx:") {
					kind = "lx"
				}
				out = append(out, plugin.HostSourceInfo{
					ID:     id,
					Name:   searchSourceShortLabel(id, id),
					Type:   kind,
					Active: true,
				})
			}
			return out
		},
		Search: func(ctx context.Context, query, source, kind string, limit, offset int) ([]plugin.HostTrack, int, error) {
			query = strings.TrimSpace(query)
			if query == "" {
				return []plugin.HostTrack{}, 0, errors.New("query is required")
			}
			if limit <= 0 {
				limit = 20
			} else if limit > 100 {
				limit = 100
			}
			if offset < 0 {
				offset = 0
			}
			stKind := parseSearchKindString(kind)
			src := strings.TrimSpace(source)
			var res netease.SearchResult
			var err error
			if strings.EqualFold(src, "netease") {
				res, err = netease.SearchPage(query, stKind, limit, offset)
			} else {
				res, err = multiBridge.SearchPage(query, stKind, limit, offset)
			}
			if err != nil {
				return nil, 0, err
			}
			if stKind != netease.SearchSongs {
				return []plugin.HostTrack{}, res.Total, nil
			}
			if src != "" && !strings.EqualFold(src, multi.ModeAll) && !strings.EqualFold(src, "netease") {
				filtered := make([]netease.Track, 0, len(res.Songs))
				for _, tr := range res.Songs {
					trSrc, _ := hostTrackSource(tr)
					if strings.EqualFold(trSrc, src) {
						filtered = append(filtered, tr)
					}
				}
				return hostTracksFromNetease(filtered), len(filtered), nil
			}
			return hostTracksFromNetease(res.Songs), res.Total, nil
		},
		ResolveTrack: func(trackID int64) (plugin.HostTrack, bool) {
			if trackID < 0 {
				if mt, ok := multiBridge.Track(trackID); ok {
					return plugin.HostTrack{
						ID:            trackID,
						IDStr:         strconv.FormatInt(trackID, 10),
						Source:        string(mt.Source),
						SourceTrackID: mt.ID,
						Name:          mt.Name,
						Artists:       append([]string(nil), mt.Artists...),
						Album:         mt.Album,
						Cover:         mt.Cover,
						DurationMs:    mt.Duration.Milliseconds(),
						Extra:         mt.Extra,
					}, true
				}
			}
			var found plugin.HostTrack
			var ok bool
			a.runHost(func() {
				if a.pl != nil {
					if cur := a.pl.Current(); cur != nil && cur.ID == trackID {
						found, ok = hostTrackFromNetease(*cur), true
						return
					}
					for _, tr := range a.pl.Queue() {
						if tr.ID == trackID {
							found, ok = hostTrackFromNetease(tr), true
							return
						}
					}
				}
				for _, tr := range a.shownTracks {
					if tr.ID == trackID {
						found, ok = hostTrackFromNetease(tr), true
						return
					}
				}
			})
			return found, ok
		},
	}

	uiAdapter := &plugin.HostUI{
		Toast: func(msg string) {
			msg = strings.TrimSpace(msg)
			if msg == "" {
				return
			}
			a.runHostMutate(func() {
				a.toast = msg
			})
		},
		GetRoute: func() plugin.HostRoute {
			var hr plugin.HostRoute
			a.runHost(func() {
				hr = hostRouteFromApp(a.route)
			})
			return hr
		},
		Navigate: func(hr plugin.HostRoute) error {
			r, err := appRouteFromHost(hr)
			if err != nil {
				return err
			}
			a.runHostMutate(func() {
				a.settingsView.open = false
				if r.page == pageSearch && a.win != nil {
					a.search(r.query)
				} else {
					a.open(r)
					if a.win != nil {
						a.showMain()
					}
				}
			})
			return nil
		},
		SetNowPlaying: func(open bool) error {
			a.runHostMutate(func() {
				if open {
					a.settingsView.open = false
				}
				a.nowPlaying = open
			})
			return nil
		},
	}

	settingsAdapter := &plugin.HostSettings{
		Snapshot: func() plugin.HostSettingsSnapshot {
			var snap plugin.HostSettingsSnapshot
			a.runHost(func() {
				snap = plugin.HostSettingsSnapshot{
					Appearance:          a.settings.Appearance,
					Dark:                a.pal.dark || a.settings.Appearance == "dark",
					Quality:             a.settings.Quality,
					QQQuality:           a.settings.QQQuality,
					SearchSource:        a.settings.SearchSource,
					HomeDailyMode:       a.settings.HomeDailyMode,
					CrossSourceFallback: a.settings.CrossSourceFallback,
					LyricFurigana:       a.settings.LyricFurigana,
				}
			})
			return snap
		},
	}

	return &plugin.HostBridge{
		PlayerControl: playerCtrl,
		Library:       library,
		Catalog:       catalog,
		UI:            uiAdapter,
		Settings:      settingsAdapter,
		AppInfo: &plugin.HostAppInfo{
			Name:       "Cloudy Multi",
			Version:    plugin.CurrentHostVersion,
			APIVersion: plugin.CurrentAPIVersion,
			Platform:   runtime.GOOS,
			Arch:       runtime.GOARCH,
			Locale:     "zh-CN",
		},
	}
}
