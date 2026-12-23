package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/music"
)

// Started at login before the network is up, the session is asked about
// again instead of the listener being shown signed out.
func TestAccountAtBootRetries(t *testing.T) {
	old, oldRetries := accountOf, bootRetries
	defer func() { accountOf, bootRetries = old, oldRetries }()
	bootRetries.every, bootRetries.tries = time.Millisecond, 5
	calls := 0
	accountOf = func() (*music.Account, error) {
		calls++
		if calls < 3 {
			return nil, errors.New("dial tcp: no network")
		}
		return &music.Account{ID: "7"}, nil
	}
	if p := accountAtBoot(); p == nil || p.ID != "7" || calls != 3 {
		t.Fatalf("profile %+v after %d calls", p, calls)
	}
	calls = 0
	accountOf = func() (*music.Account, error) { calls++; return nil, errors.New("offline") }
	if p := accountAtBoot(); p != nil || calls != 5 {
		t.Fatalf("offline: %+v after %d calls", p, calls)
	}
}

func TestAddableSongs(t *testing.T) {
	got := addableSongs(neteaseRef(5), []music.Track{fixtureSong(1), fixtureSong(2), fixtureSong(1), fixtureTrack(-3, music.Track{LocalPath: "a.mp3"}), fixtureTrack(4, music.Track{EpisodeID: "9"})})
	var refs []music.Ref
	for _, tr := range got {
		refs = append(refs, tr.Ref())
	}
	if !slices.Equal(refs, []music.Ref{neteaseRef(1), neteaseRef(2)}) {
		t.Fatalf("addable = %v", got)
	}
}

// With no app running, the screen cannot be asked where the pointer is.
func init() { npCursor = func() mygo.Point { return mygo.Point{} } }
