package player

import (
	"context"
	"slices"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

// A song of a source other than NetEase is kept at each of its source's own
// levels, and one kept never stands in for another: going up from 128k to
// high played the 128k kept before, and high was fetched every time.
func TestCacheKeepsEachSourcesLevels(t *testing.T) {
	quietNavigation(t)
	st := retryAudio(t)
	var asked []string
	songURL = func(ctx context.Context, id int64, level string) (*Stream, error) {
		asked = append(asked, level)
		s := *st
		s.Level = level
		return &s, nil
	}
	p := &Player{Media: testMedia{}, Cache: NewCache(t.TempDir(), 1<<30)}
	play := func(source, level string) {
		t.Helper()
		info, s, err := p.open(music.Track{Source: source, ID: "1", Duration: 5000}, level)
		if err != nil {
			t.Fatalf("%s at %s: %v", source, level, err)
		}
		if info.Level != level && source != music.NetEase {
			t.Errorf("%s at %s played %s", source, level, info.Level)
		}
		// All in, so that the cache has it once closed.
		dl, _ := s.source()
		dl.waitFor(1 << 40)
		for deadline := time.Now().Add(5 * time.Second); p.Cache.Size() == 0 && time.Now().Before(deadline); {
			time.Sleep(5 * time.Millisecond)
		}
		s.Close()
	}
	for _, level := range []string{"standard", "high", "high", "standard", "HQ_320", "HQ_320"} {
		play("other", level)
	}
	if want := []string{"standard", "high", "HQ_320"}; !slices.Equal(asked, want) {
		t.Errorf("asked the source for %v, want each level once: %v", asked, want)
	}

	// A level's name is a file's too: one that isn't fit plays, unkept.
	asked = nil
	play("other", "../up")
	play("other", "../up")
	if len(asked) != 2 {
		t.Errorf("kept a song at a level of an unsafe name: asked %v", asked)
	}

	// NetEase's better copy still plays for a lower level.
	asked = nil
	play(music.NetEase, "lossless")
	play(music.NetEase, "standard")
	if len(asked) != 1 {
		t.Errorf("NetEase's lossless copy did not serve standard: asked %v", asked)
	}
}
