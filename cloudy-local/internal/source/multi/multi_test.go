package multi

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
)

// hasNonChineseLyrics should detect Latin lyrics while ignoring ASCII-only LRC timestamps.
func TestHasNonChineseLyricsDetectsLatinWithoutTimestampFalsePositive(t *testing.T) {
	tests := []struct {
		name string
		lrc  string
		want bool
	}{
		{name: "english lyric", lrc: "[00:01.00]Never let me go", want: true},
		{name: "romanian lyric", lrc: "[00:01.00]Încă o zi", want: true},
		{name: "timestamp only", lrc: "[00:01.00]12345", want: false},
		{name: "chinese lyric", lrc: "[00:01.00]故事的小黄花", want: false},
		{name: "japanese lyric", lrc: "[00:01.00]夜に駆ける", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasNonChineseLyrics(tt.lrc); got != tt.want {
				t.Fatalf("hasNonChineseLyrics(%q) = %v, want %v", tt.lrc, got, tt.want)
			}
		})
	}
}

// fakeProvider 是可编程的源，不发请求。
type fakeProvider struct {
	name   music.Source
	tracks []music.Track
	err    error
	calls  int

	streamErr     error
	streamURL     string
	streamFn      func(context.Context, music.Track, music.Quality) (*music.Stream, error)
	searchFn      func(string) []music.Track
	lastQuality   music.Quality
	servedQuality music.Quality
	lyrics        *music.Lyrics
}

func (f *fakeProvider) Name() music.Source { return f.name }

func (f *fakeProvider) Search(_ context.Context, query string, _ music.Kind, _ int) ([]music.Track, error) {
	f.calls++
	if f.searchFn != nil {
		return f.searchFn(query), f.err
	}
	return f.tracks, f.err
}

func (f *fakeProvider) Stream(ctx context.Context, t music.Track, q music.Quality) (*music.Stream, error) {
	f.lastQuality = q
	if f.streamFn != nil {
		return f.streamFn(ctx, t, q)
	}
	if f.streamErr != nil {
		return nil, f.streamErr
	}
	return &music.Stream{URL: f.streamURL, Format: "mp3", Quality: f.servedQuality}, nil
}

func TestQQActualStreamQuality(t *testing.T) {
	p := &fakeProvider{name: "qq", streamURL: "https://audio.example/qq.mp3"}
	b := New(p)
	id := b.convert(music.Track{Source: "qq", ID: "test-qq-mid"}).ID
	if !b.IsQQTrack(id) || b.IsQQTrack(-1) || b.IsQQTrack(42) {
		t.Fatal("QQ 曲目识别错误")
	}
	for _, tc := range []struct {
		served music.Quality
		level  string
	}{{music.QualityHigh, "exhigh"}, {music.QualityStandard, "standard"}, {music.QualityLossless, ""}} {
		p.servedQuality = tc.served
		s, err := b.Stream(context.Background(), id, "hires")
		if err != nil || s.Source != "qq" || s.Level != tc.level || p.lastQuality != music.QualityHigh {
			t.Fatalf("QQ 实际档位=%+v，err=%v；预期 %q", s, err, tc.level)
		}
	}
}

func (f *fakeProvider) Lyrics(context.Context, music.Track) (*music.Lyrics, error) {
	if f.lyrics == nil {
		return &music.Lyrics{}, nil
	}
	return f.lyrics, nil
}

func (f *fakeProvider) Playlists(context.Context) ([]music.Playlist, error) {
	return nil, music.ErrNotSupported
}

func (f *fakeProvider) PlaylistTracks(context.Context, music.Playlist) ([]music.Track, error) {
	return nil, music.ErrNotSupported
}

func cloudy() *fakeProvider {
	return &fakeProvider{
		name: "netease",
		tracks: []music.Track{{
			Source: "netease", ID: "66842", Name: "十年",
			Artists: []string{"陈奕迅"}, Album: "黑白灰",
		}},
		streamURL: "http://cdn/ne.mp3",
	}
}

func qqm() *fakeProvider {
	return &fakeProvider{
		name: "qq",
		tracks: []music.Track{{
			Source: "qq", ID: "0042rlGx2WHBrG", Name: "晴天 (深情版)",
			Artists: []string{"Lucky小爱"}, Album: "晴天",
		}},
		streamURL: "http://cdn/qq.mp3",
	}
}

