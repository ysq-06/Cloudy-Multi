package app

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/music"
)

const (
	startupSnapshotFile     = "startup-snapshot.json"
	startupSnapshotVersion  = 3
	startupSnapshotTTL      = 7 * 24 * time.Hour
	playlistDiskCacheDir    = "playlist-cache"
	playlistDiskCacheMax    = 40
	playlistDiskCacheTTL    = 6 * time.Hour
	lxSourcesSidecarFile    = "lx-sources.json"
	startupSnapshotDebounce = time.Second
)

type startupCacheState struct {
	bootStart              time.Time
	firstHomeDone          bool
	warmMine               bool
	warmUID                string
	warmProfile            *music.Account
	warmHome               bool
	neteaseCalendarSavedAt time.Time
	qqCalendarSavedAt      time.Time
	saveTimer              *time.Timer
	savePending            bool
}

var startupSaveMu sync.Mutex

type startupSnapshot struct {
	Version                int                       `json:"version"`
	SavedAt                time.Time                 `json:"savedAt"`
	NetEaseCalendarSavedAt time.Time                 `json:"neteaseCalendarSavedAt,omitempty"`
	QQCalendarSavedAt      time.Time                 `json:"qqCalendarSavedAt,omitempty"`
	Featured               []music.Playlist          `json:"featured,omitempty"`
	Charts                 []music.Playlist          `json:"charts,omitempty"`
	Rec                    []music.Playlist          `json:"rec,omitempty"`
	Daily                  []music.Track             `json:"daily,omitempty"`
	QQRec                  []music.Playlist          `json:"qqRec,omitempty"`
	QQDaily                []music.Track             `json:"qqDaily,omitempty"`
	Style                  music.StyleSongs          `json:"style,omitempty"`
	StyleLoaded            bool                      `json:"styleLoaded,omitempty"`
	Radar                  map[string]music.Playlist `json:"radar,omitempty"`
	Profile                *music.Account            `json:"profile,omitempty"`
	Mine                   []music.Playlist          `json:"mine,omitempty"`
	Saved                  []music.Playlist          `json:"saved,omitempty"`
	QQPlaylists            []music.Playlist          `json:"qqPlaylists,omitempty"`
	QQUID                  string                    `json:"qqUID,omitempty"`
}

type playlistDiskEntry struct {
	Version  int             `json:"version"`
	SavedAt  time.Time       `json:"savedAt"`
	UID      string          `json:"uid,omitempty"`
	Playlist *music.Playlist `json:"playlist"`
}

func (a *app) startupCacheDir() string {
	if isolatedProfile || (testing.Testing() && a.settings.path == "") {
		return ""
	}
	if a.settings.path != "" {
		return filepath.Join(filepath.Dir(a.settings.path), "cache")
	}
	if dir, err := mygo.App.Path(mygo.PathCache); err == nil && dir != "" {
		return filepath.Join(dir, "startup")
	}
	return ""
}

func (a *app) startupSnapshotPath() string {
	dir := a.startupCacheDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, startupSnapshotFile)
}

func (a *app) playlistCacheDir() string {
	dir := a.startupCacheDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, playlistDiskCacheDir)
}

func (a *app) playlistCachePath(ref music.Ref, uid string) string {
	dir := a.playlistCacheDir()
	if dir == "" || ref.IsZero() {
		return ""
	}
	h := sha1.Sum([]byte(ref.Source + ":" + ref.ID + "|u:" + uid))
	return filepath.Join(dir, hex.EncodeToString(h[:])+".json")
}

