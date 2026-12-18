package app

import (
	"strings"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/testmusic"
)

// The tests start with the account's source as the official plugin offers
// it: it can do all a NetEase source does and has every extension, but
// answers nothing itself, for the tests stand in the app's own calls.
// Cloudy itself starts with no source until the plugin registers.
func init() { sources.Set(&accountStandIn{Source: testmusic.Source{ID: accountSource}}) }

type accountStandIn struct{ testmusic.Source }

func (s *accountStandIn) Info() music.Info {
	ext := map[string]int{}
	for _, g := range []string{music.ExtMembership, music.ExtDiscover, music.ExtRadio, music.ExtLibrary,
		music.ExtThreads, music.ExtSongInfo, music.ExtPodcasts, music.ExtSocial, music.ExtCloud,
		music.ExtScrobble, music.ExtListening, music.ExtDownload, music.ExtRecognize, music.ExtMessages, music.ExtTogether} {
		ext[g] = 1
	}
	return music.Info{ID: accountSource, Name: "网易云音乐", Extensions: ext, Official: true}
}

func (s *accountStandIn) Can(what string) bool { return !strings.HasPrefix(what, "remote") }

func (s *accountStandIn) Ext() *music.Ext {
	ext := testmusic.Ext()
	return &ext
}
