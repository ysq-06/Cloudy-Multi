package app

import (
	"context"
	"testing"

	"netease-music-mygo/internal/music"
	v12plugin "netease-music-mygo/internal/plugin"
)

type stubSearchStreamSource struct {
	music.Source
	id string
}

func (s stubSearchStreamSource) Info() music.Info {
	return music.Info{ID: s.id, Name: s.id}
}
func (s stubSearchStreamSource) Can(cap string) bool { return cap == "search" || cap == "stream" }
func (s stubSearchStreamSource) Search(context.Context, string, music.SearchKind, int, int) (*music.SearchResult, error) {
	return &music.SearchResult{}, nil
}
func (s stubSearchStreamSource) Stream(context.Context, string, string) (*music.Stream, error) {
	return nil, music.ErrNoStream
}

func TestAllDynamicHostsUnset(t *testing.T) {
	if !allDynamicHostsUnset([]string{"{setting:server}"}, func(string) string { return "" }) {
		t.Fatal("expected empty {setting:server} to be unconfigured")
	}
	if allDynamicHostsUnset([]string{"{setting:server}"}, func(string) string { return "http://nas:5666" }) {
		t.Fatal("expected configured {setting:server} not to be unconfigured")
	}
	if allDynamicHostsUnset([]string{"api.example.com", "{setting:server}"}, func(string) string { return "" }) {
		t.Fatal("expected mixed static+dynamic hosts not to be treated as unconfigured")
	}
	if allDynamicHostsUnset(nil, nil) {
		t.Fatal("expected empty host list not to be unconfigured")
	}
}

func TestFallbackCandidateSourcesSkipNeedsSetup(t *testing.T) {
	withSources(t)
	sources.Set(stubSearchStreamSource{id: "fnos-test"})
	sources.Set(stubSearchStreamSource{id: "ok-test"})

	a := newTestApp()
	a.settings = defaultSettings()
	m := a.ensureMediaBridge()

	// Dynamic runtime setup error removes source from candidate pool immediately.
	m.markSourceNeedsSetup("fnos-test")
	for _, s := range m.candidateSources("qq") {
		if s.Info().ID == "fnos-test" {
			t.Fatal("expected fnos-test excluded after markSourceNeedsSetup")
		}
	}

	// Changing plugin config clears needsSetup so it re-enters immediately.
	a.setV12PluginConfig("fnos-test", "server", "http://127.0.0.1:5666")
	found := false
	for _, s := range m.candidateSources("qq") {
		if s.Info().ID == "fnos-test" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected fnos-test back in candidate pool after config update")
	}

	if !isSetupErrorText("fnos:search=请先在插件设置中填写飞牛 NAS 地址") {
		t.Fatal("expected Chinese setup message recognized")
	}
	if !isSetupErrorText("demo=" + music.ErrSetup.Error()) {
		t.Fatal("expected ErrSetup message recognized")
	}
	_ = v12plugin.StatusEnabled
}