// loadStartupSnapshot hydrates the home page and sidebar metadata from disk so
// the first frame renders useful content (and hits artDisk covers) immediately.
func (a *app) loadStartupSnapshot() {
	path := a.startupSnapshotPath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return
	}
	var snap startupSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return
	}
	if snap.Version != startupSnapshotVersion || snap.SavedAt.IsZero() || time.Since(snap.SavedAt) > startupSnapshotTTL {
		return
	}
	if len(snap.Featured) > 0 || len(snap.Charts) > 0 || len(snap.Daily) > 0 || len(snap.Rec) > 0 || len(snap.QQDaily) > 0 || len(snap.QQRec) > 0 || snap.StyleLoaded || len(snap.Radar) > 0 {
		a.featured = snap.Featured
		a.charts = snap.Charts
		a.recPlaylists = snap.Rec
		a.daily = snap.Daily
		a.qqRecPlaylists = snap.QQRec
		a.qqDaily = snap.QQDaily
		if snap.StyleLoaded {
			a.style.songs = snap.Style
			a.style.loaded = true
		}
		if len(snap.Radar) > 0 {
			a.radar.lists = snap.Radar
		}
		a.homeAt = snap.SavedAt
		a.startupCache.warmHome = true
		if !snap.NetEaseCalendarSavedAt.IsZero() && len(snap.Daily) > 0 {
			a.startupCache.neteaseCalendarSavedAt = snap.NetEaseCalendarSavedAt
		}
		if !snap.QQCalendarSavedAt.IsZero() && len(snap.QQDaily) > 0 {
			a.startupCache.qqCalendarSavedAt = snap.QQCalendarSavedAt
		}
	}
	if snap.Profile != nil && snap.Profile.ID != "" {
		a.startupCache.warmProfile = snap.Profile
		a.startupCache.warmUID = snap.Profile.ID
		if len(snap.Mine) > 0 || len(snap.Saved) > 0 {
			a.mine = snap.Mine
			a.saved = snap.Saved
			a.startupCache.warmMine = true
		}
	}
	if len(snap.QQPlaylists) > 0 {
		qqUID, ok := a.qqLoggedIn()
		if ok && snap.QQUID == qqUID {
			a.qqPlaylists = snap.QQPlaylists
		}
	}
	if !a.startupCache.bootStart.IsZero() {
		diag.Note("startup: snapshot loaded in %dms (home=%v neCalFresh=%v qqCalFresh=%v neDaily=%d qqDaily=%d mine=%d qqPl=%d radar=%d style=%v)",
			time.Since(a.startupCache.bootStart).Milliseconds(), a.startupCache.warmHome, a.isNetEaseCalendarFresh(), a.isQQCalendarFresh(), len(a.daily), len(a.qqDaily), len(a.mine), len(a.qqPlaylists), len(a.radar.lists), a.style.loaded)
	}
}

// isNetEaseCalendarFresh reports whether cached NetEase calendar data was
// fetched after the most recent Beijing 06:00 rollover and contains daily tracks.
func (a *app) isNetEaseCalendarFresh() bool {
	if a.startupCache.neteaseCalendarSavedAt.IsZero() || dailyRenewed(a.startupCache.neteaseCalendarSavedAt, time.Now()) {
		return false
	}
	return len(a.daily) > 0
}

// isQQCalendarFresh reports whether cached QQ daily songs were fetched after
// the most recent Beijing 06:00 rollover and are non-empty.
func (a *app) isQQCalendarFresh() bool {
	if a.startupCache.qqCalendarSavedAt.IsZero() || dailyRenewed(a.startupCache.qqCalendarSavedAt, time.Now()) {
		return false
	}
	return len(a.qqDaily) > 0
}

// isCalendarFresh reports whether cached calendar data is fresh for the active sources.
func (a *app) isCalendarFresh() bool {
	return a.isNetEaseCalendarFresh() && (len(a.qqDaily) == 0 || a.isQQCalendarFresh())
}

