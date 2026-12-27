package app

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/testmusic"
)

type raceStubSource struct {
	testmusic.Source
	searchDelay time.Duration
	streamDelay time.Duration
	streamOut   *music.Stream
	track       music.Track
	inFlight    *atomic.Int32
	maxSeen     *atomic.Int32
	searchCalls atomic.Int32
	canceled    atomic.Bool
}

func (s *raceStubSource) Info() music.Info  { return music.Info{ID: s.ID, Name: s.ID} }
func (s *raceStubSource) Can(w string) bool { return w == "search" || w == "stream" }

func (s *raceStubSource) enter() func() {
	if s.inFlight == nil {
		return func() {}
	}
	cur := s.inFlight.Add(1)
	for {
		prev := s.maxSeen.Load()
		if cur <= prev || s.maxSeen.CompareAndSwap(prev, cur) {
			break
		}
	}
	return func() { s.inFlight.Add(-1) }
}

func (s *raceStubSource) Search(ctx context.Context, _ string, _ music.SearchKind, _, _ int) (*music.SearchResult, error) {
	s.searchCalls.Add(1)
	done := s.enter()
	defer done()
	if s.searchDelay > 0 {
		select {
		case <-time.After(s.searchDelay):
		case <-ctx.Done():
			s.canceled.Store(true)
			return nil, ctx.Err()
		}
	}
	return &music.SearchResult{Tracks: []music.Track{s.track}}, nil
}

func (s *raceStubSource) Stream(ctx context.Context, _ string, _ string) (*music.Stream, error) {
	done := s.enter()
	defer done()
	if s.streamDelay > 0 {
		select {
		case <-time.After(s.streamDelay):
		case <-ctx.Done():
			s.canceled.Store(true)
			return nil, ctx.Err()
		}
	}
	if s.streamOut == nil {
		return nil, music.ErrNoStream
	}
	return s.streamOut, nil
}

func TestFallbackMediaBoundedRaceAndNoQualityDowngrade(t *testing.T) {
	withSources(t)
	prevConc := maxFallbackConcurrency
	prevPrimary := primaryStreamTimeout
	prevSearch := fallbackSearchTimeout
	prevStream := fallbackStreamTimeout
	prevBudget := fallbackRaceBudget
	maxFallbackConcurrency = 2
	primaryStreamTimeout = 300 * time.Millisecond
	fallbackSearchTimeout = 800 * time.Millisecond
	fallbackStreamTimeout = 800 * time.Millisecond
	fallbackRaceBudget = 1500 * time.Millisecond
	t.Cleanup(func() {
		maxFallbackConcurrency = prevConc
		primaryStreamTimeout = prevPrimary
		fallbackSearchTimeout = prevSearch
		fallbackStreamTimeout = prevStream
		fallbackRaceBudget = prevBudget
	})

	var inFlight, maxSeen atomic.Int32
	primary := music.Track{Source: music.NetEase, ID: "100", Name: "七里香", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 299000}

	// Primary fails immediately.
	sources.Set(&raceStubSource{
		Source: testmusic.Source{ID: music.NetEase},
	})
	// Fast low-quality source should NOT force a quality downgrade.
	lowSrc := &raceStubSource{
		Source:    testmusic.Source{ID: "alpha"},
		track:     music.Track{Source: "alpha", ID: "a1", Name: "七里香", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 299000},
		streamOut: &music.Stream{URL: "https://cdn.example/low.mp3", Type: "mp3", BitRate: 128000},
		inFlight:  &inFlight, maxSeen: &maxSeen,
	}
	// Very slow source should be canceled once target lossless arrives.
	slowSrc := &raceStubSource{
		Source:      testmusic.Source{ID: "beta"},
		searchDelay: 900 * time.Millisecond,
		track:       music.Track{Source: "beta", ID: "b1", Name: "七里香", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 299000},
		streamOut:   &music.Stream{URL: "https://cdn.example/slow.flac", Type: "flac"},
		inFlight:    &inFlight, maxSeen: &maxSeen,
	}
	// Medium-fast lossless source wins cleanly!
	winSrc := &raceStubSource{
		Source:      testmusic.Source{ID: "qq"},
		searchDelay: 40 * time.Millisecond,
		track:       music.Track{Source: "qq", ID: "q1", Name: "七里香", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 299000},
		streamOut:   &music.Stream{URL: "https://cdn.example/win.flac", Type: "flac"},
		inFlight:    &inFlight, maxSeen: &maxSeen,
	}
	// Extra source to exercise bounded concurrency semaphore.
	extraSrc := &raceStubSource{
		Source:      testmusic.Source{ID: "gamma"},
		searchDelay: 600 * time.Millisecond,
		track:       music.Track{Source: "gamma", ID: "g1", Name: "七里香", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 299000},
		streamOut:   &music.Stream{URL: "https://cdn.example/gamma.flac", Type: "flac"},
		inFlight:    &inFlight, maxSeen: &maxSeen,
	}
	sources.Set(lowSrc)
	sources.Set(slowSrc)
	sources.Set(winSrc)
	sources.Set(extraSrc)

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CrossSourceFallback = true
	a.settings.LXQualityBestMatch = true
	a.pl = player.New(func(fn func()) { fn() })
	a.pl.Cue([]music.Track{primary})

	fm := &fallbackMedia{app: a}
	start := time.Now()
	st, err := fm.Stream(context.Background(), primary.Ref(), "lossless")
	elapsed := time.Since(start)
	if err != nil || st == nil || st.URL != "https://cdn.example/win.flac" {
		t.Fatalf("expected winning lossless stream, got st=%+v err=%v", st, err)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("expected fast early return without waiting for slow sources, elapsed=%v", elapsed)
	}
	if maxSeen.Load() > 2 {
		t.Fatalf("concurrency exceeded cap=2: maxSeen=%d", maxSeen.Load())
	}

	// Second call must hit routeCache directly without searching winSrc again!
	prevSearches := winSrc.searchCalls.Load()
	st2, err := fm.Stream(context.Background(), primary.Ref(), "lossless")
	if err != nil || st2 == nil || st2.URL != "https://cdn.example/win.flac" {
		t.Fatalf("expected cached route hit, got st=%+v err=%v", st2, err)
	}
	if winSrc.searchCalls.Load() != prevSearches {
		t.Fatalf("expected routeCache hit to skip search (before=%d after=%d)", prevSearches, winSrc.searchCalls.Load())
	}
}

