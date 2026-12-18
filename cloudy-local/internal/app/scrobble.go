package app

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"netease-music-mygo/internal/music"
)

// scrobbleStart and scrobbleEnd tell the song's source it started and
// ended; tests replace them.
var (
	scrobbleStart = func(p music.ScrobblePlay) error {
		return songScrobble(p, func(ctx context.Context, s music.Scrobble) error { return s.Start(ctx, p) })
	}
	scrobbleEnd = func(p music.ScrobblePlay, seconds int, ended bool) error {
		return songScrobble(p, func(ctx context.Context, s music.Scrobble) error { return s.End(ctx, p, seconds, ended) })
	}
)

// songScrobble gives f the Scrobble of p's song's source, and a while.
func songScrobble(p music.ScrobblePlay, f func(context.Context, music.Scrobble) error) error {
	s := sourceExtensions(p.Track.Ref()).Scrobble
	if s == nil {
		return music.ErrUnsupported
	}
	ctx, cancel := sourceContext()
	defer cancel()
	return f(ctx, s)
}

// scrobbleAfter is how long a song is listened to before it counts, as a
// skip a few seconds in should not. Only the web log keeps to it: the
// desktop client logs every play, and NetEase marks the short ones.
const scrobbleAfter = 30 * time.Second

// scrobbleWorks says whether NetEase counts the plays told it, so whether
// the setting shows. The web player's log counted none of them (tried on
// 2026-11-07); the macOS client's, which the NetEase plugin sends, is
// what other clients found NetEase counts. Turned back off, the setting
// hides and nothing is sent.
var scrobbleWorks = true

// pairedScrobble reports whether the source takes both starts and ends.
func pairedScrobble() bool {
	e := accountExtensions()
	return e.Scrobble != nil && !e.ScrobbleEndOnly
}

// scrobbleOrder sends the logs one at a time, in the order played: a song
// skipped at once has its start told before its end.
var scrobbleOrder = sync.OnceValue(func() chan func() {
	c := make(chan func(), 64)
	go func() {
		for f := range c {
			f()
		}
	}()
	return c
})

// scrobbleSend queues f, or drops it if many wait, as when NetEase hangs.
func scrobbleSend(f func()) {
	select {
	case scrobbleOrder() <- f:
	default:
		log.Print("scrobble: queue full, dropped")
	}
}

func (a *app) scrobbling(t *music.Track) bool {
	return scrobbleWorks && a.settings.Scrobble && a.profile != nil && t != nil && t.Source == music.NetEase && !t.IsEpisode() && accountExtensions().Scrobble != nil
}

func scrobblePlayOf(t music.Track, level string) music.ScrobblePlay {
	return music.ScrobblePlay{Track: t, Duration: t.Duration, Quality: level}
}

// scrobbleStarted tells NetEase, once a song plays, that it started: as
// the player changes, so once per load of a song.
func (a *app) scrobbleStarted() {
	if a.pl == nil || !pairedScrobble() {
		return
	}
	t := a.pl.Current()
	if !a.pl.Playing() || !a.scrobbling(t) || a.scrobbleStart.Track.Key() == t.Key() {
		return
	}
	level := ""
	if st := a.pl.Stream(); st != nil {
		level = st.Level
	}
	p := scrobblePlayOf(*t, level)
	a.scrobbleStart = p
	scrobbleSend(func() {
		if err := scrobbleStart(p); err != nil && !errors.Is(err, music.ErrSignIn) {
			log.Printf("scrobble start %s: %v", p.Track.ID, err)
		}
	})
}

// listened tells NetEase that the listener played t for played, if they
// asked for their plays to count there: a NetEase song, signed in. As the
// desktop client, the end of every song whose start was told; as the web
// log, one heard to its end or for half a minute at least. It reports
// whether the play is on its way to NetEase as one it keeps: only the
// desktop client's are, the web log's being dropped within a day.
func (a *app) listened(t music.Track, played time.Duration, ended bool) (told bool) {
	started := a.scrobbleStart
	a.scrobbleStart = music.ScrobblePlay{}
	if !a.scrobbling(&t) {
		return false
	}
	seconds := int(played.Seconds())
	if ended && t.Duration > 0 {
		seconds = int(t.Duration / 1000)
	}
	if pairedScrobble() {
		if started.Track.Key() != t.Key() {
			// Its start went untold: turned on, or signed in, as it played.
			return false
		}
		account := a.accountGen
		scrobbleSend(func() {
			if err := scrobbleEnd(started, seconds, ended); err != nil {
				if !errors.Is(err, music.ErrSignIn) {
					log.Printf("scrobble end %s: %v", t.ID, err)
				}
				a.post(func() {
					if account == a.accountGen {
						a.untold(t.Ref())
					}
				})
			}
		})
		return true
	}
	if !ended && played < scrobbleAfter {
		return false
	}
	go func() {
		// Whether NetEase counted it cannot be known here: it answers
		// success either way, and shows plays minutes later.
		if err := scrobbleEnd(scrobblePlayOf(t, ""), seconds, ended); err != nil && !errors.Is(err, music.ErrSignIn) {
			log.Printf("scrobble %s: %v", t.ID, err)
		}
	}()
	return false
}
