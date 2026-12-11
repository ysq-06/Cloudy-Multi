package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

func TestAggregateSuggestionsDedupRankAndReserve(t *testing.T) {
	n := netease.Suggestions{Songs: []netease.Track{{ID: 1, Name: " hello "}}, Artists: []netease.Artist{{ID: 2, Name: "Hello"}}}
	for i := 3; i <= 10; i++ {
		n.Songs = append(n.Songs, netease.Track{ID: int64(i), Name: fmt.Sprintf("hello %d", i)})
	}
	n.Order = []string{"artists"}
	lists := [2][]suggestion{suggestionList(n), qqSuggestionList([]string{"HELLO", "不同词"})}
	got := mergeSuggestions(suggestQuery{multi.ModeAll, "hello"}, lists)
	if len(got) != 10 || got[0].route.page != pageArtist {
		t.Fatalf("bad aggregate: %+v", got)
	}
	var words, qq int
	for _, s := range got {
		if s.route.page == pageSearch && suggestWord(s.route.query) == "hello" {
			words++
		}
		if s.route.page == pageSearch && s.name == "不同词" && s.kind == "关键词" {
			qq++
		}
	}
	if words != 1 || qq != 1 {
		t.Fatalf("bad dedup/quota: %+v", got)
	}
}

func TestSuggestionSourceRoutingAndFailureIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ncm := func(context.Context, string) (netease.Suggestions, error) {
		return netease.Suggestions{Songs: []netease.Track{{ID: 1, Name: "网易夹具"}}}, nil
	}
	qq := func(context.Context, string) ([]string, error) { return []string{"QQ夹具", "A"}, nil }
	noNCM := func(context.Context, string) (netease.Suggestions, error) {
		t.Error("QQ 模式访问了网易云")
		return netease.Suggestions{}, nil
	}
	noQQ := func(context.Context, string) ([]string, error) {
		t.Error("网易云模式访问了 QQ")
		return nil, nil
	}
	if got, complete, failed := getSourceSuggestions(ctx, suggestQuery{multi.ModeQQ, "A"}, noNCM, qq); !complete || failed || len(got) != 2 || got[0].name != "QQ夹具" || got[0].route.kind != netease.SearchSongs {
		t.Fatalf("QQ order/route: %+v", got)
	}
	if got, complete, failed := getSourceSuggestions(ctx, suggestQuery{multi.ModeNetease, "A"}, ncm, noQQ); !complete || failed || len(got) != 1 {
		t.Fatalf("NetEase: %+v", got)
	}
	bad := func(context.Context, string) ([]string, error) { return nil, errors.New("fixture") }
	if got, complete, failed := getSourceSuggestions(ctx, suggestQuery{multi.ModeAll, "A"}, ncm, bad); complete || failed || len(got) != 1 {
		t.Fatalf("partial failure: %+v", got)
	}
}

func TestSuggestionModeChangeCancelsOldRequest(t *testing.T) {
	a := newTestApp()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.settings.SearchSource = multi.ModeQQ
	a.suggestions = suggestState{gen: 4, query: "词", mode: multi.ModeNetease, cancel: cancel, items: qqSuggestionList([]string{"旧"})}
	a.suggest("词")
	defer a.dismissSuggestions()
	if ctx.Err() == nil || a.suggestions.gen != 5 || a.suggestions.mode != multi.ModeQQ || len(a.suggestions.items) != 0 {
		t.Fatal("同词切源没有清除旧联想")
	}
}
