package app

import (
	"context"
	"testing"

	"netease-music-mygo/internal/music"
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
	if len(menu.sub) != 2 {
		t.Fatalf("expected aggregated + unified tier groups in submenu, got %d groups", len(menu.sub))
	}
	if len(menu.sub[0]) != 2 || menu.sub[0][0].label != "320k · QQ 音乐" || menu.sub[0][1].label != "128k · 网易云音乐" {
		t.Fatalf("unexpected aggregated options: %+v", menu.sub[0])
	}
	if len(menu.sub[1]) != len(qualityLevels) {
		t.Fatalf("expected %d unified quality tiers, got %d", len(qualityLevels), len(menu.sub[1]))
	}

	// Selecting an aggregated option pins the route.
	menu.sub[0][0].do()
	st, err := b.Stream(context.Background(), 66842, "standard")
	if err != nil || st.URL != "http://cdn/qq-320.mp3" {
		t.Fatalf("expected pinned QQ stream after selecting aggregated option: st=%+v err=%v", st, err)
	}

	// Selecting unified standard tier clears the pin and syncs both Quality and QQQuality.
	menu.sub[1][0].do()
	if a.settings.Quality != "standard" || a.settings.QQQuality != "standard" {
		t.Fatalf("expected both Quality and QQQuality synced to standard, got %q / %q", a.settings.Quality, a.settings.QQQuality)
	}
}
