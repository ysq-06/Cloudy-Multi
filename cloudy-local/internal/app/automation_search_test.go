package app

import (
	"slices"
	"strings"
	"testing"

	"netease-music-mygo/internal/netease"
)

func TestAutomationSearchArgs(t *testing.T) {
	if _, _, err := automationSearchArgs("   ", nil); err == nil {
		t.Fatal("expected error for blank query")
	}
	if _, _, err := automationSearchArgs(strings.Repeat("a", 513), nil); err == nil {
		t.Fatal("expected error for query over 512 bytes")
	}

	q, limit, err := automationSearchArgs("  Christmas Tree  ", nil)
	if err != nil || q != "Christmas Tree" || limit != 10 {
		t.Fatalf("default args = (%q, %d, %v), want (%q, 10, nil)", q, limit, err, "Christmas Tree")
	}

	_, limit, err = automationSearchArgs("test", map[string]any{"limit": float64(5)})
	if err != nil || limit != 5 {
		t.Fatalf("float64 limit = (%d, %v), want (5, nil)", limit, err)
	}

	_, limit, err = automationSearchArgs("test", map[string]any{"limit": float64(99)})
	if err != nil || limit != 30 {
		t.Fatalf("clamped limit = (%d, %v), want (30, nil)", limit, err)
	}

	_, limit, err = automationSearchArgs("test", map[string]any{"limit": float64(0)})
	if err != nil || limit != 10 {
		t.Fatalf("non-positive limit = (%d, %v), want (10, nil)", limit, err)
	}
}

func TestAutomationBoolArg(t *testing.T) {
	if automationBoolArg(nil, "shuffle") {
		t.Fatal("nil args should be false")
	}
	if !automationBoolArg(map[string]any{"shuffle": true}, "shuffle") {
		t.Fatal("expected true")
	}
	if automationBoolArg(map[string]any{"shuffle": "yes"}, "shuffle") {
		t.Fatal("non-bool should be false")
	}
}

// An exact name wins over names that only hold the query; several of
// either come back together, for the caller to refuse rather than guess.
func TestMatchUserPlaylists(t *testing.T) {
	lists := []netease.Playlist{
		{ID: 1, Name: "我的最爱歌单"},
		{ID: 2, Name: "最爱"},
		{ID: 3, Name: "跑步歌单"},
		{ID: 4, Name: "Chill"},
	}
	ids := func(pls []netease.Playlist) (out []int64) {
		for _, pl := range pls {
			out = append(out, pl.ID)
		}
		return out
	}
	for _, c := range []struct {
		query string
		want  []int64
	}{
		{"最爱", []int64{2}},
		{"chill", []int64{4}},
		{"跑步", []int64{3}},
		{"歌单", []int64{1, 3}},
		{"不存在", nil},
	} {
		if got := ids(matchUserPlaylists(lists, c.query)); !slices.Equal(got, c.want) {
			t.Errorf("matchUserPlaylists(%q) = %v, want %v", c.query, got, c.want)
		}
	}
}

func TestDescribeAutomationTrack(t *testing.T) {
	got := describeAutomationTrack(netease.Track{
		ID:       42,
		Name:     "Song",
		Duration: 180000,
		Artists:  []netease.Artist{{Name: "A"}, {Name: "B"}},
	})
	if got.ID != 42 || got.Name != "Song" || got.Artist != "A / B" || got.Duration != 180000 || got.Local {
		t.Fatalf("unexpected track description: %+v", got)
	}
}

func TestAutomationActionDescriptions(t *testing.T) {
	byName := map[string]string{}
	for _, a := range automationActions {
		byName[a.Name] = a.About
	}
	if !strings.Contains(byName["play_song"], "listening history") {
		t.Fatalf("play_song description missing listening history: %q", byName["play_song"])
	}
	if !strings.Contains(byName["play_playlist"], "replaces its queue") || !strings.Contains(byName["play_playlist"], "listening history") {
		t.Fatalf("play_playlist description missing queue/history note: %q", byName["play_playlist"])
	}
}
