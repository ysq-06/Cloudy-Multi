package app

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/music"
)

const (
	searchSourceAll          = "all"
	aggSearchCacheTTL        = 5 * time.Minute
	aggCommentConcurrency    = 4
	aggCommentTimeout        = 2 * time.Second
	aggCommentRequestTimeout = 650 * time.Millisecond
)

type aggSearchCacheKey struct {
	kind  music.SearchKind
	query string
	limit int
	order string
}

type aggSearchCacheEntry struct {
	pages      map[string]aggSourcePage
	at         time.Time
	sourcesPtr *music.Sources
	res        music.SearchResult
	itemSrcs   searchItemSources
}

type aggSourcePage struct {
	offset, total int
	done          bool
}

// One cursor per search, advanced by the single in-flight request for that page.
type aggCursor struct {
	pages map[string]aggSourcePage
	seen  map[music.Ref]bool
}

func (c *aggCursor) filter(tracks []music.Track) []music.Track {
	out := tracks[:0]
	for _, tr := range tracks {
		if !c.seen[tr.Ref()] {
			out = append(out, tr)
			c.seen[tr.Ref()] = true
		}
	}
	return out
}

var (
	aggCacheMu sync.Mutex
	aggCache   = make(map[aggSearchCacheKey]aggSearchCacheEntry)
)

func clearAggSearchCache() {
	aggCacheMu.Lock()
	clear(aggCache)
	aggCacheMu.Unlock()
}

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

// aggIsVersionTag reports whether a parenthetical title suffix represents a
// genuinely distinct musical version (Live, Remix, Instrumental, etc.) rather
// than a bilingual subtitle such as "(Sunny Day)".
func aggIsVersionTag(tag string) bool {
	t := strings.ToLower(strings.TrimSpace(tag))
	if t == "" {
		return false
	}
	for _, kw := range []string{
		"live", "remix", "acoustic", "inst", "instrumental", "karaoke",
		"demo", "cover", "edit", "mix", "ver", "version", "dj", "feat",
		"伴奏", "纯音乐", "现场", "翻唱", "合唱", "重制", "版", "慢放", "加速",
		"part", "pt.", "vol",
	} {
		if strings.Contains(t, kw) {
			return true
		}
	}
	return false
}