func (a *app) currentStartupSnapshot() startupSnapshot {
	snap := startupSnapshot{
		Version:                startupSnapshotVersion,
		SavedAt:                time.Now(),
		NetEaseCalendarSavedAt: a.startupCache.neteaseCalendarSavedAt,
		QQCalendarSavedAt:      a.startupCache.qqCalendarSavedAt,
		Featured:               a.featured,
		Charts:                 a.charts,
		Rec:                    a.recPlaylists,
		Daily:                  a.daily,
		QQRec:                  a.qqRecPlaylists,
		QQDaily:                a.qqDaily,
		Style:                  a.style.songs,
		StyleLoaded:            a.style.loaded,
		Radar:                  a.radar.lists,
	}
	switch {
	case a.profile != nil && a.profile.ID != "":
		p := *a.profile
		snap.Profile = &p
		snap.Mine = a.mine
		snap.Saved = a.saved
	case a.startupCache.warmProfile != nil && a.startupCache.warmProfile.ID != "":
		// Preserve previously cached account playlists while boot() is still validating.
		p := *a.startupCache.warmProfile
		snap.Profile = &p
		snap.Mine = a.mine
		snap.Saved = a.saved
	}
	if qqUID, ok := a.qqLoggedIn(); ok && len(a.qqPlaylists) > 0 {
		snap.QQUID = qqUID
		snap.QQPlaylists = a.qqPlaylists
	}
	return snap
}

func (a *app) saveStartupSnapshotNow() {
	path := a.startupSnapshotPath()
	if path == "" {
		return
	}
	snap := a.currentStartupSnapshot()
	if len(snap.Featured) == 0 && len(snap.Charts) == 0 && len(snap.QQDaily) == 0 && len(snap.QQRec) == 0 && snap.Profile == nil && len(snap.QQPlaylists) == 0 {
		_ = os.Remove(path)
		return
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	_ = writeFileAtomic(path, b, 0o600)
}

func (a *app) scheduleStartupSnapshotSave() {
	if a.startupSnapshotPath() == "" {
		return
	}
	st := &a.startupCache
	startupSaveMu.Lock()
	if st.saveTimer != nil {
		st.saveTimer.Stop()
	}
	st.savePending = true
	st.saveTimer = time.AfterFunc(startupSnapshotDebounce, func() {
		a.post(func() {
			startupSaveMu.Lock()
			st.savePending = false
			st.saveTimer = nil
			startupSaveMu.Unlock()
			snap := a.currentStartupSnapshot()
			path := a.startupSnapshotPath()
			if path == "" {
				return
			}
			if len(snap.Featured) == 0 && len(snap.Charts) == 0 && len(snap.QQDaily) == 0 && len(snap.QQRec) == 0 && snap.Profile == nil && len(snap.QQPlaylists) == 0 {
				go func() { _ = os.Remove(path) }()
				return
			}
			b, err := json.Marshal(snap)
			if err != nil {
				return
			}
			go func() {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					return
				}
				_ = writeFileAtomic(path, b, 0o600)
			}()
		})
	})
	startupSaveMu.Unlock()
}

func (a *app) clearStartupAccountSnapshot() {
	a.startupCache.warmMine = false
	a.startupCache.warmUID = ""
	a.startupCache.warmProfile = nil
	a.startupCache.neteaseCalendarSavedAt = time.Time{}
	a.scheduleStartupSnapshotSave()
}

func (a *app) currentAccountUIDStr() string {
	if a.profile != nil && a.profile.ID != "" {
		return a.profile.ID
	}
	return a.startupCache.warmUID
}

