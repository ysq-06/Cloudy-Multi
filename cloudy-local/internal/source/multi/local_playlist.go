package multi

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

const (
	defaultLocalPlaylistName   = "聚合收藏"
	DefaultAggregatedCoverURL  = "cloudy://default-aggregated-cover"
)

type localPlaylistEntry struct {
	Track ncm.Track    `json:"track"`
	Music *music.Track `json:"music,omitempty"`
}

type localPlaylistRecord struct {
	ID          int64                `json:"id"`
	Name        string               `json:"name"`
	CoverURL    string               `json:"coverUrl,omitempty"`
	CustomCover bool                 `json:"customCover,omitempty"`
	Entries     []localPlaylistEntry `json:"entries,omitempty"`
	UpdatedAt   time.Time            `json:"updatedAt,omitempty"`
}

const localPlaylistSchemaVersion = 1

type localPlaylistFile struct {
	SchemaVersion int                   `json:"schemaVersion,omitempty"`
	Playlists     []localPlaylistRecord `json:"playlists"`
}

type localPlaylistStore struct {
	path      string
	loaded    bool
	playlists []localPlaylistRecord
}

func defaultLocalPlaylistID() int64 {
	return synthID("localpl", "default")
}

// SetLocalPlaylistPath overrides where aggregated playlists are persisted.
// Primarily used by tests to isolate disk state.
func (b *Bridge) SetLocalPlaylistPath(path string) {
	b.mu.Lock()
	b.localPlaylists = &localPlaylistStore{path: path}
	b.mu.Unlock()
}

