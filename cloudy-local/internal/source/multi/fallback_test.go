package multi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

func TestMain(m *testing.M) {
	lx.VerifyStreamURL = nil
	os.Exit(m.Run())
}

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

func TestStreamOrderedMultiSourcePolicy(t *testing.T) {
	var calls []string
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "lx-a")
		if strings.Contains(r.URL.Path, "fail") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/a.mp3"})
	}))
	defer srvA.Close()

	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "lx-b")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/b.mp3"})
	}))
	defer srvB.Close()

	ne := &fakeProvider{
		name:      "netease",
		tracks:    []music.Track{{Source: "netease", ID: "66842", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamErr: music.ErrNoPermission,
	}
	qqP := &fakeProvider{
		name:      "qq",
		tracks:    []music.Track{{Source: "qq", ID: "001qq10", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamErr: music.ErrNoPermission,
	}

	b := New(ne, qqP)
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	entries := []lx.Entry{
		{ID: "lx-a", Name: "A", BaseURL: srvA.URL, Enabled: true},
		{ID: "lx-b", Name: "B", BaseURL: srvB.URL, Enabled: true},
	}

	// Order: netease -> qq -> lx-b -> lx-a (B before A)
	calls = nil
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"netease", "qq", "lx-b", "lx-a"},
			LXEnabled: true,
			LXSources: entries,
		}
	})
	st, err := b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "https://cdn.example/b.mp3" || len(calls) != 1 || calls[0] != "lx-b" {
		t.Fatalf("expected lx-b first per order: st=%+v err=%v calls=%v", st, err, calls)
	}

	// Reorder: lx-a placed ahead of netease should win even if netease itself is playable.
	ne.streamErr = nil
	ne.streamURL = "http://cdn/ne-official.mp3"
	calls = nil
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"lx-a", "netease", "qq", "lx-b"},
			LXEnabled: true,
			LXSources: entries,
		}
	})
	st, err = b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "https://cdn.example/a.mp3" || len(calls) != 1 || calls[0] != "lx-a" {
		t.Fatalf("expected lx-a ahead of netease: st=%+v err=%v calls=%v", st, err, calls)
	}

	// Disable lx-a individually: skips lx-a and plays official netease.
	entries[0].Enabled = false
	calls = nil
	st, err = b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "http://cdn/ne-official.mp3" || len(calls) != 0 {
		t.Fatalf("expected disabled lx-a skipped for official netease: st=%+v err=%v calls=%v", st, err, calls)
	}

	// ErrNotSignedIn must never fall back even if lx-b is enabled after netease.
	entries[0].Enabled = true
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"netease", "qq", "lx-b"},
			LXEnabled: true,
			LXSources: entries,
		}
	})
	ne.streamErr = music.ErrNeedLogin
	calls = nil
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); !errors.Is(err, ncm.ErrNotSignedIn) || len(calls) != 0 {
		t.Fatalf("expected ErrNotSignedIn preserved without lx calls: err=%v calls=%v", err, calls)
	}

	// Unavailable LX entry must be skipped completely without making any HTTP request,
	// and ResolvedURLs overrides the failing default URL.
	ne.streamErr = music.ErrNoPermission
	calls = nil
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:        []string{"netease", "qq", "lx-a", "lx-b"},
			LXEnabled:    true,
			LXSources:    []lx.Entry{{ID: "lx-a", Name: "A", BaseURL: "http://127.0.0.1:1/dead", Enabled: true}, {ID: "lx-b", Name: "B", BaseURL: "http://127.0.0.1:1/dead-too", Enabled: true}},
			Unavailable:  map[string]bool{"lx-a": true},
			ResolvedURLs: map[string]string{"lx-b": srvB.URL},
		}
	})
	st, err = b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "https://cdn.example/b.mp3" || len(calls) != 1 || calls[0] != "lx-b" {
		t.Fatalf("expected unavailable lx-a skipped and resolved lx-b used: st=%+v err=%v calls=%v", st, err, calls)
	}
}

