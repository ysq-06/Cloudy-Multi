package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
)

// The lyrics' tools are those the lyrics showing have use for: none for a
// song without words, the size for lyrics without times, all for timed ones.
func TestLyricToolsFollowTheLyrics(t *testing.T) {
	timed := []lyrics.Line{{At: time.Second, End: 3 * time.Second, Text: "一", Timed: true}, {At: 3 * time.Second, End: 5 * time.Second, Text: "二", Timed: true}}
	for _, tc := range []struct {
		name  string
		lines []lyrics.Line
		want  lyricToolSet
	}{
		{"none", nil, lyricToolsNone},
		{"pure music", lyrics.FromText("[00:01.00]纯音乐，请欣赏"), lyricToolsNone},
		{"plain", lyrics.FromText("一\n二"), lyricToolsPlain},
		{"timed", timed, lyricToolsAll},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.settings = defaultSettings()
			tr := fixtureTrack(1, music.Track{Name: "曲", Duration: 180000})
			a.pl.Cue([]music.Track{tr})
			a.pl.SetLyrics(tc.lines)
			var got lyricToolSet
			tt := ui.NewTester(func(c *ui.Context) { got = a.lyricsPane(c, &tr, 600) }, 600, 600)
			settle(tt)
			if got != tc.want {
				t.Fatalf("tools %v, want %v", got, tc.want)
			}
		})
	}
}

// Lyrics without times have no use for times or what shows under a line.
func TestLyricToolsOfPlainLyrics(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.npPointer = true
	for _, tc := range []struct {
		set  lyricToolSet
		time bool
	}{{lyricToolsPlain, false}, {lyricToolsAll, true}} {
		tt := ui.NewTester(func(c *ui.Context) {
			a.lyricTools(c, neteaseRef(1), ui.Rect{X: 20, Y: 60, W: 430, H: 32}, tc.set)
		}, 470, 160)
		tt.Frame()
		if _, ok := tt.Find("歌词字号增大"); !ok {
			t.Errorf("set %v: no size", tc.set)
		}
		if _, ok := tt.Find("歌词提前 0.1 秒"); ok != tc.time {
			t.Errorf("set %v: times shown %v", tc.set, ok)
		}
		if _, ok := tt.Find("原文下方显示意译"); ok != tc.time {
			t.Errorf("set %v: under shown %v", tc.set, ok)
		}
		if _, ok := tt.Find("更多歌词设置"); ok {
			t.Errorf("set %v: the settings are at the top right now, not with the lyrics", tc.set)
		}
	}
}