func (b *Bridge) resolveLocalPlaylistPathLocked() string {
	if b.localPlaylists != nil && b.localPlaylists.path != "" {
		return b.localPlaylists.path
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

func (b *Bridge) ensureLocalPlaylistsLocked() bool {
	if b.localPlaylists == nil {
		b.localPlaylists = &localPlaylistStore{}
	}
	if b.localPlaylists.loaded {
		return len(b.localPlaylists.playlists) > 0
	}
	path := b.resolveLocalPlaylistPathLocked()
	if path == "" {
		b.localPlaylists.loaded = true
		return false
	}
	b.localPlaylists.path = path
	b.localPlaylists.loaded = true

	tryRead := func(p string) ([]localPlaylistRecord, bool) {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, false
		}
		var file localPlaylistFile
		if json.Unmarshal(data, &file) == nil && len(file.Playlists) > 0 {
			return file.Playlists, true
		}
		return nil, false
	}
	if pls, ok := tryRead(path); ok {
		b.localPlaylists.playlists = pls
		b.rehydrateLocalTracksLocked()
		return true
	}
	if pls, ok := tryRead(path + ".bak"); ok {
		b.localPlaylists.playlists = pls
		b.rehydrateLocalTracksLocked()
		_ = b.saveLocalPlaylistsLocked()
		return true
	}

	b.localPlaylists.playlists = []localPlaylistRecord{{
		ID:        defaultLocalPlaylistID(),
		Name:      defaultLocalPlaylistName,
		UpdatedAt: time.Now(),
	}}
	_ = b.saveLocalPlaylistsLocked()
	return true
}

func (b *Bridge) rehydrateLocalTracksLocked() {
	if b.tracks == nil {
		b.tracks = make(map[int64]music.Track)
	}
	if b.neteaseTracks == nil {
		b.neteaseTracks = make(map[int64]ncm.Track)
	}
	for i := range b.localPlaylists.playlists {
		pl := &b.localPlaylists.playlists[i]
		for j := range pl.Entries {
			entry := &pl.Entries[j]
			if entry.Music != nil && entry.Music.Source != "" && entry.Music.Source != "netease" {
				id := synth(entry.Music.Source, entry.Music.ID)
				entry.Track.ID = id
				b.tracks[id] = *entry.Music
			} else if entry.Track.ID > 0 {
				b.neteaseTracks[entry.Track.ID] = entry.Track
			}
		}
	}
}

func (b *Bridge) saveLocalPlaylistsLocked() error {
	if b.localPlaylists == nil || b.localPlaylists.path == "" {
		return nil
	}
	path := b.localPlaylists.path
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(localPlaylistFile{
		SchemaVersion: localPlaylistSchemaVersion,
		Playlists:     b.localPlaylists.playlists,
	}, "", "  ")
	if err != nil {
		return err
	}
	if prev, err := os.ReadFile(path); err == nil && len(prev) > 0 {
		_ = os.WriteFile(path+".bak", prev, 0o600)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".aggregated-playlists-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

// ExportLocalPlaylistsJSON returns a portable snapshot including provider IDs.
func (b *Bridge) ExportLocalPlaylistsJSON() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocalPlaylistsLocked()
	b.rehydrateLocalTracksLocked()
	return json.MarshalIndent(localPlaylistFile{SchemaVersion: localPlaylistSchemaVersion, Playlists: b.localPlaylists.playlists}, "", "  ")
}

func decodeLocalPlaylists(data []byte) ([]localPlaylistRecord, error) {
	data = bytes.TrimSpace(data)
	var records []localPlaylistRecord
	if len(data) > 0 && data[0] == '[' {
		if err := json.Unmarshal(data, &records); err != nil {
			return nil, err
		}
	} else {
		var file localPlaylistFile
		if err := json.Unmarshal(data, &file); err != nil {
			return nil, err
		}
		records = file.Playlists
		if records == nil {
			var rec localPlaylistRecord
			if err := json.Unmarshal(data, &rec); err != nil {
				return nil, err
			}
			records = []localPlaylistRecord{rec}
		}
	}
	if len(records) == 0 {
		return nil, errors.New("没有可导入的聚合歌单")
	}
	for i := range records {
		records[i].Name = strings.TrimSpace(records[i].Name)
		if records[i].Name == "" {
			return nil, errors.New("聚合歌单名称不能为空")
		}
	}
	return records, nil
}

// ImportLocalPlaylistsJSON counts distinct destination playlists and new tracks.
func (b *Bridge) ImportLocalPlaylistsJSON(data []byte) (importedPlaylists int, importedTracks int, err error) {
	records, err := decodeLocalPlaylists(data)
	if err != nil {
		return 0, 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocalPlaylistsLocked()
	old := b.localPlaylists.playlists
	next := slices.Clone(old)
	byName := make(map[string]int)
	byID := make(map[int64]int)
	for i, pl := range next {
		byName[normalizedText(pl.Name)] = i
		byID[pl.ID] = i
	}
	type seenTracks struct {
		ids  map[int64]bool
		keys map[string]bool
	}
	seen := make(map[int]seenTracks)
	for _, rec := range records {
		name := normalizedText(rec.Name)
		i, found := byID[rec.ID]
		if !found {
			i, found = byName[name]
		}
		if !found {
			i = len(next)
			now := time.Now()
			id := synthID("localpl", name+"/"+now.Format(time.RFC3339Nano))
			next = append(next, localPlaylistRecord{ID: id, Name: rec.Name, UpdatedAt: now})
			byID[id], byName[name] = i, i
		}
		pl := &next[i]
		s, ok := seen[i]
		if !ok {
			pl.Entries = slices.Clone(pl.Entries)
			s = seenTracks{make(map[int64]bool), make(map[string]bool)}
			for _, e := range pl.Entries {
				s.ids[e.Track.ID] = true
				s.keys[CanonicalSongKey(e.Track)] = true
			}
			seen[i] = s
		}
		firstAddedCover := ""
		for _, e := range rec.Entries {
			if e.Track.ProgramID != 0 {
				continue
			}
			if mt := e.Music; mt != nil && mt.Source != "" && mt.Source != "netease" {
				mt.ID = strings.TrimSpace(mt.ID)
				if mt.ID == "" {
					continue
				}
				e.Track.ID = synth(mt.Source, mt.ID)
			} else {
				e.Music = nil
				if e.Track.ID < 0 {
					mt, ok := b.tracks[e.Track.ID]
					if !ok {
						continue
					}
					e.Music = &mt
				}
			}
			key := CanonicalSongKey(e.Track)
			if e.Track.ID == 0 || s.ids[e.Track.ID] || (key != "" && s.keys[key]) {
				continue
			}
			s.ids[e.Track.ID], s.keys[key] = true, true
			if firstAddedCover == "" {
				if pic := strings.TrimSpace(e.Track.Album.PicURL); pic != "" {
					firstAddedCover = pic
				}
			}
			pl.Entries = append(pl.Entries, e)
			pl.UpdatedAt = time.Now()
			importedTracks++
		}
		if !pl.CustomCover && (strings.TrimSpace(pl.CoverURL) == "" || pl.CoverURL == DefaultAggregatedCoverURL) {
			if c := strings.TrimSpace(rec.CoverURL); c != "" && c != DefaultAggregatedCoverURL {
				pl.CoverURL = c
				pl.CustomCover = rec.CustomCover
			} else if firstAddedCover != "" {
				pl.CoverURL = firstAddedCover
			}
		}
	}
	b.localPlaylists.playlists = next
	if err := b.saveLocalPlaylistsLocked(); err != nil {
		b.localPlaylists.playlists = old
		return 0, 0, err
	}
	b.rehydrateLocalTracksLocked()
	return len(seen), importedTracks, nil
}

func toNeteasePlaylistSummary(rec localPlaylistRecord) ncm.Playlist {
	cover := strings.TrimSpace(rec.CoverURL)
	if cover == "" || cover == DefaultAggregatedCoverURL {
		cover = ""
		for _, e := range rec.Entries {
			if pic := strings.TrimSpace(e.Track.Album.PicURL); pic != "" {
				cover = pic
				break
			}
		}
	}
	if cover == "" {
		cover = DefaultAggregatedCoverURL
	}
	return ncm.Playlist{
		ID:          rec.ID,
		Name:        rec.Name,
		CoverURL:    cover,
		TrackCount:  len(rec.Entries),
		Description: "本地聚合歌单（同时保存网易云与 QQ 音乐曲目）",
	}
}

// LocalPlaylists returns summaries of all locally persisted aggregated playlists.
func (b *Bridge) LocalPlaylists() []ncm.Playlist {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return nil
	}
	out := make([]ncm.Playlist, 0, len(b.localPlaylists.playlists))
	for _, rec := range b.localPlaylists.playlists {
		out = append(out, toNeteasePlaylistSummary(rec))
	}
	return out
}

// IsLocalPlaylist reports whether id belongs to a local aggregated playlist.
func (b *Bridge) IsLocalPlaylist(id int64) bool {
	if id >= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return false
	}
	return slices.ContainsFunc(b.localPlaylists.playlists, func(r localPlaylistRecord) bool { return r.ID == id })
}

// LocalPlaylist returns the summary of local playlist id if it exists.
func (b *Bridge) LocalPlaylist(id int64) (ncm.Playlist, bool) {
	if id >= 0 {
		return ncm.Playlist{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return ncm.Playlist{}, false
	}
	for _, rec := range b.localPlaylists.playlists {
		if rec.ID == id {
			return toNeteasePlaylistSummary(rec), true
		}
	}
	return ncm.Playlist{}, false
}

func (b *Bridge) localPlaylistDetail(id int64) (*ncm.Playlist, bool) {
	if id >= 0 {
		return nil, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return nil, false
	}
	for _, rec := range b.localPlaylists.playlists {
		if rec.ID != id {
			continue
		}
		b.rehydrateLocalTracksLocked()
		pl := toNeteasePlaylistSummary(rec)
		pl.Tracks = make([]ncm.Track, 0, len(rec.Entries))
		for _, entry := range rec.Entries {
			pl.Tracks = append(pl.Tracks, entry.Track)
		}
		return &pl, true
	}
	return nil, false
}

// AddToLocalPlaylist appends tracks to a local aggregated playlist, persisting
// full metadata and QQ source snapshots so they remain playable after restart.
func (b *Bridge) AddToLocalPlaylist(pid int64, tracks ...ncm.Track) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return 0, music.ErrNotSupported
	}
	idx := slices.IndexFunc(b.localPlaylists.playlists, func(r localPlaylistRecord) bool { return r.ID == pid })
	if idx < 0 {
		return 0, music.ErrNotSupported
	}
	rec := &b.localPlaylists.playlists[idx]
	existing := make(map[int64]bool, len(rec.Entries))
	for _, e := range rec.Entries {
		existing[e.Track.ID] = true
	}
	added := 0
	firstAddedCover := ""
	for _, tr := range tracks {
		if tr.ProgramID != 0 || existing[tr.ID] {
			continue
		}
		entry := localPlaylistEntry{Track: tr}
		if mt, ok := b.tracks[tr.ID]; ok {
			copyMT := mt
			entry.Music = &copyMT
		} else if tr.ID > 0 {
			if b.neteaseTracks == nil {
				b.neteaseTracks = make(map[int64]ncm.Track)
			}
			b.neteaseTracks[tr.ID] = tr
		}
		if firstAddedCover == "" {
			if pic := strings.TrimSpace(tr.Album.PicURL); pic != "" {
				firstAddedCover = pic
			}
		}
		rec.Entries = append(rec.Entries, entry)
		existing[tr.ID] = true
		added++
	}
	if added == 0 {
		if len(tracks) == 1 {
			return 0, ncm.ErrInPlaylist
		}
		return 0, nil
	}
	if !rec.CustomCover && (strings.TrimSpace(rec.CoverURL) == "" || rec.CoverURL == DefaultAggregatedCoverURL) && firstAddedCover != "" {
		rec.CoverURL = firstAddedCover
	}
	rec.UpdatedAt = time.Now()
	if err := b.saveLocalPlaylistsLocked(); err != nil {
		return 0, err
	}
	return added, nil
}

