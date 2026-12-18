package qq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
)

// 歌手搜索走 DoSearchForQQMusicDesktop + search_type=1，body 无 total 时也能解出 singer.list。
func TestSearchArtistsType1(t *testing.T) {
	var (
		calls      int
		gotMethod  string
		gotModule  string
		gotType    int
		gotGrp     int
		gotPerPage int
		gotPage    int
		gotQuery   string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost {
			t.Errorf("想要 POST，得到 %s", r.Method)
		}
		var reqBody struct {
			Req struct {
				Module string `json:"module"`
				Method string `json:"method"`
				Param  struct {
					Grp        int    `json:"grp"`
					NumPerPage int    `json:"num_per_page"`
					PageNum    int    `json:"page_num"`
					Query      string `json:"query"`
					SearchType int    `json:"search_type"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatalf("请求 JSON 解析失败: %v", err)
		}
		gotModule = reqBody.Req.Module
		gotMethod = reqBody.Req.Method
		gotGrp = reqBody.Req.Param.Grp
		gotPerPage = reqBody.Req.Param.NumPerPage
		gotPage = reqBody.Req.Param.PageNum
		gotQuery = reqBody.Req.Param.Query
		gotType = reqBody.Req.Param.SearchType

		_, _ = w.Write([]byte(`{
			"req": {
				"code": 0,
				"data": {
					"body": {
						"singer": {
							"list": [
								{
									"singerMID": "0025NhlN2yWrP4",
									"singerName": "周杰伦",
									"singerPic": "https://y.gtimg.cn/music/photo_new/T001R300x300M0000025NhlN2yWrP4.jpg",
									"songNum": 520
								},
								{
									"singerMID": "001BLpXF2DyJe2",
									"singerName": "林俊杰",
									"singerPic": "",
									"songNum": 410
								},
								{
									"singerMID": "",
									"singerName": "无 MID 应跳过",
									"songNum": 1
								}
							]
						}
					}
				}
			}
		}`))
	}))
	t.Cleanup(srv.Close)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	artists, err := New("").SearchArtists(context.Background(), "周杰伦", 10, 0)
	if err != nil {
		t.Fatalf("搜索歌手失败: %v", err)
	}
	if calls != 1 {
		t.Fatalf("歌手搜索只应发 1 次请求（不混入 user），得到 %d 次", calls)
	}
	if gotModule != "music.search.SearchCgiService" || gotMethod != "DoSearchForQQMusicDesktop" {
		t.Errorf("module/method 不对: %s / %s", gotModule, gotMethod)
	}
	if gotType != 1 || gotGrp != 1 || gotPerPage != 10 || gotPage != 1 || gotQuery != "周杰伦" {
		t.Errorf("请求参数不对: type=%d grp=%d num_per_page=%d page_num=%d query=%q",
			gotType, gotGrp, gotPerPage, gotPage, gotQuery)
	}
	if len(artists) != 2 {
		t.Fatalf("想要 2 位歌手（空 MID 应跳过），得到 %d: %+v", len(artists), artists)
	}
	if artists[0].Mid != "0025NhlN2yWrP4" || artists[0].Name != "周杰伦" || artists[0].SongNum != 520 ||
		artists[0].PicURL != "https://y.gtimg.cn/music/photo_new/T001R300x300M0000025NhlN2yWrP4.jpg" {
		t.Errorf("首位歌手映射不对: %+v", artists[0])
	}
	wantFallbackPic := "https://y.gtimg.cn/music/photo_new/T001R500x500M000001BLpXF2DyJe2.jpg"
	if artists[1].PicURL != wantFallbackPic || artists[1].SongNum != 410 {
		t.Errorf("空 singerPic 应补全默认头像且保留 songNum: %+v", artists[1])
	}
}

// offset 应正确换算为第二页（page_num=2）。
func TestSearchArtistsOffsetSecondPage(t *testing.T) {
	var gotPerPage, gotPage int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody struct {
			Req struct {
				Param struct {
					NumPerPage int `json:"num_per_page"`
					PageNum    int `json:"page_num"`
					SearchType int `json:"search_type"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatalf("请求 JSON 解析失败: %v", err)
		}
		if reqBody.Req.Param.SearchType != 1 {
			t.Errorf("想要 search_type=1，得到 %d", reqBody.Req.Param.SearchType)
		}
		gotPerPage = reqBody.Req.Param.NumPerPage
		gotPage = reqBody.Req.Param.PageNum
		_, _ = w.Write([]byte(`{
			"req": {
				"code": 0,
				"data": {
					"body": {
						"singer": {
							"list": [
								{
									"singerMID": "003Nz2So3XXYek",
									"singerName": "陈奕迅",
									"singerPic": "https://y.gtimg.cn/music/photo_new/T001R300x300M000003Nz2So3XXYek.jpg",
									"songNum": 680
								}
							]
						}
					}
				}
			}
		}`))
	}))
	t.Cleanup(srv.Close)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	artists, err := New("").SearchArtists(context.Background(), "陈", 20, 20)
	if err != nil {
		t.Fatalf("第二页搜索失败: %v", err)
	}
	if gotPerPage != 20 || gotPage != 2 {
		t.Errorf("想要 num_per_page=20, page_num=2，得到 %d / %d", gotPerPage, gotPage)
	}
	if len(artists) != 1 || artists[0].Mid != "003Nz2So3XXYek" || artists[0].SongNum != 680 {
		t.Errorf("第二页结果不对: %+v", artists)
	}
}

