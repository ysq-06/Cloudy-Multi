package app

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/music"
)

const searchSourceAll = "all"

type searchItemSources struct {
	artists   []string
	albums    []string
	playlists []string
	users     []string
	shows     []string
}

func (d *searchData) sourceAt(kind music.SearchKind, idx int, fallback string) string {
	var list []string
	switch kind {
	case music.SearchArtists:
		list = d.itemSources.artists
	case music.SearchAlbums:
		list = d.itemSources.albums
	case music.SearchPlaylists:
		list = d.itemSources.playlists
	case music.SearchUsers:
		list = d.itemSources.users
	case music.SearchShows:
		list = d.itemSources.shows
	}
	if idx >= 0 && idx < len(list) && list[idx] != "" {
		return list[idx]
	}
	if fallback == searchSourceAll {
		return accountSource
	}
	return fallback
}

func aggNormText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func aggCompactText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

func aggSongTitle(s string) string {
	s = aggNormText(s)
	return strings.TrimSuffix(strings.TrimSuffix(s, " · qq"), " · netease")
}

func aggSongAlbum(tr music.Track) string {
	s := strings.TrimSpace(tr.Album.Name)
	if strings.EqualFold(s, "qq") || strings.EqualFold(s, "netease") {
		return ""
	}
	return aggSongTitle(s)
}