// aggBaseTitle strips trailing non-version parenthetical subtitles such as
// "(Sunny Day)" while keeping distinct version markers like "(Live)".
func aggBaseTitle(s string) string {
	t := aggSongTitle(s)
	for {
		open, closeChar := -1, byte(')')
		if idx := strings.LastIndexByte(t, '('); idx > 0 && strings.HasSuffix(t, ")") {
			open, closeChar = idx, ')'
		} else if idx := strings.LastIndex(t, "（"); idx > 0 && strings.HasSuffix(t, "）") {
			open, closeChar = idx, 0
		}
		if open <= 0 {
			break
		}
		var inner string
		if closeChar == ')' {
			inner = t[open+1 : len(t)-1]
		} else {
			inner = strings.TrimPrefix(t[open:], "（")
			inner = strings.TrimSuffix(inner, "）")
		}
		if aggIsVersionTag(inner) {
			break
		}
		trimmed := strings.TrimSpace(t[:open])
		if trimmed == "" {
			break
		}
		t = trimmed
	}
	return t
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
	if titleA == "" || titleB == "" {
		return false
	}
	if titleA != titleB {
		baseA, baseB := aggBaseTitle(a.Name), aggBaseTitle(b.Name)
		if baseA == "" || baseA != baseB {
			return false
		}
	}
	caa, cab := aggCompactText(aggSongAlbum(a)), aggCompactText(aggSongAlbum(b))
	ctitle := aggCompactText(aggBaseTitle(a.Name))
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

type aggCommentTotal struct {
	value int
	known bool
}

type aggPartResult struct {
	sourceID string
	src      music.Source
	res      *music.SearchResult
	err      error
}

func trackCommentCount(ctx context.Context, src music.Source, tr music.Track) (int, bool) {
	if src == nil || tr.Thread == "" {
		return 0, false
	}
	ext := src.Ext()
	if ext == nil || ext.Threads == nil {
		return 0, false
	}
	if counts, err := ext.Threads.Counts(ctx, tr.Thread); err == nil && counts != nil && counts.Comments >= 0 {
		return counts.Comments, true
	}
	page, err := ext.Threads.Comments(ctx, tr.Thread, 0, 1)
	if err != nil || page == nil || page.Total < 0 {
		return 0, false
	}
	return page.Total, true
}

// pairedCommentTotals fetches comment counts in parallel (v1.11 rankSearch parity)
// for paired NetEase & QQ search rows so rows with higher engagement surface first.
func pairedCommentTotals(leftSrc, rightSrc music.Source, leftTracks, rightTracks []music.Track) [][2]aggCommentTotal {
	pairs := min(len(leftTracks), len(rightTracks))
	if pairs == 0 || leftSrc == nil || rightSrc == nil {
		return nil
	}
	lext, rext := leftSrc.Ext(), rightSrc.Ext()
	if lext == nil || lext.Threads == nil || rext == nil || rext.Threads == nil {
		return nil
	}
	type job struct{ row, side int }
	type reply struct {
		job
		total aggCommentTotal
	}
	totals := make([][2]aggCommentTotal, pairs)
	jobs := make(chan job, pairs*2)
	for r := range pairs {
		if leftTracks[r].Thread != "" && rightTracks[r].Thread != "" {
			jobs <- job{row: r, side: 0}
			jobs <- job{row: r, side: 1}
		}
	}
	close(jobs)
	pending := len(jobs)
	if pending == 0 {
		return totals
	}
	ctx, cancel := context.WithTimeout(context.Background(), aggCommentTimeout)
	defer cancel()
	replies := make(chan reply, pending)
	var wg sync.WaitGroup
	for range min(aggCommentConcurrency, pending) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				rctx, rcancel := context.WithTimeout(ctx, aggCommentRequestTimeout)
				src, tr := leftSrc, leftTracks[j.row]
				if j.side == 1 {
					src, tr = rightSrc, rightTracks[j.row]
				}
				n, ok := trackCommentCount(rctx, src, tr)
				rcancel()
				replies <- reply{job: j, total: aggCommentTotal{value: n, known: ok}}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(replies)
	}()
	for rep := range replies {
		totals[rep.row][rep.side] = rep.total
	}
	return totals
}

// roundRobinIndicesWithSwap flattens batches row by row, optionally swapping
// pairLeft and pairRight on a row when pairRight's comment count is strictly greater.
func roundRobinIndicesWithSwap(batches [][]music.Track, pairLeft, pairRight int, totals [][2]aggCommentTotal) [][2]int {
	maxLen := 0
	for _, b := range batches {
		if len(b) > maxLen {
			maxLen = len(b)
		}
	}
	out := make([][2]int, 0, maxLen*len(batches))
	for row := 0; row < maxLen; row++ {
		swap := false
		if pairLeft >= 0 && pairRight >= 0 && row < len(totals) {
			a, c := totals[row][0], totals[row][1]
			swap = a.known && c.known && c.value > a.value
		}
		for sIdx := range batches {
			pick := sIdx
			if swap {
				switch sIdx {
				case pairLeft:
					pick = pairRight
				case pairRight:
					pick = pairLeft
				}
			}
			if row < len(batches[pick]) {
				out = append(out, [2]int{pick, row})
			}
		}
	}
	return out
}

func preferAggTrack(existing, cand music.Track) bool {
	if existing.Unavailable != cand.Unavailable {
		return !cand.Unavailable
	}
	aHasAlbum := aggSongAlbum(existing) != ""
	bHasAlbum := aggSongAlbum(cand) != ""
	if aHasAlbum != bHasAlbum {
		return bHasAlbum
	}
	return false
}

func mergeAggregatedTracks(existing []music.Track, batches [][]music.Track) []music.Track {
	return mergeAggregatedTracksRanked(existing, batches, -1, -1, nil)
}