func TestFallbackMediaSourceCooldownSkipsDeadSources(t *testing.T) {
	fm := &fallbackMedia{}
	oldThresh, oldCooldown := sourceFailThreshold, sourceCooldownDuration
	sourceFailThreshold = 2
	sourceCooldownDuration = 5 * time.Minute
	t.Cleanup(func() {
		sourceFailThreshold = oldThresh
		sourceCooldownDuration = oldCooldown
	})

	fm.recordSourceFailure("lx.dead")
	if fm.isSourceCooling("lx.dead") {
		t.Fatal("single failure must not trip cooldown when threshold=2")
	}
	fm.recordSourceFailure("lx.dead")
	if !fm.isSourceCooling("lx.dead") {
		t.Fatal("second failure should trip cooldown")
	}
	fm.recordSourceSuccess("lx.dead")
	if fm.isSourceCooling("lx.dead") {
		t.Fatal("success should reset cooldown")
	}
}

// A trial must never survive as the best available stream, even on a cached route.
func TestFallbackMediaRejectsTrialRoutes(t *testing.T) {
	withSources(t)
	tr := music.Track{Source: "alpha", ID: "1", Name: "Example", Artists: []music.Artist{{Name: "Artist"}}, Duration: 240000}
	trial := &music.Stream{URL: "https://cdn.example/preview/test.mp3", Type: "mp3", BitRate: 128000}
	sources.Set(&raceStubSource{Source: testmusic.Source{ID: "alpha"}, streamOut: trial})
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CrossSourceFallback = true
	a.settings.LXQualityBestMatch = true
	a.pl.Cue([]music.Track{tr})
	m := &fallbackMedia{app: a}
	m.setCachedRoute(tr.Ref(), cachedRoute{sourceID: "alpha", trackID: "1", level: "lossless"})
	alt := tr
	alt.Source = "beta"
	peer := &raceStubSource{Source: testmusic.Source{ID: "beta"}, track: alt, streamOut: trial}
	sources.Set(peer)
	resolve := func() (*music.Stream, error) { return m.Stream(context.Background(), tr.Ref(), "lossless") }
	if st, err := resolve(); err == nil || st != nil {
		t.Fatalf("trial-only result: %v %v", st, err)
	}
	if _, ok := m.getCachedRoute(tr.Ref()); ok {
		t.Fatal("trial route retained")
	}
	peer.streamOut = &music.Stream{URL: "https://cdn.example/full.flac?preview=false&trial=0", Type: "flac"}
	if st, err := resolve(); err != nil || st == nil || st.URL != peer.streamOut.URL {
		t.Fatalf("full fallback: %v %v", st, err)
	}
	a.settings.CrossSourceFallback = false
	if st, err := resolve(); err == nil || st != nil {
		t.Fatalf("direct trial: %v %v", st, err)
	}
}