func TestStreamWithFallbackLXBestMatch(t *testing.T) {
	srvLower := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Always returns a downgraded mp3 even when flac is requested.
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/lower.mp3"})
	}))
	defer srvLower.Close()

	srvLossless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/flac") {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/lossless.flac"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srvLossless.Close()

	ne := &fakeProvider{
		name:      "netease",
		tracks:    []music.Track{{Source: "netease", ID: "66842", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamErr: music.ErrNoPermission,
	}
	qqP := &fakeProvider{
		name:      "qq",
		tracks:    []music.Track{{Source: "qq", ID: "001qq10", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamErr: music.ErrNoPermission,
	}
	b := New(ne, qqP)
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	entries := []lx.Entry{
		{ID: "lx-lower", Name: "Lower", BaseURL: srvLower.URL, Enabled: true},
		{ID: "lx-flac", Name: "Flac", BaseURL: srvLossless.URL, Enabled: true},
	}

	// Sequential mode uses the first LX entry in order (lx-lower).
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:              []string{"netease", "qq", "lx-lower", "lx-flac"},
			LXEnabled:          true,
			LXQualityBestMatch: false,
			LXSources:          entries,
		}
	})
	stSeq, err := b.Stream(context.Background(), 66842, "lossless")
	if err != nil || stSeq.URL != "https://cdn.example/lower.mp3" {
		t.Fatalf("expected sequential lx-lower first: st=%+v err=%v", stSeq, err)
	}

	// Best-match mode probes concurrently and prefers lx-flac matching "lossless".
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:              []string{"netease", "qq", "lx-lower", "lx-flac"},
			LXEnabled:          true,
			LXQualityBestMatch: true,
			LXSources:          entries,
		}
	})
	stBest, err := b.Stream(context.Background(), 66842, "lossless")
	if err != nil || stBest.URL != "https://cdn.example/lossless.flac" || stBest.Level != "lossless" {
		t.Fatalf("expected best-match lx-flac selected: st=%+v err=%v", stBest, err)
	}
}

func TestStreamWithFallbackLXCrossPlatformID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/url/tx/001qq10/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/tx-alt.mp3"})
			return
		}
		time.Sleep(400 * time.Millisecond)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	ne := &fakeProvider{
		name:      "netease",
		tracks:    []music.Track{{Source: "netease", ID: "66842", Name: "十年", Artists: []string{"陈奕迅"}, Duration: 205 * time.Second}},
		streamErr: music.ErrNoPermission,
	}
	qqP := &fakeProvider{
		name:      "qq",
		tracks:    []music.Track{{Source: "qq", ID: "001qq10", Name: "十年", Artists: []string{"陈奕迅"}, Duration: 205 * time.Second}},
		streamErr: music.ErrNoPermission,
	}
	b := New(ne, qqP)
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	entries := []lx.Entry{{ID: "lx-qq-only", Name: "QQOnly", BaseURL: srv.URL, Enabled: true}}
	for _, bestMatch := range []bool{false, true} {
		b.SetSourcePolicy(func() SourcePolicy {
			return SourcePolicy{
				Order:              []string{"netease", "qq", "lx-qq-only"},
				LXEnabled:          true,
				LXQualityBestMatch: bestMatch,
				LXSources:          entries,
			}
		})
		start := time.Now()
		st, err := b.Stream(context.Background(), 66842, "exhigh")
		elapsed := time.Since(start)
		if err != nil || st.URL != "https://cdn.example/tx-alt.mp3" {
			t.Fatalf("bestMatch=%v expected LX cross-platform tx/001qq10 fallback: st=%+v err=%v", bestMatch, st, err)
		}
		if elapsed > 300*time.Millisecond {
			t.Fatalf("bestMatch=%v concurrent race took too long (%v), waited for slow primary wy", bestMatch, elapsed)
		}
	}
}

func TestStreamWithFallbackLXPlatformClassificationRouting(t *testing.T) {
	var neHits, qqHits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/url/wy/"):
			neHits = append(neHits, r.URL.Path)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/wy-ok.mp3"})
		case strings.HasPrefix(r.URL.Path, "/url/tx/"):
			qqHits = append(qqHits, r.URL.Path)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/tx-ok.mp3"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ne := &fakeProvider{
		name:      "netease",
		tracks:    []music.Track{{Source: "netease", ID: "66842", Name: "十年", Artists: []string{"陈奕迅"}, Duration: 205 * time.Second}},
		streamErr: music.ErrNoPermission,
	}
	qqP := &fakeProvider{
		name:      "qq",
		tracks:    []music.Track{{Source: "qq", ID: "001qq10", Name: "十年", Artists: []string{"陈奕迅"}, Duration: 205 * time.Second}},
		streamErr: music.ErrNoPermission,
	}
	b := New(ne, qqP)
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	// 1. QQ-only classified LX on a NetEase track goes straight to tx/001qq10 without querying wy.
	neHits, qqHits = nil, nil
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"netease", "qq", "lx-qq"},
			LXEnabled: true,
			LXSources: []lx.Entry{{ID: "lx-qq", Name: "QQSource", BaseURL: srv.URL, Platforms: []string{lx.SourceQQ}, Enabled: true}},
		}
	})
	st, err := b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "https://cdn.example/tx-ok.mp3" || len(neHits) != 0 || len(qqHits) != 1 {
		t.Fatalf("QQ-only routing mismatch: st=%+v err=%v neHits=%v qqHits=%v", st, err, neHits, qqHits)
	}

	// 2. NetEase-only classified LX on a NetEase track queries wy directly without hedging tx.
	neHits, qqHits = nil, nil
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:              []string{"netease", "qq", "lx-ne"},
			LXEnabled:          true,
			LXQualityBestMatch: true,
			LXSources:          []lx.Entry{{ID: "lx-ne", Name: "NESource", BaseURL: srv.URL, Platforms: []string{lx.SourceNetease}, Enabled: true}},
		}
	})
	st, err = b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "https://cdn.example/wy-ok.mp3" || len(qqHits) != 0 || len(neHits) != 1 {
		t.Fatalf("NetEase-only bestMatch routing mismatch: st=%+v err=%v neHits=%v qqHits=%v", st, err, neHits, qqHits)
	}
}