func mergeAggregatedTracksRanked(existing []music.Track, batches [][]music.Track, pairLeft, pairRight int, totals [][2]aggCommentTotal) []music.Track {
	out := slices.Clone(existing)
	for _, pair := range roundRobinIndicesWithSwap(batches, pairLeft, pairRight, totals) {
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
		// Upgrade an unavailable or metadata-sparse duplicate in-place when another source offers a better copy.
		if preferAggTrack(out[dupIdx], cand) {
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

// filterNeteaseArtists drops zero-work NetEase accounts when real artist entries
// (TrackCount > 0 || AlbumCount > 0) are present, matching v1.11's artist filter.
func filterNeteaseArtists(list []music.Artist) []music.Artist {
	hasWork := false
	for _, ar := range list {
		if ar.TrackCount > 0 || ar.AlbumCount > 0 {
			hasWork = true
			break
		}
	}
	if !hasWork {
		return list
	}
	out := make([]music.Artist, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, ar := range list {
		if ar.ID == "" || strings.TrimSpace(ar.Name) == "" || (ar.TrackCount == 0 && ar.AlbumCount == 0) || seen[ar.ID] {
			continue
		}
		seen[ar.ID] = true
		out = append(out, ar)
	}
	return out
}

func mergeAggregatedArtists(existing []music.Artist, existingSrcs []string, batches []artistBatch) ([]music.Artist, []string) {
	out := slices.Clone(existing)
	srcs := slices.Clone(existingSrcs)
	for i := range batches {
		if batches[i].sourceID == accountSource {
			batches[i].items = filterNeteaseArtists(batches[i].items)
		}
	}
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

func (c *aggCursor) search(r route, limit int, order []string, skip map[string]bool, onSetupErr func(string)) (music.SearchResult, searchItemSources, error) {
	// Bound consecutive duplicate-only reads, including broken sources repeating a page.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for attempt := 0; ; attempt++ {
		res, meta, err := c.readPage(ctx, r, limit, order, skip, onSetupErr)
		if err != nil || res.Len() > 0 || !res.More || attempt >= 3 {
			return res, meta, err
		}
	}
}

func (c *aggCursor) readPage(ctx context.Context, r route, limit int, sourceOrder []string, skip map[string]bool, onSetupErr func(sourceID string)) (music.SearchResult, searchItemSources, error) {
	allSrcs := searchableSourcesOrdered(sourceOrder)
	srcs := make([]music.Source, 0, len(allSrcs))
	for _, s := range allSrcs {
		if skip != nil && skip[s.Info().ID] {
			continue
		}
		srcs = append(srcs, s)
	}
	if len(srcs) == 0 {
		return music.SearchResult{}, searchItemSources{}, music.ErrNoSource
	}
	// Users and shows remain primary-source tabs as in v1.11.
	if r.kind == music.SearchUsers || r.kind == music.SearchShows {
		if i := slices.IndexFunc(srcs, func(s music.Source) bool { return s.Info().ID == accountSource }); i >= 0 {
			srcs = srcs[i : i+1]
		}
	}

	curSources := sources
	ids := make([]string, len(srcs))
	for i, s := range srcs {
		ids[i] = s.Info().ID
	}
	orderKey := strings.Join(ids, ",")
	cacheKey := aggSearchCacheKey{kind: r.kind, query: r.query, limit: limit, order: orderKey}
	first := c.pages == nil
	if first {
		aggCacheMu.Lock()
		cached, hit := aggCache[cacheKey]
		aggCacheMu.Unlock()
		if hit && cached.sourcesPtr == curSources && time.Since(cached.at) < aggSearchCacheTTL {
			c.pages = maps.Clone(cached.pages)
			c.seen = make(map[music.Ref]bool)
			out := cloneAggResult(cached.res)
			c.filter(out.Tracks)
			return out, cached.itemSrcs, nil
		}
	}

	perLimit := max(20, limit/len(srcs)+15)
	pages := maps.Clone(c.pages)
	if pages == nil {
		pages = make(map[string]aggSourcePage)
	}
	parts := make([]aggPartResult, len(srcs))
	var wg sync.WaitGroup
	for i, s := range srcs {
		page := pages[s.Info().ID]
		if page.done {
			continue
		}
		perOffset := page.offset
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := s.Info().ID
			res, err := sourceSearchWithFallback(ctx, s, id, r.query, r.kind, perLimit, perOffset)
			if err == nil && res != nil {
				music.FromSource(id, res.Tracks)
			}
			parts[i] = aggPartResult{sourceID: id, src: s, res: res, err: err}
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
	trackSrcs := make([]music.Source, 0, len(parts))
	trackSrcIDs := make([]string, 0, len(parts))
	artistBatches := make([]artistBatch, 0, len(parts))
	albumBatches := make([]albumBatch, 0, len(parts))
	playlistBatches := make([]playlistBatch, 0, len(parts))
	userBatches := make([]userBatch, 0, len(parts))
	showBatches := make([]showBatch, 0, len(parts))

	for i, p := range parts {
		if pages[ids[i]].done {
			continue
		}
		if p.err != nil || p.res == nil {
			if p.err != nil && onSetupErr != nil && isSetupErrorText(p.err.Error()) {
				onSetupErr(p.sourceID)
			}
			if firstErr == nil && p.err != nil {
				firstErr = p.err
			}
			continue
		}
		succeeded++
		page := pages[p.sourceID]
		page.offset += p.res.Len()
		page.total = max(page.total, p.res.Total, page.offset)
		page.done = !p.res.More || p.res.Len() == 0
		pages[p.sourceID] = page
		anyMore = anyMore || !page.done
		if len(p.res.Tracks) > 0 {
			trackBatches = append(trackBatches, p.res.Tracks)
			trackSrcs = append(trackSrcs, p.src)
			trackSrcIDs = append(trackSrcIDs, p.sourceID)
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

	pairLeft, pairRight := -1, -1
	var totals [][2]aggCommentTotal
	if r.kind == music.SearchTracks && first && len(trackBatches) >= 2 {
		for i, id := range trackSrcIDs {
			if id == accountSource || id == "qq" {
				if pairLeft < 0 {
					pairLeft = i
				} else if pairRight < 0 && id != trackSrcIDs[pairLeft] {
					pairRight = i
					break
				}
			}
		}
		if pairLeft >= 0 && pairRight >= 0 {
			totals = pairedCommentTotals(trackSrcs[pairLeft], trackSrcs[pairRight], trackBatches[pairLeft], trackBatches[pairRight])
		}
	}

	var out music.SearchResult
	var itemSrcs searchItemSources
	out.Tracks = mergeAggregatedTracksRanked(nil, trackBatches, pairLeft, pairRight, totals)
	out.Artists, itemSrcs.artists = mergeAggregatedArtists(nil, nil, artistBatches)
	out.Albums, itemSrcs.albums = mergeAggregatedAlbums(nil, nil, albumBatches)
	out.Playlists, itemSrcs.playlists = mergeAggregatedPlaylists(nil, nil, playlistBatches)
	out.Users, itemSrcs.users = mergeAggregatedUsers(nil, nil, userBatches)
	out.Shows, itemSrcs.shows = mergeAggregatedShows(nil, nil, showBatches)

	c.pages = pages
	if c.seen == nil {
		c.seen = make(map[music.Ref]bool)
	}
	out.Tracks = c.filter(out.Tracks)
	for _, page := range pages {
		sumTotal += page.total
	}
	out.Total = max(sumTotal, out.Len())
	out.More = anyMore

	// Cache first page only when all queried sources succeeded (never cache degraded results).
	if first && succeeded == len(parts) {
		aggCacheMu.Lock()
		aggCache[cacheKey] = aggSearchCacheEntry{
			at:         time.Now(),
			sourcesPtr: curSources,
			pages:      maps.Clone(pages),
			res:        cloneAggResult(out),
			itemSrcs:   itemSrcs,
		}
		aggCacheMu.Unlock()
	}
	return out, itemSrcs, nil
}

func cloneAggResult(out music.SearchResult) music.SearchResult {
	out.Tracks = slices.Clone(out.Tracks)
	out.Artists = slices.Clone(out.Artists)
	out.Albums = slices.Clone(out.Albums)
	out.Playlists = slices.Clone(out.Playlists)
	out.Users = slices.Clone(out.Users)
	out.Shows = slices.Clone(out.Shows)
	return out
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
