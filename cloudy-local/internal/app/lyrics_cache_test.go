package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/wordlyrics"
)

func TestLyricCacheRoundTripIsolationExpiryAndInvalidate(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	c := newLyricCache(dir)
	c.now = func() time.Time { return now }

	rawQQ := music.Ref{Source: "qq", ID: "000GFGA02Syvxk|003wgGRZ2YyY3q"}
	cleanQQ := music.Ref{Source: "qq", ID: "000GFGA02Syvxk"}
	lines := []lyrics.Line{
		{At: time.Second, End: 4 * time.Second, Text: "だから僕は", Translation: "所以我", Timed: true, Words: []lyrics.Word{{Text: "だから", Start: time.Second, End: 2 * time.Second}}},
	}

	keyBW := lyricCacheKey(rawQQ, wordlyrics.PriorityBilingualWord, true, true)
	keyClean := lyricCacheKey(cleanQQ, wordlyrics.PriorityBilingualWord, true, true)
	keyWord := lyricCacheKey(cleanQQ, wordlyrics.PriorityWord, true, false)
	if keyBW != keyClean {
		t.Fatalf("composite QQ ID should share cache key with clean mid: %q vs %q", keyBW, keyClean)
	}
	if keyBW == keyWord {
		t.Fatalf("distinct priority options should produce distinct cache keys: %q", keyBW)
	}

	c.put(keyBW, "AMLL-QQ", lines)
	c.put(keyWord, "酷狗", lines)
	// Wait briefly for async atomic disk write.
	diskPath := filepath.Join(dir, keyBW+".json")
	for range 50 {
		if _, err := os.Stat(diskPath); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected disk cache file written: %v", err)
	}

	// Fresh cache instance loads back from disk.
	c2 := newLyricCache(dir)
	c2.now = func() time.Time { return now }
	got, ok := c2.get(keyClean)
	if !ok || len(got) != 1 || got[0].Translation != "所以我" || !got[0].Timed || len(got[0].Words) != 1 {
		t.Fatalf("disk round-trip mismatch: ok=%v lines=%+v", ok, got)
	}

	// Mutating returned slice must not corrupt cache entry.
	got[0].Text = "mutated"
	got2, _ := c2.get(keyClean)
	if got2[0].Text != "だから僕は" {
		t.Fatalf("cache entry mutated by caller: %+v", got2)
	}

	// Invalidating track removes all priority variants from memory and disk.
	c2.invalidateTrack(rawQQ)
	if _, ok := c2.get(keyBW); ok {
		t.Fatal("expected keyBW invalidated")
	}
	if _, ok := c2.get(keyWord); ok {
		t.Fatal("expected keyWord invalidated")
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, lyricTrackHash(cleanQQ)+"-*.json")); len(matches) != 0 {
		t.Fatalf("expected disk files removed on invalidate, got %v", matches)
	}

	// TTL expiry removes stale entries.
	c.put(keyBW, "AMLL-QQ", lines)
	for range 50 {
		if _, err := os.Stat(diskPath); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	now = now.Add(lyricCacheTTL + time.Second)
	if _, ok := c.get(keyBW); ok {
		t.Fatal("expected expired entry evicted")
	}

	// Older cache versions (v1/v2) are ignored and must be re-fetched.
	oldFile := filepath.Join(dir, lyricCacheKey(cleanQQ, wordlyrics.PriorityBilingualWord, true, false)+".json")
	if err := os.WriteFile(oldFile, []byte(`{"version":2,"savedAt":"2026-12-25T12:00:00Z","source":"legacy","lines":[{"Text":"old"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c3 := newLyricCache(dir)
	c3.now = func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) }
	if _, ok := c3.get(lyricCacheKey(cleanQQ, wordlyrics.PriorityBilingualWord, true, false)); ok {
		t.Fatal("expected v2 cache entry ignored after version bump")
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("expected stale v2 cache file removed, stat err=%v", err)
	}
}
