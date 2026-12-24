package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/furigana"
	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
	"netease-music-mygo/internal/testmusic"
)

func stubQQScan(t *testing.T) {
	old := qqLoginQR
	qqLoginQR = func(ctx context.Context, ch qq.QRChannel) (*qq.QRSession, error) { <-ctx.Done(); return nil, ctx.Err() }
	t.Cleanup(func() { qqLoginQR = old })
}

// Without a plugin, switching away from the browser still cancels the native session.
func TestRC2WebLoginWithoutPlugin(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	old := qqLoginBrowser
	t.Cleanup(func() { qqLoginBrowser = old })
	called := make(chan context.Context, 1)
	qqLoginBrowser = func(ctx context.Context, d time.Duration, prev string) (qq.Session, error) {
		called <- ctx
		<-ctx.Done()
		return qq.Session{}, ctx.Err()
	}
	stubQQScan(t)
	a.openQQUnifiedLogin("web", true)
	defer func() { a.login.open = false; a.stopPluginLogin() }()
	var ctx context.Context
	select {
	case ctx = <-called:
	case <-time.After(time.Second):
		t.Fatal("browser not called")
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	if !tt.HasText("请在浏览器窗口完成 QQ 音乐登录") || !tt.HasText("QQ 扫码") {
		t.Fatal("native login panel missing")
	}
	a.pickSignInMethod(0)
	if ctx.Err() == nil {
		t.Fatal("browser login did not cancel")
	}
}

// Signing out from the QQ menu asks about QQ even when NetEase is signed in.
func TestRC2QQMenuIsolated(t *testing.T) {
	a := setupQQSignedInApp(t)
	a.settings.SidebarAccountSource = "qq"
	a.profile = &music.Account{ID: "other", Name: "另一账号"}
	tt := ui.NewTester(a.view, 1100, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click(a.resolveSidebarAccount().accountName); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"QQ 每日推荐", "设置…", "音源账号…", "退出登录…"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %s", label)
		}
	}
	if err := tt.Click("退出登录…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.login.open || a.login.pick != "qq" || !a.login.leaving || a.profile == nil || a.settings.QQCookie == "" {
		t.Fatal("wrong account or missing confirmation")
	}
}

// Automatic quality uses the raw tier IDs and skips unusable and trial responses.
func TestRC2BestDescendsAndRejectsPreview(t *testing.T) {
	var asked []string
	src := &tierCapStubSource{id: "qq", qualities: []music.Quality{{ID: "standard"}, {ID: "320k"}, {ID: "flac"}}, streamFn: func(id, q string) (*music.Stream, error) {
		asked = append(asked, q)
		if q == "flac" {
			return nil, errors.New("unavailable tier")
		}
		if q == "320k" {
			return &music.Stream{URL: "https://example.invalid/preview", Size: 40000, BitRate: 320000}, nil
		}
		return &music.Stream{URL: "https://example.invalid/full", Quality: q}, nil
	}}
	withSources(t, src)
	tr := music.Track{Source: "qq", ID: "1", Duration: 200000}
	m := &fallbackMedia{extraMeta: map[music.Ref]music.Track{tr.Ref(): tr}}
	st, err := m.Stream(t.Context(), tr.Ref(), qualityBest)
	if err != nil || st == nil || st.Quality != "standard" || !slices.Equal(asked, []string{"flac", "320k", "standard"}) {
		t.Fatalf("tiers=%v err=%v", asked, err)
	}
}

