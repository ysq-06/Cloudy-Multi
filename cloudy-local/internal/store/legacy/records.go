package legacy

import "time"

type Session struct {
	Queue    []Track         `json:"queue"`
	Order    []int           `json:"order"`
	At       int             `json:"at"`
	Shuffle  bool            `json:"shuffle"`
	Repeat   int             `json:"repeat"`
	Position int64           `json:"position"` // milliseconds
	Radio    string          `json:"radio,omitempty"`
	Playlist *PlaylistSource `json:"playlist,omitempty"`
}

type PlaylistSource struct {
	ID    int64          `json:"id"`
	Songs map[int64]bool `json:"songs"`
}

type HistoryEntry struct {
	Track Track `json:"track"`
	At    int64 `json:"at"` // Unix milliseconds
}

type ResumeSpot struct {
	Song int64 `json:"song"`
	At   int64 `json:"at"`   // milliseconds
	When int64 `json:"when"` // Unix seconds
}

type Heart struct {
	User int64 `json:"user"`
	Song int64 `json:"song"`
	At   int64 `json:"at"` // Unix seconds
}

type IndexItem struct {
	Track    Track     `json:"track"`
	Path     string    `json:"path"`
	Level    string    `json:"level,omitempty"`
	Size     int64     `json:"size,omitempty"`
	At       time.Time `json:"at"`
	Tagged   bool      `json:"tagged,omitempty"`
	Matched  bool      `json:"matched,omitempty"`
	Numbered bool      `json:"numbered,omitempty"`
	Keyed    bool      `json:"keyed,omitempty"`
	Grouped  bool      `json:"grouped,omitempty"`
	ModTime  time.Time `json:"modTime,omitzero"`
}

type DownloadPin struct {
	SourceID string `json:"sourceId"`
	TrackID  string `json:"trackId"`
	Level    string `json:"level"`
	RawLevel string `json:"rawLevel,omitempty"`
}

type DownloadQueue struct {
	Pins   map[string]DownloadPin `json:"pins,omitempty"`
	Queue  []Track                `json:"queue"`
	Failed []FailedDownload       `json:"failed"`
}

type FailedDownload struct {
	Track  Track  `json:"track"`
	Reason string `json:"reason"`
}

type ListenEntry struct {
	Track Track  `json:"t"`
	At    int64  `json:"at"` // Unix milliseconds
	Secs  int    `json:"s"`
	Dev   string `json:"d,omitempty"`
	DevID string `json:"di,omitempty"`
	Src   string `json:"src,omitempty"` // Where playback started in the app.
	Told  bool   `json:"n,omitempty"`
}

type SettingIDs struct {
	LyricShift           map[int64]int     `json:"lyricShift"`
	SceneSong            map[int64]int     `json:"sceneSong"`
	SceneArtist          map[int64]int     `json:"sceneArtist"`
	SidebarPlaylistOrder map[int64][]int64 `json:"sidebarPlaylistOrder"`
}

type Resume struct {
	From  *int64               `json:"from"`
	Spots map[int64]ResumeSpot `json:"spots"`
}

type UploadJob struct {
	Path   string `json:"path"`
	Title  string `json:"title,omitempty"`
	Artist string `json:"artist,omitempty"`
	Album  string `json:"album,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type UploadQueue struct {
	Queue  []UploadJob `json:"queue"`
	Failed []UploadJob `json:"failed"`
}

type ListeningMeta struct {
	Since int64 `json:"since"` // Unix milliseconds
}

type NetWeek struct {
	Days [7]int `json:"days"` // Minutes, Sunday first.
	OK   bool   `json:"ok"`
}

type OwnCover struct {
	Path string `json:"path"`
	Orig string `json:"orig,omitempty"`
}

type NetWeeks map[int64]NetWeek
type OwnCovers map[string]OwnCover
