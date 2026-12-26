package app

import (
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo/ui"
	"image"
	"image/png"
	"netease-music-mygo/internal/furigana"
	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
	"os"
	"path/filepath"
	"testing"
)

func TestOverlayFuriganaSettings(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	if a.settings.DeskFurigana {
		t.Fatal("must be opt-in")
	}
	a.settingsView.open = true
	a.settingsView.tab = settingsLyrics
	a.settings.DeskFurigana = true
	for _, on := range []bool{false, true, false, true} {
		a.settings.LyricFurigana = on
		tt := ui.NewTester(a.settingsPanel, 1100, 2400)
		tt.Frame()
		if tt.HasText("桌面歌词日语假名标注") != on || tt.HasText("任务栏歌词日语假名标注") {
			t.Fatalf("unexpected overlay settings with master=%v", on)
		}
	}
	data, err := json.Marshal(a.settings)
	var saved settings
	if err != nil || json.Unmarshal(data, &saved) != nil || !saved.DeskFurigana {
		t.Fatal("lost independent options")
	}
}

func TestOverlayFuriganaGlyphs(t *testing.T) {
	text := "🌙東京の空"
	spans := []furigana.Span{{UTF16Start: 2, UTF16End: 4, Reading: "とうきょう"}, {UTF16Start: 5, UTF16End: 6, Reading: "そら"}}
	f := ui.Font{Size: 14, Weight: 650}
	for _, vertical := range []bool{false, true} {
		items := overlayRubyLayouts(text, f, vertical, spans)
		if len(items) != map[bool]int{true: 7, false: 2}[vertical] {
			t.Fatal(len(items))
		}
		var edge float32
		for _, it := range items {
			w, h := it.layout.Size()
			if vertical {
				if it.y < edge-0.5 {
					t.Fatal("vertical collision", it.y, edge)
				}
				edge = it.y + h
			} else {
				if it.x < edge-0.5 {
					t.Fatal("horizontal collision")
				}
				edge = it.x + w
			}
		}
	}
}

func TestOverlayFuriganaWindows(t *testing.T) {
	save := func(name string, img image.Image) {
		if dir := os.Getenv("NM_FRAMES"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := os.Getenv("FURIGANA_TEST_DICT")
	if path == "" {
		t.Skip("set FURIGANA_TEST_DICT to a local IPA dictionary")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "ipa.dict")
	if err = os.WriteFile(dst, data, 0600); err != nil {
		t.Fatal(err)
	}
	old := furigana.DictPath()
	defer furigana.Init(old)
	if err = furigana.LoadFile(dst); err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.LyricFurigana = true
	a.settings.DeskFurigana = true
	a.settings.DeskLyrics = true
	a.settings.DeskStill = true
	a.motion = motionOff
	a.pl.Cue([]music.Track{{Source: "qq", ID: "ruby", Name: "test"}})
	const line = "東京の空"
	a.pl.SetLyrics([]lyrics.Line{{Text: line, Translation: "译文"}})
	for _, vertical := range []bool{false, true} {
		a.settings.DeskVertical = vertical
		tt := ui.NewTester(a.deskView, deskW, a.deskLieH())
		tt.Frame()
		tt.Frame()
		save(fmt.Sprintf("desk-%t", vertical), tt.Image())
		m, _ := a.deskLines()
		if !m.kana || len(a.overlayRubies(line, ui.Font{Size: m.size, Family: a.deskFamily(), Weight: 800}, vertical)) == 0 {
			t.Fatal("no desktop readings")
		}
	}
	for _, h := range []int{40, 56} {
		tt := ui.NewTester(a.taskbarLyricsView, 360, h)
		tt.Frame()
		save(fmt.Sprintf("bar-%d", h), tt.Image())
		r, ok := tt.Find(line)
		if !ok || r.Y < -0.5 || r.Y+r.H > float32(h)+0.5 {
			t.Fatalf("main outside %d: %+v", h, r)
		}
		if !tt.HasText("译文") {
			t.Fatal("lost translation")
		}
	}
}
