package app

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

// Browsing many playlists keeps the ones shown last, the one showing, the
// liked songs and one loading, and lets the others go.
func TestTrimPageCachesKeepsRecentAndNeeded(t *testing.T) {
	a := newTestApp()
	a.playlistAt = map[music.Ref]time.Time{}
	a.playlists[neteaseRef(1)] = new(fixtureList(music.Playlist{ID: "1", Fixed: true})) // liked, never shown
	a.loadingPl[neteaseRef(2)] = true
	a.playlists[neteaseRef(2)] = new(fixtureList(music.Playlist{ID: "2"}))
	for id := int64(10); id < 10+maxCachedPlaylists+20; id++ {
		visit(a, route{page: pagePlaylist, ref: neteaseRef(id)})
		a.playlists[neteaseRef(id)] = new(fixtureList(music.Playlist{ID: fixtureID(id)}))
		a.playlistAt[neteaseRef(id)] = time.Now()
		time.Sleep(time.Microsecond)
	}
	// The last one shown is put in after its show: once more to trim.
	a.trimPageCaches()
	if len(a.playlists) > maxCachedPlaylists {
		t.Fatalf("kept %d playlists, want at most %d", len(a.playlists), maxCachedPlaylists)
	}
	last := int64(10 + maxCachedPlaylists + 19)
	for _, id := range []int64{1, 2, last, last - 1, last - 5} {
		if a.playlists[neteaseRef(id)] == nil {
			t.Errorf("playlist %d let go", id)
		}
	}
	if a.playlists[neteaseRef(10)] != nil || a.playlists[neteaseRef(11)] != nil {
		t.Error("the playlists shown first were kept")
	}
	for id := range a.playlistAt {
		if a.playlists[id] == nil {
			t.Errorf("when playlist %v loaded kept after it went", id)
		}
	}
	for r := range a.pageSeen {
		if r.page == pagePlaylist && a.playlists[r.ref] == nil && r != a.route {
			t.Errorf("seen time of %v kept after it went", r)
		}
	}
}

// Searches go the same way, the one showing and the one the sidebar
// goes back to staying.
func TestTrimSearchesKeepsShowing(t *testing.T) {
	a := newTestApp()
	var first route
	for i := range maxCachedSearches + 10 {
		r := route{page: pageSearch, query: string(rune('a' + i)), kind: music.SearchTracks}
		if i == 0 {
			first = r
		}
		visit(a, r)
		a.searched = r
		a.searches[r] = &searchData{}
	}
	a.trimPageCaches()
	if len(a.searches) > maxCachedSearches {
		t.Fatalf("kept %d searches", len(a.searches))
	}
	if a.searches[a.route] == nil {
		t.Error("the search showing went")
	}
	if a.searches[first] != nil {
		t.Error("the first search stayed")
	}
}

func TestHistoryBounded(t *testing.T) {
	a := newTestApp()
	for id := range int64(maxNavHistory + 30) {
		a.pushHistory(route{page: pageArtist, ref: neteaseRef(id + 1)})
	}
	if len(a.history) != maxNavHistory {
		t.Fatalf("history has %d pages, want %d", len(a.history), maxNavHistory)
	}
	if got := a.history[len(a.history)-1]; got.neteaseID() != maxNavHistory+30 {
		t.Fatalf("the last page left is %v", got)
	}
}

func TestAutoCacheBounded(t *testing.T) {
	a := newTestApp()
	a.auto.cache = map[music.Ref][2][]string{}
	a.auto.song = neteaseKey(7)
	for id := range int64(maxAutoTagCache + 1) {
		a.auto.cache[neteaseRef(id)] = [2][]string{}
	}
	a.trimAutoCache()
	if n := len(a.auto.cache); n > maxAutoTagCache*3/4 {
		t.Fatalf("kept %d songs' tags", n)
	}
	if _, ok := a.auto.cache[neteaseRef(7)]; !ok {
		t.Fatal("the playing song's tags went")
	}
}

