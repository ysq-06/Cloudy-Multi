package multi

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

// Test hooks for NetEase artist search, detail, and latest tracks.
var (
	ncmSearchArtists     = ncm.SearchPage
	ncmArtistDetail      = ncm.ArtistDetail
	ncmArtistLatestSongs = ncm.ArtistLatestSongs
)

func filterNeteaseArtists(list []ncm.ArtistProfile) []ncm.ArtistProfile {
	out := make([]ncm.ArtistProfile, 0, len(list))
	seen := make(map[int64]bool, len(list))
	for _, artist := range list {
		if artist.ID <= 0 || strings.TrimSpace(artist.Name) == "" || (artist.MusicSize == 0 && artist.AlbumSize == 0) || seen[artist.ID] {
			continue
		}
		seen[artist.ID] = true
		out = append(out, artist)
	}
	return out
}

// SearchArtistsPage joins NetEase artists and confirmed QQ equivalents. QQ's
// singer-only endpoint keeps ordinary user results out of this list, and
// filterNeteaseArtists drops zero-work NetEase accounts that match regular users.
func (b *Bridge) SearchArtistsPage(query, mode string, limit, offset int) (ncm.SearchResult, error) {
	if limit <= 0 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	if mode == "" {
		mode = ModeAll
	}

	var ne ncm.SearchResult
	var neErr error
	var qa []qq.Artist
	var qErr error
	qqLimit := min(limit, 30)
	qqOffset := offset
	if limit > qqLimit && limit > 0 {
		qqOffset = (offset / limit) * qqLimit
	}
	if mode != ModeQQ {
		ne, neErr = ncmSearchArtists(query, ncm.SearchArtists, limit, offset)
	}
	if mode != ModeNetease {
		if c, ok := b.providerOf("qq").(*qq.Client); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			qa, qErr = c.SearchArtists(ctx, query, qqLimit, qqOffset)
			cancel()
		}
	}
	if mode == ModeNetease {
		if neErr != nil {
			return ncm.SearchResult{}, neErr
		}
		filtered := filterNeteaseArtists(ne.Artists)
		ne.Artists = filtered
		ne.More = len(filtered) > 0 && ne.More
		if !ne.More || ne.Total < offset+len(filtered) {
			ne.Total = offset + len(filtered)
		}
		return ne, nil
	}
	if mode == ModeQQ {
		if qErr != nil {
			return ncm.SearchResult{}, qErr
		}
		return b.qqArtistsResult(qa, qqOffset, qqLimit), nil
	}
	if neErr != nil && len(qa) == 0 {
		return ncm.SearchResult{}, neErr
	}
	if qErr != nil && len(ne.Artists) == 0 {
		return ncm.SearchResult{}, qErr
	}

	filteredNE := filterNeteaseArtists(ne.Artists)
	out := ncm.SearchResult{Artists: filteredNE}
	pairChecks := 0
	for _, artist := range qa {
		id := b.registerQQArtist(artist)
		if id == 0 {
			continue
		}
		if neID := b.artistNeteaseID(id); neID > 0 {
			if slices.ContainsFunc(out.Artists, func(a ncm.ArtistProfile) bool { return a.ID == neID }) {
				continue
			}
		}
		matched := false
		for _, neteaseArtist := range filteredNE {
			if compactText(neteaseArtist.Name) != compactText(artist.Name) {
				continue
			}
			if existingQQ, ok := b.ArtistPair(neteaseArtist.ID); ok {
				if existingQQ == id {
					matched = true
					break
				}
				continue
			}
			if pairChecks >= 5 {
				break
			}
			pairChecks++
			if b.confirmArtistPair(neteaseArtist, artist) {
				b.saveArtistPair(neteaseArtist.ID, id, artist)
				matched = true
				break
			}
		}
		if !matched {
			out.Artists = append(out.Artists, qqProfile(id, artist))
		}
	}
	neMore := len(filteredNE) > 0 && ne.More
	qqMore := len(qa) >= qqLimit
	out.More = neMore || qqMore
	out.Total = offset + len(out.Artists)
	if neMore && ne.Total > out.Total {
		out.Total = ne.Total
	}
	return out, nil
}

