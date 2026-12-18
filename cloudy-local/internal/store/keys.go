package store

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/store/legacy"
)

// LoudnessKey uses the file identity if the audio came from disk. Episodes
// use their episode ref because the 1.5 index did not keep their audio IDs.
func LoudnessKey(track music.TrackKey, fileIdentity string) string {
	if fileIdentity != "" {
		return fileIdentity
	}
	if track.EpisodeID != "" {
		return "episode:" + (music.Ref{Source: track.Ref.Source, ID: track.EpisodeID}).Key()
	}
	return track.Key()
}

func loudnessV2[V any, M ~map[string]V](data []byte, dest string, previous FileMigration) error {
	var old M
	if err := decode(data, &old); err != nil {
		return err
	}
	out := make(M, len(old))
	for k, value := range old {
		if strings.HasPrefix(k, "f") {
			out[k] = value
			continue
		}
		if len(k) < 2 || (k[0] != 'p' && k[0] != 'n') {
			return fmt.Errorf("unknown loudness key %q", k)
		}
		id, err := strconv.ParseInt(k[1:], 10, 64)
		if err != nil || id <= 0 {
			return fmt.Errorf("invalid loudness ID in %q", k)
		}
		key := music.TrackKey{Ref: legacy.Ref(id)}
		if k[0] == 'p' {
			key = episodeCacheKey(id)
		}
		out[LoudnessKey(key, "")] = value
	}
	return keepV2(dest, out, previous)
}

func episodeCacheKey(id int64) music.TrackKey {
	ref := legacy.Ref(id)
	return music.TrackKey{Ref: music.Ref{Source: ref.Source}, EpisodeID: ref.ID}
}

// LegacyCacheKey resolves a cache path beginning with songs, transcripts,
// or automix-stems (or an absolute path with one of those parent folders).
// A transcript names only an episode, so its audio Ref.ID is empty. A song
// or stem cache names only the audio, even if an episode used that audio.
func LegacyCacheKey(path string) (music.TrackKey, bool) {
	path = strings.ReplaceAll(path, "\\", "/")
	name := filepath.Base(path)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	dir := filepath.Base(filepath.Dir(path))
	idText := stem
	switch dir {
	case "songs":
		id, level, ok := strings.Cut(stem, "-")
		if !ok || level == "" || ext == ".part" {
			return music.TrackKey{}, false
		}
		idText = id
	case "transcripts":
		if ext != ".json" {
			return music.TrackKey{}, false
		}
	case "automix-stems":
		var ok bool
		idText, ok = strings.CutSuffix(stem, "-start")
		if !ok {
			idText, ok = strings.CutSuffix(stem, "-end")
		}
		if !ok || ext != ".stems" {
			return music.TrackKey{}, false
		}
	default:
		return music.TrackKey{}, false
	}
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id == 0 || (id < 0 && dir != "automix-stems") {
		return music.TrackKey{}, false
	}
	if dir == "transcripts" {
		return episodeCacheKey(id), true
	}
	return music.TrackKey{Ref: legacy.SongRef(id)}, true
}
