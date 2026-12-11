package multi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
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

func TestStreamLXLastResortFallback(t *testing.T) {
	lxHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lxHits++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": "https://lx.cdn.example/66842.mp3",
		})
	}))
	defer srv.Close()

	ne := &fakeProvider{
		name: "netease",
		tracks: []music.Track{{
			Source: "netease", ID: "66842", Name: "十年", Artists: []string{"陈奕迅"},
		}},
		streamErr: music.ErrNoPermission,
	}
	qqP := &fakeProvider{
		name: "qq",
		tracks: []music.Track{{
			Source: "qq", ID: "001qq10", Name: "十年", Artists: []string{"陈奕迅"},
		}},
		streamURL: "http://cdn/qq-official.mp3",
	}

	b := New(ne, qqP)
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	var lastTo music.Source
	b.SetOnFallback(func(_, to music.Source, _ ncm.Track) { lastTo = to })
	b.SetLXConfig(func() lx.Config { return lx.Config{Enabled: true, BaseURL: srv.URL} })

	// 1. Official cross-source succeeds -> LX must NOT be called (strictly last-resort).
	st, err := b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.Source != "qq" || lxHits != 0 {
		t.Fatalf("expected official qq fallback without hitting lx: st=%+v err=%v lxHits=%d", st, err, lxHits)
	}

	// 2. Both official sources fail -> LX fallback succeeds.
	qqP.streamErr = music.ErrNoPermission
	st, err = b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.Source != "lx" || st.URL != "https://lx.cdn.example/66842.mp3" || lastTo != "lx" || lxHits != 1 {
		t.Fatalf("expected lx fallback stream: st=%+v err=%v lastTo=%s lxHits=%d", st, err, lastTo, lxHits)
	}

	// 3. ErrNotSignedIn must NEVER trigger LX fallback.
	ne.streamErr = music.ErrNeedLogin
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); !errors.Is(err, ncm.ErrNotSignedIn) || lxHits != 1 {
		t.Fatalf("expected ErrNotSignedIn preserved without hitting lx: err=%v lxHits=%d", err, lxHits)
	}

	// 4. Disabled LX config must NOT hit LX server.
	ne.streamErr = music.ErrNoPermission
	b.SetLXConfig(func() lx.Config { return lx.Config{Enabled: false, BaseURL: srv.URL} })
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); !errors.Is(err, ncm.ErrUnavailable) || lxHits != 1 {
		t.Fatalf("expected ErrUnavailable when lx disabled: err=%v lxHits=%d", err, lxHits)
	}
}
