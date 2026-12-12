package multi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

const defaultLocalPlaylistName = "聚合收藏"

type localPlaylistEntry struct {
	Track ncm.Track    `json:"track"`
	Music *music.Track `json:"music,omitempty"`
}

type localPlaylistRecord struct {
	ID        int64                `json:"id"`
	Name      string               `json:"name"`
	Entries   []localPlaylistEntry `json:"entries,omitempty"`
	UpdatedAt time.Time            `json:"updatedAt,omitempty"`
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
		_ = os.Remove(path)
		if err2 := os.Rename(tmpPath, path); err2 != nil {
			os.Remove(tmpPath)
			return err2
		}
	}
	return nil
}

func toNeteasePlaylistSummary(rec localPlaylistRecord) ncm.Playlist {
	cover := ""
	if len(rec.Entries) > 0 {
		cover = rec.Entries[0].Track.Album.PicURL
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
