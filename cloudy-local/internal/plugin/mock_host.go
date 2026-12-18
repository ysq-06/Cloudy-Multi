package plugin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"netease-music-mygo/internal/legacymusic"
)

// MockHostState holds mutable in-memory host state used by NewMockHostBridge so
// plugin developers and tests can exercise every v1.2 host API offline without accounts or UI.
type MockHostState struct {
	mu             sync.Mutex
	Playing        bool
	Volume         float64
	Shuffle        bool
	Repeat         string // "off" | "all" | "one"
	Queue          []HostTrack
	QueueIndex     int
	Lyrics         []HostLyricLine
	Playlists      []HostPlaylist
	LocalPlaylists []HostPlaylist
	LocalTracks    map[int64][]HostTrack
	Recent         []HostTrack
	Liked          map[int64]bool
	CatalogTracks  []HostTrack
	Sources        []HostSourceInfo
	Route          HostRoute
	NowPlaying     bool
	Toasts         []string
	Settings       HostSettingsSnapshot
	AppInfo        HostAppInfo
	nextPlaylistID int64
}

// NewMockHostBridge returns an isolated offline HostBridge backed by realistic sample data.
func NewMockHostBridge() (*HostBridge, *MockHostState) {
	sample1 := HostTrack{
		ID:            1001,
		IDStr:         "1001",
		Source:        "netease",
		SourceTrackID: "1001",
		Name:          "Demo Horizon",
		Artists:       []string{"Cloudy Band"},
		Album:         "Test Anthology",
		Cover:         "https://example.invalid/cover-1.jpg",
		DurationMs:    215000,
	}
	sample2 := HostTrack{
		ID:            -900000000000000123,
		IDStr:         "-900000000000000123",
		Source:        "qq",
		SourceTrackID: "001mockqq",
		Name:          "Synthetic ID Song",
		Artists:       []string{"Test Vocalist"},
		Album:         "Multi Source Mock",
		DurationMs:    184000,
	}
	defaultLocal := HostPlaylist{
		ID:         -420000000000000001,
		IDStr:      "-420000000000000001",
		Source:     "local",
		SourceID:   "-420000000000000001",
		Name:       "聚合收藏",
		TrackCount: 1,
		Local:      true,
	}
	st := &MockHostState{
		Volume:     0.8,
		Repeat:     "off",
		Queue:      []HostTrack{sample1, sample2},
		QueueIndex: 0,
		Lyrics: []HostLyricLine{
			{AtMs: 0, Text: "Mock lyric line 1", Trans: "模拟歌词第一行"},
			{AtMs: 4200, Text: "Mock lyric line 2", Trans: "模拟歌词第二行"},
		},
		LocalPlaylists: []HostPlaylist{defaultLocal},
		Playlists:      []HostPlaylist{defaultLocal},
		LocalTracks: map[int64][]HostTrack{
			defaultLocal.ID: {sample1},
		},
		Recent:        []HostTrack{sample1, sample2},
		Liked:         map[int64]bool{sample1.ID: true},
		CatalogTracks: []HostTrack{sample1, sample2},
		Sources: []HostSourceInfo{
			{ID: "netease", Name: "网易云音乐", Type: "builtin", Active: true},
			{ID: "qq", Name: "QQ 音乐", Type: "builtin", Active: true},
			{ID: "local", Name: "本地音乐", Type: "builtin", Active: false},
		},
		Route: HostRoute{Page: "home"},
		Settings: HostSettingsSnapshot{
			Appearance:          "system",
			Dark:                false,
			Quality:             "exhigh",
			QQQuality:           "exhigh",
			SearchSource:        "all",
			HomeDailyMode:       "all",
			CrossSourceFallback: true,
			LyricFurigana:       false,
		},
		AppInfo: HostAppInfo{
			Name:       "Cloudy Multi Mock Host",
			Version:    CurrentHostVersion,
			APIVersion: CurrentAPIVersion,
			Platform:   "mock",
			Arch:       "amd64",
			Locale:     "zh-CN",
		},
		nextPlaylistID: -420000000000000010,
	}

	bridge := &HostBridge{
		PlayerControl: &HostPlayerControl{
			Play: func() error {
				st.mu.Lock()
				st.Playing = true
				st.mu.Unlock()
				return nil
			},
			Pause: func() error {
				st.mu.Lock()
				st.Playing = false
				st.mu.Unlock()
				return nil
			},
			TogglePlay: func() error {
				st.mu.Lock()
				st.Playing = !st.Playing
				st.mu.Unlock()
				return nil
			},
			Next: func() error {
				st.mu.Lock()
				defer st.mu.Unlock()
				if len(st.Queue) == 0 {
					return errors.New("queue is empty")
				}
				st.QueueIndex = (st.QueueIndex + 1) % len(st.Queue)
				return nil
			},
			Prev: func() error {
				st.mu.Lock()
				defer st.mu.Unlock()
				if len(st.Queue) == 0 {
					return errors.New("queue is empty")
				}
				st.QueueIndex = (st.QueueIndex - 1 + len(st.Queue)) % len(st.Queue)
				return nil
			},
			Seek: func(ms int64) error {
				if ms < 0 {
					return errors.New("seek position must be non-negative")
				}
				return nil
			},
			SetVolume: func(v float64) error {
				if math.IsNaN(v) || v < 0 || v > 1 {
					return errors.New("volume must be between 0 and 1")
				}
				st.mu.Lock()
				st.Volume = v
				st.mu.Unlock()
				return nil
			},
			SetShuffle: func(on bool) error {
				st.mu.Lock()
				st.Shuffle = on
				st.mu.Unlock()
				return nil
			},
			CycleRepeat: func() error {
				st.mu.Lock()
				switch st.Repeat {
				case "off":
					st.Repeat = "all"
				case "all":
					st.Repeat = "one"
				default:
					st.Repeat = "off"
				}
				st.mu.Unlock()
				return nil
			},
			JumpTo: func(index int) error {
				st.mu.Lock()
				defer st.mu.Unlock()
				if index < 0 || index >= len(st.Queue) {
					return fmt.Errorf("queue index %d out of range", index)
				}
				st.QueueIndex = index
				return nil
			},
			PlayTracks: func(tracks []HostTrack, start int) error {
				if len(tracks) == 0 {
					return errors.New("tracks must not be empty")
				}
				st.mu.Lock()
				st.Queue = slices.Clone(tracks)
				st.QueueIndex = max(0, min(start, len(tracks)-1))
				st.Playing = true
				st.mu.Unlock()
				return nil
			},
			AddToQueue: func(tracks []HostTrack) (int, error) {
				st.mu.Lock()
				st.Queue = append(st.Queue, tracks...)
				st.mu.Unlock()
				return len(tracks), nil
			},
			Queue: func() ([]HostTrack, int) {
				st.mu.Lock()
				defer st.mu.Unlock()
				return slices.Clone(st.Queue), st.QueueIndex
			},
			Volume: func() float64 {
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.Volume
			},
			PlayMode: func() string {
				st.mu.Lock()
				defer st.mu.Unlock()
				if st.Repeat == "one" {
					return "one"
				}
				if st.Shuffle {
					return "shuffle"
				}
				if st.Repeat == "all" {
					return "loop"
				}
				return "order"
			},
			CurrentLyrics: func() []HostLyricLine {
				st.mu.Lock()
				defer st.mu.Unlock()
				return slices.Clone(st.Lyrics)
			},
		},
		Library: &HostLibrary{
			Playlists: func() []HostPlaylist {
				st.mu.Lock()
				defer st.mu.Unlock()
				return slices.Clone(st.Playlists)
			},
			LocalPlaylists: func() []HostPlaylist {
				st.mu.Lock()
				defer st.mu.Unlock()
				return slices.Clone(st.LocalPlaylists)
			},
			LocalPlaylistTracks: func(id int64) []HostTrack {
				st.mu.Lock()
				defer st.mu.Unlock()
				return slices.Clone(st.LocalTracks[id])
			},
			RecentTracks: func(limit int) []HostTrack {
				st.mu.Lock()
				defer st.mu.Unlock()
				if limit <= 0 || limit >= len(st.Recent) {
					return slices.Clone(st.Recent)
				}
				return slices.Clone(st.Recent[:limit])
			},
			IsLiked: func(trackID int64) bool {
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.Liked[trackID]
			},
			CreateLocalPlaylist: func(name string) (HostPlaylist, error) {
				name = strings.TrimSpace(name)
				if name == "" {
					return HostPlaylist{}, errors.New("playlist name required")
				}
				st.mu.Lock()
				defer st.mu.Unlock()
				st.nextPlaylistID--
				id := st.nextPlaylistID
				pl := HostPlaylist{
					ID:       id,
					IDStr:    fmt.Sprintf("%d", id),
					Source:   "local",
					SourceID: fmt.Sprintf("%d", id),
					Name:     name,
					Local:    true,
				}
				st.LocalPlaylists = append(st.LocalPlaylists, pl)
				st.Playlists = append(st.Playlists, pl)
				return pl, nil
			},
			AddTracksToLocalPlaylist: func(playlistID int64, tracks []HostTrack) (int, error) {
				st.mu.Lock()
				defer st.mu.Unlock()
				idx := slices.IndexFunc(st.LocalPlaylists, func(p HostPlaylist) bool { return p.ID == playlistID })
				if idx < 0 {
					return 0, music.ErrNotSupported
				}
				st.LocalTracks[playlistID] = append(st.LocalTracks[playlistID], tracks...)
				st.LocalPlaylists[idx].TrackCount = len(st.LocalTracks[playlistID])
				return len(tracks), nil
			},
			RemoveTracksFromLocalPlaylist: func(playlistID int64, trackIDs []int64) (int, error) {
				st.mu.Lock()
				defer st.mu.Unlock()
				idx := slices.IndexFunc(st.LocalPlaylists, func(p HostPlaylist) bool { return p.ID == playlistID })
				if idx < 0 {
					return 0, music.ErrNotSupported
				}
				before := len(st.LocalTracks[playlistID])
				st.LocalTracks[playlistID] = slices.DeleteFunc(st.LocalTracks[playlistID], func(tr HostTrack) bool {
					return slices.Contains(trackIDs, tr.ID)
				})
				st.LocalPlaylists[idx].TrackCount = len(st.LocalTracks[playlistID])
				return before - len(st.LocalTracks[playlistID]), nil
			},
			DeleteLocalPlaylist: func(playlistID int64) error {
				st.mu.Lock()
				defer st.mu.Unlock()
				if len(st.LocalPlaylists) <= 1 || st.LocalPlaylists[0].ID == playlistID {
					return errors.New("cannot delete default local playlist")
				}
				idx := slices.IndexFunc(st.LocalPlaylists, func(p HostPlaylist) bool { return p.ID == playlistID })
				if idx < 0 {
					return music.ErrNotSupported
				}
				st.LocalPlaylists = slices.Delete(st.LocalPlaylists, idx, idx+1)
				st.Playlists = slices.DeleteFunc(st.Playlists, func(p HostPlaylist) bool { return p.ID == playlistID })
				delete(st.LocalTracks, playlistID)
				return nil
			},
		},
		Catalog: &HostCatalog{
			Sources: func() []HostSourceInfo {
				st.mu.Lock()
				defer st.mu.Unlock()
				return slices.Clone(st.Sources)
			},
			Search: func(_ context.Context, query, source, _ string, limit, offset int) ([]HostTrack, int, error) {
				q := strings.ToLower(strings.TrimSpace(query))
				if q == "" {
					return []HostTrack{}, 0, errors.New("query is required")
				}
				st.mu.Lock()
				defer st.mu.Unlock()
				var matched []HostTrack
				for _, tr := range st.CatalogTracks {
					if source != "" && source != "all" && !strings.EqualFold(tr.Source, source) {
						continue
					}
					if strings.Contains(strings.ToLower(tr.Name), q) || strings.Contains(strings.ToLower(strings.Join(tr.Artists, " ")), q) {
						matched = append(matched, tr)
					}
				}
				total := len(matched)
				if offset >= total {
					return []HostTrack{}, total, nil
				}
				end := total
				if limit > 0 && offset+limit < end {
					end = offset + limit
				}
				return slices.Clone(matched[offset:end]), total, nil
			},
			ResolveTrack: func(trackID int64) (HostTrack, bool) {
				st.mu.Lock()
				defer st.mu.Unlock()
				for _, tr := range st.CatalogTracks {
					if tr.ID == trackID {
						return tr, true
					}
				}
				return HostTrack{}, false
			},
		},
		UI: &HostUI{
			Toast: func(msg string) {
				if strings.TrimSpace(msg) == "" {
					return
				}
				st.mu.Lock()
				st.Toasts = append(st.Toasts, msg)
				st.mu.Unlock()
			},
			GetRoute: func() HostRoute {
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.Route
			},
			Navigate: func(r HostRoute) error {
				if strings.TrimSpace(r.Page) == "" {
					return errors.New("route.page is required")
				}
				st.mu.Lock()
				st.Route = r
				st.mu.Unlock()
				return nil
			},
			SetNowPlaying: func(open bool) error {
				st.mu.Lock()
				st.NowPlaying = open
				st.mu.Unlock()
				return nil
			},
		},
		Settings: &HostSettings{
			Snapshot: func() HostSettingsSnapshot {
				st.mu.Lock()
				defer st.mu.Unlock()
				return st.Settings
			},
		},
		AppInfo: &st.AppInfo,
	}
	return bridge, st
}
