package legacy

import (
	"encoding/json"
	"errors"
	"strconv"

	"netease-music-mygo/internal/music"
)

// Saved keeps a music.Track in memory and writes the 1.x rollback copy.
type Saved struct{ music.Track }

// Storable reports whether t has a form in those files.
func Storable(t music.Track) bool { return t.Source == Source || t.Source == music.Local }

func (s Saved) MarshalJSON() ([]byte, error) {
	l, ok := fromMusic(s.Track)
	if !ok {
		return nil, errors.New("cannot save track in NetEase format")
	}
	return json.Marshal(l)
}

func (s *Saved) UnmarshalJSON(b []byte) error {
	var l Track
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	s.Track = l.Music()
	return nil
}

// FromFile is t as it plays from its file at path: what NetEase says of the
// song now, its fee, its rights and why it was recommended, is not of the
// file, and an episode's file is a song.
func FromFile(t music.Track, path string) music.Track {
	l, ok := fromMusic(t)
	if !ok {
		t.LocalPath, t.Reason, t.Unavailable, t.Badges = path, "", false, nil
		return t
	}
	l.LocalPath, l.Privilege, l.Fee, l.ProgramID, l.Reason = path, nil, 0, 0, ""
	return l.Music()
}

// Tagged is t, a file of the listener's, as the song ref its tags say it
// is, if that is NetEase's: it plays from the file, with NetEase's lyrics,
// comments and menu. Another source's, or none, leaves t a file.
func Tagged(t music.Track, ref music.Ref) music.Track {
	id, err := strconv.ParseInt(ref.ID, 10, 64)
	if ref.Source != Source || err != nil || id <= 0 {
		return t
	}
	l, _ := fromMusic(t)
	l.ID = id
	return l.Music()
}

// Plain is t without what NetEase says of it now or at length: its rights,
// why it was recommended and its description, as the listening ledger
// keeps a song.
func Plain(t music.Track) music.Track {
	l, ok := fromMusic(t)
	if !ok {
		t.Reason, t.Description = "", ""
		return t
	}
	l.Privilege, l.Reason, l.Description = nil, "", ""
	return l.Music()
}

func num(id string) int64 {
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

func fromMusic(t music.Track) (Track, bool) {
	out := Track{
		Name:        t.Name,
		Album:       legacyAlbum(t.Album),
		Duration:    t.Duration,
		Description: t.Description,
		No:          number(t.No),
		Cd:          number(t.Disc),
		Alias:       t.Aliases,
		Reason:      t.Reason,
		LocalPath:   t.LocalPath,
	}
	for _, a := range t.Artists {
		out.Artists = append(out.Artists, artist{ID: num(a.ID), Name: a.Name})
	}
	switch t.Source {
	case music.Local:
		id, err := strconv.ParseInt(t.ID, 10, 64)
		if err != nil || id >= 0 {
			id = fileID(t.LocalPath)
		}
		out.ID = id
		return out, true
	case Source:
	default:
		return Track{}, false
	}
	out.ID = num(t.ID)
	if out.ID <= 0 {
		return Track{}, false
	}
	out.ProgramID, out.PodcastID = num(t.EpisodeID), num(t.ShowID)
	if t.CoverOf != nil && t.CoverOf.Source == Source {
		out.Origin = &struct {
			ID int64 `json:"songId"`
		}{num(t.CoverOf.ID)}
	}
	var x trackExtra
	if len(t.Extra) > 0 && json.Unmarshal(t.Extra, &x) == nil {
		out.Fee, out.Mark, out.Privilege, out.Album.Mark = x.Fee, x.Mark, x.Privilege, x.AlbumMark
	}
	if t.Explicit {
		out.Mark |= explicit
	} else {
		out.Mark &^= explicit
	}
	return out, true
}

func legacyAlbum(a music.Album) album {
	out := album{ID: num(a.ID), Name: a.Name, PicURL: a.ImageURL, TagArtist: a.TagArtist}
	if a.Explicit {
		out.Mark = explicit
	}
	return out
}
