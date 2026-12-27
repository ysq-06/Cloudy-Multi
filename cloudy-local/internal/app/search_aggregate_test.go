package app

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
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
	res, _, err := firstAggregatePage(r, searchLimit, []string{music.NetEase, "qq"})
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
	artRes, artSrcs, err := firstAggregatePage(artRoute, searchLimit, []string{music.NetEase, "qq"})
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
	albRes, albSrcs, err := firstAggregatePage(albRoute, searchLimit, []string{music.NetEase, "qq"})
	if err != nil || len(albRes.Albums) != 2 {
		t.Fatalf("expected 2 deduplicated albums, got %d (err=%v)", len(albRes.Albums), err)
	}
	sdAlb := &searchData{res: albRes, itemSources: albSrcs}
	if sdAlb.sourceAt(music.SearchAlbums, 0, searchSourceAll) != music.NetEase || sdAlb.sourceAt(music.SearchAlbums, 1, searchSourceAll) != "qq" {
		t.Fatalf("unexpected album origin sources: %v", albSrcs.albums)
	}

	// 3. Playlists: round-robin preserve both playlists & origin sources
	plRoute := route{page: pageSearch, ref: music.Ref{Source: searchSourceAll}, query: "华语", kind: music.SearchPlaylists}
	plRes, plSrcs, err := firstAggregatePage(plRoute, searchLimit, []string{music.NetEase, "qq"})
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
	res, _, err := firstAggregatePage(r, searchLimit, []string{music.NetEase, "broken"})
	if err != nil {
		t.Fatalf("expected partial failure to still succeed with surviving source, got err: %v", err)
	}
	if len(res.Tracks) != 1 || res.Tracks[0].ID != "ne-1" {
		t.Fatalf("unexpected tracks after partial failure: %+v", res.Tracks)
	}
}

type aggThreadsHandler struct {
	counts map[string]int
}

func (h *aggThreadsHandler) Comments(context.Context, string, int, int) (*music.CommentPage, error) {
	return &music.CommentPage{}, nil
}
func (h *aggThreadsHandler) Post(context.Context, string, string) (*music.Comment, error) {
	return nil, nil
}
func (h *aggThreadsHandler) Delete(context.Context, string, string) error     { return nil }
func (h *aggThreadsHandler) Like(context.Context, string, string, bool) error { return nil }
func (h *aggThreadsHandler) Counts(_ context.Context, thread string) (*music.Counts, error) {
	return &music.Counts{Comments: h.counts[thread]}, nil
}

type aggThreadStub struct {
	aggSearchStub
	counts map[string]int
}

func (s *aggThreadStub) Ext() *music.Ext {
	return &music.Ext{Threads: &aggThreadsHandler{counts: s.counts}}
}

