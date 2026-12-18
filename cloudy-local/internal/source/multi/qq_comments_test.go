package multi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

type qqFixtureTransport func(*http.Request) (*http.Response, error)

func (f qqFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestQQCommentReadRoutingAndPagination(t *testing.T) {
	var reads []string
	var readsMu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v8/fcg-bin/fcg_v8_toplist_cp.fcg" {
			fmt.Fprint(w, `{"code":0,"topinfo":{"ListName":"榜"},"total_song_num":1,"songlist":[{"data":{"songmid":"chartMID","songid":"303","songname":"榜单曲"}}]}`)
			return
		}
		var req map[string]struct {
			Module string         `json:"module"`
			Method string         `json:"method"`
			Param  map[string]any `json:"param"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req["req"].Module == "music.search.SearchCgiService" {
			fmt.Fprint(w, `{"req":{"code":0,"data":{"body":{"item_song":[{"id":101,"mid":"searchMID","title":"搜索曲"}]}}}}`)
			return
		}
		if req["req_1"].Method == "uniform_get_Dissinfo" {
			fmt.Fprint(w, `{"req_1":{"code":0,"data":{"dirinfo":{"id":1234567890,"title":"歌单"},"songlist":[{"id":"202","mid":"playlistMID","name":"歌单曲"}]}}}`)
			return
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || req["comm"].Param != nil {
			t.Error("comments were not anonymous")
		}
		read := req["req_0"]
		readsMu.Lock()
		defer readsMu.Unlock()
		if read.Param["PageSize"] == float64(1) {
			reads = append(reads, fmt.Sprintf("count:%s", read.Param["BizId"]))
			if len(req) != 2 || read.Method != "GetNewCommentList" || read.Param["BizType"] != float64(1) || read.Param["PageNum"] != float64(0) || read.Param["LastCommentSeqNo"] != "" {
				t.Errorf("invalid count payload: %+v", req)
			}
			fmt.Fprint(w, `{"code":0,"req_0":{"code":0,"data":{"CommentList":{"Comments":[],"Total":0,"HasMore":0}}}}`)
			return
		}
		if read.Module != "music.globalComment.CommentRead" || read.Method != "GetNewCommentList" || read.Param["BizType"] != float64(1) || read.Param["PageSize"] != float64(10) || read.Param["WithHot"] != float64(0) || read.Param["FromCommentId"] != "" {
			t.Errorf("invalid latest payload: %+v", read)
		}
		id := read.Param["BizId"]
		page := read.Param["PageNum"]
		reads = append(reads, fmt.Sprintf("%s:%v", id, page))
		if page == float64(1) {
			if len(req) != 2 || read.Param["LastCommentSeqNo"] != "1706629921767483392" {
				t.Errorf("invalid cursor page request: %+v", req)
			}
			fmt.Fprint(w, `{"code":0,"req_0":{"code":0,"data":{"CommentList":{"Comments":[{"CmId":"page-two","SeqNo":"1686068994768977921"}],"Total":21,"HasMore":1}}}}`)
			return
		}
		if page == float64(2) {
			if len(req) != 2 || read.Param["LastCommentSeqNo"] != "1686068994768977921" {
				t.Errorf("invalid cursor page request: %+v", req)
			}
			fmt.Fprint(w, `{"code":0,"req_0":{"code":0,"data":{"CommentList":{"Comments":[{"CmId":"page-two","SeqNo":"1686068994768977921"}],"Total":21,"HasMore":1}}}}`)
			return
		}
		if hot := req["req_1"]; len(req) != 3 || hot.Method != "GetHotCommentList" || hot.Param["BizId"] != id || hot.Param["PageSize"] != float64(10) || read.Param["LastCommentSeqNo"] != "" {
			t.Errorf("invalid first page hot/latest payload: %+v", req)
		}
		fmt.Fprint(w, `{"code":0,"req_0":{"code":0,"data":{"CommentList":{"Comments":[{"CmId":"opaque-comment","SeqNo":"1706629921767483392","Nick":"读者","Content":"评论","PubTime":1710000000,"PraiseNum":4,"Location":"上海"}],"Total":21,"HasMore":1}}},"req_1":{"code":0,"data":{"CommentList":{"Comments":[{"CmId":"opaque-comment","Content":"同一条"}],"Total":1}}}}`)
	}))
	defer srv.Close()
	baseURL, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	upstream, _ := url.Parse("https://u.y.qq.com/")
	jar.SetCookies(upstream, []*http.Cookie{{Name: "fixture", Value: "not-public"}})
	source := qq.New("fixture_not_credentials=discarded")
	source.HTTP = &http.Client{Jar: jar, Transport: qqFixtureTransport(func(r *http.Request) (*http.Response, error) {
		fixtureReq := r.Clone(r.Context())
		fixtureReq.URL.Scheme, fixtureReq.URL.Host = baseURL.Scheme, baseURL.Host
		fixtureReq.Host = baseURL.Host
		return http.DefaultTransport.RoundTrip(fixtureReq)
	})}
	b := New(source)
	b.SetSearchMode(ModeQQ)
	ctx := context.Background()
	search, err := b.SearchPage("测试", ncm.SearchSongs, 20, 0)
	if err != nil || len(search.Songs) != 1 {
		t.Fatalf("search: %+v %v", search, err)
	}
	searchID := search.Songs[0].ID
	// Re-register without the numeric ID; it must not erase the ID from search.
	b.convert(music.Track{Source: "qq", ID: "searchMID"})
	first, cursor, err := b.QQCommentsPage(ctx, searchID, 0, 10, "")
	if err != nil || len(first.Hot) != 1 || len(first.Latest) != 1 || first.Total != 21 || !first.More || cursor != "1706629921767483392" {
		t.Fatalf("page one: %+v %v", first, err)
	}
	c := first.Latest[0]
	if c.ID == 0 || c.ID != first.Hot[0].ID || c.Time != 1710000000000 || c.User.Nickname != "读者" || c.Content != "评论" || c.LikedCount != 4 || c.Liked || c.IPLocation.Location != "上海" {
		t.Errorf("incorrect QQ comment conversion: %+v", c)
	}
	second, cursor, err := b.QQCommentsPage(ctx, searchID, 10, 10, cursor)
	if err != nil || len(second.Hot) != 0 || len(second.Latest) != 1 || second.Latest[0].ID == c.ID || second.Total != 21 || !second.More || cursor != "1686068994768977921" {
		t.Fatalf("page two: %+v %v", second, err)
	}
	third, cursor, err := b.QQCommentsPage(ctx, searchID, 20, 10, cursor)
	if err != nil || len(third.Latest) != 0 || third.More || cursor != "" {
		t.Fatalf("repeated upstream page did not terminate: %+v %q %v", third, cursor, err)
	}
	for _, tc := range []struct {
		id, numeric string
	}{{"1234567890", "202"}, {"26", "303"}} {
		pl, err := b.PlaylistDetail(b.convertPlaylist(music.Playlist{Source: "qq", ID: tc.id}).ID)
		if err != nil || len(pl.Tracks) != 1 {
			t.Fatalf("playlist/chart: %+v %v", pl, err)
		}
		count, err := b.QQCommentCount(ctx, pl.Tracks[0].ID)
		readsMu.Lock()
		if err != nil || count != 0 || reads[len(reads)-1] != "count:"+tc.numeric {
			readsMu.Unlock()
			t.Fatalf("count: %d %v calls=%v", count, err, reads)
		}
		readsMu.Unlock()
	}
	if _, _, err := b.QQCommentsPage(ctx, 101, 0, 10, ""); !errors.Is(err, music.ErrNotSupported) {
		t.Fatalf("raw QQ numeric ID must not route without registration: %v", err)
	}
	if _, _, err := b.QQCommentsPage(ctx, searchID, 1, 10, "1706629921767483392"); err == nil {
		t.Fatal("misaligned offset silently repeated first page")
	}
	if _, _, err := b.QQCommentsPage(ctx, searchID, 10, 10, ""); err == nil {
		t.Fatal("missing cursor silently repeated first page")
	}
	readsMu.Lock()
	defer readsMu.Unlock()
	if got := fmt.Sprint(reads); got != "[101:0 101:1 101:2 count:202 count:303]" {
		t.Errorf("unexpected upstream requests: %s", got)
	}
}

func fixtureQQDetailResponse(t *testing.T, req *http.Request, raw []byte, call int, matching bool) *http.Response {
	t.Helper()
	var body string
	if call == 1 {
		if !strings.Contains(string(raw), `"method":"get_song_detail_yqq"`) || !strings.Contains(string(raw), `"song_mid":"requestedMID"`) {
			t.Errorf("invalid detail request: %s", raw)
		}
		mid := "anotherMID"
		if matching {
			mid = "requestedMID"
		}
		body = fmt.Sprintf(`{"code":0,"req_0":{"code":0,"data":{"track_info":{"mid":%q,"id":808}}}}`, mid)
	} else {
		if !strings.Contains(string(raw), `"method":"GetNewCommentList"`) || !strings.Contains(string(raw), `"BizId":"808"`) || !strings.Contains(string(raw), `"PageSize":1`) {
			t.Errorf("wrong numeric ID used after MID check: %s", raw)
		}
		body = `{"code":0,"req_0":{"code":0,"data":{"CommentList":{"Comments":[{"CmId":"count-sample"}],"Total":9,"HasMore":1}}}}`
	}
	return &http.Response{StatusCode: http.StatusOK, Request: req, Body: io.NopCloser(strings.NewReader(body))}
}

func TestQQCommentsMissingNumericIDResolvesOnlyMatchingMID(t *testing.T) {
	for _, matching := range []bool{true, false} {
		t.Run(fmt.Sprint(matching), func(t *testing.T) {
			calls := 0
			source := qq.New("")
			source.HTTP = &http.Client{Transport: qqFixtureTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				return fixtureQQDetailResponse(t, r, raw, calls, matching), nil
			})}
			b := New(source)
			id := b.convert(music.Track{Source: "qq", ID: "requestedMID"}).ID
			count, err := b.QQCommentCount(context.Background(), id)
			if matching && (err != nil || count != 9 || calls != 2) || !matching && (err == nil || count != -1 || calls != 1) {
				t.Errorf("count=%d err=%v calls=%d matching=%v", count, err, calls, matching)
			}
		})
	}
}