// A source ignoring cancellation cannot hold the playback thread.
func TestRC2SlowPluginReleasesPlayer(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	src := &tierCapStubSource{id: "slow", streamFn: func(id, q string) (*music.Stream, error) { <-release; return nil, nil }}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	_, err := streamBeforeDeadline(ctx, src, "1", "standard")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

// Account changes invalidate negative probes and make both official sources selectable.
func TestRC2ReprobeOfficialSources(t *testing.T) {
	tr := music.Track{Source: music.NetEase, ID: "1", Name: "offline", Artists: []music.Artist{{Name: "fixture"}}}
	peer := tr
	peer.Source = "qq"
	peer.ID = "2"
	ne := &tierCapStubSource{id: music.NetEase, name: "网易云音乐", qualities: []music.Quality{{ID: "hires"}}, streamFn: func(id, q string) (*music.Stream, error) {
		return &music.Stream{URL: "https://example.invalid/a", Quality: "standard"}, nil
	}}
	qqSrc := &fallbackStubSource{Source: testmusic.Source{ID: "qq"}, displayName: "QQ 音乐", searchRes: &music.SearchResult{Tracks: []music.Track{peer}}, streamOut: &music.Stream{URL: "https://example.invalid/b", Quality: "exhigh"}}
	withSources(t, ne, qqSrc)
	a := newTestApp()
	a.settings = defaultSettings()
	m := a.ensureMediaBridge()
	m.probes = map[music.Ref]*trackQualityProbe{tr.Ref(): {done: true, checkedAt: time.Now()}}
	m.markSourceNeedsSetup("qq")
	m.skipSource(tr.Ref(), "qq")
	m.setCachedRoute(tr.Ref(), cachedRoute{sourceID: "qq", trackID: "old"})
	a.resetPlaybackAccount("qq")
	if _, ok := m.getCachedRoute(tr.Ref()); ok || len(m.skippedFor(tr.Ref())) != 0 {
		t.Fatal("stale route")
	}
	a.ensureTrackQualityProbe(&tr)
	end := time.Now().Add(3 * time.Second)
	for m.isProbingFor(tr.Ref()) && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	verified := map[string]string{}
	for _, opt := range m.probeOptionsFor(tr.Ref()) {
		if opt.Verified {
			verified[opt.SourceID] = opt.Level
		}
	}
	if verified["qq"] != "exhigh" || verified[music.NetEase] != "standard" {
		t.Fatal(verified)
	}
	groups, _ := a.qualitySubGroups(&tr)
	for _, g := range groups {
		for _, row := range g {
			qqFound, neFound := false, false
			for _, action := range row.flyoutLeft {
				qqFound = qqFound || action.label == "QQ 音乐"
				neFound = neFound || action.label == "网易云音乐"
			}
			if qqFound && neFound {
				return
			}
		}
	}
	t.Fatal("no quality menu offering both sources")

}

// The annotation stays centered across two runs following a supplementary character.
func TestRC2RubyTracksLayout(t *testing.T) {
	for _, center := range []bool{false, true} {
		lay := layoutSweep([]lyrics.Word{{Text: "🌙"}, {Text: "東"}, {Text: "京"}}, ui.Font{Size: 30, LineHeight: 1.55}, 240, npLyricSpacing, center)
		got := layoutRubies(lay, []furigana.Span{{UTF16Start: 2, UTF16End: 4, Reading: "とうきょう"}})
		r := lay.layout.SelectionRects(ui.TextInputRange{Start: 2, End: 4})
		if len(got) != 1 || len(r) == 0 {
			t.Fatalf("ruby=%v rects=%v", got, r)
		}
		right := r[len(r)-1].X + r[len(r)-1].W
		w, _ := got[0].layout.Size()
		if abs32(got[0].x+w/2-(r[0].X+right)/2) > 0.1 || w > right-r[0].X+1 {
			t.Fatal("ruby outside base")
		}
	}
}

// The probe, menu override and actual stream all carry the QQ media identifier.
func TestRC2QQMediaID(t *testing.T) {
	tr := music.Track{Source: "qq", ID: "mid|media", Name: "fixture"}
	src := &tierCapStubSource{id: "qq", streamFn: func(id, q string) (*music.Stream, error) {
		if id != tr.ID {
			return nil, music.ErrNoStream
		}
		return &music.Stream{URL: "https://example.invalid/test", Quality: "exhigh"}, nil
	}}
	withSources(t, src)
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl = nil
	a.ensureTrackQualityProbe(&tr)
	m := a.multiMedia
	end := time.Now().Add(2 * time.Second)
	for m.isProbingFor(tr.Ref()) && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	opts := m.probeOptionsFor(tr.Ref())
	if len(opts) == 0 || opts[0].TrackID != tr.ID {
		t.Fatal(opts)
	}
	a.selectTrackSourceOption(tr, opts[0])
	if ov, ok := m.getOverride(tr.Ref()); !ok || ov.trackID != tr.ID {
		t.Fatal(ov)
	}
	if _, err := m.Stream(t.Context(), tr.Ref(), "exhigh"); err != nil {
		t.Fatal(err)
	}
}
