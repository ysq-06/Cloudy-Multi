package testmusic

import (
	"context"
	"errors"
	"testing"

	"netease-music-mygo/internal/music"
)

var _ music.Source = (*Source)(nil)

func TestSource(t *testing.T) {
	s := &Source{Tracks: map[string]music.Track{"1": Track("1")}}
	if st, err := s.Stream(context.Background(), "1", "exhigh"); err != nil || st.URL == "" {
		t.Fatalf("stream=%+v, err=%v", st, err)
	}
	if _, err := s.Stream(context.Background(), "2", "exhigh"); !errors.Is(err, music.ErrUnavailable) {
		t.Fatalf("a song it does not have streamed: %v", err)
	}
	if _, err := s.Playlists(context.Background()); !errors.Is(err, music.ErrUnsupported) {
		t.Fatalf("playlists: %v", err)
	}
	if e := Episode("s1", "e1", "1"); e.Ref() != Track("1").Ref() || e.Key() == Track("1").Key() {
		t.Fatalf("an episode is not its audio's song yet another key: %+v", e)
	}
}
