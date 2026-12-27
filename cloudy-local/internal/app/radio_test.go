package app

import (
	"image"
	"image/color"
	stdpalette "image/color/palette"
	"image/draw"
	"image/gif"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/picture"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/source/qq"
	plugin "netease-music-mygo/internal/sourceplugin"
)

// Recommendation playback hides shuffle until the listener leaves the radio.
func TestTransportShowsHollowHeartInHeartAndQQGuessMode(t *testing.T) {
	for radio, label := range map[string]string{heartRadio: "心动模式", qqGuessRadio: "猜你喜欢"} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.pl.Cue([]music.Track{namedSong(1, "晚风")})
		a.pl.SetMode(player.ModeShuffle)
		a.pl.AttachRadio(radio, func(func([]music.Track)) {})
		if m := a.transportMode(); m.icon != iconHeart || m.label != label {
			t.Fatalf("%s: %s", radio, m.label)
		}
		compact := a.compactPlayerActions(a.pl.Current())[0]
		if compact.icon != iconHeart || compact.label != "退出"+label {
			t.Fatal(compact.label)
		}
		tt := ui.NewTester(func(c *ui.Context) { a.transport(c, ui.Color{}, ui.Color{}, ui.Color{}, 21) }, 500, 90)
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if a.pl.Radio() != "" || a.transportMode().icon != iconShuffle {
			t.Fatal("shuffle not restored")
		}
		a.pl.AttachRadio(radio, func(func([]music.Track)) {})
		a.compactPlayerActions(a.pl.Current())[0].do()
		if a.pl.Radio() != "" {
			t.Fatal("compact exit failed")
		}
	}
}

// More shows one feedback action immediately after replay, even for a daily pick.
func TestMoreMenuShowsDislikeBelowPlayAgainInHeartAndQQGuessMode(t *testing.T) {
	withSources(t)
	for _, radio := range []string{heartRadio, qqGuessRadio, ""} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.profile = &music.Account{ID: "1"}
		first, second := namedSong(1, "晚风"), namedSong(2, "推荐的歌")
		if radio == qqGuessRadio {
			first.Source, second.Source = "qq", "qq"
		}
		a.pl.Cue([]music.Track{first, second})
		if radio != "" {
			a.pl.AttachRadio(radio, func(func([]music.Track)) {})
			a.daily = []music.Track{first}
			a.style.songs.Tracks = []music.Track{first}
		}
		var act func()
		for i, g := range a.moreSongActions(&first) {
			for j, m := range g {
				if m.label != "不感兴趣" {
					continue
				}
				if act != nil || i != 0 || j == 0 || g[j-1].label != "再听一遍" {
					t.Fatalf("unexpected feedback at %d/%d", i, j)
				}
				act = m.do
			}
		}
		if radio == "" {
			if act != nil {
				t.Fatal("feedback outside radio")
			}
			continue
		}
		if act == nil {
			t.Fatal("missing " + radio)
		}
		act()
		if a.pl.Current() == nil || a.pl.Current().ID != second.ID {
			t.Fatal("did not skip")
		}
		if radio == qqGuessRadio && !a.qqGuessDisliked[first.ID] {
			t.Fatal("QQ pick not remembered")
		}
		if radio == heartRadio {
			kept := a.filterHeartPicks([]music.Track{first, second})
			if len(kept) != 1 || kept[0].ID != second.ID {
				t.Fatal("heart pick repeated")
			}
		}
		act()
		if a.pl.Current().ID != second.ID {
			t.Fatal("stale feedback skipped another song")
		}
	}
}

func TestCommentTime(t *testing.T) {
	now := time.Date(2026, 10, 25, 22, 0, 0, 0, time.Local)
	for _, c := range []struct {
		t    time.Time
		want string
	}{
		{now.Add(-20 * time.Second), "刚刚"},
		{now.Add(-42 * time.Minute), "42分钟前"},
		{now.Add(-5 * time.Hour), "17:00"},
		{now.Add(-23 * time.Hour), "昨天 23:00"},
		{time.Date(2026, 3, 8, 9, 0, 0, 0, time.Local), "3月8日"},
		{time.Date(2021, 4, 10, 9, 0, 0, 0, time.Local), "2021年4月10日"},
	} {
		if got := commentTime(c.t, now); got != c.want {
			t.Errorf("%v: %q, want %q", c.t, got, c.want)
		}
	}
}

