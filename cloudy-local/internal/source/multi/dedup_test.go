package multi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

// Song identity tolerates credit formatting but preserves distinct recordings.
func TestSameSongAcrossSources(t *testing.T) {
	a := ncm.Track{ID: 1, Name: "My　Song", Artists: []ncm.Artist{{Name: "A / B"}}, Album: ncm.Album{Name: "Record"}, Duration: 120000}
	b := ncm.Track{ID: -2, Name: " my song · QQ", Artists: []ncm.Artist{{Name: "b、a"}}, Album: ncm.Album{Name: "record · QQ"}, Duration: 123000}
	if !SameSongAcrossSources(a, b) || CanonicalSongKey(a) != CanonicalSongKey(b) {
		t.Fatal("source suffix or reordered credits prevented match")
	}
	for _, tag := range []string{"Live", "Remix", "DJ", "伴奏", "纯音乐", "Instrumental", "Ver.", "Acoustic"} {
		variant := b
		variant.Name = "My Song (" + tag + ")"
		if SameSongAcrossSources(a, variant) || CanonicalSongKey(a) == CanonicalSongKey(variant) {
			t.Errorf("merged %s", tag)
		}
	}
	b.Artists[0].Name = "C"
	if SameSongAcrossSources(a, b) {
		t.Fatal("merged different artists")
	}
	b.Artists[0].Name = "B"
	b.Album.Name = "Other"
	if SameSongAcrossSources(a, b) {
		t.Fatal("merged different albums")
	}
	b.Album.Name = "QQ"
	if !SameSongAcrossSources(a, b) {
		t.Fatal("missing album with close duration")
	}
	b.Duration++
	if SameSongAcrossSources(a, b) {
		t.Fatal("merged beyond 3s tolerance")
	}
	a.Album.Name = ""
	if !SameSongAcrossSources(a, b) {
		t.Fatal("both albums missing")
	}
	b.ID = 2
	if SameSongAcrossSources(a, b) {
		t.Fatal("merged same provider")
	}

	// Whitespace differences in album name ("因你而在" vs "因你 而在 · QQ").
	neAlbumSpace := ncm.Track{ID: 101, Name: "修炼爱情", Artists: []ncm.Artist{{Name: "林俊杰"}}, Album: ncm.Album{Name: "因你而在"}, Duration: 287000}
	qqAlbumSpace := ncm.Track{ID: -101, Name: "修炼爱情 · QQ", Artists: []ncm.Artist{{Name: "林俊杰"}}, Album: ncm.Album{Name: "因你 而在 · QQ"}, Duration: 287000}
	if !SameSongAcrossSources(neAlbumSpace, qqAlbumSpace) {
		t.Fatal("failed to merge identical album differing only in whitespace")
	}

	// Pre-release self-titled single vs full studio album within duration tolerance.
	neSingle := ncm.Track{ID: 102, Name: "愿与愁", Artists: []ncm.Artist{{Name: "林俊杰"}}, Album: ncm.Album{Name: "愿与愁"}, Duration: 232000}
	qqStudio := ncm.Track{ID: -102, Name: "愿与愁 · QQ", Artists: []ncm.Artist{{Name: "林俊杰"}}, Album: ncm.Album{Name: "重拾_快乐 · QQ"}, Duration: 231000}
	if !SameSongAcrossSources(neSingle, qqStudio) {
		t.Fatal("failed to merge self-titled single release with studio album")
	}
}

