package multi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

func TestBridgeConvertPopulatesQQArtistIDs(t *testing.T) {
	b := New()
	tr := b.convert(music.Track{
		Source:  "qq",
		ID:      "0039MnYb0qxYhV",
		Name:    "晴天",
		Artists: []string{"周杰伦", "特邀"},
		Extra:   map[string]string{"artist_mids": "0025NhlN2yWrP4\x1f001BLpXF2DyJe2"},
	})
	if len(tr.Artists) != 2 {
		t.Fatalf("artists len=%d, want 2", len(tr.Artists))
	}
	if tr.Artists[0].ID >= 0 || tr.Artists[1].ID >= 0 || tr.Artists[0].ID == tr.Artists[1].ID {
		t.Fatalf("expected distinct negative synthetic artist IDs, got %+v", tr.Artists)
	}
	if peer, ok := b.artistPeer(tr.Artists[0].ID); !ok || peer.Mid != "0025NhlN2yWrP4" {
		t.Fatalf("artistPeer(%d) = (%+v, %v), want 0025NhlN2yWrP4", tr.Artists[0].ID, peer, ok)
	}
}

func TestSearchArtistsPageFiltersUsersAndClampsQQ(t *testing.T) {
	oldSearch := ncmSearchArtists
	defer func() { ncmSearchArtists = oldSearch }()

	ncmSearchArtists = func(query string, kind ncm.SearchType, limit, offset int) (ncm.SearchResult, error) {
		return ncm.SearchResult{
			Artists: []ncm.ArtistProfile{
				{Artist: ncm.Artist{ID: 6452, Name: "周杰伦"}, MusicSize: 500, AlbumSize: 30},
				{Artist: ncm.Artist{ID: 9999, Name: "周杰伦粉丝号"}, MusicSize: 0, AlbumSize: 0},
			},
			Total: 2,
		}, nil
	}

	var gotQQPerPage int
	qqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Req struct {
				Method string `json:"method"`
				Param  struct {
					NumPerPage int `json:"num_per_page"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		gotQQPerPage = req.Req.Param.NumPerPage
		_, _ = w.Write([]byte(`{
			"req": {
				"code": 0,
				"data": {
					"body": {
						"singer": {
							"list": [
								{"singerMID": "0025NhlN2yWrP4", "singerName": "周杰伦", "songNum": 1000}
							]
						}
					}
				}
			}
		}`))
	}))
	t.Cleanup(qqSrv.Close)

	origURL := qq.SetSearchURLForTest(qqSrv.URL)
	t.Cleanup(func() { qq.SetSearchURLForTest(origURL) })

	b := New(qq.New(""))
	neOnly, err := b.SearchArtistsPage("周杰伦", ModeNetease, 60, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(neOnly.Artists) != 1 || neOnly.Artists[0].ID != 6452 {
		t.Fatalf("ModeNetease filtered = %+v, want only ID 6452", neOnly.Artists)
	}

	qqOnly, err := b.SearchArtistsPage("周杰伦", ModeQQ, 60, 0)
	if err != nil {
		t.Fatal(err)
	}
	if gotQQPerPage != 30 {
		t.Fatalf("QQ num_per_page=%d, want 30", gotQQPerPage)
	}
	if len(qqOnly.Artists) != 1 || qqOnly.Artists[0].ID >= 0 || qqOnly.Artists[0].Name != "周杰伦" {
		t.Fatalf("ModeQQ artists = %+v", qqOnly.Artists)
	}
}

func TestArtistDetailAndLatestLazyBidirectionalAggregation(t *testing.T) {
	oldSearch, oldDetail, oldLatest := ncmSearchArtists, ncmArtistDetail, ncmArtistLatestSongs
	defer func() {
		ncmSearchArtists, ncmArtistDetail, ncmArtistLatestSongs = oldSearch, oldDetail, oldLatest
	}()

	ncmSearchArtists = func(query string, kind ncm.SearchType, limit, offset int) (ncm.SearchResult, error) {
		return ncm.SearchResult{
			Artists: []ncm.ArtistProfile{
				{Artist: ncm.Artist{ID: 6452, Name: "周杰伦"}, MusicSize: 591, AlbumSize: 46},
			},
			Total: 1,
		}, nil
	}
	ncmArtistDetail = func(id int64) (*ncm.ArtistProfile, error) {
		return &ncm.ArtistProfile{
			Artist:    ncm.Artist{ID: 6452, Name: "周杰伦"},
			BriefDesc: "网易云歌手简介",
			AlbumSize: 46,
			MusicSize: 591,
			Songs: []ncm.Track{
				{ID: 101, Name: "晴天", Artists: []ncm.Artist{{ID: 6452, Name: "周杰伦"}}, Duration: 269000},
				{ID: 102, Name: "七里香", Artists: []ncm.Artist{{ID: 6452, Name: "周杰伦"}}, Duration: 299000},
				{ID: 103, Name: "网易独享曲", Artists: []ncm.Artist{{ID: 6452, Name: "周杰伦"}}, Duration: 240000},
			},
		}, nil
	}
	ncmArtistLatestSongs = func(id int64, limit, offset int) ([]ncm.Track, bool, int, error) {
		return []ncm.Track{
			{ID: 201, Name: "网易最新单曲", Artists: []ncm.Artist{{ID: 6452, Name: "周杰伦"}}, Duration: 210000},
		}, false, 1, nil
	}

	qqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Req struct {
				Method string `json:"method"`
				Param  struct {
					Order int `json:"order"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		switch req.Req.Method {
		case "DoSearchForQQMusicDesktop":
			_, _ = w.Write([]byte(`{
				"req":{"code":0,"data":{"body":{"singer":{"list":[
					{"singerMID":"0025NhlN2yWrP4","singerName":"周杰伦","songNum":1012}
				]}}}}
			}`))
		case "GetSingerSongList":
			if req.Req.Param.Order == 2 {
				_, _ = w.Write([]byte(`{
					"req":{"code":0,"data":{"totalNum":2,"songList":[
						{"songInfo":{"id":901,"mid":"qqLatest1","title":"QQ最新独享","interval":220,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"单曲","mid":"alb1"}}}
					]}}
				}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"req":{"code":0,"data":{"totalNum":1012,"songList":[
					{"songInfo":{"id":801,"mid":"qqHot1","title":"晴天","interval":269,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"叶惠美","mid":"alb2"}}},
					{"songInfo":{"id":802,"mid":"qqHot2","title":"七里香","interval":299,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"七里香","mid":"alb3"}}},
					{"songInfo":{"id":803,"mid":"qqHot3","title":"QQ独享经典","interval":255,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"范特西","mid":"alb4"}}}
				]}}
			}`))
		default:
			t.Fatalf("unexpected method %s", req.Req.Method)
		}
	}))
	t.Cleanup(qqSrv.Close)
	origURL := qq.SetSearchURLForTest(qqSrv.URL)
	t.Cleanup(func() { qq.SetSearchURLForTest(origURL) })

	// 1) Start from NetEase ID -> lazily pairs QQ and aggregates hot + latest tracks.
	b1 := New(qq.New(""))
	b1.SetMergeDuplicates(true)
	neProf, err := b1.ArtistDetail(6452)
	if err != nil || neProf == nil {
		t.Fatalf("ArtistDetail(6452) err=%v", err)
	}
	neNames := make([]string, len(neProf.Songs))
	for i, s := range neProf.Songs {
		neNames[i] = s.Name
	}
	if !reflect.DeepEqual(neNames, []string{"晴天", "七里香", "网易独享曲", "QQ独享经典"}) {
		t.Fatalf("NetEase-rooted aggregated songs = %v", neNames)
	}
	neLatest, _, _, err := b1.ArtistLatestSongs(6452, 50, 0)
	if err != nil || len(neLatest) != 2 {
		t.Fatalf("ArtistLatestSongs(6452) = (%d, %v), want 2 aggregated tracks", len(neLatest), err)
	}

	// 2) Start directly from QQ track artist ID -> lazily pairs NetEase, enriches profile, and aggregates.
	b2 := New(qq.New(""))
	b2.SetMergeDuplicates(true)
	tr := b2.convert(music.Track{
		Source:  "qq",
		ID:      "qqHot1",
		Name:    "晴天",
		Artists: []string{"周杰伦"},
		Extra:   map[string]string{"artist_mids": "0025NhlN2yWrP4"},
	})
	qqArtistID := tr.Artists[0].ID
	qqProf, err := b2.ArtistDetail(qqArtistID)
	if err != nil || qqProf == nil {
		t.Fatalf("ArtistDetail(qq) err=%v", err)
	}
	if qqProf.ID != qqArtistID || qqProf.BriefDesc != "网易云歌手简介" || qqProf.AlbumSize != 46 {
		t.Fatalf("QQ-rooted profile not enriched: %+v", qqProf)
	}
	qqNames := make([]string, len(qqProf.Songs))
	for i, s := range qqProf.Songs {
		qqNames[i] = s.Name
	}
	if !reflect.DeepEqual(qqNames, []string{"晴天", "七里香", "QQ独享经典", "网易独享曲"}) {
		t.Fatalf("QQ-rooted aggregated songs = %v", qqNames)
	}
	qqLatest, _, _, err := b2.ArtistLatestSongs(qqArtistID, 50, 0)
	if err != nil || len(qqLatest) != 2 {
		t.Fatalf("ArtistLatestSongs(qq) = (%d, %v), want 2 aggregated tracks", len(qqLatest), err)
	}
}

