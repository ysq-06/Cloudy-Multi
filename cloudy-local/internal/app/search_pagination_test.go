package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

// Song search pagination advances offset by page * searchLimit instead of
// merged or short-page result length, so QQ's 15-song pages continue loading.
func TestSearchSongsPaginationUsesPageOffsetNotMergedLen(t *testing.T) {
	type searchAsk struct {
		kind   netease.SearchType
		limit  int
		offset int
	}
	asked := make(chan searchAsk, 4)
	oldSearch := searchResults
	searchResults = func(_ string, kind netease.SearchType, limit, offset int) (netease.SearchResult, error) {
		asked <- searchAsk{kind: kind, limit: limit, offset: offset}
		return netease.SearchResult{}, errors.New("offline")
	}
	defer func() { searchResults = oldSearch }()

	mkSongs := func(startID int64, count int) []netease.Track {
		out := make([]netease.Track, count)
		for i := range out {
			out[i] = netease.Track{
				ID:       startID - int64(i),
				Name:     fmt.Sprintf("晴天 %d", i+1),
				Artists:  []netease.Artist{{Name: "周杰伦"}},
				Duration: 200000,
			}
		}
		return out
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.SearchSource = multi.ModeQQ

	r := route{page: pageSearch, query: "周杰伦", kind: netease.SearchSongs}
	d := &searchData{}
	a.searches[r] = d
	a.route = r

	// Page 0 returns 15 songs (fewer than searchLimit=60) with More=true.
	p0 := netease.SearchResult{Songs: mkSongs(-1, 15), Total: 15, More: true}
	a.applySearchPage(d, 0, len(p0.Songs), p0, 0, nil)
	if d.pages != 1 || !d.page.more || d.res.Total != 15 {
		t.Fatalf("after page 0: pages=%d more=%v total=%d", d.pages, d.page.more, d.res.Total)
	}

	tt := ui.NewTester(a.view, 1200, 1200)
	tt.Frame()
	tt.Frame()

	select {
	case got := <-asked:
		if got.kind != netease.SearchSongs || got.limit != searchLimit || got.offset != searchLimit {
			t.Fatalf("page 1 asked %+v, want offset=%d", got, searchLimit)
		}
	case <-time.After(time.Second):
		t.Fatal("song search did not request page 1")
	}

	p1 := netease.SearchResult{Songs: mkSongs(-101, 15), Total: 30, More: true}
	a.applySearchPage(d, searchLimit, len(p1.Songs), p1, 0, nil)
	if d.pages != 2 || !d.page.more || d.res.Len() != 30 || d.res.Total != 30 {
		t.Fatalf("after page 1: pages=%d more=%v len=%d total=%d", d.pages, d.page.more, d.res.Len(), d.res.Total)
	}

	a.moreResults(r, d)
	select {
	case got := <-asked:
		if got.offset != 2*searchLimit {
			t.Fatalf("page 2 asked offset=%d, want %d", got.offset, 2*searchLimit)
		}
	case <-time.After(time.Second):
		t.Fatal("song search did not request page 2")
	}

	a.applySearchPage(d, 2*searchLimit, 0, netease.SearchResult{Total: 30, More: false}, 0, nil)
	if d.page.more || d.res.Total != 30 {
		t.Fatalf("after empty page 2: more=%v total=%d", d.page.more, d.res.Total)
	}

	// Aggregated page exceeding searchLimit (75 songs) must still advance by 60.
	a.settings.SearchSource = multi.ModeAll
	agg := &searchData{}
	pAgg := netease.SearchResult{Songs: mkSongs(1000, 75), Total: 300, More: true}
	a.applySearchPage(agg, 0, len(pAgg.Songs), pAgg, 0, nil)
	a.moreResults(r, agg)
	select {
	case got := <-asked:
		if got.offset != searchLimit {
			t.Fatalf("aggregated page 1 asked offset=%d, want %d", got.offset, searchLimit)
		}
	case <-time.After(time.Second):
		t.Fatal("aggregated song search did not request page 1")
	}
}

// Artist search pagination advances offset by page * searchLimit instead of
// merged artist count and retries the same offset after an error.
func TestSearchArtistsPaginationUsesPageOffsetNotMergedLen(t *testing.T) {
	asked := make(chan int, 4)
	oldSearch := searchResults
	searchResults = func(_ string, _ netease.SearchType, _, offset int) (netease.SearchResult, error) {
		asked <- offset
		return netease.SearchResult{}, errors.New("offline")
	}
	defer func() { searchResults = oldSearch }()

	artists := make([]netease.ArtistProfile, 35)
	for i := range artists {
		artists[i] = netease.ArtistProfile{Artist: netease.Artist{ID: int64(i + 1), Name: fmt.Sprintf("歌手%d", i+1)}}
	}

	a := newTestApp()
	a.settings = defaultSettings()
	r := route{page: pageSearch, query: "周杰伦", kind: netease.SearchArtists}
	d := &searchData{}

	a.applySearchPage(d, 0, len(artists), netease.SearchResult{Artists: artists, Total: 100}, 0, nil)
	if d.pages != 1 || !d.page.more {
		t.Fatalf("after artist page 0: pages=%d more=%v", d.pages, d.page.more)
	}

	a.moreResults(r, d)
	select {
	case offset := <-asked:
		if offset != searchLimit {
			t.Fatalf("artist page 1 asked offset=%d, want %d", offset, searchLimit)
		}
	case <-time.After(time.Second):
		t.Fatal("artist search did not request page 1")
	}

	// Failed page must not advance d.pages, so retry requests the same offset.
	a.applySearchPage(d, searchLimit, 0, netease.SearchResult{}, 0, errors.New("offline"))
	if d.pages != 1 || d.page.err == "" {
		t.Fatalf("after artist error: pages=%d err=%q", d.pages, d.page.err)
	}

	a.moreResults(r, d)
	select {
	case offset := <-asked:
		if offset != searchLimit {
			t.Fatalf("artist retry asked offset=%d, want %d", offset, searchLimit)
		}
	case <-time.After(time.Second):
		t.Fatal("artist search did not retry page 1")
	}
}
