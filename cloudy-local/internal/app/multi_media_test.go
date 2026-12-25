package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	legacymusic "netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	v12plugin "netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/testmusic"
	"netease-music-mygo/internal/wordlyrics"
)

type fallbackStubSource struct {
	testmusic.Source
	displayName string
	searchRes   *music.SearchResult
	streamErr   error
	streamOut   *music.Stream
}

func (s *fallbackStubSource) Info() music.Info {
	return music.Info{ID: s.ID, Name: s.displayName}
}

func (s *fallbackStubSource) Can(what string) bool {
	return what == "search" || what == "stream"
}

func (s *fallbackStubSource) Search(context.Context, string, music.SearchKind, int, int) (*music.SearchResult, error) {
	if s.searchRes != nil {
		return s.searchRes, nil
	}
	return &music.SearchResult{}, nil
}

func (s *fallbackStubSource) Stream(context.Context, string, string) (*music.Stream, error) {
	if s.streamErr != nil {
		return nil, s.streamErr
	}
	if s.streamOut != nil {
		return s.streamOut, nil
	}
	return nil, music.ErrNoStream
}

func TestFallbackMediaStream(t *testing.T) {
	withSources(t)

	neSrc := &fallbackStubSource{
		Source:      testmusic.Source{ID: music.NetEase},
		displayName: "网易云音乐",
		streamErr:   music.ErrNoCopyright,
	}
	qqSrc := &fallbackStubSource{
		Source:      testmusic.Source{ID: "qq"},
		displayName: "QQ 音乐",
		searchRes: &music.SearchResult{
			Tracks: []music.Track{
				{Source: "qq", ID: "wrong-1", Name: "完全不相关", Artists: []music.Artist{{Name: "别人"}}, Duration: 210000},
				{Source: "qq", ID: "qq-hit", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269000},
			},
		},
		streamOut: &music.Stream{URL: "https://cdn.example.invalid/qq-hit.flac", Type: "flac"},
	}
	sources.Set(neSrc)
	sources.Set(qqSrc)

	a := newTestApp()
	a.settings = defaultSettings()
	a.pl = player.New(func(fn func()) { fn() })
	primary := music.Track{
		Source:      music.NetEase,
		ID:          "186016",
		Name:        "晴天",
		Artists:     []music.Artist{{Name: "周杰伦"}},
		Duration:    269000,
		Unavailable: true,
	}
	a.pl.Cue([]music.Track{primary})
	fm := &fallbackMedia{app: a}

	a.settings.CrossSourceFallback = true
	st, err := fm.Stream(context.Background(), primary.Ref(), "lossless")
	if err != nil || st == nil || st.URL != "https://cdn.example.invalid/qq-hit.flac" {
		t.Fatalf("expected QQ fallback stream, got st=%+v err=%v", st, err)
	}

	a.settings.CrossSourceFallback = false
	if _, err := fm.Stream(context.Background(), primary.Ref(), "lossless"); err == nil {
		t.Fatal("expected error when CrossSourceFallback is disabled")
	}
}

func TestSearchableSourcesOrdering(t *testing.T) {
	withSources(t)
	sources.Set(&fallbackStubSource{Source: testmusic.Source{ID: "kugou"}, displayName: "酷狗音乐"})
	sources.Set(&fallbackStubSource{Source: testmusic.Source{ID: "qq"}, displayName: "QQ 音乐"})
	sources.Set(&fallbackStubSource{Source: testmusic.Source{ID: music.NetEase}, displayName: "网易云音乐"})
	sources.Set(&testmusic.Source{ID: music.Local})

	got := searchableSources()
	ids := make([]string, len(got))
	for i, s := range got {
		ids[i] = s.Info().ID
	}
	want := []string{music.NetEase, "qq", "kugou"}
	if !slices.Equal(ids, want) {
		t.Fatalf("searchableSources ids = %v, want %v", ids, want)
	}
}

func TestV12PluginConfigPersistence(t *testing.T) {
	withSources(t)
	tmp := t.TempDir()
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(tmp, "settings.json")

	if err := a.initV12PluginsSync(); err != nil {
		t.Fatalf("initV12PluginsSync: %v", err)
	}
	t.Cleanup(a.stopV12Plugins)

	a.setV12PluginConfig(officialMultisourcePluginID, "enableKugou", true)
	if a.settings.V12PluginConfigs[officialMultisourcePluginID]["enableKugou"] != true {
		t.Fatal("expected enableKugou persisted in V12PluginConfigs")
	}
	loaded := loadSettingsFrom(a.settings.path)
	if loaded.V12PluginConfigs[officialMultisourcePluginID]["enableKugou"] != true {
		t.Fatal("expected enableKugou reloaded from settings.json")
	}
}

type peerLyricStub struct {
	testmusic.Source
	searchRes *music.SearchResult
	lyricsBy  map[string]*music.Lyrics
}

func (s *peerLyricStub) Can(what string) bool { return what == "search" || what == "lyrics" }
func (s *peerLyricStub) Search(context.Context, string, music.SearchKind, int, int) (*music.SearchResult, error) {
	return s.searchRes, nil
}
func (s *peerLyricStub) Lyrics(_ context.Context, id string) (*music.Lyrics, error) {
	return s.lyricsBy[id], nil
}

