package app

import (
	"netease-music-mygo/internal/music"
)

// Songs kept on disk before 1.2.13, as those played lately, the queue and
// the downloads' index, lack where they sit in their albums (Track.No and
// Cd), which sorting by album goes by: such a song went last in its album.
// Sorted by album, the songs of NetEase without them have them asked for
// once, and the list sorts again as they come.

// trackDetails asks NetEase for songs' details; tests replace it.
var trackDetails = sourceDetails

// numberCache is what is known of songs' places in their albums, and which
// are being asked for.
type numberCache struct {
	known  map[music.Ref][2]int // no, disc
	asking map[music.Ref]bool
}

// numberTracks gives the songs of tracks that lack their place in their
// album the one known, and asks NetEase for those of its songs not known
// yet.
func (a *app) numberTracks(tracks []music.Track) {
	n := &a.more.numbers
	var ask []string
	for i := range tracks {
		t := &tracks[i]
		if t.No != 0 || t.Source != music.NetEase || t.IsEpisode() {
			continue
		}
		if k, ok := n.known[t.Ref()]; ok {
			t.No, t.Disc = k[0], k[1]
			continue
		}
		if !n.asking[t.Ref()] && len(ask) < 1000 {
			ask = append(ask, t.ID)
		}
	}
	if len(ask) == 0 || a.win == nil {
		return
	}
	if n.asking == nil {
		n.asking = map[music.Ref]bool{}
	}
	for _, id := range ask {
		n.asking[music.Ref{Source: music.NetEase, ID: id}] = true
	}
	go func() {
		got, _ := trackDetails(music.NetEase, ask)
		a.post(func() {
			if n.known == nil {
				n.known = map[music.Ref][2]int{}
			}
			for _, t := range got {
				n.known[t.Ref()] = [2]int{t.No, t.Disc}
			}
			// Asked for, known or not, they are not asked for again.
			for _, id := range ask {
				if _, ok := n.known[music.Ref{Source: music.NetEase, ID: id}]; !ok {
					n.known[music.Ref{Source: music.NetEase, ID: id}] = [2]int{}
				}
			}
			// The list sorts again with them.
			a.plView.matched = false
			a.redraw()
		})
	}()
}