func TestAggregateSearchV11CommentSwapArtistFilterAndQQFallback(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()
	oldNative := nativeQQRef
	defer func() { nativeQQRef = oldNative }()

	sources.Set(&aggThreadStub{
		aggSearchStub: aggSearchStub{
			id:   music.NetEase,
			name: "网易云音乐",
			searchFn: func(_ context.Context, _ string, kind music.SearchKind, _, offset int) (*music.SearchResult, error) {
				if kind == music.SearchArtists {
					return &music.SearchResult{
						Artists: []music.Artist{
							{ID: "user-0", Name: "普通用户A", TrackCount: 0, AlbumCount: 0},
							{ID: "ne-real", Name: "真实歌手", TrackCount: 50, AlbumCount: 8, ImageURL: "https://ne/real.jpg"},
						},
						Total: 2,
					}, nil
				}
				if offset > 0 {
					return &music.SearchResult{
						Tracks: []music.Track{
							{Source: music.NetEase, ID: "ne-1", Name: "歌A", Thread: "t-ne-1", Artists: []music.Artist{{Name: "甲"}}},
							{Source: music.NetEase, ID: "ne-2", Name: "歌B", Thread: "t-ne-2", Artists: []music.Artist{{Name: "甲"}}},
						},
						Total: 2,
					}, nil
				}
				return &music.SearchResult{
					Tracks: []music.Track{
						{Source: music.NetEase, ID: "ne-1", Name: "歌A", Thread: "t-ne-1", Artists: []music.Artist{{Name: "甲"}}},
					},
					Total: 1,
					More:  true,
				}, nil
			},
		},
		counts: map[string]int{"t-ne-1": 100},
	})
	sources.Set(&aggThreadStub{
		aggSearchStub: aggSearchStub{
			id:   "qq",
			name: "QQ 音乐",
			searchFn: func(_ context.Context, _ string, kind music.SearchKind, _, _ int) (*music.SearchResult, error) {
				if kind == music.SearchArtists {
					return &music.SearchResult{}, nil // simulate stale plugin missing artists
				}
				return &music.SearchResult{
					Tracks: []music.Track{
						{Source: "qq", ID: "qq-1", Name: "歌Q", Thread: "t-qq-1", Artists: []music.Artist{{Name: "乙"}}},
					},
					Total: 1,
				}, nil
			},
		},
		counts: map[string]int{"t-qq-1": 5000}, // strictly more comments -> swaps before ne-1
	})
	nativeQQRef = func() music.Source {
		return &aggSearchStub{
			id:   "qq",
			name: "QQ 音乐",
			searchFn: func(_ context.Context, _ string, kind music.SearchKind, _, _ int) (*music.SearchResult, error) {
				if kind == music.SearchArtists {
					return &music.SearchResult{
						Artists: []music.Artist{{ID: "qq-real", Name: "QQ 歌手", ImageURL: "https://qq/art.jpg"}},
						Total:   1,
					}, nil
				}
				return &music.SearchResult{}, nil
			},
		}
	}

	// 1. Comment-count swap puts qq-1 before ne-1.
	trRoute := route{page: pageSearch, ref: music.Ref{Source: searchSourceAll}, query: "test", kind: music.SearchTracks}
	var cursor aggCursor
	res0, _, err := cursor.search(trRoute, searchLimit, []string{music.NetEase, "qq"}, nil, nil)
	if err != nil || len(res0.Tracks) != 2 || res0.Tracks[0].ID != "qq-1" {
		t.Fatalf("expected QQ track swapped ahead on higher comment count, got err=%v tracks=%+v", err, res0.Tracks)
	}

	// 2. Cross-page seen suppression drops already-seen ne-1 & qq-1 on offset > 0, leaving only ne-2.
	res1, _, err := cursor.search(trRoute, searchLimit, []string{music.NetEase, "qq"}, nil, nil)
	if err != nil || len(res1.Tracks) != 1 || res1.Tracks[0].ID != "ne-2" {
		t.Fatalf("expected cross-page dedup to emit only unseen ne-2, got err=%v tracks=%+v", err, res1.Tracks)
	}

	// 3. filterNeteaseArtists drops zero-work user account AND nativeQQRef supplies QQ artist fallback.
	artRoute := route{page: pageSearch, ref: music.Ref{Source: searchSourceAll}, query: "歌手", kind: music.SearchArtists}
	artRes, _, err := firstAggregatePage(artRoute, searchLimit, []string{music.NetEase, "qq"})
	if err != nil || len(artRes.Artists) != 2 {
		t.Fatalf("expected 2 filtered+merged artists, got err=%v artists=%+v", err, artRes.Artists)
	}
	if artRes.Artists[0].ID != "ne-real" || artRes.Artists[1].ID != "qq-real" {
		t.Fatalf("unexpected merged artists: %+v", artRes.Artists)
	}
}

type mockDetailsHandler struct {
	music.Library
	details map[string]music.Track
}

func (m *mockDetailsHandler) Details(_ context.Context, ids []string) ([]music.Track, error) {
	var out []music.Track
	for _, id := range ids {
		if tr, ok := m.details[id]; ok {
			out = append(out, tr)
		}
	}
	return out, nil
}

type mockDetailsLib struct {
	testmusic.Source
	details map[string]music.Track
}

func (m *mockDetailsLib) Ext() *music.Ext {
	return &music.Ext{Library: &mockDetailsHandler{details: m.details}}
}

