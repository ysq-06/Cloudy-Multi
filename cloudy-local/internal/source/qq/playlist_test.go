package qq

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 歌单详情：dirinfo 给元信息，songlist 给曲目。
func TestPlaylistParses(t *testing.T) {
	body := `{"req_1":{"code":0,"data":{"code":0,
		"dirinfo":{"id":7011264346,"title":"新建歌单1","picurl":"http://p/1.jpg",
			"songnum":30,"creator":{"nick":"向日葵的执着"}},
		"songlist":[
			{"mid":"000wQKxt0RsPvT","name":"你要的爱","interval":240,
			 "singer":[{"name":"戴佩妮"}],"album":{"name":"Penny"}},
			{"mid":"","name":"没有 mid 的歌"}]}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") == "" {
			t.Error("要带 Referer")
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := playlistURL
	playlistURL = srv.URL
	t.Cleanup(func() { playlistURL = old })

	pl, tracks, err := New("").Playlist(context.Background(), "7011264346", 10)
	if err != nil {
		t.Fatal(err)
	}
	if pl.Name != "新建歌单1" || pl.Count != 30 || pl.Owner != "向日葵的执着" {
		t.Errorf("歌单信息不对：%+v", pl)
	}
	if len(tracks) != 1 {
		t.Fatalf("没有 mid 的歌应被丢掉，得到 %d 首", len(tracks))
	}
	got := tracks[0]
	if got.ID != "000wQKxt0RsPvT" || got.Name != "你要的爱" || got.Artists[0] != "戴佩妮" {
		t.Errorf("曲目不对：%+v", got)
	}
	if got.Duration.Seconds() != 240 {
		t.Errorf("时长应为 240 秒，得到 %v", got.Duration)
	}
}

// 榜单：topID 是字符串、total_song_num 是数字，两种都要能吃下。
func TestChartParsesLooseTypes(t *testing.T) {
	body := `{"code":0,"total_song_num":300,"update_time":"2026-11-25",
		"topinfo":{"topID":"26","ListName":"巅峰榜·热歌","pic":"http://p/top.jpg"},
		"songlist":[{"data":{"songmid":"0039MnYb0qxYhV","songname":"晴天","interval":"269",
			"singer":[{"name":"周杰伦"}],"albumname":"叶惠美"}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := toplistURL
	toplistURL = srv.URL
	t.Cleanup(func() { toplistURL = old })

	// 26 是榜单 id，会走榜单接口。
	pl, tracks, err := New("").Playlist(context.Background(), "26", 3)
	if err != nil {
		t.Fatal(err)
	}
	if pl.Name != "巅峰榜·热歌" || pl.Count != 300 {
		t.Errorf("榜单信息不对：%+v", pl)
	}
	if len(tracks) != 1 || tracks[0].ID != "0039MnYb0qxYhV" {
		t.Fatalf("曲目没解出来：%+v", tracks)
	}
	if tracks[0].Album != "叶惠美" {
		t.Errorf("榜单里的专辑名没取到：%q", tracks[0].Album)
	}
	if len(pl.Preview) != 1 {
		t.Errorf("预览应只有一行：%+v", pl.Preview)
	}
}

// 一个榜下线了，别的照常返回。
func TestChartsSkipsFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "topid=26") {
			_, _ = w.Write([]byte(`{"code":0,"topinfo":{"ListName":"热歌"},"total_song_num":300}`))
			return
		}
		// 其余榜全部报错
		_, _ = w.Write([]byte(`{"code":-1}`))
	}))
	defer srv.Close()
	old := toplistURL
	toplistURL = srv.URL
	t.Cleanup(func() { toplistURL = old })

	charts, err := New("").Charts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(charts) != 1 || charts[0].ID != "26" {
		t.Fatalf("只想剩热歌榜，得到 %+v", charts)
	}
}

// 全部失败才算失败。
func TestChartsAllFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":-1}`))
	}))
	defer srv.Close()
	old := toplistURL
	toplistURL = srv.URL
	t.Cleanup(func() { toplistURL = old })

	if _, err := New("").Charts(context.Background()); err == nil {
		t.Fatal("想要错误，得到 nil")
	}
}

// 歌单 ID 不是数字要报错，不能当成榜单去查。
func TestPlaylistBadID(t *testing.T) {
	_, _, err := New("").Playlist(context.Background(), "abc", 5)
	if err == nil || !strings.Contains(err.Error(), "abc") {
		t.Fatalf("想要带 ID 的错误，得到 %v", err)
	}
}
