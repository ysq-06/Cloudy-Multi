package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/music"
)

func TestStartupSnapshotRoundTripAndAccountIsolation(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = settingsPath
	a.featured = []music.Playlist{{ID: "1", Name: "精选歌单"}}
	a.charts = []music.Playlist{{ID: "2", Name: "热歌榜"}}
	a.daily = []music.Track{{Source: music.NetEase, ID: "100", Name: "每日一曲"}}
	a.style.songs = music.StyleSongs{Tracks: []music.Track{{Source: music.NetEase, ID: "101", Name: "风格曲"}}}
	a.style.loaded = true
	a.radar.lists = map[string]music.Playlist{"3136952023": {ID: "3136952023", Name: "私人雷达"}}
	a.startupCache.calendarSavedAt = time.Now()
	a.profile = &music.Account{ID: "u1", Name: "测试用户"}
	a.mine = []music.Playlist{{ID: "10", Name: "我的歌单"}}
	a.saved = []music.Playlist{{ID: "20", Name: "收藏歌单"}}

	a.saveStartupSnapshotNow()

	// Reload into a fresh app instance.
	b := newTestApp()
	b.settings = defaultSettings()
	b.settings.path = settingsPath
	b.loadStartupSnapshot()
	if !b.startupCache.warmHome || len(b.featured) != 1 || b.featured[0].Name != "精选歌单" {
		t.Fatalf("expected warm home snapshot, got warm=%v featured=%+v", b.startupCache.warmHome, b.featured)
	}
	if !b.isCalendarFresh() || !b.style.loaded || len(b.radar.lists) != 1 {
		t.Fatalf("expected fresh calendar snapshot with style & radar, fresh=%v style=%v radar=%d", b.isCalendarFresh(), b.style.loaded, len(b.radar.lists))
	}
	if !b.startupCache.warmMine || b.startupCache.warmUID != "u1" || len(b.mine) != 1 {
		t.Fatalf("expected warm mine snapshot for u1, got warm=%v uid=%q mine=%+v", b.startupCache.warmMine, b.startupCache.warmUID, b.mine)
	}

	// Saving while profile is still nil during boot() must NOT wipe cached mine/saved.
	b.saveStartupSnapshotNow()
	bCheck := newTestApp()
	bCheck.settings = defaultSettings()
	bCheck.settings.path = settingsPath
	bCheck.loadStartupSnapshot()
	if len(bCheck.mine) != 1 || bCheck.startupCache.warmUID != "u1" {
		t.Fatalf("expected warm account playlists preserved while profile==nil, got mine=%d uid=%q", len(bCheck.mine), bCheck.startupCache.warmUID)
	}

	// Verify loadHomeStartup only reloads recommended playlists when calendar is fresh.
	oldFull := fetchHome
	oldOnly := fetchHomePlaylistsOnly
	defer func() {
		fetchHome = oldFull
		fetchHomePlaylistsOnly = oldOnly
	}()
	fullCalled, onlyCalled := make(chan bool, 1), make(chan bool, 1)
	fetchHome = func(bool) homeReply {
		fullCalled <- true
		return homeReply{featured: []music.Playlist{{ID: "f2", Name: "全量刷新"}}}
	}
	fetchHomePlaylistsOnly = func(bool) homeReply {
		onlyCalled <- true
		return homeReply{featured: []music.Playlist{{ID: "f1", Name: "仅刷新推荐"}}}
	}
	b.loadHomeStartup()
	select {
	case <-onlyCalled:
	case <-fullCalled:
		t.Fatal("expected fetchHomePlaylistsOnly when calendar is fresh, got full fetchHome")
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for loadHomeStartup")
	}

	// Stale calendar (before Beijing 06:00 rollover) must trigger full fetchHome.
	b.startupCache.calendarSavedAt = time.Now().Add(-24 * time.Hour)
	if b.isCalendarFresh() {
		t.Fatal("expected 24h-old calendar to be stale")
	}
	b.loadHomeStartup()
	select {
	case <-fullCalled:
	case <-onlyCalled:
		t.Fatal("expected full fetchHome when calendar is stale")
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stale loadHomeStartup")
	}

	// Corrupt snapshot must fail gracefully.
	if err := os.WriteFile(b.startupSnapshotPath(), []byte("{broken json"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newTestApp()
	c.settings = defaultSettings()
	c.settings.path = settingsPath
	c.loadStartupSnapshot()
	if c.startupCache.warmHome || c.startupCache.warmMine {
		t.Fatal("expected corrupt snapshot to be ignored")
	}

	// Expired snapshot must be ignored.
	expired := startupSnapshot{
		Version:  startupSnapshotVersion,
		SavedAt:  time.Now().Add(-startupSnapshotTTL - time.Hour),
		Featured: []music.Playlist{{ID: "old", Name: "过期"}},
	}
	raw, _ := json.Marshal(expired)
	if err := os.WriteFile(c.startupSnapshotPath(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	d := newTestApp()
	d.settings = defaultSettings()
	d.settings.path = settingsPath
	d.loadStartupSnapshot()
	if len(d.featured) != 0 {
		t.Fatalf("expected expired snapshot ignored, got %+v", d.featured)
	}
}

func TestPlaylistDiskCacheIsolationAndLRUPrune(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = settingsPath
	a.profile = &music.Account{ID: "userA", Name: "A"}

	ref := music.Ref{Source: music.NetEase, ID: "999"}
	pl := &music.Playlist{ID: "999", Name: "缓存测试歌单", Tracks: []music.Track{{Source: music.NetEase, ID: "1", Name: "Song"}}}
	a.savePlaylistDiskCache(ref, pl)

	deadline := time.Now().Add(2 * time.Second)
	var got *music.Playlist
	var ok bool
	for time.Now().Before(deadline) {
		got, _, ok = a.loadPlaylistDiskCache(ref)
		if ok {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !ok || got == nil || got.Name != "缓存测试歌单" || len(got.Tracks) != 1 {
		t.Fatalf("expected cached playlist, ok=%v got=%+v", ok, got)
	}

	// Different account must not read userA's cached playlist file.
	a.profile = &music.Account{ID: "userB", Name: "B"}
	if other, _, found := a.loadPlaylistDiskCache(ref); found || other != nil {
		t.Fatalf("expected account-isolated playlist cache miss, got %+v", other)
	}

	// Verify LRU pruning keeps only playlistDiskCacheMax newest JSON files.
	cacheDir := a.playlistCacheDir()
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i := range playlistDiskCacheMax + 4 {
		p := filepath.Join(cacheDir, fmt.Sprintf("p%02d.json", i))
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := base.Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, ts, ts)
	}
	prunePlaylistDiskCache(cacheDir, playlistDiskCacheMax)
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != playlistDiskCacheMax {
		t.Fatalf("expected %d files after LRU prune, got %d", playlistDiskCacheMax, len(entries))
	}
}

func TestLXSourcesSplitFromSettingsJSON(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	bigScript := "// mock lx script\n" + strings.Repeat("var x = 1;\n", 4000)

	legacy := map[string]any{
		"volume": 0.42,
		"lxSources": []lx.Entry{{
			ID:      "lx-1",
			Name:    "大脚本音源",
			Script:  bigScript,
			Enabled: true,
		}},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	loaded := loadSettingsFrom(settingsPath)
	if len(loaded.LXSources) != 1 || loaded.LXSources[0].Name != "大脚本音源" || loaded.LXSources[0].Script != bigScript {
		t.Fatalf("expected migrated lxSources intact, got len=%d", len(loaded.LXSources))
	}
	sidecar := lxSourcesPathFor(settingsPath)
	if _, err := os.Stat(sidecar); err != nil {
		t.Fatalf("expected lx-sources.json created: %v", err)
	}

	// Explicit save must keep settings.json slim (no embedded lxSources).
	loaded.path = settingsPath
	loaded.Volume = 0.55
	if err := loaded.save(); err != nil {
		t.Fatal(err)
	}
	slimRaw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(slimRaw), "lxSources") || len(slimRaw) > 8192 {
		t.Fatalf("expected slim settings.json without lxSources, got %d bytes", len(slimRaw))
	}

	reloaded := loadSettingsFrom(settingsPath)
	if reloaded.Volume != 0.55 || len(reloaded.LXSources) != 1 || reloaded.LXSources[0].Script != bigScript {
		t.Fatalf("reloaded settings/sidecar mismatch: vol=%v lxLen=%d", reloaded.Volume, len(reloaded.LXSources))
	}
}