func (b *Bridge) qqArtistsResult(artists []qq.Artist, offset, limit int) ncm.SearchResult {
	out := ncm.SearchResult{Artists: make([]ncm.ArtistProfile, 0, len(artists))}
	for _, artist := range artists {
		id := b.registerQQArtist(artist)
		if id == 0 {
			continue
		}
		out.Artists = append(out.Artists, qqProfile(id, artist))
	}
	out.Total = offset + len(out.Artists)
	out.More = limit > 0 && len(artists) >= limit
	return out
}

func (b *Bridge) saveArtistPair(neID, qqID int64, qqArtist qq.Artist) {
	if neID <= 0 || qqID >= 0 {
		return
	}
	b.mu.Lock()
	if b.artistInfo == nil {
		b.artistInfo = make(map[int64]qq.Artist)
	}
	if b.artistPairs == nil {
		b.artistPairs = make(map[int64]int64)
	}
	if b.artistNeteasePairs == nil {
		b.artistNeteasePairs = make(map[int64]int64)
	}
	if b.artistPairTried == nil {
		b.artistPairTried = make(map[int64]bool)
	}
	b.artistInfo[qqID] = qqArtist
	b.artistPairs[neID] = qqID
	b.artistNeteasePairs[qqID] = neID
	b.artistPairTried[neID] = true
	b.artistPairTried[qqID] = true
	b.mu.Unlock()
}

func (b *Bridge) confirmArtistPair(ne ncm.ArtistProfile, qqArtist qq.Artist) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	profile, err := ncmArtistDetail(ne.ID)
	if err != nil || profile == nil || len(profile.Songs) == 0 {
		return false
	}
	client, ok := b.providerOf("qq").(*qq.Client)
	if !ok {
		return false
	}
	qqSongs, _, err := client.ArtistSongs(ctx, qqArtist.Mid, 20, 0, false)
	if err != nil {
		return false
	}
	works := make([]string, 0, len(qqSongs))
	for _, song := range qqSongs {
		works = append(works, song.Name)
	}
	exactPrimary := compactText(ne.Name) == compactText(qqArtist.Name)
	return artistWorksMatch(profile.Songs, works, exactPrimary)
}

func qqProfile(id int64, artist qq.Artist) ncm.ArtistProfile {
	return ncm.ArtistProfile{
		Artist:    ncm.Artist{ID: id, Name: artist.Name},
		Avatar:    artist.PicURL,
		PicURL:    artist.PicURL,
		MusicSize: artist.SongNum,
	}
}

// artistNameMatches matches only the singer's canonical primary name or official
// translated name. NetEase Alias is intentionally excluded because spam/reupload
// accounts stuff famous singers' names into Alias (e.g. "Jay" putting "周杰伦"
// in Alias) to hijack matching.
func artistNameMatches(ne ncm.ArtistProfile, name string) bool {
	target := compactText(name)
	if target == "" {
		return false
	}
	return compactText(ne.Name) == target || compactText(ne.Trans) == target
}

func artistWorksMatch(neSongs []ncm.Track, qqWorks []string, exactPrimaryName bool) bool {
	works := make(map[string]bool, len(qqWorks))
	for _, work := range qqWorks {
		if title := songTitle(work); title != "" {
			works[title] = true
		}
	}
	if len(neSongs) == 0 || len(works) == 0 {
		return false
	}
	hits := 0
	for _, song := range neSongs {
		if title := songTitle(song.Name); title != "" && works[title] {
			hits++
		}
	}
	need := 2
	if exactPrimaryName || len(neSongs) <= 3 || len(works) <= 3 {
		need = 1
	}
	return hits >= need
}