// A merged search result can use either official stream and LX without searching again.
func TestMergedSearchAndQuality(t *testing.T) {
	tr := music.Track{Source: "netease", ID: "42", Name: "Song", Artists: []string{"A"}, Album: "Record"}
	ne := &fakeProvider{name: "netease", tracks: []music.Track{tr}, streamURL: "https://example/ne", servedQuality: music.QualityStandard}
	tr.Source, tr.ID = "qq", "mid"
	qq := &fakeProvider{name: "qq", tracks: []music.Track{tr}, streamURL: "https://example/qq", servedQuality: music.QualityHigh}
	b := New(ne, qq)
	search := func(want int) ncm.Track {
		t.Helper()
		r, err := b.SearchPage("Song", ncm.SearchSongs, 10, 0)
		if err != nil || len(r.Songs) != want || r.Total != want {
			t.Fatalf("search: %+v, %v", r, err)
		}
		return r.Songs[0]
	}
	search(2)
	b.SetMergeDuplicates(true)
	song := search(1)
	if song.ID != 42 {
		t.Fatal(song)
	}
	ne.tracks, qq.tracks = nil, nil
	ctx := context.Background()
	peer, ok := b.FindAlternative(ctx, song)
	if !ok || peer.ID != synth("qq", "mid") {
		t.Fatal(peer)
	}
	if back, ok := b.FindAlternative(ctx, peer); !ok || back.ID != song.ID {
		t.Fatal(back)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":"https://example/lx.flac"}`)
	}))
	defer srv.Close()
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{LXEnabled: true, LXSources: []lx.Entry{{ID: "lx-a", Enabled: true, BaseURL: srv.URL, Platforms: []string{"netease"}}}}
	})
	for _, id := range []int64{song.ID, peer.ID} {
		opts := b.ProbeTrackQualities(ctx, id, "lossless")
		if len(opts) != 3 || opts[0].SourceID != "lx-a" || opts[1].SourceID != "qq" || opts[2].SourceID != "netease" {
			t.Fatalf("qualities: %+v", opts)
		}
	}
	b.PinTrackSource(song.ID, "qq", "exhigh")
	if st, err := b.Stream(ctx, song.ID, "exhigh"); err != nil || st.URL != qq.streamURL {
		t.Fatalf("pinned: %+v %v", st, err)
	}
	if ne.calls != 2 || qq.calls != 2 {
		t.Fatalf("repeated searches: %d %d", ne.calls, qq.calls)
	}
	b.SetMergeDuplicates(false)
	if _, ok := b.MergedPeerFor(42, "qq"); ok {
		t.Fatal("stale peer")
	}
}

func TestProbeAllTrackQualitiesDiscoversAllTiersConcurrently(t *testing.T) {
	ne := &fakeProvider{
		name:   "netease",
		tracks: []music.Track{{Source: "netease", ID: "7001", Name: "多音质曲目", Artists: []string{"歌手A"}}},
		streamFn: func(_ context.Context, _ music.Track, q music.Quality) (*music.Stream, error) {
			return &music.Stream{
				URL:     fmt.Sprintf("https://example/ne/%s", q),
				Format:  "mp3",
				Quality: q,
			}, nil
		},
	}
	qq := &fakeProvider{
		name:   "qq",
		tracks: []music.Track{{Source: "qq", ID: "007001", Name: "多音质曲目", Artists: []string{"歌手A"}}},
		streamFn: func(_ context.Context, _ music.Track, q music.Quality) (*music.Stream, error) {
			if q == music.QualityLossless {
				return &music.Stream{URL: "https://example/qq/flac", Format: "flac", Quality: music.QualityLossless}, nil
			}
			return &music.Stream{URL: "https://example/qq/320", Format: "mp3", Quality: music.QualityHigh}, nil
		},
	}
	b := New(ne, qq)
	b.SetMergeDuplicates(true)
	b.SetQQLevel(func() string { return "lossless" })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "flac"):
			fmt.Fprint(w, `{"code":0,"data":"https://example/lx.flac"}`)
		case strings.Contains(r.URL.Path, "320k"):
			fmt.Fprint(w, `{"code":0,"data":"https://example/lx320.mp3"}`)
		default:
			fmt.Fprint(w, `{"code":0,"data":"https://example/lx128.mp3"}`)
		}
	}))
	defer srv.Close()
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"lx-1", "qq", "netease"},
			LXEnabled: true,
			LXSources: []lx.Entry{{ID: "lx-1", Name: "LX源", Enabled: true, BaseURL: srv.URL, Platforms: []string{"netease"}}},
		}
	})
	if _, err := b.SearchPage("多音质曲目", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	// Partial single-tier probe leaves HasFullTrackQualityProbe false.
	b.ProbeTrackQualities(context.Background(), 7001, "exhigh")
	if b.HasFullTrackQualityProbe(7001) {
		t.Fatal("expected partial probe not to mark full cache")
	}

	opts := b.ProbeAllTrackQualities(context.Background(), 7001)
	if !b.HasFullTrackQualityProbe(7001) {
		t.Fatal("expected HasFullTrackQualityProbe true after ProbeAllTrackQualities")
	}
	hasTier := func(srcID, tier string) bool {
		for _, o := range opts {
			if o.SourceID == srcID && QualityRank(o.Level) == QualityRank(tier) {
				return true
			}
		}
		return false
	}
	if !hasTier("netease", "standard") || !hasTier("netease", "exhigh") || !hasTier("qq", "lossless") ||
		!hasTier("lx-1", "lossless") || !hasTier("lx-1", "exhigh") || !hasTier("lx-1", "standard") {
		t.Fatalf("expected multi-tier discovery across netease, qq, and lx, got: %+v", opts)
	}

	// Partial probe must not overwrite full probe cache.
	b.ProbeTrackQualities(context.Background(), 7001, "standard")
	if !b.HasFullTrackQualityProbe(7001) {
		t.Fatal("partial probe overwrote full cache")
	}
	cached, ok := b.CachedTrackQualities(7001)
	if !ok || len(cached) != len(opts) {
		t.Fatalf("expected full cached options preserved (%d), got %d", len(opts), len(cached))
	}
}