// With one slot the first eligible source in the user's order wins without starting the next.
func TestFallbackMediaHonorsSourceOrder(t *testing.T) {
	withSources(t)
	prev := maxFallbackConcurrency
	maxFallbackConcurrency = 1
	defer func() { maxFallbackConcurrency = prev }()
	tr := music.Track{Source: music.NetEase, ID: "1", Name: "Example", Artists: []music.Artist{{Name: "Artist"}}, Duration: 240000}
	sources.Set(&raceStubSource{Source: testmusic.Source{ID: tr.Source}})
	add := func(id string) *raceStubSource {
		alt := tr
		alt.Source = id
		src := &raceStubSource{Source: testmusic.Source{ID: id}, track: alt, streamOut: &music.Stream{URL: "https://cdn.example/" + id + ".flac", Type: "flac"}}
		sources.Set(src)
		return src
	}
	second, first := add("alpha"), add("beta")
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CrossSourceFallback = true
	a.settings.SourceOrder = []string{"beta", "alpha"}
	a.pl.Cue([]music.Track{tr})
	m := &fallbackMedia{app: a}
	st, err := m.Stream(context.Background(), tr.Ref(), "lossless")
	if err != nil || st == nil || st.URL != first.streamOut.URL || second.searchCalls.Load() != 0 {
		t.Fatalf("priority ignored: %v %v", st, err)
	}
}

type errStreamSource struct {
	testmusic.Source
	err error
}

func (s *errStreamSource) Info() music.Info  { return music.Info{ID: s.ID, Name: s.ID} }
func (s *errStreamSource) Can(w string) bool { return w == "stream" }
func (s *errStreamSource) Stream(context.Context, string, string) (*music.Stream, error) {
	return nil, s.err
}