// RemoveFromLocalPlaylist removes the specified track IDs from local playlist pid.
func (b *Bridge) RemoveFromLocalPlaylist(pid int64, ids ...int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return music.ErrNotSupported
	}
	idx := slices.IndexFunc(b.localPlaylists.playlists, func(r localPlaylistRecord) bool { return r.ID == pid })
	if idx < 0 {
		return music.ErrNotSupported
	}
	removeSet := make(map[int64]bool, len(ids))
	for _, id := range ids {
		removeSet[id] = true
	}
	rec := &b.localPlaylists.playlists[idx]
	rec.Entries = slices.DeleteFunc(rec.Entries, func(e localPlaylistEntry) bool {
		return removeSet[e.Track.ID]
	})
	rec.UpdatedAt = time.Now()
	return b.saveLocalPlaylistsLocked()
}

// RenameLocalPlaylist renames a local aggregated playlist.
func (b *Bridge) RenameLocalPlaylist(pid int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return music.ErrNotSupported
	}
	idx := slices.IndexFunc(b.localPlaylists.playlists, func(r localPlaylistRecord) bool { return r.ID == pid })
	if idx < 0 {
		return music.ErrNotSupported
	}
	b.localPlaylists.playlists[idx].Name = name
	b.localPlaylists.playlists[idx].UpdatedAt = time.Now()
	return b.saveLocalPlaylistsLocked()
}

