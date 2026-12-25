package app

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/wordlyrics"
)

const (
	lyricCacheVersion = 3
	lyricCacheTTL     = 7 * 24 * time.Hour
	lyricCacheMemMax  = 64
	lyricCacheDiskMax = 300
	lyricCacheDirName = "lyrics-cache"
)

type lyricCacheEntry struct {
	Version int           `json:"version"`
	SavedAt time.Time     `json:"savedAt"`
	Source  string        `json:"source,omitempty"`
	Lines   []lyrics.Line `json:"lines"`
}

type lyricMemEntry struct {
	lines  []lyrics.Line
	source string
	saved  time.Time
	usedAt time.Time
}

type lyricCache struct {
	mu  sync.Mutex
	dir string
	mem map[string]lyricMemEntry
	now func() time.Time
}

func newLyricCache(dir string) *lyricCache {
	return &lyricCache{
		dir: dir,
		mem: make(map[string]lyricMemEntry, 16),
		now: time.Now,
	}
}

func (c *lyricCache) setDir(dir string) {
	c.mu.Lock()
	c.dir = dir
	c.mu.Unlock()
}

func lyricTrackHash(ref music.Ref) string {
	id := strings.TrimSpace(ref.ID)
	if ref.Source == "qq" {
		id = wordlyrics.CleanQQMid(id)
	}
	sum := sha1.Sum([]byte(ref.Source + ":" + id))
	return hex.EncodeToString(sum[:])[:16]
}

func lyricCacheKey(ref music.Ref, prio wordlyrics.Priority, more, autoBi bool) string {
	optRaw := string(prio)
	if more {
		optRaw += "|m1"
	} else {
		optRaw += "|m0"
	}
	if autoBi {
		optRaw += "|b1"
	} else {
		optRaw += "|b0"
	}
	optSum := sha1.Sum([]byte(optRaw))
	return lyricTrackHash(ref) + "-" + hex.EncodeToString(optSum[:])[:8]
}

func cloneLyricLines(lines []lyrics.Line) []lyrics.Line {
	if len(lines) == 0 {
		return nil
	}
	out := make([]lyrics.Line, len(lines))
	for i := range lines {
		out[i] = lines[i]
		if len(lines[i].Words) > 0 {
			out[i].Words = slices.Clone(lines[i].Words)
		}
	}
	return out
}

func (c *lyricCache) get(key string) ([]lyrics.Line, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	now := c.now()
	c.mu.Lock()
	if ent, ok := c.mem[key]; ok {
		if !ent.saved.IsZero() && now.Sub(ent.saved) <= lyricCacheTTL && len(ent.lines) > 0 {
			ent.usedAt = now
			c.mem[key] = ent
			out := cloneLyricLines(ent.lines)
			c.mu.Unlock()
			return out, true
		}
		delete(c.mem, key)
	}
	dir := c.dir
	c.mu.Unlock()

	if dir == "" {
		return nil, false
	}
	path := filepath.Join(dir, key+".json")
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	var ent lyricCacheEntry
	if err := json.Unmarshal(raw, &ent); err != nil || ent.Version != lyricCacheVersion || ent.SavedAt.IsZero() || len(ent.Lines) == 0 {
		_ = os.Remove(path)
		return nil, false
	}
	if now.Sub(ent.SavedAt) > lyricCacheTTL {
		_ = os.Remove(path)
		return nil, false
	}
	c.putMem(key, ent.Source, ent.Lines, ent.SavedAt, now)
	return cloneLyricLines(ent.Lines), true
}

func (c *lyricCache) putMem(key, source string, lines []lyrics.Line, saved, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.mem) >= lyricCacheMemMax {
		if _, exists := c.mem[key]; !exists {
			var oldestKey string
			var oldestAt time.Time
			for k, v := range c.mem {
				if oldestKey == "" || v.usedAt.Before(oldestAt) {
					oldestKey, oldestAt = k, v.usedAt
				}
			}
			if oldestKey != "" {
				delete(c.mem, oldestKey)
			}
		}
	}
	c.mem[key] = lyricMemEntry{
		lines:  cloneLyricLines(lines),
		source: source,
		saved:  saved,
		usedAt: now,
	}
}

