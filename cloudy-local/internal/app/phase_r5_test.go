package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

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
		done:      true,
		checkedAt: time.Now(),
		options: []sourceQualityOption{
			{SourceID: music.NetEase, SourceName: "网易云音乐", TrackID: "1001", Level: "lossless"},
			{SourceID: "kugou", SourceName: "酷狗音乐", TrackID: "kg-777", Level: "lossless"},
		},
	}
	m.mu.Unlock()

	sub, _ := a.qualitySubGroups(&tr)
	foundMulti := false
	for _, row := range sub[0] {
		if row.note == "2个源" && len(row.flyoutLeft) == 2 {
			foundMulti = true
			break
		}
	}
	if !foundMulti {
		t.Fatalf("expected multi-source tier note '2个源' with flyoutLeft=2 in quality submenu, got %+v", sub[0])
	}
	_ = lx.SourceQQ
}

type tierCapStubSource struct {
	testmusic.Source
	id        string
	name      string
	qualities []music.Quality
	streamFn  func(id, quality string) (*music.Stream, error)
}

func (s *tierCapStubSource) Info() music.Info {
	return music.Info{ID: s.id, Name: s.name, Qualities: s.qualities}
}
func (s *tierCapStubSource) Can(what string) bool { return what == "stream" }
func (s *tierCapStubSource) Stream(_ context.Context, id, quality string) (*music.Stream, error) {
	return s.streamFn(id, quality)
}