func TestCrossFetchPeerLyricsTriesNetEaseWhenQQLacksTranslation(t *testing.T) {
	withSources(t)
	sources.Set(&peerLyricStub{
		Source: testmusic.Source{ID: "qq"},
		searchRes: &music.SearchResult{Tracks: []music.Track{
			{Source: "qq", ID: "qq-hype", Name: "Hype Boy", Artists: []music.Artist{{Name: "NewJeans"}}, Duration: 179000},
		}},
		lyricsBy: map[string]*music.Lyrics{
			"qq-hype": {LRC: "[00:01.00]사랑해\n[00:03.00]너만 보여"},
		},
	})
	sources.Set(&peerLyricStub{
		Source: testmusic.Source{ID: music.NetEase},
		searchRes: &music.SearchResult{Tracks: []music.Track{
			{Source: music.NetEase, ID: "999999", Name: "Hype Boy (Remix)", Artists: []music.Artist{{Name: "Other"}}, Duration: 220000},
			{Source: music.NetEase, ID: "1969519579", Name: "Hype Boy", Artists: []music.Artist{{Name: "NewJeans"}}, Duration: 179000},
		}},
		lyricsBy: map[string]*music.Lyrics{
			"1969519579": {
				LRC:         "[00:01.00]사랑해\n[00:03.00]너만 보여",
				Translation: "[00:01.00]我爱你\n[00:03.00]只看得到你",
			},
		},
	})

	played := music.Track{
		Source:   "kugou",
		ID:       "kg-1",
		Name:     "Hype Boy",
		Artists:  []music.Artist{{Name: "NewJeans"}},
		Duration: 179000,
	}
	lines, src := crossFetchPeerLyrics(context.Background(), played, nil)
	if src != "网易云交叉" || len(lines) != 2 || lines[0].Translation != "我爱你" || lines[1].Translation != "只看得到你" {
		t.Fatalf("expected NetEase peer translation fallback matching exact track, got src=%q lines=%+v", src, lines)
	}
}

func TestCrossFetchPeerLyricsRetriesOtherMatchingTracks(t *testing.T) {
	withSources(t)
	src := &peerLyricStub{
		Source: testmusic.Source{ID: "qq"},
		searchRes: &music.SearchResult{Tracks: []music.Track{
			{Source: "qq", ID: "empty", Name: "Hype Boy", Artists: []music.Artist{{Name: "NewJeans"}}, Duration: 179000},
			{Source: "qq", ID: "has-lyrics", Name: "Hype Boy", Artists: []music.Artist{{Name: "NewJeans"}}, Duration: 179000},
		}},
		lyricsBy: map[string]*music.Lyrics{
			"has-lyrics": {LRC: "[00:01.00]사랑해"},
		},
	}
	sources.Set(src)
	played := music.Track{Source: "kugou", ID: "kg-1", Name: "Hype Boy", Artists: []music.Artist{{Name: "NewJeans"}}, Duration: 179000}
	song := new(wordlyrics.Song)
	lines, source := crossFetchPeerLyrics(context.Background(), played, song)
	if source != "QQ交叉" || len(lines) != 1 || lines[0].Text != "사랑해" || song.QQMid != "has-lyrics" {
		t.Fatalf("did not retry the next matching candidate: source=%q lines=%+v song=%+v", source, lines, song)
	}
}

func TestRankFallbackMatchesRejectsCoversAndWrongArtist(t *testing.T) {
	want := music.Track{
		Source:   "qq",
		ID:       "0039MnYb0qxYhV",
		Name:     "晴天",
		Artists:  []music.Artist{{Name: "周杰伦"}},
		Duration: 269000,
	}
	coverRef := music.Ref{Source: music.NetEase, ID: "186016"}
	cands := []music.Track{
		{Source: music.NetEase, ID: "1", Name: "晴天", Artists: []music.Artist{{Name: "某翻唱歌手"}}, Duration: 269000},
		{Source: music.NetEase, ID: "2", Name: "晴天 (翻唱)", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269000},
		{Source: music.NetEase, ID: "3", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269000, CoverOf: &coverRef},
		{Source: music.NetEase, ID: "4", Name: "晴天 (Live)", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269000},
	}
	if got := rankFallbackMatches(want, cands); len(got) != 0 {
		t.Fatalf("expected covers/wrong-artist candidates to be rejected, got %+v", got)
	}
	exact := music.Track{Source: music.NetEase, ID: "5", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269000}
	got := rankFallbackMatches(want, append(cands, exact))
	if len(got) != 1 || got[0].ID != "5" {
		t.Fatalf("expected only exact original match ID 5, got %+v", got)
	}
}