func TestSearchDedupSubtitleOriginalFirstAndDimVIPTracks(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	// 1. Subtitle "(Sunny Day)" deduplicates with "晴天", while "(Live)" does not.
	studioSunny := music.Track{
		Source:      music.NetEase,
		ID:          "186016",
		Name:        "晴天 (Sunny Day)",
		Artists:     []music.Artist{{Name: "周杰伦"}},
		Album:       music.Album{Name: "叶惠美"},
		Duration:    269000,
		Unavailable: true,
	}
	qqStudio := music.Track{
		Source:      "qq",
		ID:          "0039MnYb0qxYhV",
		Name:        "晴天",
		Artists:     []music.Artist{{Name: "周杰伦"}},
		Album:       music.Album{Name: "叶惠美"},
		Duration:    269000,
		Unavailable: false,
	}
	liveSunny := music.Track{
		Source:   music.NetEase,
		ID:       "999001",
		Name:     "晴天 (Live)",
		Artists:  []music.Artist{{Name: "周杰伦"}},
		Album:    music.Album{Name: "演唱会"},
		Duration: 310000,
	}
	if !sameTrackAcrossSources(studioSunny, qqStudio) {
		t.Fatal("expected bilingual subtitle track 晴天 (Sunny Day) to match 晴天")
	}
	if sameTrackAcrossSources(liveSunny, qqStudio) {
		t.Fatal("expected 晴天 (Live) NOT to merge with studio 晴天")
	}

	// 2. originalFirst deduplicates fetched CoverOf track against existing playable QQ track.
	sources.Set(&mockDetailsLib{
		Source: testmusic.Source{ID: music.NetEase},
		details: map[string]music.Track{
			"186016": studioSunny,
		},
	})
	cover1 := music.Track{
		Source:  music.NetEase,
		ID:      "c1",
		Name:    "晴天 (翻唱)",
		CoverOf: &music.Ref{Source: music.NetEase, ID: "186016"},
	}
	cover2 := music.Track{
		Source:  music.NetEase,
		ID:      "c2",
		Name:    "晴天 (吉他)",
		CoverOf: &music.Ref{Source: music.NetEase, ID: "186016"},
	}
	songs, origRef := originalFirst([]music.Track{cover1, qqStudio, cover2})
	if len(songs) != 3 {
		t.Fatalf("expected originalFirst to dedup 186016 against qqStudio (len 3), got len=%d: %+v", len(songs), songs)
	}
	if songs[0].Ref() != qqStudio.Ref() || origRef != qqStudio.Ref() {
		t.Fatalf("expected playable qqStudio promoted as original first, got first=%+v origRef=%+v", songs[0], origRef)
	}

	// 3. DimVIPTracks=false never dims unavailable/takenDown tracks; DimVIPTracks=true does.
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.DimVIPTracks = false
	a.settings.CrossSourceFallback = true
	vipDown := &music.Track{Source: music.NetEase, ID: "186016", Unavailable: true, TakenDown: true}
	if a.trackDimmed(vipDown) {
		t.Fatal("expected trackDimmed=false when DimVIPTracks is disabled")
	}
	if a.trackUnavailable(vipDown) {
		t.Fatal("expected trackUnavailable=false when CrossSourceFallback is enabled")
	}
	a.settings.DimVIPTracks = true
	if !a.trackDimmed(vipDown) {
		t.Fatal("expected trackDimmed=true when DimVIPTracks is enabled")
	}
}

