package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
)

func testDownloadApp(t *testing.T) *app {
	t.Helper()
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.DownloadFolder = filepath.Join(t.TempDir(), "Downloads")
	a.dl.index = filepath.Join(t.TempDir(), "downloads.json")
	a.dl.loaded = true
	return a
}

// A song downloaded from NetEase plays from the file, though the account
// could no longer stream it.
func TestDownloadedTracksPlayLocally(t *testing.T) {
	a := newTestApp()
	tr := withRights(fixtureTrack(7, music.Track{Name: "下载测试", Artists: []music.Artist{{Name: "测试歌手"}}}), 1, &fixturePrivilege{St: 0, Pl: 0})
	a.dl.items = []download.Item{{Track: tr, Path: filepath.Join("C:", "Music", "下载测试.mp3")}}
	tracks := a.downloadTracks()
	if len(tracks) != 1 {
		t.Fatalf("tracks %+v", tracks)
	}
	if tracks[0].Unavailable || tracks[0].LocalPath == "" || tracks[0].Ref() != neteaseRef(7) {
		t.Fatalf("track %+v", tracks[0])
	}
}

// A song without the right to play it all is not downloaded.
func TestDownloadWithoutPermission(t *testing.T) {
	a := testDownloadApp(t)
	a.startDownload(withRights(namedSong(8, "会员歌曲"), 0, &fixturePrivilege{St: 0, Pl: 0}))
	if a.dl.queue.running != nil || len(a.dl.queue.waiting) != 0 {
		t.Fatal("queued a song without permission")
	}
	if a.toast != "这首歌暂时没有下载权限" {
		t.Errorf("toast %q", a.toast)
	}
}

// The download in a song's right-click menu starts, and the same song is not
// queued twice.
func TestDownloadFromSongMenu(t *testing.T) {
	a := testDownloadApp(t)
	old := fetchDownload
	fetchDownload = func(ctx context.Context, tr music.Track, level, dir string, _ download.Layout, progress download.Progress) (download.Item, error) {
		<-ctx.Done()
		return download.Item{}, ctx.Err()
	}
	defer func() { fetchDownload = old }()

	a.playlists[neteaseRef(42)] = new(fixtureList(music.Playlist{ID: "42", Name: "测试歌单", Tracks: []music.Track{fixtureTrack(2, music.Track{Name: "宝船", Artists: []music.Artist{{Name: "DOUDOU"}}, Duration: 200000})}}))
	a.route = route{page: pagePlaylist, ref: neteaseRef(42)}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseItem(tt, "下载到本机"); err != nil {
		t.Fatal(err)
	}
	if a.dl.queue.running == nil || a.dl.queue.running.ID != "2" {
		t.Fatalf("job %+v, toast %q, queue %+v, downloads %+v", a.dl.queue.running, a.toast, a.dl.queue.waiting, a.dl.items)
	}
	a.startDownload(namedSong(2, "宝船"))
	if a.toast != "这首歌正在下载" {
		t.Errorf("toast %q", a.toast)
	}
	a.cancelDownload()
}

// A click on a downloaded song plays its file, and the page shows the songs
// saved even when NetEase would no longer say they are playable.
func TestDownloadedSongPlays(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "player", "testdata", "seek.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	a := testDownloadApp(t)
	a.dl.items = []download.Item{{
		Track: withRights(fixtureTrack(9, music.Track{Name: "下载测试", Duration: 1000, Artists: []music.Artist{{Name: "测试歌手"}}}), 1, &fixturePrivilege{St: 0, Pl: 0}),
		Path:  path,
		At:    time.Now(),
	}}
	a.open(route{page: pageDownloads})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("下载测试"); err != nil {
		t.Fatal(err)
	}
	cur := a.pl.Current()
	if cur == nil || cur.LocalPath != path {
		t.Fatalf("playing %+v", cur)
	}
}

