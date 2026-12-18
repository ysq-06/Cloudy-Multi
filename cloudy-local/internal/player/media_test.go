package player

import (
	"context"
	"errors"
	"strconv"

	"netease-music-mygo/internal/music"
)

// songURL and lyricsOf answer for NetEase in the player's tests, through
// testMedia, as the adapter would: its errors named as music names them.
var (
	songURL = func(context.Context, int64, string) (*Stream, error) {
		return nil, errors.New("player test: no stream")
	}
	lyricsOf = func(int64) (music.Lyrics, error) { return music.Lyrics{}, nil }
)

// num is a test track's number.
func num(t music.Track) int64 {
	n, _ := strconv.ParseInt(t.ID, 10, 64)
	return n
}

type testMedia struct{}

func (testMedia) Stream(ctx context.Context, ref music.Ref, quality string) (*music.Stream, error) {
	id, _ := strconv.ParseInt(ref.ID, 10, 64)
	st, err := songURL(ctx, id, quality)
	if err != nil {
		return nil, err
	}
	return &music.Stream{URL: st.URL, Headers: st.Headers, Size: st.Size, Type: st.Type, Quality: st.Level, Gain: st.Gain, Peak: st.Peak}, nil
}

func (testMedia) Lyrics(ctx context.Context, ref music.Ref) (*music.Lyrics, error) {
	id, _ := strconv.ParseInt(ref.ID, 10, 64)
	l, err := lyricsOf(id)
	if err != nil {
		return nil, err
	}
	return &l, nil
}
