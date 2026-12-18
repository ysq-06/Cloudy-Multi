package multi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
)

type countingProvider struct {
	*fakeProvider
	count func(context.Context, music.Track) (int, error)
}

func (p *countingProvider) CommentCount(ctx context.Context, t music.Track) (int, error) {
	return p.count(ctx, t)
}

func newCountingProvider(src music.Source, n int, count func(context.Context, music.Track) (int, error)) *countingProvider {
	tracks := make([]music.Track, n)
	for i := range tracks {
		tracks[i] = music.Track{Source: src, ID: strconv.Itoa(i + 1), Name: fmt.Sprintf("%s%d", src, i+1)}
	}
	return &countingProvider{fakeProvider: &fakeProvider{name: src, tracks: tracks}, count: count}
}

func checkSearchOrder(t *testing.T, b *Bridge, want ...string) {
	t.Helper()
	res, err := b.SearchPage("pairs", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(res.Songs))
	for i, s := range res.Songs {
		got[i] = s.Name
	}
	if !slices.Equal(got, want) || res.Total != len(want) {
		t.Fatalf("got order %v (total %d), want %v", got, res.Total, want)
	}
}

func TestSearchPairedCommentsOrder(t *testing.T) {
	total := func(values ...int) func(context.Context, music.Track) (int, error) {
		return func(_ context.Context, tr music.Track) (int, error) {
			id, _ := strconv.Atoi(tr.ID)
			if id > len(values) {
				t.Errorf("unmatched track requested a count: %s", tr.Name)
				return -1, ncm.ErrUnavailable
			}
			return values[id-1], nil
		}
	}
	ne := newCountingProvider("netease", 7, total(0, 70, 5, -1, 1, 0))
	qq := newCountingProvider("qq", 6, total(7, 3, 5, 800, -1, 0))
	checkSearchOrder(t, New(ne, qq),
		"qq1", "netease1", "netease2", "qq2", "netease3", "qq3", "netease4", "qq4", "netease5", "qq5", "netease6", "qq6", "netease7")
	checkSearchOrder(t, New(qq, ne),
		"qq1", "netease1", "netease2", "qq2", "qq3", "netease3", "qq4", "netease4", "qq5", "netease5", "qq6", "netease6", "netease7")
}

func TestSearchPairedCommentsRetryOnlyUnknownTotals(t *testing.T) {
	var nc, qc atomic.Int32
	ne := newCountingProvider("netease", 1, func(context.Context, music.Track) (int, error) {
		nc.Add(1)
		return 1, nil
	})
	qq := newCountingProvider("qq", 1, func(context.Context, music.Track) (int, error) {
		if qc.Add(1) == 1 {
			// A numeric value accompanying an error must not influence the order.
			return 9, errors.New("temporary count failure")
		}
		return 9, nil
	})
	b := New(ne, qq)
	checkSearchOrder(t, b, "netease1", "qq1")
	checkSearchOrder(t, b, "netease1", "qq1")
	if nc.Load() != 1 || qc.Load() != 1 {
		t.Fatalf("cooldown repeated requests: netease=%d QQ=%d", nc.Load(), qc.Load())
	}
	key := searchKey{query: "pairs", limit: 10}
	b.mu.Lock()
	entry := b.searchCache[key]
	entry.retryAfter = time.Now().Add(-time.Second)
	b.searchCache[key] = entry
	b.mu.Unlock()
	checkSearchOrder(t, b, "qq1", "netease1")
	checkSearchOrder(t, b, "qq1", "netease1")
	if ne.calls != 1 || qq.calls != 1 || nc.Load() != 1 || qc.Load() != 2 {
		t.Fatalf("queries search=(%d,%d), counts=(%d,%d)", ne.calls, qq.calls, nc.Load(), qc.Load())
	}
}

func TestSearchPairedCommentsSingleSourceSkipsCounts(t *testing.T) {
	count := func(context.Context, music.Track) (int, error) {
		t.Error("single-source search queried comment counts")
		return 100, nil
	}
	ne, qq := newCountingProvider("netease", 3, count), newCountingProvider("qq", 3, count)
	b := New(ne, qq)
	b.SetSearchMode(ModeNetease)
	checkSearchOrder(t, b, "netease1", "netease2", "netease3")
	b.SetSearchMode(ModeQQ)
	checkSearchOrder(t, b, "qq1", "qq2", "qq3")
	checkSearchOrder(t, New(ne), "netease1", "netease2", "netease3")
}

func TestSearchPairedCommentsRequestTimeout(t *testing.T) {
	ne := newCountingProvider("netease", 1, func(context.Context, music.Track) (int, error) { return 1, nil })
	qq := newCountingProvider("qq", 1, func(ctx context.Context, _ music.Track) (int, error) {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > searchCountRequestTimeout {
			t.Error("missing per-request deadline")
			return -1, ncm.ErrUnavailable
		}
		<-ctx.Done()
		// Even an adapter reporting success after timeout cannot rank a track.
		return 100, nil
	})
	checkSearchOrder(t, New(ne, qq), "netease1", "qq1")
}

func TestPairedTotalsBatchDeadlineAndSharedConcurrencyCap(t *testing.T) {
	entered := make(chan struct{}, searchCountConcurrency*2)
	block := make(chan struct{})
	defer close(block)
	p := newCountingProvider("qq", searchCountConcurrency, func(context.Context, music.Track) (int, error) {
		entered <- struct{}{}
		<-block // deliberately not context-aware to exercise the hard batch deadline
		return 1, nil
	})
	b := New()
	finished := make(chan bool, 2)
	const deadline = 100 * time.Millisecond
	for range 2 {
		go func() {
			_, retry := b.pairedTotals([2]commentCounter{p, p}, [2][]music.Track{p.tracks, p.tracks}, nil, deadline)
			finished <- retry
		}()
	}
	for range 2 {
		select {
		case retry := <-finished:
			if !retry {
				t.Error("timed out batch was treated as complete")
			}
		case <-time.After(time.Second):
			t.Fatal("batch did not return while a provider was blocked")
		}
	}
	if n := len(entered); n != searchCountConcurrency {
		t.Fatalf("got %d simultaneous calls across batches; want %d", n, searchCountConcurrency)
	}
}
