package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/store"
	"netease-music-mygo/internal/store/legacy"
)

// Where playback was left is kept in session.json in the user data
// directory: on quitting, and every little while as it plays, in case the
// app does not get to quit.

var sessionPath = func() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "session.json"), nil
}

// playbackSession keeps the queue and its playlist source in the same file.
// This is the rollback copy.
type playbackSession struct {
	player.Session
	Queue    []legacy.Saved `json:"queue"`
	Playlist *resumeSource  `json:"playlist,omitempty"`
}

// saveSession keeps where playback is, if it moved on since last kept,
// and clears both copies once the queue is emptied.
func (a *app) saveSession() {
	a.followResume()
	a.saveResume()
	s, ok := a.pl.Session()
	if !ok {
		if len(a.pl.Queue()) == 0 && a.savedSession != "" {
			path, err := sessionPath()
			if err != nil {
				return
			}
			if store.Path(path) != path {
				if store.Save(path, store.Session{}, playbackSession{}) == nil {
					a.savedSession = ""
				}
			} else if err := os.Remove(path); err == nil || os.IsNotExist(err) {
				a.savedSession = ""
			}
		}
		return
	}
	path, err := sessionPath()
	if err != nil {
		return
	}
	v2 := store.Path(path) != path
	current := store.Session{Order: s.Order, At: s.At, Shuffle: s.Shuffle, Repeat: int(s.Repeat), Position: s.Position}
	old := playbackSession{Session: s}
	old.Order = nil
	index := make([]int, len(s.Queue))
	for i, t := range s.Queue {
		current.Queue = append(current.Queue, store.StoredTrack{Track: t})
		if !legacy.Storable(t) {
			if !v2 {
				return
			}
			index[i] = -1
			continue
		}
		index[i] = len(old.Queue)
		old.Queue = append(old.Queue, legacy.Saved{Track: t})
	}
	// Order indexes Queue, and At indexes Order. If the current song
	// drops out, start the next one from the beginning.
	old.At = 0
	for at, i := range s.Order {
		if index[i] >= 0 {
			if at < s.At {
				old.At++
			}
			old.Order = append(old.Order, index[i])
		}
	}
	if index[s.Order[s.At]] < 0 {
		old.Position = 0
		if old.At == len(old.Order) {
			old.At = 0
		}
	}
	if s.Radio != "" {
		current.Radio = &music.Ref{Source: music.NetEase, ID: s.Radio}
	} else if r := &a.resume; !r.from.IsZero() && r.gen == a.pl.RadioGeneration() {
		current.Playlist = &store.PlaylistSource{ID: r.from, Songs: r.songs}
		if r.from.Source == music.NetEase {
			old.Playlist = &resumeSource{ID: neteaseNum(r.from.ID), Songs: r.songs}
		}
	}
	var data any = old
	if v2 {
		data = current
	}
	b, err := json.Marshal(data)
	if err != nil || string(b) == a.savedSession {
		return
	}
	if store.Save(path, json.RawMessage(b), old) == nil {
		a.savedSession = string(b)
	}
}

// sessionEvery is how long after playback changed, and how often as it
// plays, the session is kept.
const sessionEvery = 30 * time.Second

// keepSession saves the session a while after playback changed, and every
// while again as it plays. Paused, nothing is due, and the app sleeps.
func (a *app) keepSession() {
	if len(a.pl.Queue()) == 0 {
		a.saveSession()
		return
	}
	if a.sessionDue {
		return
	}
	a.sessionDue = true
	sessionAfter(sessionEvery, func() {
		a.sessionDue = false
		a.saveSession()
		if a.pl.Playing() {
			a.keepSession()
		}
	})
}

// sessionAfter runs fn on the main thread after d, without redrawing a
// window as Update would.
var sessionAfter = func(d time.Duration, fn func()) {
	time.AfterFunc(d, func() { mygo.RunOnMain(fn) })
}

// restoreSession picks up playback where it was left, paused, once the
// listener's session is back: the songs they may play depend on it.
func (a *app) restoreSession() {
	if a.restored {
		return
	}
	a.restored = true
	path, err := sessionPath()
	if err != nil {
		return
	}
	b, err := os.ReadFile(store.Path(path))
	if err != nil {
		return
	}
	var s player.Session
	var playlist *store.PlaylistSource
	if store.Path(path) != path {
		var v store.Session
		if json.Unmarshal(b, &v) != nil {
			return
		}
		s = player.Session{Order: v.Order, At: v.At, Shuffle: v.Shuffle, Repeat: player.RepeatMode(v.Repeat), Position: v.Position}
		if v.Radio != nil {
			s.Radio = v.Radio.ID
		}
		for _, t := range v.Queue {
			s.Queue = append(s.Queue, t.Track)
		}
		playlist = v.Playlist
	} else {
		var old playbackSession
		if json.Unmarshal(b, &old) != nil {
			return
		}
		s = old.Session
		for _, t := range old.Queue {
			s.Queue = append(s.Queue, t.Track)
		}
		if p := old.Playlist; p != nil && p.ID > 0 {
			playlist = &store.PlaylistSource{ID: neteaseRef(p.ID), Songs: p.Songs}
		}
	}
	a.savedSession = string(b)
	if !a.pl.Restore(s) {
		return
	}
	a.loadResume()
	r := &a.resume
	r.from, r.songs, r.gen = music.Ref{}, nil, a.pl.RadioGeneration()
	if s.Radio == "" && playlist != nil && len(playlist.Songs) > 0 {
		r.from, r.songs = playlist.ID, playlist.Songs
	}
	// Kept from the last run, the songs say what the listener could play
	// then: a membership renewed since lets them play more.
	a.recheckQueue(true)
	if s.Radio != "" && a.pl.Current() != nil {
		a.pl.AttachRadio(s.Radio, a.radioFeed(s.Radio))
	}
}
