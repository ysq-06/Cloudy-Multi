package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
)

func setupQQAndNeteaseHomeApp(t *testing.T) *app {
	t.Helper()
	a := newTestApp()
	accentHome(a)
	a.profile = &music.Account{ID: "1", Name: "听众"}
	a.daily = []music.Track{
		{Source: music.NetEase, ID: "101", Name: "网易云日推曲", Duration: 210000, Artists: []music.Artist{{Name: "网易歌手"}}, Album: music.Album{ImageURL: "ncm-d-1"}},
	}
	a.qqDaily = []music.Track{
		{Source: "qq", ID: "0039MnYb0qxYhV", Name: "QQ日推晴天", Duration: 269000, Artists: []music.Artist{{Name: "周杰伦"}}, Album: music.Album{Name: "叶惠美 · QQ", ImageURL: "qq-d-1"}},
	}
	a.recPlaylists = []music.Playlist{
		{ID: "2001", Name: "网易推荐歌单A"},
		{ID: "2002", Name: "网易推荐歌单B"},
	}
	a.qqRecPlaylists = []music.Playlist{
		{ID: "8001", Name: "QQ推荐歌单A", Updates: "QQ 音乐"},
		{ID: "8002", Name: "QQ推荐歌单B", Updates: "QQ 音乐"},
	}
	a.featured = []music.Playlist{{ID: "3001", Name: "精选歌单"}}
	a.charts = []music.Playlist{{ID: "4001", Name: "热歌榜"}}

	var styleSongs []music.Track
	for i, name := range []string{"Best Part", "Location", "Japanese Denim"} {
		styleSongs = append(styleSongs, music.Track{
			Source:   music.NetEase,
			ID:       fmt.Sprint(1000 + i),
			Name:     name,
			Duration: 200000,
			Artists:  []music.Artist{{Name: "歌手"}},
			Album:    music.Album{ImageURL: fmt.Sprintf("cover-%d", i+1)},
		})
	}
	a.style.songs = music.StyleSongs{
		Tracks: styleSongs,
		Picked: music.StyleCategory{ID: "1000", Tags: []music.StyleTag{{ID: "1", Name: "R&B"}}},
	}
	a.style.loaded = true
	now := time.Now()
	var plays []listenEntry
	for i, tr := range styleSongs {
		for k := range 9 - 3*i {
			plays = append(plays, playAt(tr, now.Add(-time.Duration(10*i+k)*time.Second), 200, ""))
		}
	}
	withPlays(a, plays...)
	return a
}

func TestHomeDeckIncludesQQDailyAndAllBookmarksFit(t *testing.T) {
	a := setupQQAndNeteaseHomeApp(t)
	got := a.deckPages()
	want := []deckPage{deckDaily, deckQQDaily, deckStyle, deckRadar, deckFM, deckWeek}
	if !slices.Equal(got, want) {
		t.Fatalf("expected deckPages %v, got %v", want, got)
	}

	tt := ui.NewTester(a.view, 1500, 760)
	tt.Advance(time.Second)

	first, ok := tt.Find("翻到每日推荐")
	if !ok {
		t.Fatal("missing bookmark for 每日推荐")
	}
	edit, ok := tt.Find("编辑台历")
	if !ok {
		t.Fatal("missing 编辑台历 bookmark")
	}
	for _, name := range []string{"每日推荐", "QQ 每日推荐", "风格推荐", "私人 FM", "私人雷达", "听歌周报"} {
		if _, ok := tt.Find("翻到" + name); !ok {
			t.Fatalf("missing bookmark %q", name)
		}
	}
	foot := first.Y - deckTabTop + dailyHeight
	if bottom := edit.Y + edit.H; bottom > foot+0.5 {
		t.Fatalf("6 bookmarks overflowed deck height: edit bottom %.1f > foot %.1f", bottom, foot)
	}

	// Flip to QQ 每日推荐 via bookmark and open its full track page.
	if err := tt.Click("翻到QQ 每日推荐"); err != nil {
		t.Fatal(err)
	}
	for range 80 {
		tt.Advance(16 * time.Millisecond)
	}
	if a.deck.front != deckQQDaily || a.deck.flipping {
		t.Fatalf("expected deck front to land on deckQQDaily, got front=%v flipping=%v", a.deck.front, a.deck.flipping)
	}
	r, ok := tt.Find("QQ 每日推荐")
	if !ok {
		t.Fatal("missing QQ 每日推荐 card")
	}
	tt.Press(r.X+60, r.Y+60)
	tt.Release(r.X+60, r.Y+60)
	tt.Advance(300 * time.Millisecond)
	if a.route.page != pageQQDaily {
		t.Fatalf("expected route pageQQDaily, got %v", a.route.page)
	}
	if !tt.HasText("QQ 每日歌曲推荐") || !tt.HasText("QQ日推晴天") {
		t.Fatalf("expected QQ daily detail page content")
	}
}

