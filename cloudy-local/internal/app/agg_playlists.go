package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
)

const (
	aggSourceID               = "agg"
	defaultAggPlaylistID      = "default"
	defaultAggPlaylistName    = "聚合收藏"
	defaultAggregatedCoverURL = "cloudy://default-aggregated-cover"
	aggPlaylistSchemaVersion  = 2
)

func isAggRef(ref music.Ref) bool {
	return ref.Source == aggSourceID && strings.TrimSpace(ref.ID) != ""
}

func aggRef(id string) music.Ref {
	id = strings.TrimSpace(id)
	if id == "" {
		return music.Ref{}
	}
	return music.Ref{Source: aggSourceID, ID: id}
}

type aggPlaylistRecord struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	CoverURL    string        `json:"coverUrl,omitempty"`
	CustomCover bool          `json:"customCover,omitempty"`
	Tracks      []music.Track `json:"tracks,omitempty"`
	UpdatedAt   time.Time     `json:"updatedAt,omitempty"`
}

type aggPlaylistFile struct {
	SchemaVersion int                 `json:"schemaVersion,omitempty"`
	Playlists     []aggPlaylistRecord `json:"playlists"`
}

type aggPlaylistStore struct {
	mu           sync.Mutex
	path         string
	explicitPath string
	loaded       bool
	playlists    []aggPlaylistRecord
}

func (s *aggPlaylistStore) SetPath(path string) {
	s.mu.Lock()
	s.explicitPath = path
	s.path = path
	s.loaded = false
	s.playlists = nil
	s.mu.Unlock()
}

func (s *aggPlaylistStore) resolvePathLocked(fallbackDir string) string {
	if s.explicitPath != "" {
		return s.explicitPath
	}
	if s.path != "" {
		return s.path
	}
	if fallbackDir != "" {
		return filepath.Join(fallbackDir, "aggregated-playlists.json")
	}
	if testing.Testing() {
		return ""
	}
	if p, err := qq.CookieFile(); err == nil && p != "" {
		return filepath.Join(filepath.Dir(p), "aggregated-playlists.json")
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "music3", "aggregated-playlists.json")
	}
	return ""
}

func (s *aggPlaylistStore) ensureLoadedLocked(fallbackDir string) {
	if s.loaded {
		if len(s.playlists) == 0 {
			s.playlists = []aggPlaylistRecord{{
				ID:        defaultAggPlaylistID,
				Name:      defaultAggPlaylistName,
				UpdatedAt: time.Now(),
			}}
		}
		return
	}
	path := s.resolvePathLocked(fallbackDir)
	s.path = path
	s.loaded = true

	tryRead := func(p string) ([]aggPlaylistRecord, bool) {
		if p == "" {
			return nil, false
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, false
		}
		recs, err := decodeAggPlaylistFile(data)
		if err != nil || len(recs) == 0 {
			return nil, false
		}
		return recs, true
	}

	if recs, ok := tryRead(path); ok {
		s.playlists = recs
		return
	}
	if recs, ok := tryRead(path + ".bak"); ok {
		s.playlists = recs
		_ = s.writeMainLocked(false)
		return
	}

	s.playlists = []aggPlaylistRecord{{
		ID:        defaultAggPlaylistID,
		Name:      defaultAggPlaylistName,
		UpdatedAt: time.Now(),
	}}
	_ = s.writeMainLocked(false)
}

func (s *aggPlaylistStore) saveLocked() error {
	return s.writeMainLocked(true)
}