func TestIsLikelyPreviewStreamCatchesTrialURLsAndLowBPS(t *testing.T) {
	meta := music.Track{Name: "晴天", Duration: 269_000}
	cases := []struct {
		name string
		st   *music.Stream
		want bool
	}{
		{"qq rs01 trial", &music.Stream{URL: "http://ws.stream.qqmusic.qq.com/RS01003Qui1q2u1Zho.flac"}, true},
		{"qq rs02 trial", &music.Stream{URL: "http://ws.stream.qqmusic.qq.com/RS02003Qui1q2u1Zho.mp3"}, true},
		{"disabled flags", &music.Stream{URL: "https://cdn/x.mp3?preview=false&trial=0&freeTrial=off"}, false},
		{"unrelated query", &music.Stream{URL: "https://cdn/x.mp3?notrial=1&name=audition"}, false},
		{"repeated preview", &music.Stream{URL: "https://cdn/x.mp3?Preview=0&Preview=1"}, true},
		{"freetrial url", &music.Stream{URL: "http://m8.music.126.net/x.mp3?freeTrial=1"}, true},
		{"flac low bps no bitrate", &music.Stream{URL: "http://cdn/x.flac", Type: "flac", Quality: "lossless", Size: 2_500_000}, true},
		{"mp3 320k low bps no bitrate", &music.Stream{URL: "http://cdn/x.mp3", Type: "mp3", Quality: "exhigh", Size: 1_200_000}, true},
		{"full flac", &music.Stream{URL: "http://ws.stream.qqmusic.qq.com/F000003Qui1q2u1Zho.flac", Type: "flac", Quality: "lossless", Size: 30_000_000}, false},
		{"full mp3 320k", &music.Stream{URL: "http://ws.stream.qqmusic.qq.com/M800003Qui1q2u1Zho.mp3", Type: "mp3", Quality: "exhigh", Size: 10_800_000}, false},
	}
	for _, tc := range cases {
		if got := isLikelyPreviewStream(tc.st, meta); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

type legacyQQLyricStub struct {
	lines []legacymusic.LyricLine
}

func (s *legacyQQLyricStub) Name() legacymusic.Source { return "qq" }
func (s *legacyQQLyricStub) Search(context.Context, string, legacymusic.Kind, int) ([]legacymusic.Track, error) {
	return nil, legacymusic.ErrNotSupported
}
func (s *legacyQQLyricStub) Stream(context.Context, legacymusic.Track, legacymusic.Quality) (*legacymusic.Stream, error) {
	return nil, legacymusic.ErrNotSupported
}
func (s *legacyQQLyricStub) Lyrics(context.Context, legacymusic.Track) (*legacymusic.Lyrics, error) {
	return &legacymusic.Lyrics{Lines: s.lines}, nil
}
func (s *legacyQQLyricStub) Playlists(context.Context) ([]legacymusic.Playlist, error) {
	return nil, legacymusic.ErrNotSupported
}
func (s *legacyQQLyricStub) PlaylistTracks(context.Context, legacymusic.Playlist) ([]legacymusic.Track, error) {
	return nil, legacymusic.ErrNotSupported
}

type nativeQQLyricStub struct {
	testmusic.Source
	ly  *music.Lyrics
	err error
}

func (s *nativeQQLyricStub) Can(what string) bool { return what == "lyrics" }
func (s *nativeQQLyricStub) Lyrics(context.Context, string) (*music.Lyrics, error) {
	return s.ly, s.err
}

func TestFallbackMediaLyricsPrefersNativeQQOverV12Plugin(t *testing.T) {
	withSources(t)
	prevNative := nativeQQRef
	t.Cleanup(func() { nativeQQRef = prevNative })

	pluginAdapter := v12plugin.NewRefSourceAdapter(&legacyQQLyricStub{
		lines: []legacymusic.LyricLine{{At: time.Second, Text: "plugin line-only"}},
	}, v12plugin.SourceContribution{ID: "qq", Name: "QQ JS"})
	sources.Set(pluginAdapter)

	native := &nativeQQLyricStub{
		Source: testmusic.Source{ID: "qq"},
		ly: &music.Lyrics{
			Lines: []music.LyricLine{{
				Start:       1000,
				End:         3000,
				Text:        "native word",
				Translation: "原生逐字",
				Words: []music.LyricWord{
					{Start: 1000, End: 1500, Text: "native "},
					{Start: 1500, End: 3000, Text: "word"},
				},
			}},
		},
	}
	nativeQQRef = func() music.Source { return native }

	fm := &fallbackMedia{}
	got, err := fm.Lyrics(context.Background(), music.Ref{Source: "qq", ID: "004PjZLu3CjaYS"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Lines) != 1 || len(got.Lines[0].Words) != 2 || got.Lines[0].Translation != "原生逐字" {
		t.Fatalf("expected native QQ word-timed lyrics over v12 plugin, got %+v", got)
	}

	// When native QQ fails, fall back to the mounted plugin adapter.
	native.ly = nil
	native.err = errors.New("boom")
	got, err = fm.Lyrics(context.Background(), music.Ref{Source: "qq", ID: "004PjZLu3CjaYS"})
	if err != nil {
		t.Fatalf("expected plugin fallback without error, got %v", err)
	}
	if len(got.Lines) != 1 || got.Lines[0].Text != "plugin line-only" {
		t.Fatalf("expected plugin fallback lyrics, got %+v", got)
	}
}
