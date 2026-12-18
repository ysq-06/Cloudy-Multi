package app

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

func privateMediaPosted(t *testing.T, posted <-chan func()) {
	t.Helper()
	select {
	case fn := <-posted:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("metadata worker did not post its result")
	}
}

// Missing artwork is fetched once per resource, published only on post, and reused across repeated frames.
func TestPrivateMediaCache(t *testing.T) {
	var cache privateMediaCache
	now := time.Unix(100, 0)
	posted := make(chan func(), 10)
	var calls atomic.Int32
	load := func(kind, id string) (music.MessageMedia, error) {
		calls.Add(1)
		return music.MessageMedia{Kind: kind, ID: id, Title: "详情标题", Subtitle: "合成作者", CoverURL: "https://p1.music.126.net/fixture.jpg"}, nil
	}
	post := func(fn func()) { posted <- fn }
	for _, kind := range []string{"song", "album", "playlist"} {
		m := music.MessageMedia{Kind: kind, ID: "41", Title: "原消息标题"}
		for range 12 {
			got := cache.resolve(m, now, load, post)
			if got.CoverURL != "" || got.Title != m.Title {
				t.Fatal("worker changed display state before main-thread post")
			}
		}
		privateMediaPosted(t, posted)
		for range 12 {
			got := cache.resolve(m, now.Add(time.Hour), load, post)
			if got.CoverURL == "" || got.Subtitle != "合成作者" || got.Title != m.Title {
				t.Fatal("metadata was lost or replaced the message's title")
			}
		}
	}
	if calls.Load() != 3 || len(cache.items) != 3 {
		t.Fatal("resource kind/ID deduplication failed")
	}
	for _, m := range []music.MessageMedia{{Kind: "song"}, {Kind: "unknown", ID: "55"}, {Kind: "song", ID: "55", CoverURL: "https://p1.music.126.net/ready.jpg"}} {
		cache.resolve(m, now, load, post)
	}
	if len(cache.items) != 3 {
		t.Fatal("complete, unknown or ID-less media started lookup")
	}
}

// Failed lookups keep the readable card and wait a minute before a later frame may retry.
func TestPrivateMediaRetry(t *testing.T) {
	var cache privateMediaCache
	now := time.Unix(100, 0)
	posted := make(chan func(), 3)
	post := func(fn func()) { posted <- fn }
	var calls atomic.Int32
	load := func(kind, id string) (music.MessageMedia, error) {
		if calls.Add(1) == 1 {
			return music.MessageMedia{}, errors.New("synthetic offline")
		}
		return music.MessageMedia{Kind: kind, ID: id, CoverURL: "https://p2.music.126.net/retry.jpg"}, nil
	}
	m := music.MessageMedia{Kind: "album", ID: "42", Title: "离线也可读"}
	cache.resolve(m, now, load, post)
	privateMediaPosted(t, posted)
	for range 10 {
		if got := cache.resolve(m, now.Add(59*time.Second), load, post); got != m {
			t.Fatal("failed enrichment changed original display fields")
		}
	}
	if calls.Load() != 1 {
		t.Fatal("failure retried every frame")
	}
	cache.resolve(m, now.Add(time.Minute), load, post)
	privateMediaPosted(t, posted)
	if got := cache.resolve(m, now.Add(time.Minute), load, post); got.CoverURL == "" || calls.Load() != 2 {
		t.Fatal("eligible retry did not fill the cover")
	}
}

// Cards and inline markers use the source's opaque IDs and explicit emoji group.
func TestPrivateSourceContent(t *testing.T) {
	src := newDemoSource(accountSource)
	src.Tracks["opaque"] = music.Track{ID: "opaque", Name: "song", Album: music.Album{ImageURL: "cover"}}
	withSources(t, src)
	m, err := loadPrivateMediaDetail("song", "opaque")
	if err != nil || m.CoverURL != "cover" || m.Title != "song" {
		t.Fatalf("%+v %v", m, err)
	}
	old := playlistSummary
	t.Cleanup(func() { playlistSummary = old })
	playlistSummary = func(ref music.Ref) (*music.Playlist, error) {
		if ref != accountRef("list") {
			t.Fatal(ref)
		}
		return &music.Playlist{ID: ref.ID, Owner: "owner", ImageURL: "art"}, nil
	}
	if m, err := loadPrivateMediaDetail("playlist", "list"); err != nil || m.Subtitle != "owner" || m.CoverURL != "art" {
		t.Fatalf("%+v %v", m, err)
	}
	al := &albumSource{asked: make(chan string, 1)}
	al.ID = accountSource
	withSources(t, al)
	if m, err := loadPrivateMediaDetail("album", "album-id"); err != nil || m.Title != accountSource || m.ID != "album-id" {
		t.Fatalf("%+v %v", m, err)
	}
	set := privateEmojiSet([]music.SmallEmoji{{Marker: "[a+]", URL: "one"}, {Marker: "[b]", URL: "two", Classic: true}})
	if !set.square["[b]"] || set.small[0] != "[a+]" || set.pattern.FindString("[aa][a+]") != "[a+]" {
		t.Fatal("lost source markers or classification")
	}
}