func (s *aggPlaylistStore) writeMainLocked(updateBackup bool) error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(aggPlaylistFile{
		SchemaVersion: aggPlaylistSchemaVersion,
		Playlists:     s.playlists,
	}, "", "  ")
	if err != nil {
		return err
	}
	if updateBackup {
		if prev, err := os.ReadFile(s.path); err == nil && len(prev) > 0 {
			if recs, decErr := decodeAggPlaylistFile(prev); decErr == nil && len(recs) > 0 {
				_ = writeFileAtomic(s.path+".bak", prev, 0o600)
			}
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".aggregated-playlists-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// Legacy v1.11 JSON compatibility structs.
type legacyArtist struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type legacyAlbum struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	PicURL string `json:"picUrl"`
}
type legacyNCMTrack struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Artists  []legacyArtist `json:"ar"`
	Album    legacyAlbum    `json:"al"`
	Duration int64          `json:"dt"`
}
type legacyPlaylistEntry struct {
	Track legacyNCMTrack `json:"track"`
	Music *music.Track   `json:"music,omitempty"`
}
type legacyPlaylistRecord struct {
	ID          json.RawMessage       `json:"id"`
	Name        string                `json:"name"`
	CoverURL    string                `json:"coverUrl,omitempty"`
	CustomCover bool                  `json:"customCover,omitempty"`
	Tracks      []music.Track         `json:"tracks,omitempty"`
	Entries     []legacyPlaylistEntry `json:"entries,omitempty"`
	UpdatedAt   time.Time             `json:"updatedAt,omitempty"`
}
type legacyPlaylistFile struct {
	SchemaVersion int                    `json:"schemaVersion,omitempty"`
	Playlists     []legacyPlaylistRecord `json:"playlists"`
}

func decodeAggPlaylistFile(data []byte) ([]aggPlaylistRecord, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty aggregated playlist file")
	}
	var rawRecs []legacyPlaylistRecord
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &rawRecs); err != nil {
			return nil, err
		}
	} else {
		var file legacyPlaylistFile
		if err := json.Unmarshal(trimmed, &file); err != nil {
			return nil, err
		}
		rawRecs = file.Playlists
	}
	if len(rawRecs) == 0 {
		return nil, errors.New("no playlists in file")
	}
	out := make([]aggPlaylistRecord, 0, len(rawRecs))
	hasDefault := false
	for _, rr := range rawRecs {
		name := strings.TrimSpace(rr.Name)
		if name == "" {
			continue
		}
		id := parseRawID(rr.ID)
		if id == defaultAggPlaylistID {
			hasDefault = true
		}
		tracks := normalizeAggTracks(rr.Tracks)
		if len(tracks) == 0 && len(rr.Entries) > 0 {
			for _, ent := range rr.Entries {
				if tr, ok := convertLegacyEntry(ent); ok {
					tracks = append(tracks, tr)
				}
			}
			tracks = normalizeAggTracks(tracks)
		}
		cover := strings.TrimSpace(rr.CoverURL)
		if cover == defaultAggregatedCoverURL {
			cover = ""
		}
		out = append(out, aggPlaylistRecord{
			ID:          id,
			Name:        name,
			CoverURL:    cover,
			CustomCover: rr.CustomCover && cover != "",
			Tracks:      tracks,
			UpdatedAt:   rr.UpdatedAt,
		})
	}
	if !hasDefault {
		mapped := false
		for i := range out {
			if out[i].Name == defaultAggPlaylistName {
				out[i].ID = defaultAggPlaylistID
				mapped = true
				break
			}
		}
		if !mapped && len(out) > 0 && strings.HasPrefix(out[0].ID, "legacy-") {
			out[0].ID = defaultAggPlaylistID
		} else if !mapped {
			out = append([]aggPlaylistRecord{{
				ID:        defaultAggPlaylistID,
				Name:      defaultAggPlaylistName,
				UpdatedAt: time.Now(),
			}}, out...)
		}
	}
	// Ensure all IDs are non-empty and unique.
	used := make(map[string]bool, len(out))
	for i := range out {
		if out[i].ID == "" || used[out[i].ID] {
			out[i].ID = fmt.Sprintf("agg-%d", i+1)
		}
		used[out[i].ID] = true
	}
	return out, nil
}

