package app

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/music"
)

// A playlist's three dots hold its batch actions and share links.
func TestPlaylistDetailsMenu(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1", Name: "nya"}
	pl := new(fixtureList(music.Playlist{ID: "42", Name: "热歌榜", TrackCount: 2, Tracks: []music.Track{namedSong(1, "一"), namedSong(2, "二")}}))
	pl.OwnerID, pl.Owner = "99", "网易云音乐"
	a.playlists[neteaseRef(42)] = pl
	a.route = route{page: pagePlaylist, ref: neteaseRef(42)}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("歌单详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("批量操作") || !tt.HasText("分享") {
		t.Fatalf("details menu: %q", tt.Texts())
	}
	settle(tt)
	if err := chooseItem(tt, "批量操作"); err != nil {
		t.Fatal(err)
	}
	if !a.batch.on || a.batch.playlist != neteaseRef(42) {
		t.Fatalf("batch did not start: %+v", a.batch)
	}
	a.cancelBatch()
	settle(tt)
	// Beside the dots, with how many shared it.
	if err := chooseItem(tt, "分享"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("复制歌单链接") || !tt.HasText("在浏览器中打开") {
		t.Fatalf("share menu: %q", tt.Texts())
	}
}

// Batch selection happens in the playlist's own rows, starts with none
// chosen, and can choose all or none.
func TestPlaylistBatchInPage(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1"}
	pl := new(fixtureList(music.Playlist{ID: "42", Name: "热歌榜", TrackCount: 2, Tracks: []music.Track{namedSong(1, "一"), namedSong(2, "二")}}))
	pl.OwnerID, pl.Owner = "99", "网易云音乐"
	a.playlists[neteaseRef(42)] = pl
	a.route = route{page: pagePlaylist, ref: neteaseRef(42)}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("歌单详情"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := chooseItem(tt, "批量操作"); err != nil {
		t.Fatal(err)
	}
	if !a.batch.on || a.batchCount(pl) != 0 {
		t.Fatalf("batch on %v, chosen %d", a.batch.on, a.batchCount(pl))
	}
	if !tt.HasText("全选") || !tt.HasText("下载") {
		t.Fatalf("batch bar texts %q", tt.Texts())
	}
	if err := tt.Click("一"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.batch.selected[neteaseKey(1)] || a.batchCount(pl) != 1 {
		t.Fatalf("row selection: %+v", a.batch.selected)
	}
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.batchAll(pl) || a.batchCount(pl) != 2 {
		t.Fatalf("select all: chosen %d", a.batchCount(pl))
	}
	if err := tt.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.batchCount(pl) != 0 {
		t.Fatalf("clear all: chosen %d", a.batchCount(pl))
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.batch.on {
		t.Fatal("batch stayed on")
	}
}

// The batch removes just the chosen songs after confirmation, and can
// retry the same choice if NetEase refuses.
func TestPlaylistBatchRemove(t *testing.T) {
	a := editTestApp()
	a.settings.SidebarWidth = 280
	pl := a.playlists[neteaseRef(10)]
	pl.Tracks = append(pl.Tracks, namedSong(3, "留下的歌"))
	type call struct {
		pid int64
		ids []int64
	}
	calls := make(chan call, 2)
	replies := make(chan error, 2)
	posted := make(chan func(), 2)
	oldRemove, oldPost, oldFetch := removeFromPlaylist, postPlaylistRemoval, fetchPersonalPlaylists
	removeFromPlaylist = numEdit(func(pid int64, ids ...int64) error {
		calls <- call{pid, ids}
		return <-replies
	})
	postPlaylistRemoval = func(_ *app, fn func()) { posted <- fn }
	fetchPersonalPlaylists = numLists(func(int64) ([]music.Playlist, []music.Playlist, error) {
		return nil, nil, os.ErrNotExist
	})
	defer func() {
		close(replies)
		removeFromPlaylist, postPlaylistRemoval, fetchPersonalPlaylists = oldRemove, oldPost, oldFetch
	}()

	tt := ui.NewTester(a.view, 880, 800)
	tt.Frame()
	a.startBatch(accountRef(pl.ID))
	settle(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
	}
	click("一张相片")
	click("宝船")
	click("移除")
	if !a.deleting.open || a.deleting.busy || len(calls) != 0 || len(pl.Tracks) != 3 {
		t.Fatal("the first click must ask before removing anything")
	}
	for _, err := range []error{errors.New("refused"), nil} {
		click("确认移除")
		got := wait(t, calls, "the playlist removal")
		if got.pid != neteaseNum(pl.ID) || !slices.Equal(got.ids, []int64{1, 2}) {
			t.Fatalf("removed %+v, want songs 1 and 2 from playlist %s", got, pl.ID)
		}
		if !a.deleting.busy || !a.batch.on || len(pl.Tracks) != 3 {
			t.Fatal("the choice and songs must stay while NetEase answers")
		}
		replies <- err
		wait(t, posted, "the removal result")()
		if err != nil && (!a.batch.on || len(pl.Tracks) != 3 || a.toast != "移除失败，请稍后再试") {
			t.Fatalf("failed removal: batch %v, tracks %v, toast %q", a.batch.on, pl.Tracks, a.toast)
		}
		if err == nil && a.toast != "已从歌单移除 2 首" {
			t.Fatalf("success toast %q", a.toast)
		}
		tt.Frame()
	}
	if a.batch.on || len(pl.Tracks) != 1 || pl.Tracks[0].ID != "3" || len(calls) != 0 {
		t.Fatalf("after removal: batch %v, tracks %v, extra calls %d", a.batch.on, pl.Tracks, len(calls))
	}
	settle(tt)
	if tt.HasText("一张相片") || tt.HasText("宝船") || !tt.HasText("留下的歌") {
		t.Fatalf("after removal the page shows %q", tt.Texts())
	}
}

// A listener can choose songs in someone else's playlist but cannot remove them.
func TestPlaylistBatchRemoveUnavailable(t *testing.T) {
	a := editTestApp()
	pl := a.playlists[neteaseRef(10)]
	a.mine = nil
	pl.OwnerID = "99"
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	a.startBatch(accountRef(pl.ID))
	settle(tt)
	if err := tt.Click("一张相片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.batch.selected[neteaseKey(1)] || tt.HasText("移除") {
		t.Fatalf("another listener's playlist batch shows %q", tt.Texts())
	}
}

// A Shift-click chooses every song from the one last clicked to it, either
// way up the list, and takes the state of the first: from a song unchosen it
// unchooses them.
func TestPlaylistBatchShiftRange(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1"}
	names := []string{"一", "二", "三", "四", "五", "六"}
	pl := new(fixtureList(music.Playlist{ID: "42", Name: "热歌榜", TrackCount: len(names)}))
	for i, n := range names {
		pl.Tracks = append(pl.Tracks, namedSong(int64(i+1), n))
	}
	pl.OwnerID = "99"
	a.playlists[neteaseRef(42)] = pl
	a.route = route{page: pagePlaylist, ref: neteaseRef(42)}
	tt := ui.NewTester(a.view, 1200, 900)
	tt.Frame()
	a.startBatch(accountRef(pl.ID))
	settle(tt)
	click := func(mods ui.Modifiers, name string) {
		t.Helper()
		if err := tt.ClickWith(mods, name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	chosen := func() string {
		var s string
		for _, tr := range pl.Tracks {
			if a.batch.selected[tr.Key()] {
				s += tr.Name
			}
		}
		return s
	}
	click(0, "二")
	click(ui.Shift, "五")
	if got := chosen(); got != "二三四五" {
		t.Fatalf("shift down: chosen %q", got)
	}
	// The anchor stays: a second Shift-click above it chooses from it up.
	click(ui.Shift, "一")
	if got := chosen(); got != "一二三四五" {
		t.Fatalf("shift up: chosen %q", got)
	}
	// From a song unchosen, the range is unchosen.
	click(0, "三")
	click(ui.Shift, "四")
	if got := chosen(); got != "一二五" {
		t.Fatalf("shift unchoose: chosen %q", got)
	}
	// Without an anchor, Shift-click chooses the song alone.
	a.cancelBatch()
	a.startBatch(accountRef(pl.ID))
	settle(tt)
	click(ui.Shift, "六")
	if got := chosen(); got != "六" {
		t.Fatalf("shift without anchor: chosen %q", got)
	}
}

// Choosing songs in the playlist and then Download downloads just those.
func TestPlaylistBatchInlineDownload(t *testing.T) {
	a := testDownloadApp(t)
	a.profile = &music.Account{ID: "1"}
	pl := new(fixtureList(music.Playlist{ID: "42", Name: "热歌榜", TrackCount: 2, Tracks: []music.Track{namedSong(1, "一"), namedSong(2, "二")}}))
	pl.OwnerID = "99"
	a.playlists[neteaseRef(42)] = pl
	a.route = route{page: pagePlaylist, ref: neteaseRef(42)}
	old := fetchDownload
	fetchDownload = func(ctx context.Context, tr music.Track, level, dir string, _ download.Layout, progress download.Progress) (download.Item, error) {
		<-ctx.Done()
		return download.Item{}, ctx.Err()
	}
	defer func() { fetchDownload = old }()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("歌单详情"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := chooseItem(tt, "批量操作"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("一"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("下载"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	// 下载 asks first (#86): the choice stays until it is confirmed.
	if !a.dl.confirm.open || !a.batch.on {
		t.Fatalf("confirm %v, batch %v", a.dl.confirm.open, a.batch.on)
	}
	if err := tt.Click("下载 1 首"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.batch.on {
		t.Fatal("batch stayed on after download")
	}
	if a.dl.queue.running == nil || a.dl.queue.running.ID != "1" {
		t.Fatalf("job %+v", a.dl.queue.running)
	}
	a.cancelDownload()
}

// The batch's download dialog counts the chosen songs already on the disk
// and leaves them out; cancelling it keeps the choice (#86).
func TestBatchDownloadConfirmSkipsDownloaded(t *testing.T) {
	a := testDownloadApp(t)
	have := filepath.Join(t.TempDir(), "二.mp3")
	if err := os.WriteFile(have, []byte("ID3"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.dl.items = []download.Item{{Track: namedSong(2, "二"), Path: have}}
	gone := filepath.Join(t.TempDir(), "四.mp3") // deleted by hand: not downloaded any more
	a.dl.items = append(a.dl.items, download.Item{Track: namedSong(4, "四"), Path: gone})
	a.dl.queue.add(namedSong(3, "三"))
	a.batch = batchSelection{on: true, selected: map[music.TrackKey]bool{neteaseKey(1): true, neteaseKey(2): true, neteaseKey(3): true, neteaseKey(4): true, neteaseKey(5): true}}
	tracks := []music.Track{
		namedSong(1, "一"), namedSong(2, "二"), namedSong(3, "三"), namedSong(4, "四"),
		withRights(namedSong(5, "五"), 0, &fixturePrivilege{St: -200}),
	}
	a.confirmBatchDownload(a.chosenOf(tracks))
	d := a.dl.confirm
	if !d.open || d.chosen != 5 || d.have != 1 || d.pending != 1 || d.locked != 1 {
		t.Fatalf("confirm %+v", d)
	}
	if len(d.fresh) != 2 || d.fresh[0].ID != "1" || d.fresh[1].ID != "4" {
		t.Fatalf("fresh %+v", d.fresh)
	}
	if got := downloadConfirmNote(&d); !strings.Contains(got, "1 首已在下载队列") || !strings.Contains(got, "1 首暂时没有下载权限") {
		t.Fatalf("note %q", got)
	}
	a.dl.confirm.open = false
	if !a.batch.on || len(a.chosenOf(tracks)) != 5 {
		t.Fatal("cancelling the dialog dropped the choice")
	}
}

// A batch like sends one request per unliked song and fills their hearts:
// a downloaded one too, NetEase's song still (1.3.10); a file of the
// listener's own, which NetEase knows nothing of, not.
func TestPlaylistBatchLikes(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1"}
	a.liked = map[music.Ref]bool{neteaseRef(1): true}
	oldPause, oldLike := batchLikePause, likeSong
	batchLikePause = 0
	calls := make(chan int64, 4)
	likeSong = func(t music.Track, like bool) error { id := neteaseNum(t.ID); calls <- id; return nil }
	defer func() {
		batchLikePause, likeSong = oldPause, oldLike
	}()
	a.likeAll([]music.Track{fixtureSong(1), fixtureSong(2), fixtureSong(2), fixtureSong(3), fixtureTrack(4, music.Track{LocalPath: `C:\4.mp3`}), fixtureTrack(-5, music.Track{LocalPath: `C:\5.mp3`})})
	got := make([]int64, 0, 3)
	for len(got) < 3 {
		select {
		case id := <-calls:
			got = append(got, id)
		case <-time.After(time.Second):
			t.Fatalf("liked %v, want 2, 3 and 4", got)
		}
	}
	if got[0] != 2 || got[1] != 3 || got[2] != 4 {
		t.Fatalf("liked %v, want 2, 3 and 4", got)
	}
	select {
	case id := <-calls:
		t.Fatalf("liked %d too", id)
	case <-time.After(50 * time.Millisecond):
	}
	if !a.liked[neteaseRef(2)] || !a.liked[neteaseRef(3)] || !a.liked[neteaseRef(4)] || a.liked[neteaseRef(-5)] {
		t.Fatalf("liked map %v", a.liked)
	}
}

// The liked songs page has the details button, and its batch bar can unlike.
func TestLikedPlaylistBatch(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1"}
	pl := new(fixtureList(music.Playlist{ID: "99", Name: "我喜欢的音乐", TrackCount: 2, Tracks: []music.Track{namedSong(1, "一"), namedSong(2, "二")}, Fixed: true}))
	pl.OwnerID = "1"
	a.playlists[neteaseRef(99)] = pl
	a.liked = map[music.Ref]bool{neteaseRef(1): true, neteaseRef(2): true}
	a.route = route{page: pagePlaylist, ref: neteaseRef(99)}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("歌单详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	settle(tt)
	if err := chooseItem(tt, "批量操作"); err != nil {
		t.Fatal(err)
	}
	if !a.batch.on {
		t.Fatal("liked songs did not enter batch")
	}
	if !tt.HasText("取消喜欢") || tt.HasText("移除") {
		t.Fatalf("batch bar %q", tt.Texts())
	}
	a.cancelBatch()
}

// A batch unlike sends one request per liked song and clears their hearts.
func TestPlaylistBatchUnlike(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1"}
	a.liked = map[music.Ref]bool{neteaseRef(1): true, neteaseRef(2): true}
	oldPause, oldLike := batchLikePause, likeSong
	batchLikePause = 0
	calls := make(chan bool, 2)
	likeSong = func(_ music.Track, like bool) error { calls <- like; return nil }
	defer func() { batchLikePause, likeSong = oldPause, oldLike }()
	a.unlikeAll([]music.Track{fixtureSong(1), fixtureSong(2), fixtureSong(3)})
	for i := 0; i < 2; i++ {
		select {
		case like := <-calls:
			if like {
				t.Fatal("unlike sent a like")
			}
		case <-time.After(time.Second):
			t.Fatal("unlike did not run")
		}
	}
	if a.liked[neteaseRef(1)] || a.liked[neteaseRef(2)] || a.liked[neteaseRef(3)] {
		t.Fatalf("liked map %v", a.liked)
	}
}

// A batch download queues the playable songs it does not have yet.
func TestPlaylistBatchDownloads(t *testing.T) {
	a := testDownloadApp(t)
	a.settings.CrossSourceFallback = false
	started := make(chan string, 4)
	exited := make(chan string, 4)
	old := fetchDownload
	fetchDownload = func(ctx context.Context, tr music.Track, level, dir string, _ download.Layout, progress download.Progress) (download.Item, error) {
		started <- tr.ID
		defer func() { exited <- tr.ID }()
		<-ctx.Done()
		return download.Item{}, ctx.Err()
	}
	defer func() { fetchDownload = old }()
	a.downloadAll([]music.Track{
		namedSong(1, "一"),
		withRights(namedSong(2, "二"), 0, &fixturePrivilege{St: 0, Pl: 0}),
		namedSong(3, "三"),
	})
	if a.dl.queue.running == nil || a.dl.queue.running.ID != "1" {
		t.Fatalf("job %+v", a.dl.queue.running)
	}
	if len(a.dl.queue.waiting) != 1 || a.dl.queue.waiting[0].ID != "3" {
		t.Fatalf("queue %+v", a.dl.queue.waiting)
	}
	<-started
	a.cancelDownload() // stops track 1 and starts track 3
	<-started
	a.cancelDownload() // stops track 3
	for range 2 {
		select {
		case <-exited:
		case <-time.After(2 * time.Second):
			t.Fatal("cancelled download goroutine did not exit")
		}
	}
}

// With NM_FRAMES set, saves a playlist while its songs are being chosen.
func TestPlaylistBatchFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip("set NM_FRAMES to a directory to save frames")
	}
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &music.Account{ID: "1"}
	pl := new(fixtureList(music.Playlist{ID: "42", Name: "热歌榜", TrackCount: 3, Tracks: []music.Track{
		fixtureTrack(1, music.Track{Name: "Hong Kong", Artists: []music.Artist{{Name: "The Weeknd"}}, Album: music.Album{Name: "Hong Kong"}, Duration: 217000}),
		fixtureTrack(2, music.Track{Name: "我不难过", Artists: []music.Artist{{Name: "孙燕姿"}}, Album: music.Album{Name: "未完成"}, Duration: 320000}),
		fixtureTrack(3, music.Track{Name: "明知故犯", Artists: []music.Artist{{Name: "Max李玄"}}, Album: music.Album{Name: "失温"}, Duration: 166000}),
	}}))
	pl.OwnerID, pl.Owner = "99", "网易云音乐"
	a.playlists[neteaseRef(42)] = pl
	a.open(route{page: pagePlaylist, ref: neteaseRef(42)})
	a.startBatch(accountRef(pl.ID))
	a.batch.selected[neteaseKey(2)] = true
	for _, dark := range []bool{false, true} {
		for _, width := range []int{1180, 880} {
			tt := ui.NewTester(a.view, width, 780)
			tt.SetDark(dark)
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			appearance := "light"
			if dark {
				appearance = "dark"
			}
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("batch-%s-%d.png", appearance, width)))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				f.Close()
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

// A song downloaded again after its file was deleted by hand takes the
// place of its old record, and is listed once (#86).
func TestRedownloadReplacesRecord(t *testing.T) {
	a := testDownloadApp(t)
	dir := a.settings.DownloadFolder
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(dir, "八.mp3")
	if err := os.WriteFile(kept, []byte("ID3"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "七 (旧).mp3")
	a.dl.items = []download.Item{
		{Track: namedSong(7, "七"), Path: gone},
		{Track: namedSong(8, "八"), Path: kept},
	}
	again := filepath.Join(dir, "七.mp3")
	if err := os.WriteFile(again, []byte("ID3"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.finishDownload(download.Item{Track: namedSong(7, "七"), Path: again}, nil)
	n := 0
	for _, it := range a.dl.items {
		if it.Track.ID == "7" {
			n++
			if it.Path != again {
				t.Errorf("kept the record of the deleted file %s", it.Path)
			}
		}
	}
	if n != 1 || len(a.dl.items) != 2 {
		t.Fatalf("items %+v", a.dl.items)
	}
}

// A mixed selection can queue both copies but must not like just one.
func TestMixedSourceBatch(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	songs := []music.Track{{Source: "netease", ID: "42"}, {Source: "other", ID: "42"}}
	a.batch = batchSelection{on: true, selected: map[music.TrackKey]bool{songs[0].Key(): true, songs[1].Key(): true}}
	tt := ui.NewTester(func(c *ui.Context) { a.songsBar(c, songs, false, 1) }, 1200, 800)
	tt.Frame()
	if err := tt.Click("喜欢"); err == nil {
		t.Fatal("mixed selection offered a partial like")
	}
	if err := tt.Click("加入队列"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if q := a.pl.Queue(); len(q) != 2 || q[0].Ref() != songs[0].Ref() || q[1].Ref() != songs[1].Ref() {
		t.Fatalf("queue %+v", q)
	}
}

func TestQQPlaylistHeaderHasMoreMenu(t *testing.T) {
	t.Run("own QQ playlist", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		a.motion = motionOff
		ref := music.Ref{Source: "qq", ID: "201001"}
		pl := &music.Playlist{
			ID:         "201001",
			Name:       "鱼",
			Owner:      "QQ用户",
			URL:        "https://y.qq.com/n/ryqq/playlist/201001",
			TrackCount: 1,
			Tracks:     []music.Track{{Source: "qq", ID: "001", Name: "QQ歌"}},
		}
		a.qqPlaylists = []music.Playlist{*pl}
		a.playlists[ref] = pl
		a.route = route{page: pagePlaylist, ref: ref}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.Click("更多"); err != nil {
			t.Fatalf("missing 更多 button on own QQ playlist: %v", err)
		}
		tt.Frame()
		for _, want := range []string{"批量操作", "重命名…", "更换封面…", "分享", "删除歌单…"} {
			if !tt.HasText(want) {
				t.Fatalf("own QQ playlist menu missing %q: %q", want, tt.Texts())
			}
		}
		settle(tt)
		if err := chooseItem(tt, "批量操作"); err != nil {
			t.Fatal(err)
		}
		if !a.batch.on || a.batch.playlist != ref {
			t.Fatalf("batch did not start for QQ playlist: %+v", a.batch)
		}
	})

	t.Run("own liked QQ playlist omits rename and delete", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		a.motion = motionOff
		ref := music.Ref{Source: "qq", ID: "201000"}
		pl := &music.Playlist{
			ID:         "201000",
			Name:       "我喜欢",
			Owner:      "QQ用户",
			URL:        "https://y.qq.com/n/ryqq/playlist/201000",
			Fixed:      true,
			TrackCount: 1,
			Tracks:     []music.Track{{Source: "qq", ID: "001", Name: "QQ歌"}},
		}
		a.qqPlaylists = []music.Playlist{*pl}
		a.playlists[ref] = pl
		a.route = route{page: pagePlaylist, ref: ref}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.Click("更多"); err != nil {
			t.Fatalf("missing 更多 button on liked QQ playlist: %v", err)
		}
		tt.Frame()
		for _, want := range []string{"批量操作", "更换封面…", "分享"} {
			if !tt.HasText(want) {
				t.Fatalf("liked QQ playlist menu missing %q: %q", want, tt.Texts())
			}
		}
		for _, forbid := range []string{"重命名…", "删除歌单…"} {
			if tt.HasText(forbid) {
				t.Fatalf("liked QQ playlist should not show %q: %q", forbid, tt.Texts())
			}
		}
	})

	t.Run("own QQ playlist rename and delete actions", func(t *testing.T) {
		type renameCall struct {
			ref  music.Ref
			name string
		}
		renamed := make(chan renameCall, 1)
		deleted := make(chan music.Ref, 1)
		oldRename, oldDelete := renamePlaylist, deletePlaylist
		defer func() {
			renamePlaylist = oldRename
			deletePlaylist = oldDelete
		}()
		renamePlaylist = func(ref music.Ref, name string) error {
			renamed <- renameCall{ref, name}
			return nil
		}
		deletePlaylist = func(ref music.Ref) error {
			deleted <- ref
			return nil
		}

		a := editTestApp()
		a.homeLoading = true
		ref := music.Ref{Source: "qq", ID: "201001"}
		pl := &music.Playlist{
			ID:         "201001",
			Name:       "鱼",
			Owner:      "QQ用户",
			URL:        "https://y.qq.com/n/ryqq/playlist/201001",
			TrackCount: 1,
			Tracks:     []music.Track{{Source: "qq", ID: "001", Name: "QQ歌"}},
		}
		a.qqPlaylists = []music.Playlist{*pl}
		a.playlists[ref] = pl
		a.route = route{page: pageCharts}
		a.open(route{page: pagePlaylist, ref: ref})
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()

		if err := tt.Click("更多"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if err := chooseItem(tt, "重命名…"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("新歌单")
		if err := tt.Click("保存"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := <-renamed; got != (renameCall{ref, "新歌单"}) {
			t.Fatalf("renamed %+v, want %+v", got, renameCall{ref, "新歌单"})
		}
		if a.qqPlaylists[0].Name != "新歌单" {
			t.Fatalf("qqPlaylists name=%q, want 新歌单", a.qqPlaylists[0].Name)
		}
		settle(tt)

		if err := tt.Click("更多"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if err := chooseItem(tt, "删除歌单…"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if err := tt.Click("删除"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := <-deleted; got != ref {
			t.Fatalf("deleted %+v, want %+v", got, ref)
		}
		if len(a.qqPlaylists) != 0 {
			t.Fatalf("expected QQ playlist removed, got %+v", a.qqPlaylists)
		}
		if a.route.page != pageCharts {
			t.Fatalf("expected return to charts after delete, got %+v", a.route)
		}
	})

	t.Run("own QQ playlist rename and delete rollback on error", func(t *testing.T) {
		oldRename, oldDelete := renamePlaylist, deletePlaylist
		defer func() {
			renamePlaylist = oldRename
			deletePlaylist = oldDelete
		}()
		renamePlaylist = func(music.Ref, string) error { return errors.New("boom") }
		deletePlaylist = func(music.Ref) error { return errors.New("boom") }

		drainPosts := func(a *app) {
			t.Helper()
			for range 50 {
				postMu.Lock()
				pending := a.pendingPost
				a.pendingPost = nil
				postMu.Unlock()
				if len(pending) > 0 {
					for _, fn := range pending {
						fn()
					}
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("timed out waiting for posted callback")
		}

		a := editTestApp()
		a.homeLoading = true
		a.booting = true
		ref := music.Ref{Source: "qq", ID: "201002"}
		pl := &music.Playlist{ID: "201002", Name: "原名", URL: "https://y.qq.com/n/ryqq/playlist/201002"}
		a.qqPlaylists = []music.Playlist{*pl}
		a.playlists[ref] = pl
		a.startRenameRef(ref, pl)
		a.naming.name = "改名失败"
		a.submitName()
		drainPosts(a)
		if a.qqPlaylists[0].Name != "原名" || a.playlists[ref].Name != "原名" {
			t.Fatalf("rename rollback failed: list=%q cache=%q toast=%q", a.qqPlaylists[0].Name, a.playlists[ref].Name, a.toast)
		}

		a.toast = ""
		a.confirmDeleteRef(ref, pl)
		a.deleteChosen()
		drainPosts(a)
		if len(a.qqPlaylists) != 1 || a.qqPlaylists[0].ID != "201002" {
			t.Fatalf("delete rollback failed: %+v toast=%q", a.qqPlaylists, a.toast)
		}

		// Logging out or switching QQ accounts while delete is in flight must not
		// resurrect the old account's playlist on error.
		a.toast = ""
		a.confirmDeleteRef(ref, pl)
		a.deleteChosen()
		a.qqGen++
		drainPosts(a)
		if len(a.qqPlaylists) != 0 || a.toast != "" {
			t.Fatalf("stale QQ delete rollback leaked across account switch: %+v toast=%q", a.qqPlaylists, a.toast)
		}
	})

	t.Run("QQ sidebar context menu matches own vs liked", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		a.motion = motionOff
		a.qqPlaylists = []music.Playlist{
			{ID: "201000", Name: "QQ我喜欢", URL: "https://y.qq.com/n/ryqq/playlist/201000", Fixed: true},
			{ID: "201001", Name: "QQ自建", URL: "https://y.qq.com/n/ryqq/playlist/201001"},
		}
		a.route = route{page: pageHome}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.RightClick("QQ自建"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		for _, want := range []string{"重命名…", "更换封面…", "分享", "删除歌单…"} {
			if !tt.HasText(want) {
				t.Fatalf("sidebar own QQ menu missing %q: %q", want, tt.Texts())
			}
		}
		a.menu.open = false
		settle(tt)
		if err := tt.RightClick("QQ我喜欢"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if !tt.HasText("更换封面…") {
			t.Fatalf("sidebar liked QQ menu missing 更换封面…: %q", tt.Texts())
		}
		for _, forbid := range []string{"重命名…", "删除歌单…"} {
			if tt.HasText(forbid) {
				t.Fatalf("sidebar liked QQ menu should not show %q: %q", forbid, tt.Texts())
			}
		}
	})

	t.Run("other QQ playlist with URL", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		a.motion = motionOff
		ref := music.Ref{Source: "qq", ID: "888888"}
		pl := &music.Playlist{
			ID:         "888888",
			Name:       "QQ 推荐歌单",
			Owner:      "QQ音乐",
			URL:        "https://y.qq.com/n/ryqq/playlist/888888",
			TrackCount: 1,
			Tracks:     []music.Track{{Source: "qq", ID: "002", Name: "推荐歌"}},
		}
		a.playlists[ref] = pl
		a.route = route{page: pagePlaylist, ref: ref}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.Click("歌单详情"); err != nil {
			t.Fatalf("missing 歌单详情 button on external QQ playlist: %v", err)
		}
		tt.Frame()
		if !tt.HasText("批量操作") || !tt.HasText("分享") {
			t.Fatalf("external QQ playlist menu: %q", tt.Texts())
		}
		if tt.HasText("更换封面…") {
			t.Fatalf("non-own QQ playlist should not offer 更换封面…: %q", tt.Texts())
		}
	})

	t.Run("QQ playlist without URL omits share", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		a.motion = motionOff
		ref := music.Ref{Source: "qq", ID: "999999"}
		pl := &music.Playlist{
			ID:         "999999",
			Name:       "无链接歌单",
			TrackCount: 1,
			Tracks:     []music.Track{{Source: "qq", ID: "003", Name: "歌"}},
		}
		a.playlists[ref] = pl
		a.route = route{page: pagePlaylist, ref: ref}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.Click("歌单详情"); err != nil {
			t.Fatalf("missing 歌单详情 button: %v", err)
		}
		tt.Frame()
		if !tt.HasText("批量操作") {
			t.Fatalf("expected 批量操作 in menu: %q", tt.Texts())
		}
		if tt.HasText("分享") {
			t.Fatalf("expected 分享 omitted when URL is empty: %q", tt.Texts())
		}
	})

	t.Run("QQ song actions use QQ ref and allow remove on own playlist", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		ownRef := music.Ref{Source: "qq", ID: "201001"}
		otherRef := music.Ref{Source: "qq", ID: "201002"}
		likedRef := music.Ref{Source: "qq", ID: "201000"}
		song := &music.Track{Source: "qq", ID: "001", Name: "QQ歌"}
		a.qqPlaylists = []music.Playlist{
			{ID: "201000", Name: "我喜欢", Fixed: true},
			{ID: "201001", Name: "当前QQ歌单"},
			{ID: "201002", Name: "另一个QQ歌单"},
		}
		acts := a.playlistActions(song, ownRef)
		var addTo *menuAction
		hasRemove := false
		for i := range acts {
			switch acts[i].label {
			case "添加到歌单":
				addTo = &acts[i]
			case "从歌单中移除":
				hasRemove = true
			}
		}
		if !hasRemove {
			t.Fatalf("expected 从歌单中移除 for track in own QQ playlist, got %+v", acts)
		}
		if addTo == nil {
			t.Fatal("missing 添加到歌单 action")
		}
		var sawOther, sawOwn bool
		var otherKey any
		for _, g := range addTo.sub {
			for _, it := range g {
				if it.label == "当前QQ歌单" {
					sawOwn = true
				}
				if it.label == "另一个QQ歌单" {
					sawOther = true
					otherKey = it.key
				}
			}
		}
		if sawOwn {
			t.Fatal("current QQ playlist must be excluded from 添加到歌单")
		}
		if !sawOther {
			t.Fatal("other QQ playlist missing from 添加到歌单")
		}
		if want := menuPlaylist(otherRef); otherKey != want {
			t.Fatalf("QQ playlist menu key = %q, want %q", otherKey, want)
		}

		likedActs := a.playlistActions(song, likedRef)
		for _, it := range likedActs {
			if it.label == "从歌单中移除" {
				t.Fatal("liked (fixed) QQ playlist must not offer 从歌单中移除")
			}
		}
	})

	t.Run("own QQ playlist batch remove calls source and updates list", func(t *testing.T) {
		type removeCall struct {
			ref   music.Ref
			songs []music.Track
		}
		calls := make(chan removeCall, 1)
		posted := make(chan func(), 2)
		oldRemove, oldPost := removeFromPlaylist, postPlaylistRemoval
		defer func() {
			removeFromPlaylist, postPlaylistRemoval = oldRemove, oldPost
		}()
		removeFromPlaylist = func(ref music.Ref, songs []music.Track) error {
			calls <- removeCall{ref, songs}
			return nil
		}
		postPlaylistRemoval = func(_ *app, fn func()) { posted <- fn }

		a := newTestApp()
		a.settings = defaultSettings()
		a.motion = motionOff
		ref := music.Ref{Source: "qq", ID: "201001"}
		tr1 := music.Track{Source: "qq", ID: "001", Name: "歌一"}
		tr2 := music.Track{Source: "qq", ID: "002", Name: "歌二"}
		pl := &music.Playlist{
			ID:         "201001",
			Name:       "鱼",
			URL:        "https://y.qq.com/n/ryqq/playlist/201001",
			TrackCount: 2,
			Tracks:     []music.Track{tr1, tr2},
		}
		a.qqPlaylists = []music.Playlist{*pl}
		a.playlists[ref] = pl
		a.route = route{page: pagePlaylist, ref: ref}
		a.batch = batchSelection{on: true, playlist: ref, selected: map[music.TrackKey]bool{tr1.Key(): true}}

		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.Click("移除"); err != nil {
			t.Fatalf("missing 移除 button in own QQ playlist batch bar: %v", err)
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if err := tt.Click("确认移除"); err != nil {
			t.Fatalf("missing 确认移除 button: %v", err)
		}
		got := <-calls
		if got.ref != ref || len(got.songs) != 1 || got.songs[0].ID != "001" {
			t.Fatalf("unexpected remove call: %+v", got)
		}
		fn := <-posted
		fn()
		if len(a.playlists[ref].Tracks) != 1 || a.playlists[ref].Tracks[0].ID != "002" {
			t.Fatalf("unexpected remaining tracks after removal: %+v", a.playlists[ref].Tracks)
		}
	})

	t.Run("QQ sidebar context menu falls back to URL when cache lacks it", func(t *testing.T) {
		a := newTestApp()
		a.settings = defaultSettings()
		a.motion = motionOff
		a.qqPlaylists = []music.Playlist{
			{ID: "201099", Name: "旧缓存歌单"},
		}
		a.route = route{page: pageHome}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		if err := tt.RightClick("旧缓存歌单"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("分享") {
			t.Fatalf("expected fallback 分享 item for numeric QQ playlist ID with empty cached URL: %q", tt.Texts())
		}
	})
}
