package multi

import (
	"context"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
)

const (
	searchCountConcurrency    = 4
	searchCountTimeout        = 2 * time.Second
	searchCountRequestTimeout = 650 * time.Millisecond
)

// finalizeSearchPage suppresses IDs and cross-source duplicates already emitted
// on earlier pages (and duplicates within this page), while preserving the
// source order and reporting whether any paged source returned unseen results.
func (b *Bridge) finalizeSearchPage(mode, query string, limit, offset int, songs []ncm.Track, sources []sourcePage) ([]ncm.Track, bool, int) {
	mergeDuplicates := b.isMergeDuplicates()
	key := pageSeenKey{mode: mode, query: query, limit: limit}

	b.mu.Lock()
	if b.pageSeen == nil {
		b.pageSeen = make(map[pageSeenKey]*pageSeenState)
	}
	seen := b.pageSeen[key]
	if offset == 0 || seen == nil {
		seen = &pageSeenState{
			ids:     make(map[int64]bool),
			rawIDs:  make(map[music.Source]map[string]bool),
			byTitle: make(map[string][]ncm.Track),
		}
		b.pageSeen[key] = seen
	}

	hasUnseen := make([]bool, len(sources))
	for i, sp := range sources {
		if len(sp.tracks) == 0 {
			continue
		}
		set := seen.rawIDs[sp.source]
		if set == nil {
			set = make(map[string]bool, len(sp.tracks))
			seen.rawIDs[sp.source] = set
		}
		for _, t := range sp.tracks {
			if t.ID != "" && !set[t.ID] {
				set[t.ID] = true
				hasUnseen[i] = true
			}
		}
	}

	out := make([]ncm.Track, 0, len(songs))
	var pendingLinks [][2]int64
	for _, song := range songs {
		if seen.ids[song.ID] {
			continue
		}
		if mergeDuplicates {
			title := songTitle(song.Name)
			matched := false
			for _, prev := range seen.byTitle[title] {
				if SameSongAcrossSources(prev, song) {
					pendingLinks = append(pendingLinks, [2]int64{prev.ID, song.ID})
					seen.ids[song.ID] = true
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			seen.byTitle[title] = append(seen.byTitle[title], song)
		}
		seen.ids[song.ID] = true
		for _, peerID := range b.mergedPeers[song.ID] {
			seen.ids[peerID] = true
		}
		out = append(out, song)
	}
	seen.emitted += len(out)
	emittedTotal := seen.emitted
	b.mu.Unlock()

	for _, link := range pendingLinks {
		b.linkMergedPeer(link[0], link[1])
	}

	neTotal := 0
	more := false
	for i, sp := range sources {
		if sp.hasTotal {
			neTotal = max(neTotal, sp.total)
			if len(sp.tracks) > 0 && offset+len(sp.tracks) < sp.total && hasUnseen[i] {
				more = true
			}
		} else if sp.paged {
			if len(sp.tracks) > 0 && hasUnseen[i] {
				more = true
			}
		}
	}
	if len(out) == 0 {
		more = false
	}
	return out, more, max(neTotal, emittedTotal)
}

type commentCounter interface {
	CommentCount(context.Context, music.Track) (int, error)
}

type commentTotal struct {
	value int
	known bool
}

type countJob struct{ row, side int }
type countReply struct {
	countJob
	total commentTotal
}

func (b *Bridge) rankSearch(key searchKey, generation uint64, at time.Time, perSource [][]music.Track, rawNetease map[int64]ncm.Track, sources []sourcePage, previous [][2]commentTotal, cache bool) ncm.SearchResult {
	// The pair keeps providers' original order; swap only if its second
	// member is strictly more commented than its first.
	providers := b.providersSnapshot()
	pair := make([]int, 0, 2)
	limit := min(len(providers), len(perSource))
	for i := 0; i < limit; i++ {
		p := providers[i]
		if p.Name() == "netease" || p.Name() == "qq" {
			pair = append(pair, i)
		}
	}
	var totals [][2]commentTotal
	var retry bool
	if len(pair) == 2 && providers[pair[0]].Name() != providers[pair[1]].Name() && !b.isFastSearch() {
		left, right := pair[0], pair[1]
		lc, lok := providers[left].(commentCounter)
		rc, rok := providers[right].(commentCounter)
		if lok && rok {
			totals, retry = b.pairedTotals([2]commentCounter{lc, rc}, [2][]music.Track{perSource[left], perSource[right]}, previous, searchCountTimeout)
		}
	}

	var rows, size int
	for _, tracks := range perSource {
		rows = max(rows, len(tracks))
		size += len(tracks)
	}
	songs := make([]ncm.Track, 0, size)
	for row := 0; row < rows; row++ {
		swap := false
		if row < len(totals) {
			a, c := totals[row][0], totals[row][1]
			swap = a.known && c.known && c.value > a.value
		}
		for i := range perSource {
			if swap {
				switch i {
				case pair[0]:
					i = pair[1]
				case pair[1]:
					i = pair[0]
				}
			}
			if row < len(perSource[i]) {
				song := b.convert(perSource[i][row])
				if raw, ok := rawNetease[song.ID]; ok {
					song = raw
				}
				songs = append(songs, song)
			}
		}
	}
	if b.isMergeDuplicates() {
		songs = b.mergeSearchSongs(songs)
	}
	result := ncm.SearchResult{Songs: songs, Total: len(songs)}
	if cache {
		entry := cachedSearch{at: at, result: copySearchResult(result), sources: sources}
		if retry {
			entry.perSource, entry.rawNetease, entry.totals = perSource, rawNetease, totals
			entry.retryAfter = time.Now().Add(searchCountRetryDelay)
		}
		b.mu.Lock()
		if b.searchGeneration == generation {
			// An older retry must not overwrite a newer search or a complete result.
			current := b.searchCache[key]
			if current.at.Before(at) || (current.at.Equal(at) && current.perSource != nil) {
				b.searchCache[key] = entry
			}
		}
		b.mu.Unlock()
	}
	return result
}

// pairedTotals schedules only members of matched rounds. Complete totals from
// previous enrichment attempts carry over so later rounds can make progress
// even when not every request fits in one batch deadline.
func (b *Bridge) pairedTotals(counters [2]commentCounter, tracks [2][]music.Track, previous [][2]commentTotal, timeout time.Duration) ([][2]commentTotal, bool) {
	pairs := min(len(tracks[0]), len(tracks[1]))
	if pairs == 0 {
		return nil, false
	}
	totals := make([][2]commentTotal, pairs)
	copy(totals, previous)
	jobs := make(chan countJob, pairs*2)
	for row := range totals {
		for side, total := range totals[row] {
			if !total.known {
				jobs <- countJob{row: row, side: side}
			}
		}
	}
	close(jobs)
	pending := len(jobs)
	if pending == 0 {
		return totals, false
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	replies := make(chan countReply, pending)
	for range min(searchCountConcurrency, pending) {
		go func() {
			for job := range jobs {
				select {
				case <-ctx.Done():
					return
				case b.countSlots <- struct{}{}:
				}
				if ctx.Err() != nil {
					<-b.countSlots
					return
				}
				requestCtx, stop := context.WithTimeout(ctx, searchCountRequestTimeout)
				n, err := counters[job.side].CommentCount(requestCtx, tracks[job.side][job.row])
				known := err == nil && n >= 0 && requestCtx.Err() == nil
				stop()
				<-b.countSlots
				replies <- countReply{countJob: job, total: commentTotal{value: n, known: known}}
			}
		}()
	}

	retry := false
	for range pending {
		var reply countReply
		select {
		case reply = <-replies:
		case <-ctx.Done():
			// Use any already confirmed totals queued before the deadline.
			select {
			case reply = <-replies:
			default:
				return totals, true
			}
		}
		totals[reply.row][reply.side] = reply.total
		retry = retry || !reply.total.known
	}
	return totals, retry
}