func TestMissingPageQQFallbackAllowsArtistAndAlbum(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()
	oldNative := nativeQQRef
	defer func() { nativeQQRef = oldNative }()

	// Simulate an installed qq plugin that only advertises "search" (missing "artist"/"album").
	sources.Set(&aggSearchStub{
		id:   "qq",
		name: "QQ 音乐",
		searchFn: func(context.Context, string, music.SearchKind, int, int) (*music.SearchResult, error) {
			return &music.SearchResult{}, nil
		},
	})
	nativeQQRef = func() music.Source {
		return qq.NewRefSource(qq.New(""))
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.plugins.installed = map[string]*plugin.Plugin{}

	for _, r := range []route{
		{page: pageArtist, ref: music.Ref{Source: "qq", ID: "0025NhlN2yWrP4"}},
		{page: pageAlbum, ref: music.Ref{Source: "qq", ID: "0024bjiL2aocxT"}},
	} {
		if msg := a.missingPage(r); msg != "" {
			t.Fatalf("missingPage(%v) = %q, want empty with nativeQQRef fallback", r, msg)
		}
	}
}

func TestOriginalFirstRejectsMisattributedCoverOverRealOriginal(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()
	sources.Set(&searchSourceStub{})

	ref := func(id string) *music.Ref {
		r := music.Ref{Source: music.NetEase, ID: id}
		return &r
	}

	// 1. Single CoverOf vote must not promote a non-original track.
	fakeOrig := music.Track{Source: music.NetEase, ID: "900", Name: "愿与愁", Artists: []music.Artist{{Name: "琰琰"}}, Duration: 200_000}
	oneCover := music.Track{Source: music.NetEase, ID: "901", Name: "愿与愁 (翻唱)", Duration: 231_000, CoverOf: ref("900")}
	realQQ := music.Track{Source: "qq", ID: "qq-1", Name: "愿与愁", Artists: []music.Artist{{Name: "林俊杰"}}, Duration: 231_000}
	songs, orig := originalFirstForQuery([]music.Track{realQQ, fakeOrig, oneCover}, "愿与愁")
	if !orig.IsZero() || songs[0].Ref() != realQQ.Ref() {
		t.Fatalf("single cover vote should not promote fakeOrig: orig=%v first=%+v", orig, songs[0])
	}

	// 2. Short-duration cover (90s) with 2 full-length covers (231s) pointing to it must be rejected.
	shortCover := music.Track{Source: music.NetEase, ID: "900", Name: "愿与愁", Artists: []music.Artist{{Name: "琰琰"}}, Duration: 90_000}
	c1 := music.Track{Source: music.NetEase, ID: "901", Name: "愿与愁 (氛围版)", Duration: 231_000, CoverOf: ref("900")}
	c2 := music.Track{Source: music.NetEase, ID: "902", Name: "愿与愁", Artists: []music.Artist{{Name: "十二"}}, Duration: 228_000, CoverOf: ref("900")}
	songs, orig = originalFirstForQuery([]music.Track{realQQ, shortCover, c1, c2}, "愿与愁")
	if !orig.IsZero() || songs[0].Ref() != realQQ.Ref() {
		t.Fatalf("short 90s cover must not demote QQ real original: orig=%v first=%+v", orig, songs[0])
	}

	// 3. A track whose own title marks it as a cover/remix/version (or has CoverOf) is never marked 原唱.
	ambTrack := music.Track{Source: music.NetEase, ID: "903", Name: "愿与愁 (氛围版)", Duration: 231_000}
	ac1 := music.Track{Source: music.NetEase, ID: "904", Name: "愿与愁", Duration: 231_000, CoverOf: ref("903")}
	ac2 := music.Track{Source: music.NetEase, ID: "905", Name: "愿与愁 钢琴", Duration: 231_000, CoverOf: ref("903")}
	songs, orig = originalFirstForQuery([]music.Track{realQQ, ambTrack, ac1, ac2}, "愿与愁")
	if !orig.IsZero() || songs[0].Ref() != realQQ.Ref() {
		t.Fatalf("version-tagged track must never be promoted as original: orig=%v first=%+v", orig, songs[0])
	}
	if !isLikelyNonOriginalTitle("愿与愁 钢琴") || isLikelyNonOriginalTitle("晴天 (Sunny Day)") || isLikelyNonOriginalTitle("愿与愁") {
		t.Fatal("isLikelyNonOriginalTitle classification mismatch")
	}

	// 4. Valid original (269s, 2+ covers pointing to it) still promotes to index 0.
	jay := music.Track{Source: music.NetEase, ID: "186016", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269_000}
	jc1 := music.Track{Source: music.NetEase, ID: "c1", Name: "晴天 (翻唱)", Duration: 269_000, CoverOf: ref("186016")}
	jc2 := music.Track{Source: music.NetEase, ID: "c2", Name: "晴天 (吉他)", Duration: 265_000, CoverOf: ref("186016")}
	songs, orig = originalFirstForQuery([]music.Track{jc1, jay, jc2}, "晴天")
	if orig != jay.Ref() || songs[0].Ref() != jay.Ref() {
		t.Fatalf("valid original should promote to index 0: orig=%v first=%+v", orig, songs[0])
	}
}

func firstAggregatePage(r route, limit int, order []string) (music.SearchResult, searchItemSources, error) {
	return new(aggCursor).search(r, limit, order, nil, nil)
}

func TestAggregateSearchRepeatAndOverlappingPages(t *testing.T) {
	old := sources
	sources = &music.Sources{}
	defer func() { sources = old; clearAggSearchCache() }()
	order := []string{"stub-a", "stub-b"}
	for i, id := range order {
		sources.Set(&aggSearchStub{id: id, name: id, searchFn: func(_ context.Context, _ string, _ music.SearchKind, _, offset int) (*music.SearchResult, error) {
			// A duplicate-only page on both sources, then different page sizes.
			n := min(500-offset, 20+i*5)
			res := &music.SearchResult{More: offset+n < 500, Total: 500}
			for j := 0; j < n; j++ {
				k := offset + j
				if offset == 20+i*5 {
					k = j
				}
				res.Tracks = append(res.Tracks, music.Track{ID: fmt.Sprint(k), Name: fmt.Sprintf("song%d", k), Artists: []music.Artist{{Name: "artist"}}})
			}
			return res, nil
		}})
	}
	for range 2 {
		var c aggCursor
		var all music.SearchResult
		for page := 0; page < 30; page++ {
			res, _, err := c.search(route{kind: music.SearchTracks, query: "overlap"}, 40, order, nil, nil)
			if err != nil || res.Len() == 0 {
				t.Fatalf("page %d: %v, %d", page, err, res.Len())
			}
			all, _ = mergeAggregatedPage(all, searchItemSources{}, res, searchItemSources{})
			if !res.More {
				break
			}
		}
		if all.Len() != 485 {
			t.Fatalf("got %d unique tracks, want 485", all.Len())
		}
	}
}
