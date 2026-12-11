package app

import (
	"slices"
	"testing"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

func TestOriginalFirstAggregatedAndNegativeIDSafety(t *testing.T) {
	oldDetails := trackDetails
	oldSearch := searchResults
	t.Cleanup(func() {
		trackDetails = oldDetails
		searchResults = oldSearch
	})

	var detailAsked []int64
	trackDetails = func(ids []int64) ([]netease.Track, error) {
		detailAsked = append(detailAsked, ids...)
		return []netease.Track{{ID: ids[0], Name: "晴天"}}, nil
	}

	cover := func(id, of int64) netease.Track {
		tr := netease.Track{ID: id, Name: "翻唱"}
		tr.Origin = &struct {
			ID int64 `json:"songId"`
		}{of}
		return tr
	}
	qqNegativeWithOrigin := cover(-9991, -8881)

	// 1+1 interleaved NetEase + QQ: negative QQ tracks must not vote or trigger trackDetails,
	// and NetEase original promotion must keep the remaining 1+1 order intact.
	songs := []netease.Track{
		cover(1, 186016),
		qqNegativeWithOrigin,
		cover(2, 186016),
		{ID: -9992, Name: "晴天 (QQ)"},
		{ID: 186016, Name: "晴天"},
	}
	got, orig := originalFirst(songs)
	if orig != 186016 {
		t.Fatalf("expected original 186016, got %d", orig)
	}
	if len(detailAsked) != 0 {
		t.Fatalf("trackDetails should not be called when original is in list or negative, got %v", detailAsked)
	}
	wantIDs := []int64{186016, 1, -9991, 2, -9992}
	var gotIDs []int64
	for _, s := range got {
		gotIDs = append(gotIDs, s.ID)
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("order mismatch: got %v, want %v", gotIDs, wantIDs)
	}

	// Only negative tracks with fake Origin must not call trackDetails.
	got2, orig2 := originalFirst([]netease.Track{qqNegativeWithOrigin})
	if orig2 != 0 || len(got2) != 1 || len(detailAsked) != 0 {
		t.Fatalf("negative QQ track should not promote or trigger details: orig=%d details=%v", orig2, detailAsked)
	}

	// Pure ModeQQ skips NetEase original promotion in moreResults.
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.SearchSource = multi.ModeQQ
	done := make(chan struct{}, 1)
	searchResults = func(q string, kind netease.SearchType, limit, offset int) (netease.SearchResult, error) {
		defer func() { done <- struct{}{} }()
		return netease.SearchResult{
			Songs: []netease.Track{{ID: -101, Name: "晴天"}, {ID: -102, Name: "晴天(Live)"}},
			Total: 2,
		}, nil
	}
	r := route{page: pageSearch, query: "晴天", kind: netease.SearchSongs}
	d := &searchData{}
	a.searches[r] = d
	a.moreResults(r, d)
	<-done
	if d.original != 0 || len(detailAsked) != 0 {
		t.Fatalf("ModeQQ should not promote NetEase original, got orig=%d details=%v", d.original, detailAsked)
	}
}