func TestArtistPairingRejectsAliasImposterAndPairsSingleOverlap(t *testing.T) {
	oldSearch, oldDetail := ncmSearchArtists, ncmArtistDetail
	defer func() {
		ncmSearchArtists, ncmArtistDetail = oldSearch, oldDetail
	}()

	// Reproduces real-world NetEase data:
	// - Genuine 周杰伦 (6452) has only 1 overlapping hot song ("稻香") with QQ.
	// - Imposter "Jay" (122200643) stuffs "周杰伦" into Alias and uploads 4 pirated songs.
	ncmSearchArtists = func(query string, kind ncm.SearchType, limit, offset int) (ncm.SearchResult, error) {
		return ncm.SearchResult{
			Artists: []ncm.ArtistProfile{
				{Artist: ncm.Artist{ID: 122200643, Name: "Jay"}, Alias: []string{"周杰伦", "林俊杰"}, MusicSize: 71, AlbumSize: 65},
				{Artist: ncm.Artist{ID: 6452, Name: "周杰伦"}, MusicSize: 591, AlbumSize: 46},
			},
		}, nil
	}
	ncmArtistDetail = func(id int64) (*ncm.ArtistProfile, error) {
		if id == 122200643 {
			return &ncm.ArtistProfile{
				Artist:    ncm.Artist{ID: 122200643, Name: "Jay"},
				Alias:     []string{"周杰伦"},
				BriefDesc: "山寨搬运号",
				Songs: []ncm.Track{
					{ID: 9001, Name: "晴天", Artists: []ncm.Artist{{ID: 122200643, Name: "Jay"}}, Duration: 269000},
					{ID: 9002, Name: "稻香", Artists: []ncm.Artist{{ID: 122200643, Name: "Jay"}}, Duration: 223000},
					{ID: 9003, Name: "秒退的户口本就你一人", Artists: []ncm.Artist{{ID: 122200643, Name: "Jay"}}, Duration: 180000},
				},
			}, nil
		}
		return &ncm.ArtistProfile{
			Artist:    ncm.Artist{ID: 6452, Name: "周杰伦"},
			BriefDesc: "正牌周杰伦",
			AlbumSize: 46,
			MusicSize: 591,
			Songs: []ncm.Track{
				{ID: 101, Name: "布拉格广场", Artists: []ncm.Artist{{ID: 6452, Name: "周杰伦"}}, Duration: 295000, Fee: 1},
				{ID: 102, Name: "屋顶", Artists: []ncm.Artist{{ID: 6452, Name: "周杰伦"}}, Duration: 319000},
				{ID: 103, Name: "稻香", Artists: []ncm.Artist{{ID: 6452, Name: "周杰伦"}}, Duration: 223000, Fee: 1},
				{ID: 104, Name: "手牵手", Artists: []ncm.Artist{{ID: 6452, Name: "周杰伦"}}, Duration: 280000},
			},
		}, nil
	}

	qqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Req struct {
				Method string `json:"method"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		switch req.Req.Method {
		case "DoSearchForQQMusicDesktop":
			_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"body":{"singer":{"list":[
				{"singerMID":"0025NhlN2yWrP4","singerName":"周杰伦","songNum":1012}
			]}}}}}`))
		case "GetSingerSongList":
			_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"totalNum":1012,"songList":[
				{"songInfo":{"id":1,"mid":"qq1","title":"发如雪","interval":299,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"十一月的萧邦","mid":"a1"}}},
				{"songInfo":{"id":2,"mid":"qq2","title":"晴天","interval":269,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"叶惠美","mid":"a2"}}},
				{"songInfo":{"id":3,"mid":"qq3","title":"稻香","interval":223,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"魔杰座","mid":"a3"}}},
				{"songInfo":{"id":4,"mid":"qq4","title":"七里香","interval":299,"singer":[{"name":"周杰伦","mid":"0025NhlN2yWrP4"}],"album":{"name":"七里香","mid":"a4"}}}
			]}}}`))
		}
	}))
	t.Cleanup(qqSrv.Close)
	origURL := qq.SetSearchURLForTest(qqSrv.URL)
	t.Cleanup(func() { qq.SetSearchURLForTest(origURL) })

	// 1) QQ-rooted Jay Chou pairs with 6452 (NOT 122200643 Jay) even with only 1 overlapping hot track.
	b := New(qq.New(""))
	b.SetMergeDuplicates(true)
	tr := b.convert(music.Track{
		Source:  "qq",
		ID:      "qq1",
		Name:    "发如雪",
		Artists: []string{"周杰伦"},
		Extra:   map[string]string{"artist_mids": "0025NhlN2yWrP4"},
	})
	qqID := tr.Artists[0].ID
	prof, err := b.ArtistDetail(qqID)
	if err != nil {
		t.Fatal(err)
	}
	if b.ArtistNeteaseID(qqID) != 6452 || prof.BriefDesc != "正牌周杰伦" {
		t.Fatalf("paired wrong NetEase artist: id=%d desc=%q", b.ArtistNeteaseID(qqID), prof.BriefDesc)
	}
	for _, s := range prof.Songs {
		if s.Name == "秒退的户口本就你一人" {
			t.Fatalf("imposter song leaked into artist page: %+v", prof.Songs)
		}
	}

	// 2) NetEase-rooted 6452 lazily pairs QQ with single overlap and interleaves QQ hot tracks near the top.
	b2 := New(qq.New(""))
	b2.SetMergeDuplicates(true)
	neProf, err := b2.ArtistDetail(6452)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b2.ArtistPair(6452); !ok {
		t.Fatal("expected NetEase 6452 to pair with QQ Jay Chou on 1 overlapping track")
	}
	if len(neProf.Songs) < 2 || neProf.Songs[1].Name != "发如雪" {
		t.Fatalf("expected interleaved QQ hot track near top, got %v", []string{neProf.Songs[0].Name, neProf.Songs[1].Name})
	}
}