func (b *Bridge) artistPeer(id int64) (qq.Artist, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if id > 0 {
		id = b.artistPairs[id]
	}
	artist, ok := b.artistInfo[id]
	return artist, ok
}

func (b *Bridge) artistNeteaseID(qqID int64) int64 {
	if qqID >= 0 {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.artistNeteasePairs[qqID]
}

// ArtistNeteaseID returns id itself when positive, or the paired NetEase artist
// ID for a negative synthetic QQ artist ID (0 if unpaired).
func (b *Bridge) ArtistNeteaseID(id int64) int64 {
	if id > 0 {
		return id
	}
	return b.artistNeteaseID(id)
}

func (b *Bridge) markArtistPairTried(id int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.artistPairTried == nil {
		b.artistPairTried = make(map[int64]bool)
	}
	if b.artistPairTried[id] {
		return false
	}
	b.artistPairTried[id] = true
	return true
}

func (b *Bridge) ensureQQPeer(ne *ncm.ArtistProfile) (qq.Artist, bool) {
	if ne == nil || ne.ID <= 0 || strings.TrimSpace(ne.Name) == "" {
		return qq.Artist{}, false
	}
	if existing, ok := b.artistPeer(ne.ID); ok {
		return existing, true
	}
	if !b.markArtistPairTried(ne.ID) {
		return qq.Artist{}, false
	}
	client, ok := b.providerOf("qq").(*qq.Client)
	if !ok {
		return qq.Artist{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	qa, err := client.SearchArtists(ctx, ne.Name, 10, 0)
	cancel()
	if err != nil {
		return qq.Artist{}, false
	}
	target := compactText(ne.Name)
	candidates := make([]qq.Artist, 0, len(qa))
	for _, candidate := range qa {
		if artistNameMatches(*ne, candidate.Name) {
			candidates = append(candidates, candidate)
		}
	}
	slices.SortStableFunc(candidates, func(a, b qq.Artist) int {
		aExact := compactText(a.Name) == target
		bExact := compactText(b.Name) == target
		if aExact != bExact {
			if aExact {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.SongNum, a.SongNum)
	})
	for _, candidate := range candidates {
		songCtx, songCancel := context.WithTimeout(context.Background(), 4*time.Second)
		qqSongs, _, sErr := client.ArtistSongs(songCtx, candidate.Mid, 50, 0, false)
		songCancel()
		if sErr != nil || len(qqSongs) == 0 {
			continue
		}
		works := make([]string, 0, len(qqSongs))
		for _, song := range qqSongs {
			works = append(works, song.Name)
		}
		exactPrimary := compactText(ne.Name) == compactText(candidate.Name)
		if artistWorksMatch(ne.Songs, works, exactPrimary) {
			qqID := b.registerQQArtist(candidate)
			b.saveArtistPair(ne.ID, qqID, candidate)
			return candidate, true
		}
	}
	return qq.Artist{}, false
}

func (b *Bridge) ensureNeteasePeer(qqID int64, artist qq.Artist, qqTracks []ncm.Track) (*ncm.ArtistProfile, bool) {
	if qqID >= 0 || strings.TrimSpace(artist.Name) == "" {
		return nil, false
	}
	if neID := b.artistNeteaseID(qqID); neID > 0 {
		if p, err := ncmArtistDetail(neID); err == nil && p != nil {
			return p, true
		}
		return nil, false
	}
	if !b.markArtistPairTried(qqID) {
		return nil, false
	}
	res, err := ncmSearchArtists(artist.Name, ncm.SearchArtists, 10, 0)
	if err != nil {
		return nil, false
	}
	works := make([]string, 0, len(qqTracks))
	for _, tr := range qqTracks {
		if tr.Name != "" {
			works = append(works, tr.Name)
		}
	}
	target := compactText(artist.Name)
	candidates := make([]ncm.ArtistProfile, 0, len(res.Artists))
	for _, candidate := range filterNeteaseArtists(res.Artists) {
		if artistNameMatches(candidate, artist.Name) {
			candidates = append(candidates, candidate)
		}
	}
	slices.SortStableFunc(candidates, func(a, b ncm.ArtistProfile) int {
		aExact := compactText(a.Name) == target
		bExact := compactText(b.Name) == target
		if aExact != bExact {
			if aExact {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(b.MusicSize, a.MusicSize); c != 0 {
			return c
		}
		return cmp.Compare(b.AlbumSize, a.AlbumSize)
	})
	for _, candidate := range candidates {
		profile, err := ncmArtistDetail(candidate.ID)
		if err != nil || profile == nil || len(profile.Songs) == 0 {
			continue
		}
		exactPrimary := compactText(profile.Name) == target
		if artistWorksMatch(profile.Songs, works, exactPrimary) {
			b.saveArtistPair(profile.ID, qqID, artist)
			return profile, true
		}
	}
	return nil, false
}

// ResolveArtistByName finds an artist ID by display name, preferring QQ cached/search
// results when preferQQ is true and falling back to NetEase valid artists.
func (b *Bridge) ResolveArtistByName(name string, preferQQ bool) int64 {
	target := compactText(name)
	if target == "" {
		return 0
	}
	if preferQQ {
		b.mu.RLock()
		for id, a := range b.artistInfo {
			if compactText(a.Name) == target {
				b.mu.RUnlock()
				return id
			}
		}
		b.mu.RUnlock()

		if client, ok := b.providerOf("qq").(*qq.Client); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			qa, err := client.SearchArtists(ctx, name, 5, 0)
			cancel()
			if err == nil {
				for _, a := range qa {
					if compactText(a.Name) == target {
						return b.registerQQArtist(a)
					}
				}
			}
		}
	}
	res, err := ncmSearchArtists(name, ncm.SearchArtists, 5, 0)
	if err == nil {
		for _, a := range filterNeteaseArtists(res.Artists) {
			if artistNameMatches(a, name) {
				return a.ID
			}
		}
	}
	return 0
}

func (b *Bridge) artistSongs(id int64, artist qq.Artist, limit, offset int, latest bool) ([]ncm.Track, int, error) {
	client, ok := b.providerOf("qq").(*qq.Client)
	if !ok {
		return nil, 0, fmt.Errorf("multi: QQ 音乐不可用")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	tracks, total, err := client.ArtistSongs(ctx, artist.Mid, limit, offset, latest)
	if err != nil {
		return nil, 0, err
	}
	out := make([]ncm.Track, 0, len(tracks))
	for _, track := range tracks {
		converted := b.convert(track)
		for i := range converted.Artists {
			if compactText(converted.Artists[i].Name) == compactText(artist.Name) {
				converted.Artists[i].ID = id
			}
		}
		out = append(out, converted)
	}
	return out, total, nil
}

func interleaveTracks(a, b []ncm.Track) []ncm.Track {
	out := make([]ncm.Track, 0, len(a)+len(b))
	n := max(len(a), len(b))
	for i := range n {
		if i < len(a) {
			out = append(out, a[i])
		}
		if i < len(b) {
			out = append(out, b[i])
		}
	}
	return out
}

// ArtistDetail includes both NetEase and QQ hot songs for any singer by lazily
// cross-matching on first visit whether the user entered via a NetEase or QQ track.
func (b *Bridge) ArtistDetail(id int64) (*ncm.ArtistProfile, error) {
	if id < 0 {
		artist, known := b.artistPeer(id)
		if !known {
			return nil, fmt.Errorf("multi: 未知 QQ 歌手 %d", id)
		}
		tracks, total, err := b.artistSongs(id, artist, 50, 0, false)
		if err != nil {
			return nil, err
		}
		profile := qqProfile(id, artist)
		profile.MusicSize = max(profile.MusicSize, total)
		if neProfile, ok := b.ensureNeteasePeer(id, artist, tracks); ok && neProfile != nil {
			if profile.Avatar == "" {
				profile.Avatar = neProfile.Avatar
			}
			if profile.PicURL == "" {
				profile.PicURL = neProfile.PicURL
			}
			profile.Alias = neProfile.Alias
			profile.Trans = neProfile.Trans
			profile.BriefDesc = neProfile.BriefDesc
			profile.AlbumSize = neProfile.AlbumSize
			profile.AccountID = neProfile.AccountID
			profile.Followed = neProfile.Followed
			profile.MusicSize = max(profile.MusicSize, neProfile.MusicSize)
			profile.Songs = b.mergeSearchSongs(interleaveTracks(tracks, neProfile.Songs))
		} else {
			profile.Songs = b.mergeSearchSongs(tracks)
		}
		return &profile, nil
	}

	profile, neErr := ncmArtistDetail(id)
	if profile == nil || neErr != nil {
		return profile, neErr
	}
	artist, paired := b.artistPeer(id)
	if !paired {
		artist, paired = b.ensureQQPeer(profile)
	}
	if !paired {
		return profile, nil
	}
	tracks, total, err := b.artistSongs(id, artist, 50, 0, false)
	if err != nil {
		return profile, nil
	}
	profile.MusicSize = max(profile.MusicSize, total)
	profile.Songs = b.mergeSearchSongs(interleaveTracks(profile.Songs, tracks))
	return profile, nil
}

// ArtistLatestSongs fetches and aggregates newest songs across NetEase and QQ
// for both positive NetEase singer IDs and negative synthetic QQ singer IDs.
func (b *Bridge) ArtistLatestSongs(id int64, limit, offset int) ([]ncm.Track, bool, int, error) {
	if id < 0 {
		artist, known := b.artistPeer(id)
		if !known {
			return nil, false, 0, fmt.Errorf("multi: 未知 QQ 歌手 %d", id)
		}
		qqTracks, qqTotal, qqErr := b.artistSongs(id, artist, limit, offset, true)
		neID := b.artistNeteaseID(id)
		if neID <= 0 {
			if qqErr != nil {
				return nil, false, 0, qqErr
			}
			return qqTracks, offset+len(qqTracks) < qqTotal, qqTotal, nil
		}
		neTracks, neMore, neTotal, neErr := ncmArtistLatestSongs(neID, limit, offset)
		if qqErr != nil {
			if neErr == nil {
				return neTracks, neMore, neTotal, nil
			}
			return nil, false, 0, qqErr
		}
		if neErr != nil && len(neTracks) == 0 {
			return qqTracks, offset+len(qqTracks) < qqTotal, qqTotal, nil
		}
		return b.mergeSearchSongs(interleaveTracks(qqTracks, neTracks)), neMore || offset+len(qqTracks) < qqTotal, max(neTotal, qqTotal), nil
	}

	neTracks, neMore, neTotal, neErr := ncmArtistLatestSongs(id, limit, offset)
	artist, paired := b.artistPeer(id)
	if !paired {
		if p, err := ncmArtistDetail(id); err == nil && p != nil {
			artist, paired = b.ensureQQPeer(p)
		}
	}
	if !paired {
		return neTracks, neMore, neTotal, neErr
	}
	qqTracks, qqTotal, qqErr := b.artistSongs(id, artist, limit, offset, true)
	if qqErr != nil {
		if neErr == nil {
			return neTracks, neMore, neTotal, nil
		}
		return nil, false, 0, qqErr
	}
	if neErr != nil && len(neTracks) == 0 {
		return qqTracks, offset+len(qqTracks) < qqTotal, qqTotal, nil
	}
	return b.mergeSearchSongs(interleaveTracks(neTracks, qqTracks)), neMore || offset+len(qqTracks) < qqTotal, max(neTotal, qqTotal), nil
}

// ArtistPair returns the QQ synthetic ID for a paired NetEase singer.
func (b *Bridge) ArtistPair(id int64) (int64, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	peer, ok := b.artistPairs[id]
	return peer, ok
}