func (a *app) loadPlaylistDiskCache(ref music.Ref) (*music.Playlist, time.Time, bool) {
	if isAggRef(ref) || ref.IsZero() {
		return nil, time.Time{}, false
	}
	path := a.playlistCachePath(ref, a.currentAccountUIDStr())
	if path == "" {
		return nil, time.Time{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil, time.Time{}, false
	}
	var ent playlistDiskEntry
	if err := json.Unmarshal(raw, &ent); err != nil || ent.Version != 1 || ent.Playlist == nil || ent.SavedAt.IsZero() {
		return nil, time.Time{}, false
	}
	if ent.UID != a.currentAccountUIDStr() {
		return nil, time.Time{}, false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return ent.Playlist, ent.SavedAt, true
}

func (a *app) savePlaylistDiskCache(ref music.Ref, pl *music.Playlist) {
	if isAggRef(ref) || ref.IsZero() || pl == nil {
		return
	}
	uid := a.currentAccountUIDStr()
	path := a.playlistCachePath(ref, uid)
	dir := a.playlistCacheDir()
	if path == "" || dir == "" {
		return
	}
	ent := playlistDiskEntry{
		Version:  1,
		SavedAt:  time.Now(),
		UID:      uid,
		Playlist: pl,
	}
	b, err := json.Marshal(ent)
	if err != nil {
		return
	}
	go func() {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return
		}
		if err := writeFileAtomic(path, b, 0o600); err != nil {
			return
		}
		prunePlaylistDiskCache(dir, playlistDiskCacheMax)
	}()
}

func prunePlaylistDiskCache(dir string, maxFiles int) {
	type cachedFile struct {
		path string
		mod  time.Time
	}
	var files []cachedFile
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return nil
		}
		files = append(files, cachedFile{path: path, mod: info.ModTime()})
		return nil
	})
	if len(files) <= maxFiles {
		return
	}
	slices.SortFunc(files, func(a, b cachedFile) int { return a.mod.Compare(b.mod) })
	for i := 0; i < len(files)-maxFiles; i++ {
		_ = os.Remove(files[i].path)
	}
}

// lxSourcesPathFor returns the sidecar file holding bulky LX JS source scripts
// alongside settingsPath so settings.json stays small and fast to read/write.
func lxSourcesPathFor(settingsPath string) string {
	if settingsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(settingsPath), lxSourcesSidecarFile)
}

var (
	lxSidecarHashMu sync.Mutex
	lxSidecarHashes = map[string]string{}
)

func lxEntriesHash(entries []lx.Entry) string {
	b, err := json.Marshal(entries)
	if err != nil {
		return ""
	}
	h := sha1.Sum(b)
	return hex.EncodeToString(h[:])
}

func loadLXSourcesFor(settingsPath string, legacySettingsRaw []byte) ([]lx.Entry, bool) {
	sidecar := lxSourcesPathFor(settingsPath)
	if sidecar == "" {
		return nil, false
	}
	if b, err := os.ReadFile(sidecar); err == nil {
		var entries []lx.Entry
		if err := json.Unmarshal(b, &entries); err == nil {
			h := sha1.Sum(b)
			lxSidecarHashMu.Lock()
			lxSidecarHashes[sidecar] = hex.EncodeToString(h[:])
			lxSidecarHashMu.Unlock()
			return entries, false
		}
	}
	if len(legacySettingsRaw) == 0 {
		return nil, false
	}
	var legacy struct {
		LXSources []lx.Entry `json:"lxSources"`
	}
	if err := json.Unmarshal(legacySettingsRaw, &legacy); err != nil || len(legacy.LXSources) == 0 {
		return nil, false
	}
	// Migrate legacy embedded lxSources into the sidecar immediately.
	if err := saveLXSourcesFor(settingsPath, legacy.LXSources); err == nil {
		return legacy.LXSources, true
	}
	return legacy.LXSources, false
}

func saveLXSourcesFor(settingsPath string, entries []lx.Entry) error {
	sidecar := lxSourcesPathFor(settingsPath)
	if sidecar == "" {
		return nil
	}
	if len(entries) == 0 {
		lxSidecarHashMu.Lock()
		prev := lxSidecarHashes[sidecar]
		delete(lxSidecarHashes, sidecar)
		lxSidecarHashMu.Unlock()
		if prev != "" {
			_ = os.Remove(sidecar)
		}
		return nil
	}
	b, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	h := sha1.Sum(b)
	hexHash := hex.EncodeToString(h[:])
	lxSidecarHashMu.Lock()
	unchanged := lxSidecarHashes[sidecar] == hexHash
	lxSidecarHashMu.Unlock()
	if unchanged {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(sidecar), 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic(sidecar, b, 0o600); err != nil {
		return err
	}
	lxSidecarHashMu.Lock()
	lxSidecarHashes[sidecar] = hexHash
	lxSidecarHashMu.Unlock()
	return nil
}
