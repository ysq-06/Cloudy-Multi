package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

type stubAppSource struct {
	name          music.Source
	tracks        []music.Track
	streamURL     string
	servedQuality music.Quality
}

func (s *stubAppSource) Name() music.Source { return s.name }
func (s *stubAppSource) Search(_ context.Context, _ string, _ music.Kind, _ int) ([]music.Track, error) {
	return s.tracks, nil
}
func (s *stubAppSource) Stream(_ context.Context, _ music.Track, _ music.Quality) (*music.Stream, error) {
	return &music.Stream{URL: s.streamURL, Format: "mp3", Quality: s.servedQuality}, nil
}
func (s *stubAppSource) Lyrics(_ context.Context, _ music.Track) (*music.Lyrics, error) {
	return &music.Lyrics{}, nil
}
func (s *stubAppSource) Playlists(_ context.Context) ([]music.Playlist, error) {
	return nil, music.ErrNotSupported
}
func (s *stubAppSource) PlaylistTracks(_ context.Context, _ music.Playlist) ([]music.Track, error) {
	return nil, music.ErrNotSupported
}

func TestAggregatedQualityMenuAndDefaultBestMatch(t *testing.T) {
	if !defaultSettings().LXQualityBestMatch {
		t.Fatal("expected LXQualityBestMatch enabled by default")
	}

	oldBridge := multiBridge
	ne := &stubAppSource{
		name:          "netease",
		tracks:        []music.Track{{Source: "netease", ID: "66842", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamURL:     "http://cdn/ne-128.mp3",
		servedQuality: music.QualityStandard,
	}
	qqP := &stubAppSource{
		name:          "qq",
		tracks:        []music.Track{{Source: "qq", ID: "001qq10", Name: "十年", Artists: []string{"陈奕迅"}}},
		streamURL:     "http://cdn/qq-320.mp3",
		servedQuality: music.QualityHigh,
	}
	b := multi.New(ne, qqP)
	multiBridge = b
	t.Cleanup(func() { multiBridge = oldBridge })

	if _, err := b.SearchPage("十年", netease.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	opts := b.ProbeTrackQualities(context.Background(), 66842, "lossless")
	if len(opts) != 2 {
		t.Fatalf("expected 2 probed options, got %d: %+v", len(opts), opts)
	}

	a := newTestApp()
	a.settings = defaultSettings()
	tr := &netease.Track{ID: 66842, Name: "十年"}
	menu := a.qualityAction(tr)
	if len(menu.sub) != 1 || len(menu.sub[0]) != len(qualityLevels) {
		t.Fatalf("expected 1 unified tier group with %d tiers, got %d groups", len(qualityLevels), len(menu.sub))
	}

	var exhighRow *menuAction
	var standardRow *menuAction
	for i := range menu.sub[0] {
		row := &menu.sub[0][i]
		switch row.label {
		case "极高（320k）":
			exhighRow = row
		case "标准（128k）":
			standardRow = row
		}
	}
	if exhighRow == nil || len(exhighRow.hoverSub) != 1 || len(exhighRow.hoverSub[0]) != 1 || exhighRow.hoverSub[0][0].label != "QQ 音乐" {
		t.Fatalf("expected QQ 音乐 in exhigh hoverSub, got %+v", exhighRow)
	}
	if standardRow == nil || len(standardRow.hoverSub) != 1 || len(standardRow.hoverSub[0]) != 1 || standardRow.hoverSub[0][0].label != "网易云音乐" {
		t.Fatalf("expected 网易云音乐 in standard hoverSub, got %+v", standardRow)
	}

	// Direct click on a tier selects its highest-priority available source.
	exhighRow.do()
	st, err := b.Stream(context.Background(), 66842, "standard")
	if err != nil || st.URL != "http://cdn/qq-320.mp3" {
		t.Fatalf("expected pinned QQ stream after clicking exhigh tier: st=%+v err=%v", st, err)
	}

	// Hover source submenu click pins that specific source.
	standardRow.hoverSub[0][0].do()
	st, err = b.Stream(context.Background(), 66842, "exhigh")
	if err != nil || st.URL != "http://cdn/ne-128.mp3" {
		t.Fatalf("expected pinned NetEase stream after selecting hoverSub item: st=%+v err=%v", st, err)
	}

	// Selecting an unprobed tier clears the pin and syncs both Quality and QQQuality.
	var unprobedHigher *menuAction
	for i := range menu.sub[0] {
		if menu.sub[0][i].label == "较高（192k）" {
			unprobedHigher = &menu.sub[0][i]
			break
		}
	}
	if unprobedHigher == nil {
		t.Fatal("missing 较高（192k） row")
	}
	unprobedHigher.do()
	if a.settings.Quality != "higher" || a.settings.QQQuality != "exhigh" {
		t.Fatalf("expected Quality=higher QQQuality=exhigh, got %q / %q", a.settings.Quality, a.settings.QQQuality)
	}

	// Verify liveSub refreshes dynamically and LastRoute seeds hoverSub immediately even without probe cache.
	if menu.liveSub == nil {
		t.Fatal("expected non-nil liveSub for qualityAction")
	}
	b.PinTrackSource(66842, "qq", "exhigh")
	if _, err := b.Stream(context.Background(), 66842, "exhigh"); err != nil {
		t.Fatal(err)
	}
	b.ClearSkippedSources(66842) // clears probe cache while LastRoute remains
	seeded := a.qualityAction(tr)
	var exhighSeeded *menuAction
	for i := range seeded.sub[0] {
		if seeded.sub[0][i].label == "极高（320k）" {
			exhighSeeded = &seeded.sub[0][i]
			break
		}
	}
	if exhighSeeded == nil || len(exhighSeeded.hoverSub) == 0 || exhighSeeded.hoverSub[0][0].label != "QQ 音乐" {
		t.Fatalf("expected LastRoute to seed hoverSub before probe completes, got %+v", exhighSeeded)
	}
	b.ProbeTrackQualities(context.Background(), 66842, "hires")
	liveGroups := menu.liveSub()
	var liveStd *menuAction
	for i := range liveGroups[0] {
		if liveGroups[0][i].label == "标准（128k）" {
			liveStd = &liveGroups[0][i]
			break
		}
	}
	if liveStd == nil || len(liveStd.hoverSub) == 0 || liveStd.hoverSub[0][0].label != "网易云音乐" {
		t.Fatalf("expected liveSub to reflect freshly probed sources, got %+v", liveStd)
	}

	// Verify ProbeAllTrackQualities populates full cache even when invoked directly after partial probe.
	b.ClearSkippedSources(66842)
	b.ProbeTrackQualities(context.Background(), 66842, "exhigh")
	if b.HasFullTrackQualityProbe(66842) {
		t.Fatal("expected HasFullTrackQualityProbe false after partial probe")
	}
	b.ProbeAllTrackQualities(context.Background(), 66842)
	if !b.HasFullTrackQualityProbe(66842) {
		t.Fatal("expected HasFullTrackQualityProbe true after ProbeAllTrackQualities")
	}
}

func TestEnsureTrackQualityProbeDoesNotRestartImmediate(t *testing.T) {
	oldBridge := multiBridge
	ne := &stubAppSource{
		name:          "netease",
		tracks:        []music.Track{{Source: "netease", ID: "66899", Name: "不闪烁", Artists: []string{"测试"}}},
		streamURL:     "http://cdn/ok.mp3",
		servedQuality: music.QualityHigh,
	}
	b := multi.New(ne)
	multiBridge = b
	t.Cleanup(func() { multiBridge = oldBridge })

	if _, err := b.SearchPage("不闪烁", netease.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	var mu sync.Mutex
	done := make(chan struct{})
	var doneOnce sync.Once
	a.probePost = func(fn func()) {
		mu.Lock()
		fn()
		finished := !a.probingTracks[66899]
		mu.Unlock()
		if finished {
			doneOnce.Do(func() { close(done) })
		}
	}

	// Start delayed probe, then escalate once when menu opens.
	a.ensureTrackQualityProbe(66899)
	seqAfterDelay := a.probeSeq
	if a.probeImmediate {
		t.Fatal("expected delayed probe not to set probeImmediate")
	}

	a.ensureTrackQualityProbeNow(66899)
	seqImmediate := a.probeSeq
	if seqImmediate <= seqAfterDelay || !a.probeImmediate {
		t.Fatalf("expected escalation to increment probeSeq (%d -> %d) and set probeImmediate", seqAfterDelay, seqImmediate)
	}

	// Subsequent redraws calling ensureTrackQualityProbeNow must NOT cancel or restart the active immediate probe.
	for i := 0; i < 5; i++ {
		a.ensureTrackQualityProbeNow(66899)
		if a.probeSeq != seqImmediate {
			t.Fatalf("repeated ensureTrackQualityProbeNow restarted probe (%d -> %d)", seqImmediate, a.probeSeq)
		}
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for immediate probe completion")
	}
	if a.probeImmediate {
		t.Fatal("expected probeImmediate cleared after completion")
	}
}