func aggSongArtists(tr music.Track) []string {
	var names []string
	for _, artist := range tr.Artists {
		for _, part := range strings.FieldsFunc(artist.Name, func(r rune) bool {
			return strings.ContainsRune("/／、,，;；", r)
		}) {
			if name := aggNormText(part); name != "" {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// sameTrackAcrossSources identifies identical tracks returned by different
// music sources using normalized title, album/duration tolerance, and
// intersecting artist credits (ported from v1.11 dedup logic).
func sameTrackAcrossSources(a, b music.Track) bool {
	if a.ID == "" || b.ID == "" {
		return false
	}
	if a.Source == b.Source && a.ID == b.ID {
		return true
	}
	titleA, titleB := aggSongTitle(a.Name), aggSongTitle(b.Name)
	if titleA == "" || titleA != titleB {
		return false
	}
	caa, cab := aggCompactText(aggSongAlbum(a)), aggCompactText(aggSongAlbum(b))
	ctitle := aggCompactText(titleA)
	if caa != cab {
		withinTolerance := a.Duration > 0 && b.Duration > 0 &&
			a.Duration-b.Duration <= 3000 && b.Duration-a.Duration <= 3000
		if !withinTolerance || (caa != "" && cab != "" && caa != ctitle && cab != ctitle) {
			return false
		}
	}
	namesA := aggSongArtists(a)
	namesB := aggSongArtists(b)
	if len(namesA) == 0 || len(namesB) == 0 {
		return len(namesA) == len(namesB)
	}
	for _, nb := range namesB {
		if slices.Contains(namesA, nb) {
			return true
		}
	}
	return false
}

// roundRobinBatches flattens source batches in alternating round-robin order so
// top-ranked matches from every queried source surface together.
func roundRobinIndices(batches [][]music.Track) [][2]int {
	maxLen := 0
	for _, b := range batches {
		if len(b) > maxLen {
			maxLen = len(b)
		}
	}
	out := make([][2]int, 0, maxLen*len(batches))
	for row := 0; row < maxLen; row++ {
		for sIdx := range batches {
			if row < len(batches[sIdx]) {
				out = append(out, [2]int{sIdx, row})
			}
		}
	}
	return out
}

func mergeAggregatedTracks(existing []music.Track, batches [][]music.Track) []music.Track {
	out := slices.Clone(existing)
	for _, pair := range roundRobinIndices(batches) {
		cand := batches[pair[0]][pair[1]]
		if cand.ID == "" {
			continue
		}
		dupIdx := -1
		for i := range out {
			if sameTrackAcrossSources(out[i], cand) {
				dupIdx = i
				break
			}
		}
		if dupIdx < 0 {
			out = append(out, cand)
			continue
		}
		// Upgrade an unavailable duplicate in-place when another source offers a playable copy.
		if out[dupIdx].Unavailable && !cand.Unavailable {
			out[dupIdx] = cand
		}
	}
	return out
}

type artistBatch struct {
	sourceID string
	items    []music.Artist
}

type albumBatch struct {
	sourceID string
	items    []music.Album
}

type playlistBatch struct {
	sourceID string
	items    []music.Playlist
}

type userBatch struct {
	sourceID string
	items    []music.User
}

type showBatch struct {
	sourceID string
	items    []music.Show
}

func mergeAggregatedArtists(existing []music.Artist, existingSrcs []string, batches []artistBatch) ([]music.Artist, []string) {
	out := slices.Clone(existing)
	srcs := slices.Clone(existingSrcs)
	indexByKey := make(map[string]int, len(out))
	for i, ar := range out {
		if k := aggCompactText(ar.Name); k != "" {
			indexByKey[k] = i
		}
	}
	maxLen := 0
	for _, b := range batches {
		if len(b.items) > maxLen {
			maxLen = len(b.items)
		}
	}
	for row := 0; row < maxLen; row++ {
		for _, b := range batches {
			if row >= len(b.items) {
				continue
			}
			ar := b.items[row]
			if ar.ID == "" {
				continue
			}
			key := aggCompactText(ar.Name)
			if key == "" {
				key = b.sourceID + "\x00" + ar.ID
			}
			if idx, ok := indexByKey[key]; ok {
				if out[idx].ImageURL == "" && ar.ImageURL != "" {
					out[idx] = ar
					srcs[idx] = b.sourceID
				}
				continue
			}
			indexByKey[key] = len(out)
			out = append(out, ar)
			srcs = append(srcs, b.sourceID)
		}
	}
	return out, srcs
}

func mergeAggregatedAlbums(existing []music.Album, existingSrcs []string, batches []albumBatch) ([]music.Album, []string) {
	out := slices.Clone(existing)
	srcs := slices.Clone(existingSrcs)
	albumKey := func(al music.Album) string {
		n := aggCompactText(al.Name)
		if n == "" {
			return ""
		}
		art := ""
		if len(al.Artists) > 0 {
			art = aggCompactText(al.Artists[0].Name)
		}
		return n + "\x00" + art
	}
	indexByKey := make(map[string]int, len(out))
	for i, al := range out {
		if k := albumKey(al); k != "" {
			indexByKey[k] = i
		}
	}
	maxLen := 0
	for _, b := range batches {
		if len(b.items) > maxLen {
			maxLen = len(b.items)
		}
	}
	for row := 0; row < maxLen; row++ {
		for _, b := range batches {
			if row >= len(b.items) {
				continue
			}
			al := b.items[row]
			if al.ID == "" {
				continue
			}
			key := albumKey(al)
			if key == "" {
				key = b.sourceID + "\x00" + al.ID
			}
			if idx, ok := indexByKey[key]; ok {
				if out[idx].ImageURL == "" && al.ImageURL != "" {
					out[idx] = al
					srcs[idx] = b.sourceID
				}
				continue
			}
			indexByKey[key] = len(out)
			out = append(out, al)
			srcs = append(srcs, b.sourceID)
		}
	}
	return out, srcs
}

func mergeAggregatedPlaylists(existing []music.Playlist, existingSrcs []string, batches []playlistBatch) ([]music.Playlist, []string) {
	out := slices.Clone(existing)
	srcs := slices.Clone(existingSrcs)
	seenRef := make(map[string]bool, len(out))
	seenNameOwner := make(map[string]bool, len(out))
	for i, pl := range out {
		srcID := ""
		if i < len(srcs) {
			srcID = srcs[i]
		}
		seenRef[srcID+"\x00"+pl.ID] = true
		if owner := aggCompactText(pl.Owner); owner != "" {
			seenNameOwner[aggCompactText(pl.Name)+"\x00"+owner] = true
		}
	}
	maxLen := 0
	for _, b := range batches {
		if len(b.items) > maxLen {
			maxLen = len(b.items)
		}
	}
	for row := 0; row < maxLen; row++ {
		for _, b := range batches {
			if row >= len(b.items) {
				continue
			}
			pl := b.items[row]
			if pl.ID == "" {
				continue
			}
			refKey := b.sourceID + "\x00" + pl.ID
			if seenRef[refKey] {
				continue
			}
			if owner := aggCompactText(pl.Owner); owner != "" {
				noKey := aggCompactText(pl.Name) + "\x00" + owner
				if seenNameOwner[noKey] {
					continue
				}
				seenNameOwner[noKey] = true
			}
			seenRef[refKey] = true
			out = append(out, pl)
			srcs = append(srcs, b.sourceID)
		}
	}
	return out, srcs
}

func mergeAggregatedUsers(existing []music.User, existingSrcs []string, batches []userBatch) ([]music.User, []string) {
	out := slices.Clone(existing)
	srcs := slices.Clone(existingSrcs)
	seen := make(map[string]bool, len(out))
	for i, u := range out {
		srcID := ""
		if i < len(srcs) {
			srcID = srcs[i]
		}
		seen[srcID+"\x00"+u.ID] = true
	}
	maxLen := 0
	for _, b := range batches {
		if len(b.items) > maxLen {
			maxLen = len(b.items)
		}
	}
	for row := 0; row < maxLen; row++ {
		for _, b := range batches {
			if row >= len(b.items) {
				continue
			}
			u := b.items[row]
			if u.ID == "" {
				continue
			}
			key := b.sourceID + "\x00" + u.ID
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, u)
			srcs = append(srcs, b.sourceID)
		}
	}
	return out, srcs
}

func mergeAggregatedShows(existing []music.Show, existingSrcs []string, batches []showBatch) ([]music.Show, []string) {
	out := slices.Clone(existing)
	srcs := slices.Clone(existingSrcs)
	seen := make(map[string]bool, len(out))
	for i, sh := range out {
		srcID := ""
		if i < len(srcs) {
			srcID = srcs[i]
		}
		seen[srcID+"\x00"+sh.ID] = true
	}
	maxLen := 0
	for _, b := range batches {
		if len(b.items) > maxLen {
			maxLen = len(b.items)
		}
	}
	for row := 0; row < maxLen; row++ {
		for _, b := range batches {
			if row >= len(b.items) {
				continue
			}
			sh := b.items[row]
			if sh.ID == "" {
				continue
			}
			key := b.sourceID + "\x00" + sh.ID
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, sh)
			srcs = append(srcs, b.sourceID)
		}
	}
	return out, srcs
}

func aggregateSearchWithSources(r route, limit, offset int, sourceOrder []string) (music.SearchResult, searchItemSources, error) {
	srcs := searchableSourcesOrdered(sourceOrder)
	if len(srcs) == 0 {
		return music.SearchResult{}, searchItemSources{}, music.ErrNoSource
	}

	perLimit := max(20, limit/len(srcs)+15)
	perOffset := offset / len(srcs)

	type partResult struct {
		sourceID string
		res      *music.SearchResult
		err      error
	}
	parts := make([]partResult, len(srcs))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for i, s := range srcs {
		i, s := i, s
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := s.Search(ctx, r.query, r.kind, perLimit, perOffset)
			if err == nil && res != nil {
				music.FromSource(s.Info().ID, res.Tracks)
			}
			parts[i] = partResult{sourceID: s.Info().ID, res: res, err: err}
		}()
	}
	wg.Wait()

	var (
		firstErr  error
		succeeded int
		sumTotal  int
		anyMore   bool
	)
	trackBatches := make([][]music.Track, 0, len(parts))
	artistBatches := make([]artistBatch, 0, len(parts))
	albumBatches := make([]albumBatch, 0, len(parts))
	playlistBatches := make([]playlistBatch, 0, len(parts))
	userBatches := make([]userBatch, 0, len(parts))
	showBatches := make([]showBatch, 0, len(parts))

	for _, p := range parts {
		if p.err != nil || p.res == nil {
			if firstErr == nil && p.err != nil {
				firstErr = p.err
			}
			continue
		}
		succeeded++
		if p.res.Total > 0 {
			sumTotal += p.res.Total
		} else {
			sumTotal += p.res.Len()
		}
		if p.res.More {
			anyMore = true
		}
		if len(p.res.Tracks) > 0 {
			trackBatches = append(trackBatches, p.res.Tracks)
		}
		if len(p.res.Artists) > 0 {
			artistBatches = append(artistBatches, artistBatch{sourceID: p.sourceID, items: p.res.Artists})
		}
		if len(p.res.Albums) > 0 {
			albumBatches = append(albumBatches, albumBatch{sourceID: p.sourceID, items: p.res.Albums})
		}
		if len(p.res.Playlists) > 0 {
			playlistBatches = append(playlistBatches, playlistBatch{sourceID: p.sourceID, items: p.res.Playlists})
		}
		if len(p.res.Users) > 0 {
			userBatches = append(userBatches, userBatch{sourceID: p.sourceID, items: p.res.Users})
		}
		if len(p.res.Shows) > 0 {
			showBatches = append(showBatches, showBatch{sourceID: p.sourceID, items: p.res.Shows})
		}
	}

	if succeeded == 0 {
		if firstErr == nil {
			firstErr = music.ErrNoSource
		}
		return music.SearchResult{}, searchItemSources{}, firstErr
	}

	var out music.SearchResult
	var itemSrcs searchItemSources
	out.Tracks = mergeAggregatedTracks(nil, trackBatches)
	out.Artists, itemSrcs.artists = mergeAggregatedArtists(nil, nil, artistBatches)
	out.Albums, itemSrcs.albums = mergeAggregatedAlbums(nil, nil, albumBatches)
	out.Playlists, itemSrcs.playlists = mergeAggregatedPlaylists(nil, nil, playlistBatches)
	out.Users, itemSrcs.users = mergeAggregatedUsers(nil, nil, userBatches)
	out.Shows, itemSrcs.shows = mergeAggregatedShows(nil, nil, showBatches)
	out.Total = max(sumTotal, out.Len())
	out.More = anyMore
	return out, itemSrcs, nil
}

func splitBatchesBySource[T, B any](items []T, srcs []string, wrap func(string, []T) B) []B {
	if len(items) == 0 {
		return nil
	}
	bySource := make(map[string][]T)
	var order []string
	for i, it := range items {
		sid := ""
		if i < len(srcs) {
			sid = srcs[i]
		}
		if _, ok := bySource[sid]; !ok {
			order = append(order, sid)
		}
		bySource[sid] = append(bySource[sid], it)
	}
	batches := make([]B, 0, len(order))
	for _, sid := range order {
		batches = append(batches, wrap(sid, bySource[sid]))
	}
	return batches
}

func mergeAggregatedPage(prev music.SearchResult, prevSrcs searchItemSources, next music.SearchResult, nextSrcs searchItemSources) (music.SearchResult, searchItemSources) {
	out := prev
	srcs := prevSrcs
	if len(next.Tracks) > 0 {
		out.Tracks = mergeAggregatedTracks(out.Tracks, [][]music.Track{next.Tracks})
	}
	if len(next.Artists) > 0 {
		batches := splitBatchesBySource(next.Artists, nextSrcs.artists, func(id string, xs []music.Artist) artistBatch {
			return artistBatch{sourceID: id, items: xs}
		})
		out.Artists, srcs.artists = mergeAggregatedArtists(out.Artists, srcs.artists, batches)
	}
	if len(next.Albums) > 0 {
		batches := splitBatchesBySource(next.Albums, nextSrcs.albums, func(id string, xs []music.Album) albumBatch {
			return albumBatch{sourceID: id, items: xs}
		})
		out.Albums, srcs.albums = mergeAggregatedAlbums(out.Albums, srcs.albums, batches)
	}
	if len(next.Playlists) > 0 {
		batches := splitBatchesBySource(next.Playlists, nextSrcs.playlists, func(id string, xs []music.Playlist) playlistBatch {
			return playlistBatch{sourceID: id, items: xs}
		})
		out.Playlists, srcs.playlists = mergeAggregatedPlaylists(out.Playlists, srcs.playlists, batches)
	}
	if len(next.Users) > 0 {
		batches := splitBatchesBySource(next.Users, nextSrcs.users, func(id string, xs []music.User) userBatch {
			return userBatch{sourceID: id, items: xs}
		})
		out.Users, srcs.users = mergeAggregatedUsers(out.Users, srcs.users, batches)
	}
	if len(next.Shows) > 0 {
		batches := splitBatchesBySource(next.Shows, nextSrcs.shows, func(id string, xs []music.Show) showBatch {
			return showBatch{sourceID: id, items: xs}
		})
		out.Shows, srcs.shows = mergeAggregatedShows(out.Shows, srcs.shows, batches)
	}
	out.Total = max(next.Total, out.Len())
	out.More = next.More
	return out, srcs
}