func TestCircuitBreakerRouteTransparencyAndPerTrackSkip(t *testing.T) {
	var failCalls, okCalls int
	srvFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failCalls++
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srvFail.Close()

	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okCalls++
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/win.flac"})
	}))
	defer srvOK.Close()

	ne := &fakeProvider{
		name:          "netease",
		tracks:        []music.Track{{Source: "netease", ID: "66842", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamURL:     "http://cdn/ne-official.mp3",
		servedQuality: music.QualityHigh,
	}
	qqP := &fakeProvider{
		name:          "qq",
		tracks:        []music.Track{{Source: "qq", ID: "001qq10", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamURL:     "http://cdn/qq-official.mp3",
		servedQuality: music.QualityHigh,
	}
	b := New(ne, qqP)
	now := time.Unix(1_700_000_000, 0)
	b.nowFunc = func() time.Time { return now }
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	var routes []PlaybackRoute
	b.SetOnRoute(func(r PlaybackRoute) { routes = append(routes, r) })

	// 1. Per-track source skipping advances netease -> qq -> lx-ok and records exact route metadata.
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"netease", "qq", "lx-fail", "lx-ok"},
			LXEnabled: true,
			LXSources: []lx.Entry{
				{ID: "lx-fail", Name: "坏洛雪", BaseURL: srvFail.URL, Platforms: []string{lx.SourceNetease}, Enabled: true},
				{ID: "lx-ok", Name: "稳洛雪", BaseURL: srvOK.URL, Platforms: []string{lx.SourceNetease}, Enabled: true},
			},
		}
	})

	st, err := b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "http://cdn/ne-official.mp3" {
		t.Fatalf("first stream should play netease: st=%+v err=%v", st, err)
	}
	if r, ok := b.LastRoute(66842); !ok || r.SourceID != "netease" || r.Alternate {
		t.Fatalf("expected non-alternate netease route, got ok=%v r=%+v", ok, r)
	}

	if skipped, _ := b.SkipCurrentSource(66842); skipped != "网易云音乐" {
		t.Fatalf("expected skipped 网易云音乐, got %q", skipped)
	}
	st, err = b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "http://cdn/qq-official.mp3" {
		t.Fatalf("second stream should switch to qq: st=%+v err=%v", st, err)
	}

	// Next skip hits lx-fail 3 times until circuit opens? First run hits lx-fail once and falls through to lx-ok.
	if skipped, _ := b.SkipCurrentSource(66842); skipped != "QQ 音乐" {
		t.Fatalf("expected skipped QQ 音乐, got %q", skipped)
	}
	st, err = b.Stream(context.Background(), 66842, "lossless")
	if err != nil || st.URL != "https://cdn.example/win.flac" {
		t.Fatalf("third stream should switch to lx-ok: st=%+v err=%v", st, err)
	}
	if r, ok := b.LastRoute(66842); !ok || r.SourceID != "lx-ok" || r.SourceName != "稳洛雪" || r.Level != "lossless" || !r.Alternate {
		t.Fatalf("expected detailed lx-ok route, got ok=%v r=%+v", ok, r)
	}

	// 2. Runtime circuit breaker: after 3 failures, lx-fail is skipped without HTTP calls until ResetLXCircuit or cooldown.
	b.ClearSkippedSources(0)
	b.ResetLXCircuit("")
	ne.streamErr = music.ErrNoPermission
	qqP.streamErr = music.ErrNoPermission
	failCalls, okCalls = 0, 0
	for range 3 {
		if _, err := b.Stream(context.Background(), 66842, "exhigh"); err != nil {
			t.Fatalf("expected fallback to lx-ok: %v", err)
		}
	}
	if failCalls != 3 || okCalls != 3 {
		t.Fatalf("expected 3 initial fail probes before trip, got failCalls=%d okCalls=%d", failCalls, okCalls)
	}
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); err != nil {
		t.Fatal(err)
	}
	if failCalls != 3 || okCalls != 4 {
		t.Fatalf("expected tripped circuit to skip lx-fail (stay 3), got failCalls=%d okCalls=%d", failCalls, okCalls)
	}

	b.ResetLXCircuit("lx-fail")
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); err != nil {
		t.Fatal(err)
	}
	if failCalls != 4 {
		t.Fatalf("expected ResetLXCircuit to restore lx-fail probing, got failCalls=%d", failCalls)
	}
	if len(routes) < 7 {
		t.Fatalf("expected onRoute invoked for every resolved stream, got %d", len(routes))
	}
}
