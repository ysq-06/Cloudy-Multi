package app

import (
	"errors"

	"netease-music-mygo/internal/music"
)

// A pending share belongs to one login, pane opening and playback selection.
// Pointer identity distinguishes repeated requests, including the same resource.
type privatePlayRequest struct {
	key                          privateMediaKey
	account, epoch, queue, radio int
	track                        *music.Track
	playing                      bool
}

func privateMediaPlayable(media music.MessageMedia) bool {
	if media.ID == "" {
		return false
	}
	return media.Kind == "song" || media.Kind == "album" || media.Kind == "playlist"
}

func (a *app) privatePlayCurrent(req *privatePlayRequest) bool {
	return a.profile != nil && a.dm.open && req.account == a.accountGen && req.epoch == a.dm.epoch &&
		req.queue == a.pl.RadioGeneration() && req.radio == a.playGen && req.track == a.pl.Current() && req.playing == a.pl.Playing()
}

func (a *app) playPrivateMedia(media music.MessageMedia) {
	if !privateMediaPlayable(media) || a.profile == nil || !a.dm.open {
		return
	}
	key := privateMediaKey{media.Kind, media.ID}
	if req := a.dm.play; req != nil && req.key == key && a.privatePlayCurrent(req) {
		return
	}
	a.requestPlay()
	req := &privatePlayRequest{key: key, account: a.accountGen, epoch: a.dm.epoch,
		queue: a.pl.RadioGeneration(), radio: a.playGen, track: a.pl.Current(), playing: a.pl.Playing()}
	a.dm.play = req
	// Reuse full lists already loaded in this account, never the cover summary.
	ref := accountRef(media.ID)
	if media.Kind == "playlist" {
		if pl := a.playlists[ref]; pl != nil && len(pl.Tracks) > 0 {
			a.privatePlayAnswered(req, pl.Tracks, nil)
			return
		}
	}
	if media.Kind == "album" {
		if d := a.albums[ref]; d != nil && d.album != nil && len(d.album.Tracks) > 0 {
			a.privatePlayAnswered(req, d.album.Tracks, nil)
			return
		}
	}
	go func() {
		tracks, err := privateMediaTracks(media.Kind, ref)
		a.post(func() { a.privatePlayAnswered(req, tracks, err) })
	}()
}

// privateMediaTracks are the songs of what a message shares, ref at the
// account's source, as its messages are.
func privateMediaTracks(kind string, ref music.Ref) ([]music.Track, error) {
	switch kind {
	case "song":
		tracks, err := trackDetails(ref.Source, []string{ref.ID})
		for _, track := range tracks {
			if track.Ref() == ref {
				return []music.Track{track}, err
			}
		}
		return nil, err
	case "album":
		al, err := albumDetail(ref)
		if al != nil && al.Album.ID == ref.ID {
			return al.Tracks, err
		}
		return nil, err
	case "playlist":
		pl, err := fetchPlaylist(ref)
		if pl != nil && pl.ID == ref.ID {
			return pl.Tracks, err
		}
		return nil, err
	}
	return nil, errors.New("unknown shared resource kind")
}

func (a *app) privatePlayAnswered(req *privatePlayRequest, tracks []music.Track, err error) {
	if a.dm.play != req {
		return
	}
	a.dm.play = nil
	if !a.privatePlayCurrent(req) {
		return
	}
	if err != nil {
		a.toast = "分享载入失败，请稍后再试"
		return
	}
	if len(tracks) == 0 {
		a.toast = "此分享暂无可播放的歌曲"
		return
	}
	playable := false
	for _, t := range tracks {
		playable = playable || !t.Unavailable
	}
	if !playable {
		a.toast = "此分享中的歌曲暂不可播放"
		return
	}
	a.playList(tracks, false)
}
