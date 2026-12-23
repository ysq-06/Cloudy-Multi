package player

import (
	"context"
	"testing"

	"netease-music-mygo/internal/music"
)

// extraMedia notes what each call carries of the song asked for.
type extraMedia struct{ got map[string]string }

func (m extraMedia) Stream(ctx context.Context, ref music.Ref, quality string) (*music.Stream, error) {
	m.got["stream"] = string(music.ExtrasOf(ctx, ref.ID)[ref.ID])
	return &music.Stream{}, nil
}

func (m extraMedia) Lyrics(ctx context.Context, ref music.Ref) (*music.Lyrics, error) {
	m.got["lyrics"] = string(music.ExtrasOf(ctx, ref.ID)[ref.ID])
	return &music.Lyrics{}, nil
}

// What a song's source keeps with it goes with the player's calls.
func TestPlayerCarriesExtra(t *testing.T) {
	m := extraMedia{got: map[string]string{}}
	p := &Player{Media: m}
	song := music.Track{Source: "x", ID: "1", Extra: []byte(`{"mid":"m1"}`)}
	p.streamOf(t.Context(), song, "")
	p.fetchLyrics(song)
	for _, call := range []string{"stream", "lyrics"} {
		if m.got[call] != `{"mid":"m1"}` {
			t.Errorf("%s had %q", call, m.got[call])
		}
	}
}
