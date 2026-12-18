package multi

import (
	"slices"
	"strings"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
)

func normalizedText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func compactText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

// Keep the entire title, including parenthesized version and performance tags.
func songTitle(s string) string {
	s = normalizedText(s)
	return strings.TrimSuffix(strings.TrimSuffix(s, " · qq"), " · netease")
}

func songAlbum(t ncm.Track) string {
	s := strings.TrimSpace(t.Album.Name)
	if t.ID < 0 && strings.EqualFold(s, "qq") {
		return ""
	}
	return songTitle(StripSourceSuffix(s, "qq"))
}

func songArtists(t ncm.Track) []string {
	var names []string
	for _, artist := range t.Artists {
		for _, part := range strings.FieldsFunc(artist.Name, func(r rune) bool {
			return strings.ContainsRune("/／、,，;；", r)
		}) {
			if name := normalizedText(part); name != "" {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// CanonicalSongKey identifies exact metadata matches independently of source.
// Incomplete credits cannot safely identify a recording by themselves.
func CanonicalSongKey(t ncm.Track) string {
	title, names := songTitle(t.Name), songArtists(t)
	if title == "" || len(names) == 0 {
		return ""
	}
	return title + "\x00" + strings.Join(names, "\x01") + "\x00" + songAlbum(t)
}

// SameSongAcrossSources compares NetEase IDs with synthetic provider IDs.
func SameSongAcrossSources(a, b ncm.Track) bool {
	if a.ID == 0 || b.ID == 0 || (a.ID < 0) == (b.ID < 0) {
		return false
	}
	if title := songTitle(a.Name); title == "" || title != songTitle(b.Name) {
		return false
	}
	aa, ab := songAlbum(a), songAlbum(b)
	caa, cab := compactText(aa), compactText(ab)
	ctitle := compactText(songTitle(a.Name))
	if caa != cab {
		withinTolerance := a.Duration > 0 && b.Duration > 0 &&
			a.Duration-b.Duration <= 3000 && b.Duration-a.Duration <= 3000
		if !withinTolerance || (caa != "" && cab != "" && caa != ctitle && cab != ctitle) {
			return false
		}
	}
	names := songArtists(a)
	for _, name := range songArtists(b) {
		if slices.Contains(names, name) {
			return true
		}
	}
	return false
}

// SetMergeDuplicates controls cross-source grouping for aggregated searches.
func (b *Bridge) SetMergeDuplicates(enabled bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.mergeDuplicates != enabled {
		b.mergeDuplicates = enabled
		b.mergedPeers = make(map[int64][]int64)
		b.clearSearchCacheLocked()
		b.clearProbeCache(0)
	}
}

func (b *Bridge) isMergeDuplicates() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.mergeDuplicates
}

func (b *Bridge) linkMergedPeer(primaryID, peerID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.mergeDuplicates || primaryID == peerID || slices.Contains(b.mergedPeers[primaryID], peerID) {
		return
	}
	b.mergedPeers[primaryID] = append(b.mergedPeers[primaryID], peerID)
	b.mergedPeers[peerID] = append(b.mergedPeers[peerID], primaryID)
	b.clearProbeCache(primaryID)
	b.clearProbeCache(peerID)
}

// MergedPeerFor returns a previously paired recording on target.
func (b *Bridge) MergedPeerFor(id int64, target music.Source) (int64, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, peer := range b.mergedPeers[id] {
		if b.trackSourceLocked(peer) == target {
			return peer, true
		}
	}
	return 0, false
}

func preferSong(a, b ncm.Track) bool {
	if a.Playable() != b.Playable() {
		return a.Playable()
	}
	if (songAlbum(a) == "") != (songAlbum(b) == "") {
		return songAlbum(a) != ""
	}
	return a.ID > 0
}

func (b *Bridge) mergeSearchSongs(songs []ncm.Track) []ncm.Track {
	byTitle := make(map[string][]int)
	out := songs[:0]
next:
	for _, song := range songs {
		title := songTitle(song.Name)
		for _, i := range byTitle[title] {
			if SameSongAcrossSources(out[i], song) {
				b.linkMergedPeer(out[i].ID, song.ID)
				if preferSong(song, out[i]) {
					out[i] = song
				}
				continue next
			}
		}
		byTitle[title] = append(byTitle[title], len(out))
		out = append(out, song)
	}
	return out
}
