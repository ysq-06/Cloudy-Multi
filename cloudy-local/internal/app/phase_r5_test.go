package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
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

func TestSourcesManagementOpensWithoutNetEasePlugin(t *testing.T) {
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settingsView.open = true
	a.settingsView.tab = settingsSources
	tt := ui.NewTester(a.view, 1100, 760)
	tt.Frame()
	if !tt.HasText("音源优先级与平台分类") {
		t.Fatal("source management page did not render without the NetEase plugin")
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
			{SourceID: "kugou", SourceName: "酷狗音乐", TrackID: "kg-777", Level: "lossless", Format: "flac", Verified: true},
			{SourceID: music.NetEase, SourceName: "网易云音乐", TrackID: "1001", Level: "lossless", Format: "flac", Verified: true},
			{SourceID: "bodian", SourceName: "波点音乐", TrackID: "bd-1", Level: "exhigh", Format: "mp3", Verified: true},
		},
	}
	m.mu.Unlock()

	sub, _ := a.qualitySubGroups(&tr)
	if len(sub) == 0 || len(sub[0]) != 2 {
		t.Fatalf("expected only 2 available merged tier rows, got %+v", sub)
	}
	if sub[0][0].label != "FLAC 无损" || sub[0][0].note != "2个源" || len(sub[0][0].flyoutLeft) != 2 {
		t.Fatalf("expected merged FLAC 无损 row with 2个源 flyout, got %+v", sub[0][0])
	}
	if sub[0][1].label != "MP3 320k" || sub[0][1].note != "波点音乐" {
		t.Fatalf("expected single-source MP3 320k row with source note, got %+v", sub[0][1])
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
	if got := furiganaDictDesc(&furiganaDownloadState{errText: "network timeout"}, false, 0); got != "无法使用：network timeout" {
		t.Fatalf("error desc = %q", got)
	}
}

func TestQualityDowngradeAndPreviewTriggerCrossSourceUpgrade(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	primaryStream := &music.Stream{URL: "https://ne/128.mp3", Type: "mp3", Quality: "standard", BitRate: 128000, Size: 4_000_000}
	sources.Set(&tierCapStubSource{
		id:   music.NetEase,
		name: "网易云音乐",
		streamFn: func(_, _ string) (*music.Stream, error) {
			return primaryStream, nil
		},
	})
	sources.Set(&searchAndStreamStub{
		id:   "alt",
		name: "社区高音质源",
		qualities: []music.Quality{
			{ID: "standard", Label: "128k"},
			{ID: "exhigh", Label: "320k"},
			{ID: "lossless", Label: "FLAC"},
		},
		searchFn: func(_ context.Context, _ string) (*music.SearchResult, error) {
			return &music.SearchResult{
				Tracks: []music.Track{{Source: "alt", ID: "alt-1", Name: "晴天", Duration: 240000}},
			}, nil
		},
		streamFn: func(_ context.Context, id, q string) (*music.Stream, error) {
			if id == "alt-1" && q == "lossless" {
				return &music.Stream{URL: "https://alt/lossless.flac", Type: "flac", Quality: "lossless", BitRate: 900000, Size: 27_000_000}, nil
			}
			return nil, errors.New("unexpected")
		},
	})

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CrossSourceFallback = true
	a.settings.LXQualityBestMatch = true
	a.pl = player.New(func(fn func()) { fn() })
	tr := music.Track{Source: music.NetEase, ID: "1001", Name: "晴天", Duration: 240000}
	a.pl.Cue([]music.Track{tr})
	fm := a.ensureMediaBridge()

	// 1. Downgraded primary stream upgrades to candidate lossless when LXQualityBestMatch is enabled.
	st, err := fm.Stream(context.Background(), tr.Ref(), "lossless")
	if err != nil || st == nil || st.URL != "https://alt/lossless.flac" {
		t.Fatalf("expected upgrade from standard to alt lossless, got st=%+v err=%v", st, err)
	}

	// 2. When LXQualityBestMatch is disabled, keep primary downgraded stream.
	a.settings.LXQualityBestMatch = false
	st, err = fm.Stream(context.Background(), tr.Ref(), "lossless")
	if err != nil || st == nil || st.URL != "https://ne/128.mp3" {
		t.Fatalf("expected primary stream when LXQualityBestMatch=false, got st=%+v err=%v", st, err)
	}

	// 3. Preview clip (~30s for a 240s track) triggers upgrade when LXQualityBestMatch is enabled.
	a.settings.LXQualityBestMatch = true
	primaryStream = &music.Stream{URL: "https://ne/preview.flac", Type: "flac", Quality: "lossless", BitRate: 900000, Size: 3_375_000}
	if !isLikelyPreviewStream(primaryStream, tr) {
		t.Fatalf("expected 30s/240s flac stream to be detected as preview")
	}
	st, err = fm.Stream(context.Background(), tr.Ref(), "lossless")
	if err != nil || st == nil || st.URL != "https://alt/lossless.flac" {
		t.Fatalf("expected preview stream to upgrade to full-length alt stream, got st=%+v err=%v", st, err)
	}
}

