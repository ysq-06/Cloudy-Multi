package app

import (
	"context"
	"errors"
	"testing"

	"netease-music-mygo/internal/music"
	plugin "netease-music-mygo/internal/sourceplugin"
	"netease-music-mygo/internal/testmusic"
)

type aggSearchStub struct {
	testmusic.Source
	id       string
	name     string
	searchFn func(ctx context.Context, query string, kind music.SearchKind, limit, offset int) (*music.SearchResult, error)
}

func (s *aggSearchStub) Info() music.Info { return music.Info{ID: s.id, Name: s.name} }
func (s *aggSearchStub) Can(what string) bool {
	return what == "search"
}
func (s *aggSearchStub) Search(ctx context.Context, query string, kind music.SearchKind, limit, offset int) (*music.SearchResult, error) {
	return s.searchFn(ctx, query, kind, limit, offset)
}

func TestAggregateSearchTracksDedupAndPlayabilityUpgrade(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	sources.Set(&aggSearchStub{
		id:   music.NetEase,
		name: "网易云音乐",
		searchFn: func(_ context.Context, _ string, _ music.SearchKind, _, _ int) (*music.SearchResult, error) {
			return &music.SearchResult{
				Tracks: []music.Track{
					{
						Source:      music.NetEase,
						ID:          "1001",
						Name:        "晴天",
						Artists:     []music.Artist{{Name: "周杰伦"}},
						Album:       music.Album{Name: "叶惠美"},
						Duration:    269000,
						Unavailable: true,
					},
					{
						Source:   music.NetEase,
						ID:       "1002",
						Name:     "稻香",
						Artists:  []music.Artist{{Name: "周杰伦"}},
						Album:    music.Album{Name: "魔杰座"},
						Duration: 223000,
					},
				},
				Total: 2,
			}, nil
		},
	})
	sources.Set(&aggSearchStub{
		id:   "qq",
		name: "QQ 音乐",
		searchFn: func(_ context.Context, _ string, _ music.SearchKind, _, _ int) (*music.SearchResult, error) {
			return &music.SearchResult{
				Tracks: []music.Track{
					{
						Source:      "qq",
						ID:          "qq-1001",
						Name:        "晴天",
						Artists:     []music.Artist{{Name: "周杰伦"}},
						Album:       music.Album{Name: "叶惠美"},
						Duration:    269500,
						Unavailable: false,
					},
					{
						Source:   "qq",
						ID:       "qq-1003",
						Name:     "花海",
						Artists:  []music.Artist{{Name: "周杰伦"}},
						Album:    music.Album{Name: "魔杰座"},
						Duration: 264000,
					},
				},
				Total: 2,
			}, nil
		},
	})

	r := route{page: pageSearch, ref: music.Ref{Source: searchSourceAll}, query: "周杰伦", kind: music.SearchTracks}
	res, _, err := aggregateSearchWithSources(r, searchLimit, 0, []string{music.NetEase, "qq"})
	if err != nil {
		t.Fatalf("aggregateSearchWithSources failed: %v", err)
	}
	if len(res.Tracks) != 3 {
		t.Fatalf("expected 3 deduplicated tracks, got %d: %+v", len(res.Tracks), res.Tracks)
	}
	if res.Tracks[0].ID != "qq-1001" || res.Tracks[0].Source != "qq" || res.Tracks[0].Unavailable {
		t.Fatalf("expected unavailable NetEase track 1001 to upgrade in-place to playable qq-1001, got %+v", res.Tracks[0])
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.plugins.installed = map[string]*plugin.Plugin{}
	if msg := a.missingPage(r); msg != "" {
		t.Fatalf("missingPage on aggregated search returned %q, want empty", msg)
	}
	a.search("周杰伦")
	if a.route.searchSource() != searchSourceAll {
		t.Fatalf("default search source with multiple searchable sources = %q, want %q", a.route.searchSource(), searchSourceAll)
	}
}

func TestAggregateSearchArtistsAlbumsPlaylistsAndSourceRefs(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	sources.Set(&aggSearchStub{
		id:   music.NetEase,
		name: "网易云音乐",
		searchFn: func(_ context.Context, _ string, kind music.SearchKind, _, _ int) (*music.SearchResult, error) {
			switch kind {
			case music.SearchArtists:
				return &music.SearchResult{
					Artists: []music.Artist{
						{ID: "ne-art-1", Name: "周杰伦", ImageURL: ""},
						{ID: "ne-art-2", Name: "林俊杰", ImageURL: "https://ne/jj.jpg"},
					},
					Total: 2,
				}, nil
			case music.SearchAlbums:
				return &music.SearchResult{
					Albums: []music.Album{
						{ID: "ne-alb-1", Name: "叶惠美", Artists: []music.Artist{{Name: "周杰伦"}}, ImageURL: "https://ne/yhm.jpg"},
					},
					Total: 1,
				}, nil
			case music.SearchPlaylists:
				return &music.SearchResult{
					Playlists: []music.Playlist{
						{ID: "ne-pl-1", Name: "华语经典", Owner: "网易用户", TrackCount: 30},
					},
					Total: 1,
				}, nil
			}
			return &music.SearchResult{}, nil
		},
	})
	sources.Set(&aggSearchStub{
		id:   "qq",
		name: "QQ 音乐",
		searchFn: func(_ context.Context, _ string, kind music.SearchKind, _, _ int) (*music.SearchResult, error) {
			switch kind {
			case music.SearchArtists:
				return &music.SearchResult{
					Artists: []music.Artist{
						{ID: "qq-art-1", Name: "周杰伦", ImageURL: "https://qq/jay.jpg"},
						{ID: "qq-art-3", Name: "陈奕迅", ImageURL: "https://qq/eason.jpg"},
					},
					Total: 2,
				}, nil
			case music.SearchAlbums:
				return &music.SearchResult{
					Albums: []music.Album{
						{ID: "qq-alb-1", Name: "叶惠美", Artists: []music.Artist{{Name: "周杰伦"}}, ImageURL: "https://qq/yhm.jpg"},
						{ID: "qq-alb-2", Name: "范特西", Artists: []music.Artist{{Name: "周杰伦"}}, ImageURL: "https://qq/ftx.jpg"},
					},
					Total: 2,
				}, nil
			case music.SearchPlaylists:
				return &music.SearchResult{
					Playlists: []music.Playlist{
						{ID: "qq-pl-1", Name: "QQ 周杰伦精选", Owner: "QQ 达人", TrackCount: 50},
					},
					Total: 1,
				}, nil
			}
			return &music.SearchResult{}, nil
		},
	})

	// 1. Artists: dedup "周杰伦" and fill missing image from QQ, keep林俊杰 & 陈奕迅 with exact origin source
	artRoute := route{page: pageSearch, ref: music.Ref{Source: searchSourceAll}, query: "周杰伦", kind: music.SearchArtists}
	artRes, artSrcs, err := aggregateSearchWithSources(artRoute, searchLimit, 0, []string{music.NetEase, "qq"})
	if err != nil {
		t.Fatalf("artists aggregateSearchWithSources failed: %v", err)
	}
	if len(artRes.Artists) != 3 {
		t.Fatalf("expected 3 deduplicated artists, got %d: %+v", len(artRes.Artists), artRes.Artists)
	}
	sdArt := &searchData{res: artRes, itemSources: artSrcs}
	if sdArt.sourceAt(music.SearchArtists, 0, searchSourceAll) != "qq" || artRes.Artists[0].ImageURL != "https://qq/jay.jpg" {
		t.Fatalf("expected duplicate artist with image upgrade to track qq source, got src=%q artist=%+v", sdArt.sourceAt(music.SearchArtists, 0, searchSourceAll), artRes.Artists[0])
	}
	if sdArt.sourceAt(music.SearchArtists, 1, searchSourceAll) != music.NetEase || artRes.Artists[1].Name != "林俊杰" {
		t.Fatalf("expected round-robin row1 NetEase artist (林俊杰), got src=%q name=%q", sdArt.sourceAt(music.SearchArtists, 1, searchSourceAll), artRes.Artists[1].Name)
	}
	if sdArt.sourceAt(music.SearchArtists, 2, searchSourceAll) != "qq" || artRes.Artists[2].Name != "陈奕迅" {
		t.Fatalf("expected round-robin row1 QQ artist (陈奕迅), got src=%q name=%q", sdArt.sourceAt(music.SearchArtists, 2, searchSourceAll), artRes.Artists[2].Name)
	}

	// 2. Albums: dedup 叶惠美, keep 范特西 from qq
	albRoute := route{page: pageSearch, ref: music.Ref{Source: searchSourceAll}, query: "周杰伦", kind: music.SearchAlbums}
	albRes, albSrcs, err := aggregateSearchWithSources(albRoute, searchLimit, 0, []string{music.NetEase, "qq"})
	if err != nil || len(albRes.Albums) != 2 {
		t.Fatalf("expected 2 deduplicated albums, got %d (err=%v)", len(albRes.Albums), err)
	}
	sdAlb := &searchData{res: albRes, itemSources: albSrcs}
	if sdAlb.sourceAt(music.SearchAlbums, 0, searchSourceAll) != music.NetEase || sdAlb.sourceAt(music.SearchAlbums, 1, searchSourceAll) != "qq" {
		t.Fatalf("unexpected album origin sources: %v", albSrcs.albums)
	}

	// 3. Playlists: round-robin preserve both playlists & origin sources
	plRoute := route{page: pageSearch, ref: music.Ref{Source: searchSourceAll}, query: "华语", kind: music.SearchPlaylists}
	plRes, plSrcs, err := aggregateSearchWithSources(plRoute, searchLimit, 0, []string{music.NetEase, "qq"})
	if err != nil || len(plRes.Playlists) != 2 {
		t.Fatalf("expected 2 playlists, got %d (err=%v)", len(plRes.Playlists), err)
	}
	sdPl := &searchData{res: plRes, itemSources: plSrcs}
	if sdPl.sourceAt(music.SearchPlaylists, 0, searchSourceAll) != music.NetEase || sdPl.sourceAt(music.SearchPlaylists, 1, searchSourceAll) != "qq" {
		t.Fatalf("unexpected playlist origin sources: %v", plSrcs.playlists)
	}
}

func TestAggregateSearchPartialFailureResilience(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	sources.Set(&aggSearchStub{
		id:   music.NetEase,
		name: "网易云音乐",
		searchFn: func(_ context.Context, _ string, _ music.SearchKind, _, _ int) (*music.SearchResult, error) {
			return &music.SearchResult{
				Tracks: []music.Track{{Source: music.NetEase, ID: "ne-1", Name: "晴天"}},
				Total:  1,
			}, nil
		},
	})
	sources.Set(&aggSearchStub{
		id:   "broken",
		name: "故障音源",
		searchFn: func(_ context.Context, _ string, _ music.SearchKind, _, _ int) (*music.SearchResult, error) {
			return nil, errors.New("upstream error")
		},
	})

	r := route{page: pageSearch, ref: music.Ref{Source: searchSourceAll}, query: "晴天", kind: music.SearchTracks}
	res, _, err := aggregateSearchWithSources(r, searchLimit, 0, []string{music.NetEase, "broken"})
	if err != nil {
		t.Fatalf("expected partial failure to still succeed with surviving source, got err: %v", err)
	}
	if len(res.Tracks) != 1 || res.Tracks[0].ID != "ne-1" {
		t.Fatalf("unexpected tracks after partial failure: %+v", res.Tracks)
	}
}
