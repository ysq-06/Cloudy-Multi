package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

type qqSocialFixture struct{ music.Provider }

func (qqSocialFixture) Name() music.Source { return "qq" }

func (qqSocialFixture) Search(context.Context, string, music.Kind, int) ([]music.Track, error) {
	return []music.Track{{Source: "qq", ID: "00fixtureQQ123", Name: "QQ 夹具"}}, nil
}

func registerQQSocialTrack(t *testing.T) netease.Track {
	t.Helper()
	old := multiBridge
	multiBridge = multi.New(qqSocialFixture{})
	t.Cleanup(func() { multiBridge = old })
	res, err := multiBridge.SearchPage("fixture", netease.SearchSongs, 1, 0)
	if err != nil || len(res.Songs) != 1 || !multiBridge.IsQQTrack(res.Songs[0].ID) {
		t.Fatalf("could not register fixture: songs=%+v, err=%v", res.Songs, err)
	}
	return res.Songs[0]
}

func TestQQCommentsRoute(t *testing.T) {
	flag := qqCommentsExperiment
	qqCommentsExperiment = "off"
	t.Cleanup(func() { qqCommentsExperiment = flag })
	tr := registerQQSocialTrack(t)
	oldRead, oldLike, oldAdd, oldDelete := threadComments, likeComment, addComment, deleteComment
	calls := make(chan string, 8)
	threadComments = func(thread string, _, _ int) (*netease.Comments, error) {
		calls <- thread
		return &netease.Comments{}, nil
	}
	likeComment = func(thread string, _ int64, _ bool) error { calls <- thread; return nil }
	addComment = func(thread, _ string) (*netease.Comment, error) { calls <- thread; return nil, nil }
	deleteComment = func(thread string, _ int64) error { calls <- thread; return nil }
	t.Cleanup(func() { threadComments, likeComment, addComment, deleteComment = oldRead, oldLike, oldAdd, oldDelete })
	a := newTestApp()
	a.profile = &netease.Profile{UserID: 1}
	a.comments = commentState{track: 42, loaded: true, total: 33}
	a.tabCount.n = 33
	cs := a.commentsFor(&tr)
	if !commentable(&tr) || !cs.qq || cs.thread != "" || cs.loaded || cs.loading || a.commentCount() != 0 {
		t.Fatalf("QQ Now Playing comments inherited NetEase state: %+v", cs)
	}
	a.toggleSongComments(tr)
	if !a.songCommentsOut(tr.ID) || !a.more.social.cs.qq || a.drawerThread() != "" {
		t.Fatal("QQ track must open the page drawer without a NetEase thread")
	}
	tt := ui.NewTester(func(c *ui.Context) { a.commentsPane(c, cs) }, 400, 300)
	tt.Frame()
	if _, ok := tt.Find(qqCommentsUnavailable); !ok {
		t.Fatal("QQ comments unavailability was not shown")
	}
	for _, label := range []string{"发表评论", "发送", "重试", "还没有评论，快来抢沙发"} {
		if _, ok := tt.Find(label); ok {
			t.Errorf("QQ drawer should not show %q", label)
		}
	}
	cs.latest = []netease.Comment{{ID: 5, LikedCount: 7}}
	cs.draft.text = "未发送"
	a.loadComments(cs)
	a.toggleCommentLike(cs, 5)
	a.sendComment(cs)
	a.removeComment(cs, 5)
	if cs.loading || cs.draft.sending || len(cs.latest) != 1 || cs.latest[0].Liked || cs.latest[0].LikedCount != 7 {
		t.Fatal("QQ comments must not load or mutate via NetEase")
	}
	// A real NetEase track still uses its original thread after switching.
	a.commentsFor(&netease.Track{ID: 42})
	if got := wait(t, calls, "NetEase comments control"); got != "R_SO_4_42" {
		t.Errorf("unexpected NetEase request: %q", got)
	}
	select {
	case got := <-calls:
		t.Errorf("extra NetEase request: %q", got)
	default:
	}
}

func TestQQSongLikeCountUnavailable(t *testing.T) {
	tr := registerQQSocialTrack(t)
	a := newTestApp()
	old := fetchRedCount
	fetchRedCount = func(id int64) (netease.RedCount, error) {
		t.Errorf("NetEase likes requested for QQ ID %d", id)
		return netease.RedCount{}, nil
	}
	t.Cleanup(func() { fetchRedCount = old })
	// With a window and no recent request the ordinary count path fetches.
	a.win = &mygo.Window{}
	s := a.askRedCount(&tr)
	if s == nil || !s.unavailable || s.known || s.busy || len(a.redCounts) != 0 {
		t.Fatalf("expected unavailable count with no NetEase cache, got %+v", s)
	}
	a.win = nil
	tt := ui.NewTester(func(c *ui.Context) { a.likeCountButton(c, &tr, 20, white) }, 300, 100)
	tt.Frame()
	if _, ok := tt.Find("暂无数据"); !ok {
		t.Fatal("QQ likes fallback is not visible")
	}
	if _, ok := tt.Find("0 人喜欢"); ok {
		t.Fatal("unavailable QQ likes appear as zero")
	}
}

func TestQQDoesNotLikeOnNetease(t *testing.T) {
	tr := registerQQSocialTrack(t)
	a := newTestApp()
	a.profile = &netease.Profile{UserID: 1}
	old := likeSong
	calls := make(chan int64, 2)
	likeSong = func(id int64, _ bool) error { calls <- id; return nil }
	t.Cleanup(func() { likeSong = old })
	a.toggleLike(&tr)
	a.pl.Cue([]netease.Track{tr})
	a.likeCurrent()
	if a.isLiked(&tr) || len(a.likeEdits) != 0 || !heartless(&tr) {
		t.Fatal("a QQ song accepted a NetEase like edit")
	}
	a.likeAll([]netease.Track{tr, {ID: 42}})
	if a.liked[tr.ID] || !a.liked[42] {
		t.Fatal("mixed batch did not isolate the QQ song")
	}
	if got := wait(t, calls, "NetEase batch like control"); got != 42 {
		t.Fatalf("NetEase like requested for ID %d", got)
	}
}