// Now Playing keeps its settings at the top right corner, right of full
// screen, whatever plays: a song without words had no way there (#111).
// They open on the tab's page.
func TestNowPlayingSettingsAtTheCorner(t *testing.T) {
	for _, tc := range []struct {
		pane int
		want settingsCategory
	}{{paneLyrics, settingsLyrics}, {paneStage, settingsLyrics}, {paneQueue, settingsNowPlaying}} {
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.NpCalm = false
		a.pl.Cue([]music.Track{fixtureTrack(1, music.Track{Name: "纯音乐", Duration: 180000})})
		a.pl.SetLyrics(nil)
		a.nowPlaying = true
		a.npPane = tc.pane
		tt := ui.NewTester(a.view, 1200, 800)
		for i := 0; i < 4; i++ {
			settle(tt)
		}
		a.npPointer = true
		tt.Move(600, 400)
		settle(tt)
		gear, ok := tt.Find("设置")
		full, fullOK := tt.Find("全屏 (F11)")
		if !ok || !fullOK {
			t.Fatalf("pane %d: settings %v, full screen %v", tc.pane, ok, fullOK)
		}
		if gear.X <= full.X || gear.Y != full.Y {
			t.Errorf("pane %d: settings at %+v, full screen at %+v; want settings right of it", tc.pane, gear, full)
		}
		if err := tt.Click("设置"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if !a.settingsView.open || a.settingsView.tab != tc.want {
			t.Errorf("pane %d: settings open %v on %v, want %v", tc.pane, a.settingsView.open, a.settingsView.tab, tc.want)
		}
	}
}

func TestLyricToolsKanaIsIndependentCapsuleAndWrapsWithoutOverflow(t *testing.T) {
	allButtons := []string{
		"歌词字号减小",
		"恢复歌词字号",
		"歌词字号增大",
		"歌词提前 0.1 秒",
		"恢复歌词时间",
		"歌词延后 0.1 秒",
		"原文下方显示原文",
		"原文下方显示意译",
		"原文下方显示音译",
	}
	for _, kana := range []bool{true, false} {
		for _, w := range []float32{280, 360, 412, 430, 470, 520} {
			name := fmt.Sprintf("kana=%v/w=%.0f", kana, w)
			t.Run(name, func(t *testing.T) {
				a := newTestApp()
				a.settings = defaultSettings()
				a.settings.LyricFurigana = kana
				a.npPointer = true
				at := ui.Rect{X: 20, Y: 60, W: w, H: 32}
				winW := max(int(w)+40, 560)
				tt := ui.NewTester(func(c *ui.Context) {
					a.lyricToolsWithKana(c, neteaseRef(1), at, lyricToolsAll, kana)
				}, winW, 200)
				tt.Frame()

				need := allButtons
				if kana {
					need = append(append([]string(nil), allButtons...), "显示假名")
				}
				rects := make(map[string]ui.Rect, len(need))
				for _, label := range need {
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("missing %q", label)
					}
					rects[label] = r
					if r.X < at.X-0.5 || r.X+r.W > at.X+at.W+0.5 {
						t.Errorf("%q bounds %+v overflow [%v, %v]", label, r, at.X, at.X+at.W)
					}
				}

				sizeR := rects["歌词字号减小"]
				timeR := rects["歌词提前 0.1 秒"]
				yuanwen := rects["原文下方显示原文"]
				yiyi := rects["原文下方显示意译"]
				yinyi := rects["原文下方显示音译"]

				if abs32(timeR.Y-sizeR.Y) >= 0.5 {
					t.Errorf("size (%v) and time (%v) should share row 1", sizeR, timeR)
				}
				if abs32(yiyi.X-(yuanwen.X+yuanwen.W)) >= 0.5 || abs32(yinyi.X-(yiyi.X+yiyi.W)) >= 0.5 {
					t.Errorf("under chips not contiguous: 原文=%+v 意译=%+v 音译=%+v", yuanwen, yiyi, yinyi)
				}

				wantWrapped := (kana && w < 470) || (!kana && w < 412)
				if wantWrapped {
					if yuanwen.Y <= sizeR.Y+32 {
						t.Errorf("expected 2 rows at w=%v kana=%v, got size=%+v under=%+v", w, kana, sizeR, yuanwen)
					}
				} else {
					for label, r := range rects {
						if abs32(r.Y-sizeR.Y) >= 0.5 {
							t.Errorf("expected 1 row at w=%v kana=%v, %q at %+v vs size %+v", w, kana, label, r, sizeR)
						}
					}
				}

				if kana {
					kanaR := rects["显示假名"]
					if abs32(kanaR.Y-yinyi.Y) >= 0.5 {
						t.Errorf("kana (%+v) should share row with under (%+v)", kanaR, yinyi)
					}
					gap := kanaR.X - (yinyi.X + yinyi.W)
					if gap < 11.5 {
						t.Errorf("kana chip is not separated into its own capsule: gap=%.2f (音译=%+v, 假名=%+v)", gap, yinyi, kanaR)
					}
					hideBefore := a.settings.HideFurigana
					underBefore := a.lyricUnder()
					if err := tt.Click("显示假名"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if a.settings.HideFurigana == hideBefore {
						t.Errorf("clicking 显示假名 did not toggle HideFurigana")
					}
					if a.lyricUnder() != underBefore {
						t.Errorf("clicking 显示假名 changed lyricUnder from %d to %d", underBefore, a.lyricUnder())
					}
					hideAfterKana := a.settings.HideFurigana
					if err := tt.Click("原文下方显示意译"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if a.lyricUnder() != 1 {
						t.Errorf("clicking 原文下方显示意译 set lyricUnder=%d, want 1", a.lyricUnder())
					}
					if a.settings.HideFurigana != hideAfterKana {
						t.Errorf("clicking 原文下方显示意译 changed HideFurigana from %v to %v", hideAfterKana, a.settings.HideFurigana)
					}
				}
			})
		}
	}
}

func TestNowPlayingLyricToolsStayWithinLeftColumnAndWindow(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.NpCalm = false
	a.pl.Cue([]music.Track{fixtureTrack(1, music.Track{Name: "Copines", Duration: 200000, Artists: []music.Artist{{Name: "Aya Nakamura"}}, Album: music.Album{Name: "NAKAMURA"}})})
	var lines []lyrics.Line
	for i := 0; i < 20; i++ {
		lines = append(lines, lyrics.Line{At: time.Duration(i) * 4 * time.Second, End: time.Duration(i+1) * 4 * time.Second, Text: fmt.Sprintf("第 %d 句歌词", i), Timed: true})
	}
	a.pl.SetLyrics(lines)
	a.nowPlaying = true
	old := npCursor
	npCursor = func() mygo.Point { return mygo.Point{X: 10, Y: 10} }
	t.Cleanup(func() { npCursor = old })
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Move(590, 390)
	for i := 0; i < 30; i++ {
		tt.Advance(32 * time.Millisecond)
		tt.Frame()
	}
	cover := a.npSpot.cover
	if cover.W <= 0 || cover.H <= 0 {
		t.Fatalf("cover not laid out: %+v", cover)
	}
	firstLyric, ok := tt.Find("第 0 句歌词")
	if !ok {
		t.Fatal("missing first lyric")
	}
	var sizeR, underR ui.Rect
	for _, label := range []string{
		"歌词字号减小",
		"歌词字号增大",
		"歌词提前 0.1 秒",
		"歌词延后 0.1 秒",
		"原文下方显示原文",
		"原文下方显示音译",
	} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		if label == "歌词字号减小" {
			sizeR = r
		}
		if label == "原文下方显示原文" {
			underR = r
		}
		if r.X < cover.X-0.5 || r.X+r.W > cover.X+cover.W+0.5 {
			t.Errorf("%q bounds %+v escape left column cover [%v, %v]", label, r, cover.X, cover.X+cover.W)
		}
		if r.X+r.W >= firstLyric.X {
			t.Errorf("%q bounds %+v overlap lyrics at x=%v", label, r, firstLyric.X)
		}
		if r.Y+r.H > 780-4 {
			t.Errorf("%q bounds %+v clip bottom of 780-high window", label, r)
		}
	}
	if underR.Y <= sizeR.Y+30 {
		t.Errorf("expected lyric tools to wrap into two rows at 1180x780, got size=%+v under=%+v (coverW=%.1f)", sizeR, underR, cover.W)
	}
}

func TestNowPlayingLyricToolsFitShortLandscape(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.NpCalm = false
	a.pl.Cue([]music.Track{fixtureTrack(1, music.Track{Name: "Copines", Duration: 200000, Artists: []music.Artist{{Name: "Aya Nakamura"}}, Album: music.Album{Name: "NAKAMURA"}})})
	var lines []lyrics.Line
	for i := 0; i < 20; i++ {
		lines = append(lines, lyrics.Line{At: time.Duration(i) * 4 * time.Second, End: time.Duration(i+1) * 4 * time.Second, Text: fmt.Sprintf("第 %d 句歌词", i), Timed: true})
	}
	a.pl.SetLyrics(lines)
	a.nowPlaying = true
	old := npCursor
	npCursor = func() mygo.Point { return mygo.Point{X: 10, Y: 10} }
	t.Cleanup(func() { npCursor = old })

	tt := ui.NewTester(a.view, 760, 420)
	tt.Move(380, 210)
	for i := 0; i < 30; i++ {
		tt.Advance(32 * time.Millisecond)
		tt.Frame()
	}
	for _, label := range []string{
		"歌词字号减小",
		"歌词字号增大",
		"歌词提前 0.1 秒",
		"歌词延后 0.1 秒",
		"原文下方显示原文",
		"原文下方显示音译",
	} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in 760x420 window", label)
		}
		if r.Y+r.H > 420-4 {
			t.Errorf("%q bounds %+v clip bottom of 420-high window", label, r)
		}
	}
}
