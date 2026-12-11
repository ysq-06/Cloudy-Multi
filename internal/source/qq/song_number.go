package qq

import (
	"strconv"
	"strings"
)

// SongNumberKey stores the upstream numeric ID separately from Track.ID (MID).
const SongNumberKey = "song_id"

type songNumber int64

func parseSongNumber(s string) int64 {
	if s == "" || len(s) > 15 || strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func (n *songNumber) UnmarshalJSON(b []byte) error {
	*n = songNumber(parseSongNumber(strings.Trim(string(b), `"`)))
	return nil
}

func withSongNumber(extra map[string]string, ids ...songNumber) map[string]string {
	for _, id := range ids {
		if id > 0 {
			if extra == nil {
				extra = make(map[string]string)
			}
			extra[SongNumberKey] = strconv.FormatInt(int64(id), 10)
			break
		}
	}
	return extra
}
