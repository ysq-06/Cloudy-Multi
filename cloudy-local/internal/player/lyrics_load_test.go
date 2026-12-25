package player

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/music"
)

// lyricsFixture is a player of a song whose posts the test runs, its lyrics
// timed by line on NetEase.
func lyricsFixture(t *testing.T) (*Player, func()) {
	t.Helper()
	own, more, of := OwnLyrics, MoreWords, lyricsOf
	t.Cleanup(func() { OwnLyrics, MoreWords, lyricsOf = own, more, of })
	OwnLyrics, MoreWords = nil, nil
	lyricsOf = func(int64) (music.Lyrics, error) {
		return music.Lyrics{LRC: "[00:01]line one\n[00:05]line two"}, nil
	}
	posts := make(chan func(), 8)
	p := &Player{Media: testMedia{}, track: &music.Track{Source: "netease", ID: "7"}, post: func(f func()) { posts <- f }}
	t.Cleanup(func() { p.lyricsWait.abandon() })
	return p, func() {
		t.Helper()
		select {
		case f := <-posts:
			f()
		case <-time.After(3 * time.Second):
			t.Fatal("nothing was posted")
		}
	}
}

func every(music.Track) bool { return true }

// later holds back what fetch gives until the returned function is called:
// lyrics that are there as they are asked for show at once, with no post.
func later[A, B any](fetch func(A) B) (held func(A) B, let func()) {
	gate := make(chan struct{})
	return func(a A) B {
		<-gate
		return fetch(a)
	}, func() { close(gate) }
}

func words(text string) []lyrics.Line { return []lyrics.Line{{Text: text}} }

// Going back to a song's own lyrics looks for words elsewhere again (#139).
func TestReloadedLyricsLookForWords(t *testing.T) {
	p, run := lyricsFixture(t)
	MoreWords = func(music.Track) []lyrics.Line { return words("word by word") }
	var let func()
	OwnLyrics, let = later(func(music.Track) []lyrics.Line { return nil })
	p.ReloadLyrics(every)
	let()
	run()
	if len(p.lyrics) != 2 {
		t.Fatalf("lines %+v", p.lyrics)
	}
	run()
	if p.lyrics[0].Text != "word by word" {
		t.Fatalf("lines %+v", p.lyrics)
	}
}

// The lyrics of a song asked for twice are the later ones, whichever come
// last (#142).
func TestLateLyricsKeepNewer(t *testing.T) {
	p, run := lyricsFixture(t)
	old, newer := &lyricsLoad{done: make(chan struct{})}, &lyricsLoad{done: make(chan struct{})}
	p.showLyrics(*p.track, old)
	p.showLyrics(*p.track, newer)
	newer.lines = words("newer")
	close(newer.done)
	run()
	old.lines = words("older")
	close(old.done)
	run()
	if p.lyrics[0].Text != "newer" {
		t.Fatalf("older lyrics replaced the newer: %+v", p.lyrics)
	}
}

// Words found after the listener chose lyrics of their own do not replace
// them (#142).
func TestLateWordsKeepOwnLyrics(t *testing.T) {
	p, run := lyricsFixture(t)
	asked, found := make(chan struct{}), make(chan struct{})
	MoreWords = func(music.Track) []lyrics.Line {
		close(asked)
		<-found
		return words("found late")
	}
	var let func()
	OwnLyrics, let = later(func(music.Track) []lyrics.Line { return nil })
	p.showLyrics(*p.track, p.startLyrics(*p.track))
	let()
	run()
	<-asked
	OwnLyrics, let = later(func(music.Track) []lyrics.Line { return words("own") })
	p.ReloadLyrics(every)
	let()
	run()
	close(found)
	run()
	if p.lyrics[0].Text != "own" {
		t.Fatalf("the listener's own lyrics were replaced: %+v", p.lyrics)
	}
}

// Lyrics chosen for the song loaded to play next are what it plays with
// (#141).
func TestPreloadTakesOwnLyrics(t *testing.T) {
	p, _ := lyricsFixture(t)
	next := music.Track{Source: "netease", ID: "8"}
	p.pre = &preload{ref: next.Ref(), track: next, words: p.startLyrics(next)}
	<-p.pre.words.done
	OwnLyrics = func(t music.Track) []lyrics.Line {
		if t.ID == "8" {
			return words("own")
		}
		return nil
	}
	p.ReloadLyrics(func(t music.Track) bool { return t.ID == "8" })
	<-p.pre.words.done
	if lines := p.pre.words.lines; len(lines) != 1 || lines[0].Text != "own" {
		t.Fatalf("next plays with %+v", lines)
	}
	if p.lyricsGen != 0 {
		t.Fatal("what plays was loaded again too")
	}
}

// A song that comes in preloaded looks for words elsewhere as any other.
func TestPreloadedLyricsLookForWords(t *testing.T) {
	p, run := lyricsFixture(t)
	MoreWords = func(music.Track) []lyrics.Line { return words("word by word") }
	load := p.startLyrics(*p.track)
	<-load.done
	p.showLyrics(*p.track, load)
	if !p.lyricsLoaded || len(p.lyrics) != 2 {
		t.Fatal("a preload's lyrics did not show at once")
	}
	run()
	if p.lyrics[0].Text != "word by word" {
		t.Fatalf("lines %+v", p.lyrics)
	}
}

