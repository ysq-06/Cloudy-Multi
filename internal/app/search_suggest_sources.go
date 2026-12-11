package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

const suggestBudget = 850 * time.Millisecond
const suggestCacheTTL = 30 * time.Second

var qqSearchSuggest = func(ctx context.Context, query string) ([]string, error) {
	return multiBridge.QQSuggestions(ctx, query)
}

type suggestQuery struct{ mode, query string }
type cachedSuggestions struct {
	key   suggestQuery
	at    time.Time
	items []suggestion
}

func suggestionMode(mode string) string {
	switch mode {
	case multi.ModeAll, multi.ModeQQ:
		return mode
	default:
		return multi.ModeNetease
	}
}

func suggestWord(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func qqSuggestionList(words []string) []suggestion {
	var out []suggestion
	seen := map[string]bool{}
	for _, text := range words {
		text = strings.TrimSpace(text)
		word := suggestWord(text)
		if word == "" || seen[word] {
			continue
		}
		seen[word] = true
		out = append(out, suggestion{key: "qq-word:" + word, name: text, kind: "关键词", route: route{page: pageSearch, query: text, kind: netease.SearchSongs}})
		if len(out) == 10 {
			break
		}
	}
	return out
}

func getSourceSuggestions(ctx context.Context, key suggestQuery, ncm func(context.Context, string) (netease.Suggestions, error), qq func(context.Context, string) ([]string, error)) (items []suggestion, complete, failed bool) {
	type reply struct {
		source int
		items  []suggestion
		err    error
	}
	ch := make(chan reply, 2)
	n := 0
	if key.mode != multi.ModeQQ {
		n++
		go func() { r, e := ncm(ctx, key.query); ch <- reply{0, suggestionList(r), e} }()
	}
	if key.mode != multi.ModeNetease {
		n++
		go func() { r, e := qq(ctx, key.query); ch <- reply{1, qqSuggestionList(r), e} }()
	}
	var lists [2][]suggestion
	ok := 0
	for range n {
		var r reply
		select {
		case r = <-ch:
		case <-ctx.Done():
			select {
			case r = <-ch:
			default:
				return mergeSuggestions(key, lists), false, ok == 0
			}
		}
		if r.err == nil {
			ok++
			lists[r.source] = r.items
		}
	}
	return mergeSuggestions(key, lists), ok == n, ok == 0
}

func mergeSuggestions(key suggestQuery, lists [2][]suggestion) []suggestion {
	if key.mode == multi.ModeQQ {
		return lists[1]
	}
	if key.mode == multi.ModeNetease {
		return lists[0]
	}
	type candidate struct {
		sg      suggestion
		sources uint8
		score   int
	}
	var pool []candidate
	words := map[string]int{}
	q := suggestWord(key.query)
	for source, list := range lists {
		for rank, sg := range list {
			word := suggestWord(sg.name)
			score := 0
			switch {
			case word == q:
				score = 3
			case strings.HasPrefix(word, q):
				score = 2
			case strings.Contains(word, q):
				score = 1
			}
			score = 16*score - rank
			bit := uint8(1 << source)
			if sg.route.page == pageSearch {
				word = suggestWord(sg.route.query)
				if i, ok := words[word]; ok {
					pool[i].sources |= bit
					pool[i].score = max(pool[i].score, score)
					continue
				}
				words[word] = len(pool)
			}
			pool = append(pool, candidate{sg, bit, score})
		}
	}
	slices.SortStableFunc(pool, func(a, b candidate) int { return b.score - a.score })
	// Reserve one distinct candidate for each provider when available; render
	// the selected set in ranking order, with no provider information in UI.
	chosen := make([]bool, len(pool))
	n := 0
	for _, src := range []uint8{1, 2} {
		for i, v := range pool {
			if v.sources == src {
				chosen[i] = true
				n++
				break
			}
		}
	}
	for i := range pool {
		if n == 10 {
			break
		}
		if !chosen[i] {
			chosen[i] = true
			n++
		}
	}
	out := make([]suggestion, 0, n)
	for i, v := range pool {
		if chosen[i] {
			out = append(out, v.sg)
		}
	}
	return out
}