// 两个源的结果合并，网易云的 ID 保持原值（历史与收藏还靠它）。
func TestSearchMergesSources(t *testing.T) {
	b := New(cloudy(), qqm())
	res, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Songs) != 2 {
		t.Fatalf("想要 2 条，得到 %d", len(res.Songs))
	}
	if res.Songs[0].ID != 66842 {
		t.Errorf("网易云的 ID 应保持原值，得到 %d", res.Songs[0].ID)
	}
	if res.Songs[1].ID >= 0 {
		t.Errorf("QQ 曲目应拿到负数合成 ID，得到 %d", res.Songs[1].ID)
	}
	if res.Total != 2 {
		t.Errorf("Total 应为 2，得到 %d", res.Total)
	}
	// 源名缀在专辑后面，界面上才分得出来。
	if !strings.Contains(res.Songs[1].Album.Name, "QQ") {
		t.Errorf("QQ 曲目应标出来源：%q", res.Songs[1].Album.Name)
	}
}

// 源开关：只看网易云、只看 QQ、聚合各问哪些源（REQ-025）。
func TestSearchSourceModes(t *testing.T) {
	newB := func() (*Bridge, *fakeProvider, *fakeProvider) {
		a, q := cloudy(), qqm()
		return New(a, q), a, q
	}

	b, a, q := newB()
	b.SetSearchMode(ModeNetease)
	res, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.calls != 1 || q.calls != 0 {
		t.Fatalf("只看网易云时各源请求数：netease=%d qq=%d", a.calls, q.calls)
	}
	for _, s := range res.Songs {
		if s.ID < 0 {
			t.Fatal("只看网易云却出现了 QQ 曲目")
		}
	}

	b, a, q = newB()
	b.SetSearchMode(ModeQQ)
	res, err = b.SearchPage("晴天", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.calls != 0 || q.calls != 1 {
		t.Fatalf("只看 QQ 时各源请求数：netease=%d qq=%d", a.calls, q.calls)
	}
	for _, s := range res.Songs {
		if s.ID >= 0 {
			t.Fatal("只看 QQ 却出现了网易云曲目")
		}
	}

	b, a, q = newB()
	if _, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	if a.calls != 1 || q.calls != 1 {
		t.Fatalf("聚合时各源请求数：netease=%d qq=%d", a.calls, q.calls)
	}
}

// 切换源之后要清掉旧的结果缓存，否则看到的还是上一次模式的曲目。
func TestSearchModeClearsCache(t *testing.T) {
	a, q := cloudy(), qqm()
	br := New(a, q)
	if _, err := br.SearchPage("晴天", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	br.SetSearchMode(ModeQQ)
	if _, err := br.SearchPage("晴天", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	if q.calls != 2 {
		t.Fatalf("换模式后应重新问 QQ，得到 %d 次", q.calls)
	}
}

// 同一个词 5 分钟内重复搜索，不再把各源问一遍（REQ-022 AC-1）。
func TestSearchCachesFirstPage(t *testing.T) {
	a, q := cloudy(), qqm()
	b := New(a, q)
	first, err := b.SearchPage("周杰伦", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.SearchPage("周杰伦", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.calls != 1 || q.calls != 1 {
		t.Fatalf("各源应只被请求一次，得到 netease=%d qq=%d", a.calls, q.calls)
	}
	if len(second.Songs) != len(first.Songs) {
		t.Fatalf("缓存结果应与首次一致：%d vs %d", len(second.Songs), len(first.Songs))
	}
	// 登录态换了就不能再复用匿名时搜到的结果。
	b.SetQQCookie("uin=o1; qm_keyst=x")
	if _, err := b.SearchPage("周杰伦", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	if a.calls != 2 || q.calls != 2 {
		t.Fatalf("换登录态后应重新请求，得到 netease=%d qq=%d", a.calls, q.calls)
	}
}

// 部分源失败时不能把降级结果缓存起来，否则冷却结束后界面还是看不到它（REQ-022 AC-3）。
func TestSearchDoesNotCachePartialFailure(t *testing.T) {
	a := cloudy()
	b := New(a, &fakeProvider{name: "qq", err: errors.New("code 2001")})
	if _, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0); err != nil {
		t.Fatal(err)
	}
	if a.calls != 2 {
		t.Fatalf("部分失败时不应缓存，成功的源应被请求两次，得到 %d", a.calls)
	}
}

// 一个源失败不影响另一个（QQ 常有 2001 限流）。
func TestSearchToleratesOneFailure(t *testing.T) {
	bad := &fakeProvider{name: "qq", err: errors.New("code 2001")}
	b := New(cloudy(), bad)
	res, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatalf("不该整条失败：%v", err)
	}
	if len(res.Songs) != 1 || res.Songs[0].ID != 66842 {
		t.Fatalf("应只剩网易云的结果：%+v", res.Songs)
	}
}

// 全挂才算失败。
func TestSearchAllFail(t *testing.T) {
	b := New(&fakeProvider{name: "netease", err: errors.New("boom")},
		&fakeProvider{name: "qq", err: errors.New("boom")})
	if _, err := b.SearchPage("x", ncm.SearchSongs, 10, 0); err == nil {
		t.Fatal("想要错误，得到 nil")
	}
}

// 合成的 ID 必须稳定：同一次会话里重新搜索不能换号。
func TestSynthStable(t *testing.T) {
	a := synth("qq", "0042rlGx2WHBrG")
	b := synth("qq", "0042rlGx2WHBrG")
	c := synth("qq", "另一首")
	if a != b {
		t.Errorf("同一个曲目应得到同样的 ID：%d vs %d", a, b)
	}
	if a == c {
		t.Error("不同曲目不该撞 ID")
	}
	if a >= 0 {
		t.Errorf("合成 ID 应为负数，得到 %d", a)
	}
}

// 登记过的曲目要路由回原来的源。
func TestStreamRoutesToSource(t *testing.T) {
	q := qqm()
	b := New(cloudy(), q)
	res, _ := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)

	s, err := b.Stream(context.Background(), res.Songs[1].ID, "standard")
	if err != nil {
		t.Fatal(err)
	}
	if s.URL != "http://cdn/qq.mp3" {
		t.Errorf("应走 QQ 源，得到 %q", s.URL)
	}
	if s.Type != "mp3" {
		t.Errorf("格式没带过来：%q", s.Type)
	}
}

// 没权限要翻成播放器认识的 ErrUnavailable，否则界面会提示错东西。
func TestStreamMapsNoPermission(t *testing.T) {
	q := qqm()
	q.streamErr = music.ErrNoPermission
	b := New(cloudy(), q)
	res, _ := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)

	_, err := b.Stream(context.Background(), res.Songs[1].ID, "standard")
	if !errors.Is(err, ncm.ErrUnavailable) {
		t.Fatalf("想要 ErrUnavailable，得到 %v", err)
	}
}

// 歌词要渲染成 LRC 原文，播放器自己会解析。
func TestLyricsRendersLRC(t *testing.T) {
	q := qqm()
	q.lyrics = &music.Lyrics{Lines: []music.LyricLine{
		{At: 1 * time.Second, Text: "第一句", Trans: "first"},
		{At: 65 * time.Second, Text: "第二句"},
	}}
	b := New(cloudy(), q)
	res, _ := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)

	ly, err := b.Lyrics(res.Songs[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ly.LRC, "[00:01.00]第一句") || !strings.Contains(ly.LRC, "[01:05.00]第二句") {
		t.Errorf("LRC 渲染不对：%q", ly.LRC)
	}
	if !strings.Contains(ly.Translation, "first") {
		t.Errorf("翻译轨不对：%q", ly.Translation)
	}
	if strings.Contains(ly.Translation, "第二句") {
		t.Errorf("没有翻译的行不该进翻译轨：%q", ly.Translation)
	}
}

type fakeYRCProvider struct {
	*fakeProvider
	texts ncm.LyricTexts
}

func (f *fakeYRCProvider) LyricTexts(context.Context, music.Track) (ncm.LyricTexts, error) {
	return f.texts, nil
}

// SearchPage 登记合成 ID 曲目后，支持原始文本的源仍应保留 YRC 与罗马音。
func TestLyricsPreservesRawYRC(t *testing.T) {
	p := &fakeYRCProvider{
		fakeProvider: qqm(),
		texts: ncm.LyricTexts{
			LRC:         "[00:01.00]晴天",
			Translation: "[00:01.00]Sunny Day",
			YRC:         "[1000,2000](1000,1000,0)晴(2000,1000,0)天",
			Roman:       "[00:01.00]Qing Tian",
		},
	}
	b := New(cloudy(), p)
	res, err := b.SearchPage("晴天", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	ly, err := b.Lyrics(res.Songs[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if ly.YRC != p.texts.YRC || ly.Roman != p.texts.Roman {
		t.Fatalf("未保留 YRC/Roman：got=%+v wantYRC=%q", ly, p.texts.YRC)
	}
}

// 音质档位映射。
func TestQualityOf(t *testing.T) {
	cases := map[string]music.Quality{
		"standard": music.QualityStandard,
		"higher":   music.QualityHigh,
		"exhigh":   music.QualityHigh,
		"lossless": music.QualityLossless,
		"hires":    music.QualityLossless,
	}
	for level, want := range cases {
		if got := qualityOf(level); got != want {
			t.Errorf("%s: 想要 %v，得到 %v", level, want, got)
		}
	}
}

// 真网用例：用真实的两个源跑一遍链路。默认跳过。
func TestDefaultLive(t *testing.T) {
	if os.Getenv("MULTI_LIVE") != "1" {
		t.Skip("设置 MULTI_LIVE=1 才跑真网用例")
	}
	b := Default()
	start := time.Now()
	res, err := b.SearchPage("晴天", ncm.SearchSongs, 5, 0)
	if err != nil {
		t.Fatalf("搜索失败：%v", err)
	}
	t.Logf("耗时 %v，合并 %d 条，Total=%d", time.Since(start).Round(time.Millisecond), len(res.Songs), res.Total)

	bySource := map[string]int{}
	for _, s := range res.Songs {
		label := "netease"
		if s.ID < 0 {
			label = "qq"
		}
		bySource[label]++
		if m, ok := b.Track(s.ID); ok {
			t.Logf("  合成曲目 %d -> %s %s（%s）", s.ID, m.Source, m.Name, m.ID)
		}
	}
	t.Logf("按源统计：%v", bySource)

	// QQ 的曲目走合成 ID：桥要能路由回 QQ 并取到地址。
	// 会员曲会返回 ErrUnavailable，那是正确行为，所以要多试几首。
	tried := 0
	for _, s := range res.Songs {
		if s.ID >= 0 || tried >= 6 {
			continue
		}
		tried++
		st, err := b.Stream(context.Background(), s.ID, "standard")
		if err != nil {
			t.Logf("QQ 第 %d 首跳过 %s：%v", tried, s.Name, err)
			continue
		}
		t.Logf("QQ 取流成功：%s -> %.60s（%s）", s.Name, st.URL, st.Type)
		break
	}

	// 网易云的曲目走原路径：ID 没被登记，交给 Cloudy 自己。
	for _, s := range res.Songs {
		if s.ID < 0 {
			continue
		}
		st, err := b.Stream(context.Background(), s.ID, "standard")
		if err != nil {
			t.Logf("网易云取流跳过 %s：%v", s.Name, err)
			continue
		}
		t.Logf("网易云取流成功：%s -> %.60s", s.Name, st.URL)
		break
	}
}

// chartProvider 是会出榜单的假源。
type chartProvider struct {
	*fakeProvider
	charts []music.Playlist
}

func (c *chartProvider) Charts(context.Context) ([]music.Playlist, error) {
	return c.charts, nil
}

// playlistProvider 是能给歌单信息的假源。
type playlistProvider struct {
	*fakeProvider
	detail *music.Playlist
	tracks []music.Track
}

func (p *playlistProvider) Playlist(context.Context, string, int) (*music.Playlist, []music.Track, error) {
	return p.detail, p.tracks, nil
}

// 榜单要把两个源的都列出来，QQ 的用负数 ID 以免撞号。
func TestChartsMerges(t *testing.T) {
	old := nativeCharts
	nativeCharts = func() ([]ncm.Playlist, error) {
		return []ncm.Playlist{{ID: 3778678, Name: "热歌榜"}}, nil
	}
	t.Cleanup(func() { nativeCharts = old })

	q := &chartProvider{
		fakeProvider: &fakeProvider{name: "qq"},
		charts: []music.Playlist{{
			Source: "qq", ID: "26", Name: "巅峰榜·热歌", Count: 300, Update: "每日更新",
			Preview: []music.PreviewLine{{Name: "某歌", Artist: "某人"}},
		}},
	}
	b := New(cloudy(), q)
	charts, err := b.Charts()
	if err != nil {
		t.Fatal(err)
	}
	if len(charts) != 2 {
		t.Fatalf("想要 2 个榜单，得到 %d", len(charts))
	}
	if charts[0].ID != 3778678 {
		t.Errorf("网易云的 ID 应保持原值：%d", charts[0].ID)
	}
	qq := charts[1]
	if qq.ID >= 0 {
		t.Errorf("QQ 榜单应是负数 ID：%d", qq.ID)
	}
	if !strings.Contains(qq.Name, "QQ") || qq.UpdateFreq != "每日更新" {
		t.Errorf("榜单信息不对：%+v", qq)
	}
	if len(qq.Preview) != 1 || qq.Preview[0].First != "某歌" {
		t.Errorf("预览行没转过来：%+v", qq.Preview)
	}
}

// 点开 QQ 榜单要能拿到曲目，且曲目也登记好源。
func TestPlaylistDetailRoutesToSource(t *testing.T) {
	q := &playlistProvider{
		fakeProvider: &fakeProvider{name: "qq"},
		detail:       &music.Playlist{Source: "qq", ID: "26", Name: "热歌", Count: 300},
		tracks: []music.Track{
			{Source: "qq", ID: "000wQKxt0RsPvT", Name: "你要的爱", Artists: []string{"戴佩妮"}},
		},
	}
	b := New(cloudy(), q)

	// 先让桥认识这个榜单。
	pl := b.convertPlaylist(music.Playlist{Source: "qq", ID: "26", Name: "热歌", Count: 300})
	b.mu.Lock()
	b.playlists[pl.ID] = music.Playlist{Source: "qq", ID: "26"}
	b.mu.Unlock()

	detail, err := b.PlaylistDetail(pl.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Tracks) != 1 || detail.Tracks[0].Name != "你要的爱" {
		t.Fatalf("曲目不对：%+v", detail.Tracks)
	}
	if detail.Tracks[0].ID >= 0 {
		t.Errorf("曲目应拿到合成 ID：%d", detail.Tracks[0].ID)
	}
	if _, ok := b.Track(detail.Tracks[0].ID); !ok {
		t.Error("曲目应该登记过，否则播放时找不到源")
	}
}

// 评论总数未知时按原源优先顺序逐轮合并（1+1）。
// 全排在后面的话，QQ 的结果会落在 60 条之后，界面上翻不到。
func TestSearchInterleaves(t *testing.T) {
	mk := func(src music.Source, n int) []music.Track {
		out := make([]music.Track, n)
		for i := range out {
			// 网易云的 ID 必须是数字，否则会被当成需要合成的源。
			out[i] = music.Track{Source: src, ID: strconv.Itoa(i + 1), Name: string(src)}
		}
		return out
	}
	b := New(
		&fakeProvider{name: "netease", tracks: mk("netease", 7)},
		&fakeProvider{name: "qq", tracks: mk("qq", 2)},
	)
	res, err := b.SearchPage("x", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(res.Songs))
	for i, s := range res.Songs {
		// 合成 ID 为负的是 QQ，正数是网易云（它的 ID 原样透传）。
		got[i] = "netease"
		if s.ID < 0 {
			got[i] = "QQ"
		}
	}
	// 这个夹具里 QQ 只有 2 条，第二轮就用完了，后面只剩网易云。
	want := []string{"netease", "QQ", "netease", "QQ",
		"netease", "netease", "netease", "netease", "netease"}
	if len(got) != len(want) {
		t.Fatalf("条数 %d，想要 %d：%v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 条是 %q，想要 %q；整体 %v", i+1, got[i], want[i], got)
		}
	}
}

// 专辑名为空时也要能看出源，否则那一行就是空白。
func TestConvertEmptyAlbumStillMarksSource(t *testing.T) {
	b := New(&fakeProvider{name: "netease"})
	tr := b.convert(music.Track{Source: "qq", ID: "abc", Name: "某歌"})
	if tr.Album.Name != "QQ" {
		t.Errorf("空专辑应显示源名，得到 %q", tr.Album.Name)
	}
}

// QQ 音质是独立设置：界面选了「无损」，QQ 侧仍按自己的档位取流。
func TestQQLevelIsIndependent(t *testing.T) {
	q := &fakeProvider{name: "qq"}
	b := New(cloudy(), q)
	b.SetQQLevel(func() string { return "standard" })

	tr := b.convert(music.Track{Source: "qq", ID: "abc", Name: "x"})
	if _, err := b.Stream(context.Background(), tr.ID, "lossless"); err != nil {
		t.Fatal(err)
	}
	if q.lastQuality != music.QualityStandard {
		t.Fatalf("QQ 应按自己的设置走 standard，实际 %v", q.lastQuality)
	}

	// 没配置时用默认的 320k。
	b.SetQQLevel(nil)
	if _, err := b.Stream(context.Background(), tr.ID, "standard"); err != nil {
		t.Fatal(err)
	}
	if q.lastQuality != music.QualityHigh {
		t.Fatalf("默认应是 320k，实际 %v", q.lastQuality)
	}
}