func TestLXFallbackCrossPlatformPeerIDResolution(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	sources.Set(&tierCapStubSource{
		id:   music.NetEase,
		name: "网易云音乐",
		streamFn: func(_, _ string) (*music.Stream, error) {
			return nil, music.ErrNoCopyright
		},
	})
	sources.Set(&searchAndStreamStub{
		id:   "qq",
		name: "QQ 音乐",
		searchFn: func(_ context.Context, _ string) (*music.SearchResult, error) {
			return &music.SearchResult{
				Tracks: []music.Track{{Source: "qq", ID: "qq-mid-999", Name: "晴天", Duration: 269000}},
			}, nil
		},
		streamFn: func(_ context.Context, _, _ string) (*music.Stream, error) {
			return nil, errors.New("qq stream unavailable")
		},
	})
	sources.Set(&tierCapStubSource{
		id:   "lx.qqonly",
		name: "仅QQ洛雪源",
		qualities: []music.Quality{
			{ID: "standard", Label: "128k"},
			{ID: "lossless", Label: "FLAC"},
		},
		streamFn: func(id, _ string) (*music.Stream, error) {
			if id == "qq-mid-999" {
				return &music.Stream{URL: "https://lx/qq-mid-999.flac", Type: "flac", Quality: "lossless"}, nil
			}
			return nil, errors.New("wrong id: " + id)
		},
	})

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CrossSourceFallback = true
	a.settings.LXSourceEnabled = true
	a.settings.LXSources = []lx.Entry{{
		ID:        "qqonly",
		Name:      "仅QQ洛雪源",
		Platforms: []string{lx.SourceQQ},
		Enabled:   true,
	}}
	a.pl = player.New(func(fn func()) { fn() })
	tr := music.Track{Source: music.NetEase, ID: "1001", Name: "晴天", Duration: 269000}
	a.pl.Cue([]music.Track{tr})

	st, err := a.ensureMediaBridge().Stream(context.Background(), tr.Ref(), "lossless")
	if err != nil || st == nil || st.URL != "https://lx/qq-mid-999.flac" {
		t.Fatalf("expected lx.qqonly fallback to resolve qq-mid-999, got st=%+v err=%v", st, err)
	}
}

func TestMapQualityForSourceDynamicDeclaration(t *testing.T) {
	communitySrc := &tierCapStubSource{
		id:   "community.custom",
		name: "社区插件源",
		qualities: []music.Quality{
			{ID: "128k", Label: "标准"},
			{ID: "320k", Label: "极高"},
			{ID: "flac", Label: "无损"},
		},
	}
	if got := mapQualityForSource(communitySrc, "hires", ""); got != "flac" {
		t.Fatalf("hires -> %q, want flac", got)
	}
	if got := mapQualityForSource(communitySrc, "higher", ""); got != "128k" {
		t.Fatalf("higher -> %q, want 128k", got)
	}
	if got := mapQualityForSource(communitySrc, "exhigh", ""); got != "320k" {
		t.Fatalf("exhigh -> %q, want 320k", got)
	}

	customIDsSrc := &tierCapStubSource{
		id:   "community.opaque",
		name: "自定义档位源",
		qualities: []music.Quality{
			{ID: "lo", Label: "低"},
			{ID: "mid", Label: "中"},
			{ID: "hi", Label: "高"},
		},
	}
	if got := mapQualityForSource(customIDsSrc, "lossless", "mid"); got != "mid" {
		t.Fatalf("opaque sourceDefault -> %q, want mid", got)
	}
}