// A lyrics fetch that fails is tried again, and lyrics that come on a later
// try show; one that keeps failing says so, not that the song has none
// (#545).
func TestFailedLyricsRetryThenSayFailed(t *testing.T) {
	p, _ := lyricsFixture(t)
	old := lyricsRetry
	t.Cleanup(func() { lyricsRetry = old })
	lyricsRetry = []time.Duration{time.Millisecond, time.Millisecond}
	tries := 0
	lyricsOf = func(int64) (music.Lyrics, error) {
		tries++
		if tries < 3 {
			return music.Lyrics{}, errors.New("connection reset")
		}
		return music.Lyrics{LRC: "[00:01]back"}, nil
	}
	load := p.startLyrics(*p.track)
	<-load.done
	if load.failed || len(load.lines) != 1 || tries != 3 {
		t.Fatalf("after %d tries: failed %v, lines %+v", tries, load.failed, load.lines)
	}
	tries = -10
	load = p.startLyrics(*p.track)
	<-load.done
	if !load.failed || len(load.lines) != 0 || tries != -7 {
		t.Fatalf("after %d tries: failed %v, lines %+v", tries+10, load.failed, load.lines)
	}
	p.showLyrics(*p.track, load)
	if !p.LyricsFailed() {
		t.Fatal("lyrics that could not be fetched show as none")
	}
}

// Lyrics a source has none to give of are not asked again, and show as
// none, not as failed; ones no one waits for stop being asked (review).
func TestLyricsRetryOnlyWhatMayCome(t *testing.T) {
	p, _ := lyricsFixture(t)
	old := lyricsRetry
	t.Cleanup(func() { lyricsRetry = old })
	lyricsRetry = []time.Duration{time.Millisecond, time.Millisecond}
	tries := 0
	lyricsOf = func(int64) (music.Lyrics, error) {
		tries++
		return music.Lyrics{}, music.ErrUnsupported
	}
	load := p.startLyrics(*p.track)
	<-load.done
	if load.failed || tries != 1 {
		t.Fatalf("unsupported: %d tries, failed %v", tries, load.failed)
	}
	lyricsRetry = []time.Duration{time.Hour}
	tries = 0
	lyricsOf = func(int64) (music.Lyrics, error) {
		tries++
		return music.Lyrics{}, errors.New("connection reset")
	}
	load = p.startLyrics(*p.track)
	load.abandon()
	select {
	case <-load.done:
	case <-time.After(3 * time.Second):
		t.Fatal("an abandoned load waits out its retry")
	}
	if tries != 1 {
		t.Fatalf("%d tries", tries)
	}
}

func TestCachedLyricsShortCircuitsFetchAndEnhance(t *testing.T) {
	p, _ := lyricsFixture(t)
	oldCached, oldEnh := CachedLyrics, EnhanceLyricsContext
	t.Cleanup(func() { CachedLyrics, EnhanceLyricsContext = oldCached, oldEnh })
	var fetched, enhanced atomic.Int32
	lyricsOf = func(int64) (music.Lyrics, error) {
		fetched.Add(1)
		return music.Lyrics{LRC: "[00:01]base"}, nil
	}
	CachedLyrics = func(music.Track) []lyrics.Line {
		return []lyrics.Line{{At: time.Second, Text: "cached word", Timed: true}}
	}
	EnhanceLyricsContext = func(context.Context, music.Track, []lyrics.Line) []lyrics.Line {
		enhanced.Add(1)
		return nil
	}
	load := p.startLyrics(*p.track)
	p.showLyrics(*p.track, load)
	if !p.lyricsLoaded || len(p.lyrics) != 1 || p.lyrics[0].Text != "cached word" {
		t.Fatalf("expected cached lyrics immediately, got loaded=%v lines=%+v", p.lyricsLoaded, p.lyrics)
	}
	time.Sleep(40 * time.Millisecond)
	if fetched.Load() != 0 || enhanced.Load() != 0 {
		t.Fatalf("expected zero network fetch/enhance calls on cache hit, got fetched=%d enhanced=%d", fetched.Load(), enhanced.Load())
	}
}

func TestAbandonCancelsEnhanceContext(t *testing.T) {
	p, _ := lyricsFixture(t)
	oldCached, oldEnh := CachedLyrics, EnhanceLyricsContext
	t.Cleanup(func() { CachedLyrics, EnhanceLyricsContext = oldCached, oldEnh })
	CachedLyrics = nil
	started := make(chan struct{})
	cancelled := make(chan struct{})
	EnhanceLyricsContext = func(ctx context.Context, _ music.Track, _ []lyrics.Line) []lyrics.Line {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return nil
	}
	load := p.startLyrics(*p.track)
	p.showLyrics(*p.track, load)
	<-started
	load.abandon()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("abandon() did not cancel EnhanceLyricsContext ctx")
	}
}

func TestPreloadPreEnhancesAndReusesWithoutDuplicateCall(t *testing.T) {
	p, _ := lyricsFixture(t)
	oldCached, oldEnh := CachedLyrics, EnhanceLyricsContext
	t.Cleanup(func() { CachedLyrics, EnhanceLyricsContext = oldCached, oldEnh })
	CachedLyrics = nil
	var calls atomic.Int32
	EnhanceLyricsContext = func(_ context.Context, _ music.Track, _ []lyrics.Line) []lyrics.Line {
		calls.Add(1)
		return []lyrics.Line{
			{At: time.Second, Text: "line one", Translation: "第一句", Timed: true},
			{At: 5 * time.Second, Text: "line two", Translation: "第二句", Timed: true},
		}
	}
	load := p.startLyricsMode(*p.track, true)
	<-load.done
	// Wait for preload background enhancement to complete.
	enhDone := load.startEnhance(*p.track, load.lines)
	<-enhDone
	p.showLyrics(*p.track, load)
	if !p.lyricsLoaded || len(p.lyrics) != 2 || !p.lyrics[0].Timed || p.lyrics[0].Translation != "第一句" {
		t.Fatalf("expected pre-enhanced lyrics immediately, got %+v", p.lyrics)
	}
	time.Sleep(40 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("expected EnhanceLyricsContext called once, got %d", calls.Load())
	}
}
