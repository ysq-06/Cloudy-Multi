package app

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/testmusic"
)

type fallbackStubSource struct {
	testmusic.Source
	displayName string
	searchRes   *music.SearchResult
	streamErr   error
	streamOut   *music.Stream
}

func (s *fallbackStubSource) Info() music.Info {
	return music.Info{ID: s.ID, Name: s.displayName}
}

func (s *fallbackStubSource) Can(what string) bool {
	return what == "search" || what == "stream"
}

func (s *fallbackStubSource) Search(context.Context, string, music.SearchKind, int, int) (*music.SearchResult, error) {
	if s.searchRes != nil {
		return s.searchRes, nil
	}
	return &music.SearchResult{}, nil
}

func (s *fallbackStubSource) Stream(context.Context, string, string) (*music.Stream, error) {
	if s.streamErr != nil {
		return nil, s.streamErr
	}
	if s.streamOut != nil {
		return s.streamOut, nil
	}
	return nil, music.ErrNoStream
}

func TestFallbackMediaStream(t *testing.T) {
	withSources(t)

	neSrc := &fallbackStubSource{
		Source:      testmusic.Source{ID: music.NetEase},
		displayName: "网易云音乐",
		streamErr:   music.ErrNoCopyright,
	}
	qqSrc := &fallbackStubSource{
		Source:      testmusic.Source{ID: "qq"},
		displayName: "QQ 音乐",
		searchRes: &music.SearchResult{
			Tracks: []music.Track{
				{Source: "qq", ID: "wrong-1", Name: "完全不相关", Artists: []music.Artist{{Name: "别人"}}, Duration: 210000},
				{Source: "qq", ID: "qq-hit", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269000},
			},
		},
		streamOut: &music.Stream{URL: "https://cdn.example.invalid/qq-hit.flac", Type: "flac"},
	}
	sources.Set(neSrc)
	sources.Set(qqSrc)

	a := newTestApp()
	a.settings = defaultSettings()
	a.pl = player.New(func(fn func()) { fn() })
	primary := music.Track{
		Source:      music.NetEase,
		ID:          "186016",
		Name:        "晴天",
		Artists:     []music.Artist{{Name: "周杰伦"}},
		Duration:    269000,
		Unavailable: true,
	}
	a.pl.Cue([]music.Track{primary})
	fm := &fallbackMedia{app: a}

	a.settings.CrossSourceFallback = true
	st, err := fm.Stream(context.Background(), primary.Ref(), "lossless")
	if err != nil || st == nil || st.URL != "https://cdn.example.invalid/qq-hit.flac" {
		t.Fatalf("expected QQ fallback stream, got st=%+v err=%v", st, err)
	}

	a.settings.CrossSourceFallback = false
	if _, err := fm.Stream(context.Background(), primary.Ref(), "lossless"); err == nil {
		t.Fatal("expected error when CrossSourceFallback is disabled")
	}
}

func TestSearchableSourcesOrdering(t *testing.T) {
	withSources(t)
	sources.Set(&fallbackStubSource{Source: testmusic.Source{ID: "kugou"}, displayName: "酷狗音乐"})
	sources.Set(&fallbackStubSource{Source: testmusic.Source{ID: "qq"}, displayName: "QQ 音乐"})
	sources.Set(&fallbackStubSource{Source: testmusic.Source{ID: music.NetEase}, displayName: "网易云音乐"})
	sources.Set(&testmusic.Source{ID: music.Local})

	got := searchableSources()
	ids := make([]string, len(got))
	for i, s := range got {
		ids[i] = s.Info().ID
	}
	want := []string{music.NetEase, "qq", "kugou"}
	if !slices.Equal(ids, want) {
		t.Fatalf("searchableSources ids = %v, want %v", ids, want)
	}
}

func TestV12PluginConfigPersistence(t *testing.T) {
	withSources(t)
	tmp := t.TempDir()
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")

	if err := a.initV12PluginsSync(); err != nil {
		t.Fatalf("initV12PluginsSync: %v", err)
	}
	t.Cleanup(a.stopV12Plugins)

	a.setV12PluginConfig(officialMultisourcePluginID, "enableKugou", true)
	if a.settings.V12PluginConfigs[officialMultisourcePluginID]["enableKugou"] != true {
		t.Fatal("expected enableKugou persisted in V12PluginConfigs")
	}
	loaded := loadSettingsFrom(a.settings.path)
	if loaded.V12PluginConfigs[officialMultisourcePluginID]["enableKugou"] != true {
		t.Fatal("expected enableKugou reloaded from settings.json")
	}
}