// Heart mode playing, its card and Now Playing offer to leave it, which
// keeps the song playing.
func TestExitHeartMode(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1", Name: "听众"}
	a.pl.Cue([]music.Track{namedSong(1, "晚风"), namedSong(2, "推荐的歌")})
	a.pl.AttachRadio(heartRadio, func(got func([]music.Track)) {})
	a.route = route{page: pageFM}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("退出心动模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Radio() != "" || a.pl.Current().ID != "1" || len(a.pl.Queue()) != 1 {
		t.Fatalf("radio %q, current %v, queue %d", a.pl.Radio(), a.pl.Current(), len(a.pl.Queue()))
	}
	if !tt.HasText("开启心动模式") {
		t.Errorf("card still on: %q", tt.Texts())
	}

	a.pl.AttachRadio(heartRadio, func(got func([]music.Track)) {})
	a.nowPlaying = true
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("退出心动模式"); err != nil {
		t.Fatal(err)
	}
	if a.pl.Radio() != "" || a.pl.Current().ID != "1" {
		t.Fatalf("from Now Playing: radio %q, current %v", a.pl.Radio(), a.pl.Current())
	}
}

func TestRecommendationCardsFollowVisibilitySettings(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	tt := ui.NewTester(a.fmPage, 1200, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.HasText("心动模式推荐卡片") || tt.HasText("QQ 音乐猜你喜欢推荐卡片") {
		t.Fatalf("recommendation cards appeared without either account: %q", tt.Texts())
	}

	a.qqClient = qq.New("uin=123456; qm_keyst=test-key")
	a.qqRef = a.qqClient.AsMusicSource()
	tt.Frame()
	if !a.sideAvailable("fm") {
		t.Fatal("QQ login should make the Personal FM page available")
	}
	if _, ok := tt.Find("心动模式推荐卡片"); ok {
		t.Fatalf("QQ login alone should not show NetEase heart card: %q", tt.Texts())
	}
	if _, ok := tt.Find("QQ 音乐猜你喜欢推荐卡片"); !ok {
		t.Fatalf("QQ login should expose QQ guess card: %q", tt.Texts())
	}

	a.profile = &music.Account{ID: "netease-user", Name: "听众"}
	tt.Frame()
	heart, heartOK := tt.Find("心动模式推荐卡片")
	qqCard, qqOK := tt.Find("QQ 音乐猜你喜欢推荐卡片")
	if !heartOK || !qqOK || qqCard.Y < heart.Y+heart.H+8 {
		t.Fatalf("recommendation cards have insufficient vertical gap: heart=%+v qq=%+v", heart, qqCard)
	}

	a.settings.HideHeartMode = true
	a.settings.HideQQGuessMode = true
	tt.Frame()
	if _, ok := tt.Find("QQ 音乐猜你喜欢推荐卡片"); ok {
		t.Fatalf("hidden QQ card is still visible: %q", tt.Texts())
	}
	if _, ok := tt.Find("心动模式推荐卡片"); ok {
		t.Fatalf("hidden heart card is still visible: %q", tt.Texts())
	}

	a.pl.Cue([]music.Track{namedSong(1, "当前推荐")})
	a.pl.AttachRadio(qqGuessRadio, func(func([]music.Track)) {})
	tt.Frame()
	if _, ok := tt.Find("QQ 音乐猜你喜欢推荐卡片"); !ok {
		t.Fatalf("active QQ mode became inaccessible after hiding its entry: %q", tt.Texts())
	}
	a.pl.AttachRadio(heartRadio, func(func([]music.Track)) {})
	tt.Frame()
	if _, ok := tt.Find("心动模式推荐卡片"); !ok {
		t.Fatalf("active heart mode became inaccessible after hiding its entry: %q", tt.Texts())
	}
	if !tt.HasText("当前推荐") {
		t.Fatal("heart mode should display the active track in the top FM hero card")
	}
}

func TestFMHeroCardUsesLeftTrashAsDislikeForQQGuess(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.qqClient = qq.New("uin=123456; qm_keyst=test-key")
	a.qqRef = a.qqClient.AsMusicSource()
	first := music.Track{Source: "qq", ID: "qq-first", Name: "第一首"}
	second := music.Track{Source: "qq", ID: "qq-second", Name: "第二首"}
	a.pl.Cue([]music.Track{first, second})
	a.pl.AttachRadio(qqGuessRadio, func(func([]music.Track)) {})

	tt := ui.NewTester(a.fmCard, 900, 360)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	dislikeBtn, ok := tt.Find("不感兴趣")
	if !ok {
		t.Fatal("dislike trash button not found on FM hero card")
	}
	playBtn, ok := tt.Find("播放/暂停")
	if !ok {
		t.Fatal("play/pause button not found on FM hero card")
	}
	if dislikeBtn.X >= playBtn.X {
		t.Fatalf("dislike button should be on the left of play/pause: dislike=%+v play=%+v", dislikeBtn, playBtn)
	}
	if err := tt.Click("不感兴趣"); err != nil {
		t.Fatal(err)
	}
	if !a.qqGuessDisliked["qq-first"] {
		t.Fatal("clicked track was not recorded as disliked for the session")
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "qq-second" {
		t.Fatalf("expected skip to qq-second, got %+v", cur)
	}
}

func TestQQLoginKeepsHomeAndPersonalFMAvailableWithoutNetEase(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.plugins.installed = map[string]*plugin.Plugin{}
	a.qqClient = qq.New("uin=123456; qm_keyst=test-key")
	a.qqRef = a.qqClient.AsMusicSource()
	a.homeLoading = true

	if !a.qqLoggedInState() {
		t.Fatal("test QQ session is not recognized as logged in")
	}
	if got := a.missingPage(route{page: pageFM}); got != "" {
		t.Fatalf("QQ login should make Personal FM available, got %q", got)
	}

	tt := ui.NewTester(a.homePage, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.HasText("开始之前") || tt.HasText("添加音源") {
		t.Fatalf("home page treated a logged-in QQ source as missing: %q", tt.Texts())
	}
}

func TestQQGuessRadioLabel(t *testing.T) {
	if got := radioLabel(qqGuessRadio); got != "QQ 音乐 · 猜你喜欢" {
		t.Fatalf("radio label = %q", got)
	}
}

// #235: in heart mode, a song picked in the liked songs goes on in heart
// mode from that song, rather than heart mode ending; one picked in another
// list ends it, as playing anything else does.
func TestHeartModePickInLikedSongs(t *testing.T) {
	type ask struct{ id, start, pid string }
	asked := make(chan ask, 4)
	old := heartMode
	heartMode = func(id, start, pid string) ([]music.Track, error) {
		asked <- ask{id, start, pid}
		return nil, nil
	}
	defer func() { heartMode = old }()
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1", Name: "听众"}
	liked := new(fixtureList(music.Playlist{ID: "9", Tracks: []music.Track{namedSong(1, "晚风"), namedSong(2, "夏夜"), namedSong(3, "海边")}, Fixed: true}))
	a.mine = []music.Playlist{*liked}
	a.playlists = map[music.Ref]*music.Playlist{neteaseRef(9): new(*liked)}
	a.pl.Cue([]music.Track{namedSong(1, "晚风"), namedSong(50, "推荐的歌")})
	a.pl.AttachRadio(heartRadio, func(func([]music.Track)) {})
	a.route = route{page: pagePlaylist, ref: neteaseRef(9)}

	a.playPicked(liked.Tracks, 2)
	if a.pl.Radio() != heartRadio || a.pl.Current() == nil || a.pl.Current().ID != "3" {
		t.Fatalf("radio %q, current %v", a.pl.Radio(), a.pl.Current())
	}
	select {
	case got := <-asked:
		if got != (ask{"3", "3", "9"}) {
			t.Errorf("heart mode asked %+v, want from the song picked", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("heart mode asked for no songs like the one picked")
	}

	other := []music.Track{namedSong(7, "别的歌单"), namedSong(8, "也是")}
	a.route = route{page: pagePlaylist, ref: neteaseRef(20)}
	a.playPicked(other, 1)
	if a.pl.Radio() != "" || a.pl.Current().ID != "8" || len(a.pl.Queue()) != 2 {
		t.Fatalf("another list: radio %q, current %v, queue %d", a.pl.Radio(), a.pl.Current(), len(a.pl.Queue()))
	}

	// Heart mode off, the liked songs play as a list, as before.
	a.route = route{page: pagePlaylist, ref: neteaseRef(9)}
	a.playPicked(liked.Tracks, 1)
	if a.pl.Radio() != "" || len(a.pl.Queue()) != 3 || a.pl.Current().ID != "2" {
		t.Fatalf("heart mode off: radio %q, queue %d", a.pl.Radio(), len(a.pl.Queue()))
	}
}

// The cover behind the current song is the one Next plays, even after shuffling.
func TestFMNextCoverFollowsPlayback(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]music.Track{namedSong(1, "一"), namedSong(2, "二"), namedSong(3, "三"), namedSong(4, "四")})
	a.pl.AttachRadio(fmRadio(music.FMDefault), func(func([]music.Track)) {})
	a.pl.ToggleShuffle()
	tt := ui.NewTester(a.fmCard, 1000, 400)
	tt.Frame()
	for range 2 {
		next := a.pl.NextIndex()
		if next < 0 {
			t.Fatal("the radio has no next song")
		}
		want := a.pl.Queue()[next]
		if _, ok := tt.Find("下一首封面：" + want.Name); !ok {
			t.Fatalf("the cover behind does not show %s", want.Name)
		}
		if err := tt.Click("下一首"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := a.pl.Current(); got.ID != want.ID {
			t.Fatalf("played %s after showing %s", got.Name, want.Name)
		}
		if _, ok := tt.Find("当前封面：" + want.Name); !ok {
			t.Fatalf("the next cover did not become current: %s", want.Name)
		}
		tt.Advance(time.Second)
		tt.Frame()
	}
}

// Rapid skips and reversals keep one copy of each cover, then release the old ones.
func TestFMCoversKeepDepartingUntilFaded(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{namedSong(1, "一"), namedSong(2, "二"), namedSong(3, "三"), namedSong(4, "四")})
	a.pl.AttachRadio(fmRadio(music.FMDefault), func(func([]music.Track)) {})
	tt := ui.NewTester(func(c *ui.Context) { a.fmCovers(c, a.pl.Current(), fmCoverMost) }, 360, 300)
	tt.Frame()
	a.pl.Next()
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	a.pl.Next()
	tt.Frame()
	if len(a.fmCoversState.leaving) != 2 {
		t.Fatal("a quick skip dropped a cover before it faded")
	}
	a.pl.Prev()
	tt.Frame()
	for _, item := range a.fmCoversState.leaving {
		if item.track.ID == "2" || item.track.ID == "3" {
			t.Fatal("a queued cover was also drawn as departing")
		}
	}
	tt.Advance(time.Second)
	tt.Frame()
	if len(a.fmCoversState.leaving) != 0 {
		t.Fatal("the stack kept faded covers")
	}
}

// A backdrop arriving mid-handoff must not recreate the moving cover's parents.
func TestFMCoverKeepsMovingWhenBackdropLoads(t *testing.T) {
	for _, tc := range []struct {
		name     string
		oldReady bool
		arrives  time.Duration
	}{
		{"warm-40ms", true, 40 * time.Millisecond},
		{"warm-80ms", true, 80 * time.Millisecond},
		{"warm-160ms", true, 160 * time.Millisecond},
		{"cold-40ms", false, 40 * time.Millisecond},
		{"cold-80ms", false, 80 * time.Millisecond},
		{"cold-160ms", false, 160 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			tracks := []music.Track{namedSong(1, "一"), namedSong(2, "二"), namedSong(3, "三")}
			for i := range tracks {
				tracks[i].Album.ImageURL = "https://example.com/fm" + tracks[i].Name
				markArt(a, tracks[i].Album.ImageURL, 600)
				a.art.busy[picture.Sized(tracks[i].Album.ImageURL, 600)+"#backdrop"] = true
			}
			if tc.oldReady {
				first := a.art.peek(picture.Sized(tracks[0].Album.ImageURL, 600))
				a.art.add(picture.Sized(tracks[0].Album.ImageURL, 600)+"#backdrop", &artwork{backdrop: first.bmp})
			}
			a.pl.Cue(tracks)
			a.pl.Hold(0)
			a.pl.AttachRadio(fmRadio(music.FMDefault), func(func([]music.Track)) {})
			tt := ui.NewTester(a.fmCard, 1000, 400)
			tt.Frame()
			a.pl.Next()
			tt.Frame()
			tt.Advance(tc.arrives)
			tt.Frame()
			before, ok := tt.Find("当前封面：二")
			if !ok || before.X <= 45 {
				t.Fatalf("the next cover did not start moving forward: %+v", before)
			}
			second := a.art.peek(picture.Sized(tracks[1].Album.ImageURL, 600))
			a.art.add(picture.Sized(tracks[1].Album.ImageURL, 600)+"#backdrop", &artwork{backdrop: second.bmp})
			tt.Frame()
			tt.Advance(time.Millisecond)
			tt.Frame()
			after, ok := tt.Find("当前封面：二")
			if !ok || math.Abs(float64(after.X-before.X)) > 1 || math.Abs(float64(after.W-before.W)) > 1 {
				t.Fatalf("the backdrop made the cover jump in 1 ms: before %+v, after %+v", before, after)
			}
		})
	}
}

// With NM_FRAMES set, saves the FM page's heart card and style tiles in
// both appearances, one style chosen and another under the pointer, and
// once with the accent following a green cover.
func TestFMPageFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, tc := range []struct {
		name  string
		dark  bool
		cover bool
		w     int
	}{
		{"fm-page-dark.png", true, false, 1440},
		{"fm-page-light.png", false, false, 1440},
		{"fm-page-cover-dark.png", true, true, 1440},
		{"fm-page-narrow-dark.png", true, false, 960},
	} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.route = route{page: pageFM}
		if tc.cover {
			// The accent of the style tiles comes from this cover.
			a.settings.AccentCover = true
			url := "https://example.com/green.jpg"
			img := image.NewRGBA(image.Rect(0, 0, 64, 64))
			for i := 0; i < len(img.Pix); i += 4 {
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 60, 180, 110, 255
			}
			a.art.add(picture.Sized(url, 600), &artwork{bmp: ui.NewBitmap(img), backdrop: ui.NewBitmap(img), tint: ui.RGB(60, 180, 110), used: time.Now(), size: 1})
			a.art.add(picture.Sized(url, 600)+"#backdrop", a.art.peek(picture.Sized(url, 600)))
			a.pl.Cue([]music.Track{fixtureTrack(1, music.Track{Name: "一", Album: music.Album{ImageURL: url}})})
		}
		a.pl.AttachRadio(styleRadio("欢快"), func(func([]music.Track)) {})
		tt := ui.NewTester(a.view, tc.w, 1120)
		tt.SetDark(tc.dark)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if r, ok := tt.Find("放松"); ok {
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
		}
		tt.Frame()
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, tc.name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
	}
}

