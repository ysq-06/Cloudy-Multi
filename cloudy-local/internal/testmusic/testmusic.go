// Package testmusic makes songs and a source for tests.
package testmusic

import (
	"context"
	"strconv"
	"sync"

	"netease-music-mygo/internal/music"
)

// SourceID is the source Track's songs come from.
const SourceID = "netease"

// Track is a song of SourceID, three minutes long.
func Track(id string) music.Track { return TrackFrom(SourceID, id) }

// TrackFrom is a song of source, three minutes long, named after its ID.
func TrackFrom(source, id string) music.Track {
	return music.Track{
		Source: source, ID: id, Name: "Song " + id, Duration: 180000,
		Artists: []music.Artist{{ID: "a" + id, Name: "Artist " + id}},
		Album:   music.Album{ID: "al" + id, Name: "Album " + id},
	}
}

// Episode is an episode of show whose sound is the song audio, as several
// episodes may share one.
func Episode(show, id, audio string) music.Track {
	t := Track(audio)
	t.Name, t.EpisodeID, t.ShowID = "Episode "+id, id, show
	return t
}

// Song is the song of a NetEase number, for tests from before songs had
// string IDs.
func Song(id int64) music.Track { return Track(strconv.FormatInt(id, 10)) }

// Source is a source that knows Tracks and answers what Streams and Lyrics
// say; everything else is unsupported. Played records the plays.
type Source struct {
	music.Unsupported

	ID     string
	Tracks map[string]music.Track
	// Streams is what Stream answers; nil gives an https URL of the ID.
	Streams func(id, quality string) (*music.Stream, error)
	Lyric   func(id string) (*music.Lyrics, error)

	mu    sync.Mutex
	plays []music.Track
}

func (s *Source) Info() music.Info {
	id := s.ID
	if id == "" {
		id = SourceID
	}
	return music.Info{ID: id, Name: id}
}

func (s *Source) Can(what string) bool { return false }

func (s *Source) Ext() *music.Ext { return &music.Ext{} }

func (s *Source) Stream(ctx context.Context, id, quality string) (*music.Stream, error) {
	if s.Streams != nil {
		return s.Streams(id, quality)
	}
	if _, ok := s.Tracks[id]; !ok && s.Tracks != nil {
		return nil, music.ErrUnavailable
	}
	return &music.Stream{URL: "https://music.test/" + id, Quality: quality}, nil
}

func (s *Source) Lyrics(ctx context.Context, id string) (*music.Lyrics, error) {
	if s.Lyric != nil {
		return s.Lyric(id)
	}
	return nil, music.ErrUnsupported
}

func (s *Source) Played(ctx context.Context, t music.Track) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plays = append(s.plays, t)
	return nil
}

// Plays are the songs Played was told of, in order.
func (s *Source) Plays() []music.Track {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]music.Track(nil), s.plays...)
}