func parseRawID(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		if n < 0 {
			return "legacy-" + strconv.FormatInt(-n, 10)
		}
		return "legacy-" + strconv.FormatInt(n, 10)
	}
	return ""
}

func convertLegacyEntry(ent legacyPlaylistEntry) (music.Track, bool) {
	if ent.Music != nil && strings.TrimSpace(ent.Music.ID) != "" {
		tr := *ent.Music
		if tr.Source == "" {
			tr.Source = music.NetEase
		}
		return tr, true
	}
	if ent.Track.ID > 0 {
		artists := make([]music.Artist, 0, len(ent.Track.Artists))
		for _, ar := range ent.Track.Artists {
			id := ""
			if ar.ID > 0 {
				id = strconv.FormatInt(ar.ID, 10)
			}
			artists = append(artists, music.Artist{ID: id, Name: ar.Name})
		}
		alID := ""
		if ent.Track.Album.ID > 0 {
			alID = strconv.FormatInt(ent.Track.Album.ID, 10)
		}
		return music.Track{
			Source:   music.NetEase,
			ID:       strconv.FormatInt(ent.Track.ID, 10),
			Name:     ent.Track.Name,
			Artists:  artists,
			Duration: ent.Track.Duration,
			Album: music.Album{
				ID:       alID,
				Name:     ent.Track.Album.Name,
				ImageURL: ent.Track.Album.PicURL,
			},
		}, true
	}
	return music.Track{}, false
}

func normalizeAggTracks(tracks []music.Track) []music.Track {
	if len(tracks) == 0 {
		return nil
	}
	seen := make(map[music.TrackKey]bool, len(tracks))
	out := make([]music.Track, 0, len(tracks))
	for _, tr := range tracks {
		if tr.ID == "" {
			continue
		}
		if tr.Source == "" {
			tr.Source = music.NetEase
		}
		key := tr.Key()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tr)
	}
	return out
}

func (r aggPlaylistRecord) coverOrDefault() string {
	if cover := strings.TrimSpace(r.CoverURL); cover != "" {
		return cover
	}
	return defaultAggregatedCoverURL
}

func (r aggPlaylistRecord) toSummary() music.Playlist {
	return music.Playlist{
		ID:         r.ID,
		Name:       r.Name,
		ImageURL:   r.coverOrDefault(),
		Owner:      "本地聚合歌单",
		TrackCount: len(r.Tracks),
		Mine:       true,
	}
}

func (r aggPlaylistRecord) toDetail() *music.Playlist {
	pl := r.toSummary()
	pl.Description = "本地聚合歌单（支持网易云 / QQ / 扩展插件歌曲与链接导入）"
	pl.Tracks = slices.Clone(r.Tracks)
	return &pl
}

func (s *aggPlaylistStore) List(fallbackDir string) []music.Playlist {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(fallbackDir)
	out := make([]music.Playlist, 0, len(s.playlists))
	for _, rec := range s.playlists {
		out = append(out, rec.toSummary())
	}
	return out
}

func (s *aggPlaylistStore) Get(fallbackDir, id string) (*music.Playlist, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(fallbackDir)
	idx := slices.IndexFunc(s.playlists, func(r aggPlaylistRecord) bool { return r.ID == id })
	if idx < 0 {
		return nil, false
	}
	return s.playlists[idx].toDetail(), true
}

func (s *aggPlaylistStore) IsDefault(id string) bool {
	return id == defaultAggPlaylistID
}

