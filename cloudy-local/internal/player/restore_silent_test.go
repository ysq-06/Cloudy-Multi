package player

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/netease"
)

func TestRestoreSilentPreloadErrorAndReplay(t *testing.T) {
	mp3Bytes, err := os.ReadFile(filepath.Join("testdata", "seek.mp3"))
	if err != nil {
		t.Fatal(err)
	}

	oldSongURL := songURL
	t.Cleanup(func() { songURL = oldSongURL })

	var calls atomic.Int32
	songURL = func(context.Context, int64, string) (*netease.Stream, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New(`Get "https://m701.music.126.net/test.flac": dial tcp: i/o timeout`)
		}
		return &netease.Stream{URL: "https://audio.test/ok.mp3", Type: "mp3", Size: int64(len(mp3Bytes)), Level: "exhigh"}, nil
	}

	var mu sync.Mutex
	var events []func()
	p := New(func(fn func()) {
		mu.Lock()
		events = append(events, fn)
		mu.Unlock()
	})
	drain := func() {
		for {
			mu.Lock()
			if len(events) == 0 {
				mu.Unlock()
				return
			}
			fn := events[0]
			events = events[1:]
			mu.Unlock()
			fn()
		}
	}

	ok := p.Restore(Session{
		Queue:    []netease.Track{{ID: 1001, Name: "布拉格广场", Duration: 5000}},
		Order:    []int{0},
		At:       0,
		Position: 1500,
	})
	if !ok {
		t.Fatal("Restore returned false")
	}

	deadline := time.Now().Add(3 * time.Second)
	for calls.Load() < 1 || p.Loading() {
		drain()
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for restore load (calls=%d loading=%v)", calls.Load(), p.Loading())
		}
		time.Sleep(10 * time.Millisecond)
	}
	drain()

	if p.Err() != "" {
		t.Fatalf("expected silent error on paused restore, got %q", p.Err())
	}
	if p.Playing() {
		t.Fatal("expected player to remain paused")
	}
	if p.Position() != 1500*time.Millisecond {
		t.Fatalf("expected preserved position 1500ms, got %v", p.Position())
	}

	// Clicking play triggers a fresh fetch from preserved pending position.
	p.TogglePlay()
	if !p.Playing() {
		t.Fatal("expected playing=true after TogglePlay")
	}
	deadline = time.Now().Add(3 * time.Second)
	for calls.Load() < 2 {
		drain()
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for TogglePlay refetch")
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.stop()
}