// A cover put in again counts once, and trim keeps those asked for last.
func TestArtCacheReaddAndTrim(t *testing.T) {
	c := newArtCache(func(func()) {})
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	c.add("x", &artwork{size: 100, used: now})
	c.add("x", &artwork{size: 100, used: now})
	if c.size != 100 {
		t.Fatalf("size %d after the same cover twice, want 100", c.size)
	}
	for i := range 10 {
		c.add(string(rune('a'+i)), &artwork{size: 100, used: now.Add(time.Duration(i+1) * time.Second)})
	}
	c.trim(300)
	if c.size > 300 {
		t.Fatalf("size %d after trim to 300", c.size)
	}
	for _, k := range []string{"h", "i", "j"} {
		if c.art[k] == nil {
			t.Errorf("cover %s asked for last went", k)
		}
	}
	if c.art["x"] != nil {
		t.Error("the cover asked for first stayed")
	}
}

// A release asked for when nothing much would go, or soon after the last,
// is let be; one for a view gone always runs.
func TestReleaseWorth(t *testing.T) {
	prevLow := releaseLow
	releaseLow = 0
	t.Cleanup(func() { releaseLow = prevLow })
	a := newTestApp()
	a.releaseAfter(pageDelay, 1<<62)
	a.releaseDue()
	if a.mem.count != 0 || a.mem.pending {
		t.Fatalf("a release worth nothing ran: count %d pending %v", a.mem.count, a.mem.pending)
	}
	// A blur's release, then a view going before it runs: it runs.
	a.releaseAfter(blurDelay, 1<<62)
	a.releaseSoon()
	if a.mem.worth != 0 {
		t.Fatalf("worth %d after releaseSoon, want 0", a.mem.worth)
	}
	a.releaseDue()
	if a.mem.count != 1 {
		t.Fatalf("count %d, want 1", a.mem.count)
	}
	// Soon after: a page change's is let be, however much would go.
	a.releaseAfter(pageDelay, 1)
	a.releaseDue()
	if a.mem.count != 1 {
		t.Fatal("a page change's release ran within eventGap of the last")
	}
	// Now Playing moving holds it until it stops.
	a.mem.last = time.Time{}
	a.npK = 0.5
	a.releaseSoon()
	a.releaseDue()
	if a.mem.count != 1 || !a.mem.pending {
		t.Fatal("released while Now Playing moved")
	}
	a.npK = 0
	a.releaseDue()
	if a.mem.count != 2 {
		t.Fatal("not released once Now Playing stopped")
	}
}

func TestQuietCheckWaitsGap(t *testing.T) {
	a := newTestApp()
	a.mem.last = time.Now()
	a.quietCheck()
	if a.mem.count != 0 {
		t.Fatal("quietCheck ran within quietGap")
	}
}

// Deep tray/minimize release clears cached sweep layouts and furigana rubies,
// arms a working-set trim, and cancels that trim when the window returns.
func TestReleaseHiddenClearsSweepAndTracksTrim(t *testing.T) {
	a := newTestApp()
	a.sweepLaid[0] = &sweepLayout{}
	a.furiganaCache = map[sweepKey][]furiganaRuby{{text: "東京"}: {}}
	a.mem.setBackgrounded(true)

	a.releaseHidden(true)
	if a.sweepLaid[0] != nil {
		t.Fatal("expected sweepLaid cleared on deep hide release")
	}
	if len(a.furiganaCache) != 0 {
		t.Fatal("expected furiganaCache cleared on deep hide release")
	}
	if !a.mem.trimDue {
		t.Fatal("expected trimDue set on deep hide release")
	}
	a.cancelMinimizeDeepRelease()
	if a.mem.trimDue {
		t.Fatal("expected trimDue cleared when window is restored")
	}
}

// sweepLaid must fit a full viewport/song of annotated lyric lines without thrashing.
func TestSweepLaidCapacityCoversLyricsPage(t *testing.T) {
	if len((&app{}).sweepLaid) < 44 {
		t.Fatalf("sweepLaid capacity %d too small for annotated lyric pages", len((&app{}).sweepLaid))
	}
}

func TestDefaultMemoryLimitLeavesHeadroomForActivePlayback(t *testing.T) {
	if defaultMemoryLimit < 320<<20 {
		t.Fatalf("defaultMemoryLimit=%d MiB too low for active playback/analysis; want >= 320 MiB", defaultMemoryLimit>>20)
	}
}