// Reading the downloads folder again picks up a file put there by hand, and
// keeps its details in the index.
func TestDownloadsScanFindsFile(t *testing.T) {
	a := testDownloadApp(t)
	src, err := filepath.Abs(filepath.Join("..", "player", "testdata", "seek.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(a.settings.DownloadFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.settings.DownloadFolder, "手动 - 测试.mp3")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	a.dl.artDir = t.TempDir()
	a.dl.loaded = false
	a.loadDownloads(true)
	if len(a.dl.items) != 1 || a.dl.items[0].Path != path {
		t.Fatalf("downloads %+v", a.dl.items)
	}
	if _, err := os.Stat(a.dl.index); err != nil {
		t.Errorf("index: %v", err)
	}
}

// Switching folders shows the songs of the new folder, not those indexed
// under the old one.
func TestDownloadFolderSwitchReadsOnlyNewFolder(t *testing.T) {
	a := testDownloadApp(t)
	src, err := filepath.Abs(filepath.Join("..", "player", "testdata", "seek.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dirA, dirB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, dir := range []string{dirA, dirB} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pathA, pathB := filepath.Join(dirA, "歌手甲 - 第一首.mp3"), filepath.Join(dirB, "歌手乙 - 第二首.mp3")
	if err := os.WriteFile(pathA, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, b, 0o644); err != nil {
		t.Fatal(err)
	}
	a.setDownloadFolder(dirA)
	if len(a.dl.items) != 1 || a.dl.items[0].Path != pathA {
		t.Fatalf("first folder: %+v", a.dl.items)
	}
	a.setDownloadFolder(dirB)
	if len(a.dl.items) != 1 || a.dl.items[0].Path != pathB {
		t.Fatalf("second folder: %+v", a.dl.items)
	}
	a.loadDownloads(true)
	if len(a.dl.items) != 1 || a.dl.items[0].Path != pathB {
		t.Fatalf("after rescan: %+v", a.dl.items)
	}
}

// The download folder is the listener's to choose, typed with quotes as
// Explorer copies it, and going back to empty returns to Cloudy Downloads.
func TestDownloadFolderSet(t *testing.T) {
	a := testDownloadApp(t)
	dir := filepath.Join(t.TempDir(), "downloads")
	a.setDownloadFolder(`"` + dir + `"`)
	if a.settings.DownloadFolder != dir || a.downloadFolder() != dir {
		t.Fatalf("folder %q, setting %q", a.downloadFolder(), a.settings.DownloadFolder)
	}
	if a.dl.pathDraft != dir {
		t.Errorf("the input still shows %q", a.dl.pathDraft)
	}
	// A whole disk is not a folder to fill with songs.
	a.setDownloadFolder(filepath.VolumeName(dir) + string(filepath.Separator))
	if a.settings.DownloadFolder != dir || a.dl.pathDraft != dir {
		t.Errorf("a volume root was taken: %q, input %q", a.settings.DownloadFolder, a.dl.pathDraft)
	}
	a.setDownloadFolder("")
	if a.settings.DownloadFolder != "" || a.downloadFolder() != a.defaultDownloadFolder() {
		t.Errorf("cleared to %q, setting %q", a.downloadFolder(), a.settings.DownloadFolder)
	}
}

// A song already on disk offers to delete its file, not to download it again.
func TestDownloadedSongMenu(t *testing.T) {
	a := testDownloadApp(t)
	if err := os.MkdirAll(a.settings.DownloadFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.settings.DownloadFolder, "已经下载.mp3")
	if err := os.WriteFile(path, []byte("ID3"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := namedSong(7, "已经下载")
	a.dl.items = []download.Item{{Track: tr, Path: path}}
	check := func(groups [][]menuAction) (download, remove bool) {
		for _, group := range groups {
			for _, act := range group {
				download = download || act.label == "下载到本机"
				remove = remove || act.label == "从本地删除"
			}
		}
		return
	}
	if download, remove := check(a.songActions(&tr, music.Ref{})); download || !remove {
		t.Fatalf("online menu: download %v, delete %v", download, remove)
	}
	local := tr
	local.LocalPath = path
	if download, remove := check(a.downloadedSongActions(&local)); download || !remove {
		t.Fatalf("local menu: download %v, delete %v", download, remove)
	}
}

// Deleting a downloaded song removes its file and its index entry.
func TestDeleteDownload(t *testing.T) {
	a := testDownloadApp(t)
	if err := os.MkdirAll(a.settings.DownloadFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.settings.DownloadFolder, "要删除.mp3")
	if err := os.WriteFile(path, []byte("ID3"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := namedSong(8, "要删除")
	a.dl.items = []download.Item{{Track: tr, Path: path}}
	a.confirmDeleteDownload(tr)
	if !a.dl.deletion.open {
		t.Fatal("no delete confirmation")
	}
	a.deleteDownload()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file still there: %v", err)
	}
	if len(a.dl.items) != 0 {
		t.Fatalf("downloads %+v", a.dl.items)
	}
}

// Downloaded songs can be chosen in the page and deleted together.
func TestDownloadsBatchDelete(t *testing.T) {
	a := testDownloadApp(t)
	if err := os.MkdirAll(a.settings.DownloadFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i, name := range []string{"一", "二"} {
		path := filepath.Join(a.settings.DownloadFolder, name+".mp3")
		if err := os.WriteFile(path, []byte("ID3"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
		a.dl.items = append(a.dl.items, download.Item{Track: namedSong(int64(i+1), name), Path: path})
	}
	a.open(route{page: pageDownloads})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := chooseItem(tt, "更多", "批量删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.batch.on || !a.batch.downloads {
		t.Fatalf("batch %+v", a.batch)
	}
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.downloadBatchCount() != 2 {
		t.Fatalf("chosen %d", a.downloadBatchCount())
	}
	if err := tt.Click("删除选中"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.dl.deletion.open {
		t.Fatal("no delete confirmation")
	}
	settle(tt)
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s still there: %v", path, err)
		}
	}
	if len(a.dl.items) != 0 || a.batch.on {
		t.Fatalf("downloads %+v, batch %+v", a.dl.items, a.batch)
	}
}

func TestQQTrackDownloadMenuInPlayerBarAndNowPlaying(t *testing.T) {
	oldNative := nativeQQRef
	nat := qq.New("").AsMusicSource()
	if nat.Ext() == nil || nat.Ext().Download == nil {
		t.Fatal("expected qq.RefSource.Ext().Download to be non-nil")
	}
	nativeQQRef = func() music.Source { return nat }
	defer func() { nativeQQRef = oldNative }()

	a := testDownloadApp(t)
	tr := music.Track{
		Source:   "qq",
		ID:       "0039MnYb0qxYhV",
		Name:     "晴天",
		Duration: 269000,
		Artists:  []music.Artist{{Name: "周杰伦"}},
		Album:    music.Album{Name: "叶惠美"},
	}
	a.pl.Cue([]music.Track{tr})

	foundInActions := false
	for _, grp := range a.songActionsNext(&tr, music.Ref{}, false) {
		for _, act := range grp {
			if act.label == "下载到本机" {
				foundInActions = true
			}
		}
	}
	if !foundInActions {
		t.Fatal("expected 下载到本机 in QQ songActionsNext (used by bar & now-playing menus)")
	}

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("歌曲详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("下载到本机") {
		t.Fatalf("expected 下载到本机 in player bar details menu, got %v", tt.Texts())
	}
}

func TestDownloadedFileIgnoresDeletedPath(t *testing.T) {
	a := testDownloadApp(t)
	tr := music.Track{Source: "qq", ID: "0039MnYb0qxYhV", Name: "晴天"}
	ref := tr.Ref()
	path := filepath.Join(t.TempDir(), "周杰伦 - 晴天.mp3")
	if err := os.WriteFile(path, []byte("ID3"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.dl.files.Store(map[music.Ref]string{ref: path})
	if got := a.localFileFor(tr); got != path {
		t.Fatalf("expected existing file %q, got %q", path, got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := a.localFileFor(tr); got != "" {
		t.Fatalf("expected empty path after deletion, got %q", got)
	}
}

type dlQualityStub struct {
	music.Unsupported
	id        string
	streamURL string
	streamTyp string
	streamQ   string
	tracks    []music.Track
}

func (s *dlQualityStub) Info() music.Info { return music.Info{ID: s.id, Name: s.id} }
func (s *dlQualityStub) Can(what string) bool {
	return what == "stream" || (what == "search" && len(s.tracks) > 0)
}
func (s *dlQualityStub) Ext() *music.Ext { return &music.Ext{} }
func (s *dlQualityStub) Search(context.Context, string, music.SearchKind, int, int) (*music.SearchResult, error) {
	return &music.SearchResult{Tracks: s.tracks}, nil
}
func (s *dlQualityStub) Stream(context.Context, string, string) (*music.Stream, error) {
	return &music.Stream{URL: s.streamURL, Type: s.streamTyp, Quality: s.streamQ}, nil
}

func TestPreferBestDownloadSelectsHigherQualityStream(t *testing.T) {
	withSources(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".flac") {
			_, _ = w.Write([]byte("fLaC0123456789abcdef"))
			return
		}
		_, _ = w.Write([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"))
	}))
	defer srv.Close()

	tr := music.Track{
		Source:   "qq",
		ID:       "0039MnYb0qxYhV",
		Name:     "晴天",
		Artists:  []music.Artist{{Name: "周杰伦"}},
		Duration: 269000,
	}
	sources.Set(&dlQualityStub{
		id:        "qq",
		streamURL: srv.URL + "/low.mp3",
		streamTyp: "mp3",
		streamQ:   "exhigh",
	})
	sources.Set(&dlQualityStub{
		id:        "alt-hifi",
		streamURL: srv.URL + "/high.flac",
		streamTyp: "flac",
		streamQ:   "lossless",
		tracks:    []music.Track{{Source: "alt-hifi", ID: "alt-1", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269000}},
	})

	a := testDownloadApp(t)
	a.settings.DownloadQuality = "hires"
	a.settings.CrossSourceFallback = true
	a.settings.LXQualityBestMatch = true
	if !a.preferBestDownload(tr) {
		t.Fatal("expected preferBestDownload to be true for QQ with CrossSourceFallback + LXQualityBestMatch")
	}

	item, err := a.fetchDownloadFallback(context.Background(), tr, "hires", a.settings.DownloadFolder, download.Layout{}, nil)
	if err != nil {
		t.Fatalf("fetchDownloadFallback failed: %v", err)
	}
	if !strings.HasSuffix(strings.ToLower(item.Path), ".flac") {
		t.Fatalf("expected lossless .flac download, got %q", item.Path)
	}
	if normalizeQualityTier(item.Level) != "lossless" {
		t.Fatalf("expected lossless level, got %q", item.Level)
	}
	if got := downloadLevelLabel(item.Level); got != "无损" {
		t.Fatalf("expected label 无损, got %q", got)
	}

	a.settings.DownloadQuality = downloadQualityBest
	a.settings.LXQualityBestMatch = false
	if a.downloadLevelFor(tr) != "jymaster" || a.downloadLevel() != "jymaster" {
		t.Fatalf("expected best download quality to resolve to jymaster, got %q / %q", a.downloadLevelFor(tr), a.downloadLevel())
	}
	if !a.preferBestDownload(tr) {
		t.Fatal("expected preferBestDownload to be true when DownloadQuality is best and CrossSourceFallback is enabled")
	}
	if optionNeeds("可用最高音质") != "" {
		t.Fatalf("expected no VIP tag for 可用最高音质, got %q", optionNeeds("可用最高音质"))
	}
}

func TestDownloadMenuListsAvailableQualityTiersAndPinsSource(t *testing.T) {
	withSources(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".flac") {
			_, _ = w.Write([]byte("fLaC0123456789abcdef"))
			return
		}
		_, _ = w.Write([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"))
	}))
	defer srv.Close()

	sources.Set(&dlQualityStub{id: "qq", streamURL: srv.URL + "/a.flac", streamTyp: "flac", streamQ: "lossless"})
	sources.Set(&dlQualityStub{id: "src-a", streamURL: srv.URL + "/a.flac", streamTyp: "flac", streamQ: "lossless"})
	sources.Set(&dlQualityStub{id: "src-b", streamURL: srv.URL + "/b.mp3", streamTyp: "mp3", streamQ: "exhigh"})

	a := testDownloadApp(t)
	a.settings.LXQualityBestMatch = true
	a.settings.DownloadName = "{title} · {artist} · {quality}"
	tr := music.Track{Source: "qq", ID: "0039MnYb0qxYhV", Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Duration: 269000}

	m := a.ensureMediaBridge()
	m.mu.Lock()
	m.probes = map[music.Ref]*trackQualityProbe{
		tr.Ref(): {
			done:      true,
			checkedAt: time.Now(),
			options: []sourceQualityOption{
				{SourceID: "src-a", SourceName: "源A", TrackID: "a1", Level: "lossless", RawLevel: "lossless", Format: "flac", Verified: true},
				{SourceID: "src-b", SourceName: "源B", TrackID: "b1", Level: "exhigh", RawLevel: "exhigh", Format: "mp3", Verified: true},
			},
		},
	}
	m.mu.Unlock()

	act, ok := a.downloadMenuAction(&tr)
	if !ok || len(act.sub) == 0 || len(act.sub[0]) != 2 {
		t.Fatalf("expected download submenu with 2 available tiers, got ok=%v sub=%+v", ok, act.sub)
	}
	if act.sub[0][0].label != "FLAC 无损" || act.sub[0][0].note != "源A" {
		t.Fatalf("unexpected first download tier option: %+v", act.sub[0][0])
	}
	opt := sourceQualityOption{SourceID: "src-b", SourceName: "源B", TrackID: "b1", Level: "exhigh", RawLevel: "exhigh", Format: "mp3"}
	item, err := a.fetchDownloadPinned(context.Background(), tr, opt, a.settings.DownloadFolder, a.downloadLayout(), nil)
	if err != nil {
		t.Fatalf("fetchDownloadPinned failed: %v", err)
	}
	wantSuffix := "晴天 · 周杰伦 · 320k.mp3"
	if !strings.HasSuffix(item.Path, wantSuffix) {
		t.Fatalf("expected pinned download named %q, got %q", wantSuffix, item.Path)
	}
}
