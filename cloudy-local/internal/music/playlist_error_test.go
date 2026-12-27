package music

import (
	"errors"
	"testing"
)

func TestPlaylistAddError(t *testing.T) {
	for _, msg := range []string{"歌曲已存在", "歌曲已在歌单中", "netease: add playlist songs: code 502"} {
		if !errors.Is(PlaylistAddError(NetEase, errors.New(msg)), ErrInPlaylist) {
			t.Fatal(msg)
		}
	}
	gateway := errors.New("HTTP 502 Bad Gateway")
	if PlaylistAddError(NetEase, gateway) != gateway {
		t.Fatal("gateway failure masked")
	}
}
