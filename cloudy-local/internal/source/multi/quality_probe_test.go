package multi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

func TestQualityRank(t *testing.T) {
	cases := []struct {
		level string
		want  int
	}{
		{"jymaster", 6},
		{"JYMASTER", 6},
		{"hires", 5},
		{"lossless", 4},
		{"sq", 4},
		{"flac", 4},
		{"flac24bit", 4},
		{"exhigh", 3},
		{"320k", 3},
		{"higher", 2},
		{"192k", 2},
		{"standard", 1},
		{"128k", 1},
		{"unknown", 0},
		{"", 0},
	}
	for _, tc := range cases {
		if got := QualityRank(tc.level); got != tc.want {
			t.Errorf("QualityRank(%q) = %d, want %d", tc.level, got, tc.want)
		}
	}
}

func TestProbeTrackQualitiesAggregationCachingAndPinning(t *testing.T) {
	var lxACalls, lxBCalls atomic.Int32
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lxACalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": "https://cdn.example/lx-a.mp3",
		})
	}))
	defer srvA.Close()

	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lxBCalls.Add(1)
		if strings.HasSuffix(r.URL.Path, "/flac") || strings.HasSuffix(r.URL.Path, "/flac24bit") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": "https://cdn.example/lx-b.flac",
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srvB.Close()

	ne := &fakeProvider{
		name: "netease",
		tracks: []music.Track{{
			Source:   "netease",
			ID:       "66842",
			Name:     "十年",
			Artists:  []string{"陈奕迅"},
			Duration: 205 * time.Second,
		}},
		streamURL:     "http://cdn/ne-128.mp3",
		servedQuality: music.QualityStandard,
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
		streamURL:     "http://cdn/qq-320.mp3",
		servedQuality: music.QualityHigh,
	}

	b := New(ne, qqP)
	now := time.Unix(1_700_000_000, 0)
	b.nowFunc = func() time.Time { return now }
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:              []string{"netease", "lx-a", "qq", "lx-b", "lx-disabled"},
			LXEnabled:          true,
			LXQualityBestMatch: true,
			LXSources: []lx.Entry{
				{ID: "lx-a", Name: "洛雪A", BaseURL: srvA.URL, Platforms: []string{lx.SourceNetease}, Enabled: true},
				{ID: "lx-b", Name: "洛雪B", BaseURL: srvB.URL, Platforms: []string{lx.SourceNetease}, Enabled: true},
				{ID: "lx-disabled", Name: "禁用源", BaseURL: srvA.URL, Platforms: []string{lx.SourceNetease}, Enabled: false},
			},
		}
	})

	// 1. Concurrent probing aggregates NetEase (128k), QQ (320k), lx-a (320k), lx-b (flac),
	// sorted by QualityRank desc, tie-broken by SourceOrder (lx-a before qq).
	opts := b.ProbeTrackQualities(context.Background(), 66842, "lossless")
	if len(opts) != 4 {
		t.Fatalf("expected 4 aggregated options, got %d: %+v", len(opts), opts)
	}
	wantOrder := []struct {
		id    string
		level string
	}{
		{"lx-b", "lossless"},
		{"lx-a", "exhigh"},
		{"qq", "exhigh"},
		{"netease", "standard"},
	}
	for i, want := range wantOrder {
		if opts[i].SourceID != want.id || opts[i].Level != want.level || !opts[i].Available {
			t.Fatalf("opt[%d] = %+v, want source=%s level=%s", i, opts[i], want.id, want.level)
		}
	}

	// 2. Cache hit within 2m TTL, expires after 2m.
	cached, ok := b.CachedTrackQualities(66842)
	if !ok || len(cached) != 4 {
		t.Fatalf("expected cached options within TTL, ok=%v len=%d", ok, len(cached))
	}
	now = now.Add(2*time.Minute + time.Second)
	if _, ok := b.CachedTrackQualities(66842); ok {
		t.Fatal("expected probe cache to expire after 2 minutes")
	}

	// 3. Auto-best selects lx-b (lossless) even though netease and lx-a are earlier in SourceOrder.
	st, err := b.Stream(context.Background(), 66842, "lossless")
	if err != nil {
		t.Fatalf("auto-best Stream failed: %v", err)
	}
	if st.URL != "https://cdn.example/lx-b.flac" || st.Level != "lossless" {
		t.Fatalf("expected lx-b lossless winner, got %+v", st)
	}
	if r, ok := b.LastRoute(66842); !ok || r.SourceID != "lx-b" || r.Level != "lossless" {
		t.Fatalf("unexpected LastRoute after auto-best: ok=%v r=%+v", ok, r)
	}
	// Cached options reflect Active == true on lx-b.
	cached, ok = b.CachedTrackQualities(66842)
	if !ok || !cached[0].Active || cached[1].Active {
		t.Fatalf("expected cached[0] (lx-b) active, got %+v", cached)
	}

	// 4. PinTrackSource pins playback to QQ (exhigh) and updates Active flag in cache.
	b.PinTrackSource(66842, "qq", "exhigh")
	stPinned, err := b.Stream(context.Background(), 66842, "lossless")
	if err != nil {
		t.Fatalf("pinned Stream failed: %v", err)
	}
	if stPinned.URL != "http://cdn/qq-320.mp3" || stPinned.Source != "qq" {
		t.Fatalf("expected pinned QQ stream, got %+v", stPinned)
	}
	cached, ok = b.CachedTrackQualities(66842)
	if !ok {
		t.Fatal("expected cached options after pinned stream")
	}
	var qqActive bool
	for _, opt := range cached {
		if opt.SourceID == "qq" && opt.Active {
			qqActive = true
		}
		if opt.SourceID == "lx-b" && opt.Active {
			t.Fatalf("lx-b should no longer be active while qq is pinned: %+v", opt)
		}
	}
	if !qqActive {
		t.Fatalf("expected qq option active after pinning, got %+v", cached)
	}

	// 5. ClearPinnedSource restores auto-best (lx-b lossless).
	b.ClearPinnedSource(66842)
	stAfterClear, err := b.Stream(context.Background(), 66842, "lossless")
	if err != nil || stAfterClear.URL != "https://cdn.example/lx-b.flac" {
		t.Fatalf("expected auto-best restored after ClearPinnedSource: st=%+v err=%v", stAfterClear, err)
	}
	if lxACalls.Load() == 0 || lxBCalls.Load() == 0 {
		t.Fatalf("expected both LX sources probed, got a=%d b=%d", lxACalls.Load(), lxBCalls.Load())
	}
}

