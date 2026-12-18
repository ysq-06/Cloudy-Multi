package local

import (
	"hash/fnv"
	"path/filepath"
	"strconv"
	"strings"

	"netease-music-mygo/internal/music"
)

// FileID names a file apart from any source's songs: a hash of its path,
// below zero, the same each time the folder is read. Cloudy before sources
// gave files these as their songs' IDs, and they are kept.
func FileID(path string) int64 {
	h := fnv.New64a()
	h.Write([]byte(strings.ToLower(filepath.Clean(path))))
	return -int64(h.Sum64()&0x3fffffffffffffff) - 1
}

// FileRef is the song a file of the listener's is, of no source.
func FileRef(path string) music.Ref {
	return music.Ref{Source: music.Local, ID: strconv.FormatInt(FileID(path), 10)}
}
