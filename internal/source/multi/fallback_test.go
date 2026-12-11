package multi

import (
	"context"
	"errors"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
)

func TestStreamCrossSourceFallback(t *testing.T) {
	ne := &fakeProvider{
		name: "netease",
		tracks: []music.Track{{
			Source:   "netease",
			ID:       "66842",
			Name:     "十年",
			Artists:  []string{"陈奕迅"},
			Duration: 205 * time.Second,
		}},
		streamErr: music.ErrNoPermission,
	}
	qqP := &fakeProvider{
		name: "qq",
		tracks: []music.Track{{
			Source:   "qq",
			ID:       "001qq10",
			Name:     "十年",
			Artists:  []string{"陈奕迅"},
			Duration: 205 * time.Second,
		}},
		streamURL:     "http://cdn/qq-ten-years.mp3",
		servedQuality: music.QualityHigh,
	}
	b := New(ne, qqP)
	// Populate cache so Bridge knows track 66842's metadata.
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	var switchedFrom, switchedTo music.Source
	var switchedTrack string
	b.SetOnFallback(func(from, to music.Source, tr ncm.Track) {
		switchedFrom, switchedTo, switchedTrack = from, to, tr.Name
	})

	st, err := b.Stream(context.Background(), 66842, "exhigh")
	if err != nil {
		t.Fatalf("expected fallback stream, got err: %v", err)
	}
	if st.URL != "http://cdn/qq-ten-years.mp3" || st.Source != "qq" {
		t.Fatalf("unexpected fallback stream: %+v", st)
	}
	if switchedFrom != "netease" || switchedTo != "qq" || switchedTrack != "十年" {
		t.Fatalf("unexpected fallback callback: from=%s to=%s track=%s", switchedFrom, switchedTo, switchedTrack)
	}

	// Disabled toggle must preserve original error without falling back.
	b.SetCrossSourceFallback(func() bool { return false })
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); !errors.Is(err, ncm.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable when fallback disabled, got %v", err)
	}

	// Login errors must never trigger fallback.
	b.SetCrossSourceFallback(func() bool { return true })
	ne.streamErr = music.ErrNeedLogin
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); !errors.Is(err, ncm.ErrNotSignedIn) {
		t.Fatalf("expected ErrNotSignedIn preserved, got %v", err)
	}

	// No Sure match on opposite source must preserve original error.
	ne.streamErr = music.ErrNoPermission
	qqP.tracks = []music.Track{{Source: "qq", ID: "00other", Name: "完全不相干", Artists: []string{"陌生人"}}}
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); !errors.Is(err, ncm.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable when no Sure match exists, got %v", err)
	}
}