// 歌手歌曲接口按 latest 映射 order(1热门/2最新)，解析 totalNum 与 songList[].songInfo。
func TestArtistSongsHotLatestAndTotalNum(t *testing.T) {
	type capturedReq struct {
		module    string
		method    string
		singerMid string
		order     int
		num       int
		begin     int
	}
	var got []capturedReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody struct {
			Req struct {
				Module string `json:"module"`
				Method string `json:"method"`
				Param  struct {
					SingerMid string `json:"singerMid"`
					Order     int    `json:"order"`
					Num       int    `json:"num"`
					Begin     int    `json:"begin"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatalf("请求 JSON 解析失败: %v", err)
		}
		got = append(got, capturedReq{
			module:    reqBody.Req.Module,
			method:    reqBody.Req.Method,
			singerMid: reqBody.Req.Param.SingerMid,
			order:     reqBody.Req.Param.Order,
			num:       reqBody.Req.Param.Num,
			begin:     reqBody.Req.Param.Begin,
		})

		if reqBody.Req.Param.Order == 1 {
			_, _ = w.Write([]byte(`{
				"req": {
					"code": 0,
					"data": {
						"totalNum": 428,
						"songList": [
							{
								"songInfo": {
									"id": 97773,
									"mid": "0039MnYb0qxYhV",
									"name": "晴天",
									"interval": 269,
									"singer": [{"name": "周杰伦"}],
									"album": {"name": "叶惠美", "mid": "0024bjiL2aocxT"}
								}
							},
							{
								"songInfo": {
									"id": 0,
									"mid": "",
									"name": "空 MID 应跳过"
								}
							}
						]
					}
				}
			}`))
			return
		}

		_, _ = w.Write([]byte(`{
			"req": {
				"code": 0,
				"data": {
					"totalNum": 429,
					"songList": [
						{
							"songInfo": {
								"id": 362857690,
								"mid": "001qvvgF38HVc4",
								"title": "最伟大的作品",
								"interval": 305,
								"singer": [{"name": "周杰伦"}],
								"album": {"name": "最伟大的作品", "mid": "003RMaRI1iFoYd"}
							}
						}
					]
				}
			}
		}`))
	}))
	t.Cleanup(srv.Close)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	c := New("")

	hotTracks, hotTotal, err := c.ArtistSongs(context.Background(), "0025NhlN2yWrP4", 50, 0, false)
	if err != nil {
		t.Fatalf("取热门歌曲失败: %v", err)
	}
	if hotTotal != 428 {
		t.Errorf("热门 totalNum 应为 428，得到 %d", hotTotal)
	}
	if len(hotTracks) != 1 {
		t.Fatalf("热门曲目应有 1 首，得到 %d", len(hotTracks))
	}
	tr := hotTracks[0]
	if tr.Source != "qq" || tr.ID != "0039MnYb0qxYhV" || tr.Name != "晴天" {
		t.Errorf("热门曲目基本字段不对: %+v", tr)
	}
	if len(tr.Artists) != 1 || tr.Artists[0] != "周杰伦" || tr.Album != "叶惠美" {
		t.Errorf("热门曲目歌手/专辑不对: %+v", tr)
	}
	if tr.Duration != 269*time.Second || tr.Cover != "https://y.qq.com/music/photo_new/T002R800x800M0000024bjiL2aocxT.jpg" {
		t.Errorf("热门曲目时长或封面不对: duration=%v cover=%q", tr.Duration, tr.Cover)
	}
	if tr.Extra[SongNumberKey] != "97773" {
		t.Errorf("应复用 qqSong.track() 保留 song_id: %v", tr.Extra)
	}

	latestTracks, latestTotal, err := c.ArtistSongs(context.Background(), "0025NhlN2yWrP4", 30, 30, true)
	if err != nil {
		t.Fatalf("取最新歌曲失败: %v", err)
	}
	if latestTotal != 429 {
		t.Errorf("最新 totalNum 应为 429，得到 %d", latestTotal)
	}
	if len(latestTracks) != 1 || latestTracks[0].ID != "001qvvgF38HVc4" || latestTracks[0].Name != "最伟大的作品" {
		t.Errorf("最新曲目映射不对: %+v", latestTracks)
	}

	if len(got) != 2 {
		t.Fatalf("应发起 2 次请求，得到 %d", len(got))
	}
	if got[0].module != "musichall.song_list_server" || got[0].method != "GetSingerSongList" ||
		got[0].singerMid != "0025NhlN2yWrP4" || got[0].order != 1 || got[0].num != 50 || got[0].begin != 0 {
		t.Errorf("热门请求参数不对: %+v", got[0])
	}
	if got[1].module != "musichall.song_list_server" || got[1].method != "GetSingerSongList" ||
		got[1].singerMid != "0025NhlN2yWrP4" || got[1].order != 2 || got[1].num != 30 || got[1].begin != 30 {
		t.Errorf("最新请求参数不对: %+v", got[1])
	}
}

// 接口返回非零 code 时要报错，不把错误吞成空列表。
func TestArtistErrorCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"req":{"code":2001}}`))
	}))
	t.Cleanup(srv.Close)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	c := New("")
	if _, err := c.SearchArtists(context.Background(), "周杰伦", 10, 0); err == nil || !strings.Contains(err.Error(), "2001") {
		t.Fatalf("SearchArtists 应返回包含错误码的错误，得到 %v", err)
	}
	if _, _, err := c.ArtistSongs(context.Background(), "0025NhlN2yWrP4", 10, 0, false); err == nil || !strings.Contains(err.Error(), "2001") {
		t.Fatalf("ArtistSongs 应返回包含错误码的错误，得到 %v", err)
	}
}

