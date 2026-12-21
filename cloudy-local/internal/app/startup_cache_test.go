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
	a.qqDaily = []music.Track{{Source: "qq", ID: "q1", Name: "QQ 每日一曲"}}
	a.style.songs = music.StyleSongs{Tracks: []music.Track{{Source: music.NetEase, ID: "101", Name: "风格曲"}}}
	a.style.loaded = true
	a.radar.lists = map[string]music.Playlist{"3136952023": {ID: "3136952023", Name: "私人雷达"}}
	a.startupCache.neteaseCalendarSavedAt = time.Now()
	a.startupCache.qqCalendarSavedAt = time.Now()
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
	if !b.isNetEaseCalendarFresh() || !b.isQQCalendarFresh() || !b.isCalendarFresh() || !b.style.loaded || len(b.radar.lists) != 1 {
		t.Fatalf("expected fresh calendar snapshot with style & radar, ne=%v qq=%v fresh=%v style=%v radar=%d", b.isNetEaseCalendarFresh(), b.isQQCalendarFresh(), b.isCalendarFresh(), b.style.loaded, len(b.radar.lists))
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

	// QQ-only fresh calendar must NOT make NetEase calendar look fresh.
	qqOnly := newTestApp()
	qqOnly.qqDaily = []music.Track{{Source: "qq", ID: "q1", Name: "QQ 日推"}}
	qqOnly.startupCache.qqCalendarSavedAt = time.Now()
	if qqOnly.isNetEaseCalendarFresh() || qqOnly.isCalendarFresh() || !qqOnly.isQQCalendarFresh() {
		t.Fatalf("expected QQ-only calendar not to mark NetEase fresh: ne=%v qq=%v all=%v", qqOnly.isNetEaseCalendarFresh(), qqOnly.isQQCalendarFresh(), qqOnly.isCalendarFresh())
	}

	// Verify loadHomeStartup only reloads recommended playlists when both calendars are fresh.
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

	// Stale calendars (before Beijing 06:00 rollover) must trigger full fetchHome.
	b.startupCache.neteaseCalendarSavedAt = time.Now().Add(-24 * time.Hour)
	b.startupCache.qqCalendarSavedAt = time.Now().Add(-24 * time.Hour)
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

func TestPlaylistDiskCacheStaleWhileRevalidate(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = settingsPath
	a.profile = &music.Account{ID: "u-swr", Name: "SWR"}
	a.playlists = map[music.Ref]*music.Playlist{}
	a.loadingPl = map[music.Ref]bool{}
	a.plErr = map[music.Ref]string{}

	ref := music.Ref{Source: music.NetEase, ID: "777"}
	cached := &music.Playlist{ID: "777", Name: "旧缓存歌单", Tracks: []music.Track{{Source: music.NetEase, ID: "1", Name: "Old"}}}
	a.savePlaylistDiskCache(ref, cached)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, ok := a.loadPlaylistDiskCache(ref); ok {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	oldFetch := fetchPlaylist
	defer func() { fetchPlaylist = oldFetch }()
	fetched := make(chan music.Ref, 1)
	fetchPlaylist = func(r music.Ref) (*music.Playlist, error) {
		fetched <- r
		return &music.Playlist{ID: "777", Name: "新歌单"}, nil
	}

	a.askPlaylist(ref)
	if a.playlists[ref] == nil || a.playlists[ref].Name != "旧缓存歌单" {
		t.Fatalf("expected cached playlist hydrated immediately, got %+v", a.playlists[ref])
	}
	select {
	case r := <-fetched:
		if r != ref {
			t.Fatalf("unexpected ref fetched: %+v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected askPlaylist to still revalidate cached playlist in background")
	}
}

func TestInitV12PluginsMountsLXSync(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.LXSourceEnabled = true
	a.settings.LXSources = []lx.Entry{{
		ID:        "lx-sync-test",
		Name:      "同步测试源",
		BaseURL:   "https://example.invalid",
		Platforms: []string{lx.SourceNetease},
		Enabled:   true,
	}}
	t.Cleanup(func() {
		for _, id := range a.v12UI.mountedLXIDs {
			sources.Remove(id)
		}
		a.stopV12Plugins()
	})
	a.initV12Plugins()
	if len(a.v12UI.mountedLXIDs) != 1 || a.v12UI.mountedLXIDs[0] != "lx.lx-sync-test" {
		t.Fatalf("expected LX source mounted synchronously, got %v", a.v12UI.mountedLXIDs)
	}
	if _, err := sources.Of(music.Ref{Source: "lx.lx-sync-test"}); err != nil {
		t.Fatalf("expected lx.lx-sync-test present in sources immediately: %v", err)
	}
}

func TestPostBuffersWhileBooting(t *testing.T) {
	a := newTestApp()
	postMu.Lock()
	a.booting = true
	postMu.Unlock()

	ran := false
	a.post(func() { ran = true })
	if ran {
		t.Fatal("callback must wait until window is assigned")
	}
	postMu.Lock()
	got := len(a.pendingPost)
	postMu.Unlock()
	if got != 1 {
		t.Fatalf("expected 1 queued startup callback, got %d", got)
	}

	// Simulate non-booting test mode: drops cleanly without accumulating.
	postMu.Lock()
	a.booting = false
	a.pendingPost = nil
	postMu.Unlock()
	a.post(func() { ran = true })
	if ran || len(a.pendingPost) != 0 {
		t.Fatal("outside booting mode, nil-window post should drop callback")
	}
}

func TestHomeAnsweredPreservesCacheOnEmptyPartialReply(t *testing.T) {
	a := newTestApp()
	a.featured = []music.Playlist{{ID: "f1", Name: "缓存精选"}}
	a.charts = []music.Playlist{{ID: "c1", Name: "缓存榜单"}}
	a.daily = []music.Track{{Source: music.NetEase, ID: "d1", Name: "缓存日推"}}
	a.qqRecPlaylists = []music.Playlist{{ID: "q1", Name: "QQ旧推荐"}}
	a.homeGen = 1

	// NetEase timed out (empty) while QQ returned fresh playlists.
	a.homeAnsweredWith(1, time.Now(), homeReply{
		qqRec: []music.Playlist{{ID: "q2", Name: "QQ新推荐"}},
	}, false, true)

	if len(a.featured) != 1 || a.featured[0].ID != "f1" {
		t.Fatalf("expected cached featured preserved, got %+v", a.featured)
	}
	if len(a.charts) != 1 || a.charts[0].ID != "c1" {
		t.Fatalf("expected cached charts preserved, got %+v", a.charts)
	}
	if len(a.daily) != 1 || a.daily[0].ID != "d1" {
		t.Fatalf("expected cached daily preserved, got %+v", a.daily)
	}
	if len(a.qqRecPlaylists) != 1 || a.qqRecPlaylists[0].ID != "q2" {
		t.Fatalf("expected fresh qqRec applied, got %+v", a.qqRecPlaylists)
	}
}