func TestLXFallbackStepsDownWhenLosslessFails(t *testing.T) {
	oldVerify := lx.VerifyStreamURL
	lx.VerifyStreamURL = func(_ context.Context, rawURL string) (string, string, int64, error) {
		if strings.HasSuffix(rawURL, ".flac") {
			return rawURL, "flac", 30_000_000, nil
		}
		return rawURL, "mp3", 9_600_000, nil
	}
	defer func() { lx.VerifyStreamURL = oldVerify }()

	stepDownScript := `
lx.send(lx.EVENT_NAMES.inited, {sources:{tx:{qualitys:['128k','320k','flac'],actions:['musicUrl']}}});
lx.on(lx.EVENT_NAMES.request, ({source, info}) => {
	if (source === 'tx' && info.type === 'flac') return Promise.reject(new Error('no flac'));
	return Promise.resolve('https://cdn.example/stepdown-' + info.type + '.mp3');
});
`
	flacScript := `
lx.send(lx.EVENT_NAMES.inited, {sources:{tx:{qualitys:['128k','320k','flac'],actions:['musicUrl']}}});
lx.on(lx.EVENT_NAMES.request, ({source, info}) => {
	return new Promise((resolve) => setTimeout(() => resolve('https://cdn.example/full-' + info.type + '.flac'), 40));
});
`
	primary := music.Track{Source: "qq", ID: "0039MnYb0qxYhV|media", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 240000}

	t.Run("steps-down-to-320k", func(t *testing.T) {
		withSources(t)
		sources.Set(&errStreamSource{Source: testmusic.Source{ID: "qq"}, err: music.ErrSignIn})
		sources.Set(lx.NewRefSource(lx.Entry{ID: "stepdown", Name: "stepdown", Enabled: true, Script: stepDownScript}))
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.CrossSourceFallback = true
		a.settings.LXQualityBestMatch = true
		a.pl = player.New(func(fn func()) { fn() })
		a.pl.Cue([]music.Track{primary})
		fm := &fallbackMedia{app: a}
		st, err := fm.Stream(context.Background(), primary.Ref(), "lossless")
		if err != nil || st == nil || st.URL != "https://cdn.example/stepdown-320k.mp3" {
			t.Fatalf("expected stepped-down 320k stream, got st=%+v err=%v", st, err)
		}
	})

	t.Run("prefers-flac-over-stepped-down-320k", func(t *testing.T) {
		withSources(t)
		sources.Set(&errStreamSource{Source: testmusic.Source{ID: "qq"}, err: music.ErrSignIn})
		sources.Set(lx.NewRefSource(lx.Entry{ID: "stepdown", Name: "stepdown", Enabled: true, Script: stepDownScript}))
		sources.Set(lx.NewRefSource(lx.Entry{ID: "flac", Name: "flac", Enabled: true, Script: flacScript}))
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.CrossSourceFallback = true
		a.settings.LXQualityBestMatch = true
		a.pl = player.New(func(fn func()) { fn() })
		a.pl.Cue([]music.Track{primary})
		fm := &fallbackMedia{app: a}
		st, err := fm.Stream(context.Background(), primary.Ref(), "lossless")
		if err != nil || st == nil || st.URL != "https://cdn.example/full-flac.flac" {
			t.Fatalf("expected flac winner over stepped-down 320k, got st=%+v err=%v", st, err)
		}
	})
}

func TestSignInPrimaryWithFailedFallbackReportsReason(t *testing.T) {
	withSources(t)
	primary := music.Track{Source: "qq", ID: "0039MnYb0qxYhV", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 240000}
	sources.Set(&errStreamSource{Source: testmusic.Source{ID: "qq"}, err: music.ErrSignIn})
	sources.Set(&raceStubSource{Source: testmusic.Source{ID: "backup"}, track: music.Track{Source: "backup", ID: "b1", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 240000}})

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CrossSourceFallback = true
	a.pl = player.New(func(fn func()) { fn() })
	a.pl.Cue([]music.Track{primary})
	fm := &fallbackMedia{app: a}

	_, err := fm.Stream(context.Background(), primary.Ref(), "lossless")
	if !errors.Is(err, music.ErrSignIn) {
		t.Fatalf("expected errors.Is(ErrSignIn), got %v", err)
	}
	const wantReason = "QQ 音乐未登录，且备用音源均不可用"
	if got := music.Reason(err); got != wantReason {
		t.Fatalf("reason=%q, want %q", got, wantReason)
	}

	a.settings.CrossSourceFallback = false
	_, err = fm.Stream(context.Background(), primary.Ref(), "lossless")
	if !errors.Is(err, music.ErrSignIn) {
		t.Fatalf("fallback off: expected errors.Is(ErrSignIn), got %v", err)
	}
	if got := music.Reason(err); got != "" {
		t.Fatalf("fallback off: expected empty reason, got %q", got)
	}
}

func TestSafeRouteReasonsRedactsURLs(t *testing.T) {
	got := safeRouteReasons([]string{
		"qq=sign in first",
		`lx.a=lx: 音频流不可播 (Get "http://106.0.55.102/secret?key=abc123": context deadline exceeded)`,
		"lx.b=lx: 检测到试听片段，已跳过 (no permission)",
		"lx.c=lx: HTTP 404",
		"lx.d=此脚本未声明该档音质",
		"lx.e=preview",
	})
	want := "qq=signIn; lx.a=timeout; lx.b=trial; lx.c=http404; lx.d=tierUnsupported; lx.e=preview"
	if got != want {
		t.Fatalf("safeRouteReasons=%q, want %q", got, want)
	}
	if strings.Contains(got, "106.0.55.102") || strings.Contains(got, "abc123") {
		t.Fatalf("leaked URL/key in %q", got)
	}
}