func TestProbeSourceTiersAndActualQualityDetection(t *testing.T) {
	if got := actualTierFromStream(&music.Stream{URL: "https://ex/a.mp3", Type: "mp3"}, "hires"); got != "exhigh" {
		t.Fatalf("mp3 requested as hires should cap at exhigh, got %q", got)
	}
	if got := actualTierFromStream(&music.Stream{URL: "https://ex/a.flac", Type: "flac", Quality: "standard"}, "lossless"); got != "lossless" {
		t.Fatalf("flac stream should promote to lossless, got %q", got)
	}

	capped := &tierCapStubSource{
		id:   "lx.demo",
		name: "LX 测试源",
		qualities: []music.Quality{
			{ID: "standard", Label: "标准"},
			{ID: "high", Label: "极高"},
			{ID: "lossless", Label: "无损"},
		},
		streamFn: func(_, q string) (*music.Stream, error) {
			if q == "lossless" || q == "hires" {
				return nil, errors.New("no lossless")
			}
			return &music.Stream{URL: "https://ex/320.mp3", Type: "mp3", Quality: "high"}, nil
		},
	}

	opts := probeSourceTiers(context.Background(), capped, "1001")
	var levels []string
	for _, o := range opts {
		levels = append(levels, o.Level)
	}
	if slices.Contains(levels, "lossless") {
		t.Fatalf("probeSourceTiers must NOT include failed lossless tier, got %v", levels)
	}
	if !slices.Contains(levels, "exhigh") || !slices.Contains(levels, "standard") {
		t.Fatalf("probeSourceTiers should include exhigh and standard, got %v", levels)
	}

	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()
	sources.Set(&tierCapStubSource{
		id:   music.NetEase,
		name: "网易云音乐",
		streamFn: func(_, q string) (*music.Stream, error) {
			return &music.Stream{URL: "https://ne/std.mp3", Type: "mp3", Quality: "standard"}, nil
		},
	})
	sources.Set(capped)

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.LXSourceEnabled = true
	a.settings.LXQualityBestMatch = true
	a.settings.LXSources = []lx.Entry{{
		ID:        "demo",
		Name:      "LX 测试源",
		Platforms: []string{music.NetEase},
		Enabled:   true,
	}}
	tr := music.Track{Source: music.NetEase, ID: "1001", Name: "晴天"}
	a.ensureTrackQualityProbe(&tr)

	deadline := time.Now().Add(3 * time.Second)
	m := a.ensureMediaBridge()
	for time.Now().Before(deadline) {
		if !m.isProbingFor(tr.Ref()) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	probed := m.probeOptionsFor(tr.Ref())
	foundLX := false
	for _, o := range probed {
		if o.SourceID == "lx.demo" && o.Level == "exhigh" {
			foundLX = true
			break
		}
	}
	if !foundLX {
		t.Fatalf("expected lx.demo (without search capability) to be probed for exhigh, got %+v", probed)
	}
	if act := a.qualityAction(&tr); strings.Contains(act.note, "检测中") {
		t.Fatalf("qualityAction.note must not freeze '检测中', got %q", act.note)
	}
}

type searchAndStreamStub struct {
	testmusic.Source
	id        string
	name      string
	qualities []music.Quality
	searchFn  func(ctx context.Context, q string) (*music.SearchResult, error)
	streamFn  func(ctx context.Context, id, q string) (*music.Stream, error)
}

func (s *searchAndStreamStub) Info() music.Info {
	return music.Info{ID: s.id, Name: s.name, Qualities: s.qualities}
}
func (s *searchAndStreamStub) Can(what string) bool {
	return what == "search" || what == "stream"
}
func (s *searchAndStreamStub) Search(ctx context.Context, query string, _ music.SearchKind, _, _ int) (*music.SearchResult, error) {
	return s.searchFn(ctx, query)
}
func (s *searchAndStreamStub) Stream(ctx context.Context, id, quality string) (*music.Stream, error) {
	return s.streamFn(ctx, id, quality)
}

func TestIncrementalQualityProbeAndQQPeerLXResolution(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	// Fast primary NetEase source
	sources.Set(&tierCapStubSource{
		id:   music.NetEase,
		name: "网易云音乐",
		streamFn: func(_, _ string) (*music.Stream, error) {
			return &music.Stream{URL: "https://ne/std.mp3", Type: "mp3", Quality: "standard"}, nil
		},
	})
	// QQ search source returning qq-mid-888
	sources.Set(&searchAndStreamStub{
		id:   "qq",
		name: "QQ 音乐",
		searchFn: func(_ context.Context, _ string) (*music.SearchResult, error) {
			return &music.SearchResult{
				Tracks: []music.Track{{Source: "qq", ID: "qq-mid-888", Name: "晴天", Duration: 269000}},
			}, nil
		},
		streamFn: func(_ context.Context, id, _ string) (*music.Stream, error) {
			if id == "qq-mid-888" {
				return &music.Stream{URL: "https://qq/320.mp3", Type: "mp3", Quality: "exhigh"}, nil
			}
			return nil, errors.New("not found")
		},
	})
	// Slow unrelated source that takes 1.2s
	sources.Set(&searchAndStreamStub{
		id:   "slow",
		name: "慢速音源",
		searchFn: func(ctx context.Context, _ string) (*music.SearchResult, error) {
			select {
			case <-time.After(1200 * time.Millisecond):
				return nil, errors.New("slow")
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
		streamFn: func(_ context.Context, _, _ string) (*music.Stream, error) {
			return nil, errors.New("slow")
		},
	})
	// QQ-only LX source: must be probed using matched QQ peer ID qq-mid-888
	sources.Set(&tierCapStubSource{
		id:   "lx.qqonly",
		name: "仅QQ洛雪源",
		qualities: []music.Quality{
			{ID: "standard", Label: "标准"},
			{ID: "lossless", Label: "无损"},
		},
		streamFn: func(id, _ string) (*music.Stream, error) {
			if id == "qq-mid-888" {
				return &music.Stream{URL: "https://lx/qq-mid-888.flac", Type: "flac", Quality: "lossless"}, nil
			}
			return nil, errors.New("wrong id")
		},
	})

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.LXSourceEnabled = true
	a.settings.LXQualityBestMatch = true
	a.settings.LXSources = []lx.Entry{{
		ID:        "qqonly",
		Name:      "仅QQ洛雪源",
		Platforms: []string{lx.SourceQQ},
		Enabled:   true,
	}}
	tr := music.Track{Source: music.NetEase, ID: "1001", Name: "晴天", Duration: 269000}

	// Ensure qualityAction never freezes "检测中"
	if act := a.qualityAction(&tr); strings.Contains(act.note, "检测中") {
		t.Fatalf("qualityAction.note froze '检测中': %q", act.note)
	}

	// Fast sources & QQ-peer LX source should publish incrementally BEFORE the 1.2s slow source finishes
	deadline := time.Now().Add(450 * time.Millisecond)
	m := a.ensureMediaBridge()
	foundFastQQPeer := false
	for time.Now().Before(deadline) {
		for _, o := range m.probeOptionsFor(tr.Ref()) {
			if o.SourceID == "lx.qqonly" && o.TrackID == "qq-mid-888" && o.Level == "lossless" {
				foundFastQQPeer = true
				break
			}
		}
		if foundFastQQPeer {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !foundFastQQPeer {
		t.Fatalf("expected incremental probe to publish lx.qqonly with matched QQ ID qq-mid-888 before slow source finished; got %+v", m.probeOptionsFor(tr.Ref()))
	}
}

func TestFuriganaDictDescStates(t *testing.T) {
	if got := furiganaDictDesc(&furiganaDownloadState{}, false, 0); got != "未下载，约 11.2 MB" {
		t.Fatalf("initial desc = %q", got)
	}
	if got := furiganaDictDesc(&furiganaDownloadState{downloading: true, downloaded: 5 << 20, total: 10 << 20}, false, 0); !strings.Contains(got, "正在下载") || !strings.Contains(got, "50%") {
		t.Fatalf("downloading desc = %q", got)
	}
	if got := furiganaDictDesc(&furiganaDownloadState{}, true, 12<<20); !strings.HasPrefix(got, "已下载，占用 ") {
		t.Fatalf("ready desc = %q", got)
	}
	if got := furiganaDictDesc(&furiganaDownloadState{errText: "network timeout"}, false, 0); got != "下载失败：network timeout" {
		t.Fatalf("error desc = %q", got)
	}
}
