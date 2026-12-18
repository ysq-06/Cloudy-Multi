package app

import (
	"context"
	"testing"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/sourceplugin"
	"netease-music-mygo/internal/testmusic"
)

func TestPhaseR5AggMissingPageAndSourceName(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.plugins.installed = map[string]*plugin.Plugin{}

	if got := sourceName(aggSourceID); got != "本地聚合歌单" {
		t.Fatalf("sourceName(agg) = %q, want 本地聚合歌单", got)
	}
	if msg := a.missingPage(route{page: pagePlaylist, ref: aggRef(defaultAggPlaylistID)}); msg != "" {
		t.Fatalf("missingPage on aggregated playlist returned %q, want empty", msg)
	}
}

func TestPhaseR5SettingsCategoriesAndAuthFieldMap(t *testing.T) {
	if int(settingsSources) != int(settingsPlugins)+1 {
		t.Fatalf("settingsSources=%d must be directly below settingsPlugins=%d", settingsSources, settingsPlugins)
	}
	if got := settingsCategories[settingsSources].label; got != "音源管理" {
		t.Fatalf("settingsCategories[settingsSources].label = %q, want 音源管理", got)
	}
	cases := map[string]string{
		"enableKugou":          "kugou",
		"enableBodian":         "bodian",
		"enableBilibili":       "bilibili",
		"requireLoginToEnable": "",
		"preferredQuality":     "",
	}
	for k, want := range cases {
		if got := pluginFieldAuthSourceID(k); got != want {
			t.Fatalf("pluginFieldAuthSourceID(%q) = %q, want %q", k, got, want)
		}
	}
}

func TestPhaseR5LXMigrationImportAndSourceOrder(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	sources.Set(&accountStandIn{Source: testmusic.Source{ID: accountSource}})
	defer func() { sources = oldSources }()

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.LXSourceName = "旧版LX源"
	a.settings.LXSourceURL = "https://example.com/old-lx"
	a.settings.LXSourceKey = "old-key"

	a.ensureLXSourcesMigrated()
	if len(a.settings.LXSources) != 1 || a.settings.LXSources[0].Name != "旧版LX源" {
		t.Fatalf("legacy LX migration failed: %+v", a.settings.LXSources)
	}

	jsScript := "// @name 星海音源\n// @version 2.1\nconst API_URL = 'https://lx.example.com/api';\nconst API_KEY = 'secret123';\n"
	imported, errs := a.importLXFilesContent([]lxFileInput{{Name: "xinghai.js", Content: jsScript}})
	if imported != 1 || len(errs) != 0 {
		t.Fatalf("importLXFilesContent = (%d, %v)", imported, errs)
	}
	if len(a.settings.LXSources) != 2 || a.settings.LXSources[1].Name != "星海音源 v2.1" {
		t.Fatalf("expected imported LX entry name, got %+v", a.settings.LXSources)
	}

	order := a.normalizedSourceOrder()
	if len(order) < 2 {
		t.Fatalf("expected normalized SourceOrder >= 2, got %v", order)
	}
	first, second := order[0], order[1]
	a.moveSourceOrder(second, -1)
	if a.settings.SourceOrder[0] != second || a.settings.SourceOrder[1] != first {
		t.Fatalf("moveSourceOrder failed: %v", a.settings.SourceOrder)
	}
}

func TestPhaseR5MultiMediaOverrideAndQualitySubGroups(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	primary := &fallbackStubSource{
		Source:      testmusic.Source{ID: music.NetEase},
		displayName: "网易云音乐",
	}
	kugou := &fallbackStubSource{
		Source:      testmusic.Source{ID: "kugou"},
		displayName: "酷狗音乐",
		streamOut:   &music.Stream{URL: "https://kugou.example/kg-777/lossless.flac", Quality: "lossless"},
	}
	sources.Set(primary)
	sources.Set(kugou)

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.LXQualityBestMatch = true
	tr := music.Track{Source: music.NetEase, ID: "1001", Name: "晴天"}

	a.selectTrackSourceOption(tr, sourceQualityOption{
		SourceID:   "kugou",
		SourceName: "酷狗音乐",
		TrackID:    "kg-777",
		Level:      "lossless",
		Format:     "flac",
	})

	st, err := a.ensureMediaBridge().Stream(context.Background(), tr.Ref(), "exhigh")
	if err != nil || st == nil || st.URL != "https://kugou.example/kg-777/lossless.flac" {
		t.Fatalf("override Stream = (%+v, %v), want kugou flac stream", st, err)
	}

	m := a.ensureMediaBridge()
	m.mu.Lock()
	if m.probes == nil {
		m.probes = map[music.Ref]*trackQualityProbe{}
	}
	m.probes[tr.Ref()] = &trackQualityProbe{
		done: true,
		options: []sourceQualityOption{
			{SourceID: music.NetEase, SourceName: "网易云音乐", TrackID: "1001", Level: "lossless"},
			{SourceID: "kugou", SourceName: "酷狗音乐", TrackID: "kg-777", Level: "lossless"},
		},
	}
	m.mu.Unlock()

	sub, _ := a.qualitySubGroups(&tr)
	foundMulti := false
	for _, row := range sub[0] {
		if row.note == "2个源" && len(row.sub) == 1 && len(row.sub[0]) == 2 {
			foundMulti = true
			break
		}
	}
	if !foundMulti {
		t.Fatalf("expected multi-source tier note '2个源' in quality submenu, got %+v", sub[0])
	}
	_ = lx.SourceQQ
}