func TestAutoBestRespectsTargetQualityAndSourceOrderTieBreak(t *testing.T) {
	ne := &fakeProvider{
		name:          "netease",
		tracks:        []music.Track{{Source: "netease", ID: "66842", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamURL:     "http://cdn/ne-128.mp3",
		servedQuality: music.QualityStandard,
	}
	qqP := &fakeProvider{
		name:          "qq",
		tracks:        []music.Track{{Source: "qq", ID: "001qq10", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamURL:     "http://cdn/qq-320.mp3",
		servedQuality: music.QualityHigh,
	}
	b := New(ne, qqP)
	if _, err := b.SearchPage("十年", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:              []string{"netease", "qq"},
			LXQualityBestMatch: true,
		}
	})

	// When target is "standard" (128k), exact match netease (128k) beats qq (320k).
	stStd, err := b.Stream(context.Background(), 66842, "standard")
	if err != nil || stStd.URL != "http://cdn/ne-128.mp3" {
		t.Fatalf("expected standard target to pick netease exact match: st=%+v err=%v", stStd, err)
	}

	// When target is "exhigh" (320k), qq (320k) beats netease (128k).
	stHigh, err := b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || stHigh.URL != "http://cdn/qq-320.mp3" {
		t.Fatalf("expected exhigh target to pick qq 320k: st=%+v err=%v", stHigh, err)
	}
}

func TestSmartSourceSelectionPrefersHealthyOfficialAndFastest(t *testing.T) {
	srvFast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/lx-fast-320.mp3"})
	}))
	defer srvFast.Close()

	srvSlow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(220 * time.Millisecond)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/lx-slow-320.mp3"})
	}))
	defer srvSlow.Close()

	ne := &fakeProvider{
		name:          "netease",
		tracks:        []music.Track{{Source: "netease", ID: "66843", Name: "优选测试", Artists: []string{"陈奕迅"}}},
		streamURL:     "http://cdn/ne-320.mp3",
		servedQuality: music.QualityHigh,
	}
	b := New(ne)
	now := time.Unix(1_700_000_000, 0)
	b.nowFunc = func() time.Time { return now }
	if _, err := b.SearchPage("优选测试", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:              []string{"lx-fast", "netease"},
			LXEnabled:          true,
			LXQualityBestMatch: true,
			LXSources: []lx.Entry{
				{ID: "lx-fast", Name: "快LX", BaseURL: srvFast.URL, Platforms: []string{lx.SourceNetease}, Enabled: true},
			},
		}
	})

	// 1. Healthy official beats healthy LX at equal quality even if LX is earlier in Order.
	st, err := b.Stream(context.Background(), 66843, "exhigh")
	if err != nil || st.URL != "http://cdn/ne-320.mp3" {
		t.Fatalf("expected healthy official to win over LX at equal quality, got st=%+v err=%v", st, err)
	}

	// 2. Stalling official demotes it in favor of healthy LX for sourceStallCooldown, then recovers.
	b.RecordSourceStall("netease")
	stDemoted, err := b.Stream(context.Background(), 66843, "exhigh")
	if err != nil || stDemoted.URL != "https://cdn.example/lx-fast-320.mp3" {
		t.Fatalf("expected stalled netease demoted in favor of lx-fast, got st=%+v err=%v", stDemoted, err)
	}
	now = now.Add(sourceStallCooldown + time.Second)
	stRecovered, err := b.Stream(context.Background(), 66843, "exhigh")
	if err != nil || stRecovered.URL != "http://cdn/ne-320.mp3" {
		t.Fatalf("expected netease recovered after stall cooldown, got st=%+v err=%v", stRecovered, err)
	}

	// 3. Between two healthy LX sources at equal quality, significantly faster (>150ms) wins over static Order.
	ne.streamErr = music.ErrNoPermission
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:              []string{"lx-slow", "lx-fast"},
			LXEnabled:          true,
			LXQualityBestMatch: true,
			LXSources: []lx.Entry{
				{ID: "lx-slow", Name: "慢LX", BaseURL: srvSlow.URL, Platforms: []string{lx.SourceNetease}, Enabled: true},
				{ID: "lx-fast", Name: "快LX", BaseURL: srvFast.URL, Platforms: []string{lx.SourceNetease}, Enabled: true},
			},
		}
	})
	stFast, err := b.Stream(context.Background(), 66843, "exhigh")
	if err != nil || stFast.URL != "https://cdn.example/lx-fast-320.mp3" {
		t.Fatalf("expected faster lx-fast to beat >200ms slower lx-slow, got st=%+v err=%v", stFast, err)
	}
}
