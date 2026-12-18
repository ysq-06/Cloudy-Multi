package app

import (
	"encoding/json"
	"strconv"
	"time"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/store/legacy"
)

// trackNum is NetEase's number of a track, or a file's negative hash, as
// tests from before string IDs compare them; 0 for another source's.
func trackNum(t interface{ Ref() music.Ref }) int64 {
	if t == nil {
		return 0
	}
	r := t.Ref()
	if r.Source != music.NetEase && r.Source != music.Local {
		return 0
	}
	return neteaseNum(r.ID)
}

// neteaseKey is the key of NetEase's song id.
func neteaseKey(id int64) music.TrackKey {
	return music.TrackKey{Ref: neteaseRef(id)}
}

// saved is NetEase's track t as Cloudy's own files keep it.
func saved(t music.Track) legacy.Saved        { return legacy.Saved{Track: t} }
func msong(id int64, name string) music.Track { return song(id, name) }

// The calls of threads tests put back after replacing them.
var (
	realThreadComments = threadComments
	realLikeComment    = likeComment
	realDeleteComment  = deleteComment
)

func fixtureID(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

func fixtureSong(id int64) music.Track            { return fixtureTrack(id, music.Track{}) }
func namedSong(id int64, name string) music.Track { return fixtureTrack(id, music.Track{Name: name}) }

// fixtureTrack fills the source, share link and comment thread of a song or episode.
func fixtureTrack(id int64, tr music.Track) music.Track {
	tr.ID = strconv.FormatInt(id, 10)
	if id <= 0 {
		tr.Source = music.Local
		if id == 0 && tr.LocalPath != "" {
			tr.ID = legacy.FileRef(tr.LocalPath).ID
		}
		return tr
	}
	tr.Source = music.NetEase
	tr.Thread = "R_SO_4_" + tr.ID
	tr.URL = "https://music.163.com/song?id=" + tr.ID
	if tr.EpisodeID != "" {
		tr.Thread = "A_DJ_1_" + tr.EpisodeID
		tr.URL = "https://music.163.com/program?id=" + tr.EpisodeID
	}
	return tr
}

type fixturePrivilege struct {
	ID int64 `json:"id"`
	St int   `json:"st"`
	Pl int   `json:"pl"`
	Cs bool  `json:"cs"`
}

func withRights(tr music.Track, fee int, p *fixturePrivilege) music.Track {
	if tr.Source == music.Local || fee == 0 && p == nil {
		return tr
	}
	tr.Extra, _ = json.Marshal(struct {
		Fee       int               `json:"fee,omitempty"`
		Privilege *fixturePrivilege `json:"privilege,omitempty"`
	}{fee, p})
	tr.TakenDown = p != nil && p.St < 0
	tr.Unavailable = fee == 1 || fee == 4
	if p != nil {
		tr.Unavailable = !p.Cs && (tr.TakenDown || p.Pl <= 0)
	}
	if tr.EpisodeID != "" {
		tr.Unavailable = false
	}
	tr.Badges = nil
	switch fee {
	case 1:
		tr.Badges = []string{music.BadgeVIP}
	case 4:
		tr.Badges = []string{music.BadgePaid}
	}
	if p != nil && p.Cs {
		tr.Badges = append(tr.Badges, music.BadgeCloud)
	} else if tr.Unavailable && !tr.TakenDown && len(tr.Badges) > 0 {
		tr.Badges = append(tr.Badges, music.BadgePreview)
	}
	return tr
}

func rights(by map[int64]fixturePrivilege) map[music.Ref]playbackHint {
	var songs []music.Track
	for id, p := range by {
		songs = append(songs, withRights(fixtureSong(id), 0, &p))
	}
	return playbackHints(songs)
}

func fixtureList(p music.Playlist) music.Playlist {
	if p.ID != "" {
		p.Thread = "A_PL_0_" + p.ID
		p.URL = "https://music.163.com/playlist?id=" + p.ID
	}
	if p.Fixed {
		p.Extra = json.RawMessage(`{"specialType":5}`)
	}
	return p
}

func fixtureDate(ms int64) string {
	return time.UnixMilli(ms).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")
}

func fixtureAlbum(a music.Album) music.Album {
	if a.ID != "" {
		a.URL = "https://music.163.com/album?id=" + a.ID
	}
	a.Saved = a.SavedAt > 0
	if a.ReleasedAt > 0 {
		a.Released = fixtureDate(a.ReleasedAt)
	}
	return a
}

func fixtureAlbumPage(a music.Album) *music.AlbumPage {
	tracks := a.Tracks
	a.Tracks = nil
	return &music.AlbumPage{Album: a, Tracks: tracks}
}

func fixtureShow(p music.Show) music.Show {
	p.Thread = "A_DR_14_" + p.ID
	p.URL = "https://music.163.com/djradio?id=" + p.ID
	return p
}

func fixtureEpisode(t music.Track, p *music.Show) music.Track {
	t.Source, t.ShowID = music.NetEase, p.ID
	t.Album = music.Album{Name: p.Name, ImageURL: p.ImageURL}
	if p.Publisher != "" {
		t.Artists = []music.Artist{{Name: p.Publisher}}
	}
	if t.ID == "" {
		t.Unavailable = true
	} else {
		t = fixtureTrack(neteaseNum(t.ID), t)
	}
	if t.PublishedAt > 0 {
		t.Published = fixtureDate(t.PublishedAt)
	}
	return t
}

func testPodcast(p music.Show, episodes []music.Track) *podcastData {
	d := &podcastData{show: &p, page: paged{loaded: true}}
	for _, t := range episodes {
		d.episodes = append(d.episodes, fixtureEpisode(t, &p))
	}
	return d
}
