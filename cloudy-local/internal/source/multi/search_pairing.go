package multi

import (
	"context"
	"time"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
)

const (
	searchCountConcurrency    = 4
	searchCountTimeout        = 2 * time.Second
	searchCountRequestTimeout = 650 * time.Millisecond
)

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

func (b *Bridge) rankSearch(key searchKey, generation uint64, at time.Time, perSource [][]music.Track, previous [][2]commentTotal, cache bool) ncm.SearchResult {
	// The pair keeps providers' original order; swap only if its second
	// member is strictly more commented than its first.
	pair := make([]int, 0, 2)
	for i, p := range b.providers {
		if p.Name() == "netease" || p.Name() == "qq" {
			pair = append(pair, i)
		}
	}
	var totals [][2]commentTotal
	var retry bool
	if len(pair) == 2 && b.providers[pair[0]].Name() != b.providers[pair[1]].Name() && !b.isFastSearch() {
		left, right := pair[0], pair[1]
		lc, lok := b.providers[left].(commentCounter)
		rc, rok := b.providers[right].(commentCounter)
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
				songs = append(songs, b.convert(perSource[i][row]))
			}
		}
	}
	if b.isMergeDuplicates() {
		songs = b.mergeSearchSongs(songs)
	}
	result := ncm.SearchResult{Songs: songs, Total: len(songs)}
	if cache {
		entry := cachedSearch{at: at, result: copySearchResult(result)}
		if retry {
			entry.perSource, entry.totals = perSource, totals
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
