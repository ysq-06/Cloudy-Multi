package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	v12plugin "netease-music-mygo/internal/plugin"
)

func TestPaneSelectDuplicateLabel(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CacheMB = 2048
	labels := []string{"关闭", "1 GB", "2 GB", "5 GB", "10 GB"}

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Gap(20).Children(func() {
			k := &settingsKit{a: a, c: c, ink: a.inkOn(false), plain: true}
			chosen := "2 GB"
			for _, l := range cacheLimits {
				if l.mb == a.settings.CacheMB {
					chosen = l.label
				}
			}
			// Simulate storagePreviewGroup ("shelf-cache") and cache group ("cache")
			// sharing the exact same accessibility label "歌曲缓存上限".
			k.choose("shelf-cache", "歌曲缓存上限", chosen, labels, func(i int) {
				a.settings.CacheMB = cacheLimits[i].mb
			})
			k.choose("cache", "歌曲缓存上限", chosen, labels, func(i int) {
				a.settings.CacheMB = cacheLimits[i].mb
			})
		})
	}, 600, 500)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	// Click the first "歌曲缓存上限" trigger.
	r, ok := tt.Find("歌曲缓存上限")
	if !ok {
		t.Fatal("missing 歌曲缓存上限 trigger")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	if _, ok := tt.Find("5 GB"); !ok {
		t.Fatal("dropdown popup disappeared when a second select shares the same label")
	}
	if err := tt.Click("5 GB"); err != nil {
		t.Fatalf("failed to select 5 GB from popup: %v", err)
	}
	tt.Frame()
	if a.settings.CacheMB != 5120 {
		t.Fatalf("CacheMB = %d, want 5120", a.settings.CacheMB)
	}
}

func TestRenderV12NumberConfigField(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	field := v12plugin.ConfigField{
		Key:     "fps",
		Type:    "number",
		Label:   "最大帧率（1 - 120）",
		Default: 24,
	}

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Children(func() {
			k := &settingsKit{a: a, c: c, ink: a.inkOn(false), plain: true}
			a.renderV12ConfigField(k, "community.wallpaper-engine", field, true)
		})
	}, 600, 200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	r, ok := tt.Find(field.Label)
	if !ok {
		t.Fatalf("missing number config field label %q", field.Label)
	}
	// Click inside the 34px-tall input box positioned directly below the label (Gap(6)).
	tt.ClickAt(r.X+40, r.Y+r.H+22)
	tt.Frame()
	// Clear existing "24" and enter "60".
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type("60")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("missing or unclickable 保存 button for number config field (draft=%q): %v", a.v12UI.fieldDrafts["community.wallpaper-engine:fps"], err)
	}
	tt.Frame()

	got := a.settings.V12PluginConfigs["community.wallpaper-engine"]["fps"]
	if n, ok := got.(float64); !ok || n != 60 {
		t.Fatalf("saved fps = %#v (%T), want float64(60)", got, got)
	}
}