func TestSelectTrackSourceOptionDoesNotMutateGlobalQualityAndTierRowAutoSwitches(t *testing.T) {
	oldSources := sources
	sources = &music.Sources{}
	defer func() { sources = oldSources }()

	var gotRawLevel string
	sources.Set(&tierCapStubSource{
		id:   music.NetEase,
		name: "网易云音乐",
		streamFn: func(_, _ string) (*music.Stream, error) {
			return &music.Stream{URL: "https://ne/std.mp3", Type: "mp3", Quality: "standard"}, nil
		},
	})
	sources.Set(&tierCapStubSource{
		id:   "alt",
		name: "替代源",
		streamFn: func(_, q string) (*music.Stream, error) {
			gotRawLevel = q
			return &music.Stream{URL: "https://alt/hi.flac", Type: "flac", Quality: "lossless"}, nil
		},
	})

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.Quality = "exhigh"
	a.settings.QQQuality = "standard"
	a.settings.LXQualityBestMatch = true
	a.pl = player.New(func(fn func()) { fn() })
	tr := music.Track{Source: music.NetEase, ID: "1001", Name: "晴天"}
	a.pl.Cue([]music.Track{tr})

	// 1. selectTrackSourceOption must not mutate global Quality/QQQuality, and must pass RawLevel.
	a.selectTrackSourceOption(tr, sourceQualityOption{
		SourceID:   "alt",
		SourceName: "替代源",
		TrackID:    "alt-99",
		Level:      "lossless",
		RawLevel:   "flac24bit",
		Format:     "flac",
		Verified:   true,
	})
	if a.settings.Quality != "exhigh" || a.settings.QQQuality != "standard" {
		t.Fatalf("selectTrackSourceOption mutated global settings: Quality=%q QQQuality=%q", a.settings.Quality, a.settings.QQQuality)
	}
	st, err := a.ensureMediaBridge().Stream(context.Background(), tr.Ref(), "exhigh")
	if err != nil || st == nil || st.URL != "https://alt/hi.flac" || gotRawLevel != "flac24bit" {
		t.Fatalf("expected override Stream to pass flac24bit, got st=%+v err=%v raw=%q", st, err, gotRawLevel)
	}

	// 2. Clicking a tier row when primary source does not provide it pins tierOpts[0] and updates global Quality.
	m := a.ensureMediaBridge()
	m.clearOverride(tr.Ref())
	m.mu.Lock()
	m.probes = map[music.Ref]*trackQualityProbe{
		tr.Ref(): {
			done:      true,
			checkedAt: time.Now(),
			options: []sourceQualityOption{
				{SourceID: "alt", SourceName: "替代源", TrackID: "alt-99", Level: "lossless", RawLevel: "flac24bit", Format: "flac", Verified: true},
			},
		},
	}
	m.mu.Unlock()

	sub, _ := a.qualitySubGroups(&tr)
	var losslessRow *menuAction
	for i := range sub[0] {
		if strings.Contains(sub[0][i].label, "无损") {
			losslessRow = &sub[0][i]
			break
		}
	}
	if losslessRow == nil || losslessRow.do == nil {
		t.Fatalf("expected lossless tier row in qualitySubGroups, got %+v", sub[0])
	}
	losslessRow.do()
	if a.settings.Quality != "exhigh" {
		t.Fatalf("clicking flat source row must not mutate global Quality, got %q", a.settings.Quality)
	}
	ov, ok := m.getOverride(tr.Ref())
	if !ok || ov.sourceID != "alt" || ov.rawLevel != "flac24bit" {
		t.Fatalf("expected flat source row click to pin alt/flac24bit, got ov=%+v ok=%v", ov, ok)
	}
}