// Hidden to the tray, the covers beyond hiddenArtLimit go, those asked for
// last staying.
func TestReleaseHiddenTrimsArt(t *testing.T) {
	a := newTestApp()
	now := time.Now()
	for i := range 40 {
		a.art.add(string(rune('A'+i)), &artwork{size: 1 << 20, used: now.Add(time.Duration(i) * time.Second)})
	}
	before := a.art.size
	a.releaseHidden(false)
	if a.art.size != before {
		t.Fatalf("minimized: covers %d MB, want %d as before", a.art.size>>20, before>>20)
	}
	a.releaseHidden(true)
	if a.art.size > hiddenArtLimit {
		t.Fatalf("hidden: covers %d MB, want at most %d", a.art.size>>20, hiddenArtLimit>>20)
	}
	if a.art.art[string(rune('A'+39))] == nil {
		t.Fatal("the cover asked for last went")
	}
	if !a.mem.pending || a.mem.worth != 0 {
		t.Fatal("hiding asked for no release")
	}
	for i := range 24 {
		a.art.add(fmt.Sprint("late", i), &artwork{size: 1 << 20, used: now.Add(time.Hour)})
		if a.art.size > hiddenArtLimit {
			t.Fatal("late covers grew past the tray budget")
		}
	}
	a.art.setHidden(false)
	for i := range 12 {
		a.art.add(fmt.Sprint("visible", i), &artwork{size: 1 << 20, used: now.Add(2 * time.Hour)})
	}
	if a.art.size <= hiddenArtLimit || a.art.size > artLimit {
		t.Fatalf("shown: covers %d MB", a.art.size>>20)
	}
}

// Covers let go of used to stay in gone until the cache went over its
// limit again, which browsing for hours never did.
func TestArtCacheSweepsGone(t *testing.T) {
	now := time.Unix(1000, 0)
	c := newArtCache(func(func()) {})
	c.now = func() time.Time { return now }
	c.limit = 0 // every cover put in pushes the last one out
	for i := range 64 {
		c.add(fmt.Sprint(i), &artwork{size: 1, used: now})
	}
	runtime.GC()
	runtime.GC()
	c.sweepGone()
	if n := len(c.gone); n != 0 {
		t.Fatalf("%d covers let go of kept after the sweep", n)
	}
	// And add sweeps by itself, now and then.
	c2 := newArtCache(func(func()) {})
	c2.now = func() time.Time { return now }
	c2.limit = 0
	for i := range 31 {
		c2.add(fmt.Sprint(i), &artwork{size: 1, used: now})
	}
	runtime.GC()
	runtime.GC()
	c2.add("sweep", &artwork{size: 1, used: now}) // the 32nd: sweeps first
	if n := len(c2.gone); n > 1 {
		t.Fatalf("%d covers let go of kept, want the sweep to have dropped them", n)
	}
}

// A page left kept its songs alive through shownTracks, which shares the
// list the page cache holds.
func TestPageChangeDropsShownTracks(t *testing.T) {
	a := newTestApp()
	a.shownTracks = []music.Track{namedSong(1, "song")}
	a.open(route{page: pageRecent})
	if a.shownTracks != nil {
		t.Fatal("the page left kept its songs")
	}
}

// visit shows r as show does, without loading what it shows.
func visit(a *app, r route) {
	a.route = r
	a.seePage(r)
	a.trimPageCaches()
	time.Sleep(time.Microsecond)
}