func TestProbeAllTrackQualitiesStreamIncremental(t *testing.T) {
	ne := &fakeProvider{
		name:   "netease",
		tracks: []music.Track{{Source: "netease", ID: "7002", Name: "流式探寻测试", Artists: []string{"歌手B"}}},
		streamFn: func(_ context.Context, _ music.Track, q music.Quality) (*music.Stream, error) {
			return nil, fmt.Errorf("official unavailable")
		},
	}
	b := New(ne)

	var slowReleased atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "320k"):
			fmt.Fprint(w, `{"code":0,"data":"https://example/fast320.mp3"}`)
		case strings.Contains(r.URL.Path, "/flac") && !strings.Contains(r.URL.Path, "flac24bit"):
			time.Sleep(120 * time.Millisecond)
			slowReleased.Store(true)
			fmt.Fprint(w, `{"code":0,"data":"https://example/slow.flac"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"lx-stream"},
			LXEnabled: true,
			LXSources: []lx.Entry{{ID: "lx-stream", Name: "流式LX", Enabled: true, BaseURL: srv.URL, Platforms: []string{"netease"}}},
		}
	})
	if _, err := b.SearchPage("流式探寻测试", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	var (
		mu              sync.Mutex
		progressCalls   int
		sawEarlyPartial bool
	)
	opts := b.ProbeAllTrackQualitiesStream(context.Background(), 7002, func() {
		mu.Lock()
		defer mu.Unlock()
		progressCalls++
		if !slowReleased.Load() && !b.HasFullTrackQualityProbe(7002) {
			if cached, ok := b.CachedTrackQualities(7002); ok {
				for _, o := range cached {
					if o.SourceID == "lx-stream" && QualityRank(o.Level) == QualityRank("exhigh") {
						sawEarlyPartial = true
					}
				}
			}
		}
	})

	mu.Lock()
	calls := progressCalls
	early := sawEarlyPartial
	mu.Unlock()

	if !early {
		t.Fatalf("expected onProgress to observe fast 320k in CachedTrackQualities before slow flac finished (calls=%d)", calls)
	}
	if calls < 2 || !b.HasFullTrackQualityProbe(7002) || len(opts) < 2 {
		t.Fatalf("expected incremental updates + full final result, calls=%d opts=%+v", calls, opts)
	}
}

func TestProbeSkipsUnclassifiedWhenClassifiedPresent(t *testing.T) {
	ne := &fakeProvider{
		name:   "netease",
		tracks: []music.Track{{Source: "netease", ID: "7003", Name: "跳过未分类", Artists: []string{"歌手C"}}},
		streamFn: func(_ context.Context, _ music.Track, q music.Quality) (*music.Stream, error) {
			return nil, fmt.Errorf("official unavailable")
		},
	}
	b := New(ne)

	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "flac"):
			fmt.Fprint(w, `{"code":0,"data":"https://example/good.flac"}`)
		case strings.Contains(r.URL.Path, "320k"):
			fmt.Fprint(w, `{"code":0,"data":"https://example/good320.mp3"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer goodSrv.Close()

	var unclassifiedHits atomic.Int32
	noiseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unclassifiedHits.Add(1)
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer noiseSrv.Close()

	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"lx-noise", "lx-good"},
			LXEnabled: true,
			LXSources: []lx.Entry{
				{ID: "lx-noise", Name: "未分类噪声", Enabled: true, BaseURL: noiseSrv.URL},
				{ID: "lx-good", Name: "已分类正常源", Enabled: true, BaseURL: goodSrv.URL, Platforms: []string{"netease"}},
			},
		}
	})
	if _, err := b.SearchPage("跳过未分类", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	opts := b.ProbeAllTrackQualitiesStream(context.Background(), 7003, nil)
	if hits := unclassifiedHits.Load(); hits != 0 {
		t.Fatalf("expected unclassified noise LX source to be skipped when classified sources exist, got %d hits", hits)
	}
	var foundGood bool
	for _, opt := range opts {
		if opt.SourceID == "lx-good" {
			foundGood = true
		}
	}
	if !foundGood {
		t.Fatalf("expected classified lx-good options to be discovered, got %+v", opts)
	}
}