func TestFMCoversUpdatesSameKeyImageURL(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	tr := namedSong(42, "封面补全")
	tr.Album.ImageURL = ""
	a.pl.Cue([]music.Track{tr})
	a.pl.Hold(0)
	a.pl.AttachRadio(fmRadio(music.FMDefault), func(func([]music.Track)) {})

	tt := ui.NewTester(func(c *ui.Context) { a.fmCovers(c, a.pl.Current(), fmCoverMost) }, 360, 300)
	tt.Frame()
	if a.fmCoversState.current.track.Album.ImageURL != "" {
		t.Fatalf("expected empty initial cover, got %q", a.fmCoversState.current.track.Album.ImageURL)
	}

	updated := tr
	updated.Album.ImageURL = "https://p1.music.126.net/filled.jpg?param={size}y{size}"
	tt = ui.NewTester(func(c *ui.Context) { a.fmCovers(c, &updated, fmCoverMost) }, 360, 300)
	tt.Frame()
	if a.fmCoversState.current.track.Album.ImageURL != updated.Album.ImageURL {
		t.Fatalf("expected updated cover URL %q, got %q", updated.Album.ImageURL, a.fmCoversState.current.track.Album.ImageURL)
	}
}

// With NM_FRAMES set, saves the FM stack before and during a change of song.
func TestFMCoverFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	a := newTestApp()
	a.settings = defaultSettings()
	tracks := []music.Track{namedSong(1, "一"), namedSong(2, "二"), namedSong(3, "三")}
	colors := []color.RGBA{{220, 65, 65, 255}, {65, 145, 220, 255}, {75, 190, 120, 255}}
	for i := range tracks {
		tracks[i].Album.ImageURL = "https://example.com/cover" + tracks[i].Name
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for y := range 64 {
			for x := range 64 {
				img.SetRGBA(x, y, colors[i])
			}
		}
		a.art.add(picture.Sized(tracks[i].Album.ImageURL, 600), &artwork{bmp: ui.NewBitmap(img), used: time.Now(), size: 1})
	}
	a.pl.Cue(tracks)
	a.pl.Hold(0)
	a.pl.AttachRadio(fmRadio(music.FMDefault), func(func([]music.Track)) {})
	tt := ui.NewTester(a.fmCard, 1000, 400)
	tt.Frame()
	tt.Advance(time.Second)
	for i, elapsed := range []time.Duration{0, 60 * time.Millisecond, 140 * time.Millisecond, 500 * time.Millisecond} {
		if i == 1 {
			a.pl.Next()
			tt.Frame()
		}
		tt.Advance(elapsed)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, []string{"fm-before.png", "fm-60ms.png", "fm-200ms.png", "fm-rest.png"}[i]))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	// A separate, evenly sampled run shows the cadence between the stills.
	a.pl.Cue(tracks)
	a.pl.Hold(0)
	a.fmCoversState = fmCoverStack{}
	tt = ui.NewTester(a.fmCard, 1000, 400)
	tt.Frame()
	tt.Advance(time.Second)
	animation := &gif.GIF{LoopCount: 0}
	for frame := range 40 {
		if frame == 6 {
			a.pl.Next()
			tt.Frame()
		}
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		img := tt.Image().SubImage(image.Rect(0, 15, 325, 305))
		paletted := image.NewPaletted(image.Rect(0, 0, 325, 290), stdpalette.Plan9)
		draw.FloydSteinberg.Draw(paletted, paletted.Bounds(), img, img.Bounds().Min)
		animation.Image = append(animation.Image, paletted)
		animation.Delay = append(animation.Delay, 4)
	}
	f, err := os.Create(filepath.Join(dir, "fm-smooth.gif"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := gif.EncodeAll(f, animation); err != nil {
		t.Fatal(err)
	}
}

// In a narrow window the FM card's cover gives way so all four action buttons
// stay inside the card; with room, the cover stays full size.
func TestFMCardFitsNarrowWindow(t *testing.T) {
	for _, w := range []int{880, 960, 1100, 1440} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.SidebarWidth = sidebarMax
		a.profile = &music.Account{ID: "1", Name: "听众"}
		a.pl.Cue([]music.Track{namedSong(1, "一首名字很长很长很长很长的歌"), namedSong(2, "二")})
		a.pl.AttachRadio(fmRadio(music.FMDefault), func(func([]music.Track)) {})
		a.route = route{page: pageFM}
		tt := ui.NewTester(a.view, w, 760)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		trash, ok := tt.Find("不感兴趣")
		if !ok {
			t.Fatalf("%d wide: no 不感兴趣", w)
		}
		next, ok := tt.Find("下一首")
		if !ok {
			t.Fatalf("%d wide: no 下一首", w)
		}
		cover, ok := tt.Find("当前封面：一首名字很长很长很长很长的歌")
		if !ok {
			t.Fatalf("%d wide: no cover", w)
		}
		if math.Abs(float64(trash.Y-next.Y)) > 1 {
			t.Fatalf("%d wide: 下一首 found off the card's row: %+v, 不感兴趣 %+v", w, next, trash)
		}
		if right := float32(w) - pagePad; next.X+next.W > right-20 {
			t.Errorf("%d wide: 下一首 ends at %v, the card at %v", w, next.X+next.W, right)
		}
		if trash.X < cover.X+cover.W+fmCoverBeside {
			t.Errorf("%d wide: 不感兴趣 at %v is over the covers, %+v", w, trash.X, cover)
		}
	}
	if cover, side, gap := fmFit(700); cover != fmCoverMost || side != 40 || gap != 40 {
		t.Errorf("with room: cover %v, side %v, gap %v", cover, side, gap)
	}
}

// Saved FM stations still select the same plugin modes.
func TestFMStationModes(t *testing.T) {
	for i, station := range []string{"fm:DEFAULT", "fm:FAMILIAR", "fm:EXPLORE"} {
		if got := fmRadio(fmModes[i].mode); got != station {
			t.Errorf("mode %d: got %q, want %q", i, got, station)
		}
	}
}
