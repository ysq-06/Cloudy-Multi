package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"netease-music-mygo/internal/music"
)

func TestAutomationSearchArgs(t *testing.T) {
	if _, _, err := automationSearchArgs("   ", nil); err == nil || !strings.HasPrefix(err.Error(), "invalid_args:") {
		t.Fatalf("blank query: %v", err)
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
	lists := []music.Playlist{
		{ID: "0001", Name: "我的最爱歌单"},
		{ID: "2", Name: "最爱"},
		{ID: "3", Name: "跑步歌单"},
		{ID: "a:4", Name: "Chill"},
	}
	ids := func(pls []music.Playlist) (out []string) {
		for _, pl := range pls {
			out = append(out, pl.ID)
		}
		return out
	}
	for _, c := range []struct {
		query string
		want  []string
	}{
		{"最爱", []string{"2"}},
		{"chill", []string{"a:4"}},
		{"跑步", []string{"3"}},
		{"歌单", []string{"0001", "3"}},
		{"不存在", nil},
	} {
		if got := ids(matchUserPlaylists(lists, c.query)); !slices.Equal(got, c.want) {
			t.Errorf("matchUserPlaylists(%q) = %v, want %v", c.query, got, c.want)
		}
	}
}

// A track goes out with its source and its ID as strings, the ID as it is,
// and a ref as two strings, not as its Key.
func TestDescribeAutomationTrack(t *testing.T) {
	got, err := json.Marshal(describeAutomationTrack(music.Track{
		Source: "demo", ID: "9007199254740993", EpisodeID: "e:01",
		Name:     "Song",
		Duration: 180000,
		Artists:  []music.Artist{{Name: "A"}, {Name: "B"}},
	}))
	want := `{"source":"demo","id":"9007199254740993","episode_id":"e:01","name":"Song","artist":"A / B","duration_ms":180000,"local":false}`
	if err != nil || string(got) != want {
		t.Fatalf("track = %s, %v\nwant %s", got, err, want)
	}
	ref, err := json.Marshal(refOf(music.Ref{Source: "demo", ID: "a:b/0007"}))
	if err != nil || string(ref) != `{"source":"demo","id":"a:b/0007"}` || refOf(music.Ref{Source: "demo"}) != nil {
		t.Fatalf("ref = %s, %v", ref, err)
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