// CreateLocalPlaylist creates a new local aggregated playlist and persists it.
func (b *Bridge) CreateLocalPlaylist(name string) (ncm.Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ncm.Playlist{}, errors.New("聚合歌单名称不能为空")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocalPlaylistsLocked()
	now := time.Now()
	id := synthID("localpl", normalizedText(name)+"/"+now.Format(time.RFC3339Nano))
	for slices.ContainsFunc(b.localPlaylists.playlists, func(r localPlaylistRecord) bool { return r.ID == id }) {
		now = now.Add(time.Nanosecond)
		id = synthID("localpl", normalizedText(name)+"/"+now.Format(time.RFC3339Nano))
	}
	rec := localPlaylistRecord{
		ID:        id,
		Name:      name,
		UpdatedAt: now,
	}
	b.localPlaylists.playlists = append(b.localPlaylists.playlists, rec)
	if err := b.saveLocalPlaylistsLocked(); err != nil {
		b.localPlaylists.playlists = b.localPlaylists.playlists[:len(b.localPlaylists.playlists)-1]
		return ncm.Playlist{}, err
	}
	return toNeteasePlaylistSummary(rec), nil
}

// DeleteLocalPlaylist deletes a user-created local aggregated playlist.
// The built-in default playlist (or last remaining playlist) cannot be deleted.
func (b *Bridge) DeleteLocalPlaylist(pid int64) error {
	if pid == defaultLocalPlaylistID() {
		return errors.New("默认聚合歌单不支持删除")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return music.ErrNotSupported
	}
	if len(b.localPlaylists.playlists) <= 1 {
		return errors.New("至少需要保留一个聚合歌单")
	}
	idx := slices.IndexFunc(b.localPlaylists.playlists, func(r localPlaylistRecord) bool { return r.ID == pid })
	if idx < 0 {
		return music.ErrNotSupported
	}
	old := slices.Clone(b.localPlaylists.playlists)
	b.localPlaylists.playlists = slices.Delete(b.localPlaylists.playlists, idx, idx+1)
	if err := b.saveLocalPlaylistsLocked(); err != nil {
		b.localPlaylists.playlists = old
		return err
	}
	return nil
}

// IsDefaultLocalPlaylist reports whether pid is the built-in default local playlist.
func (b *Bridge) IsDefaultLocalPlaylist(pid int64) bool {
	return pid == defaultLocalPlaylistID()
}

// SetLocalPlaylistCover sets (or clears when empty) an explicit cover URL on a local aggregated playlist.
func (b *Bridge) SetLocalPlaylistCover(pid int64, coverURL string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ensureLocalPlaylistsLocked() {
		return music.ErrNotSupported
	}
	idx := slices.IndexFunc(b.localPlaylists.playlists, func(r localPlaylistRecord) bool { return r.ID == pid })
	if idx < 0 {
		return music.ErrNotSupported
	}
	trimmed := strings.TrimSpace(coverURL)
	if trimmed == DefaultAggregatedCoverURL {
		trimmed = ""
	}
	b.localPlaylists.playlists[idx].CoverURL = trimmed
	b.localPlaylists.playlists[idx].CustomCover = trimmed != ""
	b.localPlaylists.playlists[idx].UpdatedAt = time.Now()
	return b.saveLocalPlaylistsLocked()
}