func TestStartupGraceSkipsForegroundRelease(t *testing.T) {
	prevLow, prevWS, prevTrim := releaseLow, processWorkingSet, trimWorkingSetFn
	releaseLow = 0
	var trimmed int
	processWorkingSet = func() uint64 { return 240 << 20 }
	trimWorkingSetFn = func(uint64) bool { trimmed++; return true }
	t.Cleanup(func() {
		releaseLow, processWorkingSet, trimWorkingSetFn = prevLow, prevWS, prevTrim
	})

	a := newTestApp()
	a.startupCache.bootStart = time.Now()
	a.releaseSoon()
	a.releaseDue()
	a.freeOSMemory()
	a.quietCheck()
	a.trimHigh()
	if a.mem.count != 0 || trimmed != 0 {
		t.Fatalf("expected foreground releases skipped during startupGrace, got count=%d trimmed=%d", a.mem.count, trimmed)
	}

	// Past startupGrace, foreground trimHigh and freeOSMemory operate normally.
	a.startupCache.bootStart = time.Now().Add(-startupGrace - time.Second)
	a.trimHigh()
	if trimmed != 1 {
		t.Fatalf("expected trimHigh to run after startupGrace, got trimmed=%d", trimmed)
	}
	a.freeOSMemory()
	if a.mem.count != 1 {
		t.Fatalf("expected freeOSMemory to run after startupGrace, got count=%d", a.mem.count)
	}
}

func TestTrimHighTwoStepGentleWorkingSetAndVideoBackdropSkip(t *testing.T) {
	prevLow, prevWS, prevTrim := releaseLow, processWorkingSet, trimWorkingSetFn
	releaseLow = 0
	var fakeWS uint64
	var targets []uint64
	processWorkingSet = func() uint64 { return fakeWS }
	trimWorkingSetFn = func(max uint64) bool {
		targets = append(targets, max)
		return true
	}
	t.Cleanup(func() {
		releaseLow, processWorkingSet, trimWorkingSetFn = prevLow, prevWS, prevTrim
	})

	a := newTestApp()
	// Below gentleWSHigh (105 MiB): no trim.
	fakeWS = 90 << 20
	a.trimHigh()
	if len(targets) != 0 {
		t.Fatalf("expected no trim below gentleWSHigh, got %v", targets)
	}

	// Above gentleWSStepHigh (200 MiB): step down to 150 MiB first.
	fakeWS = 240 << 20
	a.trimHigh()
	if len(targets) != 1 || targets[0] != gentleWSStepTarget {
		t.Fatalf("expected step target %d, got %v", gentleWSStepTarget, targets)
	}

	// Throttled by trimGap on immediate repeat call.
	a.trimHigh()
	if len(targets) != 1 {
		t.Fatalf("expected trimGap throttle, got %v", targets)
	}

	// Reset throttle; between 105 MiB and 200 MiB: trim to 76 MiB.
	a.mem.lastTrim = time.Time{}
	fakeWS = 130 << 20
	a.trimHigh()
	if len(targets) != 2 || targets[1] != gentleWSTarget {
		t.Fatalf("expected target %d, got %v", gentleWSTarget, targets)
	}

	// Active video plugin backdrop skips foreground working-set trim.
	a.mem.lastTrim = time.Time{}
	m := newPluginBackdropManager(nil)
	m.entries = []*pluginBackdropEntry{{mgr: m, effectiveKind: "video"}}
	a.pluginBackdrops = m
	a.trimHigh()
	if len(targets) != 2 {
		t.Fatalf("expected trimHigh skipped with active video backdrop, got %v", targets)
	}
}

func TestFreeOSMemoryRespectsReleaseLowWhenForegroundButAllowsBackgrounded(t *testing.T) {
	prevLow, prevWS := releaseLow, processWorkingSet
	releaseLow = 60 << 20
	processWorkingSet = func() uint64 { return 40 << 20 }
	t.Cleanup(func() {
		releaseLow, processWorkingSet = prevLow, prevWS
	})

	a := newTestApp()
	a.freeOSMemory()
	if a.mem.count != 0 {
		t.Fatalf("expected foreground freeOSMemory skipped below releaseLow, got count=%d", a.mem.count)
	}
	a.mem.setBackgrounded(true)
	a.freeOSMemory()
	if a.mem.count != 1 {
		t.Fatalf("expected backgrounded freeOSMemory allowed below releaseLow, got count=%d", a.mem.count)
	}
}

func TestArtLimitIs8MiB(t *testing.T) {
	if artLimit != 8<<20 {
		t.Fatalf("artLimit=%d, want %d", artLimit, 8<<20)
	}
	if hiddenArtLimit != 2<<20 {
		t.Fatalf("hiddenArtLimit=%d, want %d", hiddenArtLimit, 2<<20)
	}
}