func TestPinnedQualityUsesCachedURL(t *testing.T) {
	ne := &fakeProvider{
		name:   "netease",
		tracks: []music.Track{{Source: "netease", ID: "7004", Name: "缓存直用测试", Artists: []string{"歌手D"}}},
		streamFn: func(_ context.Context, _ music.Track, q music.Quality) (*music.Stream, error) {
			return nil, fmt.Errorf("official unavailable")
		},
	}
	b := New(ne)

	var flacHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "flac") && !strings.Contains(r.URL.Path, "flac24bit") {
			flacHits.Add(1)
			fmt.Fprint(w, `{"code":0,"data":"https://example/cached-win.flac"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"lx-cached"},
			LXEnabled: true,
			LXSources: []lx.Entry{{ID: "lx-cached", Name: "缓存LX源", Enabled: true, BaseURL: srv.URL, Platforms: []string{"netease"}}},
		}
	})
	if _, err := b.SearchPage("缓存直用测试", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	opts := b.ProbeAllTrackQualitiesStream(context.Background(), 7004, nil)
	if len(opts) == 0 || flacHits.Load() != 1 {
		t.Fatalf("expected initial probe to cache flac option with 1 hit, opts=%+v hits=%d", opts, flacHits.Load())
	}

	b.PinTrackSource(7004, "lx-cached", "lossless")
	st, err := b.Stream(context.Background(), 7004, "lossless")
	if err != nil || st == nil || st.URL != "https://example/cached-win.flac" {
		t.Fatalf("expected cached pinned stream, st=%+v err=%v", st, err)
	}
	if flacHits.Load() != 1 {
		t.Fatalf("expected pinned Stream to reuse cached URL without re-querying LX server, got %d hits", flacHits.Load())
	}
}

func TestProbeAllTrackQualitiesIncludesNeteaseJymasterAndHigher(t *testing.T) {
	ne := &fakeProvider{
		name:   "netease",
		tracks: []music.Track{{Source: "netease", ID: "7005", Name: "母带与较高测试", Artists: []string{"歌手E"}}},
		streamFn: func(_ context.Context, _ music.Track, q music.Quality) (*music.Stream, error) {
			return &music.Stream{URL: fmt.Sprintf("https://example/ne/%s", q), Format: "flac", Quality: q}, nil
		},
	}
	b := New(ne)

	var lxSawExtraTier atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.Contains(p, "jymaster") || strings.Contains(p, "192k") || strings.Contains(p, "higher") {
			lxSawExtraTier.Store(true)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.Contains(p, "flac24bit") {
			fmt.Fprint(w, `{"code":0,"data":"https://example/lx.flac"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"netease", "lx-extra"},
			LXEnabled: true,
			LXSources: []lx.Entry{{ID: "lx-extra", Name: "普通LX", Enabled: true, BaseURL: srv.URL, Platforms: []string{"netease"}}},
		}
	})
	if _, err := b.SearchPage("母带与较高测试", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	opts := b.ProbeAllTrackQualitiesStream(context.Background(), 7005, nil)
	if lxSawExtraTier.Load() {
		t.Fatal("expected official-only extra tiers (jymaster/higher) not to hit LX sources")
	}
	hasLevel := func(srcID, level string) bool {
		for _, o := range opts {
			if o.SourceID == srcID && QualityRank(o.Level) == QualityRank(level) {
				return true
			}
		}
		return false
	}
	for _, lvl := range []string{"jymaster", "hires", "lossless", "exhigh", "higher", "standard"} {
		if !hasLevel("netease", lvl) {
			t.Fatalf("expected netease %s in probed options, got %+v", lvl, opts)
		}
	}
	if !hasLevel("lx-extra", "hires") {
		t.Fatalf("expected lx-extra hires in probed options, got %+v", opts)
	}
}