func (s *aggPlaylistStore) Create(fallbackDir, name string) (music.Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return music.Playlist{}, errors.New("聚合歌单名称不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(fallbackDir)
	now := time.Now()
	id := fmt.Sprintf("agg-%d", now.UnixNano())
	for slices.ContainsFunc(s.playlists, func(r aggPlaylistRecord) bool { return r.ID == id }) {
		now = now.Add(time.Nanosecond)
		id = fmt.Sprintf("agg-%d", now.UnixNano())
	}
	rec := aggPlaylistRecord{
		ID:        id,
		Name:      name,
		UpdatedAt: now,
	}
	s.playlists = append(s.playlists, rec)
	if err := s.saveLocked(); err != nil {
		s.playlists = s.playlists[:len(s.playlists)-1]
		return music.Playlist{}, err
	}
	return rec.toSummary(), nil
}

func (s *aggPlaylistStore) Rename(fallbackDir, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("聚合歌单名称不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(fallbackDir)
	idx := slices.IndexFunc(s.playlists, func(r aggPlaylistRecord) bool { return r.ID == id })
	if idx < 0 {
		return music.ErrUnavailable
	}
	oldName, oldAt := s.playlists[idx].Name, s.playlists[idx].UpdatedAt
	s.playlists[idx].Name = name
	s.playlists[idx].UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		s.playlists[idx].Name, s.playlists[idx].UpdatedAt = oldName, oldAt
		return err
	}
	return nil
}

func (s *aggPlaylistStore) Delete(fallbackDir, id string) error {
	if id == defaultAggPlaylistID {
		return errors.New("默认聚合歌单不支持删除")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(fallbackDir)
	if len(s.playlists) <= 1 {
		return errors.New("至少需要保留一个聚合歌单")
	}
	idx := slices.IndexFunc(s.playlists, func(r aggPlaylistRecord) bool { return r.ID == id })
	if idx < 0 {
		return music.ErrUnavailable
	}
	old := slices.Clone(s.playlists)
	s.playlists = slices.Delete(s.playlists, idx, idx+1)
	if err := s.saveLocked(); err != nil {
		s.playlists = old
		return err
	}
	return nil
}

func (s *aggPlaylistStore) SetCover(fallbackDir, id, coverURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(fallbackDir)
	idx := slices.IndexFunc(s.playlists, func(r aggPlaylistRecord) bool { return r.ID == id })
	if idx < 0 {
		return music.ErrUnavailable
	}
	trimmed := strings.TrimSpace(coverURL)
	if trimmed == defaultAggregatedCoverURL {
		trimmed = ""
	}
	rec := &s.playlists[idx]
	oldCover, oldCustom, oldAt := rec.CoverURL, rec.CustomCover, rec.UpdatedAt
	rec.CoverURL = trimmed
	rec.CustomCover = trimmed != ""
	rec.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		rec.CoverURL, rec.CustomCover, rec.UpdatedAt = oldCover, oldCustom, oldAt
		return err
	}
	return nil
}

func (s *aggPlaylistStore) AddTracks(fallbackDir, id string, tracks ...music.Track) (int, error) {
	if len(tracks) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(fallbackDir)
	idx := slices.IndexFunc(s.playlists, func(r aggPlaylistRecord) bool { return r.ID == id })
	if idx < 0 {
		return 0, music.ErrUnavailable
	}
	rec := &s.playlists[idx]
	existing := make(map[music.TrackKey]bool, len(rec.Tracks))
	for _, tr := range rec.Tracks {
		existing[tr.Key()] = true
	}
	oldTracks := slices.Clone(rec.Tracks)
	oldCover, oldAt := rec.CoverURL, rec.UpdatedAt

	added := 0
	firstAddedCover := ""
	for _, tr := range tracks {
		if tr.ID == "" {
			continue
		}
		if tr.Source == "" {
			tr.Source = music.NetEase
		}
		tr.LocalPath = ""
		key := tr.Key()
		if existing[key] {
			continue
		}
		if firstAddedCover == "" {
			if pic := strings.TrimSpace(tr.Album.ImageURL); pic != "" {
				firstAddedCover = pic
			}
		}
		rec.Tracks = append(rec.Tracks, tr)
		existing[key] = true
		added++
	}
	if added == 0 {
		if len(tracks) == 1 {
			return 0, music.ErrInPlaylist
		}
		return 0, nil
	}
	if !rec.CustomCover && (strings.TrimSpace(rec.CoverURL) == "" || rec.CoverURL == defaultAggregatedCoverURL) && firstAddedCover != "" {
		rec.CoverURL = firstAddedCover
	}
	rec.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		rec.Tracks, rec.CoverURL, rec.UpdatedAt = oldTracks, oldCover, oldAt
		return 0, err
	}
	return added, nil
}

