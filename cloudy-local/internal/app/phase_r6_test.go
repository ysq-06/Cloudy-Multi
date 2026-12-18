package app

import (
	"context"
	"testing"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
	"netease-music-mygo/internal/testmusic"
)

type qqSuggestStub struct {
	testmusic.Source
	words []string
}

func (s *qqSuggestStub) Suggest(context.Context, string) ([]string, error) {
	return s.words, nil
}

func TestPhaseR6QQRefSourceThreadsAndSuggest(t *testing.T) {
	c := qq.New("")
	rs := c.AsMusicSource()
	if rs.Ext() == nil || rs.Ext().Threads == nil {
		t.Fatal("qq.RefSource.Ext().Threads must be non-nil")
	}

	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()
	sources.Set(&accountStandIn{Source: testmusic.Source{ID: accountSource}})
	sources.Set(&qqSuggestStub{
		Source: testmusic.Source{ID: "qq"},
		words:  []string{"七里香", "稻香"},
	})

	sug, err := sourceSuggestions("周杰伦")
	if err != nil {
		t.Fatalf("sourceSuggestions error: %v", err)
	}
	if len(sug.Tracks) != 2 || sug.Tracks[0].Name != "七里香" || sug.Tracks[1].Source != "qq" {
		t.Fatalf("expected QQ suggestions merged into Tracks, got %+v", sug)
	}
}

func TestPhaseR6RegistrySubscribePersistence(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()

	a.addV12Registry("https://example.com/plugins.json")
	a.addV12Registry("https://example.com/plugins.json")
	if len(a.settings.V12PluginRegistries) != 1 {
		t.Fatalf("expected deduplicated registry list, got %v", a.settings.V12PluginRegistries)
	}

	a.removeV12Registry("https://example.com/plugins.json")
	if len(a.settings.V12PluginRegistries) != 0 {
		t.Fatalf("expected empty registry list after remove, got %v", a.settings.V12PluginRegistries)
	}

	a.addV12Registry("ftp://invalid")
	if a.v12UI.regErr == "" || len(a.settings.V12PluginRegistries) != 0 {
		t.Fatalf("expected invalid registry URL rejection, err=%q list=%v", a.v12UI.regErr, a.settings.V12PluginRegistries)
	}
}
