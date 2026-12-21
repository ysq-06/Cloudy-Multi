package app

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
)

func setupQQSignedInApp(t *testing.T) *app {
	t.Helper()
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.profile = nil
	a.motion = motionOff
	a.settings.QQCookie = "uin=987654; qqmusic_key=testkey; qm_keyst=testkey"
	a.qqClient = qq.New(a.settings.QQCookie)
	a.qqRef = a.qqClient.AsMusicSource()
	return a
}

func sampleQQPlaylists(n int) []music.Playlist {
	out := make([]music.Playlist, 0, n)
	out = append(out, music.Playlist{
		ID:         "201001",
		Name:       "我喜欢",
		TrackCount: 42,
		Mine:       true,
		Fixed:      true,
	})
	for i := 1; i < n; i++ {
		out = append(out, music.Playlist{
			ID:         fmt.Sprintf("900%d", i),
			Name:       fmt.Sprintf("QQ 个人歌单 %d", i),
			TrackCount: 10 + i,
			Mine:       true,
		})
	}
	return out
}

func TestSidebarQQPlaylistsVisibleAndClickableWhenQQSignedIn(t *testing.T) {
	a := setupQQSignedInApp(t)
	a.qqPlaylists = sampleQQPlaylists(3)

	oldFetchPlaylist := fetchPlaylist
	fetchPlaylist = func(ref music.Ref) (*music.Playlist, error) {
		return &music.Playlist{ID: ref.ID, Name: "我喜欢"}, nil
	}
	defer func() { fetchPlaylist = oldFetchPlaylist }()

	if !a.sideAvailable("qq") {
		t.Fatal("expected sideAvailable(\"qq\") = true when QQ signed in and NetEase signed out")
	}

	tt := ui.NewTester(a.view, 1200, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	for _, want := range []string{"QQ 歌单", "我喜欢", "QQ 个人歌单 1", "QQ 个人歌单 2"} {
		if !tt.HasText(want) {
			t.Fatalf("expected sidebar to show %q when logged into QQ", want)
		}
	}

	if err := tt.Click("我喜欢"); err != nil {
		t.Fatalf("click 我喜欢 failed: %v", err)
	}
	tt.Frame()
	wantRoute := route{page: pagePlaylist, ref: music.Ref{Source: "qq", ID: "201001"}}
	if a.route != wantRoute {
		t.Fatalf("route after clicking 我喜欢 = %+v, want %+v", a.route, wantRoute)
	}
}

func TestSidebarQQPlaylistsControlledByHomeAndSidebarSettings(t *testing.T) {
	a := setupQQSignedInApp(t)
	a.qqPlaylists = sampleQQPlaylists(10) // 1 fixed + 9 custom = 10 > sidebarShown(8)

	tt := ui.NewTester(a.view, 1200, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	// 1. Settings -> 首页与侧栏 shows QQ 歌单 in sideManager and playlist controls even without NetEase library.
	a.settingsView.open = true
	a.settingsView.tab = settingsHome
	a.sideDrawer = true
	tt.Frame()
	if !tt.HasText("QQ 歌单") {
		t.Fatal("expected QQ 歌单 in settingsHome sideManager")
	}
	if !tt.HasText("列出全部歌单") || !tt.HasText("歌单按最近播放排序") {
		t.Fatal("expected 列出全部歌单 and 歌单按最近播放排序 rows visible in settingsHome when QQ is signed in")
	}
	a.settingsView.open = false
	a.sideDrawer = false

	// 2. SidebarAll == false truncates >8 QQ playlists to 8 with expand button; SidebarAll == true shows all.
	a.settings.SidebarAll = false
	tt.Frame()
	if !tt.HasText("QQ 个人歌单 7") || tt.HasText("QQ 个人歌单 8") {
		t.Fatal("expected SidebarAll=false to show first 8 QQ playlists and hide the 9th")
	}
	if !tt.HasText("向下展开 10 个") {
		t.Fatal("expected 向下展开 10 个 button when >8 QQ playlists")
	}
	a.settings.SidebarAll = true
	a.qqPlExpanded = nil
	tt.Frame()
	if !tt.HasText("QQ 个人歌单 9") {
		t.Fatal("expected SidebarAll=true to show all QQ playlists")
	}

	// 3. setSideFolded("qq", true) folds QQ 歌单 immediately and sideFold() restores it.
	a.setSideFolded("qq", true)
	tt.Frame()
	if !a.qqPlCollapsed || tt.HasText("我喜欢") {
		t.Fatal("expected setSideFolded(\"qq\", true) to collapse 我喜欢 in sidebar")
	}
	restarted := setupQQSignedInApp(t)
	restarted.settings = a.settings
	restarted.sideFold()
	if !restarted.qqPlCollapsed {
		t.Fatal("expected sideFold() to restore qqPlCollapsed=true")
	}
	a.setSideFolded("qq", false)
	tt.Frame()
	if !tt.HasText("我喜欢") {
		t.Fatal("expected unfolding QQ 歌单 to restore 我喜欢 in sidebar")
	}

	// 4. setSideShown("qq", false) hides QQ 歌单 and 我喜欢; true restores them.
	a.setSideShown("qq", false)
	tt.Frame()
	if tt.HasText("QQ 歌单") || tt.HasText("我喜欢") {
		t.Fatal("expected setSideShown(\"qq\", false) to hide QQ 歌单 and 我喜欢")
	}
	a.setSideShown("qq", true)
	tt.Frame()
	if !tt.HasText("QQ 歌单") || !tt.HasText("我喜欢") {
		t.Fatal("expected setSideShown(\"qq\", true) to restore QQ 歌单 and 我喜欢")
	}

	// 5. SidebarRecent keeps Fixed ("我喜欢") at index 0 while promoting recently played QQ playlist.
	a.resume.loaded = true
	a.resume.from = music.Ref{Source: "qq", ID: "9009"}
	a.settings.SidebarRecent = true
	ordered := a.recentPlaylists(a.qqPlaylists, func(pl *music.Playlist) music.Ref {
		return music.Ref{Source: "qq", ID: pl.ID}
	})
	if len(ordered) < 2 || !ordered[0].Fixed || ordered[0].ID != "201001" {
		t.Fatalf("expected Fixed 我喜欢 pinned first, got %+v", ordered[0])
	}
	if ordered[1].ID != "9009" {
		t.Fatalf("expected most recently played QQ playlist 9009 at index 1, got %q", ordered[1].ID)
	}
}

func TestSignOutQQClearsSidebarPlaylists(t *testing.T) {
	a := setupQQSignedInApp(t)
	a.qqPlaylists = sampleQQPlaylists(2)

	oldFetchQQ := fetchQQPlaylists
	fetchQQPlaylists = func(*app) ([]music.Playlist, error) {
		return nil, music.ErrSignIn
	}
	defer func() { fetchQQPlaylists = oldFetchQQ }()

	if !a.sideAvailable("qq") {
		t.Fatal("expected sideAvailable(\"qq\") true before sign out")
	}
	a.signOutQQ()
	if len(a.qqPlaylists) != 0 {
		t.Fatalf("expected qqPlaylists cleared on sign out, got %d", len(a.qqPlaylists))
	}
	if a.sideAvailable("qq") {
		t.Fatal("expected sideAvailable(\"qq\") false after signOutQQ")
	}
}

type stubQQPlaylistSource struct {
	music.Source
	pl  *music.Playlist
	err error
}

func (s *stubQQPlaylistSource) Playlist(context.Context, string) (*music.Playlist, error) {
	return s.pl, s.err
}

func TestSourcePlaylistFallsBackToNativeQQRef(t *testing.T) {
	oldNative := nativeQQRef
	defer func() { nativeQQRef = oldNative }()

	wantPl := &music.Playlist{
		ID:   "201001",
		Name: "我喜欢",
		Tracks: []music.Track{
			{ID: "tr1", Name: "晴天"},
		},
	}
	nativeQQRef = func() music.Source {
		return &stubQQPlaylistSource{pl: wantPl}
	}

	sources.Remove("qq")
	got, err := sourcePlaylist(music.Ref{Source: "qq", ID: "201001"})
	if err != nil {
		t.Fatalf("sourcePlaylist with nativeQQRef fallback failed: %v", err)
	}
	if got == nil || got.ID != "201001" || len(got.Tracks) != 1 || got.Tracks[0].Source != "qq" {
		t.Fatalf("unexpected fallback playlist result: %+v", got)
	}
}