// SearchArtists 传超过 30 的 limit 时需钳制为 30，避免 QQ 服务端返回空列表。
func TestSearchArtistsClampsLimitTo30(t *testing.T) {
	var gotPerPage, gotPage int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody struct {
			Req struct {
				Param struct {
					NumPerPage int `json:"num_per_page"`
					PageNum    int `json:"page_num"`
				} `json:"param"`
			} `json:"req"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatal(err)
		}
		gotPerPage = reqBody.Req.Param.NumPerPage
		gotPage = reqBody.Req.Param.PageNum
		_, _ = w.Write([]byte(`{"req":{"code":0,"data":{"body":{"singer":{"list":[]}}}}}`))
	}))
	t.Cleanup(srv.Close)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	_, err := New("").SearchArtists(context.Background(), "周杰伦", 60, 0)
	if err != nil {
		t.Fatal(err)
	}
	if gotPerPage != 30 || gotPage != 1 {
		t.Fatalf("num_per_page=%d page_num=%d, want 30 / 1", gotPerPage, gotPage)
	}
}

// 登录态搜歌必须使用整型的 num_per_page / page_num，且返回歌手 mid 供跳转歌手页。
func TestSearchDesktopIntegerParamsAndArtistMids(t *testing.T) {
	var gotPerPage, gotPage float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		param := body["req"].(map[string]any)["param"].(map[string]any)
		var ok1, ok2 bool
		gotPerPage, ok1 = param["num_per_page"].(float64)
		gotPage, ok2 = param["page_num"].(float64)
		if !ok1 || !ok2 {
			t.Fatalf("num_per_page / page_num 必须为 JSON 数字，实际为 %T / %T", param["num_per_page"], param["page_num"])
		}
		_, _ = w.Write([]byte(`{
			"req": {
				"code": 0,
				"data": {
					"body": {
						"song": {
							"list": [
								{
									"id": 97773,
									"mid": "0039MnYb0qxYhV",
									"title": "晴天",
									"interval": 269,
									"singer": [
										{"name": "周杰伦", "mid": "0025NhlN2yWrP4"}
									],
									"album": {"name": "叶惠美", "mid": "0024bjiL2aocxT"},
									"file": {"media_mid": "0039MnYb0qxYhV"}
								}
							]
						}
					}
				}
			}
		}`))
	}))
	t.Cleanup(srv.Close)
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })

	c := New("uin=12345; qqmusic_key=testkey")
	tracks, err := c.SearchPage(context.Background(), "周杰伦", music.KindSong, 60, 60)
	if err != nil {
		t.Fatal(err)
	}
	if gotPerPage != 60 || gotPage != 2 {
		t.Fatalf("num_per_page=%v page_num=%v, want 60 / 2", gotPerPage, gotPage)
	}
	if len(tracks) != 1 || tracks[0].Extra["artist_mids"] != "0025NhlN2yWrP4" {
		t.Fatalf("tracks=%+v, want artist_mids=0025NhlN2yWrP4", tracks)
	}
}
