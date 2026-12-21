package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/testmusic"
)

type stubQQNoThreadsPlugin struct {
	testmusic.Source
}

type stubQQThreads struct{}

func (stubQQThreads) Comments(context.Context, string, int, int) (*music.CommentPage, error) {
	return &music.CommentPage{
		Hot:      []music.Comment{{ID: "h1", Author: "QQ热评用户", Text: "晴天的热评", Likes: 88, Time: time.Now().UnixMilli()}},
		Comments: []music.Comment{{ID: "l1", Author: "QQ最新用户", Text: "刚听完这首", Likes: 2, Time: time.Now().UnixMilli()}},
		Total:    411516,
		More:     true,
	}, nil
}
func (stubQQThreads) Post(context.Context, string, string) (*music.Comment, error) {
	return nil, music.ErrUnsupported
}
func (stubQQThreads) Delete(context.Context, string, string) error      { return music.ErrUnsupported }
func (stubQQThreads) Like(context.Context, string, string, bool) error  { return music.ErrUnsupported }
func (stubQQThreads) Counts(context.Context, string) (*music.Counts, error) {
	return &music.Counts{Comments: 411516}, nil
}

type stubQQNativeSource struct {
	testmusic.Source
}

func (s *stubQQNativeSource) Ext() *music.Ext {
	return &music.Ext{Threads: stubQQThreads{}}
}

func TestQQSongCommentsOpenWithFallbackAndMenu(t *testing.T) {
	oldSources := sources
	oldNative := nativeQQRef
	sources = &music.Sources{}
	defer func() {
		sources = oldSources
		nativeQQRef = oldNative
	}()

	sources.Set(&accountStandIn{Source: testmusic.Source{ID: accountSource}})
	// Simulate an upstream QQ plugin overriding "qq" without Ext().Threads,
	// while built-in nativeQQRef supplies Ext().Threads.
	sources.Set(&stubQQNoThreadsPlugin{Source: testmusic.Source{ID: "qq"}})
	nat := &stubQQNativeSource{Source: testmusic.Source{ID: "qq"}}
	nativeQQRef = func() music.Source { return nat }

	trWithoutThread := music.Track{
		Source:   "qq",
		ID:       "0039MnYb0qxYhV",
		Name:     "晴天",
		Duration: 269000,
	}
	if !commentable(&trWithoutThread) {
		t.Fatal("expected QQ track without Thread to remain commentable via trackThread + nativeQQRef fallback")
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.motion = motionOff
	a.pl.Cue([]music.Track{{
		Source:   "qq",
		ID:       "001otherQQ",
		Name:     "七里香",
		Duration: 299000,
	}})

	// 1. Song right-click/more menu includes "查看评论" for non-playing QQ song.
	var openCommentsAct *menuAction
	for _, g := range a.songActions(&trWithoutThread, music.Ref{}) {
		for i := range g {
			if g[i].label == "查看评论" {
				act := g[i]
				openCommentsAct = &act
				break
			}
		}
	}
	if openCommentsAct == nil {
		t.Fatal("expected QQ song actions menu to include 查看评论")
	}
	openCommentsAct.do()
	if !a.pageCommentsOut() || a.drawerSource() != "qq" || a.drawerThread() != "0039MnYb0qxYhV" {
		t.Fatalf("expected page comments drawer open for qq track, out=%v src=%q thread=%q",
			a.pageCommentsOut(), a.drawerSource(), a.drawerThread())
	}

	// 2. Verify threadComments loads QQ comments cleanly through nativeQQRef fallback.
	page, err := threadComments("qq", "0039MnYb0qxYhV", 0, commentPage)
	if err != nil {
		t.Fatalf("threadComments via nativeQQRef fallback failed: %v", err)
	}
	if page == nil || page.Total != 411516 || len(page.Hot) != 1 || page.Hot[0].Text != "晴天的热评" {
		t.Fatalf("unexpected QQ comment page: %+v", page)
	}

	// 3. Now Playing keeps comment drawer open and renders QQ comments cleanly with read-only likes.
	a.nowPlaying = true
	a.npPane = paneLyrics
	a.comments = commentState{
		track:  a.pl.Current().Key(),
		source: "qq",
		thread: trackThread(a.pl.Current()),
		hot:    page.Hot,
		latest: page.Comments,
		total:  page.Total,
		loaded: true,
	}
	a.openNpComments()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	if !a.npCommentsOut() {
		t.Fatal("expected Now Playing comments drawer to stay open for QQ track")
	}
	if !tt.HasText("晴天的热评") || !tt.HasText("88 赞") {
		t.Fatalf("expected Now Playing comments drawer to show QQ hot comment and read-only likes")
	}
	if _, ok := tt.Find("播放栏评论"); !ok {
		a.nowPlaying = false
		tt.Frame()
		if _, ok := tt.Find("播放栏评论"); !ok {
			t.Fatal("expected 播放栏评论 button visible for QQ track in player bar")
		}
	}
}