func TestHomeDailyModesFilterDeckAndRecommendedGrid(t *testing.T) {
	a := setupQQAndNeteaseHomeApp(t)
	a.settings.DeckOff = []string{"style", "radar", "fm", "week"}
	a.settings.HomeHidden = []string{"radar", "charts", "playlists"}

	cases := []struct {
		mode         string
		wantDeck     []deckPage
		wantRecNames []string
		wantText     []string
		forbidText   []string
	}{
		{
			mode:         homeDailyAll,
			wantDeck:     []deckPage{deckDaily, deckQQDaily},
			wantRecNames: []string{"网易推荐歌单A", "QQ推荐歌单A", "网易推荐歌单B", "QQ推荐歌单B"},
			wantText:     []string{"翻到每日推荐", "翻到QQ 每日推荐", "今日为你推荐", "网易推荐歌单A", "QQ推荐歌单A"},
		},
		{
			mode:         homeDailyQQ,
			wantDeck:     []deckPage{deckQQDaily},
			wantRecNames: []string{"QQ推荐歌单A", "QQ推荐歌单B"},
			wantText:     []string{"翻到QQ 每日推荐", "今日为你推荐", "QQ推荐歌单A"},
			forbidText:   []string{"翻到每日推荐", "网易推荐歌单A"},
		},
		{
			mode:         homeDailyNetease,
			wantDeck:     []deckPage{deckDaily},
			wantRecNames: []string{"网易推荐歌单A", "网易推荐歌单B"},
			wantText:     []string{"翻到每日推荐", "今日为你推荐", "网易推荐歌单A"},
			forbidText:   []string{"翻到QQ 每日推荐", "QQ推荐歌单A"},
		},
		{
			mode:         homeDailyNone,
			wantDeck:     nil,
			wantRecNames: nil,
			forbidText:   []string{"翻到每日推荐", "翻到QQ 每日推荐", "今日为你推荐", "网易推荐歌单A", "QQ推荐歌单A"},
		},
	}

	tt := ui.NewTester(a.view, 1300, 900)
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			a.settings.HomeDailyMode = tc.mode
			a.deck.chosen = false
			if got := a.deckPages(); !slices.Equal(got, tc.wantDeck) {
				t.Fatalf("mode %s deckPages=%v want %v", tc.mode, got, tc.wantDeck)
			}
			recs := a.dailyRecommendedPlaylists()
			var gotNames []string
			for _, pl := range recs {
				gotNames = append(gotNames, pl.Name)
			}
			if !slices.Equal(gotNames, tc.wantRecNames) {
				t.Fatalf("mode %s recs=%v want %v", tc.mode, gotNames, tc.wantRecNames)
			}
			tt.Frame()
			for _, w := range tc.wantText {
				if !tt.HasText(w) {
					t.Fatalf("mode %s expected text %q on home page", tc.mode, w)
				}
			}
			for _, f := range tc.forbidText {
				if tt.HasText(f) {
					t.Fatalf("mode %s did not expect text %q on home page", tc.mode, f)
				}
			}
		})
	}
}

func TestHomeDailyModePersistsAndSettingsRenders(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "settings.json")
	s := defaultSettings()
	s.path = path
	s.HomeDailyMode = homeDailyQQ
	if err := s.save(); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	loaded := loadSettingsFrom(path)
	if loaded.HomeDailyMode != homeDailyQQ {
		t.Fatalf("expected HomeDailyMode %q after reload, got %q", homeDailyQQ, loaded.HomeDailyMode)
	}

	a := newTestApp()
	a.settings = loaded
	a.settingsView.open = true
	a.settingsView.tab = settingsHome
	tt := ui.NewTester(a.view, 1000, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if !tt.HasText("主页日推展示") || !tt.HasText("仅 QQ 音乐") {
		t.Fatalf("expected 主页日推展示 setting row and chosen label in settingsHome")
	}
}

type stubQQOverrideSource struct {
	music.Unsupported
}

func (stubQQOverrideSource) Info() music.Info  { return music.Info{ID: "qq", Name: "QQ JS"} }
func (stubQQOverrideSource) Can(string) bool   { return false }
func (stubQQOverrideSource) Ext() *music.Ext   { return nil }

func TestQQNativeSourceFallsBackWhenOverriddenByAdapter(t *testing.T) {
	oldNative := nativeQQRef
	prevQQ, prevErr := sources.Of(music.Ref{Source: "qq"})
	defer func() {
		nativeQQRef = oldNative
		if prevErr == nil && prevQQ != nil {
			sources.Set(prevQQ)
		} else {
			sources.Remove("qq")
		}
	}()

	nat := qq.New("").AsMusicSource()
	nativeQQRef = func() music.Source { return nat }
	sources.Set(stubQQOverrideSource{})

	got, err := qqNativeSource()
	if err != nil {
		t.Fatalf("qqNativeSource() failed when overridden: %v", err)
	}
	if got != nat {
		t.Fatalf("expected native *qq.RefSource fallback, got %p want %p", got, nat)
	}
}

func TestDeckWeekShowsWithoutNetEaseLogin(t *testing.T) {
	a := newTestApp()
	a.profile = nil
	tr := music.Track{
		Source:   "qq",
		ID:       "0039MnYb0qxYhV",
		Name:     "晴天",
		Duration: 269000,
		Artists:  []music.Artist{{Name: "周杰伦"}},
	}
	now := time.Now()
	withPlays(a, playAt(tr, now.Add(-time.Minute), 200, ""))
	if !a.deckHas(deckWeek) {
		t.Fatal("expected deckWeek to stay available from local history without NetEase login")
	}
}
