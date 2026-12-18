// Package legacy reads and writes Cloudy 1.5 data without the old NetEase client.
package legacy

import (
	"encoding/json"
	"hash/fnv"
	"path/filepath"
	"strconv"
	"strings"

	"netease-music-mygo/internal/music"
)

const Source = music.NetEase
const explicit = 1 << 20

type artist struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type album struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	PicURL    string `json:"picUrl"`
	Mark      int64  `json:"mark,omitempty"`
	TagArtist string `json:"tagArtist,omitempty"`
}

type privilege struct {
	ID int64 `json:"id"`
	St int   `json:"st"`
	Pl int   `json:"pl"`
	Cs bool  `json:"cs"`
}

type number int

func (n *number) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	s, _, _ = strings.Cut(strings.TrimSpace(s), "/")
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || v < 0 {
		v = 0
	}
	*n = number(v)
	return nil
}

// Track is a track saved by Cloudy 1.5.
type Track struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Artists     []artist   `json:"ar"`
	Album       album      `json:"al"`
	Duration    int64      `json:"dt"`
	Fee         int        `json:"fee"`
	Mark        int64      `json:"mark,omitempty"`
	No          number     `json:"no,omitempty"`
	Cd          number     `json:"cd,omitempty"`
	Alias       []string   `json:"alia"`
	Reason      string     `json:"reason"`
	Privilege   *privilege `json:"privilege"`
	ProgramID   int64      `json:"programId,omitempty"`
	PodcastID   int64      `json:"podcastId,omitempty"`
	Description string     `json:"description,omitempty"`
	LocalPath   string     `json:"localPath,omitempty"`
	Origin      *struct {
		ID int64 `json:"songId"`
	} `json:"originSongSimpleData,omitempty"`
}

type trackExtra struct {
	Fee       int        `json:"fee,omitempty"`
	Mark      int64      `json:"mark,omitempty"`
	Privilege *privilege `json:"privilege,omitempty"`
	AlbumMark int64      `json:"albumMark,omitempty"`
}

func idText(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

// Ref converts a NetEase entity ID, with zero meaning no entity.
func Ref(id int64) music.Ref {
	if id == 0 {
		return music.Ref{}
	}
	return music.Ref{Source: Source, ID: strconv.FormatInt(id, 10)}
}

// SongRef also accepts the negative IDs Cloudy gave local files.
func SongRef(id int64) music.Ref {
	if id < 0 {
		return music.Ref{Source: music.Local, ID: idText(id)}
	}
	return Ref(id)
}

// FileRef reproduces the path hash that Cloudy 1.5 used for local songs.
func FileRef(path string) music.Ref { return SongRef(fileID(path)) }

func fileID(path string) int64 {
	h := fnv.New64a()
	h.Write([]byte(strings.ToLower(filepath.Clean(path))))
	return -int64(h.Sum64()&0x3fffffffffffffff) - 1
}

// Music converts a saved track as the old source adapter did.
func (t Track) Music() music.Track {
	out := music.Track{
		ID: idText(t.ID), Source: Source, Name: t.Name,
		Album: music.Album{
			ID: idText(t.Album.ID), Name: t.Album.Name, ImageURL: t.Album.PicURL,
			Explicit: t.Album.Mark&explicit != 0, TagArtist: t.Album.TagArtist,
		},
		Duration: t.Duration, Description: t.Description, No: int(t.No), Disc: int(t.Cd),
		Aliases: t.Alias, Reason: t.Reason, Explicit: t.Mark&explicit != 0, LocalPath: t.LocalPath,
	}
	if t.Album.ID > 0 {
		out.Album.Thread = "R_AL_3_" + idText(t.Album.ID)
	}
	for _, a := range t.Artists {
		out.Artists = append(out.Artists, music.Artist{ID: idText(a.ID), Name: a.Name})
	}
	if t.ID <= 0 {
		out.Source, out.ID = music.Local, strconv.FormatInt(t.ID, 10)
		if t.ID == 0 && t.LocalPath != "" {
			out.ID = FileRef(t.LocalPath).ID
		}
		return out
	}
	const base = "https://music.163.com"
	out.URL, out.Thread = base+"/song?id="+out.ID, "R_SO_4_"+out.ID
	p := t.Privilege
	out.TakenDown = p != nil && p.St < 0
	if t.ProgramID > 0 {
		out.EpisodeID, out.ShowID = idText(t.ProgramID), idText(t.PodcastID)
		out.URL, out.Thread = base+"/program?id="+out.EpisodeID, "A_DJ_1_"+out.EpisodeID
	} else if p != nil {
		out.Unavailable = !p.Cs && (p.St < 0 || p.Pl <= 0)
	} else {
		out.Unavailable = t.Fee == 1 || t.Fee == 4
	}
	if t.Origin != nil && t.Origin.ID > 0 {
		ref := Ref(t.Origin.ID)
		out.CoverOf = &ref
	}
	switch t.Fee {
	case 1:
		out.Badges = append(out.Badges, music.BadgeVIP)
	case 4:
		out.Badges = append(out.Badges, music.BadgePaid)
	}
	if p != nil && p.Cs {
		out.Badges = append(out.Badges, music.BadgeCloud)
	} else if out.Unavailable && (t.Fee == 1 || t.Fee == 4) && (p == nil || p.St >= 0) {
		out.Badges = append(out.Badges, music.BadgePreview)
	}
	if x := (trackExtra{Fee: t.Fee, Mark: t.Mark, Privilege: p, AlbumMark: t.Album.Mark}); x != (trackExtra{}) {
		out.Extra, _ = json.Marshal(x)
	}
	return out
}