func TestNeteaseSongCallsQQOnlyLXSourceViaMergedPeerAndFallback(t *testing.T) {
	// 1. Merged NetEase + QQ song uses MergedPeerFor directly to call QQ-only LX source.
	ne := &fakeProvider{
		name:   "netease",
		tracks: []music.Track{{Source: "netease", ID: "7006", Name: "愿与愁", Artists: []string{"林俊杰"}, Album: "愿与愁", Duration: 232000}},
		streamFn: func(_ context.Context, _ music.Track, q music.Quality) (*music.Stream, error) {
			return nil, fmt.Errorf("netease unavailable")
		},
	}
	qq := &fakeProvider{
		name:   "qq",
		tracks: []music.Track{{Source: "qq", ID: "004QQ7006", Name: "愿与愁", Artists: []string{"林俊杰"}, Album: "重拾_快乐", Duration: 231000}},
		streamFn: func(_ context.Context, _ music.Track, q music.Quality) (*music.Stream, error) {
			return nil, fmt.Errorf("qq official login needed")
		},
	}
	b := New(ne, qq)
	b.SetMergeDuplicates(true)

	var gotQQIDs []string
	var qqMu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/tx/004QQ7006/") && strings.Contains(r.URL.Path, "flac") {
			qqMu.Lock()
			gotQQIDs = append(gotQQIDs, r.URL.Path)
			qqMu.Unlock()
			fmt.Fprint(w, `{"code":0,"data":"https://example/qq-lx-win.flac"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"lx-qq-only", "netease", "qq"},
			LXEnabled: true,
			LXSources: []lx.Entry{{ID: "lx-qq-only", Name: "仅QQLX", Enabled: true, BaseURL: srv.URL, Platforms: []string{lx.SourceQQ}}},
		}
	})
	if _, err := b.SearchPage("愿与愁", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	opts := b.ProbeAllTrackQualitiesStream(context.Background(), 7006, nil)
	var foundQQ bool
	for _, opt := range opts {
		if opt.SourceID == "lx-qq-only" {
			foundQQ = true
		}
	}
	if !foundQQ {
		t.Fatalf("expected merged NetEase song 7006 to probe QQ-only LX source, got %+v", opts)
	}

	// 2. Unmerged playlist NetEase track matching studio album via SameSongAcrossSources
	// also reaches the QQ-only LX source through FindAlternative.
	b2 := New(ne, qq)
	b2.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{
			Order:     []string{"lx-qq-only", "netease", "qq"},
			LXEnabled: true,
			LXSources: []lx.Entry{{ID: "lx-qq-only", Name: "仅QQLX", Enabled: true, BaseURL: srv.URL, Platforms: []string{lx.SourceQQ}}},
		}
	})
	b2.rememberNeteaseTrack(ncm.Track{
		ID:       7007,
		Name:     "愿与愁",
		Artists:  []ncm.Artist{{Name: "林俊杰"}},
		Album:    ncm.Album{Name: "愿与愁"},
		Duration: 232000,
	})
	opts2 := b2.ProbeAllTrackQualitiesStream(context.Background(), 7007, nil)
	var foundAltQQ bool
	for _, opt := range opts2 {
		if opt.SourceID == "lx-qq-only" {
			foundAltQQ = true
		}
	}
	if !foundAltQQ {
		t.Fatalf("expected unmerged NetEase song 7007 (single vs studio album) to match QQ and probe QQ-only LX source, got %+v", opts2)
	}
}