func (c *lyricCache) put(key, source string, lines []lyrics.Line) {
	if c == nil || key == "" || len(lines) == 0 || lyrics.IsPlain(lines) {
		return
	}
	now := c.now()
	c.putMem(key, source, lines, now, now)

	c.mu.Lock()
	dir := c.dir
	c.mu.Unlock()
	if dir == "" {
		return
	}
	b, err := json.Marshal(lyricCacheEntry{
		Version: lyricCacheVersion,
		SavedAt: now,
		Source:  source,
		Lines:   lines,
	})
	if err != nil {
		return
	}
	path := filepath.Join(dir, key+".json")
	go func() {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return
		}
		if err := writeFileAtomic(path, b, 0o600); err != nil {
			return
		}
		pruneLyricCacheDir(dir)
	}()
}

func (c *lyricCache) invalidateTrack(ref music.Ref) {
	if c == nil || ref.IsZero() {
		return
	}
	prefix := lyricTrackHash(ref) + "-"
	c.mu.Lock()
	for k := range c.mem {
		if strings.HasPrefix(k, prefix) {
			delete(c.mem, k)
		}
	}
	dir := c.dir
	c.mu.Unlock()
	if dir == "" {
		return
	}
	matches, err := filepath.Glob(filepath.Join(dir, prefix+"*.json"))
	if err != nil {
		return
	}
	for _, p := range matches {
		_ = os.Remove(p)
	}
}

func pruneLyricCacheDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= lyricCacheDiskMax+20 {
		return
	}
	type fileInfo struct {
		path string
		mod  time.Time
	}
	files := make([]fileInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, fileInfo{
			path: filepath.Join(dir, e.Name()),
			mod:  info.ModTime(),
		})
	}
	if len(files) <= lyricCacheDiskMax+20 {
		return
	}
	slices.SortFunc(files, func(a, b fileInfo) int {
		return a.mod.Compare(b.mod)
	})
	drop := len(files) - lyricCacheDiskMax
	for i := range drop {
		_ = os.Remove(files[i].path)
	}
}

func (a *app) ensureLyricCache() *lyricCache {
	if a.lyricCache == nil {
		dir := ""
		if base := a.startupCacheDir(); base != "" {
			dir = filepath.Join(base, lyricCacheDirName)
		}
		a.lyricCache = newLyricCache(dir)
	} else if base := a.startupCacheDir(); base != "" {
		a.lyricCache.setDir(filepath.Join(base, lyricCacheDirName))
	}
	return a.lyricCache
}

func (a *app) currentLyricCacheKey(t music.Track) string {
	ref := t.Ref()
	if ref.IsZero() {
		return ""
	}
	more := moreWordsOn.Load()
	autoBi := lyricAutoBilingualOn.Load()
	prio := currentLyricPriority()
	if (!more && !autoBi) || prio == wordlyrics.PrioritySourceOnly {
		return ""
	}
	return lyricCacheKey(ref, prio, more, autoBi)
}

func (a *app) cachedLyrics(t music.Track) []lyrics.Line {
	if a == nil || a.lyricCache == nil {
		return nil
	}
	key := a.currentLyricCacheKey(t)
	if key == "" {
		return nil
	}
	lines, ok := a.lyricCache.get(key)
	if !ok {
		return nil
	}
	return lines
}

func (a *app) saveCachedLyrics(t music.Track, lines []lyrics.Line, source string) {
	if a == nil || len(lines) == 0 || lyrics.IsPlain(lines) {
		return
	}
	key := a.currentLyricCacheKey(t)
	if key == "" {
		return
	}
	a.ensureLyricCache().put(key, source, lines)
}

func (a *app) invalidateCachedLyrics(t music.Track) {
	if a == nil || a.lyricCache == nil {
		return
	}
	a.lyricCache.invalidateTrack(t.Ref())
}