func (s *aggPlaylistStore) RemoveTracks(fallbackDir, id string, keys ...music.TrackKey) error {
	if len(keys) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(fallbackDir)
	idx := slices.IndexFunc(s.playlists, func(r aggPlaylistRecord) bool { return r.ID == id })
	if idx < 0 {
		return music.ErrUnavailable
	}
	removeSet := make(map[music.TrackKey]bool, len(keys))
	for _, k := range keys {
		removeSet[k] = true
	}
	rec := &s.playlists[idx]
	oldTracks, oldAt := slices.Clone(rec.Tracks), rec.UpdatedAt
	rec.Tracks = slices.DeleteFunc(rec.Tracks, func(tr music.Track) bool {
		return removeSet[tr.Key()]
	})
	rec.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		rec.Tracks, rec.UpdatedAt = oldTracks, oldAt
		return err
	}
	return nil
}

func (a *app) aggFallbackDir() string {
	if a.settings.path != "" {
		return filepath.Dir(a.settings.path)
	}
	return ""
}

func (a *app) aggStore() *aggPlaylistStore {
	if a.aggPlaylists == nil {
		a.aggPlaylists = &aggPlaylistStore{}
	}
	return a.aggPlaylists
}

func (a *app) aggList() []music.Playlist {
	return a.aggStore().List(a.aggFallbackDir())
}

func (a *app) refreshAggPlaylistCache(id string) {
	if id == "" {
		return
	}
	ref := aggRef(id)
	if pl, ok := a.aggStore().Get(a.aggFallbackDir(), id); ok {
		a.playlists[ref] = pl
		delete(a.plErr, ref)
	} else {
		delete(a.playlists, ref)
	}
}

func (a *app) addToAggPlaylist(id string, tracks ...music.Track) {
	if len(tracks) == 0 {
		return
	}
	added, err := a.aggStore().AddTracks(a.aggFallbackDir(), id, tracks...)
	switch {
	case errors.Is(err, music.ErrInPlaylist):
		a.toast = "歌曲已在聚合歌单中"
	case err != nil:
		a.toast = "加入聚合歌单失败：" + err.Error()
	case added == 0:
		a.toast = "所选歌曲均已在聚合歌单中"
	case added == 1:
		a.toast = "已添加到聚合歌单"
	default:
		a.toast = fmt.Sprintf("已添加 %d 首到聚合歌单", added)
	}
	if err == nil {
		a.refreshAggPlaylistCache(id)
	}
	a.redraw()
}

func (a *app) removeFromAggPlaylist(id string, tr *music.Track) {
	if tr == nil {
		return
	}
	if err := a.aggStore().RemoveTracks(a.aggFallbackDir(), id, tr.Key()); err != nil {
		a.toast = "移除失败：" + err.Error()
		return
	}
	a.refreshAggPlaylistCache(id)
	a.toast = "已从聚合歌单移除"
	a.redraw()
}

func (a *app) deleteAggPlaylist(id string) {
	if err := a.aggStore().Delete(a.aggFallbackDir(), id); err != nil {
		a.toast = err.Error()
		return
	}
	ref := aggRef(id)
	delete(a.playlists, ref)
	gone := func(r route) bool { return r.page == pagePlaylist && r.ref == ref }
	a.history = slices.DeleteFunc(a.history, gone)
	a.forward = slices.DeleteFunc(a.forward, gone)
	if gone(a.route) {
		r := route{page: pageHome}
		if n := len(a.history); n > 0 {
			r, a.history = a.history[n-1], a.history[:n-1]
		}
		a.show(r)
	}
	a.toast = "已删除聚合歌单"
	a.redraw()
}
